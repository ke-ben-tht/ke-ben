package com.keben.app.features.cases

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseAttachment
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.networking.APIClient
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.VaultError
import com.keben.app.features.vault.VaultItem
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.nio.ByteBuffer
import java.security.MessageDigest
import java.util.Arrays
import java.util.Locale
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

sealed class CaseEvidenceError(
    override val message: String,
) : Exception(message) {
    data object Unreadable : CaseEvidenceError("Không thể đọc tệp ảnh hoặc video hợp lệ từ thư viện.")

    data object ExceedsMaxSize : CaseEvidenceError("Tệp ảnh vượt quá giới hạn tối đa 5 MB.")
}

@Immutable
data class StagedCaseEvidence(
    val filename: String,
    val mimeType: String,
    val sha256Hash: String,
    val byteCount: Long,
    val uploadBytes: ByteArray?,
    val blurredPreview: ImageBitmap?,
    val clearPreview: ImageBitmap?,
    val isVideo: Boolean,
    val isFromVault: Boolean,
    val isSensitiveUnder18: Boolean,
    val strippedForSensitivity: Boolean = false,
    val metadataOnlyDueToFormat: Boolean = false,
) {
    fun strippedForSensitiveMode(): StagedCaseEvidence = copy(
        uploadBytes = null,
        blurredPreview = null,
        clearPreview = null,
        isSensitiveUnder18 = true,
        strippedForSensitivity = strippedForSensitivity || uploadBytes != null,
    )

    override fun equals(other: Any?): Boolean {
        if (this === other) {
            return true
        }
        if (other !is StagedCaseEvidence) {
            return false
        }
        val bytesEqual = when {
            uploadBytes == null && other.uploadBytes == null -> true
            uploadBytes != null && other.uploadBytes != null -> uploadBytes.contentEquals(other.uploadBytes)
            else -> false
        }
        return filename == other.filename &&
            mimeType == other.mimeType &&
            sha256Hash == other.sha256Hash &&
            byteCount == other.byteCount &&
            bytesEqual &&
            blurredPreview == other.blurredPreview &&
            clearPreview == other.clearPreview &&
            isVideo == other.isVideo &&
            isFromVault == other.isFromVault &&
            isSensitiveUnder18 == other.isSensitiveUnder18 &&
            strippedForSensitivity == other.strippedForSensitivity &&
            metadataOnlyDueToFormat == other.metadataOnlyDueToFormat
    }

    override fun hashCode(): Int {
        var result = filename.hashCode()
        result = 31 * result + mimeType.hashCode()
        result = 31 * result + sha256Hash.hashCode()
        result = 31 * result + byteCount.hashCode()
        result = 31 * result + (uploadBytes?.contentHashCode() ?: 0)
        result = 31 * result + (blurredPreview?.hashCode() ?: 0)
        result = 31 * result + (clearPreview?.hashCode() ?: 0)
        result = 31 * result + isVideo.hashCode()
        result = 31 * result + isFromVault.hashCode()
        result = 31 * result + isSensitiveUnder18.hashCode()
        result = 31 * result + strippedForSensitivity.hashCode()
        result = 31 * result + metadataOnlyDueToFormat.hashCode()
        return result
    }
}

object CaseEvidenceSupport {
    const val MAX_UPLOAD_BYTES: Int = 5 * 1024 * 1024
    const val PREFERRED_MAX_UPLOAD_BYTES: Int = 1_200_000
    const val PREFERRED_MAX_UPLOAD_DIMENSION: Int = 2048
    const val MAX_METADATA_NOTE_SCALARS: Int = 950
    const val SENSITIVE_PRIVACY_REMINDER: String =
        "Không lưu hay gửi ảnh/video nhạy cảm dưới 18 tuổi — chỉ ghi nhận mô tả và mã xác thực."

    private const val STREAM_CHUNK_BYTES: Int = AesGcmCrypto.STREAM_BUFFER_SIZE_BYTES
    private const val CAPTURE_INITIAL_CAPACITY_BYTES: Int = 64 * 1024
    private const val COMPRESSION_BUFFER_INITIAL_BYTES: Int = 256 * 1024
    private const val EXIF_HEADER_PROBE_BYTES: Int = 64 * 1024
    private const val MAX_IMAGE_READ_BYTES: Int = 50 * 1024 * 1024
    private const val PREVIEW_MAX_DIMENSION: Int = 640
    private const val BLUR_MAX_DIMENSION: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION
    private const val BLUR_RADIUS: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS
    internal const val HEADER_SNIFF_BYTES: Int = 64
    private const val SHA_256_ALGORITHM: String = "SHA-256"

    private const val SENSITIVE_NOTE_PREFIX: String = "[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi] "
    private const val SENSITIVE_EMPTY_NOTE: String =
        "[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi — không tải tệp gốc lên máy chủ]"
    private const val METADATA_ONLY_EMPTY_NOTE: String =
        "[Chỉ gửi mã đối chiếu SHA-256 — không kèm tệp gốc]"

    private val COMPRESSION_DIMENSIONS: IntArray = intArrayOf(2048, 1600, 1280)
    private val COMPRESSION_QUALITIES: IntArray = intArrayOf(80, 70, 58)

    private val ALLOWED_IMAGE_MIME_TYPES: Set<String> = setOf(
        "image/jpeg",
        "image/png",
        "image/webp",
        "image/gif",
        "image/heic",
        "image/heif",
    )

    private val ALLOWED_VIDEO_MIME_TYPES: Set<String> = setOf(
        "video/mp4",
        "video/quicktime",
        "video/webm",
        "video/x-m4v",
    )

    private val ALLOWED_VIDEO_EXTENSIONS: Set<String> = setOf(
        "mp4",
        "mov",
        "m4v",
        "webm",
        "3gp",
        "mkv",
    )

    private val HEIC_BRANDS: Set<String> = setOf("heic", "heix", "hevc", "hevx")
    private val HEIF_BRANDS: Set<String> = setOf("mif1", "msf1", "heif")
    private val MP4_BRANDS: Set<String> = setOf("isom", "iso2", "mp41", "mp42", "avc1")

    private val HEX_DIGITS: CharArray = charArrayOf(
        '0', '1', '2', '3', '4', '5', '6', '7',
        '8', '9', 'a', 'b', 'c', 'd', 'e', 'f',
    )

    private data class UriMetadata(
        val declaredMime: String?,
        val extension: String,
    )

    private data class StreamDigestResult(
        val sha256Hex: String,
        val byteCount: Long,
        val sniffedMime: String?,
        val bufferedBytes: ByteArray?,
    )

    private data class DecodedUriImage(
        val bitmap: Bitmap,
        val outMimeType: String?,
    )

    private data class ProgressiveCompressionResult(
        val jpegBytes: ByteArray?,
        val previewBitmap: Bitmap?,
    )

    suspend fun stageFromUri(
        context: Context,
        uri: Uri,
        sensitiveUnder18: Boolean,
    ): StagedCaseEvidence {
        val metadata = withContext(Dispatchers.IO) {
            queryUriMetadata(context, uri)
        }
        currentCoroutineContext().ensureActive()

        if (sensitiveUnder18) {
            return stageSensitiveFromUri(
                context = context,
                uri = uri,
                metadata = metadata,
            )
        }

        val streamed = withContext(Dispatchers.IO) {
            streamDigestFromUri(
                context = context,
                uri = uri,
                maxBufferBytes = MAX_UPLOAD_BYTES,
            )
        }
        currentCoroutineContext().ensureActive()

        val resolvedMime = resolveEffectiveMime(
            declaredMime = metadata.declaredMime,
            extension = metadata.extension,
            sniffedMime = streamed.sniffedMime,
            isSensitive = false,
        )
        val isVideo = resolvedMime.startsWith("video/")

        if (isVideo) {
            val uploadableVideoMime = resolveUploadableVideoMime(resolvedMime)
            val effectiveMime = uploadableVideoMime ?: "application/octet-stream"
            val uploadBytes = if (
                uploadableVideoMime != null &&
                streamed.byteCount <= MAX_UPLOAD_BYTES.toLong()
            ) {
                val captured = streamed.bufferedBytes
                if (captured != null && captured.size <= MAX_UPLOAD_BYTES) {
                    captured
                } else {
                    null
                }
            } else {
                streamed.bufferedBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
                null
            }
            val clearBitmap = withContext(Dispatchers.IO) {
                extractVideoPreviewBitmap(context, uri, PREVIEW_MAX_DIMENSION)
            }
            currentCoroutineContext().ensureActive()
            val blurredBitmap = if (clearBitmap != null) {
                withContext(Dispatchers.Default) {
                    createBlurredBitmap(clearBitmap)
                }
            } else {
                null
            }
            currentCoroutineContext().ensureActive()
            return StagedCaseEvidence(
                filename = defaultFilename(effectiveMime),
                mimeType = effectiveMime,
                sha256Hash = streamed.sha256Hex,
                byteCount = streamed.byteCount,
                uploadBytes = uploadBytes,
                blurredPreview = blurredBitmap?.asImageBitmap(),
                clearPreview = clearBitmap?.asImageBitmap(),
                isVideo = true,
                isFromVault = false,
                isSensitiveUnder18 = false,
                strippedForSensitivity = false,
                metadataOnlyDueToFormat = uploadableVideoMime == null,
            )
        }

        val rawImageBytes = streamed.bufferedBytes
        if (rawImageBytes == null) {
            return stageOversizedImageFromUri(
                context = context,
                uri = uri,
                rawSha256 = streamed.sha256Hex,
                rawByteCount = streamed.byteCount,
                sniffedMime = streamed.sniffedMime,
                suggestedMime = resolvedMime,
            )
        }

        return withContext(Dispatchers.Default) {
            stageImageBytes(
                rawBytes = rawImageBytes,
                rawSha256 = streamed.sha256Hex,
                suggestedMime = resolvedMime,
            )
        }
    }

    suspend fun stageFromVaultItem(
        vault: EvidenceVaultStore,
        item: VaultItem,
        sensitiveUnder18: Boolean,
    ): StagedCaseEvidence {
        if (!vault.isUnlocked.value) {
            throw VaultError.Locked
        }
        val cleanMime = normalizeMimeType(item.mimeType)
        if (sensitiveUnder18) {
            val effectiveSensitiveMime = resolveMetadataOnlyMime(cleanMime)
            return StagedCaseEvidence(
                filename = item.filename,
                mimeType = effectiveSensitiveMime,
                sha256Hash = item.sha256Hash,
                byteCount = 0L,
                uploadBytes = null,
                blurredPreview = null,
                clearPreview = null,
                isVideo = item.isVideo,
                isFromVault = true,
                isSensitiveUnder18 = true,
                strippedForSensitivity = true,
                metadataOnlyDueToFormat = item.isVideo && !isSupportedUploadVideoMime(cleanMime),
            )
        }

        val decrypted = vault.decryptedData(item)
        var retainedUploadBytes: ByteArray? = null
        try {
            currentCoroutineContext().ensureActive()
            if (!vault.isUnlocked.value) {
                throw VaultError.Locked
            }

            if (item.isVideo) {
                val byteCount = decrypted.size.toLong()
                val uploadableVideoMime = resolveUploadableVideoMime(cleanMime)
                val effectiveMime = uploadableVideoMime ?: "application/octet-stream"
                val canUploadBytes = uploadableVideoMime != null && decrypted.size <= MAX_UPLOAD_BYTES
                if (canUploadBytes) {
                    retainedUploadBytes = decrypted
                } else {
                    Arrays.fill(decrypted, 0.toByte())
                }

                val clearBitmap = loadVaultVideoPreviewBitmap(vault, item)
                currentCoroutineContext().ensureActive()
                val blurredBitmap = loadOrCreateVaultBlurredBitmap(vault, item, clearBitmap)
                currentCoroutineContext().ensureActive()
                if (!vault.isUnlocked.value) {
                    throw VaultError.Locked
                }

                val result = StagedCaseEvidence(
                    filename = if (uploadableVideoMime != null) item.filename else defaultFilename(effectiveMime),
                    mimeType = effectiveMime,
                    sha256Hash = item.sha256Hash,
                    byteCount = byteCount,
                    uploadBytes = retainedUploadBytes,
                    blurredPreview = blurredBitmap?.asImageBitmap(),
                    clearPreview = clearBitmap?.asImageBitmap(),
                    isVideo = true,
                    isFromVault = true,
                    isSensitiveUnder18 = false,
                    strippedForSensitivity = false,
                    metadataOnlyDueToFormat = uploadableVideoMime == null,
                )
                retainedUploadBytes = null
                return result
            }

            val isAllowedMime = cleanMime in ALLOWED_IMAGE_MIME_TYPES
            val effectiveMime: String
            val effectiveFilename: String
            val effectiveSha256: String
            val effectiveByteCount: Long
            var derivedPreviewBitmap: Bitmap? = null

            if (isAllowedMime && decrypted.size <= MAX_UPLOAD_BYTES) {
                retainedUploadBytes = decrypted
                effectiveMime = cleanMime
                effectiveFilename = item.filename
                effectiveSha256 = item.sha256Hash
                effectiveByteCount = decrypted.size.toLong()
            } else {
                val compressionResult = withContext(Dispatchers.Default) {
                    compressImageToJpeg(
                        imageData = decrypted,
                        preferredMaxBytes = PREFERRED_MAX_UPLOAD_BYTES,
                        hardMaxBytes = MAX_UPLOAD_BYTES,
                        extractPreview = true,
                    )
                }
                derivedPreviewBitmap = compressionResult.previewBitmap
                currentCoroutineContext().ensureActive()
                val compressed = compressionResult.jpegBytes
                if (compressed != null && compressed.size <= MAX_UPLOAD_BYTES) {
                    retainedUploadBytes = compressed
                    effectiveMime = "image/jpeg"
                    effectiveFilename = defaultFilename("image/jpeg")
                    effectiveSha256 = withContext(Dispatchers.Default) {
                        AesGcmCrypto.sha256Hex(compressed)
                    }
                    effectiveByteCount = compressed.size.toLong()
                } else {
                    retainedUploadBytes = null
                    effectiveMime = resolveMetadataOnlyMime(cleanMime)
                    effectiveFilename = item.filename
                    effectiveSha256 = item.sha256Hash
                    effectiveByteCount = decrypted.size.toLong()
                }
            }

            currentCoroutineContext().ensureActive()
            if (!vault.isUnlocked.value) {
                derivedPreviewBitmap?.recycle()
                throw VaultError.Locked
            }

            val previewSource = retainedUploadBytes ?: decrypted
            val clearBitmap = derivedPreviewBitmap ?: withContext(Dispatchers.Default) {
                decodeScaledBitmap(previewSource, PREVIEW_MAX_DIMENSION)
            } ?: loadVaultThumbnailSafely(vault, item, PREVIEW_MAX_DIMENSION)
            currentCoroutineContext().ensureActive()
            val blurredBitmap = loadOrCreateVaultBlurredBitmap(vault, item, clearBitmap)
            currentCoroutineContext().ensureActive()
            if (!vault.isUnlocked.value) {
                if (derivedPreviewBitmap != null && clearBitmap === derivedPreviewBitmap) {
                    derivedPreviewBitmap.recycle()
                }
                throw VaultError.Locked
            }

            val result = StagedCaseEvidence(
                filename = effectiveFilename,
                mimeType = effectiveMime,
                sha256Hash = effectiveSha256,
                byteCount = effectiveByteCount,
                uploadBytes = retainedUploadBytes,
                blurredPreview = blurredBitmap?.asImageBitmap(),
                clearPreview = clearBitmap?.asImageBitmap(),
                isVideo = false,
                isFromVault = true,
                isSensitiveUnder18 = false,
                strippedForSensitivity = false,
                metadataOnlyDueToFormat = retainedUploadBytes == null && !isAllowedMime,
            )
            val resultUsesDecrypted = result.uploadBytes === decrypted
            retainedUploadBytes = null
            if (!resultUsesDecrypted) {
                Arrays.fill(decrypted, 0.toByte())
            }
            return result
        } catch (error: Throwable) {
            if (retainedUploadBytes != null && retainedUploadBytes !== decrypted) {
                Arrays.fill(retainedUploadBytes, 0.toByte())
            }
            Arrays.fill(decrypted, 0.toByte())
            throw error
        }
    }

    fun formatSensitiveNote(note: String): String {
        val trimmed = note.trim()
        if (trimmed.isEmpty()) {
            return SENSITIVE_EMPTY_NOTE
        }
        val combined = if (
            trimmed.startsWith(SENSITIVE_NOTE_PREFIX) ||
            trimmed == SENSITIVE_EMPTY_NOTE
        ) {
            trimmed
        } else {
            "$SENSITIVE_NOTE_PREFIX$trimmed"
        }
        return CaseTextFormat.truncateUnicodeScalars(combined, MAX_METADATA_NOTE_SCALARS)
    }

    suspend fun uploadStagedEvidence(
        api: APIClient,
        session: AuthSession,
        caseId: String,
        evidence: StagedCaseEvidence,
        note: String,
        forceMetadataOnly: Boolean = false,
    ): CaseAttachment {
        val isSensitive = evidence.isSensitiveUnder18
        val trimmedNote = note.trim()
        val normalizedEvidenceMime = normalizeMimeType(evidence.mimeType)
        val unsupportedVideoUpload = evidence.isVideo && normalizedEvidenceMime !in ALLOWED_VIDEO_MIME_TYPES

        if (isSensitive || forceMetadataOnly || evidence.uploadBytes == null || unsupportedVideoUpload) {
            val finalNote = if (isSensitive) {
                formatSensitiveNote(trimmedNote)
            } else if (trimmedNote.isEmpty()) {
                METADATA_ONLY_EMPTY_NOTE
            } else {
                CaseTextFormat.truncateUnicodeScalars(trimmedNote, MAX_METADATA_NOTE_SCALARS)
            }
            val safeMetadataMime = resolveMetadataOnlyMime(normalizedEvidenceMime)
            return api.uploadCaseAttachmentMetadata(
                caseId = caseId,
                mimeType = safeMetadataMime,
                metadataNote = finalNote,
                sha256Hash = evidence.sha256Hash,
                sensitiveUnder18 = isSensitive,
                auth = session,
            )
        }

        val rawBytes = evidence.uploadBytes
        if (rawBytes.isEmpty()) {
            throw CaseEvidenceError.Unreadable
        }
        if (rawBytes.size > MAX_UPLOAD_BYTES) {
            throw CaseEvidenceError.ExceedsMaxSize
        }

        val safeNote = CaseTextFormat.truncateUnicodeScalars(trimmedNote, MAX_METADATA_NOTE_SCALARS)
        return api.uploadCaseAttachmentMultipart(
            caseId = caseId,
            fileData = rawBytes,
            filename = evidence.filename,
            mimeType = evidence.mimeType,
            metadataNote = safeNote,
            sha256Hash = evidence.sha256Hash,
            sensitiveUnder18 = false,
            auth = session,
        )
    }

    fun shortSha256(hash: String): String = EvidenceVaultStore.shortSha256(hash)

    fun attachmentKindLabel(
        mimeType: String?,
        isVideo: Boolean = false,
    ): String {
        val normalized = mimeType.orEmpty().substringBefore(';').trim().lowercase(Locale.ROOT)
        return when {
            normalized.startsWith("image/") -> "Ảnh"
            normalized.startsWith("video/") || isVideo -> "Video"
            normalized == "application/pdf" -> "Gói PDF"
            else -> "Tệp"
        }
    }

    fun formattedByteCount(byteCount: Long): String {
        val safeBytes = byteCount.coerceAtLeast(0L)
        if (safeBytes < 1_000L) {
            return "$safeBytes B"
        }
        if (safeBytes < 1_000_000L) {
            val kilobytes = (safeBytes.toDouble() / 1_000.0).roundToInt().coerceAtLeast(1)
            return "$kilobytes KB"
        }
        val megabytes = safeBytes.toDouble() / 1_000_000.0
        return String.format(Locale.forLanguageTag("vi-VN"), "%.1f MB", megabytes)
    }

    fun isSupportedUploadVideoMime(rawMime: String): Boolean =
        resolveUploadableVideoMime(rawMime) != null

    fun metadataOnlyNotice(
        evidence: StagedCaseEvidence,
        forReportFlow: Boolean,
    ): String {
        val isFormatLimitation = evidence.metadataOnlyDueToFormat ||
            evidence.byteCount <= MAX_UPLOAD_BYTES.toLong()
        if (isFormatLimitation) {
            val subject = if (evidence.isVideo) "Định dạng video" else "Định dạng tệp"
            return if (forReportFlow) {
                "$subject chưa hỗ trợ tải trực tiếp lên máy chủ; khi gửi báo cáo sẽ chỉ đính kèm ghi chú và mã đối chiếu SHA-256."
            } else {
                "$subject chưa hỗ trợ tải trực tiếp lên máy chủ; chỉ có thể gửi mã đối chiếu hoặc chọn tệp khác."
            }
        }
        val sourceLabel = if (evidence.isFromVault) "Tệp trong Két" else "Tệp"
        return if (forReportFlow) {
            "$sourceLabel vượt quá 5 MB; khi gửi báo cáo sẽ chỉ đính kèm ghi chú và mã đối chiếu SHA-256."
        } else {
            "$sourceLabel vượt quá 5 MB; chỉ có thể gửi mã đối chiếu hoặc chọn tệp khác nhẹ hơn."
        }
    }

    private suspend fun stageSensitiveFromUri(
        context: Context,
        uri: Uri,
        metadata: UriMetadata,
    ): StagedCaseEvidence {
        val streamed = withContext(Dispatchers.IO) {
            streamDigestFromUri(
                context = context,
                uri = uri,
                maxBufferBytes = 0,
            )
        }
        currentCoroutineContext().ensureActive()

        val resolvedMime = resolveEffectiveMime(
            declaredMime = metadata.declaredMime,
            extension = metadata.extension,
            sniffedMime = streamed.sniffedMime,
            isSensitive = true,
        )
        val isVideo = resolvedMime.startsWith("video/")
        val effectiveMime = resolveMetadataOnlyMime(resolvedMime)
        return StagedCaseEvidence(
            filename = defaultFilename(effectiveMime),
            mimeType = effectiveMime,
            sha256Hash = streamed.sha256Hex,
            byteCount = streamed.byteCount,
            uploadBytes = null,
            blurredPreview = null,
            clearPreview = null,
            isVideo = isVideo,
            isFromVault = false,
            isSensitiveUnder18 = true,
            strippedForSensitivity = true,
            metadataOnlyDueToFormat = isVideo && !isSupportedUploadVideoMime(resolvedMime),
        )
    }

    private suspend fun streamDigestFromUri(
        context: Context,
        uri: Uri,
        maxBufferBytes: Int,
    ): StreamDigestResult {
        val inputStream = try {
            context.contentResolver.openInputStream(uri)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            null
        } ?: throw CaseEvidenceError.Unreadable

        return inputStream.use { stream ->
            streamDigest(stream = stream, maxBufferBytes = maxBufferBytes)
        }
    }

    private suspend fun streamDigest(
        stream: InputStream,
        maxBufferBytes: Int,
    ): StreamDigestResult {
        val digest = MessageDigest.getInstance(SHA_256_ALGORITHM)
        val chunkBuffer = ByteArray(STREAM_CHUNK_BYTES)
        val headerBuffer = ByteArray(HEADER_SNIFF_BYTES)
        var headerFilled = 0
        var totalBytes = 0L
        var captureStream: ByteArrayOutputStream? = if (maxBufferBytes > 0) {
            ByteArrayOutputStream(minOf(maxBufferBytes, CAPTURE_INITIAL_CAPACITY_BYTES))
        } else {
            null
        }
        try {
            while (true) {
                currentCoroutineContext().ensureActive()
                val bytesRead = try {
                    stream.read(chunkBuffer)
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (_: Throwable) {
                    throw CaseEvidenceError.Unreadable
                }
                if (bytesRead < 0) {
                    break
                }
                if (bytesRead == 0) {
                    continue
                }
                digest.update(chunkBuffer, 0, bytesRead)
                if (headerFilled < HEADER_SNIFF_BYTES) {
                    val toCopy = minOf(HEADER_SNIFF_BYTES - headerFilled, bytesRead)
                    System.arraycopy(chunkBuffer, 0, headerBuffer, headerFilled, toCopy)
                    headerFilled += toCopy
                }
                totalBytes += bytesRead.toLong()
                val activeCapture = captureStream
                if (activeCapture != null) {
                    if (totalBytes <= maxBufferBytes.toLong()) {
                        activeCapture.write(chunkBuffer, 0, bytesRead)
                    } else {
                        captureStream = null
                    }
                }
            }
            if (totalBytes <= 0L) {
                throw CaseEvidenceError.Unreadable
            }
            val sniffedMime = detectMimeFromMagicBytes(headerBuffer, headerFilled)
            return StreamDigestResult(
                sha256Hex = toHexString(digest.digest()),
                byteCount = totalBytes,
                sniffedMime = sniffedMime,
                bufferedBytes = captureStream?.toByteArray(),
            )
        } finally {
            Arrays.fill(chunkBuffer, 0.toByte())
            Arrays.fill(headerBuffer, 0.toByte())
        }
    }

    private suspend fun stageOversizedImageFromUri(
        context: Context,
        uri: Uri,
        rawSha256: String,
        rawByteCount: Long,
        sniffedMime: String?,
        suggestedMime: String,
    ): StagedCaseEvidence {
        val fallbackMime = when {
            sniffedMime != null && sniffedMime in ALLOWED_IMAGE_MIME_TYPES -> sniffedMime
            suggestedMime in ALLOWED_IMAGE_MIME_TYPES -> suggestedMime
            else -> "application/octet-stream"
        }
        if (Build.VERSION.SDK_INT == 0) {
            if (rawByteCount <= MAX_IMAGE_READ_BYTES.toLong() &&
                (sniffedMime == null || !sniffedMime.startsWith("image/"))
            ) {
                throw CaseEvidenceError.Unreadable
            }
            return StagedCaseEvidence(
                filename = defaultFilename(fallbackMime),
                mimeType = fallbackMime,
                sha256Hash = rawSha256,
                byteCount = rawByteCount,
                uploadBytes = null,
                blurredPreview = null,
                clearPreview = null,
                isVideo = false,
                isFromVault = false,
                isSensitiveUnder18 = false,
            )
        }

        val decoded = withContext(Dispatchers.IO) {
            decodeScaledBitmapFromUri(context, uri, COMPRESSION_DIMENSIONS.first())
        }
        if (decoded == null) {
            if (rawByteCount <= MAX_IMAGE_READ_BYTES.toLong()) {
                throw CaseEvidenceError.Unreadable
            }
            return StagedCaseEvidence(
                filename = defaultFilename(fallbackMime),
                mimeType = fallbackMime,
                sha256Hash = rawSha256,
                byteCount = rawByteCount,
                uploadBytes = null,
                blurredPreview = null,
                clearPreview = null,
                isVideo = false,
                isFromVault = false,
                isSensitiveUnder18 = false,
            )
        }

        val detectedMime = when {
            sniffedMime != null && sniffedMime.startsWith("image/") -> sniffedMime
            decoded.outMimeType != null && decoded.outMimeType.startsWith("image/") -> decoded.outMimeType
            suggestedMime.startsWith("image/") -> suggestedMime
            else -> "image/jpeg"
        }
        val effectiveFallbackMime = if (detectedMime in ALLOWED_IMAGE_MIME_TYPES) {
            detectedMime
        } else {
            "application/octet-stream"
        }

        val compressionResult = try {
            currentCoroutineContext().ensureActive()
            withContext(Dispatchers.Default) {
                compressBitmapToJpeg(
                    initialBitmap = decoded.bitmap,
                    preferredMaxBytes = PREFERRED_MAX_UPLOAD_BYTES,
                    hardMaxBytes = MAX_UPLOAD_BYTES,
                    extractPreview = true,
                )
            }
        } catch (error: Throwable) {
            if (!decoded.bitmap.isRecycled) {
                decoded.bitmap.recycle()
            }
            throw error
        }

        val clearBitmap = compressionResult.previewBitmap
        val compressed = compressionResult.jpegBytes
        try {
            currentCoroutineContext().ensureActive()
            val blurredBitmap = clearBitmap?.let { preview ->
                withContext(Dispatchers.Default) {
                    createBlurredBitmap(preview)
                }
            }
            currentCoroutineContext().ensureActive()

            if (compressed != null && compressed.size <= MAX_UPLOAD_BYTES) {
                val compressedSha256 = withContext(Dispatchers.Default) {
                    AesGcmCrypto.sha256Hex(compressed)
                }
                return StagedCaseEvidence(
                    filename = defaultFilename("image/jpeg"),
                    mimeType = "image/jpeg",
                    sha256Hash = compressedSha256,
                    byteCount = compressed.size.toLong(),
                    uploadBytes = compressed,
                    blurredPreview = blurredBitmap?.asImageBitmap(),
                    clearPreview = clearBitmap?.asImageBitmap(),
                    isVideo = false,
                    isFromVault = false,
                    isSensitiveUnder18 = false,
                )
            }

            return StagedCaseEvidence(
                filename = defaultFilename(effectiveFallbackMime),
                mimeType = effectiveFallbackMime,
                sha256Hash = rawSha256,
                byteCount = rawByteCount,
                uploadBytes = null,
                blurredPreview = blurredBitmap?.asImageBitmap(),
                clearPreview = clearBitmap?.asImageBitmap(),
                isVideo = false,
                isFromVault = false,
                isSensitiveUnder18 = false,
            )
        } catch (error: Throwable) {
            if (compressed != null) {
                Arrays.fill(compressed, 0.toByte())
            }
            clearBitmap?.recycle()
            throw error
        }
    }

    private suspend fun stageImageBytes(
        rawBytes: ByteArray,
        rawSha256: String,
        suggestedMime: String,
    ): StagedCaseEvidence {
        val magicMime = detectMimeFromMagicBytes(rawBytes, minOf(rawBytes.size, HEADER_SNIFF_BYTES))
        val bounds = probeImageBounds(rawBytes)
        if (Build.VERSION.SDK_INT != 0) {
            if (bounds.longestSide <= 0) {
                throw CaseEvidenceError.Unreadable
            }
        } else if (magicMime == null || !magicMime.startsWith("image/")) {
            throw CaseEvidenceError.Unreadable
        }

        val detectedMime = when {
            magicMime != null && magicMime.startsWith("image/") -> magicMime
            bounds.outMimeType != null && bounds.outMimeType.startsWith("image/") -> bounds.outMimeType
            suggestedMime.startsWith("image/") -> suggestedMime
            else -> "image/jpeg"
        }
        val isAllowedMime = detectedMime in ALLOWED_IMAGE_MIME_TYPES
        val isAnimatedGif = detectedMime == "image/gif" && isAnimatedGif(rawBytes)
        val longestSide = bounds.longestSide

        val needsCompression = !isAllowedMime ||
            (!isAnimatedGif && (rawBytes.size > PREFERRED_MAX_UPLOAD_BYTES || longestSide > PREFERRED_MAX_UPLOAD_DIMENSION)) ||
            rawBytes.size > MAX_UPLOAD_BYTES

        if (!needsCompression && isAllowedMime && rawBytes.size <= MAX_UPLOAD_BYTES) {
            val clearBitmap = decodeScaledBitmap(rawBytes, PREVIEW_MAX_DIMENSION)
            currentCoroutineContext().ensureActive()
            val blurredBitmap = clearBitmap?.let { preview -> createBlurredBitmap(preview) }
            currentCoroutineContext().ensureActive()
            return StagedCaseEvidence(
                filename = defaultFilename(detectedMime),
                mimeType = detectedMime,
                sha256Hash = rawSha256,
                byteCount = rawBytes.size.toLong(),
                uploadBytes = rawBytes,
                blurredPreview = blurredBitmap?.asImageBitmap(),
                clearPreview = clearBitmap?.asImageBitmap(),
                isVideo = false,
                isFromVault = false,
                isSensitiveUnder18 = false,
            )
        }

        val compressionResult = compressImageToJpeg(
            imageData = rawBytes,
            preferredMaxBytes = PREFERRED_MAX_UPLOAD_BYTES,
            hardMaxBytes = MAX_UPLOAD_BYTES,
            extractPreview = true,
        )
        currentCoroutineContext().ensureActive()

        val clearBitmap = compressionResult.previewBitmap
            ?: decodeScaledBitmap(rawBytes, PREVIEW_MAX_DIMENSION)
        currentCoroutineContext().ensureActive()
        val blurredBitmap = clearBitmap?.let { preview -> createBlurredBitmap(preview) }
        currentCoroutineContext().ensureActive()
        val compressed = compressionResult.jpegBytes

        if (compressed != null && compressed.size <= MAX_UPLOAD_BYTES) {
            val useCompressed = !isAllowedMime ||
                rawBytes.size > MAX_UPLOAD_BYTES ||
                longestSide > PREFERRED_MAX_UPLOAD_DIMENSION ||
                compressed.size < rawBytes.size
            if (useCompressed) {
                val compressedSha256 = AesGcmCrypto.sha256Hex(compressed)
                Arrays.fill(rawBytes, 0.toByte())
                return StagedCaseEvidence(
                    filename = defaultFilename("image/jpeg"),
                    mimeType = "image/jpeg",
                    sha256Hash = compressedSha256,
                    byteCount = compressed.size.toLong(),
                    uploadBytes = compressed,
                    blurredPreview = blurredBitmap?.asImageBitmap(),
                    clearPreview = clearBitmap?.asImageBitmap(),
                    isVideo = false,
                    isFromVault = false,
                    isSensitiveUnder18 = false,
                )
            }
            Arrays.fill(compressed, 0.toByte())
        }

        if (isAllowedMime && rawBytes.size <= MAX_UPLOAD_BYTES) {
            return StagedCaseEvidence(
                filename = defaultFilename(detectedMime),
                mimeType = detectedMime,
                sha256Hash = rawSha256,
                byteCount = rawBytes.size.toLong(),
                uploadBytes = rawBytes,
                blurredPreview = blurredBitmap?.asImageBitmap(),
                clearPreview = clearBitmap?.asImageBitmap(),
                isVideo = false,
                isFromVault = false,
                isSensitiveUnder18 = false,
            )
        }

        val fallbackMime = if (isAllowedMime) detectedMime else "application/octet-stream"
        val rawLength = rawBytes.size.toLong()
        Arrays.fill(rawBytes, 0.toByte())
        return StagedCaseEvidence(
            filename = defaultFilename(fallbackMime),
            mimeType = fallbackMime,
            sha256Hash = rawSha256,
            byteCount = rawLength,
            uploadBytes = null,
            blurredPreview = blurredBitmap?.asImageBitmap(),
            clearPreview = clearBitmap?.asImageBitmap(),
            isVideo = false,
            isFromVault = false,
            isSensitiveUnder18 = false,
            strippedForSensitivity = false,
            metadataOnlyDueToFormat = !isAllowedMime,
        )
    }

    private suspend fun loadVaultThumbnailSafely(
        vault: EvidenceVaultStore,
        item: VaultItem,
        maxDimension: Int,
    ): Bitmap? {
        return try {
            vault.loadThumbnailBitmap(item, maxDimension)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            null
        }
    }

    private suspend fun loadVaultVideoPreviewBitmap(
        vault: EvidenceVaultStore,
        item: VaultItem,
    ): Bitmap? {
        vault.cachedThumbnailBitmap(item.id, EvidenceVaultStore.PERSISTED_VIDEO_POSTER_DIMENSION)
            ?.let { return it }
        return loadVaultThumbnailSafely(
            vault = vault,
            item = item,
            maxDimension = EvidenceVaultStore.PERSISTED_VIDEO_POSTER_DIMENSION,
        )
    }

    private suspend fun loadOrCreateVaultBlurredBitmap(
        vault: EvidenceVaultStore,
        item: VaultItem,
        clearBitmap: Bitmap?,
    ): Bitmap? {
        vault.cachedBlurredThumbnailBitmap(item.id, EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION)
            ?.let { return it }
        val loaded = try {
            vault.loadBlurredThumbnailBitmap(item, EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            null
        }
        if (loaded != null) {
            return loaded
        }
        return if (clearBitmap != null) {
            withContext(Dispatchers.Default) {
                createBlurredBitmap(clearBitmap)
            }
        } else {
            null
        }
    }

    private fun queryUriMetadata(context: Context, uri: Uri): UriMetadata {
        val resolver = context.contentResolver
        val declaredMime = runCatching {
            resolver.getType(uri)?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
        }.getOrNull()?.takeIf { mime -> mime.isNotEmpty() }

        var displayName: String? = null
        runCatching {
            resolver.query(
                uri,
                arrayOf(OpenableColumns.DISPLAY_NAME),
                null,
                null,
                null,
            )?.use { cursor ->
                if (cursor.moveToFirst()) {
                    val nameIndex = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    if (nameIndex >= 0) {
                        displayName = cursor.getString(nameIndex)
                    }
                }
            }
        }

        val rawName = displayName?.takeIf { name -> name.isNotBlank() }
            ?: uri.lastPathSegment.orEmpty()
        val extension = rawName.substringAfterLast('.', "")
            .trim()
            .lowercase(Locale.ROOT)
            .takeIf { candidateExtension ->
                candidateExtension.length in 1..10 &&
                    candidateExtension != rawName.lowercase(Locale.ROOT)
            }
            .orEmpty()

        return UriMetadata(
            declaredMime = declaredMime,
            extension = extension,
        )
    }

    internal fun resolveEffectiveMime(
        declaredMime: String?,
        extension: String,
        sniffedMime: String?,
        isSensitive: Boolean,
    ): String {
        val cleanDeclared = declaredMime?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { mime -> mime.isNotEmpty() }
        val extensionMime = extensionToMimeType(extension)
        val candidate = when {
            cleanDeclared != null && cleanDeclared != "application/octet-stream" -> cleanDeclared
            sniffedMime != null -> sniffedMime
            extensionMime != null -> extensionMime
            else -> null
        }

        if (candidate != null && candidate.startsWith("video/")) {
            return canonicalVideoMime(candidate, extension)
        }
        if (extension in ALLOWED_VIDEO_EXTENSIONS) {
            return videoMimeTypeForExtension(extension) ?: "application/octet-stream"
        }
        if (candidate != null && candidate in ALLOWED_IMAGE_MIME_TYPES) {
            return candidate
        }
        if (isSensitive) {
            return "application/octet-stream"
        }
        return candidate ?: "image/jpeg"
    }

    internal fun resolveUploadableVideoMime(rawMime: String): String? {
        val normalized = normalizeMimeType(rawMime)
        return normalized.takeIf { candidate -> candidate in ALLOWED_VIDEO_MIME_TYPES }
    }

    internal fun resolveMetadataOnlyMime(rawMime: String): String {
        val normalized = normalizeMimeType(rawMime)
        return if (
            normalized in ALLOWED_IMAGE_MIME_TYPES ||
            normalized in ALLOWED_VIDEO_MIME_TYPES
        ) {
            normalized
        } else {
            "application/octet-stream"
        }
    }

    private fun canonicalVideoMime(rawMime: String, extension: String): String {
        if (rawMime in ALLOWED_VIDEO_MIME_TYPES) {
            return rawMime
        }
        return when (rawMime) {
            "video/3gpp",
            "video/x-matroska" -> rawMime
            else -> videoMimeTypeForExtension(extension) ?: rawMime
        }
    }

    private fun videoMimeTypeForExtension(extension: String): String? {
        return when (extension.lowercase(Locale.ROOT)) {
            "mp4" -> "video/mp4"
            "mov" -> "video/quicktime"
            "m4v" -> "video/x-m4v"
            "webm" -> "video/webm"
            "3gp" -> "video/3gpp"
            "mkv" -> "video/x-matroska"
            else -> null
        }
    }

    private fun extensionToMimeType(extension: String): String? {
        if (extension.isEmpty()) {
            return null
        }
        val mapped = when (extension) {
            "jpg", "jpeg" -> "image/jpeg"
            "png" -> "image/png"
            "webp" -> "image/webp"
            "gif" -> "image/gif"
            "heic" -> "image/heic"
            "heif" -> "image/heif"
            "mp4" -> "video/mp4"
            "mov" -> "video/quicktime"
            "m4v" -> "video/x-m4v"
            "webm" -> "video/webm"
            "3gp" -> "video/3gpp"
            "mkv" -> "video/x-matroska"
            else -> runCatching {
                MimeTypeMap.getSingleton().getMimeTypeFromExtension(extension)
            }.getOrNull()
        }
        return mapped?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)?.takeIf { it.isNotEmpty() }
    }

    private fun defaultFilename(mimeType: String): String {
        val normalized = normalizeMimeType(mimeType)
        val extension = when (normalized) {
            "image/png" -> "png"
            "image/heic", "image/heif" -> "heic"
            "image/gif" -> "gif"
            "image/webp" -> "webp"
            "video/mp4" -> "mp4"
            "video/quicktime" -> "mov"
            "video/x-m4v" -> "m4v"
            "video/webm" -> "webm"
            "video/3gpp" -> "3gp"
            "video/x-matroska" -> "mkv"
            "application/octet-stream" -> "bin"
            else -> if (normalized.startsWith("video/")) "mp4" else "jpg"
        }
        return "bang-chung.$extension"
    }

    private fun normalizeMimeType(rawMime: String): String {
        val base = rawMime.substringBefore(';').trim().lowercase(Locale.ROOT)
        return base.ifEmpty { "application/octet-stream" }
    }

    internal fun detectMimeFromMagicBytes(bytes: ByteArray, length: Int = bytes.size): String? {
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

    private data class ImageBounds(
        val width: Int,
        val height: Int,
        val outMimeType: String?,
    ) {
        val longestSide: Int
            get() = max(width, height)
    }

    private fun probeImageBounds(imageData: ByteArray): ImageBounds {
        if (Build.VERSION.SDK_INT == 0 || imageData.isEmpty()) {
            return ImageBounds(width = 0, height = 0, outMimeType = null)
        }
        val options = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(imageData, 0, imageData.size, options)
        val mime = options.outMimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { it.isNotEmpty() }
        if (options.outWidth > 0 && options.outHeight > 0) {
            return ImageBounds(
                width = options.outWidth,
                height = options.outHeight,
                outMimeType = mime,
            )
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            var measuredWidth = 0
            var measuredHeight = 0
            var measuredMime: String? = mime
            val decoded = try {
                val source = ImageDecoder.createSource(ByteBuffer.wrap(imageData))
                ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                    measuredWidth = info.size.width
                    measuredHeight = info.size.height
                    measuredMime = info.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                        .takeIf { it.isNotEmpty() } ?: measuredMime
                    decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    decoder.setTargetSize(1, 1)
                }
            } catch (_: Throwable) {
                null
            }
            decoded?.recycle()
            if (measuredWidth > 0 && measuredHeight > 0) {
                return ImageBounds(
                    width = measuredWidth,
                    height = measuredHeight,
                    outMimeType = measuredMime,
                )
            }
        }
        return ImageBounds(width = 0, height = 0, outMimeType = mime)
    }

    private fun isAnimatedGif(bytes: ByteArray): Boolean {
        if (bytes.size < 14) {
            return false
        }
        if (bytes[0] != 'G'.code.toByte() ||
            bytes[1] != 'I'.code.toByte() ||
            bytes[2] != 'F'.code.toByte() ||
            bytes[3] != '8'.code.toByte()
        ) {
            return false
        }
        var offset = 10
        val packedFields = bytes[offset].toInt() and 0xFF
        offset += 3
        if ((packedFields and 0x80) != 0) {
            val tableSize = 3 * (1 shl ((packedFields and 0x07) + 1))
            offset += tableSize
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
                        val localTableSize = 3 * (1 shl ((imagePacked and 0x07) + 1))
                        offset += localTableSize
                    }
                    if (offset >= bytes.size) {
                        return false
                    }
                    offset += 1
                    offset = skipGifSubBlocks(bytes, offset)
                }
                0x21 -> {
                    if (offset >= bytes.size) {
                        return false
                    }
                    offset += 1
                    offset = skipGifSubBlocks(bytes, offset)
                }
                0x3B -> return false
                else -> return false
            }
        }
        return false
    }

    private fun skipGifSubBlocks(bytes: ByteArray, startOffset: Int): Int {
        var offset = startOffset
        while (offset < bytes.size) {
            val subBlockSize = bytes[offset].toInt() and 0xFF
            offset += 1
            if (subBlockSize == 0) {
                return offset
            }
            offset += subBlockSize
        }
        return bytes.size
    }

    private suspend fun compressImageToJpeg(
        imageData: ByteArray,
        preferredMaxBytes: Int,
        hardMaxBytes: Int,
        extractPreview: Boolean,
    ): ProgressiveCompressionResult {
        if (imageData.isEmpty() || hardMaxBytes <= 0 || Build.VERSION.SDK_INT == 0) {
            return ProgressiveCompressionResult(jpegBytes = null, previewBitmap = null)
        }
        val decoded = decodeScaledBitmap(imageData, COMPRESSION_DIMENSIONS.first())
            ?: return ProgressiveCompressionResult(jpegBytes = null, previewBitmap = null)
        return compressBitmapToJpeg(
            initialBitmap = decoded,
            preferredMaxBytes = preferredMaxBytes,
            hardMaxBytes = hardMaxBytes,
            extractPreview = extractPreview,
        )
    }

    private suspend fun compressBitmapToJpeg(
        initialBitmap: Bitmap,
        preferredMaxBytes: Int,
        hardMaxBytes: Int,
        extractPreview: Boolean,
    ): ProgressiveCompressionResult {
        var currentBitmap: Bitmap = initialBitmap
        var preferredMatch: ByteArray? = null
        var bestUnderMaxBytes: ByteArray? = null
        val outputBuffer = ByteArrayOutputStream(COMPRESSION_BUFFER_INITIAL_BYTES)
        try {
            var stepIndex = -1
            while (preferredMatch == null) {
                if (stepIndex >= 0) {
                    if (stepIndex >= COMPRESSION_DIMENSIONS.size) {
                        break
                    }
                    val maxDimension = COMPRESSION_DIMENSIONS[stepIndex]
                    val currentLongest = max(currentBitmap.width, currentBitmap.height)
                    if (maxDimension >= currentLongest) {
                        stepIndex += 1
                        continue
                    }
                    currentCoroutineContext().ensureActive()
                    val scaled = scaleBitmapDownIfNeeded(currentBitmap, maxDimension)
                    if (scaled !== currentBitmap) {
                        currentBitmap.recycle()
                        currentBitmap = scaled
                    }
                }
                for (quality in COMPRESSION_QUALITIES) {
                    currentCoroutineContext().ensureActive()
                    outputBuffer.reset()
                    val clampedQuality = quality.coerceIn(1, 100)
                    val compressed = currentBitmap.compress(
                        Bitmap.CompressFormat.JPEG,
                        clampedQuality,
                        outputBuffer,
                    )
                    if (!compressed) {
                        continue
                    }
                    val size = outputBuffer.size()
                    if (size <= 0) {
                        continue
                    }
                    if (size <= preferredMaxBytes) {
                        preferredMatch = outputBuffer.toByteArray()
                        break
                    }
                    if (size <= hardMaxBytes && bestUnderMaxBytes == null) {
                        bestUnderMaxBytes = outputBuffer.toByteArray()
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

            val previewBitmap = if (extractPreview) {
                val preview = scaleBitmapDownIfNeeded(currentBitmap, PREVIEW_MAX_DIMENSION)
                if (preview !== currentBitmap) {
                    currentBitmap.recycle()
                }
                preview
            } else {
                currentBitmap.recycle()
                null
            }
            return ProgressiveCompressionResult(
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
        }
    }

    private fun decodeScaledBitmapFromUri(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): DecodedUriImage? {
        if (Build.VERSION.SDK_INT == 0 || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            decodeUriWithImageDecoder(context, uri, maxDimension)?.let { return it }
        }
        return decodeUriWithBitmapFactory(context, uri, maxDimension)
    }

    private fun decodeUriWithImageDecoder(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): DecodedUriImage? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) {
            return null
        }
        return try {
            var measuredMime: String? = null
            val source = ImageDecoder.createSource(context.contentResolver, uri)
            val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                measuredMime = info.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                    .takeIf { it.isNotEmpty() }
                val width = info.size.width
                val height = info.size.height
                val longestSide = max(width, height)
                if (longestSide > maxDimension && longestSide > 0) {
                    val scale = maxDimension.toFloat() / longestSide.toFloat()
                    val targetWidth = max(1, (width * scale).roundToInt())
                    val targetHeight = max(1, (height * scale).roundToInt())
                    decoder.setTargetSize(targetWidth, targetHeight)
                }
            }
            DecodedUriImage(bitmap = bitmap, outMimeType = measuredMime)
        } catch (_: Throwable) {
            null
        }
    }

    private fun decodeUriWithBitmapFactory(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): DecodedUriImage? {
        val resolver = context.contentResolver
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        val measured = try {
            resolver.openInputStream(uri)?.use { stream ->
                BitmapFactory.decodeStream(stream, null, bounds)
                true
            } ?: false
        } catch (_: Throwable) {
            false
        }
        if (!measured) {
            return null
        }
        val rawWidth = bounds.outWidth
        val rawHeight = bounds.outHeight
        if (rawWidth <= 0 || rawHeight <= 0) {
            return null
        }
        val mime = bounds.outMimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { it.isNotEmpty() }
        var sampleSize = 1
        while (max(rawWidth / (sampleSize * 2), rawHeight / (sampleSize * 2)) >= maxDimension) {
            sampleSize *= 2
        }
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val decoded = try {
            resolver.openInputStream(uri)?.use { stream ->
                BitmapFactory.decodeStream(stream, null, decodeOptions)
            }
        } catch (_: Throwable) {
            null
        } ?: return null
        val orientation = if (mime == null || mime == "image/jpeg") {
            readJpegExifOrientationFromUri(context, uri)
        } else {
            1
        }
        val oriented = applyJpegOrientationIfNeeded(decoded, orientation)
        if (oriented !== decoded) {
            decoded.recycle()
        }
        val scaled = scaleBitmapDownIfNeeded(oriented, maxDimension)
        if (scaled !== oriented) {
            oriented.recycle()
        }
        return DecodedUriImage(bitmap = scaled, outMimeType = mime)
    }

    internal fun readJpegExifOrientationFromUri(context: Context, uri: Uri): Int {
        val buffer = ByteArray(EXIF_HEADER_PROBE_BYTES)
        return try {
            val totalRead = context.contentResolver.openInputStream(uri)?.use { stream ->
                var offset = 0
                while (offset < buffer.size) {
                    val bytesRead = stream.read(buffer, offset, buffer.size - offset)
                    if (bytesRead < 0) {
                        break
                    }
                    offset += bytesRead
                }
                offset
            } ?: 0
            if (totalRead < 12) {
                1
            } else {
                val slice = if (totalRead == buffer.size) buffer else buffer.copyOf(totalRead)
                try {
                    readJpegExifOrientation(slice)
                } finally {
                    if (slice !== buffer) {
                        Arrays.fill(slice, 0.toByte())
                    }
                }
            }
        } catch (_: Throwable) {
            1
        } finally {
            Arrays.fill(buffer, 0.toByte())
        }
    }

    private fun decodeScaledBitmap(imageData: ByteArray, maxDimension: Int): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || imageData.isEmpty() || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            decodeWithImageDecoder(imageData, maxDimension)?.let { return it }
        }
        return decodeWithBitmapFactory(imageData, maxDimension)
    }

    private fun decodeWithImageDecoder(imageData: ByteArray, maxDimension: Int): Bitmap? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) {
            return null
        }
        return try {
            val source = ImageDecoder.createSource(ByteBuffer.wrap(imageData))
            ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                val width = info.size.width
                val height = info.size.height
                val longestSide = max(width, height)
                if (longestSide > maxDimension && longestSide > 0) {
                    val scale = maxDimension.toFloat() / longestSide.toFloat()
                    val targetWidth = max(1, (width * scale).roundToInt())
                    val targetHeight = max(1, (height * scale).roundToInt())
                    decoder.setTargetSize(targetWidth, targetHeight)
                }
            }
        } catch (_: Throwable) {
            null
        }
    }

    private fun decodeWithBitmapFactory(imageData: ByteArray, maxDimension: Int): Bitmap? {
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(imageData, 0, imageData.size, bounds)
        val rawWidth = bounds.outWidth
        val rawHeight = bounds.outHeight
        if (rawWidth <= 0 || rawHeight <= 0) {
            return null
        }
        var sampleSize = 1
        while (max(rawWidth / (sampleSize * 2), rawHeight / (sampleSize * 2)) >= maxDimension) {
            sampleSize *= 2
        }
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val decoded = BitmapFactory.decodeByteArray(imageData, 0, imageData.size, decodeOptions)
            ?: return null
        val oriented = applyJpegOrientationIfNeeded(decoded, readJpegExifOrientation(imageData))
        if (oriented !== decoded) {
            decoded.recycle()
        }
        val scaled = scaleBitmapDownIfNeeded(oriented, maxDimension)
        if (scaled !== oriented) {
            oriented.recycle()
        }
        return scaled
    }

    private fun extractVideoPreviewBitmap(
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
            } catch (_: Throwable) {
                context.contentResolver.openFileDescriptor(uri, "r")?.use { descriptor ->
                    retriever.setDataSource(descriptor.fileDescriptor)
                    true
                } ?: false
            }
            if (!attached) {
                return null
            }
            rawFrame = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
                retriever.getScaledFrameAtTime(
                    0L,
                    MediaMetadataRetriever.OPTION_CLOSEST_SYNC,
                    maxDimension,
                    maxDimension,
                )
            } else {
                retriever.getFrameAtTime(0L, MediaMetadataRetriever.OPTION_CLOSEST_SYNC)
            }
            val frame = rawFrame ?: return null
            val scaled = scaleBitmapDownIfNeeded(frame, maxDimension)
            if (scaled !== frame) {
                frame.recycle()
                rawFrame = null
            }
            scaled
        } catch (_: Throwable) {
            rawFrame?.recycle()
            null
        } finally {
            try {
                retriever.release()
            } catch (_: Throwable) {
            }
        }
    }

    private fun scaleBitmapDownIfNeeded(source: Bitmap, maxDimension: Int): Bitmap {
        val width = source.width
        val height = source.height
        val longestSide = max(width, height)
        if (longestSide <= maxDimension || longestSide <= 0) {
            return source
        }
        val scale = maxDimension.toFloat() / longestSide.toFloat()
        val targetWidth = max(1, (width * scale).roundToInt())
        val targetHeight = max(1, (height * scale).roundToInt())
        return Bitmap.createScaledBitmap(source, targetWidth, targetHeight, true)
    }

    private fun createBlurredBitmap(source: Bitmap): Bitmap? {
        val sourceWidth = source.width
        val sourceHeight = source.height
        if (sourceWidth <= 0 || sourceHeight <= 0) {
            return null
        }
        val softwareSource = if (source.config != Bitmap.Config.ARGB_8888) {
            source.copy(Bitmap.Config.ARGB_8888, false) ?: return null
        } else {
            source
        }
        val ownsSoftwareSource = softwareSource !== source
        var scaled: Bitmap? = null
        return try {
            val longestSide = max(sourceWidth, sourceHeight)
            val scale = (BLUR_MAX_DIMENSION.toFloat() / longestSide.toFloat()).coerceAtMost(1f)
            val targetWidth = max(4, (sourceWidth * scale).roundToInt())
            val targetHeight = max(4, (sourceHeight * scale).roundToInt())
            val resized = Bitmap.createScaledBitmap(softwareSource, targetWidth, targetHeight, true)
            scaled = resized
            applyGaussianBlur(resized, BLUR_RADIUS)
        } finally {
            if (scaled != null && scaled !== softwareSource) {
                scaled.recycle()
            }
            if (ownsSoftwareSource) {
                softwareSource.recycle()
            }
        }
    }

    private fun applyGaussianBlur(source: Bitmap, radius: Int): Bitmap? {
        val width = source.width
        val height = source.height
        if (width <= 0 || height <= 0) {
            return null
        }
        val effectiveRadius = radius.coerceAtLeast(1)
        val inputPixels = IntArray(width * height)
        source.getPixels(inputPixels, 0, width, 0, 0, width, height)
        val kernel = buildGaussianKernel(effectiveRadius)
        val horizontalPixels = IntArray(width * height)
        val outputPixels = IntArray(width * height)

        for (row in 0 until height) {
            val rowOffset = row * width
            for (column in 0 until width) {
                var redSum = 0f
                var greenSum = 0f
                var blueSum = 0f
                for (offset in -effectiveRadius..effectiveRadius) {
                    val sampleColumn = (column + offset).coerceIn(0, width - 1)
                    val pixel = inputPixels[rowOffset + sampleColumn]
                    val weight = kernel[offset + effectiveRadius]
                    redSum += ((pixel ushr 16) and 0xFF) * weight
                    greenSum += ((pixel ushr 8) and 0xFF) * weight
                    blueSum += (pixel and 0xFF) * weight
                }
                val red = redSum.roundToInt().coerceIn(0, 255)
                val green = greenSum.roundToInt().coerceIn(0, 255)
                val blue = blueSum.roundToInt().coerceIn(0, 255)
                horizontalPixels[rowOffset + column] =
                    (0xFF shl 24) or (red shl 16) or (green shl 8) or blue
            }
        }

        for (row in 0 until height) {
            val rowOffset = row * width
            for (column in 0 until width) {
                var redSum = 0f
                var greenSum = 0f
                var blueSum = 0f
                for (offset in -effectiveRadius..effectiveRadius) {
                    val sampleRow = (row + offset).coerceIn(0, height - 1)
                    val pixel = horizontalPixels[sampleRow * width + column]
                    val weight = kernel[offset + effectiveRadius]
                    redSum += ((pixel ushr 16) and 0xFF) * weight
                    greenSum += ((pixel ushr 8) and 0xFF) * weight
                    blueSum += (pixel and 0xFF) * weight
                }
                val red = redSum.roundToInt().coerceIn(0, 255)
                val green = greenSum.roundToInt().coerceIn(0, 255)
                val blue = blueSum.roundToInt().coerceIn(0, 255)
                outputPixels[rowOffset + column] =
                    (0xFF shl 24) or (red shl 16) or (green shl 8) or blue
            }
        }

        val blurred = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
        blurred.setPixels(outputPixels, 0, width, 0, 0, width, height)
        return blurred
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

    internal fun applyJpegOrientationIfNeeded(bitmap: Bitmap, orientation: Int): Bitmap {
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

    internal fun readJpegExifOrientation(bytes: ByteArray): Int {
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
                if (
                    bytes[exifStart] == 'E'.code.toByte() &&
                    bytes[exifStart + 1] == 'x'.code.toByte() &&
                    bytes[exifStart + 2] == 'i'.code.toByte() &&
                    bytes[exifStart + 3] == 'f'.code.toByte() &&
                    bytes[exifStart + 4] == 0.toByte() &&
                    bytes[exifStart + 5] == 0.toByte()
                ) {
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

    private fun toHexString(bytes: ByteArray): String {
        val chars = CharArray(bytes.size * 2)
        for (index in bytes.indices) {
            val unsignedByte = bytes[index].toInt() and 0xFF
            chars[index * 2] = HEX_DIGITS[unsignedByte ushr 4]
            chars[index * 2 + 1] = HEX_DIGITS[unsignedByte and 0x0F]
        }
        return String(chars)
    }
}
