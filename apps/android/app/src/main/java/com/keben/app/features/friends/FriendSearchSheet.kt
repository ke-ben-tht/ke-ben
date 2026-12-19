package com.keben.app.features.friends

import android.content.Context
import android.content.ContextWrapper
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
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
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.app.FriendLookupPreflight
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.QrCameraUnavailableNotice
import com.keben.app.core.design.DeviceCapabilities
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.ShieldConfettiOverlay
import com.keben.app.core.design.ShieldHighFive
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.core.models.FriendLookupResult
import com.keben.app.core.networking.ApiError
import java.io.IOException
import java.text.BreakIterator
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

internal const val FRIEND_ACCESSIBILITY_FONT_SCALE: Float = 1.35f
private const val FRIEND_GENERIC_ERROR_MESSAGE: String = "Đã có lỗi xảy ra. Vui lòng thử lại."
private const val FRIEND_INVALID_CODE_MESSAGE: String =
    "Mã kết bạn chưa đúng định dạng. Hãy kiểm tra lại."
private const val FRIEND_STATUS_ACCEPTED: String = "accepted"
private const val FRIEND_RELATION_NONE: String = "none"
private const val FRIEND_RELATION_INCOMING_PENDING: String = "incoming_pending"
private const val FRIEND_RELATION_OUTGOING_PENDING: String = "outgoing_pending"
private const val FRIEND_RELATION_FRIENDS: String = "friends"
private const val FRIEND_RELATION_SELF: String = "self"
private val FRIEND_VIETNAMESE_LOCALE: Locale = Locale.forLanguageTag("vi-VN")
private val friendSearchFieldCornerRadius = 25.dp
private val friendSearchFieldShape = RoundedCornerShape(friendSearchFieldCornerRadius)

@Composable
internal fun FriendAvatarBadge(
    displayName: String,
    modifier: Modifier = Modifier,
    size: Dp = 44.dp,
    tint: Color = KeBenTheme.colors.accentText,
) {
    val typography = KeBenTheme.typography
    val density = LocalDensity.current
    val initialLetter = remember(displayName) {
        extractInitialLetter(displayName)
    }
    val glyphSizeDp = maxOf(14f, size.value * 0.42f)
    val glyphFontSize = with(density) { glyphSizeDp.dp.toSp() }
    val glyphLineHeight = with(density) { (glyphSizeDp * 1.1f).dp.toSp() }

    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(tint.copy(alpha = 0.14f), CircleShape)
            .border(BorderStroke(1.dp, tint.copy(alpha = 0.18f)), CircleShape)
            .clearAndSetSemantics { hideFromAccessibility() },
        contentAlignment = Alignment.Center,
    ) {
        if (initialLetter != null) {
            Text(
                text = initialLetter,
                style = typography.title3.copy(
                    fontSize = glyphFontSize,
                    lineHeight = glyphLineHeight,
                ),
                color = tint,
                maxLines = 1,
                overflow = TextOverflow.Clip,
                textAlign = TextAlign.Center,
            )
        } else {
            Icon(
                imageVector = Icons.Rounded.Person,
                contentDescription = null,
                tint = tint,
                modifier = Modifier.size(glyphSizeDp.dp),
            )
        }
    }
}

@Composable
internal fun FriendLookupResultCard(
    result: FriendLookupResult,
    isBusy: Boolean,
    newFriendshipId: String?,
    onSendRequest: () -> Unit,
    onAcceptRequest: () -> Unit,
    onDeleteFriendship: () -> Unit,
    onOpenChat: (friendshipId: String) -> Unit,
    modifier: Modifier = Modifier,
    showsCard: Boolean = true,
    onDismiss: (() -> Unit)? = null,
    onHighFiveImpact: ((Offset) -> Unit)? = null,
) {
    if (showsCard) {
        AppCard(
            modifier = modifier.fillMaxWidth(),
            padding = PaddingValues(16.dp),
        ) {
            FriendLookupResultBody(
                result = result,
                isBusy = isBusy,
                newFriendshipId = newFriendshipId,
                onDismiss = onDismiss,
                onSendRequest = onSendRequest,
                onAcceptRequest = onAcceptRequest,
                onDeleteFriendship = onDeleteFriendship,
                onOpenChat = onOpenChat,
                onHighFiveImpact = onHighFiveImpact,
            )
        }
    } else {
        Column(
            modifier = modifier.fillMaxWidth(),
        ) {
            FriendLookupResultBody(
                result = result,
                isBusy = isBusy,
                newFriendshipId = newFriendshipId,
                onDismiss = onDismiss,
                onSendRequest = onSendRequest,
                onAcceptRequest = onAcceptRequest,
                onDeleteFriendship = onDeleteFriendship,
                onOpenChat = onOpenChat,
                onHighFiveImpact = onHighFiveImpact,
            )
        }
    }
}

@Composable
private fun FriendLookupResultBody(
    result: FriendLookupResult,
    isBusy: Boolean,
    newFriendshipId: String?,
    onDismiss: (() -> Unit)?,
    onSendRequest: () -> Unit,
    onAcceptRequest: () -> Unit,
    onDeleteFriendship: () -> Unit,
    onOpenChat: (friendshipId: String) -> Unit,
    onHighFiveImpact: ((Offset) -> Unit)?,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isAccessibilityFontScale = LocalDensity.current.fontScale >= FRIEND_ACCESSIBILITY_FONT_SCALE

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            FriendAvatarBadge(displayName = result.displayName, size = 48.dp)

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = result.displayName,
                    style = typography.action,
                    color = colors.textPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = result.friendCode,
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (onDismiss != null) {
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_close),
                        contentDescription = "Ẩn kết quả tìm kiếm",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
        }

        HorizontalDivider(color = colors.cardStroke)

        when (result.relation) {
            FRIEND_RELATION_NONE -> {
                ProminentCapsuleButton(
                    text = if (isBusy) "Đang gửi…" else "Kết bạn",
                    onClick = onSendRequest,
                    enabled = !isBusy,
                    loading = isBusy,
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_friends),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            FRIEND_RELATION_INCOMING_PENDING -> {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        text = "Người này đã gửi lời mời kết bạn cho bạn.",
                        style = typography.detail,
                        color = colors.textSecondary,
                    )
                    if (isAccessibilityFontScale) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            LookupAcceptButton(
                                isBusy = isBusy,
                                onClick = onAcceptRequest,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            LookupDeclineButton(
                                isBusy = isBusy,
                                onClick = onDeleteFriendship,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    } else {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            LookupAcceptButton(
                                isBusy = isBusy,
                                onClick = onAcceptRequest,
                                modifier = Modifier.weight(1f),
                            )
                            LookupDeclineButton(
                                isBusy = isBusy,
                                onClick = onDeleteFriendship,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }

            FRIEND_RELATION_OUTGOING_PENDING -> {
                if (isAccessibilityFontScale) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        OutgoingPendingStatusLabel()
                        LookupCancelOutgoingButton(
                            isBusy = isBusy,
                            onClick = onDeleteFriendship,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        OutgoingPendingStatusLabel(modifier = Modifier.weight(1f))
                        LookupCancelOutgoingButton(
                            isBusy = isBusy,
                            onClick = onDeleteFriendship,
                        )
                    }
                }
            }

            FRIEND_RELATION_FRIENDS -> {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (newFriendshipId != null && newFriendshipId == result.friendshipId) {
                        Box(
                            modifier = Modifier.fillMaxWidth(),
                            contentAlignment = Alignment.Center,
                        ) {
                            key(newFriendshipId) {
                                ShieldHighFive(
                                    size = 200.dp,
                                    onImpactPosition = onHighFiveImpact,
                                )
                            }
                        }
                    }

                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_check_circle),
                            contentDescription = null,
                            tint = colors.statusPositive,
                            modifier = Modifier.size(18.dp),
                        )
                        Text(
                            text = "Hai bạn đã là bạn bè",
                            style = typography.detailSemibold,
                            color = colors.statusPositive,
                        )
                    }

                    val friendshipId = result.friendshipId
                    if (!friendshipId.isNullOrEmpty()) {
                        ProminentCapsuleButton(
                            text = "Mở khung chat",
                            onClick = { onOpenChat(friendshipId) },
                            enabled = !isBusy,
                            leadingIcon = {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_friends),
                                    contentDescription = null,
                                    modifier = Modifier.size(18.dp),
                                )
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }

            FRIEND_RELATION_SELF -> {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Person,
                        contentDescription = null,
                        tint = colors.textSecondary,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = "Đây là mã kết bạn của chính bạn.",
                        style = typography.detail,
                        color = colors.textSecondary,
                    )
                }
            }

            else -> {
                Text(
                    text = "Không xác định được trạng thái kết bạn.",
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }
        }
    }
}

@Composable
private fun OutgoingPendingStatusLabel(
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_clock),
            contentDescription = null,
            tint = colors.statusWarning,
            modifier = Modifier.size(18.dp),
        )
        Text(
            text = "Đã gửi lời mời",
            style = typography.detailSemibold,
            color = colors.statusWarning,
        )
    }
}

@Composable
private fun LookupAcceptButton(
    isBusy: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    ProminentCapsuleButton(
        text = "Chấp nhận kết bạn",
        onClick = onClick,
        enabled = !isBusy,
        loading = isBusy,
        leadingIcon = {
            Icon(
                imageVector = Icons.Rounded.Check,
                contentDescription = null,
                modifier = Modifier.size(18.dp),
            )
        },
        modifier = modifier,
    )
}

@Composable
private fun LookupDeclineButton(
    isBusy: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    SecondaryCapsuleButton(
        text = "Từ chối",
        onClick = onClick,
        enabled = !isBusy,
        tint = colors.statusCritical,
        modifier = modifier,
    )
}

@Composable
private fun LookupCancelOutgoingButton(
    isBusy: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    SecondaryCapsuleButton(
        text = "Hủy lời mời",
        onClick = onClick,
        enabled = !isBusy,
        tint = colors.statusCritical,
        leadingIcon = if (isBusy) {
            {
                CircularProgressIndicator(
                    modifier = Modifier.size(16.dp),
                    color = colors.statusCritical,
                    strokeWidth = 2.dp,
                )
            }
        } else {
            null
        },
        modifier = modifier,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FriendSearchSheet(
    appState: AppState,
    onOpenFriendChat: (friendshipId: String) -> Unit,
    onAcceptedFriend: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    initialQuery: String = "",
    autoOpenScanner: Boolean = false,
    preflightLookup: FriendLookupPreflight? = null,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val coroutineScope = rememberCoroutineScope()
    val reduceMotion = LocalReduceMotion.current
    val isAccessibilityFontScale = LocalDensity.current.fontScale >= FRIEND_ACCESSIBILITY_FONT_SCALE
    val supportsQrScanning = remember(context) {
        DeviceCapabilities.supportsQrScanning(context)
    }

    val currentOnOpenFriendChat by rememberUpdatedState(onOpenFriendChat)
    val currentOnAcceptedFriend by rememberUpdatedState(onAcceptedFriend)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val session by appState.session.collectAsStateWithLifecycle()

    var query by remember(initialQuery) { mutableStateOf(initialQuery) }
    var lookupResult by remember { mutableStateOf<FriendLookupResult?>(null) }
    var newFriendshipId by remember { mutableStateOf<String?>(null) }
    var isLookingUp by remember { mutableStateOf(false) }
    var isMutating by remember { mutableStateOf(false) }
    var errorMessage by remember { mutableStateOf<String?>(null) }
    var feedbackMessage by remember { mutableStateOf<String?>(null) }
    var showsQrScanner by remember { mutableStateOf(false) }
    var didAutoOpenScanner by remember { mutableStateOf(false) }
    var pendingDeleteTarget by remember { mutableStateOf<FriendLookupResult?>(null) }
    var lookupJob by remember { mutableStateOf<Job?>(null) }
    var mutationJob by remember { mutableStateOf<Job?>(null) }
    var lookupGeneration by remember { mutableIntStateOf(0) }
    var mutationGeneration by remember { mutableIntStateOf(0) }
    var confettiTrigger by remember { mutableIntStateOf(0) }
    var confettiOrigin by remember { mutableStateOf<Offset?>(null) }
    var hadSession by remember { mutableStateOf(session != null) }

    val canLookup = !isLookingUp && !isMutating && query.trim().isNotEmpty()

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )

    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !isMutating
        },
    )

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun cancelActiveLookup() {
        lookupJob?.cancel()
        lookupJob = null
        preflightLookup?.cancel()
        lookupGeneration += 1
        isLookingUp = false
    }

    fun cancelActiveMutation() {
        mutationJob?.cancel()
        mutationJob = null
        mutationGeneration += 1
        isMutating = false
    }

    suspend fun performLookup(
        rawInput: String,
        generation: Int,
        preflight: FriendLookupPreflight? = null,
    ) {
        if (generation != lookupGeneration) {
            return
        }
        newFriendshipId = null
        feedbackMessage = null
        errorMessage = null
        val expectedUserId = appState.currentSession?.userId

        val parsedCode = FriendCodeParser.parse(rawInput)
        if (parsedCode == null) {
            isLookingUp = false
            lookupResult = null
            errorMessage = FRIEND_INVALID_CODE_MESSAGE
            return
        }

        query = parsedCode
        isLookingUp = true
        val matchedPreflight = preflight?.takeIf { candidate ->
            candidate.code.equals(parsedCode, ignoreCase = true) &&
                candidate.userId == expectedUserId
        }
        try {
            val result = if (matchedPreflight != null) {
                try {
                    matchedPreflight.await()
                } catch (cancellation: CancellationException) {
                    if (!currentCoroutineContext().isActive) {
                        matchedPreflight.cancel()
                        throw cancellation
                    }
                    if (
                        generation != lookupGeneration ||
                        appState.currentSession?.userId != expectedUserId
                    ) {
                        return
                    }
                    appState.authorized { auth ->
                        appState.api.lookupFriend(code = parsedCode, auth = auth)
                    }
                }
            } else {
                appState.authorized { auth ->
                    appState.api.lookupFriend(code = parsedCode, auth = auth)
                }
            }
            if (generation != lookupGeneration || appState.currentSession?.userId != expectedUserId) {
                return
            }
            lookupResult = result
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (generation != lookupGeneration || appState.currentSession?.userId != expectedUserId) {
                return
            }
            lookupResult = null
            errorMessage = resolveFriendErrorMessage(error, appState)
        } finally {
            if (generation == lookupGeneration) {
                isLookingUp = false
            }
        }
    }

    fun startLookup(
        rawInput: String,
        preflight: FriendLookupPreflight? = null,
    ) {
        lookupJob?.cancel()
        lookupGeneration += 1
        val activeGeneration = lookupGeneration
        lookupJob = coroutineScope.launch {
            try {
                performLookup(
                    rawInput = rawInput,
                    generation = activeGeneration,
                    preflight = preflight,
                )
            } finally {
                if (lookupGeneration == activeGeneration) {
                    lookupJob = null
                }
            }
        }
    }

    fun startMutation(operation: suspend (Int) -> Unit) {
        if (isMutating) {
            return
        }
        mutationJob?.cancel()
        mutationGeneration += 1
        val currentMutationGeneration = mutationGeneration
        isMutating = true
        mutationJob = coroutineScope.launch {
            try {
                operation(currentMutationGeneration)
            } finally {
                if (mutationGeneration == currentMutationGeneration) {
                    isMutating = false
                    mutationJob = null
                }
            }
        }
    }

    suspend fun reconcileConflict(
        target: FriendLookupResult,
        fallbackError: Throwable,
        expectedUserId: String,
        generation: Int,
    ) {
        appState.bumpFriendsRefresh()
        try {
            val refreshed = appState.authorized { auth ->
                appState.api.lookupFriend(code = target.friendCode, auth = auth)
            }
            if (
                appState.currentSession?.userId != expectedUserId ||
                generation != lookupGeneration ||
                lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            lookupResult = refreshed
            errorMessage = null
            feedbackMessage = when (refreshed.relation) {
                FRIEND_RELATION_FRIENDS -> {
                    currentOnAcceptedFriend()
                    "Hai bạn đã là bạn bè rồi."
                }

                FRIEND_RELATION_OUTGOING_PENDING -> "Lời mời kết bạn đang chờ phản hồi."
                FRIEND_RELATION_INCOMING_PENDING -> "Người này đã gửi lời mời kết bạn cho bạn."
                else -> null
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            if (
                appState.currentSession?.userId != expectedUserId ||
                generation != lookupGeneration ||
                lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            errorMessage = resolveFriendErrorMessage(fallbackError, appState)
        }
    }

    suspend fun sendRequest(
        target: FriendLookupResult,
        currentMutationGeneration: Int,
    ) {
        val expectedUserId = appState.currentSession?.userId ?: return
        if (mutationGeneration != currentMutationGeneration) {
            return
        }
        val generation = lookupGeneration
        errorMessage = null
        feedbackMessage = null

        try {
            val entry = appState.authorized { auth ->
                appState.api.sendFriendRequest(friendCode = target.friendCode, auth = auth)
            }
            if (appState.currentSession?.userId != expectedUserId) {
                return
            }
            appState.bumpFriendsRefresh()
            if (entry.status == FRIEND_STATUS_ACCEPTED) {
                currentOnAcceptedFriend()
            }
            if (generation != lookupGeneration || lookupResult?.friendCode != target.friendCode) {
                return
            }
            val nextRelation = if (entry.status == FRIEND_STATUS_ACCEPTED) {
                FRIEND_RELATION_FRIENDS
            } else {
                FRIEND_RELATION_OUTGOING_PENDING
            }
            newFriendshipId = if (entry.status == FRIEND_STATUS_ACCEPTED) entry.friendshipId else null
            lookupResult = FriendLookupResult(
                friendCode = target.friendCode,
                displayName = target.displayName,
                relation = nextRelation,
                friendshipId = entry.friendshipId,
            )
            AppHaptics.success(view)
            feedbackMessage = if (entry.status == FRIEND_STATUS_ACCEPTED) {
                "Hai bạn đã trở thành bạn bè!"
            } else {
                "Đã gửi lời mời kết bạn."
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                appState.currentSession?.userId != expectedUserId ||
                generation != lookupGeneration ||
                lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            if (isFriendshipStateConflict(error)) {
                reconcileConflict(
                    target = target,
                    fallbackError = error,
                    expectedUserId = expectedUserId,
                    generation = generation,
                )
                return
            }
            AppHaptics.error(view)
            errorMessage = resolveFriendErrorMessage(error, appState)
        }
    }

    suspend fun acceptRequest(
        target: FriendLookupResult,
        currentMutationGeneration: Int,
    ) {
        val friendshipId = target.friendshipId ?: return
        val expectedUserId = appState.currentSession?.userId ?: return
        if (mutationGeneration != currentMutationGeneration) {
            return
        }
        val generation = lookupGeneration
        errorMessage = null
        feedbackMessage = null

        try {
            val entry = appState.authorized { auth ->
                appState.api.acceptFriendRequest(friendshipId = friendshipId, auth = auth)
            }
            if (appState.currentSession?.userId != expectedUserId) {
                return
            }
            appState.bumpFriendsRefresh()
            currentOnAcceptedFriend()
            if (generation != lookupGeneration || lookupResult?.friendCode != target.friendCode) {
                return
            }
            lookupResult = FriendLookupResult(
                friendCode = target.friendCode,
                displayName = target.displayName,
                relation = FRIEND_RELATION_FRIENDS,
                friendshipId = entry.friendshipId,
            )
            newFriendshipId = entry.friendshipId
            AppHaptics.success(view)
            feedbackMessage = "Đã chấp nhận lời mời kết bạn."
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                appState.currentSession?.userId != expectedUserId ||
                generation != lookupGeneration ||
                lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            if (isFriendshipStateConflict(error)) {
                reconcileConflict(
                    target = target,
                    fallbackError = error,
                    expectedUserId = expectedUserId,
                    generation = generation,
                )
                return
            }
            AppHaptics.error(view)
            errorMessage = resolveFriendErrorMessage(error, appState)
        }
    }

    suspend fun deleteFriendship(
        target: FriendLookupResult,
        currentMutationGeneration: Int,
    ) {
        val friendshipId = target.friendshipId ?: return
        val expectedUserId = appState.currentSession?.userId ?: return
        if (mutationGeneration != currentMutationGeneration) {
            return
        }
        val generation = lookupGeneration
        errorMessage = null
        feedbackMessage = null

        try {
            appState.authorized { auth ->
                appState.api.deleteFriendship(friendshipId = friendshipId, auth = auth)
            }
            if (appState.currentSession?.userId != expectedUserId) {
                return
            }
            appState.bumpFriendsRefresh()
            if (generation != lookupGeneration || lookupResult?.friendCode != target.friendCode) {
                return
            }
            lookupResult = FriendLookupResult(
                friendCode = target.friendCode,
                displayName = target.displayName,
                relation = FRIEND_RELATION_NONE,
                friendshipId = null,
            )
            AppHaptics.success(view)
            feedbackMessage = if (target.relation == FRIEND_RELATION_INCOMING_PENDING) {
                "Đã từ chối lời mời kết bạn."
            } else {
                "Đã hủy lời mời kết bạn."
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                appState.currentSession?.userId != expectedUserId ||
                generation != lookupGeneration ||
                lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            AppHaptics.error(view)
            errorMessage = resolveFriendErrorMessage(error, appState)
        }
    }

    LaunchedEffect(session?.userId) {
        if (session != null) {
            hadSession = true
        } else if (hadSession) {
            cancelActiveLookup()
            cancelActiveMutation()
            currentOnDismiss()
        }
    }

    LaunchedEffect(initialQuery, autoOpenScanner, preflightLookup, supportsQrScanning) {
        val trimmed = initialQuery.trim()
        if (trimmed.isNotEmpty()) {
            startLookup(rawInput = trimmed, preflight = preflightLookup)
        } else if (autoOpenScanner && !didAutoOpenScanner && supportsQrScanning) {
            didAutoOpenScanner = true
            showsQrScanner = true
        }
    }

    DisposableEffect(preflightLookup) {
        onDispose {
            preflightLookup?.cancel()
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            cancelActiveLookup()
            cancelActiveMutation()
        }
    }

    val feedbackEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(AppMotion.feedbackTween()) + expandVertically(AppMotion.gentleSpring())
    }
    val feedbackExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(AppMotion.feedbackTween()) + shrinkVertically(AppMotion.gentleSpring())
    }

    ModalBottomSheet(
        onDismissRequest = {
            if (!isMutating) {
                dismissKeyboard()
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isMutating,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isMutating,
            shouldDismissOnClickOutside = !isMutating,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .pointerInput(Unit) {
                            detectTapGestures(onTap = { dismissKeyboard() })
                        },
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
                                if (!isMutating) {
                                    dismissKeyboard()
                                    currentOnDismiss()
                                }
                            },
                            enabled = !isMutating,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Đóng",
                                tint = if (isMutating) colors.textTertiary else colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }

                        Text(
                            text = "Tìm bạn",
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
                            .verticalScroll(rememberScrollState())
                            .padding(horizontal = AppLayout.pageHorizontal, vertical = 20.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Column(
                            modifier = Modifier
                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                .fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(18.dp),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = "Tìm theo mã kết bạn",
                                    style = typography.detailSemibold,
                                    color = colors.textSecondary,
                                )

                                if (isAccessibilityFontScale) {
                                    Column(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        FriendCodeSearchInputRow(
                                            query = query,
                                            onQueryChange = { updated ->
                                                query = updated
                                                if (errorMessage != null) {
                                                    errorMessage = null
                                                }
                                            },
                                            onClear = {
                                                cancelActiveLookup()
                                                cancelActiveMutation()
                                                query = ""
                                                lookupResult = null
                                                errorMessage = null
                                                feedbackMessage = null
                                            },
                                            onSubmit = {
                                                if (canLookup) {
                                                    dismissKeyboard()
                                                    startLookup(query)
                                                }
                                            },
                                            canLookup = canLookup,
                                            isLookingUp = isLookingUp,
                                            showsInlineSubmit = false,
                                            showsQrAction = supportsQrScanning,
                                            isQrEnabled = supportsQrScanning && !isLookingUp && !isMutating,
                                            onOpenQrScanner = {
                                                dismissKeyboard()
                                                showsQrScanner = true
                                            },
                                            accessibilityFieldLabel = "Nhập mã kết bạn",
                                        )
                                        FriendSearchSubmitPill(
                                            canLookup = canLookup,
                                            isLookingUp = isLookingUp,
                                            fullWidth = true,
                                            onClick = {
                                                dismissKeyboard()
                                                startLookup(query)
                                            },
                                        )
                                    }
                                } else {
                                    FriendCodeSearchInputRow(
                                        query = query,
                                        onQueryChange = { updated ->
                                            query = updated
                                            if (errorMessage != null) {
                                                errorMessage = null
                                            }
                                        },
                                        onClear = {
                                            cancelActiveLookup()
                                            cancelActiveMutation()
                                            query = ""
                                            lookupResult = null
                                            errorMessage = null
                                            feedbackMessage = null
                                        },
                                        onSubmit = {
                                            if (canLookup) {
                                                dismissKeyboard()
                                                startLookup(query)
                                            }
                                        },
                                        canLookup = canLookup,
                                        isLookingUp = isLookingUp,
                                        showsInlineSubmit = true,
                                        showsQrAction = supportsQrScanning,
                                        isQrEnabled = supportsQrScanning && !isLookingUp && !isMutating,
                                        onOpenQrScanner = {
                                            dismissKeyboard()
                                            showsQrScanner = true
                                        },
                                        accessibilityFieldLabel = "Nhập mã kết bạn",
                                    )
                                }
                            }

                            HorizontalDivider(color = colors.cardStroke)

                            if (supportsQrScanning) {
                                FriendScanQrActionRow(
                                    enabled = !isLookingUp && !isMutating,
                                    onClick = {
                                        dismissKeyboard()
                                        showsQrScanner = true
                                    },
                                )
                            } else {
                                QrCameraUnavailableNotice()
                            }

                            if (isLookingUp) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(vertical = 16.dp)
                                        .semantics(mergeDescendants = true) {
                                            liveRegion = LiveRegionMode.Polite
                                        },
                                    horizontalArrangement = Arrangement.spacedBy(
                                        10.dp,
                                        Alignment.CenterHorizontally,
                                    ),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(18.dp),
                                        color = colors.accentText,
                                        strokeWidth = 2.dp,
                                    )
                                    Text(
                                        text = "Đang tìm mã kết bạn…",
                                        style = typography.detail,
                                        color = colors.textSecondary,
                                    )
                                }
                            }

                            AnimatedVisibility(
                                visible = errorMessage != null,
                                enter = feedbackEnter,
                                exit = feedbackExit,
                            ) {
                                val currentError = errorMessage
                                if (currentError != null) {
                                    NoticeBanner(
                                        message = currentError,
                                        tint = colors.statusCritical,
                                        iconRes = R.drawable.ic_keben_warning,
                                        onDismiss = { errorMessage = null },
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Polite
                                        },
                                    )
                                }
                            }

                            AnimatedVisibility(
                                visible = feedbackMessage != null,
                                enter = feedbackEnter,
                                exit = feedbackExit,
                            ) {
                                val currentFeedback = feedbackMessage
                                if (currentFeedback != null) {
                                    NoticeBanner(
                                        message = currentFeedback,
                                        tint = colors.statusPositive,
                                        iconRes = R.drawable.ic_keben_check_circle,
                                        onDismiss = { feedbackMessage = null },
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Polite
                                        },
                                    )
                                }
                            }

                            AnimatedVisibility(
                                visible = lookupResult != null,
                                enter = feedbackEnter,
                                exit = feedbackExit,
                            ) {
                                val activeResult = lookupResult
                                if (activeResult != null) {
                                    Column(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(18.dp),
                                    ) {
                                        HorizontalDivider(color = colors.cardStroke)
                                        FriendLookupResultCard(
                                            result = activeResult,
                                            isBusy = isMutating,
                                            newFriendshipId = newFriendshipId,
                                            showsCard = false,
                                            onSendRequest = {
                                                startMutation { currentMutationGeneration ->
                                                    sendRequest(
                                                        target = activeResult,
                                                        currentMutationGeneration = currentMutationGeneration,
                                                    )
                                                }
                                            },
                                            onAcceptRequest = {
                                                startMutation { currentMutationGeneration ->
                                                    acceptRequest(
                                                        target = activeResult,
                                                        currentMutationGeneration = currentMutationGeneration,
                                                    )
                                                }
                                            },
                                            onDeleteFriendship = {
                                                pendingDeleteTarget = activeResult
                                            },
                                            onOpenChat = { friendshipId ->
                                                dismissKeyboard()
                                                currentOnOpenFriendChat(friendshipId)
                                            },
                                            onHighFiveImpact = { impactOffset ->
                                                confettiOrigin = impactOffset
                                                confettiTrigger += 1
                                            },
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                ShieldConfettiOverlay(
                    triggerKey = confettiTrigger,
                    origin = confettiOrigin,
                    modifier = Modifier.matchParentSize(),
                )
            }
        }
    }

    if (showsQrScanner && supportsQrScanning) {
        QrScannerSheet(
            onScannedCode = { scannedCode ->
                showsQrScanner = false
                query = scannedCode
                startLookup(scannedCode)
            },
            onDismiss = { showsQrScanner = false },
        )
    }

    val deleteTarget = pendingDeleteTarget
    if (deleteTarget != null) {
        val isIncoming = deleteTarget.relation == FRIEND_RELATION_INCOMING_PENDING
        FriendRequestRemoveConfirmDialog(
            title = if (isIncoming) {
                "Từ chối lời mời của ${deleteTarget.displayName}?"
            } else {
                "Hủy lời mời đã gửi cho ${deleteTarget.displayName}?"
            },
            message = if (isIncoming) {
                "Bạn sẽ cần mã kết bạn của người này nếu muốn kết bạn lại sau."
            } else {
                "Người nhận sẽ không còn thấy lời mời này và bạn sẽ cần mã kết bạn để gửi lại."
            },
            confirmLabel = if (isIncoming) "Từ chối lời mời" else "Hủy lời mời",
            onConfirm = {
                pendingDeleteTarget = null
                startMutation { currentMutationGeneration ->
                    deleteFriendship(
                        target = deleteTarget,
                        currentMutationGeneration = currentMutationGeneration,
                    )
                }
            },
            onDismiss = { pendingDeleteTarget = null },
        )
    }
}

@Composable
internal fun FriendCodeSearchInputRow(
    query: String,
    onQueryChange: (String) -> Unit,
    onClear: () -> Unit,
    onSubmit: () -> Unit,
    canLookup: Boolean,
    isLookingUp: Boolean,
    showsInlineSubmit: Boolean,
    showsQrAction: Boolean,
    isQrEnabled: Boolean,
    onOpenQrScanner: () -> Unit,
    accessibilityFieldLabel: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val interactionSource = remember { MutableInteractionSource() }
    val isFocused by interactionSource.collectIsFocusedAsState()
    val strokeColorState = animateColorAsState(
        targetValue = if (isFocused) colors.accentText else colors.inputStroke,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "friendSearchStrokeColor",
    )
    val strokeWidth = if (isFocused) 1.5.dp else 1.dp
    val strokeWidthPx = remember(density, strokeWidth) {
        with(density) { strokeWidth.toPx() }
    }
    val borderCornerRadiusPx = remember(density, strokeWidthPx) {
        with(density) { (friendSearchFieldCornerRadius.toPx() - strokeWidthPx * 0.5f).coerceAtLeast(0f) }
    }
    val borderStrokeStyle = remember(strokeWidthPx) {
        Stroke(width = strokeWidthPx)
    }

    val hasQuery = query.isNotEmpty()
    val hasTrailingControl = hasQuery || showsQrAction

    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = 50.dp)
            .clip(friendSearchFieldShape)
            .background(colors.inputBackground, friendSearchFieldShape)
            .drawWithContent {
                drawContent()
                val inset = strokeWidthPx * 0.5f
                val borderWidth = (size.width - strokeWidthPx).coerceAtLeast(0f)
                val borderHeight = (size.height - strokeWidthPx).coerceAtLeast(0f)
                if (borderWidth > 0f && borderHeight > 0f) {
                    val effectiveRadius = minOf(borderCornerRadiusPx, borderHeight * 0.5f)
                    drawRoundRect(
                        color = strokeColorState.value,
                        topLeft = Offset(inset, inset),
                        size = Size(borderWidth, borderHeight),
                        cornerRadius = CornerRadius(effectiveRadius, effectiveRadius),
                        style = borderStrokeStyle,
                    )
                }
            }
            .padding(
                start = 16.dp,
                end = if (hasTrailingControl) 6.dp else 16.dp,
                top = 3.dp,
                bottom = 3.dp,
            ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(
            imageVector = Icons.Rounded.Search,
            contentDescription = null,
            tint = if (isFocused) colors.accentText else colors.textSecondary,
            modifier = Modifier.size(18.dp),
        )

        BasicTextField(
            value = query,
            onValueChange = onQueryChange,
            modifier = Modifier
                .weight(1f)
                .padding(vertical = 8.dp)
                .semantics {
                    contentDescription = accessibilityFieldLabel
                },
            textStyle = typography.body.copy(color = colors.textPrimary),
            singleLine = true,
            keyboardOptions = KeyboardOptions(
                capitalization = KeyboardCapitalization.Characters,
                autoCorrectEnabled = false,
                imeAction = ImeAction.Search,
            ),
            keyboardActions = KeyboardActions(
                onSearch = { onSubmit() },
                onDone = { onSubmit() },
            ),
            interactionSource = interactionSource,
            cursorBrush = SolidColor(colors.accentText),
            decorationBox = { innerTextField ->
                Box(contentAlignment = Alignment.CenterStart) {
                    if (query.isEmpty()) {
                        Text(
                            text = "Nhập mã kết bạn",
                            style = typography.body,
                            color = colors.textTertiary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    innerTextField()
                }
            },
        )

        if (!hasQuery) {
            if (showsQrAction) {
                IconButton(
                    onClick = onOpenQrScanner,
                    enabled = isQrEnabled,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_qr),
                        contentDescription = "Quét mã QR kết bạn",
                        tint = if (isQrEnabled) colors.accentText else colors.textTertiary,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
        } else {
            IconButton(
                onClick = onClear,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_close),
                    contentDescription = "Xóa mã đang nhập",
                    tint = colors.textSecondary,
                    modifier = Modifier.size(16.dp),
                )
            }

            if (showsInlineSubmit) {
                FriendSearchSubmitPill(
                    canLookup = canLookup,
                    isLookingUp = isLookingUp,
                    fullWidth = false,
                    onClick = onSubmit,
                )
            }
        }
    }
}

@Composable
internal fun FriendSearchSubmitPill(
    canLookup: Boolean,
    isLookingUp: Boolean,
    fullWidth: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && canLookup && !reduceMotion) 0.96f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "friendSearchSubmitScale",
    )
    val isHighlighted = canLookup || isLookingUp
    val backgroundColor = if (isHighlighted) colors.prominentAccentFill else colors.pillTrackBackground
    val foregroundColor = if (isHighlighted) colors.onProminent else colors.textSecondary

    Box(
        modifier = modifier
            .then(if (fullWidth) Modifier.fillMaxWidth() else Modifier)
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clickable(
                enabled = canLookup,
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            )
            .semantics {
                contentDescription = if (isLookingUp) "Đang tìm mã kết bạn" else "Tìm"
                if (isLookingUp) {
                    stateDescription = "Đang tìm kiếm"
                }
            },
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .then(if (fullWidth) Modifier.fillMaxWidth() else Modifier)
                .defaultMinSize(minHeight = if (fullWidth) AppLayout.secondaryButtonMinHeight else 38.dp)
                .clip(CircleShape)
                .background(backgroundColor, CircleShape)
                .padding(horizontal = 16.dp),
            contentAlignment = Alignment.Center,
        ) {
            if (isLookingUp) {
                CircularProgressIndicator(
                    modifier = Modifier.size(16.dp),
                    color = colors.onProminent,
                    strokeWidth = 2.dp,
                )
            } else {
                Text(
                    text = "Tìm",
                    style = typography.detailSemibold,
                    color = foregroundColor,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun FriendScanQrActionRow(
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !reduceMotion) 0.985f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "scanQrRowScale",
    )

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clip(RoundedCornerShape(12.dp))
            .clickable(
                enabled = enabled,
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            )
            .padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        IconBadge(
            iconRes = R.drawable.ic_keben_qr,
            tint = colors.accentText,
            size = 38.dp,
            circular = false,
        )

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = "Quét mã QR",
                style = typography.bodySemibold,
                color = colors.textPrimary,
            )
            Text(
                text = "Dùng camera hoặc chọn ảnh chứa mã QR kết bạn",
                style = typography.caption,
                color = colors.textSecondary,
            )
        }

        Icon(
            painter = painterResource(id = R.drawable.ic_keben_chevron_right),
            contentDescription = null,
            tint = colors.textTertiary,
            modifier = Modifier.size(16.dp),
        )
    }
}

@Composable
internal fun FriendRequestRemoveConfirmDialog(
    title: String,
    message: String,
    confirmLabel: String,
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
                text = title,
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = message,
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(onClick = onConfirm) {
                Text(
                    text = confirmLabel,
                    style = typography.action,
                    color = colors.statusCritical,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = "Giữ lại",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

internal fun isFriendshipStateConflict(error: Throwable): Boolean {
    val serverError = error as? ApiError.Server ?: return false
    if (serverError.statusCode != 409) {
        return false
    }
    val normalized = serverError.serverMessage.lowercase(Locale.ROOT)
    return normalized.contains("already friends") ||
        normalized.contains("friendship already accepted") ||
        normalized.contains("friend request already pending")
}

internal fun resolveFriendErrorMessage(error: Throwable, appState: AppState): String {
    return when (error) {
        is IOException -> appState.networkErrorMessage(error)
        is ApiError -> error.message
        else -> error.message?.takeIf { text -> text.isNotBlank() } ?: FRIEND_GENERIC_ERROR_MESSAGE
    }
}

internal fun extractCooldownSummary(fullMessage: String): String {
    val trimmed = fullMessage.trim()
    val dotIndex = trimmed.indexOf('.')
    return if (dotIndex > 0) {
        trimmed.substring(0, dotIndex).trim()
    } else {
        trimmed.ifEmpty { "Bạn đang nhắn hơi nhanh" }
    }
}

internal fun formatFriendRelativeTime(
    instant: Instant,
    referenceInstant: Instant = Instant.now(),
    zoneId: ZoneId = ZoneId.systemDefault(),
): String {
    val elapsed = Duration.between(instant, referenceInstant)
    if (elapsed.isNegative) {
        return CaseTextFormat.shortTimestamp(instant = instant, zoneId = zoneId)
    }
    val elapsedSeconds = elapsed.seconds
    if (elapsedSeconds < 60L) {
        return "Vừa xong"
    }
    val minutes = elapsedSeconds / 60L
    if (minutes < 60L) {
        return "$minutes phút trước"
    }
    val hours = elapsedSeconds / 3600L
    if (hours < 24L) {
        return "$hours giờ trước"
    }
    val days = elapsedSeconds / 86_400L
    if (days == 1L) {
        return "Hôm qua"
    }
    if (days < 7L) {
        return "$days ngày trước"
    }
    return CaseTextFormat.shortTimestamp(instant = instant, zoneId = zoneId)
}

internal fun Context.findHostFragmentActivity(): FragmentActivity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is FragmentActivity) {
            return current
        }
        current = current.baseContext
    }
    return current as? FragmentActivity
}

private fun extractInitialLetter(displayName: String): String? {
    val trimmed = displayName.trim()
    if (trimmed.isEmpty()) {
        return null
    }
    val iterator = BreakIterator.getCharacterInstance(FRIEND_VIETNAMESE_LOCALE)
    iterator.setText(trimmed)
    val start = iterator.first()
    val end = iterator.next()
    if (start == BreakIterator.DONE || end == BreakIterator.DONE || end <= start) {
        return trimmed.first().toString().uppercase(FRIEND_VIETNAMESE_LOCALE)
    }
    return trimmed.substring(start, end).uppercase(FRIEND_VIETNAMESE_LOCALE)
}
