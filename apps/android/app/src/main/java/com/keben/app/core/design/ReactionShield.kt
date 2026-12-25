package com.keben.app.core.design

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.keyframes
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import java.util.Locale
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.sin
import kotlin.random.Random
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val shieldUnitExtent = 1024f
private const val minimumShieldStrokeDp = 1.8f
private const val reactionShieldStrokeScale = 0.039f
private const val bodyRotationPivotX = 0.5f
private const val bodyRotationPivotY = 0.508f
private const val eyeAnchorUnitX = 512f
private const val eyeAnchorUnitY = 464.896f
private const val smileAnchorUnitX = 512f
private const val smileAnchorUnitY = 652.288f
private const val nodDurationMillis = 1060
private const val breatheDurationMillis = 4000
private const val moodTransitionDurationMillis = 360
private const val moodEnterEndMillis = 360
private const val moodHoldEndMillis = 1160
private const val moodTotalDurationMillis = 1520
private const val moodHopPeakMillis = 580
private const val moodHopEndMillis = 920
private const val speakNanosPerSecond = 1_000_000_000.0
private const val speakDefaultDeltaSeconds = 0.016f
private const val speakMaxDeltaSeconds = 0.05f
private const val speakBlinkDurationSeconds = 0.19f
private const val speakOpenMouthThreshold = 0.08f
private const val speakMouthStrokeFactor = 0.88f
private const val speakMouthFillAlpha = 0.14f

private val smoothCubicEasing = CubicBezierEasing(1f / 3f, 0f, 2f / 3f, 1f)

@Immutable
data class ShieldFacePose(
    val eyeOffsetX: Float = 0f,
    val eyeOffsetY: Float = 0f,
    val eyeScaleX: Float = 1f,
    val eyeScaleY: Float = 1f,
    val smileOffsetX: Float = 0f,
    val smileOffsetY: Float = 0f,
    val smileScaleX: Float = 1f,
    val smileScaleY: Float = 1f,
    val smileCurve: Float = 1f,
    val bodyTiltDegrees: Float = 0f,
    val bodyOffsetX: Float = 0f,
    val bodyOffsetY: Float = 0f,
) {
    fun withEyesClosed(closed: Boolean): ShieldFacePose = copy(
        eyeScaleX = if (closed) 1.04f else 1f,
        eyeScaleY = if (closed) 0.12f else 1f,
    )

    companion object {
        val Neutral: ShieldFacePose = ShieldFacePose()
        const val MaxTrackedCharacters: Int = 22

        private val leftDodgePoses: List<ShieldFacePose> = listOf(
            createDodge(
                eyeX = -54f,
                eyeY = -42f,
                tiltDegrees = -5.4f,
                liftY = -10f,
                smileScaleX = 0.44f,
                smileScaleY = 0.72f,
                smileY = -14f,
            ),
            createDodge(
                eyeX = -56f,
                eyeY = -14f,
                tiltDegrees = -4.2f,
                liftY = -6f,
                smileScaleX = 0.62f,
                smileScaleY = 0.84f,
                smileY = -6f,
            ),
            createDodge(
                eyeX = -48f,
                eyeY = -46f,
                tiltDegrees = -6.0f,
                liftY = -12f,
                smileScaleX = 0.40f,
                smileScaleY = 0.70f,
                smileY = -16f,
            ),
        )

        private val rightDodgePoses: List<ShieldFacePose> = listOf(
            createDodge(
                eyeX = 56f,
                eyeY = -42f,
                tiltDegrees = 5.4f,
                liftY = -10f,
                smileScaleX = 0.44f,
                smileScaleY = 0.72f,
                smileY = -14f,
            ),
            createDodge(
                eyeX = 58f,
                eyeY = -14f,
                tiltDegrees = 4.2f,
                liftY = -6f,
                smileScaleX = 0.62f,
                smileScaleY = 0.84f,
                smileY = -6f,
            ),
            createDodge(
                eyeX = 50f,
                eyeY = -46f,
                tiltDegrees = 6.0f,
                liftY = -12f,
                smileScaleX = 0.40f,
                smileScaleY = 0.70f,
                smileY = -16f,
            ),
        )

        fun peek(characterCount: Int, bobbed: Boolean = false): ShieldFacePose {
            val clampedCount = characterCount.coerceIn(0, MaxTrackedCharacters)
            val ratio = clampedCount.toFloat() / MaxTrackedCharacters.toFloat()
            val eyeX = (-54f + ratio * 112f) / shieldUnitExtent
            val eyeY = 36f / shieldUnitExtent
            val tiltDegrees = (ratio - 0.5f) * 6f
            return ShieldFacePose(
                eyeOffsetX = eyeX,
                eyeOffsetY = eyeY,
                smileOffsetX = eyeX * 0.34f,
                smileOffsetY = 14f / shieldUnitExtent,
                bodyTiltDegrees = tiltDegrees,
                bodyOffsetX = eyeX * 0.10f,
                bodyOffsetY = if (bobbed) 8f / shieldUnitExtent else 0f,
            )
        }

        fun dodge(side: Int, variantIndex: Int): ShieldFacePose {
            val poses = if (side < 0) leftDodgePoses else rightDodgePoses
            val normalizedIndex = Math.floorMod(variantIndex, poses.size)
            return poses[normalizedIndex]
        }

        fun shyRevealed(characterCount: Int): ShieldFacePose {
            val direction = if (peek(characterCount).eyeOffsetX >= 0f) -1f else 1f
            return ShieldFacePose(
                eyeOffsetX = (direction * 50f) / shieldUnitExtent,
                eyeOffsetY = -24f / shieldUnitExtent,
                eyeScaleX = 1.04f,
                eyeScaleY = 0.12f,
                smileOffsetX = (direction * 16f) / shieldUnitExtent,
                smileOffsetY = -8f / shieldUnitExtent,
                smileScaleX = 0.66f,
                smileScaleY = 0.86f,
                bodyTiltDegrees = direction * 6f,
                bodyOffsetX = (direction * 8f) / shieldUnitExtent,
                bodyOffsetY = -6f / shieldUnitExtent,
            )
        }

        fun glance(eyeX: Float, eyeY: Float, tiltDegrees: Float): ShieldFacePose = ShieldFacePose(
            eyeOffsetX = eyeX / shieldUnitExtent,
            eyeOffsetY = eyeY / shieldUnitExtent,
            smileOffsetX = (eyeX * 0.34f) / shieldUnitExtent,
            smileOffsetY = (eyeY * 0.30f) / shieldUnitExtent,
            bodyTiltDegrees = tiltDegrees,
        )

        private fun createDodge(
            eyeX: Float,
            eyeY: Float,
            tiltDegrees: Float,
            liftY: Float,
            smileScaleX: Float,
            smileScaleY: Float,
            smileY: Float,
        ): ShieldFacePose = ShieldFacePose(
            eyeOffsetX = eyeX / shieldUnitExtent,
            eyeOffsetY = eyeY / shieldUnitExtent,
            smileOffsetX = (eyeX * 0.26f) / shieldUnitExtent,
            smileOffsetY = smileY / shieldUnitExtent,
            smileScaleX = smileScaleX,
            smileScaleY = smileScaleY,
            bodyTiltDegrees = tiltDegrees,
            bodyOffsetX = (eyeX * 0.12f) / shieldUnitExtent,
            bodyOffsetY = liftY / shieldUnitExtent,
        )
    }
}

private val restingReactionPose = ShieldFacePose(
    smileScaleX = 0.88f,
    smileCurve = 0.28f,
)

@Immutable
enum class ReactionShieldTone(val rawValue: String) {
    POSITIVE("positive"),
    BALANCED("balanced"),
    SUPPORTIVE("supportive");

    val targetPose: ShieldFacePose
        get() = when (this) {
            POSITIVE -> ShieldFacePose(
                eyeOffsetX = 12f / shieldUnitExtent,
                eyeOffsetY = -4f / shieldUnitExtent,
                smileScaleX = 0.96f,
                smileCurve = 0.78f,
                bodyTiltDegrees = 2.4f,
            )
            BALANCED -> ShieldFacePose(
                eyeOffsetX = 14f / shieldUnitExtent,
                eyeOffsetY = 0f,
                smileScaleX = 0.88f,
                smileCurve = 0.34f,
                bodyTiltDegrees = 1.2f,
            )
            SUPPORTIVE -> ShieldFacePose(
                eyeOffsetX = 10f / shieldUnitExtent,
                eyeOffsetY = 8f / shieldUnitExtent,
                smileScaleX = 0.84f,
                smileCurve = -0.14f,
                bodyTiltDegrees = -3.4f,
            )
        }

    companion object {
        fun fromRaw(raw: String?): ReactionShieldTone = when (raw?.trim()?.lowercase(Locale.ROOT)) {
            "positive" -> POSITIVE
            "supportive" -> SUPPORTIVE
            else -> BALANCED
        }
    }
}

@Immutable
sealed class ReactionShieldKind {
    data object Nod : ReactionShieldKind()
    data object Breathe : ReactionShieldKind()
    data class Mood(val level: Int?) : ReactionShieldKind()
    data class Speak(
        val tone: ReactionShieldTone = ReactionShieldTone.BALANCED,
        val isSpeaking: Boolean = false,
    ) : ReactionShieldKind()

    val targetPose: ShieldFacePose
        get() = when (this) {
            Nod -> ShieldFacePose.Neutral
            Breathe -> restingReactionPose
            is Mood -> {
                val moodLevel = level
                if (moodLevel == null) {
                    restingReactionPose
                } else {
                    val clampedLevel = moodLevel.coerceIn(1, 5)
                    ShieldFacePose(
                        smileScaleX = 0.8f + clampedLevel * 0.05f,
                        smileCurve = (clampedLevel - 3) / 2f,
                        bodyTiltDegrees = if (clampedLevel <= 2) -5f else 0f,
                    )
                }
            }
            is Speak -> tone.targetPose
        }
}

@Composable
fun ReactionShield(
    kind: ReactionShieldKind,
    modifier: Modifier = Modifier,
    size: Dp = 72.dp,
    isVisible: Boolean = true,
) {
    val markColor = KeBenTheme.colors.mark
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isStatic = isInspection || reduceMotion

    var hasCompletedNod by remember { mutableStateOf(false) }
    var lastTriggeredMoodLevel by remember { mutableStateOf<Int?>(null) }

    LaunchedEffect(kind, reduceMotion) {
        if (reduceMotion && kind is ReactionShieldKind.Mood) {
            lastTriggeredMoodLevel = kind.level
        }
    }

    val decorativeModifier = modifier
        .size(size)
        .semantics { hideFromAccessibility() }

    if (isStatic) {
        val pathCache = remember { ShieldMarkPathCache() }
        Canvas(modifier = decorativeModifier) {
            drawKeBenShieldMark(
                pose = kind.targetPose,
                color = markColor,
                strokeScale = reactionShieldStrokeScale,
                cache = pathCache,
            )
        }
        return
    }

    when (kind) {
        ReactionShieldKind.Nod -> {
            NodReactionShield(
                markColor = markColor,
                hasCompletedNod = hasCompletedNod,
                onNodCompleted = { hasCompletedNod = true },
                lifecycleOwner = lifecycleOwner,
                isVisible = isVisible,
                modifier = decorativeModifier,
            )
        }
        ReactionShieldKind.Breathe -> {
            BreatheReactionShield(
                markColor = markColor,
                lifecycleOwner = lifecycleOwner,
                isVisible = isVisible,
                modifier = decorativeModifier,
            )
        }
        is ReactionShieldKind.Mood -> {
            MoodReactionShield(
                level = kind.level,
                targetPose = kind.targetPose,
                markColor = markColor,
                lastTriggeredMoodLevel = lastTriggeredMoodLevel,
                onMoodTriggered = { triggeredLevel -> lastTriggeredMoodLevel = triggeredLevel },
                lifecycleOwner = lifecycleOwner,
                isVisible = isVisible,
                modifier = decorativeModifier,
            )
        }
        is ReactionShieldKind.Speak -> {
            SpeakReactionShield(
                tone = kind.tone,
                isSpeaking = kind.isSpeaking,
                markColor = markColor,
                lifecycleOwner = lifecycleOwner,
                isVisible = isVisible,
                modifier = decorativeModifier,
            )
        }
    }
}

@Composable
private fun NodReactionShield(
    markColor: Color,
    hasCompletedNod: Boolean,
    onNodCompleted: () -> Unit,
    lifecycleOwner: LifecycleOwner,
    isVisible: Boolean,
    modifier: Modifier = Modifier,
) {
    val progress = remember { Animatable(if (hasCompletedNod) 1f else 0f) }
    val pathCache = remember { ShieldMarkPathCache() }

    LaunchedEffect(hasCompletedNod, isVisible, lifecycleOwner) {
        if (!isVisible || hasCompletedNod) {
            return@LaunchedEffect
        }
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            if (!hasCompletedNod) {
                progress.snapTo(0f)
                progress.animateTo(
                    targetValue = 1f,
                    animationSpec = tween(
                        durationMillis = nodDurationMillis,
                        easing = LinearEasing,
                    ),
                )
                onNodCompleted()
            }
        }
    }

    Canvas(modifier = modifier) {
        val currentProgress = progress.value
        val sinWave = sin(currentProgress * 2.0 * PI).toFloat()
        val dipAmount = sinWave * sinWave * (1f - 0.3f * currentProgress)
        val eyeClosedFactor = minOf(
            1f,
            currentProgress * 12f,
            (1f - currentProgress) * 7f,
        ).coerceAtLeast(0f)
        drawKeBenShieldMark(
            color = markColor,
            eyeScaleY = 1f - 0.88f * eyeClosedFactor,
            bodyTiltDegrees = 3f * dipAmount,
            bodyOffsetY = 0.022f * dipAmount,
            strokeScale = reactionShieldStrokeScale,
            cache = pathCache,
        )
    }
}

@Composable
private fun BreatheReactionShield(
    markColor: Color,
    lifecycleOwner: LifecycleOwner,
    isVisible: Boolean,
    modifier: Modifier = Modifier,
) {
    val phaseState = remember { mutableFloatStateOf(0f) }

    LaunchedEffect(lifecycleOwner, isVisible) {
        if (!isVisible) {
            return@LaunchedEffect
        }
        val cycleDurationNanos = breatheDurationMillis.toDouble() * 1_000_000.0
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            var lastFrameNanos = 0L
            while (isActive) {
                val frameNanos = withFrameNanos { it }
                if (lastFrameNanos != 0L) {
                    val deltaNanos = (frameNanos - lastFrameNanos).coerceAtLeast(0L)
                    val nextPhase = (phaseState.floatValue + (deltaNanos / cycleDurationNanos).toFloat()) % 1f
                    phaseState.floatValue = nextPhase
                }
                lastFrameNanos = frameNanos
            }
        }
    }

    Box(
        modifier = modifier
            .graphicsLayer {
                val breatheScale = (1.02 - 0.02 * cos(phaseState.floatValue * 2.0 * PI)).toFloat()
                scaleX = breatheScale
                scaleY = breatheScale
            }
            .drawWithCache {
                val side = minOf(size.width, size.height)
                if (side <= 0f) {
                    return@drawWithCache onDrawBehind {}
                }
                val unitScale = side / shieldUnitExtent
                val originX = (size.width - side) * 0.5f
                val originY = (size.height - side) * 0.5f
                val strokeWidthPx = maxOf(
                    minimumShieldStrokeDp.dp.toPx(),
                    side * reactionShieldStrokeScale,
                )
                val strokeStyle = Stroke(
                    width = strokeWidthPx,
                    cap = StrokeCap.Round,
                    join = StrokeJoin.Round,
                )
                val outlinePath = Path().also { path ->
                    populateShieldOutlinePath(
                        path = path,
                        originX = originX,
                        originY = originY,
                        unitScale = unitScale,
                    )
                }
                val openEyesPath = Path().also { path ->
                    populateOpenEyesPath(
                        path = path,
                        originX = originX,
                        originY = originY,
                        unitScale = unitScale,
                        scaleX = restingReactionPose.eyeScaleX,
                        scaleY = restingReactionPose.eyeScaleY,
                        offsetX = 0f,
                        offsetY = 0f,
                    )
                }
                val smilePath = Path().also { path ->
                    populateSmilePath(
                        path = path,
                        originX = originX,
                        originY = originY,
                        unitScale = unitScale,
                        scaleX = restingReactionPose.smileScaleX,
                        scaleY = restingReactionPose.smileScaleY,
                        offsetX = 0f,
                        offsetY = 0f,
                        smileCurve = restingReactionPose.smileCurve,
                    )
                }
                onDrawBehind {
                    drawPath(
                        path = outlinePath,
                        color = markColor,
                        style = strokeStyle,
                    )
                    drawPath(
                        path = openEyesPath,
                        color = markColor,
                        style = strokeStyle,
                    )
                    drawPath(
                        path = smilePath,
                        color = markColor,
                        style = strokeStyle,
                    )
                }
            },
    )
}

@Composable
private fun MoodReactionShield(
    level: Int?,
    targetPose: ShieldFacePose,
    markColor: Color,
    lastTriggeredMoodLevel: Int?,
    onMoodTriggered: (Int?) -> Unit,
    lifecycleOwner: LifecycleOwner,
    isVisible: Boolean,
    modifier: Modifier = Modifier,
) {
    val smileCurve = remember { Animatable(restingReactionPose.smileCurve) }
    val smileScaleX = remember { Animatable(restingReactionPose.smileScaleX) }
    val bodyTiltDegrees = remember { Animatable(0f) }
    val bodyOffsetY = remember { Animatable(0f) }
    val pathCache = remember { ShieldMarkPathCache() }

    LaunchedEffect(level, isVisible, lifecycleOwner) {
        if (!isVisible || level == lastTriggeredMoodLevel) {
            return@LaunchedEffect
        }
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            if (level == lastTriggeredMoodLevel) {
                return@repeatOnLifecycle
            }
            onMoodTriggered(level)
            if (level == null) {
                coroutineScope {
                    launch {
                        smileCurve.animateTo(
                            targetValue = restingReactionPose.smileCurve,
                            animationSpec = tween(
                                durationMillis = moodTransitionDurationMillis,
                                easing = smoothCubicEasing,
                            ),
                        )
                    }
                    launch {
                        smileScaleX.animateTo(
                            targetValue = restingReactionPose.smileScaleX,
                            animationSpec = tween(
                                durationMillis = moodTransitionDurationMillis,
                                easing = smoothCubicEasing,
                            ),
                        )
                    }
                    launch {
                        bodyTiltDegrees.animateTo(
                            targetValue = 0f,
                            animationSpec = tween(
                                durationMillis = moodTransitionDurationMillis,
                                easing = smoothCubicEasing,
                            ),
                        )
                    }
                    launch {
                        bodyOffsetY.animateTo(
                            targetValue = 0f,
                            animationSpec = tween(
                                durationMillis = moodTransitionDurationMillis,
                                easing = smoothCubicEasing,
                            ),
                        )
                    }
                }
                return@repeatOnLifecycle
            }

            val peakHopOffsetY = if (level == 5) -8f / shieldUnitExtent else 0f
            coroutineScope {
                launch {
                    smileCurve.animateTo(
                        targetValue = restingReactionPose.smileCurve,
                        animationSpec = keyframes {
                            durationMillis = moodTotalDurationMillis
                            smileCurve.value at 0 using smoothCubicEasing
                            targetPose.smileCurve at moodEnterEndMillis using LinearEasing
                            targetPose.smileCurve at moodHoldEndMillis using smoothCubicEasing
                            restingReactionPose.smileCurve at moodTotalDurationMillis
                        },
                    )
                }
                launch {
                    smileScaleX.animateTo(
                        targetValue = restingReactionPose.smileScaleX,
                        animationSpec = keyframes {
                            durationMillis = moodTotalDurationMillis
                            smileScaleX.value at 0 using smoothCubicEasing
                            targetPose.smileScaleX at moodEnterEndMillis using LinearEasing
                            targetPose.smileScaleX at moodHoldEndMillis using smoothCubicEasing
                            restingReactionPose.smileScaleX at moodTotalDurationMillis
                        },
                    )
                }
                launch {
                    bodyTiltDegrees.animateTo(
                        targetValue = 0f,
                        animationSpec = keyframes {
                            durationMillis = moodTotalDurationMillis
                            bodyTiltDegrees.value at 0 using smoothCubicEasing
                            targetPose.bodyTiltDegrees at moodEnterEndMillis using LinearEasing
                            targetPose.bodyTiltDegrees at moodHoldEndMillis using smoothCubicEasing
                            0f at moodTotalDurationMillis
                        },
                    )
                }
                launch {
                    bodyOffsetY.animateTo(
                        targetValue = 0f,
                        animationSpec = keyframes {
                            durationMillis = moodHopEndMillis
                            bodyOffsetY.value at 0 using smoothCubicEasing
                            0f at moodEnterEndMillis using smoothCubicEasing
                            peakHopOffsetY at moodHopPeakMillis using smoothCubicEasing
                            0f at moodHopEndMillis
                        },
                    )
                }
            }
        }
    }

    Canvas(modifier = modifier) {
        drawKeBenShieldMark(
            color = markColor,
            smileScaleX = smileScaleX.value,
            smileCurve = smileCurve.value,
            bodyTiltDegrees = bodyTiltDegrees.value,
            bodyOffsetY = bodyOffsetY.value,
            strokeScale = reactionShieldStrokeScale,
            cache = pathCache,
        )
    }
}

private class SpeakShieldMotionState(initialPose: ShieldFacePose) {
    var elapsedSeconds: Float = 0f
    var speechClockSeconds: Float = 0f
    var mouthOpenness: Float = 0f
    var speakingBlend: Float = 0f
    var smileCurve: Float = initialPose.smileCurve
    var smileScaleX: Float = initialPose.smileScaleX
    var bodyTiltDegrees: Float = initialPose.bodyTiltDegrees
    var eyeOffsetX: Float = initialPose.eyeOffsetX
    var eyeOffsetY: Float = initialPose.eyeOffsetY
    var nextBlinkAtSeconds: Float = 2.6f
    var blinkElapsedSeconds: Float = -1f
    var blinkAmount: Float = 0f
    var lastWasSpeaking: Boolean = false

    fun advance(
        deltaSeconds: Float,
        targetPose: ShieldFacePose,
        isSpeaking: Boolean,
    ) {
        val clampedDelta = if (deltaSeconds.isFinite() && deltaSeconds > 0f) {
            deltaSeconds.coerceIn(0.001f, speakMaxDeltaSeconds)
        } else {
            speakDefaultDeltaSeconds
        }
        elapsedSeconds += clampedDelta

        if (isSpeaking && !lastWasSpeaking) {
            speechClockSeconds = 0f
        }
        lastWasSpeaking = isSpeaking

        val poseFactor = 1f - exp((-clampedDelta / 0.24f).toDouble()).toFloat()
        smileCurve += (targetPose.smileCurve - smileCurve) * poseFactor
        smileScaleX += (targetPose.smileScaleX - smileScaleX) * poseFactor
        bodyTiltDegrees += (targetPose.bodyTiltDegrees - bodyTiltDegrees) * poseFactor
        eyeOffsetX += (targetPose.eyeOffsetX - eyeOffsetX) * poseFactor
        eyeOffsetY += (targetPose.eyeOffsetY - eyeOffsetY) * poseFactor

        val blendTarget = if (isSpeaking) 1f else 0f
        val blendTau = if (isSpeaking) 0.14f else 0.28f
        speakingBlend += (blendTarget - speakingBlend) * (1f - exp((-clampedDelta / blendTau).toDouble()).toFloat())

        if (isSpeaking) {
            speechClockSeconds += clampedDelta
            val cadence = 0.52f +
                0.34f * sin(speechClockSeconds * 13.5 + 0.8 * sin(speechClockSeconds * 4.2)).toFloat() +
                0.18f * sin(speechClockSeconds * 21.0).toFloat()
            val phrasePause = if (sin(speechClockSeconds * 2.15) > -0.62) 1f else 0.14f
            val targetOpenness = (cadence * phrasePause).coerceIn(0f, 1f)
            mouthOpenness += (targetOpenness - mouthOpenness) * (1f - exp((-clampedDelta / 0.065f).toDouble()).toFloat())
        } else {
            mouthOpenness += (0f - mouthOpenness) * (1f - exp((-clampedDelta / 0.12f).toDouble()).toFloat())
        }

        if (elapsedSeconds >= nextBlinkAtSeconds && blinkElapsedSeconds < 0f) {
            blinkElapsedSeconds = 0f
            nextBlinkAtSeconds = elapsedSeconds + 3.2f + Random.nextFloat() * 2.4f
        }
        if (blinkElapsedSeconds >= 0f) {
            blinkElapsedSeconds += clampedDelta
            if (blinkElapsedSeconds >= speakBlinkDurationSeconds) {
                blinkElapsedSeconds = -1f
                blinkAmount = 0f
            } else {
                blinkAmount = sin(((blinkElapsedSeconds / speakBlinkDurationSeconds) * PI)).toFloat().coerceIn(0f, 1f)
            }
        } else {
            blinkAmount = 0f
        }
    }
}

@Composable
private fun SpeakReactionShield(
    tone: ReactionShieldTone,
    isSpeaking: Boolean,
    markColor: Color,
    lifecycleOwner: LifecycleOwner,
    isVisible: Boolean,
    modifier: Modifier = Modifier,
) {
    val currentTone by rememberUpdatedState(tone)
    val currentIsSpeaking by rememberUpdatedState(isSpeaking)
    val motionState = remember { SpeakShieldMotionState(initialPose = tone.targetPose) }
    val pathCache = remember { ShieldMarkPathCache() }
    val frameTickState = remember { mutableLongStateOf(0L) }

    LaunchedEffect(lifecycleOwner, isVisible) {
        if (!isVisible) {
            return@LaunchedEffect
        }
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            var lastFrameNanos = 0L
            while (isActive) {
                val frameNanos = withFrameNanos { it }
                val deltaSeconds = if (lastFrameNanos == 0L) {
                    speakDefaultDeltaSeconds
                } else {
                    ((frameNanos - lastFrameNanos) / speakNanosPerSecond).toFloat()
                }
                lastFrameNanos = frameNanos
                motionState.advance(
                    deltaSeconds = deltaSeconds,
                    targetPose = currentTone.targetPose,
                    isSpeaking = currentIsSpeaking,
                )
                frameTickState.longValue = frameNanos
            }
        }
    }

    Canvas(modifier = modifier) {
        frameTickState.longValue
        val elapsed = motionState.elapsedSeconds.toDouble()
        val speechClock = motionState.speechClockSeconds.toDouble()
        val speakingBlend = motionState.speakingBlend

        val breathY = (sin(elapsed * 1.65) * 6.5).toFloat() / shieldUnitExtent
        val breathScale = (1.0 + sin(elapsed * 1.65) * 0.012).toFloat()
        val speakBobY = (-abs(sin(speechClock * 6.2)) * 8.5 * speakingBlend).toFloat() / shieldUnitExtent
        val idleSwayTilt = (sin(elapsed * 0.9) * 0.7).toFloat()
        val speakTilt = (sin(speechClock * 2.4) * 2.1).toFloat()
        val combinedTilt = motionState.bodyTiltDegrees +
            idleSwayTilt * (1f - speakingBlend) +
            speakTilt * speakingBlend

        val eyeDriftX = motionState.eyeOffsetX + (sin(elapsed * 1.1) * 4.0).toFloat() / shieldUnitExtent
        val eyeDriftY = motionState.eyeOffsetY + (-3f * speakingBlend) / shieldUnitExtent
        val eyeScaleY = (1f - 0.88f * motionState.blinkAmount).coerceIn(0.12f, 1f)

        withTransform({
            scale(
                scaleX = breathScale,
                scaleY = breathScale,
                pivot = Offset(size.width * 0.5f, size.height * 0.5f),
            )
        }) {
            drawKeBenShieldMark(
                color = markColor,
                eyeOffsetX = eyeDriftX,
                eyeOffsetY = eyeDriftY,
                eyeScaleY = eyeScaleY,
                smileScaleX = motionState.smileScaleX,
                smileCurve = motionState.smileCurve,
                bodyTiltDegrees = combinedTilt,
                bodyOffsetY = breathY + speakBobY,
                mouthOpenness = motionState.mouthOpenness,
                strokeScale = reactionShieldStrokeScale,
                cache = pathCache,
            )
        }
    }
}

class ShieldMarkPathCache {
    internal val outlinePath: Path = Path()
    internal val openEyesPath: Path = Path()
    internal val closedEyesPath: Path = Path()
    internal val smilePath: Path = Path()
    internal val speakingMouthPath: Path = Path()
    internal var cachedStroke: Stroke? = null
    internal var cachedSpeakingMouthStroke: Stroke? = null
    internal var lastSize: Size = Size.Unspecified
    internal var lastStrokeScale: Float = Float.NaN
    internal var lastDensity: Float = Float.NaN

    private var hasOpenEyes: Boolean = false
    private var lastOpenEyeScaleX: Float = Float.NaN
    private var lastOpenEyeScaleY: Float = Float.NaN
    private var lastOpenEyeOffsetX: Float = Float.NaN
    private var lastOpenEyeOffsetY: Float = Float.NaN

    private var hasClosedEyes: Boolean = false
    private var lastClosedEyeScaleX: Float = Float.NaN
    private var lastClosedEyeScaleY: Float = Float.NaN
    private var lastClosedEyeOffsetX: Float = Float.NaN
    private var lastClosedEyeOffsetY: Float = Float.NaN

    private var hasSmile: Boolean = false
    private var lastSmileScaleX: Float = Float.NaN
    private var lastSmileScaleY: Float = Float.NaN
    private var lastSmileOffsetX: Float = Float.NaN
    private var lastSmileOffsetY: Float = Float.NaN
    private var lastSmileCurve: Float = Float.NaN

    private var hasSpeakingMouth: Boolean = false
    private var lastSpeakingScaleX: Float = Float.NaN
    private var lastSpeakingScaleY: Float = Float.NaN
    private var lastSpeakingOffsetX: Float = Float.NaN
    private var lastSpeakingOffsetY: Float = Float.NaN
    private var lastSpeakingCurve: Float = Float.NaN
    private var lastSpeakingOpenness: Float = Float.NaN

    internal fun ensureStaticGeometry(
        size: Size,
        strokeScale: Float,
        density: Float,
        minimumStrokePx: Float,
    ): Stroke {
        val sizeChanged = lastSize != size
        val existingStroke = cachedStroke
        if (!sizeChanged && existingStroke != null && lastStrokeScale == strokeScale && lastDensity == density) {
            return existingStroke
        }

        val side = minOf(size.width, size.height)
        if (sizeChanged || existingStroke == null) {
            val unitScale = side / shieldUnitExtent
            val originX = (size.width - side) * 0.5f
            val originY = (size.height - side) * 0.5f
            outlinePath.rewind()
            populateShieldOutlinePath(
                path = outlinePath,
                originX = originX,
                originY = originY,
                unitScale = unitScale,
            )
            hasOpenEyes = false
            hasClosedEyes = false
            hasSmile = false
            hasSpeakingMouth = false
        }

        val strokeWidthPx = maxOf(minimumStrokePx, side * strokeScale)
        val strokeStyle = Stroke(
            width = strokeWidthPx,
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )
        cachedStroke = strokeStyle
        cachedSpeakingMouthStroke = Stroke(
            width = maxOf(minimumStrokePx * speakMouthStrokeFactor, strokeWidthPx * speakMouthStrokeFactor),
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )
        lastSize = size
        lastStrokeScale = strokeScale
        lastDensity = density
        return strokeStyle
    }

    internal fun resolveOpenEyesPath(
        originX: Float,
        originY: Float,
        unitScale: Float,
        scaleX: Float,
        scaleY: Float,
        offsetX: Float,
        offsetY: Float,
    ): Path {
        if (
            !hasOpenEyes ||
            lastOpenEyeScaleX != scaleX ||
            lastOpenEyeScaleY != scaleY ||
            abs(offsetX - lastOpenEyeOffsetX) >= 0.02f ||
            abs(offsetY - lastOpenEyeOffsetY) >= 0.02f
        ) {
            openEyesPath.rewind()
            populateOpenEyesPath(
                path = openEyesPath,
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = scaleX,
                scaleY = scaleY,
                offsetX = offsetX,
                offsetY = offsetY,
            )
            hasOpenEyes = true
            lastOpenEyeScaleX = scaleX
            lastOpenEyeScaleY = scaleY
            lastOpenEyeOffsetX = offsetX
            lastOpenEyeOffsetY = offsetY
        }
        return openEyesPath
    }

    internal fun resolveClosedEyesPath(
        originX: Float,
        originY: Float,
        unitScale: Float,
        scaleX: Float,
        scaleY: Float,
        offsetX: Float,
        offsetY: Float,
    ): Path {
        if (
            !hasClosedEyes ||
            lastClosedEyeScaleX != scaleX ||
            lastClosedEyeScaleY != scaleY ||
            lastClosedEyeOffsetX != offsetX ||
            lastClosedEyeOffsetY != offsetY
        ) {
            closedEyesPath.rewind()
            populateClosedEyesPath(
                path = closedEyesPath,
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = scaleX,
                scaleY = scaleY,
                offsetX = offsetX,
                offsetY = offsetY,
            )
            hasClosedEyes = true
            lastClosedEyeScaleX = scaleX
            lastClosedEyeScaleY = scaleY
            lastClosedEyeOffsetX = offsetX
            lastClosedEyeOffsetY = offsetY
        }
        return closedEyesPath
    }

    internal fun resolveSmilePath(
        originX: Float,
        originY: Float,
        unitScale: Float,
        scaleX: Float,
        scaleY: Float,
        offsetX: Float,
        offsetY: Float,
        smileCurve: Float,
    ): Path {
        if (
            !hasSmile ||
            lastSmileScaleX != scaleX ||
            lastSmileScaleY != scaleY ||
            lastSmileOffsetX != offsetX ||
            lastSmileOffsetY != offsetY ||
            lastSmileCurve != smileCurve
        ) {
            smilePath.rewind()
            populateSmilePath(
                path = smilePath,
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = scaleX,
                scaleY = scaleY,
                offsetX = offsetX,
                offsetY = offsetY,
                smileCurve = smileCurve,
            )
            hasSmile = true
            lastSmileScaleX = scaleX
            lastSmileScaleY = scaleY
            lastSmileOffsetX = offsetX
            lastSmileOffsetY = offsetY
            lastSmileCurve = smileCurve
        }
        return smilePath
    }

    internal fun resolveSpeakingMouthPath(
        originX: Float,
        originY: Float,
        unitScale: Float,
        scaleX: Float,
        scaleY: Float,
        offsetX: Float,
        offsetY: Float,
        smileCurve: Float,
        openness: Float,
    ): Path {
        if (
            !hasSpeakingMouth ||
            lastSpeakingScaleX != scaleX ||
            lastSpeakingScaleY != scaleY ||
            lastSpeakingOffsetX != offsetX ||
            lastSpeakingOffsetY != offsetY ||
            lastSpeakingCurve != smileCurve ||
            lastSpeakingOpenness != openness
        ) {
            speakingMouthPath.rewind()
            populateSpeakingMouthPath(
                path = speakingMouthPath,
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = scaleX,
                scaleY = scaleY,
                offsetX = offsetX,
                offsetY = offsetY,
                smileCurve = smileCurve,
                openness = openness,
            )
            hasSpeakingMouth = true
            lastSpeakingScaleX = scaleX
            lastSpeakingScaleY = scaleY
            lastSpeakingOffsetX = offsetX
            lastSpeakingOffsetY = offsetY
            lastSpeakingCurve = smileCurve
            lastSpeakingOpenness = openness
        }
        return speakingMouthPath
    }
}

private val defaultShieldMarkPathCache: ThreadLocal<ShieldMarkPathCache> =
    object : ThreadLocal<ShieldMarkPathCache>() {
        override fun initialValue(): ShieldMarkPathCache = ShieldMarkPathCache()
    }

fun DrawScope.drawKeBenShieldMark(
    pose: ShieldFacePose,
    color: Color,
    strokeScale: Float = 0.044f,
    fillColor: Color? = null,
    cache: ShieldMarkPathCache? = null,
) {
    drawKeBenShieldMark(
        color = color,
        eyeOffsetX = pose.eyeOffsetX,
        eyeOffsetY = pose.eyeOffsetY,
        eyeScaleX = pose.eyeScaleX,
        eyeScaleY = pose.eyeScaleY,
        smileOffsetX = pose.smileOffsetX,
        smileOffsetY = pose.smileOffsetY,
        smileScaleX = pose.smileScaleX,
        smileScaleY = pose.smileScaleY,
        smileCurve = pose.smileCurve,
        bodyTiltDegrees = pose.bodyTiltDegrees,
        bodyOffsetX = pose.bodyOffsetX,
        bodyOffsetY = pose.bodyOffsetY,
        strokeScale = strokeScale,
        fillColor = fillColor,
        cache = cache,
    )
}

fun DrawScope.drawKeBenShieldMark(
    color: Color,
    eyeOffsetX: Float = 0f,
    eyeOffsetY: Float = 0f,
    eyeScaleX: Float = 1f,
    eyeScaleY: Float = 1f,
    smileOffsetX: Float = 0f,
    smileOffsetY: Float = 0f,
    smileScaleX: Float = 1f,
    smileScaleY: Float = 1f,
    smileCurve: Float = 1f,
    bodyTiltDegrees: Float = 0f,
    bodyOffsetX: Float = 0f,
    bodyOffsetY: Float = 0f,
    mouthOpenness: Float = 0f,
    strokeScale: Float = 0.044f,
    fillColor: Color? = null,
    cache: ShieldMarkPathCache? = null,
) {
    val side = minOf(size.width, size.height)
    if (side <= 0f) {
        return
    }
    val unitScale = side / shieldUnitExtent
    val originX = (size.width - side) * 0.5f
    val originY = (size.height - side) * 0.5f
    val resolvedCache = cache ?: defaultShieldMarkPathCache.get() ?: ShieldMarkPathCache()
    val strokeStyle = resolvedCache.ensureStaticGeometry(
        size = size,
        strokeScale = strokeScale,
        density = density,
        minimumStrokePx = minimumShieldStrokeDp.dp.toPx(),
    )

    val closedProgress = ((1f - eyeScaleY) / 0.88f).coerceIn(0f, 1f)
    val openEyeOpacity = (1f - closedProgress * 1.55f).coerceAtLeast(0f)
    val openEyeScaleX = eyeScaleX.coerceAtLeast(0.01f)
    val openEyeScaleY = maxOf(0.36f, eyeScaleY)
    val closedEyeOpacity = ((closedProgress - 0.30f) / 0.55f).coerceIn(0f, 1f)
    val closedEyeScaleX = 0.94f + 0.06f * closedProgress
    val closedEyeScaleY = 0.55f + 0.45f * closedProgress

    withTransform({
        translate(
            left = bodyOffsetX * side,
            top = bodyOffsetY * side,
        )
        rotate(
            degrees = bodyTiltDegrees,
            pivot = Offset(
                originX + bodyRotationPivotX * side,
                originY + bodyRotationPivotY * side,
            ),
        )
    }) {
        if (fillColor != null) {
            drawPath(
                path = resolvedCache.outlinePath,
                color = fillColor,
            )
        }
        drawPath(
            path = resolvedCache.outlinePath,
            color = color,
            style = strokeStyle,
        )

        if (openEyeOpacity > 0.001f) {
            val openEyesPath = resolvedCache.resolveOpenEyesPath(
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = openEyeScaleX,
                scaleY = openEyeScaleY,
                offsetX = eyeOffsetX * side,
                offsetY = eyeOffsetY * side,
            )
            drawPath(
                path = openEyesPath,
                color = color,
                alpha = openEyeOpacity,
                style = strokeStyle,
            )
        }

        if (closedEyeOpacity > 0.001f) {
            val closedEyesPath = resolvedCache.resolveClosedEyesPath(
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = closedEyeScaleX,
                scaleY = closedEyeScaleY,
                offsetX = eyeOffsetX * side,
                offsetY = eyeOffsetY * side,
            )
            drawPath(
                path = closedEyesPath,
                color = color,
                alpha = closedEyeOpacity,
                style = strokeStyle,
            )
        }

        if (mouthOpenness > speakOpenMouthThreshold) {
            val speakingMouthPath = resolvedCache.resolveSpeakingMouthPath(
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = smileScaleX,
                scaleY = smileScaleY,
                offsetX = smileOffsetX * side,
                offsetY = smileOffsetY * side,
                smileCurve = smileCurve,
                openness = mouthOpenness,
            )
            drawPath(
                path = speakingMouthPath,
                color = color.copy(alpha = color.alpha * speakMouthFillAlpha),
            )
            drawPath(
                path = speakingMouthPath,
                color = color,
                style = resolvedCache.cachedSpeakingMouthStroke ?: strokeStyle,
            )
        } else {
            val smilePath = resolvedCache.resolveSmilePath(
                originX = originX,
                originY = originY,
                unitScale = unitScale,
                scaleX = smileScaleX,
                scaleY = smileScaleY,
                offsetX = smileOffsetX * side,
                offsetY = smileOffsetY * side,
                smileCurve = smileCurve,
            )
            drawPath(
                path = smilePath,
                color = color,
                style = strokeStyle,
            )
        }
    }
}

private fun populateShieldOutlinePath(
    path: Path,
    originX: Float,
    originY: Float,
    unitScale: Float,
) {
    fun mapX(unitX: Float): Float = originX + unitX * unitScale
    fun mapY(unitY: Float): Float = originY + unitY * unitScale

    path.moveTo(mapX(512f), mapY(188f))
    path.quadraticTo(mapX(581f), mapY(293f), mapX(650f), mapY(286f))
    path.quadraticTo(mapX(730f), mapY(293f), mapX(799f), mapY(234f))
    path.cubicTo(
        mapX(799f),
        mapY(339f),
        mapX(793f),
        mapY(417f),
        mapX(776f),
        mapY(496f),
    )
    path.cubicTo(
        mapX(742f),
        mapY(653f),
        mapX(615f),
        mapY(771f),
        mapX(512f),
        mapY(850f),
    )
    path.cubicTo(
        mapX(409f),
        mapY(771f),
        mapX(282f),
        mapY(653f),
        mapX(248f),
        mapY(496f),
    )
    path.cubicTo(
        mapX(231f),
        mapY(417f),
        mapX(225f),
        mapY(339f),
        mapX(225f),
        mapY(234f),
    )
    path.quadraticTo(mapX(294f), mapY(293f), mapX(374f), mapY(286f))
    path.quadraticTo(mapX(443f), mapY(293f), mapX(512f), mapY(188f))
    path.close()
}

private fun populateOpenEyesPath(
    path: Path,
    originX: Float,
    originY: Float,
    unitScale: Float,
    scaleX: Float,
    scaleY: Float,
    offsetX: Float,
    offsetY: Float,
) {
    val destinationX = originX + eyeAnchorUnitX * unitScale + offsetX
    val destinationY = originY + eyeAnchorUnitY * unitScale + offsetY
    val effectiveScaleX = scaleX * unitScale
    val effectiveScaleY = scaleY * unitScale
    fun mapX(unitX: Float): Float = destinationX + (unitX - eyeAnchorUnitX) * effectiveScaleX
    fun mapY(unitY: Float): Float = destinationY + (unitY - eyeAnchorUnitY) * effectiveScaleY

    val nativePath = path.asAndroidPath()
    nativePath.addRoundRect(
        mapX(369f),
        mapY(398f),
        mapX(455f),
        mapY(534f),
        43f * effectiveScaleX,
        43f * effectiveScaleY,
        android.graphics.Path.Direction.CW,
    )
    nativePath.moveTo(mapX(567f), mapY(431f))
    nativePath.lineTo(mapX(608f), mapY(398f))
    nativePath.lineTo(mapX(608f), mapY(534f))
}

private fun populateClosedEyesPath(
    path: Path,
    originX: Float,
    originY: Float,
    unitScale: Float,
    scaleX: Float,
    scaleY: Float,
    offsetX: Float,
    offsetY: Float,
) {
    val destinationX = originX + eyeAnchorUnitX * unitScale + offsetX
    val destinationY = originY + eyeAnchorUnitY * unitScale + offsetY
    val effectiveScaleX = scaleX * unitScale
    val effectiveScaleY = scaleY * unitScale
    fun mapX(unitX: Float): Float = destinationX + (unitX - eyeAnchorUnitX) * effectiveScaleX
    fun mapY(unitY: Float): Float = destinationY + (unitY - eyeAnchorUnitY) * effectiveScaleY

    path.moveTo(mapX(368f), mapY(462f))
    path.quadraticTo(mapX(412f), mapY(498f), mapX(456f), mapY(462f))
    path.moveTo(mapX(568f), mapY(462f))
    path.quadraticTo(mapX(612f), mapY(498f), mapX(656f), mapY(462f))
}

private fun populateSmilePath(
    path: Path,
    originX: Float,
    originY: Float,
    unitScale: Float,
    scaleX: Float,
    scaleY: Float,
    offsetX: Float,
    offsetY: Float,
    smileCurve: Float,
) {
    val destinationX = originX + smileAnchorUnitX * unitScale + offsetX
    val destinationY = originY + smileAnchorUnitY * unitScale + offsetY
    val effectiveScaleX = scaleX * unitScale
    val effectiveScaleY = scaleY * unitScale
    fun mapX(unitX: Float): Float = destinationX + (unitX - smileAnchorUnitX) * effectiveScaleX
    fun mapY(unitY: Float): Float = destinationY + (unitY - smileAnchorUnitY) * effectiveScaleY

    val edgeUnitY = 644f - 35f * smileCurve
    val controlUnitY = 644f + 83f * smileCurve

    path.moveTo(mapX(394f), mapY(edgeUnitY))
    path.quadraticTo(mapX(512f), mapY(controlUnitY), mapX(630f), mapY(edgeUnitY))
}

private fun populateSpeakingMouthPath(
    path: Path,
    originX: Float,
    originY: Float,
    unitScale: Float,
    scaleX: Float,
    scaleY: Float,
    offsetX: Float,
    offsetY: Float,
    smileCurve: Float,
    openness: Float,
) {
    val destinationX = originX + smileAnchorUnitX * unitScale + offsetX
    val destinationY = originY + smileAnchorUnitY * unitScale + offsetY
    val effectiveScaleX = scaleX * unitScale
    val effectiveScaleY = scaleY * unitScale
    fun mapX(unitX: Float): Float = destinationX + (unitX - smileAnchorUnitX) * effectiveScaleX
    fun mapY(unitY: Float): Float = destinationY + (unitY - smileAnchorUnitY) * effectiveScaleY

    val clampedOpenness = openness.coerceIn(0f, 1f)
    val halfWidth = 104f + 14f * (1f - clampedOpenness * 0.35f)
    val leftUnitX = smileAnchorUnitX - halfWidth
    val rightUnitX = smileAnchorUnitX + halfWidth
    val baseUnitY = 646f
    val edgeUnitY = baseUnitY - 26f * smileCurve
    val upperControlUnitY = baseUnitY + 34f * smileCurve - 28f * clampedOpenness
    val lowerControlUnitY = baseUnitY + 54f * smileCurve + 74f * clampedOpenness

    path.moveTo(mapX(leftUnitX), mapY(edgeUnitY))
    path.quadraticTo(mapX(smileAnchorUnitX), mapY(upperControlUnitY), mapX(rightUnitX), mapY(edgeUnitY))
    path.quadraticTo(mapX(smileAnchorUnitX), mapY(lowerControlUnitY), mapX(leftUnitX), mapY(edgeUnitY))
    path.close()
}
