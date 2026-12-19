package com.keben.app.features.friends

import android.graphics.Bitmap
import android.util.LruCache
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.core.graphics.createBitmap
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.WriterException
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import java.nio.ByteBuffer
import java.util.Arrays
import java.util.EnumMap

object QrCodeGenerator {
    const val DEFAULT_SIZE_PX: Int = 512
    const val QUIET_ZONE_MODULES: Int = 4

    private const val CACHE_MAX_SIZE_KB: Int = 2048
    private const val MIN_SIZE_PX: Int = 64
    private const val MAX_SIZE_PX: Int = 2048
    private const val BYTES_PER_RGB_565_PIXEL: Int = 2
    private const val DARK_MODULE_COLOR: Int = 0xFF000000.toInt()
    private const val LIGHT_MODULE_COLOR: Int = 0xFFFFFFFF.toInt()
    private const val DARK_RGB_565_BYTE: Byte = 0x00
    private const val LIGHT_RGB_565_BYTE: Byte = 0xFF.toByte()

    private data class CachedQrImage(
        val image: ImageBitmap,
        val sizeKb: Int,
    )

    private val imageCache = object : LruCache<String, CachedQrImage>(CACHE_MAX_SIZE_KB) {
        override fun sizeOf(key: String, value: CachedQrImage): Int = value.sizeKb
    }

    fun generate(
        payload: String,
        sizePx: Int = DEFAULT_SIZE_PX,
    ): ImageBitmap? {
        val trimmedPayload = payload.trim()
        if (trimmedPayload.isEmpty()) {
            return null
        }
        val clampedSizePx = sizePx.coerceIn(MIN_SIZE_PX, MAX_SIZE_PX)
        val cacheKey = "$trimmedPayload|$clampedSizePx"
        imageCache.get(cacheKey)?.let { cached ->
            return cached.image
        }

        val rendered = renderQrImageBitmap(
            payload = trimmedPayload,
            sizePx = clampedSizePx,
        ) ?: return null
        if (rendered.sizeKb <= CACHE_MAX_SIZE_KB) {
            imageCache.put(cacheKey, rendered)
        }
        return rendered.image
    }

    fun clearCache() {
        imageCache.evictAll()
    }

    private fun renderQrImageBitmap(
        payload: String,
        sizePx: Int,
    ): CachedQrImage? {
        val hints = EnumMap<EncodeHintType, Any>(EncodeHintType::class.java).apply {
            put(EncodeHintType.ERROR_CORRECTION, ErrorCorrectionLevel.M)
            put(EncodeHintType.MARGIN, QUIET_ZONE_MODULES)
            put(EncodeHintType.CHARACTER_SET, Charsets.UTF_8.name())
        }
        val matrix = try {
            QRCodeWriter().encode(
                payload,
                BarcodeFormat.QR_CODE,
                sizePx,
                sizePx,
                hints,
            )
        } catch (_: WriterException) {
            return null
        } catch (_: IllegalArgumentException) {
            return null
        }

        val width = matrix.width
        val height = matrix.height
        if (width <= 0 || height <= 0) {
            return null
        }

        return try {
            val bitmap = createBitmap(width, height, Bitmap.Config.RGB_565)
            val expectedRowBytes = width * BYTES_PER_RGB_565_PIXEL
            val expectedByteCount = expectedRowBytes * height
            if (bitmap.rowBytes == expectedRowBytes && bitmap.byteCount == expectedByteCount) {
                val pixelBytes = ByteArray(expectedByteCount)
                Arrays.fill(pixelBytes, LIGHT_RGB_565_BYTE)
                for (row in 0 until height) {
                    val rowOffset = row * expectedRowBytes
                    for (column in 0 until width) {
                        if (matrix.get(column, row)) {
                            val pixelIndex = rowOffset + column * BYTES_PER_RGB_565_PIXEL
                            pixelBytes[pixelIndex] = DARK_RGB_565_BYTE
                            pixelBytes[pixelIndex + 1] = DARK_RGB_565_BYTE
                        }
                    }
                }
                bitmap.copyPixelsFromBuffer(ByteBuffer.wrap(pixelBytes))
            } else {
                val pixels = IntArray(width * height)
                for (row in 0 until height) {
                    val rowOffset = row * width
                    for (column in 0 until width) {
                        pixels[rowOffset + column] = if (matrix.get(column, row)) {
                            DARK_MODULE_COLOR
                        } else {
                            LIGHT_MODULE_COLOR
                        }
                    }
                }
                bitmap.setPixels(pixels, 0, width, 0, 0, width, height)
            }
            val allocationBytes = bitmap.allocationByteCount.coerceAtLeast(expectedByteCount)
            val sizeKb = ((allocationBytes + 1023) / 1024).coerceAtLeast(1)
            CachedQrImage(
                image = bitmap.asImageBitmap(),
                sizeKb = sizeKb,
            )
        } catch (_: OutOfMemoryError) {
            null
        } catch (_: IllegalArgumentException) {
            null
        }
    }
}
