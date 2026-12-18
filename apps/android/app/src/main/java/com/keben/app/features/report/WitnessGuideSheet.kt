package com.keben.app.features.report

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import com.keben.app.R
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ReadingWidthBox
import com.keben.app.core.design.keBenColors

@Immutable
private data class WitnessGuideStep(
    val number: Int,
    val title: String,
    val detail: String,
)

private val witnessGuideSteps: List<WitnessGuideStep> = listOf(
    WitnessGuideStep(
        number = 1,
        title = "Ở cạnh bạn",
        detail = "Ngồi cạnh hoặc đi cùng.",
    ),
    WitnessGuideStep(
        number = 2,
        title = "Đến nơi an toàn",
        detail = "Vào lớp hoặc nơi có người lớn.",
    ),
    WitnessGuideStep(
        number = 3,
        title = "Lưu bằng chứng",
        detail = "Ghi giờ, nơi xảy ra hoặc chụp màn hình.",
    ),
    WitnessGuideStep(
        number = 4,
        title = "Báo người lớn",
        detail = "Nhờ thầy cô, không tự đối đầu.",
    ),
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WitnessGuideSheet(
    onStartReport: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val currentOnStartReport by rememberUpdatedState(onStartReport)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = { currentOnDismiss() },
        modifier = modifier,
        sheetState = sheetState,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(
                color = elevatedColors.textTertiary.copy(alpha = 0.4f),
            )
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { currentOnDismiss() },
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Đóng",
                            tint = colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }

                    Text(
                        text = "Cách giúp bạn",
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )

                    Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                }

                HorizontalDivider(color = colors.cardStroke)

                ReadingWidthBox(
                    modifier = Modifier
                        .weight(1f, fill = false)
                        .verticalScroll(rememberScrollState()),
                    maxWidth = AppLayout.readingMaxWidth,
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(
                                horizontal = AppLayout.pageHorizontal,
                                vertical = 20.dp,
                            ),
                        verticalArrangement = Arrangement.spacedBy(16.dp),
                    ) {
                        witnessGuideSteps.forEach { step ->
                            WitnessGuideStepRow(step = step)
                        }
                    }
                }

                HorizontalDivider(color = colors.cardStroke)

                ReadingWidthBox(maxWidth = AppLayout.readingMaxWidth) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(
                                start = AppLayout.pageHorizontal,
                                top = 12.dp,
                                end = AppLayout.pageHorizontal,
                                bottom = 14.dp,
                            ),
                    ) {
                        ProminentCapsuleButton(
                            text = "Báo hộ bạn",
                            onClick = { currentOnStartReport() },
                            modifier = Modifier.fillMaxWidth(),
                            leadingIcon = {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_shield),
                                    contentDescription = null,
                                    modifier = Modifier.size(18.dp),
                                )
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun WitnessGuideStepRow(
    step: WitnessGuideStep,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Box(
            modifier = Modifier
                .padding(top = 2.dp)
                .size(28.dp)
                .clip(CircleShape)
                .background(colors.accent.copy(alpha = 0.14f), CircleShape)
                .clearAndSetSemantics { hideFromAccessibility() },
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = step.number.toString(),
                style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                color = colors.accentText,
            )
        }

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = step.title,
                style = typography.bodySemibold,
                color = colors.textPrimary,
            )
            Text(
                text = step.detail,
                style = typography.detail,
                color = colors.textSecondary,
            )
        }
    }
}
