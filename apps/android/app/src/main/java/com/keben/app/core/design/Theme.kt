package com.keben.app.core.design

import android.animation.ValueAnimator
import android.app.UiModeManager
import android.content.Context
import android.content.res.Configuration
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import java.util.Locale

enum class AppAppearance(val rawValue: String, val label: String) {
    SYSTEM("system", "Theo hệ thống"),
    LIGHT("light", "Sáng"),
    DARK("dark", "Tối");

    val shortLabel: String
        get() = when (this) {
            SYSTEM -> "Hệ thống"
            LIGHT -> "Sáng"
            DARK -> "Tối"
        }

    val accessibilityLabel: String
        get() = label

    companion object {
        fun fromRaw(raw: String?): AppAppearance {
            val normalized = raw?.trim()?.lowercase(Locale.ROOT)
            return entries.firstOrNull { it.rawValue == normalized } ?: SYSTEM
        }
    }
}

@Immutable
data class KeBenColors(
    val accent: Color,
    val accentSoft: Color,
    val accentText: Color,
    val prominentAccentFill: Color,
    val prominentRedFill: Color,
    val mark: Color,
    val laneRed: Color,
    val laneOrange: Color,
    val laneYellow: Color,
    val laneGreen: Color,
    val statusCritical: Color,
    val statusWarning: Color,
    val statusPositive: Color,
    val statusInfo: Color,
    val urgentSurfaceBackground: Color,
    val canvasBackground: Color,
    val surfaceBackground: Color,
    val cardBackground: Color,
    val inputBackground: Color,
    val cardStroke: Color,
    val inputStroke: Color,
    val pillTrackBackground: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textTertiary: Color,
    val onProminent: Color,
)

private val accentSoftColor = Color(0xFF389EFC)
private val onProminentColor = Color(0xFFFFFFFF)

private val lightBaseColors = KeBenColors(
    accent = Color(0xFF0A5CDB),
    accentSoft = accentSoftColor,
    accentText = Color(0xFF0A57CC),
    prominentAccentFill = Color(0xFF0A57CC),
    prominentRedFill = Color(0xFFC21A24),
    mark = Color(0xFF0F4CCC),
    laneRed = Color(0xFFC71F26),
    laneOrange = Color(0xFFBD4C00),
    laneYellow = Color(0xFF8F6300),
    laneGreen = Color(0xFF147A3D),
    statusCritical = Color(0xFFC71F26),
    statusWarning = Color(0xFFBD4C00),
    statusPositive = Color(0xFF147A3D),
    statusInfo = Color(0xFF0D6EB8),
    urgentSurfaceBackground = Color(0xFFFEF2F2),
    canvasBackground = Color(0xFFFFFFFF),
    surfaceBackground = Color(0xFFF7F5F2),
    cardBackground = Color(0xFFFFFFFF),
    inputBackground = Color(0xFFF4F2EE),
    cardStroke = Color.Black.copy(alpha = 0.07f),
    inputStroke = Color.Black.copy(alpha = 0.11f),
    pillTrackBackground = Color.Black.copy(alpha = 0.055f),
    textPrimary = Color(0xFF111318),
    textSecondary = Color(0xFF525866),
    textTertiary = Color(0xFF646B78),
    onProminent = onProminentColor,
)

private val lightHighContrastBaseColors = KeBenColors(
    accent = Color(0xFF0540A8),
    accentSoft = accentSoftColor,
    accentText = Color(0xFF0540A8),
    prominentAccentFill = Color(0xFF0540A8),
    prominentRedFill = Color(0xFFA30D14),
    mark = Color(0xFF0F4CCC),
    laneRed = Color(0xFFA30F17),
    laneOrange = Color(0xFF993800),
    laneYellow = Color(0xFF734C00),
    laneGreen = Color(0xFF0A612E),
    statusCritical = Color(0xFFA30F17),
    statusWarning = Color(0xFF993800),
    statusPositive = Color(0xFF0A612E),
    statusInfo = Color(0xFF055799),
    urgentSurfaceBackground = Color(0xFFFFEBEB),
    canvasBackground = Color(0xFFFFFFFF),
    surfaceBackground = Color(0xFFF2EFEA),
    cardBackground = Color(0xFFFFFFFF),
    inputBackground = Color(0xFFF0EDE8),
    cardStroke = Color.Black.copy(alpha = 0.24f),
    inputStroke = Color.Black.copy(alpha = 0.32f),
    pillTrackBackground = Color.Black.copy(alpha = 0.12f),
    textPrimary = Color(0xFF000000),
    textSecondary = Color(0xFF333842),
    textTertiary = Color(0xFF4B525E),
    onProminent = onProminentColor,
)

private val darkBaseColors = KeBenColors(
    accent = Color(0xFF247AFA),
    accentSoft = accentSoftColor,
    accentText = Color(0xFF6BB8FF),
    prominentAccentFill = Color(0xFF0D5CD6),
    prominentRedFill = Color(0xFFB81724),
    mark = Color(0xFFE0F5FF),
    laneRed = Color(0xFFFF6B6B),
    laneOrange = Color(0xFFFF9E3D),
    laneYellow = Color(0xFFFACC3D),
    laneGreen = Color(0xFF57D685),
    statusCritical = Color(0xFFFF6B6B),
    statusWarning = Color(0xFFFF9E3D),
    statusPositive = Color(0xFF57D685),
    statusInfo = Color(0xFF5CC2FF),
    urgentSurfaceBackground = Color(0xFF2A1B1F),
    canvasBackground = Color(0xFF0F1117),
    surfaceBackground = Color(0xFF0F1117),
    cardBackground = Color(0xFF1A1D25),
    inputBackground = Color(0xFF13161D),
    cardStroke = Color.White.copy(alpha = 0.09f),
    inputStroke = Color.White.copy(alpha = 0.13f),
    pillTrackBackground = Color.White.copy(alpha = 0.09f),
    textPrimary = Color(0xFFF3F5F8),
    textSecondary = Color(0xFFA2AAB8),
    textTertiary = Color(0xFF8891A0),
    onProminent = onProminentColor,
)

private val darkElevatedColors = darkBaseColors.copy(
    canvasBackground = Color(0xFF151820),
    surfaceBackground = Color(0xFF151820),
    cardBackground = Color(0xFF232732),
    inputBackground = Color(0xFF1A1E28),
)

private val darkHighContrastBaseColors = KeBenColors(
    accent = Color(0xFF4799FF),
    accentSoft = accentSoftColor,
    accentText = Color(0xFF94D1FF),
    prominentAccentFill = Color(0xFF0A4CBD),
    prominentRedFill = Color(0xFFA80F1A),
    mark = Color(0xFFE0F5FF),
    laneRed = Color(0xFFFF8F8F),
    laneOrange = Color(0xFFFFB861),
    laneYellow = Color(0xFFFFDB66),
    laneGreen = Color(0xFF7AEBA3),
    statusCritical = Color(0xFFFF8F8F),
    statusWarning = Color(0xFFFFB861),
    statusPositive = Color(0xFF7AEBA3),
    statusInfo = Color(0xFF8AD6FF),
    urgentSurfaceBackground = Color(0xFF371E23),
    canvasBackground = Color(0xFF000000),
    surfaceBackground = Color(0xFF000000),
    cardBackground = Color(0xFF1C1F28),
    inputBackground = Color(0xFF0E1016),
    cardStroke = Color.White.copy(alpha = 0.28f),
    inputStroke = Color.White.copy(alpha = 0.36f),
    pillTrackBackground = Color.White.copy(alpha = 0.18f),
    textPrimary = Color(0xFFFFFFFF),
    textSecondary = Color(0xFFD0D6E0),
    textTertiary = Color(0xFFB0B8C7),
    onProminent = onProminentColor,
)

private val darkHighContrastElevatedColors = darkHighContrastBaseColors.copy(
    canvasBackground = Color(0xFF13161E),
    surfaceBackground = Color(0xFF13161E),
    cardBackground = Color(0xFF282C38),
    inputBackground = Color(0xFF161922),
)

fun keBenColors(
    darkTheme: Boolean,
    highContrast: Boolean = false,
    elevated: Boolean = false,
): KeBenColors {
    return when {
        darkTheme && highContrast && elevated -> darkHighContrastElevatedColors
        darkTheme && highContrast -> darkHighContrastBaseColors
        darkTheme && elevated -> darkElevatedColors
        darkTheme -> darkBaseColors
        highContrast -> lightHighContrastBaseColors
        else -> lightBaseColors
    }
}

val LocalKeBenColors: ProvidableCompositionLocal<KeBenColors> = staticCompositionLocalOf {
    lightBaseColors
}

val LocalReduceMotion: ProvidableCompositionLocal<Boolean> = staticCompositionLocalOf {
    false
}

val LocalIsDarkTheme: ProvidableCompositionLocal<Boolean> = staticCompositionLocalOf {
    false
}

val LocalIsHighContrast: ProvidableCompositionLocal<Boolean> = staticCompositionLocalOf {
    false
}

object KeBenTheme {
    val colors: KeBenColors
        @Composable
        @ReadOnlyComposable
        get() = LocalKeBenColors.current

    val typography: KeBenTypography
        @Composable
        @ReadOnlyComposable
        get() = LocalKeBenTypography.current

    val isDark: Boolean
        @Composable
        @ReadOnlyComposable
        get() = LocalIsDarkTheme.current

    val isHighContrast: Boolean
        @Composable
        @ReadOnlyComposable
        get() = LocalIsHighContrast.current

    val reduceMotion: Boolean
        @Composable
        @ReadOnlyComposable
        get() = LocalReduceMotion.current

    fun laneColor(raw: String, colors: KeBenColors): Color {
        return when (raw.trim().lowercase(Locale.ROOT)) {
            "red" -> colors.laneRed
            "orange" -> colors.laneOrange
            "yellow" -> colors.laneYellow
            "green" -> colors.laneGreen
            else -> colors.textSecondary
        }
    }

    fun laneLabel(raw: String): String {
        return when (raw.trim().lowercase(Locale.ROOT)) {
            "red" -> "Khẩn cấp"
            "orange" -> "Ưu tiên cao"
            "yellow" -> "Cần theo dõi"
            "green" -> "Đã lưu"
            else -> "Chưa phân loại"
        }
    }

    fun statusColor(raw: String, colors: KeBenColors): Color {
        return when (raw.trim().lowercase(Locale.ROOT)) {
            "new" -> colors.statusInfo
            "accepted" -> colors.accentText
            "in_progress" -> colors.laneOrange
            "pending_verification" -> colors.laneYellow
            "closed" -> colors.laneGreen
            else -> colors.textSecondary
        }
    }

    fun statusLabel(raw: String): String {
        return when (raw.trim().lowercase(Locale.ROOT)) {
            "new" -> "Mới gửi"
            "accepted" -> "Đã tiếp nhận"
            "in_progress" -> "Đang xử lý"
            "pending_verification" -> "Chờ xác minh"
            "closed" -> "Đã đóng"
            else -> raw
        }
    }

    fun moodColor(level: Int, colors: KeBenColors): Color {
        return when (level) {
            1 -> colors.laneRed
            2 -> colors.laneOrange
            3 -> colors.laneYellow
            4 -> colors.statusInfo
            5 -> colors.laneGreen
            else -> colors.textSecondary
        }
    }

    fun moodLabel(level: Int): String {
        return when (level) {
            1 -> "Rất tệ"
            2 -> "Không vui"
            3 -> "Bình thường"
            4 -> "Khá ổn"
            5 -> "Vui vẻ"
            else -> "Chưa chọn"
        }
    }

    fun moodShortLabel(level: Int): String {
        return when (level) {
            1 -> "Rất tệ"
            2 -> "Buồn"
            3 -> "Ổn"
            4 -> "Khá ổn"
            5 -> "Vui"
            else -> ""
        }
    }
}

private const val boldTextWeightAdjustmentThreshold = 300
private const val highContrastThreshold = 0.5f

@RequiresApi(Build.VERSION_CODES.S)
private object BoldTextObserverApi31 {
    fun isEnabled(configuration: Configuration): Boolean {
        val adjustment = configuration.fontWeightAdjustment
        return adjustment != Configuration.FONT_WEIGHT_ADJUSTMENT_UNDEFINED &&
            adjustment >= boldTextWeightAdjustmentThreshold
    }
}

@RequiresApi(Build.VERSION_CODES.UPSIDE_DOWN_CAKE)
private object HighContrastObserverApi34 {
    fun currentValue(context: Context): Boolean {
        val uiModeManager = context.getSystemService(UiModeManager::class.java) ?: return false
        return uiModeManager.contrast >= highContrastThreshold
    }

    fun register(context: Context, onChanged: (Boolean) -> Unit): () -> Unit {
        val uiModeManager = context.getSystemService(UiModeManager::class.java) ?: return {}
        val listener = UiModeManager.ContrastChangeListener { contrast ->
            onChanged(contrast >= highContrastThreshold)
        }
        uiModeManager.addContrastChangeListener(context.mainExecutor, listener)
        onChanged(uiModeManager.contrast >= highContrastThreshold)
        return {
            uiModeManager.removeContrastChangeListener(listener)
        }
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private object DurationScaleObserverApi33 {
    fun register(onChanged: (Boolean) -> Unit): () -> Unit {
        val listener = ValueAnimator.DurationScaleChangeListener { scale ->
            onChanged(scale <= 0f)
        }
        ValueAnimator.registerDurationScaleChangeListener(listener)
        return {
            ValueAnimator.unregisterDurationScaleChangeListener(listener)
        }
    }
}

@Composable
private fun isBoldTextEnabled(): Boolean {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S) {
        return false
    }
    return BoldTextObserverApi31.isEnabled(LocalConfiguration.current)
}

@Composable
private fun rememberHighContrast(): Boolean {
    if (LocalInspectionMode.current || Build.VERSION.SDK_INT < Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
        return false
    }
    val context = LocalContext.current
    var highContrast by remember(context) {
        mutableStateOf(HighContrastObserverApi34.currentValue(context))
    }

    DisposableEffect(context) {
        val unregister = HighContrastObserverApi34.register(context) { enabled ->
            highContrast = enabled
        }
        onDispose(unregister)
    }

    return highContrast
}

@Composable
private fun rememberReduceMotion(): Boolean {
    if (LocalInspectionMode.current) {
        return false
    }
    val lifecycleOwner = LocalLifecycleOwner.current
    var reduceMotion by remember {
        mutableStateOf(!ValueAnimator.areAnimatorsEnabled())
    }

    DisposableEffect(lifecycleOwner) {
        val lifecycleObserver = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                reduceMotion = !ValueAnimator.areAnimatorsEnabled()
            }
        }
        lifecycleOwner.lifecycle.addObserver(lifecycleObserver)

        val unregisterDurationScale = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            DurationScaleObserverApi33.register { reduced ->
                reduceMotion = reduced
            }
        } else {
            null
        }

        reduceMotion = !ValueAnimator.areAnimatorsEnabled()

        onDispose {
            lifecycleOwner.lifecycle.removeObserver(lifecycleObserver)
            unregisterDurationScale?.invoke()
        }
    }

    return reduceMotion
}

private fun createMaterialColorScheme(
    colors: KeBenColors,
    darkTheme: Boolean,
): ColorScheme {
    val primaryContainer = colors.accent.copy(alpha = if (darkTheme) 0.22f else 0.12f)
    return if (darkTheme) {
        darkColorScheme(
            primary = colors.prominentAccentFill,
            onPrimary = colors.onProminent,
            primaryContainer = primaryContainer,
            onPrimaryContainer = colors.accentText,
            secondary = colors.accentText,
            onSecondary = Color(0xFF061B2E),
            secondaryContainer = colors.pillTrackBackground,
            onSecondaryContainer = colors.textPrimary,
            tertiary = colors.statusInfo,
            onTertiary = Color(0xFF061B2E),
            background = colors.surfaceBackground,
            onBackground = colors.textPrimary,
            surface = colors.cardBackground,
            onSurface = colors.textPrimary,
            surfaceVariant = colors.inputBackground,
            onSurfaceVariant = colors.textSecondary,
            surfaceTint = Color.Transparent,
            surfaceContainerLowest = colors.canvasBackground,
            surfaceContainerLow = colors.surfaceBackground,
            surfaceContainer = colors.cardBackground,
            surfaceContainerHigh = colors.cardBackground,
            surfaceContainerHighest = colors.inputBackground,
            outline = colors.inputStroke,
            outlineVariant = colors.cardStroke,
            error = colors.laneRed,
            onError = Color(0xFF2B0709),
            errorContainer = colors.urgentSurfaceBackground,
            onErrorContainer = colors.laneRed,
            scrim = Color.Black.copy(alpha = 0.56f),
        )
    } else {
        lightColorScheme(
            primary = colors.prominentAccentFill,
            onPrimary = colors.onProminent,
            primaryContainer = primaryContainer,
            onPrimaryContainer = colors.accentText,
            secondary = colors.accent,
            onSecondary = colors.onProminent,
            secondaryContainer = colors.pillTrackBackground,
            onSecondaryContainer = colors.textPrimary,
            tertiary = colors.statusInfo,
            onTertiary = colors.onProminent,
            background = colors.surfaceBackground,
            onBackground = colors.textPrimary,
            surface = colors.cardBackground,
            onSurface = colors.textPrimary,
            surfaceVariant = colors.inputBackground,
            onSurfaceVariant = colors.textSecondary,
            surfaceTint = Color.Transparent,
            surfaceContainerLowest = colors.canvasBackground,
            surfaceContainerLow = colors.surfaceBackground,
            surfaceContainer = colors.cardBackground,
            surfaceContainerHigh = colors.cardBackground,
            surfaceContainerHighest = colors.inputBackground,
            outline = colors.inputStroke,
            outlineVariant = colors.cardStroke,
            error = colors.laneRed,
            onError = colors.onProminent,
            errorContainer = colors.urgentSurfaceBackground,
            onErrorContainer = colors.laneRed,
            scrim = Color.Black.copy(alpha = 0.36f),
        )
    }
}

@Composable
fun KeBenTheme(
    appearance: AppAppearance = AppAppearance.SYSTEM,
    elevated: Boolean = false,
    content: @Composable () -> Unit,
) {
    val systemDark = isSystemInDarkTheme()
    val isDark = when (appearance) {
        AppAppearance.SYSTEM -> systemDark
        AppAppearance.LIGHT -> false
        AppAppearance.DARK -> true
    }
    val isHighContrast = rememberHighContrast()
    val reduceMotion = rememberReduceMotion()
    val boldTextEnabled = isBoldTextEnabled()

    val colors = keBenColors(
        darkTheme = isDark,
        highContrast = isHighContrast,
        elevated = elevated,
    )
    val typography = remember(boldTextEnabled) {
        if (boldTextEnabled) {
            createKeBenTypography(boldTextEnabled = true)
        } else {
            defaultKeBenTypography
        }
    }
    val materialTypography = remember(typography) {
        if (typography === defaultKeBenTypography) {
            AppTypography
        } else {
            createMaterialTypography(tokens = typography)
        }
    }
    val materialColorScheme = remember(colors, isDark) {
        createMaterialColorScheme(colors = colors, darkTheme = isDark)
    }

    MaterialTheme(
        colorScheme = materialColorScheme,
        typography = materialTypography,
    ) {
        CompositionLocalProvider(
            LocalKeBenColors provides colors,
            LocalKeBenTypography provides typography,
            LocalReduceMotion provides reduceMotion,
            LocalIsDarkTheme provides isDark,
            LocalIsHighContrast provides isHighContrast,
            LocalContentColor provides colors.textPrimary,
            content = content,
        )
    }
}
