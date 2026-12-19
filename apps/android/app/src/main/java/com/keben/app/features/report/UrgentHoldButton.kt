package com.keben.app.features.report

import android.os.SystemClock
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.keben.app.R
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.UrgentHaptics
import kotlin.math.PI
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

enum class HoldButtonPhase {
    IDLE,
    HOLDING,
    DONE,
}

class HoldButtonMotion {
    var phase: HoldButtonPhase = HoldButtonPhase.IDLE
        private set

    var fromProgress: Double = 0.0
        private set

    var toProgress: Double = 0.0
        private set

    var transitionStartMillis: Long = Long.MIN_VALUE
        private set

    var transitionDurationMillis: Long = 0L
        private set

    var usesEaseOut: Boolean = false
        private set

    var pulseStartMillis: Long? = null
        private set

    fun progress(atMillis: Long): Double {
        if (transitionDurationMillis <= 0L) {
            return toProgress.coerceIn(0.0, 1.0)
        }
        val elapsedMillis = (atMillis - transitionStartMillis).toDouble()
        val fraction = (elapsedMillis / transitionDurationMillis.toDouble()).coerceIn(0.0, 1.0)
        val eased = if (usesEaseOut) {
            1.0 - (1.0 - fraction).pow(3.0)
        } else {
            fraction
        }
        return (fromProgress + (toProgress - fromProgress) * eased).coerceIn(0.0, 1.0)
    }

    fun pulseFraction(atMillis: Long): Double? {
        val startMillis = pulseStartMillis ?: return null
        val elapsedMillis = atMillis - startMillis
        if (elapsedMillis < 0L || elapsedMillis >= PULSE_DURATION_MILLIS) {
            return null
        }
        val fraction = (elapsedMillis.toDouble() / PULSE_DURATION_MILLIS.toDouble()).coerceIn(0.0, 1.0)
        return 1.0 - (1.0 - fraction).pow(3.0)
    }

    internal fun pulseFractionOrNegative(atMillis: Long): Float {
        val startMillis = pulseStartMillis ?: return -1f
        val elapsedMillis = atMillis - startMillis
        if (elapsedMillis < 0L || elapsedMillis >= PULSE_DURATION_MILLIS) {
            return -1f
        }
        val fraction = (elapsedMillis.toDouble() / PULSE_DURATION_MILLIS.toDouble()).coerceIn(0.0, 1.0)
        return (1.0 - (1.0 - fraction).pow(3.0)).toFloat()
    }

    fun startHold(
        atMillis: Long,
        holdDurationMillis: Long = DEFAULT_HOLD_DURATION_MILLIS,
    ) {
        val current = progress(atMillis)
        phase = HoldButtonPhase.HOLDING
        fromProgress = current
        toProgress = 1.0
        transitionStartMillis = atMillis
        transitionDurationMillis = holdDurationMillis.coerceAtLeast(0L)
        usesEaseOut = false
        pulseStartMillis = null
    }

    fun startRelease(atMillis: Long) {
        val current = progress(atMillis)
        phase = HoldButtonPhase.IDLE
        fromProgress = current
        toProgress = 0.0
        transitionStartMillis = atMillis
        transitionDurationMillis = if (current > 0.0) RELEASE_DURATION_MILLIS else 0L
        usesEaseOut = true
    }

    fun complete(atMillis: Long) {
        phase = HoldButtonPhase.DONE
        fromProgress = 1.0
        toProgress = 1.0
        transitionStartMillis = atMillis
        transitionDurationMillis = 0L
        usesEaseOut = false
        pulseStartMillis = atMillis
    }

    fun reset(atMillis: Long) {
        val current = progress(atMillis)
        phase = HoldButtonPhase.IDLE
        fromProgress = current
        toProgress = 0.0
        transitionStartMillis = atMillis
        transitionDurationMillis = if (current > 0.0) RELEASE_DURATION_MILLIS else 0L
        usesEaseOut = true
        pulseStartMillis = null
    }

    fun cancelImmediately() {
        phase = HoldButtonPhase.IDLE
        fromProgress = 0.0
        toProgress = 0.0
        transitionStartMillis = Long.MIN_VALUE
        transitionDurationMillis = 0L
        usesEaseOut = false
        pulseStartMillis = null
    }

    fun isAnimating(atMillis: Long): Boolean {
        if (phase == HoldButtonPhase.HOLDING) {
            return true
        }
        if (transitionDurationMillis > 0L && atMillis - transitionStartMillis < transitionDurationMillis) {
            return true
        }
        return pulseFractionOrNegative(atMillis) >= 0f
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) {
            return true
        }
        if (other !is HoldButtonMotion) {
            return false
        }
        return phase == other.phase &&
            fromProgress == other.fromProgress &&
            toProgress == other.toProgress &&
            transitionStartMillis == other.transitionStartMillis &&
            transitionDurationMillis == other.transitionDurationMillis &&
            usesEaseOut == other.usesEaseOut &&
            pulseStartMillis == other.pulseStartMillis
    }

    override fun hashCode(): Int {
        var result = phase.hashCode()
        result = 31 * result + fromProgress.hashCode()
        result = 31 * result + toProgress.hashCode()
        result = 31 * result + transitionStartMillis.hashCode()
        result = 31 * result + transitionDurationMillis.hashCode()
        result = 31 * result + usesEaseOut.hashCode()
        result = 31 * result + (pulseStartMillis?.hashCode() ?: 0)
        return result
    }

    companion object {
        const val DEFAULT_HOLD_DURATION_MILLIS: Long = 2_500L
        const val RELEASE_DURATION_MILLIS: Long = 200L
        const val PULSE_DURATION_MILLIS: Long = 600L
        const val RESET_AFTER_MILLIS: Long = 1_200L
    }
}

private enum class HoldGestureOutcome {
    COMPLETED,
    RELEASED_EARLY,
    MOVED_OUTSIDE,
    CANCELLED_BY_SCROLL,
}

private object HoldFillWavePathBuilder {
    private const val PROGRESS_EPSILON: Double = 0.0001
    private const val COMPLETE_THRESHOLD: Double = 0.9999
    private const val PERIODS_ACROSS_HEIGHT: Double = 1.5
    private const val MIN_STEP_COUNT: Int = 24
    private const val MAX_STEP_COUNT: Int = 64
    private const val FULL_TURN_RADIANS: Double = 2.0 * PI

    fun writePath(
        targetPath: Path,
        width: Float,
        height: Float,
        density: Float,
        progress: Double,
        waveAmplitudePx: Float,
        waveCycles: Double,
    ) {
        targetPath.rewind()
        if (progress <= PROGRESS_EPSILON || width <= 0f || height <= 0f) {
            return
        }
        if (progress >= COMPLETE_THRESHOLD || waveAmplitudePx <= 0f) {
            val fillWidth = (width * progress.toFloat()).coerceIn(0f, width)
            targetPath.moveTo(0f, 0f)
            targetPath.lineTo(fillWidth, 0f)
            targetPath.lineTo(fillWidth, height)
            targetPath.lineTo(0f, height)
            targetPath.close()
            return
        }

        val halfAmplitude = waveAmplitudePx * 0.5f
        val leadingX = -waveAmplitudePx + progress.toFloat() * (width + waveAmplitudePx * 2f)
        val phaseOffset = progress * waveCycles * FULL_TURN_RADIANS
        val heightDp = height / density.coerceAtLeast(1f)
        val stepCount = min(MAX_STEP_COUNT, max(MIN_STEP_COUNT, (heightDp / 2.5f).toInt()))

        targetPath.moveTo(0f, 0f)
        for (step in 0..stepCount) {
            val normalizedY = step.toDouble() / stepCount.toDouble()
            val yPosition = (normalizedY * height.toDouble()).toFloat()
            val angle = normalizedY * PERIODS_ACROSS_HEIGHT * FULL_TURN_RADIANS + phaseOffset
            val xPosition = (leadingX + sin(angle).toFloat() * halfAmplitude).coerceIn(0f, width)
            targetPath.lineTo(xPosition, yPosition)
        }
        targetPath.lineTo(0f, height)
        targetPath.close()
    }
}

private const val HOLD_DURATION_MILLIS: Long = HoldButtonMotion.DEFAULT_HOLD_DURATION_MILLIS
private const val EARLY_RELEASE_GRACE_MILLIS: Long = 50L
private const val REDUCED_MOTION_FRAME_DELAY_MILLIS: Long = 100L
private const val HOLD_WAVE_CYCLES: Double = 2.5 / 1.1
private const val WAVE_EPSILON: Double = 0.0001
private const val NO_PULSE_FRACTION: Float = -1f
private const val HOLD_SUBTITLE_ALPHA: Float = 0.94f
private const val HOLDING_SCALE: Float = 0.985f
private const val IMMEDIATE_PRESSED_SCALE: Float = 0.982f
private const val STACKED_LAYOUT_FONT_SCALE: Float = 1.3f
private const val ACCESSIBILITY_CORNER_FONT_SCALE: Float = 1.5f
private val MAX_HOLD_DRIFT_DISTANCE = 28.dp
private val URGENT_BUTTON_MIN_HEIGHT = 58.dp
private val URGENT_ACCESSIBILITY_CORNER_RADIUS = 24.dp
private val WAVE_AMPLITUDE_DP = 6.dp
private val GLOW_HORIZONTAL_EXPAND_DP = 14.dp
private val GLOW_VERTICAL_EXPAND_DP = 12.dp
private val GLOW_OFFSET_Y_DP = 6.dp
private val PULSE_MAX_EXPAND_DP = 12.dp

@Composable
fun UrgentHoldButton(
    silentVibrate: Boolean,
    onTriggered: () -> Unit,
    modifier: Modifier = Modifier,
    isReportSheetPresented: Boolean = false,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()

    val currentSilentVibrate by rememberUpdatedState(silentVibrate)
    val currentOnTriggered by rememberUpdatedState(onTriggered)
    val currentIsReportSheetPresented by rememberUpdatedState(isReportSheetPresented)
    val currentReduceMotion by rememberUpdatedState(reduceMotion)

    val focusInteractionSource = remember { MutableInteractionSource() }
    val isFocused by focusInteractionSource.collectIsFocusedAsState()
    var pendingActivationKey by remember { mutableStateOf<Key?>(null) }

    val haptics = remember(context) { UrgentHaptics(context) }
    val motion = remember { HoldButtonMotion() }
    val wavePath = remember { Path() }

    var phase by remember { mutableStateOf(HoldButtonPhase.IDLE) }
    var holdStartMillis by remember { mutableStateOf<Long?>(null) }
    var isTimelineActive by remember { mutableStateOf(false) }
    var earlyReleaseHint by remember { mutableStateOf(false) }
    var resetJob by remember { mutableStateOf<Job?>(null) }

    val progressState = remember { mutableDoubleStateOf(0.0) }
    val pulseState = remember { mutableFloatStateOf(NO_PULSE_FRACTION) }

    val isHolding = phase == HoldButtonPhase.HOLDING
    val isDone = phase == HoldButtonPhase.DONE
    val isActiveVisual = isHolding || isDone
    val usesStackedLayout = density.fontScale >= STACKED_LAYOUT_FONT_SCALE
    val isAccessibilityFontScale = density.fontScale >= ACCESSIBILITY_CORNER_FONT_SCALE

    val buttonShape = if (isAccessibilityFontScale) {
        RoundedCornerShape(URGENT_ACCESSIBILITY_CORNER_RADIUS)
    } else {
        CircleShape
    }

    val borderColor = if (isActiveVisual || isFocused) {
        if (isDark) colors.laneRed else colors.prominentRedFill
    } else {
        val idleAlpha = when {
            isHighContrast -> 0.65f
            isDark -> 0.36f
            else -> 0.28f
        }
        colors.laneRed.copy(alpha = idleAlpha)
    }
    val borderWidth = when {
        isFocused -> 2.5.dp
        isActiveVisual -> 1.25.dp
        else -> 1.dp
    }

    val accessibilityHoldValue = when (phase) {
        HoldButtonPhase.IDLE -> "Giữ 2,5 giây khi cần giúp ngay"
        HoldButtonPhase.HOLDING -> "Đang giữ"
        HoldButtonPhase.DONE -> "Đang mở báo khẩn cấp"
    }

    val pressScaleState = animateFloatAsState(
        targetValue = if (isHolding && !reduceMotion) HOLDING_SCALE else 1f,
        animationSpec = if (reduceMotion) {
            snap()
        } else {
            tween(
                durationMillis = 160,
                easing = CubicBezierEasing(0.23f, 1.0f, 0.32f, 1.0f),
            )
        },
        label = "urgentHoldPressScale",
    )

    fun resetHoldState(stopHaptics: Boolean) {
        resetJob?.cancel()
        resetJob = null
        pendingActivationKey = null
        holdStartMillis = null
        earlyReleaseHint = false
        motion.cancelImmediately()
        phase = HoldButtonPhase.IDLE
        progressState.doubleValue = 0.0
        pulseState.floatValue = NO_PULSE_FRACTION
        isTimelineActive = false
        if (stopHaptics) {
            haptics.stop()
        }
    }

    fun cancelHold() {
        resetHoldState(stopHaptics = true)
    }

    fun startHoldIfIdle(): Boolean {
        if (currentIsReportSheetPresented || motion.phase != HoldButtonPhase.IDLE) {
            return false
        }
        val nowMillis = currentMonotonicMillis()
        resetJob?.cancel()
        resetJob = null
        earlyReleaseHint = false
        holdStartMillis = nowMillis
        motion.startHold(atMillis = nowMillis, holdDurationMillis = HOLD_DURATION_MILLIS)
        phase = motion.phase
        progressState.doubleValue = motion.progress(nowMillis)
        pulseState.floatValue = NO_PULSE_FRACTION
        isTimelineActive = true
        haptics.prepare(silentMode = currentSilentVibrate)
        return true
    }

    fun releaseHold(allowEarlyHint: Boolean) {
        if (motion.phase != HoldButtonPhase.HOLDING) {
            return
        }
        val nowMillis = currentMonotonicMillis()
        val elapsedMillis = holdStartMillis?.let { start -> nowMillis - start } ?: 0L
        holdStartMillis = null
        motion.startRelease(atMillis = nowMillis)
        phase = motion.phase
        progressState.doubleValue = motion.progress(nowMillis)
        isTimelineActive = motion.isAnimating(nowMillis)
        haptics.stop()
        if (
            allowEarlyHint &&
            elapsedMillis >= 0L &&
            elapsedMillis < HOLD_DURATION_MILLIS - EARLY_RELEASE_GRACE_MILLIS
        ) {
            earlyReleaseHint = true
        }
    }

    fun completeHoldTrigger() {
        if (motion.phase != HoldButtonPhase.HOLDING || currentIsReportSheetPresented) {
            return
        }
        val nowMillis = currentMonotonicMillis()
        resetJob?.cancel()
        resetJob = null
        holdStartMillis = null
        earlyReleaseHint = false
        motion.complete(atMillis = nowMillis)
        phase = motion.phase
        progressState.doubleValue = 1.0
        pulseState.floatValue = if (currentReduceMotion) NO_PULSE_FRACTION else motion.pulseFractionOrNegative(nowMillis)
        isTimelineActive = true
        haptics.playThreePulseConfirmation(silentMode = currentSilentVibrate)
        currentOnTriggered()

        resetJob = coroutineScope.launch {
            delay(HoldButtonMotion.RESET_AFTER_MILLIS)
            if (currentIsReportSheetPresented) {
                resetHoldState(stopHaptics = false)
            } else {
                val resetMillis = currentMonotonicMillis()
                motion.reset(atMillis = resetMillis)
                phase = motion.phase
                progressState.doubleValue = motion.progress(resetMillis)
                pulseState.floatValue = NO_PULSE_FRACTION
                isTimelineActive = motion.isAnimating(resetMillis)
            }
        }
    }

    fun triggerUrgentAccessibly() {
        if (currentIsReportSheetPresented || motion.phase == HoldButtonPhase.DONE) {
            return
        }
        cancelHold()
        earlyReleaseHint = false
        haptics.playThreePulseConfirmation(silentMode = currentSilentVibrate)
        currentOnTriggered()
    }

    LaunchedEffect(isReportSheetPresented) {
        if (isReportSheetPresented) {
            resetHoldState(stopHaptics = motion.phase == HoldButtonPhase.HOLDING)
        }
    }

    LaunchedEffect(isFocused) {
        if (!isFocused) {
            pendingActivationKey = null
        }
    }

    LaunchedEffect(isTimelineActive, isReportSheetPresented, reduceMotion) {
        if (!isTimelineActive || isReportSheetPresented) {
            return@LaunchedEffect
        }
        while (isActive) {
            withFrameNanos {
                val nowMillis = currentMonotonicMillis()
                progressState.doubleValue = motion.progress(nowMillis)
                pulseState.floatValue = if (reduceMotion) NO_PULSE_FRACTION else motion.pulseFractionOrNegative(nowMillis)
                if (!motion.isAnimating(nowMillis)) {
                    isTimelineActive = false
                }
            }
            if (reduceMotion) {
                delay(REDUCED_MOTION_FRAME_DELAY_MILLIS)
            }
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                cancelHold()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            cancelHold()
        }
    }

    val hintEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val hintExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        val glowColor = colors.prominentRedFill
        val glowMaxAlpha = if (isDark) 0.55f else 0.40f
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .graphicsLayer {
                    val scaleValue = pressScaleState.value
                    scaleX = scaleValue
                    scaleY = scaleValue
                },
        ) {
            Box(
                modifier = Modifier
                    .matchParentSize()
                    .clearAndSetSemantics { hideFromAccessibility() }
                    .drawWithCache {
                        val hasSize = size.width > 0f && size.height > 0f
                        val centerOffset: Offset
                        val radiusX: Float
                        val aspectScaleY: Float
                        val unitGlowBrush: Brush?
                        if (hasSize) {
                            val expandX = GLOW_HORIZONTAL_EXPAND_DP.toPx()
                            val expandY = GLOW_VERTICAL_EXPAND_DP.toPx()
                            val offsetY = GLOW_OFFSET_Y_DP.toPx()
                            val glowWidth = size.width + expandX * 2f
                            val glowHeight = size.height + expandY * 2f
                            centerOffset = Offset(size.width * 0.5f, size.height * 0.5f + offsetY)
                            radiusX = (glowWidth * 0.65f).coerceAtLeast(1f)
                            aspectScaleY = (glowHeight / glowWidth).coerceAtLeast(0.05f)
                            unitGlowBrush = Brush.radialGradient(
                                colorStops = arrayOf(
                                    0.0f to glowColor.copy(alpha = 0.65f),
                                    0.55f to glowColor.copy(alpha = 0.28f),
                                    1.0f to Color.Transparent,
                                ),
                                center = centerOffset,
                                radius = radiusX,
                            )
                        } else {
                            centerOffset = Offset.Zero
                            radiusX = 0f
                            aspectScaleY = 1f
                            unitGlowBrush = null
                        }
                        onDrawBehind {
                            if (!hasSize) {
                                return@onDrawBehind
                            }
                            val currentProgress = progressState.doubleValue
                            val currentPulse = pulseState.floatValue
                            val glowAlpha = if (isDone) {
                                glowMaxAlpha
                            } else {
                                (currentProgress.toFloat() * glowMaxAlpha).coerceIn(0f, 1f)
                            }
                            if (unitGlowBrush != null && glowAlpha > 0.001f) {
                                scale(
                                    scaleX = 1f,
                                    scaleY = aspectScaleY,
                                    pivot = centerOffset,
                                ) {
                                    drawCircle(
                                        brush = unitGlowBrush,
                                        radius = radiusX,
                                        center = centerOffset,
                                        alpha = glowAlpha,
                                    )
                                }
                            }
                            if (!reduceMotion && currentPulse >= 0f) {
                                drawCompletionPulseRing(
                                    pulseColor = glowColor,
                                    pulseFraction = currentPulse,
                                    isAccessibilityCorner = isAccessibilityFontScale,
                                )
                            }
                        }
                    },
            )

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = URGENT_BUTTON_MIN_HEIGHT)
                    .clip(buttonShape)
                    .background(colors.urgentSurfaceBackground, buttonShape)
                    .border(BorderStroke(borderWidth, borderColor), buttonShape)
                    .focusable(interactionSource = focusInteractionSource)
                    .onKeyEvent { keyEvent ->
                        val isActivationKey = keyEvent.key == Key.Enter ||
                            keyEvent.key == Key.NumPadEnter ||
                            keyEvent.key == Key.Spacebar
                        if (!isActivationKey) {
                            return@onKeyEvent false
                        }
                        when (keyEvent.type) {
                            KeyEventType.KeyDown -> {
                                if (pendingActivationKey == null) {
                                    pendingActivationKey = keyEvent.key
                                }
                                true
                            }
                            KeyEventType.KeyUp -> {
                                val matchesPending = pendingActivationKey == keyEvent.key
                                pendingActivationKey = null
                                if (matchesPending) {
                                    triggerUrgentAccessibly()
                                }
                                matchesPending
                            }
                            else -> false
                        }
                    }
                    .clearAndSetSemantics {
                        role = Role.Button
                        contentDescription = "Báo khẩn cấp"
                        stateDescription = accessibilityHoldValue
                        onClick(label = "Mở báo khẩn cấp ngay") {
                            triggerUrgentAccessibly()
                            true
                        }
                    }
                    .pointerInput(Unit) {
                        val maxDriftPx = MAX_HOLD_DRIFT_DISTANCE.toPx()
                        awaitEachGesture {
                            val down = awaitFirstDown(requireUnconsumed = false)
                            if (!startHoldIfIdle()) {
                                return@awaitEachGesture
                            }
                            val downPosition = down.position
                            val pointerId = down.id
                            val deadlineMillis = currentMonotonicMillis() + HOLD_DURATION_MILLIS
                            var gestureOutcome = HoldGestureOutcome.CANCELLED_BY_SCROLL
                            var wasCoroutineCancelled = false
                            try {
                                while (true) {
                                    if (motion.phase != HoldButtonPhase.HOLDING || currentIsReportSheetPresented) {
                                        gestureOutcome = HoldGestureOutcome.CANCELLED_BY_SCROLL
                                        break
                                    }
                                    val remainingMillis = deadlineMillis - currentMonotonicMillis()
                                    if (remainingMillis <= 0L) {
                                        gestureOutcome = HoldGestureOutcome.COMPLETED
                                        break
                                    }
                                    val pointerEvent = withTimeoutOrNull(remainingMillis) {
                                        awaitPointerEvent()
                                    }
                                    if (motion.phase != HoldButtonPhase.HOLDING || currentIsReportSheetPresented) {
                                        gestureOutcome = HoldGestureOutcome.CANCELLED_BY_SCROLL
                                        break
                                    }
                                    if (pointerEvent == null) {
                                        gestureOutcome = HoldGestureOutcome.COMPLETED
                                        break
                                    }
                                    val trackedChange = pointerEvent.changes.firstOrNull { change ->
                                        change.id == pointerId
                                    }
                                    if (trackedChange == null || !trackedChange.pressed) {
                                        gestureOutcome = HoldGestureOutcome.RELEASED_EARLY
                                        break
                                    }
                                    if (trackedChange.isConsumed) {
                                        gestureOutcome = HoldGestureOutcome.CANCELLED_BY_SCROLL
                                        break
                                    }
                                    val driftDistance = (trackedChange.position - downPosition).getDistance()
                                    if (driftDistance > maxDriftPx) {
                                        gestureOutcome = HoldGestureOutcome.MOVED_OUTSIDE
                                        break
                                    }
                                }
                            } catch (cancellation: CancellationException) {
                                wasCoroutineCancelled = true
                                throw cancellation
                            } finally {
                                if (!wasCoroutineCancelled && motion.phase == HoldButtonPhase.HOLDING) {
                                    when (gestureOutcome) {
                                        HoldGestureOutcome.COMPLETED -> completeHoldTrigger()
                                        HoldGestureOutcome.RELEASED_EARLY,
                                        HoldGestureOutcome.MOVED_OUTSIDE -> releaseHold(allowEarlyHint = true)
                                        HoldGestureOutcome.CANCELLED_BY_SCROLL -> releaseHold(allowEarlyHint = false)
                                    }
                                }
                            }
                        }
                    },
            ) {
                HoldButtonLabelContent(
                    isHolding = isHolding,
                    isDone = isDone,
                    usesStackedLayout = usesStackedLayout,
                    foregroundColor = colors.laneRed,
                    subtitleAlpha = HOLD_SUBTITLE_ALPHA,
                )

                Box(
                    modifier = Modifier
                        .matchParentSize()
                        .drawWithContent {
                            val currentProgress = progressState.doubleValue
                            if (currentProgress > WAVE_EPSILON) {
                                val waveAmplitudePx = if (reduceMotion) 0f else WAVE_AMPLITUDE_DP.toPx()
                                HoldFillWavePathBuilder.writePath(
                                    targetPath = wavePath,
                                    width = size.width,
                                    height = size.height,
                                    density = this.density,
                                    progress = currentProgress,
                                    waveAmplitudePx = waveAmplitudePx,
                                    waveCycles = HOLD_WAVE_CYCLES,
                                )
                                clipPath(wavePath) {
                                    drawRect(color = colors.prominentRedFill)
                                    this@drawWithContent.drawContent()
                                }
                            }
                        },
                ) {
                    HoldButtonLabelContent(
                        isHolding = isHolding,
                        isDone = isDone,
                        usesStackedLayout = usesStackedLayout,
                        foregroundColor = colors.onProminent,
                        subtitleAlpha = HOLD_SUBTITLE_ALPHA,
                    )
                }
            }
        }

        AnimatedVisibility(
            visible = earlyReleaseHint,
            enter = hintEnter,
            exit = hintExit,
        ) {
            if (isAccessibilityFontScale) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 2.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    EarlyReleaseHintText()
                    ImmediateUrgentCapsuleButton(
                        onClick = ::triggerUrgentAccessibly,
                    )
                }
            } else {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    EarlyReleaseHintText(modifier = Modifier.weight(1f))
                    ImmediateUrgentCapsuleButton(
                        onClick = ::triggerUrgentAccessibly,
                    )
                }
            }
        }
    }
}

@Composable
private fun HoldButtonLabelContent(
    isHolding: Boolean,
    isDone: Boolean,
    usesStackedLayout: Boolean,
    foregroundColor: Color,
    subtitleAlpha: Float,
) {
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    val idleAlphaState = animateFloatAsState(
        targetValue = if (isDone) 0f else 1f,
        animationSpec = if (reduceMotion) snap() else tween(durationMillis = 200),
        label = "urgentHoldIdleAlpha",
    )
    val doneAlphaState = animateFloatAsState(
        targetValue = if (isDone) 1f else 0f,
        animationSpec = if (reduceMotion) snap() else tween(durationMillis = 200),
        label = "urgentHoldDoneAlpha",
    )

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = URGENT_BUTTON_MIN_HEIGHT)
            .padding(horizontal = 20.dp, vertical = 14.dp),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .graphicsLayer { alpha = idleAlphaState.value },
            contentAlignment = Alignment.CenterStart,
        ) {
            if (usesStackedLayout) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = UrgentOctagonIcon,
                        contentDescription = null,
                        tint = foregroundColor,
                        modifier = Modifier.size(20.dp),
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = if (isHolding) "Tiếp tục giữ…" else "Báo khẩn cấp",
                            style = typography.action,
                            color = foregroundColor,
                        )
                        Text(
                            text = "Giữ 2,5s",
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = foregroundColor.copy(alpha = subtitleAlpha),
                        )
                    }
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = UrgentOctagonIcon,
                        contentDescription = null,
                        tint = foregroundColor,
                        modifier = Modifier.size(20.dp),
                    )
                    Text(
                        text = if (isHolding) "Tiếp tục giữ…" else "Báo khẩn cấp",
                        style = typography.action,
                        color = foregroundColor,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = "Giữ 2,5s",
                        style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                        color = foregroundColor.copy(alpha = subtitleAlpha),
                        maxLines = 1,
                    )
                }
            }
        }

        Row(
            modifier = Modifier.graphicsLayer { alpha = doneAlphaState.value },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.Check,
                contentDescription = null,
                tint = foregroundColor,
                modifier = Modifier.size(20.dp),
            )
            Text(
                text = "Đang mở…",
                style = typography.action,
                color = foregroundColor,
            )
        }
    }
}

@Composable
private fun EarlyReleaseHintText(
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Text(
        text = "Giữ đủ 2,5 giây để báo khẩn cấp.",
        style = typography.detail.copy(fontFeatureSettings = "tnum"),
        color = colors.statusWarning,
        modifier = modifier.semantics {
            liveRegion = LiveRegionMode.Polite
        },
    )
}

@Composable
private fun ImmediateUrgentCapsuleButton(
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
        targetValue = if (isPressed && !reduceMotion) IMMEDIATE_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "immediateUrgentButtonScale",
    )

    Surface(
        onClick = onClick,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                val scaleValue = scaleState.value
                scaleX = scaleValue
                scaleY = scaleValue
            }
            .semantics(mergeDescendants = true) {
                stateDescription = "Mở thẳng luồng báo cáo nguy hiểm tức thời không cần giữ"
            },
        shape = CircleShape,
        color = colors.laneRed.copy(alpha = 0.12f),
        contentColor = colors.laneRed,
        border = if (isHighContrast) {
            BorderStroke(1.dp, colors.laneRed.copy(alpha = 0.65f))
        } else {
            null
        },
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
        interactionSource = interactionSource,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_bolt),
                contentDescription = null,
                tint = colors.laneRed,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = "Mở ngay",
                style = typography.detailSemibold,
                color = colors.laneRed,
            )
        }
    }
}

private fun DrawScope.drawCompletionPulseRing(
    pulseColor: Color,
    pulseFraction: Float,
    isAccessibilityCorner: Boolean,
) {
    if (size.width <= 0f || size.height <= 0f) {
        return
    }
    val expandPx = PULSE_MAX_EXPAND_DP.toPx() * pulseFraction
    val ringAlpha = (0.42f * (1f - pulseFraction)).coerceIn(0f, 1f)
    if (ringAlpha <= 0.001f) {
        return
    }
    val ringWidth = size.width + expandPx * 2f
    val ringHeight = size.height + expandPx * 2f
    val cornerRadiusPx = if (isAccessibilityCorner) {
        URGENT_ACCESSIBILITY_CORNER_RADIUS.toPx() + expandPx
    } else {
        ringHeight * 0.5f
    }
    drawRoundRect(
        color = pulseColor.copy(alpha = ringAlpha),
        topLeft = Offset(-expandPx, -expandPx),
        size = Size(ringWidth, ringHeight),
        cornerRadius = CornerRadius(cornerRadiusPx, cornerRadiusPx),
    )
}

private fun currentMonotonicMillis(): Long {
    val elapsed = SystemClock.elapsedRealtime()
    if (elapsed > 0L) {
        return elapsed
    }
    return System.nanoTime() / 1_000_000L
}

private val UrgentOctagonIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "KeBenUrgentOctagon",
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).apply {
        path(
            fill = SolidColor(Color.Black),
            pathFillType = PathFillType.EvenOdd,
        ) {
            moveTo(8f, 2.5f)
            horizontalLineTo(16f)
            lineTo(21.5f, 8f)
            verticalLineTo(16f)
            lineTo(16f, 21.5f)
            horizontalLineTo(8f)
            lineTo(2.5f, 16f)
            verticalLineTo(8f)
            close()

            moveTo(10.9f, 7.9f)
            arcTo(1.1f, 1.1f, 0f, isMoreThanHalf = false, isPositiveArc = true, 13.1f, 7.9f)
            verticalLineTo(12.4f)
            arcTo(1.1f, 1.1f, 0f, isMoreThanHalf = false, isPositiveArc = true, 10.9f, 12.4f)
            close()

            moveTo(12f, 14.95f)
            arcTo(1.25f, 1.25f, 0f, isMoreThanHalf = false, isPositiveArc = true, 12f, 17.45f)
            arcTo(1.25f, 1.25f, 0f, isMoreThanHalf = false, isPositiveArc = true, 12f, 14.95f)
            close()
        }
    }.build()
}
