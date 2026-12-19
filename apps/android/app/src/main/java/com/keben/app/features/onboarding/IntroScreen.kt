package com.keben.app.features.onboarding

import android.content.Context
import android.view.accessibility.AccessibilityManager
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.currentStateAsState
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.BinaryHorizonBackground
import com.keben.app.core.design.BinaryHorizonDriver
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ThemeModeQuickToggle
import com.keben.app.core.design.rememberBinaryHorizonDriver
import kotlin.coroutines.coroutineContext
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive

private const val introFrameNanosPerSecond = 1_000_000_000.0
private const val introInitialFrameDeltaSeconds = 1.0 / 60.0
private const val horizonPulseThrottleNanos = 80_000_000L
private const val dragPredictionSeconds = 0.30f
private const val compactHeightThresholdDp = 520f
private const val stage2ScrollableHeightThresholdDp = 640f
private const val stage2ScrollableFontScaleThreshold = 1.3f
private const val stage1WordmarkBaseSizeSp = 52f
private const val stage1WordmarkLineHeightRatio = 1.12f
private const val stage1WordmarkMinSizeSp = 34f
private const val stage1WordmarkMaxFontScale = 1.30f
private const val accessibilityFocusDelayMillis = 120L

private val emblemGlowColor = Color(0xFF2EADFF)
private val lightPrimaryTextColor = Color(0xFF17171C)
private val darkPrimaryTextColor = Color(0xFFF5F5F5)
private val lightActionHintColor = Color(0xFF0A2E80)
private val lightHighContrastActionHintColor = Color(0xFF051A52)

@Composable
fun IntroScreen(
    onLogin: () -> Unit,
    onRegister: () -> Unit,
    modifier: Modifier = Modifier,
    appearance: AppAppearance = AppAppearance.SYSTEM,
    onSelectAppearance: ((AppAppearance) -> Unit)? = null,
) {
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val density = LocalDensity.current
    val hostView = LocalView.current
    val lifecycleState by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val isLifecycleResumed = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    val engine = rememberIntroMotionEngine()
    val horizonDriver = rememberBinaryHorizonDriver()
    val motionFrameState = engine.frame.collectAsStateWithLifecycle()

    val currentOnLogin by rememberUpdatedState(onLogin)
    val currentOnRegister by rememberUpdatedState(onRegister)
    val handleContinue = remember(engine) {
        {
            engine.triggerDomeLiftWave()
            engine.settle(1f)
        }
    }
    val handleLogin = remember { { currentOnLogin() } }
    val handleRegister = remember { { currentOnRegister() } }

    val showsActions by remember(motionFrameState) {
        derivedStateOf { motionFrameState.value.showsActions }
    }
    val emblemTapCount by remember(motionFrameState) {
        derivedStateOf { motionFrameState.value.emblemTapCount }
    }

    var previousShowsActions by remember { mutableStateOf(engine.showsActions) }
    var previousEmblemTapCount by remember { mutableIntStateOf(engine.emblemTapCount) }
    var hasTriggeredEntranceWave by remember { mutableStateOf(false) }

    LaunchedEffect(engine, isLifecycleResumed) {
        engine.setActive(isLifecycleResumed)
    }

    LaunchedEffect(engine, reduceMotion) {
        engine.setReduceMotion(reduceMotion)
    }

    LaunchedEffect(engine, isLifecycleResumed, reduceMotion, isInspection) {
        if (isLifecycleResumed && !reduceMotion && !isInspection && !hasTriggeredEntranceWave && engine.progress < 0.05f) {
            hasTriggeredEntranceWave = true
            engine.triggerDomeEntranceWave()
        }
    }

    LaunchedEffect(engine, isLifecycleResumed, reduceMotion, isInspection) {
        if (!isLifecycleResumed || reduceMotion || isInspection) {
            return@LaunchedEffect
        }
        while (coroutineContext.isActive) {
            if (!engine.shouldRunFrameLoop()) {
                engine.wakeSignal.receive()
            }
            engine.wakeSignal.tryReceive()
            var lastFrameNanos = 0L
            while (coroutineContext.isActive && engine.shouldRunFrameLoop()) {
                val frameNanos = withFrameNanos { it }
                val deltaSeconds = if (lastFrameNanos == 0L) {
                    introInitialFrameDeltaSeconds
                } else {
                    (frameNanos - lastFrameNanos) / introFrameNanosPerSecond
                }
                lastFrameNanos = frameNanos
                engine.step(deltaSeconds)
            }
        }
    }

    LaunchedEffect(showsActions) {
        if (!previousShowsActions && showsActions) {
            AppHaptics.mediumImpact(hostView)
        }
        previousShowsActions = showsActions
    }

    LaunchedEffect(emblemTapCount) {
        if (emblemTapCount > previousEmblemTapCount) {
            AppHaptics.lightImpact(hostView)
        }
        previousEmblemTapCount = emblemTapCount
    }

    BoxWithConstraints(
        modifier = modifier.fillMaxSize(),
    ) {
        val viewportWidthDp = maxWidth.value
        val viewportHeightDp = maxHeight.value
        val densityPx = max(density.density, 0.001f)
        val viewportWidthPx = viewportWidthDp * densityPx
        val viewportHeightPx = viewportHeightDp * densityPx
        val safeDrawing = WindowInsets.safeDrawing
        val safeTopDp = safeDrawing.getTop(density) / densityPx
        val safeBottomDp = safeDrawing.getBottom(density) / densityPx
        val compactHeight = viewportHeightDp < compactHeightThresholdDp
        val needsScrollableStage2 = maxHeight < stage2ScrollableHeightThresholdDp.dp ||
            density.fontScale >= stage2ScrollableFontScaleThreshold

        val spanDp = introEmblemSpanDp(viewportWidthDp, viewportHeightDp)
        val stage2DiameterDp = introSettledDiameterDp(spanDp)
        val stage2CenterYPx = introEmblemCenterYDp(viewportHeightDp, 1f) * densityPx
        val stage2EmblemBottomDp = introEmblemCenterYDp(viewportHeightDp, 1f) + max(22f, introEmblemRadiusDp(spanDp, 1f))
        val stage2TopInsetDp = max(safeTopDp + 12f, stage2EmblemBottomDp + 12f)
        val stage1DomeHeightDp = max(viewportHeightDp - introEmblemTopYDp(viewportHeightDp, spanDp, 0f), 96f)
        var shaderRenderFailed by remember { mutableStateOf(false) }
        val handleShaderUnavailable = remember { { shaderRenderFailed = true } }
        val canUseParabolicShader = rememberCanUseParabolicDomeShader()
        val useParabolicShader = !shaderRenderFailed && canUseParabolicShader
        val accentColor = KeBenTheme.colors.accent

        Box(
            modifier = Modifier
                .fillMaxSize()
                .parabolicDomeBackdropEffect(
                    enabled = useParabolicShader,
                    viewportWidthDp = viewportWidthDp,
                    viewportHeightDp = viewportHeightDp,
                    spanDp = spanDp,
                    densityPx = densityPx,
                    isDark = isDark,
                    isHighContrast = isHighContrast,
                    glowColor = emblemGlowColor,
                    motionFrameState = motionFrameState,
                    onEffectUnavailable = handleShaderUnavailable,
                ),
        ) {
            BinaryHorizonBackground(
                driver = horizonDriver,
                modifier = Modifier.fillMaxSize(),
            )

            IntroShieldRingsHost(
                motionFrameState = motionFrameState,
                spanDp = spanDp,
                stage2CenterYPx = stage2CenterYPx,
                isDark = isDark,
            )

            IntroTitlesLayer(
                viewportHeightDp = viewportHeightDp,
                safeTopDp = safeTopDp,
                spanDp = spanDp,
                compactHeight = compactHeight,
                motionFrameState = motionFrameState,
            )
        }

        if (!useParabolicShader) {
            ParabolicDomeFallbackLayer(
                viewportWidthDp = viewportWidthDp,
                viewportHeightDp = viewportHeightDp,
                spanDp = spanDp,
                densityPx = densityPx,
                isDark = isDark,
                isHighContrast = isHighContrast,
                accentColor = accentColor,
                glowColor = emblemGlowColor,
                motionFrameState = motionFrameState,
                modifier = Modifier.fillMaxSize(),
            )
        }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .semantics { hideFromAccessibility() },
            contentAlignment = Alignment.Center,
        ) {
            Box(
                modifier = Modifier.graphicsLayer {
                    val frame = motionFrameState.value
                    val baseCenterYDp = introEmblemCenterYDp(viewportHeightDp, frame.progress)
                    translationX = frame.offsetXDp * densityPx
                    translationY = (baseCenterYDp - viewportHeightDp * 0.5f + frame.offsetYDp) * densityPx
                },
                contentAlignment = Alignment.Center,
            ) {
                IntroEmblemMarkLayer(
                    motionFrameState = motionFrameState,
                    spanDp = spanDp,
                    stage2DiameterDp = stage2DiameterDp,
                    animated = showsActions && isLifecycleResumed,
                    restartTrigger = emblemTapCount,
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .semantics { hideFromAccessibility() }
                .pointerInput(viewportWidthDp, viewportHeightDp, densityPx) {
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false)
                        val startPositionPx = down.position
                        val velocityTracker = VelocityTracker()
                        velocityTracker.addPosition(down.uptimeMillis, startPositionPx)
                        var lastHorizonPulseNanos = pulseHorizonThrottled(
                            driver = horizonDriver,
                            positionPx = startPositionPx,
                            viewportWidthPx = viewportWidthPx,
                            viewportHeightPx = viewportHeightPx,
                            lastPulseNanos = 0L,
                        )
                        engine.dragChanged(
                            startLocationDp = Offset(
                                x = startPositionPx.x / densityPx,
                                y = startPositionPx.y / densityPx,
                            ),
                            translationDp = Offset.Zero,
                            viewportWidthDp = viewportWidthDp,
                            viewportHeightDp = viewportHeightDp,
                        )

                        var lastPositionPx = startPositionPx
                        var finished = false
                        var cancelled = false
                        try {
                            while (!finished && !cancelled) {
                                val event = awaitPointerEvent()
                                val pointerChange = event.changes.firstOrNull { it.id == down.id }
                                when {
                                    pointerChange == null || pointerChange.isConsumed -> {
                                        cancelled = true
                                    }
                                    !pointerChange.pressed -> {
                                        lastPositionPx = pointerChange.position
                                        velocityTracker.addPosition(pointerChange.uptimeMillis, lastPositionPx)
                                        finished = true
                                    }
                                    else -> {
                                        lastPositionPx = pointerChange.position
                                        velocityTracker.addPosition(pointerChange.uptimeMillis, lastPositionPx)
                                        lastHorizonPulseNanos = pulseHorizonThrottled(
                                            driver = horizonDriver,
                                            positionPx = lastPositionPx,
                                            viewportWidthPx = viewportWidthPx,
                                            viewportHeightPx = viewportHeightPx,
                                            lastPulseNanos = lastHorizonPulseNanos,
                                        )
                                        val translationPx = lastPositionPx - startPositionPx
                                        engine.dragChanged(
                                            startLocationDp = Offset(
                                                x = startPositionPx.x / densityPx,
                                                y = startPositionPx.y / densityPx,
                                            ),
                                            translationDp = Offset(
                                                x = translationPx.x / densityPx,
                                                y = translationPx.y / densityPx,
                                            ),
                                            viewportWidthDp = viewportWidthDp,
                                            viewportHeightDp = viewportHeightDp,
                                        )
                                        pointerChange.consume()
                                    }
                                }
                            }
                        } finally {
                            if (!finished && !cancelled) {
                                engine.cancelDrag()
                            }
                        }

                        if (cancelled) {
                            engine.cancelDrag()
                        } else {
                            val translationDp = Offset(
                                x = (lastPositionPx.x - startPositionPx.x) / densityPx,
                                y = (lastPositionPx.y - startPositionPx.y) / densityPx,
                            )
                            val velocityPx = velocityTracker.calculateVelocity()
                            val velocityDp = Offset(
                                x = velocityPx.x / densityPx,
                                y = velocityPx.y / densityPx,
                            )
                            val predictedDp = Offset(
                                x = translationDp.x + velocityDp.x * dragPredictionSeconds,
                                y = translationDp.y + velocityDp.y * dragPredictionSeconds,
                            )
                            engine.dragEnded(
                                translationDp = translationDp,
                                predictedDp = predictedDp,
                                velocityDp = velocityDp,
                                viewportWidthDp = viewportWidthDp,
                                viewportHeightDp = viewportHeightDp,
                            )
                        }
                    }
                },
        )

        IntroActionControls(
            isDark = isDark,
            isHighContrast = isHighContrast,
            compactHeight = compactHeight,
            needsScrollableStage2 = needsScrollableStage2,
            stage1DomeHeightDp = stage1DomeHeightDp,
            stage2TopInsetDp = stage2TopInsetDp,
            safeBottomDp = safeBottomDp,
            motionFrameState = motionFrameState,
            interactive = showsActions,
            isLifecycleResumed = isLifecycleResumed,
            onContinue = handleContinue,
            onLogin = handleLogin,
            onRegister = handleRegister,
        )

        if (onSelectAppearance != null) {
            Box(
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.End),
                    )
                    .padding(top = 8.dp, end = 16.dp),
            ) {
                ThemeModeQuickToggle(
                    appearance = appearance,
                    onSelectAppearance = onSelectAppearance,
                )
            }
        }
    }
}

@Composable
private fun IntroShieldRingsHost(
    motionFrameState: State<IntroMotionFrame>,
    spanDp: Float,
    stage2CenterYPx: Float,
    isDark: Boolean,
) {
    val showsRings by remember(motionFrameState) {
        derivedStateOf {
            val frame = motionFrameState.value
            frame.ringsReveal * introSmoothStep(INTRO_RINGS_REVEAL_START, 0.96f, frame.progress) > 0.002f
        }
    }
    if (showsRings) {
        val amountProvider = remember(motionFrameState) {
            {
                val frame = motionFrameState.value
                frame.ringsReveal * introSmoothStep(INTRO_RINGS_REVEAL_START, 0.96f, frame.progress)
            }
        }
        val driftTimeProvider = remember(motionFrameState) {
            { motionFrameState.value.driftTime }
        }
        IntroShieldRingsLayer(
            spanDp = spanDp,
            stage2CenterYPx = stage2CenterYPx,
            amountProvider = amountProvider,
            driftTimeProvider = driftTimeProvider,
            isDark = isDark,
            modifier = Modifier.fillMaxSize(),
        )
    }
}

@Composable
private fun IntroEmblemMarkLayer(
    motionFrameState: State<IntroMotionFrame>,
    spanDp: Float,
    stage2DiameterDp: Float,
    animated: Boolean,
    restartTrigger: Int,
) {
    val showsMark by remember(motionFrameState) {
        derivedStateOf {
            introSmoothStep(0.74f, 0.96f, motionFrameState.value.progress) > 0.002f
        }
    }
    if (!showsMark) {
        return
    }
    val stage2Pose = rememberIntroShieldIdlePose(
        animated = animated,
        restartTrigger = restartTrigger,
    )
    AnimatedKeBenVectorMark(
        pose = stage2Pose,
        size = (stage2DiameterDp * 0.56f).dp,
        color = KeBenTheme.colors.mark,
        modifier = Modifier.graphicsLayer {
            val progress = motionFrameState.value.progress
            val markAlpha = introSmoothStep(0.74f, 0.96f, progress)
            val radiusDp = introEmblemRadiusDp(spanDp, progress)
            val diameterDp = max(radiusDp * 2f, 44f)
            val emblemScale = diameterDp / stage2DiameterDp
            val markScale = if (markAlpha > 0.005f) {
                (0.76f + 0.24f * markAlpha) * emblemScale
            } else {
                1f
            }
            scaleX = markScale
            scaleY = markScale
            alpha = markAlpha
        },
    )
}

private fun pulseHorizonThrottled(
    driver: BinaryHorizonDriver,
    positionPx: Offset,
    viewportWidthPx: Float,
    viewportHeightPx: Float,
    lastPulseNanos: Long,
): Long {
    if (viewportWidthPx <= 0f || viewportHeightPx <= 0f) {
        return lastPulseNanos
    }
    val nowNanos = System.nanoTime()
    if (lastPulseNanos != 0L && nowNanos - lastPulseNanos < horizonPulseThrottleNanos) {
        return lastPulseNanos
    }
    driver.pulse(
        normalizedX = (positionPx.x / viewportWidthPx).coerceIn(0f, 1f),
        normalizedY = (positionPx.y / viewportHeightPx).coerceIn(0f, 1f),
    )
    return nowNanos
}

@Composable
private fun IntroTitlesLayer(
    viewportHeightDp: Float,
    safeTopDp: Float,
    spanDp: Float,
    compactHeight: Boolean,
    motionFrameState: State<IntroMotionFrame>,
) {
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val density = LocalDensity.current
    val densityPx = density.density
    val fontScale = density.fontScale

    val showsStage1Title by remember(motionFrameState) {
        derivedStateOf {
            (1f - introSmoothStep(0.34f, 0.56f, motionFrameState.value.progress)) > 0.01f
        }
    }
    val isStage1Accessible by remember(motionFrameState) {
        derivedStateOf {
            (1f - introSmoothStep(0.34f, 0.56f, motionFrameState.value.progress)) >= 0.5f
        }
    }

    val primaryTextColor = when {
        isHighContrast -> colors.textPrimary
        isDark -> darkPrimaryTextColor
        else -> lightPrimaryTextColor
    }

    val wordmarkYDp = if (compactHeight) {
        max(safeTopDp + 40f, introEmblemTopYDp(viewportHeightDp, spanDp, 0f) * 0.50f)
    } else {
        viewportHeightDp * 0.44f
    }
    val wordmarkYPx = wordmarkYDp * densityPx

    val effectiveWordmarkSp = if (fontScale > stage1WordmarkMaxFontScale) {
        (stage1WordmarkBaseSizeSp * stage1WordmarkMaxFontScale / fontScale)
            .coerceAtLeast(stage1WordmarkMinSizeSp)
    } else {
        stage1WordmarkBaseSizeSp
    }
    val wordmarkStyle = remember(typography, effectiveWordmarkSp) {
        typography.largeTitle.copy(
            fontSize = effectiveWordmarkSp.sp,
            lineHeight = (effectiveWordmarkSp * stage1WordmarkLineHeightRatio).sp,
            fontWeight = typography.bodySemibold.fontWeight,
            letterSpacing = (-0.8).sp,
        )
    }

    Box(
        modifier = Modifier.fillMaxSize(),
        contentAlignment = Alignment.TopCenter,
    ) {
        if (showsStage1Title) {
            val stage1SemanticsModifier = if (isStage1Accessible) {
                Modifier.semantics { heading() }
            } else {
                Modifier.clearAndSetSemantics { hideFromAccessibility() }
            }
            Text(
                text = "Kề Bên",
                style = wordmarkStyle,
                color = primaryTextColor,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
                modifier = Modifier
                    .padding(horizontal = 28.dp)
                    .layout { measurable, constraints ->
                        val placeable = measurable.measure(constraints)
                        val topY = (wordmarkYPx - placeable.height * 0.5f).roundToInt()
                        layout(placeable.width, placeable.height) {
                            placeable.placeRelative(x = 0, y = topY)
                        }
                    }
                    .graphicsLayer {
                        val introFade = introSmoothStep(0.34f, 0.56f, motionFrameState.value.progress)
                        alpha = (1f - introFade).coerceIn(0f, 1f)
                        translationY = -10f * introFade * densityPx
                    }
                    .then(stage1SemanticsModifier),
            )
        }
    }
}

@Composable
private fun IntroActionControls(
    isDark: Boolean,
    isHighContrast: Boolean,
    compactHeight: Boolean,
    needsScrollableStage2: Boolean,
    stage1DomeHeightDp: Float,
    stage2TopInsetDp: Float,
    safeBottomDp: Float,
    motionFrameState: State<IntroMotionFrame>,
    interactive: Boolean,
    isLifecycleResumed: Boolean,
    onContinue: () -> Unit,
    onLogin: () -> Unit,
    onRegister: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val densityPx = LocalDensity.current.density
    val loginFocusRequester = remember { FocusRequester() }
    val currentOnContinue by rememberUpdatedState(onContinue)
    var wasInteractive by remember { mutableStateOf(interactive) }

    val showsHint by remember(motionFrameState) {
        derivedStateOf {
            (1f - introSmoothStep(0f, 0.14f, motionFrameState.value.progress)) > 0.01f
        }
    }
    val isHintInteractive by remember(motionFrameState) {
        derivedStateOf {
            (1f - introSmoothStep(0f, 0.14f, motionFrameState.value.progress)) > 0.5f
        }
    }
    val showsStage2Content by remember(motionFrameState) {
        derivedStateOf {
            introSmoothStep(0.84f, 1f, motionFrameState.value.progress) > 0.01f
        }
    }
    val isStage2TitleAccessible by remember(motionFrameState) {
        derivedStateOf {
            introSmoothStep(0.86f, 0.96f, motionFrameState.value.progress) >= 0.5f
        }
    }

    val primaryTextColor = when {
        isHighContrast -> colors.textPrimary
        isDark -> darkPrimaryTextColor
        else -> lightPrimaryTextColor
    }
    val secondaryTextColor = if (isDark) {
        Color.White.copy(alpha = if (isHighContrast) 0.90f else 0.76f)
    } else {
        Color.Black.copy(alpha = if (isHighContrast) 0.80f else 0.62f)
    }
    val actionHintColor = if (isDark) {
        Color.White.copy(alpha = if (isHighContrast) 1.0f else 0.90f)
    } else if (isHighContrast) {
        lightHighContrastActionHintColor
    } else {
        lightActionHintColor
    }

    var shouldFocusLoginOnStage2 by remember { mutableStateOf(false) }

    LaunchedEffect(interactive) {
        if (!wasInteractive && interactive) {
            val accessibilityManager = context.getSystemService(Context.ACCESSIBILITY_SERVICE) as? AccessibilityManager
            if (shouldFocusLoginOnStage2 || accessibilityManager?.isTouchExplorationEnabled == true) {
                shouldFocusLoginOnStage2 = false
                delay(accessibilityFocusDelayMillis)
                runCatching { loginFocusRequester.requestFocus() }
            }
        }
        wasInteractive = interactive
    }

    Box(
        modifier = Modifier.fillMaxSize(),
        contentAlignment = Alignment.BottomCenter,
    ) {
        if (showsHint) {
            val hintInteractionSource = remember { MutableInteractionSource() }
            val isHintFocused by hintInteractionSource.collectIsFocusedAsState()
            var pendingHintActivationKey by remember { mutableStateOf<Key?>(null) }

            LaunchedEffect(isHintFocused, isHintInteractive) {
                if (!isHintFocused || !isHintInteractive) {
                    pendingHintActivationKey = null
                }
            }

            val hintSemanticsModifier = if (isHintInteractive) {
                Modifier
                    .then(
                        if (isHintFocused) {
                            Modifier.border(
                                width = 2.dp,
                                color = Color.White,
                                shape = CircleShape,
                            )
                        } else {
                            Modifier
                        },
                    )
                    .focusable(
                        enabled = true,
                        interactionSource = hintInteractionSource,
                    )
                    .onKeyEvent { keyEvent ->
                        val isActivationKey = keyEvent.key == Key.Enter ||
                            keyEvent.key == Key.NumPadEnter ||
                            keyEvent.key == Key.Spacebar ||
                            keyEvent.key == Key.DirectionCenter
                        if (!isActivationKey) {
                            false
                        } else if (keyEvent.type == KeyEventType.KeyDown) {
                            if (keyEvent.nativeKeyEvent.repeatCount == 0) {
                                pendingHintActivationKey = keyEvent.key
                            }
                            true
                        } else if (keyEvent.type == KeyEventType.KeyUp && pendingHintActivationKey == keyEvent.key) {
                            pendingHintActivationKey = null
                            shouldFocusLoginOnStage2 = true
                            currentOnContinue()
                            true
                        } else {
                            false
                        }
                    }
                    .semantics(mergeDescendants = true) {
                        role = Role.Button
                        contentDescription = "Tiếp tục"
                        onClick {
                            currentOnContinue()
                            true
                        }
                    }
            } else {
                Modifier.clearAndSetSemantics { hideFromAccessibility() }
            }

            val reduceMotion = LocalReduceMotion.current
            val handlePaddingBottomDp = max(
                safeBottomDp + if (compactHeight) 14f else 20f,
                stage1DomeHeightDp * 0.40f - 24f,
            )
            val arrowFloatState = if (reduceMotion || !isHintInteractive || !isLifecycleResumed) {
                null
            } else {
                val floatTransition = rememberInfiniteTransition(label = "introSwipeArrowFloat")
                floatTransition.animateFloat(
                    initialValue = 0f,
                    targetValue = -2.5f,
                    animationSpec = infiniteRepeatable(
                        animation = tween(durationMillis = 1200, easing = FastOutSlowInEasing),
                        repeatMode = RepeatMode.Reverse,
                    ),
                    label = "introSwipeArrowOffset",
                )
            }
            val handleBarColor = Color.White.copy(alpha = if (isHighContrast) 0.94f else 0.78f)
            val arrowColor = Color.White.copy(alpha = if (isHighContrast) 1.0f else 0.90f)

            Column(
                modifier = Modifier
                    .padding(bottom = handlePaddingBottomDp.dp)
                    .defaultMinSize(
                        minWidth = 88.dp,
                        minHeight = 56.dp,
                    )
                    .graphicsLayer {
                        val frame = motionFrameState.value
                        alpha = (1f - introSmoothStep(0f, 0.14f, frame.progress)).coerceIn(0f, 1f)
                        translationY = (
                            frame.offsetYDp + frame.domeApexOffsetDp * 0.45f - frame.progress * 36f
                            ) * densityPx
                    }
                    .then(hintSemanticsModifier)
                    .padding(horizontal = 24.dp, vertical = 10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterVertically),
            ) {
                Box(
                    modifier = Modifier
                        .size(width = 28.dp, height = 3.5.dp)
                        .background(color = handleBarColor, shape = CircleShape)
                        .semantics { hideFromAccessibility() },
                )
                IntroSwipeUpArrow(
                    color = arrowColor,
                    modifier = Modifier.graphicsLayer {
                        translationY = (arrowFloatState?.value ?: 0f) * densityPx
                    },
                )
            }
        }

        if (showsStage2Content) {
            val horizontalSafeModifier = Modifier.windowInsetsPadding(
                WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal),
            )

            if (needsScrollableStage2) {
                val stage2ScrollState = rememberScrollState()
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .then(horizontalSafeModifier)
                        .padding(top = stage2TopInsetDp.dp)
                        .verticalScroll(stage2ScrollState, enabled = interactive)
                        .padding(
                            top = 8.dp,
                            bottom = (safeBottomDp + if (compactHeight) 12f else 18f).dp,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(if (compactHeight) 14.dp else 20.dp),
                ) {
                    Stage2TitleBlock(
                        primaryTextColor = primaryTextColor,
                        secondaryTextColor = secondaryTextColor,
                        densityPx = densityPx,
                        motionFrameState = motionFrameState,
                        isAccessible = isStage2TitleAccessible,
                    )
                    Stage2ActionButtons(
                        actionHintColor = actionHintColor,
                        densityPx = densityPx,
                        motionFrameState = motionFrameState,
                        interactive = interactive,
                        loginFocusRequester = loginFocusRequester,
                        onLogin = onLogin,
                        onRegister = onRegister,
                    )
                }
            } else {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .then(horizontalSafeModifier)
                        .padding(top = stage2TopInsetDp.dp)
                        .padding(bottom = (safeBottomDp + 18f).dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Spacer(modifier = Modifier.weight(1f))
                    Stage2TitleBlock(
                        primaryTextColor = primaryTextColor,
                        secondaryTextColor = secondaryTextColor,
                        densityPx = densityPx,
                        motionFrameState = motionFrameState,
                        isAccessible = isStage2TitleAccessible,
                    )
                    Spacer(modifier = Modifier.weight(2f))
                    Stage2ActionButtons(
                        actionHintColor = actionHintColor,
                        densityPx = densityPx,
                        motionFrameState = motionFrameState,
                        interactive = interactive,
                        loginFocusRequester = loginFocusRequester,
                        onLogin = onLogin,
                        onRegister = onRegister,
                    )
                }
            }
        }
    }
}

@Composable
private fun Stage2TitleBlock(
    primaryTextColor: Color,
    secondaryTextColor: Color,
    densityPx: Float,
    motionFrameState: State<IntroMotionFrame>,
    isAccessible: Boolean,
) {
    val typography = KeBenTheme.typography
    val headerSemantics = if (isAccessible) {
        Modifier.semantics { heading() }
    } else {
        Modifier.clearAndSetSemantics { hideFromAccessibility() }
    }
    val subSemantics = if (isAccessible) {
        Modifier
    } else {
        Modifier.clearAndSetSemantics { hideFromAccessibility() }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .graphicsLayer {
                val titleAlpha = introSmoothStep(0.86f, 0.96f, motionFrameState.value.progress)
                alpha = titleAlpha
                translationY = 10f * (1f - titleAlpha) * densityPx
            },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(
            text = "Kề Bên",
            style = typography.title,
            color = primaryTextColor,
            textAlign = TextAlign.Center,
            maxLines = 3,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier
                .padding(horizontal = 28.dp)
                .then(headerSemantics),
        )
        Spacer(modifier = Modifier.height(8.dp))
        Text(
            text = "An toàn và kín đáo để lên tiếng",
            style = typography.detail,
            color = secondaryTextColor,
            textAlign = TextAlign.Center,
            maxLines = 4,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier
                .padding(horizontal = 32.dp)
                .then(subSemantics),
        )
    }
}

@Composable
private fun Stage2ActionButtons(
    actionHintColor: Color,
    densityPx: Float,
    motionFrameState: State<IntroMotionFrame>,
    interactive: Boolean,
    loginFocusRequester: FocusRequester,
    onLogin: () -> Unit,
    onRegister: () -> Unit,
) {
    val typography = KeBenTheme.typography
    val actionSemanticsModifier = if (interactive) {
        Modifier
    } else {
        Modifier.clearAndSetSemantics { hideFromAccessibility() }
    }

    Column(
        modifier = Modifier
            .widthIn(max = 380.dp)
            .fillMaxWidth()
            .padding(horizontal = 24.dp)
            .graphicsLayer {
                val actionAlpha = introSmoothStep(0.84f, 1f, motionFrameState.value.progress)
                alpha = actionAlpha
                translationY = (1f - actionAlpha) * 18f * densityPx
            }
            .then(actionSemanticsModifier),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        ProminentCapsuleButton(
            text = "Đăng nhập",
            onClick = onLogin,
            enabled = interactive,
            modifier = Modifier
                .fillMaxWidth()
                .focusRequester(loginFocusRequester),
        )

        TextButton(
            onClick = onRegister,
            enabled = interactive,
            shape = CircleShape,
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
            colors = ButtonDefaults.textButtonColors(
                contentColor = actionHintColor,
                disabledContentColor = actionHintColor,
            ),
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget),
        ) {
            Text(
                text = "Đăng ký bằng mã mời",
                style = typography.detailSemibold,
                color = actionHintColor,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun IntroSwipeUpArrow(
    color: Color,
    modifier: Modifier = Modifier,
) {
    Spacer(
        modifier = modifier
            .size(width = 16.dp, height = 16.dp)
            .semantics { hideFromAccessibility() }
            .drawWithCache {
                val strokeWidthPx = 1.6.dp.toPx()
                val centerX = size.width * 0.5f
                val topY = strokeWidthPx * 1.1f
                val bottomY = size.height - strokeWidthPx * 0.8f
                val headSize = size.width * 0.28f
                val arrowPath = Path().apply {
                    moveTo(centerX, bottomY)
                    lineTo(centerX, topY)
                    moveTo(centerX - headSize, topY + headSize)
                    lineTo(centerX, topY)
                    lineTo(centerX + headSize, topY + headSize)
                }
                val arrowStroke = Stroke(
                    width = strokeWidthPx,
                    cap = StrokeCap.Round,
                    join = StrokeJoin.Round,
                )
                onDrawBehind {
                    drawPath(
                        path = arrowPath,
                        color = color,
                        style = arrowStroke,
                    )
                }
            },
    )
}
