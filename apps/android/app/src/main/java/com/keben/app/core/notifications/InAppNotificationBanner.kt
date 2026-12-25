package com.keben.app.core.notifications

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.platform.AccessibilityManager
import androidx.compose.ui.platform.LocalAccessibilityManager
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import com.keben.app.R
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val BANNER_AUTO_DISMISS_DURATION_MS: Long = 4_500L
private const val BANNER_FLING_VELOCITY_DP_PER_SECOND: Float = 360f
private const val BANNER_TRANSLUCENT_ALPHA: Float = 0.94f
private val bannerMaxWidth = 460.dp
private val bannerCornerRadius = 20.dp
private val bannerShape = RoundedCornerShape(bannerCornerRadius)
private val bannerHorizontalMargin = 12.dp
private val bannerTopMargin = 6.dp
private val bannerHorizontalPadding = 14.dp
private val bannerVerticalPadding = 12.dp
private val bannerAvatarSize = 40.dp
private val bannerAvatarIconSize = 18.dp
private val bannerChevronSize = 16.dp
private val bannerDismissDragThreshold = 24.dp
private val bannerShadowElevationLight = 8.dp
private val bannerShadowElevationDark = 10.dp

internal fun resolveBannerAutoDismissTimeoutMillis(
    accessibilityManager: AccessibilityManager?,
): Long {
    val recommended = accessibilityManager?.calculateRecommendedTimeoutMillis(
        originalTimeoutMillis = BANNER_AUTO_DISMISS_DURATION_MS,
        containsIcons = true,
        containsText = true,
        containsControls = true,
    ) ?: BANNER_AUTO_DISMISS_DURATION_MS
    return recommended.coerceAtLeast(BANNER_AUTO_DISMISS_DURATION_MS)
}

@Composable
fun InAppNotificationBannerOverlay(
    banner: InAppMessageBanner?,
    onActivate: (InAppMessageBanner) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val reduceMotion = LocalReduceMotion.current
    val accessibilityManager = LocalAccessibilityManager.current
    val currentOnActivate by rememberUpdatedState(onActivate)
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val latestBanner by rememberUpdatedState(banner)

    var displayedBanner by remember { mutableStateOf(banner) }
    val activeDisplayedBanner = banner ?: displayedBanner

    LaunchedEffect(banner) {
        if (banner != null) {
            displayedBanner = banner
        }
    }

    LaunchedEffect(banner?.id, accessibilityManager) {
        val active = banner ?: return@LaunchedEffect
        delay(resolveBannerAutoDismissTimeoutMillis(accessibilityManager))
        if (latestBanner?.id == active.id) {
            currentOnDismiss()
        }
    }

    val enterTransition = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.gentleSpring()) +
            slideInVertically(animationSpec = AppMotion.gentleSpring()) { fullHeight -> -fullHeight }
    }
    val exitTransition = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            slideOutVertically(animationSpec = AppMotion.feedbackTween()) { fullHeight -> -fullHeight }
    }

    val visibleState = remember { MutableTransitionState(banner != null) }
    visibleState.targetState = banner != null

    if (visibleState.currentState || visibleState.targetState) {
        Popup(
            alignment = Alignment.TopCenter,
            properties = PopupProperties(
                focusable = false,
                dismissOnBackPress = false,
                dismissOnClickOutside = false,
                clippingEnabled = false,
            ),
        ) {
            Box(
                modifier = modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal),
                    )
                    .padding(horizontal = bannerHorizontalMargin, vertical = bannerTopMargin),
                contentAlignment = Alignment.TopCenter,
            ) {
                AnimatedVisibility(
                    visibleState = visibleState,
                    enter = enterTransition,
                    exit = exitTransition,
                ) {
                    val activeBanner = activeDisplayedBanner ?: return@AnimatedVisibility
                    InAppNotificationBannerCard(
                        banner = activeBanner,
                        onActivate = {
                            if (latestBanner?.id == activeBanner.id) {
                                currentOnActivate(activeBanner)
                            }
                        },
                        onDismiss = {
                            if (latestBanner?.id == activeBanner.id) {
                                currentOnDismiss()
                            }
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun InAppNotificationBannerCard(
    banner: InAppMessageBanner,
    onActivate: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnActivate by rememberUpdatedState(onActivate)
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val currentReduceMotion by rememberUpdatedState(reduceMotion)

    val dismissThresholdPx = remember(density) {
        with(density) { bannerDismissDragThreshold.toPx() }
    }
    val dismissFlingVelocityPx = remember(density) {
        with(density) { BANNER_FLING_VELOCITY_DP_PER_SECOND.dp.toPx() }
    }

    val dragOffsetY = remember(banner.id) { Animatable(0f) }

    val borderWidth = if (isHighContrast) 1.5.dp else 0.75.dp
    val surfaceColor = if (isHighContrast) {
        colors.cardBackground
    } else {
        colors.cardBackground.copy(alpha = BANNER_TRANSLUCENT_ALPHA)
    }
    val borderColor = when {
        isHighContrast -> colors.cardStroke
        isDark -> Color.White.copy(alpha = 0.14f)
        else -> colors.cardStroke
    }
    val shadowElevation = if (isDark) bannerShadowElevationDark else bannerShadowElevationLight
    val topHighlightBrush = remember(isHighContrast, isDark) {
        if (isHighContrast) {
            null
        } else {
            Brush.verticalGradient(
                colors = listOf(
                    Color.White.copy(alpha = if (isDark) 0.06f else 0.42f),
                    Color.Transparent,
                ),
            )
        }
    }
    val spokenSummary = "${banner.title}. ${banner.body}"

    Surface(
        onClick = { currentOnActivate() },
        modifier = modifier
            .widthIn(max = bannerMaxWidth)
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                translationY = dragOffsetY.value.coerceAtMost(0f)
            }
            .pointerInput(banner.id, dismissThresholdPx, dismissFlingVelocityPx) {
                val velocityTracker = VelocityTracker()
                var trackedOffsetY = 0f
                detectVerticalDragGestures(
                    onDragStart = {
                        velocityTracker.resetTracking()
                        trackedOffsetY = dragOffsetY.value.coerceAtMost(0f)
                        coroutineScope.launch(start = CoroutineStart.UNDISPATCHED) {
                            dragOffsetY.snapTo(trackedOffsetY)
                        }
                    },
                    onDragEnd = {
                        val upwardVelocity = velocityTracker.calculateVelocity().y
                        val shouldDismiss = trackedOffsetY < -dismissThresholdPx ||
                            upwardVelocity < -dismissFlingVelocityPx
                        if (shouldDismiss) {
                            currentOnDismiss()
                        } else {
                            trackedOffsetY = 0f
                            coroutineScope.launch {
                                if (currentReduceMotion) {
                                    dragOffsetY.snapTo(0f)
                                } else {
                                    dragOffsetY.animateTo(
                                        targetValue = 0f,
                                        animationSpec = AppMotion.gentleSpring,
                                    )
                                }
                            }
                        }
                    },
                    onDragCancel = {
                        trackedOffsetY = 0f
                        coroutineScope.launch {
                            if (currentReduceMotion) {
                                dragOffsetY.snapTo(0f)
                            } else {
                                dragOffsetY.animateTo(
                                    targetValue = 0f,
                                    animationSpec = AppMotion.gentleSpring,
                                )
                            }
                        }
                    },
                    onVerticalDrag = { change, dragAmount ->
                        velocityTracker.addPosition(change.uptimeMillis, change.position)
                        val nextOffset = (trackedOffsetY + dragAmount).coerceAtMost(0f)
                        if (dragAmount < 0f || trackedOffsetY < 0f) {
                            change.consume()
                        }
                        trackedOffsetY = nextOffset
                        coroutineScope.launch(start = CoroutineStart.UNDISPATCHED) {
                            dragOffsetY.snapTo(nextOffset)
                        }
                    },
                )
            }
            .semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
                role = Role.Button
                contentDescription = spokenSummary
                onClick(label = "Mở cuộc trò chuyện", action = null)
                customActions = listOf(
                    CustomAccessibilityAction(label = "Đóng thông báo") {
                        currentOnDismiss()
                        true
                    },
                )
            },
        shape = bannerShape,
        color = surfaceColor,
        contentColor = colors.textPrimary,
        border = BorderStroke(borderWidth, borderColor),
        shadowElevation = shadowElevation,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .then(
                    if (topHighlightBrush != null) {
                        Modifier.background(topHighlightBrush)
                    } else {
                        Modifier
                    },
                )
                .padding(horizontal = bannerHorizontalPadding, vertical = bannerVerticalPadding),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            BannerAvatarBadge(
                avatarInitial = banner.avatarInitial,
                isCase = banner.isCase,
                isDark = isDark,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = banner.title,
                    style = typography.subheadline.copy(
                        fontWeight = typography.detailSemibold.fontWeight,
                    ),
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = banner.body,
                    style = typography.detail,
                    color = colors.textSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_chevron_right),
                contentDescription = null,
                tint = colors.textTertiary,
                modifier = Modifier.size(bannerChevronSize),
            )
        }
    }
}

@Composable
private fun BannerAvatarBadge(
    avatarInitial: String?,
    isCase: Boolean,
    isDark: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val badgeBackground = if (isCase) {
        colors.statusInfo.copy(alpha = if (isDark) 0.22f else 0.16f)
    } else {
        colors.accent.copy(alpha = if (isDark) 0.22f else 0.14f)
    }
    val initialText = avatarInitial?.trim().orEmpty()

    Box(
        modifier = modifier
            .size(bannerAvatarSize)
            .clip(CircleShape)
            .background(badgeBackground, CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        if (!isCase && initialText.isNotEmpty()) {
            Text(
                text = initialText,
                style = typography.callout.copy(
                    fontWeight = typography.bodySemibold.fontWeight,
                ),
                color = colors.accentText,
                maxLines = 1,
                overflow = TextOverflow.Clip,
            )
        } else {
            Icon(
                painter = painterResource(
                    id = if (isCase) R.drawable.ic_keben_shield else R.drawable.ic_keben_chat_alert,
                ),
                contentDescription = null,
                tint = if (isCase) colors.statusInfo else colors.accentText,
                modifier = Modifier.size(bannerAvatarIconSize),
            )
        }
    }
}
