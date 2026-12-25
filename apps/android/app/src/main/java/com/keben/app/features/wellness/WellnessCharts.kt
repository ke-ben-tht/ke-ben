package com.keben.app.features.wellness

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.StableList
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.MoodTrendDayBucket
import com.keben.app.core.models.Who5Assessment
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

private const val WHO5_MAX_SCORE = 25
private const val WHO5_COUNSELOR_THRESHOLD_SCORE = 12
private const val WHO5_STABLE_THRESHOLD_SCORE = 17
private const val WHO5_REFERENCE_THRESHOLD = 13
private const val WHO5_HISTORY_LIMIT = 8
private const val WHO5_RING_INITIAL_DURATION_MS = 500
private const val WHO5_RING_UPDATE_DURATION_MS = 350
private const val WHO5_X_DOMAIN_PADDING = 0.2f
private const val ACCESSIBILITY_FONT_SCALE_THRESHOLD = 1.5f
private const val MOOD_TREND_SCROLL_FONT_SCALE_THRESHOLD = 1.3f
private const val MOOD_TREND_COMPACT_MAX_DAYS = 7
private const val RING_MAX_FONT_SCALE = 1.3f

private val MOOD_TREND_DAY_OPTIONS = listOf(7, 14)
private val MOOD_TREND_SCROLL_ITEM_MIN_WIDTH = AppLayout.minTouchTarget
private val MOOD_TREND_BAR_SPACING = 8.dp
private val MOOD_BAR_MAX_HEIGHT = 68.dp
private val MOOD_BAR_MIN_HEIGHT = 14.dp
private val MOOD_BAR_WIDTH = 20.dp
private val WHO5_CHART_HEIGHT = 140.dp
private val WHO5_CHART_VERTICAL_INSET = 8.dp

@Immutable
internal data class WellnessFormattedDates(
    val shortDay: String,
    val fullDate: String,
)

internal object WellnessDateFormat {
    private const val maxCacheEntries = 256
    private val vietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")
    private val shortDayFormatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern("dd/MM", vietnameseLocale)
    private val fullDateFormatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern("dd/MM · HH:mm", vietnameseLocale)
    private val cacheLock = Any()
    private var cachedZoneId: String = ZoneId.systemDefault().id
    private val cache = object : LinkedHashMap<String, WellnessFormattedDates>(64, 0.75f, true) {
        override fun removeEldestEntry(
            eldest: MutableMap.MutableEntry<String, WellnessFormattedDates>?,
        ): Boolean = size > maxCacheEntries
    }

    fun clearCache() {
        synchronized(cacheLock) {
            cache.clear()
            cachedZoneId = ZoneId.systemDefault().id
        }
    }

    fun formatPair(
        raw: String,
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): WellnessFormattedDates {
        val zoneKey = zoneId.id
        synchronized(cacheLock) {
            if (cachedZoneId != zoneKey) {
                cache.clear()
                cachedZoneId = zoneKey
            }
            cache[raw]?.let { cached -> return cached }
        }

        val parsed = CaseTextFormat.parseTimestamp(raw)
        val formatted = if (parsed != null) {
            val zoned = parsed.atZone(zoneId)
            WellnessFormattedDates(
                shortDay = shortDayFormatter.format(zoned),
                fullDate = fullDateFormatter.format(zoned),
            )
        } else {
            WellnessFormattedDates(shortDay = "", fullDate = raw)
        }

        synchronized(cacheLock) {
            if (cachedZoneId == zoneKey) {
                cache[raw] = formatted
            }
        }
        return formatted
    }

    fun fullDate(
        raw: String,
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): String = formatPair(raw = raw, zoneId = zoneId).fullDate

    fun shortDay(
        raw: String,
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): String = formatPair(raw = raw, zoneId = zoneId).shortDay
}

internal fun who5ScoreColor(
    score: Int,
    suggestCounselor: Boolean,
    colors: KeBenColors,
): Color {
    if (suggestCounselor || score <= WHO5_COUNSELOR_THRESHOLD_SCORE) {
        return colors.laneOrange
    }
    if (score <= WHO5_STABLE_THRESHOLD_SCORE) {
        return colors.statusInfo
    }
    return colors.laneGreen
}

@Composable
fun Who5RingGauge(
    score: Int,
    suggestCounselor: Boolean,
    modifier: Modifier = Modifier,
    size: Dp = 76.dp,
    showCompactPercentage: Boolean = false,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val currentDensity = LocalDensity.current

    val tint = who5ScoreColor(
        score = score,
        suggestCounselor = suggestCounselor,
        colors = colors,
    )
    val isCompact = size <= 56.dp
    val strokeWidth = when {
        size <= 56.dp -> 4.5.dp
        size >= 112.dp -> 11.dp
        else -> (size * 0.092f).coerceIn(6.dp, 10.dp)
    }
    val targetFraction = (score.toFloat() / WHO5_MAX_SCORE.toFloat()).coerceIn(0f, 1f)
    val percentage = (score * 4).coerceIn(0, 100)

    val animatedFraction = remember {
        Animatable(if (reduceMotion || isCompact) targetFraction else 0f)
    }
    var hasAnimatedInitial by remember { mutableStateOf(false) }

    LaunchedEffect(targetFraction, reduceMotion, isCompact) {
        if (reduceMotion || isCompact) {
            animatedFraction.snapTo(targetFraction)
            hasAnimatedInitial = true
        } else {
            val durationMillis = if (hasAnimatedInitial) {
                WHO5_RING_UPDATE_DURATION_MS
            } else {
                WHO5_RING_INITIAL_DURATION_MS
            }
            if (!hasAnimatedInitial) {
                animatedFraction.snapTo(0f)
            }
            animatedFraction.animateTo(
                targetValue = targetFraction,
                animationSpec = tween(
                    durationMillis = durationMillis,
                    easing = FastOutSlowInEasing,
                ),
            )
            hasAnimatedInitial = true
        }
    }

    val clampedDensity = remember(currentDensity) {
        Density(
            density = currentDensity.density,
            fontScale = currentDensity.fontScale.coerceAtMost(RING_MAX_FONT_SCALE),
        )
    }

    Box(
        modifier = modifier
            .size(size)
            .clearAndSetSemantics {
                contentDescription = "Điểm Nhìn lại 2 tuần: $score trên 25, tương đương $percentage phần trăm"
            },
        contentAlignment = Alignment.Center,
    ) {
        Spacer(
            modifier = Modifier
                .fillMaxSize()
                .drawWithCache {
                    val strokePx = strokeWidth.toPx()
                    val arcDiameter = (min(this.size.width, this.size.height) - strokePx).coerceAtLeast(1f)
                    val topLeft = Offset(
                        x = (this.size.width - arcDiameter) * 0.5f,
                        y = (this.size.height - arcDiameter) * 0.5f,
                    )
                    val arcSize = Size(arcDiameter, arcDiameter)
                    val arcRadius = arcDiameter * 0.5f
                    val arcCenter = Offset(
                        x = topLeft.x + arcRadius,
                        y = topLeft.y + arcRadius,
                    )
                    val trackColor = tint.copy(alpha = 0.14f)
                    val trackStroke = Stroke(width = strokePx)
                    val arcStroke = Stroke(
                        width = strokePx,
                        cap = StrokeCap.Round,
                    )
                    onDrawBehind {
                        drawCircle(
                            color = trackColor,
                            radius = arcRadius,
                            center = arcCenter,
                            style = trackStroke,
                        )

                        val currentFraction = if (reduceMotion) targetFraction else animatedFraction.value
                        if (currentFraction > 0.001f) {
                            drawArc(
                                color = tint,
                                startAngle = -90f,
                                sweepAngle = 360f * currentFraction,
                                useCenter = false,
                                topLeft = topLeft,
                                size = arcSize,
                                style = arcStroke,
                            )
                        }
                    }
                },
        )

        CompositionLocalProvider(LocalDensity provides clampedDensity) {
            if (isCompact) {
                Text(
                    text = if (showCompactPercentage) "$percentage%" else score.toString(),
                    style = typography.captionBold.copy(fontFeatureSettings = "tnum"),
                    color = tint,
                    maxLines = 1,
                    softWrap = false,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
            } else if (size >= 104.dp) {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                    modifier = Modifier.padding(horizontal = 8.dp),
                ) {
                    Text(
                        text = score.toString(),
                        style = typography.title.copy(fontFeatureSettings = "tnum"),
                        color = tint,
                        maxLines = 1,
                        softWrap = false,
                    )
                    Text(
                        text = "$percentage% · /25",
                        style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            } else {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(1.dp),
                    modifier = Modifier.padding(horizontal = 6.dp),
                ) {
                    Text(
                        text = score.toString(),
                        style = typography.title3.copy(fontFeatureSettings = "tnum"),
                        color = tint,
                        maxLines = 1,
                        softWrap = false,
                    )
                    Text(
                        text = "$percentage%",
                        style = typography.caption2Medium.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

@Composable
fun MoodTrendStrip(
    buckets: StableList<MoodTrendDayBucket>,
    modifier: Modifier = Modifier,
    selectedDays: Int? = null,
    onSelectDays: ((Int) -> Unit)? = null,
) {
    if (buckets.isEmpty()) {
        return
    }

    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val reduceMotion = LocalReduceMotion.current
    val fontScale = LocalDensity.current.fontScale
    val isAccessibilityFontScale = fontScale >= ACCESSIBILITY_FONT_SCALE_THRESHOLD
    val view = LocalView.current
    val horizontalScrollState = rememberScrollState()
    val cardShape = RoundedCornerShape(AppLayout.cardCornerRadius)
    val cardBackground = if (isDark) colors.cardBackground else colors.surfaceBackground

    var selectedBucketId by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(buckets) {
        val currentSelection = selectedBucketId
        if (currentSelection != null && buckets.none { bucket -> bucket.id == currentSelection && bucket.checkin != null }) {
            selectedBucketId = null
        }
    }

    val selectedBucket = remember(buckets, selectedBucketId) {
        selectedBucketId?.let { id -> buckets.firstOrNull { bucket -> bucket.id == id } }
    }
    val recordedBuckets = remember(buckets) {
        buckets.filter { bucket -> bucket.checkin != null }
    }
    val recordedCount = recordedBuckets.size
    val summaryDescription = remember(buckets, recordedBuckets) {
        buildMoodTrendSummaryDescription(buckets = buckets, recordedBuckets = recordedBuckets)
    }

    BoxWithConstraints(
        modifier = modifier
            .fillMaxWidth()
            .clip(cardShape)
            .background(cardBackground, cardShape)
            .border(1.dp, colors.cardStroke, cardShape)
            .padding(AppLayout.compactCardPadding),
    ) {
        val requiredNonScrollWidth = MOOD_TREND_SCROLL_ITEM_MIN_WIDTH * buckets.size +
            MOOD_TREND_BAR_SPACING * (buckets.size - 1).coerceAtLeast(0)
        val usesHorizontalScroll = buckets.size > MOOD_TREND_COMPACT_MAX_DAYS ||
            fontScale >= MOOD_TREND_SCROLL_FONT_SCALE_THRESHOLD ||
            maxWidth < requiredNonScrollWidth
        var hasScrolledToLatestDay by remember(buckets.size, usesHorizontalScroll) { mutableStateOf(false) }

        LaunchedEffect(buckets.size, usesHorizontalScroll, horizontalScrollState.maxValue) {
            if (usesHorizontalScroll && horizontalScrollState.maxValue > 0 && !hasScrolledToLatestDay) {
                horizontalScrollState.scrollTo(horizontalScrollState.maxValue)
                hasScrolledToLatestDay = true
            }
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
        if (selectedDays != null && onSelectDays != null) {
            if (isAccessibilityFontScale) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = "${buckets.size} ngày qua",
                        style = typography.detailSemibold,
                        color = colors.textSecondary,
                        modifier = Modifier.clearAndSetSemantics {
                            contentDescription = summaryDescription
                        },
                    )
                    MoodTrendHeaderDetail(
                        selectedBucket = selectedBucket,
                        recordedCount = recordedCount,
                        totalDays = buckets.size,
                    )
                    MoodTrendRangeSwitcher(
                        selectedDays = selectedDays,
                        onSelectDays = onSelectDays,
                    )
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = "${buckets.size} ngày qua",
                            style = typography.detailSemibold,
                            color = colors.textSecondary,
                            modifier = Modifier.clearAndSetSemantics {
                                contentDescription = summaryDescription
                            },
                        )
                        MoodTrendHeaderDetail(
                            selectedBucket = selectedBucket,
                            recordedCount = recordedCount,
                            totalDays = buckets.size,
                        )
                    }
                    MoodTrendRangeSwitcher(
                        selectedDays = selectedDays,
                        onSelectDays = onSelectDays,
                    )
                }
            }
        } else if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "${buckets.size} ngày qua",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                    modifier = Modifier.clearAndSetSemantics {
                        contentDescription = summaryDescription
                    },
                )
                MoodTrendHeaderDetail(
                    selectedBucket = selectedBucket,
                    recordedCount = recordedCount,
                    totalDays = buckets.size,
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "${buckets.size} ngày qua",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                    modifier = Modifier.clearAndSetSemantics {
                        contentDescription = summaryDescription
                    },
                )
                Spacer(modifier = Modifier.weight(1f))
                MoodTrendHeaderDetail(
                    selectedBucket = selectedBucket,
                    recordedCount = recordedCount,
                    totalDays = buckets.size,
                )
            }
        }

        val barsRowModifier = if (usesHorizontalScroll) {
            Modifier
                .fillMaxWidth()
                .horizontalScroll(horizontalScrollState)
                .padding(horizontal = 2.dp)
        } else {
            Modifier.fillMaxWidth()
        }

        Row(
            modifier = barsRowModifier,
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(MOOD_TREND_BAR_SPACING),
        ) {
            buckets.forEach { bucket ->
                key(bucket.id) {
                    val checkin = bucket.checkin
                    val clampedLevel = checkin?.moodLevel?.coerceIn(1, 5)
                    val barTint = clampedLevel?.let { level -> KeBenTheme.moodColor(level, colors) }
                    val targetRatio = clampedLevel?.let { level -> level / 5f } ?: 0f
                    val animatedRatioState = animateFloatAsState(
                        targetValue = targetRatio,
                        animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                        label = "moodBarFillRatio",
                    )
                    val isSelected = bucket.id == selectedBucketId
                    val isInteractive = checkin != null
                    val dayDescription = if (checkin != null) {
                        val todaySuffix = if (bucket.isToday) ", hôm nay" else ""
                        "Ngày ${bucket.fullDayLabel}$todaySuffix: ${KeBenTheme.moodLabel(checkin.moodLevel)}, mức ${checkin.moodLevel} trên 5"
                    } else {
                        val todaySuffix = if (bucket.isToday) ", hôm nay" else ""
                        "Ngày ${bucket.fullDayLabel}$todaySuffix: chưa có ghi nhận"
                    }
                    val dayItemModifier = if (usesHorizontalScroll) {
                        Modifier
                            .widthIn(min = MOOD_TREND_SCROLL_ITEM_MIN_WIDTH)
                            .defaultMinSize(
                                minWidth = MOOD_TREND_SCROLL_ITEM_MIN_WIDTH,
                                minHeight = AppLayout.minTouchTarget,
                            )
                    } else {
                        Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                    }

                    Column(
                        modifier = dayItemModifier
                            .clickable(
                                enabled = isInteractive,
                                role = Role.Button,
                                onClickLabel = "Xem chi tiết cảm xúc ngày ${bucket.fullDayLabel}",
                            ) {
                                AppHaptics.selection(view)
                                selectedBucketId = if (isSelected) null else bucket.id
                            }
                            .semantics(mergeDescendants = true) {
                                contentDescription = dayDescription
                                if (isInteractive) {
                                    selected = isSelected
                                }
                            },
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Spacer(
                            modifier = Modifier
                                .size(width = MOOD_BAR_WIDTH, height = MOOD_BAR_MAX_HEIGHT)
                                .semantics { hideFromAccessibility() }
                                .drawWithCache {
                                    val cornerRadius = CornerRadius(size.width * 0.5f, size.width * 0.5f)
                                    val minBarHeightPx = MOOD_BAR_MIN_HEIGHT.toPx()
                                    val ringStrokePx = 1.5.dp.toPx()
                                    val ringStroke = Stroke(width = ringStrokePx)
                                    val fillColor = barTint?.copy(
                                        alpha = if (isSelected || bucket.isToday) 1f else 0.80f,
                                    )
                                    onDrawBehind {
                                        drawRoundRect(
                                            color = colors.pillTrackBackground,
                                            topLeft = Offset.Zero,
                                            size = size,
                                            cornerRadius = cornerRadius,
                                        )
                                        val animatedRatio = animatedRatioState.value
                                        if (fillColor != null && animatedRatio > 0f) {
                                            val fillHeight = max(minBarHeightPx, size.height * animatedRatio)
                                                .coerceAtMost(size.height)
                                            drawRoundRect(
                                                color = fillColor,
                                                topLeft = Offset(0f, size.height - fillHeight),
                                                size = Size(size.width, fillHeight),
                                                cornerRadius = cornerRadius,
                                            )
                                            if (isSelected) {
                                                drawRoundRect(
                                                    color = colors.accentText,
                                                    topLeft = Offset(
                                                        ringStrokePx * 0.5f,
                                                        size.height - fillHeight + ringStrokePx * 0.5f,
                                                    ),
                                                    size = Size(
                                                        size.width - ringStrokePx,
                                                        fillHeight - ringStrokePx,
                                                    ),
                                                    cornerRadius = cornerRadius,
                                                    style = ringStroke,
                                                )
                                            }
                                        }
                                    }
                                },
                        )

                        Text(
                            text = bucket.dayNumber,
                            style = (if (isSelected || bucket.isToday) {
                                typography.captionBold
                            } else {
                                typography.caption
                            }).copy(fontFeatureSettings = "tnum"),
                            color = if (isSelected || bucket.isToday) {
                                colors.accentText
                            } else {
                                colors.textSecondary
                            },
                            maxLines = 1,
                            softWrap = false,
                            modifier = Modifier.semantics { hideFromAccessibility() },
                        )
                    }
                }
            }
        }
        }
    }
}

@Composable
private fun MoodTrendRangeSwitcher(
    selectedDays: Int,
    onSelectDays: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    Row(
        modifier = modifier.selectableGroup(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        MOOD_TREND_DAY_OPTIONS.forEach { days ->
            val isSelected = selectedDays == days
            val pillBackgroundState = animateColorAsState(
                targetValue = if (isSelected) {
                    colors.accent.copy(alpha = 0.14f)
                } else {
                    colors.pillTrackBackground
                },
                animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
                label = "moodTrendRangeBackground",
            )
            val labelColor = if (isSelected) colors.accentText else colors.textSecondary

            Box(
                modifier = Modifier
                    .defaultMinSize(
                        minWidth = AppLayout.minTouchTarget,
                        minHeight = AppLayout.minTouchTarget,
                    )
                    .selectable(
                        selected = isSelected,
                        role = Role.Tab,
                        onClick = { onSelectDays(days) },
                    )
                    .semantics(mergeDescendants = true) {
                        contentDescription = "Xem biểu đồ $days ngày qua"
                        stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
                    },
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier
                        .clip(CircleShape)
                        .drawBehind {
                            drawRoundRect(
                                color = pillBackgroundState.value,
                                cornerRadius = CornerRadius(size.height * 0.5f, size.height * 0.5f),
                            )
                        }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = "$days ngày",
                        style = (if (isSelected) {
                            typography.captionSemibold
                        } else {
                            typography.captionMedium
                        }).copy(fontFeatureSettings = "tnum"),
                        color = labelColor,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

@Composable
private fun MoodTrendHeaderDetail(
    selectedBucket: MoodTrendDayBucket?,
    recordedCount: Int,
    totalDays: Int,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val selectedCheckin = selectedBucket?.checkin

    if (selectedBucket != null && selectedCheckin != null) {
        Text(
            text = "${selectedBucket.fullDayLabel} · ${KeBenTheme.moodLabel(selectedCheckin.moodLevel)}",
            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
            color = KeBenTheme.moodColor(selectedCheckin.moodLevel, colors),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.semantics {
                liveRegion = LiveRegionMode.Polite
            },
        )
    } else if (recordedCount > 0) {
        Text(
            text = "$recordedCount/$totalDays ngày",
            style = typography.caption.copy(fontFeatureSettings = "tnum"),
            color = colors.textSecondary,
            maxLines = 1,
        )
    }
}

private fun buildMoodTrendSummaryDescription(
    buckets: List<MoodTrendDayBucket>,
    recordedBuckets: List<MoodTrendDayBucket>,
): String {
    if (recordedBuckets.isEmpty()) {
        return "Biểu đồ cảm xúc ${buckets.size} ngày qua, chưa có ngày nào được ghi nhận"
    }
    val sum = recordedBuckets.sumOf { bucket -> bucket.checkin?.moodLevel ?: 0 }
    val average = sum.toDouble() / recordedBuckets.size.toDouble()
    val formattedAverage = String.format(Locale.forLanguageTag("vi-VN"), "%.1f", average)
    val latestCheckin = recordedBuckets.lastOrNull()?.checkin
    val latestSuffix = latestCheckin?.let { checkin ->
        ", gần nhất là ${KeBenTheme.moodLabel(checkin.moodLevel)}"
    }.orEmpty()
    return "Biểu đồ ${buckets.size} ngày qua, đã ghi nhận ${recordedBuckets.size} ngày, mức trung bình $formattedAverage trên 5$latestSuffix"
}

@Immutable
private data class Who5ChartPoint(
    val id: String,
    val index: Int,
    val assessment: Who5Assessment,
    val score: Int,
    val shortDate: String,
    val fullDate: String,
)

@Immutable
private data class Who5PillarItem(
    val id: Int,
    val shortLabel: String,
    val score: Int,
)

@Composable
fun Who5HistoryChart(
    assessments: StableList<Who5Assessment>,
    modifier: Modifier = Modifier,
) {
    Who5HistoryChartContent(
        assessments = assessments,
        suggestedCounselorAssessmentId = null,
        timeVersion = 0,
        modifier = modifier,
    )
}

@Composable
internal fun Who5HistoryChartContent(
    assessments: StableList<Who5Assessment>,
    suggestedCounselorAssessmentId: String?,
    timeVersion: Int,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val reduceMotion = LocalReduceMotion.current
    val isAccessibilityFontScale = LocalDensity.current.fontScale >= ACCESSIBILITY_FONT_SCALE_THRESHOLD
    val view = LocalView.current

    val points = remember(assessments, timeVersion) {
        buildWho5ChartPoints(assessments)
    }
    if (points.isEmpty()) {
        return
    }

    var selectedId by remember { mutableStateOf<String?>(null) }
    var showsBreakdown by remember { mutableStateOf(false) }

    val latestId = assessments.firstOrNull()?.id
    LaunchedEffect(latestId) {
        selectedId = null
    }

    LaunchedEffect(points) {
        val currentSelection = selectedId
        if (currentSelection != null && points.none { point -> point.id == currentSelection }) {
            selectedId = null
        }
    }

    val activePoint = remember(points, selectedId) {
        selectedId?.let { id -> points.firstOrNull { point -> point.id == id } } ?: points.last()
    }
    val activeSuggestsCounselor = suggestedCounselorAssessmentId != null &&
        suggestedCounselorAssessmentId == activePoint.id
    val activeTint = who5ScoreColor(
        score = activePoint.score,
        suggestCounselor = activeSuggestsCounselor,
        colors = colors,
    )
    val activeZoneIndex = who5ScoreZoneIndex(
        score = activePoint.score,
        suggestCounselor = activeSuggestsCounselor,
    )
    val animatedActiveTintState = animateColorAsState(
        targetValue = activeTint,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "who5HeaderActiveTint",
    )
    val activeZoneLabel = who5ZoneLabel(
        score = activePoint.score,
        suggestCounselor = activeSuggestsCounselor,
    )

    val chartOverviewDescription = remember(points, suggestedCounselorAssessmentId) {
        buildWho5OverviewDescription(
            points = points,
            suggestedCounselorAssessmentId = suggestedCounselorAssessmentId,
        )
    }
    val activePointDescription = remember(activePoint, points.size, activeSuggestsCounselor) {
        buildWho5PointDescription(
            point = activePoint,
            totalCount = points.size,
            suggestCounselor = activeSuggestsCounselor,
        )
    }

    val enterTransition = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val exitTransition = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }

    val cardShape = RoundedCornerShape(AppLayout.cardCornerRadius)
    val cardBackground = if (isDark) colors.cardBackground else colors.surfaceBackground

    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(cardShape)
            .background(cardBackground, cardShape)
            .border(1.dp, colors.cardStroke, cardShape)
            .padding(
                start = AppLayout.compactCardPadding,
                top = AppLayout.compactCardPadding,
                end = AppLayout.compactCardPadding,
                bottom = if (showsBreakdown) 14.dp else 4.dp,
            ),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Who5HistoryHeader(
            activePoint = activePoint,
            zoneLabel = activeZoneLabel,
            tintState = animatedActiveTintState,
            isDark = isDark,
            isAccessibilityFontScale = isAccessibilityFontScale,
        )

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .semantics(mergeDescendants = true) {
                    contentDescription = chartOverviewDescription
                    stateDescription = activePointDescription
                    liveRegion = LiveRegionMode.Polite
                    if (points.size >= 2) {
                        val actions = mutableListOf<CustomAccessibilityAction>()
                        if (activePoint.index > 0) {
                            actions.add(
                                CustomAccessibilityAction("Xem lần đánh giá trước") {
                                    selectedId = points[activePoint.index - 1].id
                                    true
                                },
                            )
                        }
                        if (activePoint.index < points.lastIndex) {
                            actions.add(
                                CustomAccessibilityAction("Xem lần đánh giá sau") {
                                    selectedId = points[activePoint.index + 1].id
                                    true
                                },
                            )
                        }
                        customActions = actions
                    }
                },
        ) {
            if (points.size >= 2) {
                val stablePoints = remember(points) { StableList(points) }
                Who5TrendCanvasChart(
                    points = stablePoints,
                    activePoint = activePoint,
                    activeZoneIndex = activeZoneIndex,
                    animatedActiveTintState = animatedActiveTintState,
                    suggestedCounselorAssessmentId = suggestedCounselorAssessmentId,
                    isDark = isDark,
                    onSelectPoint = { tappedPoint ->
                        if (selectedId != tappedPoint.id) {
                            AppHaptics.selection(view)
                            selectedId = tappedPoint.id
                        }
                    },
                )
            } else {
                Who5SingleScoreBar(
                    score = activePoint.score,
                    tint = activeTint,
                    isDark = isDark,
                )
            }
        }

        Column(modifier = Modifier.fillMaxWidth()) {
            HorizontalDivider(color = colors.cardStroke)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                    .clickable(
                        role = Role.Button,
                        onClickLabel = if (showsBreakdown) "Ẩn chi tiết 5 mục" else "Mở chi tiết 5 mục",
                    ) {
                        showsBreakdown = !showsBreakdown
                    }
                    .semantics(mergeDescendants = true) {
                        role = Role.Button
                        stateDescription = if (showsBreakdown) "Đang mở" else "Đang đóng"
                    },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = if (showsBreakdown) "Ẩn chi tiết 5 mục" else "Chi tiết 5 mục",
                    style = typography.detailMedium,
                    color = colors.textSecondary,
                )
                Spacer(modifier = Modifier.weight(1f))
                Icon(
                    imageVector = if (showsBreakdown) {
                        Icons.Rounded.KeyboardArrowUp
                    } else {
                        Icons.Rounded.KeyboardArrowDown
                    },
                    contentDescription = null,
                    tint = colors.textSecondary,
                    modifier = Modifier.size(18.dp),
                )
            }

            AnimatedVisibility(
                visible = showsBreakdown,
                enter = enterTransition,
                exit = exitTransition,
            ) {
                Box(modifier = Modifier.padding(top = 4.dp, bottom = 2.dp)) {
                    Who5PillarBreakdownList(
                        assessment = activePoint.assessment,
                        tint = activeTint,
                        isAccessibilityFontScale = isAccessibilityFontScale,
                    )
                }
            }
        }
    }
}

@Composable
private fun Who5HistoryHeader(
    activePoint: Who5ChartPoint,
    zoneLabel: String,
    tintState: State<Color>,
    isDark: Boolean,
    isAccessibilityFontScale: Boolean,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .semantics { hideFromAccessibility() },
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (isAccessibilityFontScale) {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = "Nhìn lại 2 tuần",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                Text(
                    text = activePoint.shortDate,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "Nhìn lại 2 tuần",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                Spacer(modifier = Modifier.weight(1f))
                Text(
                    text = activePoint.shortDate,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }
        }

        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "${activePoint.score}/25",
                style = typography.title2.copy(fontFeatureSettings = "tnum"),
                color = colors.textPrimary,
            )
            Who5ZoneBadge(
                zoneLabel = zoneLabel,
                tintState = tintState,
                isDark = isDark,
            )
        }
    }
}

@Composable
private fun Who5ZoneBadge(
    zoneLabel: String,
    tintState: State<Color>,
    isDark: Boolean,
) {
    val tint = tintState.value
    val backgroundAlpha = if (isDark) 0.18f else 0.11f
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(tint.copy(alpha = backgroundAlpha), CircleShape)
            .padding(horizontal = 10.dp, vertical = 4.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = zoneLabel,
            style = KeBenTheme.typography.captionSemibold,
            color = tint,
        )
    }
}

@Composable
private fun Who5TrendCanvasChart(
    points: StableList<Who5ChartPoint>,
    activePoint: Who5ChartPoint,
    activeZoneIndex: Int,
    animatedActiveTintState: State<Color>,
    suggestedCounselorAssessmentId: String?,
    isDark: Boolean,
    onSelectPoint: (Who5ChartPoint) -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val lastIndex = max(1, points.lastIndex)
    val xDomainMin = -WHO5_X_DOMAIN_PADDING
    val xDomainSpan = lastIndex.toFloat() + WHO5_X_DOMAIN_PADDING * 2f

    val zoneWeightStates = List(3) { zoneIndex ->
        animateFloatAsState(
            targetValue = if (zoneIndex == activeZoneIndex) 1f else 0f,
            animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
            label = "who5AreaZoneWeight",
        )
    }
    val pointSelectionStates = points.map { point ->
        key(point.id) {
            animateFloatAsState(
                targetValue = if (point.id == activePoint.id) 1f else 0f,
                animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                label = "who5PointSelectionProgress",
            )
        }
    }

    val animatedActiveTintStateRef = rememberUpdatedState(animatedActiveTintState)
    val zoneWeightStatesRef = rememberUpdatedState(zoneWeightStates)
    val pointSelectionStatesRef = rememberUpdatedState(pointSelectionStates)
    val currentOnSelectPoint by rememberUpdatedState(onSelectPoint)
    val chartDrawModifier = remember(points, suggestedCounselorAssessmentId, colors, isDark) {
        Modifier.drawWithCache {
            val plotWidth = size.width
            if (plotWidth <= 0f || size.height <= 0f || points.isEmpty()) {
                return@drawWithCache onDrawBehind {}
            }
            val verticalInsetPx = WHO5_CHART_VERTICAL_INSET.toPx()
            val plotTop = verticalInsetPx
            val plotBottom = (size.height - verticalInsetPx).coerceAtLeast(plotTop + 1f)
            val plotHeight = (plotBottom - plotTop).coerceAtLeast(1f)

            fun scoreToY(score: Int): Float {
                val ratio = score.toFloat() / WHO5_MAX_SCORE.toFloat()
                return plotBottom - ratio * plotHeight
            }

            fun indexToX(index: Int): Float {
                val ratio = (index.toFloat() - xDomainMin) / xDomainSpan
                return ratio * plotWidth
            }

            val gridColor = colors.textSecondary.copy(alpha = 0.14f)
            val gridStrokePx = 0.5.dp.toPx()
            val gridYs = floatArrayOf(
                scoreToY(0),
                scoreToY(WHO5_REFERENCE_THRESHOLD),
                scoreToY(WHO5_MAX_SCORE),
            )
            val thresholdY = gridYs[1]
            val thresholdColor = colors.textSecondary.copy(alpha = 0.32f)
            val thresholdStrokePx = 1.dp.toPx()
            val dashEffect = PathEffect.dashPathEffect(
                intervals = floatArrayOf(3.dp.toPx(), 4.dp.toPx()),
                phase = 0f,
            )

            val offsets = points.map { point ->
                Offset(
                    x = indexToX(point.index),
                    y = scoreToY(point.score),
                )
            }
            val pointTints = points.map { point ->
                val pointSuggestsCounselor = suggestedCounselorAssessmentId != null &&
                    suggestedCounselorAssessmentId == point.id
                who5ScoreColor(
                    score = point.score,
                    suggestCounselor = pointSuggestsCounselor,
                    colors = colors,
                )
            }

            val linePath = buildCatmullRomPath(
                points = offsets,
                minY = plotTop,
                maxY = plotBottom,
            )
            val areaPath = Path().apply {
                addPath(linePath)
                lineTo(offsets.last().x, plotBottom)
                lineTo(offsets.first().x, plotBottom)
                close()
            }
            val lineStroke = Stroke(
                width = 2.5.dp.toPx(),
                cap = StrokeCap.Round,
                join = StrokeJoin.Round,
            )
            val areaTopAlpha = if (isDark) 0.24f else 0.16f
            val zoneAreaBrushes = listOf(
                colors.laneOrange,
                colors.statusInfo,
                colors.laneGreen,
            ).map { zoneTint ->
                Brush.verticalGradient(
                    colors = listOf(
                        zoneTint.copy(alpha = areaTopAlpha),
                        zoneTint.copy(alpha = 0f),
                    ),
                    startY = plotTop,
                    endY = plotBottom,
                )
            }
            val normalDotRadiusPx = 3.5.dp.toPx()
            val selectedOuterRadiusPx = 5.5.dp.toPx()
            val selectedInnerRadiusPx = 2.5.dp.toPx()
            val selectedRingRadiusPx = 9.5.dp.toPx()
            val selectedCenterColor = if (isDark) colors.cardBackground else colors.surfaceBackground

            onDrawBehind {
                val currentActiveTint = animatedActiveTintStateRef.value.value
                val currentZoneWeights = zoneWeightStatesRef.value
                val currentPointSelections = pointSelectionStatesRef.value
                for (y in gridYs) {
                    drawLine(
                        color = gridColor,
                        start = Offset(0f, y),
                        end = Offset(plotWidth, y),
                        strokeWidth = gridStrokePx,
                    )
                }

                drawLine(
                    color = thresholdColor,
                    start = Offset(0f, thresholdY),
                    end = Offset(plotWidth, thresholdY),
                    strokeWidth = thresholdStrokePx,
                    pathEffect = dashEffect,
                )

                for (zoneIndex in zoneAreaBrushes.indices) {
                    val weight = currentZoneWeights[zoneIndex].value.coerceIn(0f, 1f)
                    if (weight > 0.004f) {
                        drawPath(
                            path = areaPath,
                            brush = zoneAreaBrushes[zoneIndex],
                            alpha = weight,
                        )
                    }
                }

                drawPath(
                    path = linePath,
                    color = currentActiveTint,
                    style = lineStroke,
                )

                for (idx in points.indices) {
                    val selectionProgress = currentPointSelections
                        .getOrNull(idx)
                        ?.value
                        ?.coerceIn(0f, 1f)
                        ?: 0f
                    val center = offsets[idx]
                    val outerRadius = normalDotRadiusPx +
                        (selectedOuterRadiusPx - normalDotRadiusPx) * selectionProgress
                    if (selectionProgress > 0.01f) {
                        val selectionRingRadius = normalDotRadiusPx +
                            (selectedRingRadiusPx - normalDotRadiusPx) * selectionProgress
                        drawCircle(
                            color = pointTints[idx].copy(alpha = 0.22f * selectionProgress),
                            radius = selectionRingRadius,
                            center = center,
                        )
                    }
                    drawCircle(
                        color = pointTints[idx],
                        radius = outerRadius,
                        center = center,
                    )
                    if (selectionProgress > 0.05f) {
                        drawCircle(
                            color = selectedCenterColor,
                            radius = selectedInnerRadiusPx * selectionProgress,
                            center = center,
                        )
                    }
                }
            }
        }
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Spacer(
                modifier = Modifier
                    .weight(1f)
                    .height(WHO5_CHART_HEIGHT)
                    .pointerInput(points) {
                        detectTapGestures { tapOffset ->
                            val plotWidth = size.width.toFloat()
                            if (plotWidth <= 0f || points.isEmpty()) {
                                return@detectTapGestures
                            }
                            val nearest = points.minByOrNull { point ->
                                val pointX = ((point.index.toFloat() - xDomainMin) / xDomainSpan) * plotWidth
                                abs(pointX - tapOffset.x)
                            }
                            if (nearest != null) {
                                currentOnSelectPoint(nearest)
                            }
                        }
                    }
                    .then(chartDrawModifier),
            )

            Who5TrailingYAxisLabels()
        }

        val firstDate = points.first().shortDate
        val lastDate = points.last().shortDate
        val startAxisLabel = if (firstDate == lastDate) "Lần 1" else firstDate
        val endAxisLabel = if (firstDate == lastDate) "Lần ${points.size}" else lastDate

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(end = 32.dp)
                .semantics { hideFromAccessibility() },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = startAxisLabel,
                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                maxLines = 1,
            )
            Spacer(modifier = Modifier.weight(1f))
            Text(
                text = endAxisLabel,
                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun Who5TrailingYAxisLabels() {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val labelStyle = typography.caption.copy(fontFeatureSettings = "tnum")

    Layout(
        content = {
            Text(text = "25", style = labelStyle, color = colors.textSecondary, maxLines = 1)
            Text(text = "13", style = labelStyle, color = colors.textSecondary, maxLines = 1)
            Text(text = "0", style = labelStyle, color = colors.textSecondary, maxLines = 1)
        },
        modifier = Modifier
            .height(WHO5_CHART_HEIGHT)
            .widthIn(min = 24.dp)
            .semantics { hideFromAccessibility() },
    ) { measurables, constraints ->
        val relaxedConstraints = constraints.copy(minWidth = 0, minHeight = 0)
        val placeables = measurables.map { measurable -> measurable.measure(relaxedConstraints) }
        val width = max(constraints.minWidth, placeables.maxOfOrNull { it.width } ?: 0)
        val height = constraints.maxHeight
        val verticalInsetPx = WHO5_CHART_VERTICAL_INSET.roundToPx()
        val plotHeight = (height - verticalInsetPx * 2).coerceAtLeast(1)
        val tickScores = intArrayOf(WHO5_MAX_SCORE, WHO5_REFERENCE_THRESHOLD, 0)

        layout(width, height) {
            placeables.forEachIndexed { index, placeable ->
                val yRatio = 1f - (tickScores[index].toFloat() / WHO5_MAX_SCORE.toFloat())
                val centerY = verticalInsetPx + (yRatio * plotHeight).roundToInt()
                val topY = (centerY - placeable.height / 2)
                    .coerceIn(0, (height - placeable.height).coerceAtLeast(0))
                val startX = width - placeable.width
                placeable.placeRelative(x = startX, y = topY)
            }
        }
    }
}

private fun buildCatmullRomPath(
    points: List<Offset>,
    minY: Float,
    maxY: Float,
): Path {
    val path = Path()
    if (points.isEmpty()) {
        return path
    }
    path.moveTo(points.first().x, points.first().y)
    if (points.size == 1) {
        return path
    }
    for (index in 0 until points.lastIndex) {
        val previous = points[max(0, index - 1)]
        val current = points[index]
        val next = points[index + 1]
        val afterNext = points[min(points.lastIndex, index + 2)]

        val control1X = current.x + (next.x - previous.x) / 6f
        val control1Y = (current.y + (next.y - previous.y) / 6f).coerceIn(minY, maxY)
        val control2X = next.x - (afterNext.x - current.x) / 6f
        val control2Y = (next.y - (afterNext.y - current.y) / 6f).coerceIn(minY, maxY)

        path.cubicTo(
            x1 = control1X,
            y1 = control1Y,
            x2 = control2X,
            y2 = control2Y,
            x3 = next.x,
            y3 = next.y,
        )
    }
    return path
}

@Composable
private fun Who5SingleScoreBar(
    score: Int,
    tint: Color,
    isDark: Boolean,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val scoreRatio = (score.toFloat() / WHO5_MAX_SCORE.toFloat()).coerceIn(0f, 1f)
    val thresholdRatio = WHO5_REFERENCE_THRESHOLD.toFloat() / WHO5_MAX_SCORE.toFloat()
    val markerColor = if (isDark) {
        Color.White.copy(alpha = 0.45f)
    } else {
        Color.Black.copy(alpha = 0.25f)
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Canvas(
            modifier = Modifier
                .fillMaxWidth()
                .height(14.dp)
                .semantics { hideFromAccessibility() },
        ) {
            if (size.width <= 0f) {
                return@Canvas
            }
            val barHeightPx = 10.dp.toPx()
            val barTop = (size.height - barHeightPx) * 0.5f
            val cornerRadius = CornerRadius(barHeightPx * 0.5f, barHeightPx * 0.5f)

            drawRoundRect(
                color = colors.pillTrackBackground,
                topLeft = Offset(0f, barTop),
                size = Size(size.width, barHeightPx),
                cornerRadius = cornerRadius,
            )

            if (scoreRatio > 0f) {
                val fillWidth = min(size.width, max(barHeightPx, size.width * scoreRatio))
                drawRoundRect(
                    color = tint,
                    topLeft = Offset(0f, barTop),
                    size = Size(fillWidth, barHeightPx),
                    cornerRadius = cornerRadius,
                )
            }

            val markerWidthPx = 1.5.dp.toPx()
            val markerX = (size.width * thresholdRatio).coerceIn(0f, size.width - markerWidthPx)
            drawRect(
                color = markerColor,
                topLeft = Offset(markerX, 0f),
                size = Size(markerWidthPx, size.height),
            )
        }

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .semantics { hideFromAccessibility() },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "0",
                style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
            )
            Spacer(modifier = Modifier.weight(1f))
            Text(
                text = "Ngưỡng 13",
                style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
            )
            Spacer(modifier = Modifier.weight(1f))
            Text(
                text = "25",
                style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
            )
        }
    }
}

@Composable
private fun Who5PillarBreakdownList(
    assessment: Who5Assessment,
    tint: Color,
    isAccessibilityFontScale: Boolean,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val pillars = remember(assessment) { buildWho5Pillars(assessment) }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        pillars.forEach { pillar ->
            val ratio = pillar.score.toFloat() / 5f
            val barTint = if (pillar.score <= 2) colors.laneOrange else tint

            if (isAccessibilityFontScale) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clearAndSetSemantics {
                            contentDescription = "${pillar.shortLabel}: ${pillar.score} trên 5 điểm"
                        },
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = pillar.shortLabel,
                            style = typography.detail,
                            color = colors.textSecondary,
                        )
                        Spacer(modifier = Modifier.weight(1f))
                        Text(
                            text = "${pillar.score}/5",
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                        )
                    }
                    Who5PillarBar(
                        ratio = ratio,
                        barTint = barTint,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            } else {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clearAndSetSemantics {
                            contentDescription = "${pillar.shortLabel}: ${pillar.score} trên 5 điểm"
                        },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(
                        text = pillar.shortLabel,
                        style = typography.caption,
                        color = colors.textSecondary,
                        modifier = Modifier.widthIn(min = 74.dp),
                    )
                    Who5PillarBar(
                        ratio = ratio,
                        barTint = barTint,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = "${pillar.score}/5",
                        style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                        color = colors.textPrimary,
                        textAlign = TextAlign.End,
                        maxLines = 1,
                        softWrap = false,
                        modifier = Modifier.widthIn(min = 28.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun Who5PillarBar(
    ratio: Float,
    barTint: Color,
    modifier: Modifier = Modifier,
) {
    val trackColor = KeBenTheme.colors.pillTrackBackground

    Canvas(
        modifier = modifier
            .height(6.dp)
            .semantics { hideFromAccessibility() },
    ) {
        if (size.width <= 0f || size.height <= 0f) {
            return@Canvas
        }
        val cornerRadius = CornerRadius(size.height * 0.5f, size.height * 0.5f)
        drawRoundRect(
            color = trackColor,
            topLeft = Offset.Zero,
            size = size,
            cornerRadius = cornerRadius,
        )
        if (ratio > 0f) {
            val fillWidth = min(size.width, max(size.height, size.width * ratio.coerceIn(0f, 1f)))
            drawRoundRect(
                color = barTint,
                topLeft = Offset.Zero,
                size = Size(fillWidth, size.height),
                cornerRadius = cornerRadius,
            )
        }
    }
}

private fun buildWho5ChartPoints(assessments: List<Who5Assessment>): List<Who5ChartPoint> {
    val recent = assessments.take(WHO5_HISTORY_LIMIT).reversed()
    return recent.mapIndexed { idx, item ->
        val formatted = WellnessDateFormat.formatPair(item.createdAt)
        Who5ChartPoint(
            id = item.id,
            index = idx,
            assessment = item,
            score = item.totalScore.coerceIn(0, WHO5_MAX_SCORE),
            shortDate = formatted.shortDay.ifEmpty { "#${idx + 1}" },
            fullDate = formatted.fullDate,
        )
    }
}

private fun buildWho5Pillars(item: Who5Assessment): List<Who5PillarItem> = listOf(
    Who5PillarItem(id = 1, shortLabel = "Vui vẻ", score = item.q1.coerceIn(0, 5)),
    Who5PillarItem(id = 2, shortLabel = "Bình tĩnh", score = item.q2.coerceIn(0, 5)),
    Who5PillarItem(id = 3, shortLabel = "Năng động", score = item.q3.coerceIn(0, 5)),
    Who5PillarItem(id = 4, shortLabel = "Tươi tỉnh", score = item.q4.coerceIn(0, 5)),
    Who5PillarItem(id = 5, shortLabel = "Hứng thú", score = item.q5.coerceIn(0, 5)),
)

private fun who5ScoreZoneIndex(
    score: Int,
    suggestCounselor: Boolean = false,
): Int {
    if (suggestCounselor || score <= WHO5_COUNSELOR_THRESHOLD_SCORE) {
        return 0
    }
    if (score <= WHO5_STABLE_THRESHOLD_SCORE) {
        return 1
    }
    return 2
}

private fun who5ZoneLabel(
    score: Int,
    suggestCounselor: Boolean = false,
): String {
    if (suggestCounselor || score <= WHO5_COUNSELOR_THRESHOLD_SCORE) {
        return "Cần chú ý"
    }
    if (score <= WHO5_STABLE_THRESHOLD_SCORE) {
        return "Ổn định"
    }
    return "Tích cực"
}

private fun buildWho5OverviewDescription(
    points: List<Who5ChartPoint>,
    suggestedCounselorAssessmentId: String?,
): String {
    val latest = points.lastOrNull() ?: return "Chưa có dữ liệu Nhìn lại 2 tuần"
    val percent = latest.score * 4
    val latestSuggestsCounselor = suggestedCounselorAssessmentId != null &&
        suggestedCounselorAssessmentId == latest.id
    val label = who5ZoneLabel(score = latest.score, suggestCounselor = latestSuggestsCounselor)
    return "Biểu đồ Nhìn lại 2 tuần gồm ${points.size} lần ghi nhận. Gần nhất ngày ${latest.fullDate} đạt ${latest.score} trên 25 điểm ($percent phần trăm, mức $label). Ngưỡng tham chiếu là 13 trên 25."
}

private fun buildWho5PointDescription(
    point: Who5ChartPoint,
    totalCount: Int,
    suggestCounselor: Boolean,
): String {
    val percent = point.score * 4
    val label = who5ZoneLabel(score = point.score, suggestCounselor = suggestCounselor)
    return "Lần ${point.index + 1} trên $totalCount, ngày ${point.fullDate}: ${point.score} trên 25 điểm ($percent phần trăm), mức $label"
}
