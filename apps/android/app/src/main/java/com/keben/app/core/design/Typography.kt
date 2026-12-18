package com.keben.app.core.design

import androidx.compose.material3.Typography
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp
import com.keben.app.R

val GoogleSansFontFamily: FontFamily = FontFamily(
    Font(resId = R.font.google_sans_regular, weight = FontWeight.Normal),
    Font(resId = R.font.google_sans_medium, weight = FontWeight.Medium),
    Font(resId = R.font.google_sans_semibold, weight = FontWeight.SemiBold),
    Font(resId = R.font.google_sans_bold, weight = FontWeight.Bold),
)

@Immutable
data class KeBenTypography(
    val largeTitle: TextStyle,
    val title: TextStyle,
    val title2: TextStyle,
    val title3: TextStyle,
    val body: TextStyle,
    val bodyMedium: TextStyle,
    val bodySemibold: TextStyle,
    val action: TextStyle,
    val callout: TextStyle,
    val subheadline: TextStyle,
    val detail: TextStyle,
    val detailMedium: TextStyle,
    val detailSemibold: TextStyle,
    val detailBold: TextStyle,
    val introHint: TextStyle,
    val caption: TextStyle,
    val captionMedium: TextStyle,
    val captionSemibold: TextStyle,
    val captionBold: TextStyle,
    val caption2: TextStyle,
    val caption2Medium: TextStyle,
    val caption2Semibold: TextStyle,
    val caption2Bold: TextStyle,
)

fun resolvedFontWeight(weight: FontWeight, boldTextEnabled: Boolean): FontWeight {
    if (!boldTextEnabled) {
        return weight
    }
    return when {
        weight.weight <= FontWeight.Normal.weight -> FontWeight.Medium
        weight.weight <= FontWeight.Medium.weight -> FontWeight.SemiBold
        else -> FontWeight.Bold
    }
}

fun resolveBoldTextWeight(weight: FontWeight, boldTextEnabled: Boolean): FontWeight {
    return resolvedFontWeight(weight = weight, boldTextEnabled = boldTextEnabled)
}

private fun googleSansStyle(
    fontSize: TextUnit,
    lineHeight: TextUnit,
    weight: FontWeight,
    boldTextEnabled: Boolean,
    letterSpacing: TextUnit = 0.sp,
): TextStyle {
    return TextStyle(
        fontFamily = GoogleSansFontFamily,
        fontWeight = resolvedFontWeight(weight, boldTextEnabled),
        fontSize = fontSize,
        lineHeight = lineHeight,
        letterSpacing = letterSpacing,
    )
}

fun createKeBenTypography(boldTextEnabled: Boolean = false): KeBenTypography {
    return KeBenTypography(
        largeTitle = googleSansStyle(
            fontSize = 34.sp,
            lineHeight = 42.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
            letterSpacing = (-0.4).sp,
        ),
        title = googleSansStyle(
            fontSize = 28.sp,
            lineHeight = 35.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
            letterSpacing = (-0.25).sp,
        ),
        title2 = googleSansStyle(
            fontSize = 22.sp,
            lineHeight = 29.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
            letterSpacing = (-0.15).sp,
        ),
        title3 = googleSansStyle(
            fontSize = 20.sp,
            lineHeight = 26.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
            letterSpacing = (-0.1).sp,
        ),
        body = googleSansStyle(
            fontSize = 17.sp,
            lineHeight = 24.sp,
            weight = FontWeight.Normal,
            boldTextEnabled = boldTextEnabled,
        ),
        bodyMedium = googleSansStyle(
            fontSize = 17.sp,
            lineHeight = 24.sp,
            weight = FontWeight.Medium,
            boldTextEnabled = boldTextEnabled,
        ),
        bodySemibold = googleSansStyle(
            fontSize = 17.sp,
            lineHeight = 24.sp,
            weight = FontWeight.SemiBold,
            boldTextEnabled = boldTextEnabled,
        ),
        action = googleSansStyle(
            fontSize = 17.sp,
            lineHeight = 22.sp,
            weight = FontWeight.SemiBold,
            boldTextEnabled = boldTextEnabled,
        ),
        callout = googleSansStyle(
            fontSize = 16.sp,
            lineHeight = 22.sp,
            weight = FontWeight.Normal,
            boldTextEnabled = boldTextEnabled,
        ),
        subheadline = googleSansStyle(
            fontSize = 15.sp,
            lineHeight = 21.sp,
            weight = FontWeight.Normal,
            boldTextEnabled = boldTextEnabled,
        ),
        detail = googleSansStyle(
            fontSize = 13.sp,
            lineHeight = 19.sp,
            weight = FontWeight.Normal,
            boldTextEnabled = boldTextEnabled,
        ),
        detailMedium = googleSansStyle(
            fontSize = 13.sp,
            lineHeight = 19.sp,
            weight = FontWeight.Medium,
            boldTextEnabled = boldTextEnabled,
        ),
        detailSemibold = googleSansStyle(
            fontSize = 13.sp,
            lineHeight = 19.sp,
            weight = FontWeight.SemiBold,
            boldTextEnabled = boldTextEnabled,
        ),
        detailBold = googleSansStyle(
            fontSize = 13.sp,
            lineHeight = 19.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
        ),
        introHint = googleSansStyle(
            fontSize = 13.sp,
            lineHeight = 19.sp,
            weight = FontWeight.Medium,
            boldTextEnabled = boldTextEnabled,
        ),
        caption = googleSansStyle(
            fontSize = 12.sp,
            lineHeight = 17.sp,
            weight = FontWeight.Normal,
            boldTextEnabled = boldTextEnabled,
        ),
        captionMedium = googleSansStyle(
            fontSize = 12.sp,
            lineHeight = 17.sp,
            weight = FontWeight.Medium,
            boldTextEnabled = boldTextEnabled,
        ),
        captionSemibold = googleSansStyle(
            fontSize = 12.sp,
            lineHeight = 17.sp,
            weight = FontWeight.SemiBold,
            boldTextEnabled = boldTextEnabled,
        ),
        captionBold = googleSansStyle(
            fontSize = 12.sp,
            lineHeight = 17.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
        ),
        caption2 = googleSansStyle(
            fontSize = 11.sp,
            lineHeight = 15.sp,
            weight = FontWeight.Normal,
            boldTextEnabled = boldTextEnabled,
        ),
        caption2Medium = googleSansStyle(
            fontSize = 11.sp,
            lineHeight = 15.sp,
            weight = FontWeight.Medium,
            boldTextEnabled = boldTextEnabled,
        ),
        caption2Semibold = googleSansStyle(
            fontSize = 11.sp,
            lineHeight = 15.sp,
            weight = FontWeight.SemiBold,
            boldTextEnabled = boldTextEnabled,
        ),
        caption2Bold = googleSansStyle(
            fontSize = 11.sp,
            lineHeight = 15.sp,
            weight = FontWeight.Bold,
            boldTextEnabled = boldTextEnabled,
        ),
    )
}

fun createMaterialTypography(tokens: KeBenTypography): Typography {
    return Typography(
        displayLarge = tokens.largeTitle,
        displayMedium = tokens.title,
        displaySmall = tokens.title2,
        headlineLarge = tokens.largeTitle,
        headlineMedium = tokens.title,
        headlineSmall = tokens.title2,
        titleLarge = tokens.title3,
        titleMedium = tokens.action,
        titleSmall = tokens.subheadline.copy(
            fontWeight = tokens.bodySemibold.fontWeight,
        ),
        bodyLarge = tokens.body,
        bodyMedium = tokens.subheadline,
        bodySmall = tokens.detail,
        labelLarge = tokens.action,
        labelMedium = tokens.captionSemibold,
        labelSmall = tokens.caption2Semibold,
    )
}

fun createMaterialTypography(boldTextEnabled: Boolean = false): Typography {
    return createMaterialTypography(tokens = createKeBenTypography(boldTextEnabled))
}

internal val defaultKeBenTypography: KeBenTypography = createKeBenTypography(boldTextEnabled = false)

val AppTypography: Typography = createMaterialTypography(tokens = defaultKeBenTypography)

val LocalKeBenTypography: ProvidableCompositionLocal<KeBenTypography> = staticCompositionLocalOf {
    defaultKeBenTypography
}
