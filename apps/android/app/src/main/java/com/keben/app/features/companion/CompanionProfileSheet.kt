package com.keben.app.features.companion

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ShieldFacePose
import com.keben.app.core.design.ShieldMarkPathCache
import com.keben.app.core.design.drawKeBenShieldMark
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.ApiError
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private const val MAX_AI_NICKNAME_SCALARS = 40
private const val AVATAR_MARK_SCALE = 0.78f
private const val AVATAR_STROKE_SCALE = 0.025f
private const val ONLINE_DOT_SCALE = 0.28f
private const val ONLINE_DOT_BORDER_SCALE = 0.20f

private enum class CompanionProfilePage {
    OVERVIEW,
    NICKNAME_EDITOR,
}

@Composable
internal fun CompanionAvatar(
    size: Dp,
    modifier: Modifier = Modifier,
    showsOnlineDot: Boolean = false,
    dotBorderColor: Color = KeBenTheme.colors.canvasBackground,
) {
    val colors = KeBenTheme.colors
    val pathCache = remember { ShieldMarkPathCache() }
    val dotSize = (size * ONLINE_DOT_SCALE).coerceAtLeast(9.dp)
    val dotBorderWidth = (dotSize * ONLINE_DOT_BORDER_SCALE).coerceAtLeast(1.5.dp)

    Box(
        modifier = modifier
            .size(size)
            .clearAndSetSemantics { hideFromAccessibility() },
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(size)
                .clip(CircleShape)
                .background(colors.accentText.copy(alpha = 0.09f), CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Canvas(modifier = Modifier.size(size * AVATAR_MARK_SCALE)) {
                drawKeBenShieldMark(
                    pose = ShieldFacePose.Neutral,
                    color = colors.accentText,
                    strokeScale = AVATAR_STROKE_SCALE,
                    cache = pathCache,
                )
            }
        }
        if (showsOnlineDot) {
            Box(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .size(dotSize)
                    .clip(CircleShape)
                    .background(colors.laneGreen, CircleShape)
                    .border(width = dotBorderWidth, color = dotBorderColor, shape = CircleShape),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CompanionProfileSheet(
    appState: AppState,
    onStartNewSession: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    isSending: Boolean = false,
    hasConversation: Boolean = true,
) {
    val session by appState.session.collectAsStateWithLifecycle()
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val coroutineScope = rememberCoroutineScope()
    val reduceMotion = LocalReduceMotion.current

    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val currentOnStartNewSession by rememberUpdatedState(onStartNewSession)

    var currentPage by remember { mutableStateOf(CompanionProfilePage.OVERVIEW) }
    var confirmsNewSession by remember { mutableStateOf(false) }
    var showsDiscardNicknameConfirm by remember { mutableStateOf(false) }
    var nicknameDraft by remember(session?.userId) {
        mutableStateOf(session?.prefs?.aiNickname.orEmpty())
    }
    var isSavingNickname by remember { mutableStateOf(false) }
    var nicknameError by remember { mutableStateOf<String?>(null) }

    val defaultName = remember { UserPreferences().effectiveAiNickname }
    val storedNickname = session?.prefs?.aiNickname.orEmpty()
    val nickname = session?.prefs?.effectiveAiNickname ?: defaultName
    val canStartNewSession = !isSending && hasConversation
    val hasUnsavedNicknameChanges = currentPage == CompanionProfilePage.NICKNAME_EDITOR &&
        session != null &&
        nicknameDraft.trim() != storedNickname
    val isBusy = isSavingNickname
    val preventsSheetDismiss = isBusy || hasUnsavedNicknameChanges
    val isBusyState = rememberUpdatedState(isBusy)
    val hasUnsavedNicknameChangesState = rememberUpdatedState(hasUnsavedNicknameChanges)

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )

    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            if (targetValue == SheetValue.Hidden) {
                when {
                    isBusyState.value -> false
                    hasUnsavedNicknameChangesState.value -> {
                        focusManager.clearFocus()
                        keyboardController?.hide()
                        showsDiscardNicknameConfirm = true
                        false
                    }
                    else -> true
                }
            } else {
                true
            }
        },
    )

    LaunchedEffect(session?.userId) {
        currentPage = CompanionProfilePage.OVERVIEW
        nicknameDraft = session?.prefs?.aiNickname.orEmpty()
        nicknameError = null
        confirmsNewSession = false
        showsDiscardNicknameConfirm = false
    }

    fun openNicknameEditor() {
        if (isSending) {
            return
        }
        nicknameDraft = session?.prefs?.aiNickname.orEmpty()
        nicknameError = null
        showsDiscardNicknameConfirm = false
        currentPage = CompanionProfilePage.NICKNAME_EDITOR
    }

    fun closeNicknameEditor() {
        if (isSavingNickname) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        nicknameDraft = session?.prefs?.aiNickname.orEmpty()
        nicknameError = null
        showsDiscardNicknameConfirm = false
        currentPage = CompanionProfilePage.OVERVIEW
    }

    fun requestCloseNicknameEditor() {
        if (isSavingNickname) {
            return
        }
        if (hasUnsavedNicknameChanges) {
            focusManager.clearFocus()
            keyboardController?.hide()
            showsDiscardNicknameConfirm = true
            return
        }
        closeNicknameEditor()
    }

    fun saveNickname() {
        val activeSession = session ?: return
        val cleanedNickname = nicknameDraft.trim()
        val scalarCount = CaseTextFormat.unicodeScalarCount(cleanedNickname)
        val savedNickname = activeSession.prefs.aiNickname.orEmpty()
        if (isSavingNickname || scalarCount > MAX_AI_NICKNAME_SCALARS || cleanedNickname == savedNickname) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        isSavingNickname = true
        nicknameError = null
        val expectedUserId = activeSession.userId

        coroutineScope.launch {
            try {
                appState.updatePreferences(UserPreferences(aiNickname = cleanedNickname))
                if (appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.success(view)
                    nicknameDraft = cleanedNickname
                    showsDiscardNicknameConfirm = false
                    currentPage = CompanionProfilePage.OVERVIEW
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                if (appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.error(view)
                    nicknameError = error.message
                }
            } catch (error: IOException) {
                if (appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.error(view)
                    nicknameError = appState.networkErrorMessage(error)
                }
            } catch (error: Exception) {
                if (appState.currentSession?.userId == expectedUserId) {
                    AppHaptics.error(view)
                    nicknameError = error.message?.takeIf { text -> text.isNotBlank() }
                        ?: "Đã có lỗi xảy ra. Vui lòng thử lại."
                }
            } finally {
                if (appState.currentSession?.userId == expectedUserId) {
                    isSavingNickname = false
                }
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = {
            if (
                currentPage == CompanionProfilePage.NICKNAME_EDITOR &&
                hasUnsavedNicknameChanges &&
                !isSavingNickname
            ) {
                focusManager.clearFocus()
                keyboardController?.hide()
                showsDiscardNicknameConfirm = true
            } else if (!preventsSheetDismiss) {
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isBusy,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isBusy,
            shouldDismissOnClickOutside = !isBusy,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        BackHandler(enabled = currentPage == CompanionProfilePage.NICKNAME_EDITOR) {
            requestCloseNicknameEditor()
        }

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    )
                    .imePadding(),
                contentAlignment = Alignment.TopCenter,
            ) {
                AnimatedContent(
                    targetState = currentPage,
                    transitionSpec = {
                        val spec = AppMotion.motionSpec(
                            spec = AppMotion.feedbackTween,
                            reduceMotion = reduceMotion,
                        )
                        fadeIn(animationSpec = spec) togetherWith fadeOut(animationSpec = spec)
                    },
                    label = "companionProfileSheetPage",
                    modifier = Modifier
                        .widthIn(max = AppLayout.sheetFormMaxWidth)
                        .fillMaxWidth(),
                ) { page ->
                    when (page) {
                        CompanionProfilePage.OVERVIEW -> CompanionProfileOverviewContent(
                            nickname = nickname,
                            isSending = isSending,
                            hasConversation = hasConversation,
                            canStartNewSession = canStartNewSession,
                            onEditNickname = ::openNicknameEditor,
                            onRequestNewSession = { confirmsNewSession = true },
                            onDismiss = {
                                if (!preventsSheetDismiss) {
                                    currentOnDismiss()
                                }
                            },
                        )

                        CompanionProfilePage.NICKNAME_EDITOR -> CompanionNicknameEditorContent(
                            nicknameDraft = nicknameDraft,
                            defaultName = defaultName,
                            storedNickname = storedNickname,
                            hasActiveSession = session != null,
                            isSaving = isSavingNickname,
                            reduceMotion = reduceMotion,
                            errorMessage = nicknameError,
                            onDraftChange = { updated ->
                                nicknameDraft = updated
                                nicknameError = null
                            },
                            onUseDefaultName = {
                                nicknameDraft = ""
                                nicknameError = null
                            },
                            onSave = ::saveNickname,
                            onBack = ::requestCloseNicknameEditor,
                        )
                    }
                }
            }

            if (showsDiscardNicknameConfirm) {
                DiscardCompanionNicknameConfirmDialog(
                    onDiscard = {
                        showsDiscardNicknameConfirm = false
                        closeNicknameEditor()
                    },
                    onContinueEditing = { showsDiscardNicknameConfirm = false },
                )
            }

            if (confirmsNewSession) {
                NewCompanionSessionConfirmDialog(
                    onConfirm = {
                        confirmsNewSession = false
                        currentOnStartNewSession()
                        currentOnDismiss()
                    },
                    onDismiss = { confirmsNewSession = false },
                )
            }
        }
    }
}

@Composable
private fun CompanionProfileOverviewContent(
    nickname: String,
    isSending: Boolean,
    hasConversation: Boolean,
    canStartNewSession: Boolean,
    onEditNickname: () -> Unit,
    onRequestNewSession: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = AppLayout.pageHorizontal)
            .padding(bottom = 28.dp),
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.End,
        ) {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(
                    minWidth = AppLayout.minTouchTarget,
                    minHeight = AppLayout.minTouchTarget,
                ),
            ) {
                Text(
                    text = "Xong",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 4.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CompanionAvatar(
                size = 80.dp,
                showsOnlineDot = true,
                dotBorderColor = colors.canvasBackground,
            )

            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = nickname,
                    style = typography.title2,
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.semantics { heading() },
                )
                Text(
                    text = "AI đồng hành · Tự xóa khi hết phiên",
                    style = typography.detail,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
            }
        }

        CompanionProfileSection(title = "Tùy chỉnh") {
            AppCard(
                modifier = Modifier
                    .fillMaxWidth()
                    .alpha(if (isSending) 0.55f else 1f)
                    .semantics {
                        role = Role.Button
                        if (isSending) {
                            disabled()
                        }
                    },
                padding = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
                onClick = if (isSending) null else onEditNickname,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    IconBadge(
                        iconRes = R.drawable.ic_keben_edit,
                        tint = colors.accentText,
                        size = 36.dp,
                        circular = false,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = "Đổi tên trong chat",
                            style = typography.body,
                            color = colors.textPrimary,
                        )
                        Text(
                            text = nickname,
                            style = typography.caption,
                            color = colors.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_chevron_right),
                        contentDescription = null,
                        tint = colors.textTertiary,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
        }

        CompanionProfileSection(title = "Phiên trò chuyện") {
            val resetTint = if (canStartNewSession) colors.statusCritical else colors.textSecondary
            val resetSubtitle = if (hasConversation) {
                "Xóa cuộc trò chuyện hiện tại và bản nháp"
            } else {
                "Chưa có tin nhắn nào trong phiên"
            }

            AppCard(
                modifier = Modifier
                    .fillMaxWidth()
                    .alpha(if (canStartNewSession) 1f else 0.55f)
                    .semantics {
                        role = Role.Button
                        if (!canStartNewSession) {
                            disabled()
                        }
                    },
                padding = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
                onClick = if (canStartNewSession) onRequestNewSession else null,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    IconBadge(
                        iconRes = R.drawable.ic_keben_refresh,
                        tint = resetTint,
                        size = 36.dp,
                        circular = false,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = "Bắt đầu phiên mới",
                            style = typography.body,
                            color = resetTint,
                        )
                        Text(
                            text = resetSubtitle,
                            style = typography.caption,
                            color = colors.textSecondary,
                        )
                    }
                }
            }
        }

        CompanionProfileSection(title = "Về trợ lý AI") {
            AppCard(
                modifier = Modifier.fillMaxWidth(),
                padding = PaddingValues(16.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Top,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    IconBadge(
                        iconRes = R.drawable.ic_keben_info,
                        tint = colors.statusInfo,
                        size = 36.dp,
                        circular = false,
                    )
                    Text(
                        text = "Mình là AI đồng hành, không thay thế chuyên gia. Hội thoại tự xóa khi hết phiên; nếu bạn đang gặp nguy hiểm, ứng dụng sẽ ưu tiên kết nối người lớn tin cậy hoặc gọi 111.",
                        style = typography.detail,
                        color = colors.textSecondary,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

@Composable
private fun CompanionNicknameEditorContent(
    nicknameDraft: String,
    defaultName: String,
    storedNickname: String,
    hasActiveSession: Boolean,
    isSaving: Boolean,
    reduceMotion: Boolean,
    errorMessage: String?,
    onDraftChange: (String) -> Unit,
    onUseDefaultName: () -> Unit,
    onSave: () -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val cleanedNickname = nicknameDraft.trim()
    val previewName = cleanedNickname.ifEmpty { defaultName }
    val characterCount = CaseTextFormat.unicodeScalarCount(cleanedNickname)
    val isTooLong = characterCount > MAX_AI_NICKNAME_SCALARS
    val canSave = hasActiveSession &&
        !isSaving &&
        !isTooLong &&
        cleanedNickname != storedNickname

    Column(
        modifier = modifier
            .fillMaxWidth()
            .pointerInput(Unit) {
                detectTapGestures(
                    onTap = {
                        focusManager.clearFocus()
                        keyboardController?.hide()
                    },
                )
            }
            .verticalScroll(rememberScrollState())
            .padding(horizontal = AppLayout.pageHorizontal)
            .padding(bottom = 28.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(
                onClick = onBack,
                enabled = !isSaving,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                    contentDescription = "Quay lại",
                    tint = if (isSaving) colors.textTertiary else colors.textPrimary,
                )
            }
            Text(
                text = "Đổi tên trong chat",
                style = typography.action,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                modifier = Modifier
                    .weight(1f)
                    .semantics { heading() },
            )
            Spacer(modifier = Modifier.width(AppLayout.minTouchTarget))
        }

        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CompanionAvatar(
                size = 72.dp,
                showsOnlineDot = true,
                dotBorderColor = colors.canvasBackground,
            )
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                AnimatedContent(
                    targetState = previewName,
                    transitionSpec = {
                        if (reduceMotion) {
                            EnterTransition.None togetherWith ExitTransition.None
                        } else {
                            fadeIn(animationSpec = AppMotion.feedbackTween) togetherWith
                                fadeOut(animationSpec = AppMotion.feedbackTween)
                        }
                    },
                    label = "companionNicknamePreview",
                ) { animatedName ->
                    Text(
                        text = animatedName,
                        style = typography.title2,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = "AI đồng hành",
                    style = typography.caption,
                    color = colors.textSecondary,
                )
            }
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            AppInputField(
                value = nicknameDraft,
                onValueChange = onDraftChange,
                placeholder = defaultName,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Tên trong chat" },
                singleLine = true,
                enabled = !isSaving,
                isError = isTooLong,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Words,
                    imeAction = ImeAction.Done,
                ),
                keyboardActions = KeyboardActions(
                    onDone = { onSave() },
                ),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_edit),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
                trailingIcon = {
                    if (nicknameDraft.isNotEmpty() && !isSaving) {
                        IconButton(
                            onClick = onUseDefaultName,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Xóa tên đang nhập",
                                tint = colors.textSecondary,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    } else {
                        Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    }
                },
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = if (isTooLong) {
                        "Tối đa 40 ký tự."
                    } else {
                        "Để trống để dùng mặc định."
                    },
                    style = typography.caption,
                    color = if (isTooLong) colors.statusCritical else colors.textSecondary,
                    modifier = Modifier.weight(1f),
                )
                Spacer(modifier = Modifier.width(8.dp))
                Text(
                    text = "$characterCount/$MAX_AI_NICKNAME_SCALARS",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = if (isTooLong) colors.statusCritical else colors.textSecondary,
                )
            }
        }

        if (!errorMessage.isNullOrBlank()) {
            NoticeBanner(
                message = errorMessage,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
            )
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ProminentCapsuleButton(
                text = if (isSaving) "Đang lưu…" else "Lưu tên",
                onClick = onSave,
                modifier = Modifier.fillMaxWidth(),
                enabled = canSave,
                loading = isSaving,
            )

            if (cleanedNickname.isNotEmpty()) {
                TextButton(
                    onClick = onUseDefaultName,
                    enabled = !isSaving,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Đặt lại mặc định",
                        style = typography.detailMedium,
                        color = colors.textSecondary,
                    )
                }
            } else {
                Spacer(modifier = Modifier.height(4.dp))
            }
        }
    }
}

@Composable
private fun CompanionProfileSection(
    title: String,
    content: @Composable () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = title,
            style = typography.captionSemibold,
            color = colors.textSecondary,
            modifier = Modifier
                .padding(horizontal = 4.dp)
                .semantics { heading() },
        )
        content()
    }
}

@Composable
private fun DiscardCompanionNicknameConfirmDialog(
    onDiscard: () -> Unit,
    onContinueEditing: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    AlertDialog(
        onDismissRequest = onContinueEditing,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Bỏ thay đổi tên?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Tên bạn vừa nhập chưa được lưu lại.",
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(
                onClick = onDiscard,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Bỏ thay đổi",
                    style = typography.action,
                    color = colors.statusCritical,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onContinueEditing,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Tiếp tục chỉnh sửa",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

@Composable
internal fun NewCompanionSessionConfirmDialog(
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Bắt đầu phiên mới?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Cuộc trò chuyện hiện tại và bản nháp sẽ được xóa.",
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(
                onClick = onConfirm,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Bắt đầu phiên mới",
                    style = typography.action,
                    color = colors.statusCritical,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Hủy",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}
