package com.keben.app.core.media

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Build
import androidx.core.graphics.createBitmap
import androidx.core.graphics.scale
import com.keben.app.core.security.ZeroableByteArrayOutputStream
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.InputStream
import java.nio.ByteBuffer
import java.util.Arrays
import java.util.Locale
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException

data class DecodedBitmapResult(
    val bitmap: Bitmap,
    val mimeType: String?,
)

data class ProgressiveJpegResult(
    val jpegBytes: ByteArray?,
    val previewBitmap: Bitmap?,
)

data class SanitizedUploadImage(
    val bytes: ByteArray,
    val mimeType: String,
    val filename: String,
    val sha256Hex: String,
    val previewBitmap: Bitmap? = null,
)

object MediaBitmapSupport {
    const val HEADER_SNIFF_BYTES: Int = 64
    const val DEFAULT_MAX_TRANSCODE_DIMENSION: Int = 2048
    const val MAX_DECODE_DIMENSION: Int = 16_384
    const val MAX_DECODE_PIXELS: Long = 64_000_000L

    private const val TRANSCODE_BUFFER_INITIAL_BYTES: Int = 256 * 1024
    private const val MAX_EXIF_SCAN_BYTES: Long = 8L * 1024L * 1024L
    private const val MAX_EXIF_SEGMENT_BYTES: Int = 256 * 1024
    private const val MAX_HEADER_PROBE_BYTES: Int = 256 * 1024

    val DEFAULT_TRANSCODE_DIMENSIONS: IntArray = intArrayOf(2048, 1600, 1280)
    val DEFAULT_TRANSCODE_QUALITIES: IntArray = intArrayOf(80, 70, 58)
    val VAULT_TRANSCODE_QUALITIES: IntArray = intArrayOf(88, 78, 66)

    private val HEIC_BRANDS: Set<String> = setOf("heic", "heix", "hevc", "hevx")
    private val HEIF_BRANDS: Set<String> = setOf("mif1", "msf1", "heif")
    private val MP4_BRANDS: Set<String> = setOf("isom", "iso2", "mp41", "mp42", "avc1")
    private val SAFE_PNG_CHUNKS: Set<String> = setOf(
        "IHDR",
        "PLTE",
        "IDAT",
        "IEND",
        "tRNS",
        "gAMA",
        "cHRM",
        "sRGB",
        "iCCP",
        "bKGD",
        "pHYs",
        "acTL",
        "fcTL",
        "fdAT",
    )
    private val ALLOWED_GIF_APPLICATION_IDS: Set<String> = setOf(
        "NETSCAPE2.0",
        "ANIMEXTS1.0",
    )

    private val HEX_DIGITS: CharArray = charArrayOf(
        '0', '1', '2', '3', '4', '5', '6', '7',
        '8', '9', 'a', 'b', 'c', 'd', 'e', 'f',
    )

    fun bytesToHex(bytes: ByteArray): String {
        val chars = CharArray(bytes.size * 2)
        for (index in bytes.indices) {
            val unsignedByte = bytes[index].toInt() and 0xFF
            chars[index * 2] = HEX_DIGITS[unsignedByte ushr 4]
            chars[index * 2 + 1] = HEX_DIGITS[unsignedByte and 0x0F]
        }
        return String(chars)
    }

    fun detectMimeFromMagicBytes(bytes: ByteArray, length: Int = bytes.size): String? {
        val effectiveLength = minOf(length, bytes.size)
        if (effectiveLength >= 8 &&
            bytes[0] == 0x89.toByte() &&
            bytes[1] == 0x50.toByte() &&
            bytes[2] == 0x4E.toByte() &&
            bytes[3] == 0x47.toByte() &&
            bytes[4] == 0x0D.toByte() &&
            bytes[5] == 0x0A.toByte() &&
            bytes[6] == 0x1A.toByte() &&
            bytes[7] == 0x0A.toByte()
        ) {
            return "image/png"
        }
        if (effectiveLength >= 3 &&
            bytes[0] == 0xFF.toByte() &&
            bytes[1] == 0xD8.toByte() &&
            bytes[2] == 0xFF.toByte()
        ) {
            return "image/jpeg"
        }
        if (effectiveLength >= 6 &&
            bytes[0] == 'G'.code.toByte() &&
            bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() &&
            bytes[3] == '8'.code.toByte() &&
            (bytes[4] == '7'.code.toByte() || bytes[4] == '9'.code.toByte()) &&
            bytes[5] == 'a'.code.toByte()
        ) {
            return "image/gif"
        }
        if (effectiveLength >= 12 &&
            bytes[0] == 'R'.code.toByte() &&
            bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() &&
            bytes[3] == 'F'.code.toByte() &&
            bytes[8] == 'W'.code.toByte() &&
            bytes[9] == 'E'.code.toByte() &&
            bytes[10] == 'B'.code.toByte() &&
            bytes[11] == 'P'.code.toByte()
        ) {
            return "image/webp"
        }
        if (effectiveLength >= 12 &&
            bytes[4] == 'f'.code.toByte() &&
            bytes[5] == 't'.code.toByte() &&
            bytes[6] == 'y'.code.toByte() &&
            bytes[7] == 'p'.code.toByte()
        ) {
            val brand = String(bytes, 8, 4, Charsets.US_ASCII)
            val normalizedBrand = brand.lowercase(Locale.ROOT)
            return when {
                normalizedBrand in HEIC_BRANDS -> "image/heic"
                normalizedBrand in HEIF_BRANDS -> "image/heif"
                brand == "qt  " -> "video/quicktime"
                brand == "M4V " || normalizedBrand == "m4v " -> "video/x-m4v"
                normalizedBrand.startsWith("3gp") || normalizedBrand.startsWith("3g2") -> "video/3gpp"
                normalizedBrand in MP4_BRANDS -> "video/mp4"
                else -> null
            }
        }
        if (effectiveLength >= 4 &&
            bytes[0] == 0x1A.toByte() &&
            bytes[1] == 0x45.toByte() &&
            bytes[2] == 0xDF.toByte() &&
            bytes[3] == 0xA3.toByte()
        ) {
            return detectEbmlVideoMime(bytes, effectiveLength)
        }
        return null
    }

    fun isWithinSafeDecodeBounds(width: Int, height: Int): Boolean {
        return isWithinSafeDecodeBounds(width.toLong(), height.toLong())
    }

    fun isWithinSafeDecodeBounds(width: Long, height: Long): Boolean {
        if (width <= 0L || height <= 0L) {
            return false
        }
        if (width > MAX_DECODE_DIMENSION.toLong() || height > MAX_DECODE_DIMENSION.toLong()) {
            return false
        }
        val pixelCount = width * height
        return pixelCount in 1L..MAX_DECODE_PIXELS
    }

    fun probeHeaderDimensions(bytes: ByteArray, length: Int = bytes.size): Pair<Long, Long>? {
        val limit = minOf(length, bytes.size)
        if (limit < 10) {
            return null
        }
        if (
            limit >= 24 &&
            bytes[0] == 0x89.toByte() &&
            bytes[1] == 0x50.toByte() &&
            bytes[2] == 0x4E.toByte() &&
            bytes[3] == 0x47.toByte() &&
            bytes[4] == 0x0D.toByte() &&
            bytes[5] == 0x0A.toByte() &&
            bytes[6] == 0x1A.toByte() &&
            bytes[7] == 0x0A.toByte() &&
            bytes[12] == 'I'.code.toByte() &&
            bytes[13] == 'H'.code.toByte() &&
            bytes[14] == 'D'.code.toByte() &&
            bytes[15] == 'R'.code.toByte()
        ) {
            val width = readBigEndianUnsignedInt(bytes, 16)
            val height = readBigEndianUnsignedInt(bytes, 20)
            return width to height
        }
        if (
            bytes[0] == 'G'.code.toByte() &&
            bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() &&
            bytes[3] == '8'.code.toByte() &&
            (bytes[4] == '7'.code.toByte() || bytes[4] == '9'.code.toByte()) &&
            bytes[5] == 'a'.code.toByte()
        ) {
            val width = readLittleEndianUnsignedShort(bytes, 6).toLong()
            val height = readLittleEndianUnsignedShort(bytes, 8).toLong()
            return width to height
        }
        if (
            limit >= 30 &&
            bytes[0] == 'R'.code.toByte() &&
            bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() &&
            bytes[3] == 'F'.code.toByte() &&
            bytes[8] == 'W'.code.toByte() &&
            bytes[9] == 'E'.code.toByte() &&
            bytes[10] == 'B'.code.toByte() &&
            bytes[11] == 'P'.code.toByte()
        ) {
            if (
                bytes[12] == 'V'.code.toByte() &&
                bytes[13] == 'P'.code.toByte() &&
                bytes[14] == '8'.code.toByte() &&
                bytes[15] == 'X'.code.toByte()
            ) {
                val widthMinusOne = readLittleEndianUnsigned24(bytes, 24)
                val heightMinusOne = readLittleEndianUnsigned24(bytes, 27)
                return (widthMinusOne + 1L) to (heightMinusOne + 1L)
            }
            if (
                bytes[12] == 'V'.code.toByte() &&
                bytes[13] == 'P'.code.toByte() &&
                bytes[14] == '8'.code.toByte() &&
                bytes[15] == ' '.code.toByte() &&
                bytes[23] == 0x9D.toByte() &&
                bytes[24] == 0x01.toByte() &&
                bytes[25] == 0x2A.toByte()
            ) {
                val width = (readLittleEndianUnsignedShort(bytes, 26) and 0x3FFF).toLong()
                val height = (readLittleEndianUnsignedShort(bytes, 28) and 0x3FFF).toLong()
                return width to height
            }
            if (
                bytes[12] == 'V'.code.toByte() &&
                bytes[13] == 'P'.code.toByte() &&
                bytes[14] == '8'.code.toByte() &&
                bytes[15] == 'L'.code.toByte() &&
                bytes[20] == 0x2F.toByte()
            ) {
                val bits = readLittleEndianUnsignedInt(bytes, 21)
                val width = (bits and 0x3FFFL) + 1L
                val height = ((bits ushr 14) and 0x3FFFL) + 1L
                return width to height
            }
        }
        if (bytes[0] == 0xFF.toByte() && bytes[1] == 0xD8.toByte()) {
            return probeJpegHeaderDimensions(bytes, minOf(limit, MAX_HEADER_PROBE_BYTES))
        }
        return null
    }

    fun hasRejectedOversizedHeaderDimensions(bytes: ByteArray, length: Int = bytes.size): Boolean {
        val dimensions = probeHeaderDimensions(bytes, length) ?: return false
        return !isWithinSafeDecodeBounds(dimensions.first, dimensions.second)
    }

    fun hasRejectedOversizedHeaderDimensions(file: File): Boolean {
        if (!file.isFile) {
            return false
        }
        val fileLength = file.length()
        if (fileLength < 10L) {
            return false
        }
        val initialLimit = minOf(fileLength, HEADER_SNIFF_BYTES.toLong()).toInt()
        val sniffHeader = ByteArray(initialLimit)
        var jpegProbeBuffer: ByteArray? = null
        return try {
            FileInputStream(file).use { stream ->
                var sniffRead = 0
                while (sniffRead < initialLimit) {
                    val chunk = stream.read(sniffHeader, sniffRead, initialLimit - sniffRead)
                    if (chunk < 0) {
                        break
                    }
                    sniffRead += chunk
                }
                if (sniffRead < 10) {
                    return false
                }
                val isJpeg = sniffHeader[0] == 0xFF.toByte() && sniffHeader[1] == 0xD8.toByte()
                val sniffDimensions = probeHeaderDimensions(sniffHeader, sniffRead)
                if (sniffDimensions != null) {
                    return !isWithinSafeDecodeBounds(sniffDimensions.first, sniffDimensions.second)
                }
                if (!isJpeg) {
                    return false
                }
                val targetLimit = minOf(fileLength, MAX_HEADER_PROBE_BYTES.toLong()).toInt()
                if (targetLimit <= sniffRead) {
                    return false
                }
                val expandedBuffer = ByteArray(targetLimit)
                jpegProbeBuffer = expandedBuffer
                System.arraycopy(sniffHeader, 0, expandedBuffer, 0, sniffRead)
                var totalRead = sniffRead
                while (totalRead < targetLimit) {
                    val chunk = stream.read(expandedBuffer, totalRead, targetLimit - totalRead)
                    if (chunk < 0) {
                        break
                    }
                    totalRead += chunk
                }
                hasRejectedOversizedHeaderDimensions(expandedBuffer, totalRead)
            }
        } catch (_: Exception) {
            false
        } finally {
            Arrays.fill(sniffHeader, 0.toByte())
            jpegProbeBuffer?.let { buffer -> Arrays.fill(buffer, 0.toByte()) }
        }
    }

    private fun probeJpegHeaderDimensions(bytes: ByteArray, limit: Int): Pair<Long, Long>? {
        var offset = 2
        while (offset + 1 < limit) {
            while (offset < limit && bytes[offset] != 0xFF.toByte()) {
                offset += 1
            }
            while (offset < limit && bytes[offset] == 0xFF.toByte()) {
                offset += 1
            }
            if (offset >= limit) {
                return null
            }
            val marker = bytes[offset].toInt() and 0xFF
            offset += 1
            if (marker == 0xD9 || marker == 0xDA) {
                return null
            }
            if (marker == 0x01 || (marker in 0xD0..0xD7)) {
                continue
            }
            if (offset + 2 > limit) {
                return null
            }
            val segmentLength = ((bytes[offset].toInt() and 0xFF) shl 8) or
                (bytes[offset + 1].toInt() and 0xFF)
            if (segmentLength < 2 || offset + segmentLength > limit) {
                return null
            }
            val isStartOfFrame = marker in 0xC0..0xC3 ||
                marker in 0xC5..0xC7 ||
                marker in 0xC9..0xCB ||
                marker in 0xCD..0xCF
            if (isStartOfFrame && segmentLength >= 7) {
                val height = (((bytes[offset + 3].toInt() and 0xFF) shl 8) or
                    (bytes[offset + 4].toInt() and 0xFF)).toLong()
                val width = (((bytes[offset + 5].toInt() and 0xFF) shl 8) or
                    (bytes[offset + 6].toInt() and 0xFF)).toLong()
                return width to height
            }
            offset += segmentLength
        }
        return null
    }

    private fun readBigEndianUnsignedInt(bytes: ByteArray, offset: Int): Long {
        return ((bytes[offset].toLong() and 0xFFL) shl 24) or
            ((bytes[offset + 1].toLong() and 0xFFL) shl 16) or
            ((bytes[offset + 2].toLong() and 0xFFL) shl 8) or
            (bytes[offset + 3].toLong() and 0xFFL)
    }

    private fun readLittleEndianUnsignedShort(bytes: ByteArray, offset: Int): Int {
        return (bytes[offset].toInt() and 0xFF) or
            ((bytes[offset + 1].toInt() and 0xFF) shl 8)
    }

    private fun readLittleEndianUnsigned24(bytes: ByteArray, offset: Int): Long {
        return (bytes[offset].toLong() and 0xFFL) or
            ((bytes[offset + 1].toLong() and 0xFFL) shl 8) or
            ((bytes[offset + 2].toLong() and 0xFFL) shl 16)
    }

    private fun readLittleEndianUnsignedInt(bytes: ByteArray, offset: Int): Long {
        return (bytes[offset].toLong() and 0xFFL) or
            ((bytes[offset + 1].toLong() and 0xFFL) shl 8) or
            ((bytes[offset + 2].toLong() and 0xFFL) shl 16) or
            ((bytes[offset + 3].toLong() and 0xFFL) shl 24)
    }

    fun isLikelyEncodedImage(bytes: ByteArray): Boolean {
        if (hasRejectedOversizedHeaderDimensions(bytes)) {
            return false
        }
        val detected = detectMimeFromMagicBytes(bytes)
        if (detected != null && detected.startsWith("image/")) {
            return true
        }
        if (bytes.size >= 8 &&
            bytes[0] == 0x89.toByte() &&
            bytes[1] == 0x50.toByte() &&
            bytes[2] == 0x4E.toByte() &&
            bytes[3] == 0x47.toByte()
        ) {
            return true
        }
        if (bytes.size >= 6 &&
            bytes[0] == 'G'.code.toByte() &&
            bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() &&
            bytes[3] == '8'.code.toByte()
        ) {
            return true
        }
        return false
    }

    fun computeBitmapSampleSize(
        sourceWidth: Int,
        sourceHeight: Int,
        targetWidth: Int,
        targetHeight: Int,
    ): Int {
        if (sourceWidth <= 0 || sourceHeight <= 0 || targetWidth <= 0 || targetHeight <= 0) {
            return 1
        }
        var sampleSize = 1
        val halfWidth = sourceWidth / 2
        val halfHeight = sourceHeight / 2
        while (
            sampleSize <= Int.MAX_VALUE / 2 &&
            (halfWidth / sampleSize >= targetWidth || halfHeight / sampleSize >= targetHeight)
        ) {
            sampleSize *= 2
        }
        return sampleSize
    }

    fun computeLongestEdgeSampleSize(
        sourceWidth: Int,
        sourceHeight: Int,
        maxDimension: Int,
    ): Int {
        if (sourceWidth <= 0 || sourceHeight <= 0 || maxDimension <= 0) {
            return 1
        }
        var sampleSize = 1
        while (
            sampleSize <= Int.MAX_VALUE / 2 &&
            max(sourceWidth / (sampleSize * 2), sourceHeight / (sampleSize * 2)) >= maxDimension
        ) {
            sampleSize *= 2
        }
        return sampleSize
    }

    fun scaleBitmapDownIfNeeded(source: Bitmap, maxDimension: Int): Bitmap {
        val width = source.width
        val height = source.height
        val longestSide = max(width, height)
        if (maxDimension <= 0 || longestSide <= maxDimension || width <= 0 || height <= 0) {
            return source
        }
        val scale = maxDimension.toFloat() / longestSide.toFloat()
        val targetWidth = max(1, (width * scale).roundToInt())
        val targetHeight = max(1, (height * scale).roundToInt())
        return source.scale(targetWidth, targetHeight)
    }

    fun applyJpegOrientationIfNeeded(bitmap: Bitmap, orientation: Int): Bitmap {
        val matrix = Matrix()
        when (orientation) {
            2 -> matrix.setScale(-1f, 1f)
            3 -> matrix.setRotate(180f)
            4 -> matrix.setScale(1f, -1f)
            5 -> {
                matrix.setRotate(90f)
                matrix.postScale(-1f, 1f)
            }
            6 -> matrix.setRotate(90f)
            7 -> {
                matrix.setRotate(-90f)
                matrix.postScale(-1f, 1f)
            }
            8 -> matrix.setRotate(-90f)
            else -> return bitmap
        }
        return Bitmap.createBitmap(bitmap, 0, 0, bitmap.width, bitmap.height, matrix, true)
    }

    fun decodeScaledBitmap(
        imageData: ByteArray,
        maxDimension: Int,
        preferredConfig: Bitmap.Config = Bitmap.Config.ARGB_8888,
    ): DecodedBitmapResult? {
        if (Build.VERSION.SDK_INT == 0 || imageData.isEmpty() || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            decodeBytesWithImageDecoder(imageData, maxDimension)?.let { return it }
        }
        return decodeBytesWithBitmapFactory(imageData, maxDimension, preferredConfig)
    }

    fun decodeScaledBitmap(
        file: File,
        maxDimension: Int,
        preferredConfig: Bitmap.Config = Bitmap.Config.ARGB_8888,
    ): DecodedBitmapResult? {
        if (Build.VERSION.SDK_INT == 0 || !file.isFile || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            decodeFileWithImageDecoder(file, maxDimension)?.let { return it }
        }
        return decodeFileWithBitmapFactory(file, maxDimension, preferredConfig)
    }

    fun decodeScaledBitmap(
        context: Context,
        uri: Uri,
        maxDimension: Int,
        preferredConfig: Bitmap.Config = Bitmap.Config.ARGB_8888,
    ): DecodedBitmapResult? {
        if (Build.VERSION.SDK_INT == 0 || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            decodeUriWithImageDecoder(context, uri, maxDimension)?.let { return it }
        }
        return decodeUriWithBitmapFactory(context, uri, maxDimension, preferredConfig)
    }

    fun decodeBoundedBitmap(
        imageData: ByteArray,
        preferredConfig: Bitmap.Config = Bitmap.Config.ARGB_8888,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || imageData.isEmpty()) {
            return null
        }
        if (hasRejectedOversizedHeaderDimensions(imageData)) {
            return null
        }
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(imageData, 0, imageData.size, bounds)
        if (!isWithinSafeDecodeBounds(bounds.outWidth, bounds.outHeight)) {
            return null
        }
        val decodeOptions = BitmapFactory.Options().apply {
            inPreferredConfig = preferredConfig
        }
        return try {
            BitmapFactory.decodeByteArray(imageData, 0, imageData.size, decodeOptions)
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Throwable) {
            null
        }
    }

    fun decodeBitmapForPdf(
        imageBytes: ByteArray,
        targetWidthPx: Int,
        targetHeightPx: Int,
        preferRgb565ForJpeg: Boolean = true,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || imageBytes.isEmpty() || targetWidthPx <= 0 || targetHeightPx <= 0) {
            return null
        }
        if (hasRejectedOversizedHeaderDimensions(imageBytes)) {
            return null
        }
        val boundsOptions = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(imageBytes, 0, imageBytes.size, boundsOptions)
        val sourceWidth = boundsOptions.outWidth
        val sourceHeight = boundsOptions.outHeight
        if (!isWithinSafeDecodeBounds(sourceWidth, sourceHeight)) {
            return null
        }
        val sampleSize = computeBitmapSampleSize(
            sourceWidth = sourceWidth,
            sourceHeight = sourceHeight,
            targetWidth = targetWidthPx,
            targetHeight = targetHeightPx,
        )
        val isJpeg = detectMimeFromMagicBytes(imageBytes) == "image/jpeg"
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            if (preferRgb565ForJpeg && isJpeg) {
                inPreferredConfig = Bitmap.Config.RGB_565
            }
        }
        val decoded = try {
            BitmapFactory.decodeByteArray(imageBytes, 0, imageBytes.size, decodeOptions)
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        } ?: return null
        if (!isJpeg) {
            return decoded
        }
        val orientation = readJpegExifOrientation(imageBytes)
        return try {
            val oriented = applyJpegOrientationIfNeeded(decoded, orientation)
            if (oriented !== decoded) {
                decoded.recycle()
            }
            oriented
        } catch (_: OutOfMemoryError) {
            if (!decoded.isRecycled) {
                decoded.recycle()
            }
            null
        } catch (_: Exception) {
            if (!decoded.isRecycled) {
                decoded.recycle()
            }
            null
        }
    }

    fun decodeBitmapForPdf(
        file: File,
        targetWidthPx: Int,
        targetHeightPx: Int,
        preferRgb565ForJpeg: Boolean = true,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || !file.isFile || targetWidthPx <= 0 || targetHeightPx <= 0) {
            return null
        }
        if (hasRejectedOversizedHeaderDimensions(file)) {
            return null
        }
        val boundsOptions = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeFile(file.absolutePath, boundsOptions)
        val sourceWidth = boundsOptions.outWidth
        val sourceHeight = boundsOptions.outHeight
        if (!isWithinSafeDecodeBounds(sourceWidth, sourceHeight)) {
            return null
        }
        val sampleSize = computeBitmapSampleSize(
            sourceWidth = sourceWidth,
            sourceHeight = sourceHeight,
            targetWidth = targetWidthPx,
            targetHeight = targetHeightPx,
        )
        val isJpeg = boundsOptions.outMimeType
            ?.substringBefore(';')
            ?.trim()
            ?.equals("image/jpeg", ignoreCase = true) == true
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            if (preferRgb565ForJpeg && isJpeg) {
                inPreferredConfig = Bitmap.Config.RGB_565
            }
        }
        val decoded = try {
            BitmapFactory.decodeFile(file.absolutePath, decodeOptions)
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        } ?: return null
        if (!isJpeg) {
            return decoded
        }
        val orientation = readJpegExifOrientation(file)
        return try {
            val oriented = applyJpegOrientationIfNeeded(decoded, orientation)
            if (oriented !== decoded) {
                decoded.recycle()
            }
            oriented
        } catch (_: OutOfMemoryError) {
            if (!decoded.isRecycled) {
                decoded.recycle()
            }
            null
        } catch (_: Exception) {
            if (!decoded.isRecycled) {
                decoded.recycle()
            }
            null
        }
    }

    fun createBlurredBitmap(
        source: Bitmap,
        maxDimension: Int,
        blurRadius: Int,
        minDimension: Int = 4,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || source.isRecycled || maxDimension <= 0) {
            return null
        }
        val sourceWidth = source.width
        val sourceHeight = source.height
        if (sourceWidth <= 0 || sourceHeight <= 0) {
            return null
        }
        val softwareSource = try {
            if (source.config != Bitmap.Config.ARGB_8888) {
                source.copy(Bitmap.Config.ARGB_8888, false) ?: return null
            } else {
                source
            }
        } catch (_: OutOfMemoryError) {
            return null
        } catch (_: Exception) {
            return null
        }
        val ownsSoftwareSource = softwareSource !== source
        var scaled: Bitmap? = null
        return try {
            val longestSide = max(sourceWidth, sourceHeight)
            val scale = (maxDimension.toFloat() / longestSide.toFloat()).coerceAtMost(1f)
            val targetWidth = max(minDimension, (sourceWidth * scale).roundToInt())
            val targetHeight = max(minDimension, (sourceHeight * scale).roundToInt())
            val resized = softwareSource.scale(targetWidth, targetHeight)
            scaled = resized
            applyAlphaPreservingGaussianBlur(resized, blurRadius.coerceAtLeast(1))
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        } finally {
            if (scaled != null && scaled !== softwareSource) {
                scaled.recycle()
            }
            if (ownsSoftwareSource) {
                softwareSource.recycle()
            }
        }
    }

    fun applyAlphaPreservingGaussianBlur(source: Bitmap, radius: Int): Bitmap? {
        val width = source.width
        val height = source.height
        if (width <= 0 || height <= 0) {
            return null
        }
        val effectiveRadius = radius.coerceAtLeast(1)
        val pixelCount = width * height
        return try {
            val inputPixels = IntArray(pixelCount)
            source.getPixels(inputPixels, 0, width, 0, 0, width, height)
            val kernel = buildGaussianKernel(effectiveRadius)
            val horizontalPixels = IntArray(pixelCount)
            val outputPixels = IntArray(pixelCount)

            for (row in 0 until height) {
                val rowOffset = row * width
                for (column in 0 until width) {
                    var alphaSum = 0f
                    var redSum = 0f
                    var greenSum = 0f
                    var blueSum = 0f
                    for (offset in -effectiveRadius..effectiveRadius) {
                        val sampleColumn = (column + offset).coerceIn(0, width - 1)
                        val pixel = inputPixels[rowOffset + sampleColumn]
                        val weight = kernel[offset + effectiveRadius]
                        val pixelAlpha = ((pixel ushr 24) and 0xFF).toFloat()
                        val weightedAlpha = pixelAlpha * weight
                        alphaSum += weightedAlpha
                        redSum += ((pixel ushr 16) and 0xFF) * weightedAlpha
                        greenSum += ((pixel ushr 8) and 0xFF) * weightedAlpha
                        blueSum += (pixel and 0xFF) * weightedAlpha
                    }
                    horizontalPixels[rowOffset + column] = packBlurredPixel(
                        alphaSum = alphaSum,
                        redSum = redSum,
                        greenSum = greenSum,
                        blueSum = blueSum,
                    )
                }
            }

            for (row in 0 until height) {
                val rowOffset = row * width
                for (column in 0 until width) {
                    var alphaSum = 0f
                    var redSum = 0f
                    var greenSum = 0f
                    var blueSum = 0f
                    for (offset in -effectiveRadius..effectiveRadius) {
                        val sampleRow = (row + offset).coerceIn(0, height - 1)
                        val pixel = horizontalPixels[sampleRow * width + column]
                        val weight = kernel[offset + effectiveRadius]
                        val pixelAlpha = ((pixel ushr 24) and 0xFF).toFloat()
                        val weightedAlpha = pixelAlpha * weight
                        alphaSum += weightedAlpha
                        redSum += ((pixel ushr 16) and 0xFF) * weightedAlpha
                        greenSum += ((pixel ushr 8) and 0xFF) * weightedAlpha
                        blueSum += (pixel and 0xFF) * weightedAlpha
                    }
                    outputPixels[rowOffset + column] = packBlurredPixel(
                        alphaSum = alphaSum,
                        redSum = redSum,
                        greenSum = greenSum,
                        blueSum = blueSum,
                    )
                }
            }

            val blurred = createBitmap(width, height)
            blurred.setPixels(outputPixels, 0, width, 0, 0, width, height)
            blurred
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        }
    }

    fun compressBitmapToJpeg(
        bitmap: Bitmap,
        quality: Int,
        outputBuffer: ByteArrayOutputStream = ByteArrayOutputStream(),
    ): ByteArray? {
        outputBuffer.reset()
        val clampedQuality = quality.coerceIn(1, 100)
        val succeeded = bitmap.compress(Bitmap.CompressFormat.JPEG, clampedQuality, outputBuffer)
        if (!succeeded || outputBuffer.size() <= 0) {
            return null
        }
        return outputBuffer.toByteArray()
    }

    fun transcodeBitmapToJpegProgressive(
        initialBitmap: Bitmap,
        preferredMaxBytes: Int,
        hardMaxBytes: Int,
        dimensions: IntArray = DEFAULT_TRANSCODE_DIMENSIONS,
        qualities: IntArray = DEFAULT_TRANSCODE_QUALITIES,
        extractPreviewDimension: Int? = null,
        checkCancellation: () -> Unit = {},
    ): ProgressiveJpegResult {
        var currentBitmap: Bitmap = initialBitmap
        var preferredMatch: ByteArray? = null
        var bestUnderMaxBytes: ByteArray? = null
        val outputBuffer = ZeroableByteArrayOutputStream(
            initialCapacity = TRANSCODE_BUFFER_INITIAL_BYTES,
        )
        try {
            var stepIndex = -1
            while (preferredMatch == null) {
                if (stepIndex >= 0) {
                    if (stepIndex >= dimensions.size) {
                        break
                    }
                    val maxDimension = dimensions[stepIndex]
                    val currentLongest = max(currentBitmap.width, currentBitmap.height)
                    if (maxDimension >= currentLongest) {
                        stepIndex += 1
                        continue
                    }
                    checkCancellation()
                    val scaled = scaleBitmapDownIfNeeded(currentBitmap, maxDimension)
                    if (scaled !== currentBitmap) {
                        currentBitmap.recycle()
                        currentBitmap = scaled
                    }
                }
                for (quality in qualities) {
                    checkCancellation()
                    outputBuffer.zeroAndReset()
                    val clampedQuality = quality.coerceIn(1, 100)
                    val compressed = currentBitmap.compress(
                        Bitmap.CompressFormat.JPEG,
                        clampedQuality,
                        outputBuffer,
                    )
                    if (!compressed) {
                        continue
                    }
                    val size = outputBuffer.size
                    if (size <= 0) {
                        continue
                    }
                    if (size <= preferredMaxBytes) {
                        preferredMatch = outputBuffer.toExactByteArrayAndZero()
                        break
                    }
                    if (size <= hardMaxBytes && bestUnderMaxBytes == null) {
                        bestUnderMaxBytes = outputBuffer.toExactByteArrayAndZero()
                    }
                }
                stepIndex += 1
            }

            val chosenBytes = if (preferredMatch != null) {
                bestUnderMaxBytes?.let { stale -> Arrays.fill(stale, 0.toByte()) }
                bestUnderMaxBytes = null
                preferredMatch
            } else {
                bestUnderMaxBytes
            }

            val previewBitmap = if (extractPreviewDimension != null && extractPreviewDimension > 0) {
                val preview = scaleBitmapDownIfNeeded(currentBitmap, extractPreviewDimension)
                if (preview !== currentBitmap) {
                    currentBitmap.recycle()
                }
                preview
            } else {
                currentBitmap.recycle()
                null
            }
            return ProgressiveJpegResult(
                jpegBytes = chosenBytes,
                previewBitmap = previewBitmap,
            )
        } catch (error: Throwable) {
            preferredMatch?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
            bestUnderMaxBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
            if (!currentBitmap.isRecycled) {
                currentBitmap.recycle()
            }
            throw error
        } finally {
            outputBuffer.close()
        }
    }

    fun transcodeBytesToJpeg(
        imageData: ByteArray,
        maxBytes: Int,
        preferredMaxBytes: Int = maxBytes,
        dimensions: IntArray = DEFAULT_TRANSCODE_DIMENSIONS,
        qualities: IntArray = DEFAULT_TRANSCODE_QUALITIES,
        extractPreviewDimension: Int? = null,
        checkCancellation: () -> Unit = {},
    ): ProgressiveJpegResult {
        if (imageData.isEmpty() || maxBytes <= 0 || Build.VERSION.SDK_INT == 0) {
            return ProgressiveJpegResult(jpegBytes = null, previewBitmap = null)
        }
        checkCancellation()
        val initialDimension = dimensions.firstOrNull()?.coerceAtMost(DEFAULT_MAX_TRANSCODE_DIMENSION)
            ?: DEFAULT_MAX_TRANSCODE_DIMENSION
        val decoded = decodeScaledBitmap(imageData, initialDimension)?.bitmap
            ?: return ProgressiveJpegResult(jpegBytes = null, previewBitmap = null)
        return transcodeBitmapToJpegProgressive(
            initialBitmap = decoded,
            preferredMaxBytes = preferredMaxBytes,
            hardMaxBytes = maxBytes,
            dimensions = dimensions,
            qualities = qualities,
            extractPreviewDimension = extractPreviewDimension,
            checkCancellation = checkCancellation,
        )
    }

    fun transcodeFileToJpeg(
        imageFile: File,
        maxBytes: Int,
        preferredMaxBytes: Int = maxBytes,
        dimensions: IntArray = DEFAULT_TRANSCODE_DIMENSIONS,
        qualities: IntArray = DEFAULT_TRANSCODE_QUALITIES,
        extractPreviewDimension: Int? = null,
        checkCancellation: () -> Unit = {},
    ): ProgressiveJpegResult {
        if (!imageFile.isFile || maxBytes <= 0 || Build.VERSION.SDK_INT == 0) {
            return ProgressiveJpegResult(jpegBytes = null, previewBitmap = null)
        }
        checkCancellation()
        val initialDimension = dimensions.firstOrNull()?.coerceAtMost(DEFAULT_MAX_TRANSCODE_DIMENSION)
            ?: DEFAULT_MAX_TRANSCODE_DIMENSION
        val decoded = decodeScaledBitmap(imageFile, initialDimension)?.bitmap
            ?: return ProgressiveJpegResult(jpegBytes = null, previewBitmap = null)
        return transcodeBitmapToJpegProgressive(
            initialBitmap = decoded,
            preferredMaxBytes = preferredMaxBytes,
            hardMaxBytes = maxBytes,
            dimensions = dimensions,
            qualities = qualities,
            extractPreviewDimension = extractPreviewDimension,
            checkCancellation = checkCancellation,
        )
    }

    fun extractVideoPosterBitmap(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || maxDimension <= 0) {
            return null
        }
        val retriever = MediaMetadataRetriever()
        var rawFrame: Bitmap? = null
        return try {
            val attached = try {
                retriever.setDataSource(context, uri)
                true
            } catch (_: Exception) {
                context.contentResolver.openFileDescriptor(uri, "r")?.use { descriptor ->
                    retriever.setDataSource(descriptor.fileDescriptor)
                    true
                } ?: false
            }
            if (!attached) {
                return null
            }
            rawFrame = retrieveScaledVideoFrame(retriever, maxDimension)
            val frame = rawFrame ?: return null
            val scaled = scaleBitmapDownIfNeeded(frame, maxDimension)
            if (scaled !== frame) {
                frame.recycle()
                rawFrame = null
            }
            scaled
        } catch (cancellation: CancellationException) {
            rawFrame?.recycle()
            throw cancellation
        } catch (_: OutOfMemoryError) {
            rawFrame?.recycle()
            null
        } catch (_: Exception) {
            rawFrame?.recycle()
            null
        } finally {
            try {
                retriever.release()
            } catch (_: Exception) {
            }
        }
    }

    fun extractVideoPosterBitmap(
        videoFile: File,
        maxDimension: Int,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || !videoFile.isFile || maxDimension <= 0) {
            return null
        }
        val retriever = MediaMetadataRetriever()
        var rawFrame: Bitmap? = null
        return try {
            retriever.setDataSource(videoFile.absolutePath)
            rawFrame = retrieveScaledVideoFrame(retriever, maxDimension)
            val frame = rawFrame ?: return null
            val scaled = scaleBitmapDownIfNeeded(frame, maxDimension)
            if (scaled !== frame) {
                frame.recycle()
                rawFrame = null
            }
            scaled
        } catch (cancellation: CancellationException) {
            rawFrame?.recycle()
            throw cancellation
        } catch (_: OutOfMemoryError) {
            rawFrame?.recycle()
            null
        } catch (_: Exception) {
            rawFrame?.recycle()
            null
        } finally {
            try {
                retriever.release()
            } catch (_: Exception) {
            }
        }
    }

    fun extractVideoPosterJpeg(
        videoFile: File,
        maxDimension: Int,
        quality: Int = 78,
    ): ByteArray? {
        val posterBitmap = extractVideoPosterBitmap(videoFile, maxDimension) ?: return null
        return try {
            compressBitmapToJpeg(posterBitmap, quality)
        } finally {
            posterBitmap.recycle()
        }
    }

    fun readJpegExifOrientation(bytes: ByteArray): Int {
        if (bytes.size < 12 || bytes[0] != 0xFF.toByte() || bytes[1] != 0xD8.toByte()) {
            return 1
        }
        var position = 2
        while (position < bytes.size) {
            if (bytes[position] != 0xFF.toByte()) {
                return 1
            }
            while (position < bytes.size && bytes[position] == 0xFF.toByte()) {
                position += 1
            }
            if (position >= bytes.size) {
                return 1
            }
            val marker = bytes[position].toInt() and 0xFF
            position += 1
            if (marker == 0xD9 || marker == 0xDA || marker == 0x00) {
                return 1
            }
            if (marker == 0x01 || marker in 0xD0..0xD8) {
                continue
            }
            if (position + 2 > bytes.size) {
                return 1
            }
            val segmentLength = ((bytes[position].toInt() and 0xFF) shl 8) or
                (bytes[position + 1].toInt() and 0xFF)
            val segmentEndLong = position.toLong() + segmentLength.toLong()
            if (segmentLength < 2 || segmentEndLong > bytes.size.toLong()) {
                return 1
            }
            val segmentEnd = segmentEndLong.toInt()
            if (marker == 0xE1 && segmentLength >= 14) {
                val exifStart = position + 2
                if (hasExifHeader(bytes, exifStart)) {
                    return parseTiffOrientation(
                        bytes = bytes,
                        tiffStart = exifStart + 6,
                        limit = segmentEnd,
                    )
                }
            }
            position = segmentEnd
        }
        return 1
    }

    fun readJpegExifOrientation(stream: InputStream): Int {
        val buffered = if (stream is BufferedInputStream) stream else BufferedInputStream(stream, 8192)
        val first = buffered.read()
        val second = buffered.read()
        if (first != 0xFF || second != 0xD8) {
            return 1
        }
        var scannedBytes = 2L
        while (scannedBytes < MAX_EXIF_SCAN_BYTES) {
            var current = buffered.read()
            if (current < 0) {
                return 1
            }
            scannedBytes += 1L
            if (current != 0xFF) {
                return 1
            }
            while (current == 0xFF) {
                current = buffered.read()
                if (current < 0) {
                    return 1
                }
                scannedBytes += 1L
            }
            val marker = current
            if (marker == 0xD9 || marker == 0xDA || marker == 0x00) {
                return 1
            }
            if (marker == 0x01 || marker in 0xD0..0xD8) {
                continue
            }
            val lenHigh = buffered.read()
            val lenLow = buffered.read()
            if (lenHigh < 0 || lenLow < 0) {
                return 1
            }
            scannedBytes += 2L
            val segmentLength = (lenHigh shl 8) or lenLow
            if (segmentLength < 2) {
                return 1
            }
            val payloadLength = segmentLength - 2
            scannedBytes += payloadLength.toLong()
            if (scannedBytes > MAX_EXIF_SCAN_BYTES) {
                return 1
            }
            if (marker == 0xE1 && payloadLength >= 12 && payloadLength <= MAX_EXIF_SEGMENT_BYTES) {
                val payload = ByteArray(payloadLength)
                try {
                    if (!readFully(buffered, payload, payloadLength)) {
                        return 1
                    }
                    if (hasExifHeader(payload, 0)) {
                        return parseTiffOrientation(
                            bytes = payload,
                            tiffStart = 6,
                            limit = payloadLength,
                        )
                    }
                } finally {
                    Arrays.fill(payload, 0.toByte())
                }
            } else {
                if (!skipFully(buffered, payloadLength.toLong())) {
                    return 1
                }
            }
        }
        return 1
    }

    fun readJpegExifOrientation(file: File): Int {
        return try {
            FileInputStream(file).use { stream ->
                readJpegExifOrientation(stream)
            }
        } catch (_: Exception) {
            1
        }
    }

    fun readJpegExifOrientation(context: Context, uri: Uri): Int {
        return try {
            context.contentResolver.openInputStream(uri)?.use { stream ->
                readJpegExifOrientation(stream)
            } ?: 1
        } catch (_: Exception) {
            1
        }
    }

    private fun decodeBytesWithImageDecoder(
        imageData: ByteArray,
        maxDimension: Int,
    ): DecodedBitmapResult? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) {
            return null
        }
        if (hasRejectedOversizedHeaderDimensions(imageData)) {
            return null
        }
        return try {
            var measuredMime: String? = null
            var validBounds = false
            val source = ImageDecoder.createSource(ByteBuffer.wrap(imageData))
            val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                measuredMime = info.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                    .takeIf { it.isNotEmpty() }
                val width = info.size.width
                val height = info.size.height
                if (!isWithinSafeDecodeBounds(width, height)) {
                    throw IllegalArgumentException("Image dimensions exceed safe decode bounds")
                }
                validBounds = true
                val longestSide = max(width, height)
                if (longestSide > maxDimension) {
                    val scale = maxDimension.toFloat() / longestSide.toFloat()
                    val targetWidth = max(1, (width * scale).roundToInt())
                    val targetHeight = max(1, (height * scale).roundToInt())
                    decoder.setTargetSize(targetWidth, targetHeight)
                }
            }
            if (!validBounds || bitmap.width <= 0 || bitmap.height <= 0) {
                bitmap.recycle()
                null
            } else {
                DecodedBitmapResult(bitmap = bitmap, mimeType = measuredMime)
            }
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        }
    }

    private fun decodeFileWithImageDecoder(
        file: File,
        maxDimension: Int,
    ): DecodedBitmapResult? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) {
            return null
        }
        if (hasRejectedOversizedHeaderDimensions(file)) {
            return null
        }
        return try {
            var measuredMime: String? = null
            var validBounds = false
            val source = ImageDecoder.createSource(file)
            val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                measuredMime = info.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                    .takeIf { it.isNotEmpty() }
                val width = info.size.width
                val height = info.size.height
                if (!isWithinSafeDecodeBounds(width, height)) {
                    throw IllegalArgumentException("Image dimensions exceed safe decode bounds")
                }
                validBounds = true
                val longestSide = max(width, height)
                if (longestSide > maxDimension) {
                    val scale = maxDimension.toFloat() / longestSide.toFloat()
                    val targetWidth = max(1, (width * scale).roundToInt())
                    val targetHeight = max(1, (height * scale).roundToInt())
                    decoder.setTargetSize(targetWidth, targetHeight)
                }
            }
            if (!validBounds || bitmap.width <= 0 || bitmap.height <= 0) {
                bitmap.recycle()
                null
            } else {
                DecodedBitmapResult(bitmap = bitmap, mimeType = measuredMime)
            }
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        }
    }

    private fun decodeUriWithImageDecoder(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): DecodedBitmapResult? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) {
            return null
        }
        return try {
            var measuredMime: String? = null
            var validBounds = false
            val source = ImageDecoder.createSource(context.contentResolver, uri)
            val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                measuredMime = info.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                    .takeIf { it.isNotEmpty() }
                val width = info.size.width
                val height = info.size.height
                if (!isWithinSafeDecodeBounds(width, height)) {
                    throw IllegalArgumentException("Image dimensions exceed safe decode bounds")
                }
                validBounds = true
                val longestSide = max(width, height)
                if (longestSide > maxDimension) {
                    val scale = maxDimension.toFloat() / longestSide.toFloat()
                    val targetWidth = max(1, (width * scale).roundToInt())
                    val targetHeight = max(1, (height * scale).roundToInt())
                    decoder.setTargetSize(targetWidth, targetHeight)
                }
            }
            if (!validBounds || bitmap.width <= 0 || bitmap.height <= 0) {
                bitmap.recycle()
                null
            } else {
                DecodedBitmapResult(bitmap = bitmap, mimeType = measuredMime)
            }
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        }
    }

    private fun decodeBytesWithBitmapFactory(
        imageData: ByteArray,
        maxDimension: Int,
        preferredConfig: Bitmap.Config,
    ): DecodedBitmapResult? {
        if (hasRejectedOversizedHeaderDimensions(imageData)) {
            return null
        }
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(imageData, 0, imageData.size, bounds)
        val rawWidth = bounds.outWidth
        val rawHeight = bounds.outHeight
        if (!isWithinSafeDecodeBounds(rawWidth, rawHeight)) {
            return null
        }
        val mime = bounds.outMimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { it.isNotEmpty() }
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = computeLongestEdgeSampleSize(rawWidth, rawHeight, maxDimension)
            inPreferredConfig = preferredConfig
        }
        val decoded = try {
            BitmapFactory.decodeByteArray(imageData, 0, imageData.size, decodeOptions)
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        } ?: return null
        val orientation = if (mime == null || mime == "image/jpeg") {
            readJpegExifOrientation(imageData)
        } else {
            1
        }
        val finalized = scaleThenOrientSafe(decoded, maxDimension, orientation) ?: return null
        return DecodedBitmapResult(bitmap = finalized, mimeType = mime)
    }

    private fun decodeFileWithBitmapFactory(
        file: File,
        maxDimension: Int,
        preferredConfig: Bitmap.Config,
    ): DecodedBitmapResult? {
        if (hasRejectedOversizedHeaderDimensions(file)) {
            return null
        }
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeFile(file.absolutePath, bounds)
        val rawWidth = bounds.outWidth
        val rawHeight = bounds.outHeight
        if (!isWithinSafeDecodeBounds(rawWidth, rawHeight)) {
            return null
        }
        val mime = bounds.outMimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { it.isNotEmpty() }
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = computeLongestEdgeSampleSize(rawWidth, rawHeight, maxDimension)
            inPreferredConfig = preferredConfig
        }
        val decoded = try {
            BitmapFactory.decodeFile(file.absolutePath, decodeOptions)
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        } ?: return null
        val orientation = if (mime == null || mime == "image/jpeg") {
            readJpegExifOrientation(file)
        } else {
            1
        }
        val finalized = scaleThenOrientSafe(decoded, maxDimension, orientation) ?: return null
        return DecodedBitmapResult(bitmap = finalized, mimeType = mime)
    }

    private fun decodeUriWithBitmapFactory(
        context: Context,
        uri: Uri,
        maxDimension: Int,
        preferredConfig: Bitmap.Config,
    ): DecodedBitmapResult? {
        val resolver = context.contentResolver
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        val measured = try {
            resolver.openInputStream(uri)?.use { stream ->
                BitmapFactory.decodeStream(stream, null, bounds)
                true
            } ?: false
        } catch (_: Exception) {
            false
        }
        if (!measured) {
            return null
        }
        val rawWidth = bounds.outWidth
        val rawHeight = bounds.outHeight
        if (!isWithinSafeDecodeBounds(rawWidth, rawHeight)) {
            return null
        }
        val mime = bounds.outMimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { it.isNotEmpty() }
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = computeLongestEdgeSampleSize(rawWidth, rawHeight, maxDimension)
            inPreferredConfig = preferredConfig
        }
        val decoded = try {
            resolver.openInputStream(uri)?.use { stream ->
                BitmapFactory.decodeStream(stream, null, decodeOptions)
            }
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: Exception) {
            null
        } ?: return null
        val orientation = if (mime == null || mime == "image/jpeg") {
            readJpegExifOrientation(context, uri)
        } else {
            1
        }
        val finalized = scaleThenOrientSafe(decoded, maxDimension, orientation) ?: return null
        return DecodedBitmapResult(bitmap = finalized, mimeType = mime)
    }

    private fun scaleThenOrientSafe(
        decoded: Bitmap,
        maxDimension: Int,
        orientation: Int,
    ): Bitmap? {
        var current = decoded
        return try {
            val scaled = scaleBitmapDownIfNeeded(current, maxDimension)
            if (scaled !== current) {
                current.recycle()
                current = scaled
            }
            val oriented = applyJpegOrientationIfNeeded(current, orientation)
            if (oriented !== current) {
                current.recycle()
                current = oriented
            }
            current
        } catch (_: OutOfMemoryError) {
            if (!current.isRecycled) {
                current.recycle()
            }
            null
        } catch (_: Exception) {
            if (!current.isRecycled) {
                current.recycle()
            }
            null
        }
    }

    private fun retrieveScaledVideoFrame(
        retriever: MediaMetadataRetriever,
        maxDimension: Int,
    ): Bitmap? {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
            retriever.getScaledFrameAtTime(
                0L,
                MediaMetadataRetriever.OPTION_CLOSEST_SYNC,
                maxDimension,
                maxDimension,
            )
        } else {
            retriever.getFrameAtTime(0L, MediaMetadataRetriever.OPTION_CLOSEST_SYNC)
        }
    }

    private fun packBlurredPixel(
        alphaSum: Float,
        redSum: Float,
        greenSum: Float,
        blueSum: Float,
    ): Int {
        val alpha = alphaSum.roundToInt().coerceIn(0, 255)
        if (alpha == 0 || alphaSum <= 0.0001f) {
            return 0
        }
        val red = (redSum / alphaSum).roundToInt().coerceIn(0, 255)
        val green = (greenSum / alphaSum).roundToInt().coerceIn(0, 255)
        val blue = (blueSum / alphaSum).roundToInt().coerceIn(0, 255)
        return (alpha shl 24) or (red shl 16) or (green shl 8) or blue
    }

    private fun buildGaussianKernel(radius: Int): FloatArray {
        val sigma = max(1f, radius / 2f)
        val twoSigmaSquared = 2f * sigma * sigma
        val kernel = FloatArray(radius * 2 + 1)
        var sum = 0f
        for (offset in -radius..radius) {
            val weight = exp(-(offset * offset) / twoSigmaSquared)
            kernel[offset + radius] = weight
            sum += weight
        }
        if (sum > 0f) {
            for (index in kernel.indices) {
                kernel[index] /= sum
            }
        }
        return kernel
    }

    fun stripImageMetadata(
        bytes: ByteArray,
        mimeType: String? = null,
        requireOrientationOneForJpeg: Boolean = true,
    ): ByteArray? {
        if (bytes.isEmpty()) {
            return null
        }
        val detected = detectMimeFromMagicBytes(bytes)
            ?: mimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
        return when (detected) {
            "image/jpeg" -> stripJpegMetadata(
                bytes = bytes,
                requireOrientationOne = requireOrientationOneForJpeg,
            )
            "image/png" -> stripPngMetadata(bytes)
            "image/webp" -> stripWebpMetadata(bytes)
            "image/gif" -> stripGifMetadata(bytes)
            else -> null
        }
    }

    fun stripJpegMetadata(
        bytes: ByteArray,
        requireOrientationOne: Boolean = true,
    ): ByteArray? {
        if (bytes.size < 4 || bytes[0] != 0xFF.toByte() || bytes[1] != 0xD8.toByte()) {
            return null
        }
        if (requireOrientationOne && readJpegExifOrientation(bytes) != 1) {
            return null
        }
        val output = ZeroableByteArrayOutputStream(
            initialCapacity = bytes.size,
            maxBytes = bytes.size,
        )
        try {
            output.write(0xFF)
            output.write(0xD8)
            var position = 2
            var sawSos = false
            var sawEoi = false
            while (position < bytes.size) {
                if (bytes[position] != 0xFF.toByte()) {
                    return null
                }
                while (position < bytes.size && bytes[position] == 0xFF.toByte()) {
                    position += 1
                }
                if (position >= bytes.size) {
                    return null
                }
                val marker = bytes[position].toInt() and 0xFF
                position += 1
                if (marker == 0xD9) {
                    output.write(0xFF)
                    output.write(0xD9)
                    sawEoi = true
                    break
                }
                if (marker == 0x00 || marker == 0xD8) {
                    return null
                }
                if (marker == 0x01 || marker in 0xD0..0xD7) {
                    output.write(0xFF)
                    output.write(marker)
                    continue
                }
                if (position + 2 > bytes.size) {
                    return null
                }
                val segmentLength = ((bytes[position].toInt() and 0xFF) shl 8) or
                    (bytes[position + 1].toInt() and 0xFF)
                val segmentEndLong = position.toLong() + segmentLength.toLong()
                if (segmentLength < 2 || segmentEndLong > bytes.size.toLong()) {
                    return null
                }
                val segmentEnd = segmentEndLong.toInt()
                val shouldStrip = when {
                    marker in 0xE1..0xEF || marker == 0xFE -> true
                    marker == 0xE0 -> !hasJfifHeader(bytes, position + 2, segmentEnd)
                    else -> false
                }
                if (shouldStrip) {
                    position = segmentEnd
                    continue
                }
                output.write(0xFF)
                output.write(marker)
                output.write(bytes, position, segmentEnd - position)
                if (marker == 0xDA) {
                    sawSos = true
                    var scanPos = segmentEnd
                    var nextMarkerStart = -1
                    while (scanPos < bytes.size) {
                        if (bytes[scanPos] != 0xFF.toByte()) {
                            scanPos += 1
                            continue
                        }
                        val markerPrefixStart = scanPos
                        var afterFf = scanPos + 1
                        while (afterFf < bytes.size && bytes[afterFf] == 0xFF.toByte()) {
                            afterFf += 1
                        }
                        if (afterFf >= bytes.size) {
                            return null
                        }
                        val escapedMarker = bytes[afterFf].toInt() and 0xFF
                        if (escapedMarker == 0x00 || escapedMarker in 0xD0..0xD7) {
                            scanPos = afterFf + 1
                            continue
                        }
                        nextMarkerStart = markerPrefixStart
                        break
                    }
                    if (nextMarkerStart < 0) {
                        return null
                    }
                    output.write(bytes, segmentEnd, nextMarkerStart - segmentEnd)
                    position = nextMarkerStart
                } else {
                    position = segmentEnd
                }
            }
            return if (sawSos && sawEoi) output.toByteArrayAndRelease() else null
        } finally {
            output.close()
        }
    }

    fun stripPngMetadata(bytes: ByteArray): ByteArray? {
        if (bytes.size < 8 || detectMimeFromMagicBytes(bytes, 8) != "image/png") {
            return null
        }
        val output = ZeroableByteArrayOutputStream(
            initialCapacity = bytes.size,
            maxBytes = bytes.size,
        )
        try {
            output.write(bytes, 0, 8)
            var offset = 8
            var sawIhdr = false
            var sawIdat = false
            var sawIend = false
            while (offset < bytes.size) {
                if (offset.toLong() + 12L > bytes.size.toLong()) {
                    return null
                }
                val chunkLength = readUInt32BE(bytes, offset)
                if (chunkLength > 0x7FFFFFFFL) {
                    return null
                }
                val chunkTotalEnd = offset.toLong() + 12L + chunkLength
                if (chunkTotalEnd > bytes.size.toLong()) {
                    return null
                }
                val chunkType = String(bytes, offset + 4, 4, Charsets.US_ASCII)
                if (!sawIhdr && chunkType != "IHDR") {
                    return null
                }
                if (chunkType == "IHDR") {
                    sawIhdr = true
                } else if (chunkType == "IDAT") {
                    sawIdat = true
                }
                if (chunkType in SAFE_PNG_CHUNKS) {
                    output.write(bytes, offset, (chunkTotalEnd - offset.toLong()).toInt())
                }
                offset = chunkTotalEnd.toInt()
                if (chunkType == "IEND") {
                    sawIend = true
                    break
                }
            }
            return if (sawIhdr && sawIdat && sawIend) output.toByteArrayAndRelease() else null
        } finally {
            output.close()
        }
    }

    fun stripWebpMetadata(bytes: ByteArray): ByteArray? {
        if (bytes.size < 12 || detectMimeFromMagicBytes(bytes, 12) != "image/webp") {
            return null
        }
        val declaredRiffSize = readUInt32LE(bytes, 4)
        val riffEnd = minOf(bytes.size.toLong(), 8L + declaredRiffSize)
        if (riffEnd < 12L) {
            return null
        }
        val output = ZeroableByteArrayOutputStream(
            initialCapacity = bytes.size,
            maxBytes = bytes.size,
        )
        try {
            output.write(bytes, 0, 12)
            var offset = 12L
            var sawImageChunk = false
            while (offset < riffEnd) {
                if (offset + 8L > riffEnd) {
                    return null
                }
                val startIndex = offset.toInt()
                val fourCc = String(bytes, startIndex, 4, Charsets.US_ASCII)
                val chunkSize = readUInt32LE(bytes, startIndex + 4)
                val paddedSize = chunkSize + (chunkSize and 1L)
                val dataEnd = offset + 8L + chunkSize
                val chunkEnd = offset + 8L + paddedSize
                if (dataEnd > riffEnd || chunkEnd > bytes.size.toLong()) {
                    return null
                }
                when (fourCc) {
                    "EXIF", "XMP " -> Unit
                    "VP8X" -> {
                        if (chunkSize < 10L) {
                            return null
                        }
                        output.write(bytes, startIndex, 8)
                        val cleanedFlags = (bytes[startIndex + 8].toInt() and 0xFF) and 0xF3
                        output.write(cleanedFlags)
                        output.write(bytes, startIndex + 9, (chunkSize - 1L).toInt())
                        if ((chunkSize and 1L) == 1L) {
                            output.write(0)
                        }
                    }
                    else -> {
                        if (fourCc == "VP8 " || fourCc == "VP8L" || fourCc == "ANMF") {
                            sawImageChunk = true
                        }
                        output.write(bytes, startIndex, (8L + chunkSize).toInt())
                        if ((chunkSize and 1L) == 1L) {
                            output.write(0)
                        }
                    }
                }
                offset = chunkEnd
            }
            if (!sawImageChunk) {
                return null
            }
            val result = output.toByteArrayAndRelease()
            val payloadSize = result.size - 8
            result[4] = (payloadSize and 0xFF).toByte()
            result[5] = ((payloadSize ushr 8) and 0xFF).toByte()
            result[6] = ((payloadSize ushr 16) and 0xFF).toByte()
            result[7] = ((payloadSize ushr 24) and 0xFF).toByte()
            return result
        } finally {
            output.close()
        }
    }

    fun stripGifMetadata(bytes: ByteArray): ByteArray? {
        if (bytes.size < 14 || detectMimeFromMagicBytes(bytes, 6) != "image/gif") {
            return null
        }
        val packed = bytes[10].toInt() and 0xFF
        var offset = 13
        if ((packed and 0x80) != 0) {
            val gctSize = 3 * (1 shl ((packed and 0x07) + 1))
            if (offset + gctSize > bytes.size) {
                return null
            }
            offset += gctSize
        }
        val output = ZeroableByteArrayOutputStream(
            initialCapacity = bytes.size,
            maxBytes = bytes.size,
        )
        try {
            output.write(bytes, 0, offset)
            var sawImage = false
            var sawTrailer = false
            while (offset < bytes.size) {
                when (bytes[offset].toInt() and 0xFF) {
                    0x3B -> {
                        output.write(0x3B)
                        sawTrailer = true
                        break
                    }
                    0x2C -> {
                        if (offset + 10 > bytes.size) {
                            return null
                        }
                        val imagePacked = bytes[offset + 9].toInt() and 0xFF
                        val lctSize = if ((imagePacked and 0x80) != 0) {
                            3 * (1 shl ((imagePacked and 0x07) + 1))
                        } else {
                            0
                        }
                        val lzwMinOffset = offset + 10 + lctSize
                        if (lzwMinOffset >= bytes.size) {
                            return null
                        }
                        val blockEnd = findGifSubBlocksEnd(bytes, lzwMinOffset + 1)
                        if (blockEnd < 0) {
                            return null
                        }
                        output.write(bytes, offset, blockEnd - offset)
                        sawImage = true
                        offset = blockEnd
                    }
                    0x21 -> {
                        if (offset + 2 > bytes.size) {
                            return null
                        }
                        val label = bytes[offset + 1].toInt() and 0xFF
                        val blockEnd = findGifSubBlocksEnd(bytes, offset + 2)
                        if (blockEnd < 0) {
                            return null
                        }
                        val keepExtension = when (label) {
                            0xF9, 0x01 -> true
                            0xFF -> {
                                offset + 14 <= blockEnd &&
                                    (bytes[offset + 2].toInt() and 0xFF) == 11 &&
                                    String(bytes, offset + 3, 11, Charsets.US_ASCII) in ALLOWED_GIF_APPLICATION_IDS
                            }
                            else -> false
                        }
                        if (keepExtension) {
                            output.write(bytes, offset, blockEnd - offset)
                        }
                        offset = blockEnd
                    }
                    else -> return null
                }
            }
            return if (sawImage && sawTrailer) output.toByteArrayAndRelease() else null
        } finally {
            output.close()
        }
    }

    fun isAnimatedGif(bytes: ByteArray): Boolean {
        if (bytes.size < 14 || detectMimeFromMagicBytes(bytes, 6) != "image/gif") {
            return false
        }
        val packedFields = bytes[10].toInt() and 0xFF
        var offset = 13
        if ((packedFields and 0x80) != 0) {
            offset += 3 * (1 shl ((packedFields and 0x07) + 1))
        }
        var frameCount = 0
        while (offset < bytes.size) {
            val blockType = bytes[offset].toInt() and 0xFF
            offset += 1
            when (blockType) {
                0x2C -> {
                    frameCount += 1
                    if (frameCount > 1) {
                        return true
                    }
                    if (offset + 9 > bytes.size) {
                        return false
                    }
                    val imagePacked = bytes[offset + 8].toInt() and 0xFF
                    offset += 9
                    if ((imagePacked and 0x80) != 0) {
                        offset += 3 * (1 shl ((imagePacked and 0x07) + 1))
                    }
                    if (offset >= bytes.size) {
                        return false
                    }
                    val nextOffset = findGifSubBlocksEnd(bytes, offset + 1)
                    if (nextOffset < 0) {
                        return false
                    }
                    offset = nextOffset
                }
                0x21 -> {
                    if (offset >= bytes.size) {
                        return false
                    }
                    val nextOffset = findGifSubBlocksEnd(bytes, offset + 1)
                    if (nextOffset < 0) {
                        return false
                    }
                    offset = nextOffset
                }
                0x3B -> return false
                else -> return false
            }
        }
        return false
    }

    fun sanitizeImageFileForUpload(
        imageFile: File,
        suggestedMime: String,
        maxBytes: Int,
        preferredMaxBytes: Int = maxBytes,
        maxPreferredDimension: Int = DEFAULT_MAX_TRANSCODE_DIMENSION,
        dimensions: IntArray = DEFAULT_TRANSCODE_DIMENSIONS,
        qualities: IntArray = DEFAULT_TRANSCODE_QUALITIES,
        extractPreviewDimension: Int? = null,
        sha256Provider: (ByteArray) -> String,
        checkCancellation: () -> Unit = {},
    ): SanitizedUploadImage? {
        if (!imageFile.isFile || maxBytes <= 0) {
            return null
        }
        checkCancellation()
        val fileLength = imageFile.length()
        if (fileLength <= 0L) {
            return null
        }
        val header = ByteArray(HEADER_SNIFF_BYTES)
        val headerRead = try {
            FileInputStream(imageFile).use { stream ->
                var filled = 0
                while (filled < header.size) {
                    val read = stream.read(header, filled, header.size - filled)
                    if (read < 0) {
                        break
                    }
                    filled += read
                }
                filled
            }
        } catch (_: Exception) {
            0
        }
        val sniffedMime = detectMimeFromMagicBytes(header, headerRead)
        Arrays.fill(header, 0.toByte())
        val effectiveMime = when {
            sniffedMime != null && sniffedMime.startsWith("image/") -> sniffedMime
            suggestedMime.startsWith("image/") -> suggestedMime.substringBefore(';').trim().lowercase(Locale.ROOT)
            else -> "image/jpeg"
        }

        if (fileLength <= maxBytes.toLong() && effectiveMime == "image/gif") {
            val rawGif = imageFile.readBytes()
            try {
                if (isAnimatedGif(rawGif)) {
                    val strippedGif = stripGifMetadata(rawGif)
                    if (strippedGif != null && strippedGif.size <= maxBytes) {
                        val preview = extractPreviewDimension?.let { dimension ->
                            decodeScaledBitmap(strippedGif, dimension)?.bitmap
                        }
                        return SanitizedUploadImage(
                            bytes = strippedGif,
                            mimeType = "image/gif",
                            filename = "bang-chung.gif",
                            sha256Hex = sha256Provider(strippedGif),
                            previewBitmap = preview,
                        )
                    }
                }
            } finally {
                Arrays.fill(rawGif, 0.toByte())
            }
        }

        if (
            fileLength <= preferredMaxBytes.toLong() &&
            (effectiveMime == "image/png" || effectiveMime == "image/webp")
        ) {
            val withinDimension = if (hasRejectedOversizedHeaderDimensions(imageFile)) {
                false
            } else if (Build.VERSION.SDK_INT != 0) {
                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeFile(imageFile.absolutePath, bounds)
                isWithinSafeDecodeBounds(bounds.outWidth, bounds.outHeight) &&
                    max(bounds.outWidth, bounds.outHeight) <= maxPreferredDimension
            } else {
                true
            }
            if (withinDimension) {
                val rawBytes = imageFile.readBytes()
                try {
                    val stripped = stripImageMetadata(
                        bytes = rawBytes,
                        mimeType = effectiveMime,
                        requireOrientationOneForJpeg = true,
                    )
                    if (stripped != null && stripped.size <= maxBytes) {
                        val preview = extractPreviewDimension?.let { dimension ->
                            decodeScaledBitmap(stripped, dimension)?.bitmap
                        }
                        val ext = if (effectiveMime == "image/png") "png" else "webp"
                        return SanitizedUploadImage(
                            bytes = stripped,
                            mimeType = effectiveMime,
                            filename = "bang-chung.$ext",
                            sha256Hex = sha256Provider(stripped),
                            previewBitmap = preview,
                        )
                    }
                } finally {
                    Arrays.fill(rawBytes, 0.toByte())
                }
            }
        }

        val transcoded = transcodeFileToJpeg(
            imageFile = imageFile,
            maxBytes = maxBytes,
            preferredMaxBytes = preferredMaxBytes,
            dimensions = dimensions,
            qualities = qualities,
            extractPreviewDimension = extractPreviewDimension,
            checkCancellation = checkCancellation,
        )
        val jpegBytes = transcoded.jpegBytes
        if (jpegBytes != null && jpegBytes.size <= maxBytes) {
            return SanitizedUploadImage(
                bytes = jpegBytes,
                mimeType = "image/jpeg",
                filename = "bang-chung.jpg",
                sha256Hex = sha256Provider(jpegBytes),
                previewBitmap = transcoded.previewBitmap,
            )
        }
        jpegBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
        transcoded.previewBitmap?.recycle()

        if (fileLength <= maxBytes.toLong()) {
            val rawBytes = imageFile.readBytes()
            try {
                val stripped = stripImageMetadata(
                    bytes = rawBytes,
                    mimeType = effectiveMime,
                    requireOrientationOneForJpeg = true,
                )
                if (stripped != null && stripped.size <= maxBytes) {
                    val preview = extractPreviewDimension?.let { dimension ->
                        decodeScaledBitmap(stripped, dimension)?.bitmap
                    }
                    val strippedMime = detectMimeFromMagicBytes(stripped) ?: effectiveMime
                    val ext = when (strippedMime) {
                        "image/png" -> "png"
                        "image/webp" -> "webp"
                        "image/gif" -> "gif"
                        else -> "jpg"
                    }
                    return SanitizedUploadImage(
                        bytes = stripped,
                        mimeType = strippedMime,
                        filename = "bang-chung.$ext",
                        sha256Hex = sha256Provider(stripped),
                        previewBitmap = preview,
                    )
                }
            } finally {
                Arrays.fill(rawBytes, 0.toByte())
            }
        }
        return null
    }

    private fun hasJfifHeader(bytes: ByteArray, offset: Int, limit: Int): Boolean {
        if (offset + 5 > limit) {
            return false
        }
        return bytes[offset] == 'J'.code.toByte() &&
            bytes[offset + 1] == 'F'.code.toByte() &&
            bytes[offset + 2] == 'I'.code.toByte() &&
            bytes[offset + 3] == 'F'.code.toByte() &&
            bytes[offset + 4] == 0.toByte()
    }

    private fun readUInt32BE(bytes: ByteArray, offset: Int): Long {
        val b0 = bytes[offset].toLong() and 0xFFL
        val b1 = bytes[offset + 1].toLong() and 0xFFL
        val b2 = bytes[offset + 2].toLong() and 0xFFL
        val b3 = bytes[offset + 3].toLong() and 0xFFL
        return (b0 shl 24) or (b1 shl 16) or (b2 shl 8) or b3
    }

    private fun readUInt32LE(bytes: ByteArray, offset: Int): Long {
        val b0 = bytes[offset].toLong() and 0xFFL
        val b1 = bytes[offset + 1].toLong() and 0xFFL
        val b2 = bytes[offset + 2].toLong() and 0xFFL
        val b3 = bytes[offset + 3].toLong() and 0xFFL
        return b0 or (b1 shl 8) or (b2 shl 16) or (b3 shl 24)
    }

    private fun findGifSubBlocksEnd(bytes: ByteArray, startOffset: Int): Int {
        var offset = startOffset
        while (offset < bytes.size) {
            val subBlockSize = bytes[offset].toInt() and 0xFF
            offset += 1
            if (subBlockSize == 0) {
                return offset
            }
            if (offset + subBlockSize > bytes.size) {
                return -1
            }
            offset += subBlockSize
        }
        return -1
    }

    private fun hasExifHeader(bytes: ByteArray, offset: Int): Boolean {
        if (offset + 6 > bytes.size) {
            return false
        }
        return bytes[offset] == 'E'.code.toByte() &&
            bytes[offset + 1] == 'x'.code.toByte() &&
            bytes[offset + 2] == 'i'.code.toByte() &&
            bytes[offset + 3] == 'f'.code.toByte() &&
            bytes[offset + 4] == 0.toByte() &&
            bytes[offset + 5] == 0.toByte()
    }

    private fun parseTiffOrientation(bytes: ByteArray, tiffStart: Int, limit: Int): Int {
        if (tiffStart < 0 || limit > bytes.size || tiffStart.toLong() + 8L > limit.toLong()) {
            return 1
        }
        val littleEndian = when {
            bytes[tiffStart] == 'I'.code.toByte() && bytes[tiffStart + 1] == 'I'.code.toByte() -> true
            bytes[tiffStart] == 'M'.code.toByte() && bytes[tiffStart + 1] == 'M'.code.toByte() -> false
            else -> return 1
        }
        val ifdOffset = readInt32(bytes, tiffStart + 4, littleEndian).toLong() and 0xFFFFFFFFL
        if (ifdOffset < 8L || tiffStart.toLong() + ifdOffset + 2L > limit.toLong()) {
            return 1
        }
        val entryStart = (tiffStart.toLong() + ifdOffset).toInt()
        val entryCount = readUInt16(bytes, entryStart, littleEndian)
        var current = entryStart.toLong() + 2L
        for (index in 0 until entryCount) {
            if (current + 12L > limit.toLong()) {
                return 1
            }
            val currentOffset = current.toInt()
            val tag = readUInt16(bytes, currentOffset, littleEndian)
            if (tag == 0x0112) {
                return readUInt16(bytes, currentOffset + 8, littleEndian)
                    .takeIf { value -> value in 1..8 } ?: 1
            }
            current += 12L
        }
        return 1
    }

    private fun readUInt16(bytes: ByteArray, offset: Int, littleEndian: Boolean): Int {
        val first = bytes[offset].toInt() and 0xFF
        val second = bytes[offset + 1].toInt() and 0xFF
        return if (littleEndian) (second shl 8) or first else (first shl 8) or second
    }

    private fun readInt32(bytes: ByteArray, offset: Int, littleEndian: Boolean): Int {
        val firstByte = bytes[offset].toInt() and 0xFF
        val secondByte = bytes[offset + 1].toInt() and 0xFF
        val thirdByte = bytes[offset + 2].toInt() and 0xFF
        val fourthByte = bytes[offset + 3].toInt() and 0xFF
        return if (littleEndian) {
            (fourthByte shl 24) or (thirdByte shl 16) or (secondByte shl 8) or firstByte
        } else {
            (firstByte shl 24) or (secondByte shl 16) or (thirdByte shl 8) or fourthByte
        }
    }

    private fun readFully(stream: InputStream, target: ByteArray, length: Int): Boolean {
        var offset = 0
        while (offset < length) {
            val read = stream.read(target, offset, length - offset)
            if (read < 0) {
                return false
            }
            offset += read
        }
        return true
    }

    private fun skipFully(stream: InputStream, byteCount: Long): Boolean {
        var remaining = byteCount
        val scratch = ByteArray(minOf(4096L, remaining).toInt().coerceAtLeast(1))
        while (remaining > 0L) {
            val skipped = stream.skip(remaining)
            if (skipped > 0L) {
                remaining -= skipped
            } else {
                val read = stream.read(scratch, 0, minOf(scratch.size.toLong(), remaining).toInt())
                if (read < 0) {
                    return false
                }
                remaining -= read.toLong()
            }
        }
        return true
    }

    private fun detectEbmlVideoMime(bytes: ByteArray, length: Int): String? {
        if (containsAsciiIgnoreCase(bytes, 4, length, "matroska")) {
            return "video/x-matroska"
        }
        if (containsAsciiIgnoreCase(bytes, 4, length, "webm")) {
            return "video/webm"
        }
        return null
    }

    private fun containsAsciiIgnoreCase(
        haystack: ByteArray,
        startOffset: Int,
        endOffset: Int,
        lowercaseAsciiNeedle: String,
    ): Boolean {
        val needleLength = lowercaseAsciiNeedle.length
        if (needleLength == 0 || endOffset - startOffset < needleLength) {
            return false
        }
        val lastStart = endOffset - needleLength
        for (candidateOffset in startOffset..lastStart) {
            var matched = true
            for (needleIndex in 0 until needleLength) {
                val rawByte = haystack[candidateOffset + needleIndex].toInt() and 0xFF
                val normalizedByte = if (rawByte in 'A'.code..'Z'.code) {
                    rawByte + ('a'.code - 'A'.code)
                } else {
                    rawByte
                }
                if (normalizedByte != lowercaseAsciiNeedle[needleIndex].code) {
                    matched = false
                    break
                }
            }
            if (matched) {
                return true
            }
        }
        return false
    }
}
