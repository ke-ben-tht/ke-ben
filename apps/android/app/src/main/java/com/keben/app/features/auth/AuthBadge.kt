package com.keben.app.features.auth

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.features.onboarding.AnimatedKeBenVectorMark
import com.keben.app.features.onboarding.rememberShieldWatchDriver

private val networkShieldSize = 76.dp
private val badgeHitWidth = 112.dp
private val badgeHitHeight = 76.dp
private val badgeCircleSize = 64.dp
private val badgeMarkSize = 44.dp
private val badgeHighContrastStrokeWidth = 1.5.dp

@Composable
fun AuthBadge(
    passwordLength: Int,
    isPasswordFocused: Boolean,
    showsPassword: Boolean,
    isNetworkError: Boolean,
    modifier: Modifier = Modifier,
) {
    if (isNetworkError) {
        ShieldPose(
            pose = ShieldPoseKind.UMBRELLA,
            size = networkShieldSize,
            modifier = modifier,
        )
        return
    }

    InteractiveAuthBadge(
        passwordLength = passwordLength,
        isPasswordFocused = isPasswordFocused,
        showsPassword = showsPassword,
        modifier = modifier,
    )
}

@Composable
private fun InteractiveAuthBadge(
    passwordLength: Int,
    isPasswordFocused: Boolean,
    showsPassword: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val densityScale = LocalDensity.current.density
    val lifecycleOwner = LocalLifecycleOwner.current
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val motionAllowed = !reduceMotion &&
        !isInspection &&
        lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    val driver = rememberShieldWatchDriver()
    val watchSnapshot by driver.state.collectAsStateWithLifecycle()

    LaunchedEffect(driver, motionAllowed) {
        driver.configure(
            motionEnabled = motionAllowed,
            idleEnabled = true,
        )
    }

    LaunchedEffect(driver, isPasswordFocused, passwordLength, showsPassword) {
        driver.updateWatch(
            isFocused = isPasswordFocused,
            passwordLength = passwordLength,
            showsPassword = showsPassword,
        )
    }

    Box(
        modifier = modifier
            .size(width = badgeHitWidth, height = badgeHitHeight)
            .pointerInput(driver, densityScale) {
                detectTapGestures(
                    onTap = { tapOffset ->
                        val offsetXDp = (tapOffset.x - size.width * 0.5f) / densityScale
                        driver.poke(offsetX = offsetXDp)
                    },
                )
            }
            .pointerInput(driver, densityScale) {
                awaitPointerEventScope {
                    while (true) {
                        val event = awaitPointerEvent()
                        when (event.type) {
                            PointerEventType.Enter,
                            PointerEventType.Move -> {
                                val pointer = event.changes.firstOrNull()
                                if (pointer != null && pointer.type != PointerType.Touch) {
                                    val offsetXDp = (pointer.position.x - size.width * 0.5f) / densityScale
                                    driver.hoverMoved(offsetX = offsetXDp)
                                }
                            }

                            PointerEventType.Exit -> {
                                driver.hoverEnded()
                            }
                        }
                    }
                }
            }
            .clearAndSetSemantics {
                hideFromAccessibility()
            },
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(badgeCircleSize)
                .clip(CircleShape)
                .background(colors.pillTrackBackground, CircleShape)
                .then(
                    if (isHighContrast) {
                        Modifier.border(
                            BorderStroke(badgeHighContrastStrokeWidth, colors.cardStroke),
                            CircleShape,
                        )
                    } else {
                        Modifier
                    },
                ),
            contentAlignment = Alignment.Center,
        ) {
            AnimatedKeBenVectorMark(
                pose = watchSnapshot.pose,
                size = badgeMarkSize,
                color = colors.mark,
            )
        }
    }
}
