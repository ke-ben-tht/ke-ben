package com.keben.app

import androidx.compose.ui.geometry.Rect
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.qrcode.QRCodeReader
import com.google.zxing.qrcode.QRCodeWriter
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.core.networking.CaseSseParser
import com.keben.app.core.networking.FriendSseParser
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.KeystoreCorruptionException
import com.keben.app.features.friends.buildAlphaCompositedLuminanceSource
import com.keben.app.features.friends.buildQrDecodeHints
import com.keben.app.features.friends.computeCenterReticleCrop
import com.keben.app.features.friends.decodeQrFromLuminanceSource
import com.keben.app.features.friends.unpackYuvLuminancePlane
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.file.Files
import java.util.EnumMap
import java.util.Random
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

class Wave6ParserFuzzTest {
    private lateinit var sandboxDir: File

    @Before
    fun setUp() {
        sandboxDir = Files.createTempDirectory("keben-wave6-fuzz-").toFile()
    }

    @After
    fun tearDown() {
        sandboxDir.deleteRecursively()
    }

    @Test
    fun fuzzChunkedAeadV3AndV2RoundTripsAndMutations() {
        val random = Random(0x5EED_AEAD_0001L)
        val chunkSizes = intArrayOf(1024, 2048, 4096, 65_536)

        for (iteration in 0 until 200) {
            val key = ByteArray(32).also { random.nextBytes(it) }
            val chunkSize = chunkSizes[iteration % chunkSizes.size]
            val plaintextLength = when (iteration % 10) {
                0 -> 0
                1 -> 1
                2 -> 17
                3 -> chunkSize - 1
                4 -> chunkSize
                5 -> chunkSize + 1
                6 -> chunkSize * 2 - 1
                7 -> chunkSize * 2
                8 -> chunkSize * 2 + 13
                else -> random.nextInt(chunkSize * 3 + 50)
            }
            val plaintext = ByteArray(plaintextLength).also { random.nextBytes(it) }
            val useV3 = (iteration and 1) == 0
            val associatedData = if (useV3) {
                "KBNV3:item:uuid-$iteration".toByteArray(Charsets.UTF_8)
            } else {
                ByteArray(0)
            }

            val encryptedFile = File(sandboxDir, "blob-$iteration.enc")
            val decryptedFile = File(sandboxDir, "blob-$iteration.dec")

            val sealResult = AesGcmCrypto.sealToFile(
                input = ByteArrayInputStream(plaintext),
                key = key,
                destination = encryptedFile,
                syncToDisk = false,
                chunkSizeBytes = chunkSize,
                associatedData = associatedData,
            )
            assertEquals(plaintextLength.toLong(), sealResult.byteCount)
            assertEquals(AesGcmCrypto.sha256Hex(plaintext), sealResult.sha256Hex)
            assertEquals(plaintextLength.toLong(), AesGcmCrypto.estimatePlaintextByteSize(encryptedFile))

            val encryptedBytes = encryptedFile.readBytes()
            val openedFromBytes = AesGcmCrypto.open(
                combined = encryptedBytes,
                key = key,
                associatedData = associatedData,
            )
            assertArrayEquals(plaintext, openedFromBytes)

            val openedFileBytes = AesGcmCrypto.openFileToBytes(
                source = encryptedFile,
                key = key,
                associatedData = associatedData,
            )
            assertArrayEquals(plaintext, openedFileBytes)

            AesGcmCrypto.openToFile(
                source = encryptedFile,
                key = key,
                destination = decryptedFile,
                associatedData = associatedData,
                expectedSha256Hex = sealResult.sha256Hex,
            )
            assertArrayEquals(plaintext, decryptedFile.readBytes())

            if (useV3) {
                val wrongAad = "KBNV3:item:uuid-other-$iteration".toByteArray(Charsets.UTF_8)
                assertThrowsCorruption {
                    AesGcmCrypto.open(encryptedBytes, key, associatedData = wrongAad)
                }
                assertThrowsCorruption {
                    AesGcmCrypto.open(encryptedBytes, key, associatedData = ByteArray(0))
                }
                assertThrowsCorruption {
                    AesGcmCrypto.openFileToBytes(encryptedFile, key, associatedData = wrongAad)
                }
                val failDest = File(sandboxDir, "fail-aad-$iteration.dec")
                assertThrowsCorruption {
                    AesGcmCrypto.openToFile(encryptedFile, key, failDest, associatedData = wrongAad)
                }
                assertFalse(failDest.exists())
            }

            val bitFlipped = encryptedBytes.copyOf()
            val flipPosition = random.nextInt(bitFlipped.size)
            val flipBit = 1 shl random.nextInt(8)
            bitFlipped[flipPosition] = (bitFlipped[flipPosition].toInt() xor flipBit).toByte()
            val mutatedFile = File(sandboxDir, "mut-$iteration.enc")
            mutatedFile.writeBytes(bitFlipped)
            assertThrowsCorruption {
                AesGcmCrypto.open(bitFlipped, key, associatedData = associatedData)
            }
            assertThrowsCorruption {
                AesGcmCrypto.openFileToBytes(mutatedFile, key, associatedData = associatedData)
            }
            val mutDest = File(sandboxDir, "mut-$iteration.dec")
            assertThrowsCorruption {
                AesGcmCrypto.openToFile(mutatedFile, key, mutDest, associatedData = associatedData)
            }
            assertFalse(mutDest.exists())

            val withTrailingByte = encryptedBytes + byteArrayOf(0x42)
            mutatedFile.writeBytes(withTrailingByte)
            assertThrowsCorruption {
                AesGcmCrypto.open(withTrailingByte, key, associatedData = associatedData)
            }
            assertThrowsCorruption {
                AesGcmCrypto.openFileToBytes(mutatedFile, key, associatedData = associatedData)
            }

            if (encryptedBytes.size > AesGcmCrypto.CHUNKED_AEAD_HEADER_SIZE_BYTES + 1) {
                val truncated = encryptedBytes.copyOf(encryptedBytes.size - 1)
                mutatedFile.writeBytes(truncated)
                assertThrowsCorruption {
                    AesGcmCrypto.open(truncated, key, associatedData = associatedData)
                }
                assertThrowsCorruption {
                    AesGcmCrypto.openFileToBytes(mutatedFile, key, associatedData = associatedData)
                }
            }

            val chunkFrameSize = chunkSize + 16
            if (plaintextLength > chunkSize * 2) {
                val headerSize = AesGcmCrypto.CHUNKED_AEAD_HEADER_SIZE_BYTES
                val swapped = encryptedBytes.copyOf()
                val firstChunk = swapped.copyOfRange(headerSize, headerSize + chunkFrameSize)
                val secondChunk = swapped.copyOfRange(headerSize + chunkFrameSize, headerSize + chunkFrameSize * 2)
                System.arraycopy(secondChunk, 0, swapped, headerSize, chunkFrameSize)
                System.arraycopy(firstChunk, 0, swapped, headerSize + chunkFrameSize, chunkFrameSize)
                mutatedFile.writeBytes(swapped)
                assertThrowsCorruption {
                    AesGcmCrypto.open(swapped, key, associatedData = associatedData)
                }
                assertThrowsCorruption {
                    AesGcmCrypto.openFileToBytes(mutatedFile, key, associatedData = associatedData)
                }

                val duplicated = ByteArray(encryptedBytes.size + chunkFrameSize)
                System.arraycopy(encryptedBytes, 0, duplicated, 0, encryptedBytes.size)
                System.arraycopy(firstChunk, 0, duplicated, encryptedBytes.size, chunkFrameSize)
                mutatedFile.writeBytes(duplicated)
                assertThrowsCorruption {
                    AesGcmCrypto.open(duplicated, key, associatedData = associatedData)
                }
                assertThrowsCorruption {
                    AesGcmCrypto.openFileToBytes(mutatedFile, key, associatedData = associatedData)
                }
            }

            encryptedFile.delete()
            decryptedFile.delete()
            mutatedFile.delete()
            val leftoverTmpFiles = sandboxDir.listFiles { file -> file.name.endsWith(".tmp") }.orEmpty()
            assertEquals("No leftover .tmp files allowed after iteration $iteration", 0, leftoverTmpFiles.size)
        }
    }

    @Test
    fun fuzzSingleShotV3AndCorruptedChunkHeaders() {
        val random = Random(0x5EED_AEAD_0002L)
        val key = ByteArray(32).also { random.nextBytes(it) }

        for (iteration in 0 until 100) {
            val plaintext = ByteArray(random.nextInt(512)).also { random.nextBytes(it) }
            val aad = "KBNV3:manifest:$iteration".toByteArray(Charsets.UTF_8)
            val sealed = AesGcmCrypto.seal(plaintext, key, associatedData = aad)
            assertArrayEquals(plaintext, AesGcmCrypto.open(sealed, key, associatedData = aad))

            assertThrowsCorruption {
                AesGcmCrypto.open(sealed, key, associatedData = ByteArray(0))
            }
            assertThrowsCorruption {
                AesGcmCrypto.open(sealed, key, associatedData = "KBNV3:manifest:wrong".toByteArray(Charsets.UTF_8))
            }
            val flipped = sealed.copyOf()
            flipped[random.nextInt(flipped.size)] = (flipped[random.nextInt(flipped.size)].toInt() xor 0xFF).toByte()
            if (!flipped.contentEquals(sealed)) {
                assertThrowsCorruption {
                    AesGcmCrypto.open(flipped, key, associatedData = aad)
                }
            }
        }

        val badChunkSizes = intArrayOf(0, -1, 1023, 1_048_577, Int.MAX_VALUE, Int.MIN_VALUE)
        val magics = arrayOf("KBNV2GCM", "KBNV3GCM")
        val corruptFile = File(sandboxDir, "bad-header.enc")
        for (magicText in magics) {
            val magicBytes = magicText.toByteArray(Charsets.US_ASCII)
            for (badChunkSize in badChunkSizes) {
                val header = ByteBuffer.allocate(AesGcmCrypto.CHUNKED_AEAD_HEADER_SIZE_BYTES + 32)
                    .order(ByteOrder.BIG_ENDIAN)
                header.put(magicBytes)
                header.putInt(badChunkSize)
                header.put(ByteArray(12) { 0x11 })
                header.put(ByteArray(32) { 0x22 })
                val payload = header.array()
                corruptFile.writeBytes(payload)

                assertNull(AesGcmCrypto.estimatePlaintextByteSize(corruptFile))
                assertThrowsCorruption {
                    AesGcmCrypto.open(payload, key, associatedData = "KBNV3:item:x".toByteArray(Charsets.UTF_8))
                }
                assertThrowsCorruption {
                    AesGcmCrypto.openFileToBytes(
                        corruptFile,
                        key,
                        associatedData = "KBNV3:item:x".toByteArray(Charsets.UTF_8),
                    )
                }
            }
        }

        val truncatedHeader = "KBNV3GCM".toByteArray(Charsets.US_ASCII) + ByteArray(10)
        corruptFile.writeBytes(truncatedHeader)
        assertNull(AesGcmCrypto.estimatePlaintextByteSize(corruptFile))
        assertThrowsCorruption {
            AesGcmCrypto.open(truncatedHeader, key, associatedData = "KBNV3:item:x".toByteArray(Charsets.UTF_8))
        }
        assertThrowsCorruption {
            AesGcmCrypto.openFileToBytes(
                corruptFile,
                key,
                associatedData = "KBNV3:item:x".toByteArray(Charsets.UTF_8),
            )
        }
    }

    @Test
    fun fuzzJpegExifOrientationByteArrayMatchesStreamAndNeverThrows() {
        val random = Random(0x5EED_E003L)
        val edgeSegmentLengths = intArrayOf(0, 1, 2, 3, 13, 14, 15, 256, 65_535)

        for (orientation in 1..8) {
            for (littleEndian in booleanArrayOf(true, false)) {
                val jpeg = buildMinimalJpegWithExif(
                    orientation = orientation,
                    littleEndian = littleEndian,
                    includeGpsMarker = true,
                )
                assertEquals(orientation, MediaBitmapSupport.readJpegExifOrientation(jpeg))
                assertEquals(
                    orientation,
                    MediaBitmapSupport.readJpegExifOrientation(ByteArrayInputStream(jpeg)),
                )
            }
        }

        for (iteration in 0 until 400) {
            val mutatedBytes = when (iteration % 5) {
                0 -> {
                    val segLen = edgeSegmentLengths[random.nextInt(edgeSegmentLengths.size)]
                    val out = ByteArrayOutputStream()
                    out.write(0xFF)
                    out.write(0xD8)
                    out.write(0xFF)
                    out.write(0xE1)
                    out.write((segLen ushr 8) and 0xFF)
                    out.write(segLen and 0xFF)
                    val bodyLen = random.nextInt(64)
                    val body = ByteArray(bodyLen).also { random.nextBytes(it) }
                    out.write(body)
                    out.toByteArray()
                }
                1 -> {
                    val littleEndian = random.nextBoolean()
                    val tiff = ByteArrayOutputStream()
                    tiff.write("Exif\u0000\u0000".toByteArray(Charsets.US_ASCII))
                    tiff.write(if (littleEndian) byteArrayOf(0x49, 0x49) else byteArrayOf(0x4D, 0x4D))
                    writeU16(tiff, 42, littleEndian)
                    val ifdOffset = when (iteration % 3) {
                        0 -> -1
                        1 -> 0x7FFF_FFFF
                        else -> random.nextInt(128)
                    }
                    writeU32(tiff, ifdOffset, littleEndian)
                    writeU16(tiff, 65_535, littleEndian)
                    val extra = ByteArray(random.nextInt(48)).also { random.nextBytes(it) }
                    tiff.write(extra)
                    wrapJpegSegment(0xE1, tiff.toByteArray())
                }
                2 -> {
                    val base = buildMinimalJpegWithExif(
                        orientation = 1 + random.nextInt(8),
                        littleEndian = random.nextBoolean(),
                        includeGpsMarker = false,
                    )
                    val mutations = 1 + random.nextInt(6)
                    for (step in 0 until mutations) {
                        val pos = random.nextInt(base.size)
                        base[pos] = random.nextInt(256).toByte()
                    }
                    base
                }
                3 -> {
                    val length = random.nextInt(256)
                    ByteArray(length).also { random.nextBytes(it) }
                }
                else -> {
                    val validPrefix = buildMinimalJpegWithExif(
                        orientation = 6,
                        littleEndian = true,
                        includeGpsMarker = true,
                    )
                    validPrefix.copyOf(random.nextInt(validPrefix.size + 1))
                }
            }

            val fromArray = MediaBitmapSupport.readJpegExifOrientation(mutatedBytes)
            val fromStream = MediaBitmapSupport.readJpegExifOrientation(ByteArrayInputStream(mutatedBytes))
            assertTrue("Orientation out of range: $fromArray", fromArray in 1..8)
            assertEquals("Array and Stream EXIF orientation mismatch at iteration $iteration", fromArray, fromStream)
        }
    }

    @Test
    fun fuzzDetectMimeFromMagicBytesAndImageMetadataStrippers() {
        val random = Random(0x5EED_E004L)

        assertEquals("image/jpeg", MediaBitmapSupport.detectMimeFromMagicBytes(byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte())))
        assertEquals(
            "image/png",
            MediaBitmapSupport.detectMimeFromMagicBytes(
                byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D),
            ),
        )
        assertEquals(
            "image/webp",
            MediaBitmapSupport.detectMimeFromMagicBytes("RIFF\u0020\u0000\u0000\u0000WEBPVP8 ".toByteArray(Charsets.ISO_8859_1)),
        )
        assertEquals(
            "image/gif",
            MediaBitmapSupport.detectMimeFromMagicBytes("GIF89a\u0001\u0000\u0001\u0000".toByteArray(Charsets.ISO_8859_1)),
        )
        assertEquals(
            "video/mp4",
            MediaBitmapSupport.detectMimeFromMagicBytes("\u0000\u0000\u0000\u0018ftypisom\u0000\u0000\u0002\u0000".toByteArray(Charsets.ISO_8859_1)),
        )
        assertEquals(
            "image/heic",
            MediaBitmapSupport.detectMimeFromMagicBytes("\u0000\u0000\u0000\u0018ftypheic\u0000\u0000\u0000\u0000".toByteArray(Charsets.ISO_8859_1)),
        )
        assertEquals(
            "video/webm",
            MediaBitmapSupport.detectMimeFromMagicBytes(
                byteArrayOf(0x1A, 0x45, 0xDF.toByte(), 0xA3.toByte()) + "webm".toByteArray(Charsets.US_ASCII),
            ),
        )

        val jpegWithGpsAndCom = buildMinimalJpegWithExif(
            orientation = 1,
            littleEndian = true,
            includeGpsMarker = true,
            commentText = "SECRET_COMMENT_DATA",
            trailingGarbage = "TRAILING_SECRET".toByteArray(Charsets.US_ASCII),
        )
        val strippedJpeg = MediaBitmapSupport.stripJpegMetadata(jpegWithGpsAndCom, requireOrientationOne = true)
        assertNotNull(strippedJpeg)
        val strippedJpegText = String(requireNotNull(strippedJpeg), Charsets.ISO_8859_1)
        assertFalse(strippedJpegText.contains("Exif"))
        assertFalse(strippedJpegText.contains("GPS_LAT_SECRET"))
        assertFalse(strippedJpegText.contains("SECRET_COMMENT_DATA"))
        assertFalse(strippedJpegText.contains("TRAILING_SECRET"))
        assertEquals(0xFF.toByte(), strippedJpeg[0])
        assertEquals(0xD8.toByte(), strippedJpeg[1])
        assertEquals(0xFF.toByte(), strippedJpeg[strippedJpeg.size - 2])
        assertEquals(0xD9.toByte(), strippedJpeg[strippedJpeg.size - 1])

        val rotatedJpeg = buildMinimalJpegWithExif(orientation = 6, littleEndian = true, includeGpsMarker = true)
        assertNull(MediaBitmapSupport.stripJpegMetadata(rotatedJpeg, requireOrientationOne = true))
        assertNotNull(MediaBitmapSupport.stripJpegMetadata(rotatedJpeg, requireOrientationOne = false))

        val pngWithMetadata = buildMinimalPngWithMetadata()
        val strippedPng = MediaBitmapSupport.stripPngMetadata(pngWithMetadata)
        assertNotNull(strippedPng)
        val strippedPngText = String(requireNotNull(strippedPng), Charsets.ISO_8859_1)
        assertTrue(strippedPngText.contains("IHDR"))
        assertTrue(strippedPngText.contains("IDAT"))
        assertTrue(strippedPngText.contains("IEND"))
        assertFalse(strippedPngText.contains("eXIf"))
        assertFalse(strippedPngText.contains("tEXt"))
        assertFalse(strippedPngText.contains("iTXt"))
        assertFalse(strippedPngText.contains("GPS_PNG_SECRET"))

        val webpWithMetadata = buildMinimalWebpWithExifAndXmp()
        val strippedWebp = MediaBitmapSupport.stripWebpMetadata(webpWithMetadata)
        assertNotNull(strippedWebp)
        val strippedWebpBytes = requireNotNull(strippedWebp)
        val strippedWebpText = String(strippedWebpBytes, Charsets.ISO_8859_1)
        assertFalse(strippedWebpText.contains("EXIF"))
        assertFalse(strippedWebpText.contains("XMP "))
        assertFalse(strippedWebpText.contains("WEBP_GPS_SECRET"))
        val vp8xFlags = strippedWebpBytes[20].toInt() and 0xFF
        assertEquals(0, vp8xFlags and 0x0C)
        val riffPayloadLength = ByteBuffer.wrap(strippedWebpBytes, 4, 4).order(ByteOrder.LITTLE_ENDIAN).int
        assertEquals(strippedWebpBytes.size - 8, riffPayloadLength)

        val gifWithCommentsAndXmp = buildMinimalAnimatedGifWithMetadata()
        assertTrue(MediaBitmapSupport.isAnimatedGif(gifWithCommentsAndXmp))
        val strippedGif = MediaBitmapSupport.stripGifMetadata(gifWithCommentsAndXmp)
        assertNotNull(strippedGif)
        val strippedGifText = String(requireNotNull(strippedGif), Charsets.ISO_8859_1)
        assertTrue(strippedGifText.contains("NETSCAPE2.0"))
        assertFalse(strippedGifText.contains("GIF_SECRET_COMMENT"))
        assertFalse(strippedGifText.contains("XMP DataXMP"))
        assertFalse(strippedGifText.contains("GIF_XMP_SECRET"))

        val craftedPrefixes = arrayOf(
            byteArrayOf(0x00, 0x00, 0x00, 0x18, 'f'.code.toByte(), 't'.code.toByte(), 'y'.code.toByte(), 'p'.code.toByte()),
            "RIFF".toByteArray(Charsets.US_ASCII),
            byteArrayOf(0x1A, 0x45, 0xDF.toByte(), 0xA3.toByte()),
            byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte()),
            byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A),
            "GIF89a".toByteArray(Charsets.US_ASCII),
        )
        for (iteration in 0 until 250) {
            val prefix = craftedPrefixes[iteration % craftedPrefixes.size]
            val tail = ByteArray(random.nextInt(96)).also { random.nextBytes(it) }
            val sample = if (iteration % 7 == 0) tail else prefix + tail
            MediaBitmapSupport.detectMimeFromMagicBytes(sample)
            MediaBitmapSupport.stripImageMetadata(sample)
            MediaBitmapSupport.isAnimatedGif(sample)
        }
    }

    @Test
    fun fuzzFriendAndCaseSseParsersAcrossArbitraryChunkSplitsAndOverflow() {
        val random = Random(0x5EED_E005L)
        val friendStreamPayload = buildString {
            append('\uFEFF')
            append("id: evt-1\r\n")
            append("event: friend_message\r\n")
            append("data: {\"type\":\"friend_message\",\"friendship_id\":\"f-1\",\"message_id\":\"m-1\",\"body\":\"Xin chào bạn nhé\"}\r\n\r\n")
            append("id: bad\u0000id\n")
            append("data: {\"type\":\"typing\",\"friendship_id\":\"f-1\",\"user_id\":\"u-2\"}\n\n")
            append("id: evt-bad-json\r")
            append("data: {not-valid-json\r\r")
            append(": keep-alive comment\n")
            append("id: evt-2\n")
            append("data: {\"type\":\"friend_request\",\"friendship_id\":\"f-2\"}\n\n")
        }.toByteArray(Charsets.UTF_8)

        val baselineFriendParser = FriendSseParser()
        val baselineFriendFrames = baselineFriendParser.feed(friendStreamPayload).toMutableList()
        baselineFriendParser.flush()?.let { baselineFriendFrames.add(it) }
        assertEquals(3, baselineFriendFrames.size)
        assertEquals("evt-1", baselineFriendFrames[0].eventId)
        assertEquals("evt-1", baselineFriendFrames[1].eventId)
        assertEquals("evt-2", baselineFriendFrames[2].eventId)
        assertEquals("evt-2", baselineFriendParser.lastEventId)

        val singleByteFriendParser = FriendSseParser()
        val singleByteFriendFrames = mutableListOf<com.keben.app.core.networking.FriendSseFrame>()
        for (byteIndex in friendStreamPayload.indices) {
            singleByteFriendFrames.addAll(singleByteFriendParser.feed(friendStreamPayload, byteIndex, 1))
        }
        singleByteFriendParser.flush()?.let { singleByteFriendFrames.add(it) }
        assertEquals(baselineFriendFrames, singleByteFriendFrames)
        assertEquals(baselineFriendParser.lastEventId, singleByteFriendParser.lastEventId)

        for (iteration in 0 until 150) {
            val chunkedParser = FriendSseParser()
            val chunkedFrames = mutableListOf<com.keben.app.core.networking.FriendSseFrame>()
            var offset = 0
            while (offset < friendStreamPayload.size) {
                val step = 1 + random.nextInt(19)
                val length = minOf(step, friendStreamPayload.size - offset)
                chunkedFrames.addAll(chunkedParser.feed(friendStreamPayload, offset, length))
                offset += length
            }
            chunkedParser.flush()?.let { chunkedFrames.add(it) }
            assertEquals("Friend SSE mismatch on iteration $iteration", baselineFriendFrames, chunkedFrames)
            assertEquals(baselineFriendParser.lastEventId, chunkedParser.lastEventId)
        }

        val oversizedPayload = buildString {
            append("id: evt-overflow\n")
            append("data: ")
            repeat(FriendSseParser.maxEventDataBytes + 2048) { append('A') }
            append("\n\n")
            append("id: evt-recovered\n")
            append("data: {\"type\":\"friend_request\",\"friendship_id\":\"f-recovered\"}\n\n")
        }.toByteArray(Charsets.UTF_8)
        val overflowParser = FriendSseParser(initialLastEventId = "evt-prev")
        val recoveredFrames = overflowParser.feed(oversizedPayload)
        assertEquals(1, recoveredFrames.size)
        assertEquals("evt-recovered", recoveredFrames[0].eventId)
        assertEquals("evt-recovered", overflowParser.lastEventId)

        val caseStreamPayload = buildString {
            append('\uFEFF')
            append("id: case-evt-1\r\n")
            append("event:  case_updated \r\n")
            append("data: {\"type\":\"case_updated\",\"case_id\":\"c-1\",\"school_id\":\"s-1\"}\r\n\r\n")
            append("id: case-bad-json\n")
            append("data: {\"broken\":\n\n")
            append("id: case-evt-2\n")
            append("data: {\"type\":\"case_message\",\"case_id\":\"c-1\"}\n\n")
        }.toByteArray(Charsets.UTF_8)

        val baselineCaseParser = CaseSseParser()
        val baselineCaseFrames = baselineCaseParser.feed(caseStreamPayload).toMutableList()
        baselineCaseParser.flush()?.let { baselineCaseFrames.add(it) }
        assertEquals(2, baselineCaseFrames.size)
        assertEquals("case-evt-2", baselineCaseParser.lastEventId)

        val malformedOnlyCaseParser = CaseSseParser(initialLastEventId = "case-prev")
        val malformedFrames = malformedOnlyCaseParser.feed(
            "id: case-malformed\ndata: {invalid-json\n\n".toByteArray(Charsets.UTF_8),
        )
        assertTrue(malformedFrames.isEmpty())
        assertEquals("case-prev", malformedOnlyCaseParser.lastEventId)

        for (iteration in 0 until 150) {
            val chunkedCaseParser = CaseSseParser()
            val chunkedCaseFrames = mutableListOf<com.keben.app.core.networking.CaseSseFrame>()
            var offset = 0
            while (offset < caseStreamPayload.size) {
                val step = 1 + random.nextInt(17)
                val length = minOf(step, caseStreamPayload.size - offset)
                chunkedCaseFrames.addAll(chunkedCaseParser.feed(caseStreamPayload, offset, length))
                offset += length
            }
            chunkedCaseParser.flush()?.let { chunkedCaseFrames.add(it) }
            assertEquals("Case SSE mismatch on iteration $iteration", baselineCaseFrames, chunkedCaseFrames)
            assertEquals(baselineCaseParser.lastEventId, chunkedCaseParser.lastEventId)
        }
    }

    @Test
    fun fuzzYuvUnpackReticleCropQrPayloadsAndTransparentInvertedQr() {
        val random = Random(0x5EED_E006L)
        val rotations = intArrayOf(0, 90, 180, 270)
        var scratch = ByteArray(0)

        for (iteration in 0 until 300) {
            val width = 64 + random.nextInt(640)
            val height = 64 + random.nextInt(480)
            val pixelStride = 1 + random.nextInt(4)
            val minRowStride = (width - 1) * pixelStride + 1
            val rowStride = minRowStride + random.nextInt(32)
            val totalBufferSize = (height - 1) * rowStride + minRowStride + random.nextInt(16)
            val rawPlane = ByteArray(totalBufferSize).also { random.nextBytes(it) }

            val unpacked = unpackYuvLuminancePlane(
                buffer = ByteBuffer.wrap(rawPlane),
                width = width,
                height = height,
                rowStride = rowStride,
                pixelStride = pixelStride,
                scratch = scratch,
            )
            assertNotNull("Expected valid unpack at iteration $iteration", unpacked)
            val yBytes = requireNotNull(unpacked)
            scratch = yBytes
            assertTrue(yBytes.size >= width * height)
            assertEquals(rawPlane[0], yBytes[0])
            val lastSourceIndex = (height - 1) * rowStride + (width - 1) * pixelStride
            assertEquals(rawPlane[lastSourceIndex], yBytes[width * height - 1])

            val previewWidth = 200f + random.nextFloat() * 1400f
            val previewHeight = 200f + random.nextFloat() * 2400f
            val previewBounds = Rect(0f, 0f, previewWidth, previewHeight)
            val roiLeft = random.nextFloat() * previewWidth * 0.6f
            val roiTop = random.nextFloat() * previewHeight * 0.6f
            val roiRight = (roiLeft + 40f + random.nextFloat() * (previewWidth - roiLeft)).coerceAtMost(previewWidth)
            val roiBottom = (roiTop + 40f + random.nextFloat() * (previewHeight - roiTop)).coerceAtMost(previewHeight)
            val roiRect = Rect(roiLeft, roiTop, roiRight, roiBottom)
            val rotation = rotations[random.nextInt(rotations.size)]

            val crop = computeCenterReticleCrop(
                imageWidth = width,
                imageHeight = height,
                rotationDegrees = rotation,
                roiRect = roiRect,
                previewBounds = previewBounds,
            )
            if (crop != null) {
                assertTrue(crop.left >= 0)
                assertTrue(crop.top >= 0)
                assertTrue(crop.width > 0)
                assertTrue(crop.height > 0)
                assertTrue(crop.left + crop.width <= width)
                assertTrue(crop.top + crop.height <= height)
                val source = PlanarYUVLuminanceSource(
                    yBytes,
                    width,
                    height,
                    crop.left,
                    crop.top,
                    crop.width,
                    crop.height,
                    false,
                )
                assertEquals(crop.width, source.width)
                assertEquals(crop.height, source.height)
            }
        }

        val tallPreviewBounds = Rect(0f, 0f, 1080f, 2400f)
        val centerRoi = Rect(270f, 930f, 810f, 1470f)
        val fillCenterCrop = computeCenterReticleCrop(
            imageWidth = 1280,
            imageHeight = 960,
            rotationDegrees = 90,
            roiRect = centerRoi,
            previewBounds = tallPreviewBounds,
        )
        assertNotNull(fillCenterCrop)
        val resolvedCrop = requireNotNull(fillCenterCrop)
        assertTrue(resolvedCrop.width in 270..310)
        assertTrue(resolvedCrop.height in 270..310)

        val expectedPayload = "keben://friend/AB12CD34"
        val qrSize = 240
        val hints = EnumMap<EncodeHintType, Any>(EncodeHintType::class.java).apply {
            this[EncodeHintType.MARGIN] = 4
        }
        val bitMatrix = QRCodeWriter().encode(expectedPayload, BarcodeFormat.QR_CODE, qrSize, qrSize, hints)

        val transparentBgPixels = IntArray(qrSize * qrSize)
        val invertedDarkPixels = IntArray(qrSize * qrSize)
        for (row in 0 until qrSize) {
            for (column in 0 until qrSize) {
                val isDarkModule = bitMatrix[column, row]
                val index = row * qrSize + column
                transparentBgPixels[index] = if (isDarkModule) 0xFF000000.toInt() else 0x00000000
                invertedDarkPixels[index] = if (isDarkModule) 0xFFFFFFFF.toInt() else 0xFF000000.toInt()
            }
        }

        val reader = QRCodeReader()
        val decodeHints = buildQrDecodeHints()

        val transparentSource = buildAlphaCompositedLuminanceSource(transparentBgPixels, qrSize, qrSize)
        val decodedTransparent = decodeQrFromLuminanceSource(
            reader = reader,
            hints = decodeHints,
            source = transparentSource,
            tryInverted = false,
        )
        assertEquals(expectedPayload, decodedTransparent)
        assertEquals("AB12CD34", FriendCodeParser.parseQrPayload(requireNotNull(decodedTransparent)))

        val invertedSource = buildAlphaCompositedLuminanceSource(invertedDarkPixels, qrSize, qrSize)
        val decodedWithoutInvert = decodeQrFromLuminanceSource(
            reader = reader,
            hints = decodeHints,
            source = invertedSource,
            tryInverted = false,
        )
        assertNull(decodedWithoutInvert)
        val decodedWithInvert = decodeQrFromLuminanceSource(
            reader = reader,
            hints = decodeHints,
            source = invertedSource,
            tryInverted = true,
        )
        assertEquals(expectedPayload, decodedWithInvert)

        val alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_/:.?# \t\n\u0000"
        for (iteration in 0 until 300) {
            val length = random.nextInt(48)
            val candidate = buildString(length) {
                if (iteration % 4 == 0) {
                    append("keben://friend/")
                } else if (iteration % 4 == 1) {
                    append("FR-")
                }
                for (index in 0 until length) {
                    append(alphabet[random.nextInt(alphabet.length)])
                }
            }
            val parsed = FriendCodeParser.parseQrPayload(candidate)
            if (parsed != null) {
                assertTrue(parsed.length in 2..32)
                assertEquals(parsed.uppercase(java.util.Locale.ROOT), parsed)
            }
        }
    }

    private fun assertThrowsCorruption(block: () -> Unit) {
        try {
            block()
            fail("Expected KeystoreCorruptionException")
        } catch (_: KeystoreCorruptionException) {
        }
    }

    private fun buildMinimalJpegWithExif(
        orientation: Int,
        littleEndian: Boolean,
        includeGpsMarker: Boolean,
        commentText: String? = null,
        trailingGarbage: ByteArray = ByteArray(0),
    ): ByteArray {
        val out = ByteArrayOutputStream()
        out.write(0xFF)
        out.write(0xD8)

        val exifPayload = ByteArrayOutputStream()
        exifPayload.write("Exif\u0000\u0000".toByteArray(Charsets.US_ASCII))
        exifPayload.write(if (littleEndian) byteArrayOf(0x49, 0x49) else byteArrayOf(0x4D, 0x4D))
        writeU16(exifPayload, 42, littleEndian)
        writeU32(exifPayload, 8, littleEndian)
        writeU16(exifPayload, 1, littleEndian)
        writeU16(exifPayload, 0x0112, littleEndian)
        writeU16(exifPayload, 3, littleEndian)
        writeU32(exifPayload, 1, littleEndian)
        writeU16(exifPayload, orientation, littleEndian)
        writeU16(exifPayload, 0, littleEndian)
        writeU32(exifPayload, 0, littleEndian)
        if (includeGpsMarker) {
            exifPayload.write("GPS_LAT_SECRET_10.762622".toByteArray(Charsets.US_ASCII))
        }
        writeJpegSegment(out, 0xE1, exifPayload.toByteArray())

        if (commentText != null) {
            writeJpegSegment(out, 0xFE, commentText.toByteArray(Charsets.UTF_8))
        }

        val sof0 = byteArrayOf(8, 0, 1, 0, 1, 1, 1, 0x11, 0)
        writeJpegSegment(out, 0xC0, sof0)

        val sosHeader = byteArrayOf(1, 1, 0, 0, 63, 0)
        writeJpegSegment(out, 0xDA, sosHeader)
        out.write(byteArrayOf(0x7F, 0x00, 0x3F))
        out.write(0xFF)
        out.write(0xD9)
        if (trailingGarbage.isNotEmpty()) {
            out.write(trailingGarbage)
        }
        return out.toByteArray()
    }

    private fun wrapJpegSegment(marker: Int, payload: ByteArray): ByteArray {
        val out = ByteArrayOutputStream()
        out.write(0xFF)
        out.write(0xD8)
        writeJpegSegment(out, marker, payload)
        out.write(0xFF)
        out.write(0xD9)
        return out.toByteArray()
    }

    private fun writeJpegSegment(out: ByteArrayOutputStream, marker: Int, payload: ByteArray) {
        out.write(0xFF)
        out.write(marker)
        val length = payload.size + 2
        out.write((length ushr 8) and 0xFF)
        out.write(length and 0xFF)
        out.write(payload)
    }

    private fun writeU16(out: ByteArrayOutputStream, value: Int, littleEndian: Boolean) {
        if (littleEndian) {
            out.write(value and 0xFF)
            out.write((value ushr 8) and 0xFF)
        } else {
            out.write((value ushr 8) and 0xFF)
            out.write(value and 0xFF)
        }
    }

    private fun writeU32(out: ByteArrayOutputStream, value: Int, littleEndian: Boolean) {
        if (littleEndian) {
            out.write(value and 0xFF)
            out.write((value ushr 8) and 0xFF)
            out.write((value ushr 16) and 0xFF)
            out.write((value ushr 24) and 0xFF)
        } else {
            out.write((value ushr 24) and 0xFF)
            out.write((value ushr 16) and 0xFF)
            out.write((value ushr 8) and 0xFF)
            out.write(value and 0xFF)
        }
    }

    private fun buildMinimalPngWithMetadata(): ByteArray {
        val out = ByteArrayOutputStream()
        out.write(byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A))
        writePngChunk(out, "IHDR", ByteArray(13) { 0x01 })
        writePngChunk(out, "eXIf", "GPS_PNG_SECRET".toByteArray(Charsets.US_ASCII))
        writePngChunk(out, "tEXt", "Author\u0000SecretStudent".toByteArray(Charsets.US_ASCII))
        writePngChunk(out, "iTXt", "Comment\u0000\u0000\u0000\u0000\u0000Private".toByteArray(Charsets.US_ASCII))
        writePngChunk(out, "IDAT", byteArrayOf(0x78, 0x9C.toByte(), 0x63, 0x00, 0x00, 0x00, 0x02, 0x00, 0x01))
        writePngChunk(out, "IEND", ByteArray(0))
        return out.toByteArray()
    }

    private fun writePngChunk(out: ByteArrayOutputStream, type: String, payload: ByteArray) {
        val lengthBytes = ByteBuffer.allocate(4).order(ByteOrder.BIG_ENDIAN).putInt(payload.size).array()
        out.write(lengthBytes)
        out.write(type.toByteArray(Charsets.US_ASCII))
        out.write(payload)
        out.write(byteArrayOf(0x00, 0x00, 0x00, 0x00))
    }

    private fun buildMinimalWebpWithExifAndXmp(): ByteArray {
        val body = ByteArrayOutputStream()
        body.write("WEBP".toByteArray(Charsets.US_ASCII))
        val vp8xPayload = ByteArray(10)
        vp8xPayload[0] = 0x1E.toByte()
        writeRiffChunk(body, "VP8X", vp8xPayload)
        writeRiffChunk(body, "VP8 ", byteArrayOf(0x10, 0x20, 0x30, 0x40))
        writeRiffChunk(body, "EXIF", "WEBP_GPS_SECRET".toByteArray(Charsets.US_ASCII))
        writeRiffChunk(body, "XMP ", "<xmp>SECRET</xmp>".toByteArray(Charsets.US_ASCII))
        val bodyBytes = body.toByteArray()

        val riff = ByteArrayOutputStream()
        riff.write("RIFF".toByteArray(Charsets.US_ASCII))
        riff.write(ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(bodyBytes.size).array())
        riff.write(bodyBytes)
        return riff.toByteArray()
    }

    private fun writeRiffChunk(out: ByteArrayOutputStream, fourCc: String, payload: ByteArray) {
        out.write(fourCc.toByteArray(Charsets.US_ASCII))
        out.write(ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(payload.size).array())
        out.write(payload)
        if ((payload.size and 1) == 1) {
            out.write(0)
        }
    }

    private fun buildMinimalAnimatedGifWithMetadata(): ByteArray {
        val out = ByteArrayOutputStream()
        out.write("GIF89a".toByteArray(Charsets.US_ASCII))
        out.write(byteArrayOf(0x01, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00))

        out.write(byteArrayOf(0x21, 0xFF.toByte(), 0x0B))
        out.write("NETSCAPE2.0".toByteArray(Charsets.US_ASCII))
        out.write(byteArrayOf(0x03, 0x01, 0x00, 0x00, 0x00))

        out.write(byteArrayOf(0x21, 0xFE.toByte()))
        val commentBytes = "GIF_SECRET_COMMENT".toByteArray(Charsets.US_ASCII)
        out.write(commentBytes.size)
        out.write(commentBytes)
        out.write(0x00)

        out.write(byteArrayOf(0x21, 0xFF.toByte(), 0x0B))
        out.write("XMP DataXMP".toByteArray(Charsets.US_ASCII))
        val xmpBytes = "GIF_XMP_SECRET".toByteArray(Charsets.US_ASCII)
        out.write(xmpBytes.size)
        out.write(xmpBytes)
        out.write(0x00)

        repeat(2) {
            out.write(byteArrayOf(0x2C, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00))
            out.write(byteArrayOf(0x02, 0x02, 0x4C, 0x01, 0x00))
        }
        out.write(0x3B)
        return out.toByteArray()
    }
}
