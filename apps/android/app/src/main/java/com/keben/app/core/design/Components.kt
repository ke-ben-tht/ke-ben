package com.keben.app.core.design

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.BlurredEdgeTreatment
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.node.LayoutModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.error
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import java.util.UUID
import kotlin.math.PI
import kotlin.math.max
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val pressedCardScale = 0.982f
private const val pressedCardAlpha = 0.90f
private const val statusToastDurationMillis = 2200L
private const val horizontalShakeDurationMillis = 420
private const val horizontalShakeCycles = 3.5f
private const val typingCycleDurationMillis = 1496
private const val typingReducedMotionPulseIntervalMillis = 400L
private const val typingReducedMotionPhaseStep = 1.68f
private const val typingDotPhaseOffset = 0.75f
private const val typingDotCount = 3
private const val rateLimitTickDurationMillis = 1000
private const val rateLimitCountdownTextTransitionMillis = 200
private const val themeIconViewportUnits = 24f
private const val cpuBlurMaxEdgePixels = 48
private const val cpuBlurMinEdgePixels = 4
private const val cpuBlurRadius = 3
private const val cpuBlurPasses = 2
private const val defaultHotlineNumber = "111"
private val fullTurnRadians = (2.0 * PI).toFloat()
private val horizontalShakeAmount = 10.dp
private val typingBubbleWidth = 57.dp
private val typingBubbleHeight = 31.dp
private val typingDotDiameter = 7.dp
private val typingDotSpacing = 4.dp
private val typingDotStartInset = 14.dp
private val typingDotBaseTop = 12.dp
private val typingDotBounceAmplitude = 3.dp
private val typingBubbleShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 6.dp,
)
private val appCardShape = RoundedCornerShape(AppLayout.cardCornerRadius)
private val defaultCardPadding = PaddingValues(AppLayout.cardPadding)
private val appInputFieldShape = RoundedCornerShape(AppLayout.inputCornerRadius)
private val noticeBannerShape = RoundedCornerShape(16.dp)
private val innerCornerShape = RoundedCornerShape(AppLayout.innerCornerRadius)
private val staticTypingDotAlphas = floatArrayOf(0.55f, 0.72f, 0.90f)
private val evidenceBlurRadius = 24.dp
private val toastElevation = 6.dp
private val toastReactionShieldSize = 52.dp
private val themeToggleIconSize = 18.dp
private val compactBlurIndicatorSize = 26.dp
private val compactBlurIndicatorIconSize = 14.dp
private val regularBlurIndicatorSize = 40.dp
private val regularBlurIndicatorIconSize = 20.dp

enum class StatusToastTone {
    INFO,
    SUCCESS,
    WARNING,
    ERROR,
}

@Immutable
data class StatusToastData(
    val id: String = UUID.randomUUID().toString(),
    val message: String,
    val tone: StatusToastTone = StatusToastTone.INFO,
    val showShieldNod: Boolean = false,
    val reaction: ReactionShieldKind? = null,
    @param:DrawableRes val symbolRes: Int? = null,
)

@Composable
fun AppCard(
    modifier: Modifier = Modifier,
    padding: PaddingValues = defaultCardPadding,
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val cardBorder = remember(colors.cardStroke) {
        BorderStroke(1.dp, colors.cardStroke)
    }

    if (onClick != null) {
        val interactionSource = remember { MutableInteractionSource() }
        val isPressed by interactionSource.collectIsPressedAsState()
        val scaleState = animateFloatAsState(
            targetValue = if (isPressed && !reduceMotion) pressedCardScale else 1f,
            animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
            label = "appCardScale",
        )
        val alphaState = animateFloatAsState(
            targetValue = if (isPressed) pressedCardAlpha else 1f,
            animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
            label = "appCardAlpha",
        )

        Surface(
            onClick = onClick,
            modifier = modifier.graphicsLayer {
                scaleX = scaleState.value
                scaleY = scaleState.value
                alpha = alphaState.value
            },
            shape = appCardShape,
            color = colors.cardBackground,
            contentColor = colors.textPrimary,
            border = cardBorder,
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
            interactionSource = interactionSource,
        ) {
            Column(
                modifier = Modifier.padding(padding),
                content = content,
            )
        }
    } else {
        Surface(
            modifier = modifier,
            shape = appCardShape,
            color = colors.cardBackground,
            contentColor = colors.textPrimary,
            border = cardBorder,
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            Column(
                modifier = Modifier.padding(padding),
                content = content,
            )
        }
    }
}

@Composable
fun AppInputField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    singleLine: Boolean = true,
    maxLines: Int = if (singleLine) 1 else 6,
    minLines: Int = 1,
    enabled: Boolean = true,
    isError: Boolean = false,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    leadingIcon: (@Composable () -> Unit)? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val interactionSource = remember { MutableInteractionSource() }
    val isFocused by interactionSource.collectIsFocusedAsState()

    val effectiveMinLines = if (singleLine) 1 else minLines.coerceAtLeast(1)
    val effectiveMaxLines = if (singleLine) 1 else maxLines.coerceAtLeast(effectiveMinLines)

    val targetStrokeColor = when {
        isError -> colors.statusCritical
        isFocused -> colors.accentText
        else -> colors.inputStroke
    }
    val strokeColorState = animateColorAsState(
        targetValue = targetStrokeColor,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "appInputStrokeColor",
    )
    val strokeWidth = if (isFocused || isError) 1.5.dp else 1.dp
    val strokeWidthPx = remember(density, strokeWidth) {
        with(density) { strokeWidth.toPx() }
    }
    val borderCornerRadiusPx = remember(density, strokeWidthPx) {
        with(density) { (AppLayout.inputCornerRadius.toPx() - strokeWidthPx * 0.5f).coerceAtLeast(0f) }
    }
    val borderStrokeStyle = remember(strokeWidthPx) {
        Stroke(width = strokeWidthPx)
    }
    val textColor = if (enabled) colors.textPrimary else colors.textTertiary
    val iconColor = if (enabled) colors.textSecondary else colors.textTertiary
    val textStyle = remember(typography.body, textColor) {
        typography.body.copy(color = textColor)
    }
    val cursorColor = if (isError) colors.statusCritical else colors.accentText
    val cursorBrush = remember(cursorColor) { SolidColor(cursorColor) }

    BasicTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier
            .heightIn(min = AppLayout.inputMinHeight)
            .semantics {
                if (isError) {
                    error("Thông tin chưa hợp lệ")
                }
            },
        enabled = enabled,
        textStyle = textStyle,
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        singleLine = singleLine,
        maxLines = effectiveMaxLines,
        minLines = effectiveMinLines,
        visualTransformation = visualTransformation,
        interactionSource = interactionSource,
        cursorBrush = cursorBrush,
        decorationBox = { innerTextField ->
            val isSingleLineLayout = singleLine && effectiveMinLines == 1
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = AppLayout.inputMinHeight)
                    .clip(appInputFieldShape)
                    .background(colors.inputBackground, appInputFieldShape)
                    .drawWithContent {
                        drawContent()
                        val inset = strokeWidthPx * 0.5f
                        val borderWidth = (size.width - strokeWidthPx).coerceAtLeast(0f)
                        val borderHeight = (size.height - strokeWidthPx).coerceAtLeast(0f)
                        if (borderWidth > 0f && borderHeight > 0f) {
                            drawRoundRect(
                                color = strokeColorState.value,
                                topLeft = Offset(inset, inset),
                                size = Size(borderWidth, borderHeight),
                                cornerRadius = CornerRadius(borderCornerRadiusPx, borderCornerRadiusPx),
                                style = borderStrokeStyle,
                            )
                        }
                    }
                    .padding(horizontal = 14.dp),
                verticalAlignment = if (isSingleLineLayout) {
                    Alignment.CenterVertically
                } else {
                    Alignment.Top
                },
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (leadingIcon != null) {
                    CompositionLocalProvider(LocalContentColor provides iconColor) {
                        Box(
                            modifier = if (isSingleLineLayout) {
                                Modifier
                            } else {
                                Modifier.padding(top = 12.dp)
                            },
                            contentAlignment = Alignment.Center,
                        ) {
                            leadingIcon()
                        }
                    }
                }
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .padding(vertical = 12.dp),
                    contentAlignment = if (isSingleLineLayout) {
                        Alignment.CenterStart
                    } else {
                        Alignment.TopStart
                    },
                ) {
                    if (value.isEmpty()) {
                        Text(
                            text = placeholder,
                            style = typography.body,
                            color = colors.textTertiary,
                            maxLines = if (singleLine) 1 else Int.MAX_VALUE,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    innerTextField()
                }
                if (trailingIcon != null) {
                    CompositionLocalProvider(LocalContentColor provides iconColor) {
                        Box(contentAlignment = Alignment.Center) {
                            trailingIcon()
                        }
                    }
                }
            }
        },
    )
}

@Composable
fun ProminentCapsuleButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
    isDestructive: Boolean = false,
    leadingIcon: (@Composable () -> Unit)? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !loading && !reduceMotion) {
            pressedCardScale
        } else {
            1f
        },
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "prominentButtonScale",
    )

    val activeFill = if (isDestructive) colors.prominentRedFill else colors.prominentAccentFill
    val disabledFill = if (loading) activeFill.copy(alpha = 0.88f) else activeFill.copy(alpha = 0.42f)
    val disabledContent = if (loading) colors.onProminent else colors.onProminent.copy(alpha = 0.72f)
    val isInteractive = enabled && !loading

    Button(
        onClick = onClick,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.primaryButtonMinHeight)
            .graphicsLayer {
                scaleX = scaleState.value
                scaleY = scaleState.value
            }
            .semantics {
                if (loading) {
                    stateDescription = "Đang xử lý"
                }
            },
        enabled = isInteractive,
        shape = CircleShape,
        colors = ButtonDefaults.buttonColors(
            containerColor = activeFill,
            contentColor = colors.onProminent,
            disabledContainerColor = disabledFill,
            disabledContentColor = disabledContent,
        ),
        elevation = ButtonDefaults.buttonElevation(
            defaultElevation = 0.dp,
            pressedElevation = 0.dp,
            focusedElevation = 0.dp,
            hoveredElevation = 0.dp,
            disabledElevation = 0.dp,
        ),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 12.dp),
        interactionSource = interactionSource,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        ) {
            if (loading) {
                CircularProgressIndicator(
                    modifier = Modifier.size(18.dp),
                    color = colors.onProminent,
                    strokeWidth = 2.dp,
                )
            } else if (leadingIcon != null) {
                leadingIcon()
            }
            Text(
                text = text,
                style = typography.action,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
            )
            if (!loading && trailingIcon != null) {
                trailingIcon()
            }
        }
    }
}

@Composable
fun SecondaryCapsuleButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    tint: Color? = null,
    leadingIcon: (@Composable () -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !reduceMotion) pressedCardScale else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "secondaryButtonScale",
    )

    val resolvedContentTint = tint ?: colors.accentText
    val containerColor = if (tint != null) {
        tint.copy(alpha = if (isDark) 0.16f else 0.10f)
    } else {
        colors.pillTrackBackground
    }
    val borderColor = if (!enabled) {
        colors.cardStroke
    } else if (tint != null) {
        tint.copy(alpha = if (isHighContrast) 0.56f else 0.28f)
    } else {
        colors.inputStroke
    }
    val labelStyle = typography.subheadline.copy(
        fontWeight = typography.detailSemibold.fontWeight,
    )

    OutlinedButton(
        onClick = onClick,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.secondaryButtonMinHeight)
            .graphicsLayer {
                scaleX = scaleState.value
                scaleY = scaleState.value
            },
        enabled = enabled,
        shape = CircleShape,
        colors = ButtonDefaults.outlinedButtonColors(
            containerColor = containerColor,
            contentColor = resolvedContentTint,
            disabledContainerColor = colors.pillTrackBackground.copy(alpha = 0.50f),
            disabledContentColor = colors.textTertiary,
        ),
        border = BorderStroke(1.dp, borderColor),
        contentPadding = PaddingValues(horizontal = 18.dp, vertical = 10.dp),
        interactionSource = interactionSource,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        ) {
            if (leadingIcon != null) {
                leadingIcon()
            }
            Text(
                text = text,
                style = labelStyle,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
fun NoticeBanner(
    message: String,
    tint: Color,
    modifier: Modifier = Modifier,
    title: String? = null,
    @DrawableRes iconRes: Int? = null,
    onDismiss: (() -> Unit)? = null,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
    embeddedInForm: Boolean = false,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast

    if (embeddedInForm) {
        NoticeBannerRow(
            message = message,
            tint = tint,
            title = title,
            iconRes = iconRes,
            onDismiss = onDismiss,
            actionLabel = actionLabel,
            onAction = onAction,
            colors = colors,
            typography = typography,
            modifier = modifier
                .fillMaxWidth()
                .padding(vertical = 4.dp),
        )
    } else {
        val borderAlpha = if (isHighContrast) 0.50f else 0.28f

        Surface(
            modifier = modifier.fillMaxWidth(),
            shape = noticeBannerShape,
            color = tint.copy(alpha = 0.10f),
            contentColor = colors.textPrimary,
            border = BorderStroke(1.dp, tint.copy(alpha = borderAlpha)),
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            NoticeBannerRow(
                message = message,
                tint = tint,
                title = title,
                iconRes = iconRes,
                onDismiss = onDismiss,
                actionLabel = actionLabel,
                onAction = onAction,
                colors = colors,
                typography = typography,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(
                        start = 16.dp,
                        top = 14.dp,
                        end = if (onDismiss != null) 4.dp else 16.dp,
                        bottom = 14.dp,
                    ),
            )
        }
    }
}

@Composable
private fun NoticeBannerRow(
    message: String,
    tint: Color,
    title: String?,
    @DrawableRes iconRes: Int?,
    onDismiss: (() -> Unit)?,
    actionLabel: String?,
    onAction: (() -> Unit)?,
    colors: KeBenColors,
    typography: KeBenTypography,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (iconRes != null) {
            Icon(
                painter = painterResource(id = iconRes),
                contentDescription = null,
                tint = tint,
                modifier = Modifier
                    .padding(top = 2.dp)
                    .size(18.dp),
            )
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (!title.isNullOrBlank()) {
                Text(
                    text = title,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
            }
            Text(
                text = message,
                style = typography.detail,
                color = colors.textPrimary,
            )
            if (!actionLabel.isNullOrBlank() && onAction != null) {
                TextButton(
                    onClick = onAction,
                    shape = CircleShape,
                    colors = ButtonDefaults.textButtonColors(contentColor = tint),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Text(
                        text = actionLabel,
                        style = typography.detailSemibold,
                    )
                }
            }
        }
        if (onDismiss != null) {
            IconButton(
                onClick = onDismiss,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_close),
                    contentDescription = "Đóng thông báo",
                    tint = colors.textSecondary,
                    modifier = Modifier.size(16.dp),
                )
            }
        }
    }
}

@Composable
fun IconBadge(
    @DrawableRes iconRes: Int,
    tint: Color,
    modifier: Modifier = Modifier,
    size: Dp = 38.dp,
    circular: Boolean = true,
    contentDescription: String? = null,
) {
    val fontScale = LocalDensity.current.fontScale.coerceIn(1f, 1.35f)
    val effectiveSize = size * fontScale
    val baseIconSize = when {
        size >= 44.dp -> 20.dp
        size >= 34.dp -> 18.dp
        else -> 14.dp
    }
    val effectiveIconSize = baseIconSize * fontScale
    val badgeShape = if (circular) {
        CircleShape
    } else {
        RoundedCornerShape((size * 0.26f).coerceIn(8.dp, 14.dp))
    }

    Box(
        modifier = modifier
            .size(effectiveSize)
            .clip(badgeShape)
            .background(tint.copy(alpha = 0.14f), badgeShape),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            painter = painterResource(id = iconRes),
            contentDescription = contentDescription,
            tint = tint,
            modifier = Modifier.size(effectiveIconSize),
        )
    }
}

@Composable
fun StatusToastHost(
    toast: StatusToastData?,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val latestToast by rememberUpdatedState(toast)

    var displayedToast by remember { mutableStateOf(toast) }
    if (toast != null) {
        displayedToast = toast
    }

    LaunchedEffect(toast?.id) {
        val activeToast = toast ?: return@LaunchedEffect
        delay(statusToastDurationMillis)
        if (latestToast?.id == activeToast.id) {
            currentOnDismiss()
        }
    }

    val slideOffsetPx = remember(density) {
        with(density) { 6.dp.roundToPx() }
    }
    val enterTransition = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            slideInVertically(animationSpec = AppMotion.feedbackTween()) { -slideOffsetPx }
    }
    val exitTransition = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween())
    }

    Box(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = AppLayout.pageHorizontal, vertical = 10.dp),
        contentAlignment = Alignment.TopCenter,
    ) {
        AnimatedVisibility(
            visible = toast != null,
            enter = enterTransition,
            exit = exitTransition,
        ) {
            val activeToast = displayedToast ?: return@AnimatedVisibility
            val toneTint = resolveToastToneColor(activeToast.tone, colors)
            val effectiveReaction = activeToast.reaction ?: if (activeToast.showShieldNod) {
                ReactionShieldKind.Nod
            } else {
                null
            }
            val iconRes = activeToast.symbolRes ?: resolveToastToneIcon(activeToast.tone)
            val borderAlpha = if (isHighContrast) 0.56f else 0.32f

            Surface(
                modifier = Modifier.semantics(mergeDescendants = true) {
                    liveRegion = LiveRegionMode.Polite
                    contentDescription = activeToast.message
                },
                shape = CircleShape,
                color = colors.cardBackground,
                contentColor = colors.textPrimary,
                border = BorderStroke(1.dp, toneTint.copy(alpha = borderAlpha)),
                shadowElevation = toastElevation,
                tonalElevation = 0.dp,
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (effectiveReaction != null) {
                        key(activeToast.id) {
                            ReactionShield(
                                kind = effectiveReaction,
                                size = toastReactionShieldSize,
                            )
                        }
                    } else {
                        Icon(
                            painter = painterResource(id = iconRes),
                            contentDescription = null,
                            tint = toneTint,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                    Text(
                        text = activeToast.message,
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                        maxLines = 3,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
fun ProtectedEvidenceImage(
    blurredBitmap: ImageBitmap?,
    clearBitmap: ImageBitmap?,
    isRevealed: Boolean,
    onToggleReveal: () -> Unit,
    modifier: Modifier = Modifier,
    showToggleButton: Boolean = true,
    isVideo: Boolean = false,
    fillWhenRevealed: Boolean = false,
    showCenterBlurIndicator: Boolean = true,
    compactBlurIndicator: Boolean = false,
    showBottomRevealPill: Boolean = true,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val cpuBlurredFallback by produceState<ImageBitmap?>(
        initialValue = null,
        key1 = clearBitmap,
        key2 = blurredBitmap,
    ) {
        value = null
        if (
            Build.VERSION.SDK_INT < Build.VERSION_CODES.S &&
            blurredBitmap == null &&
            clearBitmap != null
        ) {
            value = withContext(Dispatchers.Default) {
                createDownscaledBlurredBitmap(clearBitmap)
            }
        }
    }

    val showingClear = isRevealed && clearBitmap != null
    val hasVisualPreview = blurredBitmap != null || clearBitmap != null
    val mediaDescription = when {
        isVideo && showingClear -> "Video bằng chứng"
        isVideo -> "Video bằng chứng, đang làm mờ"
        showingClear -> "Ảnh bằng chứng"
        else -> "Ảnh bằng chứng, đang làm mờ"
    }

    Box(
        modifier = modifier
            .clip(innerCornerShape)
            .background(colors.pillTrackBackground),
        contentAlignment = Alignment.Center,
    ) {
        Crossfade(
            targetState = showingClear,
            animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
            label = "protectedEvidenceReveal",
            modifier = Modifier.fillMaxSize(),
        ) { revealed ->
            if (revealed && clearBitmap != null) {
                Image(
                    bitmap = clearBitmap,
                    contentDescription = mediaDescription,
                    contentScale = if (fillWhenRevealed) ContentScale.Crop else ContentScale.Fit,
                    modifier = Modifier
                        .fillMaxSize()
                        .background(colors.pillTrackBackground),
                )
            } else if (blurredBitmap != null) {
                Box(modifier = Modifier.fillMaxSize()) {
                    Image(
                        bitmap = blurredBitmap,
                        contentDescription = mediaDescription,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.fillMaxSize(),
                    )
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(Color.Black.copy(alpha = 0.08f)),
                    )
                }
            } else if (clearBitmap != null) {
                Box(modifier = Modifier.fillMaxSize()) {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                        Image(
                            bitmap = clearBitmap,
                            contentDescription = mediaDescription,
                            contentScale = ContentScale.Crop,
                            modifier = Modifier
                                .fillMaxSize()
                                .blur(
                                    radius = evidenceBlurRadius,
                                    edgeTreatment = BlurredEdgeTreatment.Rectangle,
                                ),
                        )
                    } else {
                        val fallbackBitmap = cpuBlurredFallback
                        if (fallbackBitmap != null) {
                            Image(
                                bitmap = fallbackBitmap,
                                contentDescription = mediaDescription,
                                contentScale = ContentScale.Crop,
                                modifier = Modifier.fillMaxSize(),
                            )
                        }
                    }
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(Color.Black.copy(alpha = 0.08f)),
                    )
                }
            } else {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .semantics {
                            contentDescription = mediaDescription
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        painter = painterResource(
                            id = if (isVideo) R.drawable.ic_keben_video else R.drawable.ic_keben_photo,
                        ),
                        contentDescription = null,
                        tint = colors.textSecondary,
                        modifier = Modifier.size(28.dp),
                    )
                }
            }
        }

        if (isVideo) {
            Box(
                modifier = Modifier
                    .align(Alignment.TopStart)
                    .padding(8.dp)
                    .clip(CircleShape)
                    .background(Color.Black.copy(alpha = 0.55f), CircleShape)
                    .padding(7.dp),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_video),
                    contentDescription = null,
                    tint = Color.White,
                    modifier = Modifier.size(14.dp),
                )
            }
        }

        if (showCenterBlurIndicator && !showingClear && hasVisualPreview) {
            val indicatorSize = if (compactBlurIndicator) {
                compactBlurIndicatorSize
            } else {
                regularBlurIndicatorSize
            }
            val indicatorIconSize = if (compactBlurIndicator) {
                compactBlurIndicatorIconSize
            } else {
                regularBlurIndicatorIconSize
            }
            Box(
                modifier = Modifier
                    .size(indicatorSize)
                    .clip(CircleShape)
                    .background(Color.Black.copy(alpha = 0.58f), CircleShape)
                    .border(BorderStroke(1.dp, Color.White.copy(alpha = 0.22f)), CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_eye_off),
                    contentDescription = null,
                    tint = Color.White,
                    modifier = Modifier.size(indicatorIconSize),
                )
            }
        }

        if (showToggleButton && showBottomRevealPill) {
            val toggleLabel = if (isRevealed) "Làm mờ lại" else "Hiện tạm thời"
            val toggleIconRes = if (isRevealed) {
                R.drawable.ic_keben_eye_off
            } else {
                R.drawable.ic_keben_eye
            }
            val toggleStateDescription = if (isRevealed) "Đang hiển thị rõ" else "Đang làm mờ"

            Surface(
                onClick = onToggleReveal,
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(8.dp)
                    .semantics {
                        role = Role.Button
                        stateDescription = toggleStateDescription
                    },
                shape = CircleShape,
                color = Color.Black.copy(alpha = 0.66f),
                contentColor = Color.White,
                border = BorderStroke(1.dp, Color.White.copy(alpha = 0.24f)),
                shadowElevation = 0.dp,
                tonalElevation = 0.dp,
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        painter = painterResource(id = toggleIconRes),
                        contentDescription = null,
                        tint = Color.White,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = toggleLabel,
                        style = typography.captionSemibold,
                        color = Color.White,
                        maxLines = 1,
                    )
                }
            }
        }
    }
}

@Composable
fun MessengerTypingBubble(
    modifier: Modifier = Modifier,
    isVisible: Boolean = true,
    accessibilityLabelText: String = "Đang soạn tin nhắn",
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val isInspectionMode = LocalInspectionMode.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val isActive = isVisible &&
        !isInspectionMode &&
        lifecycleState.isAtLeast(Lifecycle.State.STARTED)

    val dotBaseColor = colors.textSecondary
    val bubbleBackground = colors.pillTrackBackground

    Box(
        modifier = modifier
            .size(width = typingBubbleWidth, height = typingBubbleHeight)
            .clip(typingBubbleShape)
            .background(bubbleBackground, typingBubbleShape)
            .semantics(mergeDescendants = true) {
                contentDescription = accessibilityLabelText
                liveRegion = LiveRegionMode.Polite
            },
    ) {
        if (isActive && !reduceMotion) {
            val transition = rememberInfiniteTransition(label = "messengerTypingBubble")
            val phaseState = transition.animateFloat(
                initialValue = 0f,
                targetValue = fullTurnRadians,
                animationSpec = infiniteRepeatable(
                    animation = tween(
                        durationMillis = typingCycleDurationMillis,
                        easing = LinearEasing,
                    ),
                    repeatMode = RepeatMode.Restart,
                ),
                label = "messengerTypingPhase",
            )
            Canvas(modifier = Modifier.fillMaxSize()) {
                drawAnimatedTypingDots(
                    phase = phaseState.value,
                    dotBaseColor = dotBaseColor,
                )
            }
        } else if (isActive) {
            val reducedMotionPhaseState = remember { mutableFloatStateOf(0f) }
            LaunchedEffect(Unit) {
                while (true) {
                    delay(typingReducedMotionPulseIntervalMillis)
                    reducedMotionPhaseState.floatValue =
                        (reducedMotionPhaseState.floatValue + typingReducedMotionPhaseStep) % fullTurnRadians
                }
            }
            Canvas(modifier = Modifier.fillMaxSize()) {
                drawReducedMotionTypingDots(
                    phase = reducedMotionPhaseState.floatValue,
                    dotBaseColor = dotBaseColor,
                )
            }
        } else {
            Canvas(modifier = Modifier.fillMaxSize()) {
                drawStaticTypingDots(dotBaseColor = dotBaseColor)
            }
        }
    }
}

@Composable
fun RateLimitCountdownBanner(
    message: String,
    remainingSeconds: Int,
    totalSeconds: Int,
    modifier: Modifier = Modifier,
    retryAccessibilityVerb: String = "thử lại",
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val isInspectionMode = LocalInspectionMode.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val isLifecycleActive = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    val clampedRemaining = remainingSeconds.coerceAtLeast(0)
    val clampedTotal = totalSeconds.coerceAtLeast(1)
    val currentFraction = if (totalSeconds > 0) {
        (clampedRemaining.toFloat() / clampedTotal.toFloat()).coerceIn(0f, 1f)
    } else {
        0f
    }
    val nextTickFraction = if (totalSeconds > 0 && clampedRemaining > 0) {
        ((clampedRemaining - 1).toFloat() / clampedTotal.toFloat()).coerceIn(0f, 1f)
    } else {
        0f
    }
    val progressAnimatable = remember { Animatable(currentFraction) }

    LaunchedEffect(clampedRemaining, totalSeconds, reduceMotion, isLifecycleActive, isInspectionMode) {
        if (reduceMotion || isInspectionMode || totalSeconds <= 0 || clampedRemaining <= 0) {
            progressAnimatable.snapTo(currentFraction)
            return@LaunchedEffect
        }
        if (!isLifecycleActive) {
            return@LaunchedEffect
        }
        val tickStep = 1f / clampedTotal.toFloat()
        val currentValue = progressAnimatable.value
        if (currentValue < nextTickFraction || currentValue > currentFraction + tickStep * 0.25f) {
            progressAnimatable.snapTo(currentFraction)
        }
        progressAnimatable.animateTo(
            targetValue = nextTickFraction,
            animationSpec = tween(
                durationMillis = rateLimitTickDurationMillis,
                easing = LinearEasing,
            ),
        )
    }

    val borderAlpha = if (isHighContrast) 0.48f else 0.24f
    val normalizedVerb = retryAccessibilityVerb.trim()
    val announcementText = if (normalizedVerb.isNotEmpty()) {
        "$message. Chờ $clampedRemaining giây rồi $normalizedVerb"
    } else {
        "$message. Chờ $clampedRemaining giây"
    }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .clearAndSetSemantics {
                contentDescription = announcementText
                liveRegion = LiveRegionMode.Polite
            },
        shape = innerCornerShape,
        color = colors.statusWarning.copy(alpha = 0.08f),
        contentColor = colors.textPrimary,
        border = BorderStroke(1.dp, colors.statusWarning.copy(alpha = borderAlpha)),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_clock),
                    contentDescription = null,
                    tint = colors.statusWarning,
                    modifier = Modifier.size(18.dp),
                )
                Text(
                    text = message,
                    style = typography.detail,
                    color = colors.textPrimary,
                    modifier = Modifier.weight(1f),
                )
                Box(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(colors.statusWarning.copy(alpha = 0.12f), CircleShape)
                        .padding(horizontal = 10.dp, vertical = 4.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    AnimatedContent(
                        targetState = clampedRemaining,
                        transitionSpec = {
                            if (reduceMotion) {
                                EnterTransition.None togetherWith ExitTransition.None
                            } else {
                                val slideDirection = if (targetState < initialState) 1 else -1
                                val enter = slideInVertically(
                                    animationSpec = tween(
                                        durationMillis = rateLimitCountdownTextTransitionMillis,
                                        easing = FastOutSlowInEasing,
                                    ),
                                ) { fullHeight -> -slideDirection * (fullHeight / 2) } +
                                    fadeIn(
                                        animationSpec = tween(
                                            durationMillis = rateLimitCountdownTextTransitionMillis,
                                            easing = FastOutSlowInEasing,
                                        ),
                                    )
                                val exit = slideOutVertically(
                                    animationSpec = tween(
                                        durationMillis = rateLimitCountdownTextTransitionMillis,
                                        easing = FastOutSlowInEasing,
                                    ),
                                ) { fullHeight -> slideDirection * (fullHeight / 2) } +
                                    fadeOut(
                                        animationSpec = tween(
                                            durationMillis = rateLimitCountdownTextTransitionMillis,
                                            easing = FastOutSlowInEasing,
                                        ),
                                    )
                                (enter togetherWith exit).using(SizeTransform(clip = true))
                            }
                        },
                        label = "rateLimitCountdownSeconds",
                    ) { seconds ->
                        Text(
                            text = "${seconds}s",
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.statusWarning,
                            maxLines = 1,
                        )
                    }
                }
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(CircleShape)
                    .background(colors.statusWarning.copy(alpha = 0.16f), CircleShape),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .fillMaxHeight()
                        .graphicsLayer {
                            val fraction = if (reduceMotion) {
                                currentFraction
                            } else {
                                progressAnimatable.value
                            }
                            scaleX = fraction.coerceIn(0f, 1f)
                            transformOrigin = TransformOrigin(0f, 0.5f)
                        }
                        .background(colors.statusWarning, CircleShape),
                )
            }
        }
    }
}

@Composable
fun ThemeModeQuickToggle(
    appearance: AppAppearance,
    onSelectAppearance: (AppAppearance) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) pressedCardScale else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "themeModeQuickToggleScale",
    )
    val alphaState = animateFloatAsState(
        targetValue = if (isPressed) pressedCardAlpha else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "themeModeQuickToggleAlpha",
    )
    val borderColor = if (isHighContrast) colors.inputStroke else colors.cardStroke
    val toggleDescription = "Giao diện: ${appearance.label}. Nhấn để đổi"

    Surface(
        onClick = { onSelectAppearance(appearance.nextAppearance()) },
        modifier = modifier
            .defaultMinSize(
                minWidth = AppLayout.minTouchTarget,
                minHeight = AppLayout.minTouchTarget,
            )
            .graphicsLayer {
                scaleX = scaleState.value
                scaleY = scaleState.value
                alpha = alphaState.value
            }
            .semantics(mergeDescendants = true) {
                role = Role.Button
                contentDescription = toggleDescription
            },
        shape = CircleShape,
        color = colors.cardBackground,
        contentColor = colors.textPrimary,
        border = BorderStroke(1.dp, borderColor),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
        interactionSource = interactionSource,
    ) {
        Box(
            modifier = Modifier.defaultMinSize(
                minWidth = AppLayout.minTouchTarget,
                minHeight = AppLayout.minTouchTarget,
            ),
            contentAlignment = Alignment.Center,
        ) {
            Crossfade(
                targetState = appearance,
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "themeModeQuickToggleIcon",
            ) { currentAppearance ->
                ThemeModeIcon(
                    appearance = currentAppearance,
                    tint = colors.textPrimary,
                    modifier = Modifier.size(themeToggleIconSize),
                )
            }
        }
    }
}

@Composable
private fun ThemeModeIcon(
    appearance: AppAppearance,
    tint: Color,
    modifier: Modifier = Modifier,
) {
    when (appearance) {
        AppAppearance.LIGHT -> {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_sun),
                contentDescription = null,
                tint = tint,
                modifier = modifier,
            )
        }
        AppAppearance.DARK -> {
            Box(
                modifier = modifier.drawWithCache {
                    val scale = size.minDimension / themeIconViewportUnits
                    val offsetX = (size.width - themeIconViewportUnits * scale) * 0.5f
                    val offsetY = (size.height - themeIconViewportUnits * scale) * 0.5f
                    val outerRadius = 8.8f * scale
                    val outerCenterX = offsetX + 12f * scale
                    val outerCenterY = offsetY + 12f * scale
                    val innerRadius = 6.848f * scale
                    val innerCenterX = offsetX + 16.8485f * scale
                    val innerCenterY = offsetY + 7.1515f * scale
                    val crescentPath = Path().apply {
                        arcTo(
                            rect = Rect(
                                left = outerCenterX - outerRadius,
                                top = outerCenterY - outerRadius,
                                right = outerCenterX + outerRadius,
                                bottom = outerCenterY + outerRadius,
                            ),
                            startAngleDegrees = 5f,
                            sweepAngleDegrees = 260f,
                            forceMoveTo = true,
                        )
                        arcTo(
                            rect = Rect(
                                left = innerCenterX - innerRadius,
                                top = innerCenterY - innerRadius,
                                right = innerCenterX + innerRadius,
                                bottom = innerCenterY + innerRadius,
                            ),
                            startAngleDegrees = 214.91f,
                            sweepAngleDegrees = -159.82f,
                            forceMoveTo = false,
                        )
                        close()
                    }
                    val stroke = Stroke(
                        width = 2f * scale,
                        cap = StrokeCap.Round,
                        join = StrokeJoin.Round,
                    )
                    onDrawBehind {
                        drawPath(
                            path = crescentPath,
                            color = tint,
                            style = stroke,
                        )
                    }
                },
            )
        }
        AppAppearance.SYSTEM -> {
            Box(
                modifier = modifier.drawWithCache {
                    val scale = size.minDimension / themeIconViewportUnits
                    val offsetX = (size.width - themeIconViewportUnits * scale) * 0.5f
                    val offsetY = (size.height - themeIconViewportUnits * scale) * 0.5f
                    val centerX = offsetX + 12f * scale
                    val centerY = offsetY + 12f * scale
                    val ringRadius = 8.8f * scale
                    val arcTopLeft = Offset(centerX - ringRadius, centerY - ringRadius)
                    val arcSize = Size(ringRadius * 2f, ringRadius * 2f)
                    val stroke = Stroke(
                        width = 2f * scale,
                        cap = StrokeCap.Round,
                        join = StrokeJoin.Round,
                    )
                    onDrawBehind {
                        drawArc(
                            color = tint,
                            startAngle = 90f,
                            sweepAngle = 180f,
                            useCenter = true,
                            topLeft = arcTopLeft,
                            size = arcSize,
                        )
                        drawCircle(
                            color = tint,
                            radius = ringRadius,
                            center = Offset(centerX, centerY),
                            style = stroke,
                        )
                    }
                },
            )
        }
    }
}

private fun AppAppearance.nextAppearance(): AppAppearance = when (this) {
    AppAppearance.SYSTEM -> AppAppearance.LIGHT
    AppAppearance.LIGHT -> AppAppearance.DARK
    AppAppearance.DARK -> AppAppearance.SYSTEM
}

fun Modifier.horizontalShake(triggerKey: Int): Modifier = this.then(
    HorizontalShakeElement(triggerKey = triggerKey),
)

@Composable
fun HotlineFallbackDialog(
    hotline: String = defaultHotlineNumber,
    onCopy: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val resolvedHotline = hotline.trim().ifEmpty { defaultHotlineNumber }

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = appCardShape,
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Tổng đài $resolvedHotline (24/7, miễn phí)",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Thiết bị này không hỗ trợ gọi điện trực tiếp. Hãy dùng điện thoại gọi số $resolvedHotline miễn phí 24/7.",
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(
                onClick = {
                    onCopy(resolvedHotline)
                    onDismiss()
                },
            ) {
                Text(
                    text = "Sao chép số $resolvedHotline",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = "Đóng",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

fun launchHotlineDial(
    context: Context,
    hotline: String = defaultHotlineNumber,
): Boolean {
    val digits = hotline.filter { character -> character.isDigit() || character == '+' }
    val targetNumber = digits.ifEmpty { defaultHotlineNumber }
    val dialIntent = Intent(Intent.ACTION_DIAL, Uri.fromParts("tel", targetNumber, null)).apply {
        if (context.findHostActivity() == null) {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
    return try {
        context.startActivity(dialIntent)
        true
    } catch (_: ActivityNotFoundException) {
        false
    } catch (_: SecurityException) {
        false
    }
}

@Composable
fun ReadingWidthBox(
    modifier: Modifier = Modifier,
    maxWidth: Dp = AppLayout.readingMaxWidth,
    content: @Composable BoxScope.() -> Unit,
) {
    Box(
        modifier = modifier.fillMaxWidth(),
        contentAlignment = Alignment.TopCenter,
    ) {
        Box(
            modifier = Modifier
                .widthIn(max = maxWidth)
                .fillMaxWidth(),
            content = content,
        )
    }
}

private fun resolveToastToneColor(
    tone: StatusToastTone,
    colors: KeBenColors,
): Color = when (tone) {
    StatusToastTone.INFO -> colors.statusInfo
    StatusToastTone.SUCCESS -> colors.statusPositive
    StatusToastTone.WARNING -> colors.statusWarning
    StatusToastTone.ERROR -> colors.statusCritical
}

@DrawableRes
private fun resolveToastToneIcon(tone: StatusToastTone): Int = when (tone) {
    StatusToastTone.INFO -> R.drawable.ic_keben_info
    StatusToastTone.SUCCESS -> R.drawable.ic_keben_check_circle
    StatusToastTone.WARNING -> R.drawable.ic_keben_warning
    StatusToastTone.ERROR -> R.drawable.ic_keben_warning
}

private fun DrawScope.drawAnimatedTypingDots(
    phase: Float,
    dotBaseColor: Color,
) {
    val dotDiameterPx = typingDotDiameter.toPx()
    val dotRadiusPx = dotDiameterPx * 0.5f
    val dotStepPx = dotDiameterPx + typingDotSpacing.toPx()
    val startCenterX = typingDotStartInset.toPx() + dotRadiusPx
    val baseCenterY = typingDotBaseTop.toPx() + dotRadiusPx
    val bounceAmplitudePx = typingDotBounceAmplitude.toPx()

    for (dotIndex in 0 until typingDotCount) {
        val wave = (sin(phase - dotIndex * typingDotPhaseOffset) + 1f) * 0.5f
        val centerX = startCenterX + dotIndex * dotStepPx
        val centerY = baseCenterY - wave * bounceAmplitudePx
        drawCircle(
            color = dotBaseColor.copy(alpha = 0.42f + wave * 0.48f),
            radius = dotRadiusPx,
            center = Offset(centerX, centerY),
        )
    }
}

private fun DrawScope.drawReducedMotionTypingDots(
    phase: Float,
    dotBaseColor: Color,
) {
    val dotDiameterPx = typingDotDiameter.toPx()
    val dotRadiusPx = dotDiameterPx * 0.5f
    val dotStepPx = dotDiameterPx + typingDotSpacing.toPx()
    val startCenterX = typingDotStartInset.toPx() + dotRadiusPx
    val baseCenterY = typingDotBaseTop.toPx() + dotRadiusPx

    for (dotIndex in 0 until typingDotCount) {
        val wave = (sin(phase - dotIndex * typingDotPhaseOffset) + 1f) * 0.5f
        val centerX = startCenterX + dotIndex * dotStepPx
        drawCircle(
            color = dotBaseColor.copy(alpha = 0.42f + wave * 0.48f),
            radius = dotRadiusPx,
            center = Offset(centerX, baseCenterY),
        )
    }
}

private fun DrawScope.drawStaticTypingDots(dotBaseColor: Color) {
    val dotDiameterPx = typingDotDiameter.toPx()
    val dotRadiusPx = dotDiameterPx * 0.5f
    val dotStepPx = dotDiameterPx + typingDotSpacing.toPx()
    val startCenterX = typingDotStartInset.toPx() + dotRadiusPx
    val baseCenterY = typingDotBaseTop.toPx() + dotRadiusPx

    for (dotIndex in 0 until typingDotCount) {
        val centerX = startCenterX + dotIndex * dotStepPx
        drawCircle(
            color = dotBaseColor.copy(alpha = staticTypingDotAlphas[dotIndex]),
            radius = dotRadiusPx,
            center = Offset(centerX, baseCenterY),
        )
    }
}

private fun createDownscaledBlurredBitmap(sourceImage: ImageBitmap): ImageBitmap? {
    val sourceBitmap = sourceImage.asAndroidBitmap()
    if (sourceBitmap.isRecycled) {
        return null
    }
    val sourceWidth = sourceBitmap.width
    val sourceHeight = sourceBitmap.height
    if (sourceWidth <= 0 || sourceHeight <= 0) {
        return null
    }

    val longestEdge = max(sourceWidth, sourceHeight).toFloat()
    val scale = (cpuBlurMaxEdgePixels.toFloat() / longestEdge).coerceAtMost(1f)
    val targetWidth = (sourceWidth * scale).roundToInt().coerceAtLeast(cpuBlurMinEdgePixels)
    val targetHeight = (sourceHeight * scale).roundToInt().coerceAtLeast(cpuBlurMinEdgePixels)

    val softwareSource = if (sourceBitmap.config == Bitmap.Config.HARDWARE) {
        sourceBitmap.copy(Bitmap.Config.ARGB_8888, false) ?: return null
    } else {
        sourceBitmap
    }
    val ownsSoftwareSource = softwareSource !== sourceBitmap

    val scaledBitmap = try {
        Bitmap.createScaledBitmap(softwareSource, targetWidth, targetHeight, true)
    } finally {
        if (ownsSoftwareSource) {
            softwareSource.recycle()
        }
    }

    val mutableBitmap = if (
        scaledBitmap !== sourceBitmap &&
        scaledBitmap.config == Bitmap.Config.ARGB_8888 &&
        scaledBitmap.isMutable
    ) {
        scaledBitmap
    } else {
        val copied = scaledBitmap.copy(Bitmap.Config.ARGB_8888, true)
        if (copied != null) {
            if (scaledBitmap !== sourceBitmap) {
                scaledBitmap.recycle()
            }
            copied
        } else {
            return scaledBitmap.asImageBitmap()
        }
    }

    applyBoxBlurInPlace(
        bitmap = mutableBitmap,
        radius = cpuBlurRadius,
        passes = cpuBlurPasses,
    )
    return mutableBitmap.asImageBitmap()
}

private fun applyBoxBlurInPlace(
    bitmap: Bitmap,
    radius: Int,
    passes: Int,
) {
    val width = bitmap.width
    val height = bitmap.height
    if (width <= 1 || height <= 1 || radius <= 0) {
        return
    }
    val pixels = IntArray(width * height)
    val scratch = IntArray(width * height)
    bitmap.getPixels(pixels, 0, width, 0, 0, width, height)

    repeat(passes) {
        blurHorizontalPass(
            source = pixels,
            destination = scratch,
            width = width,
            height = height,
            radius = radius,
        )
        blurVerticalPass(
            source = scratch,
            destination = pixels,
            width = width,
            height = height,
            radius = radius,
        )
    }
    bitmap.setPixels(pixels, 0, width, 0, 0, width, height)
}

private fun blurHorizontalPass(
    source: IntArray,
    destination: IntArray,
    width: Int,
    height: Int,
    radius: Int,
) {
    val initialRight = radius.coerceAtMost(width - 1)
    for (row in 0 until height) {
        val rowOffset = row * width
        var alphaSum = 0
        var redSum = 0
        var greenSum = 0
        var blueSum = 0
        for (sampleColumn in 0..initialRight) {
            val pixel = source[rowOffset + sampleColumn]
            alphaSum += (pixel ushr 24) and 0xFF
            redSum += (pixel ushr 16) and 0xFF
            greenSum += (pixel ushr 8) and 0xFF
            blueSum += pixel and 0xFF
        }
        var sampleCount = initialRight + 1
        destination[rowOffset] =
            ((alphaSum / sampleCount) shl 24) or
            ((redSum / sampleCount) shl 16) or
            ((greenSum / sampleCount) shl 8) or
            (blueSum / sampleCount)

        for (column in 1 until width) {
            val leavingColumn = column - radius - 1
            if (leavingColumn >= 0) {
                val leavingPixel = source[rowOffset + leavingColumn]
                alphaSum -= (leavingPixel ushr 24) and 0xFF
                redSum -= (leavingPixel ushr 16) and 0xFF
                greenSum -= (leavingPixel ushr 8) and 0xFF
                blueSum -= leavingPixel and 0xFF
                sampleCount--
            }
            val enteringColumn = column + radius
            if (enteringColumn < width) {
                val enteringPixel = source[rowOffset + enteringColumn]
                alphaSum += (enteringPixel ushr 24) and 0xFF
                redSum += (enteringPixel ushr 16) and 0xFF
                greenSum += (enteringPixel ushr 8) and 0xFF
                blueSum += enteringPixel and 0xFF
                sampleCount++
            }
            destination[rowOffset + column] =
                ((alphaSum / sampleCount) shl 24) or
                ((redSum / sampleCount) shl 16) or
                ((greenSum / sampleCount) shl 8) or
                (blueSum / sampleCount)
        }
    }
}

private fun blurVerticalPass(
    source: IntArray,
    destination: IntArray,
    width: Int,
    height: Int,
    radius: Int,
) {
    val initialBottom = radius.coerceAtMost(height - 1)
    for (column in 0 until width) {
        var alphaSum = 0
        var redSum = 0
        var greenSum = 0
        var blueSum = 0
        for (sampleRow in 0..initialBottom) {
            val pixel = source[sampleRow * width + column]
            alphaSum += (pixel ushr 24) and 0xFF
            redSum += (pixel ushr 16) and 0xFF
            greenSum += (pixel ushr 8) and 0xFF
            blueSum += pixel and 0xFF
        }
        var sampleCount = initialBottom + 1
        destination[column] =
            ((alphaSum / sampleCount) shl 24) or
            ((redSum / sampleCount) shl 16) or
            ((greenSum / sampleCount) shl 8) or
            (blueSum / sampleCount)

        for (row in 1 until height) {
            val leavingRow = row - radius - 1
            if (leavingRow >= 0) {
                val leavingPixel = source[leavingRow * width + column]
                alphaSum -= (leavingPixel ushr 24) and 0xFF
                redSum -= (leavingPixel ushr 16) and 0xFF
                greenSum -= (leavingPixel ushr 8) and 0xFF
                blueSum -= leavingPixel and 0xFF
                sampleCount--
            }
            val enteringRow = row + radius
            if (enteringRow < height) {
                val enteringPixel = source[enteringRow * width + column]
                alphaSum += (enteringPixel ushr 24) and 0xFF
                redSum += (enteringPixel ushr 16) and 0xFF
                greenSum += (enteringPixel ushr 8) and 0xFF
                blueSum += enteringPixel and 0xFF
                sampleCount++
            }
            destination[row * width + column] =
                ((alphaSum / sampleCount) shl 24) or
                ((redSum / sampleCount) shl 16) or
                ((greenSum / sampleCount) shl 8) or
                (blueSum / sampleCount)
        }
    }
}

private fun Context.findHostActivity(): Activity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is Activity) {
            return current
        }
        current = current.baseContext
    }
    return current as? Activity
}

private class HorizontalShakeElement(
    private val triggerKey: Int,
) : ModifierNodeElement<HorizontalShakeNode>() {
    override fun create(): HorizontalShakeNode = HorizontalShakeNode(triggerKey)

    override fun update(node: HorizontalShakeNode) {
        node.updateTrigger(triggerKey)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "horizontalShake"
        properties["triggerKey"] = triggerKey
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) {
            return true
        }
        if (other !is HorizontalShakeElement) {
            return false
        }
        return triggerKey == other.triggerKey
    }

    override fun hashCode(): Int = triggerKey.hashCode()
}

private class HorizontalShakeNode(
    private var lastTriggerKey: Int,
) : Modifier.Node(), LayoutModifierNode, CompositionLocalConsumerModifierNode {
    private val phase = Animatable(0f)
    private var shakeJob: Job? = null

    fun updateTrigger(newTriggerKey: Int) {
        if (newTriggerKey == lastTriggerKey) {
            return
        }
        lastTriggerKey = newTriggerKey
        if (!isAttached || currentValueOf(LocalReduceMotion)) {
            return
        }
        shakeJob?.cancel()
        shakeJob = coroutineScope.launch {
            phase.snapTo(0f)
            phase.animateTo(
                targetValue = 1f,
                animationSpec = tween(
                    durationMillis = horizontalShakeDurationMillis,
                    easing = LinearEasing,
                ),
            )
            phase.snapTo(0f)
        }
    }

    override fun onDetach() {
        shakeJob?.cancel()
        shakeJob = null
    }

    override fun MeasureScope.measure(
        measurable: Measurable,
        constraints: Constraints,
    ): MeasureResult {
        val placeable = measurable.measure(constraints)
        return layout(placeable.width, placeable.height) {
            placeable.placeWithLayer(x = 0, y = 0) {
                val currentPhase = phase.value
                if (currentPhase > 0f && currentPhase < 1f) {
                    val amountPx = horizontalShakeAmount.toPx()
                    val damping = 1f - currentPhase
                    val angle = currentPhase * fullTurnRadians * horizontalShakeCycles
                    translationX = amountPx * damping * sin(angle)
                }
            }
        }
    }
}
