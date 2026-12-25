package com.keben.app.features.profile

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.provider.Settings
import android.view.View
import android.view.Window
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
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
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.DialogWindowProvider
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.QrCameraUnavailableNotice
import com.keben.app.core.design.DeviceCapabilities
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.features.friends.QrCodeGenerator
import com.keben.app.features.friends.QrScannerSheet
import java.text.BreakIterator
import java.util.Locale
import kotlin.math.max
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val COPY_FEEDBACK_DURATION_MILLIS: Long = 2_000L
private const val QR_RENDER_SIZE_PX: Int = 640
private const val QR_BOOSTED_BRIGHTNESS: Float = 0.85f
private const val SYSTEM_BRIGHTNESS_MAX_8BIT: Int = 255
private const val COMPACT_STACK_FONT_SCALE: Float = 1.3f
private val PROFILE_AVATAR_SIZE: Dp = 74.dp
private val QR_PREVIEW_SIZE: Dp = 204.dp
private val COMPACT_CODE_STACK_WIDTH: Dp = 340.dp

private data class ProfileAvatarPreset(
    val id: String,
    val label: String,
    @DrawableRes val image: Int? = null,
)

private val profileAvatarPresets = listOf(
    ProfileAvatarPreset("", "Mặc định"),
    ProfileAvatarPreset("cat", "Mèo", R.drawable.profile_avatar_cat),
    ProfileAvatarPreset("fox", "Cáo", R.drawable.profile_avatar_fox),
    ProfileAvatarPreset("panda", "Gấu trúc", R.drawable.profile_avatar_panda),
    ProfileAvatarPreset("sprout", "Mầm cây", R.drawable.profile_avatar_sprout),
    ProfileAvatarPreset("moon", "Mặt trăng", R.drawable.profile_avatar_moon),
    ProfileAvatarPreset("rainbow", "Cầu vồng", R.drawable.profile_avatar_rainbow),
)

private fun profileAvatarPreset(id: String?): ProfileAvatarPreset =
    profileAvatarPresets.firstOrNull { it.id == id } ?: profileAvatarPresets.first()

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProfileSheet(
    appState: AppState,
    onOpenFriendSearch: (autoOpenScanner: Boolean) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onOpenFriendSearchWithQuery: ((String) -> Unit)? = null,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val coroutineScope = rememberCoroutineScope()
    val reduceMotion = LocalReduceMotion.current

    val currentOnOpenFriendSearch by rememberUpdatedState(onOpenFriendSearch)
    val currentOnOpenFriendSearchWithQuery by rememberUpdatedState(onOpenFriendSearchWithQuery)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val supportsQrScanning = remember(context) {
        DeviceCapabilities.supportsQrScanning(context)
    }

    val session by appState.session.collectAsStateWithLifecycle()

    val cleanFriendCode = session?.friendCode
        ?.trim()
        ?.takeIf { code -> code.isNotEmpty() }
        ?.uppercase(Locale.ROOT)
    val isStudentAccount = session?.role == AppState.STUDENT_ROLE

    var showsQrCode by remember { mutableStateOf(false) }
    var showsQrScanner by remember { mutableStateOf(false) }
    var qrImage by remember { mutableStateOf<ImageBitmap?>(null) }
    var qrImageCode by remember { mutableStateOf("") }
    var qrRenderFailed by remember { mutableStateOf(false) }
    var qrRetryNonce by remember { mutableIntStateOf(0) }
    var copiedCode by remember { mutableStateOf(false) }
    var copyResetJob by remember { mutableStateOf<Job?>(null) }
    var isRefreshingCode by remember { mutableStateOf(false) }
    var refreshCodeError by remember { mutableStateOf<String?>(null) }
    var refreshCodeJob by remember { mutableStateOf<Job?>(null) }
    var hadSession by remember { mutableStateOf(session != null) }
    var avatarDraft by remember(session?.userId) { mutableStateOf<String?>(null) }
    var avatarSaving by remember(session?.userId) { mutableStateOf(false) }
    var avatarSaveFailed by remember(session?.userId) { mutableStateOf(false) }

    val shouldBoostBrightness = showsQrCode && cleanFriendCode != null && !showsQrScanner

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )

    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    fun refreshFriendCode() {
        if (isRefreshingCode) {
            return
        }
        refreshCodeJob?.cancel()
        refreshCodeJob = coroutineScope.launch {
            isRefreshingCode = true
            refreshCodeError = null
            try {
                appState.restoreSession()
                val updated = appState.currentSession
                val updatedCode = updated?.friendCode?.trim().orEmpty()
                if (updated?.role == AppState.STUDENT_ROLE && updatedCode.isEmpty()) {
                    refreshCodeError = "Không tải được mã. Kiểm tra mạng và thử lại."
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isRefreshingCode = false
                refreshCodeJob = null
            }
        }
    }

    fun copyFriendCode(friendCode: String) {
        PrivateClipboard.copy(context = context, text = friendCode)
        AppHaptics.success(view)
        copiedCode = true
        copyResetJob?.cancel()
        copyResetJob = coroutineScope.launch {
            delay(COPY_FEEDBACK_DURATION_MILLIS)
            copiedCode = false
            copyResetJob = null
        }
    }

    LaunchedEffect(session?.userId) {
        if (session != null) {
            hadSession = true
        } else if (hadSession) {
            showsQrScanner = false
            currentOnDismiss()
            return@LaunchedEffect
        }
        showsQrScanner = false
        refreshCodeError = null
        if (isStudentAccount && cleanFriendCode == null) {
            refreshFriendCode()
        }
    }

    LaunchedEffect(showsQrCode, cleanFriendCode, qrRetryNonce) {
        val friendCode = cleanFriendCode
        if (friendCode == null) {
            qrImage = null
            qrImageCode = ""
            qrRenderFailed = false
            return@LaunchedEffect
        }
        if (!showsQrCode) {
            if (qrImageCode != friendCode) {
                qrImage = null
                qrImageCode = ""
            }
            qrRenderFailed = false
            return@LaunchedEffect
        }
        if (qrImage != null && qrImageCode == friendCode) {
            qrRenderFailed = false
            return@LaunchedEffect
        }
        qrRenderFailed = false
        val payload = FriendCodeParser.encodeQrPayload(friendCode)
        val rendered = withContext(Dispatchers.Default) {
            QrCodeGenerator.generate(payload = payload, sizePx = QR_RENDER_SIZE_PX)
        }
        if (rendered != null) {
            qrImage = rendered
            qrImageCode = friendCode
            qrRenderFailed = false
        } else {
            qrImage = null
            qrImageCode = ""
            qrRenderFailed = true
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            copyResetJob?.cancel()
            copyResetJob = null
            refreshCodeJob?.cancel()
            refreshCodeJob = null
        }
    }

    ModalBottomSheet(
        onDismissRequest = { currentOnDismiss() },
        modifier = modifier,
        sheetState = sheetState,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = true,
            shouldDismissOnClickOutside = true,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)
        ProfileQrBrightnessEffect(shouldBoost = shouldBoostBrightness)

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
                    Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    Text(
                        text = "Hồ sơ",
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )
                    TextButton(
                        onClick = { currentOnDismiss() },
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
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = AppLayout.pageHorizontal)
                        .padding(top = 12.dp, bottom = AppLayout.pageBottom),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(18.dp),
                    ) {
                        val activeSession = session
                        if (activeSession != null) {
                            val savedAvatar = profileAvatarPreset(activeSession.prefs.avatarId)
                            val draft = avatarDraft
                            ProfileIdentityHeader(
                                session = activeSession,
                                avatar = profileAvatarPreset(draft ?: savedAvatar.id),
                                editingAvatar = draft != null,
                                avatarSaving = avatarSaving,
                                onToggleAvatar = {
                                    avatarSaveFailed = false
                                    avatarDraft = if (draft == null) savedAvatar.id else null
                                },
                            )
                            if (draft != null) {
                                ProfileAvatarPicker(
                                    displayName = activeSession.displayName,
                                    draft = draft,
                                    savedId = savedAvatar.id,
                                    saving = avatarSaving,
                                    saveFailed = avatarSaveFailed,
                                    onSelect = { id ->
                                        avatarDraft = id
                                        avatarSaveFailed = false
                                    },
                                    onSave = {
                                        if (!avatarSaving) {
                                            avatarSaving = true
                                            avatarSaveFailed = false
                                            coroutineScope.launch {
                                                try {
                                                    val updated = appState.updatePreferences(UserPreferences(avatarId = draft))
                                                    if (appState.currentSession?.token == activeSession.token &&
                                                        updated.id == activeSession.userId
                                                    ) {
                                                        avatarSaveFailed = updated.prefs?.avatarId.orEmpty() != draft
                                                        if (!avatarSaveFailed) avatarDraft = null
                                                    }
                                                } catch (cancellation: CancellationException) {
                                                    throw cancellation
                                                } catch (_: Exception) {
                                                    avatarSaveFailed = true
                                                } finally {
                                                    avatarSaving = false
                                                }
                                            }
                                        }
                                    },
                                )
                            }

                            if (isStudentAccount) {
                                ProfileFriendCodeSection(
                                    friendCode = cleanFriendCode,
                                    copiedCode = copiedCode,
                                    isRefreshingCode = isRefreshingCode,
                                    refreshCodeError = refreshCodeError,
                                    onCopyCode = ::copyFriendCode,
                                    onRetryRefresh = ::refreshFriendCode,
                                    onDismissRefreshError = { refreshCodeError = null },
                                )

                                HorizontalDivider(color = colors.cardStroke)

                                ProfileQrCodeSection(
                                    friendCode = cleanFriendCode,
                                    showsQrCode = showsQrCode,
                                    qrImage = qrImage,
                                    qrRenderFailed = qrRenderFailed,
                                    reduceMotion = reduceMotion,
                                    onToggleExpanded = {
                                        if (cleanFriendCode != null) {
                                            AppHaptics.selection(view)
                                            showsQrCode = !showsQrCode
                                        }
                                    },
                                    onRetryRender = { qrRetryNonce += 1 },
                                )

                                HorizontalDivider(color = colors.cardStroke)

                                if (supportsQrScanning) {
                                    ProminentCapsuleButton(
                                        text = "Quét mã QR",
                                        onClick = {
                                            showsQrScanner = true
                                        },
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .semantics {
                                                contentDescription =
                                                    "Quét mã QR. Mở camera quét mã QR kết bạn ngay"
                                            },
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_qr),
                                                contentDescription = null,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                    )
                                } else {
                                    QrCameraUnavailableNotice(modifier = Modifier.fillMaxWidth())
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (showsQrScanner) {
        QrScannerSheet(
            onScannedCode = { scannedCode ->
                if (!showsQrScanner) {
                    return@QrScannerSheet
                }
                showsQrScanner = false
                showsQrCode = false
                currentOnDismiss()
                val queryHandler = currentOnOpenFriendSearchWithQuery
                if (queryHandler != null) {
                    queryHandler(scannedCode)
                } else {
                    currentOnOpenFriendSearch(false)
                }
            },
            onDismiss = {
                showsQrScanner = false
            },
        )
    }
}

@Composable
private fun ProfileIdentityHeader(
    session: AuthSession,
    avatar: ProfileAvatarPreset,
    editingAvatar: Boolean,
    avatarSaving: Boolean,
    onToggleAvatar: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        ProfileMonogramAvatar(
            displayName = session.displayName,
            size = PROFILE_AVATAR_SIZE,
            avatarImage = avatar.image,
        )

        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Text(
                text = session.displayName,
                style = typography.title2,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
            )
            Text(
                text = "@${session.username}",
                style = typography.detail,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
        }
        TextButton(
            onClick = onToggleAvatar,
            enabled = !avatarSaving,
            modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
        ) {
            Text(
                text = if (editingAvatar) "Hủy đổi ảnh" else "Đổi ảnh đại diện",
                style = typography.detailSemibold,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ProfileAvatarPicker(
    displayName: String,
    draft: String,
    savedId: String,
    saving: Boolean,
    saveFailed: Boolean,
    onSelect: (String) -> Unit,
    onSave: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val shape = RoundedCornerShape(12.dp)

    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        FlowRow(
            modifier = Modifier.fillMaxWidth().selectableGroup(),
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for (option in profileAvatarPresets) {
                val selected = option.id == draft
                Column(
                    modifier = Modifier
                        .widthIn(min = 78.dp, max = 110.dp)
                        .defaultMinSize(minHeight = 78.dp)
                        .clip(shape)
                        .background(colors.accentText.copy(alpha = if (selected) 0.14f else 0.04f))
                        .selectable(selected = selected, enabled = !saving, role = Role.RadioButton) { onSelect(option.id) }
                        .padding(6.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Box {
                        ProfileMonogramAvatar(displayName = displayName, size = 42.dp, avatarImage = option.image)
                        if (selected) {
                            Icon(
                                imageVector = Icons.Rounded.Check,
                                contentDescription = null,
                                tint = colors.accentText,
                                modifier = Modifier
                                    .align(Alignment.BottomEnd)
                                    .size(17.dp)
                                    .background(colors.cardBackground, CircleShape),
                            )
                        }
                    }
                    Text(
                        text = option.label,
                        style = typography.detail,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }
        ProminentCapsuleButton(
            text = if (saving) "Đang lưu…" else "Lưu ảnh đại diện",
            onClick = onSave,
            enabled = !saving && draft != savedId,
            modifier = Modifier.fillMaxWidth(),
        )
        if (saveFailed) {
            Text(
                text = "Không lưu được ảnh đại diện. Thử lại nhé.",
                style = typography.detail,
                color = colors.textPrimary,
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
    }
}

@Composable
private fun ProfileMonogramAvatar(
    displayName: String,
    size: Dp,
    modifier: Modifier = Modifier,
    @DrawableRes avatarImage: Int? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val initial = remember(displayName) { extractAvatarMonogram(displayName) }
    val monogramFontSize = remember(size) {
        max(14f, size.value * 0.42f).sp
    }

    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(colors.accentText.copy(alpha = 0.14f), CircleShape)
            .border(BorderStroke(1.dp, colors.accentText.copy(alpha = 0.18f)), CircleShape)
            .clearAndSetSemantics { hideFromAccessibility() },
        contentAlignment = Alignment.Center,
    ) {
        if (avatarImage != null) {
            Image(
                painter = painterResource(avatarImage),
                contentDescription = null,
                modifier = Modifier.size(size * 0.68f),
            )
        } else if (initial != null) {
            Text(
                text = initial,
                style = typography.title.copy(fontSize = monogramFontSize),
                color = colors.accentText,
                maxLines = 1,
                softWrap = false,
                textAlign = TextAlign.Center,
            )
        } else {
            Icon(
                imageVector = Icons.Rounded.Person,
                contentDescription = null,
                tint = colors.accentText,
                modifier = Modifier.size(size * 0.46f),
            )
        }
    }
}

@Composable
private fun ProfileFriendCodeSection(
    friendCode: String?,
    copiedCode: Boolean,
    isRefreshingCode: Boolean,
    refreshCodeError: String?,
    onCopyCode: (String) -> Unit,
    onRetryRefresh: () -> Unit,
    onDismissRefreshError: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val fontScale = LocalDensity.current.fontScale

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = "Mã kết bạn",
            style = typography.detailSemibold,
            color = colors.textSecondary,
            modifier = Modifier.semantics { heading() },
        )

        when {
            friendCode != null -> {
                BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                    val shouldStackVertically =
                        maxWidth < COMPACT_CODE_STACK_WIDTH || fontScale >= COMPACT_STACK_FONT_SCALE
                    if (shouldStackVertically) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            FriendCodeValueText(friendCode = friendCode)
                            CopyFriendCodePillButton(
                                copiedCode = copiedCode,
                                onClick = { onCopyCode(friendCode) },
                            )
                        }
                    } else {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            FriendCodeValueText(
                                friendCode = friendCode,
                                modifier = Modifier.weight(1f),
                            )
                            CopyFriendCodePillButton(
                                copiedCode = copiedCode,
                                onClick = { onCopyCode(friendCode) },
                            )
                        }
                    }
                }
            }

            isRefreshingCode -> {
                Row(
                    modifier = Modifier.padding(vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = colors.accentText,
                    )
                    Text(
                        text = "Đang tải…",
                        style = typography.detail,
                        color = colors.textSecondary,
                    )
                }
            }

            else -> {
                BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                    val shouldStackVertically =
                        maxWidth < COMPACT_CODE_STACK_WIDTH || fontScale >= COMPACT_STACK_FONT_SCALE
                    if (shouldStackVertically) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Text(
                                text = "Chưa có mã",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                            SecondaryCapsuleButton(
                                text = "Tải lại",
                                onClick = onRetryRefresh,
                                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                            )
                        }
                    } else {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Text(
                                text = "Chưa có mã",
                                style = typography.detail,
                                color = colors.textSecondary,
                                modifier = Modifier.weight(1f),
                            )
                            SecondaryCapsuleButton(
                                text = "Tải lại",
                                onClick = onRetryRefresh,
                                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                            )
                        }
                    }
                }
            }
        }

        if (friendCode == null && !refreshCodeError.isNullOrBlank()) {
            NoticeBanner(
                message = refreshCodeError,
                tint = colors.statusWarning,
                iconRes = R.drawable.ic_keben_warning,
                onDismiss = onDismissRefreshError,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Polite
                },
            )
        }

        Text(
            text = "Chia sẻ mã để bạn bè tìm bạn.",
            style = typography.caption,
            color = colors.textSecondary,
        )
    }
}

@Composable
private fun FriendCodeValueText(
    friendCode: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    SelectionContainer(modifier = modifier) {
        Text(
            text = friendCode,
            style = typography.title3.copy(
                fontFeatureSettings = "tnum",
                letterSpacing = 0.8.sp,
            ),
            color = colors.textPrimary,
            modifier = Modifier.semantics {
                contentDescription = "Mã kết bạn $friendCode"
            },
        )
    }
}

@Composable
private fun CopyFriendCodePillButton(
    copiedCode: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val tint = if (copiedCode) colors.statusPositive else colors.accentText
    val label = if (copiedCode) "Đã sao chép" else "Sao chép"
    val accessibilityText = if (copiedCode) {
        "Đã sao chép mã kết bạn"
    } else {
        "Sao chép mã kết bạn"
    }

    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = tint.copy(alpha = 0.12f),
        contentColor = tint,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics {
                role = Role.Button
                contentDescription = accessibilityText
                if (copiedCode) {
                    liveRegion = LiveRegionMode.Polite
                }
            },
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (copiedCode) {
                Icon(
                    imageVector = Icons.Rounded.Check,
                    contentDescription = null,
                    tint = tint,
                    modifier = Modifier.size(16.dp),
                )
            } else {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_copy),
                    contentDescription = null,
                    tint = tint,
                    modifier = Modifier.size(16.dp),
                )
            }
            Text(
                text = label,
                style = typography.detailSemibold,
                color = tint,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun ProfileQrCodeSection(
    friendCode: String?,
    showsQrCode: Boolean,
    qrImage: ImageBitmap?,
    qrRenderFailed: Boolean,
    reduceMotion: Boolean,
    onToggleExpanded: () -> Unit,
    onRetryRender: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isEnabled = friendCode != null
    val toggleTitle = if (showsQrCode) "Ẩn mã QR" else "Hiện mã QR"
    val toggleAccessibilityLabel = if (showsQrCode) "Ẩn mã QR kết bạn" else "Hiện mã QR kết bạn"
    val toggleState = if (showsQrCode) "Đang mở rộng" else "Đang thu gọn"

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

    Column(modifier = modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .alpha(if (isEnabled) 1f else 0.55f)
                .clip(RoundedCornerShape(AppLayout.inputCornerRadius))
                .clickable(
                    enabled = isEnabled,
                    role = Role.Button,
                    onClick = onToggleExpanded,
                )
                .semantics {
                    contentDescription = toggleAccessibilityLabel
                    stateDescription = toggleState
                }
                .padding(vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_qr),
                contentDescription = null,
                tint = colors.accentText,
                modifier = Modifier.size(22.dp),
            )

            Text(
                text = toggleTitle,
                style = typography.bodySemibold,
                color = colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )

            Icon(
                imageVector = if (showsQrCode) {
                    Icons.Rounded.KeyboardArrowUp
                } else {
                    Icons.Rounded.KeyboardArrowDown
                },
                contentDescription = null,
                tint = colors.textSecondary,
                modifier = Modifier.size(20.dp),
            )
        }

        AnimatedVisibility(
            visible = showsQrCode && friendCode != null,
            enter = enterTransition,
            exit = exitTransition,
        ) {
            val activeCode = friendCode ?: return@AnimatedVisibility
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 14.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Surface(
                    shape = RoundedCornerShape(14.dp),
                    color = Color.White,
                    contentColor = Color.Black,
                    border = BorderStroke(1.dp, Color.Black.copy(alpha = 0.08f)),
                    shadowElevation = 0.dp,
                    tonalElevation = 0.dp,
                ) {
                    Column(
                        modifier = Modifier.padding(20.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        when {
                            qrImage != null -> {
                                Image(
                                    bitmap = qrImage,
                                    contentDescription = "Mã QR kết bạn cho mã $activeCode",
                                    contentScale = ContentScale.Fit,
                                    filterQuality = FilterQuality.None,
                                    modifier = Modifier.size(QR_PREVIEW_SIZE),
                                )
                            }

                            qrRenderFailed -> {
                                Column(
                                    modifier = Modifier
                                        .widthIn(min = QR_PREVIEW_SIZE, max = 240.dp)
                                        .defaultMinSize(minHeight = QR_PREVIEW_SIZE),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(
                                        10.dp,
                                        Alignment.CenterVertically,
                                    ),
                                ) {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_warning),
                                        contentDescription = null,
                                        tint = Color(0xFFBD4C00),
                                        modifier = Modifier.size(28.dp),
                                    )
                                    Text(
                                        text = "Không tạo được mã QR.",
                                        style = typography.detail,
                                        color = Color.Black.copy(alpha = 0.75f),
                                        textAlign = TextAlign.Center,
                                    )
                                    SecondaryCapsuleButton(
                                        text = "Thử lại",
                                        onClick = onRetryRender,
                                        tint = Color(0xFF0A57CC),
                                    )
                                }
                            }

                            else -> {
                                Box(
                                    modifier = Modifier
                                        .size(QR_PREVIEW_SIZE)
                                        .semantics {
                                            contentDescription = "Đang tạo mã QR"
                                        },
                                    contentAlignment = Alignment.Center,
                                ) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(28.dp),
                                        color = Color(0xFF0A57CC),
                                        strokeWidth = 2.5.dp,
                                    )
                                }
                            }
                        }

                        if (!qrRenderFailed) {
                            Text(
                                text = "Quét bằng Kề Bên",
                                style = typography.caption,
                                color = Color.Black.copy(alpha = 0.62f),
                                textAlign = TextAlign.Center,
                            )
                        }
                    }
                }
                Spacer(modifier = Modifier.height(2.dp))
            }
        }
    }
}

@Composable
private fun ProfileQrBrightnessEffect(
    shouldBoost: Boolean,
) {
    val view = LocalView.current
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val targetWindow = view.findHostWindow(context)

    DisposableEffect(targetWindow, lifecycleOwner, shouldBoost) {
        if (!shouldBoost || targetWindow == null) {
            return@DisposableEffect onDispose {}
        }

        var savedBrightness: Float? = null

        fun boostNow() {
            if (savedBrightness == null) {
                savedBrightness = targetWindow.attributes.screenBrightness
            }
            val originalBrightness = savedBrightness ?: return
            val currentBrightness = resolveCurrentScreenBrightness(
                context = context,
                windowBrightness = originalBrightness,
            )
            val boostedBrightness = max(currentBrightness, QR_BOOSTED_BRIGHTNESS)
                .coerceIn(QR_BOOSTED_BRIGHTNESS, 1.0f)
            if (originalBrightness < 0f || originalBrightness < boostedBrightness) {
                applyWindowBrightness(window = targetWindow, brightness = boostedBrightness)
            }
        }

        fun restoreNow() {
            val originalBrightness = savedBrightness ?: return
            applyWindowBrightness(window = targetWindow, brightness = originalBrightness)
            savedBrightness = null
        }

        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> boostNow()
                Lifecycle.Event.ON_PAUSE,
                Lifecycle.Event.ON_STOP -> restoreNow()
                else -> Unit
            }
        }

        lifecycleOwner.lifecycle.addObserver(observer)
        if (lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
            boostNow()
        }

        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            restoreNow()
        }
    }
}

private fun View.findHostWindow(context: Context): Window? {
    var currentParent = parent
    while (currentParent != null) {
        if (currentParent is DialogWindowProvider) {
            return currentParent.window
        }
        currentParent = currentParent.parent
    }
    return context.findHostActivity()?.window
}

private fun resolveCurrentScreenBrightness(
    context: Context,
    windowBrightness: Float,
): Float {
    if (windowBrightness in 0f..1f) {
        return windowBrightness
    }
    val rawSystemBrightness = runCatching {
        Settings.System.getInt(context.contentResolver, Settings.System.SCREEN_BRIGHTNESS, -1)
    }.getOrDefault(-1)
    return if (rawSystemBrightness in 0..SYSTEM_BRIGHTNESS_MAX_8BIT) {
        rawSystemBrightness.toFloat() / SYSTEM_BRIGHTNESS_MAX_8BIT.toFloat()
    } else {
        0f
    }
}

private fun applyWindowBrightness(
    window: Window,
    brightness: Float,
) {
    runCatching {
        val layoutParams = window.attributes
        if (layoutParams.screenBrightness != brightness) {
            layoutParams.screenBrightness = brightness
            window.attributes = layoutParams
        }
    }
}

private fun extractAvatarMonogram(displayName: String): String? {
    val trimmed = displayName.trim()
    if (trimmed.isEmpty()) {
        return null
    }
    val iterator = BreakIterator.getCharacterInstance(Locale.getDefault())
    iterator.setText(trimmed)
    val start = iterator.first()
    val end = iterator.next()
    if (start == BreakIterator.DONE || end == BreakIterator.DONE || end <= start) {
        return null
    }
    return trimmed.substring(start, end).uppercase(Locale.getDefault())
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
