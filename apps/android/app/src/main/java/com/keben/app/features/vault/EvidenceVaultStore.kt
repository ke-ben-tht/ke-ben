package com.keben.app.features.vault

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.media.MediaMetadataRetriever
import android.os.Build
import android.os.Looper
import android.os.SystemClock
import androidx.compose.runtime.Stable
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.AndroidKeystoreKeyValueStore
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.KeystoreCorruptionException
import com.keben.app.core.security.KeystoreLockedException
import com.keben.app.core.security.Pbkdf2Crypto
import com.keben.app.core.security.SecureKeyValueStore
import java.io.BufferedOutputStream
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileNotFoundException
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.nio.ByteBuffer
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
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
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
import kotlinx.coroutines.currentCoroutineContext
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

interface VaultImageProcessor {
    fun downscaleToJpeg(
        imageData: ByteArray,
        maxDimension: Int,
        quality: Int = 78,
    ): ByteArray?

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
            return if (isLikelyEncodedImage(imageData)) imageData.copyOf() else null
        }
        val decoded = decodeScaledBitmap(imageData, maxDimension) ?: return null
        return try {
            compressJpeg(decoded, quality)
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
            return if (isLikelyEncodedImage(imageData)) imageData.copyOf() else null
        }
        val scaled = decodeScaledBitmap(imageData, maxDimension) ?: return null
        val blurred = try {
            applyGaussianBlur(scaled, blurRadius.coerceAtLeast(1))
        } finally {
            scaled.recycle()
        } ?: return null
        return try {
            compressJpeg(blurred, quality)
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
            compressJpeg(blurred, quality) ?: ByteArray(0)
        } finally {
            blurred.recycle()
        }
    }

    internal fun blurToBitmap(
        source: Bitmap,
        maxDimension: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION,
        blurRadius: Int = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS,
    ): Bitmap? {
        if (Build.VERSION.SDK_INT == 0 || maxDimension <= 0 || source.width <= 0 || source.height <= 0) {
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
            val resized = scaleBitmapDownIfNeeded(softwareSource, maxDimension)
            scaled = resized
            applyGaussianBlur(resized, blurRadius.coerceAtLeast(1))
        } finally {
            if (scaled != null && scaled !== softwareSource) {
                scaled.recycle()
            }
            if (ownsSoftwareSource) {
                softwareSource.recycle()
            }
        }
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
        val thumbBitmap = decodeScaledBitmap(imageData, thumbnailMaxDimension)
            ?: return ThumbnailAndBlurResult(null, null, null)
        var blurredBitmap: Bitmap? = null
        return try {
            val outputBuffer = ByteArrayOutputStream(64 * 1024)
            val thumbnailBytes = compressJpegWithBuffer(thumbBitmap, thumbnailQuality, outputBuffer)
            blurredBitmap = blurToBitmap(
                source = thumbBitmap,
                maxDimension = blurMaxDimension,
                blurRadius = blurRadius,
            )
            val blurredBytes = blurredBitmap?.let { bitmap ->
                compressJpegWithBuffer(bitmap, blurQuality, outputBuffer)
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
        if (!videoFile.exists() || maxDimension <= 0 || Build.VERSION.SDK_INT == 0) {
            return null
        }
        val retriever = MediaMetadataRetriever()
        var frame: Bitmap? = null
        var scaled: Bitmap? = null
        return try {
            retriever.setDataSource(videoFile.absolutePath)
            frame = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
                retriever.getScaledFrameAtTime(
                    0L,
                    MediaMetadataRetriever.OPTION_CLOSEST_SYNC,
                    maxDimension,
                    maxDimension,
                )
            } else {
                retriever.getFrameAtTime(0L, MediaMetadataRetriever.OPTION_CLOSEST_SYNC)
            }
            val rawFrame = frame ?: return null
            scaled = scaleBitmapDownIfNeeded(rawFrame, maxDimension)
            compressJpeg(scaled, quality)
        } catch (_: Throwable) {
            null
        } finally {
            if (scaled != null && scaled !== frame) {
                scaled.recycle()
            }
            frame?.recycle()
            try {
                retriever.release()
            } catch (_: Throwable) {
            }
        }
    }

    override fun transcodeToJpeg(
        imageData: ByteArray,
        maxBytes: Int,
    ): ByteArray? {
        if (imageData.isEmpty() || maxBytes <= 0) {
            return null
        }
        if (Build.VERSION.SDK_INT == 0) {
            return if (isLikelyEncodedImage(imageData) && imageData.size <= maxBytes) {
                imageData.copyOf()
            } else {
                null
            }
        }
        val initialDimension = TRANSCODE_DIMENSIONS.first()
        var currentBitmap = decodeScaledBitmap(imageData, initialDimension) ?: return null
        val outputBuffer = ByteArrayOutputStream(TRANSCODE_BUFFER_INITIAL_BYTES)
        try {
            val initialMatch = tryEncodeUnderLimit(currentBitmap, maxBytes, outputBuffer)
            if (initialMatch != null) {
                return initialMatch
            }
            for (dimension in TRANSCODE_DIMENSIONS) {
                val currentLongest = max(currentBitmap.width, currentBitmap.height)
                if (dimension >= currentLongest) {
                    continue
                }
                val scaled = scaleBitmapDownIfNeeded(currentBitmap, dimension)
                if (scaled !== currentBitmap) {
                    currentBitmap.recycle()
                    currentBitmap = scaled
                }
                val match = tryEncodeUnderLimit(currentBitmap, maxBytes, outputBuffer)
                if (match != null) {
                    return match
                }
            }
            return null
        } finally {
            currentBitmap.recycle()
        }
    }

    private fun tryEncodeUnderLimit(
        bitmap: Bitmap,
        maxBytes: Int,
        outputBuffer: ByteArrayOutputStream,
    ): ByteArray? {
        for (quality in TRANSCODE_QUALITIES) {
            outputBuffer.reset()
            val clampedQuality = quality.coerceIn(1, 100)
            val succeeded = bitmap.compress(Bitmap.CompressFormat.JPEG, clampedQuality, outputBuffer)
            if (succeeded && outputBuffer.size() in 1..maxBytes) {
                return outputBuffer.toByteArray()
            }
        }
        return null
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
            return if (isLikelyEncodedImage(imageData)) imageData.copyOf() else null
        }
        val normalizedMime = mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
        if (normalizedMime == "image/jpeg" && imageData.size <= PDF_PASSTHROUGH_MAX_BYTES) {
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(imageData, 0, imageData.size, bounds)
            val width = bounds.outWidth
            val height = bounds.outHeight
            val orientation = readJpegExifOrientation(imageData)
            if (orientation == 1 && width > 0 && height > 0 && max(width, height) <= maxDimension) {
                return imageData.copyOf()
            }
        }
        return downscaleToJpeg(imageData, maxDimension, quality)
    }

    private fun decodeScaledBitmap(imageData: ByteArray, maxDimension: Int): Bitmap? {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            val decoded = decodeWithImageDecoder(imageData, maxDimension)
            if (decoded != null) {
                return decoded
            }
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
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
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

    private fun applyJpegOrientationIfNeeded(bitmap: Bitmap, orientation: Int): Bitmap {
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

    private fun applyGaussianBlur(source: Bitmap, radius: Int): Bitmap? {
        val width = source.width
        val height = source.height
        if (width <= 0 || height <= 0) {
            return null
        }
        val inputPixels = IntArray(width * height)
        source.getPixels(inputPixels, 0, width, 0, 0, width, height)
        val kernel = buildGaussianKernel(radius)
        val horizontalPixels = IntArray(width * height)
        val outputPixels = IntArray(width * height)

        for (row in 0 until height) {
            val rowOffset = row * width
            for (column in 0 until width) {
                var redSum = 0f
                var greenSum = 0f
                var blueSum = 0f
                for (offset in -radius..radius) {
                    val sampleColumn = (column + offset).coerceIn(0, width - 1)
                    val pixel = inputPixels[rowOffset + sampleColumn]
                    val weight = kernel[offset + radius]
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
                for (offset in -radius..radius) {
                    val sampleRow = (row + offset).coerceIn(0, height - 1)
                    val pixel = horizontalPixels[sampleRow * width + column]
                    val weight = kernel[offset + radius]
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

        val result = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
        result.setPixels(outputPixels, 0, width, 0, 0, width, height)
        return result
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

    private fun compressJpeg(bitmap: Bitmap, quality: Int): ByteArray? {
        return compressJpegWithBuffer(bitmap, quality, ByteArrayOutputStream())
    }

    private fun compressJpegWithBuffer(
        bitmap: Bitmap,
        quality: Int,
        output: ByteArrayOutputStream,
    ): ByteArray? {
        output.reset()
        val clampedQuality = quality.coerceIn(1, 100)
        val succeeded = bitmap.compress(Bitmap.CompressFormat.JPEG, clampedQuality, output)
        if (!succeeded || output.size() <= 0) {
            return null
        }
        return output.toByteArray()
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
                    .takeIf { orientation -> orientation in 1..8 } ?: 1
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

    private fun isLikelyEncodedImage(bytes: ByteArray): Boolean {
        if (bytes.size >= 8 &&
            bytes[0] == 0x89.toByte() &&
            bytes[1] == 0x50.toByte() &&
            bytes[2] == 0x4E.toByte() &&
            bytes[3] == 0x47.toByte()
        ) {
            return true
        }
        if (bytes.size >= 3 &&
            bytes[0] == 0xFF.toByte() &&
            bytes[1] == 0xD8.toByte() &&
            bytes[2] == 0xFF.toByte()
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
        if (bytes.size >= 12 &&
            bytes[0] == 'R'.code.toByte() &&
            bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() &&
            bytes[3] == 'F'.code.toByte() &&
            bytes[8] == 'W'.code.toByte() &&
            bytes[9] == 'E'.code.toByte() &&
            bytes[10] == 'B'.code.toByte() &&
            bytes[11] == 'P'.code.toByte()
        ) {
            return true
        }
        if (bytes.size >= 12 &&
            bytes[4] == 'f'.code.toByte() &&
            bytes[5] == 't'.code.toByte() &&
            bytes[6] == 'y'.code.toByte() &&
            bytes[7] == 'p'.code.toByte()
        ) {
            val brand = String(bytes, 8, 4, Charsets.US_ASCII)
            if (brand in HEIF_BRANDS) {
                return true
            }
        }
        return false
    }

    companion object {
        private const val PDF_PASSTHROUGH_MAX_BYTES = 1_500_000
        private const val TRANSCODE_BUFFER_INITIAL_BYTES = 256 * 1024
        private val TRANSCODE_DIMENSIONS = intArrayOf(4096, 2560, 2048, 1600, 1280)
        private val TRANSCODE_QUALITIES = intArrayOf(88, 78, 66)
        private val HEIF_BRANDS = setOf("heic", "heix", "hevc", "hevx", "mif1", "msf1")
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
            return entries[key]?.bytes
        }
    }

    fun getBitmap(key: String): Bitmap? {
        synchronized(lock) {
            return entries[key]?.bitmap
        }
    }

    fun put(key: String, itemId: String, bytes: ByteArray, bitmap: Bitmap? = null): Boolean {
        val bitmapBytes = bitmap?.allocationByteCount?.toLong() ?: 0L
        val cost = max(1L, bytes.size.toLong() + bitmapBytes)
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
                bytes = bytes,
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
}

internal class ZeroableByteArrayOutputStream(
    initialCapacity: Int = DEFAULT_INITIAL_CAPACITY,
    private val maxBytes: Int,
) : OutputStream() {
    private var buffer: ByteArray
    private var count: Int = 0
    private var closed: Boolean = false

    init {
        require(initialCapacity >= 0) { "initialCapacity must be non-negative" }
        require(maxBytes >= 0) { "maxBytes must be non-negative" }
        buffer = ByteArray(min(initialCapacity, maxBytes))
    }

    val size: Int
        get() = count

    internal val backingBuffer: ByteArray
        get() = buffer

    override fun write(value: Int) {
        check(!closed) { "Stream is closed" }
        ensureCapacity(1)
        buffer[count] = value.toByte()
        count += 1
    }

    override fun write(source: ByteArray, offset: Int, length: Int) {
        check(!closed) { "Stream is closed" }
        if (offset < 0 || length < 0 || offset > source.size - length) {
            throw IndexOutOfBoundsException()
        }
        if (length == 0) {
            return
        }
        ensureCapacity(length)
        System.arraycopy(source, offset, buffer, count, length)
        count += length
    }

    fun toByteArrayAndRelease(): ByteArray {
        check(!closed) { "Stream is closed" }
        closed = true
        val currentBuffer = buffer
        val currentCount = count
        buffer = EMPTY_BUFFER
        count = 0
        if (currentCount == 0) {
            if (currentBuffer.isNotEmpty()) {
                Arrays.fill(currentBuffer, 0.toByte())
            }
            return ByteArray(0)
        }
        if (currentCount == currentBuffer.size) {
            return currentBuffer
        }
        return try {
            val exactCopy = ByteArray(currentCount)
            System.arraycopy(currentBuffer, 0, exactCopy, 0, currentCount)
            exactCopy
        } finally {
            Arrays.fill(currentBuffer, 0.toByte())
        }
    }

    override fun close() {
        val currentBuffer = buffer
        if (currentBuffer.isNotEmpty()) {
            Arrays.fill(currentBuffer, 0.toByte())
        }
        buffer = EMPTY_BUFFER
        count = 0
        closed = true
    }

    private fun ensureCapacity(additionalBytes: Int) {
        if (additionalBytes > maxBytes - count) {
            throw VaultError.FileTooLarge
        }
        val requiredCapacity = count + additionalBytes
        if (requiredCapacity <= buffer.size) {
            return
        }
        val doubled = when {
            buffer.size == 0 -> requiredCapacity
            buffer.size > maxBytes / 2 -> maxBytes
            else -> buffer.size * 2
        }
        val nextCapacity = min(maxBytes, max(doubled, requiredCapacity))
        val previousBuffer = buffer
        val nextBuffer = ByteArray(nextCapacity)
        if (count > 0) {
            System.arraycopy(previousBuffer, 0, nextBuffer, 0, count)
        }
        if (previousBuffer.isNotEmpty()) {
            Arrays.fill(previousBuffer, 0.toByte())
        }
        buffer = nextBuffer
    }

    companion object {
        const val DEFAULT_INITIAL_CAPACITY = 64 * 1024
        private val EMPTY_BUFFER = ByteArray(0)
    }
}

private class SharedMediaLoad(
    val deferred: Deferred<ByteArray?>,
    var waiters: Int = 1,
    @Volatile
    var shouldCacheClear: Boolean = true,
)

@Stable
class EvidenceVaultStore(
    rootDir: File,
    private val tempDir: File,
    private val secureStore: SecureKeyValueStore,
    userScope: String? = null,
    private val biometricsAvailable: () -> Boolean = { false },
    private val wallClockMillis: () -> Long = { System.currentTimeMillis() },
    private val monotonicClockMillis: () -> Long = { defaultMonotonicClockMillis() },
    private val imageProcessor: VaultImageProcessor = DefaultVaultImageProcessor(),
    private val pdfExporter: VaultPdfExporter = VaultPdfExporter(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val defaultDispatcher: CoroutineDispatcher = Dispatchers.Default,
    deferInitialProbe: Boolean = false,
    private val shareDir: File? = null,
) {
    private val cleanUserScope: String? = sanitizedScope(userScope)
    private val vaultRootDir: File = if (cleanUserScope != null) {
        File(rootDir, cleanUserScope)
    } else {
        rootDir
    }
    private val canonicalVaultRootPath: String by lazy { vaultRootDir.canonicalFile.path }
    private val usesInMemoryExternalStore: Boolean =
        Build.VERSION.SDK_INT == 0 && secureStore !is AndroidKeystoreKeyValueStore

    private val masterKeyAccount: String = scopedAccount(MASTER_KEY_ACCOUNT_PREFIX, cleanUserScope)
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
    private val sessionPasscodeHmacKey: ByteArray by lazy { AesGcmCrypto.generateRandomKey() }
    private var syncedSharedPasscodeSessionMac: ByteArray? = null
    private var cleanupJob: Job? = null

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

    private val _isUnlocked = MutableStateFlow(false)
    val isUnlocked: StateFlow<Boolean> = _isUnlocked.asStateFlow()

    private val _hasPin = MutableStateFlow(false)
    val hasPin: StateFlow<Boolean> = _hasPin.asStateFlow()

    private val _hasSharedPasscode = MutableStateFlow(false)
    val hasSharedPasscode: StateFlow<Boolean> = _hasSharedPasscode.asStateFlow()

    private val _hasExistingVaultData = MutableStateFlow(false)
    val hasExistingVaultData: StateFlow<Boolean> = _hasExistingVaultData.asStateFlow()

    private val _items = MutableStateFlow<List<VaultItem>>(emptyList())
    val items: StateFlow<List<VaultItem>> = _items.asStateFlow()

    private val _canUseBiometrics = MutableStateFlow(false)
    val canUseBiometrics: StateFlow<Boolean> = _canUseBiometrics.asStateFlow()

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
            _hasPin.value = loadPinRecordOrNull(pinAccount) != null
            _hasSharedPasscode.value = loadPinRecordOrNull(sharedPasscodeAccount) != null
            _hasExistingVaultData.value = hasExistingProtectedVaultData(vaultRootDir)
            _canUseBiometrics.value = safeBiometricsAvailable()
            cachedPinThrottle = toCachedThrottleRecord(loadThrottleRecordOrNull(pinThrottleAccount))
            cachedSharedPasscodeThrottle = toCachedThrottleRecord(
                loadThrottleRecordOrNull(sharedPasscodeThrottleAccount),
            )
            pinThrottleLoaded = true
            sharedPasscodeThrottleLoaded = true
            hasCompletedInitialProbe.set(true)
            refreshLockoutState()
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
                val pinPresent = loadPinRecordOrNull(pinAccount) != null
                val sharedPresent = loadPinRecordOrNull(sharedPasscodeAccount) != null
                val vaultDataPresent = hasExistingProtectedVaultData(vaultRootDir)
                val bioAvailable = safeBiometricsAvailable()
                val pinThrottle = toCachedThrottleRecord(loadThrottleRecordOrNull(pinThrottleAccount))
                val sharedThrottle = toCachedThrottleRecord(
                    loadThrottleRecordOrNull(sharedPasscodeThrottleAccount),
                )
                InitialProbeResult(
                    hasPin = pinPresent,
                    hasSharedPasscode = sharedPresent,
                    hasExistingVaultData = vaultDataPresent,
                    biometricsAvailable = bioAvailable,
                    pinThrottle = pinThrottle,
                    sharedPasscodeThrottle = sharedThrottle,
                )
            }
            if (!hasCompletedInitialProbe.get()) {
                synchronized(stateLock) {
                    if (!pinThrottleLoaded) {
                        cachedPinThrottle = probed.pinThrottle
                        pinThrottleLoaded = true
                    }
                    if (!sharedPasscodeThrottleLoaded) {
                        cachedSharedPasscodeThrottle = probed.sharedPasscodeThrottle
                        sharedPasscodeThrottleLoaded = true
                    }
                }
                _hasPin.value = _hasPin.value || probed.hasPin
                if (sharedPasscodeEpoch.get() == sharedEpochAtStart) {
                    _hasSharedPasscode.value = _hasSharedPasscode.value || probed.hasSharedPasscode
                }
                _hasExistingVaultData.value = _hasExistingVaultData.value || probed.hasExistingVaultData
                _canUseBiometrics.value = probed.biometricsAvailable
                hasCompletedInitialProbe.set(true)
                refreshLockoutState()
            }
        }
    }

    fun refreshBiometryState() {
        _canUseBiometrics.value = safeBiometricsAvailable()
        val existingData = hasExistingProtectedVaultData(vaultRootDir)
        if (_hasExistingVaultData.value != existingData) {
            _hasExistingVaultData.value = existingData
        }
    }

    suspend fun refreshBiometryStateAsync() {
        val (bioAvailable, existingData) = withContext(ioDispatcher) {
            safeBiometricsAvailable() to hasExistingProtectedVaultData(vaultRootDir)
        }
        _canUseBiometrics.value = bioAvailable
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
        synchronized(stateLock) {
            unlockEpoch.incrementAndGet()
            _isUnlocked.value = false
            _items.value = emptyList()
            cachedMasterKey?.let { keyBytes ->
                Arrays.fill(keyBytes, 0.toByte())
            }
            cachedMasterKey = null
            pendingPinRemovalTokenId = null
        }
        val jobsToCancel = mutableListOf<Deferred<ByteArray?>>()
        synchronized(inFlightLock) {
            inFlightThumbnails.values.forEach { load -> jobsToCancel.add(load.deferred) }
            inFlightThumbnails.clear()
            inFlightBlurred.values.forEach { load -> jobsToCancel.add(load.deferred) }
            inFlightBlurred.clear()
        }
        jobsToCancel.forEach { deferred -> deferred.cancel() }
        mediaCache.clear()
        scheduleOrRunCleanup(olderThanMillis = 0L, includeMediaTemps = true)
    }

    fun purgeAllTemporaryArtifacts() {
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

    fun deleteTemporaryFileAsync(file: File?) {
        if (file == null) {
            return
        }
        runTemporaryCleanupAsync {
            deleteFilesBestEffort(file)
        }
    }

    internal fun runTemporaryCleanupAsync(cleanupAction: () -> Unit) {
        synchronized(stateLock) {
            val previous = cleanupJob
            cleanupJob = backgroundScope.launch(ioDispatcher) {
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

    suspend fun authenticateBiometrics(
        authenticate: suspend () -> BiometricOutcome,
    ): BiometricOutcome {
        val outcome = authenticate()
        if (outcome == BiometricOutcome.SUCCESS) {
            withContext(ioDispatcher) {
                resetThrottle(pinThrottleAccount)
                resetThrottle(sharedPasscodeThrottleAccount)
            }
            refreshLockoutState()
        }
        return outcome
    }

    suspend fun unlockWithBiometrics(
        authenticate: suspend () -> BiometricOutcome,
    ): VaultUnlockResult {
        val epochAtStart = unlockEpoch.get()
        val outcome = authenticate()
        if (unlockEpoch.get() != epochAtStart) {
            return VaultUnlockResult.Failed
        }
        return when (outcome) {
            BiometricOutcome.SUCCESS -> {
                try {
                    completeUnlock(expectedEpoch = epochAtStart)
                    withContext(ioDispatcher) {
                        resetThrottle(pinThrottleAccount)
                        resetThrottle(sharedPasscodeThrottleAccount)
                    }
                    refreshLockoutState()
                    VaultUnlockResult.Unlocked
                } catch (_: VaultError.Locked) {
                    VaultUnlockResult.Failed
                } catch (_: VaultError.CorruptedData) {
                    VaultUnlockResult.CorruptedData
                } catch (_: KeystoreCorruptionException) {
                    VaultUnlockResult.CorruptedData
                } catch (_: Exception) {
                    VaultUnlockResult.Failed
                }
            }
            BiometricOutcome.CANCELLED,
            BiometricOutcome.UNAVAILABLE,
            BiometricOutcome.FAILED -> VaultUnlockResult.Failed
        }
    }

    suspend fun unlockWithPin(pin: String): VaultUnlockResult {
        val epochAtStart = unlockEpoch.get()
        val verification = verifyPinOutcome(pin)
        if (unlockEpoch.get() != epochAtStart) {
            return VaultUnlockResult.Failed
        }
        return when (verification) {
            PinVerificationOutcome.Matched -> {
                try {
                    completeUnlock(expectedEpoch = epochAtStart)
                    VaultUnlockResult.Unlocked
                } catch (_: VaultError.Locked) {
                    VaultUnlockResult.Failed
                } catch (_: VaultError.CorruptedData) {
                    VaultUnlockResult.CorruptedData
                } catch (_: KeystoreCorruptionException) {
                    VaultUnlockResult.CorruptedData
                } catch (_: Exception) {
                    VaultUnlockResult.Failed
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
        val (existingPinRecord, bioAvailable, existingVaultData) = withContext(ioDispatcher) {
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
        _canUseBiometrics.value = bioAvailable
        if (_hasExistingVaultData.value != existingVaultData) {
            _hasExistingVaultData.value = existingVaultData
        }
        if (bioAvailable) {
            throw VaultError.ExistingDataRequiresAuth
        }
        if (!_isUnlocked.value && existingVaultData) {
            throw VaultError.ExistingDataRequiresAuth
        }
        persistPinRecord(
            pin = pin,
            account = pinAccount,
            throttleAccount = pinThrottleAccount,
            requireExactFourDigits = false,
        )
        synchronized(stateLock) {
            pendingPinRemovalTokenId = null
        }
        _hasPin.value = true
        refreshLockoutState()
        if (unlockEpoch.get() != epochAtStart) {
            throw VaultError.Locked
        }
        completeUnlock(expectedEpoch = epochAtStart)
    }

    suspend fun setPin(pin: String) {
        hydrateInitialStateIfNeeded()
        if (!_isUnlocked.value) {
            if (_hasPin.value) {
                throw VaultError.Locked
            }
            val (existingPinRecord, bioAvailable, existingVaultData) = withContext(ioDispatcher) {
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
            _canUseBiometrics.value = bioAvailable
            if (_hasExistingVaultData.value != existingVaultData) {
                _hasExistingVaultData.value = existingVaultData
            }
            if (bioAvailable || existingVaultData) {
                throw VaultError.ExistingDataRequiresAuth
            }
        }
        persistPinRecord(
            pin = pin,
            account = pinAccount,
            throttleAccount = pinThrottleAccount,
            requireExactFourDigits = false,
        )
        synchronized(stateLock) {
            pendingPinRemovalTokenId = null
        }
        _hasPin.value = true
        refreshLockoutState()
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
            when (val outcome = verifyPinOutcome(currentPin)) {
                PinVerificationOutcome.Matched -> Unit
                is PinVerificationOutcome.LockedOut -> throw VaultError.LockoutActive(outcome.remainingSeconds)
                PinVerificationOutcome.Mismatch -> throw VaultError.InvalidCurrentPin
                PinVerificationOutcome.Corrupted -> throw VaultError.CorruptedData
                PinVerificationOutcome.Failed -> throw VaultError.CorruptedData
            }
        } else if (!_isUnlocked.value) {
            val (bioAvailable, existingVaultData) = withContext(ioDispatcher) {
                safeBiometricsAvailable() to hasExistingProtectedVaultData(vaultRootDir)
            }
            _canUseBiometrics.value = bioAvailable
            if (_hasExistingVaultData.value != existingVaultData) {
                _hasExistingVaultData.value = existingVaultData
            }
            if (bioAvailable || existingVaultData) {
                throw VaultError.ExistingDataRequiresAuth
            }
        }
        persistPinRecord(
            pin = newPin,
            account = pinAccount,
            throttleAccount = pinThrottleAccount,
            requireExactFourDigits = false,
        )
        synchronized(stateLock) {
            pendingPinRemovalTokenId = null
        }
        _hasPin.value = true
        refreshLockoutState()
    }

    suspend fun removePin(currentPin: String) {
        val token = verifyPinForRemoval(currentPin)
        withContext(ioDispatcher) {
            completePinRemoval(token)
        }
    }

    suspend fun verifyPinForRemoval(currentPin: String): VerifiedPinRemovalToken {
        val bioAvailableBefore = withContext(ioDispatcher) {
            ensureThrottleLoaded(pinThrottleAccount)
            safeBiometricsAvailable()
        }
        _canUseBiometrics.value = bioAvailableBefore
        if (!bioAvailableBefore) {
            throw VaultError.BiometricsRequiredToRemovePin
        }
        val remaining = _pinLockout.refresh()
        if (remaining > 0) {
            throw VaultError.LockoutActive(remaining)
        }
        val epochAtStart = unlockEpoch.get()
        when (val outcome = verifyPinOutcome(currentPin)) {
            PinVerificationOutcome.Matched -> Unit
            is PinVerificationOutcome.LockedOut -> throw VaultError.LockoutActive(outcome.remainingSeconds)
            PinVerificationOutcome.Mismatch -> throw VaultError.InvalidCurrentPin
            PinVerificationOutcome.Corrupted -> throw VaultError.CorruptedData
            PinVerificationOutcome.Failed -> throw VaultError.CorruptedData
        }
        if (unlockEpoch.get() != epochAtStart) {
            throw VaultError.Locked
        }
        val bioAvailableAfter = withContext(ioDispatcher) {
            safeBiometricsAvailable()
        }
        _canUseBiometrics.value = bioAvailableAfter
        if (!bioAvailableAfter) {
            throw VaultError.BiometricsRequiredToRemovePin
        }
        val token = VerifiedPinRemovalToken(UUID.randomUUID().toString())
        synchronized(stateLock) {
            pendingPinRemovalTokenId = token.id
        }
        return token
    }

    fun completePinRemoval(token: VerifiedPinRemovalToken) {
        val bioAvailable = safeBiometricsAvailable()
        _canUseBiometrics.value = bioAvailable
        if (!bioAvailable) {
            synchronized(stateLock) {
                pendingPinRemovalTokenId = null
            }
            throw VaultError.BiometricsRequiredToRemovePin
        }
        val matchesPending = synchronized(stateLock) {
            val matches = pendingPinRemovalTokenId == token.id
            if (matches) {
                pendingPinRemovalTokenId = null
            }
            matches
        }
        if (!matchesPending) {
            throw VaultError.InvalidCurrentPin
        }
        try {
            secureStore.deleteItem(KEYSTORE_SERVICE, pinAccount)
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
        val existingRecord = withContext(ioDispatcher) {
            loadPinRecordOrNull(sharedPasscodeAccount)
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
            val record = withContext(ioDispatcher) {
                loadPinRecordOrNull(sharedPasscodeAccount)
            } ?: return@withLock false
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
    ): AddEvidenceResult {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        val cleanWho = sanitizeScalarField(who, MAX_WHO_SCALARS)
        val cleanPlatform = sanitizeScalarField(platform, MAX_PLATFORM_SCALARS)
        val cleanNote = sanitizeScalarField(occurredNote, MAX_OCCURRED_NOTE_SCALARS)

        if (isSensitiveUnder18) {
            val (sha256Hex, totalBytes) = withContext(ioDispatcher) {
                streamSha256AndCount(inputStream)
            }
            if (totalBytes <= 0L) {
                throw VaultError.UnsupportedMedia
            }
            if (!_isUnlocked.value) {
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

        if (isVideo) {
            val itemId = UUID.randomUUID().toString()
            val relativePath = "$ITEMS_SUBDIR/$itemId.enc"
            val cleanFilename = sanitizedFilename(filename, itemId, requestedMime)
            val videoExt = cleanFilename.substringAfterLast('.', "")
            val epochAtStart = unlockEpoch.get()

            val writeOutcome = withContext(ioDispatcher) {
                val firstByte = inputStream.read()
                if (firstByte < 0) {
                    throw VaultError.UnsupportedMedia
                }
                ensureVaultDirectories(vaultRootDir)
                val destinationFile = resolvedFile(relativePath)
                val thumbFile = resolvedFile(thumbnailRelativePath(itemId))
                val blurFile = resolvedFile(blurredThumbnailRelativePath(itemId))
                val keyCopy = acquireMasterKeyCopy(allowCreate = true)
                var blurredBitmap: Bitmap? = null
                try {
                    val boundedStream = PrependedBoundedInputStream(
                        firstByte = firstByte,
                        delegate = inputStream,
                        maxBytes = MAX_LOCAL_VAULT_BYTES.toLong(),
                    )
                    val sealResult = AesGcmCrypto.sealToFile(
                        input = boundedStream,
                        key = keyCopy,
                        destination = destinationFile,
                        syncToDisk = true,
                    )
                    val thumbnailBytes = extractVideoPosterFromEncryptedFile(
                        encryptedVideoFile = destinationFile,
                        masterKey = keyCopy,
                        fileExtension = videoExt,
                        maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
                    )
                    if (thumbnailBytes != null && thumbnailBytes.isNotEmpty()) {
                        try {
                            writeFileAtomically(
                                targetFile = thumbFile,
                                bytes = AesGcmCrypto.seal(thumbnailBytes, keyCopy),
                                syncToDisk = false,
                            )
                        } catch (_: Exception) {
                        }
                    }
                    val blurredBytes = thumbnailBytes?.let { thumb ->
                        imageProcessor.blurToJpeg(
                            imageData = thumb,
                            maxDimension = BLURRED_THUMBNAIL_DIMENSION,
                            blurRadius = BLURRED_THUMBNAIL_RADIUS,
                        )
                    }
                    if (blurredBytes != null && blurredBytes.isNotEmpty()) {
                        try {
                            writeFileAtomically(
                                targetFile = blurFile,
                                bytes = AesGcmCrypto.seal(blurredBytes, keyCopy),
                                syncToDisk = false,
                            )
                        } catch (_: Exception) {
                        }
                        blurredBitmap = decodeBitmapOnAndroid(blurredBytes)
                    }
                    val resultBitmap = blurredBitmap
                    blurredBitmap = null
                    WriteEvidenceOutcome(
                        masterKeyCopy = keyCopy.copyOf(),
                        destinationFile = destinationFile,
                        thumbFile = thumbFile,
                        blurFile = blurFile,
                        blurredBytes = blurredBytes,
                        blurredBitmap = resultBitmap,
                        sha256Hex = sealResult.sha256Hex,
                    )
                } catch (error: Throwable) {
                    blurredBitmap?.recycle()
                    deleteFilesBestEffort(destinationFile, thumbFile, blurFile)
                    throw error
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
            }

            return commitWrittenEvidence(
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
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        if (data.isEmpty()) {
            throw VaultError.UnsupportedMedia
        }
        val cleanWho = sanitizeScalarField(who, MAX_WHO_SCALARS)
        val cleanPlatform = sanitizeScalarField(platform, MAX_PLATFORM_SCALARS)
        val cleanNote = sanitizeScalarField(occurredNote, MAX_OCCURRED_NOTE_SCALARS)

        if (isSensitiveUnder18) {
            val sha256Hex = resolveOrComputeSha256(data, precomputedSha256)
            if (!_isUnlocked.value) {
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

        val effectiveBytes: ByteArray
        val effectiveMime: String
        val cleanPrecomputedSha256: String?
        if (isImage && requestedMime !in ALLOWED_ORIGINAL_IMAGE_MIME_TYPES) {
            val transcoded = withContext(defaultDispatcher) {
                imageProcessor.transcodeToJpeg(data, MAX_LOCAL_VAULT_BYTES)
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

        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }

        val itemId = UUID.randomUUID().toString()
        val relativePath = "$ITEMS_SUBDIR/$itemId.enc"
        val cleanFilename = sanitizedFilename(filename, itemId, effectiveMime)
        val videoExt = cleanFilename.substringAfterLast('.', "")
        val epochAtStart = unlockEpoch.get()

        val writeOutcome = withContext(ioDispatcher) {
            ensureVaultDirectories(vaultRootDir)
            val destinationFile = resolvedFile(relativePath)
            val thumbFile = resolvedFile(thumbnailRelativePath(itemId))
            val blurFile = resolvedFile(blurredThumbnailRelativePath(itemId))
            val keyCopy = acquireMasterKeyCopy(allowCreate = true)
            var blurredBitmap: Bitmap? = null
            try {
                val sealResult = AesGcmCrypto.sealToFile(
                    input = ByteArrayInputStream(effectiveBytes),
                    key = keyCopy,
                    destination = destinationFile,
                    syncToDisk = true,
                )
                val finalSha256 = cleanPrecomputedSha256 ?: sealResult.sha256Hex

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
                            bytes = AesGcmCrypto.seal(thumbnailBytes, keyCopy),
                            syncToDisk = false,
                        )
                    } catch (_: Exception) {
                    }
                }

                if (blurredBytes != null && blurredBytes.isNotEmpty()) {
                    try {
                        writeFileAtomically(
                            targetFile = blurFile,
                            bytes = AesGcmCrypto.seal(blurredBytes, keyCopy),
                            syncToDisk = false,
                        )
                    } catch (_: Exception) {
                    }
                }

                val resultBitmap = blurredBitmap
                blurredBitmap = null
                WriteEvidenceOutcome(
                    masterKeyCopy = keyCopy.copyOf(),
                    destinationFile = destinationFile,
                    thumbFile = thumbFile,
                    blurFile = blurFile,
                    blurredBytes = blurredBytes,
                    blurredBitmap = resultBitmap,
                    sha256Hex = finalSha256,
                )
            } catch (error: Throwable) {
                blurredBitmap?.recycle()
                deleteFilesBestEffort(destinationFile, thumbFile, blurFile)
                throw error
            } finally {
                Arrays.fill(keyCopy, 0.toByte())
            }
        }

        return commitWrittenEvidence(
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
        try {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                withContext(ioDispatcher) {
                    deleteFilesBestEffort(
                        writeOutcome.destinationFile,
                        writeOutcome.thumbFile,
                        writeOutcome.blurFile,
                    )
                }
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
            )

            manifestMutationMutex.withLock {
                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                    withContext(ioDispatcher) {
                        deleteFilesBestEffort(
                            writeOutcome.destinationFile,
                            writeOutcome.thumbFile,
                            writeOutcome.blurFile,
                        )
                    }
                    throw VaultError.Locked
                }
                val updatedItems = listOf(createdItem) + _items.value
                var manifestPersisted = false
                try {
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
                } catch (error: Throwable) {
                    if (!manifestPersisted) {
                        withContext(ioDispatcher) {
                            deleteFilesBestEffort(
                                writeOutcome.destinationFile,
                                writeOutcome.thumbFile,
                                writeOutcome.blurFile,
                            )
                        }
                    }
                    throw error
                }
            }

            writeOutcome.blurredBytes?.let { blurred ->
                val blurKey = blurredThumbnailCacheKey(itemId, PERSISTED_THUMBNAIL_DIMENSION)
                cachedBlurredBitmap = mediaCache.put(blurKey, itemId, blurred, writeOutcome.blurredBitmap)
            }

            return AddEvidenceResult.Saved(createdItem)
        } finally {
            if (!cachedBlurredBitmap) {
                writeOutcome.blurredBitmap?.recycle()
            }
            Arrays.fill(writeOutcome.masterKeyCopy, 0.toByte())
        }
    }

    suspend fun decryptedData(item: VaultItem): ByteArray {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        val epochAtStart = unlockEpoch.get()
        val plaintext = withContext(ioDispatcher) {
            val targetFile = resolvedFile(item.encryptedRelPath)
            val keyCopy = acquireMasterKeyCopy(allowCreate = false)
            try {
                if (!targetFile.exists()) {
                    throw FileNotFoundException("Không tìm thấy tệp bằng chứng trên thiết bị.")
                }
                val encrypted = targetFile.readBytes()
                decryptPayload(encrypted, keyCopy)
            } finally {
                Arrays.fill(keyCopy, 0.toByte())
            }
        }
        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
            Arrays.fill(plaintext, 0.toByte())
            throw VaultError.Locked
        }
        return plaintext
    }

    suspend fun updateItemMetadata(
        id: String,
        who: String,
        platform: String,
        occurredNote: String,
    ): VaultItem {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        val epochAtStart = unlockEpoch.get()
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
                val keyCopy = acquireMasterKeyCopy(allowCreate = false)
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
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        val epochAtStart = unlockEpoch.get()

        manifestMutationMutex.withLock {
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                throw VaultError.Locked
            }
            val remaining = _items.value.filterNot { entry -> entry.id == item.id }
            val hasDataAfterDelete = withContext(ioDispatcher) {
                val targetFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull()
                val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
                val blurFile = runCatching { resolvedFile(blurredThumbnailRelativePath(item.id)) }.getOrNull()
                val keyCopy = acquireMasterKeyCopy(allowCreate = false)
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
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        if (!item.isVideo) {
            throw VaultError.UnsupportedMedia
        }
        val epochAtStart = unlockEpoch.get()
        val rawExtension = item.filename.substringAfterLast('.', "")
        val safeExtension = sanitizedVideoExtension(rawExtension)
        val playbackFile = File(tempDir, "keben-vplay-${UUID.randomUUID()}.$safeExtension")
        try {
            withContext(ioDispatcher) {
                val activeContext = currentCoroutineContext()
                val sourceFile = resolvedFile(item.encryptedRelPath)
                if (!sourceFile.exists()) {
                    throw FileNotFoundException("Không tìm thấy tệp bằng chứng trên thiết bị.")
                }
                if (!tempDir.exists()) {
                    tempDir.mkdirs()
                }
                val keyCopy = acquireMasterKeyCopy(allowCreate = false)
                try {
                    try {
                        AesGcmCrypto.openToFile(
                            source = sourceFile,
                            key = keyCopy,
                            destination = playbackFile,
                            syncToDisk = false,
                        )
                    } catch (_: KeystoreCorruptionException) {
                        throw VaultError.CorruptedData
                    }
                    if (!activeContext.isActive) {
                        deleteFilesBestEffort(playbackFile)
                        throw CancellationException()
                    }
                    if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                        deleteFilesBestEffort(playbackFile)
                        throw VaultError.Locked
                    }
                } catch (error: Throwable) {
                    deleteFilesBestEffort(playbackFile)
                    throw error
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
            }
            if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(playbackFile)
                }
                throw VaultError.Locked
            }
            return playbackFile
        } catch (cancellation: CancellationException) {
            withContext(NonCancellable + ioDispatcher) {
                deleteFilesBestEffort(playbackFile)
            }
            throw cancellation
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
                            val keyCopy = acquireMasterKeyCopy(allowCreate = false)
                            try {
                                decodeSemaphore.withPermit {
                                    if (usePersistedThumb && thumbFile != null && thumbFile.exists()) {
                                        val decryptedThumb = runCatching {
                                            decryptPayload(thumbFile.readBytes(), keyCopy)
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
                                    if (item.isVideo) {
                                        extractVideoPosterFromEncryptedFile(
                                            encryptedVideoFile = mediaFile,
                                            masterKey = keyCopy,
                                            fileExtension = videoExt,
                                            maxDimension = maxDimension,
                                        )
                                    } else {
                                        val decryptedMedia = decryptPayload(mediaFile.readBytes(), keyCopy)
                                        try {
                                            imageProcessor.downscaleToJpeg(decryptedMedia, maxDimension)
                                        } finally {
                                            Arrays.fill(decryptedMedia, 0.toByte())
                                        }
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
                                val keyCopy = acquireMasterKeyCopy(allowCreate = false)
                                val persistedBytes = try {
                                    runCatching {
                                        decryptPayload(blurFile.readBytes(), keyCopy)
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
                                val keyCopy = runCatching { acquireMasterKeyCopy(allowCreate = false) }.getOrNull()
                                if (keyCopy != null) {
                                    try {
                                        writeFileAtomically(
                                            targetFile = blurFile,
                                            bytes = AesGcmCrypto.seal(blurred, keyCopy),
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

    suspend fun exportPackagePdfData(items: List<VaultItem>): ExportedPdfData {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        require(items.isNotEmpty()) { "Chưa có bằng chứng nào để xuất PDF." }

        val epochAtStart = unlockEpoch.get()
        val exportInstant = Instant.ofEpochMilli(wallClockMillis())
        val uniqueSuffix = UUID.randomUUID().toString().take(8).lowercase(Locale.ROOT)
        val filename = "KeBen-BangChung-${VaultPdfExporter.formatFilenameSlug(exportInstant)}-$uniqueSuffix.pdf"

        val exported = pdfExportSemaphore.withPermit {
            withContext(ioDispatcher) {
                val keyCopy = acquireMasterKeyCopy(allowCreate = false)
                try {
                    val digest = MessageDigest.getInstance("SHA-256")
                    val byteOutput = ByteArrayOutputStream(PDF_STREAM_BUFFER_BYTES)
                    DigestOutputStream(byteOutput, digest).use { digestStream ->
                        pdfExporter.exportPdfToStream(
                            items = items,
                            exportInstant = exportInstant,
                            imageProvider = { item ->
                                if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                                    throw VaultError.Locked
                                }
                                prepareSinglePdfImage(item, keyCopy)
                            },
                            outputStream = digestStream,
                        )
                    }
                    if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                        throw VaultError.Locked
                    }
                    ExportedPdfData(
                        data = byteOutput.toByteArray(),
                        sha256 = toHexString(digest.digest()),
                        filename = filename,
                    )
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
            }
        }
        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
            throw VaultError.Locked
        }
        return exported
    }

    suspend fun writeShareablePdfFile(items: List<VaultItem>): File {
        if (!_isUnlocked.value) {
            throw VaultError.Locked
        }
        require(items.isNotEmpty()) { "Chưa có bằng chứng nào để xuất PDF." }

        val epochAtStart = unlockEpoch.get()
        val exportInstant = Instant.ofEpochMilli(wallClockMillis())
        val uniqueSuffix = UUID.randomUUID().toString().take(8).lowercase(Locale.ROOT)
        val filename = "KeBen-BangChung-${VaultPdfExporter.formatFilenameSlug(exportInstant)}-$uniqueSuffix.pdf"
        val outputFile = File(tempDir, filename)

        try {
            pdfExportSemaphore.withPermit {
                withContext(ioDispatcher) {
                    val activeContext = currentCoroutineContext()
                    performTemporaryCleanup(
                        directory = tempDir,
                        olderThanMillis = STALE_PDF_CLEANUP_AGE_MS,
                        includeMediaTemps = false,
                        nowMillis = wallClockMillis(),
                    )
                    if (!activeContext.isActive) {
                        throw CancellationException()
                    }
                    if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                        throw VaultError.Locked
                    }
                    if (!tempDir.exists() && !tempDir.mkdirs() && !tempDir.isDirectory) {
                        throw IOException("Failed to create temp directory for shareable PDF")
                    }
                    val stagingFile = File(tempDir, "$filename.${UUID.randomUUID()}.tmp")
                    val keyCopy = acquireMasterKeyCopy(allowCreate = false)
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
                                    prepareSinglePdfImage(item, keyCopy)
                                },
                                outputStream = bufferedOutput,
                            )
                            bufferedOutput.flush()
                        }
                        if (!activeContext.isActive) {
                            throw CancellationException()
                        }
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            throw VaultError.Locked
                        }
                        moveAtomically(stagingFile, outputFile)
                        moved = true
                        if (!activeContext.isActive) {
                            deleteFilesBestEffort(outputFile)
                            throw CancellationException()
                        }
                        if (!_isUnlocked.value || unlockEpoch.get() != epochAtStart) {
                            deleteFilesBestEffort(outputFile)
                            throw VaultError.Locked
                        }
                    } catch (error: Throwable) {
                        if (moved) {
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
                withContext(NonCancellable + ioDispatcher) {
                    deleteFilesBestEffort(outputFile)
                }
                throw VaultError.Locked
            }
            return outputFile
        } catch (cancellation: CancellationException) {
            withContext(NonCancellable + ioDispatcher) {
                deleteFilesBestEffort(outputFile)
            }
            throw cancellation
        }
    }

    internal fun prepareSinglePdfImage(
        item: VaultItem,
        masterKey: ByteArray,
    ): ByteArray? {
        if (item.isVideo) {
            val thumbFile = runCatching { resolvedFile(thumbnailRelativePath(item.id)) }.getOrNull()
            if (thumbFile != null && thumbFile.exists()) {
                val decryptedThumb = runCatching {
                    decryptPayload(thumbFile.readBytes(), masterKey)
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
                masterKey = masterKey,
                fileExtension = item.filename.substringAfterLast('.', ""),
                maxDimension = PERSISTED_VIDEO_POSTER_DIMENSION,
            )
        }

        val imageFile = runCatching { resolvedFile(item.encryptedRelPath) }.getOrNull() ?: return null
        if (!imageFile.exists()) {
            return null
        }
        val decryptedImage = runCatching {
            decryptPayload(imageFile.readBytes(), masterKey)
        }.getOrNull() ?: return null
        var prepared: ByteArray? = null
        return try {
            prepared = imageProcessor.preparePdfJpeg(
                imageData = decryptedImage,
                mimeType = item.mimeType,
                maxDimension = PDF_IMAGE_MAX_DIMENSION,
            )
            prepared
        } finally {
            if (prepared !== decryptedImage) {
                Arrays.fill(decryptedImage, 0.toByte())
            }
        }
    }

    private fun extractVideoPosterFromEncryptedFile(
        encryptedVideoFile: File,
        masterKey: ByteArray,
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
        return try {
            AesGcmCrypto.openToFile(
                source = encryptedVideoFile,
                key = masterKey,
                destination = tempVideoFile,
                syncToDisk = false,
            )
            imageProcessor.extractVideoPosterJpeg(tempVideoFile, maxDimension)
        } catch (_: Throwable) {
            null
        } finally {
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
        return try {
            writeFileAtomically(tempVideoFile, videoData, syncToDisk = false)
            imageProcessor.extractVideoPosterJpeg(tempVideoFile, maxDimension)
        } catch (_: Throwable) {
            null
        } finally {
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

    private suspend fun completeUnlock(expectedEpoch: Long) {
        manifestMutationMutex.withLock {
            if (unlockEpoch.get() != expectedEpoch) {
                throw VaultError.Locked
            }
            val outcome = withContext(ioDispatcher) {
                ensureVaultDirectories(vaultRootDir)
                val keyCopy = acquireMasterKeyCopy(allowCreate = true)
                try {
                    val loadedItems = loadManifest(vaultRootDir, keyCopy)
                    val sorted = sortVaultItemsDescending(loadedItems)
                    val existingData = hasExistingProtectedVaultData(vaultRootDir)
                    UnlockOutcome(
                        masterKeyCopy = keyCopy.copyOf(),
                        items = sorted,
                        hasExistingVaultData = existingData,
                    )
                } finally {
                    Arrays.fill(keyCopy, 0.toByte())
                }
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
        if (saltBytes.isEmpty() || expectedDigest.isEmpty() || record.iterations <= 0) {
            return null
        }
        return withContext(defaultDispatcher) {
            try {
                when (record.algorithm) {
                    PinHashAlgorithm.PBKDF2_SHA256 -> {
                        val candidate = Pbkdf2Crypto.derivePbkdf2Sha256(
                            pin = cleanPin,
                            salt = saltBytes,
                            iterations = record.iterations,
                        )
                        try {
                            DigestMatchResult(
                                matched = Pbkdf2Crypto.constantTimeEquals(candidate, expectedDigest),
                                needsUpgrade = false,
                            )
                        } finally {
                            Arrays.fill(candidate, 0.toByte())
                        }
                    }
                    PinHashAlgorithm.LEGACY_SHA256_LOOP, null -> {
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

    private fun loadPinRecordOrNull(account: String): StoredPinRecord? {
        return try {
            loadPinRecordStrict(account)
        } catch (_: Exception) {
            null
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

    private fun loadThrottleRecordOrNull(account: String): StoredPinThrottleRecord? {
        val raw = try {
            secureStore.loadItem(KEYSTORE_SERVICE, account)
        } catch (_: Exception) {
            return null
        } ?: return null
        return try {
            KeBenJson.decodeFromString(
                StoredPinThrottleRecord.serializer(),
                raw.toString(Charsets.UTF_8),
            )
        } catch (_: Exception) {
            null
        }
    }

    private fun ensureThrottleLoaded(account: String) {
        val isShared = account == sharedPasscodeThrottleAccount
        val alreadyLoaded = if (isShared) sharedPasscodeThrottleLoaded else pinThrottleLoaded
        if (alreadyLoaded) {
            return
        }
        val loaded = toCachedThrottleRecord(loadThrottleRecordOrNull(account))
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
            } else if (lockedUntilWallMs != null) {
                (lockedUntilWallMs - nowWallMs).coerceIn(0L, maxDurationMs)
            } else {
                0L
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

    private fun acquireMasterKeyCopy(allowCreate: Boolean): ByteArray {
        synchronized(stateLock) {
            cachedMasterKey?.let { existing ->
                return existing.copyOf()
            }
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
            return existingRaw
        }

        if (!allowCreate || File(vaultRootDir, MANIFEST_FILENAME).exists()) {
            throw VaultError.CorruptedData
        }

        val freshKey = AesGcmCrypto.generateRandomKey()
        try {
            secureStore.saveItem(freshKey, KEYSTORE_SERVICE, masterKeyAccount)
            return freshKey
        } catch (_: KeystoreLockedException) {
            Arrays.fill(freshKey, 0.toByte())
            throw VaultError.Locked
        } catch (_: Exception) {
            Arrays.fill(freshKey, 0.toByte())
            throw VaultError.CorruptedData
        }
    }

    private fun cacheMasterKeyIfUnlocked(keyCopy: ByteArray, expectedEpoch: Long) {
        synchronized(stateLock) {
            if (_isUnlocked.value && unlockEpoch.get() == expectedEpoch && cachedMasterKey == null) {
                cachedMasterKey = keyCopy.copyOf()
            }
        }
    }

    private fun loadManifest(directory: File, masterKey: ByteArray): List<VaultItem> {
        val manifestFile = File(directory, MANIFEST_FILENAME)
        if (!manifestFile.exists()) {
            return emptyList()
        }
        val encrypted = try {
            manifestFile.readBytes()
        } catch (_: IOException) {
            throw VaultError.CorruptedData
        }
        val plaintext = decryptPayload(encrypted, masterKey)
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
            AesGcmCrypto.seal(plaintext, masterKey)
        } finally {
            Arrays.fill(plaintext, 0.toByte())
        }
        writeFileAtomically(File(directory, MANIFEST_FILENAME), encrypted)
    }

    private fun decryptPayload(encrypted: ByteArray, masterKey: ByteArray): ByteArray {
        return try {
            AesGcmCrypto.open(encrypted, masterKey)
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
                    performTemporaryCleanup(
                        directory = tempDir,
                        olderThanMillis = olderThanMillis,
                        includeMediaTemps = includeMediaTemps,
                        nowMillis = nowMillis,
                    )
                    if (secondaryShareDir != null) {
                        performTemporaryCleanup(
                            directory = secondaryShareDir,
                            olderThanMillis = olderThanMillis,
                            includeMediaTemps = includeMediaTemps,
                            nowMillis = nowMillis,
                        )
                    }
                }
            }
        } else {
            performTemporaryCleanup(
                directory = tempDir,
                olderThanMillis = olderThanMillis,
                includeMediaTemps = includeMediaTemps,
                nowMillis = nowMillis,
            )
            if (secondaryShareDir != null) {
                performTemporaryCleanup(
                    directory = secondaryShareDir,
                    olderThanMillis = olderThanMillis,
                    includeMediaTemps = includeMediaTemps,
                    nowMillis = nowMillis,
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
        if (Build.VERSION.SDK_INT == 0 || bytes.isEmpty()) {
            return null
        }
        return try {
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
        } catch (_: Throwable) {
            null
        }
    }

    private data class CachedThrottleRecord(
        val record: StoredPinThrottleRecord,
        val lockedUntilWallMs: Long?,
    )

    private data class InitialProbeResult(
        val hasPin: Boolean,
        val hasSharedPasscode: Boolean,
        val hasExistingVaultData: Boolean,
        val biometricsAvailable: Boolean,
        val pinThrottle: CachedThrottleRecord?,
        val sharedPasscodeThrottle: CachedThrottleRecord?,
    )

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
        const val PERSISTED_THUMBNAIL_DIMENSION = 420
        const val PERSISTED_VIDEO_POSTER_DIMENSION = 960
        const val BLURRED_THUMBNAIL_DIMENSION = 64
        const val BLURRED_THUMBNAIL_RADIUS = 6
        const val THUMBNAIL_CACHE_MAX_ITEMS = 160
        const val THUMBNAIL_CACHE_MAX_BYTES = 32 * 1024 * 1024

        const val KEYSTORE_SERVICE = "com.keben.vault"
        const val MASTER_KEY_ACCOUNT_PREFIX = "vault.masterkey.v1"
        const val PIN_ACCOUNT_PREFIX = "vault.pin.v1"
        const val PIN_THROTTLE_ACCOUNT_PREFIX = "vault.pin.throttle.v1"
        const val SHARED_PASSCODE_ACCOUNT_PREFIX = "vault.sharedpasscode.v1"
        const val SHARED_PASSCODE_THROTTLE_ACCOUNT_PREFIX = "vault.sharedpasscode.throttle.v1"

        private const val MANIFEST_FILENAME = "manifest.enc"
        private const val ITEMS_SUBDIR = "items"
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

        private val hexDigits = charArrayOf(
            '0', '1', '2', '3', '4', '5', '6', '7',
            '8', '9', 'a', 'b', 'c', 'd', 'e', 'f',
        )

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
            val safe = buildString(trimmed.length) {
                for (character in trimmed) {
                    val isSafe = character in 'a'..'z' ||
                        character in 'A'..'Z' ||
                        character in '0'..'9' ||
                        character == '_' ||
                        character == '-'
                    append(if (isSafe) character else '_')
                }
            }
            return safe.ifEmpty { null }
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
            return "$ITEMS_SUBDIR/$itemId.thumb.enc"
        }

        private fun blurredThumbnailRelativePath(itemId: String): String {
            return "$ITEMS_SUBDIR/$itemId.blur.enc"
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
            val itemsDir = File(directory, ITEMS_SUBDIR)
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
            val itemsDir = File(directory, ITEMS_SUBDIR)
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

        private fun performTemporaryCleanup(
            directory: File,
            olderThanMillis: Long,
            includeMediaTemps: Boolean,
            nowMillis: Long,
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
                val name = file.name
                val isExportedPdf = name.startsWith("KeBen-BangChung-") && name.endsWith(".pdf")
                val isVideoPlaybackTemp = includeMediaTemps && name.startsWith("keben-vplay-")
                val isMediaTemp = includeMediaTemps && (
                    name.startsWith("keben-vthumb-") || name.startsWith("keben-picked-")
                )
                if (!isExportedPdf && !isVideoPlaybackTemp && !isMediaTemp) {
                    continue
                }
                if (olderThanMillis > 0L && !isVideoPlaybackTemp) {
                    val modifiedMillis = file.lastModified()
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

        private fun toHexString(bytes: ByteArray): String {
            val chars = CharArray(bytes.size * 2)
            for (index in bytes.indices) {
                val unsignedByte = bytes[index].toInt() and 0xFF
                chars[index * 2] = hexDigits[unsignedByte ushr 4]
                chars[index * 2 + 1] = hexDigits[unsignedByte and 0x0F]
            }
            return String(chars)
        }
    }
}
