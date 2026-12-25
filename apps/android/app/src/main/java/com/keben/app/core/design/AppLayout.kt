package com.keben.app.core.design

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.SnapSpec
import androidx.compose.animation.core.SpringSpec
import androidx.compose.animation.core.TweenSpec
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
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
    private const val predictiveBackDurationMillis = 240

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

    val predictiveBackIntOffsetTween: TweenSpec<IntOffset> = tween(
        durationMillis = predictiveBackDurationMillis,
        easing = FastOutSlowInEasing,
    )

    val placementIntOffsetSpring: SpringSpec<IntOffset> = spring(
        dampingRatio = gentleDampingRatio,
        stiffness = gentleStiffness,
        visibilityThreshold = IntOffset.VisibilityThreshold,
    )

    private val sharedFeedbackTween: TweenSpec<Any> = tween(
        durationMillis = feedbackDurationMillis,
        easing = FastOutSlowInEasing,
    )

    private val sharedGentleSpring: SpringSpec<Any> = spring(
        dampingRatio = gentleDampingRatio,
        stiffness = gentleStiffness,
    )

    private val sharedSnappySpring: SpringSpec<Any> = spring(
        dampingRatio = snappyDampingRatio,
        stiffness = snappyStiffness,
    )

    private val sharedSnapSpec: SnapSpec<Any> = snap()

    @Suppress("UNCHECKED_CAST")
    fun <T> feedbackTween(): TweenSpec<T> = sharedFeedbackTween as TweenSpec<T>

    @Suppress("UNCHECKED_CAST")
    fun <T> gentleSpring(): SpringSpec<T> = sharedGentleSpring as SpringSpec<T>

    @Suppress("UNCHECKED_CAST")
    fun <T> snappySpring(): SpringSpec<T> = sharedSnappySpring as SpringSpec<T>

    @Suppress("UNCHECKED_CAST")
    fun <T> motionSpec(
        spec: FiniteAnimationSpec<T>,
        reduceMotion: Boolean,
    ): FiniteAnimationSpec<T> {
        return if (reduceMotion) sharedSnapSpec as FiniteAnimationSpec<T> else spec
    }
}
