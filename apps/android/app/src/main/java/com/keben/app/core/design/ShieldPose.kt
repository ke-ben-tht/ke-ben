package com.keben.app.core.design

import androidx.annotation.DrawableRes
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.keben.app.R
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.sin

enum class ShieldPoseKind {
    HUG,
    REST,
    WAVE,
    PRIVACY,
    UMBRELLA,
    LISTEN;

    @get:DrawableRes
    internal val baseDrawableRes: Int
        get() = when (this) {
            HUG -> R.drawable.shield_hug
            REST -> R.drawable.shield_rest
            WAVE -> R.drawable.shield_wave
            PRIVACY -> R.drawable.shield_privacy
            UMBRELLA -> R.drawable.shield_umbrella
            LISTEN -> R.drawable.shield_listen
        }

    @get:DrawableRes
    internal val detailDrawableRes: Int
        get() = when (this) {
            HUG -> R.drawable.shield_hug_detail
            REST -> R.drawable.shield_rest_detail
            WAVE -> R.drawable.shield_wave_detail
            PRIVACY -> R.drawable.shield_privacy_detail
            UMBRELLA -> R.drawable.shield_umbrella_detail
            LISTEN -> R.drawable.shield_listen_detail
        }

    internal val durationMillis: Int
        get() = when (this) {
            HUG -> 1200
            REST -> 3200
            WAVE -> 1560
            PRIVACY -> 360
            UMBRELLA -> 2460
            LISTEN -> 1600
        }

    internal fun detailColor(colors: KeBenColors): Color = when (this) {
        HUG -> colors.laneRed
        UMBRELLA -> colors.accent
        REST, WAVE, PRIVACY, LISTEN -> colors.mark
    }
}

private const val viewportExtent = 120f
private const val hugHeartAnchorX = 0.5f
private const val hugHeartAnchorY = 0.71f
private const val restPivotRatioY = 0.6f
private const val waveAnchorX = 99f / viewportExtent
private const val waveAnchorY = 53f / viewportExtent
private const val privacyAnchorX = 0.5f
private const val privacyAnchorY = 0.625f
private const val listenBlinkAnchorX = 0.5f
private const val listenBlinkAnchorY = 0.46f

@Composable
fun ShieldPose(
    pose: ShieldPoseKind,
    modifier: Modifier = Modifier,
    size: Dp = 84.dp,
) {
    val colors = KeBenTheme.colors
    val markColor = colors.mark
    val detailColor = pose.detailColor(colors)
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isStatic = isInspection || reduceMotion

    val basePainter = painterResource(id = pose.baseDrawableRes)
    val detailPainter = painterResource(id = pose.detailDrawableRes)
    val hugArmsPainter = if (pose == ShieldPoseKind.HUG) {
        painterResource(id = R.drawable.shield_hug_arms)
    } else {
        null
    }

    val markFilter = remember(markColor) { ColorFilter.tint(markColor) }
    val detailFilter = remember(detailColor) { ColorFilter.tint(detailColor) }

    val progress = remember(pose) { Animatable(if (isStatic) 1f else 0f) }
    var hasCompleted by remember(pose) { mutableStateOf(false) }

    LaunchedEffect(pose, lifecycleOwner, isStatic) {
        if (isStatic) {
            progress.snapTo(1f)
        } else if (!hasCompleted) {
            lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                if (!hasCompleted) {
                    progress.snapTo(0f)
                    progress.animateTo(
                        targetValue = 1f,
                        animationSpec = tween(
                            durationMillis = pose.durationMillis,
                            easing = LinearEasing,
                        ),
                    )
                    hasCompleted = true
                }
            }
        }
    }

    Canvas(
        modifier = modifier
            .size(size)
            .semantics { hideFromAccessibility() },
    ) {
        val canvasSize = this.size
        if (canvasSize.width <= 0f || canvasSize.height <= 0f) {
            return@Canvas
        }
        if (isStatic) {
            drawStaticShieldPose(
                basePainter = basePainter,
                detailPainter = detailPainter,
                hugArmsPainter = hugArmsPainter,
                markFilter = markFilter,
                detailFilter = detailFilter,
                canvasSize = canvasSize,
            )
        } else {
            drawAnimatedShieldPose(
                pose = pose,
                progress = progress.value,
                basePainter = basePainter,
                detailPainter = detailPainter,
                hugArmsPainter = hugArmsPainter,
                markFilter = markFilter,
                detailFilter = detailFilter,
                canvasSize = canvasSize,
            )
        }
    }
}

private fun DrawScope.drawStaticShieldPose(
    basePainter: Painter,
    detailPainter: Painter,
    hugArmsPainter: Painter?,
    markFilter: ColorFilter,
    detailFilter: ColorFilter,
    canvasSize: Size,
) {
    with(basePainter) {
        draw(size = canvasSize, colorFilter = markFilter)
    }
    with(detailPainter) {
        draw(size = canvasSize, colorFilter = detailFilter)
    }
    if (hugArmsPainter != null) {
        with(hugArmsPainter) {
            draw(size = canvasSize, colorFilter = markFilter)
        }
    }
}

private fun DrawScope.drawAnimatedShieldPose(
    pose: ShieldPoseKind,
    progress: Float,
    basePainter: Painter,
    detailPainter: Painter,
    hugArmsPainter: Painter?,
    markFilter: ColorFilter,
    detailFilter: ColorFilter,
    canvasSize: Size,
) {
    val cycleRadians = progress * 2.0 * PI

    if (pose == ShieldPoseKind.LISTEN) {
        val headTiltDegrees = (-3.5 * (1.0 - cos(cycleRadians))).toFloat()
        val blinkAmount = ((0.07f - abs(progress - 0.46f)) / 0.06f).coerceIn(0f, 1f)
        rotate(
            degrees = headTiltDegrees,
            pivot = center,
        ) {
            with(basePainter) {
                draw(size = canvasSize, colorFilter = markFilter)
            }
            scale(
                scaleX = 1f,
                scaleY = 1f - 0.82f * blinkAmount,
                pivot = Offset(
                    canvasSize.width * listenBlinkAnchorX,
                    canvasSize.height * listenBlinkAnchorY,
                ),
            ) {
                with(detailPainter) {
                    draw(size = canvasSize, colorFilter = detailFilter)
                }
            }
        }
        return
    }

    with(basePainter) {
        draw(size = canvasSize, colorFilter = markFilter)
    }

    when (pose) {
        ShieldPoseKind.HUG -> {
            val heartPulse = ((1.0 - cos(cycleRadians * 2.0)) / 2.0).toFloat()
            val heartScale = 1f + 0.06f * heartPulse
            scale(
                scaleX = heartScale,
                scaleY = heartScale,
                pivot = Offset(
                    canvasSize.width * hugHeartAnchorX,
                    canvasSize.height * hugHeartAnchorY,
                ),
            ) {
                with(detailPainter) {
                    draw(size = canvasSize, colorFilter = detailFilter)
                }
            }
            if (hugArmsPainter != null) {
                with(hugArmsPainter) {
                    draw(size = canvasSize, colorFilter = markFilter)
                }
            }
        }
        ShieldPoseKind.REST -> {
            val shearFactor = (-0.19 * sin(cycleRadians * 2.0)).toFloat()
            drawIntoCanvas { canvas ->
                val nativeCanvas = canvas.nativeCanvas
                nativeCanvas.save()
                try {
                    nativeCanvas.translate(-canvasSize.height * restPivotRatioY * shearFactor, 0f)
                    nativeCanvas.skew(shearFactor, 0f)
                    with(detailPainter) {
                        draw(size = canvasSize, colorFilter = detailFilter)
                    }
                } finally {
                    nativeCanvas.restore()
                }
            }
        }
        ShieldPoseKind.WAVE -> {
            val waveRotationDegrees = (10.0 * sin(cycleRadians * 3.0)).toFloat()
            rotate(
                degrees = waveRotationDegrees,
                pivot = Offset(
                    canvasSize.width * waveAnchorX,
                    canvasSize.height * waveAnchorY,
                ),
            ) {
                with(detailPainter) {
                    draw(size = canvasSize, colorFilter = detailFilter)
                }
            }
        }
        ShieldPoseKind.PRIVACY -> {
            val remainingProgress = 1f - progress
            val handScaleY = 1f - 0.16f * remainingProgress * remainingProgress * remainingProgress
            scale(
                scaleX = 1f,
                scaleY = handScaleY,
                pivot = Offset(
                    canvasSize.width * privacyAnchorX,
                    canvasSize.height * privacyAnchorY,
                ),
            ) {
                with(detailPainter) {
                    draw(size = canvasSize, colorFilter = detailFilter)
                }
            }
        }
        ShieldPoseKind.UMBRELLA -> {
            val rainPhase = (progress * 3f) % 1f
            val rainAlpha = if (progress >= 1f) {
                1f
            } else {
                minOf(1f, (2.0 * sin(rainPhase * PI)).toFloat()).coerceIn(0f, 1f)
            }
            val rainOffsetY = if (progress >= 1f) {
                0f
            } else {
                canvasSize.height * 0.24f * (rainPhase - 0.5f)
            }
            translate(left = 0f, top = rainOffsetY) {
                with(detailPainter) {
                    draw(
                        size = canvasSize,
                        alpha = rainAlpha,
                        colorFilter = detailFilter,
                    )
                }
            }
        }
        ShieldPoseKind.LISTEN -> Unit
    }
}
