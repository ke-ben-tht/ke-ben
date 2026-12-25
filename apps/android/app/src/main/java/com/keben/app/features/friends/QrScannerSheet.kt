package com.keben.app.features.friends

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.net.Uri
import android.os.SystemClock
import android.provider.Settings
import android.util.Size
import android.view.ViewGroup
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.Camera
import androidx.camera.core.CameraInfo
import androidx.camera.core.CameraSelector
import androidx.camera.core.CameraState
import androidx.camera.core.FocusMeteringAction
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.core.TorchState
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.Observer
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.LuminanceSource
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.GlobalHistogramBinarizer
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import com.keben.app.R
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.app.rememberIsActivityResumed
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.DeviceCapabilities
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.FriendCodeParser
import java.nio.ByteBuffer
import java.util.EnumMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val INVALID_QR_DEBOUNCE_MILLIS: Long = 2_500L
private const val LIVE_SCAN_RESUME_DELAY_MILLIS: Long = 650L
private const val SCAN_FEEDBACK_AUTO_DISMISS_MILLIS: Long = 3_200L
private const val LARGE_FONT_SCALE_THRESHOLD: Float = 1.3f
private const val MIN_VALID_RETICLE_PX: Float = 40f
private const val FAST_PHOTO_DECODE_DIMENSION: Int = 1200
private const val HIGH_PHOTO_DECODE_DIMENSION: Int = 2400
private const val CAMERA_ANALYSIS_TARGET_WIDTH: Int = 1280
private const val CAMERA_ANALYSIS_TARGET_HEIGHT: Int = 720
private val COMPACT_HEIGHT_THRESHOLD: Dp = 430.dp
private val RETICLE_CORNER_RADIUS: Dp = 24.dp
private val RETICLE_SCAN_MARGIN: Dp = 44.dp
private val FALLBACK_MAX_WIDTH: Dp = 460.dp
private val TORCH_ON_CONTAINER_COLOR: Color = Color(0xFFFFD659)
private val TORCH_ON_CONTENT_COLOR: Color = Color(0xFF1A1600)
private val TORCH_ON_BORDER_COLOR: Color = Color(0xFFFFE58F)

internal enum class CameraPermissionStatus {
    NOT_REQUESTED,
    REQUESTING,
    GRANTED,
    DENIED,
}

internal fun reconcileCameraPermissionOnResume(
    currentStatus: CameraPermissionStatus,
    hasPermission: Boolean,
): CameraPermissionStatus {
    return when {
        hasPermission -> CameraPermissionStatus.GRANTED
        currentStatus == CameraPermissionStatus.GRANTED ||
            currentStatus == CameraPermissionStatus.REQUESTING -> CameraPermissionStatus.DENIED
        else -> currentStatus
    }
}

internal class QrCameraInfoObserverBridge<Info : Any>(
    private val onAttach: (Info) -> Unit,
    private val onDetach: (Info) -> Unit,
    private val onNoCameraInfo: () -> Unit,
) {
    private var observedInfo: Info? = null

    val currentObservedInfo: Info?
        get() = observedInfo

    fun sync(currentInfo: Info?) {
        val existing = observedInfo
        if (currentInfo === existing) {
            return
        }
        if (existing != null) {
            onDetach(existing)
        }
        observedInfo = currentInfo
        if (currentInfo != null) {
            onAttach(currentInfo)
        } else {
            onNoCameraInfo()
        }
    }

    fun detach() {
        val existing = observedInfo ?: return
        observedInfo = null
        onDetach(existing)
    }
}

private sealed class PhotoQrDecodeOutcome {
    data class PayloadFound(val rawPayload: String) : PhotoQrDecodeOutcome()
    data object NoQrFound : PhotoQrDecodeOutcome()
    data object ReadFailed : PhotoQrDecodeOutcome()
}

private data class PhotoScanPass(
    val validPayload: String?,
    val firstInvalidPayload: String?,
)

internal data class YuvCropRegion(
    val left: Int,
    val top: Int,
    val width: Int,
    val height: Int,
)

internal fun buildQrDecodeHints(): Map<DecodeHintType, Any> {
    val hints = EnumMap<DecodeHintType, Any>(DecodeHintType::class.java)
    hints[DecodeHintType.POSSIBLE_FORMATS] = listOf(BarcodeFormat.QR_CODE)
    hints[DecodeHintType.CHARACTER_SET] = "UTF-8"
    hints[DecodeHintType.TRY_HARDER] = true
    return hints
}

internal fun decodeQrFromLuminanceSource(
    reader: QRCodeReader,
    hints: Map<DecodeHintType, Any>,
    source: LuminanceSource,
    tryInverted: Boolean = false,
): String? {
    val hybridResult = try {
        reader.decode(BinaryBitmap(HybridBinarizer(source)), hints)?.text?.trim()
    } catch (_: ReaderException) {
        null
    } finally {
        reader.reset()
    }
    if (!hybridResult.isNullOrEmpty()) {
        return hybridResult
    }

    val histogramResult = try {
        reader.decode(BinaryBitmap(GlobalHistogramBinarizer(source)), hints)?.text?.trim()
    } catch (_: ReaderException) {
        null
    } finally {
        reader.reset()
    }
    if (!histogramResult.isNullOrEmpty()) {
        return histogramResult
    }

    if (tryInverted) {
        val invertedSource = source.invert()
        val invertedHybridResult = try {
            reader.decode(BinaryBitmap(HybridBinarizer(invertedSource)), hints)?.text?.trim()
        } catch (_: ReaderException) {
            null
        } finally {
            reader.reset()
        }
        if (!invertedHybridResult.isNullOrEmpty()) {
            return invertedHybridResult
        }

        val invertedHistogramResult = try {
            reader.decode(BinaryBitmap(GlobalHistogramBinarizer(invertedSource)), hints)?.text?.trim()
        } catch (_: ReaderException) {
            null
        } finally {
            reader.reset()
        }
        if (!invertedHistogramResult.isNullOrEmpty()) {
            return invertedHistogramResult
        }
    }
    return null
}

internal fun unpackYuvLuminancePlane(
    buffer: ByteBuffer,
    width: Int,
    height: Int,
    rowStride: Int,
    pixelStride: Int,
    scratch: ByteArray,
): ByteArray? {
    if (width <= 0 || height <= 0 || rowStride < width || pixelStride <= 0) {
        return null
    }
    val requiredSizeLong = width.toLong() * height.toLong()
    if (requiredSizeLong <= 0L || requiredSizeLong > Int.MAX_VALUE.toLong()) {
        return null
    }
    val requiredSize = requiredSizeLong.toInt()
    val output = if (scratch.size >= requiredSize) scratch else ByteArray(requiredSize)
    val duplicate = buffer.duplicate()
    duplicate.rewind()
    val remaining = duplicate.remaining()
    if (pixelStride == 1 && rowStride == width) {
        if (remaining < requiredSize) {
            return null
        }
        duplicate.get(output, 0, requiredSize)
        return output
    }
    if (pixelStride == 1) {
        var destinationOffset = 0
        for (row in 0 until height) {
            val rowStartLong = row.toLong() * rowStride.toLong()
            if (rowStartLong + width.toLong() > remaining.toLong()) {
                return null
            }
            duplicate.position(rowStartLong.toInt())
            duplicate.get(output, destinationOffset, width)
            destinationOffset += width
        }
        return output
    }
    var destinationOffset = 0
    for (row in 0 until height) {
        val rowStartLong = row.toLong() * rowStride.toLong()
        for (column in 0 until width) {
            val sourceIndexLong = rowStartLong + column.toLong() * pixelStride.toLong()
            if (sourceIndexLong < 0L || sourceIndexLong >= remaining.toLong()) {
                return null
            }
            output[destinationOffset] = duplicate.get(sourceIndexLong.toInt())
            destinationOffset += 1
        }
    }
    return output
}

private class ZxingQrImageAnalyzer(
    private val isDisposed: () -> Boolean,
    private val canAcceptLiveScan: () -> Boolean,
    private val reticleRoiProvider: () -> Rect?,
    private val previewBoundsProvider: () -> Rect?,
    private val onPayloadDetected: (String) -> Unit,
    private val minAnalyzeIntervalMs: Long = MIN_LIVE_ANALYZE_INTERVAL_MS,
) : ImageAnalysis.Analyzer {
    private val reader = QRCodeReader()
    private val hints = buildQrDecodeHints()
    private var luminanceScratch: ByteArray = ByteArray(0)
    private var frameCounter: Int = 0
    private var lastAnalyzedAtElapsedMs: Long = Long.MIN_VALUE

    override fun analyze(imageProxy: ImageProxy) {
        try {
            if (isDisposed() || !canAcceptLiveScan()) {
                return
            }
            val nowElapsedMs = SystemClock.elapsedRealtime()
            if (
                lastAnalyzedAtElapsedMs != Long.MIN_VALUE &&
                nowElapsedMs - lastAnalyzedAtElapsedMs < minAnalyzeIntervalMs
            ) {
                return
            }
            val width = imageProxy.width
            val height = imageProxy.height
            if (width <= 0 || height <= 0 || imageProxy.planes.isEmpty()) {
                return
            }
            lastAnalyzedAtElapsedMs = nowElapsedMs
            val yPlane = imageProxy.planes[0]
            val yPlaneBytes = unpackYuvLuminancePlane(
                buffer = yPlane.buffer,
                width = width,
                height = height,
                rowStride = yPlane.rowStride,
                pixelStride = yPlane.pixelStride,
                scratch = luminanceScratch,
            ) ?: return
            if (yPlaneBytes !== luminanceScratch) {
                luminanceScratch = yPlaneBytes
            }
            val crop = computeCenterReticleCrop(
                imageWidth = width,
                imageHeight = height,
                rotationDegrees = imageProxy.imageInfo.rotationDegrees,
                roiRect = reticleRoiProvider(),
                previewBounds = previewBoundsProvider(),
            )
            val cadencePhase = frameCounter and 3
            frameCounter = (frameCounter + 1) and 0x7FFFFFFF

            val resolvedPayload = if (crop != null) {
                when (cadencePhase) {
                    0 -> {
                        val croppedSource = PlanarYUVLuminanceSource(
                            yPlaneBytes,
                            width,
                            height,
                            crop.left,
                            crop.top,
                            crop.width,
                            crop.height,
                            false,
                        )
                        decodeQrFromLuminanceSource(
                            reader = reader,
                            hints = hints,
                            source = croppedSource,
                            tryInverted = false,
                        )
                    }

                    1 -> {
                        val croppedSource = PlanarYUVLuminanceSource(
                            yPlaneBytes,
                            width,
                            height,
                            crop.left,
                            crop.top,
                            crop.width,
                            crop.height,
                            false,
                        )
                        decodeQrFromLuminanceSource(
                            reader = reader,
                            hints = hints,
                            source = croppedSource.invert(),
                            tryInverted = false,
                        )
                    }

                    2 -> {
                        val fullSource = PlanarYUVLuminanceSource(
                            yPlaneBytes,
                            width,
                            height,
                            0,
                            0,
                            width,
                            height,
                            false,
                        )
                        decodeQrFromLuminanceSource(
                            reader = reader,
                            hints = hints,
                            source = fullSource,
                            tryInverted = false,
                        )
                    }

                    else -> {
                        val croppedSource = PlanarYUVLuminanceSource(
                            yPlaneBytes,
                            width,
                            height,
                            crop.left,
                            crop.top,
                            crop.width,
                            crop.height,
                            false,
                        )
                        decodeQrFromLuminanceSource(
                            reader = reader,
                            hints = hints,
                            source = croppedSource,
                            tryInverted = false,
                        ) ?: run {
                            val fullSource = PlanarYUVLuminanceSource(
                                yPlaneBytes,
                                width,
                                height,
                                0,
                                0,
                                width,
                                height,
                                false,
                            )
                            decodeQrFromLuminanceSource(
                                reader = reader,
                                hints = hints,
                                source = fullSource.invert(),
                                tryInverted = false,
                            )
                        }
                    }
                }
            } else {
                val fullSource = PlanarYUVLuminanceSource(
                    yPlaneBytes,
                    width,
                    height,
                    0,
                    0,
                    width,
                    height,
                    false,
                )
                val targetSource = if ((cadencePhase and 1) == 1) fullSource.invert() else fullSource
                decodeQrFromLuminanceSource(
                    reader = reader,
                    hints = hints,
                    source = targetSource,
                    tryInverted = false,
                )
            }
            if (!resolvedPayload.isNullOrBlank()) {
                onPayloadDetected(resolvedPayload)
            }
        } catch (_: Exception) {
        } finally {
            imageProxy.close()
        }
    }

    companion object {
        private const val MIN_LIVE_ANALYZE_INTERVAL_MS: Long = 80L
    }
}

internal fun computeCenterReticleCrop(
    imageWidth: Int,
    imageHeight: Int,
    rotationDegrees: Int,
    roiRect: Rect?,
    previewBounds: Rect?,
): YuvCropRegion? {
    if (imageWidth < 64 || imageHeight < 64) {
        return null
    }
    if (
        roiRect != null &&
        previewBounds != null &&
        previewBounds.width > 0f &&
        previewBounds.height > 0f
    ) {
        val normalizedRotation = ((rotationDegrees % 360) + 360) % 360
        val uprightWidth = if (normalizedRotation == 90 || normalizedRotation == 270) {
            imageHeight.toFloat()
        } else {
            imageWidth.toFloat()
        }
        val uprightHeight = if (normalizedRotation == 90 || normalizedRotation == 270) {
            imageWidth.toFloat()
        } else {
            imageHeight.toFloat()
        }
        val sensorAspect = uprightWidth / uprightHeight
        val previewAspect = previewBounds.width / previewBounds.height

        val visibleFractionX: Float
        val visibleFractionY: Float
        if (sensorAspect > previewAspect) {
            visibleFractionX = (previewAspect / sensorAspect).coerceIn(0.01f, 1f)
            visibleFractionY = 1f
        } else {
            visibleFractionX = 1f
            visibleFractionY = (sensorAspect / previewAspect).coerceIn(0.01f, 1f)
        }
        val visibleOffsetX = (1f - visibleFractionX) * 0.5f
        val visibleOffsetY = (1f - visibleFractionY) * 0.5f

        val previewNormLeft = (roiRect.left / previewBounds.width).coerceIn(0f, 1f)
        val previewNormTop = (roiRect.top / previewBounds.height).coerceIn(0f, 1f)
        val previewNormRight = (roiRect.right / previewBounds.width).coerceIn(0f, 1f)
        val previewNormBottom = (roiRect.bottom / previewBounds.height).coerceIn(0f, 1f)

        val normLeft = (visibleOffsetX + previewNormLeft * visibleFractionX).coerceIn(0f, 1f)
        val normTop = (visibleOffsetY + previewNormTop * visibleFractionY).coerceIn(0f, 1f)
        val normRight = (visibleOffsetX + previewNormRight * visibleFractionX).coerceIn(0f, 1f)
        val normBottom = (visibleOffsetY + previewNormBottom * visibleFractionY).coerceIn(0f, 1f)

        val sensorLeftNorm: Float
        val sensorTopNorm: Float
        val sensorRightNorm: Float
        val sensorBottomNorm: Float
        when (normalizedRotation) {
            90 -> {
                sensorLeftNorm = normTop
                sensorTopNorm = 1f - normRight
                sensorRightNorm = normBottom
                sensorBottomNorm = 1f - normLeft
            }
            180 -> {
                sensorLeftNorm = 1f - normRight
                sensorTopNorm = 1f - normBottom
                sensorRightNorm = 1f - normLeft
                sensorBottomNorm = 1f - normTop
            }
            270 -> {
                sensorLeftNorm = 1f - normBottom
                sensorTopNorm = normLeft
                sensorRightNorm = 1f - normTop
                sensorBottomNorm = normRight
            }
            else -> {
                sensorLeftNorm = normLeft
                sensorTopNorm = normTop
                sensorRightNorm = normRight
                sensorBottomNorm = normBottom
            }
        }

        val left = (sensorLeftNorm * imageWidth).roundToInt().coerceIn(0, imageWidth - 1)
        val top = (sensorTopNorm * imageHeight).roundToInt().coerceIn(0, imageHeight - 1)
        val right = (sensorRightNorm * imageWidth).roundToInt().coerceIn(left + 1, imageWidth)
        val bottom = (sensorBottomNorm * imageHeight).roundToInt().coerceIn(top + 1, imageHeight)
        val cropWidth = right - left
        val cropHeight = bottom - top
        if (cropWidth >= 64 && cropHeight >= 64 && (cropWidth < imageWidth || cropHeight < imageHeight)) {
            return YuvCropRegion(left = left, top = top, width = cropWidth, height = cropHeight)
        }
    }

    val squareSide = (min(imageWidth, imageHeight) * 0.72f).roundToInt()
        .coerceIn(64, min(imageWidth, imageHeight))
    if (squareSide >= imageWidth && squareSide >= imageHeight) {
        return null
    }
    val left = ((imageWidth - squareSide) / 2).coerceAtLeast(0)
    val top = ((imageHeight - squareSide) / 2).coerceAtLeast(0)
    return YuvCropRegion(left = left, top = top, width = squareSide, height = squareSide)
}

@Composable
fun QrScannerSheet(
    onScannedCode: (String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val density = LocalDensity.current
    val view = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()
    val reduceMotion = LocalReduceMotion.current

    val currentOnScannedCode by rememberUpdatedState(onScannedCode)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val hasCameraHardware = remember(context) {
        DeviceCapabilities.supportsQrScanning(context)
    }
    val isActivityResumed = rememberIsActivityResumed(lifecycleOwner = lifecycleOwner)

    var permissionStatus by remember(hasCameraHardware) {
        val initial = when {
            !hasCameraHardware -> CameraPermissionStatus.DENIED
            hasCameraPermission(context) -> CameraPermissionStatus.GRANTED
            else -> CameraPermissionStatus.NOT_REQUESTED
        }
        mutableStateOf(initial)
    }
    var cameraError by remember { mutableStateOf<String?>(null) }
    var cameraInterruptionMessage by remember { mutableStateOf<String?>(null) }
    var scanFeedbackMessage by remember { mutableStateOf<String?>(null) }
    var scanFeedbackNonce by remember { mutableIntStateOf(0) }
    var reticleBoundsInRoot by remember { mutableStateOf<Rect?>(null) }
    var previewBoundsInRoot by remember { mutableStateOf<Rect?>(null) }
    var isReadingPhoto by remember { mutableStateOf(false) }
    var showsPhotoPicker by remember { mutableStateOf(false) }
    var hasCompletedScan by remember { mutableStateOf(false) }
    var isLiveScanPaused by remember { mutableStateOf(false) }
    var hasTorch by remember { mutableStateOf(false) }
    var isTorchEnabled by remember { mutableStateOf(false) }
    var requestedTorchEnabled by remember { mutableStateOf(false) }
    var torchRequestNonce by remember { mutableIntStateOf(0) }
    var lastInvalidPayload by remember { mutableStateOf<String?>(null) }
    var lastInvalidFeedbackElapsedMs by remember { mutableLongStateOf(Long.MIN_VALUE) }
    var resumeCooldownJob by remember { mutableStateOf<Job?>(null) }
    var photoDecodeJob by remember { mutableStateOf<Job?>(null) }

    val isShowingCamera = hasCameraHardware &&
        permissionStatus == CameraPermissionStatus.GRANTED &&
        cameraError == null
    val shouldRunCamera = isShowingCamera &&
        isActivityResumed &&
        !hasCompletedScan &&
        !showsPhotoPicker &&
        !isReadingPhoto
    val canAcceptLiveScan = shouldRunCamera && !isLiveScanPaused && cameraInterruptionMessage == null
    val reticleMarginPx = remember(density) { with(density) { RETICLE_SCAN_MARGIN.toPx() } }
    val reticleRoiInPreview = remember(reticleBoundsInRoot, previewBoundsInRoot, reticleMarginPx) {
        computeReticleRoiInPreview(
            reticleBoundsInRoot = reticleBoundsInRoot,
            previewBoundsInRoot = previewBoundsInRoot,
            marginPx = reticleMarginPx,
        )
    }

    fun showScanFeedback(message: String) {
        scanFeedbackMessage = message
        scanFeedbackNonce += 1
    }

    fun handleDetectedPayload(rawPayload: String, fromPhoto: Boolean) {
        if (hasCompletedScan) {
            return
        }
        val parsedFriendCode = FriendCodeParser.parseQrPayload(rawPayload)
        if (parsedFriendCode == null) {
            val normalizedInvalid = rawPayload.trim()
            val nowElapsedMs = SystemClock.elapsedRealtime()
            val isDebouncedDuplicate = !fromPhoto &&
                normalizedInvalid == lastInvalidPayload &&
                lastInvalidFeedbackElapsedMs != Long.MIN_VALUE &&
                (nowElapsedMs - lastInvalidFeedbackElapsedMs) < INVALID_QR_DEBOUNCE_MILLIS

            if (!isDebouncedDuplicate) {
                lastInvalidPayload = normalizedInvalid
                lastInvalidFeedbackElapsedMs = nowElapsedMs
                AppHaptics.warning(view)
                showScanFeedback(
                    if (fromPhoto) {
                        "Ảnh này không chứa mã QR kết bạn Kề Bên hợp lệ."
                    } else {
                        "Mã QR này không phải mã kết bạn Kề Bên."
                    },
                )
            }

            if (!fromPhoto) {
                isLiveScanPaused = true
                resumeCooldownJob?.cancel()
                resumeCooldownJob = coroutineScope.launch {
                    delay(LIVE_SCAN_RESUME_DELAY_MILLIS)
                    if (!hasCompletedScan) {
                        isLiveScanPaused = false
                    }
                }
            }
            return
        }

        hasCompletedScan = true
        requestedTorchEnabled = false
        isTorchEnabled = false
        lastInvalidPayload = null
        lastInvalidFeedbackElapsedMs = Long.MIN_VALUE
        resumeCooldownJob?.cancel()
        resumeCooldownJob = null
        AppHaptics.success(view)
        currentOnScannedCode(parsedFriendCode)
        currentOnDismiss()
    }

    fun startDecodePickedPhoto(uri: Uri) {
        if (hasCompletedScan || isReadingPhoto) {
            return
        }
        photoDecodeJob?.cancel()
        isReadingPhoto = true
        scanFeedbackMessage = null
        photoDecodeJob = coroutineScope.launch {
            try {
                val outcome = decodeQrFromPhotoUri(
                    context = context,
                    uri = uri,
                )
                when (outcome) {
                    is PhotoQrDecodeOutcome.PayloadFound -> {
                        handleDetectedPayload(rawPayload = outcome.rawPayload, fromPhoto = true)
                    }

                    PhotoQrDecodeOutcome.NoQrFound -> {
                        AppHaptics.warning(view)
                        showScanFeedback("Không tìm thấy mã QR trong ảnh đã chọn.")
                    }

                    PhotoQrDecodeOutcome.ReadFailed -> {
                        AppHaptics.warning(view)
                        showScanFeedback("Không thể đọc ảnh đã chọn. Vui lòng thử ảnh khác.")
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
                AppHaptics.warning(view)
                showScanFeedback("Không thể đọc ảnh đã chọn. Vui lòng thử ảnh khác.")
            } finally {
                isReadingPhoto = false
                photoDecodeJob = null
            }
        }
    }

    val cameraPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        permissionStatus = if (granted) {
            cameraError = null
            CameraPermissionStatus.GRANTED
        } else {
            CameraPermissionStatus.DENIED
        }
    }

    val photoPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickVisualMedia(),
    ) { uri ->
        showsPhotoPicker = false
        if (uri != null) {
            startDecodePickedPhoto(uri)
        }
    }

    fun launchPhotoPicker() {
        if (isReadingPhoto || hasCompletedScan) {
            return
        }
        showsPhotoPicker = true
        requestedTorchEnabled = false
        try {
            photoPickerLauncher.launch(
                PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly),
            )
        } catch (_: ActivityNotFoundException) {
            showsPhotoPicker = false
            showScanFeedback("Không thể mở thư viện ảnh trên thiết bị này.")
        } catch (_: SecurityException) {
            showsPhotoPicker = false
            showScanFeedback("Không thể mở thư viện ảnh trên thiết bị này.")
        }
    }

    LaunchedEffect(hasCameraHardware) {
        if (hasCameraHardware && permissionStatus == CameraPermissionStatus.NOT_REQUESTED) {
            permissionStatus = CameraPermissionStatus.REQUESTING
            cameraPermissionLauncher.launch(Manifest.permission.CAMERA)
        }
    }

    LaunchedEffect(shouldRunCamera) {
        if (!shouldRunCamera && requestedTorchEnabled) {
            requestedTorchEnabled = false
        }
    }

    LaunchedEffect(isShowingCamera) {
        if (!isShowingCamera) {
            reticleBoundsInRoot = null
            previewBoundsInRoot = null
        }
    }

    LaunchedEffect(scanFeedbackMessage, scanFeedbackNonce) {
        val activeMessage = scanFeedbackMessage ?: return@LaunchedEffect
        delay(SCAN_FEEDBACK_AUTO_DISMISS_MILLIS)
        if (scanFeedbackMessage == activeMessage) {
            scanFeedbackMessage = null
        }
    }

    DisposableEffect(lifecycleOwner, hasCameraHardware) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                if (showsPhotoPicker) {
                    showsPhotoPicker = false
                }
                if (hasCameraHardware) {
                    val granted = hasCameraPermission(context)
                    val reconciled = reconcileCameraPermissionOnResume(
                        currentStatus = permissionStatus,
                        hasPermission = granted,
                    )
                    permissionStatus = reconciled
                    if (reconciled == CameraPermissionStatus.GRANTED && cameraError != null) {
                        cameraError = null
                    }
                }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            resumeCooldownJob?.cancel()
            resumeCooldownJob = null
            photoDecodeJob?.cancel()
            photoDecodeJob = null
        }
    }

    Dialog(
        onDismissRequest = { currentOnDismiss() },
        properties = DialogProperties(
            dismissOnBackPress = true,
            dismissOnClickOutside = false,
            securePolicy = SecureFlagPolicy.SecureOn,
            usePlatformDefaultWidth = false,
            decorFitsSystemWindows = false,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        val colors = KeBenTheme.colors
        val backgroundColor = if (isShowingCamera) Color.Black else colors.surfaceBackground

        Box(
            modifier = modifier
                .fillMaxSize()
                .background(backgroundColor),
        ) {
            if (isShowingCamera) {
                QrCameraScannerSurface(
                    isRunning = shouldRunCamera,
                    canAcceptLiveScan = canAcceptLiveScan,
                    requestedTorchEnabled = requestedTorchEnabled && shouldRunCamera,
                    torchRequestNonce = torchRequestNonce,
                    reticleRoiInPreview = reticleRoiInPreview,
                    previewBoundsInRoot = previewBoundsInRoot,
                    onPreviewBoundsChanged = { bounds ->
                        if (previewBoundsInRoot != bounds) {
                            previewBoundsInRoot = bounds
                        }
                    },
                    onPayloadDetected = { rawPayload ->
                        handleDetectedPayload(rawPayload = rawPayload, fromPhoto = false)
                    },
                    onCameraError = { message ->
                        requestedTorchEnabled = false
                        isTorchEnabled = false
                        cameraInterruptionMessage = null
                        cameraError = message
                    },
                    onTorchAvailabilityChanged = { available ->
                        hasTorch = available
                        if (!available) {
                            requestedTorchEnabled = false
                            isTorchEnabled = false
                        }
                    },
                    onTorchStateChanged = { enabled ->
                        isTorchEnabled = enabled
                        if (!enabled && requestedTorchEnabled && !shouldRunCamera) {
                            requestedTorchEnabled = false
                        }
                    },
                    onInterruptionChanged = { message ->
                        cameraInterruptionMessage = message
                        if (message != null) {
                            requestedTorchEnabled = false
                        }
                    },
                    onTapFocusStarted = {
                        AppHaptics.lightImpact(view)
                    },
                    modifier = Modifier.fillMaxSize(),
                )

                QrScannerCameraOverlay(
                    statusMessage = cameraInterruptionMessage ?: scanFeedbackMessage,
                    isReadingPhoto = isReadingPhoto,
                    isBusy = isReadingPhoto || hasCompletedScan,
                    reduceMotion = reduceMotion,
                    onReticleBoundsChanged = { bounds ->
                        if (reticleBoundsInRoot != bounds) {
                            reticleBoundsInRoot = bounds
                        }
                    },
                    onPickPhoto = ::launchPhotoPicker,
                    modifier = Modifier
                        .fillMaxSize()
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(top = 56.dp),
                )
            } else {
                QrScannerFallbackContent(
                    hasCameraHardware = hasCameraHardware,
                    permissionStatus = permissionStatus,
                    cameraError = cameraError,
                    scanFeedbackMessage = scanFeedbackMessage,
                    isReadingPhoto = isReadingPhoto,
                    isBusy = isReadingPhoto || hasCompletedScan,
                    onOpenSettings = { openAppSystemSettings(context) },
                    onRetryCamera = {
                        cameraError = null
                        cameraInterruptionMessage = null
                    },
                    onPickPhoto = ::launchPhotoPicker,
                    modifier = Modifier
                        .fillMaxSize()
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(top = 56.dp),
                )
            }

            QrScannerTopBar(
                isOverCamera = isShowingCamera,
                showTorchButton = isShowingCamera && hasTorch,
                isTorchEnabled = isTorchEnabled,
                isTorchActionEnabled = shouldRunCamera && cameraInterruptionMessage == null,
                onClose = { currentOnDismiss() },
                onToggleTorch = {
                    val nextEnabled = !isTorchEnabled
                    AppHaptics.selection(view)
                    requestedTorchEnabled = nextEnabled
                    torchRequestNonce += 1
                },
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Top + WindowInsetsSides.Horizontal,
                        ),
                    ),
            )
        }
    }
}

@Composable
private fun QrScannerTopBar(
    isOverCamera: Boolean,
    showTorchButton: Boolean,
    isTorchEnabled: Boolean,
    isTorchActionEnabled: Boolean,
    onClose: () -> Unit,
    onToggleTorch: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val foregroundColor = if (isOverCamera) Color.White else colors.textPrimary
    val disabledForegroundColor = if (isOverCamera) {
        Color.White.copy(alpha = 0.45f)
    } else {
        colors.textTertiary
    }

    Row(
        modifier = modifier
            .padding(horizontal = 8.dp, vertical = 4.dp)
            .defaultMinSize(minHeight = AppLayout.minTouchTarget),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(
            onClick = onClose,
            modifier = Modifier.size(AppLayout.minTouchTarget),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_close),
                contentDescription = "Đóng",
                tint = foregroundColor,
                modifier = Modifier.size(20.dp),
            )
        }

        Text(
            text = "Quét mã QR",
            style = typography.action,
            color = foregroundColor,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier
                .weight(1f)
                .semantics { heading() },
        )

        if (showTorchButton) {
            val reduceMotion = LocalReduceMotion.current
            val torchLabel = if (isTorchEnabled) "Tắt đèn pin" else "Bật đèn pin"
            val torchStateLabel = if (isTorchEnabled) "Đang bật" else "Đang tắt"
            val targetBackgroundColor = when {
                !isTorchActionEnabled -> Color.Black.copy(alpha = 0.28f)
                isTorchEnabled -> TORCH_ON_CONTAINER_COLOR
                else -> Color.Black.copy(alpha = 0.48f)
            }
            val targetIconColor = when {
                !isTorchActionEnabled -> disabledForegroundColor
                isTorchEnabled -> TORCH_ON_CONTENT_COLOR
                else -> foregroundColor
            }
            val targetBorderColor = when {
                !isTorchActionEnabled -> Color.White.copy(alpha = 0.14f)
                isTorchEnabled -> TORCH_ON_BORDER_COLOR
                else -> Color.White.copy(alpha = 0.28f)
            }
            val torchBackgroundColorState = animateColorAsState(
                targetValue = targetBackgroundColor,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "qrTorchBackground",
            )
            val torchIconColorState = animateColorAsState(
                targetValue = targetIconColor,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "qrTorchIconTint",
            )
            val torchBorderColorState = animateColorAsState(
                targetValue = targetBorderColor,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "qrTorchBorder",
            )
            val flashlightPainter = painterResource(id = R.drawable.ic_keben_flashlight)
            IconButton(
                onClick = onToggleTorch,
                enabled = isTorchActionEnabled,
                modifier = Modifier
                    .size(AppLayout.minTouchTarget)
                    .semantics {
                        contentDescription = torchLabel
                        stateDescription = torchStateLabel
                    },
            ) {
                Box(
                    modifier = Modifier
                        .size(40.dp)
                        .drawBehind {
                            val strokeWidthPx = 1.dp.toPx()
                            val radius = (size.minDimension - strokeWidthPx) * 0.5f
                            drawCircle(color = torchBackgroundColorState.value)
                            drawCircle(
                                color = torchBorderColorState.value,
                                radius = radius,
                                style = Stroke(width = strokeWidthPx),
                            )
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .size(20.dp)
                            .drawBehind {
                                with(flashlightPainter) {
                                    draw(
                                        size = size,
                                        colorFilter = ColorFilter.tint(torchIconColorState.value),
                                    )
                                }
                            },
                    )
                }
            }
        } else {
            Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
        }
    }
}

@Composable
private fun QrCameraScannerSurface(
    isRunning: Boolean,
    canAcceptLiveScan: Boolean,
    requestedTorchEnabled: Boolean,
    torchRequestNonce: Int,
    reticleRoiInPreview: Rect?,
    previewBoundsInRoot: Rect?,
    onPreviewBoundsChanged: (Rect) -> Unit,
    onPayloadDetected: (String) -> Unit,
    onCameraError: (String) -> Unit,
    onTorchAvailabilityChanged: (Boolean) -> Unit,
    onTorchStateChanged: (Boolean) -> Unit,
    onInterruptionChanged: (String?) -> Unit,
    onTapFocusStarted: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current

    val currentCanAcceptLiveScanState = rememberUpdatedState(canAcceptLiveScan)
    val currentReticleRoiState = rememberUpdatedState(reticleRoiInPreview)
    val currentPreviewBoundsState = rememberUpdatedState(previewBoundsInRoot)
    val currentOnPreviewBoundsChanged by rememberUpdatedState(onPreviewBoundsChanged)
    val currentOnPayloadDetectedState = rememberUpdatedState(onPayloadDetected)
    val currentOnCameraError by rememberUpdatedState(onCameraError)
    val currentOnTorchAvailabilityChanged by rememberUpdatedState(onTorchAvailabilityChanged)
    val currentOnTorchStateChanged by rememberUpdatedState(onTorchStateChanged)
    val currentOnInterruptionChanged by rememberUpdatedState(onInterruptionChanged)
    val currentOnTapFocusStarted by rememberUpdatedState(onTapFocusStarted)

    val mainExecutor = remember(context) { ContextCompat.getMainExecutor(context) }
    val previewViewRef = remember(context) { mutableStateOf<PreviewView?>(null) }
    val cameraProviderRef = remember(context) { mutableStateOf<ProcessCameraProvider?>(null) }
    val boundCameraRef = remember(context) { mutableStateOf<Camera?>(null) }
    val activeAnalysisRef = remember(context) { mutableStateOf<ImageAnalysis?>(null) }
    val analyzerExecutor = remember(context, lifecycleOwner) {
        Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "keben-qr-analyzer").apply {
                isDaemon = true
            }
        }
    }
    val isDisposedRef = remember(context, lifecycleOwner) { AtomicBoolean(false) }
    val qrAnalyzer = remember(mainExecutor, isDisposedRef) {
        ZxingQrImageAnalyzer(
            isDisposed = { isDisposedRef.get() },
            canAcceptLiveScan = { currentCanAcceptLiveScanState.value },
            reticleRoiProvider = { currentReticleRoiState.value },
            previewBoundsProvider = { currentPreviewBoundsState.value },
            onPayloadDetected = { detectedPayload ->
                mainExecutor.execute {
                    if (!isDisposedRef.get() && currentCanAcceptLiveScanState.value) {
                        currentOnPayloadDetectedState.value(detectedPayload)
                    }
                }
            },
        )
    }

    val torchStateObserver = remember(isDisposedRef) {
        Observer<Int> { state ->
            if (!isDisposedRef.get()) {
                currentOnTorchStateChanged(state == TorchState.ON)
            }
        }
    }

    val cameraStateObserver = remember(isDisposedRef) {
        Observer<CameraState> { cameraState ->
            if (isDisposedRef.get()) {
                return@Observer
            }
            val stateError = cameraState.error
            if (stateError != null) {
                when (stateError.code) {
                    CameraState.ERROR_CAMERA_IN_USE,
                    CameraState.ERROR_MAX_CAMERAS_IN_USE -> {
                        currentOnInterruptionChanged(
                            "Camera đang được ứng dụng hoặc cuộc gọi khác sử dụng.",
                        )
                    }

                    CameraState.ERROR_CAMERA_DISABLED -> {
                        currentOnCameraError("Camera đang bị giới hạn trên thiết bị này.")
                    }

                    CameraState.ERROR_CAMERA_FATAL_ERROR,
                    CameraState.ERROR_STREAM_CONFIG,
                    CameraState.ERROR_CAMERA_REMOVED -> {
                        currentOnCameraError("Camera gặp sự cố tạm thời. Vui lòng thử lại.")
                    }

                    else -> {
                        currentOnInterruptionChanged("Camera đang tạm dừng do tác vụ khác.")
                    }
                }
            } else if (cameraState.type == CameraState.Type.OPEN) {
                currentOnInterruptionChanged(null)
                val info = boundCameraRef.value?.cameraInfo
                currentOnTorchAvailabilityChanged(info?.hasFlashUnit() == true)
            }
        }
    }

    val cameraInfoObserverBridge = remember(lifecycleOwner, cameraStateObserver, torchStateObserver) {
        QrCameraInfoObserverBridge<CameraInfo>(
            onAttach = { info ->
                currentOnTorchAvailabilityChanged(info.hasFlashUnit())
                info.cameraState.observe(lifecycleOwner, cameraStateObserver)
                info.torchState.observe(lifecycleOwner, torchStateObserver)
            },
            onDetach = { info ->
                info.cameraState.removeObserver(cameraStateObserver)
                info.torchState.removeObserver(torchStateObserver)
            },
            onNoCameraInfo = {
                currentOnTorchAvailabilityChanged(false)
                currentOnTorchStateChanged(false)
            },
        )
    }

    fun unbindActiveCamera() {
        cameraInfoObserverBridge.detach()
        val activeCamera = boundCameraRef.value
        boundCameraRef.value = null
        runCatching { activeCamera?.cameraControl?.enableTorch(false) }
        val activeAnalysis = activeAnalysisRef.value
        activeAnalysisRef.value = null
        runCatching { activeAnalysis?.clearAnalyzer() }
        runCatching { cameraProviderRef.value?.unbindAll() }
    }

    LaunchedEffect(boundCameraRef.value, requestedTorchEnabled, isRunning, torchRequestNonce) {
        val activeCamera = boundCameraRef.value ?: return@LaunchedEffect
        val targetEnabled = requestedTorchEnabled && isRunning
        runCatching {
            activeCamera.cameraControl.enableTorch(targetEnabled)
        }
    }

    DisposableEffect(context, lifecycleOwner, analyzerExecutor, isDisposedRef) {
        isDisposedRef.set(false)
        val providerFuture = ProcessCameraProvider.getInstance(context)
        providerFuture.addListener(
            {
                if (isDisposedRef.get()) {
                    return@addListener
                }
                try {
                    cameraProviderRef.value = providerFuture.get()
                } catch (_: Exception) {
                    currentOnCameraError("Không thể khởi động camera lúc này.")
                }
            },
            mainExecutor,
        )

        onDispose {
            isDisposedRef.set(true)
            unbindActiveCamera()
            cameraProviderRef.value = null
            runCatching { analyzerExecutor.shutdown() }
        }
    }

    val activeProvider = cameraProviderRef.value
    val activePreviewView = previewViewRef.value
    DisposableEffect(
        activeProvider,
        activePreviewView,
        lifecycleOwner,
        isRunning,
        qrAnalyzer,
        analyzerExecutor,
        isDisposedRef,
        cameraInfoObserverBridge,
    ) {
        if (isRunning && !isDisposedRef.get() && activeProvider != null && activePreviewView != null) {
            try {
                val selectedCamera = when {
                    activeProvider.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA) -> {
                        CameraSelector.DEFAULT_BACK_CAMERA
                    }

                    activeProvider.hasCamera(CameraSelector.DEFAULT_FRONT_CAMERA) -> {
                        CameraSelector.DEFAULT_FRONT_CAMERA
                    }

                    else -> null
                }
                if (selectedCamera == null) {
                    currentOnCameraError("Thiết bị này không có camera để quét mã QR.")
                } else {
                    val resolutionSelector = ResolutionSelector.Builder()
                        .setResolutionStrategy(
                            ResolutionStrategy(
                                Size(CAMERA_ANALYSIS_TARGET_WIDTH, CAMERA_ANALYSIS_TARGET_HEIGHT),
                                ResolutionStrategy.FALLBACK_RULE_CLOSEST_HIGHER_THEN_LOWER,
                            ),
                        )
                        .build()
                    val previewUseCase = Preview.Builder()
                        .setResolutionSelector(resolutionSelector)
                        .build()
                        .apply {
                            surfaceProvider = activePreviewView.surfaceProvider
                        }
                    val imageAnalysis = ImageAnalysis.Builder()
                        .setResolutionSelector(resolutionSelector)
                        .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                        .setOutputImageFormat(ImageAnalysis.OUTPUT_IMAGE_FORMAT_YUV_420_888)
                        .build()
                        .apply {
                            setAnalyzer(analyzerExecutor, qrAnalyzer)
                        }
                    activeProvider.unbindAll()
                    val camera = activeProvider.bindToLifecycle(
                        lifecycleOwner,
                        selectedCamera,
                        previewUseCase,
                        imageAnalysis,
                    )
                    activeAnalysisRef.value = imageAnalysis
                    boundCameraRef.value = camera
                    cameraInfoObserverBridge.sync(camera.cameraInfo)
                }
            } catch (_: Exception) {
                unbindActiveCamera()
                currentOnCameraError("Không thể mở camera lúc này.")
            }
        } else {
            unbindActiveCamera()
        }
        onDispose {
            unbindActiveCamera()
        }
    }

    AndroidView(
        factory = { viewContext ->
            PreviewView(viewContext).apply {
                layoutParams = ViewGroup.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.MATCH_PARENT,
                )
                implementationMode = PreviewView.ImplementationMode.COMPATIBLE
                scaleType = PreviewView.ScaleType.FILL_CENTER
                previewViewRef.value = this
            }
        },
        update = { previewView ->
            if (previewViewRef.value !== previewView) {
                previewViewRef.value = previewView
            }
        },
        onRelease = { previewView ->
            if (previewViewRef.value === previewView) {
                previewViewRef.value = null
            }
        },
        modifier = modifier
            .pointerInput(Unit) {
                detectTapGestures { offset ->
                    val camera = boundCameraRef.value ?: return@detectTapGestures
                    val previewView = previewViewRef.value ?: return@detectTapGestures
                    runCatching {
                        val meteringPoint = previewView.meteringPointFactory.createPoint(
                            offset.x,
                            offset.y,
                        )
                        val action = FocusMeteringAction.Builder(meteringPoint).build()
                        camera.cameraControl.startFocusAndMetering(action)
                        currentOnTapFocusStarted()
                    }
                }
            }
            .onGloballyPositioned { coordinates ->
                currentOnPreviewBoundsChanged(coordinates.boundsInRoot())
            }
            .clearAndSetSemantics {
                contentDescription = "Camera đang quét mã QR kết bạn"
            },
    )
}

@Composable
private fun QrScannerCameraOverlay(
    statusMessage: String?,
    isReadingPhoto: Boolean,
    isBusy: Boolean,
    reduceMotion: Boolean,
    onReticleBoundsChanged: (Rect) -> Unit,
    onPickPhoto: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isLargeFontScale = LocalDensity.current.fontScale >= LARGE_FONT_SCALE_THRESHOLD

    BoxWithConstraints(modifier = modifier) {
        val isCompactHeight = maxHeight < COMPACT_HEIGHT_THRESHOLD

        if (isCompactHeight) {
            val maxReticle = if (isLargeFontScale) 160.dp else 200.dp
            val minReticle = if (isLargeFontScale) 104.dp else 120.dp
            val reticleSize = minOf(
                maxReticle,
                maxOf(minReticle, minOf(maxHeight - 36.dp, maxWidth * 0.38f)),
            )

            Row(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(horizontal = AppLayout.pageHorizontal, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(20.dp, Alignment.CenterHorizontally),
            ) {
                QrViewfinderReticle(
                    size = reticleSize,
                    onReticleBoundsChanged = onReticleBoundsChanged,
                )

                BoxWithConstraints(
                    modifier = Modifier
                        .weight(1f, fill = false)
                        .widthIn(max = 320.dp)
                        .fillMaxHeight(),
                ) {
                    val panelHeight = maxHeight
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState()),
                        contentAlignment = Alignment.TopCenter,
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = panelHeight),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
                        ) {
                            QrScannerInstructionPill(
                                text = "Đưa mã QR kết bạn vào khung hình",
                                horizontalPadding = 14.dp,
                                verticalPadding = 8.dp,
                            )

                            QrScannerStatusBanner(
                                statusMessage = statusMessage,
                                reduceMotion = reduceMotion,
                                tint = colors.statusWarning,
                                cardBackground = colors.cardBackground,
                            )

                            QrPhotoPickerButton(
                                overCamera = true,
                                isPrimaryFallback = false,
                                isReadingPhoto = isReadingPhoto,
                                enabled = !isBusy,
                                onClick = onPickPhoto,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }
            }
        } else {
            val maxReticle = if (isLargeFontScale) 184.dp else 240.dp
            val minReticle = if (isLargeFontScale) 124.dp else 160.dp
            val heightFactor = if (isLargeFontScale) 0.30f else 0.42f
            val reticleSize = minOf(
                maxReticle,
                maxOf(minReticle, minOf(maxWidth - 64.dp, maxHeight * heightFactor)),
            )
            val topReticleGap = if (isLargeFontScale) {
                12.dp
            } else {
                (maxHeight * 0.14f).coerceIn(16.dp, 96.dp)
            }

            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(horizontal = AppLayout.pageHorizontal),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Spacer(modifier = Modifier.height(topReticleGap))

                QrViewfinderReticle(
                    size = reticleSize,
                    onReticleBoundsChanged = onReticleBoundsChanged,
                )

                Spacer(modifier = Modifier.height(16.dp))

                BoxWithConstraints(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth(),
                ) {
                    val lowerViewportHeight = maxHeight
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState()),
                        contentAlignment = Alignment.TopCenter,
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = lowerViewportHeight),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                QrScannerInstructionPill(
                                    text = "Đưa mã QR kết bạn vào khung hình",
                                    horizontalPadding = 16.dp,
                                    verticalPadding = 10.dp,
                                )

                                Text(
                                    text = "Chạm vào khung hình để lấy nét",
                                    style = typography.caption,
                                    color = Color.White.copy(alpha = 0.78f),
                                    textAlign = TextAlign.Center,
                                )

                                QrScannerStatusBanner(
                                    statusMessage = statusMessage,
                                    reduceMotion = reduceMotion,
                                    tint = colors.statusWarning,
                                    cardBackground = colors.cardBackground,
                                )
                            }

                            QrPhotoPickerButton(
                                overCamera = true,
                                isPrimaryFallback = false,
                                isReadingPhoto = isReadingPhoto,
                                enabled = !isBusy,
                                onClick = onPickPhoto,
                                modifier = Modifier
                                    .widthIn(max = FALLBACK_MAX_WIDTH)
                                    .fillMaxWidth()
                                    .padding(top = 12.dp, bottom = 24.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun QrViewfinderReticle(
    size: Dp,
    onReticleBoundsChanged: (Rect) -> Unit,
    modifier: Modifier = Modifier,
) {
    val shape = RoundedCornerShape(RETICLE_CORNER_RADIUS)
    Box(
        modifier = modifier
            .size(size)
            .onGloballyPositioned { coordinates ->
                onReticleBoundsChanged(coordinates.boundsInRoot())
            }
            .clip(shape)
            .background(Color.Black.copy(alpha = 0.06f), shape)
            .border(BorderStroke(3.dp, Color.White.copy(alpha = 0.92f)), shape)
            .clearAndSetSemantics { hideFromAccessibility() },
    )
}

@Composable
private fun QrScannerInstructionPill(
    text: String,
    horizontalPadding: Dp,
    verticalPadding: Dp,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography
    Box(
        modifier = modifier
            .clip(CircleShape)
            .background(Color.Black.copy(alpha = 0.58f), CircleShape)
            .padding(horizontal = horizontalPadding, vertical = verticalPadding),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = typography.detailSemibold,
            color = Color.White,
            textAlign = TextAlign.Center,
        )
    }
}

@Composable
private fun QrScannerStatusBanner(
    statusMessage: String?,
    reduceMotion: Boolean,
    tint: Color,
    cardBackground: Color,
    modifier: Modifier = Modifier,
) {
    val enter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween())
    }
    val exit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween())
    }

    AnimatedVisibility(
        visible = !statusMessage.isNullOrBlank(),
        enter = enter,
        exit = exit,
        modifier = modifier,
    ) {
        val visibleText = statusMessage.orEmpty()
        Surface(
            shape = RoundedCornerShape(16.dp),
            color = cardBackground,
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
            modifier = Modifier.semantics {
                liveRegion = LiveRegionMode.Polite
            },
        ) {
            NoticeBanner(
                message = visibleText,
                tint = tint,
                iconRes = R.drawable.ic_keben_warning,
            )
        }
    }
}

@Composable
private fun QrScannerFallbackContent(
    hasCameraHardware: Boolean,
    permissionStatus: CameraPermissionStatus,
    cameraError: String?,
    scanFeedbackMessage: String?,
    isReadingPhoto: Boolean,
    isBusy: Boolean,
    onOpenSettings: () -> Unit,
    onRetryCamera: () -> Unit,
    onPickPhoto: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    val iconRes = when {
        !hasCameraHardware || cameraError != null -> R.drawable.ic_keben_camera
        permissionStatus == CameraPermissionStatus.DENIED -> R.drawable.ic_keben_camera
        else -> R.drawable.ic_keben_qr
    }
    val title = when {
        !hasCameraHardware || cameraError != null -> "Không thể dùng camera"
        permissionStatus == CameraPermissionStatus.DENIED -> "Chưa cấp quyền camera"
        else -> "Chuẩn bị camera quét QR"
    }
    val description = when {
        !hasCameraHardware -> {
            "Thiết bị này không có camera để quét mã QR. Bạn vẫn có thể chọn ảnh chứa mã QR từ thư viện."
        }

        cameraError != null -> {
            "$cameraError Bạn vẫn có thể chọn ảnh chứa mã QR từ thư viện."
        }

        permissionStatus == CameraPermissionStatus.DENIED -> {
            "Bật quyền Camera trong Cài đặt thiết bị để quét trực tiếp, hoặc chọn ảnh có mã QR từ thư viện."
        }

        else -> {
            "Cho phép truy cập camera để quét mã QR kết bạn ngay trong ứng dụng."
        }
    }

    Box(
        modifier = modifier.verticalScroll(rememberScrollState()),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = FALLBACK_MAX_WIDTH)
                .fillMaxWidth()
                .padding(horizontal = AppLayout.pageHorizontal, vertical = 24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(18.dp),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(64.dp)
                        .clip(RoundedCornerShape(18.dp))
                        .background(colors.accent.copy(alpha = 0.12f), RoundedCornerShape(18.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        painter = painterResource(id = iconRes),
                        contentDescription = null,
                        tint = colors.accentText,
                        modifier = Modifier.size(30.dp),
                    )
                }

                Text(
                    text = title,
                    style = typography.title3,
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.semantics { heading() },
                )

                Text(
                    text = description,
                    style = typography.detail,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
            }

            when {
                hasCameraHardware && permissionStatus == CameraPermissionStatus.DENIED -> {
                    ProminentCapsuleButton(
                        text = "Mở Cài đặt thiết bị",
                        onClick = onOpenSettings,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                hasCameraHardware &&
                    cameraError != null &&
                    permissionStatus == CameraPermissionStatus.GRANTED -> {
                    ProminentCapsuleButton(
                        text = "Thử lại camera",
                        onClick = onRetryCamera,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_refresh),
                                contentDescription = null,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                    )
                }

                permissionStatus == CameraPermissionStatus.REQUESTING -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(18.dp),
                            strokeWidth = 2.dp,
                            color = colors.accentText,
                        )
                        Text(
                            text = "Đang xin quyền camera…",
                            style = typography.detail,
                            color = colors.textSecondary,
                        )
                    }
                }
            }

            if (!scanFeedbackMessage.isNullOrBlank()) {
                NoticeBanner(
                    message = scanFeedbackMessage,
                    tint = colors.statusWarning,
                    iconRes = R.drawable.ic_keben_warning,
                    modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Polite
                    },
                )
            }

            QrPhotoPickerButton(
                overCamera = false,
                isPrimaryFallback = !hasCameraHardware,
                isReadingPhoto = isReadingPhoto,
                enabled = !isBusy,
                onClick = onPickPhoto,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun QrPhotoPickerButton(
    overCamera: Boolean,
    isPrimaryFallback: Boolean,
    isReadingPhoto: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val label = if (isReadingPhoto) "Đang đọc mã QR từ ảnh…" else "Chọn ảnh có mã QR"

    if (isPrimaryFallback) {
        ProminentCapsuleButton(
            text = label,
            onClick = onClick,
            enabled = enabled,
            loading = isReadingPhoto,
            modifier = modifier,
            leadingIcon = {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_photo),
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
            },
        )
    } else {
        val containerColor = if (overCamera) {
            Color.Black.copy(alpha = 0.62f)
        } else {
            colors.accent.copy(alpha = 0.12f)
        }
        val contentColor = if (overCamera) Color.White else colors.accentText
        val border = if (overCamera) {
            BorderStroke(1.dp, Color.White.copy(alpha = 0.28f))
        } else {
            null
        }

        Button(
            onClick = onClick,
            enabled = enabled,
            shape = CircleShape,
            border = border,
            colors = ButtonDefaults.buttonColors(
                containerColor = containerColor,
                contentColor = contentColor,
                disabledContainerColor = containerColor.copy(alpha = 0.6f),
                disabledContentColor = contentColor.copy(alpha = 0.65f),
            ),
            elevation = ButtonDefaults.buttonElevation(
                defaultElevation = 0.dp,
                pressedElevation = 0.dp,
                focusedElevation = 0.dp,
                hoveredElevation = 0.dp,
                disabledElevation = 0.dp,
            ),
            contentPadding = PaddingValues(horizontal = 20.dp, vertical = 12.dp),
            modifier = modifier
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .semantics {
                    role = Role.Button
                    if (isReadingPhoto) {
                        stateDescription = "Đang đọc mã QR từ ảnh"
                    }
                },
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (isReadingPhoto) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        color = contentColor,
                        strokeWidth = 2.dp,
                    )
                } else {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_photo),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                }
                Text(
                    text = label,
                    style = typography.detailSemibold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

private fun computeReticleRoiInPreview(
    reticleBoundsInRoot: Rect?,
    previewBoundsInRoot: Rect?,
    marginPx: Float,
): Rect? {
    if (reticleBoundsInRoot == null || previewBoundsInRoot == null) {
        return null
    }
    val previewWidth = previewBoundsInRoot.width
    val previewHeight = previewBoundsInRoot.height
    if (
        previewWidth <= 0f ||
        previewHeight <= 0f ||
        reticleBoundsInRoot.width <= MIN_VALID_RETICLE_PX ||
        reticleBoundsInRoot.height <= MIN_VALID_RETICLE_PX
    ) {
        return null
    }
    val left = (reticleBoundsInRoot.left - previewBoundsInRoot.left - marginPx)
        .coerceIn(0f, previewWidth)
    val top = (reticleBoundsInRoot.top - previewBoundsInRoot.top - marginPx)
        .coerceIn(0f, previewHeight)
    val right = (reticleBoundsInRoot.right - previewBoundsInRoot.left + marginPx)
        .coerceIn(0f, previewWidth)
    val bottom = (reticleBoundsInRoot.bottom - previewBoundsInRoot.top + marginPx)
        .coerceIn(0f, previewHeight)
    if (right <= left || bottom <= top) {
        return null
    }
    return Rect(left = left, top = top, right = right, bottom = bottom)
}

private suspend fun decodeQrFromPhotoUri(
    context: Context,
    uri: Uri,
): PhotoQrDecodeOutcome = withContext(Dispatchers.IO) {
    val reader = QRCodeReader()
    val hints = buildQrDecodeHints()
    var fallbackInvalidPayload: String? = null
    var decodedAnyBitmap = false

    currentCoroutineContext().ensureActive()
    val fastBitmap = MediaBitmapSupport.decodeScaledBitmap(
        context = context,
        uri = uri,
        maxDimension = FAST_PHOTO_DECODE_DIMENSION,
    )?.bitmap
    var needsHigherResolutionPass = true
    if (fastBitmap != null) {
        decodedAnyBitmap = true
        needsHigherResolutionPass = max(fastBitmap.width, fastBitmap.height) >= FAST_PHOTO_DECODE_DIMENSION
        val fastPass = scanQrInBitmap(
            reader = reader,
            hints = hints,
            bitmap = fastBitmap,
        )
        if (fastPass.validPayload != null) {
            return@withContext PhotoQrDecodeOutcome.PayloadFound(fastPass.validPayload)
        }
        fallbackInvalidPayload = fastPass.firstInvalidPayload
    }

    if (needsHigherResolutionPass) {
        currentCoroutineContext().ensureActive()
        val highBitmap = MediaBitmapSupport.decodeScaledBitmap(
            context = context,
            uri = uri,
            maxDimension = HIGH_PHOTO_DECODE_DIMENSION,
        )?.bitmap
        if (highBitmap != null) {
            decodedAnyBitmap = true
            val highPass = scanQrInBitmap(
                reader = reader,
                hints = hints,
                bitmap = highBitmap,
            )
            if (highPass.validPayload != null) {
                return@withContext PhotoQrDecodeOutcome.PayloadFound(highPass.validPayload)
            }
            if (fallbackInvalidPayload == null) {
                fallbackInvalidPayload = highPass.firstInvalidPayload
            }
        }
    }

    if (!decodedAnyBitmap) {
        return@withContext PhotoQrDecodeOutcome.ReadFailed
    }
    if (fallbackInvalidPayload != null) {
        PhotoQrDecodeOutcome.PayloadFound(fallbackInvalidPayload)
    } else {
        PhotoQrDecodeOutcome.NoQrFound
    }
}

internal fun compositeArgbRowToWhiteLuminance(
    rowPixels: IntArray,
    width: Int,
    destination: ByteArray,
    destinationOffset: Int,
) {
    for (column in 0 until width) {
        val pixel = rowPixels[column]
        val alpha = (pixel ushr 24) and 0xFF
        val luminance = when (alpha) {
            0 -> 255
            255 -> {
                val red = (pixel ushr 16) and 0xFF
                val green = (pixel ushr 8) and 0xFF
                val blue = pixel and 0xFF
                (red + (green shl 1) + blue) ushr 2
            }
            else -> {
                val invAlpha = 255 - alpha
                val red = (((pixel ushr 16) and 0xFF) * alpha + 255 * invAlpha + 127) / 255
                val green = (((pixel ushr 8) and 0xFF) * alpha + 255 * invAlpha + 127) / 255
                val blue = ((pixel and 0xFF) * alpha + 255 * invAlpha + 127) / 255
                (red + (green shl 1) + blue) ushr 2
            }
        }
        destination[destinationOffset + column] = luminance.toByte()
    }
}

internal fun buildAlphaCompositedLuminanceSource(
    argbPixels: IntArray,
    width: Int,
    height: Int,
): LuminanceSource {
    val luminance = ByteArray(width * height)
    val rowBuffer = IntArray(width)
    for (row in 0 until height) {
        val rowOffset = row * width
        System.arraycopy(argbPixels, rowOffset, rowBuffer, 0, width)
        compositeArgbRowToWhiteLuminance(
            rowPixels = rowBuffer,
            width = width,
            destination = luminance,
            destinationOffset = rowOffset,
        )
    }
    return PlanarYUVLuminanceSource(
        luminance,
        width,
        height,
        0,
        0,
        width,
        height,
        false,
    )
}

private suspend fun scanQrInBitmap(
    reader: QRCodeReader,
    hints: Map<DecodeHintType, Any>,
    bitmap: Bitmap,
): PhotoScanPass {
    return try {
        currentCoroutineContext().ensureActive()
        val width = bitmap.width
        val height = bitmap.height
        if (width <= 0 || height <= 0) {
            return PhotoScanPass(validPayload = null, firstInvalidPayload = null)
        }
        val luminanceBytes = ByteArray(width * height)
        val rowPixels = IntArray(width)
        for (row in 0 until height) {
            bitmap.getPixels(rowPixels, 0, width, 0, row, width, 1)
            compositeArgbRowToWhiteLuminance(
                rowPixels = rowPixels,
                width = width,
                destination = luminanceBytes,
                destinationOffset = row * width,
            )
        }
        val source = PlanarYUVLuminanceSource(
            luminanceBytes,
            width,
            height,
            0,
            0,
            width,
            height,
            false,
        )
        val payload = decodeQrFromLuminanceSource(
            reader = reader,
            hints = hints,
            source = source,
            tryInverted = true,
        )
        if (payload.isNullOrEmpty()) {
            PhotoScanPass(validPayload = null, firstInvalidPayload = null)
        } else if (FriendCodeParser.parseQrPayload(payload) != null) {
            PhotoScanPass(validPayload = payload, firstInvalidPayload = payload)
        } else {
            PhotoScanPass(validPayload = null, firstInvalidPayload = payload)
        }
    } catch (cancellation: CancellationException) {
        throw cancellation
    } catch (_: OutOfMemoryError) {
        PhotoScanPass(validPayload = null, firstInvalidPayload = null)
    } catch (_: Exception) {
        PhotoScanPass(validPayload = null, firstInvalidPayload = null)
    } finally {
        if (!bitmap.isRecycled) {
            bitmap.recycle()
        }
    }
}

private fun hasCameraPermission(context: Context): Boolean =
    ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
        PackageManager.PERMISSION_GRANTED

private fun openAppSystemSettings(context: Context) {
    val intent = Intent(
        Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
        Uri.fromParts("package", context.packageName, null),
    ).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(intent)
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }
}
