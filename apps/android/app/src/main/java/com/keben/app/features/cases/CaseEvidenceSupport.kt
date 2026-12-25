package com.keben.app.features.cases

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.keben.app.core.media.MediaBitmapSupport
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
    val vaultSourceItem: VaultItem? = null,
) {
    val hasUploadPayload: Boolean
        get() = !isSensitiveUnder18 && (uploadBytes != null || vaultSourceItem != null)

    fun strippedForSensitiveMode(): StagedCaseEvidence = copy(
        uploadBytes = null,
        vaultSourceItem = null,
        blurredPreview = null,
        clearPreview = null,
        isSensitiveUnder18 = true,
        strippedForSensitivity = strippedForSensitivity || uploadBytes != null || vaultSourceItem != null,
    )

    override fun equals(other: Any?): Boolean {
        if (this === other) {
            return true
        }
        if (other !is StagedCaseEvidence) {
            return false
        }
        val uploadBytesPresenceMatches = (uploadBytes != null) == (other.uploadBytes != null) &&
            (uploadBytes?.size ?: 0) == (other.uploadBytes?.size ?: 0)
        return filename == other.filename &&
            mimeType == other.mimeType &&
            sha256Hash == other.sha256Hash &&
            byteCount == other.byteCount &&
            uploadBytesPresenceMatches &&
            blurredPreview == other.blurredPreview &&
            clearPreview == other.clearPreview &&
            isVideo == other.isVideo &&
            isFromVault == other.isFromVault &&
            isSensitiveUnder18 == other.isSensitiveUnder18 &&
            strippedForSensitivity == other.strippedForSensitivity &&
            metadataOnlyDueToFormat == other.metadataOnlyDueToFormat &&
            vaultSourceItem == other.vaultSourceItem
    }

    override fun hashCode(): Int {
        var result = filename.hashCode()
        result = 31 * result + mimeType.hashCode()
        result = 31 * result + sha256Hash.hashCode()
        result = 31 * result + byteCount.hashCode()
        result = 31 * result + (uploadBytes != null).hashCode()
        result = 31 * result + (uploadBytes?.size ?: 0)
        result = 31 * result + (blurredPreview?.hashCode() ?: 0)
        result = 31 * result + (clearPreview?.hashCode() ?: 0)
        result = 31 * result + isVideo.hashCode()
        result = 31 * result + isFromVault.hashCode()
        result = 31 * result + isSensitiveUnder18.hashCode()
        result = 31 * result + strippedForSensitivity.hashCode()
        result = 31 * result + metadataOnlyDueToFormat.hashCode()
        result = 31 * result + (vaultSourceItem?.hashCode() ?: 0)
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
    private const val MAX_IMAGE_READ_BYTES: Int = 50 * 1024 * 1024
    private const val PREVIEW_MAX_DIMENSION: Int = 640
    private const val BLUR_MAX_DIMENSION: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION
    private const val BLUR_RADIUS: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS
    internal const val HEADER_SNIFF_BYTES: Int = MediaBitmapSupport.HEADER_SNIFF_BYTES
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

        if (item.isVideo) {
            val uploadableVideoMime = resolveUploadableVideoMime(cleanMime)
            val effectiveMime = uploadableVideoMime ?: "application/octet-stream"
            val estimatedSize = vault.estimatePlaintextByteSize(item)
            currentCoroutineContext().ensureActive()
            if (!vault.isUnlocked.value) {
                throw VaultError.Locked
            }
            val canUploadVideo = uploadableVideoMime != null &&
                (estimatedSize == null || estimatedSize <= MAX_UPLOAD_BYTES.toLong())
            val clearBitmap = loadVaultVideoPreviewBitmap(vault, item)
            currentCoroutineContext().ensureActive()
            val blurredBitmap = loadOrCreateVaultBlurredBitmap(vault, item, clearBitmap)
            currentCoroutineContext().ensureActive()
            if (!vault.isUnlocked.value) {
                throw VaultError.Locked
            }
            return StagedCaseEvidence(
                filename = if (uploadableVideoMime != null) item.filename else defaultFilename(effectiveMime),
                mimeType = effectiveMime,
                sha256Hash = item.sha256Hash,
                byteCount = estimatedSize ?: 0L,
                uploadBytes = null,
                blurredPreview = blurredBitmap?.asImageBitmap(),
                clearPreview = clearBitmap?.asImageBitmap(),
                isVideo = true,
                isFromVault = true,
                isSensitiveUnder18 = false,
                strippedForSensitivity = false,
                metadataOnlyDueToFormat = uploadableVideoMime == null,
                vaultSourceItem = if (canUploadVideo) item else null,
            )
        }

        val isAllowedMime = cleanMime in ALLOWED_IMAGE_MIME_TYPES
        val estimatedSize = vault.estimatePlaintextByteSize(item)
        currentCoroutineContext().ensureActive()
        if (!vault.isUnlocked.value) {
            throw VaultError.Locked
        }
        val clearBitmap = loadVaultThumbnailSafely(vault, item, PREVIEW_MAX_DIMENSION)
        currentCoroutineContext().ensureActive()
        val blurredBitmap = loadOrCreateVaultBlurredBitmap(vault, item, clearBitmap)
        currentCoroutineContext().ensureActive()
        if (!vault.isUnlocked.value) {
            throw VaultError.Locked
        }
        val effectiveMime = if (isAllowedMime) cleanMime else "image/jpeg"
        val effectiveFilename = if (isAllowedMime) item.filename else defaultFilename("image/jpeg")
        return StagedCaseEvidence(
            filename = effectiveFilename,
            mimeType = effectiveMime,
            sha256Hash = item.sha256Hash,
            byteCount = estimatedSize ?: 0L,
            uploadBytes = null,
            blurredPreview = blurredBitmap?.asImageBitmap(),
            clearPreview = clearBitmap?.asImageBitmap(),
            isVideo = false,
            isFromVault = true,
            isSensitiveUnder18 = false,
            strippedForSensitivity = false,
            metadataOnlyDueToFormat = false,
            vaultSourceItem = item,
        )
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
        vault: EvidenceVaultStore? = null,
    ): CaseAttachment {
        val isSensitive = evidence.isSensitiveUnder18
        val trimmedNote = note.trim()
        val normalizedEvidenceMime = normalizeMimeType(evidence.mimeType)
        val unsupportedVideoUpload = evidence.isVideo && normalizedEvidenceMime !in ALLOWED_VIDEO_MIME_TYPES

        suspend fun uploadMetadataFallback(): CaseAttachment {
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

        if (isSensitive || forceMetadataOnly || !evidence.hasUploadPayload || unsupportedVideoUpload) {
            return uploadMetadataFallback()
        }

        val safeNote = CaseTextFormat.truncateUnicodeScalars(trimmedNote, MAX_METADATA_NOTE_SCALARS)
        val vaultSourceItem = evidence.vaultSourceItem
        if (vaultSourceItem != null && evidence.uploadBytes == null) {
            val activeVault = vault ?: throw VaultError.Locked
            val tempFile = activeVault.decryptToTemporaryFile(vaultSourceItem, prefix = "keben-upload-")
            var sanitizedBytes: ByteArray? = null
            return try {
                if (vaultSourceItem.isVideo) {
                    val fileLength = tempFile.length()
                    if (fileLength <= 0L) {
                        throw CaseEvidenceError.Unreadable
                    }
                    if (fileLength > MAX_UPLOAD_BYTES.toLong()) {
                        return uploadMetadataFallback()
                    }
                    api.uploadCaseAttachmentMultipart(
                        caseId = caseId,
                        file = tempFile,
                        filename = evidence.filename,
                        mimeType = evidence.mimeType,
                        metadataNote = safeNote,
                        sha256Hash = evidence.sha256Hash,
                        sensitiveUnder18 = false,
                        auth = session,
                    )
                } else {
                    val sanitized = withContext(Dispatchers.Default) {
                        val activeContext = currentCoroutineContext()
                        MediaBitmapSupport.sanitizeImageFileForUpload(
                            imageFile = tempFile,
                            suggestedMime = normalizedEvidenceMime,
                            maxBytes = MAX_UPLOAD_BYTES,
                            preferredMaxBytes = PREFERRED_MAX_UPLOAD_BYTES,
                            maxPreferredDimension = PREFERRED_MAX_UPLOAD_DIMENSION,
                            dimensions = COMPRESSION_DIMENSIONS,
                            qualities = COMPRESSION_QUALITIES,
                            sha256Provider = AesGcmCrypto::sha256Hex,
                            checkCancellation = { activeContext.ensureActive() },
                        )
                    } ?: return uploadMetadataFallback()
                    sanitizedBytes = sanitized.bytes
                    api.uploadCaseAttachmentMultipart(
                        caseId = caseId,
                        fileData = sanitized.bytes,
                        filename = sanitized.filename,
                        mimeType = sanitized.mimeType,
                        metadataNote = safeNote,
                        sha256Hash = sanitized.sha256Hex,
                        sensitiveUnder18 = false,
                        auth = session,
                    )
                }
            } finally {
                sanitizedBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
                activeVault.deleteTemporaryFileAsync(tempFile)
            }
        }

        val rawBytes = evidence.uploadBytes ?: return uploadMetadataFallback()
        if (rawBytes.isEmpty()) {
            throw CaseEvidenceError.Unreadable
        }
        if (rawBytes.size > MAX_UPLOAD_BYTES) {
            throw CaseEvidenceError.ExceedsMaxSize
        }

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
        if (evidence.metadataOnlyDueToFormat) {
            val subject = if (evidence.isVideo) "Định dạng video" else "Định dạng tệp"
            return if (forReportFlow) {
                "$subject chưa hỗ trợ tải trực tiếp. Khi gửi sẽ chỉ kèm ghi chú và mã SHA-256."
            } else {
                "$subject chưa hỗ trợ tải trực tiếp. Bạn có thể gửi mã SHA-256 hoặc chọn tệp khác."
            }
        }
        if (evidence.byteCount <= MAX_UPLOAD_BYTES.toLong()) {
            return if (forReportFlow) {
                "Không xử lý được ảnh để tải lên. Khi gửi sẽ chỉ kèm ghi chú và mã SHA-256."
            } else {
                "Không xử lý được ảnh để tải lên. Bạn có thể gửi mã SHA-256 hoặc chọn tệp khác."
            }
        }
        val sourceLabel = if (evidence.isFromVault) "Tệp trong Két" else "Tệp"
        return if (forReportFlow) {
            "$sourceLabel vượt quá 5 MB. Khi gửi sẽ chỉ kèm ghi chú và mã SHA-256."
        } else {
            "$sourceLabel vượt quá 5 MB. Bạn có thể gửi mã SHA-256 hoặc chọn tệp nhẹ hơn."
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

    internal suspend fun stageImageBytes(
        rawBytes: ByteArray,
        rawSha256: String,
        suggestedMime: String,
    ): StagedCaseEvidence {
        val magicMime = detectMimeFromMagicBytes(rawBytes, minOf(rawBytes.size, HEADER_SNIFF_BYTES))
        if (MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(rawBytes)) {
            throw CaseEvidenceError.Unreadable
        }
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
        val isAnimatedGif = detectedMime == "image/gif" && MediaBitmapSupport.isAnimatedGif(rawBytes)
        val longestSide = bounds.longestSide

        if (isAnimatedGif && rawBytes.size <= MAX_UPLOAD_BYTES) {
            val strippedGif = MediaBitmapSupport.stripGifMetadata(rawBytes)
            if (strippedGif != null && strippedGif.size <= MAX_UPLOAD_BYTES) {
                var clearBitmap: Bitmap? = null
                var blurredBitmap: Bitmap? = null
                try {
                    clearBitmap = decodeScaledBitmap(strippedGif, PREVIEW_MAX_DIMENSION)
                    currentCoroutineContext().ensureActive()
                    blurredBitmap = clearBitmap?.let { preview -> createBlurredBitmap(preview) }
                    currentCoroutineContext().ensureActive()
                    val sanitizedSha256 = AesGcmCrypto.sha256Hex(strippedGif)
                    Arrays.fill(rawBytes, 0.toByte())
                    return StagedCaseEvidence(
                        filename = defaultFilename("image/gif"),
                        mimeType = "image/gif",
                        sha256Hash = sanitizedSha256,
                        byteCount = strippedGif.size.toLong(),
                        uploadBytes = strippedGif,
                        blurredPreview = blurredBitmap?.asImageBitmap(),
                        clearPreview = clearBitmap?.asImageBitmap(),
                        isVideo = false,
                        isFromVault = false,
                        isSensitiveUnder18 = false,
                    )
                } catch (error: Throwable) {
                    blurredBitmap?.recycle()
                    clearBitmap?.recycle()
                    Arrays.fill(strippedGif, 0.toByte())
                    Arrays.fill(rawBytes, 0.toByte())
                    throw error
                }
            }
        }

        val canUseLosslessContainerStrip = (detectedMime == "image/png" || detectedMime == "image/webp") &&
            rawBytes.size <= PREFERRED_MAX_UPLOAD_BYTES &&
            longestSide <= PREFERRED_MAX_UPLOAD_DIMENSION
        if (canUseLosslessContainerStrip) {
            val stripped = MediaBitmapSupport.stripImageMetadata(
                bytes = rawBytes,
                mimeType = detectedMime,
                requireOrientationOneForJpeg = true,
            )
            if (stripped != null && stripped.size <= MAX_UPLOAD_BYTES) {
                var clearBitmap: Bitmap? = null
                var blurredBitmap: Bitmap? = null
                try {
                    clearBitmap = decodeScaledBitmap(stripped, PREVIEW_MAX_DIMENSION)
                    currentCoroutineContext().ensureActive()
                    blurredBitmap = clearBitmap?.let { preview -> createBlurredBitmap(preview) }
                    currentCoroutineContext().ensureActive()
                    val sanitizedSha256 = AesGcmCrypto.sha256Hex(stripped)
                    Arrays.fill(rawBytes, 0.toByte())
                    return StagedCaseEvidence(
                        filename = defaultFilename(detectedMime),
                        mimeType = detectedMime,
                        sha256Hash = sanitizedSha256,
                        byteCount = stripped.size.toLong(),
                        uploadBytes = stripped,
                        blurredPreview = blurredBitmap?.asImageBitmap(),
                        clearPreview = clearBitmap?.asImageBitmap(),
                        isVideo = false,
                        isFromVault = false,
                        isSensitiveUnder18 = false,
                    )
                } catch (error: Throwable) {
                    blurredBitmap?.recycle()
                    clearBitmap?.recycle()
                    Arrays.fill(stripped, 0.toByte())
                    Arrays.fill(rawBytes, 0.toByte())
                    throw error
                }
            }
        }

        val compressionResult = try {
            compressImageToJpeg(
                imageData = rawBytes,
                preferredMaxBytes = PREFERRED_MAX_UPLOAD_BYTES,
                hardMaxBytes = MAX_UPLOAD_BYTES,
                extractPreview = true,
            )
        } catch (error: Throwable) {
            Arrays.fill(rawBytes, 0.toByte())
            throw error
        }
        var clearBitmap: Bitmap? = compressionResult.previewBitmap
        var blurredBitmap: Bitmap? = null
        val compressed = compressionResult.jpegBytes
        try {
            currentCoroutineContext().ensureActive()
            if (clearBitmap == null) {
                clearBitmap = decodeScaledBitmap(rawBytes, PREVIEW_MAX_DIMENSION)
            }
            currentCoroutineContext().ensureActive()
            blurredBitmap = clearBitmap?.let { preview -> createBlurredBitmap(preview) }
            currentCoroutineContext().ensureActive()
        } catch (error: Throwable) {
            blurredBitmap?.recycle()
            clearBitmap?.recycle()
            compressed?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
            Arrays.fill(rawBytes, 0.toByte())
            throw error
        }

        if (compressed != null && compressed.size <= MAX_UPLOAD_BYTES) {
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
        compressed?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }

        if (isAllowedMime && rawBytes.size <= MAX_UPLOAD_BYTES) {
            val strippedFallback = MediaBitmapSupport.stripImageMetadata(
                bytes = rawBytes,
                mimeType = detectedMime,
                requireOrientationOneForJpeg = true,
            )
            if (strippedFallback != null && strippedFallback.size <= MAX_UPLOAD_BYTES) {
                val strippedSha256 = AesGcmCrypto.sha256Hex(strippedFallback)
                val strippedMime = detectMimeFromMagicBytes(strippedFallback) ?: detectedMime
                Arrays.fill(rawBytes, 0.toByte())
                return StagedCaseEvidence(
                    filename = defaultFilename(strippedMime),
                    mimeType = strippedMime,
                    sha256Hash = strippedSha256,
                    byteCount = strippedFallback.size.toLong(),
                    uploadBytes = strippedFallback,
                    blurredPreview = blurredBitmap?.asImageBitmap(),
                    clearPreview = clearBitmap?.asImageBitmap(),
                    isVideo = false,
                    isFromVault = false,
                    isSensitiveUnder18 = false,
                )
            }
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
            sniffedMime != null -> sniffedMime
            cleanDeclared != null && cleanDeclared != "application/octet-stream" -> cleanDeclared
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
        return MediaBitmapSupport.detectMimeFromMagicBytes(bytes, length)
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
        if (MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(imageData)) {
            return ImageBounds(width = 0, height = 0, outMimeType = null)
        }
        val options = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(imageData, 0, imageData.size, options)
        val mime = options.outMimeType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { it.isNotEmpty() }
        if (options.outWidth > 0 && options.outHeight > 0) {
            if (!MediaBitmapSupport.isWithinSafeDecodeBounds(options.outWidth, options.outHeight)) {
                return ImageBounds(width = 0, height = 0, outMimeType = mime)
            }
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
            var boundsAccepted = false
            val decoded = try {
                val source = ImageDecoder.createSource(ByteBuffer.wrap(imageData))
                ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                    val width = info.size.width
                    val height = info.size.height
                    measuredMime = info.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                        .takeIf { it.isNotEmpty() } ?: measuredMime
                    if (!MediaBitmapSupport.isWithinSafeDecodeBounds(width, height)) {
                        throw IllegalArgumentException("Image dimensions exceed safe decode bounds")
                    }
                    measuredWidth = width
                    measuredHeight = height
                    boundsAccepted = true
                    decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    decoder.setTargetSize(1, 1)
                }
            } catch (_: Throwable) {
                null
            }
            decoded?.recycle()
            if (boundsAccepted && measuredWidth > 0 && measuredHeight > 0) {
                return ImageBounds(
                    width = measuredWidth,
                    height = measuredHeight,
                    outMimeType = measuredMime,
                )
            }
        }
        return ImageBounds(width = 0, height = 0, outMimeType = mime)
    }

    private suspend fun compressImageToJpeg(
        imageData: ByteArray,
        preferredMaxBytes: Int,
        hardMaxBytes: Int,
        extractPreview: Boolean,
    ): ProgressiveCompressionResult {
        val activeContext = currentCoroutineContext()
        val result = MediaBitmapSupport.transcodeBytesToJpeg(
            imageData = imageData,
            maxBytes = hardMaxBytes,
            preferredMaxBytes = preferredMaxBytes,
            dimensions = COMPRESSION_DIMENSIONS,
            qualities = COMPRESSION_QUALITIES,
            extractPreviewDimension = if (extractPreview) PREVIEW_MAX_DIMENSION else null,
            checkCancellation = { activeContext.ensureActive() },
        )
        return ProgressiveCompressionResult(
            jpegBytes = result.jpegBytes,
            previewBitmap = result.previewBitmap,
        )
    }

    private suspend fun compressBitmapToJpeg(
        initialBitmap: Bitmap,
        preferredMaxBytes: Int,
        hardMaxBytes: Int,
        extractPreview: Boolean,
    ): ProgressiveCompressionResult {
        val activeContext = currentCoroutineContext()
        val result = MediaBitmapSupport.transcodeBitmapToJpegProgressive(
            initialBitmap = initialBitmap,
            preferredMaxBytes = preferredMaxBytes,
            hardMaxBytes = hardMaxBytes,
            dimensions = COMPRESSION_DIMENSIONS,
            qualities = COMPRESSION_QUALITIES,
            extractPreviewDimension = if (extractPreview) PREVIEW_MAX_DIMENSION else null,
            checkCancellation = { activeContext.ensureActive() },
        )
        return ProgressiveCompressionResult(
            jpegBytes = result.jpegBytes,
            previewBitmap = result.previewBitmap,
        )
    }

    private fun decodeScaledBitmapFromUri(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): DecodedUriImage? {
        val decoded = MediaBitmapSupport.decodeScaledBitmap(context, uri, maxDimension) ?: return null
        return DecodedUriImage(bitmap = decoded.bitmap, outMimeType = decoded.mimeType)
    }

    internal fun readJpegExifOrientationFromUri(context: Context, uri: Uri): Int {
        return MediaBitmapSupport.readJpegExifOrientation(context, uri)
    }

    private fun decodeScaledBitmap(imageData: ByteArray, maxDimension: Int): Bitmap? {
        return MediaBitmapSupport.decodeScaledBitmap(imageData, maxDimension)?.bitmap
    }

    private fun extractVideoPreviewBitmap(
        context: Context,
        uri: Uri,
        maxDimension: Int,
    ): Bitmap? {
        return MediaBitmapSupport.extractVideoPosterBitmap(context, uri, maxDimension)
    }

    private fun createBlurredBitmap(source: Bitmap): Bitmap? {
        return MediaBitmapSupport.createBlurredBitmap(
            source = source,
            maxDimension = BLUR_MAX_DIMENSION,
            blurRadius = BLUR_RADIUS,
        )
    }

    internal fun applyJpegOrientationIfNeeded(bitmap: Bitmap, orientation: Int): Bitmap {
        return MediaBitmapSupport.applyJpegOrientationIfNeeded(bitmap, orientation)
    }

    internal fun readJpegExifOrientation(bytes: ByteArray): Int {
        return MediaBitmapSupport.readJpegExifOrientation(bytes)
    }

    private fun toHexString(bytes: ByteArray): String = MediaBitmapSupport.bytesToHex(bytes)
}
