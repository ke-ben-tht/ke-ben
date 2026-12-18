package com.keben.app.core.design

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.min
import kotlin.random.Random
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first

private const val highFiveCanvasWidth = 640f
private const val highFiveCanvasHeight = 440f
private const val highFiveImpactX = 320f
private const val highFiveImpactY = 125f
private const val highFiveShieldExtent = 1024f

private const val highFiveDurationMillis = 2400.0
private const val highFiveContactPercent = 23.0
private const val highFiveContactMillis = highFiveDurationMillis * highFiveContactPercent / 100.0
private const val highFiveRayDurationMillis = 180.0
private const val confettiBurstDelayMillis = 90L
private const val confettiFlightDurationMillis = 1800.0
private const val highFiveTotalActiveMillis =
    highFiveContactMillis + confettiBurstDelayMillis + confettiFlightDurationMillis

private const val reducedMotionPhase = 25f
private const val reducedMotionRayProgress = 0.35f
private const val compactConfettiWidthDp = 520f
private const val compactConfettiCount = 48
private const val expandedConfettiCount = 72
private const val highFiveMaxFrameDeltaMillis = 100.0
private const val highFiveNanosPerMillisecond = 1_000_000.0
private const val radiansToDegrees = (180.0 / PI).toFloat()

private data class HighFiveKeyframe(
    val phase: Float,
    val value: Float,
)

private data class ConfettiPiece(
    val targetFraction: Float,
    val liftFactor: Float,
    val dropFactor: Float,
    val spinRadians: Float,
    val initialTiltRadians: Float,
)

private object HighFiveGeometry {
    val limbStroke = Stroke(width = 12f, cap = StrokeCap.Round, join = StrokeJoin.Round)
    val outlineStroke = Stroke(width = 40f, join = StrokeJoin.Round)
    val smileStroke = Stroke(width = 36f, cap = StrokeCap.Round)
    val lidStroke = Stroke(width = 40f, cap = StrokeCap.Round)
    val rayStroke = Stroke(width = 10f, cap = StrokeCap.Round)

    val buddyShadowPath: Path = Path().apply {
        addOval(Rect(left = -72f, top = 110f, right = 72f, bottom = 130f))
    }

    val buddyOutlinePath: Path = buildHighFiveShieldOutlinePath(
        Rect(left = 0f, top = 0f, right = 1024f, bottom = 1024f),
    )

    val buddySmilePath: Path = buildHighFiveShieldSmilePath(
        Rect(left = 51f, top = 36f, right = 51f + 921.6f, bottom = 36f + 921.6f),
    )

    val buddyLegPath: Path = Path().apply {
        moveTo(0f, 0f)
        quadraticTo(5f, 23f, 6f, 53f)
        quadraticTo(14f, 52f, 24f, 54f)
    }

    val buddyBackArmPath: Path = Path().apply {
        moveTo(0f, 0f)
        cubicTo(-34f, 7f, -47f, 30f, -40f, 62f)
    }

    val eyePupilPath: Path = Path().apply {
        addRoundRect(
            RoundRect(
                left = -36f,
                top = -57f,
                right = 36f,
                bottom = 57f,
                cornerRadius = CornerRadius(36f, 36f),
            ),
        )
    }

    val eyeLidPath: Path = Path().apply {
        moveTo(-49f, 19f)
        quadraticTo(0f, -57f, 49f, 19f)
    }

    val raysPath: Path = Path().apply {
        moveTo(0f, -40f)
        lineTo(0f, -71f)
        moveTo(-27f, -32f)
        lineTo(-46f, -54f)
        moveTo(27f, -32f)
        lineTo(46f, -54f)
    }

    val eyeHorizontalPositions = floatArrayOf(416f, 608f)

    val hopKeyframes = listOf(
        HighFiveKeyframe(14f, 0f),
        HighFiveKeyframe(23f, 1f),
        HighFiveKeyframe(28f, 1f),
        HighFiveKeyframe(41f, 0f),
    )

    val shiftKeyframes = listOf(
        HighFiveKeyframe(0f, 0f),
        HighFiveKeyframe(7f, -15f),
        HighFiveKeyframe(14f, -15f),
        HighFiveKeyframe(23f, 14f),
        HighFiveKeyframe(28f, 14f),
        HighFiveKeyframe(41f, 0f),
    )

    val squatKeyframes = listOf(
        HighFiveKeyframe(7f, 0f),
        HighFiveKeyframe(14f, 1f),
        HighFiveKeyframe(23f, 0f),
        HighFiveKeyframe(41f, 0f),
        HighFiveKeyframe(45f, 1f),
        HighFiveKeyframe(51f, -0.25f),
        HighFiveKeyframe(58f, 0f),
    )

    val legBackKeyframes = listOf(
        HighFiveKeyframe(14f, 0f),
        HighFiveKeyframe(26f, 58f),
        HighFiveKeyframe(41f, 0f),
    )

    val legFrontKeyframes = listOf(
        HighFiveKeyframe(16f, 0f),
        HighFiveKeyframe(28f, -18f),
        HighFiveKeyframe(41f, 0f),
    )

    val bodyTiltKeyframes = listOf(
        HighFiveKeyframe(0f, 2f),
        HighFiveKeyframe(14f, -8f),
        HighFiveKeyframe(23f, 9f),
        HighFiveKeyframe(28f, 9f),
        HighFiveKeyframe(45f, -3f),
        HighFiveKeyframe(52f, 4f),
        HighFiveKeyframe(58f, 2f),
    )

    val backArmSwingKeyframes = listOf(
        HighFiveKeyframe(0f, 0f),
        HighFiveKeyframe(14f, -12f),
        HighFiveKeyframe(26f, 56f),
        HighFiveKeyframe(46f, -8f),
        HighFiveKeyframe(58f, 0f),
    )

    val frontArmLiftKeyframes = listOf(
        HighFiveKeyframe(0f, 0f),
        HighFiveKeyframe(8f, 0.55f),
        HighFiveKeyframe(14f, 0.85f),
        HighFiveKeyframe(18f, 1f),
        HighFiveKeyframe(35f, 1f),
        HighFiveKeyframe(43f, 0.76f),
        HighFiveKeyframe(51f, 0.21f),
        HighFiveKeyframe(57f, 0f),
    )

    val frontArmReachKeyframes = listOf(
        HighFiveKeyframe(18f, 0f),
        HighFiveKeyframe(23f, 1f),
        HighFiveKeyframe(28f, 1f),
        HighFiveKeyframe(35f, 0f),
    )

    val frontArmArcKeyframes = listOf(
        HighFiveKeyframe(0f, 0f),
        HighFiveKeyframe(8f, 1f),
        HighFiveKeyframe(14f, 0f),
        HighFiveKeyframe(35f, 0f),
        HighFiveKeyframe(43f, 0.55f),
        HighFiveKeyframe(51f, 0.7f),
        HighFiveKeyframe(57f, -0.15f),
        HighFiveKeyframe(62f, 0f),
    )

    val eyeOpenKeyframes = listOf(
        HighFiveKeyframe(17f, 1f),
        HighFiveKeyframe(20.5f, 0.22f),
        HighFiveKeyframe(21.5f, 0.14f),
        HighFiveKeyframe(62f, 0.14f),
        HighFiveKeyframe(63f, 0.22f),
        HighFiveKeyframe(67f, 1.04f),
        HighFiveKeyframe(70f, 1f),
    )

    val eyeClosedKeyframes = listOf(
        HighFiveKeyframe(20.5f, 0f),
        HighFiveKeyframe(21.5f, 1f),
        HighFiveKeyframe(62f, 1f),
        HighFiveKeyframe(63f, 0f),
    )

    val eyeCurveKeyframes = listOf(
        HighFiveKeyframe(20.5f, 0f),
        HighFiveKeyframe(24f, 1f),
        HighFiveKeyframe(59f, 1f),
        HighFiveKeyframe(63f, 0f),
    )

    val confettiColors = listOf(
        Color(0xFF248CFF),
        Color(0xFFFF454F),
        Color(0xFF9659FF),
        Color(0xFFFFBD0A),
    )

    val shortPaperTopLeft = Offset(-3.5f, -4.0f)
    val shortPaperSize = Size(7.0f, 8.0f)
    val longPaperTopLeft = Offset(-3.5f, -6.5f)
    val longPaperSize = Size(7.0f, 13.0f)
    val paperCornerRadius = CornerRadius(1f, 1f)

    val confettiPieces: List<ConfettiPiece> = List(expandedConfettiCount) {
        val random = Random.Default
        ConfettiPiece(
            targetFraction = random.nextFloat(),
            liftFactor = -0.1f + random.nextFloat() * 1.12f,
            dropFactor = 0.32f + random.nextFloat() * 0.70f,
            spinRadians = 4.7f + random.nextFloat() * 9.4f,
            initialTiltRadians = random.nextFloat() * 6.28f,
        )
    }
}

@Composable
fun ShieldHighFive(
    modifier: Modifier = Modifier,
    size: Dp = 200.dp,
    onImpactPosition: ((Offset) -> Unit)? = null,
) {
    val reduceMotion = LocalReduceMotion.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val strokeColor = KeBenTheme.colors.mark
    val cardFillColor = KeBenTheme.colors.cardBackground
    val currentOnImpactPosition by rememberUpdatedState(onImpactPosition)

    val elapsedMillisState = remember { mutableDoubleStateOf(0.0) }
    val latestImpactPosition = remember { mutableStateOf<Offset?>(null) }
    val hasReportedImpact = remember { mutableStateOf(false) }
    val hasFinished = remember { mutableStateOf(false) }
    val frontArmPath = remember { Path() }

    LaunchedEffect(reduceMotion, lifecycleOwner) {
        if (reduceMotion || hasFinished.value) {
            return@LaunchedEffect
        }
        val lifecycle = lifecycleOwner.lifecycle
        var previousFrameNanos = 0L
        while (elapsedMillisState.doubleValue < highFiveTotalActiveMillis) {
            if (!lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
                previousFrameNanos = 0L
                awaitLifecycleResumed(lifecycle)
            }
            val frameNanos = withFrameNanos { frameTimeNanos -> frameTimeNanos }
            if (!lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
                previousFrameNanos = 0L
                continue
            }
            if (previousFrameNanos != 0L) {
                val deltaMillis = ((frameNanos - previousFrameNanos) / highFiveNanosPerMillisecond)
                    .coerceIn(0.0, highFiveMaxFrameDeltaMillis)
                elapsedMillisState.doubleValue += deltaMillis
            }
            previousFrameNanos = frameNanos

            if (!hasReportedImpact.value && elapsedMillisState.doubleValue >= highFiveContactMillis) {
                hasReportedImpact.value = true
                latestImpactPosition.value?.let { impactOffset ->
                    currentOnImpactPosition?.invoke(impactOffset)
                }
            }
        }
        hasFinished.value = true
    }

    val canvasHeight = size * (highFiveCanvasHeight / highFiveCanvasWidth)

    Canvas(
        modifier = modifier
            .size(width = size, height = canvasHeight)
            .onGloballyPositioned { coordinates ->
                if (!coordinates.isAttached) {
                    return@onGloballyPositioned
                }
                val originInRoot = coordinates.positionInRoot()
                latestImpactPosition.value = Offset(
                    x = originInRoot.x + coordinates.size.width * 0.5f,
                    y = originInRoot.y + coordinates.size.height * (highFiveImpactY / highFiveCanvasHeight),
                )
            }
            .clearAndSetSemantics {
                hideFromAccessibility()
            },
    ) {
        val elapsedMillis = elapsedMillisState.doubleValue
        val posePhase = if (reduceMotion) {
            reducedMotionPhase
        } else {
            ((elapsedMillis / highFiveDurationMillis) * 100.0).toFloat()
        }
        val rayProgress = if (reduceMotion) {
            reducedMotionRayProgress
        } else {
            ((elapsedMillis - highFiveContactMillis) / highFiveRayDurationMillis).toFloat()
        }

        withTransform({
            scale(
                scaleX = this@Canvas.size.width / highFiveCanvasWidth,
                scaleY = this@Canvas.size.height / highFiveCanvasHeight,
                pivot = Offset.Zero,
            )
        }) {
            drawHighFiveBuddy(
                isRightBuddy = false,
                phase = posePhase,
                strokeColor = strokeColor,
                cardFillColor = cardFillColor,
                frontArmPath = frontArmPath,
            )
            drawHighFiveBuddy(
                isRightBuddy = true,
                phase = posePhase,
                strokeColor = strokeColor,
                cardFillColor = cardFillColor,
                frontArmPath = frontArmPath,
            )
            drawImpactRays(
                progress = rayProgress,
                strokeColor = strokeColor,
            )
        }
    }
}

@Composable
fun ShieldConfettiOverlay(
    triggerKey: Int,
    origin: Offset?,
    modifier: Modifier = Modifier,
) {
    val reduceMotion = LocalReduceMotion.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentOrigin by rememberUpdatedState(origin)

    var overlayOriginInRoot by remember { mutableStateOf(Offset.Zero) }
    var frozenOriginInRoot by remember { mutableStateOf<Offset?>(null) }
    var isBurstActive by remember { mutableStateOf(false) }
    val flightProgressState = remember { mutableFloatStateOf(0f) }

    LaunchedEffect(triggerKey, reduceMotion, lifecycleOwner) {
        if (triggerKey <= 0 || reduceMotion) {
            isBurstActive = false
            flightProgressState.floatValue = 0f
            return@LaunchedEffect
        }
        isBurstActive = false
        flightProgressState.floatValue = 0f

        delay(confettiBurstDelayMillis)

        frozenOriginInRoot = currentOrigin
        isBurstActive = true
        val lifecycle = lifecycleOwner.lifecycle
        var elapsedFlightMillis = 0.0
        var previousFrameNanos = 0L

        while (elapsedFlightMillis < confettiFlightDurationMillis) {
            if (!lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
                previousFrameNanos = 0L
                awaitLifecycleResumed(lifecycle)
            }
            val frameNanos = withFrameNanos { frameTimeNanos -> frameTimeNanos }
            if (!lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
                previousFrameNanos = 0L
                continue
            }
            if (previousFrameNanos != 0L) {
                val deltaMillis = ((frameNanos - previousFrameNanos) / highFiveNanosPerMillisecond)
                    .coerceIn(0.0, highFiveMaxFrameDeltaMillis)
                elapsedFlightMillis += deltaMillis
            }
            previousFrameNanos = frameNanos
            flightProgressState.floatValue = (elapsedFlightMillis / confettiFlightDurationMillis).toFloat()
        }

        isBurstActive = false
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .onGloballyPositioned { coordinates ->
                if (coordinates.isAttached) {
                    overlayOriginInRoot = coordinates.positionInRoot()
                }
            }
            .clearAndSetSemantics {
                hideFromAccessibility()
            },
    ) {
        if (isBurstActive && !reduceMotion) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                val progress = flightProgressState.floatValue
                if (progress < 0f || progress >= 1f) {
                    return@Canvas
                }
                val canvasDensity = density
                val burstOriginInRoot = frozenOriginInRoot ?: currentOrigin
                val startPoint = if (burstOriginInRoot != null) {
                    burstOriginInRoot - overlayOriginInRoot
                } else {
                    Offset(size.width * 0.5f, size.height * 0.35f)
                }

                val widthDp = size.width / canvasDensity
                val pieceCount = if (widthDp <= compactConfettiWidthDp) {
                    compactConfettiCount
                } else {
                    expandedConfettiCount
                }

                val riseProgress = min(1f, progress / 0.21f)
                val fallProgress = max(0f, (progress - 0.21f) / 0.79f)
                val fadeProgress = max(0f, (progress - 0.25f) / 0.75f)
                val pieceScale = min(1f, 0.25f + progress * 10f)
                val remainingProgress = 1f - progress
                val horizontalEase = 1f - remainingProgress * remainingProgress
                val fadeOutFactor = 1f - fadeProgress * fadeProgress * (3f - 2f * fadeProgress)
                val overlayAlpha = (min(1f, progress / 0.04f) * fadeOutFactor).coerceIn(0f, 1f)

                for (pieceIndex in 0 until pieceCount) {
                    val piece = HighFiveGeometry.confettiPieces[pieceIndex]
                    val targetX = ((pieceIndex + piece.targetFraction) / pieceCount * 1.08f - 0.04f) * size.width
                    val pieceX = startPoint.x + (targetX - startPoint.x) * horizontalEase
                    val liftHeight = startPoint.y * piece.liftFactor
                    val pieceY = startPoint.y -
                        liftHeight * riseProgress * (2f - riseProgress) +
                        (liftHeight + size.height * piece.dropFactor) * fallProgress * fallProgress
                    val spinDirection = if (pieceIndex % 2 == 0) 1f else -1f
                    val angleRadians = piece.initialTiltRadians + spinDirection * piece.spinRadians * progress
                    val angleDegrees = angleRadians * radiansToDegrees
                    val flutterScaleX = max(0.1f, abs(cos(angleRadians * 1.5f)))
                    val isShortPaper = pieceIndex % 3 == 0
                    val paperTopLeft = if (isShortPaper) {
                        HighFiveGeometry.shortPaperTopLeft
                    } else {
                        HighFiveGeometry.longPaperTopLeft
                    }
                    val paperSize = if (isShortPaper) {
                        HighFiveGeometry.shortPaperSize
                    } else {
                        HighFiveGeometry.longPaperSize
                    }
                    val pieceColor = HighFiveGeometry.confettiColors[pieceIndex % 4]

                    withTransform({
                        translate(left = pieceX, top = pieceY)
                        rotate(degrees = angleDegrees, pivot = Offset.Zero)
                        scale(
                            scaleX = pieceScale * flutterScaleX * canvasDensity,
                            scaleY = pieceScale * canvasDensity,
                            pivot = Offset.Zero,
                        )
                    }) {
                        drawRoundRect(
                            color = pieceColor,
                            topLeft = paperTopLeft,
                            size = paperSize,
                            cornerRadius = HighFiveGeometry.paperCornerRadius,
                            alpha = overlayAlpha,
                        )
                    }
                }
            }
        }
    }
}

private suspend fun awaitLifecycleResumed(lifecycle: Lifecycle) {
    if (lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
        return
    }
    lifecycle.currentStateFlow.first { state ->
        state.isAtLeast(Lifecycle.State.RESUMED)
    }
}

private fun DrawScope.drawHighFiveBuddy(
    isRightBuddy: Boolean,
    phase: Float,
    strokeColor: Color,
    cardFillColor: Color,
    frontArmPath: Path,
) {
    withTransform({
        translate(left = if (isRightBuddy) 480f else 160f, top = 281f)
        if (isRightBuddy) {
            scale(scaleX = -1f, scaleY = 1f, pivot = Offset.Zero)
        }
    }) {
        val hop = interpolateKeyframes(phase, HighFiveGeometry.hopKeyframes)
        val shadowAlpha = (0.16f - 0.07f * hop).coerceIn(0f, 1f)
        withTransform({
            scale(scaleX = 1f - 0.32f * hop, scaleY = 1f, pivot = Offset.Zero)
        }) {
            drawPath(
                path = HighFiveGeometry.buddyShadowPath,
                color = strokeColor,
                alpha = shadowAlpha,
            )
        }

        val shift = interpolateKeyframes(phase, HighFiveGeometry.shiftKeyframes)
        val squat = interpolateKeyframes(phase, HighFiveGeometry.squatKeyframes)
        withTransform({
            translate(left = shift, top = 114f - 56f * hop)
            scale(
                scaleX = 1f + 0.04f * squat,
                scaleY = 1f - 0.11f * squat,
                pivot = Offset.Zero,
            )
            translate(left = 0f, top = -114f)
        }) {
            drawBuddyLeg(
                sideSign = -1f,
                angleDegrees = interpolateKeyframes(phase, HighFiveGeometry.legBackKeyframes),
                strokeColor = strokeColor,
            )
            drawBuddyLeg(
                sideSign = 1f,
                angleDegrees = interpolateKeyframes(phase, HighFiveGeometry.legFrontKeyframes),
                strokeColor = strokeColor,
            )
            drawBuddyArms(
                phase = phase,
                strokeColor = strokeColor,
                frontArmPath = frontArmPath,
            )
            withTransform({
                rotate(
                    degrees = interpolateKeyframes(phase, HighFiveGeometry.bodyTiltKeyframes),
                    pivot = Offset.Zero,
                )
                scale(scaleX = 0.28f, scaleY = 0.28f, pivot = Offset.Zero)
                translate(left = -512f, top = -520f)
            }) {
                drawPath(
                    path = HighFiveGeometry.buddyOutlinePath,
                    color = cardFillColor,
                )
                drawPath(
                    path = HighFiveGeometry.buddyOutlinePath,
                    color = strokeColor,
                    style = HighFiveGeometry.outlineStroke,
                )
                withTransform({
                    translate(left = 15f, top = 0f)
                }) {
                    drawBuddyEyes(
                        phase = phase,
                        strokeColor = strokeColor,
                    )
                    drawPath(
                        path = HighFiveGeometry.buddySmilePath,
                        color = strokeColor,
                        style = HighFiveGeometry.smileStroke,
                    )
                }
            }
        }
    }
}

private fun DrawScope.drawBuddyLeg(
    sideSign: Float,
    angleDegrees: Float,
    strokeColor: Color,
) {
    withTransform({
        translate(left = sideSign * 20f, top = 60f)
        rotate(degrees = angleDegrees, pivot = Offset.Zero)
        scale(scaleX = sideSign, scaleY = 1f, pivot = Offset.Zero)
    }) {
        drawPath(
            path = HighFiveGeometry.buddyLegPath,
            color = strokeColor,
            style = HighFiveGeometry.limbStroke,
        )
    }
}

private fun DrawScope.drawBuddyArms(
    phase: Float,
    strokeColor: Color,
    frontArmPath: Path,
) {
    withTransform({
        translate(left = -64f, top = -9f)
        rotate(
            degrees = interpolateKeyframes(phase, HighFiveGeometry.backArmSwingKeyframes),
            pivot = Offset.Zero,
        )
    }) {
        drawPath(
            path = HighFiveGeometry.buddyBackArmPath,
            color = strokeColor,
            style = HighFiveGeometry.limbStroke,
        )
    }

    val lift = interpolateKeyframes(phase, HighFiveGeometry.frontArmLiftKeyframes)
    val reach = interpolateKeyframes(phase, HighFiveGeometry.frontArmReachKeyframes)
    val arc = interpolateKeyframes(phase, HighFiveGeometry.frontArmArcKeyframes)

    frontArmPath.rewind()
    frontArmPath.moveTo(0f, 0f)
    frontArmPath.cubicTo(
        34f + 4f * lift + 10f * reach,
        7f - 3f * lift - 10f * reach,
        47f + 16f * lift + 6f * arc + 13f * reach,
        30f - 54f * lift - 16f * reach,
        40f + 14f * lift + 25f * arc + 23f * reach,
        62f - 137f * lift - 16f * reach,
    )

    withTransform({
        translate(left = 64f, top = -9f)
    }) {
        drawPath(
            path = frontArmPath,
            color = strokeColor,
            style = HighFiveGeometry.limbStroke,
        )
    }
}

private fun DrawScope.drawBuddyEyes(
    phase: Float,
    strokeColor: Color,
) {
    val openScale = interpolateKeyframes(phase, HighFiveGeometry.eyeOpenKeyframes)
    val closedAlpha = interpolateKeyframes(phase, HighFiveGeometry.eyeClosedKeyframes)
    val curveAmount = interpolateKeyframes(phase, HighFiveGeometry.eyeCurveKeyframes)

    for (eyeHorizontalPosition in HighFiveGeometry.eyeHorizontalPositions) {
        withTransform({
            translate(left = eyeHorizontalPosition, top = 459f)
        }) {
            if (closedAlpha < 1f) {
                val pupilAlpha = (1f - closedAlpha).coerceIn(0f, 1f)
                withTransform({
                    scale(scaleX = 1f, scaleY = openScale, pivot = Offset.Zero)
                }) {
                    drawPath(
                        path = HighFiveGeometry.eyePupilPath,
                        color = strokeColor,
                        alpha = pupilAlpha,
                    )
                }
            }
            if (closedAlpha > 0f) {
                val lidAlpha = closedAlpha.coerceIn(0f, 1f)
                withTransform({
                    scale(
                        scaleX = 0.6f + 0.4f * curveAmount,
                        scaleY = 0.2f + 0.8f * curveAmount,
                        pivot = Offset.Zero,
                    )
                }) {
                    drawPath(
                        path = HighFiveGeometry.eyeLidPath,
                        color = strokeColor,
                        alpha = lidAlpha,
                        style = HighFiveGeometry.lidStroke,
                    )
                }
            }
        }
    }
}

private fun DrawScope.drawImpactRays(
    progress: Float,
    strokeColor: Color,
) {
    if (progress < 0f || progress > 1f) {
        return
    }
    val rayScale = 0.75f + 0.55f * progress * (2f - progress)
    val rayAlpha = min(1f, (1f - progress) / 0.65f).coerceIn(0f, 1f)

    withTransform({
        translate(left = highFiveImpactX, top = highFiveImpactY)
        scale(scaleX = rayScale, scaleY = rayScale, pivot = Offset.Zero)
    }) {
        drawPath(
            path = HighFiveGeometry.raysPath,
            color = strokeColor,
            alpha = rayAlpha,
            style = HighFiveGeometry.rayStroke,
        )
    }
}

private fun interpolateKeyframes(
    phase: Float,
    keyframes: List<HighFiveKeyframe>,
): Float {
    var previous = keyframes[0]
    for (index in 1 until keyframes.size) {
        val next = keyframes[index]
        if (phase < next.phase) {
            val segmentProgress = max(0f, (phase - previous.phase) / (next.phase - previous.phase))
            val easedProgress = segmentProgress * segmentProgress * (3f - 2f * segmentProgress)
            return previous.value + (next.value - previous.value) * easedProgress
        }
        previous = next
    }
    return previous.value
}

private fun buildHighFiveShieldOutlinePath(bounds: Rect): Path = Path().apply {
    val side = minOf(bounds.width, bounds.height)
    val originX = bounds.center.x - side * 0.5f
    val originY = bounds.center.y - side * 0.5f
    fun mappedX(unitX: Float): Float = originX + (unitX / highFiveShieldExtent) * side
    fun mappedY(unitY: Float): Float = originY + (unitY / highFiveShieldExtent) * side

    moveTo(mappedX(512f), mappedY(188f))
    quadraticTo(mappedX(581f), mappedY(293f), mappedX(650f), mappedY(286f))
    quadraticTo(mappedX(730f), mappedY(293f), mappedX(799f), mappedY(234f))
    cubicTo(
        mappedX(799f),
        mappedY(339f),
        mappedX(793f),
        mappedY(417f),
        mappedX(776f),
        mappedY(496f),
    )
    cubicTo(
        mappedX(742f),
        mappedY(653f),
        mappedX(615f),
        mappedY(771f),
        mappedX(512f),
        mappedY(850f),
    )
    cubicTo(
        mappedX(409f),
        mappedY(771f),
        mappedX(282f),
        mappedY(653f),
        mappedX(248f),
        mappedY(496f),
    )
    cubicTo(
        mappedX(231f),
        mappedY(417f),
        mappedX(225f),
        mappedY(339f),
        mappedX(225f),
        mappedY(234f),
    )
    quadraticTo(mappedX(294f), mappedY(293f), mappedX(374f), mappedY(286f))
    quadraticTo(mappedX(443f), mappedY(293f), mappedX(512f), mappedY(188f))
    close()
}

private fun buildHighFiveShieldSmilePath(bounds: Rect): Path = Path().apply {
    val side = minOf(bounds.width, bounds.height)
    val originX = bounds.center.x - side * 0.5f
    val originY = bounds.center.y - side * 0.5f
    fun mappedX(unitX: Float): Float = originX + (unitX / highFiveShieldExtent) * side
    fun mappedY(unitY: Float): Float = originY + (unitY / highFiveShieldExtent) * side

    moveTo(mappedX(394f), mappedY(609f))
    quadraticTo(mappedX(512f), mappedY(727f), mappedX(630f), mappedY(609f))
}
