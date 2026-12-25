package com.keben.app.features.vault

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Build
import android.os.Looper
import android.os.SystemClock
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.fragment.app.FragmentActivity
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.AndroidKeystoreKeyValueStore
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricCryptoPrepareResult
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.BiometricSecretResult
import com.keben.app.core.security.BiometricStrongGate
import com.keben.app.core.security.KeystoreCorruptionException
import com.keben.app.core.security.KeystoreLockedException
import com.keben.app.core.security.Pbkdf2Crypto
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.ZeroableByteArrayOutputStream
import java.io.BufferedOutputStream
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileNotFoundException
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.nio.file.AtomicMoveNotSupportedException
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.security.DigestOutputStream
import java.security.MessageDigest
import java.time.Instant
import java.util.Arrays
import java.util.Base64
import java.util.Locale
import java.util.UUID
import java.util.WeakHashMap
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.Mac
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalForInheritanceCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonNames

@Immutable
@Serializable
data class VaultItem(
    val id: String,
    val createdAtIso: String,
    val sha256Hash: String,
    val mimeType: String,
    val filename: String,
    val encryptedRelPath: String,
    val who: String = "",
    val platform: String = "",
    val occurredNote: String = "",
    val byteSize: Long? = null,
) {
    val isVideo: Boolean
        get() = mimeType.trim().lowercase(Locale.ROOT).startsWith("video/")

    val combinedMetadataNote: String
        get() {
            val parts = mutableListOf<String>()
            if (who.isNotEmpty()) {
                parts.add("Liên quan: $who")
            }
            if (platform.isNotEmpty()) {
                parts.add("Nền tảng: $platform")
            }
            if (occurredNote.isNotEmpty()) {
                parts.add("Ghi chú: $occurredNote")
            }
            return CaseTextFormat.truncateUnicodeScalars(
                parts.joinToString(" | "),
                EvidenceVaultStore.MAX_METADATA_NOTE_SCALARS,
            )
        }
}

sealed class AddEvidenceResult {
    data class Saved(val item: VaultItem) : AddEvidenceResult()

    data class BlockedSensitiveUnder18(
        val sha256Hash: String,
        val note: String,
    ) : AddEvidenceResult()
}

sealed class VaultError(
    override val message: String,
) : Exception(message) {
    data object InvalidPinFormat : VaultError("Mã PIN cần từ 4 đến 12 chữ số.")

    data object Locked : VaultError("Két bằng chứng đang khóa. Vui lòng mở khóa trước.")

    data object FileTooLarge : VaultError("Tệp quá lớn để xử lý an toàn trên thiết bị (tối đa 25 MB).")

    data object UnsupportedMedia : VaultError("Chưa có dữ liệu ảnh hoặc video hợp lệ để lưu.")

    data object ExistingDataRequiresAuth : VaultError(
        "Vui lòng xác thực sinh trắc học hoặc mở khóa Két trước khi đặt mã PIN.",
    )

    data object BiometricsRequiredToRemovePin : VaultError(
        "Thiết bị cần bật sinh trắc học trước khi xóa mã PIN Két.",
    )

    data object InvalidCurrentPin : VaultError("Mã PIN hiện tại chưa đúng.")

    data object CorruptedData : VaultError("Không thể giải mã dữ liệu trong Két.")

    data class LockoutActive(val remainingSeconds: Int) : VaultError(
        "Nhập sai mã PIN quá nhiều lần. Vui lòng thử lại sau $remainingSeconds giây.",
    )
}

sealed class VaultUnlockResult {
    data object Unlocked : VaultUnlockResult()

    data object InvalidPin : VaultUnlockResult()

    data class LockedOut(val remainingSeconds: Int) : VaultUnlockResult()

    data object CorruptedData : VaultUnlockResult()

    data object Failed : VaultUnlockResult()
}

@Serializable
enum class PinHashAlgorithm {
    @SerialName("pbkdf2_hmac_sha256")
    PBKDF2_SHA256,

    @SerialName("legacy_sha256_loop")
    LEGACY_SHA256_LOOP,
}

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class StoredPinRecord(
    val algorithm: PinHashAlgorithm? = null,
    @JsonNames("saltBase64")
    val salt: String,
    val iterations: Int,
    @JsonNames("digestBase64")
    val digest: String,
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class StoredPinThrottleRecord(
    val failedAttempts: Int,
    @JsonNames("locked_until_epoch_ms")
    val lockedUntilEpochMs: Long? = null,
    val lockedUntil: String? = null,
    @JsonNames("recorded_monotonic_ms")
    val recordedMonotonicMs: Long? = null,
    @JsonNames("locked_until_monotonic_ms")
    val lockedUntilMonotonicMs: Long? = null,
    @JsonNames("boot_time_wall_ms")
    val bootTimeWallMs: Long? = null,
)

@Serializable
data class VaultWrappedKeySlot(
    val iv: String,
    val ciphertext: String,
)

@Serializable
data class VaultPinKeySlot(
    val salt: String,
    val iterations: Int,
    val iv: String,
    val ciphertext: String,
)

@Serializable
data class VaultMasterKeyEnvelopeV2(
    val version: Int = 2,
    val biometricSlot: VaultWrappedKeySlot? = null,
    val pinSlot: VaultPinKeySlot? = null,
)

class VerifiedPinRemovalToken internal constructor(
    internal val id: String,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is VerifiedPinRemovalToken) return false
        return id == other.id
    }

    override fun hashCode(): Int {
        return id.hashCode()
    }
}

data class ExportedPdfData(
    val data: ByteArray,
    val sha256: String,
    val filename: String,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is ExportedPdfData) return false
        return data.contentEquals(other.data) &&
            sha256 == other.sha256 &&
            filename == other.filename
    }

    override fun hashCode(): Int {
        var result = data.contentHashCode()
        result = 31 * result + sha256.hashCode()
        result = 31 * result + filename.hashCode()
        return result
    }
}

data class ExportedPdfFile(
    val file: File?,
    val byteCount: Long,
    val sha256: String,
    val filename: String,
    val exceedsMaxBytes: Boolean,
)

interface VaultImageProcessor {
    fun downscaleToJpeg(
        imageData: ByteArray,
        maxDimension: Int,
        quality: Int = 78,
    ): ByteArray?

    fun downscaleFileToJpeg(
        imageFile: File,
        maxDimension: Int,
        quality: Int = 78,
    ): ByteArray? {
        if (!imageFile.isFile || maxDimension <= 0) {
            return null
        }
        val raw = imageFile.readBytes()
        var result: ByteArray? = null
        return try {
            result = downscaleToJpeg(raw, maxDimension, quality)
            result
        } finally {
            if (result !== raw) {
                Arrays.fill(raw, 0.toByte())
            }
        }
    }

    fun blurToJpeg(
        imageData: ByteArray,
        maxDimension: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION,
        blurRadius: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS,
        quality: Int = 72,
    ): ByteArray?

    fun extractVideoPosterJpeg(
        videoFile: File,
        maxDimension: Int,
        quality: Int = 78,
    ): ByteArray?

    fun transcodeToJpeg(
        imageData: ByteArray,
        maxBytes: Int,
    ): ByteArray?

    fun preparePdfJpeg(
        imageData: ByteArray,
        mimeType: String,
        maxDimension: Int = 1200,
        quality: Int = 78,
    ): ByteArray?

    fun preparePdfJpegFromFile(
        imageFile: File,
        mimeType: String,
        maxDimension: Int = 1200,
        quality: Int = 78,
    ): ByteArray? {
        if (!imageFile.isFile || maxDimension <= 0) {
            return null
        }
        val raw = imageFile.readBytes()
        var result: ByteArray? = null
        return try {
            result = preparePdfJpeg(raw, mimeType, maxDimension, quality)
            result
        } finally {
            if (result !== raw) {
                Arrays.fill(raw, 0.toByte())
            }
        }
    }
}

class DefaultVaultImageProcessor : VaultImageProcessor {
    override fun downscaleToJpeg(
        imageData: ByteArray,
        maxDimension: Int,
        quality: Int,
    ): ByteArray? {
        if (imageData.isEmpty() || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return if (MediaBitmapSupport.isLikelyEncodedImage(imageData)) imageData.copyOf() else null
        }
        val decoded = MediaBitmapSupport.decodeScaledBitmap(imageData, maxDimension)?.bitmap ?: return null
        return try {
            MediaBitmapSupport.compressBitmapToJpeg(decoded, quality)
        } finally {
            decoded.recycle()
        }
    }

    override fun downscaleFileToJpeg(
        imageFile: File,
        maxDimension: Int,
        quality: Int,
    ): ByteArray? {
        if (!imageFile.isFile || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return super.downscaleFileToJpeg(imageFile, maxDimension, quality)
        }
        val decoded = MediaBitmapSupport.decodeScaledBitmap(imageFile, maxDimension)?.bitmap ?: return null
        return try {
            MediaBitmapSupport.compressBitmapToJpeg(decoded, quality)
        } finally {
            decoded.recycle()
        }
    }

    override fun blurToJpeg(
        imageData: ByteArray,
        maxDimension: Int,
        blurRadius: Int,
        quality: Int,
    ): ByteArray? {
        if (imageData.isEmpty() || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return if (MediaBitmapSupport.isLikelyEncodedImage(imageData)) imageData.copyOf() else null
        }
        val scaled = MediaBitmapSupport.decodeScaledBitmap(imageData, maxDimension)?.bitmap ?: return null
        val blurred = try {
            MediaBitmapSupport.applyAlphaPreservingGaussianBlur(scaled, blurRadius.coerceAtLeast(1))
        } finally {
            scaled.recycle()
        } ?: return null
        return try {
            MediaBitmapSupport.compressBitmapToJpeg(blurred, quality)
        } finally {
            blurred.recycle()
        }
    }

    fun blurBitmap(
        source: Bitmap,
        maxDimension: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION,
        blurRadius: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS,
        quality: Int = 72,
    ): ByteArray {
        if (Build.VERSION.SDK_INT == 0 || maxDimension <= 0 || source.width <= 0 || source.height <= 0) {
            return ByteArray(0)
        }
        val blurred = blurToBitmap(
            source = source,
            maxDimension = maxDimension,
            blurRadius = blurRadius,
        ) ?: return ByteArray(0)
        return try {
            MediaBitmapSupport.compressBitmapToJpeg(blurred, quality) ?: ByteArray(0)
        } finally {
            blurred.recycle()
        }
    }

    internal fun blurToBitmap(
        source: Bitmap,
        maxDimension: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION,
        blurRadius: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS,
    ): Bitmap? {
        return MediaBitmapSupport.createBlurredBitmap(
            source = source,
            maxDimension = maxDimension,
            blurRadius = blurRadius,
        )
    }

    internal data class ThumbnailAndBlurResult(
        val thumbnailBytes: ByteArray?,
        val blurredBytes: ByteArray?,
        val blurredBitmap: Bitmap?,
    )

    internal fun createThumbnailAndBlur(
        imageData: ByteArray,
        thumbnailMaxDimension: Int,
        blurMaxDimension: Int,
        blurRadius: Int,
        thumbnailQuality: Int = 78,
        blurQuality: Int = 72,
    ): ThumbnailAndBlurResult {
        if (imageData.isEmpty() || thumbnailMaxDimension <= 0) {
            return ThumbnailAndBlurResult(null, null, null)
        }
        if (Build.VERSION.SDK_INT == 0) {
            val thumb = downscaleToJpeg(imageData, thumbnailMaxDimension, thumbnailQuality)
            val blur = thumb?.let { bytes ->
                blurToJpeg(bytes, blurMaxDimension, blurRadius, blurQuality)
            }
            return ThumbnailAndBlurResult(thumb, blur, null)
        }
        val thumbBitmap = MediaBitmapSupport.decodeScaledBitmap(imageData, thumbnailMaxDimension)?.bitmap
            ?: return ThumbnailAndBlurResult(null, null, null)
        return encodeThumbnailAndBlur(
            thumbBitmap = thumbBitmap,
            blurMaxDimension = blurMaxDimension,
            blurRadius = blurRadius,
            thumbnailQuality = thumbnailQuality,
            blurQuality = blurQuality,
        )
    }

    internal fun createThumbnailAndBlurFromFile(
        imageFile: File,
        thumbnailMaxDimension: Int,
        blurMaxDimension: Int,
        blurRadius: Int,
        thumbnailQuality: Int = 78,
        blurQuality: Int = 72,
    ): ThumbnailAndBlurResult {
        if (!imageFile.isFile || thumbnailMaxDimension <= 0) {
            return ThumbnailAndBlurResult(null, null, null)
        }
        if (Build.VERSION.SDK_INT == 0) {
            val raw = imageFile.readBytes()
            return try {
                createThumbnailAndBlur(
                    imageData = raw,
                    thumbnailMaxDimension = thumbnailMaxDimension,
                    blurMaxDimension = blurMaxDimension,
                    blurRadius = blurRadius,
                    thumbnailQuality = thumbnailQuality,
                    blurQuality = blurQuality,
                )
            } finally {
                Arrays.fill(raw, 0.toByte())
            }
        }
        val thumbBitmap = MediaBitmapSupport.decodeScaledBitmap(imageFile, thumbnailMaxDimension)?.bitmap
            ?: return ThumbnailAndBlurResult(null, null, null)
        return encodeThumbnailAndBlur(
            thumbBitmap = thumbBitmap,
            blurMaxDimension = blurMaxDimension,
            blurRadius = blurRadius,
            thumbnailQuality = thumbnailQuality,
            blurQuality = blurQuality,
        )
    }

    private fun encodeThumbnailAndBlur(
        thumbBitmap: Bitmap,
        blurMaxDimension: Int,
        blurRadius: Int,
        thumbnailQuality: Int,
        blurQuality: Int,
    ): ThumbnailAndBlurResult {
        var blurredBitmap: Bitmap? = null
        return try {
            val outputBuffer = ByteArrayOutputStream(64 * 1024)
            val thumbnailBytes = MediaBitmapSupport.compressBitmapToJpeg(thumbBitmap, thumbnailQuality, outputBuffer)
            blurredBitmap = blurToBitmap(
                source = thumbBitmap,
                maxDimension = blurMaxDimension,
                blurRadius = blurRadius,
            )
            val blurredBytes = blurredBitmap?.let { bitmap ->
                MediaBitmapSupport.compressBitmapToJpeg(bitmap, blurQuality, outputBuffer)
            }
            if (blurredBytes == null) {
                blurredBitmap?.recycle()
                blurredBitmap = null
            }
            val resultBitmap = blurredBitmap
            blurredBitmap = null
            ThumbnailAndBlurResult(
                thumbnailBytes = thumbnailBytes,
                blurredBytes = blurredBytes,
                blurredBitmap = resultBitmap,
            )
        } finally {
            blurredBitmap?.recycle()
            thumbBitmap.recycle()
        }
    }

    override fun extractVideoPosterJpeg(
        videoFile: File,
        maxDimension: Int,
        quality: Int,
    ): ByteArray? {
        return MediaBitmapSupport.extractVideoPosterJpeg(
            videoFile = videoFile,
            maxDimension = maxDimension,
            quality = quality,
        )
    }

    override fun transcodeToJpeg(
        imageData: ByteArray,
        maxBytes: Int,
    ): ByteArray? {
        return transcodeToJpegCancellable(
            imageData = imageData,
            maxBytes = maxBytes,
            checkCancellation = {
                if (Thread.currentThread().isInterrupted) {
                    throw CancellationException()
                }
            },
        )
    }

    internal fun transcodeToJpegCancellable(
        imageData: ByteArray,
        maxBytes: Int,
        checkCancellation: () -> Unit = {},
    ): ByteArray? {
        if (imageData.isEmpty() || maxBytes <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return if (MediaBitmapSupport.isLikelyEncodedImage(imageData) && imageData.size <= maxBytes) {
                imageData.copyOf()
            } else {
                null
            }
        }
        return MediaBitmapSupport.transcodeBytesToJpeg(
            imageData = imageData,
            maxBytes = maxBytes,
            preferredMaxBytes = maxBytes,
            dimensions = MediaBitmapSupport.DEFAULT_TRANSCODE_DIMENSIONS,
            qualities = MediaBitmapSupport.VAULT_TRANSCODE_QUALITIES,
            checkCancellation = checkCancellation,
        ).jpegBytes
    }

    override fun preparePdfJpeg(
        imageData: ByteArray,
        mimeType: String,
        maxDimension: Int,
        quality: Int,
    ): ByteArray? {
        if (imageData.isEmpty() || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return if (MediaBitmapSupport.isLikelyEncodedImage(imageData)) imageData.copyOf() else null
        }
        val normalizedMime = mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
        if (MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(imageData)) {
            return null
        }
        if (normalizedMime == "image/jpeg" && imageData.size <= PDF_PASSTHROUGH_MAX_BYTES) {
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(imageData, 0, imageData.size, bounds)
            val width = bounds.outWidth
            val height = bounds.outHeight
            val orientation = MediaBitmapSupport.readJpegExifOrientation(imageData)
            if (
                orientation == 1 &&
                MediaBitmapSupport.isWithinSafeDecodeBounds(width, height) &&
                max(width, height) <= maxDimension
            ) {
                val stripped = MediaBitmapSupport.stripJpegMetadata(
                    bytes = imageData,
                    requireOrientationOne = true,
                )
                if (stripped != null) {
                    return stripped
                }
            }
        }
        return downscaleToJpeg(imageData, maxDimension, quality)
    }

    override fun preparePdfJpegFromFile(
        imageFile: File,
        mimeType: String,
        maxDimension: Int,
        quality: Int,
    ): ByteArray? {
        if (!imageFile.isFile || maxDimension <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return super.preparePdfJpegFromFile(imageFile, mimeType, maxDimension, quality)
        }
        if (MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(imageFile)) {
            return null
        }
        val normalizedMime = mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
        if (normalizedMime == "image/jpeg" && imageFile.length() in 1L..PDF_PASSTHROUGH_MAX_BYTES.toLong()) {
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(imageFile.absolutePath, bounds)
            val width = bounds.outWidth
            val height = bounds.outHeight
            val orientation = MediaBitmapSupport.readJpegExifOrientation(imageFile)
            if (
                orientation == 1 &&
                MediaBitmapSupport.isWithinSafeDecodeBounds(width, height) &&
                max(width, height) <= maxDimension
            ) {
                val rawBytes = imageFile.readBytes()
                val stripped = MediaBitmapSupport.stripJpegMetadata(
                    bytes = rawBytes,
                    requireOrientationOne = true,
                )
                if (stripped != null) {
                    return stripped
                }
            }
        }
        return downscaleFileToJpeg(imageFile, maxDimension, quality)
    }

    internal fun readJpegExifOrientation(bytes: ByteArray): Int {
        return MediaBitmapSupport.readJpegExifOrientation(bytes)
    }

    companion object {
        private const val PDF_PASSTHROUGH_MAX_BYTES = 1_500_000
    }
}

@OptIn(ExperimentalForInheritanceCoroutinesApi::class)
private class LockoutCountdownStateFlow(
    private val backing: MutableStateFlow<Int>,
    private val computeRemainingSeconds: () -> Int,
) : StateFlow<Int> by backing {
    override val value: Int
        get() {
            val fresh = computeRemainingSeconds()
            if (backing.value != fresh) {
                backing.value = fresh
            }
            return fresh
        }

    fun refresh(): Int {
        val fresh = computeRemainingSeconds()
        if (backing.value != fresh) {
            backing.value = fresh
        }
        return fresh
    }
}

private class VaultMediaCache(
    private val maxItems: Int,
    private val maxBytes: Long,
) {
    private data class CachedEntry(
        val itemId: String,
        val bytes: ByteArray,
        val bitmap: Bitmap?,
        val costBytes: Long,
    )

    private val lock = Any()
    private val entries = LinkedHashMap<String, CachedEntry>(32, 0.75f, true)
    private val keysByItemId = HashMap<String, MutableSet<String>>()
    private var totalBytes: Long = 0L

    fun getBytes(key: String): ByteArray? {
        synchronized(lock) {
            return entries[key]?.bytes?.takeIf { cached -> cached.isNotEmpty() }
        }
    }

    fun getBitmap(key: String): Bitmap? {
        synchronized(lock) {
            return entries[key]?.bitmap
        }
    }

    fun put(key: String, itemId: String, bytes: ByteArray, bitmap: Bitmap? = null): Boolean {
        val shouldRetainBytes = bitmap == null || Build.VERSION.SDK_INT == 0
        val storedBytes = if (shouldRetainBytes) bytes else EMPTY_BYTES
        val bitmapBytes = bitmap?.allocationByteCount?.toLong() ?: 0L
        val cost = max(1L, storedBytes.size.toLong() + bitmapBytes)
        if (cost > maxBytes) {
            return false
        }
        synchronized(lock) {
            val previous = entries.remove(key)
            if (previous != null) {
                totalBytes = max(0L, totalBytes - previous.costBytes)
            }
            entries[key] = CachedEntry(
                itemId = itemId,
                bytes = storedBytes,
                bitmap = bitmap,
                costBytes = cost,
            )
            totalBytes += cost
            keysByItemId.getOrPut(itemId) { mutableSetOf() }.add(key)

            val iterator = entries.entries.iterator()
            while ((entries.size > maxItems || totalBytes > maxBytes) && iterator.hasNext()) {
                val eldest = iterator.next()
                iterator.remove()
                totalBytes = max(0L, totalBytes - eldest.value.costBytes)
                val itemKeys = keysByItemId[eldest.value.itemId]
                if (itemKeys != null) {
                    itemKeys.remove(eldest.key)
                    if (itemKeys.isEmpty()) {
                        keysByItemId.remove(eldest.value.itemId)
                    }
                }
            }
        }
        return true
    }

    fun evictItem(itemId: String) {
        synchronized(lock) {
            val itemKeys = keysByItemId.remove(itemId) ?: return
            for (key in itemKeys) {
                val removed = entries.remove(key)
                if (removed != null) {
                    totalBytes = max(0L, totalBytes - removed.costBytes)
                }
            }
        }
    }

    fun clear() {
        synchronized(lock) {
            entries.clear()
            keysByItemId.clear()
            totalBytes = 0L
        }
    }

    companion object {
        private val EMPTY_BYTES: ByteArray = ByteArray(0)
    }
}

private class SharedMediaLoad(
    val deferred: Deferred<ByteArray?>,
    var waiters: Int = 1,
    @Volatile
    var shouldCacheClear: Boolean = true,
)

@Stable
class EvidenceVaultStore internal constructor(
    private val rootDirProvider: () -> File,
    private val tempDirProvider: () -> File,
    private val secureStore: SecureKeyValueStore,
    userScope: String? = null,
    private val biometricsAvailable: () -> Boolean = { false },
    private val biometricsState: StateFlow<Boolean>? = null,
    private val refreshBiometricsAction: (suspend () -> Boolean)? = null,
    private val wallClockMillis: () -> Long = { System.currentTimeMillis() },
    private val monotonicClockMillis: () -> Long = { defaultMonotonicClockMillis() },
    private val imageProcessor: VaultImageProcessor = DefaultVaultImageProcessor(),
    private val pdfExporter: VaultPdfExporter = VaultPdfExporter(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val defaultDispatcher: CoroutineDispatcher = Dispatchers.Default,
    deferInitialProbe: Boolean = false,
    private val shareDirProvider: () -> File? = { null },
    private val onPinUnlocked: suspend () -> Unit = {},
    private val biometricGate: BiometricStrongGate? = null,
    private val isBiometricEnrollmentValid: suspend () -> Boolean = {
        biometricGate?.isGateKeyValid(BiometricGateDomain.VAULT) ?: true
    },
) {
    constructor(
        rootDir: File,
        tempDir: File,
        secureStore: SecureKeyValueStore,
        userScope: String? = null,
        biometricsAvailable: () -> Boolean = { false },
        wallClockMillis: () -> Long = { System.currentTimeMillis() },
        monotonicClockMillis: () -> Long = { defaultMonotonicClockMillis() },
        imageProcessor: VaultImageProcessor = DefaultVaultImageProcessor(),
        pdfExporter: VaultPdfExporter = VaultPdfExporter(),
        ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
        defaultDispatcher: CoroutineDispatcher = Dispatchers.Default,
        deferInitialProbe: Boolean = false,
        shareDir: File? = null,
    ) : this(
        rootDirProvider = { rootDir },
        tempDirProvider = { tempDir },
        secureStore = secureStore,
        userScope = userScope,
        biometricsAvailable = biometricsAvailable,
        wallClockMillis = wallClockMillis,
        monotonicClockMillis = monotonicClockMillis,
        imageProcessor = imageProcessor,
        pdfExporter = pdfExporter,
        ioDispatcher = ioDispatcher,
        defaultDispatcher = defaultDispatcher,
        deferInitialProbe = deferInitialProbe,
        shareDirProvider = { shareDir },
    )

    private val cleanUserScope: String? = sanitizedScope(userScope)
    private val vaultRootDir: File by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
        val baseDir = rootDirProvider()
        if (cleanUserScope != null) {
            File(baseDir, cleanUserScope)
        } else {
            baseDir
        }
    }
    private val tempDir: File by lazy(LazyThreadSafetyMode.SYNCHRONIZED) { tempDirProvider() }
    private val shareDir: File? by lazy(LazyThreadSafetyMode.SYNCHRONIZED) { shareDirProvider() }
    private val canonicalVaultRootPath: String by lazy { vaultRootDir.canonicalFile.path }
    private val usesInMemoryExternalStore: Boolean =
        Build.VERSION.SDK_INT == 0 && secureStore !is AndroidKeystoreKeyValueStore

    private val masterKeyAccount: String = scopedAccount(MASTER_KEY_ACCOUNT_PREFIX, cleanUserScope)
    private val masterKeyV2Account: String = scopedAccount(MASTER_KEY_V2_ACCOUNT_PREFIX, cleanUserScope)
    private val formatV3MarkerAccount: String = scopedAccount(FORMAT_V3_MARKER_ACCOUNT_PREFIX, cleanUserScope)
    private val biometricKeySlotAad: ByteArray =
        "KBNV2:dek:biometric:${cleanUserScope ?: "default"}".toByteArray(Charsets.UTF_8)
    private val pinKeySlotAad: ByteArray =
        "KBNV2:dek:pin:${cleanUserScope ?: "default"}".toByteArray(Charsets.UTF_8)
    private val pinAccount: String = scopedAccount(PIN_ACCOUNT_PREFIX, cleanUserScope)
    private val pinThrottleAccount: String = scopedAccount(PIN_THROTTLE_ACCOUNT_PREFIX, cleanUserScope)
    private val sharedPasscodeAccount: String = scopedAccount(SHARED_PASSCODE_ACCOUNT_PREFIX, cleanUserScope)
    private val sharedPasscodeThrottleAccount: String = scopedAccount(
        SHARED_PASSCODE_THROTTLE_ACCOUNT_PREFIX,
        cleanUserScope,
    )

    private val stateLock = Any()
    private val inFlightLock = Any()
    private val unlockEpoch = AtomicLong(0L)
    private val sharedPasscodeEpoch = AtomicLong(0L)
    private val hasCompletedInitialProbe = AtomicBoolean(false)

    private val pinVerificationMutex = Mutex()
    private val sharedPasscodeVerificationMutex = Mutex()
    private val manifestMutationMutex = Mutex()
    private val hydrationMutex = Mutex()
    private val decodeSemaphore = Semaphore(MAX_CONCURRENT_DECODES)
    private val pdfExportSemaphore = Semaphore(MAX_CONCURRENT_PDF_IMAGES)

    private val backgroundScope = CoroutineScope(SupervisorJob() + ioDispatcher)

    private var cachedMasterKey: ByteArray? = null
    private var pendingPinRemovalTokenId: String? = null
    private var pendingPinRemovalMasterKey: ByteArray? = null
    private val sessionPasscodeHmacKey: ByteArray by lazy { AesGcmCrypto.generateRandomKey() }
    private var syncedSharedPasscodeSessionMac: ByteArray? = null
    private var cleanupJob: Job? = null

    @Volatile
    private var enforceStrictV3Aad: Boolean = false

    @Volatile
    private var cachedPinThrottle: CachedThrottleRecord? = null

    @Volatile
    private var cachedSharedPasscodeThrottle: CachedThrottleRecord? = null

    @Volatile
    private var pinThrottleLoaded: Boolean = false

    @Volatile
    private var sharedPasscodeThrottleLoaded: Boolean = false

    private val mediaCache = VaultMediaCache(
        maxItems = THUMBNAIL_CACHE_MAX_ITEMS,
        maxBytes = computeMediaCacheMaxBytes(),
    )
    private val inFlightThumbnails = HashMap<String, SharedMediaLoad>()
    private val inFlightBlurred = HashMap<String, SharedMediaLoad>()
    private val activeUnlockedJobs = HashSet<Job>()
    private val activeTempFilePaths = ConcurrentHashMap.newKeySet<String>()

    private val _isInitialProbePending = MutableStateFlow(true)
    val isInitialProbePending: StateFlow<Boolean> = _isInitialProbePending.asStateFlow()

    internal val isBackgroundScopeActive: Boolean
        get() = backgroundScope.isActive

    private val _isUnlocked = MutableStateFlow(false)
    val isUnlocked: StateFlow<Boolean> = _isUnlocked.asStateFlow()

    private val _hasPin = MutableStateFlow(false)
    val hasPin: StateFlow<Boolean> = _hasPin.asStateFlow()

    private val _hasSharedPasscode = MutableStateFlow(false)
    val hasSharedPasscode: StateFlow<Boolean> = _hasSharedPasscode.asStateFlow()

    private val _hasExistingVaultData = MutableStateFlow(false)
    val hasExistingVaultData: StateFlow<Boolean> = _hasExistingVaultData.asStateFlow()

    private val _needsBiometricSlotRewrap = MutableStateFlow(false)
    val needsBiometricSlotRewrap: StateFlow<Boolean> = _needsBiometricSlotRewrap.asStateFlow()

    private val _items = MutableStateFlow<List<VaultItem>>(emptyList())
    val items: StateFlow<List<VaultItem>> = _items.asStateFlow()

    private val _canUseBiometrics = MutableStateFlow(false)
    val canUseBiometrics: StateFlow<Boolean> = biometricsState ?: _canUseBiometrics.asStateFlow()

    private val _pinLockoutBacking = MutableStateFlow(0)
    private val _pinLockout = LockoutCountdownStateFlow(_pinLockoutBacking) {
        computeCachedLockoutRemainingSeconds(isSharedPasscode = false)
    }
    val pinLockoutRemainingSeconds: StateFlow<Int> = _pinLockout

    private val _sharedPasscodeLockoutBacking = MutableStateFlow(0)
    private val _sharedPasscodeLockout = LockoutCountdownStateFlow(_sharedPasscodeLockoutBacking) {
        computeCachedLockoutRemainingSeconds(isSharedPasscode = true)
    }
    val sharedPasscodeLockoutRemainingSeconds: StateFlow<Int> = _sharedPasscodeLockout

    val storageDir: File
        get() = vaultRootDir

    init {
        if (!deferInitialProbe) {
            val probed = probeInitialState()
            applyInitialProbeResult(
                probed = probed,
                sharedEpochAtStart = sharedPasscodeEpoch.get(),
            )
        }
    }

    fun matchesUserScope(userId: String?): Boolean {
        return cleanUserScope == sanitizedScope(userId)
    }

    suspend fun hydrateInitialStateIfNeeded() {
        if (hasCompletedInitialProbe.get()) {
            return
        }
        hydrationMutex.withLock {
            if (hasCompletedInitialProbe.get()) {
                return
            }
            val sharedEpochAtStart = sharedPasscodeEpoch.get()
            val probed = withContext(ioDispatcher) {
                probeInitialState()
            }
            if (!hasCompletedInitialProbe.get()) {
                applyInitialProbeResult(
                    probed = probed,
                    sharedEpochAtStart = sharedEpochAtStart,
                )
            }
        }
    }

    private fun probeInitialState(): InitialProbeResult {
        val pinProbe = probePinRecord(pinAccount)
        val sharedProbe = probePinRecord(sharedPasscodeAccount)
        val vaultDataPresent = hasExistingProtectedVaultData(vaultRootDir)
        val biometricsAvailable = safeBiometricsAvailable()
        val pinThrottleProbe = probeThrottleRecord(pinThrottleAccount)
        val sharedThrottleProbe = probeThrottleRecord(sharedPasscodeThrottleAccount)
        return InitialProbeResult(
            pinProbe = pinProbe,
            sharedProbe = sharedProbe,
            hasExistingVaultData = vaultDataPresent,
            biometricsAvailable = biometricsAvailable,
            pinThrottleProbe = pinThrottleProbe,
            sharedPasscodeThrottleProbe = sharedThrottleProbe,
        )
    }

    private fun applyInitialProbeResult(
        probed: InitialProbeResult,
        sharedEpochAtStart: Long,
    ) {
        synchronized(stateLock) {
            if (!pinThrottleLoaded && probed.pinThrottleProbe !is StoreReadResult.Locked) {
                cachedPinThrottle = toCachedThrottleRecord(
                    (probed.pinThrottleProbe as? StoreReadResult.Found)?.value,
                )
                pinThrottleLoaded = true
            }
            if (!sharedPasscodeThrottleLoaded && probed.sharedPasscodeThrottleProbe !is StoreReadResult.Locked) {
                cachedSharedPasscodeThrottle = toCachedThrottleRecord(
                    (probed.sharedPasscodeThrottleProbe as? StoreReadResult.Found)?.value,
                )
                sharedPasscodeThrottleLoaded = true
            }
        }
        if (probed.pinProbe is StoreReadResult.Found) {
            _hasPin.value = true
        }
        if (
            sharedPasscodeEpoch.get() == sharedEpochAtStart &&
            probed.sharedProbe is StoreReadResult.Found
        ) {
            _hasSharedPasscode.value = true
        }
        _hasExistingVaultData.value = _hasExistingVaultData.value || probed.hasExistingVaultData
        _canUseBiometrics.value = probed.biometricsAvailable
        val anyLocked = probed.pinProbe is StoreReadResult.Locked ||
            probed.sharedProbe is StoreReadResult.Locked ||
            probed.pinThrottleProbe is StoreReadResult.Locked ||
            probed.sharedPasscodeThrottleProbe is StoreReadResult.Locked
        if (!anyLocked) {
            hasCompletedInitialProbe.set(true)
            _isInitialProbePending.value = false
        }
        refreshLockoutState()
    }

    fun refreshBiometricsState() {
        _canUseBiometrics.value = safeBiometricsAvailable()
        val existingData = hasExistingProtectedVaultData(vaultRootDir)
        if (_hasExistingVaultData.value != existingData) {
            _hasExistingVaultData.value = existingData
        }
    }

    suspend fun refreshBiometricsStateAsync() {
        val refreshAction = refreshBiometricsAction
        val biometricsAvailable = if (refreshAction != null) {
            runCatching { refreshAction.invoke() }.getOrDefault(false)
        } else {
            withContext(ioDispatcher) { safeBiometricsAvailable() }
        }
        val existingData = withContext(ioDispatcher) {
            hasExistingProtectedVaultData(vaultRootDir)
        }
        _canUseBiometrics.value = biometricsAvailable
        if (_hasExistingVaultData.value != existingData) {
            _hasExistingVaultData.value = existingData
        }
    }

    suspend fun refreshExistingVaultDataAsync() {
        val existingData = withContext(ioDispatcher) {
            hasExistingProtectedVaultData(vaultRootDir)
        }
        if (_hasExistingVaultData.value != existingData) {
            _hasExistingVaultData.value = existingData
        }
    }

    fun refreshLockoutState() {
        _pinLockout.refresh()
        _sharedPasscodeLockout.refresh()
    }

    fun remainingPinAttemptsBeforeLockout(): Int? {
        if (computeCachedLockoutRemainingSeconds(isSharedPasscode = false) > 0) {
            return null
        }
        val throttle = if (usesInMemoryExternalStore) {
            loadThrottleRecordOrNull(pinThrottleAccount)
        } else {
            cachedPinThrottle?.record
        } ?: return null
        val remaining = MAX_PIN_FAILURES_BEFORE_LOCKOUT - throttle.failedAttempts
        return if (remaining in 1..2) remaining else null
    }

    fun lock() {
        lockInternal(scheduleCleanup = true)
    }

    fun close() {
        lockInternal(scheduleCleanup = false)
        backgroundScope.cancel()
        if (!isOnAndroidMainThread()) {
            purgeAllTemporaryArtifacts()
        }
    }

    private fun lockInternal(scheduleCleanup: Boolean) {
        synchronized(stateLock) {
            unlockEpoch.incrementAndGet()
            _isUnlocked.value = false
            _items.value = emptyList()
            cachedMasterKey?.let { keyBytes ->
                Arrays.fill(keyBytes, 0.toByte())
            }
            cachedMasterKey = null
            pendingPinRemovalTokenId = null
            pendingPinRemovalMasterKey?.let { keyBytes ->
                Arrays.fill(keyBytes, 0.toByte())
            }
            pendingPinRemovalMasterKey = null
            _needsBiometricSlotRewrap.value = false
        }
        val jobsToCancel = mutableListOf<Job>()
        synchronized(inFlightLock) {
            inFlightThumbnails.values.forEach { load -> jobsToCancel.add(load.deferred) }
            inFlightThumbnails.clear()
            inFlightBlurred.values.forEach { load -> jobsToCancel.add(load.deferred) }
            inFlightBlurred.clear()
            jobsToCancel.addAll(activeUnlockedJobs)
            activeUnlockedJobs.clear()
        }
        activeTempFilePaths.clear()
        jobsToCancel.forEach { job -> job.cancel() }
        mediaCache.clear()
        if (scheduleCleanup) {
            scheduleOrRunCleanup(olderThanMillis = 0L, includeMediaTemps = true)
        }
    }

    fun purgeAllTemporaryArtifacts() {
        activeTempFilePaths.clear()
        val nowMillis = wallClockMillis()
        performTemporaryCleanup(
            directory = tempDir,
            olderThanMillis = 0L,
            includeMediaTemps = true,
            nowMillis = nowMillis,
        )
        val secondaryShareDir = shareDir
        if (secondaryShareDir != null && secondaryShareDir != tempDir) {
            performTemporaryCleanup(
                directory = secondaryShareDir,
                olderThanMillis = 0L,
                includeMediaTemps = true,
                nowMillis = nowMillis,
            )
        }
    }

    fun purgeStaleTemporaryArtifacts(modifiedBeforeMillis: Long) {
        val protectedPaths = activeTempFilePaths.toSet()
        val nowMillis = wallClockMillis()
        performTemporaryCleanup(
            directory = tempDir,
            olderThanMillis = 0L,
            includeMediaTemps = true,
            nowMillis = nowMillis,
            modifiedBeforeMillis = modifiedBeforeMillis,
            protectedPaths = protectedPaths,
        )
        val secondaryShareDir = shareDir
        if (secondaryShareDir != null && secondaryShareDir != tempDir) {
            performTemporaryCleanup(
                directory = secondaryShareDir,
                olderThanMillis = 0L,
                includeMediaTemps = true,
                nowMillis = nowMillis,
                modifiedBeforeMillis = modifiedBeforeMillis,
                protectedPaths = protectedPaths,
            )
        }
        sweepOrphanedVaultStagingFiles(
            directory = vaultRootDir,
            modifiedBeforeMillis = modifiedBeforeMillis,
        )
    }

    internal fun snapshotActiveTempFilePaths(): Set<String> = activeTempFilePaths.toSet()

    internal fun registerActiveTempFile(file: File) {
        activeTempFilePaths.add(file.absolutePath)
    }

    internal fun unregisterActiveTempFile(file: File) {
        activeTempFilePaths.remove(file.absolutePath)
    }

    fun deleteTemporaryFileAsync(file: File?) {
        if (file == null) {
            return
        }
        activeTempFilePaths.remove(file.absolutePath)
        runTemporaryCleanupAsync {
            deleteFilesBestEffort(file)
        }
    }

    internal fun runTemporaryCleanupAsync(cleanupAction: () -> Unit) {
        synchronized(stateLock) {
            val previous = cleanupJob
            val targetScope = if (backgroundScope.isActive) backgroundScope else fallbackCleanupScope
            cleanupJob = targetScope.launch(ioDispatcher) {
                previous?.join()
                try {
                    cleanupAction()
                } catch (_: Exception) {
                }
            }
        }
    }

    suspend fun waitForPendingCleanup() {
        val pending = synchronized(stateLock) { cleanupJob }
        pending?.join()
    }

    fun clearMemoryCaches() {
        mediaCache.clear()
    }

    fun resolvedFile(relativePath: String): File {
        val clean = relativePath.trim()
        if (
            clean.isEmpty() ||
            clean.startsWith("/") ||
            clean.startsWith("\\") ||
            clean.contains("..") ||
            clean.contains('\\') ||
            clean.any { character -> Character.isISOControl(character) }
        ) {
            throw IllegalArgumentException("Đường dẫn tệp không hợp lệ.")
        }
        val candidate = File(vaultRootDir, clean)
        val canonicalRoot = canonicalVaultRootPath
        val canonicalTarget = candidate.canonicalFile.path
        val expectedPrefix = if (canonicalRoot.endsWith(File.separator)) {
            canonicalRoot
        } else {
            "$canonicalRoot${File.separator}"
        }
        if (!canonicalTarget.startsWith(expectedPrefix)) {
            throw IllegalArgumentException("Đường dẫn tệp không hợp lệ.")
        }
        return candidate
    }

    fun hasBiometricKeySlot(): Boolean {
        val envelope = try {
            loadMasterKeyEnvelopeV2Strict()
        } catch (_: Exception) {
            null
        }
        return envelope?.biometricSlot != null
    }

    suspend fun authenticateBiometrics(
        authenticate: suspend () -> BiometricOutcome,
    ): BiometricOutcome {
        return authenticate()
    }

    suspend fun unlockWithBiometrics(
        activity: FragmentActivity,
        biometrics: BiometricAuthenticator,
        title: String,
        subtitle: String,
        onOutcome: (BiometricOutcome) -> Unit = {},
    ): VaultUnlockResult {
        return unlockWithBiometricsCrypto(
            unwrap = { iv, ciphertext, aad ->
                biometrics.authenticateAndUnwrap(
                    activity = activity,
                    title = title,
                    subtitle = subtitle,
                    iv = iv,
                    ciphertext = ciphertext,
                    associatedData = aad,
                    domain = BiometricGateDomain.VAULT,
                )
            },
            wrap = { plaintextProvider, aad, requireUnchangedEnrollment ->
                biometrics.authenticateAndWrap(
                    activity = activity,
                    title = title,
                    subtitle = subtitle,
                    plaintextProvider = plaintextProvider,
                    associatedData = aad,
                    requireUnchangedEnrollment = requireUnchangedEnrollment,
                    domain = BiometricGateDomain.VAULT,
                )
            },
            onOutcome = onOutcome,
        )
    }

    internal suspend fun unlockWithBiometricsCrypto(
        unwrap: suspend (
            iv: ByteArray,
            ciphertext: ByteArray,
            associatedData: ByteArray,
        ) -> BiometricSecretResult,
        wrap: suspend (
            plaintextProvider: () -> ByteArray?,
            associatedData: ByteArray,
            requireUnchangedEnrollment: Boolean,
        ) -> BiometricSecretResult,
        onOutcome: (BiometricOutcome) -> Unit = {},
    ): VaultUnlockResult {
        val epochAtStart = unlockEpoch.get()
        val keyState = try {
            withContext(ioDispatcher) {
                val envelope = loadMasterKeyEnvelopeV2Strict()
                val hasLegacyV1 = hasLegacyMasterKeyV1()
                val existingVaultData = hasExistingProtectedVaultData(vaultRootDir)
                val pinPresent = _hasPin.value || loadPinRecordStrict(pinAccount) != null
                BiometricUnlockKeyState(
                    envelope = envelope,
                    hasLegacyV1 = hasLegacyV1,
                    hasExistingVaultData = existingVaultData,
                    hasPin = pinPresent,
                )
            }
        } catch (_: VaultError.Locked) {
            onOutcome(BiometricOutcome.FAILED)
            return VaultUnlockResult.Failed
        } catch (_: VaultError.CorruptedData) {
            onOutcome(BiometricOutcome.FAILED)
            return VaultUnlockResult.CorruptedData
        } catch (_: KeystoreCorruptionException) {
            onOutcome(BiometricOutcome.FAILED)
            return VaultUnlockResult.CorruptedData
        } catch (_: Exception) {
            onOutcome(BiometricOutcome.FAILED)
            return VaultUnlockResult.Failed
        }

        if (keyState.hasPin && !_hasPin.value) {
            _hasPin.value = true
        }
        if (_hasExistingVaultData.value != keyState.hasExistingVaultData) {
            _hasExistingVaultData.value = keyState.hasExistingVaultData
        }

        val biometricSlot = keyState.envelope?.biometricSlot
        if (biometricSlot != null) {
            val iv = decodeBase64OrNull(biometricSlot.iv)
            val ciphertext = decodeBase64OrNull(biometricSlot.ciphertext)
            if (
                iv == null ||
                iv.size != AesGcmCrypto.IV_SIZE_BYTES ||
                ciphertext == null ||
                ciphertext.size < AesGcmCrypto.TAG_SIZE_BYTES
            ) {
                onOutcome(BiometricOutcome.FAILED)
                return VaultUnlockResult.CorruptedData
            }
            val unwrapResult = unwrap(iv, ciphertext, biometricKeySlotAad)
            if (unlockEpoch.get() != epochAtStart) {
                if (unwrapResult is BiometricSecretResult.Unwrapped) {
                    Arrays.fill(unwrapResult.plaintext, 0.toByte())
                }
                return VaultUnlockResult.Failed
            }
            return when (unwrapResult) {
                is BiometricSecretResult.Unwrapped -> {
                    onOutcome(BiometricOutcome.SUCCESS)
                    val dek = unwrapResult.plaintext
                    try {
                        if (dek.size != AesGcmCrypto.KEY_SIZE_BYTES) {
                            return VaultUnlockResult.CorruptedData
                        }
                        completeUnlockWithMasterKey(
                            expectedEpoch = epochAtStart,
                            masterKey = dek,
                        )
                        _needsBiometricSlotRewrap.value = false
                        VaultUnlockResult.Unlocked
                    } catch (_: VaultError.Locked) {
                        VaultUnlockResult.Failed
                    } catch (_: VaultError.CorruptedData) {
                        VaultUnlockResult.CorruptedData
                    } catch (_: KeystoreCorruptionException) {
                        VaultUnlockResult.CorruptedData
                    } catch (_: Exception) {
                        VaultUnlockResult.Failed
                    } finally {
                        Arrays.fill(dek, 0.toByte())
                    }
                }
                is BiometricSecretResult.Failure -> {
                    onOutcome(unwrapResult.outcome)
                    VaultUnlockResult.Failed
                }
                is BiometricSecretResult.Wrapped -> {
                    Arrays.fill(unwrapResult.plaintext, 0.toByte())
                    onOutcome(BiometricOutcome.FAILED)
                    VaultUnlockResult.Failed
                }
            }
        }

        if (keyState.envelope?.pinSlot != null && !keyState.hasLegacyV1) {
            onOutcome(BiometricOutcome.FAILED)
            return VaultUnlockResult.Failed
        }

        if (!keyState.hasLegacyV1 && keyState.hasExistingVaultData) {
            onOutcome(BiometricOutcome.FAILED)
            return VaultUnlockResult.CorruptedData
        }

        val requireUnchangedEnrollment = keyState.hasPin ||
            keyState.hasExistingVaultData ||
            keyState.hasLegacyV1
        val wrapResult = wrap(
            {
                if (keyState.hasLegacyV1) {
                    loadLegacyMasterKeyV1Strict()
                } else {
                    AesGcmCrypto.generateRandomKey()
                }
            },
            biometricKeySlotAad,
            requireUnchangedEnrollment,
        )
        if (unlockEpoch.get() != epochAtStart) {
            if (wrapResult is BiometricSecretResult.Wrapped) {
                Arrays.fill(wrapResult.plaintext, 0.toByte())
            }
            return VaultUnlockResult.Failed
        }
        return when (wrapResult) {
            is BiometricSecretResult.Wrapped -> {
                onOutcome(BiometricOutcome.SUCCESS)
                val dek = wrapResult.plaintext
                try {
                    if (dek.size != AesGcmCrypto.KEY_SIZE_BYTES) {
                        return VaultUnlockResult.CorruptedData
                    }
                    val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                        version = MASTER_KEY_ENVELOPE_VERSION,
                        biometricSlot = VaultWrappedKeySlot(
                            iv = Base64.getEncoder().encodeToString(wrapResult.iv),
                            ciphertext = Base64.getEncoder().encodeToString(wrapResult.ciphertext),
                        ),
                        pinSlot = keyState.envelope?.pinSlot,
                    )
                    withContext(ioDispatcher) {
                        saveMasterKeyEnvelopeV2(updatedEnvelope)
                    }
                    completeUnlockWithMasterKey(
                        expectedEpoch = epochAtStart,
                        masterKey = dek,
                    )
                    _needsBiometricSlotRewrap.value = false
                    VaultUnlockResult.Unlocked
                } catch (_: VaultError.Locked) {
                    VaultUnlockResult.Failed
                } catch (_: VaultError.CorruptedData) {
                    VaultUnlockResult.CorruptedData
                } catch (_: KeystoreCorruptionException) {
                    VaultUnlockResult.CorruptedData
                } catch (_: Exception) {
                    VaultUnlockResult.Failed
                } finally {
                    Arrays.fill(dek, 0.toByte())
                }
            }
            is BiometricSecretResult.Failure -> {
                onOutcome(wrapResult.outcome)
                VaultUnlockResult.Failed
            }
            is BiometricSecretResult.Unwrapped -> {
                Arrays.fill(wrapResult.plaintext, 0.toByte())
                onOutcome(BiometricOutcome.FAILED)
                VaultUnlockResult.Failed
            }
        }
    }

    suspend fun rewrapBiometricSlotWithBiometrics(
        activity: FragmentActivity,
        biometrics: BiometricAuthenticator,
        title: String,
        subtitle: String,
    ): Boolean {
        val epochAtStart = synchronized(stateLock) {
            if (!_isUnlocked.value) {
                return false
            }
            unlockEpoch.get()
        }
        val keyCopy = synchronized(stateLock) {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                null
            } else {
                cachedMasterKey?.copyOf()
            }
        } ?: return false
        try {
            val wrapResult = biometrics.authenticateAndWrap(
                activity = activity,
                title = title,
                subtitle = subtitle,
                plaintextProvider = { keyCopy.copyOf() },
                associatedData = biometricKeySlotAad,
                requireUnchangedEnrollment = false,
                domain = BiometricGateDomain.VAULT,
            )
            return when (wrapResult) {
                is BiometricSecretResult.Wrapped -> {
                    try {
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            return false
                        }
                        withContext(ioDispatcher) {
                            val currentEnvelope = loadMasterKeyEnvelopeV2Strict()
                            val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                                version = MASTER_KEY_ENVELOPE_VERSION,
                                biometricSlot = VaultWrappedKeySlot(
                                    iv = Base64.getEncoder().encodeToString(wrapResult.iv),
                                    ciphertext = Base64.getEncoder().encodeToString(wrapResult.ciphertext),
                                ),
                                pinSlot = currentEnvelope?.pinSlot,
                            )
                            saveMasterKeyEnvelopeV2(updatedEnvelope)
                        }
                        _needsBiometricSlotRewrap.value = false
                        true
                    } catch (_: Exception) {
                        false
                    } finally {
                        Arrays.fill(wrapResult.plaintext, 0.toByte())
                    }
                }
                is BiometricSecretResult.Unwrapped -> {
                    Arrays.fill(wrapResult.plaintext, 0.toByte())
                    false
                }
                is BiometricSecretResult.Failure -> false
            }
        } finally {
            Arrays.fill(keyCopy, 0.toByte())
        }
    }

    suspend fun bindBiometricKeySlotForPinRemoval(
        activity: FragmentActivity,
        biometrics: BiometricAuthenticator,
        token: VerifiedPinRemovalToken,
        title: String,
        subtitle: String,
    ): Boolean {
        val keyCopy = synchronized(stateLock) {
            if (pendingPinRemovalTokenId != token.id) {
                null
            } else {
                pendingPinRemovalMasterKey?.copyOf() ?: cachedMasterKey?.copyOf()
            }
        } ?: return false
        try {
            val wrapResult = biometrics.authenticateAndWrap(
                activity = activity,
                title = title,
                subtitle = subtitle,
                plaintextProvider = { keyCopy.copyOf() },
                associatedData = biometricKeySlotAad,
                requireUnchangedEnrollment = false,
                domain = BiometricGateDomain.VAULT,
            )
            return when (wrapResult) {
                is BiometricSecretResult.Wrapped -> {
                    try {
                        val stillValid = synchronized(stateLock) {
                            pendingPinRemovalTokenId == token.id
                        }
                        if (!stillValid) {
                            return false
                        }
                        withContext(ioDispatcher) {
                            val currentEnvelope = loadMasterKeyEnvelopeV2Strict()
                            val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                                version = MASTER_KEY_ENVELOPE_VERSION,
                                biometricSlot = VaultWrappedKeySlot(
                                    iv = Base64.getEncoder().encodeToString(wrapResult.iv),
                                    ciphertext = Base64.getEncoder().encodeToString(wrapResult.ciphertext),
                                ),
                                pinSlot = currentEnvelope?.pinSlot,
                            )
                            saveMasterKeyEnvelopeV2(updatedEnvelope)
                        }
                        _needsBiometricSlotRewrap.value = false
                        true
                    } catch (_: Exception) {
                        false
                    } finally {
                        Arrays.fill(wrapResult.plaintext, 0.toByte())
                    }
                }
                is BiometricSecretResult.Unwrapped -> {
                    Arrays.fill(wrapResult.plaintext, 0.toByte())
                    false
                }
                is BiometricSecretResult.Failure -> false
            }
        } finally {
            Arrays.fill(keyCopy, 0.toByte())
        }
    }

    internal suspend fun unlockWithBiometrics(
        authenticate: suspend () -> BiometricOutcome,
    ): VaultUnlockResult {
        return unlockWithBiometricsCrypto(
            unwrap = { iv, ciphertext, aad ->
                val outcome = authenticate()
                if (outcome != BiometricOutcome.SUCCESS) {
                    BiometricSecretResult.Failure(outcome)
                } else {
                    val unwrapped = unwrapWithTestOrGateBiometricKey(iv, ciphertext, aad)
                    if (unwrapped != null) {
                        BiometricSecretResult.Unwrapped(unwrapped)
                    } else {
                        BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                    }
                }
            },
            wrap = { plaintextProvider, aad, requireUnchangedEnrollment ->
                val outcome = authenticate()
                if (outcome != BiometricOutcome.SUCCESS) {
                    BiometricSecretResult.Failure(outcome)
                } else {
                    val plaintext = plaintextProvider()
                    if (plaintext == null) {
                        BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                    } else {
                        val wrapped = wrapWithTestOrGateBiometricKey(
                            plaintext = plaintext,
                            associatedData = aad,
                            allowRegenerateOnInvalidation = !requireUnchangedEnrollment,
                        )
                        if (wrapped != null) {
                            BiometricSecretResult.Wrapped(
                                iv = wrapped.first,
                                ciphertext = wrapped.second,
                                plaintext = plaintext,
                            )
                        } else {
                            Arrays.fill(plaintext, 0.toByte())
                            BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                        }
                    }
                }
            },
        )
    }

    suspend fun unlockWithPin(pin: String): VaultUnlockResult {
        val epochAtStart = unlockEpoch.get()
        val cleanPin = pin.trim()
        val verification = verifyPinOutcome(cleanPin)
        if (unlockEpoch.get() != epochAtStart) {
            return VaultUnlockResult.Failed
        }
        return when (verification) {
            PinVerificationOutcome.Matched -> {
                val dekCopy = try {
                    resolveOrMigrateMasterKeyForPinUnlock(
                        cleanPin = cleanPin,
                        expectedEpoch = epochAtStart,
                    )
                } catch (_: VaultError.Locked) {
                    return VaultUnlockResult.Failed
                } catch (_: VaultError.CorruptedData) {
                    return VaultUnlockResult.CorruptedData
                } catch (_: KeystoreCorruptionException) {
                    return VaultUnlockResult.CorruptedData
                } catch (_: Exception) {
                    return VaultUnlockResult.Failed
                }
                try {
                    completeUnlockWithMasterKey(
                        expectedEpoch = epochAtStart,
                        masterKey = dekCopy,
                    )
                    reconcileBiometricSlotAfterPinUnlock(
                        expectedEpoch = epochAtStart,
                        masterKey = dekCopy,
                    )
                    VaultUnlockResult.Unlocked
                } catch (_: VaultError.Locked) {
                    VaultUnlockResult.Failed
                } catch (_: VaultError.CorruptedData) {
                    VaultUnlockResult.CorruptedData
                } catch (_: KeystoreCorruptionException) {
                    VaultUnlockResult.CorruptedData
                } catch (_: Exception) {
                    VaultUnlockResult.Failed
                } finally {
                    Arrays.fill(dekCopy, 0.toByte())
                }
            }
            PinVerificationOutcome.Mismatch -> VaultUnlockResult.InvalidPin
            is PinVerificationOutcome.LockedOut -> VaultUnlockResult.LockedOut(verification.remainingSeconds)
            PinVerificationOutcome.Corrupted -> VaultUnlockResult.CorruptedData
            PinVerificationOutcome.Failed -> VaultUnlockResult.Failed
        }
    }

    suspend fun verifyPin(pin: String): Boolean {
        return verifyPinOutcome(pin) == PinVerificationOutcome.Matched
    }

    suspend fun setupPinAndUnlock(pin: String) {
        val epochAtStart = unlockEpoch.get()
        hydrateInitialStateIfNeeded()
        if (_hasPin.value) {
            throw VaultError.Locked
        }
        val (existingPinRecord, biometricsAvailable, existingVaultData) = withContext(ioDispatcher) {
            Triple(
                loadPinRecordStrict(pinAccount),
                safeBiometricsAvailable(),
                hasExistingProtectedVaultData(vaultRootDir),
            )
        }
        if (existingPinRecord != null) {
            _hasPin.value = true
            throw VaultError.Locked
        }
        _canUseBiometrics.value = biometricsAvailable
        if (_hasExistingVaultData.value != existingVaultData) {
            _hasExistingVaultData.value = existingVaultData
        }
        if (biometricsAvailable) {
            throw VaultError.ExistingDataRequiresAuth
        }
        if (!_isUnlocked.value && existingVaultData) {
            throw VaultError.ExistingDataRequiresAuth
        }
        val cleanPin = validatePinDigits(pin, requireExactFourDigits = false)
        var previousEnvelopeForRollback: VaultMasterKeyEnvelopeV2? = null
        var didReplaceEnvelope = false
        val dekCopy = withContext(ioDispatcher) {
            val existingEnvelope = loadMasterKeyEnvelopeV2Strict()
            previousEnvelopeForRollback = existingEnvelope
            val legacyKey = loadLegacyMasterKeyV1Strict()
            val resolvedDek = synchronized(stateLock) { cachedMasterKey?.copyOf() }
                ?: legacyKey
                ?: if (!existingVaultData) {
                    AesGcmCrypto.generateRandomKey()
                } else {
                    throw VaultError.CorruptedData
                }
            val preservedBiometricSlot = if (existingVaultData || legacyKey != null) {
                existingEnvelope?.biometricSlot
            } else {
                null
            }
            try {
                val pinSlot = wrapDekWithPin(resolvedDek, cleanPin)
                val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                    version = MASTER_KEY_ENVELOPE_VERSION,
                    biometricSlot = preservedBiometricSlot,
                    pinSlot = pinSlot,
                )
                saveMasterKeyEnvelopeV2(updatedEnvelope, deleteLegacy = false)
                didReplaceEnvelope = true
                resolvedDek.copyOf()
            } finally {
                Arrays.fill(resolvedDek, 0.toByte())
            }
        }
        try {
            try {
                persistPinRecord(
                    pin = cleanPin,
                    account = pinAccount,
                    throttleAccount = pinThrottleAccount,
                    requireExactFourDigits = false,
                )
            } catch (error: Throwable) {
                if (didReplaceEnvelope) {
                    rollbackMasterKeyEnvelopeV2(previousEnvelopeForRollback)
                }
                throw error
            }
            withContext(ioDispatcher) {
                runCatching { secureStore.deleteItem(KEYSTORE_SERVICE, masterKeyAccount) }
            }
            synchronized(stateLock) {
                pendingPinRemovalTokenId = null
                clearPendingPinRemovalMasterKeyLocked()
            }
            _hasPin.value = true
            refreshLockoutState()
            if (unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            completeUnlockWithMasterKey(
                expectedEpoch = epochAtStart,
                masterKey = dekCopy,
            )
            reconcileBiometricSlotAfterPinUnlock(
                expectedEpoch = epochAtStart,
                masterKey = dekCopy,
            )
        } finally {
            Arrays.fill(dekCopy, 0.toByte())
        }
    }

    suspend fun setPin(pin: String) {
        hydrateInitialStateIfNeeded()
        if (!_isUnlocked.value) {
            if (_hasPin.value) {
                throw VaultError.Locked
            }
            val (existingPinRecord, biometricsAvailable, existingVaultData) = withContext(ioDispatcher) {
                Triple(
                    loadPinRecordStrict(pinAccount),
                    safeBiometricsAvailable(),
                    hasExistingProtectedVaultData(vaultRootDir),
                )
            }
            if (existingPinRecord != null) {
                _hasPin.value = true
                throw VaultError.Locked
            }
            _canUseBiometrics.value = biometricsAvailable
            if (_hasExistingVaultData.value != existingVaultData) {
                _hasExistingVaultData.value = existingVaultData
            }
            if (biometricsAvailable || existingVaultData) {
                throw VaultError.ExistingDataRequiresAuth
            }
        }
        val cleanPin = validatePinDigits(pin, requireExactFourDigits = false)
        val unlockedKeyCopy = synchronized(stateLock) { cachedMasterKey?.copyOf() }
        var previousEnvelopeForRollback: VaultMasterKeyEnvelopeV2? = null
        var didReplaceEnvelope = false
        if (unlockedKeyCopy != null) {
            try {
                val pinSlot = wrapDekWithPin(unlockedKeyCopy, cleanPin)
                withContext(ioDispatcher) {
                    val existingEnvelope = loadMasterKeyEnvelopeV2Strict()
                    previousEnvelopeForRollback = existingEnvelope
                    val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                        version = MASTER_KEY_ENVELOPE_VERSION,
                        biometricSlot = existingEnvelope?.biometricSlot,
                        pinSlot = pinSlot,
                    )
                    saveMasterKeyEnvelopeV2(updatedEnvelope, deleteLegacy = false)
                    didReplaceEnvelope = true
                }
            } finally {
                Arrays.fill(unlockedKeyCopy, 0.toByte())
            }
        }
        try {
            persistPinRecord(
                pin = cleanPin,
                account = pinAccount,
                throttleAccount = pinThrottleAccount,
                requireExactFourDigits = false,
            )
        } catch (error: Throwable) {
            if (didReplaceEnvelope) {
                rollbackMasterKeyEnvelopeV2(previousEnvelopeForRollback)
            }
            throw error
        }
        if (didReplaceEnvelope) {
            withContext(ioDispatcher) {
                runCatching { secureStore.deleteItem(KEYSTORE_SERVICE, masterKeyAccount) }
            }
        }
        synchronized(stateLock) {
            pendingPinRemovalTokenId = null
            clearPendingPinRemovalMasterKeyLocked()
        }
        _hasPin.value = true
        refreshLockoutState()
        val activeKeyCopy = synchronized(stateLock) { cachedMasterKey?.copyOf() }
        if (activeKeyCopy != null) {
            try {
                reconcileBiometricSlotAfterPinUnlock(
                    expectedEpoch = unlockEpoch.get(),
                    masterKey = activeKeyCopy,
                )
            } finally {
                Arrays.fill(activeKeyCopy, 0.toByte())
            }
        }
    }

    suspend fun configurePinFromSettings(currentPin: String?, newPin: String) {
        hydrateInitialStateIfNeeded()
        if (!_hasPin.value) {
            val existingPinRecord = withContext(ioDispatcher) {
                loadPinRecordStrict(pinAccount)
            }
            if (existingPinRecord != null) {
                _hasPin.value = true
            }
        }
        var verifiedCurrentPin: String? = null
        if (_hasPin.value) {
            withContext(ioDispatcher) {
                ensureThrottleLoaded(pinThrottleAccount)
            }
            val remaining = _pinLockout.refresh()
            if (remaining > 0) {
                throw VaultError.LockoutActive(remaining)
            }
            if (currentPin == null) {
                throw VaultError.InvalidCurrentPin
            }
            val cleanCurrent = currentPin.trim()
            when (val outcome = verifyPinOutcome(cleanCurrent)) {
                PinVerificationOutcome.Matched -> {
                    verifiedCurrentPin = cleanCurrent
                }
                is PinVerificationOutcome.LockedOut -> throw VaultError.LockoutActive(outcome.remainingSeconds)
                PinVerificationOutcome.Mismatch -> throw VaultError.InvalidCurrentPin
                PinVerificationOutcome.Corrupted -> throw VaultError.CorruptedData
                PinVerificationOutcome.Failed -> throw VaultError.CorruptedData
            }
        } else if (!_isUnlocked.value) {
            val (biometricsAvailable, existingVaultData) = withContext(ioDispatcher) {
                safeBiometricsAvailable() to hasExistingProtectedVaultData(vaultRootDir)
            }
            _canUseBiometrics.value = biometricsAvailable
            if (_hasExistingVaultData.value != existingVaultData) {
                _hasExistingVaultData.value = existingVaultData
            }
            if (biometricsAvailable || existingVaultData) {
                throw VaultError.ExistingDataRequiresAuth
            }
        }
        val cleanNewPin = validatePinDigits(newPin, requireExactFourDigits = false)
        val dekCopy = resolveMasterKeyForPinRewrap(verifiedCurrentPin = verifiedCurrentPin)
        var previousEnvelopeForRollback: VaultMasterKeyEnvelopeV2? = null
        var didReplaceEnvelope = false
        if (dekCopy != null) {
            try {
                val pinSlot = wrapDekWithPin(dekCopy, cleanNewPin)
                withContext(ioDispatcher) {
                    val existingEnvelope = loadMasterKeyEnvelopeV2Strict()
                    previousEnvelopeForRollback = existingEnvelope
                    val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                        version = MASTER_KEY_ENVELOPE_VERSION,
                        biometricSlot = existingEnvelope?.biometricSlot,
                        pinSlot = pinSlot,
                    )
                    saveMasterKeyEnvelopeV2(updatedEnvelope, deleteLegacy = false)
                    didReplaceEnvelope = true
                }
            } finally {
                Arrays.fill(dekCopy, 0.toByte())
            }
        }
        try {
            persistPinRecord(
                pin = cleanNewPin,
                account = pinAccount,
                throttleAccount = pinThrottleAccount,
                requireExactFourDigits = false,
            )
        } catch (error: Throwable) {
            if (didReplaceEnvelope) {
                rollbackMasterKeyEnvelopeV2(previousEnvelopeForRollback)
            }
            throw error
        }
        if (didReplaceEnvelope) {
            withContext(ioDispatcher) {
                runCatching { secureStore.deleteItem(KEYSTORE_SERVICE, masterKeyAccount) }
            }
        }
        synchronized(stateLock) {
            pendingPinRemovalTokenId = null
            clearPendingPinRemovalMasterKeyLocked()
        }
        _hasPin.value = true
        refreshLockoutState()
        val activeKeyCopy = synchronized(stateLock) { cachedMasterKey?.copyOf() }
        if (activeKeyCopy != null) {
            try {
                reconcileBiometricSlotAfterPinUnlock(
                    expectedEpoch = unlockEpoch.get(),
                    masterKey = activeKeyCopy,
                )
            } finally {
                Arrays.fill(activeKeyCopy, 0.toByte())
            }
        }
    }

    suspend fun removePin(currentPin: String) {
        val token = verifyPinForRemoval(currentPin)
        withContext(ioDispatcher) {
            completePinRemoval(token)
        }
    }

    suspend fun verifyPinForRemoval(currentPin: String): VerifiedPinRemovalToken {
        val biometricsAvailableBefore = withContext(ioDispatcher) {
            ensureThrottleLoaded(pinThrottleAccount)
            safeBiometricsAvailable()
        }
        _canUseBiometrics.value = biometricsAvailableBefore
        if (!biometricsAvailableBefore) {
            throw VaultError.BiometricsRequiredToRemovePin
        }
        val remaining = _pinLockout.refresh()
        if (remaining > 0) {
            throw VaultError.LockoutActive(remaining)
        }
        val epochAtStart = unlockEpoch.get()
        val cleanCurrent = currentPin.trim()
        when (val outcome = verifyPinOutcome(cleanCurrent)) {
            PinVerificationOutcome.Matched -> Unit
            is PinVerificationOutcome.LockedOut -> throw VaultError.LockoutActive(outcome.remainingSeconds)
            PinVerificationOutcome.Mismatch -> throw VaultError.InvalidCurrentPin
            PinVerificationOutcome.Corrupted -> throw VaultError.CorruptedData
            PinVerificationOutcome.Failed -> throw VaultError.CorruptedData
        }
        if (unlockEpoch.get() != epochAtStart) {
            throw VaultError.Locked
        }
        val unwrappedForRemoval = resolveMasterKeyForPinRewrap(verifiedCurrentPin = cleanCurrent)
        val biometricsAvailableAfter = withContext(ioDispatcher) {
            safeBiometricsAvailable()
        }
        _canUseBiometrics.value = biometricsAvailableAfter
        if (!biometricsAvailableAfter) {
            unwrappedForRemoval?.let { Arrays.fill(it, 0.toByte()) }
            throw VaultError.BiometricsRequiredToRemovePin
        }
        val token = VerifiedPinRemovalToken(UUID.randomUUID().toString())
        synchronized(stateLock) {
            clearPendingPinRemovalMasterKeyLocked()
            pendingPinRemovalTokenId = token.id
            pendingPinRemovalMasterKey = unwrappedForRemoval
        }
        return token
    }

    fun completePinRemoval(token: VerifiedPinRemovalToken) {
        val biometricsAvailable = safeBiometricsAvailable()
        _canUseBiometrics.value = biometricsAvailable
        if (!biometricsAvailable) {
            synchronized(stateLock) {
                pendingPinRemovalTokenId = null
                clearPendingPinRemovalMasterKeyLocked()
            }
            throw VaultError.BiometricsRequiredToRemovePin
        }
        val matchesPending = synchronized(stateLock) {
            val matches = pendingPinRemovalTokenId == token.id
            if (matches) {
                pendingPinRemovalTokenId = null
                clearPendingPinRemovalMasterKeyLocked()
            }
            matches
        }
        if (!matchesPending) {
            throw VaultError.InvalidCurrentPin
        }
        try {
            val envelope = loadMasterKeyEnvelopeV2Strict()
            if (envelope != null) {
                if (envelope.biometricSlot != null) {
                    saveMasterKeyEnvelopeV2(envelope.copy(pinSlot = null))
                } else if (!hasExistingProtectedVaultData(vaultRootDir)) {
                    secureStore.deleteItem(KEYSTORE_SERVICE, masterKeyV2Account)
                } else {
                    throw VaultError.BiometricsRequiredToRemovePin
                }
            }
            secureStore.deleteItem(KEYSTORE_SERVICE, pinAccount)
        } catch (vaultError: VaultError) {
            throw vaultError
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
        resetThrottle(pinThrottleAccount)
        _hasPin.value = false
        refreshLockoutState()
    }

    fun invalidatePendingPinRemoval() {
        synchronized(stateLock) {
            pendingPinRemovalTokenId = null
            clearPendingPinRemovalMasterKeyLocked()
        }
    }

    suspend fun syncSharedPasscode(passcode: String) {
        val clean = validatePinDigits(passcode, requireExactFourDigits = true)
        sharedPasscodeVerificationMutex.withLock {
            persistPinRecord(
                pin = clean,
                account = sharedPasscodeAccount,
                throttleAccount = sharedPasscodeThrottleAccount,
                requireExactFourDigits = true,
            )
            val mac = sessionPasscodeMac(clean)
            synchronized(stateLock) {
                syncedSharedPasscodeSessionMac?.let { previous -> Arrays.fill(previous, 0.toByte()) }
                syncedSharedPasscodeSessionMac = mac
            }
            sharedPasscodeEpoch.incrementAndGet()
            _hasSharedPasscode.value = true
            refreshLockoutState()
        }
    }

    suspend fun syncSharedPasscodeIfNeeded(passcode: String) {
        val clean = validatePinDigits(passcode, requireExactFourDigits = true)
        val candidateMac = sessionPasscodeMac(clean)
        val alreadySynced = synchronized(stateLock) {
            val existingMac = syncedSharedPasscodeSessionMac
            _hasSharedPasscode.value &&
                existingMac != null &&
                Pbkdf2Crypto.constantTimeEquals(existingMac, candidateMac)
        }
        if (alreadySynced) {
            Arrays.fill(candidateMac, 0.toByte())
            return
        }
        val existingRecord = when (
            val probe = withContext(ioDispatcher) {
                probePinRecord(sharedPasscodeAccount)
            }
        ) {
            is StoreReadResult.Found -> probe.value
            StoreReadResult.NotFound,
            StoreReadResult.Locked -> null
        }
        if (existingRecord != null) {
            val match = verifyDigestOffMain(clean, existingRecord)
            if (match != null && match.matched) {
                withContext(ioDispatcher) {
                    resetThrottle(sharedPasscodeThrottleAccount)
                }
                synchronized(stateLock) {
                    syncedSharedPasscodeSessionMac?.let { previous -> Arrays.fill(previous, 0.toByte()) }
                    syncedSharedPasscodeSessionMac = candidateMac
                }
                sharedPasscodeEpoch.incrementAndGet()
                _hasSharedPasscode.value = true
                refreshLockoutState()
                return
            }
        }
        Arrays.fill(candidateMac, 0.toByte())
        syncSharedPasscode(clean)
    }

    fun clearSharedPasscode() {
        val epochAtClear = sharedPasscodeEpoch.incrementAndGet()
        synchronized(stateLock) {
            syncedSharedPasscodeSessionMac?.let { previous -> Arrays.fill(previous, 0.toByte()) }
            syncedSharedPasscodeSessionMac = null
            cachedSharedPasscodeThrottle = null
            sharedPasscodeThrottleLoaded = true
        }
        _hasSharedPasscode.value = false
        refreshLockoutState()
        if (isOnAndroidMainThread()) {
            backgroundScope.launch(ioDispatcher) {
                sharedPasscodeVerificationMutex.withLock {
                    if (sharedPasscodeEpoch.get() == epochAtClear) {
                        deleteSharedPasscodeItemsFromStore()
                    }
                }
            }
        } else {
            deleteSharedPasscodeItemsFromStore()
        }
    }

    private fun deleteSharedPasscodeItemsFromStore() {
        try {
            secureStore.deleteItem(KEYSTORE_SERVICE, sharedPasscodeAccount)
        } catch (_: Exception) {
        }
        try {
            secureStore.deleteItem(KEYSTORE_SERVICE, sharedPasscodeThrottleAccount)
        } catch (_: Exception) {
        }
    }

    suspend fun verifySharedPasscode(passcode: String): Boolean {
        return sharedPasscodeVerificationMutex.withLock {
            withContext(ioDispatcher) {
                ensureThrottleLoaded(sharedPasscodeThrottleAccount)
            }
            val remaining = _sharedPasscodeLockout.refresh()
            if (remaining > 0) {
                return@withLock false
            }
            val clean = passcode.trim()
            if (!isValidDigits(clean, minLength = 4, maxLength = 4)) {
                return@withLock false
            }
            val record = when (
                val probe = withContext(ioDispatcher) {
                    probePinRecord(sharedPasscodeAccount)
                }
            ) {
                is StoreReadResult.Found -> probe.value
                StoreReadResult.NotFound,
                StoreReadResult.Locked -> return@withLock false
            }
            val match = verifyDigestOffMain(clean, record) ?: return@withLock false
            if (!match.matched) {
                withContext(ioDispatcher) {
                    recordFailedAttempt(sharedPasscodeThrottleAccount)
                }
                _sharedPasscodeLockout.refresh()
                return@withLock false
            }
            withContext(ioDispatcher) {
                resetThrottle(sharedPasscodeThrottleAccount)
            }
            if (match.needsUpgrade) {
                try {
                    persistPinRecord(
                        pin = clean,
                        account = sharedPasscodeAccount,
                        throttleAccount = sharedPasscodeThrottleAccount,
                        requireExactFourDigits = true,
                    )
                } catch (_: Exception) {
                }
            }
            val mac = sessionPasscodeMac(clean)
            synchronized(stateLock) {
                syncedSharedPasscodeSessionMac?.let { previous -> Arrays.fill(previous, 0.toByte()) }
                syncedSharedPasscodeSessionMac = mac
            }
            _sharedPasscodeLockout.refresh()
            true
        }
    }

    fun recordSensitiveUnder18Metadata(
        sha256Hash: String,
        who: String = "",
        platform: String = "",
        occurredNote: String = "",
    ): AddEvidenceResult {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        val cleanHash = sha256Hash.trim().lowercase(Locale.ROOT)
        if (!isValidSha256Hex(cleanHash)) {
            throw VaultError.UnsupportedMedia
        }
        val cleanWho = sanitizeScalarField(who, MAX_WHO_SCALARS)
        val cleanPlatform = sanitizeScalarField(platform, MAX_PLATFORM_SCALARS)
        val cleanNote = sanitizeScalarField(occurredNote, MAX_OCCURRED_NOTE_SCALARS)
        return AddEvidenceResult.BlockedSensitiveUnder18(
            sha256Hash = cleanHash,
            note = buildSensitiveMetadataNote(
                who = cleanWho,
                platform = cleanPlatform,
                occurredNote = cleanNote,
            ),
        )
    }

    suspend fun addEvidence(
        inputStream: InputStream,
        filename: String,
        mimeType: String,
        who: String = "",
        platform: String = "",
        occurredNote: String = "",
        isSensitiveUnder18: Boolean = false,
        precomputedSha256: String? = null,
        precomputedPosterJpeg: ByteArray? = null,
    ): AddEvidenceResult {
        val epochAtStart = requireUnlockedEpoch()
        val cleanWho = sanitizeScalarField(who, MAX_WHO_SCALARS)
        val cleanPlatform = sanitizeScalarField(platform, MAX_PLATFORM_SCALARS)
        val cleanNote = sanitizeScalarField(occurredNote, MAX_OCCURRED_NOTE_SCALARS)
        val cleanPrecomputedSha256 = precomputedSha256?.trim()?.lowercase(Locale.ROOT)
            ?.takeIf { hash -> isValidSha256Hex(hash) }

        if (isSensitiveUnder18) {
            val (sha256Hex, totalBytes) = withContext(ioDispatcher) {
                streamSha256AndCount(inputStream)
            }
            if (totalBytes <= 0L) {
                throw VaultError.UnsupportedMedia
            }
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            return AddEvidenceResult.BlockedSensitiveUnder18(
                sha256Hash = sha256Hex,
                note = buildSensitiveMetadataNote(
                    who = cleanWho,
                    platform = cleanPlatform,
                    occurredNote = cleanNote,
                ),
            )
        }

        val requestedMime = normalizeRequestedMimeType(mimeType)
        val isVideo = requestedMime.startsWith("video/")
        val isImage = requestedMime.startsWith("image/")
        if (!isImage && !isVideo) {
            throw VaultError.UnsupportedMedia
        }

        val canStreamDirectly = isVideo || (isImage && requestedMime in ALLOWED_ORIGINAL_IMAGE_MIME_TYPES)
        if (canStreamDirectly) {
            return withTrackedUnlockedJob(epochAtStart) {
                val itemId = UUID.randomUUID().toString()
                val relativePath = "$ITEMS_SUBDIRECTORY/$itemId.enc"
                val cleanFilename = sanitizedFilename(filename, itemId, requestedMime)
                val videoExt = cleanFilename.substringAfterLast('.', "")

                val pendingOutcomeRef = AtomicReference<WriteEvidenceOutcome?>(null)
                val writeOutcome = try {
                    withContext(ioDispatcher) {
                        val activeContext = currentCoroutineContext()
                        val firstByte = inputStream.read()
                        if (firstByte < 0) {
                            throw VaultError.UnsupportedMedia
                        }
                        ensureVaultDirectories(vaultRootDir)
                        val destinationFile = resolvedFile(relativePath)
                        val thumbFile = resolvedFile(thumbnailRelativePath(itemId))
                        val blurFile = resolvedFile(blurredThumbnailRelativePath(itemId))
                        val keyCopy = acquireMasterKeyCopy(
                            allowCreate = true,
                            expectedEpoch = epochAtStart,
                        )
                        var blurredBitmap: Bitmap? = null
                        try {
                            val boundedStream = PrependedBoundedInputStream(
                                firstByte = firstByte,
                                delegate = inputStream,
                                maxBytes = MAX_LOCAL_VAULT_BYTES.toLong(),
                            )
                            val itemAad = itemPayloadAad(itemId)
                            val sealResult = AesGcmCrypto.sealToFile(
                                input = boundedStream,
                                key = keyCopy,
                                destination = destinationFile,
                                syncToDisk = true,
                                associatedData = itemAad,
                                checkCancellation = { activeContext.ensureActive() },
                            )
                            if (cleanPrecomputedSha256 != null && cleanPrecomputedSha256 != sealResult.sha256Hex) {
                                throw VaultError.CorruptedData
                            }
                            val thumbnailBytes: ByteArray?
                            val blurredBytes: ByteArray?
                            if (isVideo) {
                                thumbnailBytes = precomputedPosterJpeg?.takeIf { bytes -> bytes.isNotEmpty() }
                                    ?: extractVideoPosterFromEncryptedFile(
                                        encryptedVideoFile = destinationFile,
                                        itemId = itemId,
                                        masterKey = keyCopy,
                                        fileExtension = videoExt,
                                        maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
                                        checkCancellation = { activeContext.ensureActive() },
                                    )
                                blurredBytes = thumbnailBytes?.let { thumb ->
                                    imageProcessor.blurToJpeg(
                                        imageData = thumb,
                                        maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                                        blurRadius = BLURRED_THUMBNAIL_RADIUS,
                                    )
                                }
                                blurredBitmap = blurredBytes?.let { bytes -> decodeBitmapOnAndroid(bytes) }
                            } else if (precomputedPosterJpeg != null && precomputedPosterJpeg.isNotEmpty()) {
                                thumbnailBytes = precomputedPosterJpeg
                                blurredBytes = imageProcessor.blurToJpeg(
                                    imageData = precomputedPosterJpeg,
                                    maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                                    blurRadius = BLURRED_THUMBNAIL_RADIUS,
                                )
                                blurredBitmap = blurredBytes?.let { bytes -> decodeBitmapOnAndroid(bytes) }
                            } else {
                                val derivedPair = deriveImageThumbnailAndBlurFromEncryptedFile(
                                    encryptedImageFile = destinationFile,
                                    itemId = itemId,
                                    masterKey = keyCopy,
                                    checkCancellation = { activeContext.ensureActive() },
                                )
                                thumbnailBytes = derivedPair.thumbnailBytes
                                blurredBytes = derivedPair.blurredBytes
                                blurredBitmap = derivedPair.blurredBitmap
                            }

                            if (thumbnailBytes != null && thumbnailBytes.isNotEmpty()) {
                                try {
                                    writeFileAtomically(
                                        targetFile = thumbFile,
                                        bytes = AesGcmCrypto.seal(
                                            plaintext = thumbnailBytes,
                                            key = keyCopy,
                                            associatedData = itemThumbnailAad(itemId),
                                        ),
                                        syncToDisk = false,
                                    )
                                } catch (_: Exception) {
                                }
                            }
                            if (blurredBytes != null && blurredBytes.isNotEmpty()) {
                                try {
                                    writeFileAtomically(
                                        targetFile = blurFile,
                                        bytes = AesGcmCrypto.seal(
                                            plaintext = blurredBytes,
                                            key = keyCopy,
                                            associatedData = itemBlurredAad(itemId),
                                        ),
                                        syncToDisk = false,
                                    )
                                } catch (_: Exception) {
                                }
                            }
                            activeContext.ensureActive()
                            val resultBitmap = blurredBitmap
                            blurredBitmap = null
                            val outcome = WriteEvidenceOutcome(
                                masterKeyCopy = keyCopy.copyOf(),
                                destinationFile = destinationFile,
                                thumbFile = thumbFile,
                                blurFile = blurFile,
                                blurredBytes = blurredBytes,
                                blurredBitmap = resultBitmap,
                                sha256Hex = sealResult.sha256Hex,
                                byteSize = sealResult.byteCount,
                            )
                            pendingOutcomeRef.set(outcome)
                            outcome
                        } catch (error: Throwable) {
                            blurredBitmap?.recycle()
                            deleteFilesBestEffort(destinationFile, thumbFile, blurFile)
                            throw error
                        } finally {
                            Arrays.fill(keyCopy, 0.toByte())
                        }
                    }
                } catch (error: Throwable) {
                    pendingOutcomeRef.getAndSet(null)?.let { leaked ->
                        leaked.blurredBitmap?.recycle()
                        Arrays.fill(leaked.masterKeyCopy, 0.toByte())
                        withContext(NonCancellable + ioDispatcher) {
                            deleteFilesBestEffort(
                                leaked.destinationFile,
                                leaked.thumbFile,
                                leaked.blurFile,
                            )
                        }
                    }
                    throw error
                }
                pendingOutcomeRef.set(null)

                commitWrittenEvidence(
                    itemId = itemId,
                    relativePath = relativePath,
                    sha256Hex = writeOutcome.sha256Hex,
                    effectiveMime = requestedMime,
                    cleanFilename = cleanFilename,
                    cleanWho = cleanWho,
                    cleanPlatform = cleanPlatform,
                    cleanNote = cleanNote,
                    epochAtStart = epochAtStart,
                    writeOutcome = writeOutcome,
                )
            }
        }

        val (bufferedBytes, sha256Hex) = withContext(ioDispatcher) {
            readBoundedWithSha256(inputStream, MAX_LOCAL_VAULT_BYTES)
        }
        if (bufferedBytes.isEmpty()) {
            throw VaultError.UnsupportedMedia
        }
        return addEvidence(
            data = bufferedBytes,
            filename = filename,
            mimeType = mimeType,
            who = cleanWho,
            platform = cleanPlatform,
            occurredNote = cleanNote,
            isSensitiveUnder18 = false,
            precomputedSha256 = sha256Hex,
        )
    }

    suspend fun addEvidence(
        data: ByteArray,
        filename: String,
        mimeType: String,
        who: String = "",
        platform: String = "",
        occurredNote: String = "",
        isSensitiveUnder18: Boolean = false,
        precomputedSha256: String? = null,
    ): AddEvidenceResult {
        val epochAtStart = requireUnlockedEpoch()
        if (data.isEmpty()) {
            throw VaultError.UnsupportedMedia
        }
        val cleanWho = sanitizeScalarField(who, MAX_WHO_SCALARS)
        val cleanPlatform = sanitizeScalarField(platform, MAX_PLATFORM_SCALARS)
        val cleanNote = sanitizeScalarField(occurredNote, MAX_OCCURRED_NOTE_SCALARS)

        if (isSensitiveUnder18) {
            val sha256Hex = resolveOrComputeSha256(data, precomputedSha256)
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            return AddEvidenceResult.BlockedSensitiveUnder18(
                sha256Hash = sha256Hex,
                note = buildSensitiveMetadataNote(
                    who = cleanWho,
                    platform = cleanPlatform,
                    occurredNote = cleanNote,
                ),
            )
        }

        if (data.size > MAX_LOCAL_VAULT_BYTES) {
            throw VaultError.FileTooLarge
        }

        val requestedMime = normalizeRequestedMimeType(mimeType)
        val isVideo = requestedMime.startsWith("video/")
        val isImage = requestedMime.startsWith("image/")
        if (!isImage && !isVideo) {
            throw VaultError.UnsupportedMedia
        }

        return withTrackedUnlockedJob(epochAtStart) {
            val effectiveBytes: ByteArray
            val effectiveMime: String
            val cleanPrecomputedSha256: String?
            if (isImage && requestedMime !in ALLOWED_ORIGINAL_IMAGE_MIME_TYPES) {
                val transcoded = withContext(defaultDispatcher) {
                    val activeContext = currentCoroutineContext()
                    if (imageProcessor is DefaultVaultImageProcessor) {
                        imageProcessor.transcodeToJpegCancellable(
                            imageData = data,
                            maxBytes = MAX_LOCAL_VAULT_BYTES,
                            checkCancellation = { activeContext.ensureActive() },
                        )
                    } else {
                        imageProcessor.transcodeToJpeg(data, MAX_LOCAL_VAULT_BYTES)
                    }
                } ?: throw VaultError.UnsupportedMedia
                if (transcoded.size > MAX_LOCAL_VAULT_BYTES) {
                    throw VaultError.FileTooLarge
                }
                effectiveBytes = transcoded
                effectiveMime = "image/jpeg"
                cleanPrecomputedSha256 = null
            } else {
                effectiveBytes = data
                effectiveMime = requestedMime
                cleanPrecomputedSha256 = precomputedSha256?.trim()?.lowercase(Locale.ROOT)
                    ?.takeIf { hash -> isValidSha256Hex(hash) }
            }

            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }

            val itemId = UUID.randomUUID().toString()
            val relativePath = "$ITEMS_SUBDIRECTORY/$itemId.enc"
            val cleanFilename = sanitizedFilename(filename, itemId, effectiveMime)
            val videoExt = cleanFilename.substringAfterLast('.', "")

            val pendingOutcomeRef = AtomicReference<WriteEvidenceOutcome?>(null)
            val writeOutcome = try {
                withContext(ioDispatcher) {
                    val activeContext = currentCoroutineContext()
                    ensureVaultDirectories(vaultRootDir)
                    val destinationFile = resolvedFile(relativePath)
                    val thumbFile = resolvedFile(thumbnailRelativePath(itemId))
                    val blurFile = resolvedFile(blurredThumbnailRelativePath(itemId))
                    val keyCopy = acquireMasterKeyCopy(
                        allowCreate = true,
                        expectedEpoch = epochAtStart,
                    )
                    var blurredBitmap: Bitmap? = null
                    try {
                        val sealResult = AesGcmCrypto.sealToFile(
                            input = ByteArrayInputStream(effectiveBytes),
                            key = keyCopy,
                            destination = destinationFile,
                            syncToDisk = true,
                            associatedData = itemPayloadAad(itemId),
                            checkCancellation = { activeContext.ensureActive() },
                        )
                        if (cleanPrecomputedSha256 != null && cleanPrecomputedSha256 != sealResult.sha256Hex) {
                            throw VaultError.CorruptedData
                        }
                        val finalSha256 = sealResult.sha256Hex

                        val thumbnailBytes: ByteArray?
                        val blurredBytes: ByteArray?
                        if (isVideo) {
                            thumbnailBytes = extractVideoPosterFromBytes(
                                videoData = effectiveBytes,
                                fileExtension = videoExt,
                                maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
                            )
                            blurredBytes = thumbnailBytes?.let { thumb ->
                                imageProcessor.blurToJpeg(
                                    imageData = thumb,
                                    maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                                    blurRadius = BLURRED_THUMBNAIL_RADIUS,
                                )
                            }
                            blurredBitmap = blurredBytes?.let { bytes -> decodeBitmapOnAndroid(bytes) }
                        } else if (imageProcessor is DefaultVaultImageProcessor) {
                            val mediaPair = imageProcessor.createThumbnailAndBlur(
                                imageData = effectiveBytes,
                                thumbnailMaxDimension = PERSISTED_THUMBNAIL_DIMENSION,
                                blurMaxDimension = BLURRED_THUMBNAIL_DIMENSION,
                                blurRadius = BLURRED_THUMBNAIL_RADIUS,
                            )
                            thumbnailBytes = mediaPair.thumbnailBytes
                            blurredBytes = mediaPair.blurredBytes
                            blurredBitmap = mediaPair.blurredBitmap
                        } else {
                            thumbnailBytes = imageProcessor.downscaleToJpeg(
                                imageData = effectiveBytes,
                                maxDimension = PERSISTED_THUMBNAIL_DIMENSION,
                            )
                            blurredBytes = thumbnailBytes?.let { thumb ->
                                imageProcessor.blurToJpeg(
                                    imageData = thumb,
                                    maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                                    blurRadius = BLURRED_THUMBNAIL_RADIUS,
                                )
                            }
                            blurredBitmap = blurredBytes?.let { bytes -> decodeBitmapOnAndroid(bytes) }
                        }

                        if (thumbnailBytes != null && thumbnailBytes.isNotEmpty()) {
                            try {
                                writeFileAtomically(
                                    targetFile = thumbFile,
                                    bytes = AesGcmCrypto.seal(
                                        plaintext = thumbnailBytes,
                                        key = keyCopy,
                                        associatedData = itemThumbnailAad(itemId),
                                    ),
                                    syncToDisk = false,
                                )
                            } catch (_: Exception) {
                            }
                        }

                        if (blurredBytes != null && blurredBytes.isNotEmpty()) {
                            try {
                                writeFileAtomically(
                                    targetFile = blurFile,
                                    bytes = AesGcmCrypto.seal(
                                        plaintext = blurredBytes,
                                        key = keyCopy,
                                        associatedData = itemBlurredAad(itemId),
                                    ),
                                    syncToDisk = false,
                                )
                            } catch (_: Exception) {
                            }
                        }

                        activeContext.ensureActive()
                        val resultBitmap = blurredBitmap
                        blurredBitmap = null
                        val outcome = WriteEvidenceOutcome(
                            masterKeyCopy = keyCopy.copyOf(),
                            destinationFile = destinationFile,
                            thumbFile = thumbFile,
                            blurFile = blurFile,
                            blurredBytes = blurredBytes,
                            blurredBitmap = resultBitmap,
                            sha256Hex = finalSha256,
                            byteSize = sealResult.byteCount,
                        )
                        pendingOutcomeRef.set(outcome)
                        outcome
                    } catch (error: Throwable) {
                        blurredBitmap?.recycle()
                        deleteFilesBestEffort(destinationFile, thumbFile, blurFile)
                        throw error
                    } finally {
                        Arrays.fill(keyCopy, 0.toByte())
                    }
                }
            } catch (error: Throwable) {
                pendingOutcomeRef.getAndSet(null)?.let { leaked ->
                    leaked.blurredBitmap?.recycle()
                    Arrays.fill(leaked.masterKeyCopy, 0.toByte())
                    withContext(NonCancellable + ioDispatcher) {
                        deleteFilesBestEffort(
                            leaked.destinationFile,
                            leaked.thumbFile,
                            leaked.blurFile,
                        )
                    }
                }
                throw error
            }
            pendingOutcomeRef.set(null)

            commitWrittenEvidence(
                itemId = itemId,
                relativePath = relativePath,
                sha256Hex = writeOutcome.sha256Hex,
                effectiveMime = effectiveMime,
                cleanFilename = cleanFilename,
                cleanWho = cleanWho,
                cleanPlatform = cleanPlatform,
                cleanNote = cleanNote,
                epochAtStart = epochAtStart,
                writeOutcome = writeOutcome,
            )
        }
    }

    private suspend fun commitWrittenEvidence(
        itemId: String,
        relativePath: String,
        sha256Hex: String,
        effectiveMime: String,
        cleanFilename: String,
        cleanWho: String,
        cleanPlatform: String,
        cleanNote: String,
        epochAtStart: Long,
        writeOutcome: WriteEvidenceOutcome,
    ): AddEvidenceResult {
        var cachedBlurredBitmap = false
        var manifestPersisted = false
        try {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }

            val createdItem = VaultItem(
                id = itemId,
                createdAtIso = Instant.ofEpochMilli(wallClockMillis()).toString(),
                sha256Hash = sha256Hex,
                mimeType = effectiveMime,
                filename = cleanFilename,
                encryptedRelPath = relativePath,
                who = cleanWho,
                platform = cleanPlatform,
                occurredNote = cleanNote,
                byteSize = writeOutcome.byteSize,
            )

            manifestMutationMutex.withLock {
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    throw VaultError.Locked
                }
                val updatedItems = listOf(createdItem) + _items.value
                withContext(ioDispatcher) {
                    saveManifest(updatedItems, vaultRootDir, writeOutcome.masterKeyCopy)
                }
                manifestPersisted = true
                _hasExistingVaultData.value = true
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    throw VaultError.Locked
                }
                cacheMasterKeyIfUnlocked(writeOutcome.masterKeyCopy, epochAtStart)
                _items.value = updatedItems
            }

            writeOutcome.blurredBytes?.let { blurred ->
                val blurKey = blurredThumbnailCacheKey(itemId, PERSISTED_THUMBNAIL_DIMENSION)
                cachedBlurredBitmap = mediaCache.put(blurKey, itemId, blurred, writeOutcome.blurredBitmap)
            }

            return AddEvidenceResult.Saved(createdItem)
        } catch (error: Throwable) {
            if (!manifestPersisted) {
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(
                        writeOutcome.destinationFile,
                        writeOutcome.thumbFile,
                        writeOutcome.blurFile,
                    )
                }
            }
            throw error
        } finally {
            if (!cachedBlurredBitmap) {
                writeOutcome.blurredBitmap?.recycle()
            }
            Arrays.fill(writeOutcome.masterKeyCopy, 0.toByte())
        }
    }

    suspend fun estimatePlaintextByteSize(item: VaultItem): Long? {
        item.byteSize?.takeIf { size -> size >= 0L }?.let { return it }
        requireUnlockedEpoch()
        return withContext(ioDispatcher) {
            val targetFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull() ?: return@withContext null
            AesGcmCrypto.estimatePlaintextByteSize(targetFile)
        }
    }

    suspend fun decryptToTemporaryFile(
        item: VaultItem,
        prefix: String = "keben-upload-",
    ): File {
        val epochAtStart = requireUnlockedEpoch()
        val rawExtension = item.filename.substringAfterLast('.', "")
        val safeExtension = if (item.isVideo) {
            sanitizedVideoExtension(rawExtension)
        } else {
            rawExtension.trim().lowercase(Locale.ROOT)
                .filter { character -> character in 'a'..'z' || character in '0'..'9' }
                .takeIf { ext -> ext.length in 1..6 }
                ?: "bin"
        }
        val targetTempFile = File(tempDir, "$prefix${UUID.randomUUID()}.$safeExtension")
        return withTrackedUnlockedJob(epochAtStart) {
            try {
                withContext(ioDispatcher) {
                    val activeContext = currentCoroutineContext()
                    val sourceFile = resolvedFile(item.encryptedRelPath)
                    if (!sourceFile.exists()) {
                        throw FileNotFoundException("Không tìm thấy tệp bằng chứng trên thiết bị.")
                    }
                    val keyCopy = acquireMasterKeyCopy(
                        allowCreate = false,
                        expectedEpoch = epochAtStart,
                    )
                    try {
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            throw VaultError.Locked
                        }
                        if (!tempDir.exists()) {
                            tempDir.mkdirs()
                        }
                        val expectedHash = item.sha256Hash.trim().lowercase(Locale.ROOT)
                        if (!isValidSha256Hex(expectedHash)) {
                            throw VaultError.CorruptedData
                        }
                        activeTempFilePaths.add(targetTempFile.absolutePath)
                        try {
                            AesGcmCrypto.openToFile(
                                source = sourceFile,
                                key = keyCopy,
                                destination = targetTempFile,
                                syncToDisk = false,
                                associatedData = itemPayloadAad(item.id),
                                allowLegacyUnboundAad = !enforceStrictV3Aad,
                                expectedSha256Hex = expectedHash,
                                onStagingFileCreated = { staging ->
                                    activeTempFilePaths.add(staging.absolutePath)
                                },
                                onStagingFileFinished = { staging ->
                                    activeTempFilePaths.remove(staging.absolutePath)
                                },
                                checkCancellation = { activeContext.ensureActive() },
                            )
                        } catch (_: KeystoreCorruptionException) {
                            throw VaultError.CorruptedData
                        }
                        if (!activeContext.isActive) {
                            activeTempFilePaths.remove(targetTempFile.absolutePath)
                            deleteFilesBestEffort(targetTempFile)
                            throw CancellationException()
                        }
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            activeTempFilePaths.remove(targetTempFile.absolutePath)
                            deleteFilesBestEffort(targetTempFile)
                            throw VaultError.Locked
                        }
                    } catch (error: Throwable) {
                        activeTempFilePaths.remove(targetTempFile.absolutePath)
                        deleteFilesBestEffort(targetTempFile)
                        throw error
                    } finally {
                        Arrays.fill(keyCopy, 0.toByte())
                    }
                }
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    activeTempFilePaths.remove(targetTempFile.absolutePath)
                    withContext(NonCancellable + ioDispatcher) {
                        deleteFilesBestEffort(targetTempFile)
                    }
                    throw VaultError.Locked
                }
                targetTempFile
            } catch (cancellation: CancellationException) {
                activeTempFilePaths.remove(targetTempFile.absolutePath)
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(targetTempFile)
                }
                throw cancellation
            }
        }
    }

    suspend fun decryptedData(item: VaultItem): ByteArray {
        val epochAtStart = requireUnlockedEpoch()
        return withTrackedUnlockedJob(epochAtStart) {
            val plaintext = withContext(ioDispatcher) {
                val activeContext = currentCoroutineContext()
                val targetFile = resolvedFile(item.encryptedRelPath)
                val keyCopy = acquireMasterKeyCopy(
                    allowCreate = false,
                    expectedEpoch = epochAtStart,
                )
                try {
                    if (!targetFile.exists()) {
                        throw FileNotFoundException("Không tìm thấy tệp bằng chứng trên thiết bị.")
                    }
                    val expectedHash = item.sha256Hash.trim().lowercase(Locale.ROOT)
                    if (!isValidSha256Hex(expectedHash)) {
                        throw VaultError.CorruptedData
                    }
                    val decryptedBytes = try {
                        AesGcmCrypto.openFileToBytes(
                            source = targetFile,
                            key = keyCopy,
                            associatedData = itemPayloadAad(item.id),
                            allowLegacyUnboundAad = !enforceStrictV3Aad,
                            checkCancellation = { activeContext.ensureActive() },
                        )
                    } catch (_: KeystoreCorruptionException) {
                        throw VaultError.CorruptedData
                    } catch (cancellation: CancellationException) {
                        throw cancellation
                    } catch (_: Exception) {
                        throw VaultError.CorruptedData
                    }
                    val actualHash = AesGcmCrypto.sha256Hex(decryptedBytes)
                    val hashMatches = MessageDigest.isEqual(
                        actualHash.toByteArray(Charsets.US_ASCII),
                        expectedHash.toByteArray(Charsets.US_ASCII),
                    )
                    if (!hashMatches) {
                        Arrays.fill(decryptedBytes, 0.toByte())
                        throw VaultError.CorruptedData
                    }
                    decryptedBytes
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
            }
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                Arrays.fill(plaintext, 0.toByte())
                throw VaultError.Locked
            }
            plaintext
        }
    }

    suspend fun updateItemMetadata(
        id: String,
        who: String,
        platform: String,
        occurredNote: String,
    ): VaultItem {
        val epochAtStart = requireUnlockedEpoch()
        val cleanWho = sanitizeScalarField(who, MAX_WHO_SCALARS)
        val cleanPlatform = sanitizeScalarField(platform, MAX_PLATFORM_SCALARS)
        val cleanNote = sanitizeScalarField(occurredNote, MAX_OCCURRED_NOTE_SCALARS)

        return manifestMutationMutex.withLock {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            val currentItems = _items.value
            val index = currentItems.indexOfFirst { entry -> entry.id == id }
            if (index < 0) {
                throw NoSuchElementException("Không tìm thấy tệp bằng chứng trên thiết bị.")
            }
            val existing = currentItems[index]
            val updatedItem = existing.copy(
                who = cleanWho,
                platform = cleanPlatform,
                occurredNote = cleanNote,
            )
            val updatedItems = currentItems.toMutableList().apply {
                this[index] = updatedItem
            }
            withContext(ioDispatcher) {
                val keyCopy = acquireMasterKeyCopy(
                    allowCreate = false,
                    expectedEpoch = epochAtStart,
                )
                try {
                    saveManifest(updatedItems, vaultRootDir, keyCopy)
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
            }
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            _items.value = updatedItems
            updatedItem
        }
    }

    suspend fun deleteItem(item: VaultItem) {
        val epochAtStart = requireUnlockedEpoch()

        manifestMutationMutex.withLock {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            val remaining = _items.value.filterNot { entry -> entry.id == item.id }
            val hasDataAfterDelete = withContext(ioDispatcher) {
                val targetFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull()
                val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
                val blurFile = runCatching { resolvedFile(blurredThumbnailRelativePath(item.id)) }.getOrNull()
                val keyCopy = acquireMasterKeyCopy(
                    allowCreate = false,
                    expectedEpoch = epochAtStart,
                )
                try {
                    saveManifest(remaining, vaultRootDir, keyCopy)
                    deleteFilesBestEffort(targetFile, thumbFile, blurFile)
                    hasExistingProtectedVaultData(vaultRootDir)
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
            }
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            _items.value = remaining
            _hasExistingVaultData.value = hasDataAfterDelete
            evictCachedMedia(item.id)
        }
    }

    suspend fun temporaryVideoPlaybackFile(item: VaultItem): File {
        val epochAtStart = requireUnlockedEpoch()
        if (!item.isVideo) {
            throw VaultError.UnsupportedMedia
        }
        val rawExtension = item.filename.substringAfterLast('.', "")
        val safeExtension = sanitizedVideoExtension(rawExtension)
        val playbackFile = File(tempDir, "keben-vplay-${UUID.randomUUID()}.$safeExtension")
        return withTrackedUnlockedJob(epochAtStart) {
            try {
                withContext(ioDispatcher) {
                    val activeContext = currentCoroutineContext()
                    val sourceFile = resolvedFile(item.encryptedRelPath)
                    if (!sourceFile.exists()) {
                        throw FileNotFoundException("Không tìm thấy tệp bằng chứng trên thiết bị.")
                    }
                    val keyCopy = acquireMasterKeyCopy(
                        allowCreate = false,
                        expectedEpoch = epochAtStart,
                    )
                    try {
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            throw VaultError.Locked
                        }
                        if (!tempDir.exists()) {
                            tempDir.mkdirs()
                        }
                        val expectedHash = item.sha256Hash.trim().lowercase(Locale.ROOT)
                        if (!isValidSha256Hex(expectedHash)) {
                            throw VaultError.CorruptedData
                        }
                        activeTempFilePaths.add(playbackFile.absolutePath)
                        try {
                            AesGcmCrypto.openToFile(
                                source = sourceFile,
                                key = keyCopy,
                                destination = playbackFile,
                                syncToDisk = false,
                                associatedData = itemPayloadAad(item.id),
                                allowLegacyUnboundAad = !enforceStrictV3Aad,
                                expectedSha256Hex = expectedHash,
                                onStagingFileCreated = { staging ->
                                    activeTempFilePaths.add(staging.absolutePath)
                                },
                                onStagingFileFinished = { staging ->
                                    activeTempFilePaths.remove(staging.absolutePath)
                                },
                                checkCancellation = { activeContext.ensureActive() },
                            )
                        } catch (_: KeystoreCorruptionException) {
                            throw VaultError.CorruptedData
                        }
                        if (!activeContext.isActive) {
                            activeTempFilePaths.remove(playbackFile.absolutePath)
                            deleteFilesBestEffort(playbackFile)
                            throw CancellationException()
                        }
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            activeTempFilePaths.remove(playbackFile.absolutePath)
                            deleteFilesBestEffort(playbackFile)
                            throw VaultError.Locked
                        }
                    } catch (error: Throwable) {
                        activeTempFilePaths.remove(playbackFile.absolutePath)
                        deleteFilesBestEffort(playbackFile)
                        throw error
                    } finally {
                        Arrays.fill(keyCopy, 0.toByte())
                    }
                }
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    activeTempFilePaths.remove(playbackFile.absolutePath)
                    withContext(NonCancellable + ioDispatcher) {
                        deleteFilesBestEffort(playbackFile)
                    }
                    throw VaultError.Locked
                }
                playbackFile
            } catch (cancellation: CancellationException) {
                activeTempFilePaths.remove(playbackFile.absolutePath)
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(playbackFile)
                }
                throw cancellation
            }
        }
    }

    fun cachedThumbnailBytes(itemId: String, maxDimension: Int): ByteArray? {
        if (!_isUnlocked.value) {
            return null
        }
        mediaCache.getBytes(thumbnailCacheKey(itemId, maxDimension))?.let { return it }
        if (maxDimension < PERSISTED_THUMBNAIL_DIMENSION) {
            mediaCache.getBytes(thumbnailCacheKey(itemId, PERSISTED_THUMBNAIL_DIMENSION))?.let {
                return it
            }
        }
        if (maxDimension < PERSISTED_VIDEO_POSTER_DIMENSION) {
            mediaCache.getBytes(thumbnailCacheKey(itemId, PERSISTED_VIDEO_POSTER_DIMENSION))?.let {
                return it
            }
        }
        return null
    }

    fun cachedBlurredThumbnailBytes(itemId: String, maxDimension: Int): ByteArray? {
        if (!_isUnlocked.value) {
            return null
        }
        mediaCache.getBytes(blurredThumbnailCacheKey(itemId, maxDimension))?.let { return it }
        if (maxDimension < PERSISTED_THUMBNAIL_DIMENSION) {
            mediaCache.getBytes(blurredThumbnailCacheKey(itemId, PERSISTED_THUMBNAIL_DIMENSION))?.let {
                return it
            }
        }
        return null
    }

    fun cachedThumbnailBitmap(itemId: String, maxDimension: Int): Bitmap? {
        if (!_isUnlocked.value) {
            return null
        }
        mediaCache.getBitmap(thumbnailCacheKey(itemId, maxDimension))?.let { return it }
        if (maxDimension < PERSISTED_THUMBNAIL_DIMENSION) {
            mediaCache.getBitmap(thumbnailCacheKey(itemId, PERSISTED_THUMBNAIL_DIMENSION))?.let {
                return it
            }
        }
        if (maxDimension < PERSISTED_VIDEO_POSTER_DIMENSION) {
            mediaCache.getBitmap(thumbnailCacheKey(itemId, PERSISTED_VIDEO_POSTER_DIMENSION))?.let {
                return it
            }
        }
        return null
    }

    fun cachedBlurredThumbnailBitmap(itemId: String, maxDimension: Int): Bitmap? {
        if (!_isUnlocked.value) {
            return null
        }
        mediaCache.getBitmap(blurredThumbnailCacheKey(itemId, maxDimension))?.let { return it }
        if (maxDimension < PERSISTED_THUMBNAIL_DIMENSION) {
            mediaCache.getBitmap(blurredThumbnailCacheKey(itemId, PERSISTED_THUMBNAIL_DIMENSION))?.let {
                return it
            }
        }
        return null
    }

    suspend fun loadThumbnailBytes(
        item: VaultItem,
        maxDimension: Int,
        cacheClearImage: Boolean = true,
    ): ByteArray? {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        cachedThumbnailBytes(item.id, maxDimension)?.let { return it }

        val epochAtStart = unlockEpoch.get()
        val cacheKey = thumbnailCacheKey(item.id, maxDimension)
        val persistedKey = thumbnailCacheKey(item.id, PERSISTED_THUMBNAIL_DIMENSION)
        val maxPersistedDimension = if (item.isVideo) {
            PERSISTED_VIDEO_POSTER_DIMENSION
        } else {
            PERSISTED_THUMBNAIL_DIMENSION
        }
        val usePersistedThumb = maxDimension <= maxPersistedDimension
        val videoExt = item.filename.substringAfterLast('.', "")

        var createdNewLoad = false
        val sharedEntry = synchronized(inFlightLock) {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart || _items.value.none { entry -> entry.id == item.id }) {
                null
            } else {
                val direct = inFlightThumbnails[cacheKey]
                if (direct != null) {
                    direct.waiters += 1
                    if (cacheClearImage) {
                        direct.shouldCacheClear = true
                    }
                    cacheKey to direct
                } else {
                    val persisted = if (maxDimension < PERSISTED_THUMBNAIL_DIMENSION) {
                        inFlightThumbnails[persistedKey]
                    } else {
                        null
                    }
                    if (persisted != null) {
                        persisted.waiters += 1
                        if (cacheClearImage) {
                            persisted.shouldCacheClear = true
                        }
                        persistedKey to persisted
                    } else {
                        val deferred = backgroundScope.async(ioDispatcher, start = CoroutineStart.LAZY) {
                            val mediaFile = resolvedFile(item.encryptedRelPath)
                            val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
                            val keyCopy = acquireMasterKeyCopy(
                                allowCreate = false,
                                expectedEpoch = epochAtStart,
                            )
                            try {
                                decodeSemaphore.withPermit {
                                    if (usePersistedThumb && thumbFile != null && thumbFile.exists()) {
                                        val decryptedThumb = runCatching {
                                            decryptPayload(
                                                encrypted = thumbFile.readBytes(),
                                                masterKey = keyCopy,
                                                associatedData = itemThumbnailAad(item.id),
                                            )
                                        }.getOrNull()
                                        if (decryptedThumb != null && decryptedThumb.isNotEmpty()) {
                                            if (maxDimension == maxPersistedDimension) {
                                                return@withPermit decryptedThumb
                                            }
                                            val downscaled = imageProcessor.downscaleToJpeg(decryptedThumb, maxDimension)
                                            if (downscaled != null) {
                                                return@withPermit downscaled
                                            }
                                        }
                                    }

                                    if (!mediaFile.exists()) {
                                        throw FileNotFoundException("Không tìm thấy tệp bằng chứng trên thiết bị.")
                                    }
                                    val activeContext = currentCoroutineContext()
                                    if (item.isVideo) {
                                        extractVideoPosterFromEncryptedFile(
                                            encryptedVideoFile = mediaFile,
                                            itemId = item.id,
                                            masterKey = keyCopy,
                                            fileExtension = videoExt,
                                            maxDimension = maxDimension,
                                            checkCancellation = { activeContext.ensureActive() },
                                        )
                                    } else {
                                        downscaleImageFromEncryptedFile(
                                            encryptedImageFile = mediaFile,
                                            itemId = item.id,
                                            masterKey = keyCopy,
                                            maxDimension = maxDimension,
                                            checkCancellation = { activeContext.ensureActive() },
                                        )
                                    }
                                }
                            } finally {
                                Arrays.fill(keyCopy, 0.toByte())
                            }
                        }
                        val created = SharedMediaLoad(
                            deferred = deferred,
                            waiters = 1,
                            shouldCacheClear = cacheClearImage,
                        )
                        inFlightThumbnails[cacheKey] = created
                        createdNewLoad = true
                        cacheKey to created
                    }
                }
            }
        } ?: return null

        val (sharedKey, sharedLoad) = sharedEntry
        if (createdNewLoad) {
            sharedLoad.deferred.start()
        }

        val decoded = awaitSharedLoad(sharedLoad, sharedKey, isBlurred = false)
        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart || _items.value.none { entry -> entry.id == item.id }) {
            return null
        }
        if (decoded != null && (cacheClearImage || sharedLoad.shouldCacheClear)) {
            cacheDecodedMediaOffMain(
                cacheKey = sharedKey,
                itemId = item.id,
                bytes = decoded,
                epochAtStart = epochAtStart,
            )
        }
        return decoded
    }

    suspend fun loadBlurredThumbnailBytes(
        item: VaultItem,
        maxDimension: Int,
    ): ByteArray? {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        cachedBlurredThumbnailBytes(item.id, maxDimension)?.let { return it }

        val epochAtStart = unlockEpoch.get()
        val blurCacheKey = blurredThumbnailCacheKey(item.id, maxDimension)
        val persistedBlurKey = blurredThumbnailCacheKey(item.id, PERSISTED_THUMBNAIL_DIMENSION)

        var createdNewBlur = false
        val sharedEntry = synchronized(inFlightLock) {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart || _items.value.none { entry -> entry.id == item.id }) {
                null
            } else {
                val direct = inFlightBlurred[blurCacheKey]
                if (direct != null) {
                    direct.waiters += 1
                    blurCacheKey to direct
                } else {
                    val persisted = if (maxDimension < PERSISTED_THUMBNAIL_DIMENSION) {
                        inFlightBlurred[persistedBlurKey]
                    } else {
                        null
                    }
                    if (persisted != null) {
                        persisted.waiters += 1
                        persistedBlurKey to persisted
                    } else {
                        val blurDeferred = backgroundScope.async(ioDispatcher, start = CoroutineStart.LAZY) {
                            val blurFile = runCatching { resolvedFile(blurredThumbnailRelativePath(item.id)) }.getOrNull()
                            if (blurFile != null && blurFile.exists()) {
                                val keyCopy = acquireMasterKeyCopy(
                                    allowCreate = false,
                                    expectedEpoch = epochAtStart,
                                )
                                val persistedBytes = try {
                                    runCatching {
                                        decryptPayload(
                                            encrypted = blurFile.readBytes(),
                                            masterKey = keyCopy,
                                            associatedData = itemBlurredAad(item.id),
                                        )
                                    }.getOrNull()?.takeIf { bytes -> bytes.isNotEmpty() }
                                } finally {
                                    Arrays.fill(keyCopy, 0.toByte())
                                }
                                if (persistedBytes != null) {
                                    return@async persistedBytes
                                }
                            }

                            val baseThumbnailBytes = loadThumbnailBytes(
                                item = item,
                                maxDimension = maxDimension,
                                cacheClearImage = false,
                            ) ?: return@async null
                            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                return@async null
                            }

                            val blurred = withContext(defaultDispatcher) {
                                imageProcessor.blurToJpeg(
                                    imageData = baseThumbnailBytes,
                                    maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                                    blurRadius = BLURRED_THUMBNAIL_RADIUS,
                                )
                            } ?: return@async null

                            if (blurFile != null && blurred.isNotEmpty() && _isUnlocked.value && unlockEpoch.get() == epochAtStart) {
                                val keyCopy = runCatching {
                                    acquireMasterKeyCopy(
                                        allowCreate = false,
                                        expectedEpoch = epochAtStart,
                                    )
                                }.getOrNull()
                                if (keyCopy != null) {
                                    try {
                                        writeFileAtomically(
                                            targetFile = blurFile,
                                            bytes = AesGcmCrypto.seal(
                                                plaintext = blurred,
                                                key = keyCopy,
                                                associatedData = itemBlurredAad(item.id),
                                            ),
                                            syncToDisk = false,
                                        )
                                    } catch (_: Exception) {
                                    } finally {
                                        Arrays.fill(keyCopy, 0.toByte())
                                    }
                                }
                            }
                            blurred
                        }
                        val created = SharedMediaLoad(
                            deferred = blurDeferred,
                            waiters = 1,
                            shouldCacheClear = false,
                        )
                        inFlightBlurred[blurCacheKey] = created
                        createdNewBlur = true
                        blurCacheKey to created
                    }
                }
            }
        } ?: return null

        val (sharedKey, sharedLoad) = sharedEntry
        if (createdNewBlur) {
            sharedLoad.deferred.start()
        }

        val blurredBytes = awaitSharedLoad(sharedLoad, sharedKey, isBlurred = true)
        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart || _items.value.none { entry -> entry.id == item.id }) {
            return null
        }
        if (blurredBytes != null) {
            cacheDecodedMediaOffMain(
                cacheKey = sharedKey,
                itemId = item.id,
                bytes = blurredBytes,
                epochAtStart = epochAtStart,
            )
        }
        return blurredBytes
    }

    private suspend fun cacheDecodedMediaOffMain(
        cacheKey: String,
        itemId: String,
        bytes: ByteArray,
        epochAtStart: Long,
    ) {
        val existingBitmap = mediaCache.getBitmap(cacheKey)
        if (existingBitmap != null) {
            mediaCache.put(cacheKey, itemId, bytes, existingBitmap)
            return
        }
        val decodedBitmap = withContext(defaultDispatcher) {
            decodeBitmapOnAndroid(bytes)
        }
        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart || _items.value.none { entry -> entry.id == itemId }) {
            decodedBitmap?.recycle()
            return
        }
        if (!mediaCache.put(cacheKey, itemId, bytes, decodedBitmap)) {
            decodedBitmap?.recycle()
        }
    }

    suspend fun loadThumbnailBitmap(
        item: VaultItem,
        maxDimension: Int,
        cacheClearImage: Boolean = true,
    ): Bitmap? {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        cachedThumbnailBitmap(item.id, maxDimension)?.let { return it }
        val bytes = loadThumbnailBytes(item, maxDimension, cacheClearImage) ?: return null
        cachedThumbnailBitmap(item.id, maxDimension)?.let { return it }
        return withContext(defaultDispatcher) {
            decodeBitmapOnAndroid(bytes)
        }
    }

    suspend fun loadBlurredThumbnailBitmap(
        item: VaultItem,
        maxDimension: Int,
    ): Bitmap? {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        cachedBlurredThumbnailBitmap(item.id, maxDimension)?.let { return it }
        val bytes = loadBlurredThumbnailBytes(item, maxDimension) ?: return null
        cachedBlurredThumbnailBitmap(item.id, maxDimension)?.let { return it }
        return withContext(defaultDispatcher) {
            decodeBitmapOnAndroid(bytes)
        }
    }

    suspend fun exportPackagePdfFile(
        items: List<VaultItem>,
        maxBytes: Long? = null,
        exportInstant: Instant = Instant.ofEpochMilli(wallClockMillis()),
    ): ExportedPdfFile {
        val epochAtStart = requireUnlockedEpoch()
        require(items.isNotEmpty()) { "Chưa có bằng chứng nào để xuất PDF." }

        val uniqueSuffix = UUID.randomUUID().toString().take(8).lowercase(Locale.ROOT)
        val filename = "KeBen-BangChung-${VaultPdfExporter.formatFilenameSlug(exportInstant)}-$uniqueSuffix.pdf"
        val outputFile = File(tempDir, filename)

        return withTrackedUnlockedJob(epochAtStart) {
            try {
                val exported = pdfExportSemaphore.withPermit {
                    withContext(ioDispatcher) {
                        val activeContext = currentCoroutineContext()
                        val keyCopy = acquireMasterKeyCopy(
                            allowCreate = false,
                            expectedEpoch = epochAtStart,
                        )
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            Arrays.fill(keyCopy, 0.toByte())
                            throw VaultError.Locked
                        }
                        if (!tempDir.exists() && !tempDir.mkdirs() && !tempDir.isDirectory) {
                            Arrays.fill(keyCopy, 0.toByte())
                            throw IOException("Failed to create temp directory for exported PDF")
                        }
                        val stagingFile = File(tempDir, "$filename.${UUID.randomUUID()}.tmp")
                        var moved = false
                        try {
                            val digest = MessageDigest.getInstance("SHA-256")
                            val boundedSink = SizeCappedFileOutputStream(
                                targetFile = stagingFile,
                                maxBytes = maxBytes,
                                bufferBytes = PDF_STREAM_BUFFER_BYTES,
                            )
                            DigestOutputStream(boundedSink, digest).use { digestStream ->
                                try {
                                    pdfExporter.exportPdfToStream(
                                        items = items,
                                        exportInstant = exportInstant,
                                        imageProvider = { item ->
                                            if (!activeContext.isActive) {
                                                throw CancellationException()
                                            }
                                            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                                throw VaultError.Locked
                                            }
                                            if (boundedSink.exceededLimit) {
                                                throw PdfExportSizeLimitExceededException()
                                            }
                                            prepareSinglePdfImage(
                                                item = item,
                                                masterKey = keyCopy,
                                                checkCancellation = { activeContext.ensureActive() },
                                            )
                                        },
                                        outputStream = digestStream,
                                        bitmapProvider = if (imageProcessor is DefaultVaultImageProcessor) {
                                            { item, targetWidthPx, targetHeightPx ->
                                                if (!activeContext.isActive) {
                                                    throw CancellationException()
                                                }
                                                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                                    throw VaultError.Locked
                                                }
                                                if (boundedSink.exceededLimit) {
                                                    throw PdfExportSizeLimitExceededException()
                                                }
                                                prepareSinglePdfBitmap(
                                                    item = item,
                                                    masterKey = keyCopy,
                                                    targetWidthPx = targetWidthPx,
                                                    targetHeightPx = targetHeightPx,
                                                    checkCancellation = { activeContext.ensureActive() },
                                                )
                                            }
                                        } else {
                                            null
                                        },
                                    )
                                } catch (_: PdfExportSizeLimitExceededException) {
                                }
                                digestStream.flush()
                            }
                            if (!activeContext.isActive) {
                                throw CancellationException()
                            }
                            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                throw VaultError.Locked
                            }
                            val sha256Hex = toHexString(digest.digest())
                            if (boundedSink.exceededLimit) {
                                deleteFilesBestEffort(stagingFile)
                                ExportedPdfFile(
                                    file = null,
                                    byteCount = boundedSink.totalBytesWritten,
                                    sha256 = sha256Hex,
                                    filename = filename,
                                    exceedsMaxBytes = true,
                                )
                            } else {
                                activeTempFilePaths.add(outputFile.absolutePath)
                                moveAtomically(stagingFile, outputFile)
                                moved = true
                                if (!activeContext.isActive) {
                                    activeTempFilePaths.remove(outputFile.absolutePath)
                                    deleteFilesBestEffort(outputFile)
                                    throw CancellationException()
                                }
                                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                    activeTempFilePaths.remove(outputFile.absolutePath)
                                    deleteFilesBestEffort(outputFile)
                                    throw VaultError.Locked
                                }
                                ExportedPdfFile(
                                    file = outputFile,
                                    byteCount = boundedSink.totalBytesWritten,
                                    sha256 = sha256Hex,
                                    filename = filename,
                                    exceedsMaxBytes = false,
                                )
                            }
                        } catch (error: Throwable) {
                            if (moved) {
                                activeTempFilePaths.remove(outputFile.absolutePath)
                                deleteFilesBestEffort(outputFile)
                            }
                            throw error
                        } finally {
                            Arrays.fill(keyCopy, 0.toByte())
                            if (!moved && stagingFile.exists()) {
                                stagingFile.delete()
                            }
                        }
                    }
                }
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    exported.file?.let { file ->
                        activeTempFilePaths.remove(file.absolutePath)
                        withContext(NonCancellable + ioDispatcher) {
                            deleteFilesBestEffort(file)
                        }
                    }
                    throw VaultError.Locked
                }
                exported
            } catch (cancellation: CancellationException) {
                activeTempFilePaths.remove(outputFile.absolutePath)
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(outputFile)
                }
                throw cancellation
            }
        }
    }

    suspend fun exportPackagePdfData(items: List<VaultItem>): ExportedPdfData {
        val exportedFile = exportPackagePdfFile(items = items, maxBytes = null)
        val file = exportedFile.file ?: throw IOException("Missing exported PDF file")
        return try {
            val bytes = withContext(ioDispatcher) {
                file.readBytes()
            }
            if (!_isUnlocked.value) {
                Arrays.fill(bytes, 0.toByte())
                throw VaultError.Locked
            }
            ExportedPdfData(
                data = bytes,
                sha256 = exportedFile.sha256,
                filename = exportedFile.filename,
            )
        } finally {
            activeTempFilePaths.remove(file.absolutePath)
            withContext(NonCancellable + ioDispatcher) {
                deleteFilesBestEffort(file)
            }
        }
    }

    suspend fun writeShareablePdfFile(items: List<VaultItem>): File {
        val epochAtStart = requireUnlockedEpoch()
        require(items.isNotEmpty()) { "Chưa có bằng chứng nào để xuất PDF." }

        val exportInstant = Instant.ofEpochMilli(wallClockMillis())
        val uniqueSuffix = UUID.randomUUID().toString().take(8).lowercase(Locale.ROOT)
        val filename = "KeBen-BangChung-${VaultPdfExporter.formatFilenameSlug(exportInstant)}-$uniqueSuffix.pdf"
        val outputFile = File(tempDir, filename)

        return withTrackedUnlockedJob(epochAtStart) {
            try {
                pdfExportSemaphore.withPermit {
                    withContext(ioDispatcher) {
                        val activeContext = currentCoroutineContext()
                        performTemporaryCleanup(
                            directory = tempDir,
                            olderThanMillis = STALE_PDF_CLEANUP_AGE_MS,
                            includeMediaTemps = false,
                            nowMillis = wallClockMillis(),
                            protectedPaths = activeTempFilePaths.toSet(),
                        )
                        if (!activeContext.isActive) {
                            throw CancellationException()
                        }
                        val keyCopy = acquireMasterKeyCopy(
                            allowCreate = false,
                            expectedEpoch = epochAtStart,
                        )
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            Arrays.fill(keyCopy, 0.toByte())
                            throw VaultError.Locked
                        }
                        if (!tempDir.exists() && !tempDir.mkdirs() && !tempDir.isDirectory) {
                            Arrays.fill(keyCopy, 0.toByte())
                            throw IOException("Failed to create temp directory for shareable PDF")
                        }
                        val stagingFile = File(tempDir, "$filename.${UUID.randomUUID()}.tmp")
                        var moved = false
                        try {
                            BufferedOutputStream(FileOutputStream(stagingFile), PDF_STREAM_BUFFER_BYTES).use { bufferedOutput ->
                                pdfExporter.exportPdfToStream(
                                    items = items,
                                    exportInstant = exportInstant,
                                    imageProvider = { item ->
                                        if (!activeContext.isActive) {
                                            throw CancellationException()
                                        }
                                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                            throw VaultError.Locked
                                        }
                                        prepareSinglePdfImage(
                                            item = item,
                                            masterKey = keyCopy,
                                            checkCancellation = { activeContext.ensureActive() },
                                        )
                                    },
                                    outputStream = bufferedOutput,
                                    bitmapProvider = if (imageProcessor is DefaultVaultImageProcessor) {
                                        { item, targetWidthPx, targetHeightPx ->
                                            if (!activeContext.isActive) {
                                                throw CancellationException()
                                            }
                                            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                                throw VaultError.Locked
                                            }
                                            prepareSinglePdfBitmap(
                                                item = item,
                                                masterKey = keyCopy,
                                                targetWidthPx = targetWidthPx,
                                                targetHeightPx = targetHeightPx,
                                                checkCancellation = { activeContext.ensureActive() },
                                            )
                                        }
                                    } else {
                                        null
                                    },
                                )
                                bufferedOutput.flush()
                            }
                            if (!activeContext.isActive) {
                                throw CancellationException()
                            }
                            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                throw VaultError.Locked
                            }
                            activeTempFilePaths.add(outputFile.absolutePath)
                            moveAtomically(stagingFile, outputFile)
                            moved = true
                            if (!activeContext.isActive) {
                                activeTempFilePaths.remove(outputFile.absolutePath)
                                deleteFilesBestEffort(outputFile)
                                throw CancellationException()
                            }
                            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                activeTempFilePaths.remove(outputFile.absolutePath)
                                deleteFilesBestEffort(outputFile)
                                throw VaultError.Locked
                            }
                        } catch (error: Throwable) {
                            if (moved) {
                                activeTempFilePaths.remove(outputFile.absolutePath)
                                deleteFilesBestEffort(outputFile)
                            }
                            throw error
                        } finally {
                            Arrays.fill(keyCopy, 0.toByte())
                            if (!moved && stagingFile.exists()) {
                                stagingFile.delete()
                            }
                        }
                    }
                }
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    activeTempFilePaths.remove(outputFile.absolutePath)
                    withContext(NonCancellable + ioDispatcher) {
                        deleteFilesBestEffort(outputFile)
                    }
                    throw VaultError.Locked
                }
                outputFile
            } catch (cancellation: CancellationException) {
                activeTempFilePaths.remove(outputFile.absolutePath)
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(outputFile)
                }
                throw cancellation
            }
        }
    }

    internal fun prepareSinglePdfImage(
        item: VaultItem,
        masterKey: ByteArray,
        checkCancellation: () -> Unit = {},
    ): ByteArray? {
        if (item.isVideo) {
            val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
            if (thumbFile != null && thumbFile.exists()) {
                val decryptedThumb = runCatching {
                    decryptPayload(
                        encrypted = thumbFile.readBytes(),
                        masterKey = masterKey,
                        associatedData = itemThumbnailAad(item.id),
                    )
                }.getOrNull()
                if (decryptedThumb != null) {
                    var preparedFromThumb: ByteArray? = null
                    try {
                        preparedFromThumb = runCatching {
                            imageProcessor.preparePdfJpeg(
                                imageData = decryptedThumb,
                                mimeType = "image/jpeg",
                                maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
                            )
                        }.getOrNull()
                    } finally {
                        if (preparedFromThumb !== decryptedThumb) {
                            Arrays.fill(decryptedThumb, 0.toByte())
                        }
                    }
                    if (preparedFromThumb != null) {
                        return preparedFromThumb
                    }
                }
            }
            val videoFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull() ?: return null
            if (!videoFile.exists()) {
                return null
            }
            return extractVideoPosterFromEncryptedFile(
                encryptedVideoFile = videoFile,
                itemId = item.id,
                masterKey = masterKey,
                fileExtension = item.filename.substringAfterLast('.', ""),
                maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
                checkCancellation = checkCancellation,
            )
        }

        val imageFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull() ?: return null
        if (!imageFile.exists()) {
            return null
        }
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempImageFile = File(tempDir, "keben-pdfimg-${UUID.randomUUID()}.tmp")
        activeTempFilePaths.add(tempImageFile.absolutePath)
        return try {
            val expectedHash = item.sha256Hash.trim().lowercase(Locale.ROOT)
                .takeIf { hash -> isValidSha256Hex(hash) }
            AesGcmCrypto.openToFile(
                source = imageFile,
                key = masterKey,
                destination = tempImageFile,
                syncToDisk = false,
                associatedData = itemPayloadAad(item.id),
                allowLegacyUnboundAad = !enforceStrictV3Aad,
                expectedSha256Hex = expectedHash,
                onStagingFileCreated = { staging ->
                    activeTempFilePaths.add(staging.absolutePath)
                },
                onStagingFileFinished = { staging ->
                    activeTempFilePaths.remove(staging.absolutePath)
                },
                checkCancellation = checkCancellation,
            )
            imageProcessor.preparePdfJpegFromFile(
                imageFile = tempImageFile,
                mimeType = item.mimeType,
                maxDimension = PDF_IMAGE_MAX_DIMENSION,
            )
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            null
        } finally {
            activeTempFilePaths.remove(tempImageFile.absolutePath)
            deleteFilesBestEffort(tempImageFile)
        }
    }

    internal fun prepareSinglePdfBitmap(
        item: VaultItem,
        masterKey: ByteArray,
        targetWidthPx: Int,
        targetHeightPx: Int,
        checkCancellation: () -> Unit = {},
    ): Bitmap? {
        if (item.isVideo) {
            val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
            if (thumbFile != null && thumbFile.exists()) {
                val decryptedThumb = runCatching {
                    decryptPayload(
                        encrypted = thumbFile.readBytes(),
                        masterKey = masterKey,
                        associatedData = itemThumbnailAad(item.id),
                    )
                }.getOrNull()
                if (decryptedThumb != null) {
                    val decodedThumb = try {
                        MediaBitmapSupport.decodeBitmapForPdf(
                            imageBytes = decryptedThumb,
                            targetWidthPx = targetWidthPx,
                            targetHeightPx = targetHeightPx,
                            preferRgb565ForJpeg = true,
                        )
                    } finally {
                        Arrays.fill(decryptedThumb, 0.toByte())
                    }
                    if (decodedThumb != null) {
                        return decodedThumb
                    }
                }
            }
            val videoFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull() ?: return null
            if (!videoFile.exists()) {
                return null
            }
            return extractVideoPosterBitmapFromEncryptedFile(
                encryptedVideoFile = videoFile,
                itemId = item.id,
                masterKey = masterKey,
                fileExtension = item.filename.substringAfterLast('.', ""),
                maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
                checkCancellation = checkCancellation,
            )
        }

        val imageFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull() ?: return null
        if (!imageFile.exists()) {
            return null
        }
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempImageFile = File(tempDir, "keben-pdfimg-${UUID.randomUUID()}.tmp")
        activeTempFilePaths.add(tempImageFile.absolutePath)
        return try {
            val expectedHash = item.sha256Hash.trim().lowercase(Locale.ROOT)
                .takeIf { hash -> isValidSha256Hex(hash) }
            AesGcmCrypto.openToFile(
                source = imageFile,
                key = masterKey,
                destination = tempImageFile,
                syncToDisk = false,
                associatedData = itemPayloadAad(item.id),
                allowLegacyUnboundAad = !enforceStrictV3Aad,
                expectedSha256Hex = expectedHash,
                onStagingFileCreated = { staging ->
                    activeTempFilePaths.add(staging.absolutePath)
                },
                onStagingFileFinished = { staging ->
                    activeTempFilePaths.remove(staging.absolutePath)
                },
                checkCancellation = checkCancellation,
            )
            MediaBitmapSupport.decodeBitmapForPdf(
                file = tempImageFile,
                targetWidthPx = targetWidthPx,
                targetHeightPx = targetHeightPx,
                preferRgb565ForJpeg = true,
            )
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            null
        } finally {
            activeTempFilePaths.remove(tempImageFile.absolutePath)
            deleteFilesBestEffort(tempImageFile)
        }
    }

    private fun extractVideoPosterBitmapFromEncryptedFile(
        encryptedVideoFile: File,
        itemId: String,
        masterKey: ByteArray,
        fileExtension: String,
        maxDimension: Int,
        checkCancellation: () -> Unit = {},
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0) {
            return null
        }
        val safeExtension = sanitizedVideoExtension(fileExtension)
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempVideoFile = File(tempDir, "keben-vthumb-${UUID.randomUUID()}.$safeExtension")
        activeTempFilePaths.add(tempVideoFile.absolutePath)
        return try {
            AesGcmCrypto.openToFile(
                source = encryptedVideoFile,
                key = masterKey,
                destination = tempVideoFile,
                syncToDisk = false,
                associatedData = itemPayloadAad(itemId),
                allowLegacyUnboundAad = !enforceStrictV3Aad,
                onStagingFileCreated = { staging ->
                    activeTempFilePaths.add(staging.absolutePath)
                },
                onStagingFileFinished = { staging ->
                    activeTempFilePaths.remove(staging.absolutePath)
                },
                checkCancellation = checkCancellation,
            )
            MediaBitmapSupport.extractVideoPosterBitmap(tempVideoFile, maxDimension)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            null
        } finally {
            activeTempFilePaths.remove(tempVideoFile.absolutePath)
            deleteFilesBestEffort(tempVideoFile)
        }
    }

    private fun downscaleImageFromEncryptedFile(
        encryptedImageFile: File,
        itemId: String,
        masterKey: ByteArray,
        maxDimension: Int,
        checkCancellation: () -> Unit = {},
    ): ByteArray? {
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempImageFile = File(tempDir, "keben-ithumb-${UUID.randomUUID()}.tmp")
        activeTempFilePaths.add(tempImageFile.absolutePath)
        return try {
            try {
                AesGcmCrypto.openToFile(
                    source = encryptedImageFile,
                    key = masterKey,
                    destination = tempImageFile,
                    syncToDisk = false,
                    associatedData = itemPayloadAad(itemId),
                    allowLegacyUnboundAad = !enforceStrictV3Aad,
                    onStagingFileCreated = { staging ->
                        activeTempFilePaths.add(staging.absolutePath)
                    },
                    onStagingFileFinished = { staging ->
                        activeTempFilePaths.remove(staging.absolutePath)
                    },
                    checkCancellation = checkCancellation,
                )
            } catch (_: KeystoreCorruptionException) {
                throw VaultError.CorruptedData
            }
            imageProcessor.downscaleFileToJpeg(tempImageFile, maxDimension)
        } finally {
            activeTempFilePaths.remove(tempImageFile.absolutePath)
            deleteFilesBestEffort(tempImageFile)
        }
    }

    private fun deriveImageThumbnailAndBlurFromEncryptedFile(
        encryptedImageFile: File,
        itemId: String,
        masterKey: ByteArray,
        checkCancellation: () -> Unit = {},
    ): DefaultVaultImageProcessor.ThumbnailAndBlurResult {
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempImageFile = File(tempDir, "keben-ithumb-${UUID.randomUUID()}.tmp")
        activeTempFilePaths.add(tempImageFile.absolutePath)
        return try {
            AesGcmCrypto.openToFile(
                source = encryptedImageFile,
                key = masterKey,
                destination = tempImageFile,
                syncToDisk = false,
                associatedData = itemPayloadAad(itemId),
                allowLegacyUnboundAad = !enforceStrictV3Aad,
                onStagingFileCreated = { staging ->
                    activeTempFilePaths.add(staging.absolutePath)
                },
                onStagingFileFinished = { staging ->
                    activeTempFilePaths.remove(staging.absolutePath)
                },
                checkCancellation = checkCancellation,
            )
            if (imageProcessor is DefaultVaultImageProcessor) {
                imageProcessor.createThumbnailAndBlurFromFile(
                    imageFile = tempImageFile,
                    thumbnailMaxDimension = PERSISTED_THUMBNAIL_DIMENSION,
                    blurMaxDimension = BLURRED_THUMBNAIL_DIMENSION,
                    blurRadius = BLURRED_THUMBNAIL_RADIUS,
                )
            } else {
                val thumbnailBytes = imageProcessor.downscaleFileToJpeg(
                    imageFile = tempImageFile,
                    maxDimension = PERSISTED_THUMBNAIL_DIMENSION,
                )
                val blurredBytes = thumbnailBytes?.let { thumb ->
                    imageProcessor.blurToJpeg(
                        imageData = thumb,
                        maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                        blurRadius = BLURRED_THUMBNAIL_RADIUS,
                    )
                }
                val blurredBitmap = blurredBytes?.let { bytes -> decodeBitmapOnAndroid(bytes) }
                DefaultVaultImageProcessor.ThumbnailAndBlurResult(
                    thumbnailBytes = thumbnailBytes,
                    blurredBytes = blurredBytes,
                    blurredBitmap = blurredBitmap,
                )
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            DefaultVaultImageProcessor.ThumbnailAndBlurResult(null, null, null)
        } finally {
            activeTempFilePaths.remove(tempImageFile.absolutePath)
            deleteFilesBestEffort(tempImageFile)
        }
    }

    private fun extractVideoPosterFromEncryptedFile(
        encryptedVideoFile: File,
        itemId: String,
        masterKey: ByteArray,
        fileExtension: String,
        maxDimension: Int,
        checkCancellation: () -> Unit = {},
    ): ByteArray? {
        if (Build.VERSION.SDK_INT == 0) {
            return imageProcessor.extractVideoPosterJpeg(
                videoFile = File(tempDir, "keben-vthumb-noop.${sanitizedVideoExtension(fileExtension)}"),
                maxDimension = maxDimension,
            )
        }
        val safeExtension = sanitizedVideoExtension(fileExtension)
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempVideoFile = File(tempDir, "keben-vthumb-${UUID.randomUUID()}.$safeExtension")
        activeTempFilePaths.add(tempVideoFile.absolutePath)
        return try {
            AesGcmCrypto.openToFile(
                source = encryptedVideoFile,
                key = masterKey,
                destination = tempVideoFile,
                syncToDisk = false,
                associatedData = itemPayloadAad(itemId),
                allowLegacyUnboundAad = !enforceStrictV3Aad,
                onStagingFileCreated = { staging ->
                    activeTempFilePaths.add(staging.absolutePath)
                },
                onStagingFileFinished = { staging ->
                    activeTempFilePaths.remove(staging.absolutePath)
                },
                checkCancellation = checkCancellation,
            )
            imageProcessor.extractVideoPosterJpeg(tempVideoFile, maxDimension)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            null
        } finally {
            activeTempFilePaths.remove(tempVideoFile.absolutePath)
            deleteFilesBestEffort(tempVideoFile)
        }
    }

    private fun extractVideoPosterFromBytes(
        videoData: ByteArray,
        fileExtension: String,
        maxDimension: Int,
    ): ByteArray? {
        if (Build.VERSION.SDK_INT == 0) {
            return imageProcessor.extractVideoPosterJpeg(
                videoFile = File(tempDir, "keben-vthumb-noop.${sanitizedVideoExtension(fileExtension)}"),
                maxDimension = maxDimension,
            )
        }
        val safeExtension = sanitizedVideoExtension(fileExtension)
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val tempVideoFile = File(tempDir, "keben-vthumb-${UUID.randomUUID()}.$safeExtension")
        activeTempFilePaths.add(tempVideoFile.absolutePath)
        return try {
            writeFileAtomically(tempVideoFile, videoData, syncToDisk = false)
            imageProcessor.extractVideoPosterJpeg(tempVideoFile, maxDimension)
        } catch (_: Throwable) {
            null
        } finally {
            activeTempFilePaths.remove(tempVideoFile.absolutePath)
            deleteFilesBestEffort(tempVideoFile)
        }
    }

    private suspend fun awaitSharedLoad(
        shared: SharedMediaLoad,
        cacheKey: String,
        isBlurred: Boolean,
    ): ByteArray? {
        try {
            return shared.deferred.await()
        } finally {
            var shouldCancel = false
            synchronized(inFlightLock) {
                shared.waiters = max(0, shared.waiters - 1)
                if (shared.waiters == 0) {
                    shouldCancel = true
                    val activeMap = if (isBlurred) inFlightBlurred else inFlightThumbnails
                    if (activeMap[cacheKey] === shared) {
                        activeMap.remove(cacheKey)
                    }
                }
            }
            if (shouldCancel && !shared.deferred.isCompleted) {
                shared.deferred.cancel()
            }
        }
    }

    private fun evictCachedMedia(itemId: String) {
        val prefix = "$itemId-"
        val jobsToCancel = mutableListOf<Deferred<ByteArray?>>()
        synchronized(inFlightLock) {
            val thumbIterator = inFlightThumbnails.entries.iterator()
            while (thumbIterator.hasNext()) {
                val entry = thumbIterator.next()
                if (entry.key.startsWith(prefix)) {
                    jobsToCancel.add(entry.value.deferred)
                    thumbIterator.remove()
                }
            }
            val blurIterator = inFlightBlurred.entries.iterator()
            while (blurIterator.hasNext()) {
                val entry = blurIterator.next()
                if (entry.key.startsWith(prefix)) {
                    jobsToCancel.add(entry.value.deferred)
                    blurIterator.remove()
                }
            }
        }
        jobsToCancel.forEach { deferred -> deferred.cancel() }
        mediaCache.evictItem(itemId)
    }

    private suspend fun completeUnlockWithMasterKey(
        expectedEpoch: Long,
        masterKey: ByteArray,
    ) {
        manifestMutationMutex.withLock {
            if (unlockEpoch.get() != expectedEpoch) {
                throw VaultError.Locked
            }
            val outcome = withContext(ioDispatcher) {
                ensureVaultDirectories(vaultRootDir)
                val v3MarkerPresent = hasFormatV3MarkerStrict()
                val loadedItems = if (v3MarkerPresent) {
                    enforceStrictV3Aad = true
                    loadManifest(
                        directory = vaultRootDir,
                        masterKey = masterKey,
                        allowLegacyUnboundAad = false,
                    )
                } else {
                    val existingDataBeforeMigration = hasExistingProtectedVaultData(vaultRootDir)
                    val migratedItems = if (existingDataBeforeMigration) {
                        migrateLegacyVaultFilesToV3(
                            directory = vaultRootDir,
                            masterKey = masterKey,
                        )
                    } else {
                        emptyList()
                    }
                    persistFormatV3Marker()
                    enforceStrictV3Aad = true
                    migratedItems
                }
                val sorted = sortVaultItemsDescending(loadedItems)
                val existingData = hasExistingProtectedVaultData(vaultRootDir)
                UnlockOutcome(
                    masterKeyCopy = masterKey.copyOf(),
                    items = sorted,
                    hasExistingVaultData = existingData,
                )
            }
            try {
                if (unlockEpoch.get() != expectedEpoch) {
                    throw VaultError.Locked
                }
                synchronized(stateLock) {
                    if (unlockEpoch.get() != expectedEpoch) {
                        throw VaultError.Locked
                    }
                    cachedMasterKey?.let { oldKey -> Arrays.fill(oldKey, 0.toByte()) }
                    cachedMasterKey = outcome.masterKeyCopy.copyOf()
                    _items.value = outcome.items
                    _hasExistingVaultData.value = outcome.hasExistingVaultData
                    _isUnlocked.value = true
                }
            } finally {
                Arrays.fill(outcome.masterKeyCopy, 0.toByte())
            }
        }
    }

    private fun hasFormatV3MarkerStrict(): Boolean {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, formatV3MarkerAccount)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
        return raw != null && raw.isNotEmpty()
    }

    private fun persistFormatV3Marker() {
        try {
            secureStore.saveItem(
                FORMAT_V3_MARKER_VALUE,
                KEYSTORE_SERVICE,
                formatV3MarkerAccount,
            )
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
    }

    private fun migrateLegacyVaultFilesToV3(
        directory: File,
        masterKey: ByteArray,
    ): List<VaultItem> {
        val manifestFile = File(directory, MANIFEST_FILENAME)
        val loadedItems = loadManifest(
            directory = directory,
            masterKey = masterKey,
            allowLegacyUnboundAad = true,
        )
        for (item in loadedItems) {
            val itemFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull()
            if (itemFile != null && itemFile.exists() && !AesGcmCrypto.isV3File(itemFile)) {
                resealLegacyFileToV3(
                    sourceAndTarget = itemFile,
                    masterKey = masterKey,
                    associatedData = itemPayloadAad(item.id),
                )
            }
            val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
            if (thumbFile != null && thumbFile.exists() && !AesGcmCrypto.isV3File(thumbFile)) {
                resealLegacySmallPayloadToV3OrDelete(
                    targetFile = thumbFile,
                    masterKey = masterKey,
                    associatedData = itemThumbnailAad(item.id),
                )
            }
            val blurFile = runCatching { resolvedFile(blurredThumbnailRelativePath(item.id)) }.getOrNull()
            if (blurFile != null && blurFile.exists() && !AesGcmCrypto.isV3File(blurFile)) {
                resealLegacySmallPayloadToV3OrDelete(
                    targetFile = blurFile,
                    masterKey = masterKey,
                    associatedData = itemBlurredAad(item.id),
                )
            }
        }
        if (manifestFile.exists() && !AesGcmCrypto.isV3File(manifestFile)) {
            saveManifest(
                manifestItems = loadedItems,
                directory = directory,
                masterKey = masterKey,
            )
        }
        return loadedItems
    }

    private fun resealLegacyFileToV3(
        sourceAndTarget: File,
        masterKey: ByteArray,
        associatedData: ByteArray,
    ) {
        if (!tempDir.exists()) {
            tempDir.mkdirs()
        }
        val plainStaging = File(tempDir, "keben-v3mig-${UUID.randomUUID()}.tmp")
        activeTempFilePaths.add(plainStaging.absolutePath)
        try {
            try {
                AesGcmCrypto.openToFile(
                    source = sourceAndTarget,
                    key = masterKey,
                    destination = plainStaging,
                    syncToDisk = false,
                    associatedData = associatedData,
                    allowLegacyUnboundAad = true,
                    onStagingFileCreated = { staging ->
                        activeTempFilePaths.add(staging.absolutePath)
                    },
                    onStagingFileFinished = { staging ->
                        activeTempFilePaths.remove(staging.absolutePath)
                    },
                )
            } catch (_: KeystoreCorruptionException) {
                throw VaultError.CorruptedData
            }
            FileInputStream(plainStaging).use { input ->
                AesGcmCrypto.sealToFile(
                    input = input,
                    key = masterKey,
                    destination = sourceAndTarget,
                    syncToDisk = true,
                    associatedData = associatedData,
                )
            }
        } catch (vaultError: VaultError) {
            throw vaultError
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } finally {
            activeTempFilePaths.remove(plainStaging.absolutePath)
            deleteFilesBestEffort(plainStaging)
        }
    }

    private fun resealLegacySmallPayloadToV3OrDelete(
        targetFile: File,
        masterKey: ByteArray,
        associatedData: ByteArray,
    ) {
        val decrypted = try {
            decryptPayload(
                encrypted = targetFile.readBytes(),
                masterKey = masterKey,
                associatedData = associatedData,
                allowLegacyUnboundAad = true,
            )
        } catch (_: Exception) {
            deleteFilesBestEffort(targetFile)
            return
        }
        try {
            val sealed = AesGcmCrypto.seal(
                plaintext = decrypted,
                key = masterKey,
                associatedData = associatedData,
            )
            writeFileAtomically(targetFile = targetFile, bytes = sealed, syncToDisk = true)
        } catch (_: Exception) {
            deleteFilesBestEffort(targetFile)
        } finally {
            Arrays.fill(decrypted, 0.toByte())
        }
    }

    private fun clearPendingPinRemovalMasterKeyLocked() {
        pendingPinRemovalMasterKey?.let { keyBytes ->
            Arrays.fill(keyBytes, 0.toByte())
        }
        pendingPinRemovalMasterKey = null
    }

    private fun loadMasterKeyEnvelopeV2Strict(): VaultMasterKeyEnvelopeV2? {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, masterKeyV2Account)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } ?: return null
        return try {
            val decoded = KeBenJson.decodeFromString(
                VaultMasterKeyEnvelopeV2.serializer(),
                raw.toString(Charsets.UTF_8),
            )
            if (decoded.version != MASTER_KEY_ENVELOPE_VERSION) {
                throw VaultError.CorruptedData
            }
            decoded
        } catch (vaultError: VaultError) {
            throw vaultError
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } finally {
            Arrays.fill(raw, 0.toByte())
        }
    }

    private fun saveMasterKeyEnvelopeV2(
        envelope: VaultMasterKeyEnvelopeV2,
        deleteLegacy: Boolean = true,
    ) {
        val encoded = KeBenJson.encodeToString(
            VaultMasterKeyEnvelopeV2.serializer(),
            envelope,
        ).toByteArray(Charsets.UTF_8)
        try {
            secureStore.saveItem(encoded, KEYSTORE_SERVICE, masterKeyV2Account)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } finally {
            Arrays.fill(encoded, 0.toByte())
        }
        if (deleteLegacy) {
            try {
                secureStore.deleteItem(KEYSTORE_SERVICE, masterKeyAccount)
            } catch (_: Exception) {
            }
        }
    }

    private suspend fun rollbackMasterKeyEnvelopeV2(previousEnvelope: VaultMasterKeyEnvelopeV2?) {
        withContext(NonCancellable + ioDispatcher) {
            runCatching {
                if (previousEnvelope != null) {
                    saveMasterKeyEnvelopeV2(previousEnvelope, deleteLegacy = false)
                } else {
                    secureStore.deleteItem(KEYSTORE_SERVICE, masterKeyV2Account)
                }
            }
        }
    }

    private fun hasLegacyMasterKeyV1(): Boolean {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, masterKeyAccount)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
        if (raw == null) {
            return false
        }
        val valid = raw.size == AesGcmCrypto.KEY_SIZE_BYTES
        Arrays.fill(raw, 0.toByte())
        if (!valid) {
            throw VaultError.CorruptedData
        }
        return true
    }

    private fun loadLegacyMasterKeyV1Strict(): ByteArray? {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, masterKeyAccount)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } ?: return null
        if (raw.size != AesGcmCrypto.KEY_SIZE_BYTES) {
            Arrays.fill(raw, 0.toByte())
            throw VaultError.CorruptedData
        }
        return raw
    }

    private suspend fun wrapDekWithPin(
        dek: ByteArray,
        cleanPin: String,
    ): VaultPinKeySlot {
        val salt = AesGcmCrypto.generateRandomBytes(PIN_SALT_BYTES)
        val iv = AesGcmCrypto.generateRandomBytes(AesGcmCrypto.IV_SIZE_BYTES)
        return withContext(defaultDispatcher) {
            val domainSalt = buildPinWrapSalt(salt)
            val kek = Pbkdf2Crypto.derivePbkdf2Sha256(
                pin = cleanPin,
                salt = domainSalt,
                iterations = PIN_HASH_ITERATIONS,
            )
            try {
                val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
                cipher.init(
                    Cipher.ENCRYPT_MODE,
                    SecretKeySpec(kek, AES_ALGORITHM),
                    GCMParameterSpec(AesGcmCrypto.TAG_SIZE_BITS, iv),
                )
                cipher.updateAAD(pinKeySlotAad)
                val ciphertext = cipher.doFinal(dek)
                VaultPinKeySlot(
                    salt = Base64.getEncoder().encodeToString(salt),
                    iterations = PIN_HASH_ITERATIONS,
                    iv = Base64.getEncoder().encodeToString(iv),
                    ciphertext = Base64.getEncoder().encodeToString(ciphertext),
                )
            } finally {
                Arrays.fill(kek, 0.toByte())
                Arrays.fill(domainSalt, 0.toByte())
            }
        }
    }

    private suspend fun unwrapDekWithPin(
        slot: VaultPinKeySlot,
        cleanPin: String,
    ): ByteArray {
        val salt = decodeBase64OrNull(slot.salt) ?: throw VaultError.CorruptedData
        val iv = decodeBase64OrNull(slot.iv) ?: throw VaultError.CorruptedData
        val ciphertext = decodeBase64OrNull(slot.ciphertext) ?: throw VaultError.CorruptedData
        if (
            salt.isEmpty() ||
            iv.size != AesGcmCrypto.IV_SIZE_BYTES ||
            ciphertext.size < AesGcmCrypto.TAG_SIZE_BYTES ||
            slot.iterations !in Pbkdf2Crypto.MIN_ITERATIONS..Pbkdf2Crypto.MAX_ITERATIONS
        ) {
            throw VaultError.CorruptedData
        }
        return withContext(defaultDispatcher) {
            val domainSalt = buildPinWrapSalt(salt)
            val kek = Pbkdf2Crypto.derivePbkdf2Sha256(
                pin = cleanPin,
                salt = domainSalt,
                iterations = slot.iterations,
            )
            try {
                val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
                cipher.init(
                    Cipher.DECRYPT_MODE,
                    SecretKeySpec(kek, AES_ALGORITHM),
                    GCMParameterSpec(AesGcmCrypto.TAG_SIZE_BITS, iv),
                )
                cipher.updateAAD(pinKeySlotAad)
                val dek = cipher.doFinal(ciphertext)
                if (dek.size != AesGcmCrypto.KEY_SIZE_BYTES) {
                    Arrays.fill(dek, 0.toByte())
                    throw VaultError.CorruptedData
                }
                dek
            } catch (vaultError: VaultError) {
                throw vaultError
            } catch (_: Exception) {
                throw VaultError.CorruptedData
            } finally {
                Arrays.fill(kek, 0.toByte())
                Arrays.fill(domainSalt, 0.toByte())
            }
        }
    }

    private suspend fun resolveOrMigrateMasterKeyForPinUnlock(
        cleanPin: String,
        expectedEpoch: Long,
    ): ByteArray {
        val envelope = withContext(ioDispatcher) { loadMasterKeyEnvelopeV2Strict() }
        val pinSlot = envelope?.pinSlot
        if (pinSlot != null) {
            val unwrapped = unwrapDekWithPin(pinSlot, cleanPin)
            if (unlockEpoch.get() != expectedEpoch) {
                Arrays.fill(unwrapped, 0.toByte())
                throw VaultError.Locked
            }
            if (pinSlot.iterations < PIN_HASH_ITERATIONS) {
                try {
                    val upgradedSlot = wrapDekWithPin(unwrapped, cleanPin)
                    withContext(ioDispatcher) {
                        saveMasterKeyEnvelopeV2(envelope.copy(pinSlot = upgradedSlot))
                    }
                } catch (_: Exception) {
                }
            }
            return unwrapped
        }

        val legacyKey = withContext(ioDispatcher) { loadLegacyMasterKeyV1Strict() }
        if (legacyKey != null) {
            try {
                if (unlockEpoch.get() != expectedEpoch) {
                    throw VaultError.Locked
                }
                val newPinSlot = wrapDekWithPin(legacyKey, cleanPin)
                val updatedEnvelope = VaultMasterKeyEnvelopeV2(
                    version = MASTER_KEY_ENVELOPE_VERSION,
                    biometricSlot = envelope?.biometricSlot,
                    pinSlot = newPinSlot,
                )
                withContext(ioDispatcher) {
                    saveMasterKeyEnvelopeV2(updatedEnvelope)
                }
                return legacyKey.copyOf()
            } finally {
                Arrays.fill(legacyKey, 0.toByte())
            }
        }

        val hasExistingData = withContext(ioDispatcher) {
            hasExistingProtectedVaultData(vaultRootDir)
        }
        if (hasExistingData) {
            throw VaultError.CorruptedData
        }

        val freshKey = AesGcmCrypto.generateRandomKey()
        try {
            if (unlockEpoch.get() != expectedEpoch) {
                throw VaultError.Locked
            }
            val newPinSlot = wrapDekWithPin(freshKey, cleanPin)
            val createdEnvelope = VaultMasterKeyEnvelopeV2(
                version = MASTER_KEY_ENVELOPE_VERSION,
                biometricSlot = null,
                pinSlot = newPinSlot,
            )
            withContext(ioDispatcher) {
                saveMasterKeyEnvelopeV2(createdEnvelope)
            }
            return freshKey.copyOf()
        } finally {
            Arrays.fill(freshKey, 0.toByte())
        }
    }

    private suspend fun resolveMasterKeyForPinRewrap(verifiedCurrentPin: String?): ByteArray? {
        synchronized(stateLock) {
            cachedMasterKey?.let { existing ->
                return existing.copyOf()
            }
        }
        val envelope = withContext(ioDispatcher) { loadMasterKeyEnvelopeV2Strict() }
        val pinSlot = envelope?.pinSlot
        if (pinSlot != null && verifiedCurrentPin != null) {
            return unwrapDekWithPin(pinSlot, verifiedCurrentPin)
        }
        return withContext(ioDispatcher) { loadLegacyMasterKeyV1Strict() }
    }

    private suspend fun reconcileBiometricSlotAfterPinUnlock(
        expectedEpoch: Long,
        masterKey: ByteArray,
    ) {
        if (unlockEpoch.get() != expectedEpoch || !_isUnlocked.value) {
            return
        }
        val biometricsReady = withContext(ioDispatcher) { safeBiometricsAvailable() }
        if (!biometricsReady) {
            _needsBiometricSlotRewrap.value = false
            return
        }
        val enrollmentValid = try {
            isBiometricEnrollmentValid()
        } catch (_: Exception) {
            false
        }
        val currentEnvelope = try {
            withContext(ioDispatcher) { loadMasterKeyEnvelopeV2Strict() }
        } catch (_: Exception) {
            return
        } ?: return

        if (!enrollmentValid) {
            withContext(ioDispatcher) {
                onPinUnlocked()
            }
            val directWrapped = withContext(ioDispatcher) {
                biometricGate?.wrapSecretDirectIfSupported(
                    domain = BiometricGateDomain.VAULT,
                    plaintext = masterKey,
                    associatedData = biometricKeySlotAad,
                )
            }
            if (directWrapped != null) {
                val updated = currentEnvelope.copy(
                    biometricSlot = VaultWrappedKeySlot(
                        iv = Base64.getEncoder().encodeToString(directWrapped.first),
                        ciphertext = Base64.getEncoder().encodeToString(directWrapped.second),
                    ),
                )
                withContext(ioDispatcher) {
                    saveMasterKeyEnvelopeV2(updated)
                }
                _needsBiometricSlotRewrap.value = false
            } else {
                if (currentEnvelope.biometricSlot != null) {
                    withContext(ioDispatcher) {
                        saveMasterKeyEnvelopeV2(currentEnvelope.copy(biometricSlot = null))
                    }
                }
                _needsBiometricSlotRewrap.value = true
            }
        } else if (currentEnvelope.biometricSlot == null) {
            val directWrapped = withContext(ioDispatcher) {
                biometricGate?.wrapSecretDirectIfSupported(
                    domain = BiometricGateDomain.VAULT,
                    plaintext = masterKey,
                    associatedData = biometricKeySlotAad,
                )
            }
            if (directWrapped != null) {
                val updated = currentEnvelope.copy(
                    biometricSlot = VaultWrappedKeySlot(
                        iv = Base64.getEncoder().encodeToString(directWrapped.first),
                        ciphertext = Base64.getEncoder().encodeToString(directWrapped.second),
                    ),
                )
                withContext(ioDispatcher) {
                    saveMasterKeyEnvelopeV2(updated)
                }
                _needsBiometricSlotRewrap.value = false
            } else {
                _needsBiometricSlotRewrap.value = true
            }
        } else {
            _needsBiometricSlotRewrap.value = false
        }
    }

    private fun wrapWithTestOrGateBiometricKey(
        plaintext: ByteArray,
        associatedData: ByteArray,
        allowRegenerateOnInvalidation: Boolean,
    ): Pair<ByteArray, ByteArray>? {
        val gate = biometricGate
        if (gate != null) {
            val prepared = gate.prepareCryptoObject(
                domain = BiometricGateDomain.VAULT,
                allowRegenerateOnInvalidation = allowRegenerateOnInvalidation,
            )
            if (prepared !is BiometricCryptoPrepareResult.Ready) {
                return null
            }
            return gate.wrapSecretWithAuthenticatedCipher(
                cryptoObject = prepared.cryptoObject,
                plaintext = plaintext,
                associatedData = associatedData,
            )
        }
        if (!usesInMemoryExternalStore) {
            return null
        }
        val testKey = getOrCreateInMemoryBiometricSlotKey(secureStore, cleanUserScope)
        val iv = AesGcmCrypto.generateRandomBytes(AesGcmCrypto.IV_SIZE_BYTES)
        val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
        cipher.init(
            Cipher.ENCRYPT_MODE,
            testKey,
            GCMParameterSpec(AesGcmCrypto.TAG_SIZE_BITS, iv),
        )
        if (associatedData.isNotEmpty()) {
            cipher.updateAAD(associatedData)
        }
        val ciphertext = cipher.doFinal(plaintext)
        return iv to ciphertext
    }

    private fun unwrapWithTestOrGateBiometricKey(
        iv: ByteArray,
        ciphertext: ByteArray,
        associatedData: ByteArray,
    ): ByteArray? {
        val gate = biometricGate
        if (gate != null) {
            val prepared = gate.prepareDecryptCryptoObject(
                domain = BiometricGateDomain.VAULT,
                iv = iv,
            )
            if (prepared !is BiometricCryptoPrepareResult.Ready) {
                return null
            }
            return gate.unwrapSecretWithAuthenticatedCipher(
                cryptoObject = prepared.cryptoObject,
                ciphertext = ciphertext,
                associatedData = associatedData,
            )
        }
        if (!usesInMemoryExternalStore) {
            return null
        }
        val testKey = getOrCreateInMemoryBiometricSlotKey(secureStore, cleanUserScope)
        return try {
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            cipher.init(
                Cipher.DECRYPT_MODE,
                testKey,
                GCMParameterSpec(AesGcmCrypto.TAG_SIZE_BITS, iv),
            )
            if (associatedData.isNotEmpty()) {
                cipher.updateAAD(associatedData)
            }
            cipher.doFinal(ciphertext)
        } catch (_: Exception) {
            null
        }
    }

    private suspend fun verifyPinOutcome(pin: String): PinVerificationOutcome {
        return pinVerificationMutex.withLock {
            withContext(ioDispatcher) {
                ensureThrottleLoaded(pinThrottleAccount)
            }
            val remaining = _pinLockout.refresh()
            if (remaining > 0) {
                return@withLock PinVerificationOutcome.LockedOut(remaining)
            }
            val clean = pin.trim()
            if (clean.isEmpty()) {
                return@withLock PinVerificationOutcome.Mismatch
            }
            val record = try {
                withContext(ioDispatcher) {
                    loadPinRecordStrict(pinAccount)
                }
            } catch (_: VaultError.CorruptedData) {
                return@withLock PinVerificationOutcome.Corrupted
            } catch (_: VaultError.Locked) {
                return@withLock PinVerificationOutcome.Failed
            } ?: return@withLock PinVerificationOutcome.Corrupted

            val digestMatch = verifyDigestOffMain(clean, record)
                ?: return@withLock PinVerificationOutcome.Corrupted

            if (!digestMatch.matched) {
                withContext(ioDispatcher) {
                    recordFailedAttempt(pinThrottleAccount)
                }
                val updatedRemaining = _pinLockout.refresh()
                return@withLock if (updatedRemaining > 0) {
                    PinVerificationOutcome.LockedOut(updatedRemaining)
                } else {
                    PinVerificationOutcome.Mismatch
                }
            }

            withContext(ioDispatcher) {
                resetThrottle(pinThrottleAccount)
            }
            _pinLockout.refresh()
            if (digestMatch.needsUpgrade) {
                try {
                    persistPinRecord(
                        pin = clean,
                        account = pinAccount,
                        throttleAccount = pinThrottleAccount,
                        requireExactFourDigits = false,
                    )
                } catch (_: Exception) {
                }
            }
            PinVerificationOutcome.Matched
        }
    }

    private suspend fun verifyDigestOffMain(
        cleanPin: String,
        record: StoredPinRecord,
    ): DigestMatchResult? {
        val saltBytes = decodeBase64OrNull(record.salt) ?: return null
        val expectedDigest = decodeBase64OrNull(record.digest) ?: return null
        if (saltBytes.isEmpty() || expectedDigest.isEmpty()) {
            return null
        }
        return withContext(defaultDispatcher) {
            try {
                when (record.algorithm) {
                    PinHashAlgorithm.PBKDF2_SHA256 -> {
                        if (record.iterations !in Pbkdf2Crypto.MIN_ITERATIONS..Pbkdf2Crypto.MAX_ITERATIONS) {
                            return@withContext null
                        }
                        val candidate = Pbkdf2Crypto.derivePbkdf2Sha256(
                            pin = cleanPin,
                            salt = saltBytes,
                            iterations = record.iterations,
                        )
                        try {
                            val matched = Pbkdf2Crypto.constantTimeEquals(candidate, expectedDigest)
                            DigestMatchResult(
                                matched = matched,
                                needsUpgrade = matched && record.iterations < PIN_HASH_ITERATIONS,
                            )
                        } finally {
                            Arrays.fill(candidate, 0.toByte())
                        }
                    }
                    PinHashAlgorithm.LEGACY_SHA256_LOOP, null -> {
                        if (record.iterations !in 1..Pbkdf2Crypto.MAX_ITERATIONS) {
                            return@withContext null
                        }
                        val candidate = Pbkdf2Crypto.deriveLegacySha256Loop(
                            pin = cleanPin,
                            salt = saltBytes,
                            iterations = record.iterations,
                        )
                        try {
                            val matched = Pbkdf2Crypto.constantTimeEquals(candidate, expectedDigest)
                            DigestMatchResult(
                                matched = matched,
                                needsUpgrade = matched,
                            )
                        } finally {
                            Arrays.fill(candidate, 0.toByte())
                        }
                    }
                }
            } catch (_: Exception) {
                null
            }
        }
    }

    private suspend fun persistPinRecord(
        pin: String,
        account: String,
        throttleAccount: String,
        requireExactFourDigits: Boolean,
    ) {
        val clean = validatePinDigits(pin, requireExactFourDigits)
        val salt = AesGcmCrypto.generateRandomBytes(PIN_SALT_BYTES)
        val encodedRecord = withContext(defaultDispatcher) {
            val digest = Pbkdf2Crypto.derivePbkdf2Sha256(
                pin = clean,
                salt = salt,
                iterations = PIN_HASH_ITERATIONS,
            )
            try {
                val record = StoredPinRecord(
                    algorithm = PinHashAlgorithm.PBKDF2_SHA256,
                    salt = Base64.getEncoder().encodeToString(salt),
                    iterations = PIN_HASH_ITERATIONS,
                    digest = Base64.getEncoder().encodeToString(digest),
                )
                KeBenJson.encodeToString(StoredPinRecord.serializer(), record)
                    .toByteArray(Charsets.UTF_8)
            } finally {
                Arrays.fill(digest, 0.toByte())
            }
        }
        withContext(ioDispatcher) {
            try {
                secureStore.saveItem(encodedRecord, KEYSTORE_SERVICE, account)
            } catch (_: KeystoreLockedException) {
                throw VaultError.Locked
            } catch (_: Exception) {
                throw VaultError.CorruptedData
            }
            try {
                secureStore.deleteItem(KEYSTORE_SERVICE, throttleAccount)
            } catch (_: Exception) {
            }
            updateCachedThrottle(throttleAccount, null)
        }
    }

    private fun probePinRecord(account: String): StoreReadResult<StoredPinRecord> {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, account)
        } catch (_: KeystoreLockedException) {
            return StoreReadResult.Locked
        } catch (_: Exception) {
            return StoreReadResult.NotFound
        } ?: return StoreReadResult.NotFound

        return try {
            val decoded = KeBenJson.decodeFromString(
                StoredPinRecord.serializer(),
                raw.toString(Charsets.UTF_8),
            )
            StoreReadResult.Found(decoded)
        } catch (_: Exception) {
            StoreReadResult.NotFound
        }
    }

    private fun loadPinRecordStrict(account: String): StoredPinRecord? {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, account)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } ?: return null

        return try {
            KeBenJson.decodeFromString(StoredPinRecord.serializer(), raw.toString(Charsets.UTF_8))
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
    }

    private fun probeThrottleRecord(account: String): StoreReadResult<StoredPinThrottleRecord> {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, account)
        } catch (_: KeystoreLockedException) {
            return StoreReadResult.Locked
        } catch (_: Exception) {
            return StoreReadResult.NotFound
        } ?: return StoreReadResult.NotFound
        return try {
            val decoded = KeBenJson.decodeFromString(
                StoredPinThrottleRecord.serializer(),
                raw.toString(Charsets.UTF_8),
            )
            StoreReadResult.Found(decoded)
        } catch (_: Exception) {
            StoreReadResult.NotFound
        }
    }

    private fun loadThrottleRecordOrNull(account: String): StoredPinThrottleRecord? {
        return (probeThrottleRecord(account) as? StoreReadResult.Found)?.value
    }

    private fun ensureThrottleLoaded(account: String) {
        val isShared = account == sharedPasscodeThrottleAccount
        val alreadyLoaded = if (isShared) sharedPasscodeThrottleLoaded else pinThrottleLoaded
        if (alreadyLoaded) {
            return
        }
        val probed = probeThrottleRecord(account)
        if (probed is StoreReadResult.Locked) {
            return
        }
        val loaded = toCachedThrottleRecord((probed as? StoreReadResult.Found)?.value)
        synchronized(stateLock) {
            if (isShared) {
                if (!sharedPasscodeThrottleLoaded) {
                    cachedSharedPasscodeThrottle = loaded
                    sharedPasscodeThrottleLoaded = true
                }
            } else {
                if (!pinThrottleLoaded) {
                    cachedPinThrottle = loaded
                    pinThrottleLoaded = true
                }
            }
        }
    }

    private fun updateCachedThrottle(account: String, record: StoredPinThrottleRecord?) {
        val cached = toCachedThrottleRecord(record)
        val isShared = account == sharedPasscodeThrottleAccount
        synchronized(stateLock) {
            if (isShared) {
                cachedSharedPasscodeThrottle = cached
                sharedPasscodeThrottleLoaded = true
            } else {
                cachedPinThrottle = cached
                pinThrottleLoaded = true
            }
        }
    }

    private fun toCachedThrottleRecord(record: StoredPinThrottleRecord?): CachedThrottleRecord? {
        if (record == null) {
            return null
        }
        val lockedUntilWallMs = record.lockedUntilEpochMs
            ?: record.lockedUntil?.let { iso -> CaseTextFormat.parseTimestamp(iso)?.toEpochMilli() }
        return CachedThrottleRecord(
            record = record,
            lockedUntilWallMs = lockedUntilWallMs,
        )
    }

    private fun computeCachedLockoutRemainingSeconds(isSharedPasscode: Boolean): Int {
        val cached = when {
            usesInMemoryExternalStore -> {
                val account = if (isSharedPasscode) sharedPasscodeThrottleAccount else pinThrottleAccount
                toCachedThrottleRecord(loadThrottleRecordOrNull(account))
            }
            isSharedPasscode -> cachedSharedPasscodeThrottle
            else -> cachedPinThrottle
        } ?: return 0

        val throttle = cached.record
        val lockedUntilWallMs = cached.lockedUntilWallMs
        val lockedUntilMonotonicMs = throttle.lockedUntilMonotonicMs
        if (lockedUntilWallMs == null && lockedUntilMonotonicMs == null) {
            return 0
        }

        val nowWallMs = wallClockMillis()
        val nowMonotonicMs = monotonicClockMillis()
        val ladderSeconds = lockoutDurationSeconds(throttle.failedAttempts) ?: MAX_LOCKOUT_SECONDS
        val maxDurationMs = min(ladderSeconds, MAX_LOCKOUT_SECONDS) * 1_000L

        val remainingMs = if (lockedUntilMonotonicMs != null) {
            val recordedMonotonicMs = throttle.recordedMonotonicMs
                ?: max(0L, lockedUntilMonotonicMs - maxDurationMs)
            if (nowMonotonicMs >= recordedMonotonicMs) {
                (lockedUntilMonotonicMs - nowMonotonicMs).coerceIn(0L, maxDurationMs)
            } else {
                val wallRemainingMs = if (lockedUntilWallMs != null) {
                    (lockedUntilWallMs - nowWallMs).coerceIn(0L, maxDurationMs)
                } else {
                    0L
                }
                val recordedWallMs = throttle.bootTimeWallMs?.let { bootMs ->
                    bootMs + recordedMonotonicMs
                } ?: lockedUntilWallMs?.let { untilWallMs ->
                    untilWallMs - maxDurationMs
                }
                val newBootWallMs = nowWallMs - nowMonotonicMs
                val observedDowntimeMs = if (recordedWallMs != null) {
                    (newBootWallMs - recordedWallMs).coerceAtLeast(0L)
                } else {
                    0L
                }
                val maxTrustedDowntimeMs = min(maxDurationMs / 2L, MAX_TRUSTED_REBOOT_DOWNTIME_MS)
                val creditedDowntimeMs = min(observedDowntimeMs, maxTrustedDowntimeMs)
                val postRebootMonotonicRemainingMs =
                    (maxDurationMs - creditedDowntimeMs - nowMonotonicMs).coerceIn(0L, maxDurationMs)
                max(wallRemainingMs, postRebootMonotonicRemainingMs)
            }
        } else if (lockedUntilWallMs != null) {
            (lockedUntilWallMs - nowWallMs).coerceIn(0L, maxDurationMs)
        } else {
            0L
        }

        return if (remainingMs > 0L) {
            ((remainingMs + 999L) / 1_000L).toInt()
        } else {
            0
        }
    }

    private fun recordFailedAttempt(account: String) {
        ensureThrottleLoaded(account)
        val isShared = account == sharedPasscodeThrottleAccount
        val currentAttempts = if (usesInMemoryExternalStore) {
            loadThrottleRecordOrNull(account)?.failedAttempts ?: 0
        } else if (isShared) {
            cachedSharedPasscodeThrottle?.record?.failedAttempts ?: 0
        } else {
            cachedPinThrottle?.record?.failedAttempts ?: 0
        }
        val nextAttempts = currentAttempts + 1
        val nowWallMs = wallClockMillis()
        val nowMonotonicMs = monotonicClockMillis()
        val durationSeconds = lockoutDurationSeconds(nextAttempts)
        val durationMs = durationSeconds?.let { seconds -> seconds * 1_000L }
        val record = StoredPinThrottleRecord(
            failedAttempts = nextAttempts,
            lockedUntilEpochMs = durationMs?.let { delta -> nowWallMs + delta },
            lockedUntil = durationMs?.let { delta -> Instant.ofEpochMilli(nowWallMs + delta).toString() },
            recordedMonotonicMs = if (durationMs != null) nowMonotonicMs else null,
            lockedUntilMonotonicMs = durationMs?.let { delta -> nowMonotonicMs + delta },
            bootTimeWallMs = if (durationMs != null) nowWallMs - nowMonotonicMs else null,
        )
        updateCachedThrottle(account, record)
        try {
            val encoded = KeBenJson.encodeToString(StoredPinThrottleRecord.serializer(), record)
                .toByteArray(Charsets.UTF_8)
            secureStore.saveItem(encoded, KEYSTORE_SERVICE, account)
        } catch (_: Exception) {
        }
    }

    private fun resetThrottle(account: String) {
        updateCachedThrottle(account, null)
        try {
            secureStore.deleteItem(KEYSTORE_SERVICE, account)
        } catch (_: Exception) {
        }
    }

    private fun requireUnlockedEpoch(): Long {
        return synchronized(stateLock) {
            if (!_isUnlocked.value) {
                throw VaultError.Locked
            }
            unlockEpoch.get()
        }
    }

    internal fun copyMasterKeyForTesting(): ByteArray? {
        return synchronized(stateLock) {
            cachedMasterKey?.copyOf()
        }
    }

    internal fun evictCachedMasterKeyForTesting() {
        synchronized(stateLock) {
            cachedMasterKey?.let { keyBytes ->
                Arrays.fill(keyBytes, 0.toByte())
            }
            cachedMasterKey = null
        }
    }

    private suspend fun <T> withTrackedUnlockedJob(
        expectedEpoch: Long,
        block: suspend () -> T,
    ): T {
        val parentJob = currentCoroutineContext()[Job]
        val operationJob = Job(parentJob)
        synchronized(inFlightLock) {
            activeUnlockedJobs.add(operationJob)
        }
        val stillUnlocked = synchronized(stateLock) {
            _isUnlocked.value && unlockEpoch.get() == expectedEpoch
        }
        if (!stillUnlocked) {
            synchronized(inFlightLock) {
                activeUnlockedJobs.remove(operationJob)
            }
            operationJob.cancel()
            throw VaultError.Locked
        }
        return try {
            withContext(operationJob) {
                block()
            }
        } catch (cancellation: CancellationException) {
            val lockedMidOperation = synchronized(stateLock) {
                !_isUnlocked.value || unlockEpoch.get() != expectedEpoch
            }
            if (lockedMidOperation && (parentJob == null || parentJob.isActive)) {
                throw VaultError.Locked
            }
            throw cancellation
        } finally {
            synchronized(inFlightLock) {
                activeUnlockedJobs.remove(operationJob)
            }
            operationJob.complete()
        }
    }

    private fun acquireMasterKeyCopy(
        allowCreate: Boolean,
        expectedEpoch: Long,
        requireUnlocked: Boolean = true,
    ): ByteArray {
        synchronized(stateLock) {
            if (unlockEpoch.get() != expectedEpoch || (requireUnlocked && !_isUnlocked.value)) {
                throw VaultError.Locked
            }
            cachedMasterKey?.let { existing ->
                return existing.copyOf()
            }
        }
        val existingV2 = try {
            secureStore.loadItem(KEYSTORE_SERVICE, masterKeyV2Account)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
        if (existingV2 != null) {
            Arrays.fill(existingV2, 0.toByte())
            throw VaultError.Locked
        }
        val existingRaw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, masterKeyAccount)
        } catch (_: KeystoreLockedException) {
            throw VaultError.Locked
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }

        if (existingRaw != null) {
            if (existingRaw.size != AesGcmCrypto.KEY_SIZE_BYTES) {
                Arrays.fill(existingRaw, 0.toByte())
                throw VaultError.CorruptedData
            }
            val stillValid = synchronized(stateLock) {
                unlockEpoch.get() == expectedEpoch && (!requireUnlocked || _isUnlocked.value)
            }
            if (!stillValid) {
                Arrays.fill(existingRaw, 0.toByte())
                throw VaultError.Locked
            }
            return existingRaw
        }

        if (!allowCreate || File(vaultRootDir, MANIFEST_FILENAME).exists()) {
            throw VaultError.CorruptedData
        }

        throw VaultError.Locked
    }

    private fun cacheMasterKeyIfUnlocked(keyCopy: ByteArray, expectedEpoch: Long) {
        synchronized(stateLock) {
            if (_isUnlocked.value && unlockEpoch.get() == expectedEpoch && cachedMasterKey == null) {
                cachedMasterKey = keyCopy.copyOf()
            }
        }
    }

    private fun loadManifest(
        directory: File,
        masterKey: ByteArray,
        allowLegacyUnboundAad: Boolean = !enforceStrictV3Aad,
    ): List<VaultItem> {
        val manifestFile = File(directory, MANIFEST_FILENAME)
        if (!manifestFile.exists()) {
            return emptyList()
        }
        val encrypted = try {
            manifestFile.readBytes()
        } catch (_: IOException) {
            throw VaultError.CorruptedData
        }
        val plaintext = decryptPayload(
            encrypted = encrypted,
            masterKey = masterKey,
            associatedData = MANIFEST_AAD_BYTES,
            allowLegacyUnboundAad = allowLegacyUnboundAad,
        )
        return try {
            KeBenJson.decodeFromString(
                ListSerializer(VaultItem.serializer()),
                plaintext.toString(Charsets.UTF_8),
            )
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        } finally {
            Arrays.fill(plaintext, 0.toByte())
        }
    }

    private fun saveManifest(
        manifestItems: List<VaultItem>,
        directory: File,
        masterKey: ByteArray,
    ) {
        ensureVaultDirectories(directory)
        val plaintext = KeBenJson.encodeToString(
            ListSerializer(VaultItem.serializer()),
            manifestItems,
        ).toByteArray(Charsets.UTF_8)
        val encrypted = try {
            AesGcmCrypto.seal(
                plaintext = plaintext,
                key = masterKey,
                associatedData = MANIFEST_AAD_BYTES,
            )
        } finally {
            Arrays.fill(plaintext, 0.toByte())
        }
        writeFileAtomically(File(directory, MANIFEST_FILENAME), encrypted)
    }

    private fun decryptPayload(
        encrypted: ByteArray,
        masterKey: ByteArray,
        associatedData: ByteArray = ByteArray(0),
        allowLegacyUnboundAad: Boolean = !enforceStrictV3Aad,
    ): ByteArray {
        return try {
            AesGcmCrypto.open(
                combined = encrypted,
                key = masterKey,
                associatedData = associatedData,
                allowLegacyUnboundAad = allowLegacyUnboundAad,
            )
        } catch (_: KeystoreCorruptionException) {
            throw VaultError.CorruptedData
        } catch (_: Exception) {
            throw VaultError.CorruptedData
        }
    }

    private suspend fun resolveOrComputeSha256(
        data: ByteArray,
        precomputedSha256: String?,
    ): String {
        val cleanPrecomputed = precomputedSha256?.trim()?.lowercase(Locale.ROOT)
        if (cleanPrecomputed != null && isValidSha256Hex(cleanPrecomputed)) {
            return cleanPrecomputed
        }
        return withContext(defaultDispatcher) {
            AesGcmCrypto.sha256Hex(data)
        }
    }

    private fun sessionPasscodeMac(cleanPasscode: String): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(sessionPasscodeHmacKey, "HmacSHA256"))
        val input = cleanPasscode.toByteArray(Charsets.UTF_8)
        return try {
            mac.doFinal(input)
        } finally {
            Arrays.fill(input, 0.toByte())
        }
    }

    private fun safeBiometricsAvailable(): Boolean {
        biometricsState?.let { sharedState -> return sharedState.value }
        return try {
            biometricsAvailable()
        } catch (_: Throwable) {
            false
        }
    }

    private fun scheduleOrRunCleanup(olderThanMillis: Long, includeMediaTemps: Boolean) {
        val nowMillis = wallClockMillis()
        val secondaryShareDir = shareDir?.takeIf { dir -> dir != tempDir }
        if (isOnAndroidMainThread()) {
            synchronized(stateLock) {
                val previous = cleanupJob
                cleanupJob = backgroundScope.launch(ioDispatcher) {
                    previous?.join()
                    val protectedPaths = activeTempFilePaths.toSet()
                    performTemporaryCleanup(
                        directory = tempDir,
                        olderThanMillis = olderThanMillis,
                        includeMediaTemps = includeMediaTemps,
                        nowMillis = nowMillis,
                        protectedPaths = protectedPaths,
                    )
                    if (secondaryShareDir != null) {
                        performTemporaryCleanup(
                            directory = secondaryShareDir,
                            olderThanMillis = olderThanMillis,
                            includeMediaTemps = includeMediaTemps,
                            nowMillis = nowMillis,
                            protectedPaths = protectedPaths,
                        )
                    }
                }
            }
        } else {
            val protectedPaths = activeTempFilePaths.toSet()
            performTemporaryCleanup(
                directory = tempDir,
                olderThanMillis = olderThanMillis,
                includeMediaTemps = includeMediaTemps,
                nowMillis = nowMillis,
                protectedPaths = protectedPaths,
            )
            if (secondaryShareDir != null) {
                performTemporaryCleanup(
                    directory = secondaryShareDir,
                    olderThanMillis = olderThanMillis,
                    includeMediaTemps = includeMediaTemps,
                    nowMillis = nowMillis,
                    protectedPaths = protectedPaths,
                )
            }
        }
    }

    private fun isOnAndroidMainThread(): Boolean {
        if (Build.VERSION.SDK_INT == 0) {
            return false
        }
        return try {
            val mainLooper = Looper.getMainLooper()
            mainLooper != null && mainLooper.thread === Thread.currentThread()
        } catch (_: Throwable) {
            false
        }
    }

    private fun decodeBitmapOnAndroid(bytes: ByteArray): Bitmap? {
        return MediaBitmapSupport.decodeBoundedBitmap(bytes)
    }

    private data class BiometricUnlockKeyState(
        val envelope: VaultMasterKeyEnvelopeV2?,
        val hasLegacyV1: Boolean,
        val hasExistingVaultData: Boolean,
        val hasPin: Boolean,
    )

    private data class CachedThrottleRecord(
        val record: StoredPinThrottleRecord,
        val lockedUntilWallMs: Long?,
    )

    private sealed class StoreReadResult<out T> {
        data class Found<T>(val value: T) : StoreReadResult<T>()
        data object NotFound : StoreReadResult<Nothing>()
        data object Locked : StoreReadResult<Nothing>()
    }

    private data class InitialProbeResult(
        val pinProbe: StoreReadResult<StoredPinRecord>,
        val sharedProbe: StoreReadResult<StoredPinRecord>,
        val hasExistingVaultData: Boolean,
        val biometricsAvailable: Boolean,
        val pinThrottleProbe: StoreReadResult<StoredPinThrottleRecord>,
        val sharedPasscodeThrottleProbe: StoreReadResult<StoredPinThrottleRecord>,
    )

    private class PdfExportSizeLimitExceededException : RuntimeException()

    private class SizeCappedFileOutputStream(
        private val targetFile: File,
        private val maxBytes: Long?,
        bufferBytes: Int,
    ) : OutputStream() {
        private var fileOutput: BufferedOutputStream? = BufferedOutputStream(
            FileOutputStream(targetFile),
            bufferBytes,
        )
        var totalBytesWritten: Long = 0L
            private set
        var exceededLimit: Boolean = false
            private set

        override fun write(value: Int) {
            totalBytesWritten += 1L
            if (exceedLimitIfNeeded()) {
                return
            }
            fileOutput?.write(value)
        }

        override fun write(buffer: ByteArray, offset: Int, length: Int) {
            if (length <= 0) {
                return
            }
            totalBytesWritten += length.toLong()
            if (exceedLimitIfNeeded()) {
                return
            }
            fileOutput?.write(buffer, offset, length)
        }

        override fun flush() {
            fileOutput?.flush()
        }

        override fun close() {
            val active = fileOutput
            fileOutput = null
            active?.close()
        }

        private fun exceedLimitIfNeeded(): Boolean {
            if (exceededLimit) {
                return true
            }
            if (maxBytes != null && totalBytesWritten > maxBytes) {
                exceededLimit = true
                val active = fileOutput
                fileOutput = null
                runCatching { active?.close() }
                runCatching { targetFile.delete() }
                return true
            }
            return false
        }
    }

    private data class UnlockOutcome(
        val masterKeyCopy: ByteArray,
        val items: List<VaultItem>,
        val hasExistingVaultData: Boolean,
    )

    private data class WriteEvidenceOutcome(
        val masterKeyCopy: ByteArray,
        val destinationFile: File,
        val thumbFile: File,
        val blurFile: File,
        val blurredBytes: ByteArray?,
        val blurredBitmap: Bitmap?,
        val sha256Hex: String,
        val byteSize: Long,
    )

    private class PrependedBoundedInputStream(
        private val firstByte: Int,
        private val delegate: InputStream,
        private val maxBytes: Long,
    ) : InputStream() {
        private var hasFirstByte: Boolean = true
        private var totalBytesRead: Long = 0L

        override fun read(): Int {
            if (hasFirstByte) {
                hasFirstByte = false
                totalBytesRead += 1L
                if (totalBytesRead > maxBytes) {
                    throw VaultError.FileTooLarge
                }
                return firstByte
            }
            val next = delegate.read()
            if (next >= 0) {
                totalBytesRead += 1L
                if (totalBytesRead > maxBytes) {
                    throw VaultError.FileTooLarge
                }
            }
            return next
        }

        override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
            if (length <= 0) {
                return 0
            }
            var produced = 0
            if (hasFirstByte) {
                buffer[offset] = firstByte.toByte()
                hasFirstByte = false
                produced = 1
                totalBytesRead += 1L
                if (totalBytesRead > maxBytes) {
                    throw VaultError.FileTooLarge
                }
                if (length == 1) {
                    return 1
                }
            }
            val remaining = delegate.read(buffer, offset + produced, length - produced)
            if (remaining < 0) {
                return if (produced > 0) produced else -1
            }
            totalBytesRead += remaining.toLong()
            if (totalBytesRead > maxBytes) {
                throw VaultError.FileTooLarge
            }
            return produced + remaining
        }
    }

    private data class DigestMatchResult(
        val matched: Boolean,
        val needsUpgrade: Boolean,
    )

    private sealed class PinVerificationOutcome {
        data object Matched : PinVerificationOutcome()
        data object Mismatch : PinVerificationOutcome()
        data class LockedOut(val remainingSeconds: Int) : PinVerificationOutcome()
        data object Corrupted : PinVerificationOutcome()
        data object Failed : PinVerificationOutcome()
    }

    companion object {
        const val MAX_LOCAL_VAULT_BYTES = 25 * 1024 * 1024
        const val MAX_SERVER_UPLOAD_BYTES = 5 * 1024 * 1024
        const val MAX_WHO_SCALARS = 120
        const val MAX_PLATFORM_SCALARS = 120
        const val MAX_OCCURRED_NOTE_SCALARS = 650
        const val MAX_METADATA_NOTE_SCALARS = 950
        const val MAX_FILENAME_LENGTH = 80
        const val PIN_HASH_ITERATIONS = Pbkdf2Crypto.ITERATIONS
        const val LEGACY_PIN_HASH_ITERATIONS = Pbkdf2Crypto.LEGACY_ITERATIONS
        const val MAX_PIN_FAILURES_BEFORE_LOCKOUT = 5
        const val MAX_LOCKOUT_SECONDS = 900
        private const val MAX_TRUSTED_REBOOT_DOWNTIME_MS = 60_000L
        private val MANIFEST_AAD_BYTES: ByteArray = "KBNV3:manifest".toByteArray(Charsets.UTF_8)

        internal fun itemPayloadAad(itemId: String): ByteArray =
            "KBNV3:item:$itemId".toByteArray(Charsets.UTF_8)

        internal fun itemThumbnailAad(itemId: String): ByteArray =
            "KBNV3:thumb:$itemId".toByteArray(Charsets.UTF_8)

        internal fun itemBlurredAad(itemId: String): ByteArray =
            "KBNV3:blur:$itemId".toByteArray(Charsets.UTF_8)
        const val PERSISTED_THUMBNAIL_DIMENSION = 420
        const val PERSISTED_VIDEO_POSTER_DIMENSION = 960
        const val BLURRED_THUMBNAIL_DIMENSION = 64
        const val BLURRED_THUMBNAIL_RADIUS = 6
        const val THUMBNAIL_CACHE_MAX_ITEMS = 160
        const val THUMBNAIL_CACHE_MAX_BYTES = 32 * 1024 * 1024

        const val KEYSTORE_SERVICE = "com.keben.vault"
        const val MASTER_KEY_ACCOUNT_PREFIX = "vault.masterkey.v1"
        const val MASTER_KEY_V2_ACCOUNT_PREFIX = "vault.masterkey.v2"
        const val FORMAT_V3_MARKER_ACCOUNT_PREFIX = "vault.format.v3"
        const val PIN_ACCOUNT_PREFIX = "vault.pin.v1"
        const val PIN_THROTTLE_ACCOUNT_PREFIX = "vault.pin.throttle.v1"
        const val SHARED_PASSCODE_ACCOUNT_PREFIX = "vault.sharedpasscode.v1"
        const val SHARED_PASSCODE_THROTTLE_ACCOUNT_PREFIX = "vault.sharedpasscode.throttle.v1"

        private const val MASTER_KEY_ENVELOPE_VERSION = 2
        private const val AES_ALGORITHM = "AES"
        private const val AES_GCM_TRANSFORMATION = "AES/GCM/NoPadding"
        private const val SCOPE_HASH_SUFFIX_LENGTH = 12
        private val FORMAT_V3_MARKER_VALUE: ByteArray = "v3".toByteArray(Charsets.UTF_8)
        private val PIN_WRAP_SALT_DOMAIN_PREFIX: ByteArray = "KBNV2:pin-kek-salt:".toByteArray(Charsets.UTF_8)
        private val inMemoryTestBiometricSlotKeysLock = Any()
        private val inMemoryTestBiometricSlotKeys = WeakHashMap<SecureKeyValueStore, MutableMap<String, SecretKey>>()

        private fun buildPinWrapSalt(randomSalt: ByteArray): ByteArray {
            val combined = ByteArray(PIN_WRAP_SALT_DOMAIN_PREFIX.size + randomSalt.size)
            System.arraycopy(PIN_WRAP_SALT_DOMAIN_PREFIX, 0, combined, 0, PIN_WRAP_SALT_DOMAIN_PREFIX.size)
            System.arraycopy(randomSalt, 0, combined, PIN_WRAP_SALT_DOMAIN_PREFIX.size, randomSalt.size)
            return combined
        }

        private fun getOrCreateInMemoryBiometricSlotKey(
            store: SecureKeyValueStore,
            scope: String?,
        ): SecretKey {
            val scopeKey = scope ?: "default"
            synchronized(inMemoryTestBiometricSlotKeysLock) {
                val perScope = inMemoryTestBiometricSlotKeys.getOrPut(store) { HashMap() }
                return perScope.getOrPut(scopeKey) {
                    val generator = KeyGenerator.getInstance(AES_ALGORITHM)
                    generator.init(AesGcmCrypto.KEY_SIZE_BITS)
                    generator.generateKey()
                }
            }
        }

        private const val MANIFEST_FILENAME = "manifest.enc"
        private const val ITEMS_SUBDIRECTORY = "items"
        private const val PIN_SALT_BYTES = 16
        private const val MAX_CONCURRENT_DECODES = 3
        private const val MAX_CONCURRENT_PDF_IMAGES = 1
        private const val PDF_IMAGE_MAX_DIMENSION = 1200
        private const val PDF_STREAM_BUFFER_BYTES = 64 * 1024
        private const val STALE_PDF_CLEANUP_AGE_MS = 60_000L

        val ALLOWED_ORIGINAL_IMAGE_MIME_TYPES: Set<String> = setOf(
            "image/jpeg",
            "image/png",
            "image/webp",
            "image/gif",
            "image/heic",
            "image/heif",
        )

        val ALLOWED_VIDEO_EXTENSIONS: Set<String> = setOf(
            "mp4",
            "mov",
            "m4v",
            "webm",
            "3gp",
            "mkv",
        )

        private val fallbackCleanupScope: CoroutineScope =
            CoroutineScope(SupervisorJob() + Dispatchers.IO)

        private fun computeMediaCacheMaxBytes(): Long {
            return minOf(
                32L * 1024 * 1024,
                maxOf(8L * 1024 * 1024, Runtime.getRuntime().maxMemory() / 12L),
            ).toInt().toLong()
        }

        private fun sortVaultItemsDescending(items: List<VaultItem>): List<VaultItem> {
            if (items.size <= 1) {
                return items
            }
            val keyed = ArrayList<Pair<VaultItem, Instant?>>(items.size)
            for (item in items) {
                keyed.add(item to CaseTextFormat.parseTimestamp(item.createdAtIso))
            }
            keyed.sortWith { left, right ->
                val leftInstant = left.second
                val rightInstant = right.second
                when {
                    leftInstant != null && rightInstant != null -> rightInstant.compareTo(leftInstant)
                    else -> right.first.createdAtIso.compareTo(left.first.createdAtIso)
                }
            }
            val sorted = ArrayList<VaultItem>(keyed.size)
            for (entry in keyed) {
                sorted.add(entry.first)
            }
            return sorted
        }

        fun defaultMonotonicClockMillis(): Long {
            val elapsed = try {
                SystemClock.elapsedRealtime()
            } catch (_: Throwable) {
                0L
            }
            if (elapsed > 0L) {
                return elapsed
            }
            return System.nanoTime() / 1_000_000L
        }

        fun sanitizedScope(raw: String?): String? {
            val trimmed = raw?.trim() ?: return null
            if (trimmed.isEmpty()) {
                return null
            }
            var replacedAny = false
            val safe = buildString(trimmed.length) {
                for (character in trimmed) {
                    val isSafe = character in 'a'..'z' ||
                        character in 'A'..'Z' ||
                        character in '0'..'9' ||
                        character == '_' ||
                        character == '-'
                    if (isSafe) {
                        append(character)
                    } else {
                        replacedAny = true
                        append('_')
                    }
                }
            }
            if (safe.isEmpty()) {
                return null
            }
            if (!replacedAny) {
                return safe
            }
            val disambiguator = AesGcmCrypto.sha256Hex(trimmed.toByteArray(Charsets.UTF_8))
                .take(SCOPE_HASH_SUFFIX_LENGTH)
            return "${safe}_$disambiguator"
        }

        fun sanitizedVideoExtension(raw: String): String {
            val normalized = raw.trim().lowercase(Locale.ROOT)
            return if (normalized in ALLOWED_VIDEO_EXTENSIONS) normalized else "mp4"
        }

        fun sanitizedFilename(
            raw: String,
            fallbackId: String,
            mimeType: String,
        ): String {
            val withoutControls = buildString(raw.length) {
                for (character in raw) {
                    if (!Character.isISOControl(character)) {
                        append(character)
                    }
                }
            }
            var cleaned = withoutControls
                .trim()
                .replace('/', '_')
                .replace('\\', '_')
            while (cleaned.contains("..")) {
                cleaned = cleaned.replace("..", "_")
            }
            cleaned = cleaned.trim('.')
            if (cleaned.isNotEmpty()) {
                val truncated = cleaned.take(MAX_FILENAME_LENGTH).trim('.')
                if (truncated.isNotEmpty()) {
                    return truncated
                }
            }
            val normalizedMime = mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
            val extension = when (normalizedMime) {
                "image/png" -> "png"
                "image/heic", "image/heif" -> "heic"
                "image/webp" -> "webp"
                "image/gif" -> "gif"
                "video/mp4" -> "mp4"
                "video/quicktime" -> "mov"
                "video/x-m4v" -> "m4v"
                "video/webm" -> "webm"
                else -> if (normalizedMime.startsWith("video/")) "mp4" else "jpg"
            }
            val shortId = fallbackId.replace("-", "").take(8).lowercase(Locale.ROOT).ifEmpty { "00000000" }
            return "bang-chung-$shortId.$extension"
        }

        fun sha256Hex(bytes: ByteArray): String {
            return AesGcmCrypto.sha256Hex(bytes)
        }

        fun sha256Hex(stream: InputStream): String {
            return AesGcmCrypto.sha256Hex(stream)
        }

        fun shortSha256(hash: String): String {
            val clean = hash.trim()
            return if (clean.length > 24) {
                "${clean.take(12)}…${clean.takeLast(8)}"
            } else {
                clean
            }
        }

        fun lockoutDurationSeconds(failedAttempts: Int): Int? {
            if (failedAttempts < MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
                return null
            }
            return when (failedAttempts - MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
                0 -> 30
                1 -> 60
                2 -> 300
                else -> MAX_LOCKOUT_SECONDS
            }
        }

        private fun scopedAccount(prefix: String, scope: String?): String {
            return if (scope != null) "$prefix.$scope" else prefix
        }

        private fun thumbnailRelativePath(itemId: String): String {
            return "$ITEMS_SUBDIRECTORY/$itemId.thumb.enc"
        }

        private fun blurredThumbnailRelativePath(itemId: String): String {
            return "$ITEMS_SUBDIRECTORY/$itemId.blur.enc"
        }

        private fun thumbnailCacheKey(itemId: String, maxDimension: Int): String {
            return "$itemId-$maxDimension"
        }

        private fun blurredThumbnailCacheKey(itemId: String, maxDimension: Int): String {
            return "$itemId-blur-$maxDimension"
        }

        private fun validatePinDigits(raw: String, requireExactFourDigits: Boolean): String {
            val clean = raw.trim()
            val minLength = 4
            val maxLength = if (requireExactFourDigits) 4 else 12
            if (!isValidDigits(clean, minLength, maxLength)) {
                throw VaultError.InvalidPinFormat
            }
            return clean
        }

        private fun isValidDigits(text: String, minLength: Int, maxLength: Int): Boolean {
            if (text.length !in minLength..maxLength) {
                return false
            }
            for (character in text) {
                if (character !in '0'..'9') {
                    return false
                }
            }
            return true
        }

        private fun isValidSha256Hex(hash: String): Boolean {
            if (hash.length != 64) {
                return false
            }
            for (character in hash) {
                val isHex = character in '0'..'9' || character in 'a'..'f'
                if (!isHex) {
                    return false
                }
            }
            return true
        }

        private fun normalizeRequestedMimeType(rawMime: String): String {
            val base = rawMime.substringBefore(';').trim().lowercase(Locale.ROOT)
            return base.ifEmpty { "image/jpeg" }
        }

        private fun sanitizeScalarField(raw: String, maxScalars: Int): String {
            return CaseTextFormat.truncateUnicodeScalars(raw.trim(), maxScalars)
        }

        private fun buildSensitiveMetadataNote(
            who: String,
            platform: String,
            occurredNote: String,
        ): String {
            val parts = mutableListOf("[Cảnh báo: tệp nhạy cảm dưới 18 tuổi, không lưu tệp gốc]")
            if (platform.isNotEmpty()) {
                parts.add("Nền tảng: $platform")
            }
            if (who.isNotEmpty()) {
                parts.add("Liên quan: $who")
            }
            if (occurredNote.isNotEmpty()) {
                parts.add("Ghi chú: $occurredNote")
            }
            return CaseTextFormat.truncateUnicodeScalars(
                parts.joinToString(" | "),
                MAX_METADATA_NOTE_SCALARS,
            )
        }

        private fun decodeBase64OrNull(encoded: String): ByteArray? {
            return try {
                Base64.getDecoder().decode(encoded)
            } catch (_: IllegalArgumentException) {
                null
            }
        }

        private fun hasExistingProtectedVaultData(directory: File): Boolean {
            if (File(directory, MANIFEST_FILENAME).exists()) {
                return true
            }
            val itemsDir = File(directory, ITEMS_SUBDIRECTORY)
            if (!itemsDir.exists()) {
                return false
            }
            val entries = itemsDir.list() ?: return true
            return entries.any { filename ->
                !filename.startsWith(".") && filename.lowercase(Locale.ROOT).endsWith(".enc")
            }
        }

        private fun ensureVaultDirectories(directory: File) {
            if (!directory.exists() && !directory.mkdirs() && !directory.isDirectory) {
                throw IOException("Failed to create vault directory")
            }
            val itemsDir = File(directory, ITEMS_SUBDIRECTORY)
            if (!itemsDir.exists() && !itemsDir.mkdirs() && !itemsDir.isDirectory) {
                throw IOException("Failed to create vault items directory")
            }
        }

        private fun writeFileAtomically(
            targetFile: File,
            bytes: ByteArray,
            syncToDisk: Boolean = true,
        ) {
            val parentDir = targetFile.parentFile
                ?: throw IOException("Missing parent directory for vault file")
            if (!parentDir.exists() && !parentDir.mkdirs() && !parentDir.isDirectory) {
                throw IOException("Failed to create parent directory for vault file")
            }
            val stagingFile = File(parentDir, "${targetFile.name}.${UUID.randomUUID()}.tmp")
            var moved = false
            try {
                FileOutputStream(stagingFile).use { output ->
                    output.write(bytes)
                    output.flush()
                    if (syncToDisk) {
                        output.fd.sync()
                    }
                }
                moveAtomically(stagingFile, targetFile)
                moved = true
            } finally {
                if (!moved && stagingFile.exists()) {
                    stagingFile.delete()
                }
            }
        }

        private fun moveAtomically(source: File, destination: File) {
            try {
                Files.move(
                    source.toPath(),
                    destination.toPath(),
                    StandardCopyOption.REPLACE_EXISTING,
                    StandardCopyOption.ATOMIC_MOVE,
                )
            } catch (_: AtomicMoveNotSupportedException) {
                Files.move(
                    source.toPath(),
                    destination.toPath(),
                    StandardCopyOption.REPLACE_EXISTING,
                )
            }
        }

        private fun deleteFilesBestEffort(vararg files: File?) {
            for (file in files) {
                if (file != null && file.exists()) {
                    try {
                        file.delete()
                    } catch (_: Exception) {
                    }
                }
            }
        }

        internal fun isProtectedTempFileOrStaging(
            file: File,
            protectedPaths: Set<String>,
        ): Boolean {
            if (protectedPaths.isEmpty()) {
                return false
            }
            val candidatePath = file.absolutePath
            if (candidatePath in protectedPaths) {
                return true
            }
            val candidateName = file.name
            if (!candidateName.endsWith(".tmp")) {
                return false
            }
            val candidateParent = file.parentFile?.absolutePath ?: return false
            for (protectedPath in protectedPaths) {
                val protectedFile = File(protectedPath)
                if (
                    protectedFile.parentFile?.absolutePath == candidateParent &&
                    candidateName.startsWith("${protectedFile.name}.")
                ) {
                    return true
                }
            }
            return false
        }

        internal fun sweepOrphanedVaultStagingFiles(
            directory: File,
            modifiedBeforeMillis: Long? = null,
        ) {
            sweepTmpFilesInDir(directory, modifiedBeforeMillis)
            val itemsDir = File(directory, ITEMS_SUBDIRECTORY)
            sweepTmpFilesInDir(itemsDir, modifiedBeforeMillis)
        }

        private fun sweepTmpFilesInDir(
            directory: File,
            modifiedBeforeMillis: Long?,
        ) {
            if (!directory.exists() || !directory.isDirectory) {
                return
            }
            val entries = directory.listFiles() ?: return
            for (entry in entries) {
                if (!entry.isFile || !entry.name.endsWith(".tmp")) {
                    continue
                }
                if (modifiedBeforeMillis != null && entry.lastModified() >= modifiedBeforeMillis) {
                    continue
                }
                try {
                    entry.delete()
                } catch (_: Exception) {
                }
            }
        }

        internal fun performTemporaryCleanup(
            directory: File,
            olderThanMillis: Long,
            includeMediaTemps: Boolean,
            nowMillis: Long,
            modifiedBeforeMillis: Long? = null,
            protectedPaths: Set<String> = emptySet(),
        ) {
            if (!directory.exists() || !directory.isDirectory) {
                return
            }
            val files = directory.listFiles() ?: return
            val cutoffMillis = nowMillis - olderThanMillis
            for (file in files) {
                if (!file.isFile) {
                    continue
                }
                if (isProtectedTempFileOrStaging(file, protectedPaths)) {
                    continue
                }
                val name = file.name
                val isExportedPdf = name.startsWith("KeBen-BangChung-") && (
                    name.endsWith(".pdf") || name.endsWith(".tmp")
                )
                val isVideoPlaybackTemp = includeMediaTemps && name.startsWith("keben-vplay-")
                val isMediaTemp = includeMediaTemps && (
                    name.startsWith("keben-vthumb-") ||
                        name.startsWith("keben-ithumb-") ||
                        name.startsWith("keben-pdfimg-") ||
                        name.startsWith("keben-upload-") ||
                        name.startsWith("keben-picked-") ||
                        name.startsWith("keben-v3mig-")
                )
                if (!isExportedPdf && !isVideoPlaybackTemp && !isMediaTemp) {
                    continue
                }
                val modifiedMillis = file.lastModified()
                if (modifiedBeforeMillis != null && modifiedMillis >= modifiedBeforeMillis) {
                    continue
                }
                if (olderThanMillis > 0L && !isVideoPlaybackTemp) {
                    if (modifiedMillis > cutoffMillis) {
                        continue
                    }
                }
                try {
                    file.delete()
                } catch (_: Exception) {
                }
            }
        }

        private fun streamSha256AndCount(stream: InputStream): Pair<String, Long> {
            val digest = MessageDigest.getInstance("SHA-256")
            val buffer = ByteArray(AesGcmCrypto.STREAM_BUFFER_SIZE_BYTES)
            var totalBytes = 0L
            try {
                while (true) {
                    val bytesRead = stream.read(buffer)
                    if (bytesRead < 0) {
                        break
                    }
                    if (bytesRead > 0) {
                        digest.update(buffer, 0, bytesRead)
                        totalBytes += bytesRead.toLong()
                    }
                }
                return toHexString(digest.digest()) to totalBytes
            } finally {
                Arrays.fill(buffer, 0.toByte())
            }
        }

        private fun readBoundedWithSha256(
            stream: InputStream,
            maxBytes: Int,
        ): Pair<ByteArray, String> {
            val digest = MessageDigest.getInstance("SHA-256")
            val output = ZeroableByteArrayOutputStream(
                initialCapacity = ZeroableByteArrayOutputStream.DEFAULT_INITIAL_CAPACITY,
                maxBytes = maxBytes,
                onOverflow = { VaultError.FileTooLarge },
            )
            val buffer = ByteArray(AesGcmCrypto.STREAM_BUFFER_SIZE_BYTES)
            var totalBytes = 0L
            try {
                while (true) {
                    val bytesRead = stream.read(buffer)
                    if (bytesRead < 0) {
                        break
                    }
                    if (bytesRead > 0) {
                        totalBytes += bytesRead.toLong()
                        if (totalBytes > maxBytes.toLong()) {
                            throw VaultError.FileTooLarge
                        }
                        digest.update(buffer, 0, bytesRead)
                        output.write(buffer, 0, bytesRead)
                    }
                }
                val sha256 = toHexString(digest.digest())
                return output.toByteArrayAndRelease() to sha256
            } finally {
                output.close()
                Arrays.fill(buffer, 0.toByte())
            }
        }

        private fun toHexString(bytes: ByteArray): String = MediaBitmapSupport.bytesToHex(bytes)
    }
}
