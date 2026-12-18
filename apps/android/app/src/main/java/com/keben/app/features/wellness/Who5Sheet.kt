package com.keben.app.features.wellness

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
import androidx.compose.runtime.Immutable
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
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
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.Who5Request
import com.keben.app.core.models.Who5Result
import com.keben.app.core.networking.ApiError
import java.io.IOException
import kotlinx.coroutines.CancellationException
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

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Who5ReflectionSheet(
    appState: AppState,
    onSubmitted: (Who5Result) -> Unit,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val reduceMotion = LocalReduceMotion.current
    val coroutineScope = rememberCoroutineScope()
    val scrollState = rememberScrollState()

    val currentOnSubmitted by rememberUpdatedState(onSubmitted)
    val currentOnOpenCompanion by rememberUpdatedState(onOpenCompanion)
    val currentOnOpenReport by rememberUpdatedState(onOpenReport)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val session by appState.session.collectAsStateWithLifecycle()

    var currentIndex by remember { mutableIntStateOf(0) }
    var questionNavigationNonce by remember { mutableIntStateOf(0) }
    var answers by remember { mutableStateOf(List<Int?>(who5Questions.size) { null }) }
    var isSubmitting by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<Who5Result?>(null) }
    var errorMessage by remember { mutableStateOf<String?>(null) }
    var showsDiscardConfirm by remember { mutableStateOf(false) }
    var initialUserId by remember { mutableStateOf(session?.userId) }

    val answeredCount = answers.count { answer -> answer != null }
    val isComplete = answeredCount == who5Questions.size
    val isLastQuestion = currentIndex == who5Questions.lastIndex
    val currentAnswer = answers[currentIndex]
    val hasUnsavedAnswers = result == null && answeredCount > 0
    val firstUnansweredIndex = answers.indexOfFirst { answer -> answer == null }.takeIf { idx -> idx >= 0 }

    val isSubmittingState = rememberUpdatedState(isSubmitting)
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
                    isSubmittingState.value -> false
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

    LaunchedEffect(currentIndex, result?.assessment?.id) {
        if (reduceMotion) {
            scrollState.scrollTo(0)
        } else {
            scrollState.animateScrollTo(0)
        }
    }

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (currentUserId == null || (initialUserId != null && currentUserId != initialUserId)) {
            currentOnDismiss()
        } else if (initialUserId == null) {
            initialUserId = currentUserId
        }
    }

    fun requestClose() {
        if (isSubmitting) {
            return
        }
        if (hasUnsavedAnswers) {
            showsDiscardConfirm = true
        } else {
            currentOnDismiss()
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
        if (isSubmitting || (activeSession?.role ?: AppState.STUDENT_ROLE) != AppState.STUDENT_ROLE) {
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
                AppHaptics.success(view)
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
                errorMessage = when (error) {
                    is IOException -> appState.networkErrorMessage(error)
                    is ApiError -> error.message
                    else -> error.message?.takeIf { text -> text.isNotBlank() }
                        ?: WHO5_GENERIC_ERROR_MESSAGE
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
        sheetGesturesEnabled = !isSubmitting,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(
                color = elevatedColors.textTertiary.copy(alpha = 0.4f),
            )
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isSubmitting,
            shouldDismissOnClickOutside = !isSubmitting,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography
            val activeResult = result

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
                        enabled = !isSubmitting,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Đóng",
                            tint = if (isSubmitting) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                    Text(
                        text = "Tự nhìn lại WHO-5",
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
                    val resultMinHeight = if (constraints.hasBoundedHeight) {
                        (maxHeight - 40.dp).coerceAtLeast(0.dp)
                    } else {
                        0.dp
                    }

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .verticalScroll(scrollState)
                            .padding(horizontal = AppLayout.pageHorizontal, vertical = 20.dp)
                            .then(
                                if (activeResult != null) {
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
                            targetState = activeResult,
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
                            contentKey = { stageResult -> stageResult?.assessment?.id ?: "who5_questions" },
                            modifier = Modifier
                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                .fillMaxWidth(),
                            label = "who5StageTransition",
                        ) { stageResult ->
                            if (stageResult != null) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .heightIn(min = resultMinHeight),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.Center,
                                ) {
                                    Who5ResultContent(
                                        result = stageResult,
                                        onOpenCompanion = currentOnOpenCompanion,
                                        onOpenReport = currentOnOpenReport,
                                        onDone = currentOnDismiss,
                                    )
                                }
                            } else {
                                Who5QuestionStage(
                                    currentIndex = currentIndex,
                                    questionNavigationNonce = questionNavigationNonce,
                                    answers = answers,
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
                        }
                    }
                }

                if (activeResult == null) {
                    Who5BottomActionBar(
                        currentIndex = currentIndex,
                        isLastQuestion = isLastQuestion,
                        isComplete = isComplete,
                        currentAnswer = currentAnswer,
                        firstUnansweredIndex = firstUnansweredIndex,
                        isSubmitting = isSubmitting,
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
                            text = "Bỏ câu trả lời WHO-5?",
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
                                currentOnDismiss()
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
    answers: List<Int?>,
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
                    val segmentColor by animateColorAsState(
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
                                .clip(CircleShape)
                                .background(segmentColor, CircleShape),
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
            text = "Kết quả chỉ mang tính tham khảo, không thay thế chẩn đoán chuyên môn.",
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
    errorMessage: String?,
    onDismissError: () -> Unit,
    onJumpToQuestion: (Int) -> Unit,
    onPrevious: () -> Unit,
    onNextOrSubmit: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val primaryLabel = when {
        isSubmitting -> "Đang lưu…"
        isLastQuestion -> "Xem kết quả"
        else -> "Tiếp theo"
    }
    val canAdvance = !isSubmitting && if (isLastQuestion) isComplete else currentAnswer != null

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
                if (!errorMessage.isNullOrBlank()) {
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
                            text = "Chọn một câu trả lời ở trên để xem kết quả",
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

@Composable
private fun Who5ResultContent(
    result: Who5Result,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
    onDone: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val resultFocusRequester = remember { FocusRequester() }

    LaunchedEffect(result.assessment.id) {
        if (!reduceMotion) {
            delay(WHO5_FOCUS_DELAY_MILLIS)
        }
        runCatching { resultFocusRequester.requestFocus() }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(22.dp),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp)
                .focusRequester(resultFocusRequester)
                .focusable()
                .semantics(mergeDescendants = true) {
                    heading()
                    liveRegion = LiveRegionMode.Polite
                },
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Who5RingGauge(
                score = result.assessment.totalScore,
                suggestCounselor = result.suggestCounselor,
                size = 128.dp,
            )

            Text(
                text = result.guidanceNote,
                style = typography.body,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
            )

            Text(
                text = "Chỉ mang tính tự nhìn lại, không thay thế chẩn đoán chuyên môn.",
                style = typography.caption,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (result.suggestCounselor) {
                ProminentCapsuleButton(
                    text = "Nhắn tư vấn viên ngay",
                    onClick = onOpenReport,
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_shield),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    modifier = Modifier.fillMaxWidth(),
                )

                SecondaryCapsuleButton(
                    text = "Trò chuyện với AI đồng hành",
                    onClick = onOpenCompanion,
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_sparkle),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    modifier = Modifier.fillMaxWidth(),
                )

                SecondaryCapsuleButton(
                    text = "Hoàn tất",
                    onClick = onDone,
                    modifier = Modifier.fillMaxWidth(),
                )
            } else {
                ProminentCapsuleButton(
                    text = "Hoàn tất",
                    onClick = onDone,
                    modifier = Modifier.fillMaxWidth(),
                )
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
