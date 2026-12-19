package com.keben.app.features.wellness

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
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
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.keben.app.R
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ReactionShield
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.ReactionShieldTone
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StrandsOrb
import com.keben.app.core.design.StrandsOrbConfig
import com.keben.app.core.models.Who5AnalysisResult
import com.keben.app.core.models.Who5Assessment
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.models.Who5Result
import java.util.Locale
import kotlinx.coroutines.delay

internal const val WHO5_MIN_ANALYSIS_DURATION_MS: Long = 10_000L
internal const val WHO5_STEP_TWO_START_MS: Long = 3_300L
internal const val WHO5_STEP_THREE_START_MS: Long = 6_700L
private const val WHO5_RESULT_ACCESSIBILITY_FONT_SCALE: Float = 1.4f
private const val WHO5_RESULT_FOCUS_DELAY_MS: Long = 120L
private const val WHO5_WORD_REVEAL_TARGET_MS: Long = 2_800L
private const val WHO5_WORD_REVEAL_MIN_STEP_MS: Long = 42L
private const val WHO5_WORD_REVEAL_MAX_STEP_MS: Long = 85L
private const val WHO5_SPEAKING_SETTLE_DELAY_MS: Long = 220L
private const val WHO5_DISCLAIMER_TEXT: String =
    "Kết quả chỉ mang tính tham khảo, không thay thế chẩn đoán y tế."

@Immutable
internal data class Who5AnalyzingStepSpec(
    val title: String,
    val detail: String,
    val orbConfig: StrandsOrbConfig,
)

internal val who5AnalyzingSteps: List<Who5AnalyzingStepSpec> = listOf(
    Who5AnalyzingStepSpec(
        title = "Đang thu thập thông tin…",
        detail = "Ghi nhận 5 khía cạnh tinh thần trong hai tuần qua",
        orbConfig = StrandsOrbConfig(
            energy = 0.48f,
            speed = 0.85f,
            flowSpeed = 1.05f,
            waviness = 0.90f,
            spread = 0.86f,
        ),
    ),
    Who5AnalyzingStepSpec(
        title = "Đang xử lý thông tin…",
        detail = "Đối chiếu cảm xúc, giấc ngủ và mức năng lượng",
        orbConfig = StrandsOrbConfig(
            energy = 0.74f,
            speed = 1.15f,
            flowSpeed = 1.50f,
            waviness = 1.12f,
            spread = 1.02f,
        ),
    ),
    Who5AnalyzingStepSpec(
        title = "Đang phân tích…",
        detail = "Hoàn thiện nhận xét sơ bộ ngắn gọn cho bạn",
        orbConfig = StrandsOrbConfig(
            energy = 0.90f,
            speed = 1.38f,
            flowSpeed = 1.90f,
            waviness = 1.24f,
            spread = 1.12f,
        ),
    ),
)

private val who5FormalDomainNames: List<String> = listOf(
    "tinh thần vui vẻ và thoải mái",
    "cảm giác bình tĩnh và thư giãn",
    "sự năng động và mức năng lượng",
    "cảm giác sảng khoái sau giấc ngủ",
    "sự hứng thú trong ngày",
)

internal val who5CompactBreakdownLabels: List<String> = listOf(
    "Vui vẻ & phấn chấn",
    "Bình tĩnh & thư giãn",
    "Năng động & năng lượng",
    "Thức dậy tươi tỉnh",
    "Điều thú vị hằng ngày",
)

object Who5AnalysisFallback {
    fun build(result: Who5Result): Who5AnalysisResult {
        val assessment = result.assessment
        val scores = intArrayOf(
            assessment.q1,
            assessment.q2,
            assessment.q3,
            assessment.q4,
            assessment.q5,
        )
        var minIndex = 0
        var maxIndex = 0
        for (index in 1 until scores.size) {
            if (scores[index] < scores[minIndex]) {
                minIndex = index
            }
            if (scores[index] > scores[maxIndex]) {
                maxIndex = index
            }
        }
        val lowestDomain = who5FormalDomainNames[minIndex]
        val highestDomain = who5FormalDomainNames[maxIndex]
        val resolvedDelta = result.scoreDelta ?: result.previousTotalScore?.let { previous ->
            assessment.totalScore - previous
        }
        val hasPrevious = resolvedDelta != null
        val tone = when {
            result.suggestCounselor -> "supportive"
            assessment.totalScore >= 18 -> "positive"
            else -> "balanced"
        }

        val headline: String
        val summary: String
        val chatOpener: String

        when (tone) {
            "positive" -> {
                if (hasPrevious && resolvedDelta >= 4) {
                    headline = "Nhịp tinh thần cải thiện và duy trì tích cực"
                    summary = "Mức điểm ${assessment.totalScore}/25 tăng $resolvedDelta điểm so với lần trước, ghi nhận sự khởi sắc rõ rệt ở $highestDomain. Tiếp tục duy trì nhịp sinh hoạt ổn định hiện tại sẽ giúp bạn giữ vững nguồn năng lượng tích cực này."
                    chatOpener = "Hai tuần gần đây mình thấy tinh thần khởi sắc hơn trước khá rõ, mình muốn kể thêm một chút."
                } else {
                    headline = "Trạng thái tinh thần và năng lượng duy trì ổn định"
                    summary = "Tổng điểm ${assessment.totalScore}/25 cho thấy bạn đang duy trì sự cân bằng tốt trong hai tuần qua, nổi bật ở $highestDomain. Những thói quen lành mạnh hiện tại đang tạo nền tảng vững vàng cho nhịp học tập và nghỉ ngơi của bạn."
                    chatOpener = "Hai tuần nay tâm trạng mình khá ổn, mình muốn chia sẻ thêm vài điều giúp mình giữ nhịp này."
                }
            }

            "balanced" -> {
                if (hasPrevious && resolvedDelta >= 4) {
                    headline = "Mức độ thoải mái và năng lượng đang dần phục hồi"
                    summary = "Kết quả ${assessment.totalScore}/25 tăng $resolvedDelta điểm so với lần trước, cho thấy trạng thái tinh thần đã nhẹ nhàng hơn dù $lowestDomain vẫn cần thêm chú ý. Duy trì nhịp nghỉ ngơi điều độ sẽ giúp quá trình phục hồi này bền vững hơn."
                    chatOpener = "Dạo này mình thấy tinh thần đỡ hơn trước rồi, nhưng vẫn muốn trò chuyện thêm một chút cho nhẹ đầu."
                } else {
                    headline = "Nhịp tinh thần ở mức cân bằng và cần thêm hồi phục"
                    summary = "Tổng điểm ${assessment.totalScore}/25 phản ánh trạng thái tương đối ổn định trong hai tuần qua, song $lowestDomain đang thấp hơn các khía cạnh còn lại. Dành thêm khoảng lặng để nghỉ ngơi và điều chỉnh nhịp học tập sẽ giúp bạn thấy dễ chịu hơn."
                    chatOpener = "Hai tuần nay mình nhìn chung tạm ổn nhưng vẫn có vài lúc thấy hơi đuối, mình muốn tâm sự một chút."
                }
            }

            else -> {
                if (result.deteriorated && hasPrevious && resolvedDelta < 0) {
                    headline = "Mức năng lượng giảm đáng kể so với lần ghi nhận trước"
                    summary = "Tổng điểm ${assessment.totalScore}/25 giảm ${-resolvedDelta} điểm so với lần trước, tập trung rõ nhất ở $lowestDomain. Bạn có thể chia sẻ thêm cùng trợ lý AI hoặc trao đổi với chuyên viên tham vấn của trường khi cảm thấy sẵn sàng."
                    chatOpener = "Gần đây tinh thần mình tụt xuống khá nhanh so với trước, mình muốn gỡ rối một vài áp lực đang gặp."
                } else {
                    headline = "Mức năng lượng hai tuần qua đang ở ngưỡng cần quan tâm"
                    summary = "Kết quả ${assessment.totalScore}/25 cho thấy cảm giác thoải mái đang suy giảm, đáng chú ý nhất là ở $lowestDomain. Khi thấy phù hợp, bạn có thể trò chuyện thêm với trợ lý AI hoặc liên hệ chuyên viên tham vấn của trường để được lắng nghe."
                    chatOpener = "Hai tuần vừa rồi mình thấy khá mệt và ít năng lượng, mình muốn tâm sự một chút cho nhẹ lòng."
                }
            }
        }

        return Who5AnalysisResult(
            assessmentId = assessment.id,
            source = "fallback",
            tone = tone,
            headline = headline,
            summary = summary,
            chatOpener = chatOpener,
            suggestCounselor = result.suggestCounselor,
            previousTotalScore = result.previousTotalScore,
            previousCreatedAt = result.previousCreatedAt?.takeIf { text -> text.isNotBlank() },
            scoreDelta = resolvedDelta,
        )
    }

    fun resolveSafe(
        result: Who5Result,
        remote: Who5AnalysisResult?,
    ): Who5AnalysisResult {
        val local = build(result)
        if (remote == null) {
            return local
        }
        val cleanHeadline = remote.headline.trim().ifEmpty { local.headline }
        val cleanSummary = remote.summary.trim().ifEmpty { local.summary }
        val cleanOpener = remote.chatOpener.trim().ifEmpty { local.chatOpener }
        val cleanTone = when (remote.tone.trim().lowercase(Locale.ROOT)) {
            "positive", "balanced", "supportive" -> remote.tone.trim().lowercase(Locale.ROOT)
            else -> local.tone
        }
        return Who5AnalysisResult(
            assessmentId = remote.assessmentId.trim().ifEmpty { result.assessment.id },
            source = remote.source.trim().ifEmpty { "fallback" },
            tone = cleanTone,
            headline = cleanHeadline,
            summary = cleanSummary,
            chatOpener = cleanOpener,
            suggestCounselor = remote.suggestCounselor || result.suggestCounselor,
            previousTotalScore = remote.previousTotalScore ?: result.previousTotalScore,
            previousCreatedAt = remote.previousCreatedAt?.takeIf { text -> text.isNotBlank() }
                ?: result.previousCreatedAt?.takeIf { text -> text.isNotBlank() },
            scoreDelta = remote.scoreDelta ?: local.scoreDelta,
        )
    }

    fun formatDeltaLabel(
        scoreDelta: Int?,
        previousCreatedAt: String?,
    ): String? {
        if (scoreDelta == null) {
            return null
        }
        val shortDate = previousCreatedAt
            ?.takeIf { text -> text.isNotBlank() }
            ?.let { raw -> WellnessDateFormat.shortDay(raw) }
            ?.takeIf { text -> text.isNotBlank() }
        val referenceSuffix = if (shortDate != null) {
            "so với $shortDate"
        } else {
            "so với lần trước"
        }
        return when {
            scoreDelta > 0 -> "+$scoreDelta điểm $referenceSuffix"
            scoreDelta < 0 -> "$scoreDelta điểm $referenceSuffix"
            else -> "Không đổi $referenceSuffix"
        }
    }

    fun analyzingStepIndexForElapsed(elapsedMillis: Long): Int = when {
        elapsedMillis >= WHO5_STEP_THREE_START_MS -> 2
        elapsedMillis >= WHO5_STEP_TWO_START_MS -> 1
        else -> 0
    }
}

@Composable
internal fun Who5AnalyzingStage(
    stepIndex: Int,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val reduceMotion = LocalReduceMotion.current

    val clampedStepIndex = stepIndex.coerceIn(0, who5AnalyzingSteps.lastIndex)
    val activeStep = who5AnalyzingSteps[clampedStepIndex]

    val auraInnerColor = if (isDark) {
        Color(0xFF3B82F6).copy(alpha = 0.24f)
    } else {
        Color(0xFF6D4AFF).copy(alpha = 0.14f)
    }
    val auraMidColor = if (isDark) {
        Color(0xFF8B6CFF).copy(alpha = 0.10f)
    } else {
        Color(0xFF22B8CF).copy(alpha = 0.08f)
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 18.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Box(
            modifier = Modifier
                .size(224.dp)
                .drawWithCache {
                    val center = Offset(size.width * 0.5f, size.height * 0.5f)
                    val radius = size.minDimension * 0.5f
                    val auraBrush = Brush.radialGradient(
                        0.0f to auraInnerColor,
                        0.56f to auraMidColor,
                        1.0f to Color.Transparent,
                        center = center,
                        radius = radius,
                    )
                    onDrawBehind {
                        drawCircle(
                            brush = auraBrush,
                            radius = radius,
                            center = center,
                        )
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            StrandsOrb(
                size = 200.dp,
                config = activeStep.orbConfig,
                pulseTrigger = clampedStepIndex,
            )
        }

        AnimatedContent(
            targetState = clampedStepIndex,
            transitionSpec = {
                if (reduceMotion) {
                    EnterTransition.None togetherWith ExitTransition.None
                } else {
                    fadeIn(animationSpec = AppMotion.feedbackTween()) togetherWith
                        fadeOut(animationSpec = AppMotion.feedbackTween())
                }
            },
            label = "who5AnalyzingStepCopy",
        ) { displayedStepIndex ->
            val step = who5AnalyzingSteps[displayedStepIndex]
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp)
                    .semantics(mergeDescendants = true) {
                        liveRegion = LiveRegionMode.Polite
                    },
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = step.title,
                    style = typography.title3,
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                )
                Text(
                    text = step.detail,
                    style = typography.detail,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
            }
        }

        Row(
            horizontalArrangement = Arrangement.spacedBy(7.dp),
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.semantics { hideFromAccessibility() },
        ) {
            who5AnalyzingSteps.indices.forEach { dotIndex ->
                val isActive = dotIndex == clampedStepIndex
                val isCompleted = dotIndex < clampedStepIndex
                val dotWidth by animateDpAsState(
                    targetValue = if (isActive) 24.dp else 6.dp,
                    animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                    label = "who5AnalyzingDotWidth",
                )
                val dotColor by animateColorAsState(
                    targetValue = when {
                        isActive -> colors.accentText
                        isCompleted -> colors.accentText.copy(alpha = 0.45f)
                        else -> colors.pillTrackBackground
                    },
                    animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                    label = "who5AnalyzingDotColor",
                )
                Box(
                    modifier = Modifier
                        .size(width = dotWidth, height = 6.dp)
                        .clip(CircleShape)
                        .background(dotColor, CircleShape),
                )
            }
        }
    }
}

@Composable
internal fun Who5AnalysisResultStage(
    result: Who5Result,
    analysis: Who5AnalysisResult,
    showInlineActions: Boolean,
    onOpenCompanion: (Who5ChatHandoff) -> Unit,
    onOpenReport: () -> Unit,
    onDone: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val view = LocalView.current
    val isCompactAccessibilityScale = density.fontScale >= WHO5_RESULT_ACCESSIBILITY_FONT_SCALE

    val effectiveSuggestCounselor = analysis.suggestCounselor || result.suggestCounselor
    val shieldTone = remember(analysis.tone) { ReactionShieldTone.fromRaw(analysis.tone) }
    val toneAccent = who5ScoreColor(
        score = result.assessment.totalScore,
        suggestCounselor = effectiveSuggestCounselor,
        colors = colors,
    )
    val percentage = (result.assessment.totalScore * 4).coerceIn(0, 100)
    val deltaLabel = remember(analysis.scoreDelta, analysis.previousCreatedAt, result.scoreDelta, result.previousCreatedAt) {
        Who5AnalysisFallback.formatDeltaLabel(
            scoreDelta = analysis.scoreDelta ?: result.scoreDelta,
            previousCreatedAt = analysis.previousCreatedAt ?: result.previousCreatedAt,
        )
    }

    val summaryWords = remember(analysis.summary) {
        analysis.summary
            .trim()
            .split(Regex("\\s+"))
            .filter { token -> token.isNotEmpty() }
    }

    var revealedWordCount by remember(analysis.assessmentId, analysis.summary, reduceMotion) {
        mutableIntStateOf(if (reduceMotion) summaryWords.size else 0)
    }
    var isSpeaking by remember(analysis.assessmentId, analysis.summary, reduceMotion) {
        mutableStateOf(!reduceMotion && summaryWords.isNotEmpty())
    }
    var isBreakdownExpanded by remember(analysis.assessmentId) { mutableStateOf(false) }

    val resultFocusRequester = remember { FocusRequester() }

    LaunchedEffect(analysis.assessmentId) {
        if (!reduceMotion) {
            delay(WHO5_RESULT_FOCUS_DELAY_MS)
        }
        runCatching { resultFocusRequester.requestFocus() }
    }

    LaunchedEffect(analysis.assessmentId, analysis.summary, reduceMotion) {
        if (reduceMotion || summaryWords.isEmpty()) {
            revealedWordCount = summaryWords.size
            isSpeaking = false
            return@LaunchedEffect
        }
        revealedWordCount = 0
        isSpeaking = true
        val stepDelayMillis = (WHO5_WORD_REVEAL_TARGET_MS / summaryWords.size.toLong())
            .coerceIn(WHO5_WORD_REVEAL_MIN_STEP_MS, WHO5_WORD_REVEAL_MAX_STEP_MS)
        for (index in 1..summaryWords.size) {
            delay(stepDelayMillis)
            if (revealedWordCount >= summaryWords.size) {
                break
            }
            revealedWordCount = index
        }
        delay(WHO5_SPEAKING_SETTLE_DELAY_MS)
        isSpeaking = false
    }

    fun revealAllSummaryImmediately() {
        if (revealedWordCount < summaryWords.size || isSpeaking) {
            revealedWordCount = summaryWords.size
            isSpeaking = false
        }
    }

    val chevronRotation by animateFloatAsState(
        targetValue = if (isBreakdownExpanded) 180f else 0f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "who5BreakdownChevronRotation",
    )

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 4.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Who5ResultTopBar(
            assessment = result.assessment,
            percentage = percentage,
            deltaLabel = deltaLabel,
            suggestCounselor = effectiveSuggestCounselor,
            shieldTone = shieldTone,
            toneAccent = toneAccent,
            isSpeaking = isSpeaking,
            isBreakdownExpanded = isBreakdownExpanded,
            chevronRotation = chevronRotation,
            isCompactAccessibilityScale = isCompactAccessibilityScale,
            onToggleBreakdown = {
                AppHaptics.selection(view)
                isBreakdownExpanded = !isBreakdownExpanded
            },
        )

        Who5SpeechCard(
            headline = analysis.headline,
            summary = analysis.summary,
            summaryWords = summaryWords,
            revealedWordCount = revealedWordCount,
            assessment = result.assessment,
            isBreakdownExpanded = isBreakdownExpanded,
            reduceMotion = reduceMotion,
            focusRequester = resultFocusRequester,
            onTapSpeech = ::revealAllSummaryImmediately,
        )

        if (showInlineActions) {
            Spacer(modifier = Modifier.height(4.dp))
            Who5ResultActionsColumn(
                suggestCounselor = effectiveSuggestCounselor,
                onOpenCompanion = {
                    onOpenCompanion(
                        Who5ChatHandoff(
                            assessmentId = result.assessment.id,
                            openerMessage = analysis.chatOpener,
                        ),
                    )
                },
                onOpenReport = onOpenReport,
                onDone = onDone,
            )
        }
    }
}

@Composable
private fun Who5ResultTopBar(
    assessment: Who5Assessment,
    percentage: Int,
    deltaLabel: String?,
    suggestCounselor: Boolean,
    shieldTone: ReactionShieldTone,
    toneAccent: Color,
    isSpeaking: Boolean,
    isBreakdownExpanded: Boolean,
    chevronRotation: Float,
    isCompactAccessibilityScale: Boolean,
    onToggleBreakdown: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    val shieldNode: @Composable () -> Unit = {
        Box(
            modifier = Modifier
                .size(56.dp)
                .drawWithCache {
                    val center = Offset(size.width * 0.5f, size.height * 0.5f)
                    val radius = size.minDimension * 0.52f
                    val haloBrush = Brush.radialGradient(
                        0.0f to toneAccent.copy(alpha = 0.22f),
                        1.0f to Color.Transparent,
                        center = center,
                        radius = radius,
                    )
                    onDrawBehind {
                        drawCircle(
                            brush = haloBrush,
                            radius = radius,
                            center = center,
                        )
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            ReactionShield(
                kind = ReactionShieldKind.Speak(
                    tone = shieldTone,
                    isSpeaking = isSpeaking,
                ),
                size = 54.dp,
            )
        }
    }

    val scoreMetaNode: @Composable (Modifier) -> Unit = { metaModifier ->
        Column(
            modifier = metaModifier,
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "${assessment.totalScore}/25 điểm",
                    style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = "· $percentage%",
                    style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    maxLines = 1,
                    softWrap = false,
                )
            }
            if (!deltaLabel.isNullOrBlank()) {
                Box(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(colors.pillTrackBackground, CircleShape)
                        .border(1.dp, colors.cardStroke, CircleShape)
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = deltaLabel,
                        style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }

    val breakdownToggleNode: @Composable () -> Unit = {
        Box(
            modifier = Modifier
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .clickable(
                    role = Role.Button,
                    onClickLabel = if (isBreakdownExpanded) "Ẩn chi tiết 5 câu" else "Xem chi tiết 5 câu",
                    onClick = onToggleBreakdown,
                )
                .semantics(mergeDescendants = true) {
                    stateDescription = if (isBreakdownExpanded) "Đang mở" else "Đang đóng"
                },
            contentAlignment = Alignment.Center,
        ) {
            Row(
                modifier = Modifier
                    .clip(CircleShape)
                    .background(colors.pillTrackBackground, CircleShape)
                    .border(1.dp, colors.cardStroke, CircleShape)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(
                    text = "5 câu",
                    style = typography.captionSemibold,
                    color = colors.textSecondary,
                    maxLines = 1,
                    softWrap = false,
                )
                Icon(
                    imageVector = Icons.Rounded.KeyboardArrowDown,
                    contentDescription = null,
                    tint = colors.textSecondary,
                    modifier = Modifier
                        .size(16.dp)
                        .graphicsLayer {
                            rotationZ = chevronRotation
                        },
                )
            }
        }
    }

    if (isCompactAccessibilityScale) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                shieldNode()
                Who5RingGauge(
                    score = assessment.totalScore,
                    suggestCounselor = suggestCounselor,
                    size = 42.dp,
                )
                scoreMetaNode(Modifier.weight(1f))
            }
            breakdownToggleNode()
        }
    } else {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            shieldNode()
            Who5RingGauge(
                score = assessment.totalScore,
                suggestCounselor = suggestCounselor,
                size = 42.dp,
            )
            scoreMetaNode(Modifier.weight(1f))
            breakdownToggleNode()
        }
    }
}

@Composable
private fun Who5SpeechCard(
    headline: String,
    summary: String,
    summaryWords: List<String>,
    revealedWordCount: Int,
    assessment: Who5Assessment,
    isBreakdownExpanded: Boolean,
    reduceMotion: Boolean,
    focusRequester: FocusRequester,
    onTapSpeech: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val cardBackground = colors.cardBackground
    val cardBorder = colors.cardStroke
    val tailHeight = 9.dp

    val visibleSummaryColor = colors.textSecondary
    val annotatedSummary = remember(summaryWords, revealedWordCount, visibleSummaryColor) {
        buildAnnotatedString {
            summaryWords.forEachIndexed { index, word ->
                if (index > 0) {
                    append(' ')
                }
                val wordColor = if (index < revealedWordCount) {
                    visibleSummaryColor
                } else {
                    Color.Transparent
                }
                withStyle(SpanStyle(color = wordColor)) {
                    append(word)
                }
            }
        }
    }

    val breakdownEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val breakdownExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .drawWithCache {
                val cornerRadiusPx = AppLayout.cardCornerRadius.toPx()
                val tailHeightPx = tailHeight.toPx()
                val tailHalfBasePx = 8.dp.toPx()
                val tailTipX = 28.dp.toPx().coerceIn(
                    cornerRadiusPx + tailHalfBasePx,
                    (size.width - cornerRadiusPx - tailHalfBasePx).coerceAtLeast(cornerRadiusPx + tailHalfBasePx),
                )
                val strokePx = 1.dp.toPx()
                val inset = strokePx * 0.5f
                val bubbleTop = tailHeightPx + inset
                val bubbleBottom = (size.height - inset).coerceAtLeast(bubbleTop + cornerRadiusPx * 2f)
                val bubbleRight = (size.width - inset).coerceAtLeast(inset + cornerRadiusPx * 2f)
                val diameter = cornerRadiusPx * 2f

                val speechBubblePath = Path().apply {
                    moveTo(inset + cornerRadiusPx, bubbleTop)
                    lineTo(tailTipX - tailHalfBasePx, bubbleTop)
                    lineTo(tailTipX, inset)
                    lineTo(tailTipX + tailHalfBasePx, bubbleTop)
                    lineTo(bubbleRight - cornerRadiusPx, bubbleTop)
                    arcTo(
                        rect = Rect(
                            left = bubbleRight - diameter,
                            top = bubbleTop,
                            right = bubbleRight,
                            bottom = bubbleTop + diameter,
                        ),
                        startAngleDegrees = -90f,
                        sweepAngleDegrees = 90f,
                        forceMoveTo = false,
                    )
                    lineTo(bubbleRight, bubbleBottom - cornerRadiusPx)
                    arcTo(
                        rect = Rect(
                            left = bubbleRight - diameter,
                            top = bubbleBottom - diameter,
                            right = bubbleRight,
                            bottom = bubbleBottom,
                        ),
                        startAngleDegrees = 0f,
                        sweepAngleDegrees = 90f,
                        forceMoveTo = false,
                    )
                    lineTo(inset + cornerRadiusPx, bubbleBottom)
                    arcTo(
                        rect = Rect(
                            left = inset,
                            top = bubbleBottom - diameter,
                            right = inset + diameter,
                            bottom = bubbleBottom,
                        ),
                        startAngleDegrees = 90f,
                        sweepAngleDegrees = 90f,
                        forceMoveTo = false,
                    )
                    lineTo(inset, bubbleTop + cornerRadiusPx)
                    arcTo(
                        rect = Rect(
                            left = inset,
                            top = bubbleTop,
                            right = inset + diameter,
                            bottom = bubbleTop + diameter,
                        ),
                        startAngleDegrees = 180f,
                        sweepAngleDegrees = 90f,
                        forceMoveTo = false,
                    )
                    close()
                }
                val borderStroke = Stroke(
                    width = strokePx,
                    cap = StrokeCap.Round,
                    join = StrokeJoin.Round,
                )
                onDrawBehind {
                    drawPath(
                        path = speechBubblePath,
                        color = cardBackground,
                    )
                    drawPath(
                        path = speechBubblePath,
                        color = cardBorder,
                        style = borderStroke,
                    )
                }
            }
            .clickable(
                enabled = revealedWordCount < summaryWords.size,
                onClickLabel = "Hiển thị toàn bộ nhận xét",
                onClick = onTapSpeech,
            )
            .padding(
                start = 16.dp,
                top = tailHeight + 16.dp,
                end = 16.dp,
                bottom = 16.dp,
            ),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        AnimatedVisibility(
            visible = isBreakdownExpanded,
            enter = breakdownEnter,
            exit = breakdownExit,
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Who5CompactBreakdownBars(assessment = assessment)
                HorizontalDivider(color = colors.cardStroke)
            }
        }

        Text(
            text = headline,
            style = typography.bodySemibold,
            color = colors.textPrimary,
            modifier = Modifier
                .focusRequester(focusRequester)
                .focusable()
                .semantics {
                    heading()
                    liveRegion = LiveRegionMode.Polite
                },
        )

        Text(
            text = annotatedSummary,
            style = typography.subheadline,
            modifier = Modifier
                .fillMaxWidth()
                .clearAndSetSemantics {
                    contentDescription = summary
                },
        )

        Text(
            text = WHO5_DISCLAIMER_TEXT,
            style = typography.caption,
            color = colors.textTertiary,
        )
    }
}

@Composable
private fun Who5CompactBreakdownBars(
    assessment: Who5Assessment,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val scores = remember(assessment) {
        listOf(assessment.q1, assessment.q2, assessment.q3, assessment.q4, assessment.q5)
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        who5CompactBreakdownLabels.forEachIndexed { index, label ->
            val score = scores[index].coerceIn(0, 5)
            val fillRatio = score / 5f
            val barColor = when {
                score <= 1 -> colors.laneOrange
                score >= 4 -> colors.laneGreen
                else -> colors.accentText
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics(mergeDescendants = true) {
                        contentDescription = "$label: $score trên 5 điểm"
                    },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = label,
                    style = typography.captionMedium,
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Box(
                    modifier = Modifier
                        .width(88.dp)
                        .height(6.dp)
                        .drawWithCache {
                            val radius = CornerRadius(size.height * 0.5f, size.height * 0.5f)
                            val trackColor = colors.pillTrackBackground
                            onDrawBehind {
                                drawRoundRect(
                                    color = trackColor,
                                    topLeft = Offset.Zero,
                                    size = size,
                                    cornerRadius = radius,
                                )
                                if (fillRatio > 0f) {
                                    drawRoundRect(
                                        color = barColor,
                                        topLeft = Offset.Zero,
                                        size = Size(size.width * fillRatio, size.height),
                                        cornerRadius = radius,
                                    )
                                }
                            }
                        },
                )
                Text(
                    text = "$score/5",
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                    textAlign = TextAlign.End,
                    maxLines = 1,
                    softWrap = false,
                    modifier = Modifier.width(26.dp),
                )
            }
        }
    }
}

@Composable
internal fun Who5ResultFooterBar(
    suggestCounselor: Boolean,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
    onDone: () -> Unit,
) {
    val colors = KeBenTheme.colors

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
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom)),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            HorizontalDivider(color = colors.cardStroke)

            Who5ResultActionsColumn(
                suggestCounselor = suggestCounselor,
                onOpenCompanion = onOpenCompanion,
                onOpenReport = onOpenReport,
                onDone = onDone,
                modifier = Modifier
                    .widthIn(max = AppLayout.sheetFormMaxWidth)
                    .fillMaxWidth()
                    .padding(horizontal = AppLayout.pageHorizontal)
                    .padding(top = 12.dp, bottom = 14.dp),
            )
        }
    }
}

@Composable
private fun Who5ResultActionsColumn(
    suggestCounselor: Boolean,
    onOpenCompanion: () -> Unit,
    onOpenReport: () -> Unit,
    onDone: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        ProminentCapsuleButton(
            text = "Trò chuyện với AI",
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

        if (suggestCounselor) {
            SecondaryCapsuleButton(
                text = "Nhắn chuyên viên tham vấn",
                onClick = onOpenReport,
                tint = colors.laneOrange,
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_shield),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
                modifier = Modifier.fillMaxWidth(),
            )
        }

        SecondaryCapsuleButton(
            text = "Hoàn tất",
            onClick = onDone,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}
