package com.keben.app.features.settings

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.provider.Settings
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.keBenColors
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.VaultError
import com.keben.app.features.vault.VaultUnlockResult
import com.keben.app.features.vault.VerifiedPinRemovalToken
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val MIN_VAULT_PIN_LENGTH = 4
private const val MAX_VAULT_PIN_LENGTH = 12
private const val PIN_LOCKOUT_POLL_INTERVAL_MS = 1_000L

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VaultPinSettingsSheet(
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val hasPin by vault.hasPin.collectAsStateWithLifecycle()
    val isUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()
    val hasExistingVaultData by vault.hasExistingVaultData.collectAsStateWithLifecycle()
    val pinLockoutRemaining by vault.pinLockoutRemainingSeconds.collectAsStateWithLifecycle()
    val canUseBiometrics by vault.canUseBiometrics.collectAsStateWithLifecycle()
    val biometricLabel = remember(biometrics) { biometrics.label() }

    var currentPin by remember { mutableStateOf("") }
    var newPin by remember { mutableStateOf("") }
    var confirmPin by remember { mutableStateOf("") }
    var showCurrentPin by remember { mutableStateOf(false) }
    var showNewPin by remember { mutableStateOf(false) }
    var showConfirmPin by remember { mutableStateOf(false) }
    var pinMessage by remember { mutableStateOf<String?>(null) }
    var pinError by remember { mutableStateOf<String?>(null) }
    var isAuthenticatingVault by remember { mutableStateOf(false) }
    var isSavingPin by remember { mutableStateOf(false) }
    var isVerifyingRemoval by remember { mutableStateOf(false) }
    var isRemovingPin by remember { mutableStateOf(false) }
    var showsRemovePinConfirm by remember { mutableStateOf(false) }
    var verifiedRemovalToken by remember { mutableStateOf<VerifiedPinRemovalToken?>(null) }
    var verifyRemovalJob by remember { mutableStateOf<Job?>(null) }
    var biometricAuthJob by remember { mutableStateOf<Job?>(null) }
    var savePinJob by remember { mutableStateOf<Job?>(null) }
    var removePinJob by remember { mutableStateOf<Job?>(null) }
    var previousUnlocked by remember { mutableStateOf(isUnlocked) }
    var previousPinLockoutRemaining by remember { mutableIntStateOf(pinLockoutRemaining) }
    var pinLockoutTotalSeconds by remember { mutableIntStateOf(0) }

    val requiresBiometricUnlockToSetPin = !hasPin && canUseBiometrics && !isUnlocked
    val isBlockedByExistingProtectedVault = !hasPin && !canUseBiometrics && !isUnlocked && hasExistingVaultData
    val isMutatingPin = isSavingPin || isVerifyingRemoval || isRemovingPin
    val isBusy = isAuthenticatingVault || isMutatingPin
    val isBusyState = rememberUpdatedState(isBusy)
    val isSheetDisposed = remember { AtomicBoolean(false) }
    val isPinLockedOut = hasPin && pinLockoutRemaining > 0
    val canSavePin = !isBusy &&
        !isBlockedByExistingProtectedVault &&
        !isPinLockedOut &&
        (!hasPin || currentPin.trim().isNotEmpty()) &&
        newPin.length in MIN_VAULT_PIN_LENGTH..MAX_VAULT_PIN_LENGTH &&
        confirmPin == newPin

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

    fun hidePinVisibility() {
        showCurrentPin = false
        showNewPin = false
        showConfirmPin = false
    }

    fun clearUnsubmittedPinInputs() {
        currentPin = ""
        newPin = ""
        confirmPin = ""
        hidePinVisibility()
        showsRemovePinConfirm = false
        focusManager.clearFocus(force = true)
    }

    fun resetPinInputs() {
        currentPin = ""
        newPin = ""
        confirmPin = ""
        hidePinVisibility()
        showsRemovePinConfirm = false
        verifiedRemovalToken = null
        vault.invalidatePendingPinRemoval()
        focusManager.clearFocus(force = true)
    }

    fun clearFields(cancelBiometricAuth: Boolean = false) {
        verifyRemovalJob?.cancel()
        verifyRemovalJob = null
        savePinJob?.cancel()
        savePinJob = null
        removePinJob?.cancel()
        removePinJob = null
        if (cancelBiometricAuth) {
            biometricAuthJob?.cancel()
            biometricAuthJob = null
            isAuthenticatingVault = false
        }
        isSavingPin = false
        isVerifyingRemoval = false
        isRemovingPin = false
        resetPinInputs()
    }

    fun authenticateVaultForPinSetup() {
        if (isBusy) {
            return
        }
        val hostActivity = context.findHostFragmentActivity()
        if (hostActivity == null) {
            pinError = "Không thể mở xác thực sinh trắc học trên thiết bị này."
            return
        }
        pinMessage = null
        pinError = null
        biometricAuthJob?.cancel()
        isAuthenticatingVault = true
        biometricAuthJob = coroutineScope.launch {
            try {
                var biometricOutcome: BiometricOutcome? = null
                val unlockResult = vault.unlockWithBiometrics(
                    activity = hostActivity,
                    biometrics = biometrics,
                    title = "Mở khóa Két bằng chứng",
                    subtitle = "Xác thực sinh trắc học để đặt mã PIN cho Két bằng chứng.",
                    onOutcome = { outcome -> biometricOutcome = outcome },
                )
                when {
                    unlockResult is VaultUnlockResult.Unlocked -> {
                        AppHaptics.success(view)
                        pinMessage = "Đã mở khóa Két. Bạn có thể đặt mã PIN mới."
                    }
                    unlockResult is VaultUnlockResult.CorruptedData -> {
                        AppHaptics.error(view)
                        pinError = VaultError.CorruptedData.message
                    }
                    biometricOutcome == BiometricOutcome.CANCELLED -> {
                        pinError = "Đã hủy xác thực $biometricLabel."
                    }
                    biometricOutcome == BiometricOutcome.UNAVAILABLE -> {
                        vault.refreshBiometricsStateAsync()
                        pinError = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                            ?: "$biometricLabel hiện không khả dụng trên thiết bị này."
                    }
                    else -> {
                        AppHaptics.error(view)
                        pinError = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                            ?: "Không thể mở khóa Két bằng sinh trắc học."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isAuthenticatingVault = false
                biometricAuthJob = null
            }
        }
    }

    fun submitSaveVaultPin() {
        if (isBusy || isBlockedByExistingProtectedVault || isPinLockedOut) {
            return
        }
        focusManager.clearFocus()
        pinMessage = null
        pinError = null

        val cleanPin = newPin.trim()
        val cleanConfirm = confirmPin.trim()
        if (
            cleanPin.length !in MIN_VAULT_PIN_LENGTH..MAX_VAULT_PIN_LENGTH ||
            !cleanPin.all { character -> character in '0'..'9' }
        ) {
            AppHaptics.error(view)
            pinError = "Mã PIN cần từ 4 đến 12 chữ số."
            return
        }
        if (cleanPin != cleanConfirm) {
            AppHaptics.error(view)
            pinError = "Hai lần nhập mã PIN chưa khớp."
            return
        }

        savePinJob?.cancel()
        savePinJob = coroutineScope.launch {
            try {
                if (requiresBiometricUnlockToSetPin) {
                    val hostActivity = context.findHostFragmentActivity()
                    if (hostActivity == null) {
                        pinError = "Không thể mở xác thực sinh trắc học trên thiết bị này."
                        return@launch
                    }
                    isAuthenticatingVault = true
                    var biometricOutcome: BiometricOutcome? = null
                    val unlockResult = try {
                        vault.unlockWithBiometrics(
                            activity = hostActivity,
                            biometrics = biometrics,
                            title = "Mở khóa Két bằng chứng",
                            subtitle = "Xác thực sinh trắc học để đặt mã PIN cho Két bằng chứng.",
                            onOutcome = { outcome -> biometricOutcome = outcome },
                        )
                    } finally {
                        isAuthenticatingVault = false
                    }
                    when {
                        unlockResult is VaultUnlockResult.Unlocked -> Unit
                        unlockResult is VaultUnlockResult.CorruptedData -> {
                            AppHaptics.error(view)
                            pinError = VaultError.CorruptedData.message
                            return@launch
                        }
                        biometricOutcome == BiometricOutcome.CANCELLED -> {
                            pinError = "Cần xác thực $biometricLabel trước khi đặt mã PIN Két."
                            return@launch
                        }
                        biometricOutcome == BiometricOutcome.UNAVAILABLE -> {
                            vault.refreshBiometricsStateAsync()
                            pinError = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                                ?: "$biometricLabel hiện không khả dụng trên thiết bị này."
                            return@launch
                        }
                        else -> {
                            AppHaptics.error(view)
                            pinError = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                                ?: "Không thể mở khóa Két bằng sinh trắc học."
                            return@launch
                        }
                    }
                    if (!vault.isUnlocked.value) {
                        AppHaptics.error(view)
                        pinError = "Không thể mở khóa Két bằng sinh trắc học."
                        return@launch
                    }
                }

                isSavingPin = true
                try {
                    val existingPin = if (vault.hasPin.value) currentPin else null
                    withContext(NonCancellable) {
                        vault.configurePinFromSettings(
                            currentPin = existingPin,
                            newPin = cleanPin,
                        )
                    }
                    if (!isSheetDisposed.get()) {
                        resetPinInputs()
                        AppHaptics.success(view)
                        pinMessage = "Đã lưu mã PIN cho Két bằng chứng."
                    }
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (error: VaultError) {
                    if (!isSheetDisposed.get()) {
                        AppHaptics.error(view)
                        pinError = error.message
                    }
                } catch (error: Exception) {
                    if (!isSheetDisposed.get()) {
                        AppHaptics.error(view)
                        pinError = error.message?.takeIf { text -> text.isNotBlank() }
                            ?: "Không thể lưu mã PIN cho Két bằng chứng."
                    }
                } finally {
                    if (!isSheetDisposed.get()) {
                        isSavingPin = false
                    }
                }
            } finally {
                if (!isSheetDisposed.get()) {
                    savePinJob = null
                }
            }
        }
    }

    fun requestRemoveVaultPin() {
        if (isBusy || isPinLockedOut) {
            return
        }
        focusManager.clearFocus()
        val candidate = currentPin
        verifyRemovalJob?.cancel()
        isVerifyingRemoval = true
        pinError = null
        pinMessage = null
        verifyRemovalJob = coroutineScope.launch {
            try {
                vault.refreshBiometricsStateAsync()
                if (!vault.canUseBiometrics.value) {
                    pinError = "Thiết bị chưa bật sinh trắc học nên không thể xóa mã PIN Két."
                    pinMessage = null
                    return@launch
                }
                val token = vault.verifyPinForRemoval(candidate)
                verifiedRemovalToken = token
                pinError = null
                showsRemovePinConfirm = true
            } catch (cancellation: CancellationException) {
                verifiedRemovalToken = null
                vault.invalidatePendingPinRemoval()
                throw cancellation
            } catch (_: VaultError.InvalidCurrentPin) {
                verifiedRemovalToken = null
                AppHaptics.error(view)
                pinError = "Nhập đúng mã PIN hiện tại trước khi xóa."
                pinMessage = null
            } catch (error: VaultError) {
                verifiedRemovalToken = null
                AppHaptics.error(view)
                pinError = error.message
                pinMessage = null
            } catch (error: Exception) {
                verifiedRemovalToken = null
                AppHaptics.error(view)
                pinError = error.message?.takeIf { text -> text.isNotBlank() }
                    ?: "Không thể xác minh mã PIN hiện tại."
                pinMessage = null
            } finally {
                isVerifyingRemoval = false
                verifyRemovalJob = null
            }
        }
    }

    fun confirmRemoveVaultPin() {
        if (isBusy) {
            return
        }
        showsRemovePinConfirm = false
        pinMessage = null
        pinError = null
        val pendingToken = verifiedRemovalToken
        val submittedCurrentPin = currentPin
        verifiedRemovalToken = null
        isRemovingPin = true
        removePinJob?.cancel()
        removePinJob = coroutineScope.launch {
            try {
                vault.refreshBiometricsStateAsync()
                if (!vault.canUseBiometrics.value) {
                    vault.invalidatePendingPinRemoval()
                    if (!isSheetDisposed.get()) {
                        pinError = "Thiết bị chưa bật sinh trắc học nên không thể xóa mã PIN Két."
                    }
                    return@launch
                }
                val activeToken = pendingToken ?: vault.verifyPinForRemoval(submittedCurrentPin)
                val hasSlot = withContext(Dispatchers.IO) {
                    vault.hasBiometricKeySlot()
                }
                if (!hasSlot && vault.hasExistingVaultData.value) {
                    val hostActivity = context.findHostFragmentActivity()
                    if (hostActivity == null) {
                        vault.invalidatePendingPinRemoval()
                        if (!isSheetDisposed.get()) {
                            pinError = "Không thể mở xác thực sinh trắc học trên thiết bị này."
                        }
                        return@launch
                    }
                    val bound = vault.bindBiometricKeySlotForPinRemoval(
                        activity = hostActivity,
                        biometrics = biometrics,
                        token = activeToken,
                        title = "Xác thực sinh trắc học",
                        subtitle = "Xác thực sinh trắc học trước khi xóa mã PIN Két.",
                    )
                    if (!bound) {
                        vault.invalidatePendingPinRemoval()
                        if (!isSheetDisposed.get()) {
                            pinError = biometrics.lastErrorMessage()?.takeIf { text -> text.isNotBlank() }
                                ?: "Cần xác thực sinh trắc học trước khi xóa mã PIN Két."
                        }
                        return@launch
                    }
                }
                withContext(NonCancellable) {
                    withContext(Dispatchers.IO) {
                        vault.completePinRemoval(activeToken)
                    }
                }
                if (!isSheetDisposed.get()) {
                    resetPinInputs()
                    AppHaptics.success(view)
                    pinMessage = "Đã xóa mã PIN Két."
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: VaultError) {
                if (!isSheetDisposed.get()) {
                    AppHaptics.error(view)
                    pinError = error.message
                }
            } catch (error: Exception) {
                if (!isSheetDisposed.get()) {
                    AppHaptics.error(view)
                    pinError = error.message?.takeIf { text -> text.isNotBlank() }
                        ?: "Không thể xóa mã PIN Két lúc này."
                }
            } finally {
                if (!isSheetDisposed.get()) {
                    isRemovingPin = false
                    removePinJob = null
                }
            }
        }
    }

    LaunchedEffect(vault) {
        vault.hydrateInitialStateIfNeeded()
        vault.refreshBiometricsStateAsync()
        vault.refreshLockoutState()
    }

    LaunchedEffect(isUnlocked) {
        if (previousUnlocked && !isUnlocked) {
            clearFields()
        }
        previousUnlocked = isUnlocked
    }

    LaunchedEffect(pinLockoutRemaining) {
        if (pinLockoutRemaining > pinLockoutTotalSeconds) {
            pinLockoutTotalSeconds = pinLockoutRemaining
        } else if (pinLockoutRemaining == 0) {
            pinLockoutTotalSeconds = 0
            if (previousPinLockoutRemaining > 0) {
                pinError = null
            }
        }
        previousPinLockoutRemaining = pinLockoutRemaining
    }

    LaunchedEffect(pinLockoutRemaining > 0) {
        if (pinLockoutRemaining <= 0) {
            return@LaunchedEffect
        }
        while (isActive) {
            delay(PIN_LOCKOUT_POLL_INTERVAL_MS)
            val remaining = vault.pinLockoutRemainingSeconds.value
            if (remaining <= 0) {
                break
            }
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> {
                    vault.refreshLockoutState()
                    coroutineScope.launch {
                        vault.refreshBiometricsStateAsync()
                    }
                }
                Lifecycle.Event.ON_PAUSE -> {
                    when {
                        isAuthenticatingVault -> hidePinVisibility()
                        isSavingPin || isRemovingPin -> clearUnsubmittedPinInputs()
                        else -> clearFields(cancelBiometricAuth = false)
                    }
                }
                Lifecycle.Event.ON_STOP -> {
                    if (isSavingPin || isRemovingPin) {
                        clearUnsubmittedPinInputs()
                    } else {
                        clearFields(cancelBiometricAuth = true)
                    }
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            isSheetDisposed.set(true)
            lifecycleOwner.lifecycle.removeObserver(observer)
            verifyRemovalJob?.cancel()
            verifyRemovalJob = null
            biometricAuthJob?.cancel()
            biometricAuthJob = null
            savePinJob?.cancel()
            savePinJob = null
            removePinJob?.cancel()
            removePinJob = null
            if (verifiedRemovalToken != null) {
                verifiedRemovalToken = null
                vault.invalidatePendingPinRemoval()
            }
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
        containerColor = elevatedColors.surfaceBackground,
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
            val titleText = if (hasPin) "Mã PIN Két" else "Đặt mã PIN Két"

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    )
                    .imePadding(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    Text(
                        text = titleText,
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )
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
                            contentDescription = "Đóng",
                            tint = if (isBusy) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(
                            horizontal = AppLayout.pageHorizontal,
                            vertical = AppLayout.compactSpacing,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth()
                            .padding(bottom = AppLayout.pageBottom),
                        verticalArrangement = Arrangement.spacedBy(AppLayout.itemSpacing),
                    ) {
                        AppCard(modifier = Modifier.fillMaxWidth()) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                when {
                                    isBlockedByExistingProtectedVault -> {
                                        NoticeBanner(
                                            message = "Két có dữ liệu đang khóa. Bật lại sinh trắc học trong Cài đặt thiết bị để mở.",
                                            tint = colors.statusWarning,
                                            iconRes = R.drawable.ic_keben_lock,
                                        )

                                        SecondaryCapsuleButton(
                                            text = "Mở Cài đặt",
                                            onClick = { openDeviceSecuritySettings(context) },
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                                        )
                                    }

                                    requiresBiometricUnlockToSetPin -> {
                                        Text(
                                            text = "Xác thực $biometricLabel trước khi đặt mã PIN.",
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                        )

                                        ProminentCapsuleButton(
                                            text = "Mở khóa bằng $biometricLabel",
                                            onClick = { authenticateVaultForPinSetup() },
                                            enabled = !isBusy,
                                            loading = isAuthenticatingVault,
                                            modifier = Modifier.fillMaxWidth(),
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(
                                                        id = R.drawable.ic_keben_fingerprint,
                                                    ),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            },
                                        )
                                    }

                                    else -> {
                                        if (isPinLockedOut) {
                                            RateLimitCountdownBanner(
                                                message = "Nhập sai PIN quá nhiều lần.",
                                                remainingSeconds = pinLockoutRemaining,
                                                totalSeconds = pinLockoutTotalSeconds.coerceAtLeast(
                                                    pinLockoutRemaining,
                                                ),
                                            )
                                        }

                                        if (hasPin) {
                                            PinSecureInputField(
                                                value = currentPin,
                                                onValueChange = { rawValue ->
                                                    val filtered = filterAsciiPinDigits(rawValue)
                                                    if (filtered != currentPin) {
                                                        currentPin = filtered
                                                    }
                                                    if (pinError != null) {
                                                        pinError = null
                                                    }
                                                    if (verifiedRemovalToken != null) {
                                                        verifiedRemovalToken = null
                                                        vault.invalidatePendingPinRemoval()
                                                    }
                                                },
                                                placeholder = "Mã PIN hiện tại",
                                                isVisible = showCurrentPin,
                                                onToggleVisibility = { showCurrentPin = !showCurrentPin },
                                                visibilityLabel = if (showCurrentPin) {
                                                    "Ẩn mã PIN hiện tại"
                                                } else {
                                                    "Hiện mã PIN hiện tại"
                                                },
                                                enabled = !isBusy && !isPinLockedOut,
                                                isError = false,
                                                imeAction = ImeAction.Next,
                                                onDone = {},
                                            )
                                        }

                                        PinSecureInputField(
                                            value = newPin,
                                            onValueChange = { rawValue ->
                                                val filtered = filterAsciiPinDigits(rawValue)
                                                if (filtered != newPin) {
                                                    newPin = filtered
                                                }
                                                if (pinError != null) {
                                                    pinError = null
                                                }
                                            },
                                            placeholder = "Mã PIN mới (4–12 số)",
                                            isVisible = showNewPin,
                                            onToggleVisibility = { showNewPin = !showNewPin },
                                            visibilityLabel = if (showNewPin) {
                                                "Ẩn mã PIN mới"
                                            } else {
                                                "Hiện mã PIN mới"
                                            },
                                            enabled = !isBusy && !isPinLockedOut,
                                            isError = newPin.isNotEmpty() && newPin.length < MIN_VAULT_PIN_LENGTH,
                                            imeAction = ImeAction.Next,
                                            onDone = {},
                                        )

                                        PinSecureInputField(
                                            value = confirmPin,
                                            onValueChange = { rawValue ->
                                                val filtered = filterAsciiPinDigits(rawValue)
                                                if (filtered != confirmPin) {
                                                    confirmPin = filtered
                                                }
                                                if (pinError != null) {
                                                    pinError = null
                                                }
                                            },
                                            placeholder = "Nhập lại mã PIN",
                                            isVisible = showConfirmPin,
                                            onToggleVisibility = { showConfirmPin = !showConfirmPin },
                                            visibilityLabel = if (showConfirmPin) {
                                                "Ẩn xác nhận mã PIN"
                                            } else {
                                                "Hiện xác nhận mã PIN"
                                            },
                                            enabled = !isBusy && !isPinLockedOut,
                                            isError = confirmPin.isNotEmpty() && confirmPin != newPin,
                                            imeAction = ImeAction.Done,
                                            onDone = {
                                                if (canSavePin) {
                                                    submitSaveVaultPin()
                                                }
                                            },
                                        )

                                        if (newPin.isNotEmpty() && newPin.length < MIN_VAULT_PIN_LENGTH) {
                                            Text(
                                                text = "Cần ít nhất 4 số (${newPin.length}/$MAX_VAULT_PIN_LENGTH).",
                                                style = typography.caption.copy(
                                                    fontFeatureSettings = "tnum",
                                                ),
                                                color = colors.textSecondary,
                                            )
                                        } else if (confirmPin.isNotEmpty() && confirmPin != newPin) {
                                            Row(
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                            ) {
                                                Icon(
                                                    painter = painterResource(
                                                        id = R.drawable.ic_keben_info,
                                                    ),
                                                    contentDescription = null,
                                                    tint = colors.statusWarning,
                                                    modifier = Modifier.size(16.dp),
                                                )
                                                Text(
                                                    text = "Mã PIN chưa khớp.",
                                                    style = typography.caption,
                                                    color = colors.statusWarning,
                                                )
                                            }
                                        }

                                        ProminentCapsuleButton(
                                            text = when {
                                                isSavingPin -> "Đang lưu…"
                                                hasPin -> "Cập nhật PIN"
                                                else -> "Đặt mã PIN"
                                            },
                                            onClick = { submitSaveVaultPin() },
                                            enabled = canSavePin,
                                            loading = isSavingPin,
                                            modifier = Modifier.fillMaxWidth(),
                                        )
                                    }
                                }

                                if (pinMessage != null) {
                                    NoticeBanner(
                                        message = pinMessage.orEmpty(),
                                        tint = colors.statusPositive,
                                        iconRes = R.drawable.ic_keben_check_circle,
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Polite
                                        },
                                    )
                                }

                                if (!isPinLockedOut && pinError != null) {
                                    NoticeBanner(
                                        message = pinError.orEmpty(),
                                        tint = colors.statusCritical,
                                        iconRes = R.drawable.ic_keben_warning,
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Assertive
                                        },
                                    )
                                }
                            }
                        }

                        Text(
                            text = "Mã PIN gồm 4–12 số, chỉ lưu trên máy này.",
                            style = typography.caption,
                            color = colors.textSecondary,
                            modifier = Modifier.padding(horizontal = 4.dp),
                        )

                        if (hasPin) {
                            val isProcessingRemoval = isVerifyingRemoval || isRemovingPin
                            AppCard(modifier = Modifier.fillMaxWidth()) {
                                Column(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    if (canUseBiometrics) {
                                        SecondaryCapsuleButton(
                                            text = when {
                                                isVerifyingRemoval -> "Đang kiểm tra…"
                                                isRemovingPin -> "Đang xóa…"
                                                else -> "Xóa mã PIN"
                                            },
                                            onClick = { requestRemoveVaultPin() },
                                            enabled = !isBusy &&
                                                !isPinLockedOut &&
                                                currentPin.trim().isNotEmpty(),
                                            tint = colors.statusCritical,
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                                .semantics {
                                                    if (isProcessingRemoval) {
                                                        stateDescription = "Đang xử lý"
                                                    }
                                                },
                                            leadingIcon = {
                                                if (isProcessingRemoval) {
                                                    CircularProgressIndicator(
                                                        modifier = Modifier.size(16.dp),
                                                        color = colors.statusCritical,
                                                        strokeWidth = 2.dp,
                                                    )
                                                } else {
                                                    Icon(
                                                        painter = painterResource(
                                                            id = R.drawable.ic_keben_trash,
                                                        ),
                                                        contentDescription = null,
                                                        modifier = Modifier.size(18.dp),
                                                    )
                                                }
                                            },
                                        )
                                    } else {
                                        Text(
                                            text = "Máy chưa bật sinh trắc học nên cần giữ mã PIN.",
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                        )
                                    }
                                }
                            }

                            if (canUseBiometrics) {
                                Text(
                                    text = "Nhập PIN hiện tại phía trên để xóa. Két sẽ mở bằng $biometricLabel.",
                                    style = typography.caption,
                                    color = colors.textSecondary,
                                    modifier = Modifier.padding(horizontal = 4.dp),
                                )
                            }
                        }
                    }
                }
            }

            if (showsRemovePinConfirm) {
                RemoveVaultPinConfirmDialog(
                    biometricLabel = biometricLabel,
                    onConfirm = { confirmRemoveVaultPin() },
                    onDismiss = {
                        showsRemovePinConfirm = false
                        verifiedRemovalToken = null
                        vault.invalidatePendingPinRemoval()
                    },
                )
            }
        }
    }
}

@Composable
private fun PinSecureInputField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    isVisible: Boolean,
    onToggleVisibility: () -> Unit,
    visibilityLabel: String,
    enabled: Boolean,
    isError: Boolean,
    imeAction: ImeAction,
    onDone: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    AppInputField(
        value = value,
        onValueChange = onValueChange,
        placeholder = placeholder,
        modifier = modifier
            .fillMaxWidth()
            .semantics {
                contentDescription = placeholder
            },
        singleLine = true,
        enabled = enabled,
        isError = isError,
        visualTransformation = if (isVisible) {
            VisualTransformation.None
        } else {
            PasswordVisualTransformation()
        },
        keyboardOptions = KeyboardOptions(
            keyboardType = KeyboardType.NumberPassword,
            imeAction = imeAction,
            autoCorrectEnabled = false,
        ),
        keyboardActions = KeyboardActions(
            onDone = { onDone() },
        ),
        trailingIcon = {
            IconButton(
                onClick = onToggleVisibility,
                enabled = enabled,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    painter = painterResource(
                        id = if (isVisible) R.drawable.ic_keben_eye_off else R.drawable.ic_keben_eye,
                    ),
                    contentDescription = visibilityLabel,
                    tint = if (enabled) colors.textSecondary else colors.textTertiary,
                    modifier = Modifier.size(20.dp),
                )
            }
        },
    )
}

@Composable
private fun RemoveVaultPinConfirmDialog(
    biometricLabel: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Xóa mã PIN Két?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Két sẽ chuyển sang mở khóa bằng $biometricLabel.",
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(
                onClick = onConfirm,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Xóa mã PIN",
                    style = typography.action,
                    color = colors.statusCritical,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Hủy",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

private fun openDeviceSecuritySettings(context: Context) {
    val securityIntent = Intent(Settings.ACTION_SECURITY_SETTINGS).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(securityIntent)
        return
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }

    val fallbackIntent = Intent(Settings.ACTION_SETTINGS).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(fallbackIntent)
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }
}

private fun filterAsciiPinDigits(raw: String): String {
    val builder = StringBuilder(minOf(raw.length, MAX_VAULT_PIN_LENGTH))
    for (character in raw) {
        if (character in '0'..'9') {
            builder.append(character)
            if (builder.length >= MAX_VAULT_PIN_LENGTH) {
                break
            }
        }
    }
    return builder.toString()
}
