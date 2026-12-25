package com.keben.app.features.staff

import android.content.Context
import android.content.ContextWrapper
import android.content.SharedPreferences
import android.os.SystemClock
import androidx.core.content.edit
import androidx.activity.compose.BackHandler
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationDrawerItemDefaults
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteDefaults
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffoldDefaults
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffoldValue
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteType
import androidx.compose.material3.adaptive.navigationsuite.rememberNavigationSuiteScaffoldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppContainer
import com.keben.app.app.AutoLockCallbackHolder
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.GlobalOfflineBanner
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.StableMap
import com.keben.app.core.design.StableSet
import com.keben.app.core.design.StableStringDraftStore
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.ThemeModeQuickToggle
import com.keben.app.core.design.rememberIsOnline
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseMessage
import com.keben.app.core.models.CaseSseEvent
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CounselorCaseFilter
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.School
import com.keben.app.core.models.SchoolHeatmap
import com.keben.app.core.models.SchoolMoodSummary
import com.keben.app.core.models.SlaState
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.models.StaffSseStatus
import com.keben.app.core.models.StaffWorkspaceTab
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.ApiError
import com.keben.app.core.networking.CaseStreamUpdate
import com.keben.app.core.notifications.NotificationSoundKind
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.SecureKeyValueStore
import java.io.IOException
import java.text.Collator
import java.util.Locale
import java.util.UUID
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.SetSerializer
import kotlinx.serialization.builtins.serializer

internal const val STAFF_CASE_PAGE_SIZE: Int = 50
internal const val STAFF_CREDENTIAL_BANNER_AUTO_DISMISS_MS: Long = 120_000L
private const val STAFF_FALLBACK_POLL_INTERVAL_MS: Long = 25_000L
private const val STAFF_STALE_RESUME_THRESHOLD_MS: Long = 10_000L
private const val STAFF_QUEUE_REFRESH_DEBOUNCE_MS: Long = 250L
private const val STAFF_MAX_LOCAL_MUTATIONS: Int = 64
private const val STAFF_MAX_DELETED_EVENTS: Int = 64
private const val STAFF_MAX_BADGE_COUNT: Int = 99
private const val STAFF_LOCK_OVERLAY_Z_INDEX: Float = 100f
private const val STAFF_RESTORATIVE_PREFS_PREFIX: String = "keben_staff_restorative_"
private const val ROLE_COUNSELOR: String = "counselor"
private const val ROLE_ADMIN: String = "admin"
private const val ROLE_STUDENT: String = "student"
private const val SSE_TYPE_RESYNC: String = "resync"
private const val SSE_TYPE_CASE_DELETED: String = "case_deleted"
private const val SSE_TYPE_CASE_MESSAGE: String = "case_message"
private const val SSE_TYPE_CASE_UPDATED: String = "case_updated"
private const val SSE_TYPE_RED_CREATED: String = "red_case_created"
private const val SSE_TYPE_RED_ESCALATED: String = "red_case_escalated"

private val staffNavIconSize = 22.dp
private val staffPillShape = RoundedCornerShape(999.dp)
private val staffAlertBannerShape = RoundedCornerShape(16.dp)
private val staffDialogShape = RoundedCornerShape(AppLayout.cardCornerRadius)
private val staffVietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")

internal val LocalStaffContentBottomInset = compositionLocalOf { 0.dp }

@Immutable
internal data class StaffCreatedInviteBanner(
    val message: String,
    val inviteCode: String,
)

@Immutable
internal data class StaffOneTimeCredentialBanner(
    val username: String,
    val password: String,
    val summary: String,
    val bannerId: String = UUID.randomUUID().toString(),
)

@Immutable
internal data class StaffAnalyticsSnapshot(
    val schoolId: String,
    val days: Int,
    val refreshNonce: Int,
    val moodSummary: SchoolMoodSummary?,
    val heatmap: SchoolHeatmap?,
)

@Stable
internal class StaffPortalTabMemory {
    var createdInviteBanner by mutableStateOf<StaffCreatedInviteBanner?>(null)
    var oneTimeCredentialBanner by mutableStateOf<StaffOneTimeCredentialBanner?>(null)
    var analyticsSnapshot by mutableStateOf<StaffAnalyticsSnapshot?>(null)
    var workbenchExtraSchoolId by mutableStateOf<String?>(null)
    var workbenchExtraCases by mutableStateOf<List<CaseItem>>(emptyList())
    var workbenchExtraServerCursorIds by mutableStateOf<List<String>>(emptyList())
    var workbenchExtraExhausted by mutableStateOf(false)
    var workbenchQueueResetNonce by mutableIntStateOf(0)
}

@Stable
internal class StaffPortalSessionViewModel : ViewModel() {
    private var boundUserId: String? = null
    var tabMemory: StaffPortalTabMemory = StaffPortalTabMemory()
        private set
    var chatDraftsByCase: SnapshotStateMap<String, String> = mutableStateMapOf()
        private set

    fun stateFor(userId: String): Pair<StaffPortalTabMemory, SnapshotStateMap<String, String>> {
        if (boundUserId != userId) {
            boundUserId = userId
            tabMemory = StaffPortalTabMemory()
            chatDraftsByCase = mutableStateMapOf()
        }
        return tabMemory to chatDraftsByCase
    }

    fun clear() {
        boundUserId = null
        tabMemory = StaffPortalTabMemory()
        chatDraftsByCase = mutableStateMapOf()
    }
}

private tailrec fun Context.findViewModelStoreOwner(): ViewModelStoreOwner? = when (this) {
    is ViewModelStoreOwner -> this
    is ContextWrapper -> baseContext.findViewModelStoreOwner()
    else -> null
}

private tailrec fun Context.findStaffHostFragmentActivity(): FragmentActivity? = when (this) {
    is FragmentActivity -> this
    is ContextWrapper -> baseContext.findStaffHostFragmentActivity()
    else -> null
}

@Immutable
internal data class StaffDeletedCaseEvent(
    val caseId: String,
    val seq: Long,
)

@Immutable
private data class StaffLiveAlertState(
    val redQueue: List<CaseSseEvent> = emptyList(),
    val routine: CaseSseEvent? = null,
) {
    val activeAlert: CaseSseEvent?
        get() = redQueue.firstOrNull() ?: routine

    val extraRedCount: Int
        get() = (redQueue.size - 1).coerceAtLeast(0)
}

private data class StaffNavItemSpec(
    val tab: StaffWorkspaceTab,
    val label: String,
    @param:DrawableRes
    val iconRes: Int,
)

@Composable
fun StaffPortalRoot(
    container: AppContainer,
    session: AuthSession,
    modifier: Modifier = Modifier,
    autoLockCallbackHolder: AutoLockCallbackHolder? = null,
) {
    val appState = container.appState
    val apiClient = container.apiClient
    val soundPlayer = container.soundPlayer
    val biometrics = container.biometrics
    val secureKeyValueStore = container.secureKeyValueStore
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val reduceMotion = LocalReduceMotion.current
    val context = LocalContext.current
    val view = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()
    val tabSaveableStateHolder = rememberSaveableStateHolder()
    val sessionViewModel = remember(context) {
        context.findViewModelStoreOwner()?.let { owner ->
            ViewModelProvider(owner)[StaffPortalSessionViewModel::class.java]
        }
    }
    val (tabMemory, chatDraftsByCase) = remember(sessionViewModel, session.userId) {
        sessionViewModel?.stateFor(session.userId)
            ?: (StaffPortalTabMemory() to mutableStateMapOf())
    }
    val stableChatDraftsByCase = remember(chatDraftsByCase) {
        StableStringDraftStore(chatDraftsByCase)
    }

    val isStaffSessionLocked by container.isStaffSessionLocked.collectAsStateWithLifecycle()

    DisposableEffect(sessionViewModel, session.userId) {
        onDispose {
            if (appState.currentSession?.userId != session.userId) {
                sessionViewModel?.clear()
            }
        }
    }

    DisposableEffect(lifecycleOwner, tabMemory) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP) {
                tabMemory.oneTimeCredentialBanner = null
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    LaunchedEffect(tabMemory.oneTimeCredentialBanner?.bannerId) {
        val activeBanner = tabMemory.oneTimeCredentialBanner ?: return@LaunchedEffect
        delay(STAFF_CREDENTIAL_BANNER_AUTO_DISMISS_MS)
        if (tabMemory.oneTimeCredentialBanner?.bannerId == activeBanner.bannerId) {
            tabMemory.oneTimeCredentialBanner = null
        }
    }

    val currentHandleStaffAutoLock by rememberUpdatedState(
        newValue = {
            tabMemory.oneTimeCredentialBanner = null
            container.lockStaffSession()
        },
    )
    DisposableEffect(autoLockCallbackHolder) {
        if (autoLockCallbackHolder != null) {
            val callback: () -> Unit = { currentHandleStaffAutoLock() }
            autoLockCallbackHolder.onAutoLock = callback
            onDispose {
                if (autoLockCallbackHolder.onAutoLock === callback) {
                    autoLockCallbackHolder.onAutoLock = null
                }
            }
        } else {
            onDispose {}
        }
    }

    val appearance by appState.appearance.collectAsStateWithLifecycle()
    val isOnline by rememberIsOnline()
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val isForegroundVisible = lifecycleState.isAtLeast(Lifecycle.State.STARTED)
    val isForegroundActive = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    val isCounselor = session.role == ROLE_COUNSELOR
    val isAdmin = session.role == ROLE_ADMIN
    val isResponder = StaffPortalHelpers.isCaseResponderRole(session.role)

    val navItems = remember(isAdmin) {
        buildList {
            add(
                StaffNavItemSpec(
                    tab = StaffWorkspaceTab.CASES,
                    label = "Hồ sơ",
                    iconRes = R.drawable.ic_keben_shield,
                ),
            )
            add(
                StaffNavItemSpec(
                    tab = StaffWorkspaceTab.ANALYTICS,
                    label = "Thống kê",
                    iconRes = R.drawable.ic_keben_sparkle,
                ),
            )
            if (isAdmin) {
                add(
                    StaffNavItemSpec(
                        tab = StaffWorkspaceTab.SCHOOLS,
                        label = "Trường học",
                        iconRes = R.drawable.ic_keben_vault,
                    ),
                )
                add(
                    StaffNavItemSpec(
                        tab = StaffWorkspaceTab.USERS,
                        label = "Tài khoản",
                        iconRes = R.drawable.ic_keben_friends,
                    ),
                )
            }
        }
    }

    var activeTab by rememberSaveable(session.userId, session.role) {
        mutableStateOf(StaffWorkspaceTab.CASES)
    }
    var selectedSchoolId by rememberSaveable(session.userId, session.role) {
        mutableStateOf(
            if (isAdmin && !session.schoolId.isNullOrBlank()) {
                session.schoolId
            } else {
                ""
            },
        )
    }
    var schools by remember(session.userId) { mutableStateOf<List<School>>(emptyList()) }
    var schoolsLoading by remember(session.userId) { mutableStateOf(false) }
    var schoolsError by remember(session.userId) { mutableStateOf<String?>(null) }
    var schoolsLoadTrigger by remember(session.userId) { mutableIntStateOf(0) }

    var cases by remember(session.userId) { mutableStateOf<List<CaseItem>>(emptyList()) }
    var pageOneServerCaseIds by remember(session.userId) { mutableStateOf<List<String>>(emptyList()) }
    var pageOneServerWasFull by remember(session.userId) { mutableStateOf(false) }
    var casesLoading by remember(session.userId) { mutableStateOf(false) }
    var casesRefreshing by remember(session.userId) { mutableStateOf(false) }
    var casesError by remember(session.userId) { mutableStateOf<String?>(null) }
    var selectedCaseId by rememberSaveable(session.userId) { mutableStateOf<String?>(null) }
    var isCompactCaseDetailOpen by rememberSaveable(session.userId) { mutableStateOf(false) }
    var analyticsTabLoading by remember(session.userId) { mutableStateOf(false) }
    var schoolsTabLoading by remember(session.userId) { mutableStateOf(false) }
    var usersTabLoading by remember(session.userId) { mutableStateOf(false) }

    var sseStatus by remember(session.userId, session.role) {
        mutableStateOf(if (isResponder) StaffSseStatus.CONNECTING else StaffSseStatus.DISCONNECTED)
    }
    var sseResyncNonce by remember(session.userId) { mutableIntStateOf(0) }
    var queueResetNonce by remember(session.userId) { mutableIntStateOf(0) }
    var activeCaseSyncNonce by remember(session.userId) { mutableIntStateOf(0) }
    var analyticsRefreshNonce by remember(session.userId) { mutableIntStateOf(0) }
    var schoolsRefreshNonce by remember(session.userId) { mutableIntStateOf(0) }
    var usersRefreshNonce by remember(session.userId) { mutableIntStateOf(0) }

    var alertState by remember(session.userId) { mutableStateOf(StaffLiveAlertState()) }
    var deletedCaseNotice by remember(session.userId) { mutableStateOf<String?>(null) }
    var unreadCaseIds by remember(session.userId) { mutableStateOf<Set<String>>(emptySet()) }
    var deletedCaseEvents by remember(session.userId) {
        mutableStateOf<List<StaffDeletedCaseEvent>>(emptyList())
    }
    var deletedEventSeq by remember(session.userId) { mutableLongStateOf(0L) }
    var restorativeByCase by remember(session.userId) {
        mutableStateOf<Map<String, Set<String>>>(emptyMap())
    }
    val recentLocalMutations = remember(session.userId) { LinkedHashMap<String, String>() }

    var isSoundMuted by remember(session.userId) {
        mutableStateOf(session.prefs.notificationSoundOff == true)
    }
    var showsSignOutDialog by remember { mutableStateOf(false) }
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }

    var casesRequestGeneration by remember(session.userId) { mutableLongStateOf(0L) }
    var schoolsRequestGeneration by remember(session.userId) { mutableLongStateOf(0L) }
    var lastCasesFetchedElapsedMs by remember(session.userId) { mutableLongStateOf(0L) }
    var casesDirty by remember(session.userId) { mutableStateOf(false) }
    var wasForegroundActive by remember(session.userId) { mutableStateOf(isForegroundActive) }
    var lastSseEventId by remember(session.userId) { mutableStateOf<String?>(null) }
    var debouncedRefreshJob by remember(session.userId) { mutableStateOf<Job?>(null) }

    val resolvedActiveTab = remember(activeTab, isAdmin) {
        if (!isAdmin && (activeTab == StaffWorkspaceTab.SCHOOLS || activeTab == StaffWorkspaceTab.USERS)) {
            StaffWorkspaceTab.CASES
        } else {
            activeTab
        }
    }

    val currentIsForegroundActive by rememberUpdatedState(isForegroundActive)
    val currentResolvedActiveTab by rememberUpdatedState(resolvedActiveTab)
    val currentIsOnline by rememberUpdatedState(isOnline)

    val urgentCount = remember(cases) {
        cases.count { item -> item.lane == CaseLane.RED && item.status != CaseStatus.CLOSED }
    }

    val restorativePersistMutex = remember(session.userId) { Mutex() }
    val latestRestorativeSnapshot = remember(session.userId) {
        AtomicReference<Map<String, Set<String>>>(emptyMap())
    }

    LaunchedEffect(session.userId, session.prefs.notificationSoundOff) {
        isSoundMuted = session.prefs.notificationSoundOff == true
    }

    LaunchedEffect(session.userId, secureKeyValueStore) {
        val loaded = withContext(Dispatchers.IO) {
            StaffRestorativeProgressStore.loadAndMigrate(
                context = context,
                secureStore = secureKeyValueStore,
                userId = session.userId,
            )
        }
        latestRestorativeSnapshot.set(loaded)
        restorativeByCase = loaded
    }

    fun recordLocalMutation(key: String, timestamp: String) {
        if (timestamp.isBlank()) {
            return
        }
        recentLocalMutations.remove(key)
        while (recentLocalMutations.size >= STAFF_MAX_LOCAL_MUTATIONS) {
            val eldestKey = recentLocalMutations.entries.firstOrNull()?.key ?: break
            recentLocalMutations.remove(eldestKey)
        }
        recentLocalMutations[key] = timestamp
    }

    fun persistRestorativeSnapshotAsync() {
        val targetUserId = session.userId
        coroutineScope.launch(Dispatchers.IO) {
            restorativePersistMutex.withLock {
                if (appState.currentSession?.userId == targetUserId) {
                    StaffRestorativeProgressStore.save(
                        secureStore = secureKeyValueStore,
                        userId = targetUserId,
                        stepsByCase = latestRestorativeSnapshot.get(),
                    )
                }
            }
        }
    }

    fun toggleRestorativeStep(caseId: String, stepId: String) {
        if (isAdmin) {
            return
        }
        val currentSet = restorativeByCase[caseId].orEmpty()
        val updatedSet = if (stepId in currentSet) {
            currentSet - stepId
        } else {
            currentSet + stepId
        }
        val updatedMap = if (updatedSet.isEmpty()) {
            restorativeByCase - caseId
        } else {
            restorativeByCase + (caseId to updatedSet)
        }
        latestRestorativeSnapshot.set(updatedMap)
        restorativeByCase = updatedMap
        persistRestorativeSnapshotAsync()
    }

    fun removeRestorativeForCase(caseId: String) {
        if (caseId in restorativeByCase) {
            val updatedMap = restorativeByCase - caseId
            latestRestorativeSnapshot.set(updatedMap)
            restorativeByCase = updatedMap
            persistRestorativeSnapshotAsync()
        }
    }

    suspend fun loadCasesInternal(
        schoolFilterId: String,
        pullRefresh: Boolean,
        silent: Boolean,
    ) {
        val generation = casesRequestGeneration + 1L
        casesRequestGeneration = generation
        if (pullRefresh) {
            casesRefreshing = true
        } else if (!silent) {
            casesLoading = true
        }
        if (!silent) {
            casesError = null
        }

        try {
            val loadedItems = appState.authorized { auth ->
                if (isCounselor) {
                    apiClient.listCounselorCases(
                        auth = auth,
                        filter = CounselorCaseFilter(
                            schoolId = schoolFilterId.ifBlank { null },
                            limit = STAFF_CASE_PAGE_SIZE,
                        ),
                    )
                } else {
                    val adminScopedSchool = if (isAdmin && session.schoolId.isNullOrBlank()) {
                        schoolFilterId.ifBlank { null }
                    } else {
                        null
                    }
                    apiClient.listSchoolCases(
                        auth = auth,
                        schoolId = adminScopedSchool,
                    )
                }
            }
            if (casesRequestGeneration != generation) {
                return
            }
            val serverOrderedIds = loadedItems.map { item -> item.id }
            val serverPageWasFull = loadedItems.size >= STAFF_CASE_PAGE_SIZE
            val sortedItems = StaffPortalHelpers.sortCasesByPriority(loadedItems)
            pageOneServerCaseIds = serverOrderedIds
            pageOneServerWasFull = serverPageWasFull
            cases = sortedItems
            casesError = null
            casesDirty = false
            lastCasesFetchedElapsedMs = SystemClock.elapsedRealtime()
            if (
                (isCounselor || (isAdmin && session.schoolId.isNullOrBlank())) &&
                schoolFilterId.isBlank() &&
                schools.isEmpty()
            ) {
                val fallback = buildFallbackSchoolsFromCases(sortedItems)
                if (fallback.isNotEmpty()) {
                    schools = fallback
                }
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            if (casesRequestGeneration != generation) {
                return
            }
            if (!silent || cases.isEmpty()) {
                casesError = error.message
            }
        } catch (error: IOException) {
            if (casesRequestGeneration != generation) {
                return
            }
            if (!silent || cases.isEmpty()) {
                casesError = appState.networkErrorMessage(error)
            }
        } catch (_: Exception) {
            if (casesRequestGeneration != generation) {
                return
            }
            if (!silent || cases.isEmpty()) {
                casesError = "Không tải được danh sách vụ việc."
            }
        } finally {
            if (casesRequestGeneration == generation) {
                casesLoading = false
                casesRefreshing = false
            }
        }
    }

    fun triggerCasesReload(
        schoolFilterId: String = selectedSchoolId,
        pullRefresh: Boolean = false,
        silent: Boolean = false,
        resetQueue: Boolean = false,
    ) {
        if (resetQueue) {
            queueResetNonce += 1
        }
        coroutineScope.launch {
            loadCasesInternal(
                schoolFilterId = schoolFilterId,
                pullRefresh = pullRefresh,
                silent = silent,
            )
        }
    }

    fun scheduleDebouncedQueueRefresh() {
        if (currentResolvedActiveTab != StaffWorkspaceTab.CASES) {
            casesDirty = true
            return
        }
        debouncedRefreshJob?.cancel()
        debouncedRefreshJob = coroutineScope.launch {
            delay(STAFF_QUEUE_REFRESH_DEBOUNCE_MS)
            if (currentResolvedActiveTab != StaffWorkspaceTab.CASES) {
                casesDirty = true
                return@launch
            }
            loadCasesInternal(
                schoolFilterId = selectedSchoolId,
                pullRefresh = false,
                silent = true,
            )
        }
    }

    fun handleSelectSchool(nextSchoolId: String) {
        if (nextSchoolId == selectedSchoolId) {
            return
        }
        selectedSchoolId = nextSchoolId
        selectedCaseId = null
        cases = emptyList()
        pageOneServerCaseIds = emptyList()
        pageOneServerWasFull = false
        casesError = null
        casesDirty = true
        queueResetNonce += 1
        if (currentResolvedActiveTab == StaffWorkspaceTab.CASES) {
            triggerCasesReload(
                schoolFilterId = nextSchoolId,
                pullRefresh = false,
                silent = false,
                resetQueue = false,
            )
        }
    }

    fun handleSelectCase(caseId: String?) {
        selectedCaseId = caseId
        deletedCaseNotice = null
        if (caseId != null && caseId in unreadCaseIds) {
            unreadCaseIds = unreadCaseIds - caseId
        }
    }

    fun handleOpenLiveAlert(event: CaseSseEvent) {
        val targetCaseId = event.caseId?.trim().orEmpty()
        if (targetCaseId.isEmpty()) {
            return
        }
        val targetSchoolId = event.schoolId?.trim().orEmpty()
        val resolvedSchoolId = if (
            targetSchoolId.isNotEmpty() &&
            selectedSchoolId.isNotEmpty() &&
            targetSchoolId != selectedSchoolId
        ) {
            selectedSchoolId = targetSchoolId
            cases = emptyList()
            casesError = null
            casesDirty = true
            pageOneServerCaseIds = emptyList()
            pageOneServerWasFull = false
            queueResetNonce += 1
            targetSchoolId
        } else {
            selectedSchoolId
        }
        alertState = StaffLiveAlertState(
            redQueue = alertState.redQueue.filterNot { item -> item.caseId == targetCaseId },
            routine = if (alertState.routine?.caseId == targetCaseId) null else alertState.routine,
        )
        activeTab = StaffWorkspaceTab.CASES
        handleSelectCase(targetCaseId)
        triggerCasesReload(
            schoolFilterId = resolvedSchoolId,
            pullRefresh = false,
            silent = true,
            resetQueue = false,
        )
    }

    fun handleDismissLiveAlert() {
        alertState = when {
            alertState.redQueue.isNotEmpty() -> alertState.copy(
                redQueue = alertState.redQueue.drop(1),
            )
            alertState.routine != null -> alertState.copy(routine = null)
            else -> alertState
        }
    }

    fun handleRefreshActiveTab() {
        when (resolvedActiveTab) {
            StaffWorkspaceTab.CASES -> {
                triggerCasesReload(
                    schoolFilterId = selectedSchoolId,
                    pullRefresh = false,
                    silent = false,
                    resetQueue = true,
                )
                if (selectedCaseId != null) {
                    activeCaseSyncNonce += 1
                }
            }
            StaffWorkspaceTab.ANALYTICS -> {
                analyticsRefreshNonce += 1
            }
            StaffWorkspaceTab.SCHOOLS -> {
                schoolsLoadTrigger += 1
                schoolsRefreshNonce += 1
            }
            StaffWorkspaceTab.USERS -> {
                schoolsLoadTrigger += 1
                usersRefreshNonce += 1
            }
        }
    }

    fun handleToggleSoundMute() {
        val nextMuted = !isSoundMuted
        isSoundMuted = nextMuted
        AppHaptics.selection(view)
        if (!nextMuted) {
            soundPlayer.play(
                kind = NotificationSoundKind.INCOMING_POP,
                isSoundEnabled = true,
                force = true,
            )
        }
        coroutineScope.launch {
            try {
                appState.updatePreferences(
                    UserPreferences(notificationSoundOff = nextMuted),
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
                if (appState.currentSession?.userId == session.userId) {
                    isSoundMuted = !nextMuted
                }
            }
        }
    }

    fun handleCaseUpdated(updated: CaseItem) {
        recordLocalMutation("${updated.id}:updated", updated.updatedAt)
        val activeSchool = selectedSchoolId
        if (activeSchool.isNotEmpty() && updated.schoolId != activeSchool) {
            return
        }
        val exists = cases.any { item -> item.id == updated.id }
        val nextCases = if (exists) {
            cases.map { item -> if (item.id == updated.id) updated else item }
        } else {
            listOf(updated) + cases
        }
        cases = StaffPortalHelpers.sortCasesByPriority(nextCases)
    }

    fun handleCaseMessageSent(caseId: String, message: CaseMessage) {
        recordLocalMutation("$caseId:message", message.createdAt)
        if (message.createdAt.isBlank()) {
            return
        }
        cases = cases.map { item ->
            if (item.id == caseId) item.copy(updatedAt = message.createdAt) else item
        }
    }

    fun handleIncomingCaseEvent(event: CaseSseEvent) {
        if (event.type == SSE_TYPE_RESYNC) {
            sseResyncNonce += 1
            queueResetNonce += 1
            scheduleDebouncedQueueRefresh()
            return
        }

        val eventCaseId = event.caseId?.trim().orEmpty()
        if (event.type == SSE_TYPE_CASE_DELETED) {
            if (eventCaseId.isNotEmpty()) {
                val nextSeq = deletedEventSeq + 1L
                deletedEventSeq = nextSeq
                deletedCaseEvents = (deletedCaseEvents + StaffDeletedCaseEvent(eventCaseId, nextSeq))
                    .takeLast(STAFF_MAX_DELETED_EVENTS)
                cases = cases.filterNot { item -> item.id == eventCaseId }
                alertState = StaffLiveAlertState(
                    redQueue = alertState.redQueue.filterNot { item -> item.caseId == eventCaseId },
                    routine = if (alertState.routine?.caseId == eventCaseId) null else alertState.routine,
                )
                if (eventCaseId in unreadCaseIds) {
                    unreadCaseIds = unreadCaseIds - eventCaseId
                }
                chatDraftsByCase.remove(eventCaseId)
                removeRestorativeForCase(eventCaseId)
                if (selectedCaseId == eventCaseId) {
                    selectedCaseId = null
                    val codeLabel = event.caseCode?.trim().orEmpty()
                    deletedCaseNotice = if (codeLabel.isNotEmpty()) {
                        "Hồ sơ $codeLabel đã bị xóa."
                    } else {
                        "Hồ sơ đang xem đã bị xóa."
                    }
                }
            }
            scheduleDebouncedQueueRefresh()
            return
        }

        val localCase = cases.firstOrNull { item -> item.id == eventCaseId }
        val eventTimestamp = event.createdAt?.trim().orEmpty()
        val isKnownUpdateEcho = event.type == SSE_TYPE_CASE_UPDATED &&
            eventTimestamp.isNotEmpty() &&
            (
                localCase?.updatedAt == eventTimestamp ||
                    recentLocalMutations["$eventCaseId:updated"] == eventTimestamp
                )
        val isKnownMessageEcho = event.type == SSE_TYPE_CASE_MESSAGE &&
            event.senderRole == session.role &&
            eventTimestamp.isNotEmpty() &&
            recentLocalMutations["$eventCaseId:message"] == eventTimestamp
        val isSelfEcho = isKnownUpdateEcho || isKnownMessageEcho

        val isRedAlert = event.type == SSE_TYPE_RED_CREATED || event.type == SSE_TYPE_RED_ESCALATED
        val isActiveNow = currentIsForegroundActive
        val isViewingSameCase = isActiveNow &&
            currentResolvedActiveTab == StaffWorkspaceTab.CASES &&
            eventCaseId.isNotEmpty() &&
            selectedCaseId == eventCaseId

        if (isRedAlert) {
            alertState = alertState.copy(
                redQueue = listOf(event) + alertState.redQueue.filterNot { item ->
                    eventCaseId.isNotEmpty() && item.caseId == eventCaseId
                },
            )
            if (!isSoundMuted) {
                soundPlayer.play(
                    kind = NotificationSoundKind.IN_APP_NOTIFY,
                    isSoundEnabled = true,
                )
            }
            if (isActiveNow) {
                AppHaptics.warning(view)
            }
        } else {
            val isSelfNoise = isSelfEcho || (
                isViewingSameCase && (
                    event.type == SSE_TYPE_CASE_UPDATED ||
                        (event.type == SSE_TYPE_CASE_MESSAGE && event.senderRole != ROLE_STUDENT)
                    )
                )
            if (!isSelfNoise) {
                alertState = alertState.copy(routine = event)
            }
            if (event.type == SSE_TYPE_CASE_MESSAGE && event.senderRole == ROLE_STUDENT) {
                if (!isViewingSameCase && !isSoundMuted) {
                    soundPlayer.play(
                        kind = NotificationSoundKind.IN_APP_NOTIFY,
                        isSoundEnabled = true,
                    )
                } else if (isViewingSameCase && !isSoundMuted) {
                    soundPlayer.play(
                        kind = NotificationSoundKind.INCOMING_POP,
                        isSoundEnabled = true,
                    )
                }
            }
        }

        if (
            event.type == SSE_TYPE_CASE_MESSAGE &&
            event.senderRole == ROLE_STUDENT &&
            eventCaseId.isNotEmpty() &&
            eventCaseId != selectedCaseId
        ) {
            unreadCaseIds = unreadCaseIds + eventCaseId
        }

        if (isSelfEcho) {
            return
        }
        if (eventCaseId.isNotEmpty() && selectedCaseId == eventCaseId) {
            activeCaseSyncNonce += 1
        }
        scheduleDebouncedQueueRefresh()
    }

    LaunchedEffect(session.userId, session.role, schoolsLoadTrigger) {
        if (!isCounselor && !isAdmin) {
            schools = emptyList()
            schoolsLoading = false
            schoolsError = null
            return@LaunchedEffect
        }
        val generation = schoolsRequestGeneration + 1L
        schoolsRequestGeneration = generation
        schoolsLoading = true
        schoolsError = null
        try {
            val loadedSchools = appState.authorized { auth ->
                if (isAdmin) {
                    apiClient.listAdminSchools(auth)
                } else {
                    apiClient.listCounselorSchools(auth)
                }
            }
            if (schoolsRequestGeneration == generation) {
                val sortedSchools = sortSchoolsForStaffPortal(loadedSchools)
                schools = sortedSchools
                if (
                    isCounselor &&
                    selectedSchoolId.isNotEmpty() &&
                    sortedSchools.none { school -> school.id == selectedSchoolId }
                ) {
                    selectedSchoolId = ""
                    selectedCaseId = null
                    cases = emptyList()
                    pageOneServerCaseIds = emptyList()
                    pageOneServerWasFull = false
                    casesDirty = true
                    queueResetNonce += 1
                }
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            if (schoolsRequestGeneration == generation) {
                schoolsError = error.message
            }
        } catch (error: IOException) {
            if (schoolsRequestGeneration == generation) {
                schoolsError = appState.networkErrorMessage(error)
            }
        } catch (_: Exception) {
            if (schoolsRequestGeneration == generation) {
                schoolsError = "Không tải được danh sách trường học."
            }
        } finally {
            if (schoolsRequestGeneration == generation) {
                schoolsLoading = false
            }
        }
    }

    LaunchedEffect(session.userId, session.role, resolvedActiveTab, selectedSchoolId) {
        if (resolvedActiveTab != StaffWorkspaceTab.CASES) {
            return@LaunchedEffect
        }
        val isStale = lastCasesFetchedElapsedMs == 0L ||
            casesDirty ||
            (SystemClock.elapsedRealtime() - lastCasesFetchedElapsedMs > STAFF_STALE_RESUME_THRESHOLD_MS)
        if (isStale) {
            loadCasesInternal(
                schoolFilterId = selectedSchoolId,
                pullRefresh = false,
                silent = cases.isNotEmpty(),
            )
        }
    }

    LaunchedEffect(isForegroundActive) {
        val becameActive = isForegroundActive && !wasForegroundActive
        wasForegroundActive = isForegroundActive
        if (becameActive && isOnline && resolvedActiveTab == StaffWorkspaceTab.CASES) {
            val elapsedSinceLastFetch = SystemClock.elapsedRealtime() - lastCasesFetchedElapsedMs
            if (lastCasesFetchedElapsedMs == 0L || elapsedSinceLastFetch > STAFF_STALE_RESUME_THRESHOLD_MS) {
                loadCasesInternal(
                    schoolFilterId = selectedSchoolId,
                    pullRefresh = false,
                    silent = true,
                )
                if (selectedCaseId != null) {
                    activeCaseSyncNonce += 1
                }
            }
        }
    }

    val currentHandleIncomingCaseEvent by rememberUpdatedState(::handleIncomingCaseEvent)
    val currentScheduleDebouncedQueueRefresh by rememberUpdatedState(::scheduleDebouncedQueueRefresh)

    LaunchedEffect(
        session.userId,
        session.token,
        session.serverHost,
        session.role,
        isForegroundVisible,
        isOnline,
    ) {
        if (!isResponder) {
            sseStatus = StaffSseStatus.DISCONNECTED
            return@LaunchedEffect
        }
        if (!isOnline) {
            sseStatus = StaffSseStatus.DISCONNECTED
            return@LaunchedEffect
        }
        if (!isForegroundVisible) {
            return@LaunchedEffect
        }

        var hasConnectedOnce = false
        var sawDisruption = false
        sseStatus = StaffSseStatus.CONNECTING

        val stream = if (isCounselor) {
            apiClient.counselorEventStream(auth = session, lastEventId = lastSseEventId)
        } else {
            apiClient.schoolEventStream(auth = session, lastEventId = lastSseEventId)
        }

        stream.collect { update ->
            when (update) {
                CaseStreamUpdate.Connected -> {
                    val shouldResync = hasConnectedOnce || sawDisruption
                    hasConnectedOnce = true
                    sawDisruption = false
                    sseStatus = StaffSseStatus.CONNECTED
                    if (shouldResync) {
                        if (isCounselor) {
                            schoolsLoadTrigger += 1
                        }
                        sseResyncNonce += 1
                        queueResetNonce += 1
                        currentScheduleDebouncedQueueRefresh()
                    }
                }

                CaseStreamUpdate.Disconnected -> {
                    sawDisruption = true
                    sseStatus = if (currentIsOnline) {
                        StaffSseStatus.RECONNECTING
                    } else {
                        StaffSseStatus.DISCONNECTED
                    }
                }

                is CaseStreamUpdate.Unauthorized -> {
                    val error = update.error
                    if (error.isCounselorAssignmentsChanged) {
                        sseStatus = StaffSseStatus.RECONNECTING
                        schoolsLoadTrigger += 1
                    } else if (error is ApiError.Server && error.statusCode == 403 && !error.isAccountDisabled) {
                        sseStatus = StaffSseStatus.FORBIDDEN
                    } else {
                        sseStatus = StaffSseStatus.UNAUTHORIZED
                        appState.expireSession(error.message)
                    }
                }

                is CaseStreamUpdate.Event -> {
                    val frameEventId = update.frame.eventId
                    if (!frameEventId.isNullOrBlank()) {
                        lastSseEventId = frameEventId
                    }
                    currentHandleIncomingCaseEvent(update.frame.event)
                }
            }
        }
    }

    LaunchedEffect(
        session.userId,
        session.role,
        resolvedActiveTab,
        selectedSchoolId,
        isForegroundActive,
        isOnline,
        sseStatus,
    ) {
        val shouldPoll = isForegroundActive &&
            isOnline &&
            resolvedActiveTab == StaffWorkspaceTab.CASES &&
            (!isResponder || sseStatus != StaffSseStatus.CONNECTED)
        if (!shouldPoll) {
            return@LaunchedEffect
        }
        while (isActive) {
            delay(STAFF_FALLBACK_POLL_INTERVAL_MS)
            if (!isActive || !isForegroundActive || !isOnline || resolvedActiveTab != StaffWorkspaceTab.CASES) {
                break
            }
            loadCasesInternal(
                schoolFilterId = selectedSchoolId,
                pullRefresh = false,
                silent = true,
            )
            if (selectedCaseId != null) {
                activeCaseSyncNonce += 1
            }
        }
    }

    BackHandler(enabled = resolvedActiveTab != StaffWorkspaceTab.CASES) {
        activeTab = StaffWorkspaceTab.CASES
    }

    val navigationSuiteScaffoldState = rememberNavigationSuiteScaffoldState()
    val hideNavSuiteForCompactDetail = resolvedActiveTab == StaffWorkspaceTab.CASES && isCompactCaseDetailOpen
    val navSuiteLayoutType = NavigationSuiteScaffoldDefaults.navigationSuiteType(
        currentWindowAdaptiveInfoV2(),
    )
    val isBottomBarLayout = navSuiteLayoutType == NavigationSuiteType.ShortNavigationBarCompact ||
        navSuiteLayoutType == NavigationSuiteType.ShortNavigationBarMedium ||
        navSuiteLayoutType == NavigationSuiteType.NavigationBar
    val bottomContentInset = if (hideNavSuiteForCompactDetail || !isBottomBarLayout) {
        WindowInsets.navigationBars
            .only(WindowInsetsSides.Bottom)
            .asPaddingValues()
            .calculateBottomPadding()
    } else {
        0.dp
    }

    LaunchedEffect(hideNavSuiteForCompactDetail, reduceMotion) {
        if (hideNavSuiteForCompactDetail) {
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
    val indicatorTint = remember(colors, isDark) {
        colors.accent.copy(alpha = if (isDark) 0.22f else 0.12f)
    }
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

    val isSchoolContextTab = resolvedActiveTab == StaffWorkspaceTab.CASES ||
        resolvedActiveTab == StaffWorkspaceTab.ANALYTICS
    val showSchoolSelector = isSchoolContextTab && (
        schools.size > 1 || isCounselor || (isAdmin && session.schoolId.isNullOrBlank())
        )
    val showAllSchoolsOption = resolvedActiveTab != StaffWorkspaceTab.ANALYTICS || schools.isEmpty()
    val effectiveSchoolSelectionId = if (
        resolvedActiveTab == StaffWorkspaceTab.ANALYTICS &&
        selectedSchoolId.isEmpty() &&
        schools.isNotEmpty()
    ) {
        schools.first().id
    } else {
        selectedSchoolId
    }
    val scopedSchoolLabel = remember(session.schoolId, session.schoolName, schools) {
        StaffPortalHelpers.resolveSchoolName(
            schoolId = session.schoolId,
            schools = schools,
            session = session,
        ) ?: session.schoolId?.takeIf { id -> id.isNotBlank() }
    }
    val showHeaderContextRow = isSchoolContextTab && (
        showSchoolSelector || !scopedSchoolLabel.isNullOrBlank() || isResponder
        )
    val isActiveTabRefreshing = when (resolvedActiveTab) {
        StaffWorkspaceTab.CASES -> casesLoading || casesRefreshing
        StaffWorkspaceTab.ANALYTICS -> analyticsTabLoading
        StaffWorkspaceTab.SCHOOLS -> schoolsLoading || schoolsTabLoading
        StaffWorkspaceTab.USERS -> schoolsLoading || usersTabLoading
    }
    val hasVisibleTopNotice = !isOnline ||
        (isResponder && sseStatus == StaffSseStatus.FORBIDDEN) ||
        (
            isOnline && isResponder && (
                sseStatus == StaffSseStatus.DISCONNECTED || sseStatus == StaffSseStatus.RECONNECTING
                )
            ) ||
        (showSchoolSelector && !schoolsError.isNullOrBlank()) ||
        !deletedCaseNotice.isNullOrBlank() ||
        alertState.activeAlert != null
    val stableSchools = remember(schools) { StableList(schools) }
    val stableCases = remember(cases) { StableList(cases) }
    val stablePageOneServerCaseIds = remember(pageOneServerCaseIds) {
        StableList(pageOneServerCaseIds)
    }
    val stableRestorativeByCase = remember(restorativeByCase) {
        StableMap(restorativeByCase.mapValues { (_, steps) -> StableSet(steps) })
    }
    val stableUnreadCaseIds = remember(unreadCaseIds) { StableSet(unreadCaseIds) }
    val stableDeletedCaseEvents = remember(deletedCaseEvents) { StableList(deletedCaseEvents) }

    val underlyingPortalModifier = if (isStaffSessionLocked) {
        Modifier
            .fillMaxSize()
            .focusProperties { canFocus = false }
            .clearAndSetSemantics {
                hideFromAccessibility()
            }
    } else {
        Modifier.fillMaxSize()
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceBackground),
    ) {
        Box(modifier = underlyingPortalModifier) {
            NavigationSuiteScaffold(
            navigationSuiteItems = {
                for (spec in navItems) {
                    val badgeContent: (@Composable () -> Unit)? = if (
                        spec.tab == StaffWorkspaceTab.CASES && urgentCount > 0
                    ) {
                        {
                            Badge(
                                containerColor = colors.prominentRedFill,
                                contentColor = colors.onProminent,
                                modifier = Modifier.semantics {
                                    stateDescription = "$urgentCount hồ sơ khẩn cấp đang mở"
                                },
                            ) {
                                Text(
                                    text = formatStaffBadgeCount(urgentCount),
                                    style = typography.caption2,
                                    maxLines = 1,
                                )
                            }
                        }
                    } else {
                        null
                    }
                    item(
                        selected = resolvedActiveTab == spec.tab,
                        onClick = {
                            if (spec.tab == StaffWorkspaceTab.CASES && resolvedActiveTab == StaffWorkspaceTab.CASES) {
                                handleSelectCase(null)
                            } else {
                                activeTab = spec.tab
                            }
                        },
                        icon = {
                            Icon(
                                painter = painterResource(id = spec.iconRes),
                                contentDescription = null,
                                modifier = Modifier.size(staffNavIconSize),
                            )
                        },
                        label = {
                            Text(
                                text = spec.label,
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
            layoutType = navSuiteLayoutType,
            navigationSuiteColors = navSuiteColors,
            containerColor = colors.surfaceBackground,
            contentColor = colors.textPrimary,
            state = navigationSuiteScaffoldState,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .background(colors.surfaceBackground)
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal),
                    ),
            ) {
                if (!hideNavSuiteForCompactDetail) {
                    StaffPortalHeaderBar(
                        session = session,
                        schools = stableSchools,
                        selectedSchoolId = effectiveSchoolSelectionId,
                        showContextRow = showHeaderContextRow,
                        showSchoolSelector = showSchoolSelector,
                        showAllSchoolsOption = showAllSchoolsOption,
                        scopedSchoolLabel = scopedSchoolLabel,
                        isResponder = isResponder,
                        sseStatus = sseStatus,
                        isRefreshing = isActiveTabRefreshing,
                        isSoundMuted = isSoundMuted,
                        appearance = appearance,
                        onSelectSchool = ::handleSelectSchool,
                        onRefresh = ::handleRefreshActiveTab,
                        onToggleSoundMute = ::handleToggleSoundMute,
                        onSelectAppearance = appState::setAppearance,
                        onRequestSignOut = { showsSignOutDialog = true },
                    )
                }

                Column(
                    modifier = if (hideNavSuiteForCompactDetail && hasVisibleTopNotice) {
                        Modifier
                            .fillMaxWidth()
                            .windowInsetsPadding(
                                WindowInsets.safeDrawing.only(WindowInsetsSides.Top),
                            )
                    } else {
                        Modifier.fillMaxWidth()
                    },
                ) {
                    GlobalOfflineBanner(isOffline = !isOnline)

                    StaffPortalNoticeStack(
                        isOnline = isOnline,
                        isResponder = isResponder,
                        sseStatus = sseStatus,
                        schoolsError = if (showSchoolSelector) schoolsError else null,
                        deletedCaseNotice = deletedCaseNotice,
                        alertState = alertState,
                        schools = stableSchools,
                        session = session,
                        onRefresh = ::handleRefreshActiveTab,
                        onRetrySchools = { schoolsLoadTrigger += 1 },
                        onDismissDeletedCaseNotice = { deletedCaseNotice = null },
                        onOpenLiveAlert = ::handleOpenLiveAlert,
                        onDismissLiveAlert = ::handleDismissLiveAlert,
                    )
                }

                CompositionLocalProvider(
                    LocalStaffContentBottomInset provides bottomContentInset,
                ) {
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth(),
                    ) {
                        tabSaveableStateHolder.SaveableStateProvider(
                            key = "${session.userId}:${resolvedActiveTab.name}",
                        ) {
                            when (resolvedActiveTab) {
                                StaffWorkspaceTab.CASES -> {
                                    StaffCaseWorkbenchScreen(
                                        session = session,
                                        appState = appState,
                                        soundPlayer = soundPlayer,
                                        isSoundMuted = isSoundMuted,
                                        cases = stableCases,
                                        pageOneServerCaseIds = stablePageOneServerCaseIds,
                                        pageOneServerWasFull = pageOneServerWasFull,
                                        schools = stableSchools,
                                        selectedSchoolId = selectedSchoolId,
                                        loading = casesLoading,
                                        isRefreshing = casesRefreshing,
                                        error = casesError,
                                        selectedCaseId = selectedCaseId,
                                        onSelectCase = ::handleSelectCase,
                                        onRefresh = {
                                            triggerCasesReload(
                                                schoolFilterId = selectedSchoolId,
                                                pullRefresh = true,
                                                silent = false,
                                                resetQueue = true,
                                            )
                                            if (selectedCaseId != null) {
                                                activeCaseSyncNonce += 1
                                            }
                                        },
                                        onCaseUpdated = ::handleCaseUpdated,
                                        onCaseMessageSent = ::handleCaseMessageSent,
                                        restorativeByCase = stableRestorativeByCase,
                                        onToggleRestorativeStep = ::toggleRestorativeStep,
                                        chatDraftsByCase = stableChatDraftsByCase,
                                        unreadCaseIds = stableUnreadCaseIds,
                                        deletedCaseEvents = stableDeletedCaseEvents,
                                        queueResetNonce = queueResetNonce,
                                        sseResyncNonce = sseResyncNonce,
                                        activeCaseSyncNonce = activeCaseSyncNonce,
                                        onCompactDetailVisibleChanged = { visible ->
                                            isCompactCaseDetailOpen = visible
                                        },
                                        onShowToast = { toastData -> statusToast = toastData },
                                        applyCompactDetailTopInsets = !hasVisibleTopNotice,
                                        tabMemory = tabMemory,
                                        modifier = Modifier.fillMaxSize(),
                                    )
                                }

                                StaffWorkspaceTab.ANALYTICS -> {
                                    StaffAnalyticsScreen(
                                        session = session,
                                        appState = appState,
                                        schools = stableSchools,
                                        selectedSchoolId = selectedSchoolId,
                                        refreshNonce = analyticsRefreshNonce,
                                        onLoadingChanged = { busy -> analyticsTabLoading = busy },
                                        tabMemory = tabMemory,
                                        modifier = Modifier.fillMaxSize(),
                                    )
                                }

                                StaffWorkspaceTab.SCHOOLS -> {
                                    AdminSchoolsScreen(
                                        session = session,
                                        appState = appState,
                                        schools = stableSchools,
                                        onSchoolsChanged = { updatedSchools ->
                                            schools = sortSchoolsForStaffPortal(updatedSchools)
                                        },
                                        refreshNonce = schoolsRefreshNonce,
                                        schoolsLoading = schoolsLoading,
                                        onLoadingChanged = { busy -> schoolsTabLoading = busy },
                                        tabMemory = tabMemory,
                                        modifier = Modifier.fillMaxSize(),
                                    )
                                }

                                StaffWorkspaceTab.USERS -> {
                                    AdminUsersScreen(
                                        session = session,
                                        appState = appState,
                                        schools = stableSchools,
                                        refreshNonce = usersRefreshNonce,
                                        onLoadingChanged = { busy -> usersTabLoading = busy },
                                        tabMemory = tabMemory,
                                        modifier = Modifier.fillMaxSize(),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

            StatusToastHost(
                toast = statusToast,
                onDismiss = { statusToast = null },
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top)),
            )
        }

        if (isStaffSessionLocked) {
            BackHandler(enabled = true) {}
            StaffSessionLockOverlay(
                biometrics = biometrics,
                onUnlocked = {
                    container.unlockStaffSession()
                },
                onSignOut = {
                    showsSignOutDialog = false
                    sessionViewModel?.clear()
                    appState.signOut()
                },
                modifier = Modifier
                    .fillMaxSize()
                    .zIndex(STAFF_LOCK_OVERLAY_Z_INDEX),
            )
        }
    }

    if (showsSignOutDialog && !isStaffSessionLocked) {
        AlertDialog(
            onDismissRequest = { showsSignOutDialog = false },
            shape = staffDialogShape,
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Đăng xuất khỏi cổng xử lý?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Phiên làm việc của ${session.displayName} sẽ kết thúc trên thiết bị này.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        showsSignOutDialog = false
                        sessionViewModel?.clear()
                        appState.signOut()
                    },
                ) {
                    Text(
                        text = "Đăng xuất",
                        style = typography.action,
                        color = colors.statusCritical,
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { showsSignOutDialog = false }) {
                    Text(
                        text = "Hủy",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }
}

@Composable
private fun StaffPortalHeaderBar(
    session: AuthSession,
    schools: StableList<School>,
    selectedSchoolId: String,
    showContextRow: Boolean,
    showSchoolSelector: Boolean,
    showAllSchoolsOption: Boolean,
    scopedSchoolLabel: String?,
    isResponder: Boolean,
    sseStatus: StaffSseStatus,
    isRefreshing: Boolean,
    isSoundMuted: Boolean,
    appearance: AppAppearance,
    onSelectSchool: (String) -> Unit,
    onRefresh: () -> Unit,
    onToggleSoundMute: () -> Unit,
    onSelectAppearance: (AppAppearance) -> Unit,
    onRequestSignOut: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val roleLabel = when (session.role) {
        ROLE_COUNSELOR -> "Tư vấn"
        ROLE_ADMIN -> "Quản trị"
        else -> "Nhà trường"
    }

    Surface(
        modifier = modifier.fillMaxWidth(),
        color = colors.cardBackground,
        contentColor = colors.textPrimary,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top)),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(
                        start = AppLayout.compactHorizontal,
                        top = 6.dp,
                        end = 6.dp,
                        bottom = 6.dp,
                    ),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    modifier = Modifier.weight(1f),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_shield),
                        contentDescription = null,
                        tint = colors.accent,
                        modifier = Modifier.size(20.dp),
                    )
                    Text(
                        text = "Kề Bên",
                        style = typography.title3,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f, fill = false)
                            .semantics { heading() },
                    )
                    StaffMetaTag(
                        label = roleLabel,
                        tint = colors.accentText,
                    )
                }

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    IconButton(
                        onClick = onRefresh,
                        enabled = !isRefreshing,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        if (isRefreshing) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                color = colors.accentText,
                                strokeWidth = 2.dp,
                            )
                        } else {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_refresh),
                                contentDescription = "Làm mới dữ liệu",
                                tint = colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }

                    if (isResponder) {
                        IconButton(
                            onClick = onToggleSoundMute,
                            modifier = Modifier
                                .size(AppLayout.minTouchTarget)
                                .semantics {
                                    stateDescription = if (isSoundMuted) {
                                        "Âm thanh thông báo đang tắt"
                                    } else {
                                        "Âm thanh thông báo đang bật"
                                    }
                                },
                        ) {
                            Icon(
                                painter = painterResource(
                                    id = if (isSoundMuted) {
                                        R.drawable.ic_keben_volume_off
                                    } else {
                                        R.drawable.ic_keben_volume_on
                                    },
                                ),
                                contentDescription = if (isSoundMuted) {
                                    "Bật âm thanh thông báo"
                                } else {
                                    "Tắt âm thanh thông báo"
                                },
                                tint = if (isSoundMuted) colors.textTertiary else colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }

                    ThemeModeQuickToggle(
                        appearance = appearance,
                        onSelectAppearance = onSelectAppearance,
                    )

                    IconButton(
                        onClick = onRequestSignOut,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_logout),
                            contentDescription = "Đăng xuất",
                            tint = colors.textSecondary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
            }

            if (showContextRow) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(
                            start = AppLayout.compactHorizontal,
                            end = AppLayout.compactHorizontal,
                            bottom = 10.dp,
                        ),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (showSchoolSelector) {
                        StaffSchoolSelectorButton(
                            schools = schools,
                            selectedSchoolId = selectedSchoolId,
                            showAllSchoolsOption = showAllSchoolsOption,
                            onSelectSchool = onSelectSchool,
                            modifier = Modifier.weight(1f),
                        )
                    } else if (!scopedSchoolLabel.isNullOrBlank()) {
                        Surface(
                            modifier = Modifier.weight(1f),
                            shape = staffPillShape,
                            color = colors.pillTrackBackground,
                            border = BorderStroke(1.dp, colors.cardStroke),
                        ) {
                            Text(
                                text = "Trường: $scopedSchoolLabel",
                                style = typography.captionSemibold,
                                color = colors.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                            )
                        }
                    }

                    if (isResponder) {
                        StaffSseStatusPill(status = sseStatus)
                    }
                }
            }

            HorizontalDivider(thickness = 1.dp, color = colors.cardStroke)
        }
    }
}

@Composable
private fun StaffSchoolSelectorButton(
    schools: StableList<School>,
    selectedSchoolId: String,
    showAllSchoolsOption: Boolean,
    onSelectSchool: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    var menuExpanded by remember { mutableStateOf(false) }

    val selectedSchool = remember(schools, selectedSchoolId) {
        schools.firstOrNull { school -> school.id == selectedSchoolId }
    }
    val selectedLabel = when {
        selectedSchool != null -> StaffPortalHelpers.formatSchoolDisplay(selectedSchool)
        selectedSchoolId.isNotBlank() -> selectedSchoolId
        else -> "Tất cả trường"
    }

    Box(modifier = modifier) {
        Surface(
            onClick = { menuExpanded = true },
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .semantics(mergeDescendants = true) {
                    role = Role.DropdownList
                    contentDescription = "Chọn trường: $selectedLabel"
                },
            shape = RoundedCornerShape(AppLayout.inputCornerRadius),
            color = colors.inputBackground,
            contentColor = colors.textPrimary,
            border = BorderStroke(1.dp, colors.inputStroke),
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = selectedLabel,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = Icons.Rounded.KeyboardArrowDown,
                    contentDescription = null,
                    tint = colors.textSecondary,
                    modifier = Modifier.size(18.dp),
                )
            }
        }

        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = colors.cardBackground,
            modifier = Modifier.widthIn(min = 220.dp, max = 320.dp),
        ) {
            if (showAllSchoolsOption) {
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Tất cả trường",
                            style = if (selectedSchoolId.isEmpty()) {
                                typography.detailSemibold
                            } else {
                                typography.detail
                            },
                            color = if (selectedSchoolId.isEmpty()) {
                                colors.accentText
                            } else {
                                colors.textPrimary
                            },
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    },
                    onClick = {
                        menuExpanded = false
                        onSelectSchool("")
                    },
                )
            }
            for (school in schools) {
                val isSelected = school.id == selectedSchoolId
                DropdownMenuItem(
                    text = {
                        Text(
                            text = StaffPortalHelpers.formatSchoolDisplay(school),
                            style = if (isSelected) typography.detailSemibold else typography.detail,
                            color = if (isSelected) colors.accentText else colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    },
                    onClick = {
                        menuExpanded = false
                        onSelectSchool(school.id)
                    },
                )
            }
        }
    }
}

@Composable
private fun StaffSseStatusPill(
    status: StaffSseStatus,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val label = staffSseStatusLabel(status)
    val dotColor = staffSseStatusColor(status, colors)

    Surface(
        modifier = modifier.semantics(mergeDescendants = true) {
            liveRegion = LiveRegionMode.Polite
            contentDescription = "Trạng thái cập nhật trực tiếp: $label"
        },
        shape = staffPillShape,
        color = dotColor.copy(alpha = 0.12f),
        border = BorderStroke(1.dp, dotColor.copy(alpha = 0.28f)),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(dotColor),
            )
            Text(
                text = label,
                style = typography.captionSemibold,
                color = dotColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun StaffPortalNoticeStack(
    isOnline: Boolean,
    isResponder: Boolean,
    sseStatus: StaffSseStatus,
    schoolsError: String?,
    deletedCaseNotice: String?,
    alertState: StaffLiveAlertState,
    schools: StableList<School>,
    session: AuthSession,
    onRefresh: () -> Unit,
    onRetrySchools: () -> Unit,
    onDismissDeletedCaseNotice: () -> Unit,
    onOpenLiveAlert: (CaseSseEvent) -> Unit,
    onDismissLiveAlert: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val enterTransition = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(AppMotion.feedbackTween()) + expandVertically(AppMotion.gentleSpring())
    }
    val exitTransition = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(AppMotion.feedbackTween()) + shrinkVertically(AppMotion.gentleSpring())
    }

    val activeLiveAlert = alertState.activeAlert

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = AppLayout.compactHorizontal),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        AnimatedVisibility(
            visible = isResponder && sseStatus == StaffSseStatus.FORBIDDEN,
            enter = enterTransition,
            exit = exitTransition,
        ) {
            NoticeBanner(
                message = "Chưa có quyền nhận thông báo tự động. Liên hệ quản trị viên hoặc bấm Làm mới.",
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                actionLabel = "Làm mới",
                onAction = onRefresh,
                modifier = Modifier.padding(top = 6.dp),
            )
        }

        AnimatedVisibility(
            visible = isOnline && isResponder && (
                sseStatus == StaffSseStatus.DISCONNECTED || sseStatus == StaffSseStatus.RECONNECTING
                ),
            enter = enterTransition,
            exit = exitTransition,
        ) {
            NoticeBanner(
                message = if (sseStatus == StaffSseStatus.DISCONNECTED) {
                    "Mất kết nối cập nhật trực tiếp. Đang dùng làm mới định kỳ."
                } else {
                    "Đang kết nối lại thông báo tự động…"
                },
                tint = colors.statusWarning,
                iconRes = R.drawable.ic_keben_warning,
                actionLabel = "Làm mới",
                onAction = onRefresh,
                modifier = Modifier.padding(top = 6.dp),
            )
        }

        AnimatedVisibility(
            visible = !schoolsError.isNullOrBlank(),
            enter = enterTransition,
            exit = exitTransition,
        ) {
            NoticeBanner(
                message = "Không tải được danh sách trường (${schoolsError.orEmpty()}).",
                tint = colors.statusWarning,
                iconRes = R.drawable.ic_keben_warning,
                actionLabel = "Thử lại",
                onAction = onRetrySchools,
                modifier = Modifier.padding(top = 6.dp),
            )
        }

        AnimatedVisibility(
            visible = !deletedCaseNotice.isNullOrBlank(),
            enter = enterTransition,
            exit = exitTransition,
        ) {
            NoticeBanner(
                message = deletedCaseNotice.orEmpty(),
                tint = colors.statusInfo,
                iconRes = R.drawable.ic_keben_info,
                onDismiss = onDismissDeletedCaseNotice,
                modifier = Modifier.padding(top = 6.dp),
            )
        }

        AnimatedVisibility(
            visible = activeLiveAlert != null,
            enter = enterTransition,
            exit = exitTransition,
        ) {
            if (activeLiveAlert != null) {
                StaffLiveAlertBanner(
                    event = activeLiveAlert,
                    extraRedCount = alertState.extraRedCount,
                    schools = schools,
                    session = session,
                    onOpen = { onOpenLiveAlert(activeLiveAlert) },
                    onDismiss = onDismissLiveAlert,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }
        }
    }
}

@Composable
private fun StaffLiveAlertBanner(
    event: CaseSseEvent,
    extraRedCount: Int,
    schools: StableList<School>,
    session: AuthSession,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val isRed = event.type == SSE_TYPE_RED_CREATED || event.type == SSE_TYPE_RED_ESCALATED
    val tint = if (isRed) colors.laneRed else colors.statusInfo
    val backgroundColor = if (isRed) {
        colors.urgentSurfaceBackground
    } else {
        colors.statusInfo.copy(alpha = 0.10f)
    }
    val borderAlpha = if (isHighContrast) 0.64f else 0.36f
    val summaryText = formatStaffSseSummary(event.type)
    val schoolLabel = StaffPortalHelpers.resolveSchoolName(
        schoolId = event.schoolId,
        schools = schools,
        session = session,
    ) ?: event.schoolId?.takeIf { id -> id.isNotBlank() }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = false) {
                liveRegion = if (isRed) LiveRegionMode.Assertive else LiveRegionMode.Polite
            },
        shape = staffAlertBannerShape,
        color = backgroundColor,
        contentColor = colors.textPrimary,
        border = BorderStroke(if (isRed) 1.5.dp else 1.dp, tint.copy(alpha = borderAlpha)),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Icon(
                    painter = painterResource(
                        id = if (isRed) R.drawable.ic_keben_warning else R.drawable.ic_keben_chat_alert,
                    ),
                    contentDescription = null,
                    tint = tint,
                    modifier = Modifier
                        .padding(top = 2.dp)
                        .size(18.dp),
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = summaryText,
                            style = typography.detailBold,
                            color = if (isRed) colors.laneRed else colors.textPrimary,
                        )
                        if (isRed && extraRedCount > 0) {
                            StaffMetaTag(
                                label = "+$extraRedCount khẩn khác",
                                tint = colors.laneRed,
                            )
                        }
                    }
                    val detailLine = buildList {
                        event.caseCode?.trim()?.takeIf { code -> code.isNotEmpty() }?.let(::add)
                        schoolLabel?.let(::add)
                    }.joinToString(" · ")
                    if (detailLine.isNotEmpty()) {
                        Text(
                            text = detailLine,
                            style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_close),
                        contentDescription = "Đóng cảnh báo",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }

            if (!event.caseId.isNullOrBlank()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                ) {
                    Button(
                        onClick = onOpen,
                        shape = staffPillShape,
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (isRed) colors.prominentRedFill else colors.prominentAccentFill,
                            contentColor = colors.onProminent,
                        ),
                        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
                        modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                    ) {
                        Text(
                            text = "Xem ngay",
                            style = typography.detailSemibold,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

@Composable
internal fun StaffLanePill(
    lane: CaseLane,
    modifier: Modifier = Modifier,
    compact: Boolean = false,
    slaHintOverride: String? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val tint = KeBenTheme.laneColor(lane.rawValue, colors)
    val labelText = if (compact) {
        staffLaneShortTitle(lane)
    } else {
        val hint = slaHintOverride ?: lane.slaExpectationText
        "${staffLaneShortTitle(lane)} · $hint"
    }

    Surface(
        modifier = modifier,
        shape = staffPillShape,
        color = tint.copy(alpha = 0.14f),
        border = BorderStroke(1.dp, tint.copy(alpha = 0.34f)),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(tint),
            )
            Text(
                text = labelText,
                style = typography.captionSemibold,
                color = tint,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
internal fun StaffStatusPill(
    status: CaseStatus,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val tint = KeBenTheme.statusColor(status.rawValue, colors)

    Surface(
        modifier = modifier,
        shape = staffPillShape,
        color = tint.copy(alpha = 0.12f),
        border = BorderStroke(1.dp, tint.copy(alpha = 0.28f)),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Text(
            text = KeBenTheme.statusLabel(status.rawValue),
            style = typography.captionSemibold,
            color = tint,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
        )
    }
}

@Composable
internal fun StaffMetaTag(
    label: String,
    tint: Color,
    modifier: Modifier = Modifier,
    outlined: Boolean = true,
) {
    val typography = KeBenTheme.typography
    Surface(
        modifier = modifier,
        shape = staffPillShape,
        color = tint.copy(alpha = 0.12f),
        border = if (outlined) BorderStroke(1.dp, tint.copy(alpha = 0.26f)) else null,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Text(
            text = label,
            style = typography.caption2Semibold,
            color = tint,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
        )
    }
}

internal fun staffLaneTitle(lane: CaseLane): String = when (lane) {
    CaseLane.RED -> "Làn Đỏ"
    CaseLane.ORANGE -> "Làn Cam"
    CaseLane.YELLOW -> "Làn Vàng"
    CaseLane.GREEN -> "Làn Xanh"
}

internal fun staffLaneShortTitle(lane: CaseLane): String = when (lane) {
    CaseLane.RED -> "Đỏ"
    CaseLane.ORANGE -> "Cam"
    CaseLane.YELLOW -> "Vàng"
    CaseLane.GREEN -> "Xanh"
}

internal fun staffSlaColor(
    state: SlaState,
    colors: KeBenColors,
): Color = when (state) {
    SlaState.OVERDUE -> colors.laneRed
    SlaState.WARNING -> colors.laneOrange
    SlaState.NORMAL -> colors.statusInfo
    SlaState.CLOSED -> colors.laneGreen
    SlaState.NONE -> colors.textTertiary
}

internal fun staffIsReloadRecommendedError(error: Throwable): Boolean {
    if (error !is ApiError.Server) {
        return false
    }
    return error.statusCode == 409 ||
        (error.statusCode == 400 && error.serverMessage.lowercase(Locale.ROOT).contains("transition"))
}

private fun staffSseStatusLabel(status: StaffSseStatus): String = when (status) {
    StaffSseStatus.CONNECTING -> "Đang kết nối…"
    StaffSseStatus.CONNECTED -> "Trực tuyến"
    StaffSseStatus.RECONNECTING -> "Đang kết nối lại…"
    StaffSseStatus.DISCONNECTED -> "Mất kết nối"
    StaffSseStatus.UNAUTHORIZED -> "Phiên hết hạn"
    StaffSseStatus.FORBIDDEN -> "Tắt cập nhật trực tiếp"
}

private fun staffSseStatusColor(
    status: StaffSseStatus,
    colors: KeBenColors,
): Color = when (status) {
    StaffSseStatus.CONNECTING -> colors.statusInfo
    StaffSseStatus.CONNECTED -> colors.statusPositive
    StaffSseStatus.RECONNECTING -> colors.statusWarning
    StaffSseStatus.DISCONNECTED -> colors.statusWarning
    StaffSseStatus.UNAUTHORIZED -> colors.statusCritical
    StaffSseStatus.FORBIDDEN -> colors.statusCritical
}

private fun formatStaffSseSummary(type: String): String = when (type) {
    SSE_TYPE_RED_CREATED -> "Vụ việc khẩn mới"
    SSE_TYPE_RED_ESCALATED -> "Vụ việc lên mức khẩn"
    SSE_TYPE_CASE_MESSAGE -> "Tin nhắn mới"
    SSE_TYPE_CASE_UPDATED -> "Vụ việc vừa cập nhật"
    SSE_TYPE_CASE_DELETED -> "Hồ sơ đã bị xóa"
    else -> "Cập nhật mới"
}

private fun formatStaffBadgeCount(count: Int): String =
    if (count > STAFF_MAX_BADGE_COUNT) "${STAFF_MAX_BADGE_COUNT}+" else count.toString()

private fun sortSchoolsForStaffPortal(schools: List<School>): List<School> {
    if (schools.size <= 1) {
        return schools
    }
    val collator = Collator.getInstance(staffVietnameseLocale)
    return schools.sortedWith { left, right ->
        val nameCompare = collator.compare(left.name, right.name)
        if (nameCompare != 0) nameCompare else left.id.compareTo(right.id)
    }
}

private fun buildFallbackSchoolsFromCases(cases: List<CaseItem>): List<School> {
    val seen = HashSet<String>()
    val result = ArrayList<School>()
    for (item in cases) {
        if (item.schoolId.isNotBlank() && seen.add(item.schoolId)) {
            result.add(
                School(
                    id = item.schoolId,
                    name = item.schoolId,
                    level = "",
                    slaOrangeMins = 240,
                    slaYellowMins = 1440,
                    createdAt = "",
                ),
            )
        }
    }
    return sortSchoolsForStaffPortal(result)
}

@Composable
private fun StaffSessionLockOverlay(
    biometrics: BiometricAuthenticator,
    onUnlocked: () -> Unit,
    onSignOut: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val view = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnUnlocked by rememberUpdatedState(onUnlocked)
    val currentOnSignOut by rememberUpdatedState(onSignOut)

    var canUseDeviceCredential by remember(biometrics) {
        mutableStateOf(biometrics.canAuthenticateWithDeviceCredential())
    }
    var isAuthenticating by remember { mutableStateOf(false) }
    var unlockError by remember { mutableStateOf<String?>(null) }

    DisposableEffect(lifecycleOwner, biometrics) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                canUseDeviceCredential = biometrics.canAuthenticateWithDeviceCredential()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    fun triggerUnlock() {
        if (isAuthenticating) {
            return
        }
        val hostActivity = context.findStaffHostFragmentActivity()
        if (hostActivity == null) {
            unlockError = "Không thể mở xác thực trên thiết bị này."
            return
        }
        isAuthenticating = true
        unlockError = null
        coroutineScope.launch {
            try {
                when (
                    biometrics.authenticateDeviceCredential(
                        activity = hostActivity,
                        title = "Mở khóa cổng xử lý",
                        subtitle = "Xác thực để tiếp tục phiên làm việc.",
                    )
                ) {
                    BiometricOutcome.SUCCESS -> {
                        AppHaptics.success(view)
                        currentOnUnlocked()
                    }
                    BiometricOutcome.CANCELLED -> Unit
                    BiometricOutcome.UNAVAILABLE -> {
                        canUseDeviceCredential = biometrics.canAuthenticateWithDeviceCredential()
                        unlockError = biometrics.lastErrorMessage()
                            ?.takeIf { text -> text.isNotBlank() }
                            ?: "Thiết bị chưa đặt khóa màn hình. Hãy thiết lập khóa màn hình hoặc đăng xuất."
                    }
                    BiometricOutcome.FAILED -> {
                        AppHaptics.error(view)
                        unlockError = biometrics.lastErrorMessage()
                            ?.takeIf { text -> text.isNotBlank() }
                            ?: "Xác thực chưa thành công. Thử lại hoặc đăng xuất."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isAuthenticating = false
            }
        }
    }

    Box(
        modifier = modifier
            .background(colors.surfaceBackground)
            .pointerInput(Unit) {
                awaitPointerEventScope {
                    while (true) {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        event.changes.forEach { change -> change.consume() }
                    }
                }
            }
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .padding(horizontal = 24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier.widthIn(max = 360.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_shield),
                contentDescription = null,
                tint = colors.accentText,
                modifier = Modifier.size(44.dp),
            )
            Text(
                text = "Phiên làm việc đang khóa",
                style = typography.title2,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                modifier = Modifier.semantics { heading() },
            )
            Text(
                text = if (canUseDeviceCredential) {
                    "Xác thực thiết bị để tiếp tục xử lý hồ sơ."
                } else {
                    "Thiết bị chưa đặt khóa màn hình. Hãy thiết lập khóa màn hình hoặc đăng xuất."
                },
                style = typography.subheadline,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
            val activeError = unlockError
            if (!activeError.isNullOrBlank()) {
                NoticeBanner(
                    message = activeError,
                    tint = colors.statusCritical,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (canUseDeviceCredential) {
                ProminentCapsuleButton(
                    text = if (isAuthenticating) "Đang xác thực..." else "Mở khóa",
                    onClick = { triggerUnlock() },
                    enabled = !isAuthenticating,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            SecondaryCapsuleButton(
                text = "Đăng xuất",
                onClick = { currentOnSignOut() },
                enabled = !isAuthenticating,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

internal object StaffRestorativeProgressStore {
    internal const val KEYSTORE_SERVICE: String = "com.keben.staff.restorative"
    internal const val ACCOUNT_PREFIX: String = "staff.restorative.v1."

    private val storeLock = Any()
    private val stepsMapSerializer = MapSerializer(
        String.serializer(),
        SetSerializer(String.serializer()),
    )

    internal fun accountFor(userId: String): String = "$ACCOUNT_PREFIX${userId.trim()}"

    internal fun legacyPrefsName(userId: String?): String? {
        val trimmed = userId?.trim() ?: return null
        if (
            trimmed.isEmpty() ||
            trimmed.contains('/') ||
            trimmed.contains('\\') ||
            trimmed.contains("..") ||
            trimmed.any { character -> Character.isISOControl(character) }
        ) {
            return null
        }
        return "$STAFF_RESTORATIVE_PREFS_PREFIX$trimmed"
    }

    internal fun loadAndMigrate(
        context: Context?,
        secureStore: SecureKeyValueStore,
        userId: String,
    ): Map<String, Set<String>> {
        val cleanUserId = userId.trim()
        if (cleanUserId.isEmpty()) {
            return emptyMap()
        }
        synchronized(storeLock) {
            val account = accountFor(cleanUserId)
            val existingEncrypted = runCatching {
                secureStore.loadItem(KEYSTORE_SERVICE, account)
            }.getOrNull()
            if (existingEncrypted != null) {
                val decoded = decodeStepsMap(existingEncrypted)
                deleteLegacyPrefs(context, cleanUserId)
                return decoded
            }
            val legacyName = legacyPrefsName(cleanUserId)
            val appContext = context?.applicationContext ?: context
            if (appContext != null && legacyName != null) {
                val legacyPrefs = runCatching {
                    appContext.getSharedPreferences(legacyName, Context.MODE_PRIVATE)
                }.getOrNull()
                if (legacyPrefs != null) {
                    val legacySteps = readRestorativePreferences(legacyPrefs)
                    if (legacySteps.isNotEmpty()) {
                        val migrated = saveLocked(secureStore, account, legacySteps)
                        if (migrated) {
                            deleteLegacyPrefs(appContext, cleanUserId)
                        }
                        return legacySteps
                    }
                    deleteLegacyPrefs(appContext, cleanUserId)
                }
            }
            return emptyMap()
        }
    }

    internal fun save(
        secureStore: SecureKeyValueStore,
        userId: String,
        stepsByCase: Map<String, Set<String>>,
    ) {
        val cleanUserId = userId.trim()
        if (cleanUserId.isEmpty()) {
            return
        }
        synchronized(storeLock) {
            saveLocked(secureStore, accountFor(cleanUserId), stepsByCase)
        }
    }

    internal fun clear(
        context: Context?,
        secureStore: SecureKeyValueStore,
        userId: String?,
    ) {
        val cleanUserId = userId?.trim() ?: return
        if (cleanUserId.isEmpty()) {
            return
        }
        synchronized(storeLock) {
            runCatching {
                secureStore.deleteItem(KEYSTORE_SERVICE, accountFor(cleanUserId))
            }
            deleteLegacyPrefs(context, cleanUserId)
        }
    }

    private fun saveLocked(
        secureStore: SecureKeyValueStore,
        account: String,
        stepsByCase: Map<String, Set<String>>,
    ): Boolean {
        val filtered = LinkedHashMap<String, Set<String>>()
        for ((caseId, steps) in stepsByCase) {
            if (caseId.isNotBlank() && steps.isNotEmpty()) {
                filtered[caseId] = steps
            }
        }
        return runCatching {
            if (filtered.isEmpty()) {
                secureStore.deleteItem(KEYSTORE_SERVICE, account)
            } else {
                val encoded = KeBenJson.encodeToString(stepsMapSerializer, filtered)
                    .toByteArray(Charsets.UTF_8)
                secureStore.saveItem(encoded, KEYSTORE_SERVICE, account)
            }
            true
        }.getOrDefault(false)
    }

    private fun decodeStepsMap(bytes: ByteArray): Map<String, Set<String>> {
        val decoded = runCatching {
            KeBenJson.decodeFromString(stepsMapSerializer, bytes.toString(Charsets.UTF_8))
        }.getOrDefault(emptyMap())
        if (decoded.isEmpty()) {
            return emptyMap()
        }
        val filtered = LinkedHashMap<String, Set<String>>(decoded.size)
        for ((caseId, steps) in decoded) {
            if (caseId.isNotBlank() && steps.isNotEmpty()) {
                filtered[caseId] = steps
            }
        }
        return filtered
    }

    private fun deleteLegacyPrefs(context: Context?, userId: String) {
        val appContext = context?.applicationContext ?: context ?: return
        val legacyName = legacyPrefsName(userId) ?: return
        runCatching {
            appContext.getSharedPreferences(legacyName, Context.MODE_PRIVATE)
                .edit(commit = true) { clear() }
        }
        runCatching {
            appContext.deleteSharedPreferences(legacyName)
        }
    }
}

private fun readRestorativePreferences(prefs: SharedPreferences): Map<String, Set<String>> {
    val allEntries = prefs.all
    if (allEntries.isEmpty()) {
        return emptyMap()
    }
    val result = LinkedHashMap<String, Set<String>>(allEntries.size)
    for ((caseId, rawValue) in allEntries) {
        if (rawValue is Set<*>) {
            val checkedSteps = rawValue.filterIsInstance<String>().toSet()
            if (checkedSteps.isNotEmpty()) {
                result[caseId] = checkedSteps
            }
        }
    }
    return result
}
