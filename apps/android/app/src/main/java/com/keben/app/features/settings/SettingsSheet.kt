package com.keben.app.features.settings

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SheetValue
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimePicker
import androidx.compose.material3.TimePickerDefaults
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.ApiError
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.features.vault.EvidenceVaultStore
import java.io.IOException
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

private const val MAX_QUICK_REPORT_LABEL_SCALARS: Int = 40
private const val COMPACT_GATE_STACK_FONT_SCALE: Float = 1.3f
private val COMPACT_GATE_STACK_WIDTH = 340.dp
private const val NOTIFICATION_PERMISSION_DENIED_MESSAGE: String =
    "Quyền thông báo đang tắt. Bạn có thể bật lại trong Cài đặt thiết bị."
private const val GENERIC_SETTINGS_ERROR: String = "Đã có lỗi xảy ra. Vui lòng thử lại."

private enum class SettingsPage {
    MAIN,
    QUICK_REPORT_LABEL,
}

private enum class PendingNotificationPermissionAction {
    ENABLE_MESSAGES,
    ENABLE_DAILY_REMINDER,
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsSheet(
    appState: AppState,
    vault: EvidenceVaultStore,
    notifications: MessageNotificationCenter,
    biometrics: BiometricAuthenticator,
    onOpenProfile: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onOpenProfileDirectly: (() -> Unit)? = null,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val coroutineScope = rememberCoroutineScope()
    val reduceMotion = LocalReduceMotion.current

    val currentOnOpenProfile by rememberUpdatedState(onOpenProfile)
    val currentOnOpenProfileDirectly by rememberUpdatedState(onOpenProfileDirectly)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val session by appState.session.collectAsStateWithLifecycle()
    val isPasscodeUnlocked by appState.isPasscodeUnlocked.collectAsStateWithLifecycle()
    val appearance by appState.appearance.collectAsStateWithLifecycle()
    val isMessageNotificationsEnabled by notifications.isEnabled.collectAsStateWithLifecycle()
    val isNotificationPermissionDenied by notifications.isPermissionDenied.collectAsStateWithLifecycle()
    val dailyReminderEnabled by notifications.dailyReminderEnabled.collectAsStateWithLifecycle()
    val dailyReminderHour by notifications.dailyReminderHour.collectAsStateWithLifecycle()
    val dailyReminderMinute by notifications.dailyReminderMinute.collectAsStateWithLifecycle()
    val vaultHasPin by vault.hasPin.collectAsStateWithLifecycle()
    val vaultHasSharedPasscode by vault.hasSharedPasscode.collectAsStateWithLifecycle()
    val vaultIsUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()

    val isStudentAccount = session?.role == AppState.STUDENT_ROLE
    val isSettingsLocked = isStudentAccount && !isPasscodeUnlocked
    val hasSharedPasscode = (session?.hasPasscode == true) || vaultHasSharedPasscode
    val defaultQuickReportLabel = remember { UserPreferences().effectiveQuickReportLabel }

    var currentPage by remember { mutableStateOf(SettingsPage.MAIN) }
    var quickLabelDraft by remember(session?.userId) {
        mutableStateOf(session?.prefs?.quickReportLabel.orEmpty())
    }
    var isSavingQuickLabel by remember { mutableStateOf(false) }
    var quickLabelError by remember { mutableStateOf<String?>(null) }
    var showsQuickLabelDiscardConfirm by remember { mutableStateOf(false) }

    var silentVibrate by remember(session?.userId) {
        mutableStateOf(session?.prefs?.isSilentVibrateEnabled == true)
    }
    var isSavingSilentVibrate by remember { mutableStateOf(false) }

    var notificationSoundEnabled by remember(session?.userId) {
        mutableStateOf(session?.prefs?.isNotificationSoundEnabled ?: true)
    }
    var isSavingNotificationSound by remember { mutableStateOf(false) }

    var discreetNotifications by remember(session?.userId) {
        mutableStateOf(session?.prefs?.isDiscreetNotificationsEnabled == true)
    }
    var isSavingDiscreetNotifications by remember { mutableStateOf(false) }

    var prefsError by remember { mutableStateOf<String?>(null) }
    var notificationPrefsError by remember { mutableStateOf<String?>(null) }

    var pendingPermissionAction by remember {
        mutableStateOf<PendingNotificationPermissionAction?>(null)
    }
    var isUpdatingMessageNotifications by remember { mutableStateOf(false) }
    var messageNotificationStatusMessage by remember { mutableStateOf<String?>(null) }
    var reminderStatusMessage by remember { mutableStateOf<String?>(null) }
    var reminderPermissionDenied by remember { mutableStateOf(false) }

    var isAuthenticatingProfile by remember { mutableStateOf(false) }
    var profileAuthJob by remember { mutableStateOf<Job?>(null) }
    var isAuthenticatingSettingsGate by remember { mutableStateOf(false) }
    var settingsGateAuthJob by remember { mutableStateOf<Job?>(null) }
    var showsSettingsUnlockPasscodeSheet by remember { mutableStateOf(false) }

    var showsReminderTimePicker by remember { mutableStateOf(false) }
    var showsPasscodeSheet by remember { mutableStateOf(false) }
    var showsVaultPinSheet by remember { mutableStateOf(false) }
    var showsSignOutConfirm by remember { mutableStateOf(false) }
    var hadSession by remember { mutableStateOf(session != null) }

    val storedQuickLabel = session?.prefs?.quickReportLabel.orEmpty()
    val hasUnsavedQuickLabelChanges = currentPage == SettingsPage.QUICK_REPORT_LABEL &&
        session != null &&
        quickLabelDraft.trim() != storedQuickLabel
    val isBusy = isSavingQuickLabel || isAuthenticatingProfile || isAuthenticatingSettingsGate
    val preventsSheetDismiss = isBusy || hasUnsavedQuickLabelChanges
    val preventsSheetDismissState = rememberUpdatedState(preventsSheetDismiss)
    val isSheetDisposed = remember { AtomicBoolean(false) }

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )

    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !preventsSheetDismissState.value
        },
    )

    fun saveBooleanPreference(
        patch: UserPreferences,
        setSaving: (Boolean) -> Unit,
        setError: (String?) -> Unit,
        rollback: () -> Unit,
    ) {
        val expectedUserId = appState.currentSession?.userId ?: return
        setSaving(true)
        setError(null)
        appState.launchSessionTask(
            context = Dispatchers.Main.immediate,
            expectedUserId = expectedUserId,
        ) {
            try {
                appState.updatePreferences(patch)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    rollback()
                    AppHaptics.error(view)
                    setError(error.message)
                }
            } catch (error: IOException) {
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    rollback()
                    AppHaptics.error(view)
                    setError(appState.networkErrorMessage(error))
                }
            } catch (error: Exception) {
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    rollback()
                    AppHaptics.error(view)
                    setError(
                        error.message?.takeIf { text -> text.isNotBlank() }
                            ?: GENERIC_SETTINGS_ERROR,
                    )
                }
            } finally {
                if (!isSheetDisposed.get()) {
                    setSaving(false)
                }
            }
        }
    }

    fun applyMessageNotificationsEnable() {
        val activeSession = appState.currentSession
        notifications.refreshPermissionState()
        notifications.setNotificationsEnabled(enabled = true, session = activeSession)
        if (notifications.isEnabled.value) {
            reminderPermissionDenied = false
            messageNotificationStatusMessage = "Đã bật thông báo tin nhắn."
        } else {
            messageNotificationStatusMessage = NOTIFICATION_PERMISSION_DENIED_MESSAGE
        }
    }

    fun applyDailyReminderEnable(hour: Int, minute: Int) {
        if (!canPostDeviceNotifications(context)) {
            notifications.setDailyReminder(enabled = false, hour = hour, minute = minute)
            reminderPermissionDenied = true
            reminderStatusMessage = NOTIFICATION_PERMISSION_DENIED_MESSAGE
            return
        }
        reminderPermissionDenied = false
        notifications.setDailyReminder(enabled = true, hour = hour, minute = minute)
        reminderStatusMessage = formatDailyReminderScheduledMessage(hour = hour, minute = minute)
    }

    val notificationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        val action = pendingPermissionAction
        pendingPermissionAction = null
        try {
            notifications.refreshPermissionState()
            when (action) {
                PendingNotificationPermissionAction.ENABLE_MESSAGES -> {
                    if (granted) {
                        applyMessageNotificationsEnable()
                    } else {
                        notifications.setNotificationsEnabled(
                            enabled = true,
                            session = appState.currentSession,
                        )
                        messageNotificationStatusMessage = NOTIFICATION_PERMISSION_DENIED_MESSAGE
                    }
                }

                PendingNotificationPermissionAction.ENABLE_DAILY_REMINDER -> {
                    if (granted) {
                        applyDailyReminderEnable(
                            hour = dailyReminderHour,
                            minute = dailyReminderMinute,
                        )
                    } else {
                        notifications.setDailyReminder(
                            enabled = false,
                            hour = dailyReminderHour,
                            minute = dailyReminderMinute,
                        )
                        reminderPermissionDenied = true
                        reminderStatusMessage = NOTIFICATION_PERMISSION_DENIED_MESSAGE
                    }
                }

                null -> Unit
            }
        } finally {
            if (action == PendingNotificationPermissionAction.ENABLE_MESSAGES) {
                isUpdatingMessageNotifications = false
            }
        }
    }

    fun handleToggleMessageNotifications(enabled: Boolean) {
        if (isUpdatingMessageNotifications || (isStudentAccount && !appState.isPasscodeUnlocked.value)) {
            return
        }
        isUpdatingMessageNotifications = true
        messageNotificationStatusMessage = null
        reminderStatusMessage = null
        if (!enabled) {
            try {
                notifications.setNotificationsEnabled(
                    enabled = false,
                    session = appState.currentSession,
                )
                messageNotificationStatusMessage = "Đã tắt thông báo tin nhắn."
            } finally {
                isUpdatingMessageNotifications = false
            }
            return
        }
        if (
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            needsRuntimeNotificationPermission(context)
        ) {
            pendingPermissionAction = PendingNotificationPermissionAction.ENABLE_MESSAGES
            notifications.markPermissionPrompted()
            try {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            } catch (_: ActivityNotFoundException) {
                pendingPermissionAction = null
                isUpdatingMessageNotifications = false
            } catch (_: SecurityException) {
                pendingPermissionAction = null
                isUpdatingMessageNotifications = false
            }
            return
        }
        try {
            applyMessageNotificationsEnable()
        } finally {
            isUpdatingMessageNotifications = false
        }
    }

    fun handleToggleDailyReminder(enabled: Boolean) {
        if (isStudentAccount && !appState.isPasscodeUnlocked.value) {
            return
        }
        messageNotificationStatusMessage = null
        reminderStatusMessage = null
        reminderPermissionDenied = false
        if (!enabled) {
            notifications.setDailyReminder(
                enabled = false,
                hour = dailyReminderHour,
                minute = dailyReminderMinute,
            )
            reminderStatusMessage = "Đã tắt nhắc nhở hằng ngày."
            return
        }
        if (
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            needsRuntimeNotificationPermission(context)
        ) {
            pendingPermissionAction = PendingNotificationPermissionAction.ENABLE_DAILY_REMINDER
            notifications.markPermissionPrompted()
            try {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            } catch (_: ActivityNotFoundException) {
                pendingPermissionAction = null
            } catch (_: SecurityException) {
                pendingPermissionAction = null
            }
            return
        }
        applyDailyReminderEnable(hour = dailyReminderHour, minute = dailyReminderMinute)
    }

    fun handleConfirmReminderTime(hour: Int, minute: Int) {
        showsReminderTimePicker = false
        messageNotificationStatusMessage = null
        if (!dailyReminderEnabled || (isStudentAccount && !appState.isPasscodeUnlocked.value)) {
            return
        }
        applyDailyReminderEnable(hour = hour, minute = minute)
    }

    fun handleOpenProfile() {
        if (isAuthenticatingProfile || isAuthenticatingSettingsGate) {
            return
        }
        if (appState.isPasscodeUnlocked.value) {
            currentOnOpenProfileDirectly?.invoke() ?: currentOnOpenProfile()
            return
        }
        val hostActivity = context.findHostFragmentActivity()
        val effectiveHasSharedPasscode =
            (appState.currentSession?.hasPasscode == true) || vault.hasSharedPasscode.value
        if (effectiveHasSharedPasscode && biometrics.canAuthenticate() && hostActivity != null) {
            val expectedUserId = appState.currentSession?.userId
            profileAuthJob?.cancel()
            isAuthenticatingProfile = true
            profileAuthJob = coroutineScope.launch {
                try {
                    val outcome = vault.authenticateBiometrics {
                        biometrics.authenticate(
                            activity = hostActivity,
                            title = "Mở khóa Hồ sơ",
                            subtitle = "Mở khóa Hồ sơ của bạn.",
                            requireUnchangedEnrollment = true,
                            domain = BiometricGateDomain.PASSCODE,
                        )
                    }
                    if (
                        !lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED) ||
                        appState.currentSession?.userId != expectedUserId ||
                        appState.currentSession?.role != AppState.STUDENT_ROLE
                    ) {
                        return@launch
                    }
                    when (outcome) {
                        BiometricOutcome.SUCCESS -> {
                            appState.unlockPasscodeSession()
                            AppHaptics.success(view)
                            currentOnOpenProfileDirectly?.invoke() ?: currentOnOpenProfile()
                        }

                        BiometricOutcome.CANCELLED -> Unit

                        BiometricOutcome.UNAVAILABLE -> {
                            vault.refreshBiometricsStateAsync()
                            currentOnOpenProfile()
                        }

                        BiometricOutcome.FAILED -> {
                            currentOnOpenProfile()
                        }
                    }
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } finally {
                    isAuthenticatingProfile = false
                    profileAuthJob = null
                }
            }
            return
        }
        currentOnOpenProfile()
    }

    fun handleUnlockSettingsGate() {
        if (isAuthenticatingSettingsGate || isAuthenticatingProfile || appState.isPasscodeUnlocked.value) {
            return
        }
        val hostActivity = context.findHostFragmentActivity()
        val effectiveHasSharedPasscode =
            (appState.currentSession?.hasPasscode == true) || vault.hasSharedPasscode.value
        if (effectiveHasSharedPasscode && biometrics.canAuthenticate() && hostActivity != null) {
            val expectedUserId = appState.currentSession?.userId
            settingsGateAuthJob?.cancel()
            isAuthenticatingSettingsGate = true
            settingsGateAuthJob = coroutineScope.launch {
                try {
                    val outcome = vault.authenticateBiometrics {
                        biometrics.authenticate(
                            activity = hostActivity,
                            title = "Mở khóa Cài đặt",
                            subtitle = "Mở khóa để chỉnh tùy chọn và thông báo.",
                            requireUnchangedEnrollment = true,
                            domain = BiometricGateDomain.PASSCODE,
                        )
                    }
                    if (
                        !lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED) ||
                        appState.currentSession?.userId != expectedUserId ||
                        appState.currentSession?.role != AppState.STUDENT_ROLE
                    ) {
                        return@launch
                    }
                    when (outcome) {
                        BiometricOutcome.SUCCESS -> {
                            appState.unlockPasscodeSession()
                            AppHaptics.success(view)
                        }

                        BiometricOutcome.CANCELLED -> Unit

                        BiometricOutcome.UNAVAILABLE -> {
                            vault.refreshBiometricsStateAsync()
                            showsSettingsUnlockPasscodeSheet = true
                        }

                        BiometricOutcome.FAILED -> {
                            showsSettingsUnlockPasscodeSheet = true
                        }
                    }
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } finally {
                    isAuthenticatingSettingsGate = false
                    settingsGateAuthJob = null
                }
            }
            return
        }
        showsSettingsUnlockPasscodeSheet = true
    }

    fun openQuickReportLabelEditor() {
        if (isStudentAccount && !appState.isPasscodeUnlocked.value) {
            return
        }
        quickLabelDraft = session?.prefs?.quickReportLabel.orEmpty()
        quickLabelError = null
        showsQuickLabelDiscardConfirm = false
        currentPage = SettingsPage.QUICK_REPORT_LABEL
    }

    fun closeQuickReportLabelEditor() {
        if (isSavingQuickLabel) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        quickLabelDraft = session?.prefs?.quickReportLabel.orEmpty()
        quickLabelError = null
        showsQuickLabelDiscardConfirm = false
        currentPage = SettingsPage.MAIN
    }

    fun requestCloseQuickReportLabelEditor() {
        if (isSavingQuickLabel) {
            return
        }
        if (hasUnsavedQuickLabelChanges) {
            focusManager.clearFocus()
            keyboardController?.hide()
            showsQuickLabelDiscardConfirm = true
            return
        }
        closeQuickReportLabelEditor()
    }

    fun saveQuickReportLabel() {
        val activeSession = session ?: return
        if (isStudentAccount && !appState.isPasscodeUnlocked.value) {
            return
        }
        val cleanedLabel = quickLabelDraft.trim()
        val scalarCount = CaseTextFormat.unicodeScalarCount(cleanedLabel)
        val storedLabel = activeSession.prefs.quickReportLabel.orEmpty()
        if (
            isSavingQuickLabel ||
            scalarCount > MAX_QUICK_REPORT_LABEL_SCALARS ||
            cleanedLabel == storedLabel
        ) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        isSavingQuickLabel = true
        quickLabelError = null
        val expectedUserId = activeSession.userId

        appState.launchSessionTask(
            context = Dispatchers.Main.immediate,
            expectedUserId = expectedUserId,
        ) {
            try {
                appState.updatePreferences(UserPreferences(quickReportLabel = cleanedLabel))
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.success(view)
                    quickLabelDraft = cleanedLabel
                    showsQuickLabelDiscardConfirm = false
                    currentPage = SettingsPage.MAIN
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.error(view)
                    quickLabelError = error.message
                }
            } catch (error: IOException) {
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.error(view)
                    quickLabelError = appState.networkErrorMessage(error)
                }
            } catch (error: Exception) {
                if (!isSheetDisposed.get() && appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.error(view)
                    quickLabelError = error.message?.takeIf { text -> text.isNotBlank() }
                        ?: GENERIC_SETTINGS_ERROR
                }
            } finally {
                if (!isSheetDisposed.get()) {
                    isSavingQuickLabel = false
                }
            }
        }
    }

    fun syncNotificationPermissionStatus() {
        notifications.refreshPermissionState()
        val authorized = canPostDeviceNotifications(context)
        if (notifications.dailyReminderEnabled.value && !authorized) {
            notifications.setDailyReminder(
                enabled = false,
                hour = notifications.dailyReminderHour.value,
                minute = notifications.dailyReminderMinute.value,
            )
            reminderPermissionDenied = true
            reminderStatusMessage = NOTIFICATION_PERMISSION_DENIED_MESSAGE
        } else if (authorized && reminderPermissionDenied) {
            reminderPermissionDenied = false
            reminderStatusMessage = null
        }
    }

    LaunchedEffect(vault, isStudentAccount) {
        if (isStudentAccount) {
            vault.hydrateInitialStateIfNeeded()
        }
    }

    LaunchedEffect(session?.userId) {
        profileAuthJob?.cancel()
        profileAuthJob = null
        settingsGateAuthJob?.cancel()
        settingsGateAuthJob = null
        isAuthenticatingProfile = false
        isAuthenticatingSettingsGate = false
        isUpdatingMessageNotifications = false
        showsSettingsUnlockPasscodeSheet = false
        showsQuickLabelDiscardConfirm = false
        if (session != null) {
            hadSession = true
        } else if (hadSession) {
            currentOnDismiss()
            return@LaunchedEffect
        }
        currentPage = SettingsPage.MAIN
        quickLabelDraft = session?.prefs?.quickReportLabel.orEmpty()
        prefsError = null
        notificationPrefsError = null
        quickLabelError = null
        if (isStudentAccount) {
            syncNotificationPermissionStatus()
        }
    }

    LaunchedEffect(isPasscodeUnlocked, isStudentAccount, isSavingQuickLabel) {
        if (isStudentAccount && !isPasscodeUnlocked) {
            showsReminderTimePicker = false
            if (currentPage == SettingsPage.QUICK_REPORT_LABEL && !isSavingQuickLabel) {
                focusManager.clearFocus()
                keyboardController?.hide()
                quickLabelDraft = session?.prefs?.quickReportLabel.orEmpty()
                quickLabelError = null
                showsQuickLabelDiscardConfirm = false
                currentPage = SettingsPage.MAIN
            }
        }
    }

    LaunchedEffect(session?.prefs) {
        val prefs = session?.prefs ?: return@LaunchedEffect
        if (!isSavingSilentVibrate) {
            silentVibrate = prefs.isSilentVibrateEnabled
        }
        if (!isSavingNotificationSound) {
            notificationSoundEnabled = prefs.isNotificationSoundEnabled
        }
        if (!isSavingDiscreetNotifications) {
            discreetNotifications = prefs.isDiscreetNotificationsEnabled
        }
    }

    DisposableEffect(lifecycleOwner, isStudentAccount) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME && isStudentAccount) {
                syncNotificationPermissionStatus()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            isSheetDisposed.set(true)
            profileAuthJob?.cancel()
            profileAuthJob = null
            settingsGateAuthJob?.cancel()
            settingsGateAuthJob = null
            isAuthenticatingProfile = false
            isAuthenticatingSettingsGate = false
            isUpdatingMessageNotifications = false
        }
    }

    val sheetContainerColor = if (currentPage == SettingsPage.QUICK_REPORT_LABEL) {
        elevatedColors.canvasBackground
    } else {
        elevatedColors.surfaceBackground
    }

    ModalBottomSheet(
        onDismissRequest = {
            if (
                currentPage == SettingsPage.QUICK_REPORT_LABEL &&
                hasUnsavedQuickLabelChanges &&
                !isSavingQuickLabel
            ) {
                focusManager.clearFocus()
                keyboardController?.hide()
                showsQuickLabelDiscardConfirm = true
            } else if (!preventsSheetDismiss) {
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !preventsSheetDismiss,
        containerColor = sheetContainerColor,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !preventsSheetDismiss,
            shouldDismissOnClickOutside = !preventsSheetDismiss,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        BackHandler(enabled = currentPage == SettingsPage.QUICK_REPORT_LABEL) {
            requestCloseQuickReportLabelEditor()
        }

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    )
                    .imePadding(),
                contentAlignment = Alignment.TopCenter,
            ) {
                AnimatedContent(
                    targetState = currentPage,
                    transitionSpec = {
                        val spec = AppMotion.motionSpec(
                            spec = AppMotion.feedbackTween,
                            reduceMotion = reduceMotion,
                        )
                        fadeIn(animationSpec = spec) togetherWith fadeOut(animationSpec = spec)
                    },
                    label = "settingsSheetPage",
                    modifier = Modifier
                        .widthIn(max = AppLayout.sheetFormMaxWidth)
                        .fillMaxWidth(),
                ) { page ->
                    when (page) {
                        SettingsPage.MAIN -> SettingsMainContent(
                            session = session,
                            isStudentAccount = isStudentAccount,
                            isPasscodeUnlocked = isPasscodeUnlocked,
                            isSettingsLocked = isSettingsLocked,
                            isAuthenticatingProfile = isAuthenticatingProfile,
                            isAuthenticatingSettingsGate = isAuthenticatingSettingsGate,
                            appearance = appearance,
                            quickReportLabel = session?.prefs?.effectiveQuickReportLabel
                                ?: defaultQuickReportLabel,
                            silentVibrate = silentVibrate,
                            isSavingSilentVibrate = isSavingSilentVibrate,
                            prefsError = prefsError,
                            isMessageNotificationsEnabled = isMessageNotificationsEnabled,
                            isUpdatingMessageNotifications = isUpdatingMessageNotifications,
                            notificationSoundEnabled = notificationSoundEnabled,
                            isSavingNotificationSound = isSavingNotificationSound,
                            discreetNotifications = discreetNotifications,
                            isSavingDiscreetNotifications = isSavingDiscreetNotifications,
                            notificationPrefsError = notificationPrefsError,
                            dailyReminderEnabled = dailyReminderEnabled,
                            dailyReminderHour = dailyReminderHour,
                            dailyReminderMinute = dailyReminderMinute,
                            permissionDenied = reminderPermissionDenied || isNotificationPermissionDenied,
                            notificationStatusMessage =
                                messageNotificationStatusMessage ?: reminderStatusMessage,
                            hasSharedPasscode = hasSharedPasscode,
                            vaultHasPin = vaultHasPin,
                            vaultIsUnlocked = vaultIsUnlocked,
                            reduceMotion = reduceMotion,
                            onSelectAppearance = { selected ->
                                if (appearance != selected) {
                                    AppHaptics.selection(view)
                                    appState.setAppearance(selected)
                                }
                            },
                            onUnlockSettingsGate = ::handleUnlockSettingsGate,
                            onOpenQuickReportLabelEditor = ::openQuickReportLabelEditor,
                            onToggleSilentVibrate = { newValue ->
                                if (
                                    !isSettingsLocked &&
                                    newValue != silentVibrate &&
                                    !isSavingSilentVibrate
                                ) {
                                    val previous = silentVibrate
                                    AppHaptics.selection(view)
                                    silentVibrate = newValue
                                    saveBooleanPreference(
                                        patch = UserPreferences(silentVibrate = newValue),
                                        setSaving = { saving -> isSavingSilentVibrate = saving },
                                        setError = { error -> prefsError = error },
                                        rollback = { silentVibrate = previous },
                                    )
                                }
                            },
                            onToggleMessageNotifications = { newValue ->
                                if (!isSettingsLocked && !isUpdatingMessageNotifications) {
                                    AppHaptics.selection(view)
                                    handleToggleMessageNotifications(newValue)
                                }
                            },
                            onToggleNotificationSound = { newValue ->
                                if (
                                    !isSettingsLocked &&
                                    newValue != notificationSoundEnabled &&
                                    !isSavingNotificationSound
                                ) {
                                    val previous = notificationSoundEnabled
                                    AppHaptics.selection(view)
                                    notificationSoundEnabled = newValue
                                    saveBooleanPreference(
                                        patch = UserPreferences(notificationSoundOff = !newValue),
                                        setSaving = { saving ->
                                            isSavingNotificationSound = saving
                                        },
                                        setError = { error -> notificationPrefsError = error },
                                        rollback = { notificationSoundEnabled = previous },
                                    )
                                }
                            },
                            onToggleDiscreetNotifications = { newValue ->
                                if (
                                    !isSettingsLocked &&
                                    newValue != discreetNotifications &&
                                    !isSavingDiscreetNotifications
                                ) {
                                    val previous = discreetNotifications
                                    AppHaptics.selection(view)
                                    discreetNotifications = newValue
                                    saveBooleanPreference(
                                        patch = UserPreferences(discreetNotifications = newValue),
                                        setSaving = { saving ->
                                            isSavingDiscreetNotifications = saving
                                        },
                                        setError = { error -> notificationPrefsError = error },
                                        rollback = { discreetNotifications = previous },
                                    )
                                }
                            },
                            onPlayTestSound = {
                                AppHaptics.lightImpact(view)
                                notifications.playTestSound()
                            },
                            onToggleDailyReminder = { newValue ->
                                if (!isSettingsLocked) {
                                    AppHaptics.selection(view)
                                    handleToggleDailyReminder(newValue)
                                }
                            },
                            onOpenReminderTimePicker = {
                                if (!isSettingsLocked) {
                                    AppHaptics.selection(view)
                                    showsReminderTimePicker = true
                                }
                            },
                            onOpenNotificationSettings = {
                                openNotificationSystemSettings(context)
                            },
                            onOpenPasscodeSettings = {
                                showsPasscodeSheet = true
                            },
                            onOpenVaultPinSettings = {
                                showsVaultPinSheet = true
                            },
                            onLockVaultNow = {
                                vault.lock()
                                AppHaptics.success(view)
                            },
                            onOpenProfile = ::handleOpenProfile,
                            onRequestSignOut = {
                                showsSignOutConfirm = true
                            },
                            onDismiss = {
                                if (!preventsSheetDismiss) {
                                    currentOnDismiss()
                                }
                            },
                        )

                        SettingsPage.QUICK_REPORT_LABEL -> QuickReportLabelEditorContent(
                            labelDraft = quickLabelDraft,
                            defaultLabel = defaultQuickReportLabel,
                            storedLabel = storedQuickLabel,
                            hasActiveSession = session != null,
                            isSaving = isSavingQuickLabel,
                            reduceMotion = reduceMotion,
                            errorMessage = quickLabelError,
                            onDraftChange = { updated ->
                                quickLabelDraft = updated
                                if (quickLabelError != null) {
                                    quickLabelError = null
                                }
                            },
                            onClearDraft = {
                                quickLabelDraft = ""
                                if (quickLabelError != null) {
                                    quickLabelError = null
                                }
                            },
                            onSave = ::saveQuickReportLabel,
                            onBack = ::requestCloseQuickReportLabelEditor,
                        )
                    }
                }
            }

            if (showsQuickLabelDiscardConfirm) {
                DiscardQuickReportLabelConfirmDialog(
                    onDiscard = {
                        showsQuickLabelDiscardConfirm = false
                        closeQuickReportLabelEditor()
                    },
                    onContinueEditing = { showsQuickLabelDiscardConfirm = false },
                )
            }

            if (showsReminderTimePicker && (!isStudentAccount || isPasscodeUnlocked)) {
                DailyReminderTimePickerDialog(
                    initialHour = dailyReminderHour,
                    initialMinute = dailyReminderMinute,
                    onConfirm = ::handleConfirmReminderTime,
                    onDismiss = { showsReminderTimePicker = false },
                )
            }

            if (showsSignOutConfirm) {
                SignOutConfirmDialog(
                    onConfirm = {
                        showsSignOutConfirm = false
                        vault.lock()
                        appState.signOut()
                        currentOnDismiss()
                    },
                    onDismiss = { showsSignOutConfirm = false },
                )
            }
        }
    }

    if (showsSettingsUnlockPasscodeSheet) {
        val latchedUnlockMode = remember {
            if (hasSharedPasscode) PasscodeSheetMode.UNLOCK else PasscodeSheetMode.SETUP
        }
        PasscodeSheet(
            mode = latchedUnlockMode,
            appState = appState,
            vault = vault,
            biometrics = biometrics,
            reason = "Nhập mã 4 số để chỉnh tùy chọn và thông báo.",
            biometricReason = "Mở khóa để chỉnh tùy chọn và thông báo.",
            onUnlocked = {
                appState.unlockPasscodeSession()
            },
            onDismiss = { showsSettingsUnlockPasscodeSheet = false },
        )
    }

    if (showsPasscodeSheet) {
        val latchedManageMode = remember {
            if (hasSharedPasscode) PasscodeSheetMode.CHANGE else PasscodeSheetMode.SETUP
        }
        PasscodeSheet(
            mode = latchedManageMode,
            appState = appState,
            vault = vault,
            biometrics = biometrics,
            onDismiss = { showsPasscodeSheet = false },
        )
    }

    if (showsVaultPinSheet) {
        VaultPinSettingsSheet(
            vault = vault,
            biometrics = biometrics,
            onDismiss = { showsVaultPinSheet = false },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SettingsMainContent(
    session: AuthSession?,
    isStudentAccount: Boolean,
    isPasscodeUnlocked: Boolean,
    isSettingsLocked: Boolean,
    isAuthenticatingProfile: Boolean,
    isAuthenticatingSettingsGate: Boolean,
    appearance: AppAppearance,
    quickReportLabel: String,
    silentVibrate: Boolean,
    isSavingSilentVibrate: Boolean,
    prefsError: String?,
    isMessageNotificationsEnabled: Boolean,
    isUpdatingMessageNotifications: Boolean,
    notificationSoundEnabled: Boolean,
    isSavingNotificationSound: Boolean,
    discreetNotifications: Boolean,
    isSavingDiscreetNotifications: Boolean,
    notificationPrefsError: String?,
    dailyReminderEnabled: Boolean,
    dailyReminderHour: Int,
    dailyReminderMinute: Int,
    permissionDenied: Boolean,
    notificationStatusMessage: String?,
    hasSharedPasscode: Boolean,
    vaultHasPin: Boolean,
    vaultIsUnlocked: Boolean,
    reduceMotion: Boolean,
    onSelectAppearance: (AppAppearance) -> Unit,
    onUnlockSettingsGate: () -> Unit,
    onOpenQuickReportLabelEditor: () -> Unit,
    onToggleSilentVibrate: (Boolean) -> Unit,
    onToggleMessageNotifications: (Boolean) -> Unit,
    onToggleNotificationSound: (Boolean) -> Unit,
    onToggleDiscreetNotifications: (Boolean) -> Unit,
    onPlayTestSound: () -> Unit,
    onToggleDailyReminder: (Boolean) -> Unit,
    onOpenReminderTimePicker: () -> Unit,
    onOpenNotificationSettings: () -> Unit,
    onOpenPasscodeSettings: () -> Unit,
    onOpenVaultPinSettings: () -> Unit,
    onLockVaultNow: () -> Unit,
    onOpenProfile: () -> Unit,
    onRequestSignOut: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val fontScale = LocalDensity.current.fontScale

    Column(
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
            Text(
                text = "Cài đặt",
                style = typography.action,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .weight(1f)
                    .semantics { heading() },
            )
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(
                    minWidth = AppLayout.minTouchTarget,
                    minHeight = AppLayout.minTouchTarget,
                ),
            ) {
                Text(
                    text = "Xong",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = AppLayout.pageHorizontal)
                .padding(top = 8.dp, bottom = AppLayout.pageBottom),
            verticalArrangement = Arrangement.spacedBy(22.dp),
        ) {
            SettingsSection(title = "Giao diện") {
                SingleChoiceSegmentedButtonRow(
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    val options = AppAppearance.entries
                    options.forEachIndexed { index, option ->
                        val isSelected = appearance == option
                        SegmentedButton(
                            selected = isSelected,
                            onClick = { onSelectAppearance(option) },
                            shape = SegmentedButtonDefaults.itemShape(
                                index = index,
                                count = options.size,
                            ),
                            colors = SegmentedButtonDefaults.colors(
                                activeContainerColor = colors.prominentAccentFill,
                                activeContentColor = colors.onProminent,
                                activeBorderColor = colors.prominentAccentFill,
                                inactiveContainerColor = colors.cardBackground,
                                inactiveContentColor = colors.textPrimary,
                                inactiveBorderColor = colors.inputStroke,
                            ),
                            icon = {},
                            modifier = Modifier
                                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                .semantics {
                                    contentDescription = option.accessibilityLabel
                                },
                        ) {
                            Text(
                                text = option.shortLabel,
                                style = typography.detailSemibold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            if (isStudentAccount) {
                if (isSettingsLocked) {
                    SettingsPasscodeGateBanner(
                        isAuthenticating = isAuthenticatingSettingsGate,
                        onUnlockClick = onUnlockSettingsGate,
                    )
                }

                SettingsSection(title = "Tùy chọn") {
                    AppCard(
                        modifier = Modifier.fillMaxWidth(),
                        padding = PaddingValues(0.dp),
                    ) {
                        SettingsNavigationRow(
                            title = "Nút báo nhanh",
                            value = quickReportLabel,
                            enabled = !isSettingsLocked,
                            onClick = onOpenQuickReportLabelEditor,
                        )

                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(horizontal = 16.dp),
                        )

                        SettingsToggleRow(
                            title = "Tắt rung khẩn cấp",
                            checked = silentVibrate,
                            enabled = !isSettingsLocked && !isSavingSilentVibrate,
                            onCheckedChange = onToggleSilentVibrate,
                        )

                        if (!prefsError.isNullOrBlank()) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                            Text(
                                text = prefsError,
                                style = typography.detail,
                                color = colors.statusCritical,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 12.dp)
                                    .semantics {
                                        liveRegion = LiveRegionMode.Polite
                                    },
                            )
                        }
                    }
                }

                SettingsSection(
                    title = "Thông báo",
                    footer = "Ẩn tên và nội dung tin nhắn trên màn hình khóa. Phản hồi hỗ trợ luôn được giữ kín.",
                ) {
                    val reminderEnter = if (reduceMotion) {
                        EnterTransition.None
                    } else {
                        fadeIn(animationSpec = AppMotion.feedbackTween()) +
                            expandVertically(animationSpec = AppMotion.gentleSpring())
                    }
                    val reminderExit = if (reduceMotion) {
                        ExitTransition.None
                    } else {
                        fadeOut(animationSpec = AppMotion.feedbackTween()) +
                            shrinkVertically(animationSpec = AppMotion.gentleSpring())
                    }

                    AppCard(
                        modifier = Modifier.fillMaxWidth(),
                        padding = PaddingValues(0.dp),
                    ) {
                        SettingsToggleRow(
                            title = "Thông báo tin nhắn",
                            checked = isMessageNotificationsEnabled,
                            enabled = !isSettingsLocked && !isUpdatingMessageNotifications,
                            onCheckedChange = onToggleMessageNotifications,
                        )

                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(horizontal = 16.dp),
                        )

                        SettingsToggleRow(
                            title = "Âm thanh",
                            checked = notificationSoundEnabled,
                            enabled = !isSettingsLocked && !isSavingNotificationSound,
                            onCheckedChange = onToggleNotificationSound,
                        )

                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(horizontal = 16.dp),
                        )

                        SettingsToggleRow(
                            title = "Ẩn nội dung thông báo",
                            checked = discreetNotifications,
                            enabled = !isSettingsLocked && !isSavingDiscreetNotifications,
                            onCheckedChange = onToggleDiscreetNotifications,
                        )

                        if (notificationSoundEnabled) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )

                            SettingsActionRow(
                                title = "Nghe thử âm",
                                tint = colors.accentText,
                                iconRes = R.drawable.ic_keben_volume_on,
                                onClick = onPlayTestSound,
                            )
                        }

                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(horizontal = 16.dp),
                        )

                        SettingsToggleRow(
                            title = "Nhắc mỗi ngày",
                            checked = dailyReminderEnabled,
                            enabled = !isSettingsLocked,
                            onCheckedChange = onToggleDailyReminder,
                        )

                        AnimatedVisibility(
                            visible = dailyReminderEnabled,
                            enter = reminderEnter,
                            exit = reminderExit,
                        ) {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                HorizontalDivider(
                                    color = colors.cardStroke,
                                    modifier = Modifier.padding(horizontal = 16.dp),
                                )
                                SettingsTimeRow(
                                    title = "Giờ nhắc",
                                    formattedTime = formatHourMinute(
                                        hour = dailyReminderHour,
                                        minute = dailyReminderMinute,
                                    ),
                                    enabled = !isSettingsLocked,
                                    onClick = onOpenReminderTimePicker,
                                )
                            }
                        }

                        if (!notificationPrefsError.isNullOrBlank()) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                            Text(
                                text = notificationPrefsError,
                                style = typography.detail,
                                color = colors.statusCritical,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 12.dp)
                                    .semantics {
                                        liveRegion = LiveRegionMode.Polite
                                    },
                            )
                        }

                        val resolvedStatusMessage = when {
                            !notificationStatusMessage.isNullOrBlank() -> notificationStatusMessage
                            permissionDenied -> NOTIFICATION_PERMISSION_DENIED_MESSAGE
                            else -> null
                        }
                        if (resolvedStatusMessage != null) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                            Text(
                                text = resolvedStatusMessage,
                                style = typography.detail,
                                color = if (permissionDenied) {
                                    colors.statusWarning
                                } else {
                                    colors.textSecondary
                                },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 12.dp)
                                    .semantics {
                                        liveRegion = LiveRegionMode.Polite
                                    },
                            )
                        }

                        if (permissionDenied) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                            SettingsActionRow(
                                title = "Mở Cài đặt thông báo",
                                tint = colors.accentText,
                                iconRes = R.drawable.ic_keben_bell,
                                onClick = onOpenNotificationSettings,
                            )
                        }
                    }
                }

                SettingsSection(
                    title = "Bảo mật",
                    footer = "Mã 4 số dùng cho Hồ sơ, Lịch sử và Bạn bè. Két dùng sinh trắc học hoặc PIN riêng.",
                ) {
                    AppCard(
                        modifier = Modifier.fillMaxWidth(),
                        padding = PaddingValues(0.dp),
                    ) {
                        SettingsNavigationRow(
                            title = "Mã khóa 4 số",
                            value = if (hasSharedPasscode) "Đã bật" else "Chưa đặt",
                            onClick = onOpenPasscodeSettings,
                        )

                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(horizontal = 16.dp),
                        )

                        SettingsNavigationRow(
                            title = "Mã PIN Két",
                            value = if (vaultHasPin) "Đã bật" else "Chưa đặt",
                            onClick = onOpenVaultPinSettings,
                        )

                        if (vaultIsUnlocked) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                            SettingsActionRow(
                                title = "Khóa Két ngay",
                                tint = colors.accentText,
                                iconRes = R.drawable.ic_keben_lock,
                                onClick = onLockVaultNow,
                            )
                        }
                    }
                }
            }

            if (session != null) {
                SettingsSection(title = "Tài khoản") {
                    AppCard(
                        modifier = Modifier.fillMaxWidth(),
                        padding = PaddingValues(0.dp),
                    ) {
                        if (isStudentAccount) {
                            SettingsProfileRow(
                                displayName = session.displayName,
                                isLocked = !isPasscodeUnlocked,
                                isAuthenticating = isAuthenticatingProfile,
                                fontScale = fontScale,
                                onClick = onOpenProfile,
                            )
                        } else {
                            SettingsValueRow(
                                title = "Tên",
                                value = session.displayName,
                            )
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                            SettingsValueRow(
                                title = "Vai trò",
                                value = CaseTextFormat.roleDisplayName(session.role),
                            )
                        }
                    }
                }
            }

            AppCard(
                modifier = Modifier.fillMaxWidth(),
                padding = PaddingValues(0.dp),
            ) {
                SettingsActionRow(
                    title = "Đăng xuất",
                    tint = colors.statusCritical,
                    iconRes = R.drawable.ic_keben_logout,
                    onClick = onRequestSignOut,
                )
            }
        }
    }
}

@Composable
private fun QuickReportLabelEditorContent(
    labelDraft: String,
    defaultLabel: String,
    storedLabel: String,
    hasActiveSession: Boolean,
    isSaving: Boolean,
    reduceMotion: Boolean,
    errorMessage: String?,
    onDraftChange: (String) -> Unit,
    onClearDraft: () -> Unit,
    onSave: () -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current

    val cleanedLabel = labelDraft.trim()
    val previewLabel = cleanedLabel.ifEmpty { defaultLabel }
    val characterCount = CaseTextFormat.unicodeScalarCount(cleanedLabel)
    val isTooLong = characterCount > MAX_QUICK_REPORT_LABEL_SCALARS
    val canSave = hasActiveSession &&
        !isSaving &&
        !isTooLong &&
        cleanedLabel != storedLabel

    Column(
        modifier = modifier
            .fillMaxWidth()
            .pointerInput(Unit) {
                detectTapGestures(
                    onTap = {
                        focusManager.clearFocus()
                        keyboardController?.hide()
                    },
                )
            }
            .verticalScroll(rememberScrollState())
            .padding(horizontal = AppLayout.pageHorizontal)
            .padding(bottom = AppLayout.pageBottom),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(
                onClick = onBack,
                enabled = !isSaving,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                    contentDescription = "Quay lại",
                    tint = if (isSaving) colors.textTertiary else colors.textPrimary,
                )
            }
            Text(
                text = "Nút báo nhanh",
                style = typography.action,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .weight(1f)
                    .semantics { heading() },
            )
            Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 4.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_shield),
                contentDescription = null,
                tint = colors.accentText,
                modifier = Modifier.size(36.dp),
            )

            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                AnimatedContent(
                    targetState = previewLabel,
                    transitionSpec = {
                        if (reduceMotion) {
                            EnterTransition.None togetherWith ExitTransition.None
                        } else {
                            fadeIn(animationSpec = AppMotion.feedbackTween) togetherWith
                                fadeOut(animationSpec = AppMotion.feedbackTween)
                        }
                    },
                    label = "quickReportLabelPreview",
                ) { animatedLabel ->
                    Text(
                        text = animatedLabel,
                        style = typography.title3,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = "Nút báo nhanh",
                    style = typography.caption,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
            }
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            AppInputField(
                value = labelDraft,
                onValueChange = onDraftChange,
                placeholder = defaultLabel,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Tên nút báo nhanh" },
                singleLine = true,
                enabled = !isSaving,
                isError = isTooLong,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Sentences,
                    imeAction = ImeAction.Done,
                ),
                keyboardActions = KeyboardActions(
                    onDone = { onSave() },
                ),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_edit),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
                trailingIcon = {
                    if (labelDraft.isNotEmpty() && !isSaving) {
                        IconButton(
                            onClick = onClearDraft,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Xóa tên đang nhập",
                                tint = colors.textSecondary,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    } else {
                        Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    }
                },
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = if (isTooLong) {
                        "Tối đa 40 ký tự."
                    } else {
                        "Để trống để dùng mặc định."
                    },
                    style = typography.caption,
                    color = if (isTooLong) colors.statusCritical else colors.textSecondary,
                    modifier = Modifier.weight(1f),
                )
                Spacer(modifier = Modifier.width(8.dp))
                Text(
                    text = "$characterCount/$MAX_QUICK_REPORT_LABEL_SCALARS",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = if (isTooLong) colors.statusCritical else colors.textSecondary,
                )
            }
        }

        if (!errorMessage.isNullOrBlank()) {
            NoticeBanner(
                message = errorMessage,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Polite
                },
            )
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ProminentCapsuleButton(
                text = if (isSaving) "Đang lưu…" else "Lưu tên",
                onClick = onSave,
                modifier = Modifier.fillMaxWidth(),
                enabled = canSave,
                loading = isSaving,
            )

            if (cleanedLabel.isNotEmpty()) {
                TextButton(
                    onClick = onClearDraft,
                    enabled = !isSaving,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Đặt lại mặc định",
                        style = typography.detailMedium,
                        color = colors.textSecondary,
                    )
                }
            } else {
                Spacer(modifier = Modifier.height(4.dp))
            }
        }
    }
}

@Composable
private fun SettingsPasscodeGateBanner(
    isAuthenticating: Boolean,
    onUnlockClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val fontScale = LocalDensity.current.fontScale
    val borderAlpha = if (KeBenTheme.isHighContrast) 0.50f else 0.24f

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .semantics {
                liveRegion = LiveRegionMode.Polite
            },
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        color = colors.accent.copy(alpha = if (KeBenTheme.isDark) 0.14f else 0.08f),
        contentColor = colors.textPrimary,
        border = BorderStroke(1.dp, colors.accent.copy(alpha = borderAlpha)),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 14.dp),
        ) {
            val shouldStackVertically =
                maxWidth < COMPACT_GATE_STACK_WIDTH || fontScale >= COMPACT_GATE_STACK_FONT_SCALE
            if (shouldStackVertically) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_lock),
                            contentDescription = null,
                            tint = colors.accentText,
                            modifier = Modifier
                                .padding(top = 2.dp)
                                .size(18.dp),
                        )
                        Text(
                            text = "Mở khóa mã 4 số để chỉnh tùy chọn và thông báo",
                            style = typography.detailMedium,
                            color = colors.textPrimary,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    SettingsUnlockGateButton(
                        isAuthenticating = isAuthenticating,
                        onClick = onUnlockClick,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_lock),
                        contentDescription = null,
                        tint = colors.accentText,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = "Mở khóa mã 4 số để chỉnh tùy chọn và thông báo",
                        style = typography.detailMedium,
                        color = colors.textPrimary,
                        modifier = Modifier.weight(1f),
                    )
                    SettingsUnlockGateButton(
                        isAuthenticating = isAuthenticating,
                        onClick = onUnlockClick,
                    )
                }
            }
        }
    }
}

@Composable
private fun SettingsUnlockGateButton(
    isAuthenticating: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Button(
        onClick = onClick,
        enabled = !isAuthenticating,
        shape = CircleShape,
        colors = ButtonDefaults.buttonColors(
            containerColor = colors.prominentAccentFill,
            contentColor = colors.onProminent,
            disabledContainerColor = colors.prominentAccentFill.copy(alpha = 0.72f),
            disabledContentColor = colors.onProminent,
        ),
        elevation = ButtonDefaults.buttonElevation(
            defaultElevation = 0.dp,
            pressedElevation = 0.dp,
            focusedElevation = 0.dp,
            hoveredElevation = 0.dp,
            disabledElevation = 0.dp,
        ),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics {
                if (isAuthenticating) {
                    stateDescription = "Đang xác thực"
                }
            },
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        ) {
            if (isAuthenticating) {
                CircularProgressIndicator(
                    modifier = Modifier.size(15.dp),
                    color = colors.onProminent,
                    strokeWidth = 2.dp,
                )
            }
            Text(
                text = "Mở khóa",
                style = typography.detailSemibold,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun SettingsProfileRow(
    displayName: String,
    isLocked: Boolean,
    isAuthenticating: Boolean,
    fontScale: Float,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val accessibilityLabel = if (isLocked) {
        "Tên: $displayName. Đang khóa, mở khóa để xem hồ sơ của bạn"
    } else {
        "Tên: $displayName. Mở hồ sơ của bạn"
    }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .alpha(if (isAuthenticating) 0.72f else 1f)
            .clickable(
                enabled = !isAuthenticating,
                role = Role.Button,
                onClick = onClick,
            )
            .semantics(mergeDescendants = true) {
                contentDescription = accessibilityLabel
                if (isAuthenticating) {
                    stateDescription = "Đang xác thực"
                }
            }
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (fontScale >= 1.35f) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = "Tên",
                    style = typography.detail,
                    color = colors.textSecondary,
                )
                Text(
                    text = displayName,
                    style = typography.body,
                    color = colors.textPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        } else {
            Text(
                text = "Tên",
                style = typography.body,
                color = colors.textPrimary,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = displayName,
                style = typography.subheadline,
                color = colors.textSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.End,
                modifier = Modifier.widthIn(max = 180.dp),
            )
        }

        if (isAuthenticating) {
            CircularProgressIndicator(
                modifier = Modifier.size(16.dp),
                strokeWidth = 2.dp,
                color = colors.accentText,
            )
        } else if (isLocked) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_lock),
                contentDescription = null,
                tint = colors.textSecondary,
                modifier = Modifier.size(16.dp),
            )
        }

        Icon(
            painter = painterResource(id = R.drawable.ic_keben_chevron_right),
            contentDescription = null,
            tint = colors.textTertiary,
            modifier = Modifier.size(16.dp),
        )
    }
}

@Composable
private fun DiscardQuickReportLabelConfirmDialog(
    onDiscard: () -> Unit,
    onContinueEditing: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    AlertDialog(
        onDismissRequest = onContinueEditing,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Bỏ thay đổi tên nút?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Tên nút bạn vừa nhập chưa được lưu lại.",
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(
                onClick = onDiscard,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Bỏ thay đổi",
                    style = typography.action,
                    color = colors.statusCritical,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onContinueEditing,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Tiếp tục chỉnh sửa",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

@Composable
private fun SettingsSection(
    title: String,
    modifier: Modifier = Modifier,
    footer: String? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = title,
            style = typography.detailSemibold,
            color = colors.textSecondary,
            modifier = Modifier
                .padding(horizontal = 4.dp)
                .semantics { heading() },
        )

        content()

        if (!footer.isNullOrBlank()) {
            Text(
                text = footer,
                style = typography.caption,
                color = colors.textSecondary,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
    }
}

@Composable
private fun SettingsNavigationRow(
    title: String,
    value: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    maxValueLines: Int = 1,
    accessibilityLabel: String? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .alpha(if (enabled) 1f else 0.55f)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) {
                if (!accessibilityLabel.isNullOrBlank()) {
                    contentDescription = accessibilityLabel
                }
            }
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(
            text = title,
            style = typography.body,
            color = colors.textPrimary,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = value,
            style = typography.subheadline,
            color = colors.textSecondary,
            maxLines = maxValueLines,
            overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.End,
            modifier = Modifier.widthIn(max = 180.dp),
        )
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_chevron_right),
            contentDescription = null,
            tint = colors.textTertiary,
            modifier = Modifier.size(16.dp),
        )
    }
}

@Composable
private fun SettingsValueRow(
    title: String,
    value: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .semantics(mergeDescendants = true) {}
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = title,
            style = typography.body,
            color = colors.textPrimary,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = value,
            style = typography.subheadline,
            color = colors.textSecondary,
            textAlign = TextAlign.End,
        )
    }
}

@Composable
private fun SettingsToggleRow(
    title: String,
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val switchStateText = if (checked) "Đang bật" else "Đang tắt"

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .alpha(if (enabled) 1f else 0.55f)
            .toggleable(
                value = checked,
                enabled = enabled,
                role = Role.Switch,
                onValueChange = onCheckedChange,
            )
            .semantics(mergeDescendants = true) {
                stateDescription = switchStateText
            }
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = title,
            style = typography.body,
            color = colors.textPrimary,
            modifier = Modifier.weight(1f),
        )
        Switch(
            checked = checked,
            onCheckedChange = null,
            enabled = enabled,
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.onProminent,
                checkedTrackColor = colors.prominentAccentFill,
                checkedBorderColor = colors.prominentAccentFill,
                uncheckedThumbColor = colors.textSecondary,
                uncheckedTrackColor = colors.pillTrackBackground,
                uncheckedBorderColor = colors.inputStroke,
                disabledCheckedThumbColor = colors.onProminent.copy(alpha = 0.72f),
                disabledCheckedTrackColor = colors.prominentAccentFill.copy(alpha = 0.42f),
                disabledCheckedBorderColor = colors.prominentAccentFill.copy(alpha = 0.42f),
                disabledUncheckedThumbColor = colors.textTertiary,
                disabledUncheckedTrackColor = colors.pillTrackBackground.copy(alpha = 0.50f),
                disabledUncheckedBorderColor = colors.cardStroke,
            ),
        )
    }
}

@Composable
private fun SettingsActionRow(
    title: String,
    tint: Color,
    @DrawableRes iconRes: Int,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(
            painter = painterResource(id = iconRes),
            contentDescription = null,
            tint = tint,
            modifier = Modifier.size(18.dp),
        )
        Text(
            text = title,
            style = typography.bodyMedium,
            color = tint,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun SettingsTimeRow(
    title: String,
    formattedTime: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .alpha(if (enabled) 1f else 0.55f)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) {
                contentDescription = "$title: $formattedTime. Chạm để đổi giờ nhắc"
            }
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_clock),
            contentDescription = null,
            tint = colors.accentText,
            modifier = Modifier.size(18.dp),
        )
        Text(
            text = title,
            style = typography.body,
            color = colors.textPrimary,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = formattedTime,
            style = typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
            color = colors.accentText,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DailyReminderTimePickerDialog(
    initialHour: Int,
    initialMinute: Int,
    onConfirm: (hour: Int, minute: Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val timePickerState = rememberTimePickerState(
        initialHour = initialHour.coerceIn(0, 23),
        initialMinute = initialMinute.coerceIn(0, 59),
        is24Hour = true,
    )

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Giờ nhắc hằng ngày",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                contentAlignment = Alignment.Center,
            ) {
                TimePicker(
                    state = timePickerState,
                    colors = TimePickerDefaults.colors(
                        clockDialColor = colors.inputBackground,
                        clockDialSelectedContentColor = colors.onProminent,
                        clockDialUnselectedContentColor = colors.textPrimary,
                        selectorColor = colors.prominentAccentFill,
                        containerColor = colors.cardBackground,
                        timeSelectorSelectedContainerColor = colors.accent.copy(alpha = 0.16f),
                        timeSelectorUnselectedContainerColor = colors.inputBackground,
                        timeSelectorSelectedContentColor = colors.accentText,
                        timeSelectorUnselectedContentColor = colors.textPrimary,
                    ),
                )
            }
        },
        confirmButton = {
            TextButton(
                onClick = { onConfirm(timePickerState.hour, timePickerState.minute) },
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Xong",
                    style = typography.action,
                    color = colors.accentText,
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

@Composable
private fun SignOutConfirmDialog(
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
                text = "Đăng xuất khỏi Kề Bên?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Két trên máy vẫn được giữ và khóa lại.",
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
                    text = "Đăng xuất",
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

private fun formatHourMinute(hour: Int, minute: Int): String =
    String.format(Locale.US, "%02d:%02d", hour.coerceIn(0, 23), minute.coerceIn(0, 59))

private fun formatDailyReminderScheduledMessage(hour: Int, minute: Int): String =
    "Đã đặt nhắc lúc ${formatHourMinute(hour = hour, minute = minute)} mỗi ngày."

private fun needsRuntimeNotificationPermission(context: Context): Boolean {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
        return false
    }
    return ContextCompat.checkSelfPermission(
        context,
        Manifest.permission.POST_NOTIFICATIONS,
    ) != PackageManager.PERMISSION_GRANTED
}

private fun canPostDeviceNotifications(context: Context): Boolean {
    val appContext = context.applicationContext ?: context
    return runCatching {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val permissionState = ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.POST_NOTIFICATIONS,
            )
            if (permissionState != PackageManager.PERMISSION_GRANTED) {
                return@runCatching false
            }
        }
        NotificationManagerCompat.from(appContext).areNotificationsEnabled()
    }.getOrDefault(false)
}

private fun openNotificationSystemSettings(context: Context) {
    val notificationIntent = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
        putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(notificationIntent)
        return
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }

    val detailsIntent = Intent(
        Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
        Uri.fromParts("package", context.packageName, null),
    ).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(detailsIntent)
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }
}
