package com.keben.app.features.companion

import android.os.SystemClock
import android.view.View
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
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
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.currentStateAsState
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.ChatSpamGuard
import com.keben.app.core.design.HotlineFallbackDialog
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.TypingIndicatorBubble
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.SpamCheckResult
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.horizontalShake
import com.keben.app.core.design.launchHotlineDial
import com.keben.app.core.models.AiTurnRequest
import com.keben.app.core.models.AiTurnResponse
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.PrivateClipboard
import java.io.IOException
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import java.util.UUID
import kotlin.math.floor
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val MAX_COMPANION_MESSAGE_SCALARS = 2000
private const val COUNTER_VISIBLE_THRESHOLD_SCALARS = 1600
private const val COUNTER_WARNING_THRESHOLD_SCALARS = 1950
private const val REVEAL_FRAME_INTERVAL_MS = 65L
private const val REVEAL_MAX_TICK_DELTA_MS = 150L
private const val REVEAL_MIN_DURATION_MS = 280L
private const val REVEAL_MAX_DURATION_MS = 1350L
private const val REVEAL_PER_WORD_MS = 30L
private const val RATE_LIMIT_TICK_INTERVAL_MS = 250L
private const val ACCESSIBILITY_FONT_SCALE_THRESHOLD = 1.35f
private const val TOP_BAR_SUBTITLE_HIDE_FONT_SCALE_THRESHOLD = 1.3f
private const val SUGGESTION_PILL_PRESSED_SCALE = 0.96f
private const val SEND_BUTTON_PRESSED_SCALE = 0.90f
private const val DEFAULT_HOTLINE_NUMBER = "111"
private const val FLOW_AUTO = "auto"
private const val CONFLICT_SESSION_INTERRUPTED = "chat session interrupted"
private const val CONFLICT_TURN_ID_USED = "chat turn ID already used"
private const val CANCELLED_SEND_MESSAGE = "Đã dừng chờ phản hồi."
private const val SERVER_RATE_LIMIT_SUMMARY = "Bạn đang nhắn hơi nhanh"

private val companionTimeFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("HH:mm", Locale.forLanguageTag("vi-VN"))

private val companionOutgoingSingleShape = RoundedCornerShape(20.dp)
private val companionOutgoingTopShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 20.dp,
    bottomEnd = 6.dp,
    bottomStart = 20.dp,
)
private val companionOutgoingMiddleShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 6.dp,
    bottomEnd = 6.dp,
    bottomStart = 20.dp,
)
private val companionOutgoingBottomShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 6.dp,
    bottomEnd = 20.dp,
    bottomStart = 20.dp,
)
private val companionIncomingSingleShape = RoundedCornerShape(20.dp)
private val companionIncomingTopShape = RoundedCornerShape(
    topStart = 20.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 6.dp,
)
private val companionIncomingMiddleShape = RoundedCornerShape(
    topStart = 6.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 6.dp,
)
private val companionIncomingBottomShape = RoundedCornerShape(
    topStart = 6.dp,
    topEnd = 20.dp,
    bottomEnd = 20.dp,
    bottomStart = 20.dp,
)
private val companionComposerFieldShape = RoundedCornerShape(22.dp)

private fun companionBubbleShape(
    isOutgoing: Boolean,
    isFirstInRun: Boolean,
    isLastInRun: Boolean,
): RoundedCornerShape = if (isOutgoing) {
    when {
        isFirstInRun && isLastInRun -> companionOutgoingSingleShape
        isFirstInRun -> companionOutgoingTopShape
        isLastInRun -> companionOutgoingBottomShape
        else -> companionOutgoingMiddleShape
    }
} else {
    when {
        isFirstInRun && isLastInRun -> companionIncomingSingleShape
        isFirstInRun -> companionIncomingTopShape
        isLastInRun -> companionIncomingBottomShape
        else -> companionIncomingMiddleShape
    }
}

enum class CompanionFlow(
    val rawValue: String,
    val label: String,
    val subtitle: String,
) {
    DRAFT_MESSAGE("draft_message", "Soạn tin nhắn", "Nhờ thầy cô hỗ trợ"),
    PRACTICE_REPLY("practice_reply", "Luyện đáp trả", "Khi bị trêu chọc"),
    GROUNDING_54321("grounding_54321", "5-4-3-2-1", "Tập trung hiện tại"),
    BREATHING("breathing", "Thở chậm 4-4-6", "Hít thở nhịp chậm");

    val starterMessage: String
        get() = when (this) {
            DRAFT_MESSAGE -> "Giúp mình soạn tin nhắn ngắn gửi thầy cô hoặc tư vấn viên nha"
            PRACTICE_REPLY -> "Giúp mình tập vài câu đáp gọn, bình tĩnh khi bị trêu chọc nha"
            GROUNDING_54321 -> "Hướng dẫn mình bài tập nối đất 5-4-3-2-1 nha"
            BREATHING -> "Hướng dẫn mình thở chậm 4-4-6 nha"
        }

    @get:DrawableRes
    val iconRes: Int
        get() = when (this) {
            DRAFT_MESSAGE -> R.drawable.ic_keben_edit
            PRACTICE_REPLY -> R.drawable.ic_keben_reply
            GROUNDING_54321 -> R.drawable.ic_keben_hand_stop
            BREATHING -> R.drawable.ic_keben_cloud
        }

    fun tintColor(colors: KeBenColors): Color = when (this) {
        DRAFT_MESSAGE -> colors.accentText
        PRACTICE_REPLY -> colors.laneOrange
        GROUNDING_54321 -> colors.laneGreen
        BREATHING -> colors.statusInfo
    }

    companion object {
        fun fromRawValue(rawValue: String?): CompanionFlow? =
            entries.firstOrNull { flow -> flow.rawValue == rawValue }
    }
}

enum class CompanionMessageRole {
    USER,
    ASSISTANT,
}

@Immutable
data class CompanionMessage(
    val id: String = UUID.randomUUID().toString(),
    val role: CompanionMessageRole,
    val text: String,
    val createdAtMillis: Long = System.currentTimeMillis(),
    val timeLabel: String = formatCompanionTime(createdAtMillis),
)

enum class CompanionRetryAction {
    SAME_TURN,
    FRESH_TURN_ID,
    NEW_SESSION_AND_TURN_ID,
}

@Immutable
data class FailedSendAttempt(
    val message: CompanionMessage,
    val flow: String,
    val turnId: String,
    val retryAction: CompanionRetryAction,
    val error: String,
    val who5AssessmentId: String? = null,
)

@Immutable
data class CompanionRateLimitNotice(
    val message: String,
    val expiresAtElapsedMillis: Long,
    val totalSeconds: Int,
) {
    fun remainingSeconds(nowElapsedMillis: Long): Int {
        val remainingMillis = expiresAtElapsedMillis - nowElapsedMillis
        if (remainingMillis <= 0L) {
            return 0
        }
        return ((remainingMillis + 999L) / 1000L).coerceAtLeast(1L).toInt()
    }

    fun mergedWith(previous: CompanionRateLimitNotice?): CompanionRateLimitNotice {
        if (previous == null) {
            return this
        }
        return CompanionRateLimitNotice(
            message = message,
            expiresAtElapsedMillis = maxOf(expiresAtElapsedMillis, previous.expiresAtElapsedMillis),
            totalSeconds = maxOf(totalSeconds, previous.totalSeconds),
        )
    }
}

@Immutable
data class CompanionSessionSnapshot(
    val messages: List<CompanionMessage> = emptyList(),
    val sessionId: String? = null,
    val draftFlow: CompanionFlow? = null,
    val draftReplaceText: String = "",
    val draftReplaceNonce: Int = 0,
    val resetEpoch: Long = 0L,
    val pendingMessageId: String? = null,
    val latestResponse: AiTurnResponse? = null,
    val failedSendAttempt: FailedSendAttempt? = null,
    val animatingAssistantMessageId: String? = null,
    val replyEventNonce: Int = 0,
    val lastReplyAnnouncement: String? = null,
    val lastReplyWasCrisis: Boolean = false,
    val scrollNonce: Int = 0,
    val forceScrollToBottom: Boolean = false,
    val rateLimitEventNonce: Int = 0,
    val lastRateLimitNotice: CompanionRateLimitNotice? = null,
) {
    val isRedCrisisActive: Boolean
        get() = latestResponse?.let { response ->
            response.createRedCase || response.level == "red"
        } ?: false

    val isConversationClosed: Boolean
        get() = latestResponse?.let { response ->
            isRedCrisisActive || isCompanionTurnLimitReached(response)
        } ?: false

    val hasConversation: Boolean
        get() = messages.isNotEmpty() || latestResponse != null
}

@Stable
class CompanionSessionState(
    private val monotonicClockMillis: () -> Long = ::companionMonotonicClockMillis,
    externalScope: CoroutineScope? = null,
) {
    private val ownsScope: Boolean = externalScope == null
    private val sessionScope: CoroutineScope =
        externalScope ?: CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val stateLock = Any()
    private val spamGuard = ChatSpamGuard(
        bypassUrgent = true,
        clockMillis = monotonicClockMillis,
    )

    private var sendJob: Job? = null
    private var sendToken: Long = 0L
    private var persistedDraftText: String = ""

    private val _uiState = MutableStateFlow(CompanionSessionSnapshot())
    val uiState: StateFlow<CompanionSessionSnapshot> = _uiState.asStateFlow()

    val isRedCrisisActive: Boolean
        get() = _uiState.value.isRedCrisisActive

    val isConversationClosed: Boolean
        get() = _uiState.value.isConversationClosed

    val hasConversation: Boolean
        get() = synchronized(stateLock) {
            _uiState.value.hasConversation || persistedDraftText.trim().isNotEmpty()
        }

    val isSending: Boolean
        get() = _uiState.value.pendingMessageId != null

    fun isTurnLimitReached(response: AiTurnResponse): Boolean =
        isCompanionTurnLimitReached(response)

    fun currentElapsedMillis(): Long = monotonicClockMillis()

    fun currentDraftText(): String = synchronized(stateLock) { persistedDraftText }

    fun evaluateCooldown(text: String): CompanionRateLimitNotice? {
        val result = spamGuard.evaluate(text = text, bypassUrgent = true)
        return when (result) {
            SpamCheckResult.Allowed -> null
            is SpamCheckResult.Blocked -> {
                val nowMillis = monotonicClockMillis()
                val seconds = result.retryAfterSeconds.coerceAtLeast(1)
                CompanionRateLimitNotice(
                    message = extractCooldownSummary(result.message),
                    expiresAtElapsedMillis = nowMillis + seconds * 1000L,
                    totalSeconds = seconds,
                )
            }
        }
    }

    fun syncDraftText(text: String, expectedResetEpoch: Long) {
        synchronized(stateLock) {
            val current = _uiState.value
            if (current.resetEpoch != expectedResetEpoch) {
                return
            }
            persistedDraftText = text
            if (text.trim().isEmpty() && current.draftFlow != null) {
                _uiState.value = current.copy(draftFlow = null)
            }
        }
    }

    fun clearAnimatingAssistantMessage(messageId: String? = null) {
        synchronized(stateLock) {
            val current = _uiState.value
            val activeAnimating = current.animatingAssistantMessageId ?: return
            if (messageId == null || activeAnimating == messageId) {
                _uiState.value = current.copy(animatingAssistantMessageId = null)
            }
        }
    }

    fun cancelPendingSend() {
        val activeJob = synchronized(stateLock) { sendJob }
        activeJob?.cancel()
    }

    fun reset() {
        val jobToCancel = synchronized(stateLock) {
            sendToken += 1L
            val existingJob = sendJob
            sendJob = null
            persistedDraftText = ""
            spamGuard.reset()
            val previous = _uiState.value
            _uiState.value = CompanionSessionSnapshot(
                draftReplaceText = "",
                draftReplaceNonce = previous.draftReplaceNonce + 1,
                resetEpoch = previous.resetEpoch + 1L,
            )
            existingJob
        }
        jobToCancel?.cancel()
    }

    fun close() {
        reset()
        if (ownsScope) {
            sessionScope.cancel()
        }
    }

    fun startGuidedFlow(
        flow: CompanionFlow,
        appState: AppState,
        nickname: String,
    ): CompanionRateLimitNotice? {
        val message = CompanionMessage(
            role = CompanionMessageRole.USER,
            text = flow.starterMessage,
        )
        return enqueueAndSend(
            message = message,
            flow = flow.rawValue,
            appendMessage = true,
            clearDraft = true,
            turnId = UUID.randomUUID().toString(),
            resetSessionBeforeSend = false,
            appState = appState,
            nickname = nickname,
        )
    }

    fun sendDraft(
        rawText: String,
        appState: AppState,
        nickname: String,
    ): CompanionRateLimitNotice? {
        val trimmed = rawText.trim()
        if (trimmed.isEmpty()) {
            return null
        }
        val resolvedFlow = synchronized(stateLock) {
            _uiState.value.draftFlow
                ?.takeIf { candidate -> candidate.starterMessage == trimmed }
                ?.rawValue
                ?: FLOW_AUTO
        }
        val message = CompanionMessage(
            role = CompanionMessageRole.USER,
            text = trimmed,
        )
        return enqueueAndSend(
            message = message,
            flow = resolvedFlow,
            appendMessage = true,
            clearDraft = true,
            turnId = UUID.randomUUID().toString(),
            resetSessionBeforeSend = false,
            appState = appState,
            nickname = nickname,
        )
    }

    fun startWho5Handoff(
        handoff: Who5ChatHandoff,
        appState: AppState,
        nickname: String,
    ): CompanionRateLimitNotice? {
        val trimmedOpener = handoff.openerMessage.trim()
        val trimmedAssessmentId = handoff.assessmentId.trim()
        if (trimmedOpener.isEmpty() || trimmedAssessmentId.isEmpty()) {
            return null
        }
        reset()
        val message = CompanionMessage(
            role = CompanionMessageRole.USER,
            text = trimmedOpener,
        )
        return enqueueAndSend(
            message = message,
            flow = FLOW_AUTO,
            appendMessage = true,
            clearDraft = true,
            turnId = UUID.randomUUID().toString(),
            resetSessionBeforeSend = true,
            who5AssessmentId = trimmedAssessmentId,
            appState = appState,
            nickname = nickname,
        )
    }

    fun retryFailedAttempt(
        attempt: FailedSendAttempt,
        appState: AppState,
        nickname: String,
    ): CompanionRateLimitNotice? {
        val nextTurnId = when (attempt.retryAction) {
            CompanionRetryAction.SAME_TURN -> attempt.turnId
            CompanionRetryAction.FRESH_TURN_ID,
            CompanionRetryAction.NEW_SESSION_AND_TURN_ID -> UUID.randomUUID().toString()
        }
        val resetSession = attempt.retryAction == CompanionRetryAction.NEW_SESSION_AND_TURN_ID
        return enqueueAndSend(
            message = attempt.message,
            flow = attempt.flow,
            appendMessage = false,
            clearDraft = false,
            turnId = nextTurnId,
            resetSessionBeforeSend = resetSession,
            who5AssessmentId = attempt.who5AssessmentId,
            appState = appState,
            nickname = nickname,
        )
    }

    fun restoreFailedMessageForEditing(attempt: FailedSendAttempt): String {
        val restoredText = attempt.message.text
        synchronized(stateLock) {
            val current = _uiState.value
            val remainingMessages = current.messages.filterNot { item -> item.id == attempt.message.id }
            persistedDraftText = restoredText
            _uiState.value = current.copy(
                messages = remainingMessages,
                failedSendAttempt = null,
                draftFlow = CompanionFlow.fromRawValue(attempt.flow),
                draftReplaceText = restoredText,
                draftReplaceNonce = current.draftReplaceNonce + 1,
                scrollNonce = current.scrollNonce + 1,
                forceScrollToBottom = true,
            )
        }
        return restoredText
    }

    fun removeFailedMessage(attempt: FailedSendAttempt) {
        synchronized(stateLock) {
            val current = _uiState.value
            val remainingMessages = current.messages.filterNot { item -> item.id == attempt.message.id }
            _uiState.value = current.copy(
                messages = remainingMessages,
                failedSendAttempt = null,
            )
        }
    }

    private fun enqueueAndSend(
        message: CompanionMessage,
        flow: String,
        appendMessage: Boolean,
        clearDraft: Boolean,
        turnId: String,
        resetSessionBeforeSend: Boolean,
        appState: AppState,
        nickname: String,
        who5AssessmentId: String? = null,
    ): CompanionRateLimitNotice? {
        val activeSession = appState.currentSession
        if (activeSession == null || activeSession.role != AppState.STUDENT_ROLE) {
            return null
        }

        val cooldownNotice = evaluateCooldown(message.text)
        if (cooldownNotice != null) {
            return cooldownNotice
        }

        val userId = activeSession.userId
        val request: AiTurnRequest
        val currentSendToken: Long

        synchronized(stateLock) {
            val current = _uiState.value
            if (current.isConversationClosed || current.pendingMessageId != null) {
                return null
            }
            if (appendMessage && current.failedSendAttempt != null) {
                return null
            }
            val currentSessionId = if (resetSessionBeforeSend) {
                UUID.randomUUID().toString()
            } else {
                current.sessionId ?: UUID.randomUUID().toString()
            }
            val updatedMessages = if (appendMessage) {
                current.messages + message
            } else {
                current.messages
            }
            if (clearDraft) {
                persistedDraftText = ""
            }
            sendToken += 1L
            currentSendToken = sendToken
            _uiState.value = current.copy(
                messages = updatedMessages,
                sessionId = currentSessionId,
                draftFlow = if (clearDraft) null else current.draftFlow,
                draftReplaceText = if (clearDraft) "" else current.draftReplaceText,
                draftReplaceNonce = if (clearDraft) current.draftReplaceNonce + 1 else current.draftReplaceNonce,
                pendingMessageId = message.id,
                failedSendAttempt = null,
                animatingAssistantMessageId = null,
                scrollNonce = current.scrollNonce + 1,
                forceScrollToBottom = true,
            )
            request = AiTurnRequest(
                sessionId = currentSessionId,
                turnId = turnId,
                message = message.text,
                flow = flow,
                aiNickname = nickname,
                who5AssessmentId = who5AssessmentId,
            )
        }

        val launchedJob = sessionScope.launch(start = CoroutineStart.LAZY) {
            try {
                if (appState.currentSession?.userId != userId) {
                    return@launch
                }
                val response = appState.authorized { auth ->
                    appState.api.aiTurn(input = request, auth = auth)
                }
                val isCrisis = response.createRedCase || response.level == "red"
                if (!isCrisis) {
                    currentCoroutineContext().ensureActive()
                }
                handleTurnSuccess(
                    expectedToken = currentSendToken,
                    expectedUserId = userId,
                    message = message,
                    response = response,
                    isCrisis = isCrisis,
                    nickname = nickname,
                    appState = appState,
                )
            } catch (cancellation: CancellationException) {
                handleTurnFailure(
                    expectedToken = currentSendToken,
                    expectedUserId = userId,
                    message = message,
                    flow = flow,
                    turnId = turnId,
                    who5AssessmentId = who5AssessmentId,
                    error = cancellation,
                    appState = appState,
                )
                throw cancellation
            } catch (error: Exception) {
                handleTurnFailure(
                    expectedToken = currentSendToken,
                    expectedUserId = userId,
                    message = message,
                    flow = flow,
                    turnId = turnId,
                    who5AssessmentId = who5AssessmentId,
                    error = error,
                    appState = appState,
                )
            } finally {
                synchronized(stateLock) {
                    if (sendToken == currentSendToken) {
                        sendJob = null
                    }
                    val current = _uiState.value
                    if (current.pendingMessageId == message.id) {
                        _uiState.value = current.copy(
                            pendingMessageId = null,
                            scrollNonce = current.scrollNonce + 1,
                            forceScrollToBottom = false,
                        )
                    }
                }
            }
        }

        val shouldStart = synchronized(stateLock) {
            if (sendToken == currentSendToken) {
                sendJob = launchedJob
                true
            } else {
                false
            }
        }
        if (shouldStart) {
            launchedJob.start()
        } else {
            launchedJob.cancel()
        }
        return null
    }

    private fun handleTurnSuccess(
        expectedToken: Long,
        expectedUserId: String,
        message: CompanionMessage,
        response: AiTurnResponse,
        isCrisis: Boolean,
        nickname: String,
        appState: AppState,
    ) {
        synchronized(stateLock) {
            val current = _uiState.value
            if (
                sendToken != expectedToken ||
                appState.currentSession?.userId != expectedUserId ||
                current.pendingMessageId != message.id
            ) {
                return
            }
            if (!isCrisis) {
                spamGuard.recordSent(message.text)
            }
            val replyText = response.reply
            if (replyText.isNotEmpty()) {
                val replyMessage = CompanionMessage(
                    role = CompanionMessageRole.ASSISTANT,
                    text = replyText,
                )
                _uiState.value = current.copy(
                    messages = current.messages + replyMessage,
                    sessionId = if (isCrisis) null else response.sessionId,
                    pendingMessageId = null,
                    latestResponse = response,
                    animatingAssistantMessageId = if (isCrisis) null else replyMessage.id,
                    lastReplyAnnouncement = "$nickname: $replyText",
                    lastReplyWasCrisis = isCrisis,
                    replyEventNonce = current.replyEventNonce + 1,
                    scrollNonce = current.scrollNonce + 1,
                    forceScrollToBottom = isCrisis,
                )
            } else {
                _uiState.value = current.copy(
                    sessionId = if (isCrisis) null else response.sessionId,
                    pendingMessageId = null,
                    latestResponse = response,
                    animatingAssistantMessageId = null,
                    lastReplyAnnouncement = if (isCrisis) "Cần hỗ trợ ngay" else null,
                    lastReplyWasCrisis = isCrisis,
                    replyEventNonce = if (isCrisis) current.replyEventNonce + 1 else current.replyEventNonce,
                    scrollNonce = current.scrollNonce + 1,
                    forceScrollToBottom = isCrisis,
                )
            }
        }
    }

    private fun handleTurnFailure(
        expectedToken: Long,
        expectedUserId: String,
        message: CompanionMessage,
        flow: String,
        turnId: String,
        who5AssessmentId: String?,
        error: Throwable,
        appState: AppState,
    ) {
        synchronized(stateLock) {
            val current = _uiState.value
            if (
                sendToken != expectedToken ||
                appState.currentSession?.userId != expectedUserId ||
                current.pendingMessageId != message.id
            ) {
                return
            }

            var nextRateLimitNotice = current.lastRateLimitNotice
            var nextRateLimitNonce = current.rateLimitEventNonce
            if (error is ApiError && error.isRateLimited) {
                val waitSeconds = (error.retryAfter ?: 5).coerceIn(2, 15)
                spamGuard.applyServerCooldown(waitSeconds)
                val nowMillis = monotonicClockMillis()
                nextRateLimitNotice = CompanionRateLimitNotice(
                    message = SERVER_RATE_LIMIT_SUMMARY,
                    expiresAtElapsedMillis = nowMillis + waitSeconds * 1000L,
                    totalSeconds = waitSeconds,
                )
                nextRateLimitNonce += 1
            }

            var nextSessionId = current.sessionId
            val retryAction = when {
                error is ApiError.Server &&
                    error.statusCode == 409 &&
                    error.serverMessage == CONFLICT_SESSION_INTERRUPTED -> {
                    nextSessionId = null
                    CompanionRetryAction.NEW_SESSION_AND_TURN_ID
                }

                error is ApiError.Server &&
                    error.statusCode == 409 &&
                    error.serverMessage == CONFLICT_TURN_ID_USED -> {
                    CompanionRetryAction.FRESH_TURN_ID
                }

                else -> CompanionRetryAction.SAME_TURN
            }

            val attempt = FailedSendAttempt(
                message = message,
                flow = flow,
                turnId = turnId,
                retryAction = retryAction,
                error = resolveCompanionErrorMessage(error = error, appState = appState),
                who5AssessmentId = who5AssessmentId,
            )

            _uiState.value = current.copy(
                sessionId = nextSessionId,
                pendingMessageId = null,
                failedSendAttempt = attempt,
                lastRateLimitNotice = nextRateLimitNotice,
                rateLimitEventNonce = nextRateLimitNonce,
                scrollNonce = current.scrollNonce + 1,
                forceScrollToBottom = false,
            )
        }
    }
}

@Composable
fun CompanionScreen(
    appState: AppState,
    sessionState: CompanionSessionState,
    onBack: () -> Unit,
    onTriggerRedReport: () -> Unit,
    onOpenReport: (prefilledDraft: String?) -> Unit,
    onOpenCases: () -> Unit,
    modifier: Modifier = Modifier,
    isTabVisible: Boolean = true,
    pendingWho5Handoff: Who5ChatHandoff? = null,
    onConsumeWho5Handoff: () -> Unit = {},
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val context = LocalContext.current
    val view = LocalView.current
    val density = LocalDensity.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val coroutineScope = rememberCoroutineScope()
    val currentIsTabVisible by rememberUpdatedState(isTabVisible)
    val currentOnConsumeWho5Handoff by rememberUpdatedState(onConsumeWho5Handoff)

    val session by appState.session.collectAsStateWithLifecycle()
    val sessionUiState by sessionState.uiState.collectAsStateWithLifecycle()

    val isStudentAccount = session?.role == AppState.STUDENT_ROLE
    val defaultNickname = remember { UserPreferences().effectiveAiNickname }
    val nickname = session?.prefs?.effectiveAiNickname ?: defaultNickname
    val isRedCrisisActive = sessionUiState.isRedCrisisActive
    val isConversationClosed = sessionUiState.isConversationClosed
    val isAccessibilityFontScale = density.fontScale >= ACCESSIBILITY_FONT_SCALE_THRESHOLD

    val canSend = isStudentAccount &&
        !isConversationClosed &&
        sessionUiState.pendingMessageId == null &&
        sessionUiState.failedSendAttempt == null

    val showsWelcomeState = sessionUiState.messages.isEmpty() &&
        sessionUiState.pendingMessageId == null &&
        !isConversationClosed

    val prefilledReportDraft: String? = remember(sessionUiState.latestResponse, sessionUiState.messages) {
        if (sessionUiState.latestResponse?.flow != CompanionFlow.DRAFT_MESSAGE.rawValue) {
            null
        } else {
            sessionUiState.messages
                .lastOrNull { message -> message.role == CompanionMessageRole.ASSISTANT }
                ?.text
                ?.takeIf { text -> text.isNotBlank() }
        }
    }

    val transcriptItemCount = sessionUiState.messages.size +
        (if (
            sessionUiState.pendingMessageId != null ||
            (sessionUiState.failedSendAttempt == null && sessionUiState.latestResponse != null)
        ) {
            1
        } else {
            0
        }) + 1
    val initialAnchorIndex = remember(sessionState) {
        val snapshot = sessionState.uiState.value
        val hasFooter = snapshot.pendingMessageId != null ||
            (snapshot.failedSendAttempt == null && snapshot.latestResponse != null)
        (snapshot.messages.size + (if (hasFooter) 1 else 0)).coerceAtLeast(0)
    }
    val listState = rememberLazyListState(initialFirstVisibleItemIndex = initialAnchorIndex)
    val composerFocusRequester = remember { FocusRequester() }

    var lastObservedUserId by remember { mutableStateOf(session?.userId) }
    var lastObservedResetEpoch by remember(sessionState) { mutableLongStateOf(sessionUiState.resetEpoch) }
    var lastObservedReplyNonce by remember { mutableIntStateOf(sessionUiState.replyEventNonce) }
    var lastObservedScrollNonce by remember { mutableIntStateOf(sessionUiState.scrollNonce) }
    var lastObservedRateLimitNonce by remember { mutableIntStateOf(sessionUiState.rateLimitEventNonce) }
    var composerFocusNonce by remember(sessionState) { mutableIntStateOf(0) }

    var hasUnseenReply by remember { mutableStateOf(false) }
    var lastStableNearLatest by remember { mutableStateOf(true) }
    var ignoreNextNearLatestDrop by remember { mutableStateOf(false) }
    var hasFocusedCrisisCard by remember(sessionState) { mutableStateOf(false) }
    var previousViewportHeightPx by remember { mutableIntStateOf(0) }
    var showsProfile by remember { mutableStateOf(false) }
    var confirmsNewSession by remember { mutableStateOf(false) }
    var pendingGuidedFlow by remember { mutableStateOf<CompanionFlow?>(null) }
    var pendingEditFailedAttempt by remember { mutableStateOf<FailedSendAttempt?>(null) }
    var pendingDiscardFailedAttempt by remember { mutableStateOf<FailedSendAttempt?>(null) }
    var hasInitializedFailedAttempt by remember(sessionState) { mutableStateOf(false) }
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }
    var activeRateLimitNotice by remember { mutableStateOf<CompanionRateLimitNotice?>(null) }
    var rateLimitShakeCount by remember { mutableIntStateOf(0) }
    var dialFallbackNumber by remember { mutableStateOf(DEFAULT_HOTLINE_NUMBER) }
    var showsDialFallbackAlert by remember { mutableStateOf(false) }

    val nearLatestThresholdPx = remember(density) { with(density) { 64.dp.roundToPx() } }
    val isNearLatest by remember(listState, nearLatestThresholdPx) {
        derivedStateOf {
            val layoutInfo = listState.layoutInfo
            val totalCount = layoutInfo.totalItemsCount
            if (totalCount == 0) {
                true
            } else {
                val lastVisible = layoutInfo.visibleItemsInfo.lastOrNull()
                when {
                    lastVisible == null -> true
                    lastVisible.index >= totalCount - 1 -> true
                    lastVisible.index == totalCount - 2 -> {
                        (lastVisible.offset + lastVisible.size) <= layoutInfo.viewportEndOffset + nearLatestThresholdPx
                    }
                    else -> false
                }
            }
        }
    }

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun showRateLimitCooldown(incoming: CompanionRateLimitNotice) {
        rateLimitShakeCount += 1
        if (currentIsTabVisible) {
            AppHaptics.error(view)
        }
        activeRateLimitNotice = incoming.mergedWith(activeRateLimitNotice)
    }

    fun clearRateLimitCooldown() {
        activeRateLimitNotice = null
    }

    fun scrollToLatest(instant: Boolean = false) {
        val targetIndex = (transcriptItemCount - 1).coerceAtLeast(0)
        coroutineScope.launch {
            try {
                if (instant || reduceMotion || isRedCrisisActive) {
                    listState.scrollToItem(targetIndex)
                } else {
                    listState.animateScrollToItem(targetIndex)
                }
            } finally {
                ignoreNextNearLatestDrop = false
            }
        }
    }

    fun dialHotline(rawNumber: String) {
        val digits = digitsOnly(rawNumber)
        val target = digits.ifEmpty { DEFAULT_HOTLINE_NUMBER }
        val launched = launchHotlineDial(context = context, hotline = target)
        if (!launched) {
            dialFallbackNumber = target
            showsDialFallbackAlert = true
        }
    }

    fun startNewSession() {
        sessionState.reset()
        showsProfile = false
        confirmsNewSession = false
        pendingGuidedFlow = null
        pendingEditFailedAttempt = null
        pendingDiscardFailedAttempt = null
        clearRateLimitCooldown()
        dismissKeyboard()
        hasUnseenReply = false
        hasFocusedCrisisCard = false
    }

    fun performGuidedFlow(flow: CompanionFlow) {
        if (!canSend) {
            return
        }
        val blocked = sessionState.startGuidedFlow(
            flow = flow,
            appState = appState,
            nickname = nickname,
        )
        if (blocked != null) {
            showRateLimitCooldown(blocked)
            return
        }
        clearRateLimitCooldown()
        dismissKeyboard()
        hasUnseenReply = false
        hasFocusedCrisisCard = false
    }

    fun startGuidedFlow(flow: CompanionFlow) {
        if (!canSend) {
            return
        }
        if (sessionState.currentDraftText().trim().isNotEmpty()) {
            pendingGuidedFlow = flow
            return
        }
        performGuidedFlow(flow)
    }

    fun sendDraft(rawText: String): Boolean {
        val trimmed = rawText.trim()
        if (!canSend || trimmed.isEmpty()) {
            return false
        }
        val blocked = sessionState.sendDraft(
            rawText = trimmed,
            appState = appState,
            nickname = nickname,
        )
        if (blocked != null) {
            showRateLimitCooldown(blocked)
            return false
        }
        clearRateLimitCooldown()
        hasUnseenReply = false
        return true
    }

    fun retryAttempt(attempt: FailedSendAttempt) {
        val blocked = sessionState.retryFailedAttempt(
            attempt = attempt,
            appState = appState,
            nickname = nickname,
        )
        if (blocked != null) {
            showRateLimitCooldown(blocked)
            return
        }
        clearRateLimitCooldown()
        hasUnseenReply = false
    }

    fun restoreFailedMessageForEditing(attempt: FailedSendAttempt) {
        sessionState.restoreFailedMessageForEditing(attempt)
        composerFocusNonce += 1
    }

    LaunchedEffect(isNearLatest) {
        if (isNearLatest) {
            hasUnseenReply = false
            lastStableNearLatest = true
            ignoreNextNearLatestDrop = false
        } else if (!ignoreNextNearLatestDrop) {
            lastStableNearLatest = false
        }
    }

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (lastObservedUserId != currentUserId) {
            lastObservedUserId = currentUserId
            startNewSession()
        }
    }

    LaunchedEffect(pendingWho5Handoff, isTabVisible, isStudentAccount, session?.userId) {
        val handoff = pendingWho5Handoff ?: return@LaunchedEffect
        if (!isTabVisible || !isStudentAccount || session == null) {
            return@LaunchedEffect
        }
        currentOnConsumeWho5Handoff()
        val blocked = sessionState.startWho5Handoff(
            handoff = handoff,
            appState = appState,
            nickname = nickname,
        )
        if (blocked != null) {
            showRateLimitCooldown(blocked)
        } else {
            clearRateLimitCooldown()
            dismissKeyboard()
            hasUnseenReply = false
            hasFocusedCrisisCard = false
        }
    }

    LaunchedEffect(sessionUiState.replyEventNonce) {
        if (sessionUiState.replyEventNonce != lastObservedReplyNonce) {
            lastObservedReplyNonce = sessionUiState.replyEventNonce
            if (currentIsTabVisible) {
                if (!sessionUiState.lastReplyWasCrisis) {
                    AppHaptics.lightImpact(view)
                }
                sessionUiState.lastReplyAnnouncement?.let { announcement ->
                    announceForAccessibility(view = view, text = announcement)
                }
            }
            if (!isNearLatest && !sessionUiState.lastReplyWasCrisis) {
                hasUnseenReply = true
            }
            if (sessionUiState.isConversationClosed) {
                dismissKeyboard()
            }
        }
    }

    LaunchedEffect(sessionUiState.failedSendAttempt) {
        val attempt = sessionUiState.failedSendAttempt
        if (!hasInitializedFailedAttempt) {
            hasInitializedFailedAttempt = true
            return@LaunchedEffect
        }
        if (attempt != null && attempt.error != CANCELLED_SEND_MESSAGE && currentIsTabVisible) {
            AppHaptics.error(view)
            announceForAccessibility(view = view, text = attempt.error)
        }
    }

    LaunchedEffect(sessionUiState.resetEpoch) {
        if (sessionUiState.resetEpoch != lastObservedResetEpoch) {
            lastObservedResetEpoch = sessionUiState.resetEpoch
            showsProfile = false
            confirmsNewSession = false
            pendingGuidedFlow = null
            pendingEditFailedAttempt = null
            pendingDiscardFailedAttempt = null
            clearRateLimitCooldown()
            dismissKeyboard()
            hasUnseenReply = false
            hasFocusedCrisisCard = false
        }
    }

    LaunchedEffect(sessionUiState.scrollNonce) {
        if (sessionUiState.scrollNonce != lastObservedScrollNonce) {
            lastObservedScrollNonce = sessionUiState.scrollNonce
            if (
                !showsWelcomeState &&
                (sessionUiState.forceScrollToBottom || isNearLatest || isRedCrisisActive)
            ) {
                scrollToLatest(instant = isRedCrisisActive)
            }
        }
    }

    LaunchedEffect(sessionUiState.rateLimitEventNonce) {
        if (sessionUiState.rateLimitEventNonce != lastObservedRateLimitNonce) {
            lastObservedRateLimitNonce = sessionUiState.rateLimitEventNonce
            val notice = sessionUiState.lastRateLimitNotice
            if (notice != null) {
                showRateLimitCooldown(notice)
            }
        }
    }

    DisposableEffect(sessionState) {
        onDispose {
            sessionState.clearAnimatingAssistantMessage()
            keyboardController?.hide()
        }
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
            CompanionTopBar(
                isStudentAccount = isStudentAccount,
                nickname = nickname,
                isAccessibilityFontScale = isAccessibilityFontScale,
                onBack = {
                    dismissKeyboard()
                    onBack()
                },
                onDialEmergency = { dialHotline(DEFAULT_HOTLINE_NUMBER) },
                onOpenProfile = {
                    dismissKeyboard()
                    showsProfile = true
                },
            )

            if (!isStudentAccount) {
                CompanionStudentOnlyFallback(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth(),
                )
            } else {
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
                                scrollToLatest(instant = true)
                            } else if (newHeight >= previousViewportHeightPx) {
                                ignoreNextNearLatestDrop = false
                            }
                            previousViewportHeightPx = newHeight
                        },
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
                            verticalArrangement = Arrangement.Center,
                        ) {
                            Spacer(modifier = Modifier.height(16.dp))
                            CompanionWelcomeHeader(nickname = nickname)
                            if (isAccessibilityFontScale) {
                                Spacer(modifier = Modifier.height(16.dp))
                                CompanionQuickSuggestionStrip(
                                    canSend = canSend,
                                    isAccessibilityFontScale = true,
                                    onSelectFlow = ::startGuidedFlow,
                                )
                            }
                            Spacer(modifier = Modifier.height(16.dp))
                        }
                    } else {
                        val stableMessages = remember(sessionUiState.messages) {
                            StableList(sessionUiState.messages)
                        }
                        CompanionTranscriptList(
                            listState = listState,
                            messages = stableMessages,
                            nickname = nickname,
                            pendingMessageId = sessionUiState.pendingMessageId,
                            failedSendAttempt = sessionUiState.failedSendAttempt,
                            latestResponse = sessionUiState.latestResponse,
                            animatingAssistantMessageId = sessionUiState.animatingAssistantMessageId,
                            isRedCrisisActive = isRedCrisisActive,
                            isTabVisible = isTabVisible,
                            shouldFocusCrisisCard = !hasFocusedCrisisCard && isTabVisible,
                            onCrisisCardFocused = { hasFocusedCrisisCard = true },
                            isConversationClosed = isConversationClosed,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            reduceMotion = reduceMotion,
                            prefilledReportDraft = prefilledReportDraft,
                            onDismissKeyboard = ::dismissKeyboard,
                            onCopyMessage = { text ->
                                PrivateClipboard.copy(context = context, text = text)
                                AppHaptics.success(view)
                                statusToast = StatusToastData(
                                    message = "Đã sao chép tin nhắn",
                                    tone = StatusToastTone.SUCCESS,
                                )
                            },
                            onUseInReport = { text -> onOpenReport(text) },
                            onRevealComplete = { messageId ->
                                sessionState.clearAnimatingAssistantMessage(messageId)
                            },
                            onCancelPending = { sessionState.cancelPendingSend() },
                            onRetryFailedAttempt = ::retryAttempt,
                            onEditFailedAttempt = { attempt ->
                                if (sessionState.currentDraftText().trim().isNotEmpty()) {
                                    pendingEditFailedAttempt = attempt
                                } else {
                                    restoreFailedMessageForEditing(attempt)
                                }
                            },
                            onDiscardFailedAttempt = { attempt ->
                                pendingDiscardFailedAttempt = attempt
                            },
                            onDialHotline = ::dialHotline,
                            onTriggerRedReport = onTriggerRedReport,
                            onOpenReport = onOpenReport,
                            onOpenCases = onOpenCases,
                            onRequestNewSession = { confirmsNewSession = true },
                        )
                    }

                    val showJumpToLatest = !showsWelcomeState && !isNearLatest && !isRedCrisisActive
                    CompanionJumpToLatestOverlay(
                        visible = showJumpToLatest,
                        hasUnseenReply = hasUnseenReply,
                        reduceMotion = reduceMotion,
                        onJumpToLatest = {
                            hasUnseenReply = false
                            scrollToLatest(instant = false)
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
                    CompanionQuickSuggestionStrip(
                        canSend = canSend,
                        isAccessibilityFontScale = false,
                        onSelectFlow = ::startGuidedFlow,
                    )
                }

                if (!isConversationClosed) {
                    CompanionRateLimitCountdownHost(
                        notice = activeRateLimitNotice,
                        currentElapsedMillis = sessionState::currentElapsedMillis,
                        onExpired = { expiredNotice ->
                            if (activeRateLimitNotice == expiredNotice) {
                                activeRateLimitNotice = null
                            }
                        },
                    )

                    if (sessionUiState.failedSendAttempt != null) {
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

                    CompanionComposerBar(
                        sessionState = sessionState,
                        draftReplaceText = sessionUiState.draftReplaceText,
                        draftReplaceNonce = sessionUiState.draftReplaceNonce,
                        resetEpoch = sessionUiState.resetEpoch,
                        focusRequestNonce = composerFocusNonce,
                        canSend = canSend,
                        focusRequester = composerFocusRequester,
                        onStartGuidedFlow = ::startGuidedFlow,
                        onSend = ::sendDraft,
                    )
                }
            }
        }
    }

    if (showsProfile) {
        CompanionProfileSheet(
            appState = appState,
            onStartNewSession = ::startNewSession,
            onDismiss = { showsProfile = false },
            isSending = sessionUiState.pendingMessageId != null,
            hasConversation = sessionUiState.hasConversation ||
                sessionState.currentDraftText().trim().isNotEmpty(),
        )
    }

    if (confirmsNewSession) {
        NewCompanionSessionConfirmDialog(
            onConfirm = ::startNewSession,
            onDismiss = { confirmsNewSession = false },
        )
    }

    val guidedFlow = pendingGuidedFlow
    if (guidedFlow != null) {
        AlertDialog(
            onDismissRequest = { pendingGuidedFlow = null },
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Thay thế bản nháp hiện tại?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Nội dung bạn đang gõ sẽ được thay bằng gợi ý này.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        pendingGuidedFlow = null
                        performGuidedFlow(guidedFlow)
                    },
                ) {
                    Text(
                        text = "Thay thế",
                        style = typography.action,
                        color = colors.accentText,
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingGuidedFlow = null }) {
                    Text(
                        text = "Giữ bản nháp",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }

    val editAttempt = pendingEditFailedAttempt
    if (editAttempt != null) {
        AlertDialog(
            onDismissRequest = { pendingEditFailedAttempt = null },
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Thay thế bản nháp hiện tại?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Ô nhập tin đang có nội dung chưa gửi. Bạn muốn thay bằng tin nhắn lỗi để sửa lại không?",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        pendingEditFailedAttempt = null
                        restoreFailedMessageForEditing(editAttempt)
                    },
                ) {
                    Text(
                        text = "Thay thế và sửa",
                        style = typography.action,
                        color = colors.accentText,
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingEditFailedAttempt = null }) {
                    Text(
                        text = "Hủy",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }

    val discardAttempt = pendingDiscardFailedAttempt
    if (discardAttempt != null) {
        AlertDialog(
            onDismissRequest = { pendingDiscardFailedAttempt = null },
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Bỏ tin nhắn chưa gửi?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Tin nhắn này sẽ bị xóa khỏi cuộc trò chuyện.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        pendingDiscardFailedAttempt = null
                        sessionState.removeFailedMessage(discardAttempt)
                    },
                ) {
                    Text(
                        text = "Bỏ tin nhắn",
                        style = typography.action,
                        color = colors.statusCritical,
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingDiscardFailedAttempt = null }) {
                    Text(
                        text = "Giữ lại",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }

    if (showsDialFallbackAlert) {
        HotlineFallbackDialog(
            hotline = dialFallbackNumber,
            onCopy = { copiedNumber ->
                PrivateClipboard.copy(context = context, text = copiedNumber)
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã sao chép số $copiedNumber",
                    tone = StatusToastTone.SUCCESS,
                )
            },
            onDismiss = { showsDialFallbackAlert = false },
        )
    }
}

@Composable
private fun CompanionTopBar(
    isStudentAccount: Boolean,
    nickname: String,
    isAccessibilityFontScale: Boolean,
    onBack: () -> Unit,
    onDialEmergency: () -> Unit,
    onOpenProfile: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val hidesSubtitle = LocalDensity.current.fontScale >= TOP_BAR_SUBTITLE_HIDE_FONT_SCALE_THRESHOLD

    Column(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 56.dp)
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

            if (isStudentAccount) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .padding(end = 4.dp)
                        .semantics(mergeDescendants = true) {
                            contentDescription = "$nickname, trợ lý AI"
                            heading()
                        },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (!isAccessibilityFontScale) {
                        CompanionAvatar(
                            size = 30.dp,
                            showsOnlineDot = true,
                            dotBorderColor = colors.canvasBackground,
                        )
                    }
                    Column(verticalArrangement = Arrangement.spacedBy(0.dp)) {
                        Text(
                            text = nickname,
                            style = typography.subheadline.copy(
                                fontWeight = typography.detailSemibold.fontWeight,
                            ),
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (!hidesSubtitle) {
                            Text(
                                text = "AI đồng hành",
                                style = typography.caption2,
                                color = colors.textSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }

                Surface(
                    onClick = onDialEmergency,
                    modifier = Modifier
                        .defaultMinSize(minWidth = AppLayout.minTouchTarget, minHeight = AppLayout.minTouchTarget)
                        .semantics {
                            role = Role.Button
                            contentDescription = "Gọi Tổng đài khẩn cấp 111"
                        },
                    shape = CircleShape,
                    color = colors.laneRed.copy(alpha = if (KeBenTheme.isDark) 0.16f else 0.10f),
                    contentColor = colors.laneRed,
                    border = BorderStroke(
                        width = 1.dp,
                        color = colors.laneRed.copy(alpha = if (KeBenTheme.isHighContrast) 0.56f else 0.24f),
                    ),
                    shadowElevation = 0.dp,
                    tonalElevation = 0.dp,
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_phone),
                            contentDescription = null,
                            tint = colors.laneRed,
                            modifier = Modifier.size(14.dp),
                        )
                        Text(
                            text = DEFAULT_HOTLINE_NUMBER,
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.laneRed,
                            maxLines = 1,
                        )
                    }
                }

                IconButton(
                    onClick = onOpenProfile,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_info),
                        contentDescription = "Thông tin và tùy chọn trợ lý AI",
                        tint = colors.accentText,
                        modifier = Modifier.size(22.dp),
                    )
                }
            } else {
                Text(
                    text = "AI đồng hành",
                    style = typography.action,
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier
                        .weight(1f)
                        .padding(horizontal = 4.dp)
                        .semantics { heading() },
                )
            }
        }
        HorizontalDivider(thickness = 1.dp, color = colors.cardStroke)
    }
}

@Composable
private fun CompanionStudentOnlyFallback(modifier: Modifier = Modifier) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = modifier.padding(horizontal = AppLayout.pageHorizontal),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier.widthIn(max = 360.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            IconBadge(
                iconRes = R.drawable.ic_keben_chat_alert,
                tint = colors.accentText,
                size = 56.dp,
                circular = true,
            )
            Text(
                text = "Dành cho học sinh",
                style = typography.title3,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                modifier = Modifier.semantics { heading() },
            )
            Text(
                text = "Hãy dùng tài khoản học sinh để trò chuyện.",
                style = typography.subheadline,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun CompanionWelcomeHeader(nickname: String) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier
            .widthIn(max = AppLayout.readingMaxWidth)
            .fillMaxWidth()
            .padding(horizontal = 24.dp, vertical = 8.dp)
            .semantics(mergeDescendants = true) { heading() },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        ShieldPose(
            pose = ShieldPoseKind.LISTEN,
            size = 88.dp,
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
            )
            Text(
                text = "AI đồng hành · Tự xóa khi hết phiên",
                style = typography.detail,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun CompanionQuickSuggestionStrip(
    canSend: Boolean,
    isAccessibilityFontScale: Boolean,
    onSelectFlow: (CompanionFlow) -> Unit,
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
                for (flow in CompanionFlow.entries) {
                    CompanionSuggestionPill(
                        flow = flow,
                        fullWidth = true,
                        enabled = canSend,
                        onClick = { onSelectFlow(flow) },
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
                for (flow in CompanionFlow.entries) {
                    CompanionSuggestionPill(
                        flow = flow,
                        fullWidth = false,
                        enabled = canSend,
                        onClick = { onSelectFlow(flow) },
                    )
                }
            }
        }
    }
}

@Composable
private fun CompanionSuggestionPill(
    flow: CompanionFlow,
    fullWidth: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && enabled && !reduceMotion) SUGGESTION_PILL_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "companionSuggestionPillScale",
    )

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier
            .then(if (fullWidth) Modifier.fillMaxWidth() else Modifier)
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .graphicsLayer {
                scaleX = scaleState.value
                scaleY = scaleState.value
            }
            .semantics {
                role = Role.Button
                contentDescription = "${flow.label}, ${flow.subtitle}"
            },
        shape = CircleShape,
        color = colors.pillTrackBackground,
        contentColor = if (enabled) colors.textPrimary else colors.textTertiary,
        border = if (isHighContrast) BorderStroke(1.dp, colors.cardStroke) else null,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
        interactionSource = interactionSource,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                painter = painterResource(id = flow.iconRes),
                contentDescription = null,
                tint = if (enabled) flow.tintColor(colors) else colors.textTertiary,
                modifier = Modifier.size(18.dp),
            )
            Text(
                text = flow.label,
                style = typography.detailMedium,
                color = if (enabled) colors.textPrimary else colors.textTertiary,
                maxLines = if (fullWidth) 2 else 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun CompanionTranscriptList(
    listState: LazyListState,
    messages: StableList<CompanionMessage>,
    nickname: String,
    pendingMessageId: String?,
    failedSendAttempt: FailedSendAttempt?,
    latestResponse: AiTurnResponse?,
    animatingAssistantMessageId: String?,
    isRedCrisisActive: Boolean,
    isTabVisible: Boolean,
    shouldFocusCrisisCard: Boolean,
    onCrisisCardFocused: () -> Unit,
    isConversationClosed: Boolean,
    isAccessibilityFontScale: Boolean,
    reduceMotion: Boolean,
    prefilledReportDraft: String?,
    onDismissKeyboard: () -> Unit,
    onCopyMessage: (String) -> Unit,
    onUseInReport: (String) -> Unit,
    onRevealComplete: (String) -> Unit,
    onCancelPending: () -> Unit,
    onRetryFailedAttempt: (FailedSendAttempt) -> Unit,
    onEditFailedAttempt: (FailedSendAttempt) -> Unit,
    onDiscardFailedAttempt: (FailedSendAttempt) -> Unit,
    onDialHotline: (String) -> Unit,
    onTriggerRedReport: () -> Unit,
    onOpenReport: (String?) -> Unit,
    onOpenCases: () -> Unit,
    onRequestNewSession: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = Modifier
            .fillMaxSize()
            .pointerInput(Unit) {
                detectTapGestures(onTap = { onDismissKeyboard() })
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
            itemsIndexed(
                items = messages,
                key = { _, item -> item.id },
                contentType = { _, item ->
                    when (item.role) {
                        CompanionMessageRole.USER -> "companion_user_message"
                        CompanionMessageRole.ASSISTANT -> "companion_assistant_message"
                    }
                },
            ) { index, message ->
                val previousRole = messages.getOrNull(index - 1)?.role
                val nextRole = messages.getOrNull(index + 1)?.role
                val isFirstInRun = previousRole != message.role
                val isLastInRun = nextRole != message.role ||
                    (pendingMessageId != null && index == messages.lastIndex && message.role == CompanionMessageRole.USER)
                val shouldAnimateText = message.role == CompanionMessageRole.ASSISTANT &&
                    animatingAssistantMessageId == message.id &&
                    !isRedCrisisActive &&
                    !reduceMotion
                val topPadding = when {
                    index == 0 -> 4.dp
                    isFirstInRun -> 12.dp
                    else -> 3.dp
                }
                val isLatestAssistantMessage = message.role == CompanionMessageRole.ASSISTANT &&
                    index == messages.lastIndex

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .then(if (reduceMotion) Modifier else Modifier.animateItem())
                        .padding(top = topPadding),
                ) {
                    CompanionBubble(
                        text = message.text,
                        sender = if (message.role == CompanionMessageRole.USER) "Bạn" else nickname,
                        timeLabel = message.timeLabel,
                        isOutgoing = message.role == CompanionMessageRole.USER,
                        isFirstInRun = isFirstInRun,
                        isLastInRun = isLastInRun,
                        showsAvatar = message.role == CompanionMessageRole.ASSISTANT && isLastInRun,
                        animateReveal = shouldAnimateText,
                        announceLiveRegion = isLatestAssistantMessage && isTabVisible,
                        canUseInReport = message.role == CompanionMessageRole.ASSISTANT && !isRedCrisisActive,
                        onDismissKeyboard = onDismissKeyboard,
                        onCopy = { onCopyMessage(message.text) },
                        onUseInReport = { onUseInReport(message.text) },
                        onRevealComplete = { onRevealComplete(message.id) },
                    )

                    if (failedSendAttempt != null && failedSendAttempt.message.id == message.id) {
                        Spacer(modifier = Modifier.height(4.dp))
                        FailedMessageActionsRow(
                            attempt = failedSendAttempt,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            isTabVisible = isTabVisible,
                            onRetry = { onRetryFailedAttempt(failedSendAttempt) },
                            onEdit = { onEditFailedAttempt(failedSendAttempt) },
                            onDiscard = { onDiscardFailedAttempt(failedSendAttempt) },
                        )
                    }
                }
            }

            if (pendingMessageId != null) {
                item(
                    key = "companion_waiting_for_reply",
                    contentType = "companion_waiting_for_reply",
                ) {
                    WaitingForReplyRow(
                        isTabVisible = isTabVisible,
                        onCancel = onCancelPending,
                        modifier = Modifier
                            .then(if (reduceMotion) Modifier else Modifier.animateItem())
                            .padding(top = 12.dp),
                    )
                }
            } else if (failedSendAttempt == null && latestResponse != null) {
                item(
                    key = "companion_response_cards",
                    contentType = "companion_response_cards",
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .then(if (reduceMotion) Modifier else Modifier.animateItem())
                            .padding(top = 12.dp),
                    ) {
                        when {
                            latestResponse.createRedCase || latestResponse.level == "red" -> {
                                CompanionCrisisCard(
                                    hotline = latestResponse.hotline,
                                    isTabVisible = isTabVisible,
                                    shouldRequestFocus = shouldFocusCrisisCard,
                                    onFocused = onCrisisCardFocused,
                                    onDialHotline = onDialHotline,
                                    onTriggerRedReport = onTriggerRedReport,
                                )
                            }

                            isCompanionTurnLimitReached(latestResponse) -> {
                                CompanionTurnLimitCard(
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                    onMessageCounselor = { onOpenReport(prefilledReportDraft) },
                                    onNewSession = onRequestNewSession,
                                )
                            }

                            latestResponse.suggestCounselor -> {
                                CompanionCounselorBridgeRow(
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                    onMessageCounselor = { onOpenReport(prefilledReportDraft) },
                                    onOpenCases = onOpenCases,
                                )
                            }
                        }

                        val remainingTurns = latestResponse.maxTurns - latestResponse.turn
                        if (!isConversationClosed && remainingTurns in 1..2) {
                            Text(
                                text = "Còn $remainingTurns lượt trong phiên.",
                                style = typography.caption,
                                color = colors.textSecondary,
                                modifier = Modifier.padding(top = 8.dp, start = 36.dp),
                            )
                        }
                    }
                }
            }

            item(
                key = "companion_bottom_anchor",
                contentType = "companion_bottom_anchor",
            ) {
                Spacer(modifier = Modifier.height(1.dp))
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun CompanionBubble(
    text: String,
    sender: String,
    timeLabel: String,
    isOutgoing: Boolean,
    isFirstInRun: Boolean,
    isLastInRun: Boolean,
    showsAvatar: Boolean,
    animateReveal: Boolean,
    announceLiveRegion: Boolean,
    canUseInReport: Boolean,
    onDismissKeyboard: () -> Unit,
    onCopy: () -> Unit,
    onUseInReport: () -> Unit,
    onRevealComplete: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val view = LocalView.current
    var showsContextMenu by remember { mutableStateOf(false) }

    val bubbleShape = companionBubbleShape(
        isOutgoing = isOutgoing,
        isFirstInRun = isFirstInRun,
        isLastInRun = isLastInRun,
    )
    val bubbleBackground = if (isOutgoing) colors.prominentAccentFill else colors.pillTrackBackground
    val bubbleTextColor = if (isOutgoing) colors.onProminent else colors.textPrimary
    val bubbleBorder = if (!isOutgoing && isHighContrast) {
        BorderStroke(1.dp, colors.cardStroke)
    } else {
        null
    }

    val accessibilityActions = remember(canUseInReport, onCopy, onUseInReport) {
        buildList {
            add(
                CustomAccessibilityAction(label = "Sao chép") {
                    onCopy()
                    true
                },
            )
            if (canUseInReport) {
                add(
                    CustomAccessibilityAction(label = "Đưa vào nội dung báo cáo") {
                        onUseInReport()
                        true
                    },
                )
            }
        }
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = if (isOutgoing) Alignment.End else Alignment.Start,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = if (isOutgoing) Arrangement.End else Arrangement.Start,
        ) {
            if (isOutgoing) {
                Spacer(modifier = Modifier.width(52.dp))
            } else {
                if (showsAvatar) {
                    CompanionAvatar(size = 32.dp)
                } else {
                    Spacer(modifier = Modifier.width(32.dp))
                }
                Spacer(modifier = Modifier.width(10.dp))
            }

            Box(
                modifier = Modifier.weight(1f, fill = false),
            ) {
                Surface(
                    modifier = Modifier
                        .clip(bubbleShape)
                        .combinedClickable(
                            onClick = onDismissKeyboard,
                            onLongClick = {
                                AppHaptics.mediumImpact(view)
                                showsContextMenu = true
                            },
                            onLongClickLabel = "Tùy chọn tin nhắn",
                        )
                        .semantics(mergeDescendants = true) {
                            contentDescription = "$sender, $timeLabel: $text"
                            customActions = accessibilityActions
                            if (announceLiveRegion) {
                                liveRegion = LiveRegionMode.Polite
                            }
                        },
                    shape = bubbleShape,
                    color = bubbleBackground,
                    contentColor = bubbleTextColor,
                    border = bubbleBorder,
                    shadowElevation = 0.dp,
                    tonalElevation = 0.dp,
                ) {
                    CompanionMessageText(
                        fullText = text,
                        textColor = bubbleTextColor,
                        animateReveal = animateReveal,
                        onRevealComplete = onRevealComplete,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 11.dp),
                    )
                }

                if (showsContextMenu) {
                    DropdownMenu(
                        expanded = true,
                        onDismissRequest = { showsContextMenu = false },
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
                                showsContextMenu = false
                                onCopy()
                            },
                        )
                        if (canUseInReport) {
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = "Đưa vào nội dung báo cáo",
                                        style = typography.subheadline,
                                        color = colors.textPrimary,
                                    )
                                },
                                leadingIcon = {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_shield),
                                        contentDescription = null,
                                        tint = colors.accentText,
                                        modifier = Modifier.size(18.dp),
                                    )
                                },
                                onClick = {
                                    showsContextMenu = false
                                    onUseInReport()
                                },
                            )
                        }
                    }
                }
            }

            if (!isOutgoing) {
                Spacer(modifier = Modifier.width(44.dp))
            }
        }

        if (isLastInRun) {
            Text(
                text = timeLabel,
                style = typography.caption.copy(fontFeatureSettings = "tnum"),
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
private fun CompanionMessageText(
    fullText: String,
    textColor: Color,
    animateReveal: Boolean,
    onRevealComplete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val currentOnRevealComplete by rememberUpdatedState(onRevealComplete)
    if (!animateReveal || reduceMotion) {
        if (animateReveal && reduceMotion) {
            LaunchedEffect(fullText) {
                currentOnRevealComplete()
            }
        }
        Text(
            text = fullText,
            style = typography.body,
            color = textColor,
            modifier = modifier,
        )
        return
    }

    CompanionAnimatedMessageText(
        fullText = fullText,
        textColor = textColor,
        onRevealComplete = onRevealComplete,
        modifier = modifier,
    )
}

@Composable
private fun CompanionAnimatedMessageText(
    fullText: String,
    textColor: Color,
    onRevealComplete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography
    val currentOnRevealComplete by rememberUpdatedState(onRevealComplete)
    val lifecycleState by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val isResumed = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    val wordBoundaries = remember(fullText) {
        computeWordEndIndices(fullText)
    }
    var didComplete by remember(fullText) {
        mutableStateOf(wordBoundaries.size <= 1)
    }
    var visibleCharEnd by remember(fullText) {
        mutableIntStateOf(if (wordBoundaries.size <= 1) fullText.length else 0)
    }
    var elapsedRevealedMillis by remember(fullText) {
        mutableLongStateOf(0L)
    }

    DisposableEffect(fullText) {
        onDispose {
            if (!didComplete) {
                didComplete = true
                currentOnRevealComplete()
            }
        }
    }

    LaunchedEffect(fullText, isResumed) {
        if (didComplete) {
            return@LaunchedEffect
        }
        if (wordBoundaries.size <= 1) {
            didComplete = true
            visibleCharEnd = fullText.length
            currentOnRevealComplete()
            return@LaunchedEffect
        }
        if (!isResumed) {
            return@LaunchedEffect
        }

        val targetDurationMillis = (wordBoundaries.size * REVEAL_PER_WORD_MS)
            .coerceIn(REVEAL_MIN_DURATION_MS, REVEAL_MAX_DURATION_MS)
        var lastTickMillis = companionMonotonicClockMillis()
        while (isActive) {
            val nowMillis = companionMonotonicClockMillis()
            elapsedRevealedMillis += (nowMillis - lastTickMillis).coerceIn(0L, REVEAL_MAX_TICK_DELTA_MS)
            lastTickMillis = nowMillis
            val fraction = (elapsedRevealedMillis.toDouble() / targetDurationMillis.toDouble())
                .coerceIn(0.0, 1.0)
            if (fraction >= 1.0) {
                visibleCharEnd = fullText.length
                didComplete = true
                currentOnRevealComplete()
                break
            }
            val tokenIndex = floor(fraction * wordBoundaries.size.toDouble())
                .toInt()
                .coerceIn(0, wordBoundaries.lastIndex)
            visibleCharEnd = wordBoundaries[tokenIndex]
            delay(REVEAL_FRAME_INTERVAL_MS)
        }
    }

    if (didComplete || visibleCharEnd >= fullText.length) {
        Text(
            text = fullText,
            style = typography.body,
            color = textColor,
            modifier = modifier,
        )
    } else {
        val revealedText = remember(fullText, visibleCharEnd) {
            buildAnnotatedString {
                append(fullText)
                if (visibleCharEnd < fullText.length) {
                    addStyle(
                        style = SpanStyle(color = Color.Transparent),
                        start = visibleCharEnd,
                        end = fullText.length,
                    )
                }
            }
        }
        Text(
            text = revealedText,
            style = typography.body,
            color = textColor,
            modifier = modifier,
        )
    }
}

@Composable
private fun WaitingForReplyRow(
    isTabVisible: Boolean,
    onCancel: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Row(
        modifier = modifier.fillMaxWidth(),
        verticalAlignment = Alignment.Bottom,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        ShieldPose(
            pose = ShieldPoseKind.LISTEN,
            size = 32.dp,
        )
        TypingIndicatorBubble(isVisible = isTabVisible)
        IconButton(
            onClick = onCancel,
            modifier = Modifier.size(AppLayout.minTouchTarget),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_stop_circle),
                contentDescription = "Dừng chờ phản hồi",
                tint = colors.textSecondary,
                modifier = Modifier.size(22.dp),
            )
        }
        Spacer(modifier = Modifier.weight(1f))
    }
}

@Composable
private fun FailedMessageActionsRow(
    attempt: FailedSendAttempt,
    isAccessibilityFontScale: Boolean,
    isTabVisible: Boolean,
    onRetry: () -> Unit,
    onEdit: () -> Unit,
    onDiscard: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    var showsOptionsMenu by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.semantics(mergeDescendants = true) {
                if (isTabVisible) {
                    liveRegion = LiveRegionMode.Polite
                }
            },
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

        val optionsControl: @Composable () -> Unit = {
            Box {
                IconButton(
                    onClick = { showsOptionsMenu = true },
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_more),
                        contentDescription = "Tùy chọn tin nhắn lỗi",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(20.dp),
                    )
                }

                if (showsOptionsMenu) {
                    DropdownMenu(
                        expanded = true,
                        onDismissRequest = { showsOptionsMenu = false },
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
                            onClick = {
                                showsOptionsMenu = false
                                onEdit()
                            },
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
                            onClick = {
                                showsOptionsMenu = false
                                onDiscard()
                            },
                        )
                    }
                }
            }
        }

        val retryControl: @Composable () -> Unit = {
            TextButton(
                onClick = onRetry,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                        contentDescription = null,
                        tint = colors.accentText,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = "Gửi lại",
                        style = typography.detailSemibold,
                        color = colors.accentText,
                    )
                }
            }
        }

        if (isAccessibilityFontScale) {
            Column(
                horizontalAlignment = Alignment.End,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                optionsControl()
                retryControl()
            }
        } else {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                optionsControl()
                retryControl()
            }
        }
    }
}

@Composable
private fun CompanionCrisisCard(
    hotline: String?,
    isTabVisible: Boolean,
    shouldRequestFocus: Boolean,
    onFocused: () -> Unit,
    onDialHotline: (String) -> Unit,
    onTriggerRedReport: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val currentOnFocused by rememberUpdatedState(onFocused)
    val sanitizedNumber = digitsOnly(hotline).ifEmpty { DEFAULT_HOTLINE_NUMBER }
    val titleFocusRequester = remember { FocusRequester() }

    LaunchedEffect(shouldRequestFocus) {
        if (shouldRequestFocus) {
            runCatching { titleFocusRequester.requestFocus() }
            currentOnFocused()
        }
    }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = colors.urgentSurfaceBackground,
        contentColor = colors.textPrimary,
        border = if (isHighContrast) BorderStroke(1.5.dp, colors.laneRed.copy(alpha = 0.65f)) else null,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_warning),
                    contentDescription = null,
                    tint = colors.laneRed,
                    modifier = Modifier.size(24.dp),
                )
                Text(
                    text = "Cần hỗ trợ ngay",
                    style = typography.action,
                    color = colors.laneRed,
                    modifier = Modifier
                        .focusRequester(titleFocusRequester)
                        .focusable()
                        .semantics {
                            heading()
                            if (isTabVisible) {
                                liveRegion = LiveRegionMode.Assertive
                            }
                        },
                )
            }

            Text(
                text = "AI đã dừng trò chuyện. Hãy tìm người lớn tin cậy hoặc gọi tổng đài.",
                style = typography.body,
                color = colors.textPrimary,
            )

            ProminentCapsuleButton(
                text = "Gọi Tổng đài $sanitizedNumber (24/7, miễn phí)",
                onClick = { onDialHotline(sanitizedNumber) },
                isDestructive = true,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_phone),
                        contentDescription = null,
                        tint = colors.onProminent,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            SecondaryCapsuleButton(
                text = "Mở báo cáo khẩn cấp",
                onClick = onTriggerRedReport,
                tint = colors.laneRed,
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 50.dp),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_shield),
                        contentDescription = null,
                        tint = colors.laneRed,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }
    }
}

@Composable
private fun CompanionCounselorBridgeRow(
    isAccessibilityFontScale: Boolean,
    onMessageCounselor: () -> Unit,
    onOpenCases: () -> Unit,
) {
    val colors = KeBenTheme.colors

    val primaryButton: @Composable (Modifier) -> Unit = { buttonModifier ->
        ProminentCapsuleButton(
            text = "Nhắn tư vấn viên",
            onClick = onMessageCounselor,
            modifier = buttonModifier,
            leadingIcon = {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_chat_alert),
                    contentDescription = null,
                    tint = colors.onProminent,
                    modifier = Modifier.size(18.dp),
                )
            },
        )
    }

    val secondaryButton: @Composable (Modifier) -> Unit = { buttonModifier ->
        SecondaryCapsuleButton(
            text = "Xem hồ sơ đã gửi",
            onClick = onOpenCases,
            modifier = buttonModifier,
            leadingIcon = {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_vault),
                    contentDescription = null,
                    tint = colors.accentText,
                    modifier = Modifier.size(18.dp),
                )
            },
        )
    }

    if (isAccessibilityFontScale) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            primaryButton(Modifier.fillMaxWidth())
            secondaryButton(Modifier.fillMaxWidth())
        }
    } else {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            primaryButton(Modifier.weight(1f))
            secondaryButton(Modifier.weight(1f))
        }
    }
}

@Composable
private fun CompanionTurnLimitCard(
    isAccessibilityFontScale: Boolean,
    onMessageCounselor: () -> Unit,
    onNewSession: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = 4.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        HorizontalDivider(color = colors.cardStroke)

        Text(
            text = "Phiên đã hết lượt",
            style = typography.detailSemibold,
            color = colors.textSecondary,
            modifier = Modifier.semantics { heading() },
        )

        val counselorButton: @Composable (Modifier) -> Unit = { buttonModifier ->
            ProminentCapsuleButton(
                text = "Nhắn tư vấn viên",
                onClick = onMessageCounselor,
                modifier = buttonModifier,
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_chat_alert),
                        contentDescription = null,
                        tint = colors.onProminent,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }

        val newSessionButton: @Composable (Modifier) -> Unit = { buttonModifier ->
            SecondaryCapsuleButton(
                text = "Phiên mới",
                onClick = onNewSession,
                modifier = buttonModifier,
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                        contentDescription = null,
                        tint = colors.accentText,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }

        if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                counselorButton(Modifier.fillMaxWidth())
                newSessionButton(Modifier.fillMaxWidth())
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                counselorButton(Modifier.weight(1f))
                newSessionButton(Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun CompanionJumpToLatestOverlay(
    visible: Boolean,
    hasUnseenReply: Boolean,
    reduceMotion: Boolean,
    onJumpToLatest: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current
    val jumpOffsetPx = remember(density) { with(density) { 8.dp.roundToPx() } }

    Box(
        modifier = modifier,
        contentAlignment = Alignment.BottomEnd,
    ) {
        AnimatedVisibility(
            visible = visible,
            enter = if (reduceMotion) {
                EnterTransition.None
            } else {
                fadeIn(animationSpec = AppMotion.feedbackTween) +
                    slideInVertically(
                        animationSpec = AppMotion.feedbackTween<IntOffset>(),
                    ) { jumpOffsetPx }
            },
            exit = if (reduceMotion) {
                ExitTransition.None
            } else {
                fadeOut(animationSpec = AppMotion.feedbackTween)
            },
        ) {
            CompanionJumpToLatestButton(
                hasUnseenReply = hasUnseenReply,
                onClick = onJumpToLatest,
            )
        }
    }
}

@Composable
private fun CompanionJumpToLatestButton(
    hasUnseenReply: Boolean,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        onClick = onClick,
        modifier = Modifier
            .defaultMinSize(minWidth = AppLayout.minTouchTarget, minHeight = AppLayout.minTouchTarget)
            .semantics {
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

@Composable
private fun CompanionRateLimitCountdownHost(
    notice: CompanionRateLimitNotice?,
    currentElapsedMillis: () -> Long,
    onExpired: (CompanionRateLimitNotice) -> Unit,
) {
    val currentClock by rememberUpdatedState(currentElapsedMillis)
    val currentOnExpired by rememberUpdatedState(onExpired)
    var remainingSeconds by remember(notice) {
        mutableIntStateOf(notice?.remainingSeconds(currentClock()) ?: 0)
    }

    LaunchedEffect(notice) {
        val activeNotice = notice ?: return@LaunchedEffect
        while (isActive) {
            val remaining = activeNotice.remainingSeconds(currentClock())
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
private fun CompanionComposerBar(
    sessionState: CompanionSessionState,
    draftReplaceText: String,
    draftReplaceNonce: Int,
    resetEpoch: Long,
    focusRequestNonce: Int,
    canSend: Boolean,
    focusRequester: FocusRequester,
    onStartGuidedFlow: (CompanionFlow) -> Unit,
    onSend: (String) -> Boolean,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentResetEpoch by rememberUpdatedState(resetEpoch)

    var draftText by remember(sessionState) { mutableStateOf(sessionState.currentDraftText()) }
    var lastAppliedDraftNonce by remember(sessionState) { mutableIntStateOf(draftReplaceNonce) }
    var lastAppliedFocusNonce by remember(sessionState) { mutableIntStateOf(focusRequestNonce) }
    var showGuidedMenu by remember { mutableStateOf(false) }

    LaunchedEffect(draftReplaceNonce, focusRequestNonce) {
        if (draftReplaceNonce != lastAppliedDraftNonce) {
            lastAppliedDraftNonce = draftReplaceNonce
            draftText = draftReplaceText
        }
        if (focusRequestNonce != lastAppliedFocusNonce) {
            lastAppliedFocusNonce = focusRequestNonce
            runCatching { focusRequester.requestFocus() }
        }
    }

    DisposableEffect(lifecycleOwner, sessionState) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                sessionState.syncDraftText(
                    text = draftText,
                    expectedResetEpoch = currentResetEpoch,
                )
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            sessionState.syncDraftText(
                text = draftText,
                expectedResetEpoch = currentResetEpoch,
            )
        }
    }

    val interactionSource = remember { MutableInteractionSource() }
    val isFocused by interactionSource.collectIsFocusedAsState()
    val scalarCount = if (draftText.length >= COUNTER_VISIBLE_THRESHOLD_SCALARS) {
        CaseTextFormat.unicodeScalarCount(draftText)
    } else {
        0
    }
    val readyToSend = canSend && draftText.trim().isNotEmpty()
    val borderColor = when {
        isFocused -> colors.accentText
        isHighContrast -> colors.inputStroke
        else -> Color.Transparent
    }
    val borderWidth = if (isFocused) 1.5.dp else 1.dp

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
                .padding(horizontal = AppLayout.compactHorizontal, vertical = 10.dp),
            horizontalAlignment = Alignment.End,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (scalarCount >= COUNTER_VISIBLE_THRESHOLD_SCALARS) {
                Text(
                    text = "$scalarCount/$MAX_COMPANION_MESSAGE_SCALARS",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = if (scalarCount >= COUNTER_WARNING_THRESHOLD_SCALARS) {
                        colors.statusWarning
                    } else {
                        colors.textSecondary
                    },
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Bottom,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Box {
                    IconButton(
                        onClick = { showGuidedMenu = true },
                        enabled = canSend,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_plus),
                            contentDescription = "Bài tập và gợi ý",
                            tint = if (canSend) colors.accentText else colors.textTertiary,
                            modifier = Modifier.size(24.dp),
                        )
                    }

                    if (showGuidedMenu) {
                        DropdownMenu(
                            expanded = true,
                            onDismissRequest = { showGuidedMenu = false },
                            containerColor = colors.cardBackground,
                        ) {
                            for (flow in CompanionFlow.entries) {
                                DropdownMenuItem(
                                    text = {
                                        Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
                                            Text(
                                                text = flow.label,
                                                style = typography.subheadline,
                                                color = colors.textPrimary,
                                            )
                                            Text(
                                                text = flow.subtitle,
                                                style = typography.caption,
                                                color = colors.textSecondary,
                                            )
                                        }
                                    },
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(id = flow.iconRes),
                                            contentDescription = null,
                                            tint = flow.tintColor(colors),
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                    onClick = {
                                        showGuidedMenu = false
                                        onStartGuidedFlow(flow)
                                    },
                                )
                            }
                        }
                    }
                }

                BasicTextField(
                    value = draftText,
                    onValueChange = { nextValue ->
                        val capped = CaseTextFormat.truncateUnicodeScalars(
                            text = nextValue,
                            maxScalars = MAX_COMPANION_MESSAGE_SCALARS,
                        )
                        draftText = capped
                        sessionState.syncDraftText(
                            text = capped,
                            expectedResetEpoch = currentResetEpoch,
                        )
                    },
                    modifier = Modifier
                        .weight(1f)
                        .heightIn(min = AppLayout.minTouchTarget)
                        .focusRequester(focusRequester)
                        .semantics { contentDescription = "Soạn tin nhắn" },
                    textStyle = typography.body.copy(color = colors.textPrimary),
                    keyboardOptions = KeyboardOptions(
                        capitalization = KeyboardCapitalization.Sentences,
                    ),
                    maxLines = 5,
                    minLines = 1,
                    interactionSource = interactionSource,
                    cursorBrush = SolidColor(colors.accentText),
                    decorationBox = { innerTextField ->
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = AppLayout.minTouchTarget)
                                .clip(companionComposerFieldShape)
                                .background(colors.pillTrackBackground, companionComposerFieldShape)
                                .border(
                                    BorderStroke(borderWidth, borderColor),
                                    companionComposerFieldShape,
                                )
                                .padding(horizontal = 16.dp, vertical = 12.dp),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (draftText.isEmpty()) {
                                Text(
                                    text = "Nhắn tin…",
                                    style = typography.body,
                                    color = colors.textTertiary,
                                )
                            }
                            innerTextField()
                        }
                    },
                )

                val sendInteractionSource = remember { MutableInteractionSource() }
                val isSendPressed by sendInteractionSource.collectIsPressedAsState()
                val sendScaleState = animateFloatAsState(
                    targetValue = if (isSendPressed && readyToSend && !reduceMotion) {
                        SEND_BUTTON_PRESSED_SCALE
                    } else {
                        1f
                    },
                    animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                    label = "companionSendButtonScale",
                )

                IconButton(
                    onClick = {
                        if (onSend(draftText)) {
                            lastAppliedDraftNonce = sessionState.uiState.value.draftReplaceNonce
                            draftText = ""
                        }
                    },
                    enabled = readyToSend,
                    interactionSource = sendInteractionSource,
                    modifier = Modifier
                        .size(AppLayout.minTouchTarget)
                        .graphicsLayer {
                            scaleX = sendScaleState.value
                            scaleY = sendScaleState.value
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

private fun isCompanionTurnLimitReached(response: AiTurnResponse): Boolean =
    response.turnLimitReached || (response.maxTurns > 0 && response.turn >= response.maxTurns)

private fun formatCompanionTime(epochMillis: Long): String =
    Instant.ofEpochMilli(epochMillis)
        .atZone(ZoneId.systemDefault())
        .format(companionTimeFormatter)

private fun digitsOnly(raw: String?): String =
    raw.orEmpty().filter { character -> character.isDigit() }

private fun extractCooldownSummary(fullMessage: String): String =
    fullMessage.substringBefore('.').trim().ifEmpty { fullMessage }

private fun resolveCompanionErrorMessage(
    error: Throwable,
    appState: AppState,
): String = when (error) {
    is CancellationException -> CANCELLED_SEND_MESSAGE
    is ApiError -> error.message
    is IOException -> appState.networkErrorMessage(error)
    else -> error.message?.takeIf { text -> text.isNotBlank() }
        ?: "Đã có lỗi xảy ra. Vui lòng thử lại."
}

private fun computeWordEndIndices(text: String): List<Int> {
    val indices = mutableListOf<Int>()
    var index = 0
    var inWhitespace = false
    while (index < text.length) {
        val codePoint = text.codePointAt(index)
        val nextIndex = index + Character.charCount(codePoint)
        val isSpace = Character.isWhitespace(codePoint)
        if (isSpace && !inWhitespace) {
            indices.add(nextIndex)
        }
        inWhitespace = isSpace
        index = nextIndex
    }
    if (indices.isEmpty() || indices.last() != text.length) {
        indices.add(text.length)
    }
    return indices
}

private fun companionMonotonicClockMillis(): Long {
    val elapsed = runCatching { SystemClock.elapsedRealtime() }.getOrDefault(0L)
    return if (elapsed > 0L) elapsed else System.currentTimeMillis()
}

@Suppress("DEPRECATION")
private fun announceForAccessibility(view: View, text: String) {
    if (text.isNotBlank()) {
        view.announceForAccessibility(text)
    }
}
