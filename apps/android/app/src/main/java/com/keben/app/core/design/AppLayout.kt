package com.keben.app.core.design

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.SpringSpec
import androidx.compose.animation.core.TweenSpec
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

object AppLayout {
    val pageHorizontal: Dp = 20.dp
    val compactHorizontal: Dp = 16.dp
    val pageTop: Dp = 12.dp
    val pageBottom: Dp = 32.dp
    val cardPadding: Dp = 18.dp
    val compactCardPadding: Dp = 16.dp
    val cardCornerRadius: Dp = 18.dp
    val innerCornerRadius: Dp = 14.dp
    val inputCornerRadius: Dp = 12.dp
    val sectionSpacing: Dp = 24.dp
    val itemSpacing: Dp = 14.dp
    val compactSpacing: Dp = 10.dp
    val minTouchTarget: Dp = 48.dp
    val primaryButtonMinHeight: Dp = 52.dp
    val secondaryButtonMinHeight: Dp = 46.dp
    val inputMinHeight: Dp = 48.dp
    val readingMaxWidth: Dp = 620.dp
    val sheetFormMaxWidth: Dp = 520.dp
}

object AppMotion {
    private const val feedbackDurationMillis = 180
    private const val gentleDampingRatio = 0.90f
    private const val gentleStiffness = 440f
    private const val snappyDampingRatio = 0.88f
    private const val snappyStiffness = 800f

    val feedbackTween: TweenSpec<Float> = tween(
        durationMillis = feedbackDurationMillis,
        easing = FastOutSlowInEasing,
    )

    val gentleSpring: SpringSpec<Float> = spring(
        dampingRatio = gentleDampingRatio,
        stiffness = gentleStiffness,
    )

    val snappySpring: SpringSpec<Float> = spring(
        dampingRatio = snappyDampingRatio,
        stiffness = snappyStiffness,
    )

    fun <T> feedbackTween(): TweenSpec<T> = tween(
        durationMillis = feedbackDurationMillis,
        easing = FastOutSlowInEasing,
    )

    fun <T> gentleSpring(): SpringSpec<T> = spring(
        dampingRatio = gentleDampingRatio,
        stiffness = gentleStiffness,
    )

    fun <T> snappySpring(): SpringSpec<T> = spring(
        dampingRatio = snappyDampingRatio,
        stiffness = snappyStiffness,
    )

    fun <T> specOrSnap(
        spec: FiniteAnimationSpec<T>,
        reduceMotion: Boolean,
    ): FiniteAnimationSpec<T> {
        return if (reduceMotion) snap() else spec
    }

    fun <T> motionSpec(
        spec: FiniteAnimationSpec<T>,
        reduceMotion: Boolean,
    ): FiniteAnimationSpec<T> {
        return specOrSnap(spec = spec, reduceMotion = reduceMotion)
    }
}
