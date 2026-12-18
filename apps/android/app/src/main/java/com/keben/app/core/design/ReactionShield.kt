package com.keben.app.core.design

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.keyframes
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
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
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin
import kotlinx.coroutines.coroutineScope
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
sealed class ReactionShieldKind {
    data object Nod : ReactionShieldKind()
    data object Breathe : ReactionShieldKind()
    data class Mood(val level: Int?) : ReactionShieldKind()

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
        }
}

@Composable
fun ReactionShield(
    kind: ReactionShieldKind,
    modifier: Modifier = Modifier,
    size: Dp = 72.dp,
) {
    val markColor = KeBenTheme.colors.mark
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val lifecycleState by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val isStatic = isInspection || reduceMotion || !lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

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
                modifier = decorativeModifier,
            )
        }
        ReactionShieldKind.Breathe -> {
            BreatheReactionShield(
                markColor = markColor,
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
    modifier: Modifier = Modifier,
) {
    val progress = remember { Animatable(if (hasCompletedNod) 1f else 0f) }
    val pathCache = remember { ShieldMarkPathCache() }

    LaunchedEffect(hasCompletedNod) {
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

    Canvas(modifier = modifier) {
        val currentProgress = progress.value
        val sinWave = sin(currentProgress * 2.0 * PI).toFloat()
        val dipAmount = sinWave * sinWave * (1f - 0.3f * currentProgress)
        val eyeClosedFactor = minOf(
            1f,
            currentProgress * 12f,
            (1f - currentProgress) * 7f,
        ).coerceAtLeast(0f)
        val nodPose = ShieldFacePose(
            eyeScaleY = 1f - 0.88f * eyeClosedFactor,
            bodyTiltDegrees = 3f * dipAmount,
            bodyOffsetY = 0.022f * dipAmount,
        )
        drawKeBenShieldMark(
            pose = nodPose,
            color = markColor,
            strokeScale = reactionShieldStrokeScale,
            cache = pathCache,
        )
    }
}

@Composable
private fun BreatheReactionShield(
    markColor: Color,
    modifier: Modifier = Modifier,
) {
    val infiniteTransition = rememberInfiniteTransition(label = "reactionShieldBreathe")
    val phaseState = infiniteTransition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(
            animation = tween(
                durationMillis = breatheDurationMillis,
                easing = LinearEasing,
            ),
            repeatMode = RepeatMode.Restart,
        ),
        label = "reactionShieldBreathePhase",
    )

    Box(
        modifier = modifier
            .graphicsLayer {
                val breatheScale = (1.02 - 0.02 * cos(phaseState.value * 2.0 * PI)).toFloat()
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
    modifier: Modifier = Modifier,
) {
    val smileCurve = remember { Animatable(restingReactionPose.smileCurve) }
    val smileScaleX = remember { Animatable(restingReactionPose.smileScaleX) }
    val bodyTiltDegrees = remember { Animatable(0f) }
    val bodyOffsetY = remember { Animatable(0f) }
    val pathCache = remember { ShieldMarkPathCache() }

    LaunchedEffect(level) {
        if (level == lastTriggeredMoodLevel) {
            return@LaunchedEffect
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
            return@LaunchedEffect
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

    Canvas(modifier = modifier) {
        drawKeBenShieldMark(
            pose = ShieldFacePose(
                smileScaleX = smileScaleX.value,
                smileCurve = smileCurve.value,
                bodyTiltDegrees = bodyTiltDegrees.value,
                bodyOffsetY = bodyOffsetY.value,
            ),
            color = markColor,
            strokeScale = reactionShieldStrokeScale,
            cache = pathCache,
        )
    }
}

class ShieldMarkPathCache {
    internal val outlinePath: Path = Path()
    internal val openEyesPath: Path = Path()
    internal val closedEyesPath: Path = Path()
    internal val smilePath: Path = Path()
    internal var cachedStroke: Stroke? = null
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
        }

        val strokeWidthPx = maxOf(minimumStrokePx, side * strokeScale)
        val strokeStyle = Stroke(
            width = strokeWidthPx,
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )
        cachedStroke = strokeStyle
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
            lastOpenEyeOffsetX != offsetX ||
            lastOpenEyeOffsetY != offsetY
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

    val closedProgress = ((1f - pose.eyeScaleY) / 0.88f).coerceIn(0f, 1f)
    val openEyeOpacity = (1f - closedProgress * 1.55f).coerceAtLeast(0f)
    val openEyeScaleX = pose.eyeScaleX.coerceAtLeast(0.01f)
    val openEyeScaleY = maxOf(0.36f, pose.eyeScaleY)
    val closedEyeOpacity = ((closedProgress - 0.30f) / 0.55f).coerceIn(0f, 1f)
    val closedEyeScaleX = 0.94f + 0.06f * closedProgress
    val closedEyeScaleY = 0.55f + 0.45f * closedProgress

    withTransform({
        translate(
            left = pose.bodyOffsetX * side,
            top = pose.bodyOffsetY * side,
        )
        rotate(
            degrees = pose.bodyTiltDegrees,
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
                offsetX = pose.eyeOffsetX * side,
                offsetY = pose.eyeOffsetY * side,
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
                offsetX = pose.eyeOffsetX * side,
                offsetY = pose.eyeOffsetY * side,
            )
            drawPath(
                path = closedEyesPath,
                color = color,
                alpha = closedEyeOpacity,
                style = strokeStyle,
            )
        }

        val smilePath = resolvedCache.resolveSmilePath(
            originX = originX,
            originY = originY,
            unitScale = unitScale,
            scaleX = pose.smileScaleX,
            scaleY = pose.smileScaleY,
            offsetX = pose.smileOffsetX * side,
            offsetY = pose.smileOffsetY * side,
            smileCurve = pose.smileCurve,
        )
        drawPath(
            path = smilePath,
            color = color,
            style = strokeStyle,
        )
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

    path.addRoundRect(
        RoundRect(
            left = mapX(369f),
            top = mapY(398f),
            right = mapX(455f),
            bottom = mapY(534f),
            cornerRadius = CornerRadius(
                x = 43f * effectiveScaleX,
                y = 43f * effectiveScaleY,
            ),
        ),
    )
    path.moveTo(mapX(567f), mapY(431f))
    path.lineTo(mapX(608f), mapY(398f))
    path.lineTo(mapX(608f), mapY(534f))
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
