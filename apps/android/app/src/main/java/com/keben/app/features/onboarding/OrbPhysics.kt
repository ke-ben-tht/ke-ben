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

const val OrbHaloRevealStart: Float = 0.82f
const val OrbShowActionsThreshold: Float = 0.90f
const val OrbProgressSpringStiffness: Double = 180.0
const val OrbProgressSpringDamping: Double = 24.2
const val OrbOffsetSpringStiffness: Double = 215.0
const val OrbOffsetSpringDamping: Double = 22.0
const val OrbDragRubberBandLimitDp: Float = 76f
const val OrbTopOvershootLimitDp: Float = 30f
const val OrbBottomOvershootLimitDp: Float = 22f

private const val physicsNanosPerSecond = 1_000_000_000.0
private const val orbTapVelocityDp = -210.0
private const val orbTapIdleDriftSeconds = 0.65
private const val orbDefaultIdleDriftSeconds = 0.40
private const val orbInitialCharge = 0.62
private const val orbMinTapMoveDp = 8.0
private const val orbLiftMinTravelDp = 120.0
private const val orbCollapseDragDp = 150.0
private const val orbCollapsePredictedDp = 260.0
private const val orbHubDropPredictedDp = 220.0
private const val orbLiftCommitPredictedDp = 160.0
private const val orbMaxVelocityDp = 900.0
private const val orbMaxProgressVelocity = 5.0
private const val orbDragVelocityDamping = 0.42
private const val orbExcessVelocityThreshold = 0.10
private const val orbExcessVelocityTransfer = 56.0
private const val orbExcessVelocityMinDp = -220.0
private const val orbDragFollowTimeConstant = 0.024
private const val orbDragProgressSnapDeadband = 0.0002
private const val orbDragOffsetSnapDeadbandDp = 0.08
private const val orbMaxStepElapsedSeconds = 0.05
private const val orbSubStepFrequencyHz = 120.0
private const val orbBloomStartProgress = 0.84
private const val orbBloomSnapGap = 0.004
private const val orbChargeSnapThreshold = 0.004
private const val orbProgressPosDeadband = 0.0004
private const val orbProgressVelDeadband = 0.004
private const val orbOffsetPosDeadband = 0.12
private const val orbOffsetVelDeadband = 1.0
private const val orbMinRadiusClampDp = 22f
private const val motionSpringOrBloomBit = 1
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
private const val domeOscillatorSubStepMaxDt = 1.0 / 120.0
private const val haloCanonicalRadius = 100f

@Immutable
private data class ShieldHaloNode(
    val ringFactor: Float,
    val angleRadians: Float,
    val radiusDp: Float,
    val delay: Float,
    val phase: Float,
)

private val shieldHaloNodes: List<ShieldHaloNode> = listOf(
    ShieldHaloNode(ringFactor = 1.62f, angleRadians = (208.0 * PI / 180.0).toFloat(), radiusDp = 3.1f, delay = 0.14f, phase = 0.4f),
    ShieldHaloNode(ringFactor = 1.28f, angleRadians = (236.0 * PI / 180.0).toFloat(), radiusDp = 3.7f, delay = 0.08f, phase = 1.9f),
    ShieldHaloNode(ringFactor = 1.28f, angleRadians = (304.0 * PI / 180.0).toFloat(), radiusDp = 3.7f, delay = 0.08f, phase = 3.6f),
    ShieldHaloNode(ringFactor = 1.62f, angleRadians = (332.0 * PI / 180.0).toFloat(), radiusDp = 3.1f, delay = 0.14f, phase = 5.1f),
)

fun orbSmoothStep(edge0: Float, edge1: Float, value: Float): Float {
    if (edge1 <= edge0) {
        return if (value >= edge1) 1f else 0f
    }
    val ratio = ((value - edge0) / (edge1 - edge0)).coerceIn(0f, 1f)
    return ratio * ratio * (3f - 2f * ratio)
}

private fun orbSmoothStepDouble(edge0: Double, edge1: Double, value: Double): Double {
    if (edge1 <= edge0) {
        return if (value >= edge1) 1.0 else 0.0
    }
    val ratio = ((value - edge0) / (edge1 - edge0)).coerceIn(0.0, 1.0)
    return ratio * ratio * (3.0 - 2.0 * ratio)
}

fun orbSpanDp(widthDp: Float, heightDp: Float): Float {
    return min(widthDp, heightDp * 0.56f)
}

fun orbBaseYDp(heightDp: Float, progress: Float): Float {
    return heightDp * (1.03f - 0.72f * progress)
}

fun orbRadiusDp(spanDp: Float, progress: Float): Float {
    return spanDp * (0.58f - 0.455f * orbSmoothStep(0.20f, 0.98f, progress))
}

fun orbTopYDp(heightDp: Float, spanDp: Float, progress: Float): Float {
    return orbBaseYDp(heightDp, progress) - max(orbMinRadiusClampDp, orbRadiusDp(spanDp, progress))
}

fun orbStage2DiameterDp(spanDp: Float): Float {
    return max(spanDp * 0.25f, 92f)
}

fun orbLiftProgress(edgeYDp: Float, heightDp: Float, spanDp: Float): Float {
    if (edgeYDp >= orbTopYDp(heightDp, spanDp, 0f)) {
        return 0f
    }
    if (edgeYDp <= orbTopYDp(heightDp, spanDp, 1f)) {
        return 1f
    }
    var lower = 0.0
    var upper = 1.0
    repeat(12) {
        val middle = (lower + upper) * 0.5
        if (orbTopYDp(heightDp, spanDp, middle.toFloat()) > edgeYDp) {
            lower = middle
        } else {
            upper = middle
        }
    }
    return ((lower + upper) * 0.5).toFloat()
}

fun orbRubberBand(delta: Float, limit: Float): Float {
    if (limit <= 0f) {
        return 0f
    }
    val absDelta = abs(delta)
    val clamped = (absDelta * limit) / (absDelta + limit * 1.15f)
    return if (delta < 0f) -clamped else clamped
}

@Immutable
data class OrbFrame(
    val progress: Float = 0f,
    val bloom: Float = 0f,
    val charge: Float = orbInitialCharge.toFloat(),
    val offsetXDp: Float = 0f,
    val offsetYDp: Float = 0f,
    val driftTime: Float = 0f,
    val orbTapCount: Int = 0,
    val domeApexOffsetDp: Float = 0f,
    val domeRippleOffsetDp: Float = 0f,
    val domeWaveCenterNorm: Float = 0f,
) {
    val showsActions: Boolean
        get() = progress >= OrbShowActionsThreshold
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
        val clampedTotal = min(orbMaxStepElapsedSeconds, deltaSeconds)
        if (!isOscillating) {
            if (hasNonZeroState) {
                reset()
            }
            return false
        }
        val subSteps = max(1, ceil(clampedTotal / domeOscillatorSubStepMaxDt - 0.001).toInt())
        val dt = clampedTotal / subSteps.toDouble()
        val centerDecay = if (abs(waveCenterNorm) > 0.002) {
            exp(-dt * domeWaveCenterRelaxRate)
        } else {
            0.0
        }
        var active = false

        repeat(subSteps) {
            active = stepSingleSubStep(dt = dt, centerDecay = centerDecay)
            if (!active) {
                return false
            }
        }
        return active
    }

    internal fun stepSingleSubStep(dt: Double, centerDecay: Double): Boolean {
        if (!isOscillating) {
            if (hasNonZeroState) {
                reset()
            }
            return false
        }

        val apexActive = abs(apexOffsetDp) >= domeOffsetDeadbandDp ||
            abs(apexVelocityDp) >= domeVelocityDeadbandDp
        if (apexActive) {
            val apexAccel = -domeApexStiffness * apexOffsetDp - domeApexDamping * apexVelocityDp
            apexVelocityDp = (apexVelocityDp + apexAccel * dt).coerceIn(
                -domeApexMaxVelocityDp,
                domeApexMaxVelocityDp,
            )
            apexOffsetDp = (apexOffsetDp + apexVelocityDp * dt).coerceIn(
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
            val rippleAccel = -domeRippleStiffness * rippleOffsetDp - domeRippleDamping * rippleVelocityDp
            rippleVelocityDp = (rippleVelocityDp + rippleAccel * dt).coerceIn(
                -domeRippleMaxVelocityDp,
                domeRippleMaxVelocityDp,
            )
            rippleOffsetDp = (rippleOffsetDp + rippleVelocityDp * dt).coerceIn(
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
                exp(-dt * domeWaveCenterRelaxRate)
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

private enum class OrbDragMode {
    LIFT,
    ORB,
}

private data class OrbMutableState(
    var progress: Double = 0.0,
    var bloom: Double = 0.0,
    var charge: Double = orbInitialCharge,
    var offsetXDp: Double = 0.0,
    var offsetYDp: Double = 0.0,
    var driftTime: Double = 0.0,
    var orbTapCount: Int = 0,
    var domeApexOffsetDp: Double = 0.0,
    var domeRippleOffsetDp: Double = 0.0,
    var domeWaveCenterNorm: Double = 0.0,
) {
    fun toImmutable(): OrbFrame = OrbFrame(
        progress = progress.toFloat(),
        bloom = bloom.toFloat(),
        charge = charge.toFloat(),
        offsetXDp = offsetXDp.toFloat(),
        offsetYDp = offsetYDp.toFloat(),
        driftTime = driftTime.toFloat(),
        orbTapCount = orbTapCount,
        domeApexOffsetDp = domeApexOffsetDp.toFloat(),
        domeRippleOffsetDp = domeRippleOffsetDp.toFloat(),
        domeWaveCenterNorm = domeWaveCenterNorm.toFloat(),
    )
}

@Stable
class OrbPhysicsEngine(
    private val nowSecondsProvider: () -> Double = { System.nanoTime() / physicsNanosPerSecond },
) {
    private val mutableFrame = MutableStateFlow(OrbFrame())
    val frame: StateFlow<OrbFrame> = mutableFrame.asStateFlow()

    val currentFrame: OrbFrame
        get() = mutableFrame.value

    val progress: Float
        get() = mutableFrame.value.progress

    val showsActions: Boolean
        get() = mutableFrame.value.showsActions

    val bloom: Float
        get() = mutableFrame.value.bloom

    val charge: Float
        get() = mutableFrame.value.charge

    val offsetXDp: Float
        get() = mutableFrame.value.offsetXDp

    val offsetYDp: Float
        get() = mutableFrame.value.offsetYDp

    val driftTime: Float
        get() = mutableFrame.value.driftTime

    val orbTapCount: Int
        get() = mutableFrame.value.orbTapCount

    var isSettled: Boolean = true
        private set

    internal val wakeSignal: Channel<Unit> = Channel(Channel.CONFLATED)

    private var internalState: OrbMutableState = OrbMutableState()
    private val domeOscillator: ParabolicDampedOscillator = ParabolicDampedOscillator()
    private var isActive: Boolean = true
    private var reduceMotion: Boolean = false
    private var isGentleDriftOnly: Boolean = false

    private var targetProgress: Double = 0.0
    private var pointerTargetProgress: Double = 0.0
    private var pointerTargetOffsetXDp: Double = 0.0
    private var pointerTargetOffsetYDp: Double = 0.0
    private var progressVelocity: Double = 0.0
    private var orbVelocityXDp: Double = 0.0
    private var orbVelocityYDp: Double = 0.0
    private var idleDriftRemaining: Double = 0.0
    private var isDragging: Boolean = false
    private var dragMode: OrbDragMode = OrbDragMode.LIFT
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
        val spanDp = orbSpanDp(viewportWidthDp, viewportHeightDp)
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
            val orbCenterX = viewportWidthDp * 0.5 + currentOffsetX
            val orbCenterY = orbBaseYDp(viewportHeightDp, currentProgress.toFloat()).toDouble() + currentOffsetY
            val orbRadius = orbRadiusDp(spanDp, currentProgress.toFloat()).toDouble()
            val distanceToOrb = hypot(
                startLocationDp.x.toDouble() - orbCenterX,
                startLocationDp.y.toDouble() - orbCenterY,
            )
            dragMode = if (
                currentProgress >= OrbShowActionsThreshold.toDouble() &&
                distanceToOrb <= max(orbRadius + 44.0, 88.0)
            ) {
                OrbDragMode.ORB
            } else {
                OrbDragMode.LIFT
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
            orbVelocityXDp = 0.0
            orbVelocityYDp = 0.0
            lastDragTimeSeconds = nowSecondsProvider()
        }

        val now = nowSecondsProvider()
        val rawDt = now - lastDragTimeSeconds
        val dt = rawDt.coerceIn(0.001, 0.025)
        lastDragTimeSeconds = now

        if (dragMode == OrbDragMode.LIFT) {
            val targetYDp = orbTopYDp(viewportHeightDp, spanDp, dragStartProgress.toFloat()) + translationDp.y
            val nextProgress = orbLiftProgress(targetYDp, viewportHeightDp, spanDp).toDouble()
            if (rawDt >= 0.004) {
                val rawVel = ((nextProgress - pointerTargetProgress) / dt).coerceIn(
                    -orbMaxProgressVelocity,
                    orbMaxProgressVelocity,
                )
                val velocityBlend = 1.0 - exp(-dt / 0.032)
                progressVelocity += (rawVel - progressVelocity) * velocityBlend
            }
            pointerTargetProgress = nextProgress

            if (nextProgress == 0.0 || nextProgress == 1.0) {
                val overshootDp = targetYDp - orbTopYDp(viewportHeightDp, spanDp, nextProgress.toFloat())
                val clampLimitDp = if (nextProgress == 1.0) {
                    OrbTopOvershootLimitDp
                } else {
                    OrbBottomOvershootLimitDp
                }
                pointerTargetOffsetXDp = 0.0
                pointerTargetOffsetYDp = orbRubberBand(overshootDp, clampLimitDp).toDouble()
            } else {
                pointerTargetOffsetXDp = 0.0
                pointerTargetOffsetYDp = 0.0
            }
        } else {
            val rawXDp = (dragStartOffsetXDp + translationDp.x).toFloat()
            val rawYDp = (dragStartOffsetYDp + translationDp.y).toFloat()
            val nextXDp = orbRubberBand(rawXDp, OrbDragRubberBandLimitDp).toDouble()
            val nextYDp = orbRubberBand(rawYDp, OrbDragRubberBandLimitDp).toDouble()
            if (rawDt >= 0.004) {
                val speedX = ((nextXDp - pointerTargetOffsetXDp) / dt).coerceIn(
                    -orbMaxVelocityDp,
                    orbMaxVelocityDp,
                )
                val speedY = ((nextYDp - pointerTargetOffsetYDp) / dt).coerceIn(
                    -orbMaxVelocityDp,
                    orbMaxVelocityDp,
                )
                val velocityBlend = 1.0 - exp(-dt / 0.032)
                orbVelocityXDp += (speedX - orbVelocityXDp) * velocityBlend
                orbVelocityYDp += (speedY - orbVelocityYDp) * velocityBlend
            }
            pointerTargetOffsetXDp = nextXDp
            pointerTargetOffsetYDp = nextYDp
        }

        if (internalState.bloom > orbBloomSnapGap) {
            idleDriftRemaining = max(idleDriftRemaining, orbDefaultIdleDriftSeconds)
        }
        if (reduceMotion) {
            return
        }
        if (dragMode == OrbDragMode.LIFT && pointerTargetProgress < 0.72) {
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
        val moved = hypot(translationDp.x.toDouble(), translationDp.y.toDouble()) > orbMinTapMoveDp

        if (!moved) {
            if (internalState.progress < OrbShowActionsThreshold.toDouble()) {
                if (!reduceMotion) {
                    domeOscillator.impulse(
                        apexVelocityDeltaDp = -78.0,
                        rippleVelocityDeltaDp = 76.0,
                        centerNorm = domeOscillator.waveCenterNorm,
                    )
                    syncOscillatorIntoState()
                }
                settle(1f)
            } else if (activeMode == OrbDragMode.ORB) {
                tapOrb()
            } else {
                wake()
            }
            return
        }

        val now = nowSecondsProvider()
        val decay = exp(-max(0.0, now - lastDragTimeSeconds) / 0.045)

        if (activeMode == OrbDragMode.LIFT) {
            val spanDp = orbSpanDp(viewportWidthDp, viewportHeightDp)
            val travelDp = max(
                orbLiftMinTravelDp,
                (orbTopYDp(viewportHeightDp, spanDp, 0f) - orbTopYDp(viewportHeightDp, spanDp, 1f)).toDouble(),
            )
            val nativeProgressVel = (-velocityDp.y.toDouble() / travelDp).coerceIn(
                -orbMaxProgressVelocity,
                orbMaxProgressVelocity,
            )
            progressVelocity = if (abs(nativeProgressVel) > abs(progressVelocity * decay)) {
                nativeProgressVel
            } else {
                progressVelocity * decay
            }
            val upwardPredictedDp = -predictedDp.y.toDouble()
            val goHub = if (dragStartProgress >= OrbShowActionsThreshold.toDouble()) {
                pointerTargetProgress >= 0.68 && predictedDp.y.toDouble() < orbHubDropPredictedDp
            } else {
                pointerTargetProgress >= 0.36 || upwardPredictedDp > orbLiftCommitPredictedDp
            }
            pointerTargetOffsetXDp = 0.0
            pointerTargetOffsetYDp = 0.0
            if (!reduceMotion) {
                if (goHub) {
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
            settle(if (goHub) 1f else 0f)
        } else {
            val nativeVelX = (velocityDp.x.toDouble() * orbDragVelocityDamping).coerceIn(
                -orbMaxVelocityDp,
                orbMaxVelocityDp,
            )
            val nativeVelY = (velocityDp.y.toDouble() * orbDragVelocityDamping).coerceIn(
                -orbMaxVelocityDp,
                orbMaxVelocityDp,
            )
            orbVelocityXDp = if (abs(nativeVelX) > abs(orbVelocityXDp * decay)) {
                nativeVelX
            } else {
                orbVelocityXDp * decay
            }
            orbVelocityYDp = if (abs(nativeVelY) > abs(orbVelocityYDp * decay)) {
                nativeVelY
            } else {
                orbVelocityYDp * decay
            }
            pointerTargetOffsetXDp = 0.0
            pointerTargetOffsetYDp = 0.0
            if (
                translationDp.y.toDouble() > orbCollapseDragDp &&
                predictedDp.y.toDouble() > orbCollapsePredictedDp
            ) {
                settle(0f)
            } else {
                wake()
            }
        }
    }

    fun tapOrb() {
        internalState.orbTapCount += 1
        commitFrame()
        if (!reduceMotion) {
            orbVelocityYDp = orbTapVelocityDp
            idleDriftRemaining = max(idleDriftRemaining, orbTapIdleDriftSeconds)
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
            internalState.bloom = if (clampedTarget >= OrbShowActionsThreshold.toDouble()) 1.0 else 0.0
            internalState.charge = targetCharge(clampedTarget)
            domeOscillator.reset()
            syncOscillatorIntoState()
            progressVelocity = 0.0
            orbVelocityXDp = 0.0
            orbVelocityYDp = 0.0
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
        val elapsed = min(orbMaxStepElapsedSeconds, deltaSeconds)

        val steps = if (isGentleDriftOnly) {
            1
        } else {
            max(1, ceil(elapsed * orbSubStepFrequencyHz - 0.001).toInt())
        }
        val dt = elapsed / steps.toDouble()
        val dragFollowBlend = if (isDragging) {
            1.0 - exp(-dt / orbDragFollowTimeConstant)
        } else {
            0.0
        }
        val progressMightMove = if (isDragging) {
            abs(pointerTargetProgress - internalState.progress) > orbDragProgressSnapDeadband
        } else {
            abs(internalState.progress - targetProgress) > orbProgressPosDeadband ||
                abs(progressVelocity) > orbProgressVelDeadband
        }
        val needsBloomBlend = internalState.bloom < 1.0 && (
            internalState.progress >= orbBloomStartProgress ||
                (isDragging && pointerTargetProgress >= orbBloomStartProgress) ||
                (!isDragging && (targetProgress >= orbBloomStartProgress || progressVelocity > 0.0))
            )
        val bloomBlend = if (needsBloomBlend) {
            1.0 - exp(-dt / 0.18)
        } else {
            -1.0
        }
        val needsChargeBlend = progressMightMove ||
            internalState.charge != targetCharge(internalState.progress)
        val chargeBlend = if (needsChargeBlend) {
            1.0 - exp(-dt / 0.05)
        } else {
            -1.0
        }
        val domeCenterDecay = if (
            domeOscillator.isOscillating &&
            abs(domeOscillator.waveCenterNorm) > 0.002
        ) {
            exp(-dt * domeWaveCenterRelaxRate)
        } else {
            0.0
        }

        var springOrBloomMoving = false
        var driftMoving = false
        repeat(steps) {
            val stepFlags = advance(
                state = internalState,
                dt = dt,
                dragFollowBlend = dragFollowBlend,
                bloomBlend = bloomBlend,
                chargeBlend = chargeBlend,
                domeCenterDecay = domeCenterDecay,
            )
            if ((stepFlags and motionSpringOrBloomBit) != 0) {
                springOrBloomMoving = true
            }
            driftMoving = (stepFlags and motionDriftBit) != 0
        }
        syncOscillatorIntoState()
        commitFrame()
        if (!springOrBloomMoving && !driftMoving) {
            sleepEngine()
            return false
        }
        isGentleDriftOnly = !springOrBloomMoving && driftMoving
        return true
    }

    private fun advance(
        state: OrbMutableState,
        dt: Double,
        dragFollowBlend: Double,
        bloomBlend: Double,
        chargeBlend: Double,
        domeCenterDecay: Double,
    ): Int {
        var springOrBloomMoving = false

        if (isDragging) {
            val progressGap = pointerTargetProgress - state.progress
            if (abs(progressGap) > orbDragProgressSnapDeadband) {
                state.progress += progressGap * dragFollowBlend
                springOrBloomMoving = true
            } else {
                state.progress = pointerTargetProgress
            }

            val offsetGapX = pointerTargetOffsetXDp - state.offsetXDp
            val offsetGapY = pointerTargetOffsetYDp - state.offsetYDp
            if (abs(offsetGapX) > orbDragOffsetSnapDeadbandDp || abs(offsetGapY) > orbDragOffsetSnapDeadbandDp) {
                state.offsetXDp += offsetGapX * dragFollowBlend
                state.offsetYDp += offsetGapY * dragFollowBlend
                springOrBloomMoving = true
            } else {
                state.offsetXDp = pointerTargetOffsetXDp
                state.offsetYDp = pointerTargetOffsetYDp
            }
        } else {
            val progressDiff = state.progress - targetProgress
            if (abs(progressDiff) > orbProgressPosDeadband || abs(progressVelocity) > orbProgressVelDeadband) {
                val acceleration = -OrbProgressSpringStiffness * progressDiff -
                    OrbProgressSpringDamping * progressVelocity
                progressVelocity += acceleration * dt
                val nextProgress = state.progress + progressVelocity * dt
                if (nextProgress >= 1.0) {
                    val excessVelocity = progressVelocity
                    state.progress = 1.0
                    progressVelocity = 0.0
                    if (excessVelocity > orbExcessVelocityThreshold) {
                        orbVelocityYDp = max(
                            orbExcessVelocityMinDp,
                            orbVelocityYDp - excessVelocity * orbExcessVelocityTransfer,
                        )
                        springOrBloomMoving = true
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
                        springOrBloomMoving = true
                    }
                } else {
                    state.progress = nextProgress
                    springOrBloomMoving = true
                }
            } else {
                state.progress = targetProgress
                progressVelocity = 0.0
            }

            if (
                abs(state.offsetXDp) > orbOffsetPosDeadband ||
                abs(orbVelocityXDp) > orbOffsetVelDeadband ||
                abs(state.offsetYDp) > orbOffsetPosDeadband ||
                abs(orbVelocityYDp) > orbOffsetVelDeadband
            ) {
                val accelX = -OrbOffsetSpringStiffness * state.offsetXDp -
                    OrbOffsetSpringDamping * orbVelocityXDp
                val accelY = -OrbOffsetSpringStiffness * state.offsetYDp -
                    OrbOffsetSpringDamping * orbVelocityYDp
                orbVelocityXDp += accelX * dt
                orbVelocityYDp += accelY * dt
                state.offsetXDp += orbVelocityXDp * dt
                state.offsetYDp += orbVelocityYDp * dt
                springOrBloomMoving = true
            } else {
                state.offsetXDp = 0.0
                state.offsetYDp = 0.0
                orbVelocityXDp = 0.0
                orbVelocityYDp = 0.0
            }
        }

        val suppressDomeInStage2 = !isDragging &&
            state.progress >= OrbShowActionsThreshold.toDouble() &&
            targetProgress >= OrbShowActionsThreshold.toDouble() &&
            progressVelocity >= 0.0
        if (suppressDomeInStage2) {
            if (domeOscillator.hasNonZeroState) {
                domeOscillator.reset()
            }
        } else if (domeOscillator.stepSingleSubStep(dt = dt, centerDecay = domeCenterDecay)) {
            springOrBloomMoving = true
        }

        val appearanceFlags = advanceAppearance(
            state = state,
            dt = dt,
            bloomBlend = bloomBlend,
            chargeBlend = chargeBlend,
        )
        return if (springOrBloomMoving) {
            appearanceFlags or motionSpringOrBloomBit
        } else {
            appearanceFlags
        }
    }

    private fun advanceAppearance(
        state: OrbMutableState,
        dt: Double,
        bloomBlend: Double,
        chargeBlend: Double,
    ): Int {
        var flags = 0

        if (state.progress >= orbBloomStartProgress) {
            if (state.bloom < 1.0) {
                val gap = 1.0 - state.bloom
                val resolvedBloomBlend = if (bloomBlend >= 0.0) {
                    bloomBlend
                } else {
                    1.0 - exp(-dt / 0.18)
                }
                state.bloom = min(1.0, state.bloom + max(dt * 1.4, gap * resolvedBloomBlend))
                if (gap < orbBloomSnapGap) {
                    state.bloom = 1.0
                } else {
                    flags = flags or motionSpringOrBloomBit
                }
                idleDriftRemaining = max(idleDriftRemaining, orbDefaultIdleDriftSeconds)
            }
        } else if (state.bloom > 0.0) {
            state.bloom = max(0.0, state.bloom - dt / 0.36)
            flags = flags or motionSpringOrBloomBit
        }

        if (!isDragging && state.bloom > 0.01 && idleDriftRemaining > 0.0) {
            state.driftTime += dt
            idleDriftRemaining = max(0.0, idleDriftRemaining - dt)
            flags = flags or motionDriftBit
        }

        val desiredCharge = targetCharge(state.progress)
        val chargeGap = desiredCharge - state.charge
        if (chargeGap != 0.0) {
            val resolvedChargeBlend = if (chargeBlend >= 0.0) {
                chargeBlend
            } else {
                1.0 - exp(-dt / 0.05)
            }
            state.charge += chargeGap * resolvedChargeBlend
            if (abs(desiredCharge - state.charge) > orbChargeSnapThreshold) {
                flags = flags or motionSpringOrBloomBit
            } else {
                state.charge = desiredCharge
            }
        }

        return flags
    }

    private fun targetCharge(progressValue: Double): Double {
        val liftFade = 1.0 - orbSmoothStepDouble(0.62, 0.94, progressValue)
        val activeLevel = if (isDragging || progressValue > 0.005) 0.90 else orbInitialCharge
        val dragGlow = if (isDragging) 0.16 * orbSmoothStepDouble(0.86, 0.96, progressValue) else 0.0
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
            current.bloom == internalState.bloom.toFloat() &&
            current.charge == internalState.charge.toFloat() &&
            current.offsetXDp == internalState.offsetXDp.toFloat() &&
            current.offsetYDp == internalState.offsetYDp.toFloat() &&
            current.driftTime == internalState.driftTime.toFloat() &&
            current.orbTapCount == internalState.orbTapCount &&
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
fun rememberOrbPhysicsEngine(): OrbPhysicsEngine = remember { OrbPhysicsEngine() }

@Composable
internal fun OrbShieldHaloLayer(
    spanDp: Float,
    stage2CenterYPx: Float,
    amountProvider: () -> Float,
    driftTimeProvider: () -> Float,
    isDark: Boolean,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current.density
    val baseRadiusPx = max(orbMinRadiusClampDp, orbRadiusDp(spanDp, 1f)) * density
    val sapphire = if (isDark) Color(0xFF47B3FF) else Color(0xFF146BE6)
    val iceWhite = if (isDark) Color(0xFFE0F5FF) else Color(0xFF3394F5)
    val currentStage2CenterYPx = rememberUpdatedState(stage2CenterYPx)
    val currentAmountProvider = rememberUpdatedState(amountProvider)
    val currentDriftTimeProvider = rememberUpdatedState(driftTimeProvider)

    val haloDrawModifier = remember(isDark, sapphire, iceWhite, baseRadiusPx, density) {
        Modifier.drawWithCache {
            val ring1Stroke = Stroke(width = 1.2f * density, cap = StrokeCap.Round)
            val crestStroke = Stroke(width = 1.5f * density, cap = StrokeCap.Round)
            val wingStroke = Stroke(width = 1.05f * density, cap = StrokeCap.Round)
            val outerStroke = Stroke(width = 0.85f * density, cap = StrokeCap.Round)
            val pearlRimStroke = Stroke(width = 0.9f * density)

            val auraBrush = Brush.radialGradient(
                0.42f to sapphire.copy(alpha = if (isDark) 0.16f else 0.10f),
                0.74f to sapphire.copy(alpha = if (isDark) 0.06f else 0.035f),
                1.0f to Color.Transparent,
                center = Offset.Zero,
                radius = haloCanonicalRadius,
            )

            val ring1CanonicalRadius = baseRadiusPx * 1.28f
            val ring1TopLeft = Offset(-ring1CanonicalRadius, -ring1CanonicalRadius)
            val ring1Size = Size(ring1CanonicalRadius * 2f, ring1CanonicalRadius * 2f)
            val ring1Brush = Brush.verticalGradient(
                0.0f to iceWhite.copy(alpha = if (isDark) 0.42f else 0.44f),
                0.58f to sapphire.copy(alpha = if (isDark) 0.24f else 0.26f),
                1.0f to Color.Transparent,
                startY = -ring1CanonicalRadius,
                endY = ring1CanonicalRadius * 0.42f,
            )

            val ring2CanonicalRadius = baseRadiusPx * 1.62f
            val ring2TopLeft = Offset(-ring2CanonicalRadius, -ring2CanonicalRadius)
            val ring2Size = Size(ring2CanonicalRadius * 2f, ring2CanonicalRadius * 2f)
            val crestBrush = Brush.horizontalGradient(
                0.0f to Color.Transparent,
                0.5f to iceWhite.copy(alpha = if (isDark) 0.52f else 0.50f),
                1.0f to Color.Transparent,
                startX = -ring2CanonicalRadius * 0.78f,
                endX = ring2CanonicalRadius * 0.78f,
            )
            val wingBrush = Brush.verticalGradient(
                0.0f to sapphire.copy(alpha = if (isDark) 0.30f else 0.28f),
                1.0f to Color.Transparent,
                startY = -ring2CanonicalRadius * 0.52f,
                endY = ring2CanonicalRadius * 0.52f,
            )

            val ring3CanonicalRadius = baseRadiusPx * 1.98f
            val ring3TopLeft = Offset(-ring3CanonicalRadius, -ring3CanonicalRadius)
            val ring3Size = Size(ring3CanonicalRadius * 2f, ring3CanonicalRadius * 2f)
            val ring3Brush = Brush.verticalGradient(
                0.0f to sapphire.copy(alpha = if (isDark) 0.20f else 0.18f),
                0.60f to sapphire.copy(alpha = if (isDark) 0.10f else 0.09f),
                1.0f to Color.Transparent,
                startY = -ring3CanonicalRadius,
                endY = ring3CanonicalRadius * 0.22f,
            )

            val pearlGlowBrush = Brush.radialGradient(
                0.0f to sapphire.copy(alpha = if (isDark) 0.44f else 0.30f),
                1.0f to Color.Transparent,
                center = Offset.Zero,
                radius = haloCanonicalRadius,
            )
            val pearlCoreBaseColor = if (isDark) Color(0xFFE6F7FF) else Color.White
            val pearlCoreBaseAlpha = if (isDark) 0.92f else 0.96f
            val pearlRimBaseAlpha = if (isDark) 0.55f else 0.72f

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
                    val auraRadius = baseRadiusPx * (1.88f + 0.05f * sin(driftTime * 0.8f))
                    val auraScale = auraRadius / haloCanonicalRadius
                    scale(scaleX = auraScale, scaleY = auraScale, pivot = Offset.Zero) {
                        drawCircle(
                            brush = auraBrush,
                            radius = haloCanonicalRadius,
                            center = Offset.Zero,
                            alpha = clampedAmount,
                        )
                    }

                    val ease1 = orbSmoothStep(0f, 0.46f, amount)
                    val ring1Radius = baseRadiusPx * (1.28f + 0.03f * sin(driftTime * 0.95f)) * (0.86f + 0.14f * ease1)
                    if (ease1 > 0.005f) {
                        val ring1Scale = ring1Radius / ring1CanonicalRadius
                        val clampedEase1 = ease1.coerceIn(0f, 1f)
                        scale(scaleX = ring1Scale, scaleY = ring1Scale, pivot = Offset.Zero) {
                            drawArc(
                                brush = ring1Brush,
                                startAngle = 160f,
                                sweepAngle = 220f,
                                useCenter = false,
                                topLeft = ring1TopLeft,
                                size = ring1Size,
                                alpha = clampedEase1,
                                style = ring1Stroke,
                            )
                        }
                    }

                    val ease2 = orbSmoothStep(0.10f, 0.60f, amount)
                    val ring2Radius = baseRadiusPx * (1.62f + 0.04f * sin(driftTime * 0.85f + 1.1f)) * (0.84f + 0.16f * ease2)
                    if (ease2 > 0.005f) {
                        val ring2Scale = ring2Radius / ring2CanonicalRadius
                        val clampedEase2 = ease2.coerceIn(0f, 1f)
                        scale(scaleX = ring2Scale, scaleY = ring2Scale, pivot = Offset.Zero) {
                            drawArc(
                                brush = crestBrush,
                                startAngle = 222f,
                                sweepAngle = 96f,
                                useCenter = false,
                                topLeft = ring2TopLeft,
                                size = ring2Size,
                                alpha = clampedEase2,
                                style = crestStroke,
                            )
                            drawArc(
                                brush = wingBrush,
                                startAngle = 152f,
                                sweepAngle = 56f,
                                useCenter = false,
                                topLeft = ring2TopLeft,
                                size = ring2Size,
                                alpha = clampedEase2,
                                style = wingStroke,
                            )
                            drawArc(
                                brush = wingBrush,
                                startAngle = 332f,
                                sweepAngle = 56f,
                                useCenter = false,
                                topLeft = ring2TopLeft,
                                size = ring2Size,
                                alpha = clampedEase2,
                                style = wingStroke,
                            )
                        }
                    }

                    val ease3 = orbSmoothStep(0.22f, 0.76f, amount)
                    val ring3Radius = baseRadiusPx * (1.98f + 0.05f * sin(driftTime * 0.72f + 2.3f)) * (0.84f + 0.16f * ease3)
                    if (ease3 > 0.005f) {
                        val ring3Scale = ring3Radius / ring3CanonicalRadius
                        val clampedEase3 = ease3.coerceIn(0f, 1f)
                        scale(scaleX = ring3Scale, scaleY = ring3Scale, pivot = Offset.Zero) {
                            drawArc(
                                brush = ring3Brush,
                                startAngle = 172f,
                                sweepAngle = 196f,
                                useCenter = false,
                                topLeft = ring3TopLeft,
                                size = ring3Size,
                                alpha = clampedEase3,
                                style = outerStroke,
                            )
                        }
                    }

                    for (index in shieldHaloNodes.indices) {
                        val node = shieldHaloNodes[index]
                        val nodeEase = orbSmoothStep(node.delay, 0.50f + node.delay, amount)
                        if (nodeEase <= 0.005f) {
                            continue
                        }
                        val clampedNodeEase = nodeEase.coerceIn(0f, 1f)
                        val ringRadius = if (node.ringFactor < 1.45f) ring1Radius else ring2Radius
                        val driftAngle = node.angleRadians + 0.038f * sin(driftTime * 0.9f + node.phase)
                        val pearlOffsetX = cos(driftAngle) * ringRadius
                        val pearlOffsetY = sin(driftAngle) * ringRadius
                        val coreRadius = node.radiusDp * density * (0.55f + 0.45f * nodeEase)
                        val glowRadius = coreRadius * 3.1f
                        val glowScale = glowRadius / haloCanonicalRadius

                        translate(left = pearlOffsetX, top = pearlOffsetY) {
                            scale(scaleX = glowScale, scaleY = glowScale, pivot = Offset.Zero) {
                                drawCircle(
                                    brush = pearlGlowBrush,
                                    radius = haloCanonicalRadius,
                                    center = Offset.Zero,
                                    alpha = clampedNodeEase,
                                )
                            }
                            drawCircle(
                                color = pearlCoreBaseColor,
                                radius = coreRadius,
                                center = Offset.Zero,
                                alpha = pearlCoreBaseAlpha * clampedNodeEase,
                            )
                            drawCircle(
                                color = sapphire,
                                radius = coreRadius,
                                center = Offset.Zero,
                                alpha = pearlRimBaseAlpha * clampedNodeEase,
                                style = pearlRimStroke,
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
            .then(haloDrawModifier),
    )
}
