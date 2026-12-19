package com.keben.app.features.onboarding

import androidx.compose.foundation.layout.Spacer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

const val INTRO_RINGS_REVEAL_START: Float = 0.82f
const val INTRO_SHOW_ACTIONS_THRESHOLD: Float = 0.90f
const val INTRO_PROGRESS_SPRING_STIFFNESS: Double = 180.0
const val INTRO_PROGRESS_SPRING_DAMPING: Double = 24.2
const val INTRO_OFFSET_SPRING_STIFFNESS: Double = 215.0
const val INTRO_OFFSET_SPRING_DAMPING: Double = 22.0
const val INTRO_DRAG_RUBBER_BAND_LIMIT_DP: Float = 76f
const val INTRO_TOP_OVERSHOOT_LIMIT_DP: Float = 30f
const val INTRO_BOTTOM_OVERSHOOT_LIMIT_DP: Float = 22f

private const val physicsNanosPerSecond = 1_000_000_000.0
private const val emblemTapVelocityDp = -210.0
private const val emblemTapIdleDriftSeconds = 0.65
private const val introDefaultIdleDriftSeconds = 0.40
private const val introInitialInnerGlowIntensity = 0.62
private const val introMinTapMoveDp = 8.0
private const val introLiftMinTravelDp = 120.0
private const val introCollapseDragDp = 150.0
private const val introCollapsePredictedDp = 260.0
private const val introActionsDropPredictedDp = 220.0
private const val introLiftCommitPredictedDp = 160.0
private const val introMaxVelocityDp = 900.0
private const val introMaxProgressVelocity = 5.0
private const val introDragVelocityDamping = 0.42
private const val introExcessVelocityThreshold = 0.10
private const val introExcessVelocityTransfer = 56.0
private const val introExcessVelocityMinDp = -220.0
private const val introDragFollowTimeConstant = 0.024
private const val introDragProgressSnapDeadband = 0.0002
private const val introDragOffsetSnapDeadbandDp = 0.08
private const val introMaxStepElapsedSeconds = 0.05
private const val introSubStepFrequencyHz = 120.0
private const val introRingsRevealStartProgress = 0.84
private const val introRingsRevealSnapGap = 0.004
private const val introInnerGlowSnapThreshold = 0.004
private const val introProgressPosDeadband = 0.0004
private const val introProgressVelDeadband = 0.004
private const val introOffsetPosDeadband = 0.12
private const val introOffsetVelDeadband = 1.0
private const val introMinRadiusClampDp = 22f
private const val motionSpringOrRingsBit = 1
private const val motionDriftBit = 2
private const val domeApexOmega = 10.8
private const val domeApexDampingRatio = 0.21
private const val domeApexStiffness = domeApexOmega * domeApexOmega
private const val domeApexDamping = 2.0 * domeApexDampingRatio * domeApexOmega
private const val domeApexMaxOffsetDp = 22.0
private const val domeApexMaxVelocityDp = 260.0
private const val domeRippleOmega = 15.6
private const val domeRippleDampingRatio = 0.18
private const val domeRippleStiffness = domeRippleOmega * domeRippleOmega
private const val domeRippleDamping = 2.0 * domeRippleDampingRatio * domeRippleOmega
private const val domeRippleMaxOffsetDp = 12.0
private const val domeRippleMaxVelocityDp = 180.0
private const val domeOffsetDeadbandDp = 0.04
private const val domeVelocityDeadbandDp = 0.35
private const val domeWaveCenterMaxNorm = 0.85
private const val domeWaveCenterRelaxRate = 0.85
private const val domeOscillatorMaxSubStepSeconds = 1.0 / 120.0
private const val ringsCanonicalRadius = 100f

@Immutable
private data class IntroRingAccentDot(
    val ringFactor: Float,
    val angleRadians: Float,
    val radiusDp: Float,
    val delay: Float,
    val phase: Float,
)

private val introRingAccentDots: List<IntroRingAccentDot> = listOf(
    IntroRingAccentDot(ringFactor = 1.62f, angleRadians = (208.0 * PI / 180.0).toFloat(), radiusDp = 3.1f, delay = 0.14f, phase = 0.4f),
    IntroRingAccentDot(ringFactor = 1.28f, angleRadians = (236.0 * PI / 180.0).toFloat(), radiusDp = 3.7f, delay = 0.08f, phase = 1.9f),
    IntroRingAccentDot(ringFactor = 1.28f, angleRadians = (304.0 * PI / 180.0).toFloat(), radiusDp = 3.7f, delay = 0.08f, phase = 3.6f),
    IntroRingAccentDot(ringFactor = 1.62f, angleRadians = (332.0 * PI / 180.0).toFloat(), radiusDp = 3.1f, delay = 0.14f, phase = 5.1f),
)

fun introSmoothStep(edge0: Float, edge1: Float, value: Float): Float {
    if (edge1 <= edge0) {
        return if (value >= edge1) 1f else 0f
    }
    val ratio = ((value - edge0) / (edge1 - edge0)).coerceIn(0f, 1f)
    return ratio * ratio * (3f - 2f * ratio)
}

private fun introSmoothStepDouble(edge0: Double, edge1: Double, value: Double): Double {
    if (edge1 <= edge0) {
        return if (value >= edge1) 1.0 else 0.0
    }
    val ratio = ((value - edge0) / (edge1 - edge0)).coerceIn(0.0, 1.0)
    return ratio * ratio * (3.0 - 2.0 * ratio)
}

fun introEmblemSpanDp(widthDp: Float, heightDp: Float): Float {
    return min(widthDp, heightDp * 0.56f)
}

fun introEmblemCenterYDp(heightDp: Float, progress: Float): Float {
    return heightDp * (1.03f - 0.72f * progress)
}

fun introEmblemRadiusDp(spanDp: Float, progress: Float): Float {
    return spanDp * (0.58f - 0.455f * introSmoothStep(0.20f, 0.98f, progress))
}

fun introEmblemTopYDp(heightDp: Float, spanDp: Float, progress: Float): Float {
    return introEmblemCenterYDp(heightDp, progress) - max(introMinRadiusClampDp, introEmblemRadiusDp(spanDp, progress))
}

fun introSettledDiameterDp(spanDp: Float): Float {
    return max(spanDp * 0.25f, 92f)
}

fun introLiftProgress(edgeYDp: Float, heightDp: Float, spanDp: Float): Float {
    if (edgeYDp >= introEmblemTopYDp(heightDp, spanDp, 0f)) {
        return 0f
    }
    if (edgeYDp <= introEmblemTopYDp(heightDp, spanDp, 1f)) {
        return 1f
    }
    var lower = 0.0
    var upper = 1.0
    repeat(12) {
        val middle = (lower + upper) * 0.5
        if (introEmblemTopYDp(heightDp, spanDp, middle.toFloat()) > edgeYDp) {
            lower = middle
        } else {
            upper = middle
        }
    }
    return ((lower + upper) * 0.5).toFloat()
}

fun introRubberBand(delta: Float, limit: Float): Float {
    if (limit <= 0f) {
        return 0f
    }
    val absDelta = abs(delta)
    val clamped = (absDelta * limit) / (absDelta + limit * 1.15f)
    return if (delta < 0f) -clamped else clamped
}

@Immutable
data class IntroMotionFrame(
    val progress: Float = 0f,
    val ringsReveal: Float = 0f,
    val innerGlowIntensity: Float = introInitialInnerGlowIntensity.toFloat(),
    val offsetXDp: Float = 0f,
    val offsetYDp: Float = 0f,
    val driftTime: Float = 0f,
    val emblemTapCount: Int = 0,
    val domeApexOffsetDp: Float = 0f,
    val domeRippleOffsetDp: Float = 0f,
    val domeWaveCenterNorm: Float = 0f,
) {
    val showsActions: Boolean
        get() = progress >= INTRO_SHOW_ACTIONS_THRESHOLD
}

internal class ParabolicDampedOscillator {
    var apexOffsetDp: Double = 0.0
        private set
    var apexVelocityDp: Double = 0.0
        private set
    var rippleOffsetDp: Double = 0.0
        private set
    var rippleVelocityDp: Double = 0.0
        private set
    var waveCenterNorm: Double = 0.0
        private set

    val isOscillating: Boolean
        get() = abs(apexOffsetDp) >= domeOffsetDeadbandDp ||
            abs(apexVelocityDp) >= domeVelocityDeadbandDp ||
            abs(rippleOffsetDp) >= domeOffsetDeadbandDp ||
            abs(rippleVelocityDp) >= domeVelocityDeadbandDp

    internal val hasNonZeroState: Boolean
        get() = apexOffsetDp != 0.0 ||
            apexVelocityDp != 0.0 ||
            rippleOffsetDp != 0.0 ||
            rippleVelocityDp != 0.0 ||
            waveCenterNorm != 0.0

    fun impulse(
        apexVelocityDeltaDp: Double,
        rippleVelocityDeltaDp: Double,
        centerNorm: Double = waveCenterNorm,
    ) {
        apexVelocityDp = (apexVelocityDp + apexVelocityDeltaDp).coerceIn(
            -domeApexMaxVelocityDp,
            domeApexMaxVelocityDp,
        )
        rippleVelocityDp = (rippleVelocityDp + rippleVelocityDeltaDp).coerceIn(
            -domeRippleMaxVelocityDp,
            domeRippleMaxVelocityDp,
        )
        val clampedCenter = centerNorm.coerceIn(-domeWaveCenterMaxNorm, domeWaveCenterMaxNorm)
        waveCenterNorm += (clampedCenter - waveCenterNorm) * 0.65
    }

    fun triggerEntranceWave() {
        apexOffsetDp = 4.0
        apexVelocityDp = -125.0
        rippleOffsetDp = 0.0
        rippleVelocityDp = 92.0
        waveCenterNorm = 0.0
    }

    fun triggerTouchWave(centerNorm: Double) {
        val clampedCenter = centerNorm.coerceIn(-domeWaveCenterMaxNorm, domeWaveCenterMaxNorm)
        if (!isOscillating) {
            waveCenterNorm = clampedCenter
        }
        impulse(
            apexVelocityDeltaDp = 62.0,
            rippleVelocityDeltaDp = -88.0,
            centerNorm = clampedCenter,
        )
    }

    fun nudgeDragWave(progressVelocity: Double, centerNorm: Double) {
        val clampedCenter = centerNorm.coerceIn(-domeWaveCenterMaxNorm, domeWaveCenterMaxNorm)
        waveCenterNorm += (clampedCenter - waveCenterNorm) * 0.25
        val rippleNudge = (-progressVelocity * 18.0).coerceIn(-48.0, 48.0)
        rippleVelocityDp = (rippleVelocityDp + rippleNudge * 0.22).coerceIn(
            -domeRippleMaxVelocityDp,
            domeRippleMaxVelocityDp,
        )
    }

    fun reset() {
        apexOffsetDp = 0.0
        apexVelocityDp = 0.0
        rippleOffsetDp = 0.0
        rippleVelocityDp = 0.0
        waveCenterNorm = 0.0
    }

    fun step(deltaSeconds: Double): Boolean {
        if (!deltaSeconds.isFinite() || deltaSeconds <= 0.0) {
            return isOscillating
        }
        val clampedTotal = min(introMaxStepElapsedSeconds, deltaSeconds)
        if (!isOscillating) {
            if (hasNonZeroState) {
                reset()
            }
            return false
        }
        val subSteps = max(1, ceil(clampedTotal / domeOscillatorMaxSubStepSeconds - 0.001).toInt())
        val subStepSeconds = clampedTotal / subSteps.toDouble()
        val centerDecay = if (abs(waveCenterNorm) > 0.002) {
            exp(-subStepSeconds * domeWaveCenterRelaxRate)
        } else {
            0.0
        }
        var active = false

        repeat(subSteps) {
            active = stepSingleSubStep(deltaSeconds = subStepSeconds, centerDecay = centerDecay)
            if (!active) {
                return false
            }
        }
        return active
    }

    internal fun stepSingleSubStep(deltaSeconds: Double, centerDecay: Double): Boolean {
        if (!isOscillating) {
            if (hasNonZeroState) {
                reset()
            }
            return false
        }

        val apexActive = abs(apexOffsetDp) >= domeOffsetDeadbandDp ||
            abs(apexVelocityDp) >= domeVelocityDeadbandDp
        if (apexActive) {
            val apexAcceleration = -domeApexStiffness * apexOffsetDp - domeApexDamping * apexVelocityDp
            apexVelocityDp = (apexVelocityDp + apexAcceleration * deltaSeconds).coerceIn(
                -domeApexMaxVelocityDp,
                domeApexMaxVelocityDp,
            )
            apexOffsetDp = (apexOffsetDp + apexVelocityDp * deltaSeconds).coerceIn(
                -domeApexMaxOffsetDp,
                domeApexMaxOffsetDp,
            )
        } else {
            apexOffsetDp = 0.0
            apexVelocityDp = 0.0
        }

        val rippleActive = abs(rippleOffsetDp) >= domeOffsetDeadbandDp ||
            abs(rippleVelocityDp) >= domeVelocityDeadbandDp
        if (rippleActive) {
            val rippleAcceleration = -domeRippleStiffness * rippleOffsetDp - domeRippleDamping * rippleVelocityDp
            rippleVelocityDp = (rippleVelocityDp + rippleAcceleration * deltaSeconds).coerceIn(
                -domeRippleMaxVelocityDp,
                domeRippleMaxVelocityDp,
            )
            rippleOffsetDp = (rippleOffsetDp + rippleVelocityDp * deltaSeconds).coerceIn(
                -domeRippleMaxOffsetDp,
                domeRippleMaxOffsetDp,
            )
        } else {
            rippleOffsetDp = 0.0
            rippleVelocityDp = 0.0
        }

        if (abs(waveCenterNorm) > 0.002) {
            waveCenterNorm *= if (centerDecay > 0.0) {
                centerDecay
            } else {
                exp(-deltaSeconds * domeWaveCenterRelaxRate)
            }
        } else {
            waveCenterNorm = 0.0
        }

        if (!isOscillating) {
            reset()
            return false
        }
        return true
    }
}

private enum class IntroDragMode {
    LIFT,
    EMBLEM,
}

private data class MutableIntroMotionState(
    var progress: Double = 0.0,
    var ringsReveal: Double = 0.0,
    var innerGlowIntensity: Double = introInitialInnerGlowIntensity,
    var offsetXDp: Double = 0.0,
    var offsetYDp: Double = 0.0,
    var driftTime: Double = 0.0,
    var emblemTapCount: Int = 0,
    var domeApexOffsetDp: Double = 0.0,
    var domeRippleOffsetDp: Double = 0.0,
    var domeWaveCenterNorm: Double = 0.0,
) {
    fun toImmutable(): IntroMotionFrame = IntroMotionFrame(
        progress = progress.toFloat(),
        ringsReveal = ringsReveal.toFloat(),
        innerGlowIntensity = innerGlowIntensity.toFloat(),
        offsetXDp = offsetXDp.toFloat(),
        offsetYDp = offsetYDp.toFloat(),
        driftTime = driftTime.toFloat(),
        emblemTapCount = emblemTapCount,
        domeApexOffsetDp = domeApexOffsetDp.toFloat(),
        domeRippleOffsetDp = domeRippleOffsetDp.toFloat(),
        domeWaveCenterNorm = domeWaveCenterNorm.toFloat(),
    )
}

@Stable
class IntroMotionEngine(
    private val nowSecondsProvider: () -> Double = { System.nanoTime() / physicsNanosPerSecond },
) {
    private val mutableFrame = MutableStateFlow(IntroMotionFrame())
    val frame: StateFlow<IntroMotionFrame> = mutableFrame.asStateFlow()

    val currentFrame: IntroMotionFrame
        get() = mutableFrame.value

    val progress: Float
        get() = mutableFrame.value.progress

    val showsActions: Boolean
        get() = mutableFrame.value.showsActions

    val ringsReveal: Float
        get() = mutableFrame.value.ringsReveal

    val innerGlowIntensity: Float
        get() = mutableFrame.value.innerGlowIntensity

    val offsetXDp: Float
        get() = mutableFrame.value.offsetXDp

    val offsetYDp: Float
        get() = mutableFrame.value.offsetYDp

    val driftTime: Float
        get() = mutableFrame.value.driftTime

    val emblemTapCount: Int
        get() = mutableFrame.value.emblemTapCount

    var isSettled: Boolean = true
        private set

    internal val wakeSignal: Channel<Unit> = Channel(Channel.CONFLATED)

    private var internalState: MutableIntroMotionState = MutableIntroMotionState()
    private val domeOscillator: ParabolicDampedOscillator = ParabolicDampedOscillator()
    private var isActive: Boolean = true
    private var reduceMotion: Boolean = false
    private var isGentleDriftOnly: Boolean = false

    private var targetProgress: Double = 0.0
    private var pointerTargetProgress: Double = 0.0
    private var pointerTargetOffsetXDp: Double = 0.0
    private var pointerTargetOffsetYDp: Double = 0.0
    private var progressVelocity: Double = 0.0
    private var emblemVelocityXDp: Double = 0.0
    private var emblemVelocityYDp: Double = 0.0
    private var idleDriftRemaining: Double = 0.0
    private var isDragging: Boolean = false
    private var dragMode: IntroDragMode = IntroDragMode.LIFT
    private var dragOrigin: Double = 0.0
    private var dragStartProgress: Double = 0.0
    private var dragStartOffsetXDp: Double = 0.0
    private var dragStartOffsetYDp: Double = 0.0
    private var lastDragTimeSeconds: Double = 0.0

    fun setActive(active: Boolean) {
        isActive = active
        if (active) {
            if (!isSettled && !reduceMotion) {
                wake()
            }
        } else {
            cancelDrag()
        }
    }

    fun setReduceMotion(reduced: Boolean) {
        reduceMotion = reduced
        if (reduced) {
            isDragging = false
            domeOscillator.reset()
            syncOscillatorIntoState()
            settle(targetProgress.toFloat())
        }
    }

    fun triggerDomeEntranceWave() {
        if (reduceMotion) {
            domeOscillator.reset()
            syncOscillatorIntoState()
            commitFrame()
            return
        }
        domeOscillator.triggerEntranceWave()
        syncOscillatorIntoState()
        commitFrame()
        wake()
    }

    fun triggerDomeLiftWave() {
        if (reduceMotion) {
            return
        }
        domeOscillator.impulse(
            apexVelocityDeltaDp = -78.0,
            rippleVelocityDeltaDp = 76.0,
            centerNorm = 0.0,
        )
        syncOscillatorIntoState()
        commitFrame()
        wake()
    }

    fun shouldRunFrameLoop(): Boolean {
        return isActive && !reduceMotion && !isSettled
    }

    fun dragChanged(
        startLocationDp: Offset,
        translationDp: Offset,
        viewportWidthDp: Float,
        viewportHeightDp: Float,
    ) {
        if (!isActive || viewportWidthDp <= 0f || viewportHeightDp <= 0f) {
            return
        }
        val spanDp = introEmblemSpanDp(viewportWidthDp, viewportHeightDp)
        val currentPointerXDp = startLocationDp.x + translationDp.x
        val touchCenterNorm = (
            (currentPointerXDp - viewportWidthDp * 0.5f) / max(viewportWidthDp * 0.48f, 1f)
            ).toDouble().coerceIn(-domeWaveCenterMaxNorm, domeWaveCenterMaxNorm)

        if (!isDragging) {
            isDragging = true
            dragOrigin = targetProgress
            val currentProgress = internalState.progress
            val currentOffsetX = internalState.offsetXDp
            val currentOffsetY = internalState.offsetYDp
            val emblemCenterX = viewportWidthDp * 0.5 + currentOffsetX
            val emblemCenterY = introEmblemCenterYDp(viewportHeightDp, currentProgress.toFloat()).toDouble() + currentOffsetY
            val emblemRadius = introEmblemRadiusDp(spanDp, currentProgress.toFloat()).toDouble()
            val distanceToEmblem = hypot(
                startLocationDp.x.toDouble() - emblemCenterX,
                startLocationDp.y.toDouble() - emblemCenterY,
            )
            dragMode = if (
                currentProgress >= INTRO_SHOW_ACTIONS_THRESHOLD.toDouble() &&
                distanceToEmblem <= max(emblemRadius + 44.0, 88.0)
            ) {
                IntroDragMode.EMBLEM
            } else {
                IntroDragMode.LIFT
            }
            if (!reduceMotion && currentProgress < 0.72) {
                domeOscillator.triggerTouchWave(touchCenterNorm)
            }
            dragStartProgress = currentProgress
            dragStartOffsetXDp = currentOffsetX
            dragStartOffsetYDp = currentOffsetY
            pointerTargetProgress = currentProgress
            pointerTargetOffsetXDp = currentOffsetX
            pointerTargetOffsetYDp = currentOffsetY
            progressVelocity = 0.0
            emblemVelocityXDp = 0.0
            emblemVelocityYDp = 0.0
            lastDragTimeSeconds = nowSecondsProvider()
        }

        val now = nowSecondsProvider()
        val rawDeltaSeconds = now - lastDragTimeSeconds
        val deltaSeconds = rawDeltaSeconds.coerceIn(0.001, 0.025)
        lastDragTimeSeconds = now

        if (dragMode == IntroDragMode.LIFT) {
            val targetYDp = introEmblemTopYDp(viewportHeightDp, spanDp, dragStartProgress.toFloat()) + translationDp.y
            val nextProgress = introLiftProgress(targetYDp, viewportHeightDp, spanDp).toDouble()
            if (rawDeltaSeconds >= 0.004) {
                val rawVelocity = ((nextProgress - pointerTargetProgress) / deltaSeconds).coerceIn(
                    -introMaxProgressVelocity,
                    introMaxProgressVelocity,
                )
                val velocityBlend = 1.0 - exp(-deltaSeconds / 0.032)
                progressVelocity += (rawVelocity - progressVelocity) * velocityBlend
            }
            pointerTargetProgress = nextProgress

            if (nextProgress == 0.0 || nextProgress == 1.0) {
                val overshootDp = targetYDp - introEmblemTopYDp(viewportHeightDp, spanDp, nextProgress.toFloat())
                val clampLimitDp = if (nextProgress == 1.0) {
                    INTRO_TOP_OVERSHOOT_LIMIT_DP
                } else {
                    INTRO_BOTTOM_OVERSHOOT_LIMIT_DP
                }
                pointerTargetOffsetXDp = 0.0
                pointerTargetOffsetYDp = introRubberBand(overshootDp, clampLimitDp).toDouble()
            } else {
                pointerTargetOffsetXDp = 0.0
                pointerTargetOffsetYDp = 0.0
            }
        } else {
            val rawXDp = (dragStartOffsetXDp + translationDp.x).toFloat()
            val rawYDp = (dragStartOffsetYDp + translationDp.y).toFloat()
            val nextXDp = introRubberBand(rawXDp, INTRO_DRAG_RUBBER_BAND_LIMIT_DP).toDouble()
            val nextYDp = introRubberBand(rawYDp, INTRO_DRAG_RUBBER_BAND_LIMIT_DP).toDouble()
            if (rawDeltaSeconds >= 0.004) {
                val speedX = ((nextXDp - pointerTargetOffsetXDp) / deltaSeconds).coerceIn(
                    -introMaxVelocityDp,
                    introMaxVelocityDp,
                )
                val speedY = ((nextYDp - pointerTargetOffsetYDp) / deltaSeconds).coerceIn(
                    -introMaxVelocityDp,
                    introMaxVelocityDp,
                )
                val velocityBlend = 1.0 - exp(-deltaSeconds / 0.032)
                emblemVelocityXDp += (speedX - emblemVelocityXDp) * velocityBlend
                emblemVelocityYDp += (speedY - emblemVelocityYDp) * velocityBlend
            }
            pointerTargetOffsetXDp = nextXDp
            pointerTargetOffsetYDp = nextYDp
        }

        if (internalState.ringsReveal > introRingsRevealSnapGap) {
            idleDriftRemaining = max(idleDriftRemaining, introDefaultIdleDriftSeconds)
        }
        if (reduceMotion) {
            return
        }
        if (dragMode == IntroDragMode.LIFT && pointerTargetProgress < 0.72) {
            domeOscillator.nudgeDragWave(progressVelocity, touchCenterNorm)
        }
        wake()
    }

    fun dragEnded(
        translationDp: Offset,
        predictedDp: Offset,
        velocityDp: Offset,
        viewportWidthDp: Float,
        viewportHeightDp: Float,
    ) {
        if (!isDragging) {
            return
        }
        val activeMode = dragMode
        isDragging = false
        val moved = hypot(translationDp.x.toDouble(), translationDp.y.toDouble()) > introMinTapMoveDp

        if (!moved) {
            if (internalState.progress < INTRO_SHOW_ACTIONS_THRESHOLD.toDouble()) {
                if (!reduceMotion) {
                    domeOscillator.impulse(
                        apexVelocityDeltaDp = -78.0,
                        rippleVelocityDeltaDp = 76.0,
                        centerNorm = domeOscillator.waveCenterNorm,
                    )
                    syncOscillatorIntoState()
                }
                settle(1f)
            } else if (activeMode == IntroDragMode.EMBLEM) {
                tapEmblem()
            } else {
                wake()
            }
            return
        }

        val now = nowSecondsProvider()
        val decay = exp(-max(0.0, now - lastDragTimeSeconds) / 0.045)

        if (activeMode == IntroDragMode.LIFT) {
            val spanDp = introEmblemSpanDp(viewportWidthDp, viewportHeightDp)
            val travelDp = max(
                introLiftMinTravelDp,
                (introEmblemTopYDp(viewportHeightDp, spanDp, 0f) - introEmblemTopYDp(viewportHeightDp, spanDp, 1f)).toDouble(),
            )
            val flingProgressVelocity = (-velocityDp.y.toDouble() / travelDp).coerceIn(
                -introMaxProgressVelocity,
                introMaxProgressVelocity,
            )
            progressVelocity = if (abs(flingProgressVelocity) > abs(progressVelocity * decay)) {
                flingProgressVelocity
            } else {
                progressVelocity * decay
            }
            val upwardPredictedDp = -predictedDp.y.toDouble()
            val shouldExpandToActions = if (dragStartProgress >= INTRO_SHOW_ACTIONS_THRESHOLD.toDouble()) {
                pointerTargetProgress >= 0.68 && predictedDp.y.toDouble() < introActionsDropPredictedDp
            } else {
                pointerTargetProgress >= 0.36 || upwardPredictedDp > introLiftCommitPredictedDp
            }
            pointerTargetOffsetXDp = 0.0
            pointerTargetOffsetYDp = 0.0
            if (!reduceMotion) {
                if (shouldExpandToActions) {
                    domeOscillator.impulse(
                        apexVelocityDeltaDp = -62.0,
                        rippleVelocityDeltaDp = 60.0,
                        centerNorm = domeOscillator.waveCenterNorm,
                    )
                } else if (pointerTargetProgress <= 0.02) {
                    if (translationDp.y > 0f) {
                        val reboundSpeed = (80.0 + translationDp.y.toDouble() * 0.65).coerceIn(80.0, 175.0)
                        domeOscillator.impulse(
                            apexVelocityDeltaDp = -reboundSpeed,
                            rippleVelocityDeltaDp = 96.0,
                            centerNorm = domeOscillator.waveCenterNorm,
                        )
                    } else {
                        domeOscillator.impulse(
                            apexVelocityDeltaDp = 58.0,
                            rippleVelocityDeltaDp = -72.0,
                            centerNorm = domeOscillator.waveCenterNorm,
                        )
                    }
                }
                syncOscillatorIntoState()
            }
            settle(if (shouldExpandToActions) 1f else 0f)
        } else {
            val flingVelocityX = (velocityDp.x.toDouble() * introDragVelocityDamping).coerceIn(
                -introMaxVelocityDp,
                introMaxVelocityDp,
            )
            val flingVelocityY = (velocityDp.y.toDouble() * introDragVelocityDamping).coerceIn(
                -introMaxVelocityDp,
                introMaxVelocityDp,
            )
            emblemVelocityXDp = if (abs(flingVelocityX) > abs(emblemVelocityXDp * decay)) {
                flingVelocityX
            } else {
                emblemVelocityXDp * decay
            }
            emblemVelocityYDp = if (abs(flingVelocityY) > abs(emblemVelocityYDp * decay)) {
                flingVelocityY
            } else {
                emblemVelocityYDp * decay
            }
            pointerTargetOffsetXDp = 0.0
            pointerTargetOffsetYDp = 0.0
            if (
                translationDp.y.toDouble() > introCollapseDragDp &&
                predictedDp.y.toDouble() > introCollapsePredictedDp
            ) {
                settle(0f)
            } else {
                wake()
            }
        }
    }

    fun tapEmblem() {
        internalState.emblemTapCount += 1
        commitFrame()
        if (!reduceMotion) {
            emblemVelocityYDp = emblemTapVelocityDp
            idleDriftRemaining = max(idleDriftRemaining, emblemTapIdleDriftSeconds)
            wake()
        }
    }

    fun cancelDrag() {
        if (!isDragging) {
            return
        }
        isDragging = false
        settle(dragOrigin.toFloat())
    }

    fun settle(target: Float) {
        val clampedTarget = target.coerceIn(0f, 1f).toDouble()
        targetProgress = clampedTarget
        pointerTargetProgress = clampedTarget
        pointerTargetOffsetXDp = 0.0
        pointerTargetOffsetYDp = 0.0
        if (reduceMotion) {
            internalState.progress = clampedTarget
            internalState.offsetXDp = 0.0
            internalState.offsetYDp = 0.0
            internalState.ringsReveal = if (clampedTarget >= INTRO_SHOW_ACTIONS_THRESHOLD.toDouble()) 1.0 else 0.0
            internalState.innerGlowIntensity = targetInnerGlowIntensity(clampedTarget)
            domeOscillator.reset()
            syncOscillatorIntoState()
            progressVelocity = 0.0
            emblemVelocityXDp = 0.0
            emblemVelocityYDp = 0.0
            commitFrame()
            sleepEngine()
            return
        }
        wake()
    }

    fun step(deltaSeconds: Double): Boolean {
        if (reduceMotion) {
            return false
        }
        if (!deltaSeconds.isFinite() || deltaSeconds <= 0.0) {
            return !isSettled
        }
        val elapsed = min(introMaxStepElapsedSeconds, deltaSeconds)

        val steps = if (isGentleDriftOnly) {
            1
        } else {
            max(1, ceil(elapsed * introSubStepFrequencyHz - 0.001).toInt())
        }
        val subStepSeconds = elapsed / steps.toDouble()
        val dragFollowBlend = if (isDragging) {
            1.0 - exp(-subStepSeconds / introDragFollowTimeConstant)
        } else {
            0.0
        }
        val progressMightMove = if (isDragging) {
            abs(pointerTargetProgress - internalState.progress) > introDragProgressSnapDeadband
        } else {
            abs(internalState.progress - targetProgress) > introProgressPosDeadband ||
                abs(progressVelocity) > introProgressVelDeadband
        }
        val needsRingsRevealBlend = internalState.ringsReveal < 1.0 && (
            internalState.progress >= introRingsRevealStartProgress ||
                (isDragging && pointerTargetProgress >= introRingsRevealStartProgress) ||
                (!isDragging && (targetProgress >= introRingsRevealStartProgress || progressVelocity > 0.0))
            )
        val ringsRevealBlend = if (needsRingsRevealBlend) {
            1.0 - exp(-subStepSeconds / 0.18)
        } else {
            -1.0
        }
        val needsGlowBlend = progressMightMove ||
            internalState.innerGlowIntensity != targetInnerGlowIntensity(internalState.progress)
        val innerGlowBlend = if (needsGlowBlend) {
            1.0 - exp(-subStepSeconds / 0.05)
        } else {
            -1.0
        }
        val domeCenterDecay = if (
            domeOscillator.isOscillating &&
            abs(domeOscillator.waveCenterNorm) > 0.002
        ) {
            exp(-subStepSeconds * domeWaveCenterRelaxRate)
        } else {
            0.0
        }

        var springOrRingsMoving = false
        var driftMoving = false
        repeat(steps) {
            val stepFlags = advance(
                state = internalState,
                deltaSeconds = subStepSeconds,
                dragFollowBlend = dragFollowBlend,
                ringsRevealBlend = ringsRevealBlend,
                innerGlowBlend = innerGlowBlend,
                domeCenterDecay = domeCenterDecay,
            )
            if ((stepFlags and motionSpringOrRingsBit) != 0) {
                springOrRingsMoving = true
            }
            driftMoving = (stepFlags and motionDriftBit) != 0
        }
        syncOscillatorIntoState()
        commitFrame()
        if (!springOrRingsMoving && !driftMoving) {
            sleepEngine()
            return false
        }
        isGentleDriftOnly = !springOrRingsMoving && driftMoving
        return true
    }

    private fun advance(
        state: MutableIntroMotionState,
        deltaSeconds: Double,
        dragFollowBlend: Double,
        ringsRevealBlend: Double,
        innerGlowBlend: Double,
        domeCenterDecay: Double,
    ): Int {
        var springOrRingsMoving = false

        if (isDragging) {
            val progressGap = pointerTargetProgress - state.progress
            if (abs(progressGap) > introDragProgressSnapDeadband) {
                state.progress += progressGap * dragFollowBlend
                springOrRingsMoving = true
            } else {
                state.progress = pointerTargetProgress
            }

            val offsetGapX = pointerTargetOffsetXDp - state.offsetXDp
            val offsetGapY = pointerTargetOffsetYDp - state.offsetYDp
            if (abs(offsetGapX) > introDragOffsetSnapDeadbandDp || abs(offsetGapY) > introDragOffsetSnapDeadbandDp) {
                state.offsetXDp += offsetGapX * dragFollowBlend
                state.offsetYDp += offsetGapY * dragFollowBlend
                springOrRingsMoving = true
            } else {
                state.offsetXDp = pointerTargetOffsetXDp
                state.offsetYDp = pointerTargetOffsetYDp
            }
        } else {
            val progressDiff = state.progress - targetProgress
            if (abs(progressDiff) > introProgressPosDeadband || abs(progressVelocity) > introProgressVelDeadband) {
                val acceleration = -INTRO_PROGRESS_SPRING_STIFFNESS * progressDiff -
                    INTRO_PROGRESS_SPRING_DAMPING * progressVelocity
                progressVelocity += acceleration * deltaSeconds
                val nextProgress = state.progress + progressVelocity * deltaSeconds
                if (nextProgress >= 1.0) {
                    val excessVelocity = progressVelocity
                    state.progress = 1.0
                    progressVelocity = 0.0
                    if (excessVelocity > introExcessVelocityThreshold) {
                        emblemVelocityYDp = max(
                            introExcessVelocityMinDp,
                            emblemVelocityYDp - excessVelocity * introExcessVelocityTransfer,
                        )
                        springOrRingsMoving = true
                    }
                } else if (nextProgress <= 0.0) {
                    val impactVelocity = progressVelocity
                    state.progress = 0.0
                    progressVelocity = 0.0
                    if (impactVelocity < -0.08) {
                        val apexImpact = (-impactVelocity * 72.0).coerceIn(55.0, 220.0)
                        val rippleImpact = (impactVelocity * 58.0).coerceIn(-150.0, -52.0)
                        domeOscillator.impulse(
                            apexVelocityDeltaDp = apexImpact,
                            rippleVelocityDeltaDp = rippleImpact,
                            centerNorm = domeOscillator.waveCenterNorm,
                        )
                        springOrRingsMoving = true
                    }
                } else {
                    state.progress = nextProgress
                    springOrRingsMoving = true
                }
            } else {
                state.progress = targetProgress
                progressVelocity = 0.0
            }

            if (
                abs(state.offsetXDp) > introOffsetPosDeadband ||
                abs(emblemVelocityXDp) > introOffsetVelDeadband ||
                abs(state.offsetYDp) > introOffsetPosDeadband ||
                abs(emblemVelocityYDp) > introOffsetVelDeadband
            ) {
                val accelerationX = -INTRO_OFFSET_SPRING_STIFFNESS * state.offsetXDp -
                    INTRO_OFFSET_SPRING_DAMPING * emblemVelocityXDp
                val accelerationY = -INTRO_OFFSET_SPRING_STIFFNESS * state.offsetYDp -
                    INTRO_OFFSET_SPRING_DAMPING * emblemVelocityYDp
                emblemVelocityXDp += accelerationX * deltaSeconds
                emblemVelocityYDp += accelerationY * deltaSeconds
                state.offsetXDp += emblemVelocityXDp * deltaSeconds
                state.offsetYDp += emblemVelocityYDp * deltaSeconds
                springOrRingsMoving = true
            } else {
                state.offsetXDp = 0.0
                state.offsetYDp = 0.0
                emblemVelocityXDp = 0.0
                emblemVelocityYDp = 0.0
            }
        }

        val suppressDomeInStage2 = !isDragging &&
            state.progress >= INTRO_SHOW_ACTIONS_THRESHOLD.toDouble() &&
            targetProgress >= INTRO_SHOW_ACTIONS_THRESHOLD.toDouble() &&
            progressVelocity >= 0.0
        if (suppressDomeInStage2) {
            if (domeOscillator.hasNonZeroState) {
                domeOscillator.reset()
            }
        } else if (domeOscillator.stepSingleSubStep(deltaSeconds = deltaSeconds, centerDecay = domeCenterDecay)) {
            springOrRingsMoving = true
        }

        val appearanceFlags = advanceAppearance(
            state = state,
            deltaSeconds = deltaSeconds,
            ringsRevealBlend = ringsRevealBlend,
            innerGlowBlend = innerGlowBlend,
        )
        return if (springOrRingsMoving) {
            appearanceFlags or motionSpringOrRingsBit
        } else {
            appearanceFlags
        }
    }

    private fun advanceAppearance(
        state: MutableIntroMotionState,
        deltaSeconds: Double,
        ringsRevealBlend: Double,
        innerGlowBlend: Double,
    ): Int {
        var flags = 0

        if (state.progress >= introRingsRevealStartProgress) {
            if (state.ringsReveal < 1.0) {
                val gap = 1.0 - state.ringsReveal
                val resolvedRingsRevealBlend = if (ringsRevealBlend >= 0.0) {
                    ringsRevealBlend
                } else {
                    1.0 - exp(-deltaSeconds / 0.18)
                }
                state.ringsReveal = min(1.0, state.ringsReveal + max(deltaSeconds * 1.4, gap * resolvedRingsRevealBlend))
                if (gap < introRingsRevealSnapGap) {
                    state.ringsReveal = 1.0
                } else {
                    flags = flags or motionSpringOrRingsBit
                }
                idleDriftRemaining = max(idleDriftRemaining, introDefaultIdleDriftSeconds)
            }
        } else if (state.ringsReveal > 0.0) {
            state.ringsReveal = max(0.0, state.ringsReveal - deltaSeconds / 0.36)
            flags = flags or motionSpringOrRingsBit
        }

        if (!isDragging && state.ringsReveal > 0.01 && idleDriftRemaining > 0.0) {
            state.driftTime += deltaSeconds
            idleDriftRemaining = max(0.0, idleDriftRemaining - deltaSeconds)
            flags = flags or motionDriftBit
        }

        val desiredInnerGlow = targetInnerGlowIntensity(state.progress)
        val innerGlowGap = desiredInnerGlow - state.innerGlowIntensity
        if (innerGlowGap != 0.0) {
            val resolvedInnerGlowBlend = if (innerGlowBlend >= 0.0) {
                innerGlowBlend
            } else {
                1.0 - exp(-deltaSeconds / 0.05)
            }
            state.innerGlowIntensity += innerGlowGap * resolvedInnerGlowBlend
            if (abs(desiredInnerGlow - state.innerGlowIntensity) > introInnerGlowSnapThreshold) {
                flags = flags or motionSpringOrRingsBit
            } else {
                state.innerGlowIntensity = desiredInnerGlow
            }
        }

        return flags
    }

    private fun targetInnerGlowIntensity(progressValue: Double): Double {
        val liftFade = 1.0 - introSmoothStepDouble(0.62, 0.94, progressValue)
        val activeLevel = if (isDragging || progressValue > 0.005) 0.90 else introInitialInnerGlowIntensity
        val dragGlow = if (isDragging) 0.16 * introSmoothStepDouble(0.86, 0.96, progressValue) else 0.0
        return max(activeLevel * liftFade, dragGlow)
    }

    private fun syncOscillatorIntoState() {
        internalState.domeApexOffsetDp = domeOscillator.apexOffsetDp
        internalState.domeRippleOffsetDp = domeOscillator.rippleOffsetDp
        internalState.domeWaveCenterNorm = domeOscillator.waveCenterNorm
    }

    private fun commitFrame() {
        val current = mutableFrame.value
        if (
            current.progress == internalState.progress.toFloat() &&
            current.ringsReveal == internalState.ringsReveal.toFloat() &&
            current.innerGlowIntensity == internalState.innerGlowIntensity.toFloat() &&
            current.offsetXDp == internalState.offsetXDp.toFloat() &&
            current.offsetYDp == internalState.offsetYDp.toFloat() &&
            current.driftTime == internalState.driftTime.toFloat() &&
            current.emblemTapCount == internalState.emblemTapCount &&
            current.domeApexOffsetDp == internalState.domeApexOffsetDp.toFloat() &&
            current.domeRippleOffsetDp == internalState.domeRippleOffsetDp.toFloat() &&
            current.domeWaveCenterNorm == internalState.domeWaveCenterNorm.toFloat()
        ) {
            return
        }
        mutableFrame.value = internalState.toImmutable()
    }

    private fun wake() {
        if (reduceMotion) {
            return
        }
        isSettled = false
        isGentleDriftOnly = false
        wakeSignal.trySend(Unit)
    }

    private fun sleepEngine() {
        isSettled = true
        isGentleDriftOnly = false
    }
}

@Composable
fun rememberIntroMotionEngine(): IntroMotionEngine = remember { IntroMotionEngine() }

@Composable
internal fun IntroShieldRingsLayer(
    spanDp: Float,
    stage2CenterYPx: Float,
    amountProvider: () -> Float,
    driftTimeProvider: () -> Float,
    isDark: Boolean,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current.density
    val baseRadiusPx = max(introMinRadiusClampDp, introEmblemRadiusDp(spanDp, 1f)) * density
    val ringAccentBlue = if (isDark) Color(0xFF47B3FF) else Color(0xFF146BE6)
    val ringHighlightBlue = if (isDark) Color(0xFFE0F5FF) else Color(0xFF3394F5)
    val currentStage2CenterYPx = rememberUpdatedState(stage2CenterYPx)
    val currentAmountProvider = rememberUpdatedState(amountProvider)
    val currentDriftTimeProvider = rememberUpdatedState(driftTimeProvider)

    val ringsDrawModifier = remember(isDark, ringAccentBlue, ringHighlightBlue, baseRadiusPx, density) {
        Modifier.drawWithCache {
            val innerRingStroke = Stroke(width = 1.2f * density, cap = StrokeCap.Round)
            val middleRingTopStroke = Stroke(width = 1.5f * density, cap = StrokeCap.Round)
            val middleRingSideStroke = Stroke(width = 1.05f * density, cap = StrokeCap.Round)
            val outerRingStroke = Stroke(width = 0.85f * density, cap = StrokeCap.Round)
            val dotRimStroke = Stroke(width = 0.9f * density)

            val ambientGlowBrush = Brush.radialGradient(
                0.42f to ringAccentBlue.copy(alpha = if (isDark) 0.16f else 0.10f),
                0.74f to ringAccentBlue.copy(alpha = if (isDark) 0.06f else 0.035f),
                1.0f to Color.Transparent,
                center = Offset.Zero,
                radius = ringsCanonicalRadius,
            )

            val innerRingCanonicalRadius = baseRadiusPx * 1.28f
            val innerRingTopLeft = Offset(-innerRingCanonicalRadius, -innerRingCanonicalRadius)
            val innerRingSize = Size(innerRingCanonicalRadius * 2f, innerRingCanonicalRadius * 2f)
            val innerRingBrush = Brush.verticalGradient(
                0.0f to ringHighlightBlue.copy(alpha = if (isDark) 0.42f else 0.44f),
                0.58f to ringAccentBlue.copy(alpha = if (isDark) 0.24f else 0.26f),
                1.0f to Color.Transparent,
                startY = -innerRingCanonicalRadius,
                endY = innerRingCanonicalRadius * 0.42f,
            )

            val middleRingCanonicalRadius = baseRadiusPx * 1.62f
            val middleRingTopLeft = Offset(-middleRingCanonicalRadius, -middleRingCanonicalRadius)
            val middleRingSize = Size(middleRingCanonicalRadius * 2f, middleRingCanonicalRadius * 2f)
            val middleRingTopBrush = Brush.horizontalGradient(
                0.0f to Color.Transparent,
                0.5f to ringHighlightBlue.copy(alpha = if (isDark) 0.52f else 0.50f),
                1.0f to Color.Transparent,
                startX = -middleRingCanonicalRadius * 0.78f,
                endX = middleRingCanonicalRadius * 0.78f,
            )
            val middleRingSideBrush = Brush.verticalGradient(
                0.0f to ringAccentBlue.copy(alpha = if (isDark) 0.30f else 0.28f),
                1.0f to Color.Transparent,
                startY = -middleRingCanonicalRadius * 0.52f,
                endY = middleRingCanonicalRadius * 0.52f,
            )

            val outerRingCanonicalRadius = baseRadiusPx * 1.98f
            val outerRingTopLeft = Offset(-outerRingCanonicalRadius, -outerRingCanonicalRadius)
            val outerRingSize = Size(outerRingCanonicalRadius * 2f, outerRingCanonicalRadius * 2f)
            val outerRingBrush = Brush.verticalGradient(
                0.0f to ringAccentBlue.copy(alpha = if (isDark) 0.20f else 0.18f),
                0.60f to ringAccentBlue.copy(alpha = if (isDark) 0.10f else 0.09f),
                1.0f to Color.Transparent,
                startY = -outerRingCanonicalRadius,
                endY = outerRingCanonicalRadius * 0.22f,
            )

            val dotGlowBrush = Brush.radialGradient(
                0.0f to ringAccentBlue.copy(alpha = if (isDark) 0.44f else 0.30f),
                1.0f to Color.Transparent,
                center = Offset.Zero,
                radius = ringsCanonicalRadius,
            )
            val dotCoreBaseColor = if (isDark) Color(0xFFE6F7FF) else Color.White
            val dotCoreBaseAlpha = if (isDark) 0.92f else 0.96f
            val dotRimBaseAlpha = if (isDark) 0.55f else 0.72f

            onDrawBehind {
                val amount = currentAmountProvider.value()
                if (amount <= 0.001f || size.width <= 0f || size.height <= 0f) {
                    return@onDrawBehind
                }
                val clampedAmount = amount.coerceIn(0f, 1f)
                val driftTime = currentDriftTimeProvider.value()
                val centerX = size.width * 0.5f
                val centerY = currentStage2CenterYPx.value

                translate(left = centerX, top = centerY) {
                    val ambientGlowRadius = baseRadiusPx * (1.88f + 0.05f * sin(driftTime * 0.8f))
                    val ambientGlowScale = ambientGlowRadius / ringsCanonicalRadius
                    scale(scaleX = ambientGlowScale, scaleY = ambientGlowScale, pivot = Offset.Zero) {
                        drawCircle(
                            brush = ambientGlowBrush,
                            radius = ringsCanonicalRadius,
                            center = Offset.Zero,
                            alpha = clampedAmount,
                        )
                    }

                    val innerRingReveal = introSmoothStep(0f, 0.46f, amount)
                    val innerRingRadius = baseRadiusPx * (1.28f + 0.03f * sin(driftTime * 0.95f)) * (0.86f + 0.14f * innerRingReveal)
                    if (innerRingReveal > 0.005f) {
                        val innerRingScale = innerRingRadius / innerRingCanonicalRadius
                        val clampedInnerRingReveal = innerRingReveal.coerceIn(0f, 1f)
                        scale(scaleX = innerRingScale, scaleY = innerRingScale, pivot = Offset.Zero) {
                            drawArc(
                                brush = innerRingBrush,
                                startAngle = 160f,
                                sweepAngle = 220f,
                                useCenter = false,
                                topLeft = innerRingTopLeft,
                                size = innerRingSize,
                                alpha = clampedInnerRingReveal,
                                style = innerRingStroke,
                            )
                        }
                    }

                    val middleRingReveal = introSmoothStep(0.10f, 0.60f, amount)
                    val middleRingRadius = baseRadiusPx * (1.62f + 0.04f * sin(driftTime * 0.85f + 1.1f)) * (0.84f + 0.16f * middleRingReveal)
                    if (middleRingReveal > 0.005f) {
                        val middleRingScale = middleRingRadius / middleRingCanonicalRadius
                        val clampedMiddleRingReveal = middleRingReveal.coerceIn(0f, 1f)
                        scale(scaleX = middleRingScale, scaleY = middleRingScale, pivot = Offset.Zero) {
                            drawArc(
                                brush = middleRingTopBrush,
                                startAngle = 222f,
                                sweepAngle = 96f,
                                useCenter = false,
                                topLeft = middleRingTopLeft,
                                size = middleRingSize,
                                alpha = clampedMiddleRingReveal,
                                style = middleRingTopStroke,
                            )
                            drawArc(
                                brush = middleRingSideBrush,
                                startAngle = 152f,
                                sweepAngle = 56f,
                                useCenter = false,
                                topLeft = middleRingTopLeft,
                                size = middleRingSize,
                                alpha = clampedMiddleRingReveal,
                                style = middleRingSideStroke,
                            )
                            drawArc(
                                brush = middleRingSideBrush,
                                startAngle = 332f,
                                sweepAngle = 56f,
                                useCenter = false,
                                topLeft = middleRingTopLeft,
                                size = middleRingSize,
                                alpha = clampedMiddleRingReveal,
                                style = middleRingSideStroke,
                            )
                        }
                    }

                    val outerRingReveal = introSmoothStep(0.22f, 0.76f, amount)
                    val outerRingRadius = baseRadiusPx * (1.98f + 0.05f * sin(driftTime * 0.72f + 2.3f)) * (0.84f + 0.16f * outerRingReveal)
                    if (outerRingReveal > 0.005f) {
                        val outerRingScale = outerRingRadius / outerRingCanonicalRadius
                        val clampedOuterRingReveal = outerRingReveal.coerceIn(0f, 1f)
                        scale(scaleX = outerRingScale, scaleY = outerRingScale, pivot = Offset.Zero) {
                            drawArc(
                                brush = outerRingBrush,
                                startAngle = 172f,
                                sweepAngle = 196f,
                                useCenter = false,
                                topLeft = outerRingTopLeft,
                                size = outerRingSize,
                                alpha = clampedOuterRingReveal,
                                style = outerRingStroke,
                            )
                        }
                    }

                    for (index in introRingAccentDots.indices) {
                        val dot = introRingAccentDots[index]
                        val dotReveal = introSmoothStep(dot.delay, 0.50f + dot.delay, amount)
                        if (dotReveal <= 0.005f) {
                            continue
                        }
                        val clampedDotReveal = dotReveal.coerceIn(0f, 1f)
                        val ringRadius = if (dot.ringFactor < 1.45f) innerRingRadius else middleRingRadius
                        val driftAngle = dot.angleRadians + 0.038f * sin(driftTime * 0.9f + dot.phase)
                        val dotOffsetX = cos(driftAngle) * ringRadius
                        val dotOffsetY = sin(driftAngle) * ringRadius
                        val dotCoreRadius = dot.radiusDp * density * (0.55f + 0.45f * dotReveal)
                        val dotGlowRadius = dotCoreRadius * 3.1f
                        val dotGlowScale = dotGlowRadius / ringsCanonicalRadius

                        translate(left = dotOffsetX, top = dotOffsetY) {
                            scale(scaleX = dotGlowScale, scaleY = dotGlowScale, pivot = Offset.Zero) {
                                drawCircle(
                                    brush = dotGlowBrush,
                                    radius = ringsCanonicalRadius,
                                    center = Offset.Zero,
                                    alpha = clampedDotReveal,
                                )
                            }
                            drawCircle(
                                color = dotCoreBaseColor,
                                radius = dotCoreRadius,
                                center = Offset.Zero,
                                alpha = dotCoreBaseAlpha * clampedDotReveal,
                            )
                            drawCircle(
                                color = ringAccentBlue,
                                radius = dotCoreRadius,
                                center = Offset.Zero,
                                alpha = dotRimBaseAlpha * clampedDotReveal,
                                style = dotRimStroke,
                            )
                        }
                    }
                }
            }
        }
    }

    Spacer(
        modifier = modifier
            .semantics { hideFromAccessibility() }
            .then(ringsDrawModifier),
    )
}
