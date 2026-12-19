package com.keben.app.features.cases

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import com.keben.app.R
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseTextFormat
import java.util.Locale

private const val CLOSE_NOTE_MAX_SCALARS: Int = 500
private const val CLOSE_NOTE_COUNTER_THRESHOLD: Int = 60
private const val REOPEN_NOTE_MAX_SCALARS: Int = 4000
private const val REOPEN_NOTE_COUNTER_THRESHOLD: Int = 400
private const val DELETE_CODE_MAX_SCALARS: Int = 64
private const val ACCESSIBILITY_FONT_SCALE_THRESHOLD: Float = 1.35f

@Composable
fun CloseCaseSheet(
    caseItem: CaseItem,
    isSubmitting: Boolean,
    errorMessage: String?,
    onConfirm: (String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnConfirm by rememberUpdatedState(onConfirm)

    var closeNote by remember(caseItem.id) { mutableStateOf("") }
    var dismissedError by remember(errorMessage) { mutableStateOf(false) }

    LaunchedEffect(isSubmitting) {
        if (isSubmitting) {
            dismissedError = false
        }
    }

    val trimmedCaseCode = caseItem.caseCode.trim()
    val explanationText = "Sau khi đóng${if (trimmedCaseCode.isEmpty()) "" else " $trimmedCaseCode"}, bạn vẫn xem lại được nhưng không nhắn thêm được."
    val remainingScalars = (CLOSE_NOTE_MAX_SCALARS - CaseTextFormat.unicodeScalarCount(closeNote))
        .coerceAtLeast(0)
    val visibleErrorMessage = errorMessage?.takeIf { text -> text.isNotBlank() && !dismissedError }

    CaseActionModalScaffold(
        title = "Đóng hồ sơ?",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        modifier = modifier,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang đóng…" else "Đóng hồ sơ",
                onClick = {
                    if (!isSubmitting) {
                        focusManager.clearFocus()
                        dismissedError = false
                        AppHaptics.mediumImpact(view)
                        currentOnConfirm(closeNote.trim())
                    }
                },
                enabled = !isSubmitting,
                loading = isSubmitting,
                isDestructive = false,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_check_circle),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        },
    ) {
        val colors = KeBenTheme.colors
        val typography = KeBenTheme.typography

        Text(
            text = explanationText,
            style = typography.detail,
            color = colors.textSecondary,
        )

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = "Ghi chú (tùy chọn)",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )

            AppInputField(
                value = closeNote,
                onValueChange = { rawValue ->
                    dismissedError = true
                    closeNote = CaseTextFormat.truncateUnicodeScalars(rawValue, CLOSE_NOTE_MAX_SCALARS)
                },
                placeholder = "Ví dụ: Sự việc đã ổn",
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics {
                        contentDescription = "Ghi chú (tùy chọn)"
                    },
                singleLine = false,
                minLines = 2,
                maxLines = 5,
                enabled = !isSubmitting,
            )

            if (remainingScalars <= CLOSE_NOTE_COUNTER_THRESHOLD) {
                Text(
                    text = "Còn $remainingScalars ký tự",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Polite
                    },
                )
            }
        }

        if (visibleErrorMessage != null) {
            NoticeBanner(
                message = visibleErrorMessage,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                onDismiss = { dismissedError = true },
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }
    }
}

@Composable
fun ReopenCaseSheet(
    caseItem: CaseItem,
    isSubmitting: Boolean,
    errorMessage: String?,
    onConfirm: (String, Boolean) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnConfirm by rememberUpdatedState(onConfirm)

    var reopenNote by remember(caseItem.id) { mutableStateOf("") }
    var imminentDanger by remember(caseItem.id) { mutableStateOf(false) }
    var dismissedError by remember(errorMessage) { mutableStateOf(false) }

    LaunchedEffect(isSubmitting) {
        if (isSubmitting) {
            dismissedError = false
        }
    }

    val trimmedCaseCode = caseItem.caseCode.trim()
    val explanationText = "Mở lại${if (trimmedCaseCode.isEmpty()) "" else " $trimmedCaseCode"} để tiếp tục trao đổi và gửi thêm bằng chứng."
    val remainingScalars = (REOPEN_NOTE_MAX_SCALARS - CaseTextFormat.unicodeScalarCount(reopenNote))
        .coerceAtLeast(0)
    val visibleErrorMessage = errorMessage?.takeIf { text -> text.isNotBlank() && !dismissedError }

    CaseActionModalScaffold(
        title = "Chuyện vẫn tiếp diễn?",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        modifier = modifier,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang mở lại…" else "Mở lại hồ sơ",
                onClick = {
                    if (!isSubmitting) {
                        focusManager.clearFocus()
                        dismissedError = false
                        AppHaptics.mediumImpact(view)
                        currentOnConfirm(reopenNote.trim(), imminentDanger)
                    }
                },
                enabled = !isSubmitting,
                loading = isSubmitting,
                isDestructive = imminentDanger,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        },
    ) {
        val colors = KeBenTheme.colors
        val typography = KeBenTheme.typography

        Text(
            text = explanationText,
            style = typography.detail,
            color = colors.textSecondary,
        )

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .clip(RoundedCornerShape(AppLayout.innerCornerRadius))
                .toggleable(
                    value = imminentDanger,
                    enabled = !isSubmitting,
                    role = Role.Switch,
                    onValueChange = { checked ->
                        imminentDanger = checked
                        dismissedError = true
                        AppHaptics.selection(view)
                    },
                )
                .padding(vertical = 4.dp)
                .semantics(mergeDescendants = true) {
                    stateDescription = if (imminentDanger) {
                        "Đang bật ưu tiên khẩn cấp"
                    } else {
                        "Đang tắt"
                    }
                },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = "Đang gặp nguy hiểm lúc này?",
                    style = typography.bodyMedium,
                    color = colors.textPrimary,
                )
                Text(
                    text = "Chuyển lên mức Khẩn cấp",
                    style = typography.caption,
                    color = colors.textSecondary,
                )
            }

            Switch(
                checked = imminentDanger,
                onCheckedChange = null,
                enabled = !isSubmitting,
                colors = SwitchDefaults.colors(
                    checkedThumbColor = colors.onProminent,
                    checkedTrackColor = colors.laneRed,
                    checkedBorderColor = colors.laneRed,
                    uncheckedThumbColor = colors.textSecondary,
                    uncheckedTrackColor = colors.pillTrackBackground,
                    uncheckedBorderColor = colors.inputStroke,
                    disabledCheckedThumbColor = colors.onProminent.copy(alpha = 0.72f),
                    disabledCheckedTrackColor = colors.laneRed.copy(alpha = 0.42f),
                    disabledCheckedBorderColor = colors.laneRed.copy(alpha = 0.42f),
                    disabledUncheckedThumbColor = colors.textTertiary,
                    disabledUncheckedTrackColor = colors.pillTrackBackground.copy(alpha = 0.50f),
                    disabledUncheckedBorderColor = colors.cardStroke,
                ),
            )
        }

        HorizontalDivider(color = colors.cardStroke)

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = "Chuyện gì đang xảy ra? (tùy chọn)",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )

            AppInputField(
                value = reopenNote,
                onValueChange = { rawValue ->
                    dismissedError = true
                    reopenNote = CaseTextFormat.truncateUnicodeScalars(rawValue, REOPEN_NOTE_MAX_SCALARS)
                },
                placeholder = "Mô tả ngắn…",
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics {
                        contentDescription = "Chuyện gì đang xảy ra? (tùy chọn)"
                    },
                singleLine = false,
                minLines = 3,
                maxLines = 6,
                enabled = !isSubmitting,
            )

            if (remainingScalars <= REOPEN_NOTE_COUNTER_THRESHOLD) {
                Text(
                    text = "Còn $remainingScalars ký tự",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Polite
                    },
                )
            }
        }

        if (visibleErrorMessage != null) {
            NoticeBanner(
                message = visibleErrorMessage,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                onDismiss = { dismissedError = true },
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }
    }
}

@Composable
fun DeleteCaseSheet(
    caseItem: CaseItem,
    isSubmitting: Boolean,
    errorMessage: String?,
    onConfirm: (String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnConfirm by rememberUpdatedState(onConfirm)

    var typedCaseCode by remember(caseItem.id) { mutableStateOf("") }
    var dismissedError by remember(errorMessage) { mutableStateOf(false) }

    LaunchedEffect(isSubmitting) {
        if (isSubmitting) {
            dismissedError = false
        }
    }

    val expectedCode = caseItem.caseCode.trim()
    val trimmedTypedCode = typedCaseCode.trim()
    val isCodeMatched = expectedCode.isNotEmpty() &&
        trimmedTypedCode.uppercase(Locale.ROOT) == expectedCode.uppercase(Locale.ROOT)
    val visibleErrorMessage = errorMessage?.takeIf { text -> text.isNotBlank() && !dismissedError }

    fun submitDeleteIfMatched() {
        if (!isCodeMatched || isSubmitting) {
            return
        }
        focusManager.clearFocus()
        dismissedError = false
        AppHaptics.warning(view)
        currentOnConfirm(trimmedTypedCode)
    }

    CaseActionModalScaffold(
        title = "Xóa hồ sơ?",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        modifier = modifier,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang xóa…" else "Xóa vĩnh viễn",
                onClick = { submitDeleteIfMatched() },
                enabled = isCodeMatched && !isSubmitting,
                loading = isSubmitting,
                isDestructive = true,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_trash),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        },
    ) {
        val colors = KeBenTheme.colors
        val typography = KeBenTheme.typography
        val isAccessibilityFontScale =
            LocalDensity.current.fontScale >= ACCESSIBILITY_FONT_SCALE_THRESHOLD

        Text(
            text = "Xóa vĩnh viễn hồ sơ, tin nhắn và bằng chứng. Không thể khôi phục.",
            style = typography.detail,
            color = colors.textSecondary,
        )

        HorizontalDivider(color = colors.cardStroke)

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            val promptLabel: @Composable () -> Unit = {
                Text(
                    text = "Nhập lại mã",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
            }
            val codeLabel: @Composable () -> Unit = {
                Text(
                    text = expectedCode,
                    style = typography.bodySemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                    modifier = Modifier.semantics {
                        contentDescription = "Mã hồ sơ $expectedCode"
                    },
                )
            }

            if (isAccessibilityFontScale) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    promptLabel()
                    codeLabel()
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    promptLabel()
                    codeLabel()
                }
            }

            AppInputField(
                value = typedCaseCode,
                onValueChange = { rawValue ->
                    dismissedError = true
                    typedCaseCode = CaseTextFormat.truncateUnicodeScalars(rawValue, DELETE_CODE_MAX_SCALARS)
                },
                placeholder = expectedCode,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics {
                        contentDescription = "Nhập lại mã $expectedCode"
                    },
                singleLine = true,
                enabled = !isSubmitting,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Characters,
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Done,
                ),
                keyboardActions = KeyboardActions(
                    onDone = { submitDeleteIfMatched() },
                ),
            )

            if (isCodeMatched) {
                Row(
                    modifier = Modifier.semantics(mergeDescendants = true) {
                        liveRegion = LiveRegionMode.Polite
                    },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_check_circle),
                        contentDescription = null,
                        tint = colors.laneGreen,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = "Mã khớp",
                        style = typography.captionSemibold,
                        color = colors.laneGreen,
                    )
                }
            } else if (trimmedTypedCode.isNotEmpty()) {
                Text(
                    text = "Chưa khớp $expectedCode",
                    style = typography.caption,
                    color = colors.textSecondary,
                    modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Polite
                    },
                )
            }
        }

        if (visibleErrorMessage != null) {
            NoticeBanner(
                message = visibleErrorMessage,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                onDismiss = { dismissedError = true },
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CaseActionModalScaffold(
    title: String,
    isSubmitting: Boolean,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    bottomBar: @Composable () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val currentIsSubmittingState = rememberUpdatedState(isSubmitting)
    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !currentIsSubmittingState.value
        },
    )

    ModalBottomSheet(
        onDismissRequest = {
            if (!isSubmitting) {
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isSubmitting,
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
            shouldDismissOnBackPress = !isSubmitting,
            shouldDismissOnClickOutside = !isSubmitting,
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
                    )
                    .imePadding(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = {
                            if (!isSubmitting) {
                                currentOnDismiss()
                            }
                        },
                        enabled = !isSubmitting,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Hủy",
                            tint = if (isSubmitting) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                    Text(
                        text = title,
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

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .verticalScroll(rememberScrollState())
                        .padding(
                            horizontal = AppLayout.pageHorizontal,
                            vertical = 16.dp,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(16.dp),
                        content = content,
                    )
                }

                HorizontalDivider(color = colors.cardStroke)

                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(colors.canvasBackground)
                        .padding(
                            start = AppLayout.pageHorizontal,
                            top = 12.dp,
                            end = AppLayout.pageHorizontal,
                            bottom = 14.dp,
                        ),
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth(),
                    ) {
                        bottomBar()
                    }
                }
            }
        }
    }
}
