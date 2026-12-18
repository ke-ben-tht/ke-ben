package com.keben.app.features.report

import androidx.annotation.DrawableRes
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.keben.app.R
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.HotlineFallbackDialog
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ReactionShield
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.ReadingWidthBox
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.launchHotlineDial
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseItem
import com.keben.app.core.security.PrivateClipboard

private const val RED_LANE_HOTLINE_NUMBER = "111"

private data class SafetyChecklistStep(
    @param:DrawableRes val iconRes: Int,
    val title: String,
    val detail: String,
)

@Composable
fun RedLaneInterventionView(
    createdCase: CaseItem,
    attachmentFailureMessage: String?,
    isSensitiveUnder18: Boolean,
    onOpenCase: (CaseItem) -> Unit,
    modifier: Modifier = Modifier,
    isSilentVibrate: Boolean = false,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val view = LocalView.current
    val currentOnOpenCase by rememberUpdatedState(onOpenCase)

    var showsDialFallbackDialog by remember { mutableStateOf(false) }
    val confirmationFocusRequester = remember { FocusRequester() }

    val includeSensitiveChecklist = isSensitiveUnder18 ||
        createdCase.category == CaseCategory.SENSITIVE_MEDIA

    val checklistSteps = remember(includeSensitiveChecklist) {
        buildList {
            add(
                SafetyChecklistStep(
                    iconRes = R.drawable.ic_keben_shield,
                    title = "Tìm nơi an toàn",
                    detail = "Đến phòng y tế, giáo vụ hoặc nơi có người lớn tin cậy.",
                ),
            )
            add(
                SafetyChecklistStep(
                    iconRes = R.drawable.ic_keben_phone,
                    title = "Gọi người tin cậy",
                    detail = "Nhắn hoặc gọi người thân, thầy cô để có người ở bên.",
                ),
            )
            if (includeSensitiveChecklist) {
                add(
                    SafetyChecklistStep(
                        iconRes = R.drawable.ic_keben_hand_stop,
                        title = "Không chuyển tiếp tệp nhạy cảm",
                        detail = "Chỉ dùng mô tả và mã xác thực khi báo cáo.",
                    ),
                )
            }
        }
    }

    LaunchedEffect(createdCase.id) {
        runCatching {
            confirmationFocusRequester.requestFocus()
        }
    }

    ReadingWidthBox(
        modifier = modifier.verticalScroll(rememberScrollState()),
        maxWidth = AppLayout.readingMaxWidth,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = AppLayout.pageHorizontal, vertical = 20.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                ReactionShield(
                    kind = ReactionShieldKind.Breathe,
                    size = 60.dp,
                )

                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = "Đã có người nhận được",
                        style = typography.title3,
                        color = colors.textPrimary,
                        modifier = Modifier
                            .focusRequester(confirmationFocusRequester)
                            .focusable()
                            .semantics {
                                heading()
                                liveRegion = LiveRegionMode.Assertive
                            },
                    )
                    Text(
                        text = "Hít thở chậm lại nhé.",
                        style = typography.detail,
                        color = colors.textSecondary,
                    )
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "Mã hồ sơ ${createdCase.caseCode}",
                    style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                )
                Text(
                    text = "Đã báo tư vấn viên trực.",
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }

            val cleanAttachmentFailure = attachmentFailureMessage?.trim().orEmpty()
            if (cleanAttachmentFailure.isNotEmpty()) {
                NoticeBanner(
                    message = "Chưa gửi được tệp ($cleanAttachmentFailure). Có thể bổ sung trong hồ sơ.",
                    tint = colors.statusWarning,
                    iconRes = R.drawable.ic_keben_warning,
                    modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Polite
                    },
                )
            }

            ProminentCapsuleButton(
                text = "Gọi 111",
                onClick = {
                    if (!isSilentVibrate) {
                        AppHaptics.mediumImpact(view)
                    }
                    if (!launchHotlineDial(context = context, hotline = RED_LANE_HOTLINE_NUMBER)) {
                        showsDialFallbackDialog = true
                    }
                },
                isDestructive = true,
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 54.dp)
                    .semantics {
                        contentDescription =
                            "Gọi Tổng đài 111 miễn phí 24/7"
                    },
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_phone),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            SecondaryCapsuleButton(
                text = "Nhắn tư vấn viên",
                onClick = {
                    if (!isSilentVibrate) {
                        AppHaptics.mediumImpact(view)
                    }
                    currentOnOpenCase(createdCase)
                },
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = AppLayout.primaryButtonMinHeight),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_chat_alert),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            HorizontalDivider(color = colors.cardStroke)

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Text(
                    text = "Làm ngay lúc này",
                    style = typography.action,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics { heading() },
                )

                checklistSteps.forEach { step ->
                    SafetyChecklistRow(step = step)
                }
            }
        }
    }

    if (showsDialFallbackDialog) {
        HotlineFallbackDialog(
            hotline = RED_LANE_HOTLINE_NUMBER,
            onCopy = { number ->
                PrivateClipboard.copy(context = context, text = number)
                if (!isSilentVibrate) {
                    AppHaptics.success(view)
                }
            },
            onDismiss = { showsDialFallbackDialog = false },
        )
    }
}

@Composable
private fun SafetyChecklistRow(
    step: SafetyChecklistStep,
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
        IconBadge(
            iconRes = step.iconRes,
            tint = colors.laneRed,
            size = 34.dp,
            circular = true,
        )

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
