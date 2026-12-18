package com.keben.app.features.friends

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.os.SystemClock
import android.provider.Settings
import android.view.ViewGroup
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraInfo
import androidx.camera.core.CameraSelector
import androidx.camera.core.CameraState
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.TorchState
import androidx.camera.mlkit.vision.MlKitAnalyzer
import androidx.camera.view.CameraController
import androidx.camera.view.LifecycleCameraController
import androidx.camera.view.PreviewView
import androidx.camera.view.TapToFocusInfo
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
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
import com.google.android.gms.tasks.Task
import com.google.mlkit.vision.barcode.BarcodeScanner
import com.google.mlkit.vision.barcode.BarcodeScannerOptions
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage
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
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.features.cases.CaseEvidenceSupport
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

private const val INVALID_QR_DEBOUNCE_MILLIS: Long = 2_500L
private const val LIVE_SCAN_RESUME_DELAY_MILLIS: Long = 650L
private const val SCAN_FEEDBACK_AUTO_DISMISS_MILLIS: Long = 3_200L
private const val LARGE_FONT_SCALE_THRESHOLD: Float = 1.3f
private const val MIN_VALID_RETICLE_PX: Float = 40f
private const val FAST_PHOTO_DECODE_DIMENSION: Int = 1200
private const val HIGH_PHOTO_DECODE_DIMENSION: Int = 2400
private val COMPACT_HEIGHT_THRESHOLD: Dp = 430.dp
private val RETICLE_CORNER_RADIUS: Dp = 24.dp
private val RETICLE_SCAN_MARGIN: Dp = 44.dp
private val FALLBACK_MAX_WIDTH: Dp = 460.dp
private val TORCH_ON_CONTAINER_COLOR: Color = Color(0xFFFFD659)
private val TORCH_ON_CONTENT_COLOR: Color = Color(0xFF1A1600)
private val TORCH_ON_BORDER_COLOR: Color = Color(0xFFFFE58F)

private enum class CameraPermissionStatus {
    NOT_DETERMINED,
    REQUESTING,
    GRANTED,
    DENIED,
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

private data class DecodedBoundedPhoto(
    val bitmap: Bitmap,
    val originalMaxDimension: Int,
)

private class PhotoBarcodeScannerHolder(
    private val scanner: BarcodeScanner,
) {
    private val lock = Any()
    private var inFlightTasks: Int = 0
    private var closeRequested: Boolean = false
    private var hasClosed: Boolean = false

    fun startProcess(
        inputImage: InputImage,
        onTaskFinished: (() -> Unit)? = null,
    ): Task<List<Barcode>>? {
        synchronized(lock) {
            if (closeRequested || hasClosed) {
                return null
            }
            inFlightTasks += 1
        }
        val task = try {
            scanner.process(inputImage)
        } catch (error: Throwable) {
            finishTask(onTaskFinished)
            throw error
        }
        try {
            task.addOnCompleteListener {
                finishTask(onTaskFinished)
            }
        } catch (error: Throwable) {
            finishTask(onTaskFinished)
            throw error
        }
        return task
    }

    fun requestClose() {
        val shouldCloseNow = synchronized(lock) {
            closeRequested = true
            if (!hasClosed && inFlightTasks == 0) {
                hasClosed = true
                true
            } else {
                false
            }
        }
        if (shouldCloseNow) {
            runCatching { scanner.close() }
        }
    }

    private fun finishTask(onTaskFinished: (() -> Unit)?) {
        try {
            onTaskFinished?.invoke()
        } catch (_: Throwable) {
        }
        val shouldCloseNow = synchronized(lock) {
            inFlightTasks = (inFlightTasks - 1).coerceAtLeast(0)
            if (closeRequested && !hasClosed && inFlightTasks == 0) {
                hasClosed = true
                true
            } else {
                false
            }
        }
        if (shouldCloseNow) {
            runCatching { scanner.close() }
        }
    }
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

    var permissionStatus by remember(context, hasCameraHardware) {
        val initial = when {
            !hasCameraHardware -> CameraPermissionStatus.DENIED
            hasCameraPermission(context) -> CameraPermissionStatus.GRANTED
            else -> CameraPermissionStatus.NOT_DETERMINED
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
    val photoScannerHolder = remember {
        val options = BarcodeScannerOptions.Builder()
            .setBarcodeFormats(Barcode.FORMAT_QR_CODE)
            .build()
        PhotoBarcodeScannerHolder(BarcodeScanning.getClient(options))
    }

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
                    scannerHolder = photoScannerHolder,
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
        if (hasCameraHardware && permissionStatus == CameraPermissionStatus.NOT_DETERMINED) {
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
            if (event == Lifecycle.Event.ON_RESUME && hasCameraHardware) {
                val granted = hasCameraPermission(context)
                if (granted) {
                    permissionStatus = CameraPermissionStatus.GRANTED
                    if (cameraError != null) {
                        cameraError = null
                    }
                } else if (permissionStatus == CameraPermissionStatus.GRANTED) {
                    permissionStatus = CameraPermissionStatus.DENIED
                }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            resumeCooldownJob?.cancel()
            resumeCooldownJob = null
        }
    }

    DisposableEffect(photoScannerHolder) {
        onDispose {
            photoDecodeJob?.cancel()
            photoDecodeJob = null
            photoScannerHolder.requestClose()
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
                    .windowInsetsPadding(WindowInsets.safeDrawing),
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
            val targetBgColor = when {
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
            val torchBgColor by animateColorAsState(
                targetValue = targetBgColor,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "qrTorchBackground",
            )
            val torchIconColor by animateColorAsState(
                targetValue = targetIconColor,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "qrTorchIconTint",
            )
            val torchBorderColor by animateColorAsState(
                targetValue = targetBorderColor,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "qrTorchBorder",
            )
            IconButton(
                onClick = onToggleTorch,
                enabled = isTorchActionEnabled,
                modifier = Modifier
                    .size(AppLayout.minTouchTarget)
                    .semantics {
                        stateDescription = torchStateLabel
                    },
            ) {
                Box(
                    modifier = Modifier
                        .size(40.dp)
                        .clip(CircleShape)
                        .background(torchBgColor, CircleShape)
                        .border(BorderStroke(1.dp, torchBorderColor), CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_flashlight),
                        contentDescription = torchLabel,
                        tint = torchIconColor,
                        modifier = Modifier.size(20.dp),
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
    val currentOnPreviewBoundsChanged by rememberUpdatedState(onPreviewBoundsChanged)
    val currentOnPayloadDetectedState = rememberUpdatedState(onPayloadDetected)
    val currentOnCameraError by rememberUpdatedState(onCameraError)
    val currentOnTorchAvailabilityChanged by rememberUpdatedState(onTorchAvailabilityChanged)
    val currentOnTorchStateChanged by rememberUpdatedState(onTorchStateChanged)
    val currentOnInterruptionChanged by rememberUpdatedState(onInterruptionChanged)
    val currentOnTapFocusStarted by rememberUpdatedState(onTapFocusStarted)

    val mainExecutor = remember(context) { ContextCompat.getMainExecutor(context) }
    val cameraController = remember(context) {
        LifecycleCameraController(context).apply {
            setEnabledUseCases(CameraController.IMAGE_ANALYSIS)
            isTapToFocusEnabled = true
        }
    }
    val barcodeScanner = remember(cameraController, lifecycleOwner) {
        val options = BarcodeScannerOptions.Builder()
            .setBarcodeFormats(Barcode.FORMAT_QR_CODE)
            .build()
        BarcodeScanning.getClient(options)
    }
    val analyzerExecutor = remember(cameraController, lifecycleOwner) {
        Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "keben-qr-analyzer").apply {
                isDaemon = true
            }
        }
    }
    val isDisposedRef = remember(cameraController, lifecycleOwner) { AtomicBoolean(false) }
    val mlKitAnalyzer = remember(barcodeScanner, mainExecutor, isDisposedRef) {
        MlKitAnalyzer(
            listOf(barcodeScanner),
            ImageAnalysis.COORDINATE_SYSTEM_VIEW_REFERENCED,
            mainExecutor,
        ) { result ->
            if (isDisposedRef.get() || !currentCanAcceptLiveScanState.value) {
                return@MlKitAnalyzer
            }
            val barcodes = result.getValue(barcodeScanner) ?: return@MlKitAnalyzer
            val detectedPayload = selectPreferredQrPayload(
                barcodes = barcodes,
                roiRect = currentReticleRoiState.value,
            ) ?: return@MlKitAnalyzer
            currentOnPayloadDetectedState.value(detectedPayload)
        }
    }

    LaunchedEffect(cameraController, requestedTorchEnabled, isRunning, torchRequestNonce) {
        val targetEnabled = requestedTorchEnabled && isRunning
        runCatching {
            cameraController.enableTorch(targetEnabled)
        }
    }

    DisposableEffect(cameraController, lifecycleOwner, barcodeScanner, analyzerExecutor, isDisposedRef) {
        isDisposedRef.set(false)
        var observedCameraInfo: CameraInfo? = null

        val cameraStateObserver = Observer<CameraState> { cameraState ->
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
                val info = cameraController.cameraInfo
                currentOnTorchAvailabilityChanged(info?.hasFlashUnit() == true)
            }
        }

        fun syncCameraInfoObservers() {
            val currentInfo = cameraController.cameraInfo
            if (currentInfo !== observedCameraInfo) {
                observedCameraInfo?.cameraState?.removeObserver(cameraStateObserver)
                observedCameraInfo = currentInfo
                if (currentInfo != null) {
                    currentOnTorchAvailabilityChanged(currentInfo.hasFlashUnit())
                    currentInfo.cameraState.observe(lifecycleOwner, cameraStateObserver)
                } else {
                    currentOnTorchAvailabilityChanged(false)
                }
            }
        }

        val torchStateObserver = Observer<Int> { state ->
            if (isDisposedRef.get()) {
                return@Observer
            }
            syncCameraInfoObservers()
            currentOnTorchStateChanged(state == TorchState.ON)
        }

        val tapToFocusObserver = Observer<TapToFocusInfo> { info ->
            if (!isDisposedRef.get() && info.focusState == CameraController.TAP_TO_FOCUS_STARTED) {
                currentOnTapFocusStarted()
            }
        }

        cameraController.torchState.observe(lifecycleOwner, torchStateObserver)
        cameraController.tapToFocusInfoState.observe(lifecycleOwner, tapToFocusObserver)

        cameraController.initializationFuture.addListener(
            {
                if (isDisposedRef.get()) {
                    return@addListener
                }
                try {
                    cameraController.initializationFuture.get()
                    val selectedCamera = when {
                        cameraController.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA) -> {
                            CameraSelector.DEFAULT_BACK_CAMERA
                        }

                        cameraController.hasCamera(CameraSelector.DEFAULT_FRONT_CAMERA) -> {
                            CameraSelector.DEFAULT_FRONT_CAMERA
                        }

                        else -> null
                    }
                    if (selectedCamera == null) {
                        currentOnCameraError("Thiết bị này không có camera để quét mã QR.")
                        return@addListener
                    }
                    if (cameraController.cameraSelector != selectedCamera) {
                        cameraController.cameraSelector = selectedCamera
                    }
                    syncCameraInfoObservers()
                } catch (_: Exception) {
                    currentOnCameraError("Không thể khởi động camera lúc này.")
                }
            },
            mainExecutor,
        )

        try {
            cameraController.bindToLifecycle(lifecycleOwner)
        } catch (_: Exception) {
            currentOnCameraError("Không thể mở camera lúc này.")
        }

        onDispose {
            isDisposedRef.set(true)
            cameraController.torchState.removeObserver(torchStateObserver)
            cameraController.tapToFocusInfoState.removeObserver(tapToFocusObserver)
            observedCameraInfo?.cameraState?.removeObserver(cameraStateObserver)
            observedCameraInfo = null
            runCatching { cameraController.enableTorch(false) }
            runCatching { cameraController.clearImageAnalysisAnalyzer() }
            runCatching { cameraController.unbind() }
            runCatching {
                analyzerExecutor.execute {
                    runCatching { barcodeScanner.close() }
                }
            }.onFailure {
                runCatching { barcodeScanner.close() }
            }
            runCatching { analyzerExecutor.shutdown() }
        }
    }

    LaunchedEffect(cameraController, isRunning, mlKitAnalyzer, analyzerExecutor, isDisposedRef) {
        if (isDisposedRef.get()) {
            return@LaunchedEffect
        }
        if (isRunning) {
            runCatching {
                cameraController.setImageAnalysisAnalyzer(analyzerExecutor, mlKitAnalyzer)
            }
        } else {
            runCatching {
                cameraController.clearImageAnalysisAnalyzer()
            }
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
                controller = cameraController
            }
        },
        update = { previewView ->
            if (previewView.controller !== cameraController) {
                previewView.controller = cameraController
            }
        },
        modifier = modifier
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

private fun isBarcodeWithinReticleRoi(
    barcode: Barcode,
    roiRect: Rect?,
): Boolean {
    if (roiRect == null || roiRect.width <= 0f || roiRect.height <= 0f) {
        return true
    }
    val box = barcode.boundingBox ?: return true
    val centerX = box.exactCenterX()
    val centerY = box.exactCenterY()
    return centerX >= roiRect.left &&
        centerX <= roiRect.right &&
        centerY >= roiRect.top &&
        centerY <= roiRect.bottom
}

private fun selectPreferredQrPayload(
    barcodes: List<Barcode>,
    roiRect: Rect? = null,
): String? {
    var firstInvalidPayload: String? = null
    for (barcode in barcodes) {
        if (!isBarcodeWithinReticleRoi(barcode = barcode, roiRect = roiRect)) {
            continue
        }
        val rawValue = barcode.rawValue?.trim().orEmpty()
        if (rawValue.isEmpty()) {
            continue
        }
        if (FriendCodeParser.parseQrPayload(rawValue) != null) {
            return rawValue
        }
        if (firstInvalidPayload == null) {
            firstInvalidPayload = rawValue
        }
    }
    return firstInvalidPayload
}

private suspend fun decodeQrFromPhotoUri(
    context: Context,
    uri: Uri,
    scannerHolder: PhotoBarcodeScannerHolder,
): PhotoQrDecodeOutcome = withContext(Dispatchers.IO) {
    var fallbackInvalidPayload: String? = null
    var decodedAnyBitmap = false
    var originalMaxDimension = 0

    currentCoroutineContext().ensureActive()
    val fastDecoded = decodeBoundedBitmapFromUri(
        context = context,
        uri = uri,
        maxDimension = FAST_PHOTO_DECODE_DIMENSION,
    )
    if (fastDecoded != null) {
        decodedAnyBitmap = true
        originalMaxDimension = fastDecoded.originalMaxDimension
        val fastPass = scanBarcodesInBitmap(
            scannerHolder = scannerHolder,
            bitmap = fastDecoded.bitmap,
        )
        if (fastPass.validPayload != null) {
            return@withContext PhotoQrDecodeOutcome.PayloadFound(fastPass.validPayload)
        }
        fallbackInvalidPayload = fastPass.firstInvalidPayload
    }

    if (originalMaxDimension == 0 || originalMaxDimension > FAST_PHOTO_DECODE_DIMENSION) {
        currentCoroutineContext().ensureActive()
        val highDecoded = decodeBoundedBitmapFromUri(
            context = context,
            uri = uri,
            maxDimension = HIGH_PHOTO_DECODE_DIMENSION,
            knownOriginalMaxDimension = originalMaxDimension,
        )
        if (highDecoded != null) {
            decodedAnyBitmap = true
            val highPass = scanBarcodesInBitmap(
                scannerHolder = scannerHolder,
                bitmap = highDecoded.bitmap,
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
        currentCoroutineContext().ensureActive()
        val directInput = runCatching { InputImage.fromFilePath(context, uri) }.getOrNull()
            ?: return@withContext PhotoQrDecodeOutcome.ReadFailed
        currentCoroutineContext().ensureActive()
        val directTask = try {
            scannerHolder.startProcess(inputImage = directInput)
        } catch (_: Exception) {
            null
        } ?: if (!currentCoroutineContext().isActive) {
            throw CancellationException()
        } else {
            return@withContext PhotoQrDecodeOutcome.ReadFailed
        }
        val directBarcodes = try {
            directTask.awaitTask()
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            null
        } ?: return@withContext PhotoQrDecodeOutcome.ReadFailed
        val directPayload = selectPreferredQrPayload(directBarcodes)
        return@withContext if (directPayload != null) {
            PhotoQrDecodeOutcome.PayloadFound(directPayload)
        } else {
            PhotoQrDecodeOutcome.NoQrFound
        }
    }

    if (fallbackInvalidPayload != null) {
        PhotoQrDecodeOutcome.PayloadFound(fallbackInvalidPayload)
    } else {
        PhotoQrDecodeOutcome.NoQrFound
    }
}

private suspend fun scanBarcodesInBitmap(
    scannerHolder: PhotoBarcodeScannerHolder,
    bitmap: Bitmap,
): PhotoScanPass {
    val recycled = AtomicBoolean(false)
    val recycleBitmapOnce: () -> Unit = {
        if (recycled.compareAndSet(false, true)) {
            if (!bitmap.isRecycled) {
                bitmap.recycle()
            }
        }
    }
    var taskStarted = false
    val task = try {
        currentCoroutineContext().ensureActive()
        val inputImage = InputImage.fromBitmap(bitmap, 0)
        val startedTask = scannerHolder.startProcess(
            inputImage = inputImage,
            onTaskFinished = recycleBitmapOnce,
        )
        if (startedTask != null) {
            taskStarted = true
        }
        startedTask
    } catch (cancellation: CancellationException) {
        if (!taskStarted) {
            recycleBitmapOnce()
        }
        throw cancellation
    } catch (_: Exception) {
        if (!taskStarted) {
            recycleBitmapOnce()
        }
        return PhotoScanPass(validPayload = null, firstInvalidPayload = null)
    } catch (error: Throwable) {
        if (!taskStarted) {
            recycleBitmapOnce()
        }
        throw error
    }
    if (task == null) {
        recycleBitmapOnce()
        throw CancellationException()
    }
    val barcodes = try {
        task.awaitTask()
    } catch (cancellation: CancellationException) {
        throw cancellation
    } catch (_: Exception) {
        emptyList()
    }
    var firstInvalid: String? = null
    for (barcode in barcodes) {
        val rawValue = barcode.rawValue?.trim().orEmpty()
        if (rawValue.isEmpty()) {
            continue
        }
        if (FriendCodeParser.parseQrPayload(rawValue) != null) {
            return PhotoScanPass(validPayload = rawValue, firstInvalidPayload = rawValue)
        }
        if (firstInvalid == null) {
            firstInvalid = rawValue
        }
    }
    return PhotoScanPass(validPayload = null, firstInvalidPayload = firstInvalid)
}

private fun readUriMaxDimension(
    context: Context,
    uri: Uri,
): Int {
    return runCatching {
        context.contentResolver.openInputStream(uri)?.use { stream ->
            val bounds = BitmapFactory.Options().apply {
                inJustDecodeBounds = true
            }
            BitmapFactory.decodeStream(stream, null, bounds)
            max(bounds.outWidth, bounds.outHeight).coerceAtLeast(0)
        } ?: 0
    }.getOrDefault(0)
}

private fun decodeBoundedBitmapFromUri(
    context: Context,
    uri: Uri,
    maxDimension: Int,
    knownOriginalMaxDimension: Int = 0,
): DecodedBoundedPhoto? {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        val decoded = runCatching {
            var measuredMaxDimension = knownOriginalMaxDimension
            val source = ImageDecoder.createSource(context.contentResolver, uri)
            val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                val width = info.size.width
                val height = info.size.height
                val longestEdge = max(width, height)
                if (longestEdge > 0) {
                    measuredMaxDimension = longestEdge
                }
                if (longestEdge > maxDimension && width > 0 && height > 0) {
                    val scale = maxDimension.toFloat() / longestEdge.toFloat()
                    val targetWidth = (width * scale).roundToInt().coerceAtLeast(1)
                    val targetHeight = (height * scale).roundToInt().coerceAtLeast(1)
                    decoder.setTargetSize(targetWidth, targetHeight)
                }
            }
            DecodedBoundedPhoto(
                bitmap = bitmap,
                originalMaxDimension = measuredMaxDimension,
            )
        }.getOrNull()
        if (decoded != null) {
            return decoded
        }
    }

    return runCatching {
        val originalMax = if (knownOriginalMaxDimension > 0) {
            knownOriginalMaxDimension
        } else {
            readUriMaxDimension(context = context, uri = uri)
        }
        var sampleSize = 1
        while (originalMax > 0 && originalMax / (sampleSize * 2) >= maxDimension) {
            sampleSize *= 2
        }
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val decoded = context.contentResolver.openInputStream(uri)?.use { stream ->
            BitmapFactory.decodeStream(stream, null, decodeOptions)
        } ?: return@runCatching null

        var currentBitmap = decoded
        try {
            val longestEdge = max(currentBitmap.width, currentBitmap.height)
            if (longestEdge > maxDimension && currentBitmap.width > 0 && currentBitmap.height > 0) {
                val scale = maxDimension.toFloat() / longestEdge.toFloat()
                val targetWidth = (currentBitmap.width * scale).roundToInt().coerceAtLeast(1)
                val targetHeight = (currentBitmap.height * scale).roundToInt().coerceAtLeast(1)
                val scaled = Bitmap.createScaledBitmap(currentBitmap, targetWidth, targetHeight, true)
                if (scaled !== currentBitmap) {
                    currentBitmap.recycle()
                    currentBitmap = scaled
                }
            }
            val exifOrientation = CaseEvidenceSupport.readJpegExifOrientationFromUri(context = context, uri = uri)
            val oriented = CaseEvidenceSupport.applyJpegOrientationIfNeeded(currentBitmap, exifOrientation)
            if (oriented !== currentBitmap) {
                currentBitmap.recycle()
                currentBitmap = oriented
            }
            DecodedBoundedPhoto(
                bitmap = currentBitmap,
                originalMaxDimension = if (originalMax > 0) {
                    originalMax
                } else {
                    max(currentBitmap.width, currentBitmap.height)
                },
            )
        } catch (error: Throwable) {
            currentBitmap.recycle()
            throw error
        }
    }.getOrNull()
}

private suspend fun <T> Task<T>.awaitTask(): T {
    if (isComplete) {
        val failure = exception
        return when {
            failure != null -> throw failure
            isCanceled -> throw CancellationException()
            else -> result
        }
    }
    return suspendCancellableCoroutine { continuation ->
        addOnSuccessListener { value ->
            if (continuation.isActive) {
                continuation.resume(value)
            }
        }
        addOnFailureListener { error ->
            if (continuation.isActive) {
                continuation.resumeWithException(error)
            }
        }
        addOnCanceledListener {
            continuation.cancel()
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
