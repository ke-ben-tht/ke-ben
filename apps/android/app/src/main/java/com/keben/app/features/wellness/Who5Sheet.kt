package com.keben.app.features.wellness

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.os.SystemClock
import android.view.View
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStoreOwner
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
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.Who5AnalysisResult
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.models.Who5Request
import com.keben.app.core.models.Who5Result
import com.keben.app.core.networking.ApiError
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Immutable
private data class Who5ScoreOption(
    val score: Int,
    val label: String,
)

private val who5Questions: List<String> = listOf(
    "Tôi cảm thấy vui vẻ và phấn chấn",
    "Tôi cảm thấy bình tĩnh và thư giãn",
    "Tôi cảm thấy năng động và tràn đầy năng lượng",
    "Tôi thức dậy với cảm giác tươi tỉnh và khỏe khoắn",
    "Cuộc sống hằng ngày của tôi có nhiều điều thú vị",
)

private val who5ScoreOptions: List<Who5ScoreOption> = listOf(
    Who5ScoreOption(score = 5, label = "Luôn luôn"),
    Who5ScoreOption(score = 4, label = "Hầu hết thời gian"),
    Who5ScoreOption(score = 3, label = "Hơn một nửa thời gian"),
    Who5ScoreOption(score = 2, label = "Ít hơn một nửa thời gian"),
    Who5ScoreOption(score = 1, label = "Thỉnh thoảng"),
    Who5ScoreOption(score = 0, label = "Không lúc nào"),
)

private const val WHO5_GENERIC_ERROR_MESSAGE = "Đã có lỗi xảy ra. Vui lòng thử lại."
private const val WHO5_FOCUS_DELAY_MILLIS = 120L
private const val WHO5_STAGE_SCALE_IN_INITIAL = 0.96f
private const val WHO5_STAGE_SCALE_OUT_TARGET = 0.96f
private const val WHO5_DEFAULT_COOLDOWN_SECONDS = 10
private const val WHO5_MAX_COOLDOWN_SECONDS = 3600
private const val WHO5_COOLDOWN_TICK_MS = 250L
private const val WHO5_ANALYZING_POLL_MS = 120L
private const val WHO5_ACCESSIBILITY_FOOTER_FONT_SCALE = 1.5f

private sealed class Who5SheetStage {
    abstract val contentKey: String

    data object Questions : Who5SheetStage() {
        override val contentKey: String = "who5_questions"
    }

    data class Analyzing(
        val result: Who5Result,
    ) : Who5SheetStage() {
        override val contentKey: String = "who5_analyzing_${result.assessment.id}"
    }

    data class Result(
        val result: Who5Result,
        val analysis: Who5AnalysisResult,
    ) : Who5SheetStage() {
        override val contentKey: String = "who5_result_${result.assessment.id}"
    }
}

@Stable
internal class Who5DraftState(initialUserId: String?) {
    val currentIndexState = mutableIntStateOf(0)
    val answersState = mutableStateOf(List<Int?>(who5Questions.size) { null })
    val resultState = mutableStateOf<Who5Result?>(null)
    val analysisResultState = mutableStateOf<Who5AnalysisResult?>(null)
    val analyzingStartedAtElapsedMillisState = mutableLongStateOf(0L)
    val cooldownExpiresAtElapsedMillisState = mutableLongStateOf(0L)
    val errorMessageState = mutableStateOf<String?>(null)
    val initialUserIdState = mutableStateOf(initialUserId)

    fun wipeSensitiveContent() {
        currentIndexState.intValue = 0
        answersState.value = List(who5Questions.size) { null }
        resultState.value = null
        analysisResultState.value = null
        analyzingStartedAtElapsedMillisState.longValue = 0L
        cooldownExpiresAtElapsedMillisState.longValue = 0L
        errorMessageState.value = null
    }
}

@Stable
internal class Who5DraftViewModel : ViewModel() {
    private var boundUserId: String? = null
    private var activeDraftState: Who5DraftState? = null

    fun stateFor(userId: String?): Who5DraftState {
        val existing = activeDraftState
        if (existing != null && boundUserId == userId) {
            return existing
        }
        existing?.wipeSensitiveContent()
        val created = Who5DraftState(initialUserId = userId)
        boundUserId = userId
        activeDraftState = created
        return created
    }

    fun clear() {
        activeDraftState?.wipeSensitiveContent()
        activeDraftState = null
        boundUserId = null
    }

    override fun onCleared() {
        clear()
    }
}

private tailrec fun Context.findWho5Activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findWho5Activity()
    else -> null
}

private tailrec fun Context.findWho5ViewModelStoreOwner(): ViewModelStoreOwner? = when (this) {
    is ViewModelStoreOwner -> this
    is ContextWrapper -> baseContext.findWho5ViewModelStoreOwner()
    else -> null
}

private fun formatWho5CooldownDuration(seconds: Int): String {
    val safeSeconds = seconds.coerceAtLeast(1)
    if (safeSeconds < 60) {
        return "$safeSeconds giây"
    }
    val minutes = safeSeconds / 60
    val remainingSeconds = safeSeconds % 60
    return if (remainingSeconds == 0) {
        "$minutes phút"
    } else {
        "$minutes phút $remainingSeconds giây"
    }
}

private fun formatWho5CooldownButtonSuffix(seconds: Int): String {
    val safeSeconds = seconds.coerceAtLeast(1)
    if (safeSeconds < 60) {
        return "${safeSeconds}s"
    }
    val minutes = safeSeconds / 60
    val remainingSeconds = safeSeconds % 60
    val paddedSeconds = remainingSeconds.toString().padStart(2, '0')
    return "$minutes:$paddedSeconds"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Who5ReflectionSheet(
    appState: AppState,
    onSubmitted: (Who5Result) -> Unit,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onAnalysisCompleted: (Who5Result, Who5AnalysisResult) -> Unit = { _, _ -> },
    onOpenCompanionWithWho5: ((Who5ChatHandoff) -> Unit)? = null,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val density = LocalDensity.current
    val reduceMotion = LocalReduceMotion.current
    val coroutineScope = rememberCoroutineScope()
    val scrollState = rememberScrollState()
    val isAccessibilityFontScale = density.fontScale >= WHO5_ACCESSIBILITY_FOOTER_FONT_SCALE

    val currentOnSubmitted by rememberUpdatedState(onSubmitted)
    val currentOnAnalysisCompleted by rememberUpdatedState(onAnalysisCompleted)
    val currentOnOpenCompanion by rememberUpdatedState(onOpenCompanion)
    val currentOnOpenCompanionWithWho5 by rememberUpdatedState(onOpenCompanionWithWho5)
    val currentOnOpenReport by rememberUpdatedState(onOpenReport)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val session by appState.session.collectAsStateWithLifecycle()
    val passcodeLockEpoch by appState.passcodeLockEpoch.collectAsStateWithLifecycle()
    val draftViewModel = remember(context) {
        context.findWho5ViewModelStoreOwner()?.let { owner ->
            ViewModelProvider(owner)[Who5DraftViewModel::class.java]
        }
    }
    val draftHolder = remember(draftViewModel, session?.userId) {
        draftViewModel?.stateFor(session?.userId) ?: Who5DraftState(initialUserId = session?.userId)
    }

    var currentIndex by draftHolder.currentIndexState
    var questionNavigationNonce by remember { mutableIntStateOf(0) }
    var answers by draftHolder.answersState
    var isSubmitting by remember { mutableStateOf(false) }
    var result by draftHolder.resultState
    var analysisResult by draftHolder.analysisResultState
    var analyzingStartedAtElapsedMillis by draftHolder.analyzingStartedAtElapsedMillisState
    var cooldownExpiresAtElapsedMillis by draftHolder.cooldownExpiresAtElapsedMillisState
    var errorMessage by draftHolder.errorMessageState
    var showsDiscardConfirm by remember { mutableStateOf(false) }
    var initialUserId by draftHolder.initialUserIdState
    var observedLockEpoch by remember { mutableIntStateOf(passcodeLockEpoch) }
    var analyzingStepIndex by remember { mutableIntStateOf(0) }
    var cooldownRemainingSeconds by remember {
        val initialRemaining = if (cooldownExpiresAtElapsedMillis > 0L) {
            ((cooldownExpiresAtElapsedMillis - SystemClock.elapsedRealtime() + 999L) / 1000L)
                .toInt()
                .coerceAtLeast(0)
        } else {
            0
        }
        mutableIntStateOf(initialRemaining)
    }

    val activeResult = result
    val activeAnalysis = analysisResult
    val activeStage: Who5SheetStage = when {
        activeResult == null -> Who5SheetStage.Questions
        activeAnalysis == null -> Who5SheetStage.Analyzing(result = activeResult)
        else -> Who5SheetStage.Result(result = activeResult, analysis = activeAnalysis)
    }

    val answeredCount = answers.count { answer -> answer != null }
    val isComplete = answeredCount == who5Questions.size
    val isLastQuestion = currentIndex == who5Questions.lastIndex
    val currentAnswer = answers[currentIndex]
    val hasUnsavedAnswers = activeStage is Who5SheetStage.Questions && answeredCount > 0
    val firstUnansweredIndex = answers.indexOfFirst { answer -> answer == null }.takeIf { idx -> idx >= 0 }
    val isDismissBlocked = isSubmitting || activeStage is Who5SheetStage.Analyzing

    val isDismissBlockedState = rememberUpdatedState(isDismissBlocked)
    val hasUnsavedAnswersState = rememberUpdatedState(hasUnsavedAnswers)

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )

    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            if (targetValue == SheetValue.Hidden) {
                when {
                    isDismissBlockedState.value -> false
                    hasUnsavedAnswersState.value -> {
                        showsDiscardConfirm = true
                        false
                    }
                    else -> true
                }
            } else {
                true
            }
        },
    )

    LaunchedEffect(currentIndex, activeStage.contentKey) {
        if (reduceMotion) {
            scrollState.scrollTo(0)
        } else {
            scrollState.animateScrollTo(0)
        }
    }

    LaunchedEffect(cooldownExpiresAtElapsedMillis) {
        val expiresAt = cooldownExpiresAtElapsedMillis
        if (expiresAt <= 0L) {
            cooldownRemainingSeconds = 0
            return@LaunchedEffect
        }
        while (true) {
            val remainingMillis = expiresAt - SystemClock.elapsedRealtime()
            if (remainingMillis <= 0L) {
                cooldownRemainingSeconds = 0
                cooldownExpiresAtElapsedMillis = 0L
                break
            }
            cooldownRemainingSeconds = ((remainingMillis + 999L) / 1000L).toInt().coerceAtLeast(1)
            delay(WHO5_COOLDOWN_TICK_MS)
        }
    }

    val analyzingTarget = (activeStage as? Who5SheetStage.Analyzing)?.result
    LaunchedEffect(analyzingTarget?.assessment?.id) {
        val targetResult = analyzingTarget ?: return@LaunchedEffect
        val expectedUserId = appState.currentSession?.userId
        val startedAt = if (analyzingStartedAtElapsedMillis > 0L) {
            analyzingStartedAtElapsedMillis
        } else {
            SystemClock.elapsedRealtime().also { now ->
                analyzingStartedAtElapsedMillis = now
            }
        }
        analyzingStepIndex = Who5AnalysisFallback.analyzingStepIndexForElapsed(
            elapsedMillis = (SystemClock.elapsedRealtime() - startedAt).coerceAtLeast(0L),
        )

        val remoteDeferred = async {
            try {
                appState.authorized { auth ->
                    appState.api.analyzeWho5(
                        assessmentId = targetResult.assessment.id,
                        auth = auth,
                    )
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
                null
            }
        }

        while (true) {
            val elapsedMillis = (SystemClock.elapsedRealtime() - startedAt).coerceAtLeast(0L)
            analyzingStepIndex = Who5AnalysisFallback.analyzingStepIndexForElapsed(elapsedMillis)
            val remainingMillis = WHO5_MIN_ANALYSIS_DURATION_MS - elapsedMillis
            if (remainingMillis <= 0L) {
                break
            }
            delay(minOf(WHO5_ANALYZING_POLL_MS, remainingMillis))
        }

        val remoteAnalysis = remoteDeferred.await()
        val liveSession = appState.currentSession
        if (
            liveSession?.userId != expectedUserId ||
            (liveSession?.role ?: AppState.STUDENT_ROLE) != AppState.STUDENT_ROLE
        ) {
            return@LaunchedEffect
        }

        val resolvedAnalysis = Who5AnalysisFallback.resolveSafe(
            result = targetResult,
            remote = remoteAnalysis,
        )
        AppHaptics.success(view)
        analysisResult = resolvedAnalysis
        currentOnAnalysisCompleted(targetResult, resolvedAnalysis)
    }

    fun clearDraftAndDismiss() {
        draftHolder.wipeSensitiveContent()
        draftViewModel?.clear()
        currentOnDismiss()
    }

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (currentUserId == null || (initialUserId != null && currentUserId != initialUserId)) {
            clearDraftAndDismiss()
        } else if (initialUserId == null) {
            initialUserId = currentUserId
        }
    }

    LaunchedEffect(passcodeLockEpoch) {
        if (passcodeLockEpoch != observedLockEpoch) {
            observedLockEpoch = passcodeLockEpoch
            if (appState.lastLockWasManual.value) {
                clearDraftAndDismiss()
            }
        }
    }

    DisposableEffect(draftViewModel) {
        onDispose {
            val isConfigChange = context.findWho5Activity()?.isChangingConfigurations == true
            if (!isConfigChange) {
                draftHolder.wipeSensitiveContent()
                draftViewModel?.clear()
            }
        }
    }

    fun requestClose() {
        if (isDismissBlocked) {
            return
        }
        if (hasUnsavedAnswers) {
            showsDiscardConfirm = true
        } else {
            clearDraftAndDismiss()
        }
    }

    fun goToQuestion(targetIndex: Int) {
        val clamped = targetIndex.coerceIn(0, who5Questions.lastIndex)
        if (clamped != currentIndex) {
            currentIndex = clamped
            questionNavigationNonce += 1
        }
    }

    fun submitAssessment() {
        val q1 = answers[0] ?: return
        val q2 = answers[1] ?: return
        val q3 = answers[2] ?: return
        val q4 = answers[3] ?: return
        val q5 = answers[4] ?: return
        val activeSession = appState.currentSession
        if (
            isSubmitting ||
            cooldownRemainingSeconds > 0 ||
            (activeSession?.role ?: AppState.STUDENT_ROLE) != AppState.STUDENT_ROLE
        ) {
            return
        }
        val expectedUserId = activeSession?.userId
        isSubmitting = true
        errorMessage = null

        coroutineScope.launch {
            try {
                val submittedResult = appState.authorized { auth ->
                    appState.api.createWho5(
                        input = Who5Request(q1 = q1, q2 = q2, q3 = q3, q4 = q4, q5 = q5),
                        auth = auth,
                    )
                }
                val liveSession = appState.currentSession
                if (
                    liveSession?.userId != expectedUserId ||
                    (liveSession?.role ?: AppState.STUDENT_ROLE) != AppState.STUDENT_ROLE
                ) {
                    return@launch
                }
                AppHaptics.selection(view)
                cooldownExpiresAtElapsedMillis = 0L
                cooldownRemainingSeconds = 0
                analyzingStartedAtElapsedMillis = SystemClock.elapsedRealtime()
                analyzingStepIndex = 0
                analysisResult = null
                result = submittedResult
                currentOnSubmitted(submittedResult)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                val liveSession = appState.currentSession
                if (
                    liveSession?.userId != expectedUserId ||
                    (liveSession?.role ?: AppState.STUDENT_ROLE) != AppState.STUDENT_ROLE
                ) {
                    return@launch
                }
                AppHaptics.error(view)
                if (error is ApiError && error.isRateLimited) {
                    val waitSeconds = (error.retryAfterSeconds ?: WHO5_DEFAULT_COOLDOWN_SECONDS)
                        .coerceIn(1, WHO5_MAX_COOLDOWN_SECONDS)
                    cooldownExpiresAtElapsedMillis = SystemClock.elapsedRealtime() + waitSeconds * 1000L
                    cooldownRemainingSeconds = waitSeconds
                    errorMessage = null
                } else {
                    errorMessage = when (error) {
                        is IOException -> appState.networkErrorMessage(error)
                        is ApiError -> error.message
                        else -> error.message?.takeIf { text -> text.isNotBlank() }
                            ?: WHO5_GENERIC_ERROR_MESSAGE
                    }
                }
            } finally {
                isSubmitting = false
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = { requestClose() },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isDismissBlocked,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(
                color = elevatedColors.textTertiary.copy(alpha = 0.4f),
            )
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isDismissBlocked,
            shouldDismissOnClickOutside = !isDismissBlocked,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography
            val headerTitle = when (activeStage) {
                is Who5SheetStage.Result -> "Phân tích sơ bộ"
                else -> "Nhìn lại 2 tuần"
            }
            val showStickyResultFooter = activeStage is Who5SheetStage.Result && !isAccessibilityFontScale

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal),
                    ),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { requestClose() },
                        enabled = !isDismissBlocked,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Đóng",
                            tint = if (isDismissBlocked) colors.textTertiary.copy(alpha = 0.45f) else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                    Text(
                        text = headerTitle,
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

                HorizontalDivider(color = colors.cardStroke)

                BoxWithConstraints(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false),
                ) {
                    val stageMinHeight = if (constraints.hasBoundedHeight) {
                        (maxHeight - 40.dp).coerceAtLeast(0.dp)
                    } else {
                        0.dp
                    }
                    val needsScrollBottomInset = activeStage is Who5SheetStage.Analyzing ||
                        (activeStage is Who5SheetStage.Result && !showStickyResultFooter)

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .verticalScroll(scrollState)
                            .padding(horizontal = AppLayout.pageHorizontal, vertical = 18.dp)
                            .then(
                                if (needsScrollBottomInset) {
                                    Modifier.windowInsetsPadding(
                                        WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom),
                                    )
                                } else {
                                    Modifier
                                },
                            ),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        AnimatedContent(
                            targetState = activeStage,
                            transitionSpec = {
                                if (reduceMotion) {
                                    EnterTransition.None togetherWith ExitTransition.None
                                } else {
                                    (
                                        fadeIn(animationSpec = AppMotion.feedbackTween()) +
                                            scaleIn(
                                                animationSpec = AppMotion.gentleSpring(),
                                                initialScale = WHO5_STAGE_SCALE_IN_INITIAL,
                                            )
                                        ) togetherWith (
                                        fadeOut(animationSpec = AppMotion.feedbackTween()) +
                                            scaleOut(
                                                animationSpec = AppMotion.feedbackTween(),
                                                targetScale = WHO5_STAGE_SCALE_OUT_TARGET,
                                            )
                                        )
                                }
                            },
                            contentKey = { stage -> stage.contentKey },
                            modifier = Modifier
                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                .fillMaxWidth(),
                            label = "who5StageTransition",
                        ) { stage ->
                            when (stage) {
                                Who5SheetStage.Questions -> {
                                    val stableAnswers = remember(answers) { StableList(answers) }
                                    Who5QuestionStage(
                                        currentIndex = currentIndex,
                                        questionNavigationNonce = questionNavigationNonce,
                                        answers = stableAnswers,
                                        isSubmitting = isSubmitting,
                                        onJumpToQuestion = { target -> goToQuestion(target) },
                                        onSelectScore = { score ->
                                            AppHaptics.selection(view)
                                            answers = answers.toMutableList().apply {
                                                this[currentIndex] = score
                                            }
                                            errorMessage = null
                                        },
                                    )
                                }

                                is Who5SheetStage.Analyzing -> {
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .heightIn(min = stageMinHeight.coerceAtLeast(320.dp)),
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                        verticalArrangement = Arrangement.Center,
                                    ) {
                                        Who5AnalyzingStage(
                                            stepIndex = analyzingStepIndex,
                                        )
                                    }
                                }

                                is Who5SheetStage.Result -> {
                                    Who5AnalysisResultStage(
                                        result = stage.result,
                                        analysis = stage.analysis,
                                        showInlineActions = !showStickyResultFooter,
                                        onOpenCompanion = { handoff ->
                                            draftHolder.wipeSensitiveContent()
                                            draftViewModel?.clear()
                                            val handoffCallback = currentOnOpenCompanionWithWho5
                                            if (handoffCallback != null) {
                                                handoffCallback(handoff)
                                            } else {
                                                currentOnOpenCompanion()
                                            }
                                        },
                                        onOpenReport = {
                                            draftHolder.wipeSensitiveContent()
                                            draftViewModel?.clear()
                                            currentOnOpenReport()
                                        },
                                        onDone = ::clearDraftAndDismiss,
                                    )
                                }
                            }
                        }
                    }
                }

                when (activeStage) {
                    Who5SheetStage.Questions -> {
                        Who5BottomActionBar(
                            currentIndex = currentIndex,
                            isLastQuestion = isLastQuestion,
                            isComplete = isComplete,
                            currentAnswer = currentAnswer,
                            firstUnansweredIndex = firstUnansweredIndex,
                            isSubmitting = isSubmitting,
                            cooldownRemainingSeconds = cooldownRemainingSeconds,
                            errorMessage = errorMessage,
                            onDismissError = { errorMessage = null },
                            onJumpToQuestion = { target -> goToQuestion(target) },
                            onPrevious = { goToQuestion(currentIndex - 1) },
                            onNextOrSubmit = {
                                if (isLastQuestion) {
                                    submitAssessment()
                                } else {
                                    goToQuestion(currentIndex + 1)
                                }
                            },
                        )
                    }

                    is Who5SheetStage.Analyzing -> Unit

                    is Who5SheetStage.Result -> {
                        if (showStickyResultFooter) {
                            val effectiveSuggestCounselor = activeStage.analysis.suggestCounselor ||
                                activeStage.result.suggestCounselor
                            Who5ResultFooterBar(
                                suggestCounselor = effectiveSuggestCounselor,
                                onOpenCompanion = {
                                    val handoff = Who5ChatHandoff(
                                        assessmentId = activeStage.result.assessment.id,
                                        openerMessage = activeStage.analysis.chatOpener,
                                    )
                                    draftHolder.wipeSensitiveContent()
                                    draftViewModel?.clear()
                                    val handoffCallback = currentOnOpenCompanionWithWho5
                                    if (handoffCallback != null) {
                                        handoffCallback(handoff)
                                    } else {
                                        currentOnOpenCompanion()
                                    }
                                },
                                onOpenReport = {
                                    draftHolder.wipeSensitiveContent()
                                    draftViewModel?.clear()
                                    currentOnOpenReport()
                                },
                                onDone = ::clearDraftAndDismiss,
                            )
                        }
                    }
                }
            }

            if (showsDiscardConfirm) {
                AlertDialog(
                    onDismissRequest = { showsDiscardConfirm = false },
                    shape = RoundedCornerShape(AppLayout.cardCornerRadius),
                    containerColor = colors.cardBackground,
                    titleContentColor = colors.textPrimary,
                    textContentColor = colors.textSecondary,
                    title = {
                        Text(
                            text = "Bỏ câu trả lời Nhìn lại 2 tuần?",
                            style = typography.title3,
                            color = colors.textPrimary,
                        )
                    },
                    text = {
                        Text(
                            text = "Các câu bạn đã chọn chưa được lưu lại.",
                            style = typography.subheadline,
                            color = colors.textSecondary,
                        )
                    },
                    confirmButton = {
                        TextButton(
                            onClick = {
                                showsDiscardConfirm = false
                                clearDraftAndDismiss()
                            },
                        ) {
                            Text(
                                text = "Bỏ câu trả lời",
                                style = typography.action,
                                color = colors.statusCritical,
                            )
                        }
                    },
                    dismissButton = {
                        TextButton(onClick = { showsDiscardConfirm = false }) {
                            Text(
                                text = "Tiếp tục làm",
                                style = typography.bodyMedium,
                                color = colors.textSecondary,
                            )
                        }
                    },
                )
            }
        }
    }
}

@Composable
private fun Who5QuestionStage(
    currentIndex: Int,
    questionNavigationNonce: Int,
    answers: StableList<Int?>,
    isSubmitting: Boolean,
    onJumpToQuestion: (Int) -> Unit,
    onSelectScore: (Int) -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val view = LocalView.current

    LaunchedEffect(currentIndex, questionNavigationNonce) {
        if (questionNavigationNonce > 0) {
            announceForWho5Accessibility(
                view = view,
                text = "Câu ${currentIndex + 1}/${who5Questions.size}: ${who5Questions[currentIndex]}",
            )
        }
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                who5Questions.indices.forEach { idx ->
                    val isReached = idx <= currentIndex
                    val isAnswered = answers[idx] != null
                    val canJump = idx <= currentIndex || isAnswered || (idx > 0 && answers[idx - 1] != null)
                    val targetColor = when {
                        idx == currentIndex -> colors.accentText
                        isAnswered -> colors.statusPositive.copy(alpha = 0.65f)
                        isReached -> colors.statusWarning.copy(alpha = 0.55f)
                        else -> colors.pillTrackBackground
                    }
                    val segmentColorState = animateColorAsState(
                        targetValue = targetColor,
                        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                        label = "who5SegmentColor",
                    )
                    val segmentDescription = "Câu ${idx + 1}${if (isAnswered) ", đã trả lời" else ", chưa trả lời"}"

                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .clickable(
                                enabled = canJump && !isSubmitting && idx != currentIndex,
                                role = Role.Tab,
                                onClickLabel = "Chuyển đến câu ${idx + 1}",
                            ) {
                                onJumpToQuestion(idx)
                            }
                            .semantics(mergeDescendants = true) {
                                contentDescription = segmentDescription
                                selected = idx == currentIndex
                            },
                        contentAlignment = Alignment.Center,
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(5.dp)
                                .drawBehind {
                                    val radius = size.height * 0.5f
                                    drawRoundRect(
                                        color = segmentColorState.value,
                                        cornerRadius = CornerRadius(radius, radius),
                                    )
                                },
                        )
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "Trong 2 tuần qua",
                    style = typography.caption,
                    color = colors.textSecondary,
                )
                Spacer(modifier = Modifier.weight(1f))
                Text(
                    text = "Câu ${currentIndex + 1}/${who5Questions.size}",
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.accentText,
                )
            }
        }

        AnimatedContent(
            targetState = currentIndex,
            transitionSpec = {
                if (reduceMotion) {
                    EnterTransition.None togetherWith ExitTransition.None
                } else {
                    fadeIn(animationSpec = AppMotion.feedbackTween()) togetherWith
                        fadeOut(animationSpec = AppMotion.feedbackTween())
                }
            },
            label = "who5QuestionTransition",
        ) { questionIndex ->
            val questionFocusRequester = remember(questionIndex) { FocusRequester() }

            LaunchedEffect(questionIndex, questionNavigationNonce) {
                if (questionNavigationNonce > 0 && questionIndex == currentIndex) {
                    if (!reduceMotion) {
                        delay(WHO5_FOCUS_DELAY_MILLIS)
                    }
                    runCatching { questionFocusRequester.requestFocus() }
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                Text(
                    text = who5Questions[questionIndex],
                    style = typography.title2,
                    color = colors.textPrimary,
                    modifier = Modifier
                        .focusRequester(questionFocusRequester)
                        .focusable()
                        .semantics {
                            heading()
                            liveRegion = LiveRegionMode.Polite
                        },
                )

                Column(modifier = Modifier.fillMaxWidth()) {
                    HorizontalDivider(color = colors.cardStroke)

                    who5ScoreOptions.forEachIndexed { rowIndex, option ->
                        val isSelected = answers[questionIndex] == option.score
                        val rowBackground = if (isSelected) {
                            colors.accent.copy(alpha = 0.08f)
                        } else {
                            Color.Transparent
                        }

                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 54.dp)
                                .clip(RoundedCornerShape(12.dp))
                                .background(rowBackground, RoundedCornerShape(12.dp))
                                .selectable(
                                    selected = isSelected,
                                    enabled = !isSubmitting,
                                    role = Role.RadioButton,
                                    onClick = { onSelectScore(option.score) },
                                )
                                .padding(horizontal = 12.dp, vertical = 14.dp)
                                .semantics(mergeDescendants = true) {
                                    contentDescription = "${option.label}, ${option.score} điểm"
                                },
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 28.dp, minHeight = 28.dp)
                                    .clip(CircleShape)
                                    .background(
                                        if (isSelected) {
                                            colors.prominentAccentFill
                                        } else {
                                            colors.pillTrackBackground
                                        },
                                        CircleShape,
                                    )
                                    .padding(horizontal = 6.dp, vertical = 4.dp)
                                    .semantics { hideFromAccessibility() },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = option.score.toString(),
                                    style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                                    color = if (isSelected) colors.onProminent else colors.textSecondary,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }

                            Text(
                                text = option.label,
                                style = if (isSelected) typography.bodySemibold else typography.body,
                                color = if (isSelected) colors.accentText else colors.textPrimary,
                                modifier = Modifier
                                    .weight(1f)
                                    .semantics { hideFromAccessibility() },
                            )

                            if (isSelected) {
                                Icon(
                                    imageVector = Icons.Rounded.Check,
                                    contentDescription = null,
                                    tint = colors.accentText,
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        }

                        if (rowIndex < who5ScoreOptions.lastIndex) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(start = 54.dp),
                            )
                        }
                    }

                    HorizontalDivider(color = colors.cardStroke)
                }
            }
        }

        Text(
            text = "Kết quả chỉ mang tính tham khảo, không thay thế chẩn đoán y tế.",
            style = typography.caption,
            color = colors.textSecondary,
        )
    }
}

@Composable
private fun Who5BottomActionBar(
    currentIndex: Int,
    isLastQuestion: Boolean,
    isComplete: Boolean,
    currentAnswer: Int?,
    firstUnansweredIndex: Int?,
    isSubmitting: Boolean,
    cooldownRemainingSeconds: Int,
    errorMessage: String?,
    onDismissError: () -> Unit,
    onJumpToQuestion: (Int) -> Unit,
    onPrevious: () -> Unit,
    onNextOrSubmit: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isCooldownBlocked = isLastQuestion && cooldownRemainingSeconds > 0
    val primaryLabel = when {
        isSubmitting -> "Đang lưu…"
        isCooldownBlocked -> "Đợi ${formatWho5CooldownButtonSuffix(cooldownRemainingSeconds)}…"
        isLastQuestion -> "Phân tích kết quả"
        else -> "Tiếp theo"
    }
    val canAdvance = !isSubmitting &&
        !isCooldownBlocked &&
        if (isLastQuestion) isComplete else currentAnswer != null

    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = colors.surfaceBackground,
        contentColor = colors.textPrimary,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom))
                .imePadding(),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            HorizontalDivider(color = colors.cardStroke)

            Column(
                modifier = Modifier
                    .widthIn(max = AppLayout.sheetFormMaxWidth)
                    .fillMaxWidth()
                    .padding(horizontal = AppLayout.pageHorizontal)
                    .padding(top = 12.dp, bottom = 14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (cooldownRemainingSeconds > 0) {
                    NoticeBanner(
                        message = "Vui lòng đợi ${formatWho5CooldownDuration(cooldownRemainingSeconds)} trước khi gửi lại Nhìn lại 2 tuần.",
                        tint = colors.statusWarning,
                        iconRes = R.drawable.ic_keben_clock,
                        modifier = Modifier.semantics {
                            liveRegion = LiveRegionMode.Polite
                        },
                    )
                } else if (!errorMessage.isNullOrBlank()) {
                    NoticeBanner(
                        message = errorMessage,
                        tint = colors.statusCritical,
                        iconRes = R.drawable.ic_keben_warning,
                        onDismiss = onDismissError,
                        modifier = Modifier.semantics {
                            liveRegion = LiveRegionMode.Polite
                        },
                    )
                }

                if (isLastQuestion && !isComplete && firstUnansweredIndex != null) {
                    if (firstUnansweredIndex != currentIndex) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_warning),
                                contentDescription = null,
                                tint = colors.statusWarning,
                                modifier = Modifier.size(16.dp),
                            )
                            Text(
                                text = "Còn thiếu câu ${firstUnansweredIndex + 1}",
                                style = typography.captionMedium,
                                color = colors.statusWarning,
                                modifier = Modifier.weight(1f),
                            )
                            TextButton(
                                onClick = { onJumpToQuestion(firstUnansweredIndex) },
                                enabled = !isSubmitting,
                                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                            ) {
                                Text(
                                    text = "Đến câu ${firstUnansweredIndex + 1}",
                                    style = typography.captionSemibold,
                                    color = colors.accentText,
                                )
                            }
                        }
                    } else {
                        Text(
                            text = "Chọn một câu trả lời ở trên để phân tích kết quả",
                            style = typography.caption,
                            color = colors.textSecondary,
                            textAlign = TextAlign.Center,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (currentIndex > 0) {
                        Surface(
                            onClick = onPrevious,
                            enabled = !isSubmitting,
                            shape = CircleShape,
                            color = colors.pillTrackBackground,
                            contentColor = colors.accentText,
                            border = BorderStroke(1.dp, colors.inputStroke),
                            shadowElevation = 0.dp,
                            tonalElevation = 0.dp,
                            modifier = Modifier
                                .size(50.dp)
                                .semantics {
                                    contentDescription = "Câu trước"
                                },
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Icon(
                                    imageVector = Icons.AutoMirrored.Rounded.KeyboardArrowLeft,
                                    contentDescription = null,
                                    tint = if (isSubmitting) colors.textTertiary else colors.accentText,
                                    modifier = Modifier.size(24.dp),
                                )
                            }
                        }
                    }

                    ProminentCapsuleButton(
                        text = primaryLabel,
                        onClick = onNextOrSubmit,
                        enabled = canAdvance,
                        loading = isSubmitting,
                        trailingIcon = if (!isLastQuestion && !isSubmitting) {
                            {
                                Icon(
                                    imageVector = Icons.AutoMirrored.Rounded.ArrowForward,
                                    contentDescription = null,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        } else {
                            null
                        },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

@Suppress("DEPRECATION")
private fun announceForWho5Accessibility(view: View, text: String) {
    if (text.isNotBlank()) {
        view.announceForAccessibility(text)
    }
}
