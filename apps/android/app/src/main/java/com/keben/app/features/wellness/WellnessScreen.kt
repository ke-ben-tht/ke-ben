package com.keben.app.features.wellness

import android.content.BroadcastReceiver
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.IntentFilter
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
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
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.AbsoluteAlignment
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp as lerpColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ReactionShield
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.MoodCheckin
import com.keben.app.core.models.MoodCheckinRequest
import com.keben.app.core.models.MoodCheckinResult
import com.keben.app.core.models.MoodTrendCalendar
import com.keben.app.core.models.MoodTrendDayBucket
import com.keben.app.core.models.Who5AnalysisResult
import com.keben.app.core.models.Who5Assessment
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.models.Who5Result
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.features.settings.PasscodeSheet
import com.keben.app.features.settings.PasscodeSheetMode
import com.keben.app.features.vault.EvidenceVaultStore
import java.io.IOException
import java.time.LocalDate
import java.time.ZoneId
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch

private const val MAX_CHECKIN_NOTE_SCALARS = 500
private const val MOOD_TREND_DAY_COUNT = 7
private const val ACCESSIBILITY_FONT_SCALE_CUTOFF = 1.5f
private const val COMPACT_SHIELD_FONT_SCALE_THRESHOLD = 1.3f
private const val PASSCODE_UNLOCK_REASON = "Nhập mã khóa 4 chữ số để mở phần Lịch sử."
private const val BIOMETRIC_UNLOCK_REASON = "Mở khóa Lịch sử cảm xúc và Nhìn lại 2 tuần."
private const val WELLNESS_GENERIC_ERROR_MESSAGE = "Đã có lỗi xảy ra. Vui lòng thử lại."

private val SELECTED_MOOD_ICON_DARK_INK = Color(0xFF0F121A)

internal enum class ActiveWellnessSheet {
    PASSCODE,
    WHO5,
}

@Stable
internal class WellnessDraftHostViewModel : ViewModel() {
    private var boundUserId: String? = null
    private var boundRole: String? = null

    val selectedMoodState = mutableStateOf<Int?>(null)
    val selectedTagState = mutableStateOf<String?>(null)
    val checkinNoteState = mutableStateOf("")
    val activeSheetState = mutableStateOf<ActiveWellnessSheet?>(null)

    fun syncSession(userId: String?, role: String?): Boolean {
        val changed = boundUserId != userId || boundRole != role
        if (changed) {
            clearCheckinDraft()
            activeSheetState.value = null
            boundUserId = userId
            boundRole = role
        }
        return changed
    }

    fun clearCheckinDraft() {
        selectedMoodState.value = null
        selectedTagState.value = null
        checkinNoteState.value = ""
    }

    fun clearAll() {
        clearCheckinDraft()
        activeSheetState.value = null
        boundUserId = null
        boundRole = null
    }

    override fun onCleared() {
        clearAll()
    }
}

private tailrec fun Context.findWellnessViewModelStoreOwner(): ViewModelStoreOwner? = when (this) {
    is ViewModelStoreOwner -> this
    is ContextWrapper -> baseContext.findWellnessViewModelStoreOwner()
    else -> null
}

private sealed class PendingWho5Action {
    data class OpenCompanion(val handoff: Who5ChatHandoff) : PendingWho5Action()
    data object OpenReport : PendingWho5Action()
}

@Immutable
private sealed class ContextTagGraphic {
    data class Vector(val imageVector: ImageVector) : ContextTagGraphic()
    data class Drawable(@param:DrawableRes val resId: Int) : ContextTagGraphic()
}

@Immutable
private data class CheckinContextTag(
    val label: String,
    val graphic: ContextTagGraphic,
)

private val checkinContextTags: List<CheckinContextTag> by lazy {
    listOf(
        CheckinContextTag(
            label = "Ở lớp",
            graphic = ContextTagGraphic.Vector(ClassroomBookIcon),
        ),
        CheckinContextTag(
            label = "Trên mạng",
            graphic = ContextTagGraphic.Vector(OnlineWifiIcon),
        ),
        CheckinContextTag(
            label = "Ở nhà",
            graphic = ContextTagGraphic.Vector(Icons.Rounded.Home),
        ),
        CheckinContextTag(
            label = "Với bạn bè",
            graphic = ContextTagGraphic.Drawable(R.drawable.ic_keben_friends),
        ),
    )
}

private val checkinContextTagRows: List<List<CheckinContextTag>> by lazy {
    checkinContextTags.chunked(2)
}

private val wellnessSectionModifier: Modifier = Modifier
    .widthIn(max = AppLayout.readingMaxWidth)
    .fillMaxWidth()
    .padding(horizontal = AppLayout.pageHorizontal)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WellnessScreen(
    appState: AppState,
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    onOpenSettings: () -> Unit,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
    modifier: Modifier = Modifier,
    isTabVisible: Boolean = true,
    onOpenFriendSearch: (() -> Unit)? = null,
    onOpenCompanionWithWho5: ((Who5ChatHandoff) -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val isAccessibilityFontScale = density.fontScale >= ACCESSIBILITY_FONT_SCALE_CUTOFF

    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isInspectionMode = LocalInspectionMode.current
    val coroutineScope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    val isScreenDisposed = remember { AtomicBoolean(false) }

    val currentOnOpenSettings by rememberUpdatedState(onOpenSettings)
    val currentOnOpenCompanion by rememberUpdatedState(onOpenCompanion)
    val currentOnOpenCompanionWithWho5 by rememberUpdatedState(onOpenCompanionWithWho5)
    val currentOnOpenReport by rememberUpdatedState(onOpenReport)
    val currentOnOpenFriendSearch by rememberUpdatedState(onOpenFriendSearch)

    val session by appState.session.collectAsStateWithLifecycle()
    val isHistoryUnlocked by appState.isPasscodeUnlocked.collectAsStateWithLifecycle()
    val passcodeLockEpoch by appState.passcodeLockEpoch.collectAsStateWithLifecycle()
    val vaultHasSharedPasscode by vault.hasSharedPasscode.collectAsStateWithLifecycle()
    val canUseBiometrics by biometrics.canAuthenticateState.collectAsStateWithLifecycle()

    val isStudentAccount = (session?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
    val hasSharedPasscode = (session?.hasPasscode == true) || vaultHasSharedPasscode

    var isSubmittingCheckin by remember { mutableStateOf(false) }
    var lastCheckinResult by remember { mutableStateOf<MoodCheckinResult?>(null) }
    var checkinResetToken by remember { mutableIntStateOf(0) }
    var checkinError by remember { mutableStateOf<String?>(null) }
    val wellnessDraftViewModel = remember(context) {
        context.findWellnessViewModelStoreOwner()?.let { owner ->
            ViewModelProvider(owner)[WellnessDraftHostViewModel::class.java]
        }
    }
    val fallbackSelectedMoodState = remember(session?.userId) { mutableStateOf<Int?>(null) }
    val fallbackSelectedTagState = remember(session?.userId) { mutableStateOf<String?>(null) }
    val fallbackCheckinNoteState = remember(session?.userId) { mutableStateOf("") }
    val fallbackActiveSheetState = remember { mutableStateOf<ActiveWellnessSheet?>(null) }
    var selectedMood by wellnessDraftViewModel?.selectedMoodState ?: fallbackSelectedMoodState
    var selectedTag by wellnessDraftViewModel?.selectedTagState ?: fallbackSelectedTagState
    var checkinNote by wellnessDraftViewModel?.checkinNoteState ?: fallbackCheckinNoteState

    var activeSheet by wellnessDraftViewModel?.activeSheetState ?: fallbackActiveSheetState
    var isAuthenticatingHistory by remember { mutableStateOf(false) }
    var checkins by remember { mutableStateOf<List<MoodCheckin>>(emptyList()) }
    var assessments by remember { mutableStateOf<List<Who5Assessment>>(emptyList()) }
    var isLoadingHistory by remember { mutableStateOf(false) }
    var isRefreshingHistory by remember { mutableStateOf(false) }
    var hasLoadedHistory by remember { mutableStateOf(false) }
    var historyError by remember { mutableStateOf<String?>(null) }
    var historyLoadGeneration by remember { mutableIntStateOf(0) }

    var biometricErrorMessage by remember { mutableStateOf<String?>(null) }
    var selectedTrendDays by remember { mutableIntStateOf(MOOD_TREND_DAY_COUNT) }
    var lastWho5Result by remember { mutableStateOf<Who5Result?>(null) }
    var lastWho5Analysis by remember { mutableStateOf<Who5AnalysisResult?>(null) }
    var pendingWho5Action by remember { mutableStateOf<PendingWho5Action?>(null) }
    var mutationEpoch by remember { mutableIntStateOf(0) }
    var lastHandledLockEpoch by remember { mutableIntStateOf(passcodeLockEpoch) }
    var previousHistoryUnlocked by remember { mutableStateOf(isHistoryUnlocked) }
    var calendarTimeVersion by remember { mutableIntStateOf(0) }
    var observedDate by remember { mutableStateOf(LocalDate.now()) }
    var observedZoneId by remember { mutableStateOf(ZoneId.systemDefault().id) }

    val collapseThresholdPx = remember(density) {
        with(density) { 44.dp.roundToPx() }
    }
    val showCompactTopBarTitle by remember(listState, collapseThresholdPx) {
        derivedStateOf {
            listState.firstVisibleItemIndex > 0 ||
                listState.firstVisibleItemScrollOffset > collapseThresholdPx
        }
    }

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun handleSignificantTimeOrZoneChange() {
        WellnessDateFormat.clearCache()
        observedDate = LocalDate.now()
        observedZoneId = ZoneId.systemDefault().id
        calendarTimeVersion += 1
    }

    fun clearHistoryState() {
        lastHandledLockEpoch = appState.passcodeLockEpoch.value
        previousHistoryUnlocked = appState.isPasscodeUnlocked.value
        dismissKeyboard()
        activeSheet = null
        pendingWho5Action = null
        checkins = emptyList()
        assessments = emptyList()
        lastCheckinResult = null
        lastWho5Result = null
        lastWho5Analysis = null
        checkinError = null
        selectedMood = null
        selectedTag = null
        checkinNote = ""
        checkinResetToken += 1
        historyError = null
        biometricErrorMessage = null
        selectedTrendDays = MOOD_TREND_DAY_COUNT
        isLoadingHistory = false
        isRefreshingHistory = false
        hasLoadedHistory = false
        mutationEpoch += 1
        historyLoadGeneration += 1
    }

    fun lockHistory() {
        appState.lockPasscodeSession()
        clearHistoryState()
    }

    suspend fun loadHistory(isUserRefresh: Boolean) {
        val currentSessionSnapshot = appState.currentSession
        val studentNow = (currentSessionSnapshot?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
        if (!studentNow || !appState.isPasscodeUnlocked.value) {
            return
        }
        val expectedUserId = currentSessionSnapshot?.userId
        val epochAtStart = mutationEpoch
        historyLoadGeneration += 1
        val activeGeneration = historyLoadGeneration
        isLoadingHistory = true
        if (isUserRefresh) {
            isRefreshingHistory = true
        }
        historyError = null

        try {
            val (loadedCheckins, loadedWho5) = appState.authorized { auth ->
                coroutineScope {
                    val checkinsDeferred = async { appState.api.listMoodCheckins(auth) }
                    val who5Deferred = async { appState.api.listWho5(auth) }
                    checkinsDeferred.await() to who5Deferred.await()
                }
            }
            val liveSession = appState.currentSession
            val stillStudent = (liveSession?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
            if (
                !appState.isPasscodeUnlocked.value ||
                liveSession?.userId != expectedUserId ||
                !stillStudent ||
                activeGeneration != historyLoadGeneration
            ) {
                return
            }

            val mergedCheckins = if (epochAtStart == mutationEpoch) {
                loadedCheckins
            } else {
                val loadedIds = loadedCheckins.mapTo(HashSet(loadedCheckins.size)) { item -> item.id }
                val localNew = checkins.filter { item -> item.id !in loadedIds }
                localNew + loadedCheckins
            }
            val mergedWho5 = if (epochAtStart == mutationEpoch) {
                loadedWho5
            } else {
                val loadedIds = loadedWho5.mapTo(HashSet(loadedWho5.size)) { item -> item.id }
                val localNew = assessments.filter { item -> item.id !in loadedIds }
                localNew + loadedWho5
            }
            if (checkins != mergedCheckins) {
                checkins = mergedCheckins
            }
            if (assessments != mergedWho5) {
                assessments = mergedWho5
            }
            hasLoadedHistory = true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Exception) {
            val liveSession = appState.currentSession
            val stillStudent = (liveSession?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
            if (
                liveSession?.userId != expectedUserId ||
                !stillStudent ||
                activeGeneration != historyLoadGeneration
            ) {
                return
            }
            historyError = resolveWellnessErrorMessage(error, appState)
        } finally {
            if (activeGeneration == historyLoadGeneration) {
                isLoadingHistory = false
                isRefreshingHistory = false
            }
        }
    }

    fun submitCheckin() {
        val mood = selectedMood ?: return
        val currentSessionSnapshot = appState.currentSession
        val studentNow = (currentSessionSnapshot?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
        if (isSubmittingCheckin || !studentNow) {
            return
        }
        val expectedUserId = currentSessionSnapshot?.userId
        val lockEpochAtStart = appState.passcodeLockEpoch.value
        val submittedTag = selectedTag
        val cleanNote = checkinNote.trim()
        isSubmittingCheckin = true
        checkinError = null

        val request = MoodCheckinRequest(
            moodLevel = mood,
            contextTag = submittedTag,
            note = cleanNote.ifEmpty { null },
        )

        appState.launchSessionTask(
            context = Dispatchers.Main.immediate,
            expectedUserId = expectedUserId,
        ) {
            try {
                val result = appState.authorized { auth ->
                    appState.api.createMoodCheckin(input = request, auth = auth)
                }
                val liveSession = appState.currentSession
                val stillStudent = (liveSession?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
                if (
                    isScreenDisposed.get() ||
                    liveSession?.userId != expectedUserId ||
                    !stillStudent ||
                    appState.passcodeLockEpoch.value != lockEpochAtStart
                ) {
                    return@launchSessionTask
                }
                mutationEpoch += 1
                lastCheckinResult = result
                selectedMood = null
                selectedTag = null
                checkinNote = ""
                checkinResetToken += 1
                if (appState.isPasscodeUnlocked.value) {
                    checkins = listOf(result.checkin) + checkins.filterNot { item -> item.id == result.checkin.id }
                }
                AppHaptics.success(view)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                val liveSession = appState.currentSession
                val stillStudent = (liveSession?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
                if (
                    !isScreenDisposed.get() &&
                    liveSession?.userId == expectedUserId &&
                    stillStudent &&
                    appState.passcodeLockEpoch.value == lockEpochAtStart
                ) {
                    AppHaptics.error(view)
                    checkinError = resolveWellnessErrorMessage(error, appState)
                }
            } finally {
                if (!isScreenDisposed.get()) {
                    isSubmittingCheckin = false
                }
            }
        }
    }

    suspend fun requestUnlockHistory() {
        if (isAuthenticatingHistory) {
            return
        }
        dismissKeyboard()
        biometricErrorMessage = null
        if (hasSharedPasscode && canUseBiometrics) {
            val hostActivity = context.findFragmentActivity()
            if (hostActivity != null) {
                val expectedUserId = appState.currentSession?.userId
                isAuthenticatingHistory = true
                val outcome = try {
                    vault.authenticateBiometrics {
                        biometrics.authenticate(
                            activity = hostActivity,
                            title = "Mở khóa lịch sử",
                            subtitle = BIOMETRIC_UNLOCK_REASON,
                            requireUnchangedEnrollment = true,
                            domain = BiometricGateDomain.PASSCODE,
                        )
                    }
                } finally {
                    isAuthenticatingHistory = false
                }
                val liveSession = appState.currentSession
                val stillStudent = (liveSession?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
                if (
                    !lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED) ||
                    liveSession?.userId != expectedUserId ||
                    !stillStudent
                ) {
                    return
                }
                when (outcome) {
                    BiometricOutcome.SUCCESS -> {
                        biometricErrorMessage = null
                        appState.unlockPasscodeSession()
                        return
                    }
                    BiometricOutcome.CANCELLED -> return
                    BiometricOutcome.UNAVAILABLE -> {
                        biometrics.refreshCanAuthenticate()
                        biometricErrorMessage = biometrics.lastErrorMessage()
                    }
                    BiometricOutcome.FAILED -> {
                        biometricErrorMessage = biometrics.lastErrorMessage()
                    }
                }
            }
        }
        activeSheet = ActiveWellnessSheet.PASSCODE
    }

    LaunchedEffect(vault) {
        vault.hydrateInitialStateIfNeeded()
    }

    LaunchedEffect(session?.userId, session?.role) {
        val sessionChanged = wellnessDraftViewModel?.syncSession(session?.userId, session?.role) ?: true
        lastHandledLockEpoch = appState.passcodeLockEpoch.value
        previousHistoryUnlocked = appState.isPasscodeUnlocked.value
        if (sessionChanged) {
            activeSheet = null
            isAuthenticatingHistory = false
            checkins = emptyList()
            assessments = emptyList()
            lastCheckinResult = null
            lastWho5Result = null
            lastWho5Analysis = null
            selectedMood = null
            selectedTag = null
            checkinNote = ""
            checkinResetToken += 1
            checkinError = null
            historyError = null
            biometricErrorMessage = null
            selectedTrendDays = MOOD_TREND_DAY_COUNT
            pendingWho5Action = null
            isLoadingHistory = false
            isRefreshingHistory = false
            hasLoadedHistory = false
            mutationEpoch += 1
            historyLoadGeneration += 1
        }
    }

    LaunchedEffect(isHistoryUnlocked) {
        val wasUnlocked = previousHistoryUnlocked
        previousHistoryUnlocked = isHistoryUnlocked
        if (wasUnlocked && !isHistoryUnlocked) {
            clearHistoryState()
        }
    }

    LaunchedEffect(passcodeLockEpoch) {
        if (passcodeLockEpoch > 0 && !isHistoryUnlocked && lastHandledLockEpoch != passcodeLockEpoch) {
            clearHistoryState()
        }
    }

    LaunchedEffect(session?.userId, session?.role, isHistoryUnlocked, isTabVisible) {
        if (isStudentAccount && isHistoryUnlocked && isTabVisible && !hasLoadedHistory) {
            loadHistory(isUserRefresh = false)
        }
    }

    LaunchedEffect(activeSheet) {
        if (activeSheet == null) {
            val action = pendingWho5Action ?: return@LaunchedEffect
            pendingWho5Action = null
            when (action) {
                is PendingWho5Action.OpenCompanion -> {
                    val handoffCallback = currentOnOpenCompanionWithWho5
                    if (handoffCallback != null) {
                        handoffCallback(action.handoff)
                    } else {
                        currentOnOpenCompanion()
                    }
                }
                PendingWho5Action.OpenReport -> currentOnOpenReport()
            }
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            isScreenDisposed.set(true)
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                val today = LocalDate.now()
                val currentZoneId = ZoneId.systemDefault().id
                if (today != observedDate || currentZoneId != observedZoneId) {
                    handleSignificantTimeOrZoneChange()
                }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            keyboardController?.hide()
        }
    }

    if (!isInspectionMode) {
        DisposableEffect(context) {
            val receiver = object : BroadcastReceiver() {
                override fun onReceive(receiverContext: Context?, intent: Intent?) {
                    handleSignificantTimeOrZoneChange()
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

    val trendBuckets = remember(checkins, calendarTimeVersion, selectedTrendDays) {
        MoodTrendCalendar.buildBuckets(
            checkins = checkins,
            days = selectedTrendDays,
        )
    }

    val pullToRefreshState = rememberPullToRefreshState()
    val gentleEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val gentleExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }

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
                            text = "Cảm xúc",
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
                        onClick = {
                            dismissKeyboard()
                            currentOnOpenSettings()
                        },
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
                    val friendSearchAction = currentOnOpenFriendSearch
                    if (isStudentAccount && friendSearchAction != null) {
                        IconButton(
                            onClick = {
                                dismissKeyboard()
                                friendSearchAction()
                            },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.Search,
                                contentDescription = "Tìm bạn",
                                tint = colors.textPrimary,
                            )
                        }
                    }
                    if (isStudentAccount && isHistoryUnlocked) {
                        IconButton(
                            onClick = { lockHistory() },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = "Khóa lịch sử",
                                tint = colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = colors.canvasBackground,
                    scrolledContainerColor = colors.canvasBackground,
                    navigationIconContentColor = colors.textPrimary,
                    titleContentColor = colors.textPrimary,
                    actionIconContentColor = colors.textPrimary,
                ),
                windowInsets = WindowInsets.safeDrawing.only(
                    WindowInsetsSides.Horizontal + WindowInsetsSides.Top,
                ),
            )
        },
    ) { innerPadding ->
        val layoutDirection = LocalLayoutDirection.current
        val bottomInsetPadding = innerPadding.calculateBottomPadding()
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
                    isRefreshing = isRefreshingHistory,
                    state = pullToRefreshState,
                    enabled = isStudentAccount && isHistoryUnlocked,
                    onRefresh = {
                        if (isStudentAccount && isHistoryUnlocked && !isLoadingHistory) {
                            coroutineScope.launch {
                                loadHistory(isUserRefresh = true)
                            }
                        }
                    },
                ),
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxSize()
                    .pointerInput(Unit) {
                        detectTapGestures(
                            onTap = { dismissKeyboard() },
                        )
                    },
                contentPadding = PaddingValues(
                    top = 4.dp,
                    bottom = AppLayout.pageBottom + bottomInsetPadding,
                ),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                item(
                    key = "page_title",
                    contentType = "page_title",
                ) {
                    Text(
                        text = "Cảm xúc",
                        style = typography.largeTitle,
                        color = colors.textPrimary,
                        modifier = wellnessSectionModifier.semantics { heading() },
                    )
                }

                if (!isStudentAccount) {
                    item(
                        key = "non_student_notice",
                        contentType = "non_student_notice",
                    ) {
                        Box(modifier = wellnessSectionModifier.padding(top = 20.dp)) {
                            NonStudentWellnessNotice(
                                role = session?.role.orEmpty(),
                            )
                        }
                    }
                } else {
                    item(
                        key = "checkin_section",
                        contentType = "checkin_section",
                    ) {
                        Column(
                            modifier = wellnessSectionModifier.padding(top = 20.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            WellnessCheckinCard(
                                selectedMood = selectedMood,
                                selectedTag = selectedTag,
                                note = checkinNote,
                                isSubmitting = isSubmittingCheckin,
                                resetToken = checkinResetToken,
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                isVisible = isTabVisible,
                                onSelectedMoodChange = { updatedMood -> selectedMood = updatedMood },
                                onSelectedTagChange = { updatedTag -> selectedTag = updatedTag },
                                onNoteChange = { updatedNote -> checkinNote = updatedNote },
                                onClearError = {
                                    if (checkinError != null) {
                                        checkinError = null
                                    }
                                },
                                onSubmitCheckin = { submitCheckin() },
                            )

                            val activeCheckinError = checkinError
                            if (activeCheckinError != null) {
                                NoticeBanner(
                                    message = activeCheckinError,
                                    tint = colors.statusCritical,
                                    iconRes = R.drawable.ic_keben_warning,
                                    onDismiss = { checkinError = null },
                                )
                            }

                            AnimatedVisibility(
                                visible = lastCheckinResult != null,
                                enter = gentleEnter,
                                exit = gentleExit,
                            ) {
                                lastCheckinResult?.let { result ->
                                    CheckinResultBanner(
                                        result = result,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                        onOpenCompanion = currentOnOpenCompanion,
                                        onOpenReport = currentOnOpenReport,
                                    )
                                }
                            }
                        }
                    }

                    item(
                        key = "divider_checkin_who5",
                        contentType = "section_divider",
                    ) {
                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = wellnessSectionModifier.padding(top = 20.dp),
                        )
                    }

                    item(
                        key = "who5_entry_section",
                        contentType = "who5_entry_section",
                    ) {
                        Column(
                            modifier = wellnessSectionModifier.padding(top = 20.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Who5EntrySection(
                                latestAssessment = if (isHistoryUnlocked) assessments.firstOrNull() else null,
                                latestSuggestsCounselor = isHistoryUnlocked &&
                                    assessments.firstOrNull()?.id != null &&
                                    lastWho5Result?.assessment?.id == assessments.firstOrNull()?.id &&
                                    lastWho5Result?.suggestCounselor == true,
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                timeVersion = calendarTimeVersion,
                                onOpenWho5 = {
                                    dismissKeyboard()
                                    activeSheet = ActiveWellnessSheet.WHO5
                                },
                            )

                            AnimatedVisibility(
                                visible = lastWho5Result != null,
                                enter = gentleEnter,
                                exit = gentleExit,
                            ) {
                                lastWho5Result?.let { result ->
                                    Who5ResultBanner(
                                        result = result,
                                        analysis = lastWho5Analysis,
                                        onOpenCompanionWithWho5 = { handoff ->
                                            val handoffCallback = currentOnOpenCompanionWithWho5
                                            if (handoffCallback != null) {
                                                handoffCallback(handoff)
                                            } else {
                                                currentOnOpenCompanion()
                                            }
                                        },
                                        onOpenReport = currentOnOpenReport,
                                    )
                                }
                            }
                        }
                    }

                    item(
                        key = "divider_who5_history",
                        contentType = "section_divider",
                    ) {
                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = wellnessSectionModifier.padding(top = 20.dp),
                        )
                    }

                    if (isHistoryUnlocked) {
                        unlockedWellnessHistoryItems(
                            checkins = checkins,
                            assessments = assessments,
                            trendBuckets = trendBuckets,
                            selectedTrendDays = selectedTrendDays,
                            onSelectTrendDays = { days ->
                                if (selectedTrendDays != days) {
                                    AppHaptics.selection(view)
                                    selectedTrendDays = days
                                }
                            },
                            suggestedCounselorAssessmentId = if (lastWho5Result?.suggestCounselor == true) {
                                lastWho5Result?.assessment?.id
                            } else {
                                null
                            },
                            isLoadingHistory = isLoadingHistory && !isRefreshingHistory,
                            historyError = historyError,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            timeVersion = calendarTimeVersion,
                            onLock = { lockHistory() },
                            onDismissError = { historyError = null },
                            onRetryLoad = {
                                coroutineScope.launch {
                                    loadHistory(isUserRefresh = false)
                                }
                            },
                        )
                    } else {
                        item(
                            key = "locked_history_card",
                            contentType = "locked_history_card",
                        ) {
                            Column(
                                modifier = wellnessSectionModifier.padding(top = 20.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                LockedWellnessHistoryCard(
                                    hasSharedPasscode = hasSharedPasscode,
                                    canUseBiometrics = canUseBiometrics,
                                    biometricLabel = biometrics.label(),
                                    isAuthenticating = isAuthenticatingHistory,
                                    onUnlock = {
                                        coroutineScope.launch {
                                            requestUnlockHistory()
                                        }
                                    },
                                )
                                val activeBiometricError = biometricErrorMessage
                                if (activeBiometricError != null) {
                                    NoticeBanner(
                                        message = activeBiometricError,
                                        tint = colors.statusWarning,
                                        iconRes = R.drawable.ic_keben_warning,
                                        onDismiss = { biometricErrorMessage = null },
                                    )
                                }
                            }
                        }
                    }
                }
            }

            PullToRefreshDefaults.Indicator(
                state = pullToRefreshState,
                isRefreshing = isRefreshingHistory,
                modifier = Modifier.align(Alignment.TopCenter),
                containerColor = colors.cardBackground,
                color = colors.accent,
            )
        }
    }

    when (activeSheet) {
        ActiveWellnessSheet.PASSCODE -> {
            PasscodeSheet(
                mode = if (hasSharedPasscode) PasscodeSheetMode.UNLOCK else PasscodeSheetMode.SETUP,
                appState = appState,
                vault = vault,
                biometrics = biometrics,
                onDismiss = {
                    if (activeSheet == ActiveWellnessSheet.PASSCODE) {
                        activeSheet = null
                    }
                },
                onUnlocked = {
                    biometricErrorMessage = null
                    appState.unlockPasscodeSession()
                },
                reason = biometricErrorMessage ?: PASSCODE_UNLOCK_REASON,
                biometricReason = BIOMETRIC_UNLOCK_REASON,
            )
        }

        ActiveWellnessSheet.WHO5 -> {
            Who5ReflectionSheet(
                appState = appState,
                onSubmitted = { result ->
                    mutationEpoch += 1
                    lastWho5Result = result
                    lastWho5Analysis = null
                    if (appState.isPasscodeUnlocked.value) {
                        assessments = listOf(result.assessment) +
                            assessments.filterNot { item -> item.id == result.assessment.id }
                    }
                },
                onAnalysisCompleted = { result, analysis ->
                    lastWho5Result = result
                    lastWho5Analysis = analysis
                },
                onOpenCompanion = {
                    val fallbackResult = lastWho5Result
                    if (fallbackResult != null) {
                        val effectiveAnalysis = lastWho5Analysis
                            ?: Who5AnalysisFallback.build(fallbackResult)
                        pendingWho5Action = PendingWho5Action.OpenCompanion(
                            Who5ChatHandoff(
                                assessmentId = fallbackResult.assessment.id,
                                openerMessage = effectiveAnalysis.chatOpener,
                            ),
                        )
                    } else {
                        currentOnOpenCompanion()
                    }
                    activeSheet = null
                },
                onOpenCompanionWithWho5 = { handoff ->
                    pendingWho5Action = PendingWho5Action.OpenCompanion(handoff)
                    activeSheet = null
                },
                onOpenReport = {
                    pendingWho5Action = PendingWho5Action.OpenReport
                    activeSheet = null
                },
                onDismiss = {
                    activeSheet = null
                },
            )
        }

        null -> Unit
    }
}

@Composable
private fun NonStudentWellnessNotice(
    role: String,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = DesktopPortalIcon,
                contentDescription = null,
                tint = colors.statusInfo,
                modifier = Modifier.size(22.dp),
            )
            Text(
                text = "Tài khoản điều phối: ${CaseTextFormat.roleDisplayName(role)}",
                style = typography.action,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )
        }

        Text(
            text = "Nhật ký cảm xúc và Nhìn lại 2 tuần dành cho học sinh.",
            style = typography.body,
            color = colors.textSecondary,
        )
    }
}

internal object MoodSpectrumScale {
    const val minLevel: Int = 1
    const val maxLevel: Int = 5
    const val defaultInitialLevel: Int = 3

    fun progressForLevel(level: Int): Float {
        val clamped = level.coerceIn(minLevel, maxLevel)
        return (clamped - minLevel).toFloat() / (maxLevel - minLevel).toFloat()
    }

    fun progressForContinuousLevel(level: Float): Float {
        val clamped = level.coerceIn(minLevel.toFloat(), maxLevel.toFloat())
        return (clamped - minLevel.toFloat()) / (maxLevel - minLevel).toFloat()
    }

    fun continuousLevelForProgress(progress: Float): Float {
        val clamped = progress.coerceIn(0f, 1f)
        return minLevel.toFloat() + clamped * (maxLevel - minLevel).toFloat()
    }

    fun levelForProgress(progress: Float): Int {
        val clamped = progress.coerceIn(0f, 1f)
        val stepped = minLevel + (clamped * (maxLevel - minLevel).toFloat()).roundToInt()
        return stepped.coerceIn(minLevel, maxLevel)
    }

    fun progressForX(x: Float, width: Float, inset: Float, isRtl: Boolean): Float {
        val effectiveInset = inset.coerceIn(0f, width * 0.5f)
        val travelWidth = width - effectiveInset * 2f
        if (travelWidth <= 0f) {
            return 0.5f
        }
        val raw = ((x - effectiveInset) / travelWidth).coerceIn(0f, 1f)
        return if (isRtl) 1f - raw else raw
    }

    fun centerX(progress: Float, width: Float, inset: Float, isRtl: Boolean): Float {
        val effectiveInset = inset.coerceIn(0f, width * 0.5f)
        val travelWidth = (width - effectiveInset * 2f).coerceAtLeast(0f)
        val clamped = progress.coerceIn(0f, 1f)
        val visualProgress = if (isRtl) 1f - clamped else clamped
        return effectiveInset + travelWidth * visualProgress
    }

    fun adjustedLevel(current: Int?, increment: Boolean): Int {
        if (current == null) {
            return defaultInitialLevel
        }
        return if (increment) {
            (current + 1).coerceAtMost(maxLevel)
        } else {
            (current - 1).coerceAtLeast(minLevel)
        }
    }
}

@Immutable
internal data class MoodWeatherRaindrop(
    val originX: Float,
    val originY: Float,
    val length: Float,
    val opacity: Float,
)

@Immutable
internal data class MoodWeatherMorphState(
    val level: Float,
    val cloudCenterX: Float,
    val cloudCenterY: Float,
    val cloudScale: Float,
    val cloudAlpha: Float,
    val sunCenterX: Float,
    val sunCenterY: Float,
    val sunRadius: Float,
    val sunAlpha: Float,
    val sunRotationDegrees: Float,
    val rayInnerRadius: Float,
    val rayLength: Float,
    val rayStrokeRatio: Float,
    val sunCutoutFillAlpha: Float,
    val sunCutoutStrokeAlpha: Float,
    val boltAlpha: Float,
    val boltCenterY: Float,
    val boltScale: Float,
    val raindrops: List<MoodWeatherRaindrop>,
) {
    companion object {
        fun requiresSunCutout(rawLevel: Float): Boolean {
            val clamped = rawLevel.coerceIn(
                MoodSpectrumScale.minLevel.toFloat(),
                MoodSpectrumScale.maxLevel.toFloat(),
            )
            val cloudAlpha = 1.0f - smoothstep(4.05f, 4.72f, clamped)
            val sunAlpha = smoothstep(3.12f, 3.60f, clamped)
            return cloudAlpha > 0.005f && sunAlpha > 0.005f
        }

        fun fromLevel(rawLevel: Float): MoodWeatherMorphState {
            val scratch = MutableMoodWeatherMorphState()
            scratch.updateFromLevel(rawLevel)
            return scratch.toImmutable()
        }

        fun smoothstep(edge0: Float, edge1: Float, value: Float): Float {
            val span = edge1 - edge0
            if (span <= 0f) {
                return if (value >= edge1) 1f else 0f
            }
            val normalized = ((value - edge0) / span).coerceIn(0f, 1f)
            return normalized * normalized * (3f - 2f * normalized)
        }

        fun lerpFloat(start: Float, end: Float, fraction: Float): Float {
            return start + (end - start) * fraction
        }
    }
}

private class MutableMoodWeatherMorphState {
    var level: Float = MoodSpectrumScale.defaultInitialLevel.toFloat()
    var cloudCenterX: Float = 0f
    var cloudCenterY: Float = 0f
    var cloudScale: Float = 1f
    var cloudAlpha: Float = 0f
    var sunCenterX: Float = 0f
    var sunCenterY: Float = 0f
    var sunRadius: Float = 0f
    var sunAlpha: Float = 0f
    var sunRotationDegrees: Float = 0f
    var rayInnerRadius: Float = 0f
    var rayLength: Float = 0f
    var rayStrokeRatio: Float = 0f
    var sunCutoutFillAlpha: Float = 0f
    var sunCutoutStrokeAlpha: Float = 0f
    var boltAlpha: Float = 0f
    var boltCenterY: Float = 0f
    var boltScale: Float = 1f
    val dropOriginX = FloatArray(3)
    val dropOriginY = FloatArray(3)
    val dropLength = FloatArray(3)
    val dropOpacity = FloatArray(3)

    fun updateFromLevel(rawLevel: Float) {
        val clamped = rawLevel.coerceIn(
            MoodSpectrumScale.minLevel.toFloat(),
            MoodSpectrumScale.maxLevel.toFloat(),
        )
        val rainToCloud = MoodWeatherMorphState.smoothstep(2.0f, 3.0f, clamped)
        val cloudToPartly = MoodWeatherMorphState.smoothstep(3.0f, 4.0f, clamped)
        val partlyToSun = MoodWeatherMorphState.smoothstep(4.0f, 4.78f, clamped)
        val stormToRain = MoodWeatherMorphState.smoothstep(1.0f, 2.0f, clamped)

        level = clamped
        cloudCenterX = 0.50f - 0.10f * cloudToPartly - 0.24f * partlyToSun
        cloudCenterY = 0.37f + 0.145f * rainToCloud + 0.095f * cloudToPartly + 0.09f * partlyToSun
        cloudScale = 0.96f + 0.08f * rainToCloud - 0.18f * cloudToPartly - 0.36f * partlyToSun
        cloudAlpha = 1.0f - MoodWeatherMorphState.smoothstep(4.05f, 4.72f, clamped)

        val sunEmerge = MoodWeatherMorphState.smoothstep(3.15f, 4.0f, clamped)
        val sunCenter = MoodWeatherMorphState.smoothstep(4.0f, 5.0f, clamped)
        sunCenterX = MoodWeatherMorphState.lerpFloat(
            MoodWeatherMorphState.lerpFloat(0.54f, 0.625f, sunEmerge),
            0.50f,
            sunCenter,
        )
        sunCenterY = MoodWeatherMorphState.lerpFloat(
            MoodWeatherMorphState.lerpFloat(0.46f, 0.355f, sunEmerge),
            0.50f,
            sunCenter,
        )
        sunRadius = MoodWeatherMorphState.lerpFloat(
            MoodWeatherMorphState.lerpFloat(0.05f, 0.142f, sunEmerge),
            0.205f,
            sunCenter,
        )
        sunAlpha = MoodWeatherMorphState.smoothstep(3.12f, 3.60f, clamped)
        sunRotationDegrees = MoodWeatherMorphState.lerpFloat(-35.0f, 0.0f, sunEmerge) + 45.0f * sunCenter

        val rayGrow = MoodWeatherMorphState.smoothstep(3.30f, 4.0f, clamped)
        rayInnerRadius = sunRadius + MoodWeatherMorphState.lerpFloat(0.058f, 0.088f, sunCenter)
        rayLength = MoodWeatherMorphState.lerpFloat(0.0f, 0.068f, rayGrow) + 0.022f * sunCenter
        rayStrokeRatio = MoodWeatherMorphState.lerpFloat(0.058f, 0.072f, sunCenter)

        val hasOverlap = cloudAlpha > 0.005f && sunAlpha > 0.005f
        sunCutoutFillAlpha = if (hasOverlap) {
            MoodWeatherMorphState.smoothstep(0.0f, 0.45f, cloudAlpha)
        } else {
            0.0f
        }
        sunCutoutStrokeAlpha = if (hasOverlap) cloudAlpha else 0.0f

        boltAlpha = 1.0f - MoodWeatherMorphState.smoothstep(1.04f, 1.48f, clamped)
        boltCenterY = 0.745f - (1.0f - boltAlpha) * 0.10f
        boltScale = MoodWeatherMorphState.lerpFloat(0.60f, 1.0f, boltAlpha)

        val centerDropAppear = MoodWeatherMorphState.smoothstep(1.42f, 1.94f, clamped)
        val rainFallShift = MoodWeatherMorphState.smoothstep(2.0f, 2.8f, clamped) * 0.12f
        val rainShorten = MoodWeatherMorphState.lerpFloat(
            1.0f,
            0.45f,
            MoodWeatherMorphState.smoothstep(2.1f, 2.8f, clamped),
        )

        writeDrop(
            index = 0,
            originX = MoodWeatherMorphState.lerpFloat(0.28f, 0.31f, stormToRain),
            originY = 0.655f,
            baseLength = 0.155f,
            presence = 1.0f,
            stagger = 0.0f,
            clamped = clamped,
            rainFallShift = rainFallShift,
            rainShorten = rainShorten,
        )
        writeDrop(
            index = 1,
            originX = 0.50f,
            originY = 0.675f,
            baseLength = 0.165f,
            presence = centerDropAppear,
            stagger = 0.035f,
            clamped = clamped,
            rainFallShift = rainFallShift,
            rainShorten = rainShorten,
        )
        writeDrop(
            index = 2,
            originX = MoodWeatherMorphState.lerpFloat(0.73f, 0.69f, stormToRain),
            originY = 0.655f,
            baseLength = 0.155f,
            presence = 1.0f,
            stagger = 0.015f,
            clamped = clamped,
            rainFallShift = rainFallShift,
            rainShorten = rainShorten,
        )
    }

    private fun writeDrop(
        index: Int,
        originX: Float,
        originY: Float,
        baseLength: Float,
        presence: Float,
        stagger: Float,
        clamped: Float,
        rainFallShift: Float,
        rainShorten: Float,
    ) {
        val fadeOut = 1.0f - MoodWeatherMorphState.smoothstep(
            2.05f + stagger * 2.0f,
            2.72f + stagger * 2.0f,
            clamped,
        )
        val lengthFactor = MoodWeatherMorphState.lerpFloat(0.55f, 1.0f, presence) * rainShorten
        dropOriginX[index] = originX
        dropOriginY[index] = originY + rainFallShift + stagger
        dropLength[index] = baseLength * lengthFactor
        dropOpacity[index] = presence * fadeOut
    }

    fun toImmutable(): MoodWeatherMorphState {
        return MoodWeatherMorphState(
            level = level,
            cloudCenterX = cloudCenterX,
            cloudCenterY = cloudCenterY,
            cloudScale = cloudScale,
            cloudAlpha = cloudAlpha,
            sunCenterX = sunCenterX,
            sunCenterY = sunCenterY,
            sunRadius = sunRadius,
            sunAlpha = sunAlpha,
            sunRotationDegrees = sunRotationDegrees,
            rayInnerRadius = rayInnerRadius,
            rayLength = rayLength,
            rayStrokeRatio = rayStrokeRatio,
            sunCutoutFillAlpha = sunCutoutFillAlpha,
            sunCutoutStrokeAlpha = sunCutoutStrokeAlpha,
            boltAlpha = boltAlpha,
            boltCenterY = boltCenterY,
            boltScale = boltScale,
            raindrops = listOf(
                MoodWeatherRaindrop(
                    originX = dropOriginX[0],
                    originY = dropOriginY[0],
                    length = dropLength[0],
                    opacity = dropOpacity[0],
                ),
                MoodWeatherRaindrop(
                    originX = dropOriginX[1],
                    originY = dropOriginY[1],
                    length = dropLength[1],
                    opacity = dropOpacity[1],
                ),
                MoodWeatherRaindrop(
                    originX = dropOriginX[2],
                    originY = dropOriginY[2],
                    length = dropLength[2],
                    opacity = dropOpacity[2],
                ),
            ),
        )
    }
}

private class MoodWeatherGlyphDrawCache {
    val morphState = MutableMoodWeatherMorphState()
    val cloudPath = Path()
    val boltPath = Path()
    private var lastSide: Float = -1f
    var cutoutStroke: Stroke = Stroke(width = 1f, join = StrokeJoin.Round)
        private set
    var boltStroke: Stroke = Stroke(width = 1f, join = StrokeJoin.Round)
        private set

    fun ensureStrokes(side: Float) {
        if (side != lastSide) {
            lastSide = side
            cutoutStroke = Stroke(width = side * 0.075f, join = StrokeJoin.Round)
            boltStroke = Stroke(width = side * 0.018f, join = StrokeJoin.Round)
        }
    }
}

private fun interpolateMoodColor(level: Float, palette: List<Color>): Color {
    if (palette.isEmpty()) {
        return Color.Unspecified
    }
    val minLevel = MoodSpectrumScale.minLevel.toFloat()
    val maxLevel = MoodSpectrumScale.maxLevel.toFloat()
    val clamped = level.coerceIn(minLevel, maxLevel)
    val scaled = clamped - minLevel
    val lowerIndex = floor(scaled.toDouble()).toInt().coerceIn(0, palette.lastIndex)
    val upperIndex = (lowerIndex + 1).coerceAtMost(palette.lastIndex)
    val fraction = scaled - lowerIndex.toFloat()
    return lerpColor(palette[lowerIndex], palette[upperIndex], fraction)
}

private fun populateMoodCloudPath(
    path: Path,
    centerX: Float,
    centerY: Float,
    scale: Float,
) {
    val nativePath = path.asAndroidPath()
    nativePath.rewind()
    nativePath.moveTo(centerX - 0.22f * scale, centerY + 0.20f * scale)
    val leftRadius = 0.145f * scale
    val leftLobeCenterX = centerX - 0.22f * scale
    val leftLobeCenterY = centerY + 0.055f * scale
    nativePath.arcTo(
        leftLobeCenterX - leftRadius,
        leftLobeCenterY - leftRadius,
        leftLobeCenterX + leftRadius,
        leftLobeCenterY + leftRadius,
        90f,
        169.0468f,
        false,
    )
    val topRadius = 0.215f * scale
    val topLobeCenterX = centerX - 0.035f * scale
    val topLobeCenterY = centerY - 0.055f * scale
    nativePath.arcTo(
        topLobeCenterX - topRadius,
        topLobeCenterY - topRadius,
        topLobeCenterX + topRadius,
        topLobeCenterY + topRadius,
        188.6562f,
        158.0226f,
        false,
    )
    val rightRadius = 0.155f * scale
    val rightLobeCenterX = centerX + 0.215f * scale
    val rightLobeCenterY = centerY + 0.045f * scale
    nativePath.arcTo(
        rightLobeCenterX - rightRadius,
        rightLobeCenterY - rightRadius,
        rightLobeCenterX + rightRadius,
        rightLobeCenterY + rightRadius,
        254.7443f,
        195.2557f,
        false,
    )
    nativePath.close()
}

private fun populateLightningBoltPath(
    path: Path,
    centerX: Float,
    centerY: Float,
    scale: Float,
) {
    path.rewind()
    path.moveTo(centerX + 0.016f * scale, centerY - 0.132f * scale)
    path.lineTo(centerX - 0.082f * scale, centerY + 0.014f * scale)
    path.lineTo(centerX - 0.008f * scale, centerY + 0.014f * scale)
    path.lineTo(centerX - 0.052f * scale, centerY + 0.152f * scale)
    path.lineTo(centerX + 0.086f * scale, centerY - 0.022f * scale)
    path.lineTo(centerX + 0.012f * scale, centerY - 0.022f * scale)
    path.close()
}

@Composable
private fun MoodWeatherMorphGlyph(
    levelProvider: () -> Float,
    palette: StableList<Color>,
    monochromeTint: Color?,
    isDark: Boolean,
    modifier: Modifier = Modifier,
    isVisibleProvider: (() -> Boolean)? = null,
) {
    val drawCache = remember { MoodWeatherGlyphDrawCache() }

    Canvas(
        modifier = modifier
            .graphicsLayer {
                val visible = isVisibleProvider?.invoke() ?: true
                compositingStrategy = if (visible && MoodWeatherMorphState.requiresSunCutout(levelProvider())) {
                    CompositingStrategy.Offscreen
                } else {
                    CompositingStrategy.Auto
                }
            }
            .semantics { hideFromAccessibility() },
    ) {
        val side = minOf(size.width, size.height)
        if (side <= 0f) {
            return@Canvas
        }
        drawCache.ensureStrokes(side)
        val originX = (size.width - side) * 0.5f
        val originY = (size.height - side) * 0.5f
        val state = drawCache.morphState
        state.updateFromLevel(levelProvider())
        val primaryColor = monochromeTint ?: interpolateMoodColor(state.level, palette)
        val secondaryFactor = if (monochromeTint != null) 0.88f else if (isDark) 0.74f else 0.68f
        val sunSecondaryFactor = if (monochromeTint != null) 0.92f else 0.84f
        val sunCenterPhase = MoodWeatherMorphState.smoothstep(4.0f, 5.0f, state.level)
        val effectiveSunAlpha = state.sunAlpha * MoodWeatherMorphState.lerpFloat(
            sunSecondaryFactor,
            1.0f,
            sunCenterPhase,
        )

        val needsCloudPath = state.cloudAlpha > 0.005f ||
            (effectiveSunAlpha > 0.005f && state.sunCutoutFillAlpha > 0.005f)
        if (needsCloudPath) {
            populateMoodCloudPath(
                path = drawCache.cloudPath,
                centerX = originX + state.cloudCenterX * side,
                centerY = originY + state.cloudCenterY * side,
                scale = side * state.cloudScale,
            )
        }

        if (effectiveSunAlpha > 0.005f) {
            val sunCenter = Offset(
                x = originX + state.sunCenterX * side,
                y = originY + state.sunCenterY * side,
            )
            val sunColor = primaryColor.copy(alpha = effectiveSunAlpha)
            drawCircle(
                color = sunColor,
                radius = state.sunRadius * side,
                center = sunCenter,
            )
            if (state.rayLength > 0.004f) {
                val innerRadius = state.rayInnerRadius * side
                val outerRadius = (state.rayInnerRadius + state.rayLength) * side
                val rayStrokeWidth = side * state.rayStrokeRatio
                for (index in 0 until 8) {
                    val angleRadians = (index * 45.0 + state.sunRotationDegrees.toDouble()) * PI / 180.0
                    val cosAngle = cos(angleRadians).toFloat()
                    val sinAngle = sin(angleRadians).toFloat()
                    drawLine(
                        color = sunColor,
                        start = Offset(
                            x = sunCenter.x + cosAngle * innerRadius,
                            y = sunCenter.y + sinAngle * innerRadius,
                        ),
                        end = Offset(
                            x = sunCenter.x + cosAngle * outerRadius,
                            y = sunCenter.y + sinAngle * outerRadius,
                        ),
                        strokeWidth = rayStrokeWidth,
                        cap = StrokeCap.Round,
                    )
                }
            }

            if (state.sunCutoutFillAlpha > 0.005f) {
                drawPath(
                    path = drawCache.cloudPath,
                    color = Color.Black.copy(alpha = state.sunCutoutFillAlpha),
                    blendMode = BlendMode.DstOut,
                )
                drawPath(
                    path = drawCache.cloudPath,
                    color = Color.Black.copy(alpha = state.sunCutoutStrokeAlpha),
                    style = drawCache.cutoutStroke,
                    blendMode = BlendMode.DstOut,
                )
            }
        }

        val dropStrokeWidth = side * 0.068f
        for (dropIndex in 0 until 3) {
            val effectiveAlpha = state.dropOpacity[dropIndex] * secondaryFactor
            if (effectiveAlpha <= 0.005f) {
                continue
            }
            val dropX = state.dropOriginX[dropIndex]
            val dropY = state.dropOriginY[dropIndex]
            val dropLen = state.dropLength[dropIndex]
            drawLine(
                color = primaryColor.copy(alpha = effectiveAlpha),
                start = Offset(
                    x = originX + dropX * side,
                    y = originY + dropY * side,
                ),
                end = Offset(
                    x = originX + (dropX - dropLen * 0.36f) * side,
                    y = originY + (dropY + dropLen) * side,
                ),
                strokeWidth = dropStrokeWidth,
                cap = StrokeCap.Round,
            )
        }

        if (state.boltAlpha > 0.005f) {
            populateLightningBoltPath(
                path = drawCache.boltPath,
                centerX = originX + 0.50f * side,
                centerY = originY + state.boltCenterY * side,
                scale = side * state.boltScale,
            )
            val boltColor = primaryColor.copy(alpha = state.boltAlpha)
            drawPath(path = drawCache.boltPath, color = boltColor)
            drawPath(
                path = drawCache.boltPath,
                color = boltColor,
                style = drawCache.boltStroke,
            )
        }

        if (state.cloudAlpha > 0.005f) {
            drawPath(
                path = drawCache.cloudPath,
                color = primaryColor.copy(alpha = state.cloudAlpha),
            )
        }
    }
}

private fun moodStopIconOpacity(stopProgress: Float, activeProgress: Float?): Float {
    if (activeProgress == null) {
        return 0.88f
    }
    val distance = abs(activeProgress - stopProgress)
    val clearance = ((distance - 0.08f) / 0.14f).coerceIn(0f, 1f)
    return 0.56f * clearance
}

@Composable
private fun WellnessCheckinCard(
    selectedMood: Int?,
    selectedTag: String?,
    note: String,
    isSubmitting: Boolean,
    resetToken: Int,
    isAccessibilityFontScale: Boolean,
    isVisible: Boolean,
    onSelectedMoodChange: (Int?) -> Unit,
    onSelectedTagChange: (String?) -> Unit,
    onNoteChange: (String) -> Unit,
    onClearError: () -> Unit,
    onSubmitCheckin: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val view = LocalView.current
    val density = LocalDensity.current
    val layoutDirection = LocalLayoutDirection.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current

    var draggingMood by remember { mutableStateOf<Int?>(null) }
    var dragProgress by remember { mutableStateOf<Float?>(null) }

    val displayedMood = draggingMood ?: selectedMood
    val isDragging = dragProgress != null
    val targetMorphLevel = dragProgress?.let(MoodSpectrumScale::continuousLevelForProgress)
        ?: selectedMood?.toFloat()

    val morphLevel = remember {
        Animatable((selectedMood ?: MoodSpectrumScale.defaultInitialLevel).toFloat())
    }
    val moodPreviewPresence = remember {
        Animatable(if (selectedMood != null) 1f else 0f)
    }
    var wasMorphActive by remember { mutableStateOf(selectedMood != null) }

    LaunchedEffect(isSubmitting) {
        if (isSubmitting) {
            dragProgress = null
            draggingMood = null
        }
    }

    LaunchedEffect(resetToken) {
        if (resetToken > 0) {
            focusManager.clearFocus()
            draggingMood = null
            dragProgress = null
        }
    }

    LaunchedEffect(targetMorphLevel, isDragging, reduceMotion) {
        if (targetMorphLevel == null) {
            wasMorphActive = false
            moodPreviewPresence.animateTo(
                targetValue = 0f,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
            )
            return@LaunchedEffect
        }

        if (!wasMorphActive) {
            wasMorphActive = true
            morphLevel.snapTo(targetMorphLevel)
            if (isDragging || reduceMotion) {
                moodPreviewPresence.snapTo(1f)
            } else {
                moodPreviewPresence.animateTo(
                    targetValue = 1f,
                    animationSpec = spring(dampingRatio = 0.80f, stiffness = 420f),
                )
            }
            return@LaunchedEffect
        }

        if (isDragging) {
            morphLevel.snapTo(targetMorphLevel)
            if (moodPreviewPresence.value < 1f) {
                moodPreviewPresence.snapTo(1f)
            }
        } else {
            coroutineScope {
                launch {
                    morphLevel.animateTo(
                        targetValue = targetMorphLevel,
                        animationSpec = AppMotion.motionSpec(
                            spring(dampingRatio = 0.82f, stiffness = 270f),
                            reduceMotion,
                        ),
                    )
                }
                if (moodPreviewPresence.value < 1f) {
                    launch {
                        moodPreviewPresence.animateTo(
                            targetValue = 1f,
                            animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                        )
                    }
                }
            }
        }
    }

    val spectrumColors = remember(colors) {
        (MoodSpectrumScale.minLevel..MoodSpectrumScale.maxLevel).map { level ->
            KeBenTheme.moodColor(level, colors)
        }
    }

    val detailsEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val detailsExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }

    val dragScaleState = animateFloatAsState(
        targetValue = if (isDragging && !reduceMotion) 1.08f else 1f,
        animationSpec = AppMotion.motionSpec(
            spring(dampingRatio = 0.82f, stiffness = 520f),
            reduceMotion,
        ),
        label = "moodPreviewDragScale",
    )

    val thumbDragScaleState = animateFloatAsState(
        targetValue = if (isDragging && !reduceMotion) 1.10f else 1f,
        animationSpec = AppMotion.motionSpec(
            spring(dampingRatio = 0.80f, stiffness = 620f),
            reduceMotion,
        ),
        label = "moodThumbDragScale",
    )

    fun commitDraggedMood(level: Int) {
        onClearError()
        dragProgress = null
        draggingMood = null
        onSelectedMoodChange(level)
    }

    fun toggleTappedMood(level: Int) {
        onClearError()
        AppHaptics.selection(view)
        dragProgress = null
        draggingMood = null
        if (selectedMood == level) {
            onSelectedMoodChange(null)
            focusManager.clearFocus()
        } else {
            onSelectedMoodChange(level)
        }
    }

    val moodPreviewGlowModifier = remember(isDark, isHighContrast, spectrumColors, moodPreviewPresence, morphLevel) {
        Modifier.drawWithCache {
            if (isHighContrast || spectrumColors.isEmpty()) {
                return@drawWithCache onDrawBehind {}
            }
            val expandHorizontal = AppLayout.pageHorizontal.toPx()
            val expandTop = 20.dp.toPx()
            val expandBottom = 16.dp.toPx()
            val rectWidth = size.width + expandHorizontal * 2f
            val rectHeight = size.height + expandTop + expandBottom
            if (rectWidth <= 0f || rectHeight <= 0f) {
                return@drawWithCache onDrawBehind {}
            }
            val centerX = size.width * 0.5f
            val centerY = -expandTop + rectHeight * 0.42f
            val glowCenter = Offset(centerX, centerY)
            val radiusX = rectWidth * 0.42f
            val radiusY = rectHeight * 0.42f
            if (radiusX <= 0f || radiusY <= 0f) {
                return@drawWithCache onDrawBehind {}
            }
            val scaleY = radiusY / radiusX
            val peakAlphaBase = if (isDark) 0.16f else 0.11f
            val midAlphaBase = if (isDark) 0.05f else 0.035f
            val glowBrushes = List(spectrumColors.size) { index ->
                val tint = spectrumColors[index]
                Brush.radialGradient(
                    0.0f to tint.copy(alpha = peakAlphaBase),
                    0.55f to tint.copy(alpha = midAlphaBase),
                    1.0f to tint.copy(alpha = 0f),
                    center = glowCenter,
                    radius = radiusX,
                )
            }
            val minLevel = MoodSpectrumScale.minLevel.toFloat()
            val maxLevel = MoodSpectrumScale.maxLevel.toFloat()

            onDrawBehind {
                val presence = moodPreviewPresence.value
                if (presence <= 0.005f) {
                    return@onDrawBehind
                }
                val clampedPresence = presence.coerceIn(0f, 1f)
                val scaled = morphLevel.value.coerceIn(minLevel, maxLevel) - minLevel
                val lowerIndex = floor(scaled.toDouble()).toInt().coerceIn(0, glowBrushes.lastIndex)
                val upperIndex = (lowerIndex + 1).coerceAtMost(glowBrushes.lastIndex)
                val fraction = (scaled - lowerIndex.toFloat()).coerceIn(0f, 1f)

                withTransform({
                    scale(
                        scaleX = 1f,
                        scaleY = scaleY,
                        pivot = glowCenter,
                    )
                }) {
                    if (lowerIndex == upperIndex || fraction <= 0.001f) {
                        drawCircle(
                            brush = glowBrushes[lowerIndex],
                            radius = radiusX,
                            center = glowCenter,
                            alpha = clampedPresence,
                        )
                    } else if (fraction >= 0.999f) {
                        drawCircle(
                            brush = glowBrushes[upperIndex],
                            radius = radiusX,
                            center = glowCenter,
                            alpha = clampedPresence,
                        )
                    } else {
                        drawCircle(
                            brush = glowBrushes[lowerIndex],
                            radius = radiusX,
                            center = glowCenter,
                            alpha = (1f - fraction) * clampedPresence,
                        )
                        drawCircle(
                            brush = glowBrushes[upperIndex],
                            radius = radiusX,
                            center = glowCenter,
                            alpha = fraction * clampedPresence,
                        )
                    }
                }
            }
        }
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ReactionShield(
                kind = ReactionShieldKind.Mood(displayedMood),
                size = if (density.fontScale >= COMPACT_SHIELD_FONT_SCALE_THRESHOLD) 44.dp else 50.dp,
                isVisible = isVisible,
            )
            Text(
                text = "Hôm nay bạn thế nào?",
                style = typography.title3,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .then(moodPreviewGlowModifier)
                .padding(top = 12.dp, bottom = 8.dp),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics { hideFromAccessibility() },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(56.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.graphicsLayer {
                                val idleAlpha = (1f - moodPreviewPresence.value).coerceIn(0f, 1f)
                                val idleScale = 0.88f + 0.12f * idleAlpha
                                alpha = idleAlpha
                                scaleX = idleScale
                                scaleY = idleScale
                            },
                        ) {
                            spectrumColors.forEach { dotColor ->
                                Box(
                                    modifier = Modifier
                                        .size(9.dp)
                                        .background(dotColor, CircleShape),
                                )
                            }
                        }

                        val stableSpectrumColors = remember(spectrumColors) {
                            StableList(spectrumColors)
                        }
                        MoodWeatherMorphGlyph(
                            levelProvider = { morphLevel.value },
                            palette = stableSpectrumColors,
                            monochromeTint = null,
                            isDark = isDark,
                            isVisibleProvider = { moodPreviewPresence.value > 0.005f },
                            modifier = Modifier
                                .size(56.dp)
                                .graphicsLayer {
                                    val presence = moodPreviewPresence.value
                                    val combinedScale = (0.76f + 0.24f * presence) * dragScaleState.value
                                    alpha = presence
                                    scaleX = combinedScale
                                    scaleY = combinedScale
                                },
                        )
                    }

                    Box(
                        modifier = Modifier.fillMaxWidth(),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = KeBenTheme.moodLabel(MoodSpectrumScale.defaultInitialLevel),
                            style = typography.title2,
                            modifier = Modifier
                                .alpha(0f)
                                .semantics { hideFromAccessibility() },
                        )

                        AnimatedContent(
                            targetState = displayedMood,
                            transitionSpec = {
                                val nextLevel = targetState
                                val previousLevel = initialState
                                if (reduceMotion) {
                                    EnterTransition.None togetherWith ExitTransition.None
                                } else if (nextLevel != null && previousLevel != null) {
                                    val slideDistancePx = with(density) { 10.dp.roundToPx() }
                                    val direction = if (nextLevel > previousLevel) 1 else -1
                                    (
                                        fadeIn(tween(200)) +
                                            slideInHorizontally(tween(220)) { direction * slideDistancePx } +
                                            scaleIn(tween(220), initialScale = 0.94f)
                                        ) togetherWith (
                                        fadeOut(tween(160)) +
                                            slideOutHorizontally(tween(180)) { -direction * slideDistancePx } +
                                            scaleOut(tween(180), targetScale = 0.94f)
                                        )
                                } else {
                                    fadeIn(tween(180)) togetherWith fadeOut(tween(140))
                                }
                            },
                            contentAlignment = Alignment.Center,
                            label = "moodPreviewTitle",
                        ) { level ->
                            if (level != null) {
                                Text(
                                    text = KeBenTheme.moodLabel(level),
                                    style = typography.title2,
                                    color = KeBenTheme.moodColor(level, colors),
                                    textAlign = TextAlign.Center,
                                )
                            } else {
                                Text(
                                    text = "Chạm hoặc kéo để chọn",
                                    style = typography.detailMedium,
                                    color = colors.textSecondary,
                                    textAlign = TextAlign.Center,
                                )
                            }
                        }
                    }
                }

                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    val stableSpectrumTrackColors = remember(spectrumColors) {
                        StableList(spectrumColors)
                    }
                    MoodSpectrumTrack(
                        selectedMood = selectedMood,
                        isEnabled = !isSubmitting,
                        isDragging = isDragging,
                        isDark = isDark,
                        isHighContrast = isHighContrast,
                        isRtl = layoutDirection == LayoutDirection.Rtl,
                        spectrumColors = stableSpectrumTrackColors,
                        morphLevelProvider = { morphLevel.value },
                        moodPreviewPresenceProvider = { moodPreviewPresence.value },
                        thumbDragScaleProvider = { thumbDragScaleState.value },
                        onDragChanged = { progress, level ->
                            onClearError()
                            dragProgress = progress
                            if (draggingMood != level) {
                                draggingMood = level
                                AppHaptics.selection(view)
                            }
                        },
                        onDragEnded = { level ->
                            commitDraggedMood(level)
                        },
                        onDragCancelled = {
                            dragProgress = null
                            draggingMood = null
                        },
                        onTapLevel = { level ->
                            toggleTappedMood(level)
                        },
                    )

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 4.dp)
                            .semantics { hideFromAccessibility() },
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val minActive = displayedMood == MoodSpectrumScale.minLevel
                        val maxActive = displayedMood == MoodSpectrumScale.maxLevel
                        Text(
                            text = KeBenTheme.moodLabel(MoodSpectrumScale.minLevel),
                            style = if (minActive) typography.captionSemibold else typography.captionMedium,
                            color = if (minActive) {
                                KeBenTheme.moodColor(MoodSpectrumScale.minLevel, colors)
                            } else {
                                colors.textSecondary
                            },
                            maxLines = if (isAccessibilityFontScale) 2 else 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        Spacer(modifier = Modifier.width(8.dp))
                        Text(
                            text = KeBenTheme.moodLabel(MoodSpectrumScale.maxLevel),
                            style = if (maxActive) typography.captionSemibold else typography.captionMedium,
                            color = if (maxActive) {
                                KeBenTheme.moodColor(MoodSpectrumScale.maxLevel, colors)
                            } else {
                                colors.textSecondary
                            },
                            maxLines = if (isAccessibilityFontScale) 2 else 1,
                            overflow = TextOverflow.Ellipsis,
                            textAlign = TextAlign.End,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }

            androidx.compose.animation.AnimatedVisibility(
                visible = selectedMood != null && !isDragging && !isSubmitting,
                enter = if (reduceMotion) EnterTransition.None else fadeIn(tween(160)) + scaleIn(tween(180), initialScale = 0.85f),
                exit = if (reduceMotion) ExitTransition.None else fadeOut(tween(140)) + scaleOut(tween(160), targetScale = 0.85f),
                modifier = Modifier.align(Alignment.TopEnd),
            ) {
                Box(
                    modifier = Modifier
                        .size(AppLayout.minTouchTarget)
                        .clip(CircleShape)
                        .clickable(
                            role = Role.Button,
                            onClick = {
                                onClearError()
                                AppHaptics.selection(view)
                                onSelectedMoodChange(null)
                                focusManager.clearFocus()
                            },
                        )
                        .semantics {
                            contentDescription = "Bỏ chọn cảm xúc"
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .size(28.dp)
                            .background(colors.pillTrackBackground, CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = null,
                            tint = colors.textSecondary,
                            modifier = Modifier.size(14.dp),
                        )
                    }
                }
            }
        }

        AnimatedVisibility(
            visible = selectedMood != null,
            enter = detailsEnter,
            exit = detailsExit,
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Text(
                    text = "Bối cảnh",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                ContextTagSelector(
                    selectedTag = selectedTag,
                    enabled = !isSubmitting,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                    onToggleTag = { label ->
                        AppHaptics.selection(view)
                        onSelectedTagChange(if (selectedTag == label) null else label)
                        onClearError()
                    },
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = "Ghi chú",
                        style = typography.detailSemibold,
                        color = colors.textSecondary,
                    )
                    val noteCount = CaseTextFormat.unicodeScalarCount(note)
                    if (noteCount >= 350) {
                        Text(
                            text = "$noteCount/$MAX_CHECKIN_NOTE_SCALARS",
                            style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                        )
                    }
                }
                AppInputField(
                    value = note,
                    onValueChange = { updated ->
                        onClearError()
                        onNoteChange(CaseTextFormat.truncateUnicodeScalars(updated, MAX_CHECKIN_NOTE_SCALARS))
                    },
                    placeholder = "Ghi chú (tùy chọn)",
                    singleLine = false,
                    minLines = 2,
                    maxLines = 5,
                    enabled = !isSubmitting,
                    modifier = Modifier.fillMaxWidth(),
                )

                ProminentCapsuleButton(
                    text = if (isSubmitting) "Đang lưu…" else "Lưu cảm xúc",
                    onClick = {
                        focusManager.clearFocus()
                        keyboardController?.hide()
                        if (selectedMood != null) {
                            draggingMood = null
                            dragProgress = null
                            onSubmitCheckin()
                        }
                    },
                    enabled = selectedMood != null && !isSubmitting,
                    loading = isSubmitting,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun MoodSpectrumTrack(
    selectedMood: Int?,
    isEnabled: Boolean,
    isDragging: Boolean,
    isDark: Boolean,
    isHighContrast: Boolean,
    isRtl: Boolean,
    spectrumColors: StableList<Color>,
    morphLevelProvider: () -> Float,
    moodPreviewPresenceProvider: () -> Float,
    thumbDragScaleProvider: () -> Float,
    onDragChanged: (progress: Float, level: Int) -> Unit,
    onDragEnded: (level: Int) -> Unit,
    onDragCancelled: () -> Unit,
    onTapLevel: (level: Int) -> Unit,
) {
    val colors = KeBenTheme.colors
    val density = LocalDensity.current
    val trackHeight = 52.dp
    val thumbDiameter = 44.dp
    val stopIconSize = 22.dp
    val horizontalInsetPx = with(density) { ((trackHeight - thumbDiameter) * 0.5f + thumbDiameter * 0.5f).toPx() }
    val stopIconHalfPx = with(density) { (stopIconSize * 0.5f).toPx() }
    val thumbHalfPx = with(density) { (thumbDiameter * 0.5f).toPx() }

    var trackWidthPx by remember { mutableFloatStateOf(0f) }

    val currentOnDragChanged by rememberUpdatedState(onDragChanged)
    val currentOnDragEnded by rememberUpdatedState(onDragEnded)
    val currentOnDragCancelled by rememberUpdatedState(onDragCancelled)
    val currentOnTapLevel by rememberUpdatedState(onTapLevel)
    val currentInsetPx by rememberUpdatedState(horizontalInsetPx)

    val trackGradient = remember(spectrumColors, isDark, isRtl) {
        val alpha = if (isDark) 0.22f else 0.14f
        val tinted = spectrumColors.map { color -> color.copy(alpha = alpha) }
        val directed = if (isRtl) tinted.reversed() else tinted
        Brush.horizontalGradient(colors = directed)
    }

    val thumbIconColor = if (isDark) SELECTED_MOOD_ICON_DARK_INK else Color.White
    val currentMorphLevelProvider = rememberUpdatedState(morphLevelProvider)
    val thumbDrawModifier = remember(isDark, isHighContrast, spectrumColors) {
        Modifier.drawWithCache {
            val strokeWidthPx = (if (isHighContrast) 2.dp else 1.25.dp).toPx()
            val rimStroke = Stroke(width = strokeWidthPx)
            val rimRadius = ((size.minDimension - strokeWidthPx) * 0.5f).coerceAtLeast(0f)
            val rimBrush = Brush.verticalGradient(
                colors = listOf(
                    Color.White.copy(alpha = if (isDark) 0.42f else 0.58f),
                    Color.White.copy(alpha = 0.08f),
                ),
            )
            onDrawBehind {
                val activeTint = interpolateMoodColor(
                    currentMorphLevelProvider.value(),
                    spectrumColors,
                )
                drawCircle(color = activeTint)
                drawCircle(
                    brush = rimBrush,
                    radius = rimRadius,
                    style = rimStroke,
                )
            }
        }
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(trackHeight)
            .onSizeChanged { measuredSize ->
                trackWidthPx = measuredSize.width.toFloat()
            }
            .background(colors.pillTrackBackground, CircleShape)
            .then(
                if (isHighContrast) {
                    Modifier
                } else {
                    Modifier.background(trackGradient, CircleShape)
                },
            )
            .border(
                width = if (isHighContrast) 1.5.dp else 0.75.dp,
                color = if (isHighContrast) colors.inputStroke else colors.cardStroke,
                shape = CircleShape,
            )
            .pointerInput(isEnabled, isRtl) {
                if (!isEnabled) {
                    return@pointerInput
                }
                var lastDragLevel: Int? = null
                detectHorizontalDragGestures(
                    onDragStart = { startOffset ->
                        val width = size.width.toFloat()
                        val progress = MoodSpectrumScale.progressForX(
                            x = startOffset.x,
                            width = width,
                            inset = currentInsetPx,
                            isRtl = isRtl,
                        )
                        val level = MoodSpectrumScale.levelForProgress(progress)
                        lastDragLevel = level
                        currentOnDragChanged(progress, level)
                    },
                    onDragEnd = {
                        val finalLevel = lastDragLevel
                        lastDragLevel = null
                        if (finalLevel != null) {
                            currentOnDragEnded(finalLevel)
                        } else {
                            currentOnDragCancelled()
                        }
                    },
                    onDragCancel = {
                        lastDragLevel = null
                        currentOnDragCancelled()
                    },
                    onHorizontalDrag = { change, _ ->
                        change.consume()
                        val width = size.width.toFloat()
                        val progress = MoodSpectrumScale.progressForX(
                            x = change.position.x,
                            width = width,
                            inset = currentInsetPx,
                            isRtl = isRtl,
                        )
                        val level = MoodSpectrumScale.levelForProgress(progress)
                        lastDragLevel = level
                        currentOnDragChanged(progress, level)
                    },
                )
            },
    ) {
        if (trackWidthPx > 0f) {
            for (level in MoodSpectrumScale.minLevel..MoodSpectrumScale.maxLevel) {
                val stopProgress = MoodSpectrumScale.progressForLevel(level)
                val stopX = MoodSpectrumScale.centerX(
                    progress = stopProgress,
                    width = trackWidthPx,
                    inset = horizontalInsetPx,
                    isRtl = isRtl,
                )
                MoodWeatherMorphGlyph(
                    levelProvider = { level.toFloat() },
                    palette = spectrumColors,
                    monochromeTint = null,
                    isDark = isDark,
                    isVisibleProvider = {
                        val presence = moodPreviewPresenceProvider()
                        val activeProgress = if (presence > 0.01f) {
                            MoodSpectrumScale.progressForContinuousLevel(morphLevelProvider())
                        } else {
                            null
                        }
                        moodStopIconOpacity(stopProgress, activeProgress) > 0.005f
                    },
                    modifier = Modifier
                        .align(AbsoluteAlignment.CenterLeft)
                        .size(stopIconSize)
                        .graphicsLayer {
                            translationX = stopX - stopIconHalfPx
                            val presence = moodPreviewPresenceProvider()
                            val activeProgress = if (presence > 0.01f) {
                                MoodSpectrumScale.progressForContinuousLevel(morphLevelProvider())
                            } else {
                                null
                            }
                            alpha = moodStopIconOpacity(stopProgress, activeProgress)
                        },
                )
            }

            Box(
                modifier = Modifier
                    .align(AbsoluteAlignment.CenterLeft)
                    .size(thumbDiameter)
                    .graphicsLayer {
                        val presence = moodPreviewPresenceProvider()
                        val progress = MoodSpectrumScale.progressForContinuousLevel(morphLevelProvider())
                        val thumbX = MoodSpectrumScale.centerX(
                            progress = progress,
                            width = trackWidthPx,
                            inset = horizontalInsetPx,
                            isRtl = isRtl,
                        )
                        val combinedScale = (0.75f + 0.25f * presence) * thumbDragScaleProvider()
                        translationX = thumbX - thumbHalfPx
                        scaleX = combinedScale
                        scaleY = combinedScale
                        alpha = presence
                        shadowElevation = if (isDragging) 12.dp.toPx() * presence else 6.dp.toPx() * presence
                        shape = CircleShape
                    }
                    .then(thumbDrawModifier),
                contentAlignment = Alignment.Center,
            ) {
                MoodWeatherMorphGlyph(
                    levelProvider = morphLevelProvider,
                    palette = spectrumColors,
                    monochromeTint = thumbIconColor,
                    isDark = isDark,
                    isVisibleProvider = { moodPreviewPresenceProvider() > 0.005f },
                    modifier = Modifier.size(24.dp),
                )
            }
        }

        Row(
            modifier = Modifier
                .fillMaxSize()
                .selectableGroup(),
        ) {
            for (level in MoodSpectrumScale.minLevel..MoodSpectrumScale.maxLevel) {
                val fullLabel = KeBenTheme.moodLabel(level)
                val isSelected = selectedMood == level
                val segmentInteractionSource = remember(level) { MutableInteractionSource() }
                val isSegmentFocused by segmentInteractionSource.collectIsFocusedAsState()
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .padding(2.dp)
                        .clip(CircleShape)
                        .then(
                            if (isSegmentFocused) {
                                Modifier.border(
                                    width = 2.dp,
                                    color = colors.accentText,
                                    shape = CircleShape,
                                )
                            } else {
                                Modifier
                            },
                        )
                        .selectable(
                            selected = isSelected,
                            enabled = isEnabled,
                            interactionSource = segmentInteractionSource,
                            indication = null,
                            role = Role.RadioButton,
                            onClick = { currentOnTapLevel(level) },
                        )
                        .semantics {
                            contentDescription = "$fullLabel, mức $level trên ${MoodSpectrumScale.maxLevel}"
                        },
                )
            }
        }
    }
}

@Composable
private fun ContextTagSelector(
    selectedTag: String?,
    enabled: Boolean,
    isAccessibilityFontScale: Boolean,
    onToggleTag: (String) -> Unit,
) {
    if (isAccessibilityFontScale) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            checkinContextTags.forEach { tag ->
                ContextTagPill(
                    tag = tag,
                    isSelected = selectedTag == tag.label,
                    enabled = enabled,
                    onClick = { onToggleTag(tag.label) },
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    } else {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            checkinContextTagRows.forEach { rowTags ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    rowTags.forEach { tag ->
                        ContextTagPill(
                            tag = tag,
                            isSelected = selectedTag == tag.label,
                            enabled = enabled,
                            onClick = { onToggleTag(tag.label) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    if (rowTags.size == 1) {
                        Spacer(modifier = Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

@Composable
private fun ContextTagPill(
    tag: CheckinContextTag,
    isSelected: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !reduceMotion) 0.96f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "contextTagPressScale",
    )

    val backgroundColor = if (isSelected) {
        colors.accent.copy(alpha = 0.14f)
    } else {
        colors.pillTrackBackground
    }
    val foregroundColor = if (isSelected) colors.accentText else colors.textPrimary

    Row(
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clip(CircleShape)
            .background(backgroundColor, CircleShape)
            .selectable(
                selected = isSelected,
                enabled = enabled,
                role = Role.Checkbox,
                interactionSource = interactionSource,
                indication = null,
                onClick = onClick,
            )
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
    ) {
        when (val graphic = tag.graphic) {
            is ContextTagGraphic.Vector -> {
                Icon(
                    imageVector = graphic.imageVector,
                    contentDescription = null,
                    tint = foregroundColor,
                    modifier = Modifier.size(16.dp),
                )
            }
            is ContextTagGraphic.Drawable -> {
                Icon(
                    painter = painterResource(id = graphic.resId),
                    contentDescription = null,
                    tint = foregroundColor,
                    modifier = Modifier.size(16.dp),
                )
            }
        }
        Text(
            text = tag.label,
            style = typography.detailMedium,
            color = foregroundColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun CheckinResultBanner(
    result: MoodCheckinResult,
    isAccessibilityFontScale: Boolean,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val moodLevel = result.checkin.moodLevel
    val bannerTint = if (result.suggestSupport) colors.statusInfo else colors.statusPositive

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(AppLayout.innerCornerRadius))
            .background(bannerTint.copy(alpha = 0.08f), RoundedCornerShape(AppLayout.innerCornerRadius))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        AnimatedContent(
            targetState = moodLevel,
            transitionSpec = {
                if (reduceMotion) {
                    EnterTransition.None togetherWith ExitTransition.None
                } else {
                    fadeIn(animationSpec = AppMotion.feedbackTween()) togetherWith
                        fadeOut(animationSpec = AppMotion.feedbackTween())
                }
            },
            label = "checkinSavedBannerMood",
        ) { level ->
            Row(
                modifier = Modifier.semantics(mergeDescendants = true) {
                    liveRegion = LiveRegionMode.Polite
                },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    painter = painterResource(id = moodIconRes(level)),
                    contentDescription = null,
                    tint = KeBenTheme.moodColor(level, colors),
                    modifier = Modifier.size(20.dp),
                )
                Text(
                    text = "Đã lưu: ${KeBenTheme.moodLabel(level)}",
                    style = typography.action,
                    color = colors.textPrimary,
                )
            }
        }

        if (result.suggestSupport) {
            Text(
                text = "Bạn muốn trò chuyện với ai?",
                style = typography.detail,
                color = colors.textSecondary,
            )

            SupportActionButtons(
                isAccessibilityFontScale = isAccessibilityFontScale,
                primaryIsCounselor = false,
                counselorLabel = "Nhắn tư vấn viên",
                onOpenCompanion = onOpenCompanion,
                onOpenReport = onOpenReport,
            )
        }
    }
}

@Composable
private fun SupportActionButtons(
    isAccessibilityFontScale: Boolean,
    primaryIsCounselor: Boolean,
    counselorLabel: String,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
) {
    val aiIcon: @Composable () -> Unit = {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_sparkle),
            contentDescription = null,
            modifier = Modifier.size(16.dp),
        )
    }
    val counselorIcon: @Composable () -> Unit = {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_shield),
            contentDescription = null,
            modifier = Modifier.size(16.dp),
        )
    }

    if (isAccessibilityFontScale) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (primaryIsCounselor) {
                ProminentCapsuleButton(
                    text = counselorLabel,
                    onClick = onOpenReport,
                    leadingIcon = counselorIcon,
                    modifier = Modifier.fillMaxWidth(),
                )
                SecondaryCapsuleButton(
                    text = "Trò chuyện AI",
                    onClick = onOpenCompanion,
                    leadingIcon = aiIcon,
                    modifier = Modifier.fillMaxWidth(),
                )
            } else {
                ProminentCapsuleButton(
                    text = "Trò chuyện AI",
                    onClick = onOpenCompanion,
                    leadingIcon = aiIcon,
                    modifier = Modifier.fillMaxWidth(),
                )
                SecondaryCapsuleButton(
                    text = counselorLabel,
                    onClick = onOpenReport,
                    leadingIcon = counselorIcon,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    } else {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (primaryIsCounselor) {
                ProminentCapsuleButton(
                    text = counselorLabel,
                    onClick = onOpenReport,
                    leadingIcon = counselorIcon,
                    modifier = Modifier.weight(1f),
                )
                SecondaryCapsuleButton(
                    text = "Trò chuyện AI",
                    onClick = onOpenCompanion,
                    leadingIcon = aiIcon,
                    modifier = Modifier.weight(1f),
                )
            } else {
                ProminentCapsuleButton(
                    text = "Trò chuyện AI",
                    onClick = onOpenCompanion,
                    leadingIcon = aiIcon,
                    modifier = Modifier.weight(1f),
                )
                SecondaryCapsuleButton(
                    text = counselorLabel,
                    onClick = onOpenReport,
                    leadingIcon = counselorIcon,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun Who5EntrySection(
    latestAssessment: Who5Assessment?,
    latestSuggestsCounselor: Boolean,
    isAccessibilityFontScale: Boolean,
    timeVersion: Int,
    onOpenWho5: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) 0.985f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "who5CardPressScale",
    )

    val latestTint = latestAssessment?.let { assessment ->
        who5ScoreColor(
            score = assessment.totalScore,
            suggestCounselor = latestSuggestsCounselor,
            colors = colors,
        )
    } ?: colors.statusInfo

    val latestDateShort = remember(latestAssessment?.createdAt, timeVersion) {
        latestAssessment?.let { assessment -> WellnessDateFormat.shortDay(assessment.createdAt) }.orEmpty()
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 54.dp)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clip(RoundedCornerShape(12.dp))
            .clickable(
                role = Role.Button,
                onClickLabel = "Mở mục Nhìn lại 2 tuần",
                interactionSource = interactionSource,
                indication = null,
                onClick = onOpenWho5,
            )
            .padding(vertical = 4.dp)
            .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (latestAssessment != null && !isAccessibilityFontScale) {
            Who5RingGauge(
                score = latestAssessment.totalScore,
                suggestCounselor = latestSuggestsCounselor,
                modifier = Modifier.semantics { hideFromAccessibility() },
                size = 46.dp,
            )
        } else {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_heart),
                contentDescription = null,
                tint = colors.statusInfo,
                modifier = Modifier.size(28.dp),
            )
        }

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = "Nhìn lại 2 tuần",
                style = typography.action,
                color = colors.textPrimary,
            )
            if (latestAssessment != null) {
                Text(
                    text = "Gần nhất: ${latestAssessment.totalScore}/25 · $latestDateShort",
                    style = typography.detail.copy(fontFeatureSettings = "tnum"),
                    color = latestTint,
                )
            } else {
                Text(
                    text = "5 câu hỏi ngắn",
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }
        }

        Icon(
            painter = painterResource(id = R.drawable.ic_keben_chevron_right),
            contentDescription = null,
            tint = colors.textSecondary,
            modifier = Modifier.size(16.dp),
        )
    }
}

@Composable
private fun Who5ResultBanner(
    result: Who5Result,
    analysis: Who5AnalysisResult?,
    onOpenCompanionWithWho5: (Who5ChatHandoff) -> Unit,
    onOpenReport: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val resolvedAnalysis = remember(result, analysis) {
        if (analysis != null && analysis.assessmentId == result.assessment.id) {
            analysis
        } else {
            Who5AnalysisFallback.build(result)
        }
    }
    val effectiveSuggestCounselor = resolvedAnalysis.suggestCounselor || result.suggestCounselor
    val tint = who5ScoreColor(
        score = result.assessment.totalScore,
        suggestCounselor = effectiveSuggestCounselor,
        colors = colors,
    )
    val shape = RoundedCornerShape(AppLayout.innerCornerRadius)
    val handoff = remember(result.assessment.id, resolvedAnalysis.chatOpener) {
        Who5ChatHandoff(
            assessmentId = result.assessment.id,
            openerMessage = resolvedAnalysis.chatOpener,
        )
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(tint.copy(alpha = 0.08f), shape)
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(
            modifier = Modifier.semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
            },
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = resolvedAnalysis.headline,
                style = typography.detailSemibold,
                color = colors.textPrimary,
            )
            Text(
                text = resolvedAnalysis.summary,
                style = typography.detail,
                color = colors.textSecondary,
            )
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            ProminentCapsuleButton(
                text = "Trò chuyện với AI",
                onClick = { onOpenCompanionWithWho5(handoff) },
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_sparkle),
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                },
                modifier = Modifier.fillMaxWidth(),
            )
            if (effectiveSuggestCounselor) {
                SecondaryCapsuleButton(
                    text = "Nhắn chuyên viên tham vấn",
                    onClick = onOpenReport,
                    tint = colors.laneOrange,
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_shield),
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                    },
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun LockedWellnessHistoryCard(
    hasSharedPasscode: Boolean,
    canUseBiometrics: Boolean,
    biometricLabel: String,
    isAuthenticating: Boolean,
    onUnlock: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !isAuthenticating && !reduceMotion) 0.985f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "lockedHistoryPressScale",
    )

    val subtitle = when {
        hasSharedPasscode && canUseBiometrics ->
            "Dùng $biometricLabel để xem nhật ký cảm xúc và Nhìn lại 2 tuần"
        hasSharedPasscode ->
            "Nhập mã khóa 4 chữ số để xem nhật ký cảm xúc và Nhìn lại 2 tuần"
        else ->
            "Tạo mã khóa 4 chữ số để bảo vệ lịch sử của bạn"
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 54.dp)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clip(RoundedCornerShape(12.dp))
            .clickable(
                enabled = !isAuthenticating,
                role = Role.Button,
                onClickLabel = subtitle,
                interactionSource = interactionSource,
                indication = null,
                onClick = onUnlock,
            )
            .padding(vertical = 4.dp)
            .semantics(mergeDescendants = true) {
                contentDescription = "Lịch sử, đang khóa. $subtitle"
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (isAuthenticating) {
            Box(
                modifier = Modifier.size(42.dp),
                contentAlignment = Alignment.Center,
            ) {
                CircularProgressIndicator(
                    modifier = Modifier.size(22.dp),
                    color = colors.accentText,
                    strokeWidth = 2.dp,
                )
            }
        } else {
            val badgeShape = RoundedCornerShape(12.dp)
            Box(
                modifier = Modifier
                    .size(42.dp)
                    .clip(badgeShape)
                    .background(colors.accent.copy(alpha = 0.12f), badgeShape),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    painter = painterResource(
                        id = if (hasSharedPasscode && canUseBiometrics) {
                            R.drawable.ic_keben_fingerprint
                        } else {
                            R.drawable.ic_keben_lock
                        },
                    ),
                    contentDescription = null,
                    tint = colors.accentText,
                    modifier = Modifier.size(22.dp),
                )
            }
        }

        Column(
            modifier = Modifier
                .weight(1f)
                .semantics { hideFromAccessibility() },
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = "Lịch sử",
                style = typography.action,
                color = colors.textPrimary,
            )
            Text(
                text = subtitle,
                style = typography.detail,
                color = colors.textSecondary,
            )
        }

        Icon(
            painter = painterResource(id = R.drawable.ic_keben_chevron_right),
            contentDescription = null,
            tint = colors.textSecondary,
            modifier = Modifier.size(16.dp),
        )
    }
}

private fun LazyListScope.unlockedWellnessHistoryItems(
    checkins: List<MoodCheckin>,
    assessments: List<Who5Assessment>,
    trendBuckets: List<MoodTrendDayBucket>,
    selectedTrendDays: Int,
    onSelectTrendDays: (Int) -> Unit,
    suggestedCounselorAssessmentId: String?,
    isLoadingHistory: Boolean,
    historyError: String?,
    isAccessibilityFontScale: Boolean,
    timeVersion: Int,
    onLock: () -> Unit,
    onDismissError: () -> Unit,
    onRetryLoad: () -> Unit,
) {
    item(
        key = "history_header",
        contentType = "history_header",
    ) {
        val colors = KeBenTheme.colors
        val typography = KeBenTheme.typography
        Row(
            modifier = wellnessSectionModifier.padding(top = 24.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Lịch sử",
                style = typography.title3,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )
            Spacer(modifier = Modifier.weight(1f))
            if (isLoadingHistory) {
                CircularProgressIndicator(
                    modifier = Modifier
                        .size(18.dp)
                        .semantics { hideFromAccessibility() },
                    color = colors.accent,
                    strokeWidth = 2.dp,
                )
            }
            SecondaryCapsuleButton(
                text = "Khóa",
                onClick = onLock,
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_lock),
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                },
            )
        }
    }

    if (historyError != null) {
        item(
            key = "history_error",
            contentType = "history_error",
        ) {
            val colors = KeBenTheme.colors
            Column(
                modifier = wellnessSectionModifier.padding(top = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                NoticeBanner(
                    message = historyError,
                    tint = colors.statusCritical,
                    iconRes = R.drawable.ic_keben_warning,
                    onDismiss = onDismissError,
                )

                SecondaryCapsuleButton(
                    text = "Tải lại lịch sử",
                    onClick = onRetryLoad,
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
    } else if (!isLoadingHistory && checkins.isEmpty() && assessments.isEmpty()) {
        item(
            key = "history_empty",
            contentType = "history_empty",
        ) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography
            Text(
                text = "Chưa có ghi chép nào.",
                style = typography.detail,
                color = colors.textSecondary,
                modifier = wellnessSectionModifier.padding(top = 16.dp, bottom = 4.dp),
            )
        }
    }

    if (checkins.isNotEmpty()) {
        item(
            key = "mood_trend_strip",
            contentType = "mood_trend_strip",
        ) {
            val stableTrendBuckets = remember(trendBuckets) { StableList(trendBuckets) }
            MoodTrendStrip(
                buckets = stableTrendBuckets,
                selectedDays = selectedTrendDays,
                onSelectDays = onSelectTrendDays,
                modifier = wellnessSectionModifier.padding(top = 14.dp),
            )
        }

        item(
            key = "checkin_list_header",
            contentType = "checkin_list_header",
        ) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography
            Text(
                text = "Ghi nhận cảm xúc",
                style = typography.captionSemibold,
                color = colors.textSecondary,
                modifier = wellnessSectionModifier
                    .padding(top = 18.dp, bottom = 2.dp)
                    .semantics { heading() },
            )
        }

        val lastCheckinId = checkins.lastOrNull()?.id
        items(
            items = checkins,
            key = { it.id },
            contentType = { "checkin_row" },
        ) { item ->
            val colors = KeBenTheme.colors
            Column(modifier = wellnessSectionModifier) {
                CheckinHistoryRow(
                    item = item,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                    timeVersion = timeVersion,
                )
                if (item.id != lastCheckinId) {
                    HorizontalDivider(
                        color = colors.cardStroke,
                        modifier = Modifier.padding(start = 46.dp),
                    )
                }
            }
        }
    }

    if (assessments.isNotEmpty()) {
        item(
            key = "who5_history_chart",
            contentType = "who5_history_chart",
        ) {
            val stableAssessments = remember(assessments) { StableList(assessments) }
            Who5HistoryChartContent(
                assessments = stableAssessments,
                suggestedCounselorAssessmentId = suggestedCounselorAssessmentId,
                timeVersion = timeVersion,
                modifier = wellnessSectionModifier.padding(top = 16.dp),
            )
        }
    }
}

@Composable
private fun CheckinHistoryRow(
    item: MoodCheckin,
    isAccessibilityFontScale: Boolean,
    timeVersion: Int,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val formattedDate = remember(item.createdAt, timeVersion) {
        WellnessDateFormat.fullDate(item.createdAt)
    }
    val moodLabel = KeBenTheme.moodLabel(item.moodLevel)
    val moodTint = KeBenTheme.moodColor(item.moodLevel, colors)
    val hasNote = !item.note.isNullOrEmpty()
    val badgeShape = RoundedCornerShape(10.dp)

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 11.dp)
            .semantics(mergeDescendants = true) {},
        verticalAlignment = if (hasNote) Alignment.Top else Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(
            modifier = Modifier
                .padding(top = if (hasNote) 1.dp else 0.dp)
                .size(34.dp)
                .clip(badgeShape)
                .background(moodTint.copy(alpha = if (isDark) 0.18f else 0.11f), badgeShape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                painter = painterResource(id = moodIconRes(item.moodLevel)),
                contentDescription = null,
                tint = moodTint,
                modifier = Modifier.size(18.dp),
            )
        }

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            if (isAccessibilityFontScale) {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = moodLabel,
                            style = typography.bodyMedium,
                            color = colors.textPrimary,
                        )
                        val tag = item.contextTag
                        if (!tag.isNullOrEmpty()) {
                            Text(
                                text = "· $tag",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }
                    }
                    Text(
                        text = formattedDate,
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
                    Row(
                        modifier = Modifier.weight(1f),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = moodLabel,
                            style = typography.bodyMedium,
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        val tag = item.contextTag
                        if (!tag.isNullOrEmpty()) {
                            Text(
                                text = "· $tag",
                                style = typography.detail,
                                color = colors.textSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                        }
                    }
                    Text(
                        text = formattedDate,
                        style = typography.caption.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }

            val note = item.note
            if (!note.isNullOrEmpty()) {
                Text(
                    text = note,
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }
        }
    }
}

@DrawableRes
private fun moodIconRes(level: Int): Int = when (level) {
    1 -> R.drawable.ic_keben_cloud_storm
    2 -> R.drawable.ic_keben_cloud_rain
    3 -> R.drawable.ic_keben_cloud
    4 -> R.drawable.ic_keben_cloud_sun
    5 -> R.drawable.ic_keben_sun
    else -> R.drawable.ic_keben_mood_smile
}

private fun resolveWellnessErrorMessage(
    error: Throwable,
    appState: AppState,
): String = when (error) {
    is IOException -> appState.networkErrorMessage(error)
    is ApiError -> error.message
    else -> error.message?.takeIf { text -> text.isNotBlank() }
        ?: WELLNESS_GENERIC_ERROR_MESSAGE
}

private tailrec fun Context.findFragmentActivity(): FragmentActivity? = when (this) {
    is FragmentActivity -> this
    is ContextWrapper -> baseContext.findFragmentActivity()
    else -> null
}

private val ClassroomBookIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "WellnessClassroomBook",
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
            moveTo(5.5f, 4.5f)
            horizontalLineTo(17.5f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 19.5f, 6.5f)
            verticalLineTo(19.5f)
            horizontalLineTo(7f)
            arcTo(2.5f, 2.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 4.5f, 17f)
            verticalLineTo(6.5f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 6.5f, 4.5f)
            moveTo(4.5f, 16.5f)
            horizontalLineTo(19.5f)
            moveTo(8.5f, 8.5f)
            horizontalLineTo(15.5f)
        }
    }.build()
}

private val OnlineWifiIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "WellnessOnlineWifi",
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
            moveTo(3.5f, 9.2f)
            quadTo(12f, 2.8f, 20.5f, 9.2f)
            moveTo(6.8f, 13.1f)
            quadTo(12f, 9.1f, 17.2f, 13.1f)
            moveTo(10f, 16.8f)
            quadTo(12f, 15.2f, 14f, 16.8f)
        }
        path(fill = SolidColor(Color.Black)) {
            moveTo(12f, 19.2f)
            arcTo(1.3f, 1.3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 21.8f)
            arcTo(1.3f, 1.3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 19.2f)
            close()
        }
    }.build()
}

private val DesktopPortalIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "WellnessDesktopPortal",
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
