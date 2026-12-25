package com.keben.app.features.report

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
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
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.CaseMutationEvent
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.HotlineFallbackDialog
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.ReadingWidthBox
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.launchHotlineDial
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.networking.ApiError
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.features.settings.PasscodeSheet
import com.keben.app.features.settings.PasscodeSheetMode
import com.keben.app.features.vault.EvidenceVaultStore
import java.io.IOException
import java.time.Instant
import kotlin.math.min
import kotlin.random.Random
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val INITIAL_CASES_MAX_AGE_MS: Long = 8_000L
private const val BACKGROUND_POLL_MAX_AGE_MS: Long = 10_000L
private const val STALE_CASES_REFRESH_THRESHOLD_MS: Long = 24_000L
private const val BASE_POLL_INTERVAL_SECONDS: Double = 24.0
private const val MAX_POLL_INTERVAL_SECONDS: Double = 120.0
private const val POLL_JITTER_MIN: Double = 0.85
private const val POLL_JITTER_MAX: Double = 1.15
private const val PRIMARY_REPORT_PRESSED_SCALE: Float = 0.982f
private const val CASE_ROW_PRESSED_SCALE: Float = 0.985f
private const val CASE_ROW_PRESSED_ALPHA: Float = 0.90f
private const val STACKED_CASE_ROW_FONT_SCALE: Float = 1.3f
private const val HOTLINE_NUMBER: String = "111"
private const val DEFAULT_QUICK_REPORT_LABEL: String = "Nói ra ngay"
private const val GENERIC_CASES_ERROR_MESSAGE: String = "Đã có lỗi xảy ra. Vui lòng thử lại."
private const val CASES_PASSCODE_REASON: String = "Nhập mã 4 số để xem hồ sơ."
private const val CASES_BIOMETRIC_REASON: String = "Mở khóa hồ sơ báo cáo."
private val lockedCasesRowShape: RoundedCornerShape = RoundedCornerShape(AppLayout.innerCornerRadius)

@Immutable
private data class CasesLoadError(
    val message: String,
    val isNetworkError: Boolean,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeReportScreen(
    appState: AppState,
    vault: EvidenceVaultStore,
    notifications: MessageNotificationCenter,
    biometrics: BiometricAuthenticator,
    isTabVisible: Boolean,
    pendingCrossTabCase: CaseItem?,
    pendingOpenCaseId: String?,
    onConsumePendingCase: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenReport: (initialImminentDanger: Boolean) -> Unit,
    onOpenCaseDetail: (caseId: String) -> Unit,
    modifier: Modifier = Modifier,
    isReportSheetPresented: Boolean = false,
    onOpenWitnessReport: (() -> Unit)? = null,
    onOpenFriendSearch: (() -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val context = LocalContext.current
    val view = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isInspectionMode = LocalInspectionMode.current
    val coroutineScope = rememberCoroutineScope()
    val listState = rememberLazyListState()

    val currentOnConsumePendingCase by rememberUpdatedState(onConsumePendingCase)
    val currentOnOpenSettings by rememberUpdatedState(onOpenSettings)
    val currentOnOpenReport by rememberUpdatedState(onOpenReport)
    val currentOnOpenCaseDetail by rememberUpdatedState(onOpenCaseDetail)
    val currentOnOpenWitnessReport by rememberUpdatedState(onOpenWitnessReport)
    val currentOnOpenFriendSearch by rememberUpdatedState(onOpenFriendSearch)

    val session by appState.session.collectAsStateWithLifecycle()
    val isPasscodeUnlocked by appState.isPasscodeUnlocked.collectAsStateWithLifecycle()
    val caseMutationSignal by appState.caseMutationSignal.collectAsStateWithLifecycle()
    val vaultHasSharedPasscode by vault.hasSharedPasscode.collectAsStateWithLifecycle()
    val caseEventNonce by notifications.caseEventNonce.collectAsStateWithLifecycle()
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()

    val isForeground = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)
    val isStudentAccount = (session?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
    val canViewCases = session?.role == AppState.STUDENT_ROLE && isPasscodeUnlocked
    val hasSharedPasscode = (session?.hasPasscode == true) || vaultHasSharedPasscode
    val quickReportLabel = session?.prefs?.effectiveQuickReportLabel ?: DEFAULT_QUICK_REPORT_LABEL
    val silentVibrateEnabled = session?.prefs?.isSilentVibrateEnabled ?: false
    val usesStackedCaseRow = density.fontScale >= STACKED_CASE_ROW_FONT_SCALE

    var cases by remember { mutableStateOf<List<CaseItem>>(emptyList()) }
    var openCases by remember { mutableStateOf<List<CaseItem>>(emptyList()) }
    var closedCases by remember { mutableStateOf<List<CaseItem>>(emptyList()) }
    var caseRelativeTimes by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    var isLoadingCases by remember { mutableStateOf(false) }
    var isRefreshingCases by remember { mutableStateOf(false) }
    var casesError by remember { mutableStateOf<CasesLoadError?>(null) }
    var hasLoadedOnce by remember { mutableStateOf(false) }
    var mutationEpoch by remember { mutableIntStateOf(0) }
    var loadGeneration by remember { mutableIntStateOf(0) }
    var loadedSessionUserId by remember { mutableStateOf<String?>(null) }
    var showsCasesPasscodeSheet by remember { mutableStateOf(false) }
    var showsWitnessGuide by remember { mutableStateOf(false) }
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }
    var caseAfterUnlock by remember { mutableStateOf<String?>(null) }
    var showsDialFallbackDialog by remember { mutableStateOf(false) }
    var lastObservedCaseEventNonce by remember { mutableIntStateOf(caseEventNonce) }
    var lastHandledCaseMutationSequence by remember {
        mutableLongStateOf(appState.caseMutationSignal.value?.sequence ?: 0L)
    }
    var wasTabVisible by remember { mutableStateOf(isTabVisible) }

    val currentIsTabVisible by rememberUpdatedState(isTabVisible)
    val currentCanViewCases by rememberUpdatedState(canViewCases)
    val currentHasLoadedOnce by rememberUpdatedState(hasLoadedOnce)
    val currentIsLoadingCases by rememberUpdatedState(isLoadingCases)
    val currentIsRefreshingCases by rememberUpdatedState(isRefreshingCases)

    fun isCurrentlyUnlockedStudent(): Boolean {
        val activeSession = appState.currentSession
        return activeSession?.role == AppState.STUDENT_ROLE && appState.isPasscodeUnlocked.value
    }

    fun applyCases(
        nextCases: List<CaseItem>,
        recordInAppCache: Boolean = false,
    ) {
        cases = nextCases
        val openList = ArrayList<CaseItem>(nextCases.size)
        val closedList = ArrayList<CaseItem>()
        val now = Instant.now()
        val formattedTimes = HashMap<String, String>(nextCases.size)
        for (item in nextCases) {
            if (item.status == CaseStatus.CLOSED) {
                closedList.add(item)
            } else {
                openList.add(item)
            }
            formattedTimes[item.id] = formatCaseRelativeTime(item = item, referenceInstant = now)
        }
        openCases = openList
        closedCases = closedList
        caseRelativeTimes = formattedTimes
        if (recordInAppCache) {
            appState.recordFetchedCases(nextCases)
        }
    }

    fun refreshCaseRelativeTimes() {
        if (cases.isEmpty()) {
            return
        }
        val now = Instant.now()
        val formattedTimes = HashMap<String, String>(cases.size)
        for (item in cases) {
            formattedTimes[item.id] = formatCaseRelativeTime(item = item, referenceInstant = now)
        }
        if (caseRelativeTimes != formattedTimes) {
            caseRelativeTimes = formattedTimes
        }
    }

    fun upsertCase(
        item: CaseItem,
        syncAppCache: Boolean = true,
    ) {
        mutationEpoch += 1
        val canRecordCache = syncAppCache &&
            isCurrentlyUnlockedStudent() &&
            hasLoadedOnce &&
            casesError == null
        val updated = cases.toMutableList()
        val existingIndex = updated.indexOfFirst { existing -> existing.id == item.id }
        if (existingIndex >= 0) {
            updated[existingIndex] = item
        } else {
            updated.add(0, item)
        }
        applyCases(nextCases = updated, recordInAppCache = canRecordCache)
        if (syncAppCache && !canRecordCache) {
            appState.invalidateCasesCache()
        }
    }

    fun removeCase(
        caseId: String,
        syncAppCache: Boolean = true,
    ) {
        mutationEpoch += 1
        val canRecordCache = syncAppCache &&
            isCurrentlyUnlockedStudent() &&
            hasLoadedOnce &&
            casesError == null
        val updated = cases.filter { existing -> existing.id != caseId }
        applyCases(nextCases = updated, recordInAppCache = canRecordCache)
        if (syncAppCache && !canRecordCache) {
            appState.invalidateCasesCache()
        }
    }

    suspend fun loadCases(
        showSpinner: Boolean,
        isBackgroundPoll: Boolean = false,
        isUserRefresh: Boolean = false,
        maxAgeMillis: Long = 0L,
    ): Boolean {
        if (!isCurrentlyUnlockedStudent()) {
            return false
        }
        val expectedUserId = appState.currentSession?.userId
        val epochAtStart = mutationEpoch
        val generation = if (!isBackgroundPoll) {
            loadGeneration += 1
            if (showSpinner) {
                isLoadingCases = true
            }
            if (isUserRefresh) {
                isRefreshingCases = true
            }
            casesError = null
            loadGeneration
        } else {
            loadGeneration
        }

        return try {
            val loaded = appState.fetchCasesCoalesced(maxAgeMillis = maxAgeMillis)
            if (
                !currentCoroutineContext().isActive ||
                appState.currentSession?.userId != expectedUserId ||
                !isCurrentlyUnlockedStudent() ||
                epochAtStart != mutationEpoch ||
                loadGeneration != generation
            ) {
                return true
            }
            if (cases != loaded) {
                applyCases(loaded)
            }
            casesError = null
            hasLoadedOnce = true
            true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Exception) {
            if (
                !currentCoroutineContext().isActive ||
                appState.currentSession?.userId != expectedUserId ||
                !isCurrentlyUnlockedStudent() ||
                loadGeneration != generation
            ) {
                return true
            }
            hasLoadedOnce = true
            if (!isBackgroundPoll || cases.isEmpty()) {
                val isNetwork = error is IOException
                val message = when (error) {
                    is IOException -> appState.networkErrorMessage(error)
                    is ApiError -> error.message
                    else -> error.message?.takeIf { text -> text.isNotBlank() }
                        ?: GENERIC_CASES_ERROR_MESSAGE
                }
                casesError = CasesLoadError(message = message, isNetworkError = isNetwork)
            }
            false
        } finally {
            if (!isBackgroundPoll && loadGeneration == generation) {
                isLoadingCases = false
                isRefreshingCases = false
            }
        }
    }

    fun openCase(caseId: String) {
        if (isCurrentlyUnlockedStudent()) {
            currentOnOpenCaseDetail(caseId)
        } else if (appState.currentSession != null) {
            caseAfterUnlock = caseId
            showsCasesPasscodeSheet = true
        }
    }

    fun finishCasesPasscodeSheet() {
        showsCasesPasscodeSheet = false
        val pendingCaseId = caseAfterUnlock
        caseAfterUnlock = null
        if (pendingCaseId != null && isCurrentlyUnlockedStudent()) {
            currentOnOpenCaseDetail(pendingCaseId)
        } else if (pendingCaseId != null) {
            val confirmation = appState.consumePendingReportConfirmation(caseId = pendingCaseId)
            if (confirmation != null) {
                statusToast = StatusToastData(
                    message = if (confirmation.savedOnly) {
                        "Đã lưu hồ sơ"
                    } else {
                        "Đã có người nhận được"
                    },
                    tone = StatusToastTone.SUCCESS,
                    reaction = ReactionShieldKind.Breathe,
                )
            }
        }
    }

    LaunchedEffect(vault) {
        vault.hydrateInitialStateIfNeeded()
    }

    LaunchedEffect(session?.userId, canViewCases) {
        val currentUserId = session?.userId
        val shouldReset = currentUserId == null ||
            (loadedSessionUserId != null && loadedSessionUserId != currentUserId)
        loadedSessionUserId = currentUserId
        if (shouldReset) {
            applyCases(emptyList())
            showsCasesPasscodeSheet = false
            showsWitnessGuide = false
            statusToast = null
            caseAfterUnlock = null
            lastHandledCaseMutationSequence = appState.caseMutationSignal.value?.sequence ?: 0L
        } else if (!canViewCases) {
            applyCases(emptyList())
        }
        casesError = null
        isLoadingCases = false
        isRefreshingCases = false
        hasLoadedOnce = false
        mutationEpoch += 1
        loadGeneration += 1
        if (canViewCases) {
            loadCases(showSpinner = true, maxAgeMillis = INITIAL_CASES_MAX_AGE_MS)
        }
    }

    LaunchedEffect(caseMutationSignal, session?.userId, canViewCases) {
        val mutation = caseMutationSignal ?: return@LaunchedEffect
        if (mutation.sequence <= lastHandledCaseMutationSequence) {
            return@LaunchedEffect
        }
        val activeUserId = session?.userId
        if (!canViewCases || activeUserId == null) {
            return@LaunchedEffect
        }
        if (mutation.userId != null && mutation.userId != activeUserId) {
            return@LaunchedEffect
        }
        lastHandledCaseMutationSequence = mutation.sequence
        when (mutation) {
            is CaseMutationEvent.Upserted -> upsertCase(mutation.item, syncAppCache = false)
            is CaseMutationEvent.Removed -> removeCase(mutation.caseId, syncAppCache = false)
        }
    }

    LaunchedEffect(session?.userId, isForeground, isTabVisible, canViewCases) {
        if (!isForeground || !isTabVisible || !canViewCases) {
            return@LaunchedEffect
        }
        var consecutiveErrors = 0
        while (isActive) {
            val baseSeconds = if (consecutiveErrors == 0) {
                BASE_POLL_INTERVAL_SECONDS
            } else {
                min(
                    MAX_POLL_INTERVAL_SECONDS,
                    BASE_POLL_INTERVAL_SECONDS * (1 shl min(consecutiveErrors, 3)).toDouble(),
                )
            }
            val jitteredMillis =
                (baseSeconds * Random.nextDouble(POLL_JITTER_MIN, POLL_JITTER_MAX) * 1000.0).toLong()
            delay(jitteredMillis)
            if (!isActive || !isForeground || !isTabVisible || !canViewCases) {
                break
            }
            if (isLoadingCases || isRefreshingCases) {
                continue
            }
            val succeeded = loadCases(
                showSpinner = false,
                isBackgroundPoll = true,
                maxAgeMillis = BACKGROUND_POLL_MAX_AGE_MS,
            )
            consecutiveErrors = if (succeeded) 0 else min(consecutiveErrors + 1, 4)
        }
    }

    LaunchedEffect(caseEventNonce, canViewCases, isTabVisible, isForeground, isLoadingCases, isRefreshingCases) {
        if (caseEventNonce != lastObservedCaseEventNonce &&
            canViewCases &&
            isTabVisible &&
            isForeground &&
            !isLoadingCases &&
            !isRefreshingCases
        ) {
            lastObservedCaseEventNonce = caseEventNonce
            loadCases(showSpinner = false, isBackgroundPoll = true, maxAgeMillis = 0L)
        }
    }

    LaunchedEffect(isTabVisible) {
        if (isTabVisible && !wasTabVisible) {
            refreshCaseRelativeTimes()
            if (canViewCases && hasLoadedOnce && !isLoadingCases && !isRefreshingCases) {
                val cachedAgeMillis = appState.cachedCasesAgeMillis()
                if (cachedAgeMillis == null || cachedAgeMillis >= STALE_CASES_REFRESH_THRESHOLD_MS) {
                    loadCases(
                        showSpinner = false,
                        isBackgroundPoll = true,
                        maxAgeMillis = BACKGROUND_POLL_MAX_AGE_MS,
                    )
                }
            }
        }
        wasTabVisible = isTabVisible
    }

    LaunchedEffect(pendingCrossTabCase, pendingOpenCaseId, isStudentAccount) {
        if (pendingCrossTabCase == null && pendingOpenCaseId == null) {
            return@LaunchedEffect
        }
        if (!isStudentAccount) {
            currentOnConsumePendingCase()
            return@LaunchedEffect
        }
        if (pendingCrossTabCase != null) {
            upsertCase(pendingCrossTabCase)
        }
        val targetOpenCaseId = pendingOpenCaseId
        currentOnConsumePendingCase()
        if (targetOpenCaseId != null) {
            openCase(targetOpenCaseId)
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                refreshCaseRelativeTimes()
                if (
                    currentIsTabVisible &&
                    currentCanViewCases &&
                    currentHasLoadedOnce &&
                    !currentIsLoadingCases &&
                    !currentIsRefreshingCases
                ) {
                    val cachedAgeMillis = appState.cachedCasesAgeMillis()
                    if (cachedAgeMillis == null || cachedAgeMillis >= STALE_CASES_REFRESH_THRESHOLD_MS) {
                        coroutineScope.launch {
                            loadCases(
                                showSpinner = false,
                                isBackgroundPoll = true,
                                maxAgeMillis = BACKGROUND_POLL_MAX_AGE_MS,
                            )
                        }
                    }
                }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    if (!isInspectionMode) {
        DisposableEffect(context) {
            val receiver = object : BroadcastReceiver() {
                override fun onReceive(receiverContext: Context?, intent: Intent?) {
                    refreshCaseRelativeTimes()
                }
            }
            val filter = IntentFilter().apply {
                addAction(Intent.ACTION_TIME_CHANGED)
                addAction(Intent.ACTION_TIMEZONE_CHANGED)
                addAction(Intent.ACTION_DATE_CHANGED)
            }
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
                    runCatching {
                        context.unregisterReceiver(receiver)
                    }
                }
            }
        }
    }

    val compactTitleThresholdPx = remember(density) {
        with(density) { 44.dp.roundToPx() }
    }
    val showCompactTopBarTitle by remember(listState, compactTitleThresholdPx) {
        derivedStateOf {
            listState.firstVisibleItemIndex > 0 ||
                listState.firstVisibleItemScrollOffset > compactTitleThresholdPx
        }
    }
    val pullToRefreshState = rememberPullToRefreshState()

    Scaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = colors.canvasBackground,
        contentColor = colors.textPrimary,
        contentWindowInsets = WindowInsets.safeDrawing
            .only(WindowInsetsSides.Horizontal + WindowInsetsSides.Top)
            .union(WindowInsets.navigationBars),
        topBar = {
            TopAppBar(
                title = {
                    AnimatedVisibility(
                        visible = showCompactTopBarTitle,
                        enter = if (reduceMotion) EnterTransition.None else fadeIn(AppMotion.feedbackTween()),
                        exit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween()),
                    ) {
                        Text(
                            text = "Lên tiếng",
                            style = typography.action,
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.semantics { hideFromAccessibility() },
                        )
                    }
                },
                navigationIcon = {
                    IconButton(
                        onClick = currentOnOpenSettings,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Settings,
                            contentDescription = "Cài đặt",
                            tint = colors.textPrimary,
                        )
                    }
                },
                actions = {
                    if (isStudentAccount) {
                        val openFriendSearch = currentOnOpenFriendSearch
                        if (openFriendSearch != null) {
                            IconButton(
                                onClick = openFriendSearch,
                                modifier = Modifier.size(AppLayout.minTouchTarget),
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Search,
                                    contentDescription = "Tìm bạn",
                                    tint = colors.textPrimary,
                                )
                            }
                        }
                        HotlineToolbarButton(
                            onClick = {
                                if (!launchHotlineDial(context = context, hotline = HOTLINE_NUMBER)) {
                                    showsDialFallbackDialog = true
                                }
                            },
                        )
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = colors.canvasBackground,
                    scrolledContainerColor = colors.canvasBackground,
                    navigationIconContentColor = colors.textPrimary,
                    titleContentColor = colors.textPrimary,
                    actionIconContentColor = colors.laneRed,
                ),
                windowInsets = WindowInsets.safeDrawing.only(
                    WindowInsetsSides.Horizontal + WindowInsetsSides.Top,
                ),
            )
        },
    ) { innerPadding ->
        val layoutDirection = LocalLayoutDirection.current
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(
                    start = innerPadding.calculateStartPadding(layoutDirection),
                    top = innerPadding.calculateTopPadding(),
                    end = innerPadding.calculateEndPadding(layoutDirection),
                )
                .imePadding()
                .pullToRefresh(
                    isRefreshing = isRefreshingCases,
                    state = pullToRefreshState,
                    enabled = canViewCases,
                    onRefresh = {
                        if (canViewCases && !isLoadingCases && !isRefreshingCases) {
                            coroutineScope.launch {
                                loadCases(
                                    showSpinner = false,
                                    isUserRefresh = true,
                                    maxAgeMillis = 0L,
                                )
                            }
                        }
                    },
                ),
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(
                    start = AppLayout.pageHorizontal,
                    top = 4.dp,
                    end = AppLayout.pageHorizontal,
                    bottom = AppLayout.pageBottom + innerPadding.calculateBottomPadding(),
                ),
            ) {
                item(key = "home_large_title", contentType = "large_title") {
                    ReadingWidthBox(
                        modifier = Modifier.padding(bottom = 20.dp),
                    ) {
                        Text(
                            text = "Lên tiếng",
                            style = typography.largeTitle,
                            color = colors.textPrimary,
                            modifier = Modifier.semantics { heading() },
                        )
                    }
                }

                val activeSession = session
                if (activeSession != null && activeSession.role != AppState.STUDENT_ROLE) {
                    item(key = "home_non_student_notice", contentType = "non_student_notice") {
                        ReadingWidthBox {
                            NonStudentHomeNotice(role = activeSession.role)
                        }
                    }
                } else {
                    item(key = "home_report_actions", contentType = "report_actions") {
                        ReadingWidthBox(
                            modifier = Modifier.padding(bottom = 14.dp),
                        ) {
                            ReportActionSection(
                                quickReportLabel = quickReportLabel,
                                silentVibrate = silentVibrateEnabled,
                                isReportSheetPresented = isReportSheetPresented,
                                onOpenStandardReport = { currentOnOpenReport(false) },
                                onTriggerUrgent = { currentOnOpenReport(true) },
                            )
                        }
                    }

                    item(key = "home_witness_card", contentType = "witness_card") {
                        ReadingWidthBox(
                            modifier = Modifier.padding(bottom = 18.dp),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(18.dp),
                            ) {
                                WitnessActionCard(
                                    usesStackedLayout = usesStackedCaseRow,
                                    onReportForFriend = {
                                        currentOnOpenWitnessReport?.invoke()
                                            ?: currentOnOpenReport(false)
                                    },
                                    onOpenGuide = { showsWitnessGuide = true },
                                )
                                HorizontalDivider(color = colors.cardStroke)
                            }
                        }
                    }

                    if (!canViewCases) {
                        item(key = "home_locked_cases", contentType = "locked_cases") {
                            ReadingWidthBox {
                                LockedCasesSection(
                                    hasSharedPasscode = hasSharedPasscode,
                                    onUnlockClick = {
                                        if (session != null) {
                                            showsCasesPasscodeSheet = true
                                        }
                                    },
                                )
                            }
                        }
                    } else {
                        item(key = "home_cases_header", contentType = "cases_header") {
                            ReadingWidthBox(
                                modifier = Modifier.padding(top = 4.dp, bottom = 10.dp),
                            ) {
                                UnlockedCasesHeader(
                                    openCount = openCases.size,
                                    isRefreshingInline = isLoadingCases && cases.isNotEmpty(),
                                    onLockClick = { appState.lockPasscodeSession() },
                                )
                            }
                        }

                        val activeError = casesError
                        if (isLoadingCases && cases.isEmpty()) {
                            item(key = "home_cases_loading", contentType = "cases_loading") {
                                ReadingWidthBox {
                                    LoadingCasesState(isTabVisible = isTabVisible)
                                }
                            }
                        } else if (activeError != null) {
                            item(key = "home_cases_error", contentType = "cases_error") {
                                ReadingWidthBox(
                                    modifier = Modifier.padding(bottom = 10.dp),
                                ) {
                                    CasesErrorState(
                                        error = activeError,
                                        isEmpty = cases.isEmpty(),
                                        onRetry = {
                                            coroutineScope.launch {
                                                loadCases(showSpinner = true, maxAgeMillis = 0L)
                                            }
                                        },
                                    )
                                }
                            }
                        }

                        if (hasLoadedOnce && !isLoadingCases && cases.isEmpty() && casesError == null) {
                            item(key = "home_cases_empty", contentType = "cases_empty") {
                                ReadingWidthBox {
                                    EmptyCasesState()
                                }
                            }
                        } else if (cases.isNotEmpty()) {
                            if (openCases.isNotEmpty()) {
                                itemsIndexed(
                                    items = openCases,
                                    key = { _, item -> "open_${item.id}" },
                                    contentType = { _, _ -> "case_row" },
                                ) { index, item ->
                                    ReadingWidthBox {
                                        Column(modifier = Modifier.fillMaxWidth()) {
                                            CaseSummaryRow(
                                                item = item,
                                                notifications = notifications,
                                                isClosedSection = false,
                                                relativeTime = caseRelativeTimes[item.id].orEmpty(),
                                                usesStackedLayout = usesStackedCaseRow,
                                                onClick = { currentOnOpenCaseDetail(item.id) },
                                            )
                                            if (index < openCases.lastIndex) {
                                                HorizontalDivider(
                                                    modifier = Modifier.padding(start = 18.dp),
                                                    color = colors.cardStroke,
                                                )
                                            }
                                        }
                                    }
                                }
                            }

                            if (closedCases.isNotEmpty()) {
                                if (openCases.isNotEmpty()) {
                                    item(
                                        key = "home_closed_cases_header",
                                        contentType = "closed_cases_header",
                                    ) {
                                        ReadingWidthBox(
                                            modifier = Modifier.padding(top = 14.dp, bottom = 8.dp),
                                        ) {
                                            Text(
                                                text = "Đã đóng",
                                                style = typography.captionSemibold,
                                                color = colors.textSecondary,
                                                modifier = Modifier.semantics { heading() },
                                            )
                                        }
                                    }
                                }

                                itemsIndexed(
                                    items = closedCases,
                                    key = { _, item -> "closed_${item.id}" },
                                    contentType = { _, _ -> "case_row" },
                                ) { index, item ->
                                    ReadingWidthBox {
                                        Column(modifier = Modifier.fillMaxWidth()) {
                                            CaseSummaryRow(
                                                item = item,
                                                notifications = notifications,
                                                isClosedSection = true,
                                                relativeTime = caseRelativeTimes[item.id].orEmpty(),
                                                usesStackedLayout = usesStackedCaseRow,
                                                onClick = { currentOnOpenCaseDetail(item.id) },
                                            )
                                            if (index < closedCases.lastIndex) {
                                                HorizontalDivider(
                                                    modifier = Modifier.padding(start = 18.dp),
                                                    color = colors.cardStroke,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            PullToRefreshDefaults.Indicator(
                state = pullToRefreshState,
                isRefreshing = isRefreshingCases,
                modifier = Modifier.align(Alignment.TopCenter),
                containerColor = colors.cardBackground,
                color = colors.accent,
            )

            StatusToastHost(
                toast = statusToast,
                onDismiss = { statusToast = null },
                modifier = Modifier.align(Alignment.TopCenter),
            )
        }
    }

    if (showsDialFallbackDialog) {
        HotlineFallbackDialog(
            hotline = HOTLINE_NUMBER,
            onCopy = { hotlineNumber ->
                PrivateClipboard.copy(context = context, text = hotlineNumber)
                if (!silentVibrateEnabled) {
                    AppHaptics.success(view)
                }
            },
            onDismiss = { showsDialFallbackDialog = false },
        )
    }

    if (showsCasesPasscodeSheet) {
        PasscodeSheet(
            mode = if (hasSharedPasscode) PasscodeSheetMode.UNLOCK else PasscodeSheetMode.SETUP,
            appState = appState,
            vault = vault,
            biometrics = biometrics,
            onDismiss = { finishCasesPasscodeSheet() },
            onUnlocked = { appState.unlockPasscodeSession() },
            reason = CASES_PASSCODE_REASON,
            biometricReason = CASES_BIOMETRIC_REASON,
        )
    }

    if (showsWitnessGuide) {
        WitnessGuideSheet(
            onStartReport = {
                showsWitnessGuide = false
                currentOnOpenWitnessReport?.invoke() ?: currentOnOpenReport(false)
            },
            onDismiss = { showsWitnessGuide = false },
        )
    }
}

@Composable
private fun HotlineToolbarButton(
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    TextButton(
        onClick = onClick,
        shape = CircleShape,
        colors = ButtonDefaults.textButtonColors(contentColor = colors.laneRed),
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
        modifier = Modifier
            .defaultMinSize(
                minWidth = AppLayout.minTouchTarget,
                minHeight = AppLayout.minTouchTarget,
            )
            .semantics(mergeDescendants = true) {
                contentDescription = "Gọi Tổng đài 111 miễn phí 24/7"
            },
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_phone),
                contentDescription = null,
                tint = colors.laneRed,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = HOTLINE_NUMBER,
                style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                color = colors.laneRed,
                maxLines = 1,
                modifier = Modifier.clearAndSetSemantics { hideFromAccessibility() },
            )
        }
    }
}

@Composable
private fun NonStudentHomeNotice(
    role: String,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = HomeDesktopPortalIcon,
                contentDescription = null,
                tint = colors.statusInfo,
                modifier = Modifier.size(22.dp),
            )
            Text(
                text = CaseTextFormat.roleDisplayName(role),
                style = typography.action,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )
        }

        Text(
            text = "Xử lý hồ sơ trên cổng Web.",
            style = typography.body,
            color = colors.textSecondary,
        )
    }
}

@Composable
private fun ReportActionSection(
    quickReportLabel: String,
    silentVibrate: Boolean,
    isReportSheetPresented: Boolean,
    onOpenStandardReport: () -> Unit,
    onTriggerUrgent: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        PrimaryReportCapsuleButton(
            label = quickReportLabel,
            onClick = onOpenStandardReport,
        )

        UrgentHoldButton(
            silentVibrate = silentVibrate,
            onTriggered = onTriggerUrgent,
            isReportSheetPresented = isReportSheetPresented,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun WitnessActionCard(
    usesStackedLayout: Boolean,
    onReportForFriend: () -> Unit,
    onOpenGuide: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    AppCard(
        modifier = modifier.fillMaxWidth(),
        padding = PaddingValues(AppLayout.compactCardPadding),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                IconBadge(
                    iconRes = R.drawable.ic_keben_friends,
                    tint = colors.laneYellow,
                    size = 32.dp,
                    circular = true,
                )
                Text(
                    text = "Thấy bạn gặp chuyện?",
                    style = typography.bodyMedium,
                    color = colors.textPrimary,
                    modifier = Modifier
                        .weight(1f)
                        .semantics { heading() },
                )
            }

            if (usesStackedLayout) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SecondaryCapsuleButton(
                        text = "Báo hộ bạn",
                        onClick = onReportForFriend,
                        tint = colors.accentText,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_shield),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )
                    SecondaryCapsuleButton(
                        text = "Cách giúp",
                        onClick = onOpenGuide,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_info),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SecondaryCapsuleButton(
                        text = "Báo hộ bạn",
                        onClick = onReportForFriend,
                        tint = colors.accentText,
                        modifier = Modifier.weight(1f),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_shield),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )
                    SecondaryCapsuleButton(
                        text = "Cách giúp",
                        onClick = onOpenGuide,
                        modifier = Modifier.weight(1f),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_info),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun PrimaryReportCapsuleButton(
    label: String,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) PRIMARY_REPORT_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "primaryReportButtonScale",
    )

    Button(
        onClick = onClick,
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 56.dp)
            .graphicsLayer {
                val scale = scaleState.value
                scaleX = scale
                scaleY = scale
            }
            .semantics(mergeDescendants = true) {
                stateDescription = "Chạm để mở luồng báo cáo ẩn danh trong 3 chạm"
            },
        shape = CircleShape,
        colors = ButtonDefaults.buttonColors(
            containerColor = colors.prominentAccentFill,
            contentColor = colors.onProminent,
        ),
        elevation = ButtonDefaults.buttonElevation(
            defaultElevation = 0.dp,
            pressedElevation = 0.dp,
            focusedElevation = 0.dp,
            hoveredElevation = 0.dp,
            disabledElevation = 0.dp,
        ),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 12.dp),
        interactionSource = interactionSource,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_shield),
                contentDescription = null,
                tint = colors.onProminent,
                modifier = Modifier.size(20.dp),
            )
            Text(
                text = label,
                style = typography.action,
                color = colors.onProminent,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Icon(
                imageVector = Icons.AutoMirrored.Rounded.ArrowForward,
                contentDescription = null,
                tint = colors.onProminent.copy(alpha = 0.9f),
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

@Composable
private fun LockedCasesSection(
    hasSharedPasscode: Boolean,
    onUnlockClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val actionLabel = if (hasSharedPasscode) "Mở khóa" else "Đặt mã"
    val accessibilityLabel = if (hasSharedPasscode) "Mở khóa hồ sơ" else "Đặt mã khóa hồ sơ"

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 50.dp)
            .clip(lockedCasesRowShape)
            .clickable(
                role = Role.Button,
                onClick = onUnlockClick,
            )
            .semantics(mergeDescendants = true) {
                contentDescription = accessibilityLabel
            }
            .padding(vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_lock),
            contentDescription = null,
            tint = colors.accentText,
            modifier = Modifier.size(20.dp),
        )
        Text(
            text = "Hồ sơ",
            style = typography.title3,
            color = colors.textPrimary,
            modifier = Modifier
                .weight(1f)
                .semantics { hideFromAccessibility() },
        )
        Text(
            text = actionLabel,
            style = typography.detailMedium,
            color = colors.textSecondary,
            maxLines = 1,
            modifier = Modifier.semantics { hideFromAccessibility() },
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
private fun UnlockedCasesHeader(
    openCount: Int,
    isRefreshingInline: Boolean,
    onLockClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = "Hồ sơ",
            style = typography.title3,
            color = colors.textPrimary,
            modifier = Modifier
                .weight(1f)
                .semantics { heading() },
        )

        if (isRefreshingInline) {
            CircularProgressIndicator(
                modifier = Modifier
                    .size(16.dp)
                    .clearAndSetSemantics { hideFromAccessibility() },
                strokeWidth = 2.dp,
                color = colors.accent,
            )
        } else if (openCount > 0) {
            Text(
                text = "$openCount đang mở",
                style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                maxLines = 1,
            )
        }

        IconButton(
            onClick = onLockClick,
            modifier = Modifier.size(AppLayout.minTouchTarget),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_lock),
                contentDescription = "Khóa hồ sơ",
                tint = colors.textSecondary,
                modifier = Modifier.size(20.dp),
            )
        }
    }
}

@Composable
private fun LoadingCasesState(
    isTabVisible: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 24.dp)
            .semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
            },
        horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RunningShield(size = 64.dp, isVisible = isTabVisible)
        Text(
            text = "Đang tải…",
            style = typography.detail,
            color = colors.textSecondary,
        )
    }
}

@Composable
private fun CasesErrorState(
    error: CasesLoadError,
    isEmpty: Boolean,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    if (!isEmpty) {
        Column(
            modifier = modifier
                .fillMaxWidth()
                .padding(vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            NoticeBanner(
                message = error.message,
                tint = colors.statusWarning,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
            SecondaryCapsuleButton(
                text = "Thử lại",
                onClick = onRetry,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                },
            )
        }
        return
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (error.isNetworkError) {
            ShieldPose(
                pose = ShieldPoseKind.UMBRELLA,
                size = 72.dp,
            )
        }

        Row(
            modifier = Modifier.widthIn(max = 320.dp),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_warning),
                contentDescription = null,
                tint = colors.statusWarning,
                modifier = Modifier
                    .padding(top = 2.dp)
                    .size(18.dp),
            )
            Text(
                text = error.message,
                style = typography.detail,
                color = colors.statusWarning,
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
        }

        SecondaryCapsuleButton(
            text = "Thử lại",
            onClick = onRetry,
            modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            leadingIcon = {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_refresh),
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
            },
        )
    }
}

@Composable
private fun EmptyCasesState(
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        ShieldPose(
            pose = ShieldPoseKind.REST,
            size = 72.dp,
        )
        Text(
            text = "Chưa có hồ sơ",
            style = typography.detailMedium,
            color = colors.textSecondary,
        )
    }
}

@Composable
private fun CaseSummaryRow(
    item: CaseItem,
    notifications: MessageNotificationCenter,
    isClosedSection: Boolean,
    relativeTime: String,
    usesStackedLayout: Boolean,
    onClick: () -> Unit,
) {
    val unreadFlow = remember(notifications, item.id) {
        notifications.isCaseUnreadFlow(item.id)
    }
    val initialUnread = remember(notifications, item.id) {
        item.id in notifications.unreadCaseIds.value
    }
    val isUnread by unreadFlow.collectAsStateWithLifecycle(initialValue = initialUnread)

    CaseSummaryRowContent(
        item = item,
        isClosedSection = isClosedSection,
        relativeTime = relativeTime,
        isUnread = isUnread,
        usesStackedLayout = usesStackedLayout,
        onClick = onClick,
    )
}

@Composable
private fun CaseSummaryRowContent(
    item: CaseItem,
    isClosedSection: Boolean,
    relativeTime: String,
    isUnread: Boolean,
    usesStackedLayout: Boolean,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) CASE_ROW_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "caseSummaryRowScale",
    )
    val alphaState = animateFloatAsState(
        targetValue = if (isPressed) CASE_ROW_PRESSED_ALPHA else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "caseSummaryRowAlpha",
    )

    val laneColor = KeBenTheme.laneColor(item.lane.rawValue, colors)
    val stripColor = if (isClosedSection) laneColor.copy(alpha = 0.65f) else laneColor
    val statusColor = KeBenTheme.statusColor(item.status.rawValue, colors)
    val accessibilitySummary = remember(item, isUnread, relativeTime) {
        buildList {
            add("Hồ sơ ${item.caseCode}")
            add(item.category.label)
            add(item.lane.label)
            add(item.status.label)
            if (item.isWitness) {
                add("Báo hộ bạn")
            }
            if (item.escalatedToSchool) {
                add("Phối hợp trường")
            }
            if (isUnread) {
                add("Có phản hồi mới")
            }
            if (relativeTime.isNotEmpty()) {
                add("Cập nhật $relativeTime")
            }
        }.joinToString(", ")
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                val scale = scaleState.value
                scaleX = scale
                scaleY = scale
                alpha = alphaState.value
            }
            .clickable(
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClickLabel = "Mở chi tiết hồ sơ",
                onClick = onClick,
            )
            .semantics(mergeDescendants = true) {
                contentDescription = accessibilitySummary
            }
            .padding(vertical = 14.dp)
            .drawBehind {
                val stripWidthPx = 4.dp.toPx()
                val stripInsetPx = 4.dp.toPx()
                val stripHeightPx = (size.height - stripInsetPx * 2f).coerceAtLeast(0f)
                if (stripHeightPx > 0f) {
                    val stripStartX = if (layoutDirection == LayoutDirection.Rtl) {
                        size.width - stripWidthPx
                    } else {
                        0f
                    }
                    val cornerRadiusPx = stripWidthPx / 2f
                    drawRoundRect(
                        color = stripColor,
                        topLeft = Offset(stripStartX, stripInsetPx),
                        size = Size(stripWidthPx, stripHeightPx),
                        cornerRadius = CornerRadius(cornerRadiusPx, cornerRadiusPx),
                    )
                }
            }
            .padding(start = 18.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clearAndSetSemantics { hideFromAccessibility() },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                if (usesStackedLayout) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = item.category.label,
                            style = typography.bodySemibold,
                            color = if (isClosedSection) colors.textSecondary else colors.textPrimary,
                            modifier = Modifier.weight(1f),
                        )
                        if (isUnread) {
                            Box(
                                modifier = Modifier
                                    .padding(top = 6.dp)
                                    .size(8.dp)
                                    .clip(CircleShape)
                                    .background(colors.accent),
                            )
                        }
                    }

                    Text(
                        text = item.status.label,
                        style = typography.captionMedium,
                        color = statusColor,
                    )

                    Text(
                        text = item.lane.label,
                        style = typography.captionSemibold,
                        color = laneColor,
                    )

                    Text(
                        text = item.caseCode,
                        style = typography.caption.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                    )

                    if (relativeTime.isNotEmpty()) {
                        Text(
                            text = relativeTime,
                            style = typography.caption.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                        )
                    }
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = item.category.label,
                            style = typography.bodySemibold,
                            color = if (isClosedSection) colors.textSecondary else colors.textPrimary,
                            modifier = Modifier.weight(1f),
                        )
                        if (isUnread) {
                            Box(
                                modifier = Modifier
                                    .size(8.dp)
                                    .clip(CircleShape)
                                    .background(colors.accent),
                            )
                        }
                        if (relativeTime.isNotEmpty()) {
                            Text(
                                text = relativeTime,
                                style = (if (isUnread) typography.captionBold else typography.caption)
                                    .copy(fontFeatureSettings = "tnum"),
                                color = if (isUnread) colors.accentText else colors.textSecondary,
                                maxLines = 1,
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = item.status.label,
                            style = typography.captionMedium,
                            color = statusColor,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = "·",
                            style = typography.caption,
                            color = colors.textSecondary,
                        )
                        Text(
                            text = item.lane.label,
                            style = typography.captionSemibold,
                            color = laneColor,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Spacer(modifier = Modifier.weight(1f))
                        Text(
                            text = item.caseCode,
                            style = typography.caption.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                            maxLines = 1,
                        )
                    }
                }
            }

            Icon(
                painter = painterResource(id = R.drawable.ic_keben_chevron_right),
                contentDescription = null,
                tint = colors.textTertiary,
                modifier = Modifier.size(16.dp),
            )
        }
    }
}

private fun formatCaseRelativeTime(
    item: CaseItem,
    referenceInstant: Instant,
): String {
    val source = item.updatedAt.trim().ifEmpty { item.createdAt }
    return CaseTextFormat.relativeTimestamp(
        raw = source,
        referenceInstant = referenceInstant,
    )
}

private val HomeDesktopPortalIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "HomeDesktopPortal",
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).apply {
        path(
            stroke = SolidColor(Color.Black),
            strokeLineWidth = 2f,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        ) {
            moveTo(4f, 5f)
            horizontalLineTo(20f)
            arcTo(1.5f, 1.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 21.5f, 6.5f)
            verticalLineTo(15f)
            arcTo(1.5f, 1.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 20f, 16.5f)
            horizontalLineTo(4f)
            arcTo(1.5f, 1.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 2.5f, 15f)
            verticalLineTo(6.5f)
            arcTo(1.5f, 1.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 4f, 5f)
            close()
            moveTo(12f, 16.5f)
            verticalLineTo(20f)
            moveTo(8.5f, 20f)
            horizontalLineTo(15.5f)
        }
    }.build()
}
