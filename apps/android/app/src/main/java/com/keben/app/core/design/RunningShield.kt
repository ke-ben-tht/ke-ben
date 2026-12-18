package com.keben.app.core.design

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.sin

private const val runningCanvasExtent = 1024f
private const val runningCycleMillis = 640.0
private const val maxFrameDeltaMillis = 100.0
private const val nanosPerMillisecond = 1_000_000.0
private const val gaitFrameCount = 8
private const val legSegmentLength = 168f
private const val degreesToRadians = (PI / 180.0).toFloat()

private object RunningShieldGeometry {
    val windStroke = Stroke(width = 24f, cap = StrokeCap.Round)
    val bodyStroke = Stroke(width = 34f, cap = StrokeCap.Round, join = StrokeJoin.Round)
    val limbStroke = Stroke(width = 36f, cap = StrokeCap.Round, join = StrokeJoin.Round)
    val footStroke = Stroke(width = 50f, cap = StrokeCap.Round)

    val unitShadowPath: Path = Path().apply {
        addOval(Rect(left = -1f, top = 0f, right = 1f, bottom = 48f))
    }

    val windPath: Path = Path().apply {
        moveTo(145f, 224f)
        lineTo(234f, 224f)
        moveTo(80f, 286f)
        lineTo(193f, 286f)
    }

    private val shellRect = Rect(left = -400f, top = -406f, right = 400f, bottom = 394f)

    val shellOutlinePath: Path = buildRunningShieldOutlinePath(shellRect)

    val shellFacePath: Path = Path().apply {
        addRunningShieldOutline(shellRect)
        addRunningShieldEyes(shellRect.translate(translateX = 28f, translateY = -10f))
        addRunningShieldSmile(shellRect.translate(translateX = 16f, translateY = -10f))
    }

    val footPath: Path = Path().apply {
        moveTo(0f, 0f)
        quadraticTo(22f, -4f, 58f, 4f)
    }

    val nearArmPath: Path = Path().apply {
        moveTo(68f, 0f)
        quadraticTo(-84f, 32f, -115f, 103f)
        quadraticTo(-94f, 155f, -18f, 169f)
    }

    val farHandPath: Path = Path().apply {
        addOval(
            Rect(
                left = 166f - 28f,
                top = -11f - 28f,
                right = 166f + 28f,
                bottom = -11f + 28f,
            ),
        )
    }

    val nearHandPath: Path = Path().apply {
        addOval(
            Rect(
                left = -18f - 28f,
                top = 169f - 28f,
                right = -18f + 28f,
                bottom = 169f + 28f,
            ),
        )
    }

    val hipAngles = floatArrayOf(-53f, -26f, -16f, 12f, 34f, 17f, 0f, -48f)
    val kneeAngles = floatArrayOf(25f, 11f, 37f, 15f, 52f, 91f, 108f, 112f)
    val ankleAngles = floatArrayOf(14f, 12f, -22f, -3f, -14f, -30f, -36f, -20f)
}

@Composable
fun RunningShield(
    modifier: Modifier = Modifier,
    size: Dp = 76.dp,
    isVisible: Boolean = true,
) {
    val reduceMotion = LocalReduceMotion.current
    val isInspectionMode = LocalInspectionMode.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val strokeColor = KeBenTheme.colors.mark
    val distantStrokeColor = strokeColor.copy(alpha = 0.64f)
    val canvasFillColor = KeBenTheme.colors.canvasBackground

    val cyclePhaseState = remember { mutableFloatStateOf(0f) }
    val distantLimbsPath = remember { Path() }
    val nearLegPath = remember { Path() }

    LaunchedEffect(reduceMotion, isVisible, isInspectionMode, lifecycleOwner) {
        if (reduceMotion) {
            cyclePhaseState.floatValue = 0f
            return@LaunchedEffect
        }
        if (!isVisible || isInspectionMode) {
            return@LaunchedEffect
        }
        lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            var previousFrameNanos = 0L
            var accumulatedMillis = cyclePhaseState.floatValue.toDouble() * runningCycleMillis
            while (true) {
                val frameNanos = withFrameNanos { frameTimeNanos -> frameTimeNanos }
                if (previousFrameNanos != 0L) {
                    val deltaMillis = ((frameNanos - previousFrameNanos) / nanosPerMillisecond)
                        .coerceIn(0.0, maxFrameDeltaMillis)
                    accumulatedMillis = (accumulatedMillis + deltaMillis) % runningCycleMillis
                    cyclePhaseState.floatValue = (accumulatedMillis / runningCycleMillis).toFloat()
                }
                previousFrameNanos = frameNanos
            }
        }
    }

    Canvas(
        modifier = modifier
            .size(size)
            .clearAndSetSemantics {
                hideFromAccessibility()
            },
    ) {
        val phase = if (reduceMotion) 0f else cyclePhaseState.floatValue
        val bounce = ((1.0 + cos(4.0 * PI * phase)) * 0.5).toFloat()
        val swing = cos(2.0 * PI * phase).toFloat()

        withTransform({
            scale(
                scaleX = this@Canvas.size.width / runningCanvasExtent,
                scaleY = this@Canvas.size.height / runningCanvasExtent,
                pivot = Offset.Zero,
            )
        }) {
            val shadowRadius = 200f - 56f * bounce
            val shadowAlpha = (0.19f - 0.09f * bounce).coerceIn(0f, 1f)
            withTransform({
                translate(left = 512f, top = 901f)
                scale(scaleX = shadowRadius, scaleY = 1f, pivot = Offset.Zero)
            }) {
                drawPath(
                    path = RunningShieldGeometry.unitShadowPath,
                    color = strokeColor,
                    alpha = shadowAlpha,
                )
            }

            withTransform({
                translate(left = -42f * bounce, top = 0f)
            }) {
                drawPath(
                    path = RunningShieldGeometry.windPath,
                    color = strokeColor,
                    alpha = 0.32f,
                    style = RunningShieldGeometry.windStroke,
                )
            }

            withTransform({
                translate(left = 0f, top = -48f * bounce)
            }) {
                drawDistantLimbs(
                    distantStrokeColor = distantStrokeColor,
                    legPhase = phase + 0.5f,
                    armAngleDegrees = 17f - 35f * swing,
                    combinedLimbsPath = distantLimbsPath,
                )
                drawNearLeg(
                    strokeColor = strokeColor,
                    legPhase = phase,
                    legPath = nearLegPath,
                )
                drawNearArm(
                    strokeColor = strokeColor,
                    armAngleDegrees = 1f + 23f * swing,
                )

                withTransform({
                    translate(left = 512f, top = 520f)
                    rotate(degrees = 9f - 3f * bounce, pivot = Offset.Zero)
                    translate(left = 28f, top = -134f)
                }) {
                    drawPath(
                        path = RunningShieldGeometry.shellOutlinePath,
                        color = canvasFillColor,
                    )
                    drawPath(
                        path = RunningShieldGeometry.shellFacePath,
                        color = strokeColor,
                        style = RunningShieldGeometry.bodyStroke,
                    )
                }
            }
        }
    }
}

private fun DrawScope.drawDistantLimbs(
    distantStrokeColor: Color,
    legPhase: Float,
    armAngleDegrees: Float,
    combinedLimbsPath: Path,
) {
    val hipDegrees = interpolateGaitAngle(RunningShieldGeometry.hipAngles, legPhase)
    val kneeDegrees = interpolateGaitAngle(RunningShieldGeometry.kneeAngles, legPhase)
    val ankleDegrees = interpolateGaitAngle(RunningShieldGeometry.ankleAngles, legPhase)

    val hipRadians = hipDegrees * degreesToRadians
    val kneeRadians = kneeDegrees * degreesToRadians
    val armRadians = armAngleDegrees * degreesToRadians

    val ankleLocalX = -legSegmentLength * sin(kneeRadians)
    val ankleLocalY = legSegmentLength + legSegmentLength * cos(kneeRadians)

    val hipCos = cos(hipRadians)
    val hipSin = sin(hipRadians)
    val legOriginX = 534f
    val legOriginY = 575f

    val armCos = cos(armRadians)
    val armSin = sin(armRadians)
    val armOriginX = 724f
    val armOriginY = 410f

    combinedLimbsPath.rewind()
    combinedLimbsPath.moveTo(legOriginX, legOriginY)
    combinedLimbsPath.lineTo(
        legOriginX - legSegmentLength * hipSin,
        legOriginY + legSegmentLength * hipCos,
    )
    combinedLimbsPath.lineTo(
        legOriginX + ankleLocalX * hipCos - ankleLocalY * hipSin,
        legOriginY + ankleLocalX * hipSin + ankleLocalY * hipCos,
    )

    combinedLimbsPath.moveTo(armOriginX, armOriginY)
    combinedLimbsPath.quadraticTo(
        armOriginX + 42f * armCos - 86f * armSin,
        armOriginY + 42f * armSin + 86f * armCos,
        armOriginX + 98f * armCos - 103f * armSin,
        armOriginY + 98f * armSin + 103f * armCos,
    )
    combinedLimbsPath.quadraticTo(
        armOriginX + 156f * armCos - 70f * armSin,
        armOriginY + 156f * armSin + 70f * armCos,
        armOriginX + 166f * armCos - (-11f) * armSin,
        armOriginY + 166f * armSin + (-11f) * armCos,
    )

    drawPath(
        path = combinedLimbsPath,
        color = distantStrokeColor,
        style = RunningShieldGeometry.limbStroke,
    )

    withTransform({
        translate(left = legOriginX, top = legOriginY)
        rotate(degrees = hipDegrees, pivot = Offset.Zero)
        translate(left = ankleLocalX, top = ankleLocalY)
        rotate(degrees = kneeDegrees + ankleDegrees, pivot = Offset.Zero)
    }) {
        drawPath(
            path = RunningShieldGeometry.footPath,
            color = distantStrokeColor,
            style = RunningShieldGeometry.footStroke,
        )
    }

    withTransform({
        translate(left = armOriginX, top = armOriginY)
        rotate(degrees = armAngleDegrees, pivot = Offset.Zero)
    }) {
        drawPath(
            path = RunningShieldGeometry.farHandPath,
            color = distantStrokeColor,
        )
    }
}

private fun DrawScope.drawNearLeg(
    strokeColor: Color,
    legPhase: Float,
    legPath: Path,
) {
    val hipDegrees = interpolateGaitAngle(RunningShieldGeometry.hipAngles, legPhase)
    val kneeDegrees = interpolateGaitAngle(RunningShieldGeometry.kneeAngles, legPhase)
    val ankleDegrees = interpolateGaitAngle(RunningShieldGeometry.ankleAngles, legPhase)
    val kneeRadians = kneeDegrees * degreesToRadians
    val ankleLocalX = -legSegmentLength * sin(kneeRadians)
    val ankleLocalY = legSegmentLength + legSegmentLength * cos(kneeRadians)

    legPath.rewind()
    legPath.moveTo(0f, 0f)
    legPath.lineTo(0f, legSegmentLength)
    legPath.lineTo(ankleLocalX, ankleLocalY)

    withTransform({
        translate(left = 481f, top = 575f)
        rotate(degrees = hipDegrees, pivot = Offset.Zero)
    }) {
        drawPath(
            path = legPath,
            color = strokeColor,
            style = RunningShieldGeometry.limbStroke,
        )
        withTransform({
            translate(left = ankleLocalX, top = ankleLocalY)
            rotate(degrees = kneeDegrees + ankleDegrees, pivot = Offset.Zero)
        }) {
            drawPath(
                path = RunningShieldGeometry.footPath,
                color = strokeColor,
                style = RunningShieldGeometry.footStroke,
            )
        }
    }
}

private fun DrawScope.drawNearArm(
    strokeColor: Color,
    armAngleDegrees: Float,
) {
    withTransform({
        translate(left = 301f, top = 393f)
        rotate(degrees = armAngleDegrees, pivot = Offset.Zero)
    }) {
        drawPath(
            path = RunningShieldGeometry.nearArmPath,
            color = strokeColor,
            style = RunningShieldGeometry.limbStroke,
        )
        drawPath(
            path = RunningShieldGeometry.nearHandPath,
            color = strokeColor,
        )
    }
}

private fun interpolateGaitAngle(
    angleTable: FloatArray,
    legPhase: Float,
): Float {
    val framePosition = legPhase.toDouble() * gaitFrameCount
    val frameFloor = floor(framePosition)
    val frameIndex = ((frameFloor.toInt() % gaitFrameCount) + gaitFrameCount) % gaitFrameCount
    val nextFrameIndex = (frameIndex + 1) % gaitFrameCount
    val frameFraction = (framePosition - frameFloor).toFloat()
    val startAngle = angleTable[frameIndex]
    val endAngle = angleTable[nextFrameIndex]
    return startAngle + (endAngle - startAngle) * frameFraction
}

private fun buildRunningShieldOutlinePath(bounds: Rect): Path = Path().apply {
    addRunningShieldOutline(bounds)
}

private fun Path.addRunningShieldOutline(bounds: Rect) {
    val side = minOf(bounds.width, bounds.height)
    val originX = bounds.center.x - side * 0.5f
    val originY = bounds.center.y - side * 0.5f
    fun mappedX(unitX: Float): Float = originX + (unitX / runningCanvasExtent) * side
    fun mappedY(unitY: Float): Float = originY + (unitY / runningCanvasExtent) * side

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

private fun Path.addRunningShieldEyes(bounds: Rect) {
    val side = minOf(bounds.width, bounds.height)
    val originX = bounds.center.x - side * 0.5f
    val originY = bounds.center.y - side * 0.5f
    fun mappedX(unitX: Float): Float = originX + (unitX / runningCanvasExtent) * side
    fun mappedY(unitY: Float): Float = originY + (unitY / runningCanvasExtent) * side

    val zeroLeft = mappedX(369f)
    val zeroTop = mappedY(398f)
    val zeroWidth = (86f / runningCanvasExtent) * side
    val zeroHeight = (136f / runningCanvasExtent) * side
    val radius = CornerRadius(zeroWidth * 0.5f, zeroWidth * 0.5f)
    addRoundRect(
        RoundRect(
            left = zeroLeft,
            top = zeroTop,
            right = zeroLeft + zeroWidth,
            bottom = zeroTop + zeroHeight,
            cornerRadius = radius,
        ),
    )

    moveTo(mappedX(567f), mappedY(431f))
    lineTo(mappedX(608f), mappedY(398f))
    lineTo(mappedX(608f), mappedY(534f))
}

private fun Path.addRunningShieldSmile(bounds: Rect) {
    val side = minOf(bounds.width, bounds.height)
    val originX = bounds.center.x - side * 0.5f
    val originY = bounds.center.y - side * 0.5f
    fun mappedX(unitX: Float): Float = originX + (unitX / runningCanvasExtent) * side
    fun mappedY(unitY: Float): Float = originY + (unitY / runningCanvasExtent) * side

    val edgeY = 609f
    moveTo(mappedX(394f), mappedY(edgeY))
    quadraticTo(mappedX(512f), mappedY(727f), mappedX(630f), mappedY(edgeY))
}
