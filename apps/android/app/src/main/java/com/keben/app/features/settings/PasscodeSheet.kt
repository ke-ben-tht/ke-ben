package com.keben.app.features.settings

import android.content.Context
import android.content.ContextWrapper
import android.os.SystemClock
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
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
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.utf16CodePoint
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.horizontalShake
import com.keben.app.core.design.keBenColors
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.VaultError
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

enum class PasscodeSheetMode {
    UNLOCK,
    SETUP,
    CHANGE,
}

internal enum class PasscodeStep {
    UNLOCK,
    CURRENT,
    CREATE,
    CONFIRM,
}

internal enum class PasscodeBackgroundResumeAction {
    NONE,
    FINISH_SUCCESS,
    FINISH_COMPLETED_WITHOUT_UNLOCK,
    RESET_FLOW,
}

internal fun isPasscodeStepStrandedWithoutInput(
    mode: PasscodeSheetMode,
    step: PasscodeStep,
    currentPasscode: String,
    draftPasscode: String,
): Boolean {
    return when (step) {
        PasscodeStep.CONFIRM -> draftPasscode.isEmpty() ||
            (mode == PasscodeSheetMode.CHANGE && currentPasscode.isEmpty())
        PasscodeStep.CREATE -> mode == PasscodeSheetMode.CHANGE && currentPasscode.isEmpty()
        PasscodeStep.UNLOCK,
        PasscodeStep.CURRENT -> false
    }
}

internal fun resolvePasscodeResumeAction(
    pendingAction: PasscodeBackgroundResumeAction,
    isSubmitting: Boolean,
    mode: PasscodeSheetMode,
    step: PasscodeStep,
    currentPasscode: String,
    draftPasscode: String,
): PasscodeBackgroundResumeAction {
    if (pendingAction != PasscodeBackgroundResumeAction.NONE) {
        return pendingAction
    }
    if (
        !isSubmitting &&
        isPasscodeStepStrandedWithoutInput(
            mode = mode,
            step = step,
            currentPasscode = currentPasscode,
            draftPasscode = draftPasscode,
        )
    ) {
        return PasscodeBackgroundResumeAction.RESET_FLOW
    }
    return PasscodeBackgroundResumeAction.NONE
}

private data class PasscodeVerificationOutcome(
    val matched: Boolean,
    val needsSetup: Boolean,
    val errorMessage: String? = null,
    val lockoutSeconds: Int = 0,
    val usedOfflineFallback: Boolean = false,
)

private const val PASSCODE_LENGTH = 4
private const val KEYPAD_DIGIT_PRESSED_SCALE = 0.94f
private const val KEYPAD_ACTION_PRESSED_SCALE = 0.92f
private const val DOT_FILLED_SCALE = 1.1f
private const val LOCAL_LOCKOUT_POLL_INTERVAL_MS = 1_000L
private const val SERVER_LOCKOUT_POLL_INTERVAL_MS = 500L
private const val DEFAULT_PASSCODE_REASON = "Nhập mã 4 số để tiếp tục."
private const val DEFAULT_BIOMETRIC_REASON = "Mở khóa thông tin riêng tư trên thiết bị."

private val passcodeKeypadRows: List<List<String>> = listOf(
    listOf("1", "2", "3"),
    listOf("4", "5", "6"),
    listOf("7", "8", "9"),
)

private val keypadBaseButtonSize: Dp = 72.dp
private val keypadDotDiameter: Dp = 16.dp
private val keypadDotSpacing: Dp = 20.dp
private val keypadRowSpacing: Dp = 16.dp
private val keypadColumnSpacing: Dp = 22.dp

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PasscodeSheet(
    mode: PasscodeSheetMode,
    appState: AppState,
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onUnlocked: () -> Unit = {},
    onCompleted: () -> Unit = {},
    reason: String = DEFAULT_PASSCODE_REASON,
    biometricReason: String = DEFAULT_BIOMETRIC_REASON,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()
    val focusRequester = remember { FocusRequester() }

    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val currentOnUnlocked by rememberUpdatedState(onUnlocked)
    val currentOnCompleted by rememberUpdatedState(onCompleted)

    val session by appState.session.collectAsStateWithLifecycle()
    val localLockoutSeconds by vault.sharedPasscodeLockoutRemainingSeconds.collectAsStateWithLifecycle()
    val canUseBiometrics by vault.canUseBiometrics.collectAsStateWithLifecycle()
    val biometricLabel = remember(biometrics) { biometrics.label() }

    val latchedMode = remember { mode }
    var step by remember(latchedMode) { mutableStateOf(initialStepForMode(latchedMode)) }
    var digits by remember { mutableStateOf("") }
    var currentPasscode by remember { mutableStateOf("") }
    var draftPasscode by remember { mutableStateOf("") }
    var isSubmitting by remember { mutableStateOf(false) }
    var isAuthenticatingBiometrics by remember { mutableStateOf(false) }
    var activeAuthJob by remember { mutableStateOf<Job?>(null) }
    var authGeneration by remember { mutableIntStateOf(0) }
    var isViewActive by remember { mutableStateOf(true) }
    var isHostStopped by remember { mutableStateOf(false) }
    var errorMessage by remember { mutableStateOf<String?>(null) }
    var showsForgotPasscodeDialog by remember { mutableStateOf(false) }
    var shakeTrigger by remember { mutableIntStateOf(0) }
    var localLockoutTotalSeconds by remember { mutableIntStateOf(0) }
    var lastVerifyUsedOfflineFallback by remember { mutableStateOf(false) }
    var serverLockoutDeadlineElapsedMs by remember { mutableLongStateOf(0L) }
    var serverLockoutTotalSeconds by remember { mutableIntStateOf(0) }
    var serverLockoutRemainingSeconds by remember { mutableIntStateOf(0) }
    var hasFinishedSuccessfully by remember { mutableStateOf(false) }
    var pendingResumeAction by remember { mutableStateOf(PasscodeBackgroundResumeAction.NONE) }

    val isBusy = isSubmitting || isAuthenticatingBiometrics
    val isBusyState = rememberUpdatedState(isBusy)
    val serverHasPasscode = session?.hasPasscode == true
    val shouldEnforceLocalLockout = localLockoutSeconds > 0 &&
        (!serverHasPasscode || lastVerifyUsedOfflineFallback)
    val effectiveLocalLockoutSeconds = if (shouldEnforceLocalLockout) localLockoutSeconds else 0
    val activeLockoutSeconds = maxOf(effectiveLocalLockoutSeconds, serverLockoutRemainingSeconds)
    val activeLockoutTotalSeconds = if (effectiveLocalLockoutSeconds >= serverLockoutRemainingSeconds) {
        localLockoutTotalSeconds.coerceAtLeast(effectiveLocalLockoutSeconds)
    } else {
        serverLockoutTotalSeconds.coerceAtLeast(serverLockoutRemainingSeconds)
    }
    val isDigitEntryLockedOut = activeLockoutSeconds > 0 &&
        (step == PasscodeStep.UNLOCK || step == PasscodeStep.CURRENT || serverLockoutRemainingSeconds > 0)

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )

    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !isBusyState.value
        },
    )

    var previousActiveLockoutSeconds by remember { mutableIntStateOf(activeLockoutSeconds) }

    fun cancelActiveAuthJob() {
        authGeneration += 1
        activeAuthJob?.cancel()
        activeAuthJob = null
        isSubmitting = false
        isAuthenticatingBiometrics = false
    }

    fun wipeSensitiveInputAndResetStep(cancelBiometrics: Boolean) {
        if (cancelBiometrics || !isAuthenticatingBiometrics) {
            cancelActiveAuthJob()
        }
        digits = ""
        currentPasscode = ""
        draftPasscode = ""
        errorMessage = null
        pendingResumeAction = PasscodeBackgroundResumeAction.NONE
        step = initialStepForMode(latchedMode)
    }

    fun clearUnsubmittedSensitiveInput() {
        digits = ""
        currentPasscode = ""
        draftPasscode = ""
    }

    fun triggerError(message: String) {
        AppHaptics.error(view)
        errorMessage = message
        digits = ""
        shakeTrigger += 1
    }

    fun recordServerLockout(retryAfterSeconds: Int) {
        if (retryAfterSeconds <= 0) {
            return
        }
        val nowElapsedMs = SystemClock.elapsedRealtime()
        serverLockoutDeadlineElapsedMs = nowElapsedMs + retryAfterSeconds * 1_000L
        serverLockoutTotalSeconds = retryAfterSeconds
        serverLockoutRemainingSeconds = retryAfterSeconds
    }

    fun clearAllLockoutIndicators() {
        serverLockoutDeadlineElapsedMs = 0L
        serverLockoutTotalSeconds = 0
        serverLockoutRemainingSeconds = 0
        localLockoutTotalSeconds = 0
        lastVerifyUsedOfflineFallback = false
    }

    fun finishSuccess() {
        if (hasFinishedSuccessfully) {
            return
        }
        hasFinishedSuccessfully = true
        clearAllLockoutIndicators()
        AppHaptics.success(view)
        currentOnUnlocked()
        currentOnCompleted()
        currentOnDismiss()
    }

    fun finishCompletedWithoutUnlock() {
        if (hasFinishedSuccessfully) {
            return
        }
        hasFinishedSuccessfully = true
        clearAllLockoutIndicators()
        currentOnCompleted()
        currentOnDismiss()
    }

    fun startCodeVerification(code: String, activeStep: PasscodeStep) {
        activeAuthJob?.cancel()
        authGeneration += 1
        val generation = authGeneration
        val expectedUserId = appState.currentSession?.userId
        val lockEpochAtStart = appState.passcodeLockEpoch.value
        if (expectedUserId == null) {
            isSubmitting = false
            return
        }
        pendingResumeAction = PasscodeBackgroundResumeAction.NONE
        activeAuthJob = coroutineScope.launch {
            try {
                when (activeStep) {
                    PasscodeStep.CURRENT -> {
                        val result = verifyPasscodeAgainstSharedSources(
                            code = code,
                            appState = appState,
                            vault = vault,
                        )
                        if (
                            authGeneration != generation ||
                            !isViewActive ||
                            appState.currentSession?.userId != expectedUserId
                        ) {
                            return@launch
                        }
                        if (isHostStopped) {
                            pendingResumeAction = PasscodeBackgroundResumeAction.RESET_FLOW
                            return@launch
                        }
                        if (result.matched) {
                            clearAllLockoutIndicators()
                            currentPasscode = code
                            digits = ""
                            errorMessage = null
                            step = PasscodeStep.CREATE
                        } else if (result.needsSetup) {
                            clearAllLockoutIndicators()
                            currentPasscode = ""
                            draftPasscode = ""
                            step = PasscodeStep.CREATE
                            triggerError("Chưa có mã khóa. Hãy tạo mã 4 chữ số.")
                        } else {
                            if (result.usedOfflineFallback) {
                                lastVerifyUsedOfflineFallback = true
                                if (result.lockoutSeconds > localLockoutTotalSeconds) {
                                    localLockoutTotalSeconds = result.lockoutSeconds
                                }
                            } else if (result.lockoutSeconds > 0) {
                                recordServerLockout(result.lockoutSeconds)
                            }
                            triggerError(result.errorMessage ?: "Mã khóa hiện tại không đúng.")
                        }
                    }

                    PasscodeStep.CREATE -> {
                        draftPasscode = code
                        digits = ""
                        errorMessage = null
                        step = PasscodeStep.CONFIRM
                    }

                    PasscodeStep.CONFIRM -> {
                        if (code != draftPasscode) {
                            draftPasscode = ""
                            step = if (latchedMode == PasscodeSheetMode.CHANGE && currentPasscode.isEmpty()) {
                                PasscodeStep.CURRENT
                            } else {
                                PasscodeStep.CREATE
                            }
                            triggerError("Hai lần nhập không khớp. Tạo lại mã 4 chữ số.")
                            return@launch
                        }
                        val submittedCurrent = currentPasscode.ifEmpty { null }
                        try {
                            withContext(NonCancellable) {
                                appState.setPasscode(
                                    currentPasscode = submittedCurrent,
                                    newPasscode = code,
                                )
                                try {
                                    vault.syncSharedPasscode(code)
                                } catch (cancellation: CancellationException) {
                                    throw cancellation
                                } catch (_: Exception) {
                                }
                                withContext(Dispatchers.IO) {
                                    biometrics.resetEnrollmentInvalidation(BiometricGateDomain.PASSCODE)
                                }
                            }
                            if (
                                authGeneration != generation ||
                                !isViewActive ||
                                appState.currentSession?.userId != expectedUserId
                            ) {
                                return@launch
                            }
                            if (isHostStopped) {
                                pendingResumeAction = if (appState.passcodeLockEpoch.value == lockEpochAtStart) {
                                    PasscodeBackgroundResumeAction.FINISH_SUCCESS
                                } else {
                                    PasscodeBackgroundResumeAction.FINISH_COMPLETED_WITHOUT_UNLOCK
                                }
                                return@launch
                            }
                            finishSuccess()
                        } catch (cancellation: CancellationException) {
                            throw cancellation
                        } catch (error: Exception) {
                            if (submittedCurrent != null && error is ApiError.Server && error.statusCode in 400..404) {
                                withContext(Dispatchers.IO) {
                                    vault.clearSharedPasscode()
                                }
                            }
                            if (
                                authGeneration != generation ||
                                !isViewActive ||
                                appState.currentSession?.userId != expectedUserId
                            ) {
                                return@launch
                            }
                            if (isHostStopped) {
                                pendingResumeAction = PasscodeBackgroundResumeAction.RESET_FLOW
                                return@launch
                            }
                            if (submittedCurrent != null) {
                                currentPasscode = ""
                                draftPasscode = ""
                                step = PasscodeStep.CURRENT
                            } else if (draftPasscode.isEmpty()) {
                                currentPasscode = ""
                                step = initialStepForMode(latchedMode)
                            }
                            if (error is ApiError.RateLimited) {
                                error.retryAfterSeconds?.let { seconds ->
                                    recordServerLockout(seconds)
                                }
                            }
                            triggerError(resolvePasscodeErrorMessage(error, appState))
                        }
                    }

                    PasscodeStep.UNLOCK -> {
                        val result = verifyPasscodeAgainstSharedSources(
                            code = code,
                            appState = appState,
                            vault = vault,
                        )
                        if (result.matched) {
                            withContext(NonCancellable + Dispatchers.IO) {
                                biometrics.resetEnrollmentInvalidation(BiometricGateDomain.PASSCODE)
                            }
                        }
                        if (
                            authGeneration != generation ||
                            !isViewActive ||
                            appState.currentSession?.userId != expectedUserId
                        ) {
                            return@launch
                        }
                        if (isHostStopped) {
                            pendingResumeAction = if (
                                result.matched &&
                                appState.passcodeLockEpoch.value == lockEpochAtStart
                            ) {
                                PasscodeBackgroundResumeAction.FINISH_SUCCESS
                            } else {
                                PasscodeBackgroundResumeAction.RESET_FLOW
                            }
                            return@launch
                        }
                        if (result.matched) {
                            finishSuccess()
                        } else if (result.needsSetup) {
                            clearAllLockoutIndicators()
                            currentPasscode = ""
                            draftPasscode = ""
                            step = PasscodeStep.CREATE
                            triggerError("Chưa có mã khóa. Hãy tạo mã 4 chữ số.")
                        } else {
                            if (result.usedOfflineFallback) {
                                lastVerifyUsedOfflineFallback = true
                                if (result.lockoutSeconds > localLockoutTotalSeconds) {
                                    localLockoutTotalSeconds = result.lockoutSeconds
                                }
                            } else if (result.lockoutSeconds > 0) {
                                recordServerLockout(result.lockoutSeconds)
                            }
                            triggerError(result.errorMessage ?: "Mã khóa không đúng. Thử lại.")
                        }
                    }
                }
            } finally {
                if (authGeneration == generation) {
                    isSubmitting = false
                    activeAuthJob = null
                }
            }
        }
    }

    fun startBiometrics() {
        if (isAuthenticatingBiometrics || isSubmitting || activeAuthJob != null) {
            return
        }
        val expectedUserId = appState.currentSession?.userId ?: return
        val hostActivity = context.findHostFragmentActivity()
        if (hostActivity == null) {
            errorMessage = "Không thể mở xác thực sinh trắc học trên thiết bị này."
            return
        }
        activeAuthJob?.cancel()
        authGeneration += 1
        val generation = authGeneration
        isAuthenticatingBiometrics = true
        errorMessage = null
        activeAuthJob = coroutineScope.launch {
            try {
                val outcome = vault.authenticateBiometrics {
                    biometrics.authenticate(
                        activity = hostActivity,
                        title = "Mở khóa riêng tư",
                        subtitle = biometricReason,
                        requireUnchangedEnrollment = true,
                        domain = BiometricGateDomain.PASSCODE,
                    )
                }
                if (
                    authGeneration != generation ||
                    !isViewActive ||
                    isHostStopped ||
                    appState.currentSession?.userId != expectedUserId
                ) {
                    return@launch
                }
                when (outcome) {
                    BiometricOutcome.SUCCESS -> {
                        finishSuccess()
                    }
                    BiometricOutcome.CANCELLED -> Unit
                    BiometricOutcome.UNAVAILABLE -> {
                        vault.refreshBiometricsStateAsync()
                        errorMessage = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                            ?: "$biometricLabel hiện không khả dụng trên thiết bị này."
                    }
                    BiometricOutcome.FAILED -> {
                        AppHaptics.error(view)
                        errorMessage = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                            ?: "Không thể xác thực bằng $biometricLabel. Hãy thử lại hoặc nhập mã khóa."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                if (authGeneration == generation) {
                    isAuthenticatingBiometrics = false
                    activeAuthJob = null
                }
            }
        }
    }

    fun appendDigit(digit: String) {
        if (isBusy || isDigitEntryLockedOut || digits.length >= PASSCODE_LENGTH) {
            return
        }
        AppHaptics.lightImpact(view)
        errorMessage = null
        val updatedDigits = digits + digit
        digits = updatedDigits
        if (updatedDigits.length == PASSCODE_LENGTH) {
            val activeStep = step
            if (activeStep == PasscodeStep.CREATE) {
                draftPasscode = updatedDigits
                digits = ""
                errorMessage = null
                step = PasscodeStep.CONFIRM
                return
            }
            if (activeStep == PasscodeStep.CONFIRM && updatedDigits != draftPasscode) {
                draftPasscode = ""
                step = PasscodeStep.CREATE
                triggerError("Hai lần nhập không khớp. Tạo lại mã 4 chữ số.")
                return
            }
            isSubmitting = true
            startCodeVerification(code = updatedDigits, activeStep = activeStep)
        }
    }

    fun deleteLastDigit() {
        if (isBusy || digits.isEmpty()) {
            return
        }
        AppHaptics.lightImpact(view)
        errorMessage = null
        digits = digits.dropLast(1)
    }

    LaunchedEffect(vault) {
        vault.hydrateInitialStateIfNeeded()
        vault.refreshBiometricsStateAsync()
        vault.refreshLockoutState()
    }

    LaunchedEffect(Unit) {
        runCatching { focusRequester.requestFocus() }
    }

    var lastObservedUserId by remember { mutableStateOf(session?.userId) }

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (currentUserId == null && !hasFinishedSuccessfully) {
            cancelActiveAuthJob()
            currentOnDismiss()
        } else if (currentUserId != lastObservedUserId) {
            lastObservedUserId = currentUserId
            clearAllLockoutIndicators()
            wipeSensitiveInputAndResetStep(cancelBiometrics = true)
        }
    }

    LaunchedEffect(activeLockoutSeconds) {
        if (previousActiveLockoutSeconds > 0 && activeLockoutSeconds == 0) {
            errorMessage = null
        }
        previousActiveLockoutSeconds = activeLockoutSeconds
    }

    LaunchedEffect(localLockoutSeconds) {
        if (localLockoutSeconds > localLockoutTotalSeconds) {
            localLockoutTotalSeconds = localLockoutSeconds
        } else if (localLockoutSeconds == 0) {
            localLockoutTotalSeconds = 0
        }
    }

    LaunchedEffect(localLockoutSeconds > 0) {
        if (localLockoutSeconds <= 0) {
            return@LaunchedEffect
        }
        while (isActive) {
            delay(LOCAL_LOCKOUT_POLL_INTERVAL_MS)
            val remaining = vault.sharedPasscodeLockoutRemainingSeconds.value
            if (remaining <= 0) {
                break
            }
        }
    }

    LaunchedEffect(serverLockoutDeadlineElapsedMs) {
        if (serverLockoutDeadlineElapsedMs <= 0L) {
            serverLockoutRemainingSeconds = 0
            return@LaunchedEffect
        }
        while (isActive) {
            val remainingMs = serverLockoutDeadlineElapsedMs - SystemClock.elapsedRealtime()
            val remainingSec = if (remainingMs > 0L) {
                ((remainingMs + 999L) / 1_000L).toInt()
            } else {
                0
            }
            serverLockoutRemainingSeconds = remainingSec
            if (remainingSec <= 0) {
                serverLockoutDeadlineElapsedMs = 0L
                serverLockoutTotalSeconds = 0
                break
            }
            delay(SERVER_LOCKOUT_POLL_INTERVAL_MS)
        }
    }

    DisposableEffect(lifecycleOwner) {
        isViewActive = true
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> {
                    isHostStopped = false
                    val action = resolvePasscodeResumeAction(
                        pendingAction = pendingResumeAction,
                        isSubmitting = isSubmitting,
                        mode = latchedMode,
                        step = step,
                        currentPasscode = currentPasscode,
                        draftPasscode = draftPasscode,
                    )
                    pendingResumeAction = PasscodeBackgroundResumeAction.NONE
                    when (action) {
                        PasscodeBackgroundResumeAction.FINISH_SUCCESS -> {
                            if (appState.currentSession?.userId != null) {
                                finishSuccess()
                                return@LifecycleEventObserver
                            }
                        }
                        PasscodeBackgroundResumeAction.FINISH_COMPLETED_WITHOUT_UNLOCK -> {
                            if (appState.currentSession?.userId != null) {
                                finishCompletedWithoutUnlock()
                                return@LifecycleEventObserver
                            }
                        }
                        PasscodeBackgroundResumeAction.RESET_FLOW -> {
                            digits = ""
                            currentPasscode = ""
                            draftPasscode = ""
                            errorMessage = null
                            step = initialStepForMode(latchedMode)
                        }
                        PasscodeBackgroundResumeAction.NONE -> Unit
                    }
                    vault.refreshLockoutState()
                    coroutineScope.launch {
                        vault.refreshBiometricsStateAsync()
                    }
                }
                Lifecycle.Event.ON_PAUSE -> {
                    if (isSubmitting) {
                        clearUnsubmittedSensitiveInput()
                    } else {
                        wipeSensitiveInputAndResetStep(cancelBiometrics = false)
                    }
                }
                Lifecycle.Event.ON_STOP -> {
                    isHostStopped = true
                    if (isSubmitting) {
                        clearUnsubmittedSensitiveInput()
                    } else {
                        wipeSensitiveInputAndResetStep(cancelBiometrics = true)
                    }
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            isViewActive = false
            lifecycleOwner.lifecycle.removeObserver(observer)
            cancelActiveAuthJob()
        }
    }

    val headerTitle = when (step) {
        PasscodeStep.UNLOCK -> "Nhập mã khóa"
        PasscodeStep.CURRENT -> "Mã khóa hiện tại"
        PasscodeStep.CREATE -> "Tạo mã khóa 4 chữ số"
        PasscodeStep.CONFIRM -> "Nhập lại mã khóa"
    }

    val headerSubtitle = when (step) {
        PasscodeStep.UNLOCK -> reason
        PasscodeStep.CURRENT -> "Nhập mã 4 số đang dùng."
        PasscodeStep.CREATE -> "Dùng cho Hồ sơ, Lịch sử và Bạn bè."
        PasscodeStep.CONFIRM -> "Xác nhận mã vừa nhập."
    }

    val stepIndicatorText = when (latchedMode) {
        PasscodeSheetMode.UNLOCK -> null
        PasscodeSheetMode.SETUP -> when (step) {
            PasscodeStep.CREATE -> "Bước 1/2"
            PasscodeStep.CONFIRM -> "Bước 2/2"
            else -> null
        }
        PasscodeSheetMode.CHANGE -> when (step) {
            PasscodeStep.CURRENT -> "Bước 1/3"
            PasscodeStep.CREATE -> "Bước 2/3"
            PasscodeStep.CONFIRM -> "Bước 3/3"
            else -> null
        }
    }

    ModalBottomSheet(
        onDismissRequest = {
            if (!isBusy) {
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isBusy,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isBusy,
            shouldDismissOnClickOutside = !isBusy,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    )
                    .focusRequester(focusRequester)
                    .focusable()
                    .onPreviewKeyEvent { keyEvent ->
                        if (showsForgotPasscodeDialog) {
                            false
                        } else {
                            handlePasscodeHardwareKey(
                                keyEvent = keyEvent,
                                onDigit = { digit -> appendDigit(digit) },
                                onBackspace = { deleteLastDigit() },
                            )
                        }
                    },
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = {
                            if (!isBusy) {
                                currentOnDismiss()
                            }
                        },
                        enabled = !isBusy,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Hủy",
                            tint = if (isBusy) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                    Text(
                        text = "Mã khóa",
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = 24.dp, vertical = 16.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth(),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(20.dp),
                    ) {
                        Column(
                            modifier = Modifier.semantics {
                                liveRegion = LiveRegionMode.Polite
                            },
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            ShieldPose(
                                pose = ShieldPoseKind.PRIVACY,
                                size = 64.dp,
                            )

                            if (stepIndicatorText != null) {
                                Box(
                                    modifier = Modifier
                                        .clip(CircleShape)
                                        .background(colors.accent.copy(alpha = 0.12f), CircleShape)
                                        .padding(horizontal = 10.dp, vertical = 3.dp),
                                ) {
                                    Text(
                                        text = stepIndicatorText,
                                        style = typography.captionSemibold.copy(
                                            fontFeatureSettings = "tnum",
                                        ),
                                        color = colors.accentText,
                                    )
                                }
                            }

                            Text(
                                text = headerTitle,
                                style = typography.title3,
                                color = colors.textPrimary,
                                textAlign = TextAlign.Center,
                                modifier = Modifier.semantics { heading() },
                            )

                            Text(
                                text = headerSubtitle,
                                style = typography.detail,
                                color = colors.textSecondary,
                                textAlign = TextAlign.Center,
                                modifier = Modifier.widthIn(max = 300.dp),
                            )
                        }

                        PasscodeDotIndicators(
                            filledCount = digits.length,
                            totalCount = PASSCODE_LENGTH,
                            shakeTrigger = shakeTrigger,
                        )

                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 28.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            when {
                                isBusy -> {
                                    Row(
                                        modifier = Modifier.semantics(mergeDescendants = true) {
                                            liveRegion = LiveRegionMode.Polite
                                        },
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(18.dp),
                                            color = colors.accent,
                                            strokeWidth = 2.dp,
                                        )
                                        Text(
                                            text = "Đang kiểm tra…",
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                        )
                                    }
                                }
                                activeLockoutSeconds > 0 -> {
                                    RateLimitCountdownBanner(
                                        message = "Nhập sai mã khóa quá nhiều lần.",
                                        remainingSeconds = activeLockoutSeconds,
                                        totalSeconds = activeLockoutTotalSeconds,
                                    )
                                }
                                errorMessage != null -> {
                                    Text(
                                        text = errorMessage.orEmpty(),
                                        style = typography.detailMedium,
                                        color = colors.statusCritical,
                                        textAlign = TextAlign.Center,
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Assertive
                                        },
                                    )
                                }
                                else -> {
                                    Spacer(modifier = Modifier.height(24.dp))
                                }
                            }
                        }

                        PasscodeNumericKeypad(
                            showBiometricButton = step == PasscodeStep.UNLOCK && canUseBiometrics,
                            biometricLabel = biometricLabel,
                            digitsEnabled = !isBusy && !isDigitEntryLockedOut,
                            biometricsEnabled = !isBusy,
                            backspaceEnabled = !isBusy && digits.isNotEmpty(),
                            onDigitClick = { digit -> appendDigit(digit) },
                            onBiometricClick = { startBiometrics() },
                            onBackspaceClick = { deleteLastDigit() },
                        )

                        when (step) {
                            PasscodeStep.CONFIRM -> {
                                TextButton(
                                    onClick = {
                                        digits = ""
                                        draftPasscode = ""
                                        errorMessage = null
                                        step = PasscodeStep.CREATE
                                    },
                                    enabled = !isBusy,
                                    modifier = Modifier.defaultMinSize(
                                        minHeight = AppLayout.minTouchTarget,
                                    ),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        Icon(
                                            painter = painterResource(
                                                id = R.drawable.ic_keben_chevron_right,
                                            ),
                                            contentDescription = null,
                                            tint = if (isBusy) colors.textTertiary else colors.accentText,
                                            modifier = Modifier
                                                .size(16.dp)
                                                .graphicsLayer { rotationZ = 180f },
                                        )
                                        Text(
                                            text = "Quay lại",
                                            style = typography.detailMedium,
                                            color = if (isBusy) colors.textTertiary else colors.accentText,
                                        )
                                    }
                                }
                            }
                            PasscodeStep.UNLOCK,
                            PasscodeStep.CURRENT -> {
                                TextButton(
                                    onClick = { showsForgotPasscodeDialog = true },
                                    enabled = !isBusy,
                                    modifier = Modifier.defaultMinSize(
                                        minHeight = AppLayout.minTouchTarget,
                                    ),
                                ) {
                                    Text(
                                        text = "Quên mã khóa?",
                                        style = typography.detailMedium,
                                        color = if (isBusy) colors.textTertiary else colors.accentText,
                                    )
                                }
                            }
                            PasscodeStep.CREATE -> {
                                Spacer(modifier = Modifier.height(8.dp))
                            }
                        }
                    }
                }
            }

            if (showsForgotPasscodeDialog) {
                ForgotPasscodeDialog(
                    canUseBiometricsForUnlock = step == PasscodeStep.UNLOCK && canUseBiometrics,
                    biometricLabel = biometricLabel,
                    onDismiss = { showsForgotPasscodeDialog = false },
                )
            }
        }
    }
}

@Composable
private fun PasscodeDotIndicators(
    filledCount: Int,
    totalCount: Int,
    shakeTrigger: Int,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current

    Row(
        modifier = modifier
            .horizontalShake(triggerKey = shakeTrigger)
            .padding(vertical = 6.dp)
            .clearAndSetSemantics {
                contentDescription = "Đã nhập $filledCount trên $totalCount chữ số"
                stateDescription = "$filledCount trên $totalCount chữ số"
            },
        horizontalArrangement = Arrangement.spacedBy(keypadDotSpacing),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for (index in 0 until totalCount) {
            val isFilled = index < filledCount
            val dotScaleState = animateFloatAsState(
                targetValue = if (isFilled && !reduceMotion) DOT_FILLED_SCALE else 1f,
                animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                label = "passcodeDotScale",
            )
            val fillColor = if (isFilled) colors.accent else Color.Transparent
            val borderColor = if (isFilled) {
                colors.accent
            } else {
                colors.textSecondary.copy(alpha = 0.45f)
            }

            Box(
                modifier = Modifier
                    .size(keypadDotDiameter)
                    .graphicsLayer {
                        val dotScale = dotScaleState.value
                        scaleX = dotScale
                        scaleY = dotScale
                    }
                    .clip(CircleShape)
                    .background(fillColor, CircleShape)
                    .border(BorderStroke(2.dp, borderColor), CircleShape),
            )
        }
    }
}

@Composable
private fun PasscodeNumericKeypad(
    showBiometricButton: Boolean,
    biometricLabel: String,
    digitsEnabled: Boolean,
    biometricsEnabled: Boolean,
    backspaceEnabled: Boolean,
    onDigitClick: (String) -> Unit,
    onBiometricClick: () -> Unit,
    onBackspaceClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val fontScale = LocalDensity.current.fontScale.coerceIn(1f, 1.3f)
    val buttonSize = keypadBaseButtonSize * fontScale

    Column(
        modifier = modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(keypadRowSpacing),
    ) {
        passcodeKeypadRows.forEach { rowDigits ->
            Row(
                horizontalArrangement = Arrangement.spacedBy(keypadColumnSpacing),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                rowDigits.forEach { digit ->
                    PasscodeDigitButton(
                        digit = digit,
                        size = buttonSize,
                        enabled = digitsEnabled,
                        onClick = { onDigitClick(digit) },
                    )
                }
            }
        }

        Row(
            horizontalArrangement = Arrangement.spacedBy(keypadColumnSpacing),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (showBiometricButton) {
                PasscodeActionButton(
                    iconRes = R.drawable.ic_keben_fingerprint,
                    accessibilityLabel = "Mở khóa bằng $biometricLabel",
                    tint = if (biometricsEnabled) colors.accentText else colors.textTertiary,
                    size = buttonSize,
                    iconSize = 28.dp,
                    enabled = biometricsEnabled,
                    onClick = onBiometricClick,
                )
            } else {
                Spacer(modifier = Modifier.size(buttonSize))
            }

            PasscodeDigitButton(
                digit = "0",
                size = buttonSize,
                enabled = digitsEnabled,
                onClick = { onDigitClick("0") },
            )

            PasscodeActionButton(
                iconRes = R.drawable.ic_keben_backspace,
                accessibilityLabel = "Xóa chữ số vừa nhập",
                tint = if (backspaceEnabled) colors.textSecondary else colors.textTertiary,
                size = buttonSize,
                iconSize = 24.dp,
                enabled = backspaceEnabled,
                onClick = onBackspaceClick,
            )
        }
    }
}

@Composable
private fun PasscodeDigitButton(
    digit: String,
    size: Dp,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !reduceMotion) KEYPAD_DIGIT_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "passcodeDigitScale",
    )

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier
            .size(size)
            .graphicsLayer {
                val scale = scaleState.value
                scaleX = scale
                scaleY = scale
                alpha = if (enabled) 1f else 0.45f
            }
            .semantics {
                role = Role.Button
                contentDescription = digit
            },
        shape = CircleShape,
        color = colors.pillTrackBackground,
        contentColor = colors.textPrimary,
        border = if (isHighContrast) BorderStroke(1.dp, colors.cardStroke) else null,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
        interactionSource = interactionSource,
    ) {
        Box(contentAlignment = Alignment.Center) {
            Text(
                text = digit,
                style = typography.title.copy(
                    fontWeight = typography.bodyMedium.fontWeight,
                    fontFeatureSettings = "tnum",
                ),
                color = colors.textPrimary,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun PasscodeActionButton(
    iconRes: Int,
    accessibilityLabel: String,
    tint: Color,
    size: Dp,
    iconSize: Dp,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !reduceMotion) KEYPAD_ACTION_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "passcodeActionScale",
    )

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier
            .size(size)
            .graphicsLayer {
                val scale = scaleState.value
                scaleX = scale
                scaleY = scale
                alpha = if (enabled) 1f else 0.45f
            }
            .semantics {
                role = Role.Button
                contentDescription = accessibilityLabel
            },
        shape = CircleShape,
        color = Color.Transparent,
        contentColor = tint,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
        interactionSource = interactionSource,
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                painter = painterResource(id = iconRes),
                contentDescription = null,
                tint = tint,
                modifier = Modifier.size(iconSize),
            )
        }
    }
}

@Composable
private fun ForgotPasscodeDialog(
    canUseBiometricsForUnlock: Boolean,
    biometricLabel: String,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val message = if (canUseBiometricsForUnlock) {
        "Bạn có thể dùng $biometricLabel để mở khóa ngay, hoặc liên hệ tư vấn viên trường để đặt lại mã."
    } else {
        "Liên hệ tư vấn viên hoặc quản trị viên trường để được hỗ trợ đặt lại mã."
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Quên mã khóa?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = message,
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Đã hiểu",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        },
    )
}

private suspend fun verifyPasscodeAgainstSharedSources(
    code: String,
    appState: AppState,
    vault: EvidenceVaultStore,
): PasscodeVerificationOutcome {
    val currentServerHasPasscode = appState.currentSession?.hasPasscode == true
    if (currentServerHasPasscode) {
        return try {
            val valid = appState.verifyPasscode(code)
            if (valid) {
                try {
                    vault.syncSharedPasscodeIfNeeded(code)
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (_: Exception) {
                }
                PasscodeVerificationOutcome(matched = true, needsSetup = false)
            } else {
                PasscodeVerificationOutcome(matched = false, needsSetup = false)
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (apiError: ApiError) {
            if (apiError is ApiError.Server && apiError.statusCode == 404) {
                withContext(Dispatchers.IO) {
                    if (vault.hasSharedPasscode.value) {
                        vault.clearSharedPasscode()
                    }
                    appState.currentSession?.userId?.let { userId ->
                        appState.clearPasscodeFlagAfterServerReset(userId)
                    }
                }
                return PasscodeVerificationOutcome(matched = false, needsSetup = true)
            }
            if (apiError is ApiError.RateLimited) {
                return PasscodeVerificationOutcome(
                    matched = false,
                    needsSetup = false,
                    errorMessage = apiError.message,
                    lockoutSeconds = apiError.retryAfterSeconds?.coerceAtLeast(0) ?: 0,
                )
            }
            if (apiError is ApiError.Server && apiError.statusCode >= 500 && vault.hasSharedPasscode.value) {
                if (vault.verifySharedPasscode(code)) {
                    return PasscodeVerificationOutcome(
                        matched = true,
                        needsSetup = false,
                        usedOfflineFallback = true,
                    )
                }
                val remaining = vault.sharedPasscodeLockoutRemainingSeconds.value
                if (remaining > 0) {
                    return PasscodeVerificationOutcome(
                        matched = false,
                        needsSetup = false,
                        errorMessage = VaultError.LockoutActive(remaining).message,
                        lockoutSeconds = remaining,
                        usedOfflineFallback = true,
                    )
                }
                return PasscodeVerificationOutcome(
                    matched = false,
                    needsSetup = false,
                    errorMessage = apiError.message,
                    usedOfflineFallback = true,
                )
            }
            PasscodeVerificationOutcome(
                matched = false,
                needsSetup = false,
                errorMessage = apiError.message,
            )
        } catch (_: IOException) {
            if (vault.hasSharedPasscode.value) {
                if (vault.verifySharedPasscode(code)) {
                    return PasscodeVerificationOutcome(
                        matched = true,
                        needsSetup = false,
                        usedOfflineFallback = true,
                    )
                }
                val remaining = vault.sharedPasscodeLockoutRemainingSeconds.value
                if (remaining > 0) {
                    return PasscodeVerificationOutcome(
                        matched = false,
                        needsSetup = false,
                        errorMessage = VaultError.LockoutActive(remaining).message,
                        lockoutSeconds = remaining,
                        usedOfflineFallback = true,
                    )
                }
            }
            PasscodeVerificationOutcome(
                matched = false,
                needsSetup = false,
                errorMessage = "Không thể kết nối tới máy chủ để kiểm tra mã khóa.",
                usedOfflineFallback = vault.hasSharedPasscode.value,
            )
        } catch (_: Exception) {
            PasscodeVerificationOutcome(
                matched = false,
                needsSetup = false,
                errorMessage = "Không kiểm tra được mã khóa. Thử lại.",
            )
        }
    }

    if (vault.hasSharedPasscode.value) {
        val matched = vault.verifySharedPasscode(code)
        if (matched) {
            try {
                appState.setPasscode(currentPasscode = null, newPasscode = code)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
            }
            return PasscodeVerificationOutcome(
                matched = true,
                needsSetup = false,
                usedOfflineFallback = true,
            )
        }
        val remaining = vault.sharedPasscodeLockoutRemainingSeconds.value
        if (remaining > 0) {
            return PasscodeVerificationOutcome(
                matched = false,
                needsSetup = false,
                errorMessage = VaultError.LockoutActive(remaining).message,
                lockoutSeconds = remaining,
                usedOfflineFallback = true,
            )
        }
        return PasscodeVerificationOutcome(
            matched = false,
            needsSetup = false,
            usedOfflineFallback = true,
        )
    }

    return PasscodeVerificationOutcome(matched = false, needsSetup = true)
}

private fun initialStepForMode(mode: PasscodeSheetMode): PasscodeStep = when (mode) {
    PasscodeSheetMode.UNLOCK -> PasscodeStep.UNLOCK
    PasscodeSheetMode.SETUP -> PasscodeStep.CREATE
    PasscodeSheetMode.CHANGE -> PasscodeStep.CURRENT
}

private fun handlePasscodeHardwareKey(
    keyEvent: KeyEvent,
    onDigit: (String) -> Unit,
    onBackspace: () -> Unit,
): Boolean {
    if (keyEvent.type != KeyEventType.KeyDown) {
        return false
    }
    if (keyEvent.isCtrlPressed || keyEvent.isAltPressed || keyEvent.isMetaPressed) {
        return false
    }
    val mappedDigit = when (keyEvent.key) {
        Key.Zero, Key.NumPad0 -> "0"
        Key.One, Key.NumPad1 -> "1"
        Key.Two, Key.NumPad2 -> "2"
        Key.Three, Key.NumPad3 -> "3"
        Key.Four, Key.NumPad4 -> "4"
        Key.Five, Key.NumPad5 -> "5"
        Key.Six, Key.NumPad6 -> "6"
        Key.Seven, Key.NumPad7 -> "7"
        Key.Eight, Key.NumPad8 -> "8"
        Key.Nine, Key.NumPad9 -> "9"
        Key.Backspace, Key.Delete -> {
            onBackspace()
            return true
        }
        else -> {
            val codePoint = keyEvent.utf16CodePoint
            if (codePoint in '0'.code..'9'.code) {
                codePoint.toChar().toString()
            } else {
                null
            }
        }
    }
    if (mappedDigit != null) {
        onDigit(mappedDigit)
        return true
    }
    return false
}

private fun resolvePasscodeErrorMessage(
    error: Throwable,
    appState: AppState,
): String = when (error) {
    is ApiError -> error.message
    is IOException -> appState.networkErrorMessage(error)
    is VaultError -> error.message
    else -> error.message?.takeIf { text -> text.isNotBlank() }
        ?: "Không thể lưu mã khóa lúc này. Vui lòng thử lại."
}

internal fun Context.findHostFragmentActivity(): FragmentActivity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is FragmentActivity) {
            return current
        }
        current = current.baseContext
    }
    return current as? FragmentActivity
}
