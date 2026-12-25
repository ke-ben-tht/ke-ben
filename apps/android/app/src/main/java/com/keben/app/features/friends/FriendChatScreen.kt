package com.keben.app.features.friends

import android.Manifest
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.Build
import android.os.SystemClock
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.app.rememberIsActivityResumed
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.ChatSpamGuard
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.TypingIndicatorBubble
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.SpamCheckResult
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.horizontalShake
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendMessageReaction
import com.keben.app.core.models.FriendMessageReply
import com.keben.app.core.models.FriendReactionPalette
import com.keben.app.core.networking.ApiError
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.MessageThreadKey
import com.keben.app.core.security.PrivateClipboard
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.random.Random
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val MAX_FRIEND_MESSAGE_SCALARS: Int = 2_000
private const val FRIEND_COUNTER_VISIBLE_SCALARS: Int = 1_600
private const val FRIEND_COUNTER_WARNING_SCALARS: Int = 1_950
private const val OFFLINE_PILL_DELAY_MS: Long = 1_500L
private const val OUTGOING_TYPING_STOP_DELAY_MS: Long = 3_500L
private const val OUTGOING_TYPING_THROTTLE_MS: Long = 2_500L
private const val RATE_LIMIT_TICK_INTERVAL_MS: Long = 250L
private const val PROFILE_COPY_FEEDBACK_MS: Long = 2_000L
private const val SEGMENT_GAP_MINUTES: Long = 30L
private const val SERVER_RATE_LIMIT_SUMMARY: String = "Bạn đang nhắn hơi nhanh"
private const val UNAVAILABLE_FRIENDSHIP_MESSAGE: String = "Kết nối bạn bè này không còn tồn tại."
private const val NOT_FRIENDS_MESSAGE: String = "Hai bạn chưa phải bạn bè."
private const val MAX_STABLE_ID_CACHE: Int = 256
private const val JUMP_HIGHLIGHT_DURATION_MS: Long = 1_400L
private const val JUMP_HIGHLIGHT_FADE_MS: Int = 260
private const val REACTION_BAR_SCROLL_DELAY_MS: Long = 60L

private val CHAT_WEEKDAY_FORMATTER: DateTimeFormatter =
    DateTimeFormatter.ofPattern("EEE", Locale.forLanguageTag("vi-VN"))

private val outgoingBubbleSingleShape = RoundedCornerShape(20.dp)
private val outgoingBubbleTopShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 20.dp,
    bottomEnd = 6.dp,
    bottomStart = 20.dp,
)
private val outgoingBubbleMiddleShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 6.dp,
    bottomEnd = 6.dp,
    bottomStart = 20.dp,
)
private val outgoingBubbleBottomShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 6.dp,
    bottomEnd = 20.dp,
    bottomStart = 20.dp,
)
private val incomingBubbleSingleShape = RoundedCornerShape(20.dp)
private val incomingBubbleTopShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 6.dp,
)
private val incomingBubbleMiddleShape = RoundedCornerShape(
    topStart = 6.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 6.dp,
)
private val incomingBubbleBottomShape = RoundedCornerShape(
    topStart = 6.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 20.dp,
)
private val friendComposerFieldShape = RoundedCornerShape(22.dp)

private fun friendBubbleShape(
    isOutgoing: Boolean,
    isFirstInRun: Boolean,
    isLastInRun: Boolean,
): RoundedCornerShape = if (isOutgoing) {
    when {
        isFirstInRun && isLastInRun -> outgoingBubbleSingleShape
        isFirstInRun -> outgoingBubbleTopShape
        isLastInRun -> outgoingBubbleBottomShape
        else -> outgoingBubbleMiddleShape
    }
} else {
    when {
        isFirstInRun && isLastInRun -> incomingBubbleSingleShape
        isFirstInRun -> incomingBubbleTopShape
        isLastInRun -> incomingBubbleBottomShape
        else -> incomingBubbleMiddleShape
    }
}

@Stable
class StableFriendDraftStore(
    private val backing: MutableMap<String, String>,
) {
    operator fun get(friendshipId: String): String? = backing[friendshipId]

    operator fun set(friendshipId: String, text: String) {
        backing[friendshipId] = text
    }

    fun remove(friendshipId: String): String? = backing.remove(friendshipId)
}

@Stable
private class FriendDraftMirror(
    var text: String,
)

@Immutable
private data class ImmutableFriendReactions(
    val items: List<FriendMessageReaction>,
)

@Immutable
private data class ImmutableFriendDisplayItems(
    val items: List<FriendDisplayMessage>,
)

@Immutable
private data class ImmutableMessageIdSet(
    val ids: Set<String>,
)

private val emptyFriendReactions = ImmutableFriendReactions(emptyList())

private fun normalizeIncomingFriendMessage(message: FriendMessage): FriendMessage {
    if (message.recalled || message.reactions.isEmpty()) {
        return message
    }
    val ordered = FriendReactionPalette.ordered(message.reactions)
    return if (ordered == message.reactions) message else message.copy(reactions = ordered)
}

private class OutgoingTypingTracker(
    var friendshipId: String? = null,
    var lastTypingTrueSentElapsedMs: Long = Long.MIN_VALUE,
    var stopJob: Job? = null,
)

@Immutable
private data class FriendComposerDraftCommand(
    val nonce: Int,
    val text: String,
    val requestFocus: Boolean = false,
)

private sealed class DesiredReactionTarget {
    data object None : DesiredReactionTarget()
    data class Emoji(val value: String) : DesiredReactionTarget()

    val emojiValue: String?
        get() = when (this) {
            None -> null
            is Emoji -> value
        }

    val requestPayload: String
        get() = when (this) {
            None -> ""
            is Emoji -> value
        }
}

@Immutable
private data class LocalOutgoingMessage(
    val id: UUID = UUID.randomUUID(),
    val text: String,
    val createdAt: Instant = Instant.now(),
    val replyTo: FriendMessageReply? = null,
) {
    val stableDisplayId: String
        get() = "local-$id"
}

@Immutable
private data class FailedFriendSend(
    val message: LocalOutgoingMessage,
    val error: String,
)

@Immutable
private data class FriendRateLimitNotice(
    val message: String,
    val expiresAtElapsedMs: Long,
    val totalSeconds: Int,
) {
    fun remainingSeconds(nowElapsedMs: Long): Int {
        val remainingMs = expiresAtElapsedMs - nowElapsedMs
        if (remainingMs <= 0L) {
            return 0
        }
        return ((remainingMs + 999L) / 1_000L).coerceAtLeast(1L).toInt()
    }

    fun mergedWith(previous: FriendRateLimitNotice?): FriendRateLimitNotice {
        if (previous == null) {
            return this
        }
        return FriendRateLimitNotice(
            message = message,
            expiresAtElapsedMs = maxOf(expiresAtElapsedMs, previous.expiresAtElapsedMs),
            totalSeconds = maxOf(totalSeconds, previous.totalSeconds),
        )
    }
}

@Immutable
private data class FriendScrollRequest(
    val nonce: Int = 0,
    val instant: Boolean = true,
)

@Immutable
private data class FriendPrependAnchor(
    val nonce: Int,
    val itemKey: String,
    val scrollOffset: Int,
)

@Immutable
private data class FriendDisplayMessage(
    val id: String,
    val serverMessageId: String?,
    val isMine: Boolean,
    val senderName: String,
    val body: String,
    val createdAt: Instant?,
    val timestampLabel: String,
    val isPending: Boolean,
    val isQueuedBehindFailure: Boolean,
    val isRecalled: Boolean,
    val canRecall: Boolean,
    val localMessageId: UUID?,
    val reactions: ImmutableFriendReactions,
    val replyTo: FriendMessageReply?,
    val isFirstItem: Boolean,
    val isFirstInRun: Boolean,
    val isLastInRun: Boolean,
    val timestampMarker: String?,
)

@Immutable
private data class FriendGreetingStarter(
    val id: String,
    val title: String,
    @param:DrawableRes val iconRes: Int,
)

private val friendGreetingStarters: List<FriendGreetingStarter> = listOf(
    FriendGreetingStarter(
        id = "hi",
        title = "Chào cậu!",
        iconRes = R.drawable.ic_keben_sparkle,
    ),
    FriendGreetingStarter(
        id = "how",
        title = "Hôm nay cậu thế nào?",
        iconRes = R.drawable.ic_keben_sun,
    ),
    FriendGreetingStarter(
        id = "free",
        title = "Cậu đang rảnh không?",
        iconRes = R.drawable.ic_keben_reply,
    ),
)

@Composable
fun FriendChatScreen(
    friendshipId: String,
    initialEntry: FriendEntry?,
    appState: AppState,
    notifications: MessageNotificationCenter,
    draftStore: StableFriendDraftStore,
    onBack: () -> Unit,
    onFriendshipRemoved: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    key(friendshipId) {
        FriendChatScreenContent(
            friendshipId = friendshipId,
            initialEntry = initialEntry,
            appState = appState,
            notifications = notifications,
            draftStore = draftStore,
            isTabVisible = true,
            onBack = onBack,
            onFriendUpdated = {},
            onFriendshipRemoved = onFriendshipRemoved,
            modifier = modifier,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FriendChatScreenContent(
    friendshipId: String,
    initialEntry: FriendEntry?,
    appState: AppState,
    notifications: MessageNotificationCenter,
    draftStore: StableFriendDraftStore,
    isTabVisible: Boolean,
    onBack: () -> Unit,
    onFriendUpdated: (FriendEntry) -> Unit,
    onFriendshipRemoved: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isInspectionMode = LocalInspectionMode.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnBack by rememberUpdatedState(onBack)
    val currentOnFriendUpdated by rememberUpdatedState(onFriendUpdated)
    val currentOnFriendshipRemoved by rememberUpdatedState(onFriendshipRemoved)
    val currentIsTabVisible by rememberUpdatedState(isTabVisible)

    val session by appState.session.collectAsStateWithLifecycle()
    val isRealtimeConnected by appState.friendRealtime.isConnected.collectAsStateWithLifecycle()
    val realtimeReconnectNonce by appState.friendRealtime.reconnectNonce.collectAsStateWithLifecycle()
    val threadEventSequenceFlow = remember(
        appState.friendRealtime,
        friendshipId,
        session?.userId,
    ) {
        appState.friendRealtime.eventSequenceFlow(friendshipId)
    }
    val threadEventSequence by threadEventSequenceFlow.collectAsStateWithLifecycle()
    val isActivityResumed = rememberIsActivityResumed(lifecycleOwner = lifecycleOwner)

    val isAccessibilityFontScale = density.fontScale >= FRIEND_ACCESSIBILITY_FONT_SCALE
    val spamGuard = remember(friendshipId) {
        ChatSpamGuard(
            bypassUrgent = false,
            clockMillis = ::friendMonotonicElapsedMs,
        )
    }
    val composerFocusRequester = remember { FocusRequester() }
    val listState = rememberLazyListState()
    val pullToRefreshState = rememberPullToRefreshState()

    var friendship by remember(friendshipId) { mutableStateOf(initialEntry) }
    var messages by remember(friendshipId) { mutableStateOf<List<FriendMessage>>(emptyList()) }
    var displayItems by remember(friendshipId) { mutableStateOf<List<FriendDisplayMessage>>(emptyList()) }
    var nextRecallExpiryInstant by remember(friendshipId) { mutableStateOf<Instant?>(null) }
    var hasMoreMessages by remember(friendshipId) { mutableStateOf(false) }
    var isLoading by remember(friendshipId) { mutableStateOf(false) }
    var isRefreshing by remember(friendshipId) { mutableStateOf(false) }
    var isLoadingOlder by remember(friendshipId) { mutableStateOf(false) }
    var olderMessagesJob by remember(friendshipId) { mutableStateOf<Job?>(null) }
    var olderMessagesGeneration by remember(friendshipId) { mutableIntStateOf(0) }
    var loadError by remember(friendshipId) { mutableStateOf<String?>(null) }
    var isUnavailable by remember(friendshipId) { mutableStateOf(false) }

    val boundUserId = remember(friendshipId) { appState.currentSession?.userId }
    var skipDraftSaveOnDispose by remember(friendshipId) { mutableStateOf(false) }

    val draftMirror = remember(friendshipId) {
        FriendDraftMirror(draftStore[friendshipId].orEmpty())
    }
    var composerDraftCommand by remember(friendshipId) {
        mutableStateOf<FriendComposerDraftCommand?>(null)
    }
    var composerDraftCommandNonce by remember(friendshipId) { mutableIntStateOf(0) }
    var pendingOutgoingMessages by remember(friendshipId) {
        mutableStateOf<List<LocalOutgoingMessage>>(emptyList())
    }
    var inFlightLocalMessageId by remember(friendshipId) { mutableStateOf<UUID?>(null) }
    var failedSendAttempt by remember(friendshipId) { mutableStateOf<FailedFriendSend?>(null) }
    var sendDrainJob by remember(friendshipId) { mutableStateOf<Job?>(null) }
    var activeRateLimitNotice by remember(friendshipId) { mutableStateOf<FriendRateLimitNotice?>(null) }
    var profanityBannerMessage by remember(friendshipId) { mutableStateOf<String?>(null) }
    var rateLimitShakeCount by remember(friendshipId) { mutableIntStateOf(0) }

    var activeReactionMessageId by remember(friendshipId) { mutableStateOf<String?>(null) }
    var activeReplyTarget by remember(friendshipId) { mutableStateOf<FriendMessageReply?>(null) }
    var highlightedMessageId by remember(friendshipId) { mutableStateOf<String?>(null) }
    var highlightPulseNonce by remember(friendshipId) { mutableIntStateOf(0) }
    val confirmedReactionsByMessageId = remember(friendshipId) {
        HashMap<String, List<FriendMessageReaction>>()
    }
    val desiredReactionByMessageId = remember(friendshipId) {
        HashMap<String, DesiredReactionTarget>()
    }
    val reactionJobsByMessageId = remember(friendshipId) {
        HashMap<String, Job>()
    }
    val reactionMutationEpochByMessageId = remember(friendshipId) {
        HashMap<String, Int>()
    }
    val recalledMessageIds = remember(friendshipId) {
        HashSet<String>()
    }
    val isScreenActive = remember(friendshipId) { AtomicBoolean(true) }
    var pendingRecallMessageId by remember(friendshipId) { mutableStateOf<String?>(null) }
    var recallingMessageIds by remember(friendshipId) { mutableStateOf<Set<String>>(emptySet()) }
    var recallClockInstant by remember(friendshipId) { mutableStateOf(Instant.now()) }

    val stableIdByServerMessageId = remember(friendshipId) { HashMap<String, String>() }
    var lastRealtimeSequence by remember(friendshipId) {
        mutableIntStateOf(appState.friendRealtime.eventSequence.value)
    }

    val outgoingTypingTracker = remember { OutgoingTypingTracker() }

    var hasUnseenReply by remember(friendshipId) { mutableStateOf(false) }
    var scrollRequest by remember(friendshipId) { mutableStateOf(FriendScrollRequest()) }
    var lastObservedScrollNonce by remember(friendshipId) { mutableIntStateOf(0) }
    var lastStableNearLatest by remember(friendshipId) { mutableStateOf(true) }
    var ignoreNextNearLatestDrop by remember(friendshipId) { mutableStateOf(false) }
    var pendingPrependAnchor by remember(friendshipId) { mutableStateOf<FriendPrependAnchor?>(null) }
    var prependAnchorNonce by remember(friendshipId) { mutableIntStateOf(0) }
    var previousViewportHeightPx by remember(friendshipId) { mutableIntStateOf(0) }
    var mutationEpoch by remember(friendshipId) { mutableIntStateOf(0) }
    var loadGeneration by remember(friendshipId) { mutableIntStateOf(0) }

    var showsProfile by remember(friendshipId) { mutableStateOf(false) }
    var isUnfriending by remember(friendshipId) { mutableStateOf(false) }
    var statusToast by remember(friendshipId) { mutableStateOf<StatusToastData?>(null) }
    var showsOfflinePill by remember(friendshipId) { mutableStateOf(false) }
    var needsReconnectRefresh by remember(friendshipId) { mutableStateOf(false) }
    var pendingEditFailedAttempt by remember(friendshipId) { mutableStateOf<FailedFriendSend?>(null) }
    var pendingDiscardFailedAttempt by remember(friendshipId) { mutableStateOf<FailedFriendSend?>(null) }
    var pendingGreetingTitle by remember(friendshipId) { mutableStateOf<String?>(null) }
    var lastObservedReconnectNonce by remember(friendshipId) { mutableIntStateOf(realtimeReconnectNonce) }

    val notificationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        notifications.refreshPermissionState()
        if (granted) {
            notifications.setNotificationsEnabled(enabled = true, session = appState.currentSession)
        }
    }

    val peerName = remember(friendship, initialEntry) {
        val candidate = friendship?.displayName ?: initialEntry?.displayName.orEmpty()
        candidate.trim().ifEmpty { "Trò chuyện" }
    }
    val peerFriendCode = remember(friendship, initialEntry) {
        (friendship?.friendCode ?: initialEntry?.friendCode.orEmpty()).trim()
    }
    val isActivelyViewingChat = isTabVisible && isActivityResumed
    val canSend = !isUnavailable && !isUnfriending && failedSendAttempt == null
    val showsWelcomeState = displayItems.isEmpty() &&
        !isLoading &&
        loadError == null &&
        !isUnavailable

    val nearLatestThresholdPx = remember(density) { with(density) { 64.dp.roundToPx() } }
    val isNearLatestState = remember(listState, nearLatestThresholdPx) {
        derivedStateOf {
            val layoutInfo = listState.layoutInfo
            val totalCount = layoutInfo.totalItemsCount
            if (totalCount == 0) {
                true
            } else {
                val lastVisible = layoutInfo.visibleItemsInfo.lastOrNull()
                when {
                    lastVisible == null -> true
                    lastVisible.index >= totalCount - 3 -> {
                        (lastVisible.offset + lastVisible.size) <= layoutInfo.viewportEndOffset + nearLatestThresholdPx
                    }
                    else -> false
                }
            }
        }
    }

    fun requestScrollToLatest(instant: Boolean = false) {
        scrollRequest = FriendScrollRequest(
            nonce = scrollRequest.nonce + 1,
            instant = instant,
        )
    }

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun canPersistPrivateDraft(expectedUserId: String? = boundUserId): Boolean =
        !skipDraftSaveOnDispose &&
            !isUnavailable &&
            appState.canPersistSensitiveDraft(expectedUserId)

    fun syncDraftToStore(
        targetId: String,
        text: String,
        expectedUserId: String? = boundUserId,
    ) {
        if (text.trim().isEmpty()) {
            draftStore.remove(targetId)
        } else if (canPersistPrivateDraft(expectedUserId)) {
            draftStore[targetId] = text
        }
    }

    fun dispatchComposerDraftCommand(
        text: String,
        requestFocus: Boolean = false,
    ) {
        val capped = CaseTextFormat.truncateUnicodeScalars(
            text = text,
            maxScalars = MAX_FRIEND_MESSAGE_SCALARS,
        )
        draftMirror.text = capped
        syncDraftToStore(friendshipId, capped)
        composerDraftCommandNonce += 1
        composerDraftCommand = FriendComposerDraftCommand(
            nonce = composerDraftCommandNonce,
            text = capped,
            requestFocus = requestFocus,
        )
    }

    fun rebuildDisplayItems(
        sourceMessages: List<FriendMessage> = messages,
        sourcePending: List<LocalOutgoingMessage> = pendingOutgoingMessages,
        sourceFailed: FailedFriendSend? = failedSendAttempt,
        sourceRecallClock: Instant = recallClockInstant,
    ) {
        val nowInstant = Instant.now()
        val zoneId = ZoneId.systemDefault()
        val serverCount = sourceMessages.size
        val hasFailed = sourceFailed != null
        val pendingStart = serverCount + if (hasFailed) 1 else 0
        val total = pendingStart + sourcePending.size

        fun instantAt(index: Int): Instant? = when {
            index < serverCount -> CaseTextFormat.parseTimestamp(sourceMessages[index].createdAt)
            sourceFailed != null && index == serverCount -> sourceFailed.message.createdAt
            else -> sourcePending[index - pendingStart].createdAt
        }

        val finalized = ArrayList<FriendDisplayMessage>(total)
        var earliestRecallExpiry: Instant? = null
        var currentInstant = if (total > 0) instantAt(0) else null
        var currentSegmentStart = if (total > 0) {
            startsFriendChatSegment(
                current = currentInstant,
                previous = null,
                zoneId = zoneId,
            )
        } else {
            false
        }

        for (index in 0 until total) {
            val nextInstant = if (index + 1 < total) instantAt(index + 1) else null
            val nextSegmentStart = if (index + 1 < total) {
                startsFriendChatSegment(
                    current = nextInstant,
                    previous = currentInstant,
                    zoneId = zoneId,
                )
            } else {
                false
            }
            val currentIsMine = if (index < serverCount) sourceMessages[index].isMine else true
            val previousIsMine = if (index > 0) {
                if (index - 1 < serverCount) sourceMessages[index - 1].isMine else true
            } else {
                null
            }
            val nextIsMine = if (index + 1 < total) {
                if (index + 1 < serverCount) sourceMessages[index + 1].isMine else true
            } else {
                null
            }
            val isFirstInRun = currentSegmentStart || previousIsMine != currentIsMine
            val isLastInRun = nextIsMine != currentIsMine || (index + 1 < total && nextSegmentStart)
            val marker = if (currentSegmentStart && currentInstant != null) {
                formatFriendChatSegmentLabel(
                    instant = currentInstant,
                    nowInstant = nowInstant,
                    zoneId = zoneId,
                )
            } else {
                null
            }

            if (index < serverCount) {
                val message = sourceMessages[index]
                val stableId = stableIdByServerMessageId[message.id] ?: message.id
                val orderedReactions = if (message.recalled || message.reactions.isEmpty()) {
                    emptyFriendReactions
                } else {
                    ImmutableFriendReactions(message.reactions)
                }
                val timestampLabel = currentInstant?.let { instant ->
                    CaseTextFormat.shortTimestamp(instant = instant, zoneId = zoneId)
                }.orEmpty()
                var canRecall = false
                if (message.isMine && !message.recalled && currentInstant != null) {
                    val expiry = currentInstant.plusSeconds(FriendMessage.recallWindowSeconds)
                    canRecall = !sourceRecallClock.isAfter(expiry)
                    if (expiry.isAfter(sourceRecallClock)) {
                        val currentEarliest = earliestRecallExpiry
                        if (currentEarliest == null || expiry.isBefore(currentEarliest)) {
                            earliestRecallExpiry = expiry
                        }
                    }
                }
                finalized.add(
                    FriendDisplayMessage(
                        id = stableId,
                        serverMessageId = message.id,
                        isMine = message.isMine,
                        senderName = if (message.isMine) {
                            "Bạn"
                        } else {
                            message.senderName.ifEmpty { peerName }
                        },
                        body = if (message.recalled) "" else message.body,
                        createdAt = currentInstant,
                        timestampLabel = timestampLabel,
                        isPending = false,
                        isQueuedBehindFailure = false,
                        isRecalled = message.recalled,
                        canRecall = canRecall,
                        localMessageId = null,
                        reactions = orderedReactions,
                        replyTo = if (message.recalled) null else message.replyTo,
                        isFirstItem = index == 0,
                        isFirstInRun = isFirstInRun,
                        isLastInRun = isLastInRun,
                        timestampMarker = marker,
                    ),
                )
            } else if (sourceFailed != null && index == serverCount) {
                val failedMessage = sourceFailed.message
                finalized.add(
                    FriendDisplayMessage(
                        id = failedMessage.stableDisplayId,
                        serverMessageId = null,
                        isMine = true,
                        senderName = "Bạn",
                        body = failedMessage.text,
                        createdAt = currentInstant,
                        timestampLabel = CaseTextFormat.shortTimestamp(
                            instant = failedMessage.createdAt,
                            zoneId = zoneId,
                        ),
                        isPending = false,
                        isQueuedBehindFailure = false,
                        isRecalled = false,
                        canRecall = false,
                        localMessageId = failedMessage.id,
                        reactions = emptyFriendReactions,
                        replyTo = failedMessage.replyTo,
                        isFirstItem = index == 0,
                        isFirstInRun = isFirstInRun,
                        isLastInRun = isLastInRun,
                        timestampMarker = marker,
                    ),
                )
            } else {
                val pending = sourcePending[index - pendingStart]
                finalized.add(
                    FriendDisplayMessage(
                        id = pending.stableDisplayId,
                        serverMessageId = null,
                        isMine = true,
                        senderName = "Bạn",
                        body = pending.text,
                        createdAt = currentInstant,
                        timestampLabel = CaseTextFormat.shortTimestamp(
                            instant = pending.createdAt,
                            zoneId = zoneId,
                        ),
                        isPending = true,
                        isQueuedBehindFailure = sourceFailed != null,
                        isRecalled = false,
                        canRecall = false,
                        localMessageId = pending.id,
                        reactions = emptyFriendReactions,
                        replyTo = pending.replyTo,
                        isFirstItem = index == 0,
                        isFirstInRun = isFirstInRun,
                        isLastInRun = isLastInRun,
                        timestampMarker = marker,
                    ),
                )
            }

            currentInstant = nextInstant
            currentSegmentStart = nextSegmentStart
        }

        val needsCachePrune = stableIdByServerMessageId.size > MAX_STABLE_ID_CACHE ||
            confirmedReactionsByMessageId.size > MAX_STABLE_ID_CACHE ||
            recalledMessageIds.size > MAX_STABLE_ID_CACHE ||
            reactionMutationEpochByMessageId.size > MAX_STABLE_ID_CACHE
        if (needsCachePrune) {
            val activeIds = HashSet<String>(sourceMessages.size * 2)
            for (message in sourceMessages) {
                activeIds.add(message.id)
            }
            if (stableIdByServerMessageId.size > MAX_STABLE_ID_CACHE) {
                stableIdByServerMessageId.keys.retainAll(activeIds)
            }
            if (confirmedReactionsByMessageId.size > MAX_STABLE_ID_CACHE) {
                confirmedReactionsByMessageId.keys.retainAll { keyId ->
                    keyId in activeIds || reactionJobsByMessageId.containsKey(keyId)
                }
            }
            if (reactionMutationEpochByMessageId.size > MAX_STABLE_ID_CACHE) {
                reactionMutationEpochByMessageId.keys.retainAll { keyId ->
                    keyId in activeIds || reactionJobsByMessageId.containsKey(keyId)
                }
            }
            if (recalledMessageIds.size > MAX_STABLE_ID_CACHE) {
                val retainedRecalledIds = HashSet<String>(activeIds.size + 4)
                retainedRecalledIds.addAll(activeIds)
                for (message in sourceMessages) {
                    message.replyTo?.messageId?.let { replyId -> retainedRecalledIds.add(replyId) }
                }
                for (pending in sourcePending) {
                    pending.replyTo?.messageId?.let { replyId -> retainedRecalledIds.add(replyId) }
                }
                sourceFailed?.message?.replyTo?.messageId?.let { replyId ->
                    retainedRecalledIds.add(replyId)
                }
                activeReplyTarget?.messageId?.let { replyId -> retainedRecalledIds.add(replyId) }
                recalledMessageIds.retainAll(retainedRecalledIds)
            }
        }

        nextRecallExpiryInstant = earliestRecallExpiry
        displayItems = finalized
    }

    fun recordConfirmedReactions(serverMessages: List<FriendMessage>) {
        for (message in serverMessages) {
            if (message.recalled) {
                reactionJobsByMessageId.remove(message.id)?.cancel()
                desiredReactionByMessageId.remove(message.id)
                confirmedReactionsByMessageId.remove(message.id)
            } else if (!reactionJobsByMessageId.containsKey(message.id)) {
                confirmedReactionsByMessageId[message.id] = FriendReactionPalette.ordered(message.reactions)
            }
        }
    }

    fun preservingInFlightReactions(
        serverMessages: List<FriendMessage>,
        snapshotEpoch: Int,
    ): List<FriendMessage> {
        if (
            reactionJobsByMessageId.isEmpty() &&
            recalledMessageIds.isEmpty() &&
            reactionMutationEpochByMessageId.isEmpty()
        ) {
            return serverMessages.map(::normalizeIncomingFriendMessage)
        }
        val localById = HashMap<String, FriendMessage>()
        for (message in messages) {
            localById[message.id] = message
        }
        return serverMessages.map { rawMessage ->
            val message = normalizeIncomingFriendMessage(rawMessage)
            val sanitizedReply = message.replyTo?.let { reply ->
                if (!reply.recalled && reply.messageId in recalledMessageIds) {
                    reply.copy(body = "", recalled = true)
                } else {
                    reply
                }
            }
            val baseMessage = if (sanitizedReply != message.replyTo) {
                message.copy(replyTo = sanitizedReply)
            } else {
                message
            }
            if (baseMessage.recalled) {
                baseMessage
            } else if (baseMessage.id in recalledMessageIds) {
                val localRecalled = localById[baseMessage.id]
                baseMessage.copy(
                    body = "",
                    recalled = true,
                    recalledAt = localRecalled?.recalledAt ?: baseMessage.recalledAt,
                    reactions = emptyList(),
                    replyTo = null,
                )
            } else if (reactionJobsByMessageId.containsKey(baseMessage.id)) {
                val localReactions = localById[baseMessage.id]?.reactions
                if (localReactions != null) baseMessage.copy(reactions = localReactions) else baseMessage
            } else if ((reactionMutationEpochByMessageId[baseMessage.id] ?: 0) > snapshotEpoch) {
                val confirmedReactions = confirmedReactionsByMessageId[baseMessage.id]
                if (confirmedReactions != null) baseMessage.copy(reactions = confirmedReactions) else baseMessage
            } else {
                baseMessage
            }
        }
    }

    fun patchReactionsInPlace(messageId: String, reactions: List<FriendMessageReaction>) {
        val ordered = FriendReactionPalette.ordered(reactions)
        val messageIndex = messages.indexOfFirst { message -> message.id == messageId }
        if (messageIndex >= 0 && !messages[messageIndex].recalled) {
            val updatedMessages = messages.toMutableList()
            updatedMessages[messageIndex] = updatedMessages[messageIndex].copy(reactions = ordered)
            messages = updatedMessages
        }
        val displayIndex = displayItems.indexOfFirst { item -> item.serverMessageId == messageId }
        if (displayIndex >= 0 && !displayItems[displayIndex].isRecalled) {
            val updatedDisplay = displayItems.toMutableList()
            updatedDisplay[displayIndex] = updatedDisplay[displayIndex].copy(
                reactions = if (ordered.isEmpty()) emptyFriendReactions else ImmutableFriendReactions(ordered),
            )
            displayItems = updatedDisplay
        }
    }

    fun applyRecalledMessageInPlace(
        messageId: String,
        recalledAt: String?,
        isLatestHint: Boolean,
    ) {
        recalledMessageIds.add(messageId)
        reactionJobsByMessageId.remove(messageId)?.cancel()
        desiredReactionByMessageId.remove(messageId)
        confirmedReactionsByMessageId.remove(messageId)
        reactionMutationEpochByMessageId.remove(messageId)
        if (activeReactionMessageId == messageId) {
            activeReactionMessageId = null
        }
        if (activeReplyTarget?.messageId == messageId) {
            activeReplyTarget = null
        }
        if (pendingRecallMessageId == messageId) {
            pendingRecallMessageId = null
        }

        val isLatestLoaded = messages.lastOrNull()?.id == messageId
        var messagesMutated = false
        val nextMessages = messages.map { existing ->
            if (existing.id == messageId) {
                val resolvedRecalledAt = recalledAt ?: existing.recalledAt
                val updated = FriendMessage(
                    id = existing.id,
                    friendshipId = existing.friendshipId,
                    isMine = existing.isMine,
                    senderName = existing.senderName,
                    body = "",
                    createdAt = existing.createdAt,
                    recalled = true,
                    recalledAt = resolvedRecalledAt,
                    reactions = emptyList(),
                    replyTo = null,
                )
                if (existing != updated) {
                    messagesMutated = true
                }
                updated
            } else if (existing.replyTo?.messageId == messageId && !existing.replyTo.recalled) {
                messagesMutated = true
                existing.copy(
                    replyTo = existing.replyTo.copy(
                        body = "",
                        recalled = true,
                    ),
                )
            } else {
                existing
            }
        }
        var nextPending = pendingOutgoingMessages
        if (nextPending.any { pending -> pending.replyTo?.messageId == messageId }) {
            nextPending = nextPending.map { pending ->
                if (pending.replyTo?.messageId == messageId) {
                    pending.copy(replyTo = null)
                } else {
                    pending
                }
            }
            pendingOutgoingMessages = nextPending
            messagesMutated = true
        }
        var nextFailed = failedSendAttempt
        if (nextFailed != null && nextFailed.message.replyTo?.messageId == messageId) {
            nextFailed = nextFailed.copy(
                message = nextFailed.message.copy(replyTo = null),
            )
            failedSendAttempt = nextFailed
            messagesMutated = true
        }
        if (messagesMutated) {
            messages = nextMessages
            rebuildDisplayItems(
                sourceMessages = nextMessages,
                sourcePending = nextPending,
                sourceFailed = nextFailed,
            )
        }

        val currentFriendship = friendship
        if ((isLatestHint || isLatestLoaded) && currentFriendship != null) {
            val nextUpdatedAt = recalledAt ?: currentFriendship.updatedAt
            val updatedFriendship = currentFriendship.copy(
                lastMessageBody = "",
                lastMessageRecalled = true,
                updatedAt = nextUpdatedAt,
            )
            if (currentFriendship != updatedFriendship) {
                friendship = updatedFriendship
                currentOnFriendUpdated(updatedFriendship)
            }
        }
    }

    fun triggerRateLimitShake() {
        rateLimitShakeCount += 1
        AppHaptics.error(view)
    }

    fun showRateLimitCooldown(incoming: FriendRateLimitNotice) {
        triggerRateLimitShake()
        activeRateLimitNotice = incoming.mergedWith(activeRateLimitNotice)
    }

    fun clearRateLimitCooldown() {
        activeRateLimitNotice = null
    }

    fun stopOutgoingTyping(sendFalseIfActive: Boolean) {
        outgoingTypingTracker.stopJob?.cancel()
        outgoingTypingTracker.stopJob = null
        val activeTarget = outgoingTypingTracker.friendshipId
        outgoingTypingTracker.friendshipId = null
        outgoingTypingTracker.lastTypingTrueSentElapsedMs = Long.MIN_VALUE
        if (!sendFalseIfActive || activeTarget == null) {
            return
        }
        val auth = appState.currentSession ?: return
        appState.launchSessionTask {
            try {
                appState.api.sendFriendTyping(
                    friendshipId = activeTarget,
                    isTyping = false,
                    auth = auth,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
            }
        }
    }

    fun handleOutgoingTypingActivity(isTyping: Boolean) {
        val auth = appState.currentSession
        if (isUnavailable || isUnfriending || auth == null) {
            return
        }
        if (!isTyping) {
            stopOutgoingTyping(sendFalseIfActive = true)
            return
        }

        outgoingTypingTracker.stopJob?.cancel()
        outgoingTypingTracker.stopJob = coroutineScope.launch {
            delay(OUTGOING_TYPING_STOP_DELAY_MS)
            stopOutgoingTyping(sendFalseIfActive = true)
        }

        val nowElapsedMs = friendMonotonicElapsedMs()
        val elapsedSinceLast = if (outgoingTypingTracker.lastTypingTrueSentElapsedMs == Long.MIN_VALUE) {
            Long.MAX_VALUE
        } else {
            nowElapsedMs - outgoingTypingTracker.lastTypingTrueSentElapsedMs
        }
        if (
            outgoingTypingTracker.friendshipId != friendshipId ||
            elapsedSinceLast >= OUTGOING_TYPING_THROTTLE_MS
        ) {
            outgoingTypingTracker.friendshipId = friendshipId
            outgoingTypingTracker.lastTypingTrueSentElapsedMs = nowElapsedMs
            val targetId = friendshipId
            coroutineScope.launch {
                try {
                    appState.api.sendFriendTyping(
                        friendshipId = targetId,
                        isTyping = true,
                        auth = auth,
                    )
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (_: Exception) {
                }
            }
        }
    }

    fun syncActiveNotificationThread() {
        if (isActivityResumed && currentIsTabVisible && appState.currentSession != null && !isUnavailable) {
            notifications.setActiveThread(MessageThreadKey.Friend(friendshipId))
        } else {
            notifications.clearActiveThread(MessageThreadKey.Friend(friendshipId))
        }
    }

    fun markLatestLoadedMessageSeenIfVisible() {
        if (!isActivityResumed || !currentIsTabVisible || isUnavailable || appState.currentSession == null) {
            return
        }
        val latestMessage = messages.lastOrNull()
        val latestAt = latestMessage?.createdAt ?: friendship?.lastMessageAt
        val latestId = latestMessage?.id
        if (latestAt != null || latestId != null) {
            notifications.markFriendSeen(
                friendshipId = friendshipId,
                lastMessageAt = latestAt,
                latestMessageId = latestId,
            )
        }
    }

    fun resolveFriendshipSnapshot(
        snapshot: FriendEntry,
        latestMessage: FriendMessage?,
    ): FriendEntry {
        if (latestMessage == null) {
            return snapshot
        }
        val snapshotLastAt = snapshot.lastMessageAt
        val latestInstant = CaseTextFormat.parseTimestamp(latestMessage.createdAt)
        val snapshotInstant = snapshotLastAt?.let { raw -> CaseTextFormat.parseTimestamp(raw) }
        val shouldPreferLatest = if (latestInstant != null && snapshotInstant != null) {
            latestInstant.isAfter(snapshotInstant) ||
                (latestInstant == snapshotInstant && latestMessage.recalled != (snapshot.lastMessageRecalled == true))
        } else {
            snapshotLastAt == null
        }
        if (!shouldPreferLatest) {
            return snapshot
        }
        return snapshot.copy(
            lastMessageBody = if (latestMessage.recalled) "" else latestMessage.body,
            lastMessageAt = latestMessage.createdAt,
            lastMessageRecalled = if (latestMessage.recalled) true else null,
            updatedAt = latestMessage.recalledAt ?: latestMessage.createdAt,
        )
    }

    suspend fun loadMessages(
        showSpinner: Boolean,
        isBackgroundPoll: Boolean = false,
        incremental: Boolean = false,
        isUserRefresh: Boolean = false,
    ): Boolean {
        val expectedUserId = appState.currentSession?.userId ?: return true
        val targetFriendshipId = friendshipId
        val epochAtStart = mutationEpoch
        val activeGeneration = if (!isBackgroundPoll) {
            loadGeneration += 1
            if (showSpinner) {
                isLoading = true
            }
            if (isUserRefresh) {
                isRefreshing = true
            }
            loadError = null
            loadGeneration
        } else {
            loadGeneration
        }

        val afterMessageId = if (incremental) messages.lastOrNull()?.id else null

        try {
            val response = appState.authorized { auth ->
                appState.api.listFriendMessages(
                    friendshipId = targetFriendshipId,
                    limit = 100,
                    afterId = afterMessageId,
                    auth = auth,
                )
            }
            if (
                appState.currentSession?.userId != expectedUserId ||
                friendshipId != targetFriendshipId ||
                activeGeneration != loadGeneration
            ) {
                return true
            }

            val snapshotMessages = preservingInFlightReactions(
                serverMessages = response.messages,
                snapshotEpoch = epochAtStart,
            )
            recordConfirmedReactions(snapshotMessages)
            val previousLast = messages.lastOrNull()
            val previousLastId = previousLast?.id
            val previousIds = messages.mapTo(HashSet()) { message -> message.id }
            val hadLoadedMessages = messages.isNotEmpty()

            val activeInFlightId = inFlightLocalMessageId
            if (activeInFlightId != null && pendingOutgoingMessages.isNotEmpty()) {
                val inFlightPending = pendingOutgoingMessages.firstOrNull { pending ->
                    pending.id == activeInFlightId
                }
                if (inFlightPending != null) {
                    val matchedServerMessage = snapshotMessages.firstOrNull { serverMsg ->
                        if (!serverMsg.isMine || serverMsg.id in previousIds) {
                            return@firstOrNull false
                        }
                        if (serverMsg.body != inFlightPending.text) {
                            return@firstOrNull false
                        }
                        if (serverMsg.replyTo?.messageId != inFlightPending.replyTo?.messageId) {
                            return@firstOrNull false
                        }
                        val serverInstant = CaseTextFormat.parseTimestamp(serverMsg.createdAt)
                        serverInstant == null ||
                            Duration.between(inFlightPending.createdAt, serverInstant).abs().seconds <= 60L
                    }
                    if (matchedServerMessage != null) {
                        stableIdByServerMessageId[matchedServerMessage.id] = inFlightPending.stableDisplayId
                        spamGuard.recordSent(inFlightPending.text)
                        pendingOutgoingMessages = pendingOutgoingMessages.filterNot { item ->
                            item.id == inFlightPending.id
                        }
                        if (inFlightLocalMessageId == inFlightPending.id) {
                            inFlightLocalMessageId = null
                        }
                    }
                }
            }

            if (!afterMessageId.isNullOrEmpty()) {
                val incomingNew = snapshotMessages.filter { message -> message.id !in previousIds }
                val updatedMessages = when {
                    incomingNew.isEmpty() -> messages
                    epochAtStart == mutationEpoch -> messages + incomingNew
                    else -> sortFriendMessages(messages + incomingNew)
                }
                val resolvedFriendship = resolveFriendshipSnapshot(
                    snapshot = response.friendship,
                    latestMessage = updatedMessages.lastOrNull(),
                )
                val friendshipChanged = friendship != resolvedFriendship
                if (friendshipChanged) {
                    friendship = resolvedFriendship
                    currentOnFriendUpdated(resolvedFriendship)
                }
                val latestMerged = updatedMessages.lastOrNull()
                if (isActivelyViewingChat) {
                    notifications.markFriendSeen(
                        friendshipId = targetFriendshipId,
                        lastMessageAt = resolvedFriendship.lastMessageAt ?: latestMerged?.createdAt,
                        latestMessageId = latestMerged?.id,
                    )
                }
                if (incomingNew.isNotEmpty()) {
                    messages = updatedMessages
                    rebuildDisplayItems(sourceMessages = updatedMessages)
                } else if (friendshipChanged) {
                    rebuildDisplayItems()
                }
                val newest = incomingNew.lastOrNull()
                if (newest != null && newest.id != previousLastId) {
                    if (!hadLoadedMessages || isNearLatestState.value) {
                        requestScrollToLatest(instant = !hadLoadedMessages)
                    } else {
                        hasUnseenReply = true
                    }
                    if (isBackgroundPoll && !newest.isMine && isActivelyViewingChat) {
                        AppHaptics.lightImpact(view)
                        notifications.playIncomingPop()
                    }
                }
                loadError = null
                return true
            }

            val responseIds = snapshotMessages.mapTo(HashSet()) { message -> message.id }
            val hasOverlap = messages.any { message -> message.id in responseIds }
            val shouldRetainOlder = hasOverlap || response.hasMore != true
            val firstSnapshot = snapshotMessages.firstOrNull()
            val olderRetained: List<FriendMessage>
            val newerRetained: List<FriendMessage>
            if (firstSnapshot != null) {
                val firstSnapshotInstant = CaseTextFormat.parseTimestamp(firstSnapshot.createdAt)
                    ?: Instant.MIN
                olderRetained = if (shouldRetainOlder) {
                    messages.filter { candidate ->
                        if (candidate.id in responseIds) {
                            false
                        } else {
                            val candidateInstant = CaseTextFormat.parseTimestamp(candidate.createdAt)
                                ?: Instant.MIN
                            isFriendMessageOrderedBefore(
                                lhs = candidate,
                                lhsInstant = candidateInstant,
                                rhs = firstSnapshot,
                                rhsInstant = firstSnapshotInstant,
                            )
                        }
                    }
                } else {
                    emptyList()
                }
                newerRetained = if (epochAtStart != mutationEpoch) {
                    messages.filter { candidate ->
                        if (candidate.id in responseIds) {
                            false
                        } else {
                            val candidateInstant = CaseTextFormat.parseTimestamp(candidate.createdAt)
                                ?: Instant.MIN
                            !isFriendMessageOrderedBefore(
                                lhs = candidate,
                                lhsInstant = candidateInstant,
                                rhs = firstSnapshot,
                                rhsInstant = firstSnapshotInstant,
                            )
                        }
                    }
                } else {
                    emptyList()
                }
            } else {
                olderRetained = emptyList()
                newerRetained = if (epochAtStart != mutationEpoch) messages else emptyList()
            }

            val mergedMessages = if (newerRetained.isEmpty()) {
                olderRetained + snapshotMessages
            } else {
                olderRetained + sortFriendMessages(snapshotMessages + newerRetained)
            }

            val messagesChanged = messages != mergedMessages
            if (olderRetained.isEmpty() && response.hasMore != null) {
                hasMoreMessages = response.hasMore
            }
            val resolvedFriendship = resolveFriendshipSnapshot(
                snapshot = response.friendship,
                latestMessage = mergedMessages.lastOrNull(),
            )
            val friendshipChanged = friendship != resolvedFriendship
            if (friendshipChanged) {
                friendship = resolvedFriendship
                currentOnFriendUpdated(resolvedFriendship)
            }
            if (isActivelyViewingChat) {
                notifications.markFriendSeen(
                    friendshipId = targetFriendshipId,
                    lastMessageAt = resolvedFriendship.lastMessageAt ?: mergedMessages.lastOrNull()?.createdAt,
                    latestMessageId = mergedMessages.lastOrNull()?.id,
                )
            }
            if (messagesChanged) {
                messages = mergedMessages
                rebuildDisplayItems(sourceMessages = mergedMessages)
            } else if (friendshipChanged) {
                rebuildDisplayItems()
            }
            val newest = mergedMessages.lastOrNull()
            if (newest != null && newest.id != previousLastId) {
                if (!hadLoadedMessages || isNearLatestState.value) {
                    requestScrollToLatest(instant = !hadLoadedMessages)
                } else {
                    hasUnseenReply = true
                }
                if (isBackgroundPoll && !newest.isMine && isActivelyViewingChat) {
                    AppHaptics.lightImpact(view)
                    notifications.playIncomingPop()
                }
            } else if (messagesChanged && isNearLatestState.value) {
                requestScrollToLatest(instant = false)
            }
            loadError = null
            return true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (apiError: ApiError) {
            if (
                appState.currentSession?.userId != expectedUserId ||
                friendshipId != targetFriendshipId ||
                activeGeneration != loadGeneration
            ) {
                return true
            }
            if (apiError is ApiError.Server && apiError.statusCode == 404) {
                isUnavailable = true
                loadError = UNAVAILABLE_FRIENDSHIP_MESSAGE
                return true
            }
            if (
                apiError is ApiError.Server &&
                apiError.statusCode == 403 &&
                apiError.serverMessage.lowercase(Locale.ROOT).contains("friendship is not accepted")
            ) {
                isUnavailable = true
                loadError = NOT_FRIENDS_MESSAGE
                return true
            }
            if (!isBackgroundPoll || messages.isEmpty()) {
                loadError = apiError.message
            }
            return false
        } catch (error: Throwable) {
            if (
                appState.currentSession?.userId != expectedUserId ||
                friendshipId != targetFriendshipId ||
                activeGeneration != loadGeneration
            ) {
                return true
            }
            if (!isBackgroundPoll || messages.isEmpty()) {
                loadError = resolveFriendErrorMessage(error, appState)
            }
            return false
        } finally {
            if (!isBackgroundPoll && friendshipId == targetFriendshipId && activeGeneration == loadGeneration) {
                isLoading = false
            }
            if (isUserRefresh && friendshipId == targetFriendshipId && activeGeneration == loadGeneration) {
                isRefreshing = false
            }
        }
    }

    fun startLoadingOlderMessages() {
        if (isLoadingOlder || olderMessagesJob != null || !hasMoreMessages) {
            return
        }
        val oldestId = messages.firstOrNull()?.id ?: return
        val expectedUserId = appState.currentSession?.userId ?: return
        olderMessagesJob?.cancel()
        olderMessagesGeneration += 1
        val olderGen = olderMessagesGeneration
        val activeGen = loadGeneration
        val targetFriendshipId = friendshipId

        olderMessagesJob = coroutineScope.launch {
            isLoadingOlder = true
            loadError = null
            try {
                val response = appState.authorized { auth ->
                    appState.api.listFriendMessages(
                        friendshipId = targetFriendshipId,
                        limit = 100,
                        beforeId = oldestId,
                        auth = auth,
                    )
                }
                if (
                    appState.currentSession?.userId != expectedUserId ||
                    friendshipId != targetFriendshipId ||
                    activeGen != loadGeneration
                ) {
                    return@launch
                }
                hasMoreMessages = response.hasMore ?: false
                val existingIds = messages.mapTo(HashSet()) { message -> message.id }
                val older = response.messages
                    .filter { message -> message.id !in existingIds }
                    .map(::normalizeIncomingFriendMessage)
                if (older.isEmpty()) {
                    return@launch
                }
                val displayIdSet = displayItems.mapTo(HashSet()) { item -> item.id }
                val firstVisibleDisplayInfo = listState.layoutInfo.visibleItemsInfo.firstOrNull { info ->
                    val key = info.key as? String
                    key != null && key in displayIdSet
                }
                val anchorKey = (firstVisibleDisplayInfo?.key as? String)
                    ?: displayItems.firstOrNull()?.id
                val anchorOffset = if (firstVisibleDisplayInfo != null) {
                    (-firstVisibleDisplayInfo.offset).coerceAtLeast(0)
                } else {
                    0
                }
                recordConfirmedReactions(older)
                mutationEpoch += 1
                val updatedMessages = older + messages
                messages = updatedMessages
                rebuildDisplayItems(sourceMessages = updatedMessages)
                if (anchorKey != null) {
                    prependAnchorNonce += 1
                    pendingPrependAnchor = FriendPrependAnchor(
                        nonce = prependAnchorNonce,
                        itemKey = anchorKey,
                        scrollOffset = anchorOffset,
                    )
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Throwable) {
                if (
                    appState.currentSession?.userId != expectedUserId ||
                    friendshipId != targetFriendshipId ||
                    activeGen != loadGeneration
                ) {
                    return@launch
                }
                loadError = resolveFriendErrorMessage(error, appState)
            } finally {
                if (olderMessagesGeneration == olderGen) {
                    isLoadingOlder = false
                    olderMessagesJob = null
                }
            }
        }
    }

    fun ensureSendQueueDraining() {
        if (sendDrainJob != null) {
            return
        }
        val expectedUserId = appState.currentSession?.userId ?: return
        val targetFriendshipId = friendshipId
        sendDrainJob = appState.launchSensitiveSessionTask(
            context = Dispatchers.Main.immediate,
            expectedUserId = expectedUserId,
        ) {
            try {
                while (isActive) {
                    val localMessage = pendingOutgoingMessages.firstOrNull()
                    if (
                        appState.currentSession?.userId != expectedUserId ||
                        friendshipId != targetFriendshipId ||
                        isUnavailable ||
                        failedSendAttempt != null ||
                        localMessage == null
                    ) {
                        break
                    }

                    inFlightLocalMessageId = localMessage.id
                    try {
                        val sentRaw = appState.authorized { auth ->
                            appState.api.sendFriendMessage(
                                friendshipId = targetFriendshipId,
                                body = localMessage.text,
                                auth = auth,
                                replyToMessageId = localMessage.replyTo?.messageId,
                            )
                        }
                        val sentNormalized = normalizeIncomingFriendMessage(sentRaw)
                        val sent = sentNormalized.replyTo?.let { reply ->
                            if (!reply.recalled && reply.messageId in recalledMessageIds) {
                                sentNormalized.copy(replyTo = reply.copy(body = "", recalled = true))
                            } else {
                                sentNormalized
                            }
                        } ?: sentNormalized
                        if (
                            appState.currentSession?.userId != expectedUserId ||
                            friendshipId != targetFriendshipId
                        ) {
                            break
                        }
                        if (inFlightLocalMessageId == localMessage.id) {
                            inFlightLocalMessageId = null
                        }
                        val stillPending = pendingOutgoingMessages.any { item -> item.id == localMessage.id }
                        if (stillPending) {
                            spamGuard.recordSent(localMessage.text)
                            if (isScreenActive.get()) {
                                notifications.playOutgoingSend()
                            }
                            mutationEpoch += 1
                            stableIdByServerMessageId[sent.id] = localMessage.stableDisplayId
                            val nextPending = pendingOutgoingMessages.filterNot { item ->
                                item.id == localMessage.id
                            }
                            pendingOutgoingMessages = nextPending
                            recordConfirmedReactions(listOf(sent))
                            val nextMessages = if (messages.any { message -> message.id == sent.id }) {
                                messages
                            } else {
                                messages + sent
                            }
                            messages = nextMessages
                            rebuildDisplayItems(
                                sourceMessages = nextMessages,
                                sourcePending = nextPending,
                            )
                        }
                        if (isScreenActive.get() && isNearLatestState.value) {
                            requestScrollToLatest(instant = false)
                        }
                        val currentEntry = friendship
                        if (currentEntry != null) {
                            val updatedEntry = currentEntry.copy(
                                lastMessageBody = sent.body,
                                lastMessageAt = sent.createdAt,
                                lastMessageRecalled = null,
                                updatedAt = sent.createdAt,
                            )
                            friendship = updatedEntry
                            currentOnFriendUpdated(updatedEntry)
                        } else if (!isScreenActive.get()) {
                            appState.bumpFriendsRefresh()
                        }
                        if (isScreenActive.get() && isActivelyViewingChat) {
                            notifications.markFriendSeen(
                                friendshipId = targetFriendshipId,
                                lastMessageAt = sent.createdAt,
                                latestMessageId = sent.id,
                            )
                        }
                    } catch (cancellation: CancellationException) {
                        if (inFlightLocalMessageId == localMessage.id) {
                            inFlightLocalMessageId = null
                        }
                        throw cancellation
                    } catch (apiError: ApiError) {
                        if (
                            appState.currentSession?.userId != expectedUserId ||
                            friendshipId != targetFriendshipId
                        ) {
                            break
                        }
                        if (inFlightLocalMessageId == localMessage.id) {
                            inFlightLocalMessageId = null
                        }
                        val wasStillPending = pendingOutgoingMessages.any { item ->
                            item.id == localMessage.id
                        }
                        if (!wasStillPending) {
                            if (isUnavailable) {
                                break
                            }
                            continue
                        }
                        val remainingPending = pendingOutgoingMessages.filterNot { item ->
                            item.id == localMessage.id
                        }
                        if (apiError is ApiError.ProfanityBlocked) {
                            pendingOutgoingMessages = remainingPending
                            profanityBannerMessage = apiError.message
                            rebuildDisplayItems(sourcePending = remainingPending)
                            if (draftMirror.text.trim().isEmpty()) {
                                if (activeReplyTarget == null) {
                                    activeReplyTarget = localMessage.replyTo?.takeUnless { target ->
                                        target.recalled || target.messageId in recalledMessageIds
                                    }
                                }
                                if (isScreenActive.get()) {
                                    dispatchComposerDraftCommand(
                                        text = localMessage.text,
                                        requestFocus = true,
                                    )
                                } else {
                                    draftMirror.text = localMessage.text
                                    syncDraftToStore(
                                        targetId = targetFriendshipId,
                                        text = localMessage.text,
                                        expectedUserId = expectedUserId,
                                    )
                                }
                            }
                            if (isScreenActive.get()) {
                                triggerRateLimitShake()
                            }
                            if (remainingPending.isNotEmpty()) {
                                continue
                            }
                            break
                        }
                        if (apiError is ApiError.Server && apiError.statusCode == 404) {
                            isUnavailable = true
                            loadError = UNAVAILABLE_FRIENDSHIP_MESSAGE
                            activeReplyTarget = null
                            pendingOutgoingMessages = emptyList()
                            rebuildDisplayItems(sourcePending = emptyList())
                            break
                        }
                        if (
                            apiError is ApiError.Server &&
                            apiError.statusCode == 403 &&
                            apiError.serverMessage.lowercase(Locale.ROOT).contains("friendship is not accepted")
                        ) {
                            isUnavailable = true
                            loadError = NOT_FRIENDS_MESSAGE
                            activeReplyTarget = null
                            pendingOutgoingMessages = emptyList()
                            rebuildDisplayItems(sourcePending = emptyList())
                            break
                        }
                        if (apiError.isRateLimited) {
                            val waitSeconds = (apiError.retryAfter ?: 5).coerceIn(2, 15)
                            spamGuard.applyServerCooldown(waitSeconds)
                            val nowElapsedMs = friendMonotonicElapsedMs()
                            showRateLimitCooldown(
                                FriendRateLimitNotice(
                                    message = SERVER_RATE_LIMIT_SUMMARY,
                                    expiresAtElapsedMs = nowElapsedMs + waitSeconds * 1_000L,
                                    totalSeconds = waitSeconds,
                                ),
                            )
                        }
                        val isUnavailableReplyTarget = apiError is ApiError.Server &&
                            apiError.statusCode == 400 &&
                            apiError.serverMessage.lowercase(Locale.ROOT).contains("reply target unavailable")
                        val failedMessage = if (
                            isUnavailableReplyTarget ||
                            localMessage.replyTo?.messageId in recalledMessageIds
                        ) {
                            localMessage.copy(replyTo = null)
                        } else {
                            localMessage
                        }
                        pendingOutgoingMessages = remainingPending
                        val nextFailed = FailedFriendSend(
                            message = failedMessage,
                            error = apiError.message,
                        )
                        failedSendAttempt = nextFailed
                        if (!isScreenActive.get() && draftStore[targetFriendshipId].isNullOrBlank()) {
                            syncDraftToStore(
                                targetId = targetFriendshipId,
                                text = localMessage.text,
                                expectedUserId = expectedUserId,
                            )
                        }
                        rebuildDisplayItems(
                            sourcePending = remainingPending,
                            sourceFailed = nextFailed,
                        )
                        break
                    } catch (error: Throwable) {
                        if (
                            appState.currentSession?.userId != expectedUserId ||
                            friendshipId != targetFriendshipId
                        ) {
                            break
                        }
                        if (inFlightLocalMessageId == localMessage.id) {
                            inFlightLocalMessageId = null
                        }
                        val wasStillPending = pendingOutgoingMessages.any { item ->
                            item.id == localMessage.id
                        }
                        if (!wasStillPending) {
                            if (isUnavailable) {
                                break
                            }
                            continue
                        }
                        val remainingPending = pendingOutgoingMessages.filterNot { item ->
                            item.id == localMessage.id
                        }
                        pendingOutgoingMessages = remainingPending
                        val failedMessage = if (localMessage.replyTo?.messageId in recalledMessageIds) {
                            localMessage.copy(replyTo = null)
                        } else {
                            localMessage
                        }
                        val nextFailed = FailedFriendSend(
                            message = failedMessage,
                            error = resolveFriendErrorMessage(error, appState),
                        )
                        failedSendAttempt = nextFailed
                        if (!isScreenActive.get() && draftStore[targetFriendshipId].isNullOrBlank()) {
                            syncDraftToStore(
                                targetId = targetFriendshipId,
                                text = localMessage.text,
                                expectedUserId = expectedUserId,
                            )
                        }
                        rebuildDisplayItems(
                            sourcePending = remainingPending,
                            sourceFailed = nextFailed,
                        )
                        break
                    }
                }
            } finally {
                if (friendshipId == targetFriendshipId && appState.currentSession?.userId == expectedUserId) {
                    inFlightLocalMessageId = null
                    sendDrainJob = null
                }
            }
        }
    }

    fun startSending(text: String): Boolean {
        val trimmed = text.trim()
        if (trimmed.isEmpty() || !canSend || appState.currentSession?.userId == null) {
            return false
        }
        when (val spamCheck = spamGuard.evaluate(text = trimmed, bypassUrgent = false)) {
            is SpamCheckResult.Blocked -> {
                val seconds = spamCheck.retryAfterSeconds.coerceAtLeast(1)
                val nowElapsedMs = friendMonotonicElapsedMs()
                showRateLimitCooldown(
                    FriendRateLimitNotice(
                        message = extractCooldownSummary(spamCheck.message),
                        expiresAtElapsedMs = nowElapsedMs + seconds * 1_000L,
                        totalSeconds = seconds,
                    ),
                )
                return false
            }

            SpamCheckResult.Allowed -> Unit
        }
        clearRateLimitCooldown()
        profanityBannerMessage = null
        activeReactionMessageId = null
        stopOutgoingTyping(sendFalseIfActive = false)

        val replyTarget = activeReplyTarget?.takeUnless { target ->
            target.recalled || target.messageId in recalledMessageIds
        }
        activeReplyTarget = null
        val localMessage = LocalOutgoingMessage(
            text = trimmed,
            replyTo = replyTarget,
        )
        failedSendAttempt = null
        val nextPending = pendingOutgoingMessages + localMessage
        pendingOutgoingMessages = nextPending
        rebuildDisplayItems(
            sourcePending = nextPending,
            sourceFailed = null,
        )
        hasUnseenReply = false
        requestScrollToLatest(instant = false)
        ensureSendQueueDraining()
        return true
    }

    fun retryFailedSend(attempt: FailedFriendSend) {
        if (isUnavailable || isUnfriending) {
            return
        }
        when (val spamCheck = spamGuard.evaluate(text = attempt.message.text, bypassUrgent = false)) {
            is SpamCheckResult.Blocked -> {
                val seconds = spamCheck.retryAfterSeconds.coerceAtLeast(1)
                val nowElapsedMs = friendMonotonicElapsedMs()
                showRateLimitCooldown(
                    FriendRateLimitNotice(
                        message = extractCooldownSummary(spamCheck.message),
                        expiresAtElapsedMs = nowElapsedMs + seconds * 1_000L,
                        totalSeconds = seconds,
                    ),
                )
                return
            }

            SpamCheckResult.Allowed -> Unit
        }
        clearRateLimitCooldown()
        profanityBannerMessage = null
        failedSendAttempt = null
        val nextPending = listOf(attempt.message) + pendingOutgoingMessages
        pendingOutgoingMessages = nextPending
        rebuildDisplayItems(
            sourcePending = nextPending,
            sourceFailed = null,
        )
        ensureSendQueueDraining()
    }

    fun restoreFailedAttemptToComposer(attempt: FailedFriendSend) {
        val restoredText = attempt.message.text
        val restoredReply = attempt.message.replyTo?.takeUnless { target ->
            target.recalled || target.messageId in recalledMessageIds
        }
        failedSendAttempt = null
        activeReplyTarget = restoredReply
        rebuildDisplayItems(sourceFailed = null)
        dispatchComposerDraftCommand(
            text = restoredText,
            requestFocus = true,
        )
        requestScrollToLatest(instant = false)
        if (pendingOutgoingMessages.isNotEmpty()) {
            ensureSendQueueDraining()
        }
    }

    fun toggleReaction(emoji: String, messageId: String) {
        val expectedUserId = appState.currentSession?.userId ?: return
        val currentIndex = messages.indexOfFirst { message -> message.id == messageId }
        if (isUnavailable || currentIndex < 0 || messages[currentIndex].recalled) {
            return
        }
        val currentReactions = messages[currentIndex].reactions
        if (!confirmedReactionsByMessageId.containsKey(messageId)) {
            confirmedReactionsByMessageId[messageId] = FriendReactionPalette.ordered(currentReactions)
        }
        val currentMyReaction = currentReactions.firstOrNull { item -> item.reactedByMe }?.emoji
        val nextDesired = if (currentMyReaction == emoji) {
            DesiredReactionTarget.None
        } else {
            DesiredReactionTarget.Emoji(emoji)
        }
        desiredReactionByMessageId[messageId] = nextDesired

        val optimistic = FriendReactionPalette.applyingOptimisticToggle(
            emoji = emoji,
            current = currentReactions,
        )
        AppHaptics.lightImpact(view)
        patchReactionsInPlace(messageId = messageId, reactions = optimistic)

        if (reactionJobsByMessageId.containsKey(messageId)) {
            return
        }

        val targetFriendshipId = friendshipId
        reactionJobsByMessageId[messageId] = appState.launchSessionTask(Dispatchers.Main.immediate) {
            try {
                while (isActive) {
                    val desiredTarget = desiredReactionByMessageId[messageId]
                    if (
                        appState.currentSession?.userId != expectedUserId ||
                        friendshipId != targetFriendshipId ||
                        isUnavailable ||
                        desiredTarget == null
                    ) {
                        break
                    }
                    val confirmed = confirmedReactionsByMessageId[messageId].orEmpty()
                    val confirmedMyReaction = confirmed.firstOrNull { item -> item.reactedByMe }?.emoji
                    if (desiredTarget.emojiValue == confirmedMyReaction) {
                        patchReactionsInPlace(messageId = messageId, reactions = confirmed)
                        break
                    }
                    try {
                        val result = appState.authorized { auth ->
                            appState.api.toggleFriendMessageReaction(
                                friendshipId = targetFriendshipId,
                                messageId = messageId,
                                emoji = desiredTarget.requestPayload,
                                auth = auth,
                            )
                        }
                        if (
                            appState.currentSession?.userId != expectedUserId ||
                            friendshipId != targetFriendshipId
                        ) {
                            break
                        }
                        val serverReactions = FriendReactionPalette.ordered(result.reactions)
                        mutationEpoch += 1
                        reactionMutationEpochByMessageId[messageId] = mutationEpoch
                        confirmedReactionsByMessageId[messageId] = serverReactions
                        val serverMyReaction = serverReactions
                            .firstOrNull { item -> item.reactedByMe }
                            ?.emoji
                        val latestDesired = desiredReactionByMessageId[messageId]
                        if (latestDesired != null && latestDesired.emojiValue != serverMyReaction) {
                            continue
                        }
                        patchReactionsInPlace(messageId = messageId, reactions = serverReactions)
                        break
                    } catch (cancellation: CancellationException) {
                        throw cancellation
                    } catch (_: Throwable) {
                        if (
                            appState.currentSession?.userId != expectedUserId ||
                            friendshipId != targetFriendshipId
                        ) {
                            break
                        }
                        val rollback = confirmedReactionsByMessageId[messageId].orEmpty()
                        patchReactionsInPlace(messageId = messageId, reactions = rollback)
                        if (isScreenActive.get()) {
                            statusToast = StatusToastData(
                                message = "Không thể cập nhật cảm xúc.",
                                tone = StatusToastTone.WARNING,
                            )
                        }
                        break
                    }
                }
            } finally {
                if (friendshipId == targetFriendshipId && appState.currentSession?.userId == expectedUserId) {
                    reactionJobsByMessageId.remove(messageId)
                    desiredReactionByMessageId.remove(messageId)
                }
            }
        }
    }

    suspend fun recallMessage(messageId: String) {
        val expectedUserId = appState.currentSession?.userId ?: return
        if (isUnavailable || messageId in recallingMessageIds) {
            return
        }
        val targetFriendshipId = friendshipId
        recallingMessageIds = recallingMessageIds + messageId
        mutationEpoch += 1
        try {
            val recalled = appState.authorized { auth ->
                appState.api.recallFriendMessage(
                    friendshipId = targetFriendshipId,
                    messageId = messageId,
                    auth = auth,
                )
            }
            if (appState.currentSession?.userId != expectedUserId || friendshipId != targetFriendshipId) {
                return
            }
            mutationEpoch += 1
            AppHaptics.lightImpact(view)
            applyRecalledMessageInPlace(
                messageId = messageId,
                recalledAt = recalled.recalledAt,
                isLatestHint = messages.lastOrNull()?.id == messageId,
            )
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (apiError: ApiError) {
            if (appState.currentSession?.userId != expectedUserId || friendshipId != targetFriendshipId) {
                return
            }
            if (
                apiError is ApiError.Server &&
                apiError.statusCode == 400 &&
                apiError.serverMessage.lowercase(Locale.ROOT).contains("recall window expired")
            ) {
                val nowClock = Instant.now()
                recallClockInstant = nowClock
                rebuildDisplayItems(sourceRecallClock = nowClock)
            }
            statusToast = StatusToastData(
                message = apiError.message,
                tone = StatusToastTone.WARNING,
            )
        } catch (error: Throwable) {
            if (appState.currentSession?.userId != expectedUserId || friendshipId != targetFriendshipId) {
                return
            }
            statusToast = StatusToastData(
                message = resolveFriendErrorMessage(error, appState),
                tone = StatusToastTone.WARNING,
            )
        } finally {
            recallingMessageIds = recallingMessageIds - messageId
        }
    }

    fun handleRealtimeIncomingMessage(rawIncoming: FriendMessage) {
        val normalizedIncoming = normalizeIncomingFriendMessage(rawIncoming)
        val incoming = normalizedIncoming.replyTo?.let { reply ->
            if (!reply.recalled && reply.messageId in recalledMessageIds) {
                normalizedIncoming.copy(replyTo = reply.copy(body = "", recalled = true))
            } else {
                normalizedIncoming
            }
        } ?: normalizedIncoming
        if (messages.any { existing -> existing.id == incoming.id }) {
            return
        }

        val activeLocalId = inFlightLocalMessageId
        val matchedIndex = if (incoming.isMine && activeLocalId != null) {
            pendingOutgoingMessages.indexOfFirst { pending ->
                pending.id == activeLocalId &&
                    pending.text == incoming.body &&
                    pending.replyTo?.messageId == incoming.replyTo?.messageId
            }
        } else {
            -1
        }

        if (matchedIndex >= 0) {
            val matched = pendingOutgoingMessages[matchedIndex]
            stableIdByServerMessageId[incoming.id] = matched.stableDisplayId
            spamGuard.recordSent(matched.text)
            if (isScreenActive.get()) {
                notifications.playOutgoingSend()
            }
            mutationEpoch += 1
            val nextPending = pendingOutgoingMessages.toMutableList().apply {
                removeAt(matchedIndex)
            }
            pendingOutgoingMessages = nextPending
            inFlightLocalMessageId = null
            recordConfirmedReactions(listOf(incoming))
            val nextMessages = messages + incoming
            messages = nextMessages
            rebuildDisplayItems(
                sourceMessages = nextMessages,
                sourcePending = nextPending,
            )
            if (isNearLatestState.value) {
                requestScrollToLatest(instant = false)
            }
        } else {
            val activeFailed = failedSendAttempt
            val matchedFailed = if (
                incoming.isMine &&
                activeFailed != null &&
                activeFailed.message.text == incoming.body &&
                activeFailed.message.replyTo?.messageId == incoming.replyTo?.messageId &&
                Duration.between(activeFailed.message.createdAt, Instant.now()).abs().seconds <= 60L
            ) {
                activeFailed
            } else {
                null
            }
            if (matchedFailed != null) {
                stableIdByServerMessageId[incoming.id] = matchedFailed.message.stableDisplayId
                spamGuard.recordSent(matchedFailed.message.text)
                if (isScreenActive.get()) {
                    notifications.playOutgoingSend()
                }
                failedSendAttempt = null
                mutationEpoch += 1
                recordConfirmedReactions(listOf(incoming))
                val nextMessages = messages + incoming
                messages = nextMessages
                rebuildDisplayItems(
                    sourceMessages = nextMessages,
                    sourceFailed = null,
                )
                if (isNearLatestState.value) {
                    requestScrollToLatest(instant = false)
                }
                if (pendingOutgoingMessages.isNotEmpty()) {
                    ensureSendQueueDraining()
                }
            } else {
                mutationEpoch += 1
                recordConfirmedReactions(listOf(incoming))
                val nextMessages = messages + incoming
                messages = nextMessages
                rebuildDisplayItems(sourceMessages = nextMessages)
                if (isNearLatestState.value) {
                    requestScrollToLatest(instant = false)
                } else {
                    hasUnseenReply = true
                }
                if (!incoming.isMine && isActivelyViewingChat) {
                    AppHaptics.lightImpact(view)
                    notifications.playIncomingPop()
                }
            }
        }

        val currentEntry = friendship
        if (currentEntry != null) {
            val updatedEntry = currentEntry.copy(
                lastMessageBody = if (incoming.recalled) "" else incoming.body,
                lastMessageAt = incoming.createdAt,
                lastMessageRecalled = if (incoming.recalled) true else null,
                updatedAt = incoming.createdAt,
            )
            friendship = updatedEntry
            currentOnFriendUpdated(updatedEntry)
        }
        if (isActivelyViewingChat) {
            notifications.markFriendSeen(
                friendshipId = friendshipId,
                lastMessageAt = incoming.createdAt,
                latestMessageId = incoming.id,
            )
        }
    }

    fun consumeRealtimeEvents() {
        val previousSequence = lastRealtimeSequence
        val result = appState.friendRealtime.eventsAfterWithGap(
            sequence = previousSequence,
            friendshipId = friendshipId,
        )
        val batch = result.events
        if (batch.isEmpty()) {
            if (result.gapDetected) {
                lastRealtimeSequence = appState.friendRealtime.eventSequence.value
                if (appState.currentSession != null && !isUnavailable) {
                    coroutineScope.launch {
                        loadMessages(showSpinner = false, isBackgroundPoll = true)
                    }
                }
            }
            return
        }
        lastRealtimeSequence = batch.last().sequence
        if (appState.currentSession == null) {
            return
        }

        var needsResync = result.gapDetected
        for (envelope in batch) {
            val event = envelope.event
            when (event.type) {
                "friend_message" -> {
                    val incoming = event.message ?: continue
                    val targetId = event.friendshipId ?: incoming.friendshipId
                    if (targetId == friendshipId) {
                        handleRealtimeIncomingMessage(incoming)
                    }
                }

                "friend_message_recalled" -> {
                    val targetId = event.friendshipId ?: event.message?.friendshipId ?: friendshipId
                    val targetMessageId = event.messageId ?: event.message?.id ?: continue
                    if (targetId == friendshipId) {
                        mutationEpoch += 1
                        applyRecalledMessageInPlace(
                            messageId = targetMessageId,
                            recalledAt = event.recalledAt ?: event.message?.recalledAt ?: event.createdAt,
                            isLatestHint = event.isLatestMessage == true,
                        )
                    }
                }

                "friend_reaction" -> {
                    val targetId = event.friendshipId ?: friendshipId
                    val targetMessageId = event.messageId ?: continue
                    if (targetId != friendshipId) {
                        continue
                    }
                    if (messages.firstOrNull { item -> item.id == targetMessageId }?.recalled == true) {
                        continue
                    }
                    val ordered = FriendReactionPalette.ordered(event.reactions.orEmpty())
                    mutationEpoch += 1
                    reactionMutationEpochByMessageId[targetMessageId] = mutationEpoch
                    confirmedReactionsByMessageId[targetMessageId] = ordered
                    if (!reactionJobsByMessageId.containsKey(targetMessageId)) {
                        patchReactionsInPlace(messageId = targetMessageId, reactions = ordered)
                    }
                }

                "friendship_updated" -> {
                    val matchesFriendship = event.friendshipId == friendshipId ||
                        event.friendship?.friendshipId == friendshipId
                    if (!matchesFriendship) {
                        continue
                    }
                    if (event.action == "removed") {
                        isUnavailable = true
                        loadError = UNAVAILABLE_FRIENDSHIP_MESSAGE
                        activeReplyTarget = null
                        pendingOutgoingMessages = emptyList()
                        inFlightLocalMessageId = null
                        failedSendAttempt = null
                        activeReactionMessageId = null
                        reactionJobsByMessageId.values.forEach { job -> job.cancel() }
                        reactionJobsByMessageId.clear()
                        desiredReactionByMessageId.clear()
                        rebuildDisplayItems(
                            sourcePending = emptyList(),
                            sourceFailed = null,
                        )
                    } else if (event.friendship != null) {
                        friendship = event.friendship
                        currentOnFriendUpdated(event.friendship)
                    }
                }

                "resync" -> {
                    needsResync = true
                }
            }
        }

        if (needsResync && !isUnavailable) {
            coroutineScope.launch {
                loadMessages(showSpinner = false, isBackgroundPoll = true)
            }
        }
    }

    suspend fun performUnfriend() {
        if (isUnfriending) {
            return
        }
        val expectedUserId = appState.currentSession?.userId
        isUnfriending = true
        try {
            appState.authorized { auth ->
                appState.api.deleteFriendship(friendshipId = friendshipId, auth = auth)
            }
            if (appState.currentSession?.userId != expectedUserId) {
                return
            }
            skipDraftSaveOnDispose = true
            showsProfile = false
            draftMirror.text = ""
            failedSendAttempt = null
            pendingOutgoingMessages = emptyList()
            sendDrainJob?.cancel()
            sendDrainJob = null
            inFlightLocalMessageId = null
            draftStore.remove(friendshipId)
            currentOnFriendshipRemoved(friendshipId)
            currentOnBack()
        } finally {
            isUnfriending = false
        }
    }

    BackHandler(enabled = isTabVisible) {
        if (activeReactionMessageId != null) {
            activeReactionMessageId = null
        } else {
            dismissKeyboard()
            syncDraftToStore(friendshipId, draftMirror.text)
            stopOutgoingTyping(sendFalseIfActive = true)
            currentOnBack()
        }
    }

    LaunchedEffect(friendshipId) {
        stopOutgoingTyping(sendFalseIfActive = true)
        lastRealtimeSequence = appState.friendRealtime.eventSequence.value
        syncActiveNotificationThread()
        loadMessages(showSpinner = true)
        if (
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            notifications.shouldPromptPermissionForCurrentUser()
        ) {
            notifications.markPermissionPrompted()
            runCatching {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }

    LaunchedEffect(threadEventSequence) {
        consumeRealtimeEvents()
    }

    LaunchedEffect(realtimeReconnectNonce) {
        if (realtimeReconnectNonce != lastObservedReconnectNonce) {
            lastObservedReconnectNonce = realtimeReconnectNonce
            if (appState.currentSession != null && !isUnavailable) {
                if (isActivelyViewingChat) {
                    needsReconnectRefresh = false
                    loadMessages(showSpinner = false, isBackgroundPoll = true)
                } else {
                    needsReconnectRefresh = true
                }
            }
        }
    }

    LaunchedEffect(isRealtimeConnected) {
        if (isRealtimeConnected) {
            showsOfflinePill = false
        } else {
            delay(OFFLINE_PILL_DELAY_MS)
            if (!appState.friendRealtime.isConnected.value) {
                showsOfflinePill = true
            }
        }
    }

    LaunchedEffect(
        friendshipId,
        session?.userId,
        isActivityResumed,
        isTabVisible,
        isUnavailable,
        isRealtimeConnected,
    ) {
        if (
            !isActivityResumed ||
            !isTabVisible ||
            session == null ||
            isUnavailable ||
            isRealtimeConnected
        ) {
            return@LaunchedEffect
        }
        var consecutiveErrors = 0
        while (isActive) {
            val baseSeconds = if (consecutiveErrors == 0) {
                6.0
            } else {
                minOf(48.0, 6.0 * (1 shl minOf(consecutiveErrors, 3)).toDouble())
            }
            val jitter = 0.85 + Random.Default.nextDouble() * 0.30
            delay((baseSeconds * jitter * 1_000.0).toLong())
            if (
                !isActive ||
                !isActivityResumed ||
                !currentIsTabVisible ||
                appState.currentSession == null ||
                isUnavailable ||
                appState.friendRealtime.isConnected.value
            ) {
                break
            }
            if (isLoading || pendingOutgoingMessages.isNotEmpty() || isUnfriending) {
                continue
            }
            val succeeded = loadMessages(
                showSpinner = false,
                isBackgroundPoll = true,
                incremental = false,
            )
            consecutiveErrors = if (succeeded) 0 else minOf(consecutiveErrors + 1, 4)
        }
    }

    LaunchedEffect(nextRecallExpiryInstant) {
        val expiry = nextRecallExpiryInstant ?: return@LaunchedEffect
        val waitMillis = maxOf(500L, Duration.between(Instant.now(), expiry).toMillis() + 500L)
        delay(waitMillis)
        val updatedClock = Instant.now()
        recallClockInstant = updatedClock
        rebuildDisplayItems(sourceRecallClock = updatedClock)
    }

    LaunchedEffect(isNearLatestState) {
        snapshotFlow { isNearLatestState.value }.collect { nearLatest ->
            if (nearLatest) {
                hasUnseenReply = false
                lastStableNearLatest = true
                ignoreNextNearLatestDrop = false
            } else if (!ignoreNextNearLatestDrop) {
                lastStableNearLatest = false
            }
        }
    }

    LaunchedEffect(pendingPrependAnchor) {
        val anchor = pendingPrependAnchor ?: return@LaunchedEffect
        val indexInDisplay = displayItems.indexOfFirst { item -> item.id == anchor.itemKey }
        if (indexInDisplay >= 0) {
            val headerCount = transcriptHeaderItemCount(
                hasErrorItem = loadError != null && displayItems.isEmpty(),
                hasLoadOlderItem = hasMoreMessages && messages.isNotEmpty(),
            )
            listState.scrollToItem(
                index = headerCount + indexInDisplay,
                scrollOffset = anchor.scrollOffset,
            )
        }
        pendingPrependAnchor = null
    }

    LaunchedEffect(highlightPulseNonce) {
        val targetId = highlightedMessageId ?: return@LaunchedEffect
        delay(JUMP_HIGHLIGHT_DURATION_MS)
        if (highlightedMessageId == targetId) {
            highlightedMessageId = null
        }
    }

    LaunchedEffect(scrollRequest) {
        if (scrollRequest.nonce != lastObservedScrollNonce) {
            try {
                if (!showsWelcomeState && displayItems.isNotEmpty()) {
                    val headerCount = transcriptHeaderItemCount(
                        hasErrorItem = loadError != null && displayItems.isEmpty(),
                        hasLoadOlderItem = hasMoreMessages && messages.isNotEmpty(),
                    )
                    val targetIndex = (headerCount + displayItems.size + 1).coerceAtLeast(0)
                    if (scrollRequest.instant || reduceMotion) {
                        listState.scrollToItem(targetIndex)
                    } else {
                        listState.animateScrollToItem(targetIndex)
                    }
                }
            } finally {
                lastObservedScrollNonce = scrollRequest.nonce
                ignoreNextNearLatestDrop = false
            }
        }
    }

    LaunchedEffect(isActivityResumed, isTabVisible, isUnavailable, session?.userId) {
        syncActiveNotificationThread()
        if (isActivityResumed && isTabVisible && !isUnavailable && session != null) {
            rebuildDisplayItems()
            markLatestLoadedMessageSeenIfVisible()
            if (needsReconnectRefresh) {
                needsReconnectRefresh = false
                loadMessages(showSpinner = false, isBackgroundPoll = true)
            }
        } else {
            stopOutgoingTyping(sendFalseIfActive = !isUnavailable)
            activeReactionMessageId = null
            highlightedMessageId = null
            pendingRecallMessageId = null
        }
    }

    DisposableEffect(lifecycleOwner, friendshipId) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                syncDraftToStore(friendshipId, draftMirror.text)
                stopOutgoingTyping(sendFalseIfActive = true)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            isScreenActive.set(false)
            lifecycleOwner.lifecycle.removeObserver(observer)
            notifications.clearActiveThread(MessageThreadKey.Friend(friendshipId))
            if (canPersistPrivateDraft()) {
                syncDraftToStore(friendshipId, draftMirror.text)
                if (draftMirror.text.trim().isEmpty()) {
                    failedSendAttempt?.let { failed ->
                        syncDraftToStore(friendshipId, failed.message.text)
                    }
                }
            }
            stopOutgoingTyping(sendFalseIfActive = true)
            olderMessagesGeneration += 1
            olderMessagesJob?.cancel()
            olderMessagesJob = null
            clearRateLimitCooldown()
            keyboardController?.hide()
            val isManualLock = !appState.isPasscodeUnlocked.value && appState.lastLockWasManual.value
            if (appState.currentSession == null || isManualLock || skipDraftSaveOnDispose) {
                sendDrainJob?.cancel()
                sendDrainJob = null
                inFlightLocalMessageId = null
                reactionJobsByMessageId.values.forEach { job -> job.cancel() }
                reactionJobsByMessageId.clear()
                desiredReactionByMessageId.clear()
            }
        }
    }

    if (!isInspectionMode) {
        DisposableEffect(context, friendshipId) {
            val receiver = object : BroadcastReceiver() {
                override fun onReceive(receiverContext: Context?, intent: Intent?) {
                    rebuildDisplayItems()
                }
            }
            val filter = IntentFilter().apply {
                addAction(Intent.ACTION_TIME_CHANGED)
                addAction(Intent.ACTION_TIMEZONE_CHANGED)
                addAction(Intent.ACTION_DATE_CHANGED)
            }
            val registered = runCatching {
                ContextCompat.registerReceiver(
                    context,
                    receiver,
                    filter,
                    ContextCompat.RECEIVER_NOT_EXPORTED,
                )
            }.isSuccess
            onDispose {
                if (registered) {
                    runCatching { context.unregisterReceiver(receiver) }
                }
            }
        }
    }

    val feedbackEnter = if (reduceMotion) EnterTransition.None else fadeIn(AppMotion.feedbackTween())
    val feedbackExit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween())
    val bannerEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(AppMotion.feedbackTween()) + expandVertically(AppMotion.gentleSpring())
    }
    val bannerExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(AppMotion.feedbackTween()) + shrinkVertically(AppMotion.gentleSpring())
    }
    var displayedProfanityMessage by remember(friendshipId) {
        mutableStateOf(profanityBannerMessage)
    }
    if (profanityBannerMessage != null) {
        displayedProfanityMessage = profanityBannerMessage
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.canvasBackground)
            .windowInsetsPadding(WindowInsets.safeDrawing),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .horizontalShake(triggerKey = rateLimitShakeCount),
        ) {
            FriendChatTopBar(
                friendshipId = friendshipId,
                peerName = peerName,
                peerFriendCode = peerFriendCode,
                isUnavailable = isUnavailable,
                isAccessibilityFontScale = isAccessibilityFontScale,
                friendRealtime = appState.friendRealtime,
                onBack = {
                    dismissKeyboard()
                    syncDraftToStore(friendshipId, draftMirror.text)
                    stopOutgoingTyping(sendFalseIfActive = true)
                    currentOnBack()
                },
                onOpenProfile = {
                    dismissKeyboard()
                    activeReactionMessageId = null
                    showsProfile = true
                },
            )

            AnimatedVisibility(
                visible = showsOfflinePill && !isUnavailable && !isLoading,
                enter = feedbackEnter,
                exit = feedbackExit,
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 6.dp, bottom = 2.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Row(
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(colors.pillTrackBackground, CircleShape)
                            .padding(horizontal = 12.dp, vertical = 6.dp)
                            .semantics(mergeDescendants = true) {
                                contentDescription = "Đang kết nối lại cuộc trò chuyện"
                            },
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(12.dp),
                            color = colors.textSecondary,
                            strokeWidth = 1.5.dp,
                        )
                        Text(
                            text = "Đang kết nối lại…",
                            style = typography.captionMedium,
                            color = colors.textSecondary,
                        )
                    }
                }
            }

            val activePinnedLoadError = loadError
            if (activePinnedLoadError != null && displayItems.isNotEmpty() && !isUnavailable) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = AppLayout.pageHorizontal)
                        .padding(top = 8.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Row(
                        modifier = Modifier
                            .widthIn(max = AppLayout.readingMaxWidth)
                            .fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        NoticeBanner(
                            message = activePinnedLoadError,
                            tint = colors.statusWarning,
                            iconRes = R.drawable.ic_keben_warning,
                            modifier = Modifier.weight(1f),
                        )
                        SecondaryCapsuleButton(
                            text = "Thử lại",
                            onClick = {
                                coroutineScope.launch {
                                    loadMessages(showSpinner = false)
                                }
                            },
                        )
                    }
                }
            }

            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .onSizeChanged { size ->
                        val newHeight = size.height
                        if (
                            previousViewportHeightPx > 0 &&
                            newHeight < previousViewportHeightPx &&
                            !showsWelcomeState &&
                            lastStableNearLatest
                        ) {
                            ignoreNextNearLatestDrop = true
                            requestScrollToLatest(instant = true)
                        } else if (newHeight >= previousViewportHeightPx) {
                            ignoreNextNearLatestDrop = false
                        }
                        previousViewportHeightPx = newHeight
                    }
                    .pullToRefresh(
                        isRefreshing = isRefreshing,
                        state = pullToRefreshState,
                        enabled = !isUnavailable && !isLoading,
                        onRefresh = {
                            if (!isUnavailable && !isRefreshing) {
                                coroutineScope.launch {
                                    loadMessages(showSpinner = false, isUserRefresh = true)
                                }
                            }
                        },
                    ),
            ) {
                if (showsWelcomeState) {
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState())
                            .pointerInput(Unit) {
                                detectTapGestures(onTap = { dismissKeyboard() })
                            },
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Spacer(modifier = Modifier.height(16.dp))
                        FriendConversationHeader(
                            peerName = peerName,
                            peerFriendCode = peerFriendCode,
                        )
                        Column(
                            modifier = Modifier
                                .widthIn(max = AppLayout.readingMaxWidth)
                                .fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            if (isAccessibilityFontScale) {
                                FriendQuickGreetingStrip(
                                    canSend = canSend,
                                    isAccessibilityFontScale = true,
                                    onSelectGreeting = { title ->
                                        dismissKeyboard()
                                        if (draftMirror.text.trim().isNotEmpty()) {
                                            pendingGreetingTitle = title
                                        } else {
                                            startSending(title)
                                        }
                                    },
                                )
                            }
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = AppLayout.pageHorizontal, vertical = 12.dp),
                            ) {
                                FriendChatTypingRow(
                                    friendshipId = friendshipId,
                                    peerName = peerName,
                                    isUnavailable = isUnavailable,
                                    isTabVisible = isTabVisible,
                                    hasMessages = false,
                                    reduceMotion = reduceMotion,
                                    friendRealtime = appState.friendRealtime,
                                    onTypingStarted = {},
                                )
                            }
                        }
                    }
                } else {
                    val displayItemsWrapper = remember(displayItems) {
                        ImmutableFriendDisplayItems(displayItems)
                    }
                    val recallingIdsWrapper = remember(recallingMessageIds) {
                        ImmutableMessageIdSet(recallingMessageIds)
                    }
                    FriendTranscriptList(
                        listState = listState,
                        displayItems = displayItemsWrapper,
                        failedSendAttempt = failedSendAttempt,
                        loadError = if (displayItems.isEmpty()) loadError else null,
                        isLoading = isLoading,
                        hasMoreMessages = hasMoreMessages,
                        hasLoadedMessages = messages.isNotEmpty(),
                        isLoadingOlder = isLoadingOlder,
                        isUnavailable = isUnavailable,
                        isTabVisible = isTabVisible,
                        isAccessibilityFontScale = isAccessibilityFontScale,
                        isHighContrast = isHighContrast,
                        reduceMotion = reduceMotion,
                        friendshipId = friendshipId,
                        peerName = peerName,
                        activeReactionMessageId = activeReactionMessageId,
                        highlightedMessageId = highlightedMessageId,
                        recallingMessageIds = recallingIdsWrapper,
                        friendRealtime = appState.friendRealtime,
                        onDismissInteractions = {
                            dismissKeyboard()
                            if (activeReactionMessageId != null) {
                                activeReactionMessageId = null
                            }
                        },
                        onRetryLoad = {
                            coroutineScope.launch {
                                loadMessages(showSpinner = messages.isEmpty())
                            }
                        },
                        onLoadOlder = ::startLoadingOlderMessages,
                        onCopyMessage = { body ->
                            PrivateClipboard.copy(context = context, text = body)
                            AppHaptics.success(view)
                            statusToast = StatusToastData(
                                message = "Đã sao chép tin nhắn",
                                tone = StatusToastTone.SUCCESS,
                            )
                            activeReactionMessageId = null
                        },
                        onReplyMessage = { replyTarget ->
                            activeReactionMessageId = null
                            activeReplyTarget = replyTarget
                            AppHaptics.selection(view)
                            runCatching { composerFocusRequester.requestFocus() }
                        },
                        onJumpToReplyMessage = { targetServerMessageId ->
                            val displayIndex = displayItems.indexOfFirst { candidate ->
                                candidate.serverMessageId == targetServerMessageId
                            }
                            if (displayIndex >= 0) {
                                val headerCount = transcriptHeaderItemCount(
                                    hasErrorItem = loadError != null && displayItems.isEmpty(),
                                    hasLoadOlderItem = hasMoreMessages && messages.isNotEmpty(),
                                )
                                val targetIndex = headerCount + displayIndex
                                dismissKeyboard()
                                activeReactionMessageId = null
                                AppHaptics.selection(view)
                                highlightedMessageId = targetServerMessageId
                                highlightPulseNonce += 1
                                coroutineScope.launch {
                                    scrollTranscriptItemToCenter(
                                        listState = listState,
                                        targetIndex = targetIndex,
                                        reduceMotion = reduceMotion,
                                    )
                                }
                            }
                        },
                        onRequestRecall = { serverMessageId ->
                            dismissKeyboard()
                            activeReactionMessageId = null
                            pendingRecallMessageId = serverMessageId
                        },
                        onToggleReactionBar = { serverMessageId ->
                            dismissKeyboard()
                            AppHaptics.lightImpact(view)
                            val opening = activeReactionMessageId != serverMessageId
                            activeReactionMessageId = if (opening) serverMessageId else null
                            if (opening) {
                                val displayIndex = displayItems.indexOfFirst { candidate ->
                                    candidate.serverMessageId == serverMessageId
                                }
                                if (displayIndex >= 0) {
                                    val headerCount = transcriptHeaderItemCount(
                                        hasErrorItem = loadError != null && displayItems.isEmpty(),
                                        hasLoadOlderItem = hasMoreMessages && messages.isNotEmpty(),
                                    )
                                    val targetIndex = headerCount + displayIndex
                                    coroutineScope.launch {
                                        if (!reduceMotion) {
                                            delay(REACTION_BAR_SCROLL_DELAY_MS)
                                        }
                                        if (
                                            activeReactionMessageId == serverMessageId &&
                                            (listState.canScrollForward || listState.canScrollBackward)
                                        ) {
                                            scrollTranscriptItemToCenter(
                                                listState = listState,
                                                targetIndex = targetIndex,
                                                reduceMotion = reduceMotion,
                                            )
                                        }
                                    }
                                }
                            }
                        },
                        onDismissReactionBar = {
                            activeReactionMessageId = null
                        },
                        onSelectReaction = { emoji, serverMessageId ->
                            activeReactionMessageId = null
                            toggleReaction(emoji = emoji, messageId = serverMessageId)
                        },
                        onRetryFailedSend = ::retryFailedSend,
                        onEditFailedSend = { attempt ->
                            if (draftMirror.text.trim().isNotEmpty()) {
                                pendingEditFailedAttempt = attempt
                            } else {
                                restoreFailedAttemptToComposer(attempt)
                            }
                        },
                        onDiscardFailedSend = { attempt ->
                            pendingDiscardFailedAttempt = attempt
                        },
                        onPeerTypingStarted = {
                            if (isNearLatestState.value) {
                                requestScrollToLatest(instant = false)
                            }
                        },
                    )
                }

                PullToRefreshDefaults.Indicator(
                    state = pullToRefreshState,
                    isRefreshing = isRefreshing,
                    modifier = Modifier.align(Alignment.TopCenter),
                    containerColor = colors.cardBackground,
                    color = colors.accentText,
                )

                FriendJumpToLatestOverlay(
                    showsWelcomeState = showsWelcomeState,
                    isNearLatestState = isNearLatestState,
                    hasUnseenReply = hasUnseenReply,
                    reduceMotion = reduceMotion,
                    onJump = {
                        hasUnseenReply = false
                        requestScrollToLatest(instant = false)
                    },
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .widthIn(max = AppLayout.readingMaxWidth)
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 8.dp),
                )

                StatusToastHost(
                    toast = statusToast,
                    onDismiss = { statusToast = null },
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .padding(top = 8.dp),
                )
            }

            if (showsWelcomeState && !isAccessibilityFontScale) {
                FriendQuickGreetingStrip(
                    canSend = canSend,
                    isAccessibilityFontScale = false,
                    onSelectGreeting = { title ->
                        dismissKeyboard()
                        if (draftMirror.text.trim().isNotEmpty()) {
                            pendingGreetingTitle = title
                        } else {
                            startSending(title)
                        }
                    },
                )
            }

            if (!isUnavailable) {
                AnimatedVisibility(
                    visible = profanityBannerMessage != null,
                    enter = bannerEnter,
                    exit = bannerExit,
                ) {
                    val activeProfanity = profanityBannerMessage ?: displayedProfanityMessage
                    if (activeProfanity != null) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = AppLayout.pageHorizontal)
                                .padding(top = 8.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            NoticeBanner(
                                message = activeProfanity,
                                tint = colors.statusCritical,
                                iconRes = R.drawable.ic_keben_hand_stop,
                                onDismiss = { profanityBannerMessage = null },
                                modifier = Modifier
                                    .widthIn(max = AppLayout.readingMaxWidth)
                                    .fillMaxWidth()
                                    .semantics {
                                        liveRegion = LiveRegionMode.Polite
                                    },
                            )
                        }
                    }
                }

                FriendRateLimitCountdownHost(
                    notice = activeRateLimitNotice,
                    onExpired = { expiredNotice ->
                        if (activeRateLimitNotice == expiredNotice) {
                            activeRateLimitNotice = null
                        }
                    },
                )

                AnimatedVisibility(
                    visible = failedSendAttempt != null,
                    enter = bannerEnter,
                    exit = bannerExit,
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = AppLayout.pageHorizontal)
                            .padding(top = 8.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Row(
                            modifier = Modifier
                                .widthIn(max = AppLayout.readingMaxWidth)
                                .fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_warning),
                                contentDescription = null,
                                tint = colors.statusWarning,
                                modifier = Modifier.size(14.dp),
                            )
                            Text(
                                text = "Đang tạm dừng gửi vì có tin nhắn lỗi. Hãy gửi lại, sửa hoặc bỏ tin nhắn ở trên.",
                                style = typography.caption,
                                color = colors.textSecondary,
                            )
                        }
                    }
                }

                FriendChatComposerBar(
                    friendshipId = friendshipId,
                    initialDraft = draftMirror.text,
                    draftCommand = composerDraftCommand,
                    activeReplyTarget = activeReplyTarget,
                    peerName = peerName,
                    canSend = canSend,
                    isInputDisabled = isUnavailable || isUnfriending,
                    focusRequester = composerFocusRequester,
                    onCancelReply = { activeReplyTarget = null },
                    onDraftSync = { syncedText ->
                        draftMirror.text = syncedText
                        syncDraftToStore(friendshipId, syncedText)
                    },
                    onTypingActivity = ::handleOutgoingTypingActivity,
                    onSend = ::startSending,
                )
            } else {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(colors.canvasBackground)
                        .padding(horizontal = AppLayout.pageHorizontal, vertical = 12.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    NoticeBanner(
                        message = loadError ?: UNAVAILABLE_FRIENDSHIP_MESSAGE,
                        tint = colors.statusWarning,
                        iconRes = R.drawable.ic_keben_person_off,
                        modifier = Modifier
                            .widthIn(max = AppLayout.readingMaxWidth)
                            .fillMaxWidth(),
                    )
                }
            }
        }
    }

    if (showsProfile) {
        FriendProfileSheet(
            peerName = peerName,
            friendCode = peerFriendCode,
            isUnavailable = isUnavailable,
            isUnfriending = isUnfriending,
            appState = appState,
            onRefresh = {
                coroutineScope.launch {
                    loadMessages(showSpinner = false)
                }
            },
            onUnfriend = { onError ->
                coroutineScope.launch {
                    try {
                        performUnfriend()
                    } catch (cancellation: CancellationException) {
                        throw cancellation
                    } catch (error: Throwable) {
                        onError(resolveFriendErrorMessage(error, appState))
                    }
                }
            },
            onDismiss = { showsProfile = false },
        )
    }

    val editAttempt = pendingEditFailedAttempt
    if (editAttempt != null) {
        FriendChatConfirmDialog(
            title = "Thay thế bản nháp hiện tại?",
            message = "Nội dung bạn đang soạn sẽ được thay bằng tin nhắn chưa gửi để chỉnh sửa.",
            confirmLabel = "Thay thế bản nháp",
            cancelLabel = "Giữ bản nháp",
            onConfirm = {
                pendingEditFailedAttempt = null
                restoreFailedAttemptToComposer(editAttempt)
            },
            onDismiss = { pendingEditFailedAttempt = null },
        )
    }

    if (pendingDiscardFailedAttempt != null) {
        FriendChatConfirmDialog(
            title = "Bỏ tin nhắn chưa gửi?",
            message = "Tin nhắn lỗi sẽ bị xóa và không được gửi đi.",
            confirmLabel = "Bỏ tin nhắn",
            cancelLabel = "Giữ lại",
            onConfirm = {
                pendingDiscardFailedAttempt = null
                failedSendAttempt = null
                rebuildDisplayItems(sourceFailed = null)
                if (pendingOutgoingMessages.isNotEmpty()) {
                    ensureSendQueueDraining()
                }
            },
            onDismiss = { pendingDiscardFailedAttempt = null },
        )
    }

    val recallTargetId = pendingRecallMessageId
    if (recallTargetId != null) {
        FriendChatConfirmDialog(
            title = "Thu hồi tin nhắn này?",
            message = "Tin nhắn sẽ bị thu hồi với cả hai người và không thể khôi phục.",
            confirmLabel = "Thu hồi",
            cancelLabel = "Giữ lại",
            onConfirm = {
                pendingRecallMessageId = null
                appState.launchSessionTask(Dispatchers.Main.immediate) {
                    recallMessage(messageId = recallTargetId)
                }
            },
            onDismiss = { pendingRecallMessageId = null },
        )
    }

    val greetingTitle = pendingGreetingTitle
    if (greetingTitle != null) {
        FriendChatConfirmDialog(
            title = "Gửi lời chào nhanh?",
            message = "Nội dung bạn đang soạn trong ô nhập sẽ bị xóa khi gửi \"$greetingTitle\".",
            confirmLabel = "Gửi lời chào",
            cancelLabel = "Giữ bản nháp",
            onConfirm = {
                pendingGreetingTitle = null
                if (startSending(greetingTitle)) {
                    dispatchComposerDraftCommand(
                        text = "",
                        requestFocus = false,
                    )
                }
            },
            onDismiss = { pendingGreetingTitle = null },
        )
    }
}

@Composable
private fun FriendChatTopBar(
    friendshipId: String,
    peerName: String,
    peerFriendCode: String,
    isUnavailable: Boolean,
    isAccessibilityFontScale: Boolean,
    friendRealtime: FriendRealtimeHub,
    onBack: () -> Unit,
    onOpenProfile: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = colors.canvasBackground,
        contentColor = colors.textPrimary,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 56.dp)
                    .padding(horizontal = 4.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(
                    onClick = onBack,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                        contentDescription = "Quay lại",
                        tint = colors.textPrimary,
                    )
                }

                Row(
                    modifier = Modifier
                        .weight(1f)
                        .padding(horizontal = 4.dp)
                        .semantics(mergeDescendants = true) { heading() },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (!isAccessibilityFontScale) {
                        FriendAvatarBadge(displayName = peerName, size = 30.dp)
                    }
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(0.dp),
                    ) {
                        Text(
                            text = peerName,
                            style = typography.subheadline.copy(
                                fontWeight = typography.bodySemibold.fontWeight,
                            ),
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        FriendChatTitleSubtitle(
                            friendshipId = friendshipId,
                            isUnavailable = isUnavailable,
                            peerFriendCode = peerFriendCode,
                            friendRealtime = friendRealtime,
                        )
                    }
                }

                IconButton(
                    onClick = onOpenProfile,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_info),
                        contentDescription = "Thông tin và tùy chọn cuộc trò chuyện",
                        tint = colors.textPrimary,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
            HorizontalDivider(color = colors.cardStroke)
        }
    }
}

@Composable
private fun FriendChatTitleSubtitle(
    friendshipId: String,
    isUnavailable: Boolean,
    peerFriendCode: String,
    friendRealtime: FriendRealtimeHub,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val typingFlow = remember(friendRealtime, friendshipId) {
        friendRealtime.isPeerTypingFlow(friendshipId)
    }
    val isPeerTyping by typingFlow.collectAsStateWithLifecycle()
    val isTyping = !isUnavailable && isPeerTyping
    val subtitleText = if (isTyping) {
        "Đang soạn tin…"
    } else {
        peerFriendCode.ifEmpty { "Bạn bè" }
    }

    Text(
        text = subtitleText,
        style = if (isTyping) {
            typography.caption2Medium
        } else {
            typography.caption2.copy(fontFeatureSettings = "tnum")
        },
        color = if (isTyping) colors.accentText else colors.textSecondary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.clearAndSetSemantics {
            text = AnnotatedString(if (isTyping) "đang soạn tin" else "bạn bè")
        },
    )
}

@Composable
private fun FriendConversationHeader(
    peerName: String,
    peerFriendCode: String,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val subtitle = if (peerFriendCode.isEmpty()) {
        "Bạn bè · Bảo vệ bằng mã khóa 4 chữ số"
    } else {
        "$peerFriendCode · Bảo vệ bằng mã khóa 4 chữ số"
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 24.dp, vertical = 8.dp)
            .semantics(mergeDescendants = true) { heading() },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        FriendAvatarBadge(displayName = peerName, size = 76.dp)
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = peerName,
                style = typography.title2,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
            )
            Text(
                text = subtitle,
                style = typography.detail,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun FriendQuickGreetingStrip(
    canSend: Boolean,
    isAccessibilityFontScale: Boolean,
    onSelectGreeting: (String) -> Unit,
) {
    Box(
        modifier = Modifier.fillMaxWidth(),
        contentAlignment = Alignment.Center,
    ) {
        if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier
                    .widthIn(max = AppLayout.readingMaxWidth)
                    .fillMaxWidth()
                    .padding(horizontal = AppLayout.pageHorizontal)
                    .padding(bottom = 10.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                for (starter in friendGreetingStarters) {
                    FriendGreetingPill(
                        starter = starter,
                        fullWidth = true,
                        enabled = canSend,
                        onClick = { onSelectGreeting(starter.title) },
                    )
                }
            }
        } else {
            Row(
                modifier = Modifier
                    .widthIn(max = AppLayout.readingMaxWidth)
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = AppLayout.pageHorizontal, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                for (starter in friendGreetingStarters) {
                    FriendGreetingPill(
                        starter = starter,
                        fullWidth = false,
                        enabled = canSend,
                        onClick = { onSelectGreeting(starter.title) },
                    )
                }
            }
        }
    }
}

@Composable
private fun FriendGreetingPill(
    starter: FriendGreetingStarter,
    fullWidth: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier
            .then(if (fullWidth) Modifier.fillMaxWidth() else Modifier)
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics { role = Role.Button },
        shape = CircleShape,
        color = colors.pillTrackBackground,
        contentColor = if (enabled) colors.textPrimary else colors.textTertiary,
        border = if (isHighContrast) BorderStroke(1.dp, colors.cardStroke) else null,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                painter = painterResource(id = starter.iconRes),
                contentDescription = null,
                tint = if (enabled) colors.accentText else colors.textTertiary,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = starter.title,
                style = typography.detailMedium,
                color = if (enabled) colors.textPrimary else colors.textTertiary,
                maxLines = if (fullWidth) 2 else 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun FriendTranscriptList(
    listState: LazyListState,
    displayItems: ImmutableFriendDisplayItems,
    failedSendAttempt: FailedFriendSend?,
    loadError: String?,
    isLoading: Boolean,
    hasMoreMessages: Boolean,
    hasLoadedMessages: Boolean,
    isLoadingOlder: Boolean,
    isUnavailable: Boolean,
    isTabVisible: Boolean,
    isAccessibilityFontScale: Boolean,
    isHighContrast: Boolean,
    reduceMotion: Boolean,
    friendshipId: String,
    peerName: String,
    activeReactionMessageId: String?,
    highlightedMessageId: String?,
    recallingMessageIds: ImmutableMessageIdSet,
    friendRealtime: FriendRealtimeHub,
    onDismissInteractions: () -> Unit,
    onRetryLoad: () -> Unit,
    onLoadOlder: () -> Unit,
    onCopyMessage: (String) -> Unit,
    onReplyMessage: (FriendMessageReply) -> Unit,
    onJumpToReplyMessage: (String) -> Unit,
    onRequestRecall: (String) -> Unit,
    onToggleReactionBar: (String) -> Unit,
    onDismissReactionBar: () -> Unit,
    onSelectReaction: (emoji: String, messageId: String) -> Unit,
    onRetryFailedSend: (FailedFriendSend) -> Unit,
    onEditFailedSend: (FailedFriendSend) -> Unit,
    onDiscardFailedSend: (FailedFriendSend) -> Unit,
    onPeerTypingStarted: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val displayItemList = displayItems.items
    val recallingIds = recallingMessageIds.ids
    val loadedServerMessageIds = remember(displayItems) {
        displayItemList.mapNotNullTo(HashSet()) { item -> item.serverMessageId }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .pointerInput(Unit) {
                detectTapGestures(onTap = { onDismissInteractions() })
            },
        contentAlignment = Alignment.TopCenter,
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier
                .widthIn(max = AppLayout.readingMaxWidth)
                .fillMaxSize(),
            contentPadding = PaddingValues(
                horizontal = AppLayout.pageHorizontal,
                vertical = 16.dp,
            ),
        ) {
            if (loadError != null) {
                item(
                    key = "friend_load_error",
                    contentType = "friend_load_error",
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        NoticeBanner(
                            message = loadError,
                            tint = colors.statusWarning,
                            iconRes = R.drawable.ic_keben_warning,
                        )
                        if (!isUnavailable) {
                            SecondaryCapsuleButton(
                                text = "Thử lại",
                                onClick = onRetryLoad,
                                leadingIcon = {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                                        contentDescription = null,
                                        modifier = Modifier.size(16.dp),
                                    )
                                },
                            )
                        }
                    }
                }
            }

            if (isLoading && displayItemList.isEmpty()) {
                item(
                    key = "friend_loading",
                    contentType = "friend_loading",
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 28.dp),
                        horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(18.dp),
                            color = colors.accentText,
                            strokeWidth = 2.dp,
                        )
                        Text(
                            text = "Đang tải tin nhắn…",
                            style = typography.detail,
                            color = colors.textSecondary,
                        )
                    }
                }
            } else {
                if (hasMoreMessages && hasLoadedMessages) {
                    item(
                        key = "friend_load_older",
                        contentType = "friend_load_older",
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(bottom = 10.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            SecondaryCapsuleButton(
                                text = if (isLoadingOlder) "Đang tải…" else "Tải tin nhắn cũ hơn",
                                onClick = onLoadOlder,
                                enabled = !isLoadingOlder,
                                leadingIcon = if (isLoadingOlder) {
                                    {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(14.dp),
                                            color = colors.accentText,
                                            strokeWidth = 2.dp,
                                        )
                                    }
                                } else {
                                    null
                                },
                            )
                        }
                    }
                }

                items(
                    items = displayItemList,
                    key = { item -> item.id },
                    contentType = { item ->
                        when {
                            item.isRecalled -> "friend_recalled_message"
                            item.isMine -> "friend_outgoing_message"
                            else -> "friend_incoming_message"
                        }
                    },
                ) { item ->
                    val serverId = item.serverMessageId
                    val showsReactionBar = serverId != null &&
                        !item.isRecalled &&
                        activeReactionMessageId == serverId
                    val canReact = serverId != null &&
                        !item.isPending &&
                        !item.isRecalled &&
                        !isUnavailable
                    val canRecallItem = item.canRecall &&
                        !isUnavailable &&
                        serverId != null &&
                        serverId !in recallingIds
                    val replyTargetId = item.replyTo?.messageId
                    val canJumpToReply = item.replyTo != null &&
                        !item.replyTo.recalled &&
                        replyTargetId != null &&
                        replyTargetId in loadedServerMessageIds
                    val isHighlighted = serverId != null && highlightedMessageId == serverId
                    val topPadding = when {
                        item.isFirstItem -> 4.dp
                        item.isFirstInRun -> 12.dp
                        else -> 3.dp
                    }
                    val itemMotionModifier = if (reduceMotion) {
                        Modifier
                    } else {
                        Modifier.animateItem(
                            fadeInSpec = AppMotion.feedbackTween(),
                            placementSpec = spring(
                                dampingRatio = 0.90f,
                                stiffness = 440f,
                                visibilityThreshold = IntOffset.VisibilityThreshold,
                            ),
                            fadeOutSpec = AppMotion.feedbackTween(),
                        )
                    }

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .then(itemMotionModifier)
                            .padding(top = topPadding),
                    ) {
                        FriendMessageBubble(
                            text = item.body,
                            sender = item.senderName,
                            timestampLabel = item.timestampLabel,
                            timestampMarker = item.timestampMarker,
                            isOutgoing = item.isMine,
                            isFirstInRun = item.isFirstInRun,
                            isLastInRun = item.isLastInRun,
                            showsAvatar = !item.isMine && item.isLastInRun,
                            isPending = item.isPending,
                            isQueuedBehindFailure = item.isQueuedBehindFailure,
                            isRecalled = item.isRecalled,
                            canReact = canReact,
                            canRecall = canRecallItem,
                            isHighlighted = isHighlighted,
                            canJumpToReply = canJumpToReply,
                            reactions = item.reactions,
                            replyTo = item.replyTo,
                            showsReactionBar = showsReactionBar,
                            isHighContrast = isHighContrast,
                            reduceMotion = reduceMotion,
                            onDismissInteractions = onDismissInteractions,
                            onCopy = {
                                if (!item.isRecalled) {
                                    onCopyMessage(item.body)
                                }
                            },
                            onReply = {
                                if (serverId != null && !item.isRecalled && canReact) {
                                    onReplyMessage(
                                        FriendMessageReply(
                                            messageId = serverId,
                                            senderName = item.senderName,
                                            body = item.body,
                                            recalled = false,
                                        ),
                                    )
                                }
                            },
                            onJumpToReply = {
                                if (replyTargetId != null && canJumpToReply) {
                                    onJumpToReplyMessage(replyTargetId)
                                }
                            },
                            onRecall = {
                                if (serverId != null && canRecallItem) {
                                    onRequestRecall(serverId)
                                }
                            },
                            onToggleReactionBar = {
                                if (serverId != null && canReact) {
                                    onToggleReactionBar(serverId)
                                }
                            },
                            onDismissReactionBar = onDismissReactionBar,
                            onSelectReaction = { emoji ->
                                if (serverId != null && canReact) {
                                    onSelectReaction(emoji, serverId)
                                }
                            },
                        )

                        if (
                            failedSendAttempt != null &&
                            item.localMessageId != null &&
                            failedSendAttempt.message.id == item.localMessageId
                        ) {
                            Spacer(modifier = Modifier.height(4.dp))
                            FriendFailedMessageActions(
                                attempt = failedSendAttempt,
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                onRetry = { onRetryFailedSend(failedSendAttempt) },
                                onEdit = { onEditFailedSend(failedSendAttempt) },
                                onDiscard = { onDiscardFailedSend(failedSendAttempt) },
                            )
                        }
                    }
                }

                item(
                    key = "friend_typing_row",
                    contentType = "friend_typing_row",
                ) {
                    FriendChatTypingRow(
                        friendshipId = friendshipId,
                        peerName = peerName,
                        isUnavailable = isUnavailable,
                        isTabVisible = isTabVisible,
                        hasMessages = displayItemList.isNotEmpty(),
                        reduceMotion = reduceMotion,
                        friendRealtime = friendRealtime,
                        onTypingStarted = onPeerTypingStarted,
                    )
                }
            }

            item(
                key = "friend_latest_anchor",
                contentType = "friend_latest_anchor",
            ) {
                Spacer(modifier = Modifier.height(1.dp))
            }
        }
    }
}

@Composable
private fun FriendChatTypingRow(
    friendshipId: String,
    peerName: String,
    isUnavailable: Boolean,
    isTabVisible: Boolean,
    hasMessages: Boolean,
    reduceMotion: Boolean,
    friendRealtime: FriendRealtimeHub,
    onTypingStarted: () -> Unit,
) {
    val typingFlow = remember(friendRealtime, friendshipId) {
        friendRealtime.isPeerTypingFlow(friendshipId)
    }
    val isPeerTypingRaw by typingFlow.collectAsStateWithLifecycle()
    val isTyping = !isUnavailable && isPeerTypingRaw
    val currentOnTypingStarted by rememberUpdatedState(onTypingStarted)

    LaunchedEffect(isTyping) {
        if (isTyping) {
            currentOnTypingStarted()
        }
    }

    AnimatedVisibility(
        visible = isTyping && isTabVisible,
        enter = if (reduceMotion) {
            EnterTransition.None
        } else {
            fadeIn(AppMotion.feedbackTween()) + scaleIn(
                initialScale = 0.88f,
                transformOrigin = TransformOrigin(0f, 1f),
                animationSpec = AppMotion.snappySpring(),
            )
        },
        exit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween()),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = if (hasMessages) 12.dp else 4.dp),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            FriendAvatarBadge(displayName = peerName, size = 28.dp)
            TypingIndicatorBubble(
                isVisible = true,
                accessibilityLabelText = "$peerName đang soạn tin",
            )
            Spacer(modifier = Modifier.weight(1f))
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun FriendMessageBubble(
    text: String,
    sender: String,
    timestampLabel: String,
    timestampMarker: String?,
    isOutgoing: Boolean,
    isFirstInRun: Boolean,
    isLastInRun: Boolean,
    showsAvatar: Boolean,
    isPending: Boolean,
    isQueuedBehindFailure: Boolean,
    isRecalled: Boolean,
    canReact: Boolean,
    canRecall: Boolean,
    isHighlighted: Boolean,
    canJumpToReply: Boolean,
    reactions: ImmutableFriendReactions,
    replyTo: FriendMessageReply?,
    showsReactionBar: Boolean,
    isHighContrast: Boolean,
    reduceMotion: Boolean,
    onDismissInteractions: () -> Unit,
    onCopy: () -> Unit,
    onReply: () -> Unit,
    onJumpToReply: () -> Unit,
    onRecall: () -> Unit,
    onToggleReactionBar: () -> Unit,
    onDismissReactionBar: () -> Unit,
    onSelectReaction: (String) -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val density = LocalDensity.current
    val view = LocalView.current
    val reactionPopupOffsetYPx = remember(density) { -with(density) { 58.dp.roundToPx() } }

    var showsOverflowMenu by remember { mutableStateOf(false) }
    var showsCopyMenu by remember { mutableStateOf(false) }

    val bubbleShape = friendBubbleShape(
        isOutgoing = isOutgoing,
        isFirstInRun = isFirstInRun,
        isLastInRun = isLastInRun,
    )
    val myReactionEmoji = remember(reactions) {
        reactions.items.firstOrNull { item -> item.reactedByMe }?.emoji
    }
    var hasBeenPending by remember { mutableStateOf(isPending) }
    if (isPending && !hasBeenPending) {
        hasBeenPending = true
    }
    val bubbleAlphaState = if (hasBeenPending) {
        animateFloatAsState(
            targetValue = if (isPending) 0.78f else 1f,
            animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
            label = "friendBubblePendingAlpha",
        )
    } else {
        null
    }
    var hasBeenHighlighted by remember { mutableStateOf(isHighlighted) }
    if (isHighlighted && !hasBeenHighlighted) {
        hasBeenHighlighted = true
    }
    val highlightAlphaState = if (hasBeenHighlighted) {
        animateFloatAsState(
            targetValue = if (isHighlighted) 1f else 0f,
            animationSpec = AppMotion.motionSpec(
                tween(durationMillis = JUMP_HIGHLIGHT_FADE_MS),
                reduceMotion,
            ),
            label = "friendBubbleHighlightAlpha",
        )
    } else {
        null
    }

    val reactionBarOrigin = if (isOutgoing) TransformOrigin(1f, 1f) else TransformOrigin(0f, 1f)
    val reactionEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(AppMotion.feedbackTween()) + scaleIn(
            initialScale = 0.86f,
            transformOrigin = reactionBarOrigin,
            animationSpec = AppMotion.snappySpring(),
        )
    }
    val reactionExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(AppMotion.feedbackTween()) + scaleOut(
            targetScale = 0.86f,
            transformOrigin = reactionBarOrigin,
            animationSpec = AppMotion.feedbackTween(),
        )
    }

    val bubbleCustomActions = remember(
        canReact,
        canRecall,
        isRecalled,
        canJumpToReply,
        onCopy,
        onReply,
        onJumpToReply,
        onRecall,
        onSelectReaction,
    ) {
        buildList {
            if (canJumpToReply && !isRecalled) {
                add(
                    CustomAccessibilityAction(label = "Đi tới tin nhắn gốc") {
                        onJumpToReply()
                        true
                    },
                )
            }
            if (canReact && !isRecalled) {
                add(
                    CustomAccessibilityAction(label = "Trả lời tin nhắn") {
                        onReply()
                        true
                    },
                )
            }
            if (!isRecalled) {
                add(
                    CustomAccessibilityAction(label = "Sao chép tin nhắn") {
                        onCopy()
                        true
                    },
                )
            }
            if (canRecall) {
                add(
                    CustomAccessibilityAction(label = "Thu hồi tin nhắn") {
                        onRecall()
                        true
                    },
                )
            }
            if (canReact) {
                for (emoji in FriendReactionPalette.emojis) {
                    add(
                        CustomAccessibilityAction(
                            label = "Thả cảm xúc ${FriendReactionPalette.accessibilityLabel(emoji)}",
                        ) {
                            onSelectReaction(emoji)
                            true
                        },
                    )
                }
            }
        }
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = if (isOutgoing) Alignment.End else Alignment.Start,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (timestampMarker != null) {
            Text(
                text = timestampMarker,
                style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = 10.dp),
            )
        }

        val highlightAccentColor = colors.accent
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .then(
                    if (highlightAlphaState != null) {
                        Modifier.drawBehind {
                            val currentAlpha = highlightAlphaState.value
                            if (currentAlpha > 0.01f) {
                                val cornerPx = 16.dp.toPx()
                                drawRoundRect(
                                    color = highlightAccentColor.copy(alpha = 0.14f * currentAlpha),
                                    cornerRadius = CornerRadius(cornerPx, cornerPx),
                                )
                            }
                        }
                    } else {
                        Modifier
                    },
                ),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = if (isOutgoing) Arrangement.End else Arrangement.Start,
        ) {
            if (isOutgoing) {
                Spacer(modifier = Modifier.width(if (canReact) 4.dp else 44.dp))
            } else {
                if (showsAvatar) {
                    FriendAvatarBadge(displayName = sender, size = 32.dp)
                } else {
                    Spacer(modifier = Modifier.width(32.dp))
                }
                Spacer(modifier = Modifier.width(10.dp))
            }

            if (isOutgoing && canReact) {
                FriendMessageSideActions(
                    showsReactionBar = showsReactionBar,
                    showsOverflowMenu = showsOverflowMenu,
                    canRecall = canRecall,
                    onToggleReactionBar = onToggleReactionBar,
                    onOpenOverflow = {
                        onDismissInteractions()
                        showsOverflowMenu = true
                    },
                    onDismissOverflow = { showsOverflowMenu = false },
                    onReply = {
                        showsOverflowMenu = false
                        onReply()
                    },
                    onCopy = {
                        showsOverflowMenu = false
                        onCopy()
                    },
                    onRecall = {
                        showsOverflowMenu = false
                        onRecall()
                    },
                )
                Spacer(modifier = Modifier.width(2.dp))
            }

            Box(modifier = Modifier.weight(1f, fill = false)) {
                if (showsReactionBar && canReact && !isRecalled) {
                    Popup(
                        alignment = if (isOutgoing) Alignment.TopEnd else Alignment.TopStart,
                        offset = IntOffset(0, reactionPopupOffsetYPx),
                        onDismissRequest = onDismissReactionBar,
                        properties = PopupProperties(focusable = true),
                    ) {
                        val reactionVisibleState = remember {
                            MutableTransitionState(false).apply {
                                targetState = true
                            }
                        }
                        androidx.compose.animation.AnimatedVisibility(
                            visibleState = reactionVisibleState,
                            enter = reactionEnter,
                            exit = reactionExit,
                        ) {
                            FriendQuickReactionBar(
                                selectedEmoji = myReactionEmoji,
                                onSelect = onSelectReaction,
                            )
                        }
                    }
                }

                if (isRecalled) {
                    Surface(
                        modifier = Modifier.semantics(mergeDescendants = true) {
                            contentDescription = "$sender, $timestampLabel: ${FriendMessage.recalledPlaceholder}"
                        },
                        shape = bubbleShape,
                        color = colors.pillTrackBackground.copy(alpha = if (isHighContrast) 0.9f else 0.6f),
                        contentColor = colors.textSecondary,
                        border = BorderStroke(1.dp, colors.cardStroke),
                        shadowElevation = 0.dp,
                        tonalElevation = 0.dp,
                    ) {
                        Text(
                            text = FriendMessage.recalledPlaceholder,
                            style = typography.body.copy(fontStyle = FontStyle.Italic),
                            color = colors.textSecondary,
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 11.dp),
                        )
                    }
                } else {
                    val bubbleBackgroundColor = if (isOutgoing) colors.prominentAccentFill else colors.pillTrackBackground
                    val bubbleForegroundColor = if (isOutgoing) colors.onProminent else colors.textPrimary
                    val highlightBorderColor = if (isOutgoing) colors.accentSoft else colors.accentText
                    val bubbleBorder = if (!isOutgoing && isHighContrast) {
                        BorderStroke(1.dp, colors.cardStroke)
                    } else {
                        null
                    }
                    val replyPrefix = if (replyTo != null) {
                        val replyPreviewBody = if (replyTo.recalled) {
                            FriendMessage.recalledPlaceholder
                        } else {
                            replyTo.body
                        }
                        "Trả lời ${replyTo.senderName}: $replyPreviewBody. "
                    } else {
                        ""
                    }
                    val spokenLabel = if (isPending) {
                        "$sender, đang gửi: $replyPrefix$text"
                    } else {
                        "$sender, $timestampLabel: $replyPrefix$text"
                    }

                    Surface(
                        modifier = Modifier
                            .then(
                                if (bubbleAlphaState != null) {
                                    Modifier.graphicsLayer { alpha = bubbleAlphaState.value }
                                } else {
                                    Modifier
                                },
                            )
                            .then(
                                if (highlightAlphaState != null) {
                                    Modifier.drawWithContent {
                                        drawContent()
                                        val currentHighlightAlpha = highlightAlphaState.value
                                        if (currentHighlightAlpha > 0.01f) {
                                            val outline = bubbleShape.createOutline(
                                                size = size,
                                                layoutDirection = layoutDirection,
                                                density = this,
                                            )
                                            drawOutline(
                                                outline = outline,
                                                color = highlightBorderColor.copy(alpha = 0.85f * currentHighlightAlpha),
                                                style = Stroke(width = 2.dp.toPx()),
                                            )
                                        }
                                    }
                                } else {
                                    Modifier
                                },
                            )
                            .clip(bubbleShape)
                            .combinedClickable(
                                onClick = onDismissInteractions,
                                onDoubleClick = if (canReact) {
                                    { onSelectReaction("❤️") }
                                } else {
                                    null
                                },
                                onLongClick = {
                                    if (canReact) {
                                        onToggleReactionBar()
                                    } else {
                                        AppHaptics.mediumImpact(view)
                                        showsCopyMenu = true
                                    }
                                },
                                onLongClickLabel = if (canReact) "Mở biểu cảm" else "Sao chép tin nhắn",
                            )
                            .semantics(mergeDescendants = true) {
                                contentDescription = spokenLabel
                                customActions = bubbleCustomActions
                            },
                        shape = bubbleShape,
                        color = bubbleBackgroundColor,
                        contentColor = bubbleForegroundColor,
                        border = bubbleBorder,
                        shadowElevation = 0.dp,
                        tonalElevation = 0.dp,
                    ) {
                        Column(
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 11.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            if (replyTo != null) {
                                FriendQuotedReplyBlock(
                                    reply = replyTo,
                                    isOutgoing = isOutgoing,
                                    onClick = if (canJumpToReply) onJumpToReply else null,
                                )
                            }
                            Text(
                                text = text,
                                style = typography.body,
                                color = bubbleForegroundColor,
                            )
                        }
                    }

                    if (showsCopyMenu) {
                        DropdownMenu(
                            expanded = true,
                            onDismissRequest = { showsCopyMenu = false },
                            containerColor = colors.cardBackground,
                        ) {
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = "Sao chép",
                                        style = typography.subheadline,
                                        color = colors.textPrimary,
                                    )
                                },
                                leadingIcon = {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_copy),
                                        contentDescription = null,
                                        tint = colors.textPrimary,
                                        modifier = Modifier.size(18.dp),
                                    )
                                },
                                onClick = {
                                    showsCopyMenu = false
                                    onCopy()
                                },
                            )
                        }
                    }
                }
            }

            if (!isOutgoing && canReact) {
                Spacer(modifier = Modifier.width(2.dp))
                FriendMessageSideActions(
                    showsReactionBar = showsReactionBar,
                    showsOverflowMenu = showsOverflowMenu,
                    canRecall = canRecall,
                    onToggleReactionBar = onToggleReactionBar,
                    onOpenOverflow = {
                        onDismissInteractions()
                        showsOverflowMenu = true
                    },
                    onDismissOverflow = { showsOverflowMenu = false },
                    onReply = {
                        showsOverflowMenu = false
                        onReply()
                    },
                    onCopy = {
                        showsOverflowMenu = false
                        onCopy()
                    },
                    onRecall = {
                        showsOverflowMenu = false
                        onRecall()
                    },
                )
            }

            if (!isOutgoing) {
                Spacer(modifier = Modifier.width(if (canReact) 4.dp else 44.dp))
            }
        }

        if (!isRecalled && reactions.items.isNotEmpty()) {
            FriendReactionSummaryRow(
                reactions = reactions,
                canReact = canReact,
                onSelectReaction = onSelectReaction,
                modifier = Modifier.padding(
                    start = if (isOutgoing) 0.dp else 42.dp,
                    end = if (isOutgoing) 4.dp else 0.dp,
                ),
            )
        }

        if (isPending) {
            Text(
                text = if (isQueuedBehindFailure) "Đang chờ gửi" else "Đang gửi…",
                style = typography.captionMedium,
                color = colors.textSecondary,
                modifier = Modifier
                    .padding(
                        start = if (isOutgoing) 0.dp else 42.dp,
                        end = if (isOutgoing) 4.dp else 0.dp,
                    )
                    .clearAndSetSemantics { hideFromAccessibility() },
            )
        }
    }
}

@Composable
private fun FriendQuotedReplyBlock(
    reply: FriendMessageReply,
    isOutgoing: Boolean,
    onClick: (() -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val containerColor = if (isOutgoing) {
        colors.onProminent.copy(alpha = 0.14f)
    } else {
        colors.cardBackground.copy(alpha = 0.72f)
    }
    val barColor = if (isOutgoing) {
        colors.onProminent.copy(alpha = 0.72f)
    } else {
        colors.accentText
    }
    val senderColor = if (isOutgoing) {
        colors.onProminent.copy(alpha = 0.92f)
    } else {
        colors.accentText
    }
    val bodyColor = if (isOutgoing) {
        colors.onProminent.copy(alpha = 0.80f)
    } else {
        colors.textSecondary
    }
    val senderText = reply.senderName.trim().ifEmpty { "Tin nhắn gốc" }
    val previewBody = if (reply.recalled) {
        FriendMessage.recalledPlaceholder
    } else {
        reply.body
    }

    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(10.dp))
            .background(containerColor)
            .then(
                if (onClick != null) {
                    Modifier
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                        .clickable(
                            role = Role.Button,
                            onClickLabel = "Đi tới tin nhắn gốc",
                            onClick = onClick,
                        )
                } else {
                    Modifier
                },
            )
            .height(IntrinsicSize.Min)
            .padding(horizontal = 10.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .width(3.dp)
                .fillMaxHeight()
                .clip(RoundedCornerShape(2.dp))
                .background(barColor),
        )
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = senderText,
                style = typography.captionMedium,
                color = senderColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = previewBody,
                style = if (reply.recalled) {
                    typography.caption.copy(fontStyle = FontStyle.Italic)
                } else {
                    typography.caption
                },
                color = bodyColor,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun FriendMessageSideActions(
    showsReactionBar: Boolean,
    showsOverflowMenu: Boolean,
    canRecall: Boolean,
    onToggleReactionBar: () -> Unit,
    onOpenOverflow: () -> Unit,
    onDismissOverflow: () -> Unit,
    onReply: () -> Unit,
    onCopy: () -> Unit,
    onRecall: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(verticalAlignment = Alignment.CenterVertically) {
        IconButton(
            onClick = onToggleReactionBar,
            modifier = Modifier.size(AppLayout.minTouchTarget),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_mood_smile),
                contentDescription = "Thả biểu cảm",
                tint = if (showsReactionBar) colors.accentText else colors.textSecondary,
                modifier = Modifier.size(18.dp),
            )
        }

        Box {
            IconButton(
                onClick = onOpenOverflow,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_more),
                    contentDescription = "Tùy chọn tin nhắn",
                    tint = colors.textSecondary,
                    modifier = Modifier.size(18.dp),
                )
            }

            if (showsOverflowMenu) {
                DropdownMenu(
                    expanded = true,
                    onDismissRequest = onDismissOverflow,
                    containerColor = colors.cardBackground,
                ) {
                    DropdownMenuItem(
                        text = {
                            Text(
                                text = "Trả lời tin nhắn",
                                style = typography.subheadline,
                                color = colors.textPrimary,
                            )
                        },
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_reply),
                                contentDescription = null,
                                tint = colors.textPrimary,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                        onClick = onReply,
                    )
                    DropdownMenuItem(
                        text = {
                            Text(
                                text = "Sao chép tin nhắn",
                                style = typography.subheadline,
                                color = colors.textPrimary,
                            )
                        },
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_copy),
                                contentDescription = null,
                                tint = colors.textPrimary,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                        onClick = onCopy,
                    )
                    if (canRecall) {
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = "Thu hồi tin nhắn",
                                    style = typography.subheadline,
                                    color = colors.statusCritical,
                                )
                            },
                            leadingIcon = {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_reply),
                                    contentDescription = null,
                                    tint = colors.statusCritical,
                                    modifier = Modifier.size(18.dp),
                                )
                            },
                            onClick = onRecall,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun FriendQuickReactionBar(
    selectedEmoji: String?,
    onSelect: (String) -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    Surface(
        shape = CircleShape,
        color = colors.cardBackground,
        contentColor = colors.textPrimary,
        border = BorderStroke(1.dp, colors.cardStroke),
        shadowElevation = 6.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 8.dp, vertical = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(2.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            for (emoji in FriendReactionPalette.emojis) {
                val isSelected = selectedEmoji == emoji
                val interactionSource = remember { MutableInteractionSource() }
                val isPressed by interactionSource.collectIsPressedAsState()
                val scale by animateFloatAsState(
                    targetValue = if (isPressed && !reduceMotion) 0.84f else 1f,
                    animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                    label = "reactionOptionScale",
                )
                val label = FriendReactionPalette.accessibilityLabel(emoji)

                Box(
                    modifier = Modifier
                        .size(AppLayout.minTouchTarget)
                        .graphicsLayer {
                            scaleX = scale
                            scaleY = scale
                        }
                        .clip(CircleShape)
                        .background(
                            if (isSelected) colors.accent.copy(alpha = 0.16f) else Color.Transparent,
                            CircleShape,
                        )
                        .then(
                            if (isSelected) {
                                Modifier.border(
                                    BorderStroke(1.dp, colors.accent.copy(alpha = 0.35f)),
                                    CircleShape,
                                )
                            } else {
                                Modifier
                            },
                        )
                        .clickable(
                            interactionSource = interactionSource,
                            indication = null,
                            role = Role.Button,
                            onClick = { onSelect(emoji) },
                        )
                        .semantics {
                            contentDescription = if (isSelected) "$label, đã chọn" else label
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = emoji,
                        style = typography.title3,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }
    }
}

@Composable
private fun FriendReactionSummaryRow(
    reactions: ImmutableFriendReactions,
    canReact: Boolean,
    onSelectReaction: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    Row(
        modifier = modifier
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for (reaction in reactions.items) {
            key(reaction.emoji) {
                val interactionSource = remember { MutableInteractionSource() }
                val isPressed by interactionSource.collectIsPressedAsState()
                val scaleState = animateFloatAsState(
                    targetValue = if (isPressed && canReact && !reduceMotion) 0.90f else 1f,
                    animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                    label = "reactionPillScale",
                )
                val label = FriendReactionPalette.accessibilityLabel(reaction.emoji)
                val spokenDescription = buildString {
                    append(label)
                    append(", ")
                    append(reaction.count)
                    if (reaction.reactedByMe) {
                        append(", bạn đã chọn")
                    }
                }

                Box(
                    modifier = Modifier
                        .defaultMinSize(
                            minWidth = AppLayout.minTouchTarget,
                            minHeight = AppLayout.minTouchTarget,
                        )
                        .graphicsLayer {
                            val currentScale = scaleState.value
                            scaleX = currentScale
                            scaleY = currentScale
                        }
                        .clickable(
                            enabled = canReact,
                            interactionSource = interactionSource,
                            indication = null,
                            role = Role.Button,
                            onClick = { onSelectReaction(reaction.emoji) },
                        )
                        .semantics(mergeDescendants = true) {
                            role = Role.Button
                            contentDescription = spokenDescription
                            stateDescription = if (reaction.reactedByMe) "Đã chọn" else "Chưa chọn"
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Surface(
                        modifier = Modifier.defaultMinSize(minWidth = 40.dp, minHeight = 32.dp),
                        shape = CircleShape,
                        color = if (reaction.reactedByMe) {
                            colors.accent.copy(alpha = 0.14f)
                        } else {
                            colors.pillTrackBackground
                        },
                        border = BorderStroke(
                            width = 1.dp,
                            color = if (reaction.reactedByMe) {
                                colors.accent.copy(alpha = 0.32f)
                            } else {
                                colors.cardStroke
                            },
                        ),
                        shadowElevation = 0.dp,
                        tonalElevation = 0.dp,
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(
                                text = reaction.emoji,
                                style = typography.caption,
                            )
                            if (reaction.count > 1) {
                                AnimatedContent(
                                    targetState = reaction.count,
                                    transitionSpec = {
                                        if (reduceMotion) {
                                            EnterTransition.None togetherWith ExitTransition.None
                                        } else {
                                            val slideDirection = if (targetState > initialState) 1 else -1
                                            (fadeIn(AppMotion.feedbackTween()) +
                                                slideInVertically(AppMotion.feedbackTween()) { height ->
                                                    (height / 2) * slideDirection
                                                }) togetherWith
                                                (fadeOut(AppMotion.feedbackTween()) +
                                                    slideOutVertically(AppMotion.feedbackTween()) { height ->
                                                        -(height / 2) * slideDirection
                                                    })
                                        }
                                    },
                                    label = "reactionCountTransition",
                                ) { countValue ->
                                    Text(
                                        text = "$countValue",
                                        style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                                        color = if (reaction.reactedByMe) colors.accentText else colors.textSecondary,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FriendFailedMessageActions(
    attempt: FailedFriendSend,
    isAccessibilityFontScale: Boolean,
    onRetry: () -> Unit,
    onEdit: () -> Unit,
    onDiscard: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    var showsMenu by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_warning),
                contentDescription = null,
                tint = colors.statusCritical,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = attempt.error,
                style = typography.detail,
                color = colors.statusCritical,
                textAlign = TextAlign.End,
            )
        }

        if (isAccessibilityFontScale) {
            Column(
                horizontalAlignment = Alignment.End,
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                FriendFailedOverflowControl(
                    expanded = showsMenu,
                    onOpen = { showsMenu = true },
                    onDismiss = { showsMenu = false },
                    onEdit = {
                        showsMenu = false
                        onEdit()
                    },
                    onDiscard = {
                        showsMenu = false
                        onDiscard()
                    },
                )
                FriendRetrySendButton(onClick = onRetry)
            }
        } else {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                FriendFailedOverflowControl(
                    expanded = showsMenu,
                    onOpen = { showsMenu = true },
                    onDismiss = { showsMenu = false },
                    onEdit = {
                        showsMenu = false
                        onEdit()
                    },
                    onDiscard = {
                        showsMenu = false
                        onDiscard()
                    },
                )
                FriendRetrySendButton(onClick = onRetry)
            }
        }
    }
}

@Composable
private fun FriendFailedOverflowControl(
    expanded: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    onEdit: () -> Unit,
    onDiscard: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box {
        IconButton(
            onClick = onOpen,
            modifier = Modifier.size(AppLayout.minTouchTarget),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_more),
                contentDescription = "Tùy chọn tin nhắn lỗi",
                tint = colors.textSecondary,
                modifier = Modifier.size(20.dp),
            )
        }

        if (expanded) {
            DropdownMenu(
                expanded = true,
                onDismissRequest = onDismiss,
                containerColor = colors.cardBackground,
            ) {
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Sửa tin nhắn",
                            style = typography.subheadline,
                            color = colors.textPrimary,
                        )
                    },
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_edit),
                            contentDescription = null,
                            tint = colors.textPrimary,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    onClick = onEdit,
                )
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Bỏ tin nhắn",
                            style = typography.subheadline,
                            color = colors.statusCritical,
                        )
                    },
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_trash),
                            contentDescription = null,
                            tint = colors.statusCritical,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    onClick = onDiscard,
                )
            }
        }
    }
}

@Composable
private fun FriendRetrySendButton(
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    TextButton(
        onClick = onClick,
        modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
    ) {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_refresh),
            contentDescription = null,
            tint = colors.accentText,
            modifier = Modifier.size(16.dp),
        )
        Spacer(modifier = Modifier.width(6.dp))
        Text(
            text = "Gửi lại",
            style = typography.detailSemibold,
            color = colors.accentText,
        )
    }
}

@Composable
private fun FriendJumpToLatestOverlay(
    showsWelcomeState: Boolean,
    isNearLatestState: State<Boolean>,
    hasUnseenReply: Boolean,
    reduceMotion: Boolean,
    onJump: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val visible = !showsWelcomeState && !isNearLatestState.value

    Box(
        modifier = modifier,
        contentAlignment = Alignment.BottomEnd,
    ) {
        AnimatedVisibility(
            visible = visible,
            enter = if (reduceMotion) {
                EnterTransition.None
            } else {
                fadeIn(AppMotion.feedbackTween()) + slideInVertically(AppMotion.snappySpring()) { it / 2 }
            },
            exit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween()),
        ) {
            Surface(
                onClick = onJump,
                modifier = Modifier
                    .defaultMinSize(minWidth = AppLayout.minTouchTarget, minHeight = AppLayout.minTouchTarget)
                    .semantics(mergeDescendants = true) {
                        role = Role.Button
                        contentDescription = if (hasUnseenReply) {
                            "Đọc tin nhắn mới"
                        } else {
                            "Đến tin nhắn mới nhất"
                        }
                    },
                shape = CircleShape,
                color = colors.prominentAccentFill,
                contentColor = colors.onProminent,
                shadowElevation = 4.dp,
                tonalElevation = 0.dp,
            ) {
                Row(
                    modifier = Modifier.padding(
                        horizontal = if (hasUnseenReply) 14.dp else 12.dp,
                        vertical = 10.dp,
                    ),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_arrow_down),
                        contentDescription = null,
                        tint = colors.onProminent,
                        modifier = Modifier.size(18.dp),
                    )
                    if (hasUnseenReply) {
                        Text(
                            text = "Tin nhắn mới",
                            style = typography.detailSemibold,
                            color = colors.onProminent,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun FriendRateLimitCountdownHost(
    notice: FriendRateLimitNotice?,
    onExpired: (FriendRateLimitNotice) -> Unit,
) {
    val currentOnExpired by rememberUpdatedState(onExpired)
    var remainingSeconds by remember(notice) {
        mutableIntStateOf(notice?.remainingSeconds(friendMonotonicElapsedMs()) ?: 0)
    }

    LaunchedEffect(notice) {
        val activeNotice = notice ?: return@LaunchedEffect
        while (isActive) {
            val remaining = activeNotice.remainingSeconds(friendMonotonicElapsedMs())
            remainingSeconds = remaining
            if (remaining <= 0) {
                currentOnExpired(activeNotice)
                break
            }
            delay(RATE_LIMIT_TICK_INTERVAL_MS)
        }
    }

    if (notice != null && remainingSeconds > 0) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = AppLayout.pageHorizontal)
                .padding(top = 8.dp),
            contentAlignment = Alignment.Center,
        ) {
            RateLimitCountdownBanner(
                message = notice.message,
                remainingSeconds = remainingSeconds,
                totalSeconds = notice.totalSeconds,
                modifier = Modifier
                    .widthIn(max = AppLayout.readingMaxWidth)
                    .fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun FriendChatComposerBar(
    friendshipId: String,
    initialDraft: String,
    draftCommand: FriendComposerDraftCommand?,
    activeReplyTarget: FriendMessageReply?,
    peerName: String,
    canSend: Boolean,
    isInputDisabled: Boolean,
    focusRequester: FocusRequester,
    onCancelReply: () -> Unit,
    onDraftSync: (String) -> Unit,
    onTypingActivity: (Boolean) -> Unit,
    onSend: (String) -> Boolean,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current

    var draftText by remember(friendshipId) { mutableStateOf(initialDraft) }
    var lastAppliedCommandNonce by remember(friendshipId) {
        mutableIntStateOf(draftCommand?.nonce ?: 0)
    }

    LaunchedEffect(draftCommand?.nonce) {
        val command = draftCommand ?: return@LaunchedEffect
        if (command.nonce != lastAppliedCommandNonce) {
            lastAppliedCommandNonce = command.nonce
            draftText = command.text
            if (command.requestFocus) {
                runCatching { focusRequester.requestFocus() }
            }
        }
    }

    val readyToSend = canSend && draftText.trim().isNotEmpty()
    val scalarCount = if (draftText.length >= FRIEND_COUNTER_VISIBLE_SCALARS) {
        CaseTextFormat.unicodeScalarCount(draftText)
    } else {
        0
    }
    val sendInteractionSource = remember { MutableInteractionSource() }
    val isSendPressed by sendInteractionSource.collectIsPressedAsState()
    val sendTargetScale = when {
        reduceMotion -> 1f
        isSendPressed && readyToSend -> 0.88f
        readyToSend -> 1f
        else -> 0.92f
    }
    val sendScaleState = animateFloatAsState(
        targetValue = sendTargetScale,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "friendComposerSendScale",
    )
    var displayedReplyTarget by remember(friendshipId) {
        mutableStateOf(activeReplyTarget)
    }
    if (activeReplyTarget != null) {
        displayedReplyTarget = activeReplyTarget
    }
    val replyBarEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(AppMotion.feedbackTween()) + expandVertically(AppMotion.gentleSpring())
    }
    val replyBarExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(AppMotion.feedbackTween()) + shrinkVertically(AppMotion.gentleSpring())
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.canvasBackground),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = AppLayout.readingMaxWidth)
                .fillMaxWidth()
                .padding(horizontal = AppLayout.pageHorizontal, vertical = 10.dp),
            horizontalAlignment = Alignment.End,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            AnimatedVisibility(
                visible = activeReplyTarget != null,
                enter = replyBarEnter,
                exit = replyBarExit,
            ) {
                val shownReply = activeReplyTarget ?: displayedReplyTarget
                if (shownReply != null) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(colors.pillTrackBackground)
                            .height(IntrinsicSize.Min)
                            .padding(start = 12.dp, top = 6.dp, bottom = 6.dp, end = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .width(3.dp)
                                .fillMaxHeight()
                                .clip(RoundedCornerShape(2.dp))
                                .background(colors.accentText),
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = "Đang trả lời ${shownReply.senderName.trim().ifEmpty { peerName }}",
                                style = typography.captionMedium,
                                color = colors.accentText,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = if (shownReply.recalled) {
                                    FriendMessage.recalledPlaceholder
                                } else {
                                    shownReply.body
                                },
                                style = if (shownReply.recalled) {
                                    typography.caption.copy(fontStyle = FontStyle.Italic)
                                } else {
                                    typography.caption
                                },
                                color = colors.textSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        IconButton(
                            onClick = onCancelReply,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Hủy trả lời",
                                tint = colors.textSecondary,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }
                }
            }

            if (scalarCount >= FRIEND_COUNTER_VISIBLE_SCALARS) {
                Text(
                    text = "$scalarCount/$MAX_FRIEND_MESSAGE_SCALARS",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = if (scalarCount >= FRIEND_COUNTER_WARNING_SCALARS) {
                        colors.statusWarning
                    } else {
                        colors.textSecondary
                    },
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Bottom,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                BasicTextField(
                    value = draftText,
                    onValueChange = { nextRaw ->
                        val capped = CaseTextFormat.truncateUnicodeScalars(
                            text = nextRaw,
                            maxScalars = MAX_FRIEND_MESSAGE_SCALARS,
                        )
                        draftText = capped
                        onDraftSync(capped)
                        onTypingActivity(capped.trim().isNotEmpty())
                    },
                    modifier = Modifier
                        .weight(1f)
                        .focusRequester(focusRequester)
                        .heightIn(min = 46.dp)
                        .clip(friendComposerFieldShape)
                        .background(colors.pillTrackBackground, friendComposerFieldShape)
                        .padding(horizontal = 16.dp, vertical = 11.dp)
                        .semantics {
                            contentDescription = "Soạn tin nhắn cho $peerName"
                        },
                    enabled = !isInputDisabled,
                    textStyle = typography.body.copy(
                        color = if (isInputDisabled) colors.textTertiary else colors.textPrimary,
                    ),
                    keyboardOptions = KeyboardOptions(
                        capitalization = KeyboardCapitalization.Sentences,
                    ),
                    maxLines = 5,
                    minLines = 1,
                    cursorBrush = SolidColor(colors.accentText),
                    decorationBox = { innerTextField ->
                        Box(contentAlignment = Alignment.CenterStart) {
                            if (draftText.isEmpty()) {
                                Text(
                                    text = "Nhắn tin…",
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

                IconButton(
                    onClick = {
                        if (onSend(draftText)) {
                            draftText = ""
                            onDraftSync("")
                        }
                    },
                    enabled = readyToSend,
                    interactionSource = sendInteractionSource,
                    modifier = Modifier
                        .size(AppLayout.minTouchTarget)
                        .graphicsLayer {
                            val currentScale = sendScaleState.value
                            scaleX = currentScale
                            scaleY = currentScale
                        },
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_send),
                        contentDescription = "Gửi tin nhắn",
                        tint = if (readyToSend) colors.accentText else colors.textTertiary,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FriendProfileSheet(
    peerName: String,
    friendCode: String,
    isUnavailable: Boolean,
    isUnfriending: Boolean,
    appState: AppState,
    onRefresh: () -> Unit,
    onUnfriend: ((String) -> Unit) -> Unit,
    onDismiss: () -> Unit,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val isUnfriendingState = rememberUpdatedState(isUnfriending)

    var copiedCode by remember { mutableStateOf(false) }
    var copyResetJob by remember { mutableStateOf<Job?>(null) }
    var confirmsUnfriend by remember { mutableStateOf(false) }
    var unfriendError by remember { mutableStateOf<String?>(null) }

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { target -> target != SheetValue.Hidden || !isUnfriendingState.value },
    )

    DisposableEffect(Unit) {
        onDispose {
            copyResetJob?.cancel()
            copyResetJob = null
        }
    }

    ModalBottomSheet(
        onDismissRequest = {
            if (!isUnfriending) {
                currentOnDismiss()
            }
        },
        sheetState = sheetState,
        sheetGesturesEnabled = !isUnfriending,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isUnfriending,
            shouldDismissOnClickOutside = !isUnfriending,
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
                    horizontalArrangement = Arrangement.End,
                ) {
                    TextButton(
                        onClick = { currentOnDismiss() },
                        enabled = !isUnfriending,
                        modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                    ) {
                        Text(
                            text = "Xong",
                            style = typography.action,
                            color = if (isUnfriending) colors.textTertiary else colors.accentText,
                        )
                    }
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = AppLayout.pageHorizontal)
                        .padding(top = 4.dp, bottom = AppLayout.pageBottom),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(20.dp),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 8.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            FriendAvatarBadge(displayName = peerName, size = 80.dp)
                            Column(
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Text(
                                    text = peerName,
                                    style = typography.title2,
                                    color = colors.textPrimary,
                                    textAlign = TextAlign.Center,
                                    modifier = Modifier.semantics { heading() },
                                )
                                Text(
                                    text = "Bạn bè · Bảo vệ bằng mã khóa 4 chữ số",
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                    textAlign = TextAlign.Center,
                                )
                            }
                        }

                        if (friendCode.isNotEmpty()) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = "Mã kết bạn",
                                    style = typography.detailSemibold,
                                    color = colors.textSecondary,
                                    modifier = Modifier.semantics { heading() },
                                )
                                AppCard(
                                    padding = PaddingValues(14.dp),
                                    onClick = {
                                        PrivateClipboard.copy(context = context, text = friendCode)
                                        AppHaptics.success(view)
                                        copiedCode = true
                                        copyResetJob?.cancel()
                                        copyResetJob = coroutineScope.launch {
                                            delay(PROFILE_COPY_FEEDBACK_MS)
                                            copiedCode = false
                                            copyResetJob = null
                                        }
                                    },
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .semantics(mergeDescendants = true) {
                                                liveRegion = LiveRegionMode.Polite
                                            },
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    ) {
                                        if (copiedCode) {
                                            Box(
                                                modifier = Modifier
                                                    .size(36.dp)
                                                    .clip(RoundedCornerShape(10.dp))
                                                    .background(
                                                        colors.statusPositive.copy(alpha = 0.14f),
                                                        RoundedCornerShape(10.dp),
                                                    ),
                                                contentAlignment = Alignment.Center,
                                            ) {
                                                Icon(
                                                    imageVector = Icons.Rounded.Check,
                                                    contentDescription = null,
                                                    tint = colors.statusPositive,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            }
                                        } else {
                                            IconBadge(
                                                iconRes = R.drawable.ic_keben_copy,
                                                tint = colors.accentText,
                                                size = 36.dp,
                                                circular = false,
                                            )
                                        }
                                        Column(
                                            modifier = Modifier.weight(1f),
                                            verticalArrangement = Arrangement.spacedBy(2.dp),
                                        ) {
                                            Text(
                                                text = friendCode,
                                                style = typography.bodySemibold.copy(
                                                    fontFeatureSettings = "tnum",
                                                ),
                                                color = colors.textPrimary,
                                            )
                                            Text(
                                                text = if (copiedCode) {
                                                    "Đã sao chép mã kết bạn"
                                                } else {
                                                    "Nhấn để sao chép"
                                                },
                                                style = typography.caption,
                                                color = colors.textSecondary,
                                            )
                                        }
                                    }
                                }
                            }
                        }

                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = "Cuộc trò chuyện",
                                style = typography.detailSemibold,
                                color = colors.textSecondary,
                                modifier = Modifier.semantics { heading() },
                            )
                            AppCard(padding = PaddingValues(0.dp)) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                        .clickable(
                                            enabled = !isUnfriending && !isUnavailable,
                                            role = Role.Button,
                                            onClick = {
                                                onRefresh()
                                                currentOnDismiss()
                                            },
                                        )
                                        .padding(horizontal = 16.dp, vertical = 14.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    IconBadge(
                                        iconRes = R.drawable.ic_keben_refresh,
                                        tint = if (!isUnavailable) colors.accentText else colors.textTertiary,
                                        size = 36.dp,
                                        circular = false,
                                    )
                                    Column(
                                        modifier = Modifier.weight(1f),
                                        verticalArrangement = Arrangement.spacedBy(2.dp),
                                    ) {
                                        Text(
                                            text = "Làm mới tin nhắn",
                                            style = typography.body,
                                            color = if (!isUnavailable) colors.textPrimary else colors.textTertiary,
                                        )
                                        Text(
                                            text = "Tải lại tin nhắn mới nhất",
                                            style = typography.caption,
                                            color = colors.textSecondary,
                                        )
                                    }
                                }

                                HorizontalDivider(
                                    color = colors.cardStroke,
                                    modifier = Modifier.padding(start = 64.dp),
                                )

                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                        .clickable(
                                            enabled = !isUnfriending && !isUnavailable,
                                            role = Role.Button,
                                            onClick = {
                                                unfriendError = null
                                                confirmsUnfriend = true
                                            },
                                        )
                                        .padding(horizontal = 16.dp, vertical = 14.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    IconBadge(
                                        iconRes = R.drawable.ic_keben_person_off,
                                        tint = if (!isUnavailable) colors.statusCritical else colors.textSecondary,
                                        size = 36.dp,
                                        circular = false,
                                    )
                                    Column(
                                        modifier = Modifier.weight(1f),
                                        verticalArrangement = Arrangement.spacedBy(2.dp),
                                    ) {
                                        Text(
                                            text = if (isUnfriending) "Đang hủy kết bạn…" else "Hủy kết bạn",
                                            style = typography.body,
                                            color = if (!isUnavailable) {
                                                colors.statusCritical
                                            } else {
                                                colors.textSecondary
                                            },
                                        )
                                        Text(
                                            text = "Xóa kết nối và lịch sử trò chuyện này",
                                            style = typography.caption,
                                            color = colors.textSecondary,
                                        )
                                    }
                                }

                                val activeError = unfriendError
                                if (activeError != null) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 16.dp, vertical = 12.dp),
                                    ) {
                                        NoticeBanner(
                                            message = activeError,
                                            tint = colors.statusCritical,
                                            iconRes = R.drawable.ic_keben_warning,
                                        )
                                    }
                                }
                            }
                        }

                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = "Quyền riêng tư",
                                style = typography.detailSemibold,
                                color = colors.textSecondary,
                                modifier = Modifier.semantics { heading() },
                            )
                            AppCard(padding = PaddingValues(16.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.Top,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    IconBadge(
                                        iconRes = R.drawable.ic_keben_shield,
                                        tint = colors.statusInfo,
                                        size = 36.dp,
                                        circular = false,
                                    )
                                    Text(
                                        text = "Cuộc trò chuyện riêng giữa hai bạn, được bảo vệ bằng mã khóa 4 chữ số trong phiên đăng nhập hiện tại.",
                                        style = typography.detail,
                                        color = colors.textSecondary,
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (confirmsUnfriend) {
        FriendChatConfirmDialog(
            title = "Hủy kết bạn với $peerName?",
            message = "Hai bạn sẽ không thể tiếp tục nhắn tin cho nhau trừ khi kết bạn lại.",
            confirmLabel = "Hủy kết bạn",
            cancelLabel = "Giữ lại",
            onConfirm = {
                confirmsUnfriend = false
                onUnfriend { errorText ->
                    unfriendError = errorText
                }
            },
            onDismiss = { confirmsUnfriend = false },
        )
    }
}

@Composable
private fun FriendChatConfirmDialog(
    title: String,
    message: String,
    confirmLabel: String,
    cancelLabel: String,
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
                    text = cancelLabel,
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

private fun startsFriendChatSegment(
    current: Instant?,
    previous: Instant?,
    zoneId: ZoneId,
): Boolean {
    if (current == null) {
        return false
    }
    if (previous == null) {
        return true
    }
    val gapMinutes = Duration.between(previous, current).toMinutes()
    if (gapMinutes >= SEGMENT_GAP_MINUTES) {
        return true
    }
    return current.atZone(zoneId).toLocalDate() != previous.atZone(zoneId).toLocalDate()
}

private fun formatFriendChatSegmentLabel(
    instant: Instant,
    nowInstant: Instant,
    zoneId: ZoneId,
): String {
    val zoned = instant.atZone(zoneId)
    val nowZoned = nowInstant.atZone(zoneId)
    val clock = String.format(Locale.US, "%02d:%02d", zoned.hour, zoned.minute)
    val daysOld = ChronoUnit.DAYS.between(zoned.toLocalDate(), nowZoned.toLocalDate())
    if (daysOld == 0L) {
        return clock
    }
    val weekday = CHAT_WEEKDAY_FORMATTER.format(zoned)
    if (daysOld in 1L..6L) {
        return "$weekday $clock"
    }
    val dayAndMonth = String.format(Locale.US, "%02d/%02d", zoned.dayOfMonth, zoned.monthValue)
    if (daysOld >= 365L || zoned.year != nowZoned.year) {
        return "$weekday $dayAndMonth/${zoned.year}, $clock"
    }
    return "$weekday $dayAndMonth, $clock"
}

private fun sortFriendMessages(items: List<FriendMessage>): List<FriendMessage> {
    if (items.size <= 1) {
        return items
    }
    return items
        .map { item -> item to (CaseTextFormat.parseTimestamp(item.createdAt) ?: Instant.MIN) }
        .sortedWith { left, right ->
            compareFriendMessages(left.first, left.second, right.first, right.second)
        }
        .map { pair -> pair.first }
}

private fun isFriendMessageOrderedBefore(
    lhs: FriendMessage,
    lhsInstant: Instant,
    rhs: FriendMessage,
    rhsInstant: Instant,
): Boolean = compareFriendMessages(lhs, lhsInstant, rhs, rhsInstant) < 0

private fun compareFriendMessages(
    lhs: FriendMessage,
    lhsInstant: Instant,
    rhs: FriendMessage,
    rhsInstant: Instant,
): Int {
    val instantCompare = lhsInstant.compareTo(rhsInstant)
    if (instantCompare != 0) {
        return instantCompare
    }
    val rawCompare = lhs.createdAt.compareTo(rhs.createdAt)
    if (rawCompare != 0) {
        return rawCompare
    }
    return lhs.id.compareTo(rhs.id)
}

private fun transcriptHeaderItemCount(
    hasErrorItem: Boolean,
    hasLoadOlderItem: Boolean,
): Int = (if (hasErrorItem) 1 else 0) + (if (hasLoadOlderItem) 1 else 0)

private suspend fun scrollTranscriptItemToCenter(
    listState: LazyListState,
    targetIndex: Int,
    reduceMotion: Boolean,
) {
    val layoutInfo = listState.layoutInfo
    val viewportHeight = layoutInfo.viewportEndOffset - layoutInfo.viewportStartOffset
    val visibleItem = layoutInfo.visibleItemsInfo.firstOrNull { info -> info.index == targetIndex }
    val targetOffset = if (viewportHeight > 0) {
        val estimatedItemHeight = visibleItem?.size ?: (viewportHeight / 4)
        -((viewportHeight - estimatedItemHeight) / 2).coerceAtLeast(0)
    } else {
        0
    }
    if (reduceMotion) {
        listState.scrollToItem(index = targetIndex, scrollOffset = targetOffset)
    } else {
        listState.animateScrollToItem(index = targetIndex, scrollOffset = targetOffset)
    }
}

private fun friendMonotonicElapsedMs(): Long {
    val elapsed = SystemClock.elapsedRealtime()
    return if (elapsed > 0L) elapsed else System.nanoTime() / 1_000_000L
}
