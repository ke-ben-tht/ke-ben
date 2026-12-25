package com.keben.app.app

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.IntentFilter
import android.content.res.Configuration
import android.net.Uri
import android.os.Build
import androidx.annotation.DrawableRes
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Badge
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationDrawerItemDefaults
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteDefaults
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffoldValue
import androidx.compose.material3.adaptive.navigationsuite.rememberNavigationSuiteScaffoldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.core.content.ContextCompat
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.NavKey
import androidx.navigation3.runtime.entryProvider
import androidx.navigation3.runtime.rememberNavBackStack
import androidx.navigation3.runtime.rememberSaveableStateHolderNavEntryDecorator
import androidx.navigation3.ui.NavDisplay
import com.keben.app.R
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.GlobalOfflineBanner
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.rememberIsOnline
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.notifications.InAppNotificationBannerOverlay
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.MessageThreadKey
import com.keben.app.features.auth.AuthScreen
import com.keben.app.features.cases.CaseDetailScreen
import com.keben.app.features.friends.FriendDestination
import com.keben.app.features.friends.FriendSearchSheet
import com.keben.app.features.friends.FriendsScreen
import com.keben.app.features.profile.ProfileSheet
import com.keben.app.features.report.CrossTabReportDraft
import com.keben.app.features.report.HomeReportScreen
import com.keben.app.features.report.ReportFlowDraftViewModel
import com.keben.app.features.report.ReportFlowSheet
import com.keben.app.features.settings.PasscodeSheet
import com.keben.app.features.settings.PasscodeSheetMode
import com.keben.app.features.settings.SettingsSheet
import com.keben.app.features.staff.StaffPortalRoot
import com.keben.app.features.vault.EvidenceVaultScreen
import com.keben.app.features.wellness.WellnessDraftHostViewModel
import com.keben.app.features.wellness.WellnessScreen
import com.keben.app.features.wellness.Who5DraftViewModel
import java.util.Locale
import java.util.UUID
import kotlin.math.min
import kotlin.random.Random
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable

private const val KEBEN_URI_SCHEME: String = "keben"
private const val FRIEND_URI_HOST: String = "friend"
private const val NOTIFICATION_POLL_BASE_SECONDS: Double = 30.0
private const val NOTIFICATION_POLL_MAX_SECONDS: Double = 180.0
private const val POLL_JITTER_MIN: Double = 0.85
private const val POLL_JITTER_MAX: Double = 1.15
private const val PREDICTIVE_BACK_DURATION_MS: Int = 300
private const val MAX_BADGE_DISPLAY_COUNT: Int = 99
private const val IN_APP_BANNER_Z_INDEX: Float = 50f
private val TAB_ICON_SIZE = 22.dp
private val VIETNAMESE_LOCALE: Locale = Locale.forLanguageTag("vi-VN")

@Immutable
data class IncomingDeepLink(
    val id: Long,
    val uri: Uri,
)

@Serializable
sealed interface HomeRoute : NavKey {
    @Serializable
    data object Root : HomeRoute

    @Serializable
    data class CaseDetail(val caseId: String) : HomeRoute
}

internal enum class StudentTab(
    val label: String,
    @param:DrawableRes
    val iconRes: Int,
) {
    HOME(
        label = "Lên tiếng",
        iconRes = R.drawable.ic_keben_shield,
    ),
    VAULT(
        label = "Két",
        iconRes = R.drawable.ic_keben_vault,
    ),
    WELLNESS(
        label = "Cảm xúc",
        iconRes = R.drawable.ic_keben_heart,
    ),
    FRIENDS(
        label = "Bạn bè",
        iconRes = R.drawable.ic_keben_friends,
    ),
}

@Immutable
internal sealed class ActiveStudentSheet {
    abstract val id: String

    data object Settings : ActiveStudentSheet() {
        override val id: String = "settings"
    }

    data object Profile : ActiveStudentSheet() {
        override val id: String = "profile"
    }

    data object PasscodeForProfile : ActiveStudentSheet() {
        override val id: String = "passcodeForProfile"
    }

    data class FriendSearch(
        val initialQuery: String,
        val autoOpenScanner: Boolean,
        val preflight: FriendLookupPreflight? = null,
        val autoSubmitInitialQuery: Boolean = true,
        val token: String = UUID.randomUUID().toString(),
    ) : ActiveStudentSheet() {
        override val id: String = "friendSearch-$initialQuery-$autoOpenScanner-$token"
    }

    fun cancelPreflightIfAny() {
        if (this is FriendSearch) {
            preflight?.cancel()
        }
    }

    data class Report(
        val draft: CrossTabReportDraft,
        val openedFromHomeRoot: Boolean,
    ) : ActiveStudentSheet() {
        override val id: String = "report-${draft.id}"
    }
}

@Stable
class AutoLockCallbackHolder {
    var onAutoLock: (() -> Unit)? = null
}

@Stable
internal class StudentSheetHostViewModel : ViewModel() {
    private var boundUserId: String? = null
    val activeSheetState = mutableStateOf<ActiveStudentSheet?>(null)
    val pendingSheetState = mutableStateOf<ActiveStudentSheet?>(null)
    val pendingTabAfterSheetDismissState = mutableStateOf<StudentTab?>(null)

    fun syncForUser(userId: String?) {
        if (boundUserId != null && boundUserId != userId) {
            clearAll()
        }
        boundUserId = userId
    }

    fun dismissSensitiveSheets() {
        if (isSensitivePasscodeSheet(activeSheetState.value)) {
            activeSheetState.value?.cancelPreflightIfAny()
            activeSheetState.value = null
        }
        if (isSensitivePasscodeSheet(pendingSheetState.value)) {
            pendingSheetState.value?.cancelPreflightIfAny()
            pendingSheetState.value = null
        }
    }

    fun clearAll() {
        activeSheetState.value?.cancelPreflightIfAny()
        activeSheetState.value = null
        pendingSheetState.value?.cancelPreflightIfAny()
        pendingSheetState.value = null
        pendingTabAfterSheetDismissState.value = null
        boundUserId = null
    }

    override fun onCleared() {
        clearAll()
    }
}

private tailrec fun Context.findAppViewModelStoreOwner(): ViewModelStoreOwner? = when (this) {
    is ViewModelStoreOwner -> this
    is ContextWrapper -> baseContext.findAppViewModelStoreOwner()
    else -> null
}

internal fun shouldRunFriendRealtimeStream(
    isForegroundVisible: Boolean,
    role: String,
    isPasscodeUnlocked: Boolean,
): Boolean {
    return isForegroundVisible &&
        role == AppState.STUDENT_ROLE &&
        isPasscodeUnlocked
}

@Composable
fun KeBenAppRoot(
    container: AppContainer,
    modifier: Modifier = Modifier,
    incomingDeepLink: IncomingDeepLink? = null,
    onConsumeDeepLink: (id: Long) -> Unit = {},
) {
    val appState = container.appState
    val appearance by appState.appearance.collectAsStateWithLifecycle()
    val baseConfiguration = LocalConfiguration.current
    val vietnameseConfiguration = remember(baseConfiguration) {
        Configuration(baseConfiguration).apply {
            setLocale(VIETNAMESE_LOCALE)
        }
    }

    CompositionLocalProvider(
        LocalConfiguration provides vietnameseConfiguration,
    ) {
        KeBenTheme(appearance = appearance) {
            SyncSystemBarAppearance(isDark = KeBenTheme.isDark)
            KeBenAppShell(
                container = container,
                incomingDeepLink = incomingDeepLink,
                onConsumeDeepLink = onConsumeDeepLink,
                modifier = modifier,
            )
        }
    }
}

@Composable
private fun KeBenAppShell(
    container: AppContainer,
    incomingDeepLink: IncomingDeepLink?,
    onConsumeDeepLink: (id: Long) -> Unit,
    modifier: Modifier = Modifier,
) {
    val appState = container.appState
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isInspectionMode = LocalInspectionMode.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnConsumeDeepLink by rememberUpdatedState(onConsumeDeepLink)

    val session by appState.session.collectAsStateWithLifecycle()
    val passcodeLockEpoch by appState.passcodeLockEpoch.collectAsStateWithLifecycle()
    val sessionPendingKeystoreUnlock by appState.sessionPendingKeystoreUnlock.collectAsStateWithLifecycle()
    val currentVaultStore by container.vaultStore.collectAsStateWithLifecycle()
    val isCurrentVaultUnlocked by currentVaultStore.isUnlocked.collectAsStateWithLifecycle()
    val vaultInitialProbePending by currentVaultStore.isInitialProbePending.collectAsStateWithLifecycle()
    val needsKeystoreUnlockRecovery = sessionPendingKeystoreUnlock || vaultInitialProbePending

    val viewModelStoreOwner = remember(context) { context.findAppViewModelStoreOwner() }
    val sheetHostViewModel = remember(viewModelStoreOwner) {
        viewModelStoreOwner?.let { owner ->
            ViewModelProvider(owner)[StudentSheetHostViewModel::class.java]
        }
    }
    val reportDraftViewModel = remember(viewModelStoreOwner) {
        viewModelStoreOwner?.let { owner ->
            ViewModelProvider(owner)[ReportFlowDraftViewModel::class.java]
        }
    }
    val who5DraftViewModel = remember(viewModelStoreOwner) {
        viewModelStoreOwner?.let { owner ->
            ViewModelProvider(owner)[Who5DraftViewModel::class.java]
        }
    }
    val wellnessDraftViewModel = remember(viewModelStoreOwner) {
        viewModelStoreOwner?.let { owner ->
            ViewModelProvider(owner)[WellnessDraftHostViewModel::class.java]
        }
    }

    var pendingFriendSearchCode by rememberSaveable { mutableStateOf<String?>(null) }
    var pendingFriendSearchAutoOpenScanner by rememberSaveable { mutableStateOf(false) }
    var pendingFriendSearchAutoSubmit by rememberSaveable { mutableStateOf(true) }
    var lastObservedUserId by remember { mutableStateOf(session?.userId) }
    var lastObservedLockEpoch by remember { mutableIntStateOf(passcodeLockEpoch) }
    var lastHandledDeepLinkId by remember { mutableLongStateOf(0L) }
    val autoLockCallbackHolder = remember { AutoLockCallbackHolder() }

    LaunchedEffect(Unit) {
        appState.restoreSession()
    }

    LaunchedEffect(session?.userId) {
        val nextUserId = session?.userId
        val previousUserId = lastObservedUserId
        sheetHostViewModel?.syncForUser(nextUserId)
        if (nextUserId == null || (previousUserId != null && previousUserId != nextUserId)) {
            reportDraftViewModel?.clearAll()
            who5DraftViewModel?.clear()
            wellnessDraftViewModel?.clearAll()
            sheetHostViewModel?.clearAll()
        }
        if (previousUserId != nextUserId) {
            lastObservedUserId = nextUserId
            container.reconcileVaultForUser(nextUserId)
            if (previousUserId != null) {
                pendingFriendSearchCode = null
                pendingFriendSearchAutoOpenScanner = false
                pendingFriendSearchAutoSubmit = true
            }
        }
    }

    LaunchedEffect(passcodeLockEpoch) {
        if (passcodeLockEpoch != lastObservedLockEpoch) {
            lastObservedLockEpoch = passcodeLockEpoch
            if (appState.lastLockWasManual.value) {
                reportDraftViewModel?.clearAll()
                who5DraftViewModel?.clear()
                wellnessDraftViewModel?.clearAll()
                sheetHostViewModel?.dismissSensitiveSheets()
            } else {
                sheetHostViewModel?.dismissSensitiveSheets()
            }
        }
    }

    LaunchedEffect(isCurrentVaultUnlocked) {
        if (!isCurrentVaultUnlocked) {
            reportDraftViewModel?.wipeVaultPickedMedia()
        }
    }

    DisposableEffect(lifecycleOwner, reportDraftViewModel) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                reportDraftViewModel?.stripSensitiveUploadBytesIfNeeded()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    LaunchedEffect(incomingDeepLink?.id, session?.userId, session?.role) {
        val activeSession = session
        if (activeSession != null && !StaffPortalHelpers.isStaffPortalRole(activeSession.role)) {
            return@LaunchedEffect
        }
        val deepLink = incomingDeepLink ?: return@LaunchedEffect
        if (deepLink.id == lastHandledDeepLinkId) {
            return@LaunchedEffect
        }
        lastHandledDeepLinkId = deepLink.id
        if (activeSession == null) {
            val code = extractFriendCodeFromUri(deepLink.uri)
            if (code != null) {
                pendingFriendSearchCode = code
                pendingFriendSearchAutoOpenScanner = false
                pendingFriendSearchAutoSubmit = false
            }
        }
        currentOnConsumeDeepLink(deepLink.id)
    }

    if (needsKeystoreUnlockRecovery) {
        DisposableEffect(lifecycleOwner) {
            val observer = LifecycleEventObserver { _, event ->
                if (event == Lifecycle.Event.ON_RESUME) {
                    coroutineScope.launch {
                        val restoredPendingSession = withContext(Dispatchers.IO) {
                            appState.reloadPendingKeystoreSessionIfNeeded()
                        }
                        container.vaultStore.value.hydrateInitialStateIfNeeded()
                        if (restoredPendingSession) {
                            appState.restoreSession()
                        }
                    }
                }
            }
            lifecycleOwner.lifecycle.addObserver(observer)
            onDispose {
                lifecycleOwner.lifecycle.removeObserver(observer)
            }
        }
    }

    if (!isInspectionMode && needsKeystoreUnlockRecovery) {
        DisposableEffect(context) {
            val receiver = object : BroadcastReceiver() {
                override fun onReceive(receiverContext: Context?, intent: Intent?) {
                    coroutineScope.launch {
                        val restored = withContext(Dispatchers.IO) {
                            appState.reloadPendingKeystoreSessionIfNeeded()
                        }
                        container.vaultStore.value.hydrateInitialStateIfNeeded()
                        if (restored) {
                            appState.restoreSession()
                        }
                    }
                }
            }
            val filter = IntentFilter(Intent.ACTION_USER_UNLOCKED)
            val registered = runCatching {
                ContextCompat.registerReceiver(
                    context,
                    receiver,
                    filter,
                    ContextCompat.RECEIVER_NOT_EXPORTED,
                )
            }.isSuccess
            onDispose {
                if (registered) {
                    runCatching { context.unregisterReceiver(receiver) }
                }
            }
        }
    }

    PrivacyShieldHost(
        isSessionActive = session != null,
        sessionKey = session?.userId,
        autoLockController = container.privacyAutoLockController,
        onAutoLock = { autoLockCallbackHolder.onAutoLock?.invoke() },
        modifier = modifier.fillMaxSize(),
    ) {
        val activeSession = session
        if (activeSession == null) {
            AuthScreen(
                appState = appState,
                modifier = Modifier.fillMaxSize(),
            )
        } else if (StaffPortalHelpers.isStaffPortalRole(activeSession.role)) {
            StaffPortalRoot(
                container = container,
                session = activeSession,
                autoLockCallbackHolder = autoLockCallbackHolder,
                modifier = Modifier.fillMaxSize(),
            )
        } else {
            AuthenticatedShell(
                container = container,
                session = activeSession,
                incomingDeepLink = incomingDeepLink,
                lastHandledDeepLinkId = lastHandledDeepLinkId,
                onMarkDeepLinkHandled = { deepLinkId ->
                    lastHandledDeepLinkId = deepLinkId
                    currentOnConsumeDeepLink(deepLinkId)
                },
                pendingFriendSearchCode = pendingFriendSearchCode,
                pendingFriendSearchAutoOpenScanner = pendingFriendSearchAutoOpenScanner,
                pendingFriendSearchAutoSubmit = pendingFriendSearchAutoSubmit,
                onUpdatePendingFriendSearch = { code, autoOpenScanner, autoSubmit ->
                    pendingFriendSearchCode = code
                    pendingFriendSearchAutoOpenScanner = autoOpenScanner
                    pendingFriendSearchAutoSubmit = autoSubmit
                },
                autoLockCallbackHolder = autoLockCallbackHolder,
                modifier = Modifier.fillMaxSize(),
            )
        }
    }
}

@Composable
private fun AuthenticatedShell(
    container: AppContainer,
    session: AuthSession,
    incomingDeepLink: IncomingDeepLink?,
    lastHandledDeepLinkId: Long,
    onMarkDeepLinkHandled: (id: Long) -> Unit,
    pendingFriendSearchCode: String?,
    pendingFriendSearchAutoOpenScanner: Boolean,
    pendingFriendSearchAutoSubmit: Boolean,
    onUpdatePendingFriendSearch: (code: String?, autoOpenScanner: Boolean, autoSubmit: Boolean) -> Unit,
    autoLockCallbackHolder: AutoLockCallbackHolder,
    modifier: Modifier = Modifier,
) {
    val appState = container.appState
    val notifications = container.notifications
    val biometrics = container.biometrics
    val companionSession = container.companionSessionState

    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val reduceMotion = LocalReduceMotion.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()
    val tabSaveableStateHolder = rememberSaveableStateHolder()

    val currentOnMarkDeepLinkHandled by rememberUpdatedState(onMarkDeepLinkHandled)
    val currentPendingFriendSearchCode by rememberUpdatedState(pendingFriendSearchCode)
    val currentPendingFriendSearchAutoOpenScanner by rememberUpdatedState(
        pendingFriendSearchAutoOpenScanner,
    )
    val currentPendingFriendSearchAutoSubmit by rememberUpdatedState(
        pendingFriendSearchAutoSubmit,
    )
    val currentOnUpdatePendingFriendSearch by rememberUpdatedState(onUpdatePendingFriendSearch)

    val vault by container.vaultStore.collectAsStateWithLifecycle()
    val isPasscodeUnlocked by appState.isPasscodeUnlocked.collectAsStateWithLifecycle()
    val isFriendRealtimeConnected by appState.friendRealtime.isConnected.collectAsStateWithLifecycle()
    val isCaseRealtimeConnected by appState.isCaseRealtimeConnected.collectAsStateWithLifecycle()
    val vaultHasSharedPasscode by vault.hasSharedPasscode.collectAsStateWithLifecycle()
    val authoritativeProfileSyncNonce by appState.authoritativeProfileSyncNonce.collectAsStateWithLifecycle()
    val isInAppTrackingEnabled by notifications.isInAppTrackingEnabled.collectAsStateWithLifecycle()
    val requiresFriendsReconcile by notifications.requiresFriendsReconcile.collectAsStateWithLifecycle()
    val requiresCasesReconcile by notifications.requiresCasesReconcile.collectAsStateWithLifecycle()
    val pendingNotificationRoute by notifications.pendingRoute.collectAsStateWithLifecycle()
    val foregroundResumeNonce by container.foregroundResumeNonce.collectAsStateWithLifecycle()
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val isOnline by rememberIsOnline()

    val isForegroundActive = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)
    val isForegroundVisible = lifecycleState.isAtLeast(Lifecycle.State.STARTED)
    val areRealtimeStreamsHealthyAndReconciled = isFriendRealtimeConnected &&
        !requiresFriendsReconcile &&
        isCaseRealtimeConnected &&
        !requiresCasesReconcile

    var selectedTab by rememberSaveable { mutableStateOf(StudentTab.HOME) }
    val homeBackStack = rememberNavBackStack(HomeRoute.Root)
    val sheetHostContext = LocalContext.current
    val sheetHostViewModel = remember(sheetHostContext) {
        sheetHostContext.findAppViewModelStoreOwner()?.let { owner ->
            ViewModelProvider(owner)[StudentSheetHostViewModel::class.java]
        }
    }
    val fallbackActiveSheetState = remember { mutableStateOf<ActiveStudentSheet?>(null) }
    val fallbackPendingSheetState = remember { mutableStateOf<ActiveStudentSheet?>(null) }
    val fallbackPendingTabState = remember { mutableStateOf<StudentTab?>(null) }
    var activeSheet by sheetHostViewModel?.activeSheetState ?: fallbackActiveSheetState
    var pendingSheet by sheetHostViewModel?.pendingSheetState ?: fallbackPendingSheetState
    var pendingTabAfterSheetDismiss by sheetHostViewModel?.pendingTabAfterSheetDismissState ?: fallbackPendingTabState
    var pendingCrossTabCase by remember { mutableStateOf<CaseItem?>(null) }
    var pendingOpenCaseId by remember { mutableStateOf<String?>(null) }
    var resumeCaseAfterUnlock by rememberSaveable { mutableStateOf<String?>(null) }
    var openCaseChatNonce by remember { mutableIntStateOf(0) }
    var pendingFriendDestination by remember { mutableStateOf<FriendDestination?>(null) }
    var pendingWho5Handoff by remember { mutableStateOf<Who5ChatHandoff?>(null) }
    var isShowingFriendsDetail by rememberSaveable { mutableStateOf(false) }
    var lastObservedUserId by remember { mutableStateOf(session.userId) }
    var lastObservedForegroundResumeNonce by remember { mutableLongStateOf(foregroundResumeNonce) }

    val hasSharedPasscode = session.hasPasscode || vaultHasSharedPasscode
    val requiresPasscodeForFriends = !isPasscodeUnlocked

    fun popHomeToRoot() {
        while (homeBackStack.size > 1) {
            homeBackStack.removeAt(homeBackStack.lastIndex)
        }
    }

    fun openCaseDetail(caseId: String) {
        val currentTop = homeBackStack.lastOrNull()
        if (currentTop is HomeRoute.CaseDetail && currentTop.caseId == caseId) {
            return
        }
        popHomeToRoot()
        homeBackStack.add(HomeRoute.CaseDetail(caseId))
    }

    fun isHomeRootCurrentlyMounted(): Boolean {
        return selectedTab == StudentTab.HOME && homeBackStack.lastOrNull() == HomeRoute.Root
    }

    fun presentSheet(sheet: ActiveStudentSheet) {
        if (activeSheet == null) {
            activeSheet = sheet
        } else {
            pendingSheet?.cancelPreflightIfAny()
            pendingSheet = sheet
            activeSheet = null
        }
    }

    fun presentProfileSheet() {
        val currentSession = appState.currentSession ?: return
        val targetSheet = resolveProfilePresentationSheet(
            role = currentSession.role,
            isPasscodeUnlocked = appState.isPasscodeUnlocked.value,
        ) ?: return
        presentSheet(targetSheet)
    }

    fun routeToFriendsForPasscodeUnlock() {
        pendingSheet?.cancelPreflightIfAny()
        pendingSheet = null
        if (activeSheet != null) {
            pendingTabAfterSheetDismiss = StudentTab.FRIENDS
            activeSheet = null
        } else {
            selectedTab = StudentTab.FRIENDS
        }
    }

    fun presentFriendSearchSheet(
        initialQuery: String,
        autoOpenScanner: Boolean,
        autoSubmitInitialQuery: Boolean = true,
    ) {
        val currentSession = appState.currentSession ?: return
        if (currentSession.role != AppState.STUDENT_ROLE) {
            return
        }
        val parsed = FriendCodeParser.parseQrPayload(initialQuery)
            ?: FriendCodeParser.parse(initialQuery)
        if (!appState.isPasscodeUnlocked.value) {
            val trimmed = initialQuery.trim()
            val candidateCode = parsed ?: trimmed.ifEmpty { null }
            if (candidateCode != null) {
                currentOnUpdatePendingFriendSearch(candidateCode, false, autoSubmitInitialQuery)
            } else if (autoOpenScanner) {
                currentOnUpdatePendingFriendSearch(null, true, true)
            }
            routeToFriendsForPasscodeUnlock()
            return
        }
        val preflight = if (autoSubmitInitialQuery) {
            parsed?.let { code -> appState.startFriendLookupPreflight(code) }
        } else {
            null
        }
        presentSheet(
            ActiveStudentSheet.FriendSearch(
                initialQuery = parsed ?: initialQuery,
                autoOpenScanner = autoOpenScanner,
                preflight = preflight,
                autoSubmitInitialQuery = autoSubmitInitialQuery,
            ),
        )
    }

    fun reconcileServerPasscodeState() {
        val auth = appState.currentSession ?: return
        if (!appState.hasAuthoritativeProfileForCurrentSession || auth.hasPasscode) {
            return
        }
        val currentVault = container.vaultStore.value
        if (!currentVault.matchesUserScope(auth.userId)) {
            return
        }
        currentVault.clearSharedPasscode()
    }

    fun consumePendingFriendSearchIfReady(routeIfLocked: Boolean) {
        val code = currentPendingFriendSearchCode
        val shouldOpenScanner = currentPendingFriendSearchAutoOpenScanner
        val shouldAutoSubmit = currentPendingFriendSearchAutoSubmit
        if (code == null && !shouldOpenScanner) {
            return
        }
        val currentSession = appState.currentSession ?: return
        if (currentSession.role != AppState.STUDENT_ROLE) {
            return
        }
        if (!appState.isPasscodeUnlocked.value) {
            if (routeIfLocked) {
                routeToFriendsForPasscodeUnlock()
            }
            return
        }
        currentOnUpdatePendingFriendSearch(null, false, true)
        presentFriendSearchSheet(
            initialQuery = code.orEmpty(),
            autoOpenScanner = code == null && shouldOpenScanner,
            autoSubmitInitialQuery = shouldAutoSubmit,
        )
    }

    fun consumePendingNotificationRoute() {
        val auth = appState.currentSession ?: return
        if (auth.role != AppState.STUDENT_ROLE) {
            return
        }
        val thread = notifications.consumePendingRoute(userId = auth.userId) ?: return
        val targetTab = when (thread) {
            is MessageThreadKey.CaseThread -> {
                val alreadyShowing = homeBackStack.lastOrNull() == HomeRoute.CaseDetail(thread.caseId)
                if (!alreadyShowing || !appState.isPasscodeUnlocked.value) {
                    pendingOpenCaseId = thread.caseId
                    popHomeToRoot()
                } else {
                    openCaseChatNonce += 1
                }
                StudentTab.HOME
            }

            is MessageThreadKey.Friend -> {
                pendingWho5Handoff = null
                pendingFriendDestination = FriendDestination.Friend(thread.friendshipId)
                StudentTab.FRIENDS
            }
        }
        if (activeSheet != null) {
            pendingSheet = null
            pendingTabAfterSheetDismiss = targetTab
            activeSheet = null
        } else {
            selectedTab = targetTab
        }
    }

    fun handleIncomingUri(uri: Uri) {
        val code = extractFriendCodeFromUri(uri) ?: return
        val currentSession = appState.currentSession ?: return
        if (currentSession.role == AppState.STUDENT_ROLE) {
            if (!appState.isPasscodeUnlocked.value) {
                currentOnUpdatePendingFriendSearch(code, false, false)
                routeToFriendsForPasscodeUnlock()
            } else {
                presentFriendSearchSheet(
                    initialQuery = code,
                    autoOpenScanner = false,
                    autoSubmitInitialQuery = false,
                )
            }
        }
    }

    fun dismissSensitiveUiOnLock() {
        val activeCaseId = (homeBackStack.lastOrNull() as? HomeRoute.CaseDetail)?.caseId
        if (!appState.lastLockWasManual.value && activeCaseId != null) {
            resumeCaseAfterUnlock = activeCaseId
        } else if (appState.lastLockWasManual.value) {
            resumeCaseAfterUnlock = null
            pendingWho5Handoff = null
            pendingFriendDestination = null
        }
        popHomeToRoot()
        isShowingFriendsDetail = false
        companionSession.reset()
        if (isSensitivePasscodeSheet(activeSheet)) {
            activeSheet?.cancelPreflightIfAny()
            activeSheet = null
        }
        if (isSensitivePasscodeSheet(pendingSheet)) {
            pendingSheet?.cancelPreflightIfAny()
            pendingSheet = null
        }
    }

    val currentDismissSensitiveUi by rememberUpdatedState(::dismissSensitiveUiOnLock)
    DisposableEffect(autoLockCallbackHolder) {
        val callback: () -> Unit = { currentDismissSensitiveUi() }
        autoLockCallbackHolder.onAutoLock = callback
        onDispose {
            if (autoLockCallbackHolder.onAutoLock === callback) {
                autoLockCallbackHolder.onAutoLock = null
            }
        }
    }

    LaunchedEffect(incomingDeepLink?.id) {
        val deepLink = incomingDeepLink ?: return@LaunchedEffect
        if (deepLink.id == lastHandledDeepLinkId) {
            return@LaunchedEffect
        }
        handleIncomingUri(deepLink.uri)
        currentOnMarkDeepLinkHandled(deepLink.id)
    }

    LaunchedEffect(selectedTab) {
        if (selectedTab != StudentTab.FRIENDS && !appState.isPasscodeUnlocked.value) {
            if (pendingWho5Handoff != null) {
                pendingWho5Handoff = null
                if (pendingFriendDestination == FriendDestination.Companion) {
                    pendingFriendDestination = null
                }
            }
        }
    }

    LaunchedEffect(activeSheet, pendingSheet, pendingTabAfterSheetDismiss) {
        if (activeSheet != null) {
            return@LaunchedEffect
        }
        val nextTab = pendingTabAfterSheetDismiss
        if (nextTab != null) {
            pendingTabAfterSheetDismiss = null
            selectedTab = nextTab
        }
        val nextSheet = pendingSheet
        if (nextSheet != null) {
            pendingSheet = null
            if (shouldPromotePendingStudentSheet(nextSheet, appState.isPasscodeUnlocked.value)) {
                activeSheet = nextSheet
            } else {
                nextSheet.cancelPreflightIfAny()
            }
        }
    }

    LaunchedEffect(session.userId) {
        val nextUserId = session.userId
        if (lastObservedUserId != nextUserId) {
            lastObservedUserId = nextUserId
            pendingCrossTabCase = null
            pendingOpenCaseId = null
            resumeCaseAfterUnlock = null
            pendingFriendDestination = null
            pendingWho5Handoff = null
            isShowingFriendsDetail = false
            pendingTabAfterSheetDismiss = null
            activeSheet?.cancelPreflightIfAny()
            activeSheet = null
            pendingSheet?.cancelPreflightIfAny()
            pendingSheet = null
            selectedTab = StudentTab.HOME
            popHomeToRoot()
        }
        container.vaultStore.value.hydrateInitialStateIfNeeded()
        reconcileServerPasscodeState()
        consumePendingNotificationRoute()
        consumePendingFriendSearchIfReady(routeIfLocked = true)
    }

    LaunchedEffect(authoritativeProfileSyncNonce, vault) {
        reconcileServerPasscodeState()
    }

    LaunchedEffect(isPasscodeUnlocked) {
        if (isPasscodeUnlocked) {
            val caseToResume = resumeCaseAfterUnlock
            resumeCaseAfterUnlock = null
            if (
                caseToResume != null &&
                pendingOpenCaseId == null &&
                pendingNotificationRoute == null &&
                selectedTab == StudentTab.HOME
            ) {
                openCaseDetail(caseToResume)
            }
            consumePendingFriendSearchIfReady(routeIfLocked = false)
        } else {
            val activeCaseId = (homeBackStack.lastOrNull() as? HomeRoute.CaseDetail)?.caseId
            if (!appState.lastLockWasManual.value && activeCaseId != null) {
                resumeCaseAfterUnlock = activeCaseId
            } else if (appState.lastLockWasManual.value) {
                resumeCaseAfterUnlock = null
                pendingWho5Handoff = null
                pendingFriendDestination = null
            }
            popHomeToRoot()
            isShowingFriendsDetail = false
            companionSession.reset()
            if (requiresPasscodeForFriends) {
                if (isSensitivePasscodeSheet(activeSheet)) {
                    activeSheet?.cancelPreflightIfAny()
                    activeSheet = null
                }
                if (isSensitivePasscodeSheet(pendingSheet)) {
                    pendingSheet?.cancelPreflightIfAny()
                    pendingSheet = null
                }
            }
        }
    }

    LaunchedEffect(pendingNotificationRoute, session.userId) {
        if (pendingNotificationRoute != null) {
            consumePendingNotificationRoute()
        }
    }

    LaunchedEffect(foregroundResumeNonce) {
        if (foregroundResumeNonce != lastObservedForegroundResumeNonce) {
            lastObservedForegroundResumeNonce = foregroundResumeNonce
            consumePendingNotificationRoute()
            consumePendingFriendSearchIfReady(routeIfLocked = false)
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                consumePendingNotificationRoute()
                consumePendingFriendSearchIfReady(routeIfLocked = false)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    LaunchedEffect(
        session.userId,
        session.role,
        isForegroundActive,
        isInAppTrackingEnabled,
        areRealtimeStreamsHealthyAndReconciled,
    ) {
        if (
            !isForegroundActive ||
            !isInAppTrackingEnabled ||
            session.role != AppState.STUDENT_ROLE ||
            areRealtimeStreamsHealthyAndReconciled
        ) {
            return@LaunchedEffect
        }
        var consecutiveErrors = 0
        val initialSuccess = appState.syncMessageNotifications(force = false)
        consecutiveErrors = if (initialSuccess) 0 else 1
        while (isActive) {
            val baseSeconds = if (consecutiveErrors == 0) {
                NOTIFICATION_POLL_BASE_SECONDS
            } else {
                min(
                    NOTIFICATION_POLL_MAX_SECONDS,
                    NOTIFICATION_POLL_BASE_SECONDS * (1 shl min(consecutiveErrors, 3)).toDouble(),
                )
            }
            val jitteredMillis =
                (baseSeconds * Random.nextDouble(POLL_JITTER_MIN, POLL_JITTER_MAX) * 1_000.0).toLong()
            delay(jitteredMillis)
            val liveSession = appState.currentSession
            val streamsHealthyAndReconciled = appState.friendRealtime.isConnected.value &&
                !notifications.requiresFriendsReconcile.value &&
                appState.isCaseRealtimeConnected.value &&
                !notifications.requiresCasesReconcile.value
            if (
                !isActive ||
                !isForegroundActive ||
                !notifications.isInAppTrackingEnabled.value ||
                liveSession?.role != AppState.STUDENT_ROLE ||
                streamsHealthyAndReconciled
            ) {
                break
            }
            val succeeded = appState.syncMessageNotifications(force = false)
            consecutiveErrors = if (succeeded) 0 else min(consecutiveErrors + 1, 4)
        }
    }

    val shouldRunFriendRealtime = shouldRunFriendRealtimeStream(
        isForegroundVisible = isForegroundVisible,
        role = session.role,
        isPasscodeUnlocked = isPasscodeUnlocked,
    )
    val shouldRunCaseRealtime = isForegroundVisible &&
        session.role == AppState.STUDENT_ROLE &&
        (isPasscodeUnlocked || isInAppTrackingEnabled)

    LaunchedEffect(session.userId, session.token, session.serverHost, shouldRunFriendRealtime) {
        if (!shouldRunFriendRealtime) {
            return@LaunchedEffect
        }
        appState.runFriendRealtime(auth = session)
    }

    LaunchedEffect(session.userId, session.token, session.serverHost, shouldRunCaseRealtime) {
        if (!shouldRunCaseRealtime) {
            return@LaunchedEffect
        }
        appState.runCaseRealtime(auth = session)
    }

    val navigationSuiteScaffoldState = rememberNavigationSuiteScaffoldState()
    val isShowingCaseDetail = selectedTab == StudentTab.HOME && homeBackStack.size > 1
    val shouldHideNavigationBar = isShowingCaseDetail ||
        (selectedTab == StudentTab.FRIENDS && isShowingFriendsDetail)

    LaunchedEffect(shouldHideNavigationBar, reduceMotion) {
        if (shouldHideNavigationBar) {
            if (reduceMotion) {
                navigationSuiteScaffoldState.snapTo(NavigationSuiteScaffoldValue.Hidden)
            } else {
                navigationSuiteScaffoldState.hide()
            }
        } else {
            if (reduceMotion) {
                navigationSuiteScaffoldState.snapTo(NavigationSuiteScaffoldValue.Visible)
            } else {
                navigationSuiteScaffoldState.show()
            }
        }
    }

    val navSuiteColors = NavigationSuiteDefaults.colors(
        shortNavigationBarContainerColor = colors.cardBackground,
        shortNavigationBarContentColor = colors.textPrimary,
        navigationBarContainerColor = colors.cardBackground,
        navigationBarContentColor = colors.textPrimary,
        navigationRailContainerColor = colors.cardBackground,
        navigationRailContentColor = colors.textPrimary,
        navigationDrawerContainerColor = colors.cardBackground,
        navigationDrawerContentColor = colors.textPrimary,
    )

    val indicatorTint = colors.accent.copy(alpha = if (isDark) 0.22f else 0.12f)
    val navSuiteItemColors = NavigationSuiteDefaults.itemColors(
        navigationBarItemColors = NavigationBarItemDefaults.colors(
            selectedIconColor = colors.accentText,
            selectedTextColor = colors.accentText,
            indicatorColor = indicatorTint,
            unselectedIconColor = colors.textSecondary,
            unselectedTextColor = colors.textSecondary,
        ),
        navigationRailItemColors = NavigationRailItemDefaults.colors(
            selectedIconColor = colors.accentText,
            selectedTextColor = colors.accentText,
            indicatorColor = indicatorTint,
            unselectedIconColor = colors.textSecondary,
            unselectedTextColor = colors.textSecondary,
        ),
        navigationDrawerItemColors = NavigationDrawerItemDefaults.colors(
            selectedContainerColor = indicatorTint,
            unselectedContainerColor = Color.Transparent,
            selectedIconColor = colors.accentText,
            unselectedIconColor = colors.textSecondary,
            selectedTextColor = colors.accentText,
            unselectedTextColor = colors.textSecondary,
        ),
    )

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceBackground),
    ) {
        NavigationSuiteScaffold(
            navigationSuiteItems = {
                for (tab in StudentTab.entries) {
                    val badgeContent: (@Composable () -> Unit)? = when (tab) {
                        StudentTab.HOME -> {
                            {
                                HomeTabUnreadBadge(
                                    notifications = notifications,
                                    isPasscodeUnlocked = isPasscodeUnlocked,
                                )
                            }
                        }

                        StudentTab.FRIENDS -> {
                            {
                                FriendsTabUnreadBadge(
                                    notifications = notifications,
                                    isPasscodeUnlocked = isPasscodeUnlocked,
                                )
                            }
                        }

                        StudentTab.VAULT,
                        StudentTab.WELLNESS -> null
                    }
                    item(
                        selected = selectedTab == tab,
                        onClick = {
                            if (tab == StudentTab.HOME && selectedTab == StudentTab.HOME) {
                                popHomeToRoot()
                            } else {
                                selectedTab = tab
                            }
                        },
                        icon = {
                            Icon(
                                painter = painterResource(id = tab.iconRes),
                                contentDescription = null,
                                modifier = Modifier.size(TAB_ICON_SIZE),
                            )
                        },
                        label = {
                            Text(
                                text = tab.label,
                                style = typography.caption,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                        badge = badgeContent,
                        colors = navSuiteItemColors,
                    )
                }
            },
            modifier = Modifier.fillMaxSize(),
            navigationSuiteColors = navSuiteColors,
            containerColor = colors.surfaceBackground,
            contentColor = colors.textPrimary,
            state = navigationSuiteScaffoldState,
        ) {
            Column(modifier = Modifier.fillMaxSize()) {
                GlobalOfflineBanner(
                    isOffline = !isOnline,
                    applyTopSafeInsets = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f),
                ) {
                    tabSaveableStateHolder.SaveableStateProvider(key = selectedTab) {
                        when (selectedTab) {
                            StudentTab.HOME -> {
                                val homeSaveableDecorator = rememberSaveableStateHolderNavEntryDecorator<NavKey>()
                                val homeEntryDecorators = remember(homeSaveableDecorator) {
                                    listOf(homeSaveableDecorator)
                                }
                                val homeEntryProvider = remember(
                                    appState,
                                    vault,
                                    notifications,
                                    biometrics,
                                    homeBackStack,
                                ) {
                                    entryProvider<NavKey> {
                                        entry<HomeRoute.Root> {
                                            HomeReportScreen(
                                                appState = appState,
                                                vault = vault,
                                                notifications = notifications,
                                                biometrics = biometrics,
                                                isTabVisible = selectedTab == StudentTab.HOME &&
                                                    homeBackStack.lastOrNull() == HomeRoute.Root,
                                                pendingCrossTabCase = pendingCrossTabCase,
                                                pendingOpenCaseId = pendingOpenCaseId,
                                                onConsumePendingCase = {
                                                    pendingCrossTabCase = null
                                                    pendingOpenCaseId = null
                                                },
                                                onOpenSettings = {
                                                    presentSheet(ActiveStudentSheet.Settings)
                                                },
                                                onOpenReport = { initialImminentDanger ->
                                                    presentSheet(
                                                        ActiveStudentSheet.Report(
                                                            draft = CrossTabReportDraft(
                                                                initialImminentDanger = initialImminentDanger,
                                                            ),
                                                            openedFromHomeRoot = isHomeRootCurrentlyMounted(),
                                                        ),
                                                    )
                                                },
                                                onOpenCaseDetail = { caseId ->
                                                    openCaseDetail(caseId)
                                                },
                                                isReportSheetPresented = activeSheet is ActiveStudentSheet.Report,
                                                onOpenWitnessReport = {
                                                    presentSheet(
                                                        ActiveStudentSheet.Report(
                                                            draft = CrossTabReportDraft(
                                                                initialCategory = CaseCategory.WITNESS,
                                                                initialIsWitness = true,
                                                            ),
                                                            openedFromHomeRoot = isHomeRootCurrentlyMounted(),
                                                        ),
                                                    )
                                                },
                                                onOpenFriendSearch = {
                                                    presentFriendSearchSheet(
                                                        initialQuery = "",
                                                        autoOpenScanner = false,
                                                    )
                                                },
                                                modifier = Modifier.fillMaxSize(),
                                            )
                                        }
                                        entry<HomeRoute.CaseDetail> { route ->
                                            CaseDetailScreen(
                                                caseId = route.caseId,
                                                appState = appState,
                                                vault = vault,
                                                notifications = notifications,
                                                biometrics = biometrics,
                                                openChatTabNonce = openCaseChatNonce,
                                                onBack = {
                                                    if (homeBackStack.size > 1) {
                                                        homeBackStack.removeAt(homeBackStack.lastIndex)
                                                    }
                                                },
                                                onCaseUpdated = { updated ->
                                                    appState.upsertCachedCase(updated)
                                                },
                                                onCaseDeleted = { deletedCaseId ->
                                                    appState.removeCachedCase(deletedCaseId)
                                                    val topRoute = homeBackStack.lastOrNull()
                                                    if (
                                                        topRoute is HomeRoute.CaseDetail &&
                                                        topRoute.caseId == deletedCaseId
                                                    ) {
                                                        homeBackStack.removeAt(homeBackStack.lastIndex)
                                                    }
                                                },
                                                isTabVisible = selectedTab == StudentTab.HOME &&
                                                    homeBackStack.lastOrNull() == HomeRoute.CaseDetail(route.caseId),
                                                modifier = Modifier.fillMaxSize(),
                                            )
                                        }
                                    }
                                }
                                NavDisplay(
                                    backStack = homeBackStack,
                                    modifier = Modifier.fillMaxSize(),
                                    onBack = {
                                        if (homeBackStack.size > 1) {
                                            homeBackStack.removeAt(homeBackStack.lastIndex)
                                        }
                                    },
                                    entryDecorators = homeEntryDecorators,
                                    transitionSpec = {
                                        if (reduceMotion) {
                                            EnterTransition.None togetherWith ExitTransition.None
                                        } else {
                                            slideInHorizontally(
                                                animationSpec = AppMotion.gentleSpring(),
                                            ) { fullWidth -> fullWidth } +
                                                fadeIn(animationSpec = AppMotion.feedbackTween()) togetherWith
                                                slideOutHorizontally(
                                                    animationSpec = AppMotion.gentleSpring(),
                                                ) { fullWidth -> -fullWidth / 4 } +
                                                fadeOut(animationSpec = AppMotion.feedbackTween())
                                        }
                                    },
                                    popTransitionSpec = {
                                        if (reduceMotion) {
                                            EnterTransition.None togetherWith ExitTransition.None
                                        } else {
                                            slideInHorizontally(
                                                animationSpec = AppMotion.gentleSpring(),
                                            ) { fullWidth -> -fullWidth / 4 } +
                                                fadeIn(animationSpec = AppMotion.feedbackTween()) togetherWith
                                                slideOutHorizontally(
                                                    animationSpec = AppMotion.gentleSpring(),
                                                ) { fullWidth -> fullWidth } +
                                                fadeOut(animationSpec = AppMotion.feedbackTween())
                                        }
                                    },
                                    predictivePopTransitionSpec = { _ ->
                                        if (reduceMotion) {
                                            EnterTransition.None togetherWith ExitTransition.None
                                        } else {
                                            val predictiveSpec = AppMotion.predictiveBackIntOffsetTween
                                            slideInHorizontally(
                                                animationSpec = predictiveSpec,
                                            ) { fullWidth -> -fullWidth / 4 } +
                                                fadeIn(animationSpec = AppMotion.feedbackTween()) togetherWith
                                                slideOutHorizontally(
                                                    animationSpec = predictiveSpec,
                                                ) { fullWidth -> fullWidth } +
                                                fadeOut(animationSpec = AppMotion.feedbackTween())
                                        }
                                    },
                                    entryProvider = homeEntryProvider,
                                )
                            }

                            StudentTab.VAULT -> {
                                EvidenceVaultScreen(
                                    appState = appState,
                                    vault = vault,
                                    biometrics = biometrics,
                                    onOpenSettings = {
                                        presentSheet(ActiveStudentSheet.Settings)
                                    },
                                    onTriggerSensitiveRedReport = { sha256, note ->
                                        presentSheet(
                                            ActiveStudentSheet.Report(
                                                draft = CrossTabReportDraft(
                                                    initialImminentDanger = true,
                                                    initialCategory = CaseCategory.SENSITIVE_MEDIA,
                                                    initialSensitiveSha256 = sha256,
                                                    initialSensitiveNote = note,
                                                ),
                                                openedFromHomeRoot = false,
                                            ),
                                        )
                                    },
                                    onCreateReportWithVaultItem = { vaultItem ->
                                        presentSheet(
                                            ActiveStudentSheet.Report(
                                                draft = CrossTabReportDraft(
                                                    initialImminentDanger = false,
                                                    initialCategory = null,
                                                    initialDescription = vaultItem.occurredNote,
                                                    initialVaultItem = vaultItem,
                                                ),
                                                openedFromHomeRoot = false,
                                            ),
                                        )
                                    },
                                    onCreateBlankReport = {
                                        presentSheet(
                                            ActiveStudentSheet.Report(
                                                draft = CrossTabReportDraft(),
                                                openedFromHomeRoot = false,
                                            ),
                                        )
                                    },
                                    modifier = Modifier.fillMaxSize(),
                                )
                            }

                            StudentTab.WELLNESS -> {
                                WellnessScreen(
                                    appState = appState,
                                    vault = vault,
                                    biometrics = biometrics,
                                    onOpenSettings = {
                                        presentSheet(ActiveStudentSheet.Settings)
                                    },
                                    onOpenCompanion = {
                                        pendingWho5Handoff = null
                                        pendingFriendDestination = FriendDestination.Companion
                                        selectedTab = StudentTab.FRIENDS
                                    },
                                    onOpenCompanionWithWho5 = { handoff ->
                                        pendingWho5Handoff = handoff
                                        pendingFriendDestination = FriendDestination.Companion
                                        selectedTab = StudentTab.FRIENDS
                                    },
                                    onOpenReport = {
                                        presentSheet(
                                            ActiveStudentSheet.Report(
                                                draft = CrossTabReportDraft(),
                                                openedFromHomeRoot = false,
                                            ),
                                        )
                                    },
                                    isTabVisible = selectedTab == StudentTab.WELLNESS,
                                    onOpenFriendSearch = {
                                        presentFriendSearchSheet(
                                            initialQuery = "",
                                            autoOpenScanner = false,
                                        )
                                    },
                                    modifier = Modifier.fillMaxSize(),
                                )
                            }

                            StudentTab.FRIENDS -> {
                                FriendsScreen(
                                    appState = appState,
                                    vault = vault,
                                    notifications = notifications,
                                    biometrics = biometrics,
                                    companionSession = companionSession,
                                    isTabVisible = selectedTab == StudentTab.FRIENDS,
                                    pendingDestination = pendingFriendDestination,
                                    onConsumeDestination = {
                                        pendingFriendDestination = null
                                    },
                                    pendingWho5Handoff = pendingWho5Handoff,
                                    onConsumeWho5Handoff = {
                                        pendingWho5Handoff = null
                                    },
                                    onOpenSettings = {
                                        presentSheet(ActiveStudentSheet.Settings)
                                    },
                                    onOpenProfile = {
                                        presentProfileSheet()
                                    },
                                    onTriggerRedReport = {
                                        presentSheet(
                                            ActiveStudentSheet.Report(
                                                draft = CrossTabReportDraft(
                                                    initialImminentDanger = true,
                                                ),
                                                openedFromHomeRoot = false,
                                            ),
                                        )
                                    },
                                    onOpenReport = { prefilledDraft ->
                                        presentSheet(
                                            ActiveStudentSheet.Report(
                                                draft = CrossTabReportDraft(
                                                    initialDescription = prefilledDraft.orEmpty(),
                                                ),
                                                openedFromHomeRoot = false,
                                            ),
                                        )
                                    },
                                    onOpenCases = {
                                        popHomeToRoot()
                                        selectedTab = StudentTab.HOME
                                    },
                                    onActiveDestinationChanged = { hasDetail ->
                                        isShowingFriendsDetail = hasDetail
                                    },
                                    modifier = Modifier.fillMaxSize(),
                                )
                            }
                        }
                    }
                }
            }
        }

        InAppNotificationBannerHost(
            notifications = notifications,
            onConsumePendingNotificationRoute = ::consumePendingNotificationRoute,
            modifier = Modifier
                .align(Alignment.TopCenter)
                .zIndex(IN_APP_BANNER_Z_INDEX),
        )
    }

    val currentSheet = activeSheet
    if (currentSheet != null) {
        key(currentSheet.id) {
            when (currentSheet) {
                ActiveStudentSheet.Settings -> {
                    SettingsSheet(
                        appState = appState,
                        vault = vault,
                        notifications = notifications,
                        biometrics = biometrics,
                        onOpenProfile = {
                            presentProfileSheet()
                        },
                        onOpenProfileDirectly = {
                            presentSheet(ActiveStudentSheet.Profile)
                        },
                        onDismiss = {
                            if (activeSheet === currentSheet) {
                                activeSheet = null
                            }
                        },
                    )
                }

                ActiveStudentSheet.Profile -> {
                    ProfileSheet(
                        appState = appState,
                        onOpenFriendSearch = { autoOpenScanner ->
                            presentFriendSearchSheet(
                                initialQuery = "",
                                autoOpenScanner = autoOpenScanner,
                            )
                        },
                        onOpenFriendSearchWithQuery = { scannedCode ->
                            presentFriendSearchSheet(
                                initialQuery = scannedCode,
                                autoOpenScanner = false,
                            )
                        },
                        onDismiss = {
                            if (activeSheet === currentSheet) {
                                activeSheet = null
                            }
                        },
                    )
                }

                ActiveStudentSheet.PasscodeForProfile -> {
                    PasscodeSheet(
                        mode = if (hasSharedPasscode) PasscodeSheetMode.UNLOCK else PasscodeSheetMode.SETUP,
                        appState = appState,
                        vault = vault,
                        biometrics = biometrics,
                        reason = "Nhập mã khóa 4 chữ số để mở hồ sơ của bạn.",
                        biometricReason = "Mở khóa Hồ sơ của bạn.",
                        onUnlocked = {
                            appState.unlockPasscodeSession()
                            pendingSheet = ActiveStudentSheet.Profile
                        },
                        onDismiss = {
                            if (activeSheet === currentSheet) {
                                activeSheet = null
                            }
                        },
                    )
                }

                is ActiveStudentSheet.FriendSearch -> {
                    FriendSearchSheet(
                        initialQuery = currentSheet.initialQuery,
                        autoOpenScanner = currentSheet.autoOpenScanner,
                        preflightLookup = currentSheet.preflight,
                        autoSubmitInitialQuery = currentSheet.autoSubmitInitialQuery,
                        appState = appState,
                        onOpenFriendChat = { friendshipId ->
                            currentSheet.cancelPreflightIfAny()
                            pendingWho5Handoff = null
                            pendingFriendDestination = FriendDestination.Friend(friendshipId)
                            pendingTabAfterSheetDismiss = StudentTab.FRIENDS
                            activeSheet = null
                        },
                        onAcceptedFriend = {
                            appState.bumpFriendsRefresh()
                        },
                        onDismiss = {
                            currentSheet.cancelPreflightIfAny()
                            if (activeSheet === currentSheet) {
                                activeSheet = null
                            }
                        },
                    )
                }

                is ActiveStudentSheet.Report -> {
                    ReportFlowSheet(
                        draft = currentSheet.draft,
                        appState = appState,
                        vault = vault,
                        biometrics = biometrics,
                        onCaseCreated = { created ->
                            if (currentSheet.openedFromHomeRoot && isHomeRootCurrentlyMounted()) {
                                pendingCrossTabCase = created
                            } else {
                                appState.invalidateCasesCache()
                                popHomeToRoot()
                                selectedTab = StudentTab.HOME
                            }
                        },
                        onOpenCase = { created ->
                            if (currentSheet.openedFromHomeRoot && isHomeRootCurrentlyMounted()) {
                                pendingCrossTabCase = created
                            } else {
                                appState.invalidateCasesCache()
                                popHomeToRoot()
                            }
                            pendingOpenCaseId = created.id
                            activeSheet = null
                            selectedTab = StudentTab.HOME
                        },
                        onDismiss = {
                            if (activeSheet === currentSheet) {
                                activeSheet = null
                            }
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun InAppNotificationBannerHost(
    notifications: MessageNotificationCenter,
    onConsumePendingNotificationRoute: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val activeBanner by notifications.activeBanner.collectAsStateWithLifecycle()
    val currentOnConsumePendingNotificationRoute by rememberUpdatedState(
        onConsumePendingNotificationRoute,
    )

    InAppNotificationBannerOverlay(
        banner = activeBanner,
        onActivate = { activatedBanner ->
            notifications.activateBanner(activatedBanner)
            currentOnConsumePendingNotificationRoute()
        },
        onDismiss = {
            notifications.dismissBanner()
        },
        modifier = modifier,
    )
}

@Composable
private fun HomeTabUnreadBadge(
    notifications: MessageNotificationCenter,
    isPasscodeUnlocked: Boolean,
) {
    if (!isPasscodeUnlocked) {
        return
    }
    val unreadCaseCount by notifications.unreadCaseCount.collectAsStateWithLifecycle()
    if (unreadCaseCount <= 0) {
        return
    }
    TabUnreadBadge(
        count = unreadCaseCount,
        stateDescriptionText = "$unreadCaseCount phản hồi chưa đọc",
    )
}

@Composable
private fun FriendsTabUnreadBadge(
    notifications: MessageNotificationCenter,
    isPasscodeUnlocked: Boolean,
) {
    if (!isPasscodeUnlocked) {
        return
    }
    val unreadFriendCount by notifications.unreadFriendCount.collectAsStateWithLifecycle()
    if (unreadFriendCount <= 0) {
        return
    }
    TabUnreadBadge(
        count = unreadFriendCount,
        stateDescriptionText = "$unreadFriendCount tin nhắn chưa đọc",
    )
}

@Composable
private fun TabUnreadBadge(
    count: Int,
    stateDescriptionText: String,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Badge(
        containerColor = colors.laneRed,
        contentColor = colors.onProminent,
        modifier = Modifier.semantics {
            stateDescription = stateDescriptionText
        },
    ) {
        Text(
            text = formatBadgeCount(count),
            style = typography.caption2,
            maxLines = 1,
        )
    }
}

@Composable
private fun SyncSystemBarAppearance(isDark: Boolean) {
    if (LocalInspectionMode.current) {
        return
    }
    val view = LocalView.current
    val context = LocalContext.current
    val activity = remember(context) { context.findHostActivity() }

    DisposableEffect(activity, view, isDark) {
        val window = activity?.window
        if (window != null) {
            val controller = WindowCompat.getInsetsController(window, view)
            controller.isAppearanceLightStatusBars = !isDark
            controller.isAppearanceLightNavigationBars = !isDark
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                window.isNavigationBarContrastEnforced = false
            }
        }
        onDispose {}
    }
}

internal fun resolveProfilePresentationSheet(
    role: String,
    isPasscodeUnlocked: Boolean,
): ActiveStudentSheet? {
    if (role != AppState.STUDENT_ROLE) {
        return null
    }
    return if (isPasscodeUnlocked) {
        ActiveStudentSheet.Profile
    } else {
        ActiveStudentSheet.PasscodeForProfile
    }
}

internal fun isSensitivePasscodeSheet(sheet: ActiveStudentSheet?): Boolean {
    return sheet is ActiveStudentSheet.FriendSearch ||
        sheet is ActiveStudentSheet.Profile ||
        sheet is ActiveStudentSheet.PasscodeForProfile
}

internal fun shouldPromotePendingStudentSheet(
    sheet: ActiveStudentSheet,
    isPasscodeUnlocked: Boolean,
): Boolean {
    val requiresPasscodeUnlock = when (sheet) {
        ActiveStudentSheet.Profile,
        is ActiveStudentSheet.FriendSearch -> true
        ActiveStudentSheet.Settings,
        ActiveStudentSheet.PasscodeForProfile,
        is ActiveStudentSheet.Report -> false
    }
    return !requiresPasscodeUnlock || isPasscodeUnlocked
}

internal fun extractFriendCodeFromUri(uri: Uri): String? {
    if (!uri.scheme.equals(KEBEN_URI_SCHEME, ignoreCase = true)) {
        return null
    }
    var rawCandidate = uri.toString()
    if (uri.host.equals(FRIEND_URI_HOST, ignoreCase = true)) {
        val pathCode = uri.path?.trim('/').orEmpty()
        if (pathCode.isNotEmpty()) {
            rawCandidate = "${FriendCodeParser.QR_SCHEME_PREFIX}$pathCode"
        }
    }
    return FriendCodeParser.parseQrPayload(rawCandidate)
        ?: FriendCodeParser.parse(rawCandidate)
}

private fun formatBadgeCount(count: Int): String {
    return if (count > MAX_BADGE_DISPLAY_COUNT) {
        "$MAX_BADGE_DISPLAY_COUNT+"
    } else {
        count.toString()
    }
}

private fun Context.findHostActivity(): Activity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is Activity) {
            return current
        }
        current = current.baseContext
    }
    return current as? Activity
}
