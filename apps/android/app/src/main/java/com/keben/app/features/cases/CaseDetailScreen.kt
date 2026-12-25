package com.keben.app.features.cases

import android.Manifest
import android.net.Uri
import android.os.Build
import android.os.SystemClock
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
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
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.only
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
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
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
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.ChatSpamGuard
import com.keben.app.core.design.HotlineFallbackDialog
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ProtectedEvidenceImage
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.ReadingWidthBox
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.SpamCheckResult
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.horizontalShake
import com.keben.app.core.design.launchHotlineDial
import com.keben.app.core.models.CaseAttachment
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseMessage
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.networking.ApiError
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.MessageThreadKey
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.VaultError
import com.keben.app.features.vault.VaultEvidencePickerSheet
import com.keben.app.features.vault.VaultItem
import java.io.IOException
import java.util.Arrays
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.random.Random
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val MAX_CASE_MESSAGE_SCALARS = 4000
private const val CHAT_COUNTER_VISIBLE_THRESHOLD = 3200
private const val CHAT_COUNTER_WARNING_THRESHOLD = 3800
private const val SEND_BUTTON_PRESSED_SCALE = 0.92f
private const val ACCESSIBILITY_FONT_SCALE_THRESHOLD = 1.35f
private const val RATE_LIMIT_TICK_INTERVAL_MS = 250L
private const val NEAR_LATEST_THRESHOLD_DP = 64
private const val POLL_BASE_SECONDS = 10.0
private const val POLL_MAX_SECONDS = 60.0
private const val POLL_JITTER_MIN = 0.85
private const val POLL_JITTER_MAX = 1.15
private const val HOTLINE_NUMBER = "111"
private const val STUDENT_ROLE = "student"
private const val QUICK_MEET_SNIPPET = "Mình muốn gặp trực tiếp"
private const val SENSITIVE_REPICK_ERROR =
    "Tệp cũ không giữ dữ liệu gốc để bảo vệ quyền riêng tư; hãy chọn lại nếu bạn muốn đính kèm tệp."
private const val GENERIC_CASE_ERROR = "Đã có lỗi xảy ra. Vui lòng thử lại."

private enum class CaseDetailTab {
    CHAT,
    INFO,
}

private enum class ActiveCaseDetailSheet {
    VAULT_PICKER,
    CLOSE_CASE,
    REOPEN_CASE,
    DELETE_CASE,
}

@Immutable
private data class CaseLoadError(
    val message: String,
    val isNetwork: Boolean,
)

@Immutable
private data class CaseRateLimitNotice(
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

    fun mergedWith(previous: CaseRateLimitNotice?): CaseRateLimitNotice {
        if (previous == null) {
            return this
        }
        return CaseRateLimitNotice(
            message = message,
            expiresAtElapsedMillis = maxOf(expiresAtElapsedMillis, previous.expiresAtElapsedMillis),
            totalSeconds = maxOf(totalSeconds, previous.totalSeconds),
        )
    }
}

@Immutable
private data class CaseProgressStage(
    val step: Int,
    val title: String,
    @param:DrawableRes
    val iconRes: Int,
)

@Stable
private class CaseDraftCache {
    var text: String = ""
}

private val composerFieldShape: RoundedCornerShape = RoundedCornerShape(22.dp)
private val bubbleFullCorner = 18.dp
private val bubbleTightCorner = 5.dp
private val studentSingleBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleFullCorner,
    topEnd = bubbleFullCorner,
    bottomEnd = bubbleFullCorner,
    bottomStart = bubbleFullCorner,
)
private val studentFirstBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleFullCorner,
    topEnd = bubbleFullCorner,
    bottomEnd = bubbleTightCorner,
    bottomStart = bubbleFullCorner,
)
private val studentMiddleBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleFullCorner,
    topEnd = bubbleTightCorner,
    bottomEnd = bubbleTightCorner,
    bottomStart = bubbleFullCorner,
)
private val studentLastBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleFullCorner,
    topEnd = bubbleTightCorner,
    bottomEnd = bubbleFullCorner,
    bottomStart = bubbleFullCorner,
)
private val counselorFirstBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleFullCorner,
    topEnd = bubbleFullCorner,
    bottomEnd = bubbleFullCorner,
    bottomStart = bubbleTightCorner,
)
private val counselorMiddleBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleTightCorner,
    topEnd = bubbleFullCorner,
    bottomEnd = bubbleFullCorner,
    bottomStart = bubbleTightCorner,
)
private val counselorLastBubbleShape: RoundedCornerShape = RoundedCornerShape(
    topStart = bubbleTightCorner,
    topEnd = bubbleFullCorner,
    bottomEnd = bubbleFullCorner,
    bottomStart = bubbleFullCorner,
)

private fun bubbleShapeFor(
    isStudent: Boolean,
    isFirstInRun: Boolean,
    isLastInRun: Boolean,
): RoundedCornerShape {
    return if (isStudent) {
        when {
            isFirstInRun && isLastInRun -> studentSingleBubbleShape
            isFirstInRun -> studentFirstBubbleShape
            isLastInRun -> studentLastBubbleShape
            else -> studentMiddleBubbleShape
        }
    } else {
        when {
            isFirstInRun && isLastInRun -> studentSingleBubbleShape
            isFirstInRun -> counselorFirstBubbleShape
            isLastInRun -> counselorLastBubbleShape
            else -> counselorMiddleBubbleShape
        }
    }
}

private val caseProgressStages: List<CaseProgressStage> = listOf(
    CaseProgressStage(step = 1, title = "Gửi", iconRes = R.drawable.ic_keben_send),
    CaseProgressStage(step = 2, title = "Tiếp nhận", iconRes = R.drawable.ic_keben_friends),
    CaseProgressStage(step = 3, title = "Xử lý", iconRes = R.drawable.ic_keben_clock),
    CaseProgressStage(step = 4, title = "Đóng", iconRes = R.drawable.ic_keben_check_circle),
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CaseDetailScreen(
    caseId: String,
    appState: AppState,
    vault: EvidenceVaultStore,
    notifications: MessageNotificationCenter,
    biometrics: BiometricAuthenticator,
    onBack: () -> Unit,
    onCaseUpdated: (CaseItem) -> Unit,
    onCaseDeleted: (String) -> Unit,
    modifier: Modifier = Modifier,
    openChatTabNonce: Int = 0,
    isTabVisible: Boolean = true,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val context = LocalContext.current
    val view = LocalView.current
    val density = LocalDensity.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()

    val isAccessibilityFontScale = density.fontScale >= ACCESSIBILITY_FONT_SCALE_THRESHOLD
    val nearLatestThresholdPx = remember(density) {
        with(density) { NEAR_LATEST_THRESHOLD_DP.dp.roundToPx() }
    }

    val currentCaseId by rememberUpdatedState(caseId)
    val currentOnBack by rememberUpdatedState(onBack)
    val currentOnCaseUpdated by rememberUpdatedState(onCaseUpdated)
    val currentOnCaseDeleted by rememberUpdatedState(onCaseDeleted)

    val session by appState.session.collectAsStateWithLifecycle()
    val isCaseRealtimeConnected by appState.isCaseRealtimeConnected.collectAsStateWithLifecycle()
    val isVaultUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val isForeground = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    var detail by remember { mutableStateOf<CaseDetail?>(null) }
    var isLoading by remember { mutableStateOf(false) }
    var isPullRefreshing by remember { mutableStateOf(false) }
    var loadError by remember { mutableStateOf<CaseLoadError?>(null) }
    var selectedTab by rememberSaveable(caseId) { mutableStateOf(CaseDetailTab.CHAT) }
    var showsAttachmentUploader by remember { mutableStateOf(false) }
    var showsOptionsMenu by remember { mutableStateOf(false) }
    var activeSheet by remember { mutableStateOf<ActiveCaseDetailSheet?>(null) }
    var modalSubmitting by remember { mutableStateOf(false) }
    var modalErrorMessage by remember { mutableStateOf<String?>(null) }

    var stagedEvidence by remember { mutableStateOf<StagedCaseEvidence?>(null) }
    var revealStagedPreview by remember { mutableStateOf(false) }
    var sensitiveUnder18 by remember { mutableStateOf(false) }
    var attachmentNote by remember(caseId) { mutableStateOf("") }
    var isLoadingPhoto by remember { mutableStateOf(false) }
    var isLoadingFromVault by remember { mutableStateOf(false) }
    var mediaLoadGeneration by remember { mutableIntStateOf(0) }
    var mediaLoadJob by remember { mutableStateOf<Job?>(null) }
    var isUploadingAttachment by remember { mutableStateOf(false) }
    var attachmentError by remember { mutableStateOf<String?>(null) }
    var attachmentSuccessMessage by remember { mutableStateOf<String?>(null) }

    val draftCache = remember(caseId) {
        CaseDraftCache().apply {
            text = appState.caseChatDrafts[caseId].orEmpty()
        }
    }
    var isSendingMessage by remember { mutableStateOf(false) }
    var sendMessageGeneration by remember { mutableIntStateOf(0) }
    var isComposerFocused by remember { mutableStateOf(false) }
    var messageError by remember { mutableStateOf<String?>(null) }
    val spamGuard = remember(caseId) {
        ChatSpamGuard(
            bypassUrgent = true,
            clockMillis = ::caseDetailMonotonicClockMillis,
        )
    }
    var rateLimitNotice by remember { mutableStateOf<CaseRateLimitNotice?>(null) }
    var rateLimitShakeCount by remember { mutableIntStateOf(0) }

    val chatListState = rememberLazyListState()
    var lastScrolledMessageId by remember { mutableStateOf<String?>(null) }
    var lastHandledScrollMessageId by remember(caseId) { mutableStateOf<String?>(null) }
    var hasUnseenReply by remember { mutableStateOf(false) }
    var lastStableNearLatest by remember(caseId) { mutableStateOf(true) }
    var ignoreNextNearLatestDrop by remember(caseId) { mutableStateOf(false) }
    var scrollRequest by remember { mutableIntStateOf(0) }
    var hasAutoScrolledInitial by remember { mutableStateOf(false) }
    var pendingRealtimeRefresh by remember(caseId) { mutableStateOf(false) }
    var lastObservedOpenChatTabNonce by remember { mutableIntStateOf(openChatTabNonce) }
    var previousViewportHeightPx by remember { mutableIntStateOf(0) }
    var showsDialFallbackDialog by remember { mutableStateOf(false) }
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }
    var liveAnnouncement by remember { mutableStateOf("") }
    var liveAnnouncementNonce by remember { mutableIntStateOf(0) }
    var mutationEpoch by remember { mutableIntStateOf(0) }
    var loadGeneration by remember { mutableIntStateOf(0) }
    val isInBackground = remember { AtomicBoolean(false) }
    val isScreenDisposed = remember { AtomicBoolean(false) }

    fun currentIsClosed(): Boolean = detail?.caseItem?.status == CaseStatus.CLOSED
    fun currentIsSensitiveCategory(): Boolean = detail?.caseItem?.category == CaseCategory.SENSITIVE_MEDIA
    fun currentEffectiveSensitiveUnder18(): Boolean = currentIsSensitiveCategory() || sensitiveUnder18
    fun currentIsForeground(): Boolean = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    val isClosed = currentIsClosed()
    val isSensitiveCategory = currentIsSensitiveCategory()
    val effectiveSensitiveUnder18 = currentEffectiveSensitiveUnder18()

    val isNearLatest by remember(chatListState, nearLatestThresholdPx) {
        derivedStateOf {
            val activeDetail = detail
            if (activeDetail == null || activeDetail.messages.isEmpty()) {
                return@derivedStateOf true
            }
            val layoutInfo = chatListState.layoutInfo
            val totalItems = layoutInfo.totalItemsCount
            if (totalItems == 0) {
                return@derivedStateOf true
            }
            val lastVisible = layoutInfo.visibleItemsInfo.lastOrNull() ?: return@derivedStateOf true
            if (lastVisible.index < totalItems - 2) {
                return@derivedStateOf false
            }
            val overflowPx = (lastVisible.offset + lastVisible.size) - layoutInfo.viewportEndOffset
            overflowPx <= nearLatestThresholdPx
        }
    }

    val latestIsTabVisible by rememberUpdatedState(isTabVisible)

    val notificationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            notifications.setNotificationsEnabled(
                enabled = true,
                session = appState.currentSession,
            )
        } else {
            notifications.refreshPermissionState()
        }
    }

    fun dismissKeyboard() {
        isComposerFocused = false
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun postAnnouncement(message: String) {
        liveAnnouncement = message
        liveAnnouncementNonce += 1
    }

    fun stripSensitiveStagedBytes() {
        val currentStaged = stagedEvidence ?: return
        zeroStagedEvidenceBytes(currentStaged)
        stagedEvidence = currentStaged.strippedForSensitiveMode()
        revealStagedPreview = false
    }

    fun clearStagedEvidence(clearNote: Boolean = false) {
        mediaLoadGeneration += 1
        mediaLoadJob?.cancel()
        mediaLoadJob = null
        isLoadingPhoto = false
        isLoadingFromVault = false
        zeroStagedEvidenceBytes(stagedEvidence)
        stagedEvidence = null
        revealStagedPreview = false
        if (clearNote) {
            attachmentNote = ""
        }
    }

    fun wipeVaultStagedEvidence() {
        if (isLoadingFromVault) {
            mediaLoadGeneration += 1
            mediaLoadJob?.cancel()
            mediaLoadJob = null
            isLoadingPhoto = false
            isLoadingFromVault = false
        }
        if (stagedEvidence?.isFromVault == true) {
            mediaLoadGeneration += 1
            zeroStagedEvidenceBytes(stagedEvidence)
            stagedEvidence = null
            revealStagedPreview = false
            attachmentError = null
        }
    }

    fun clearRateLimitCooldown() {
        rateLimitNotice = null
    }

    fun showRateLimitCooldown(incoming: CaseRateLimitNotice) {
        rateLimitShakeCount += 1
        AppHaptics.error(view)
        rateLimitNotice = incoming.mergedWith(rateLimitNotice)
    }

    fun markCurrentCaseSeen(loaded: CaseDetail) {
        notifications.markCaseSeen(
            caseId = loaded.caseItem.id,
            updatedAt = loaded.caseItem.updatedAt,
            latestIncomingMessageId = loaded.messages
                .lastOrNull { message -> message.senderRole != STUDENT_ROLE }
                ?.id,
        )
    }

    fun syncActiveNotificationThread() {
        if (
            currentIsForeground() &&
            latestIsTabVisible &&
            selectedTab == CaseDetailTab.CHAT &&
            detail?.caseItem?.id == currentCaseId &&
            appState.currentSession != null
        ) {
            notifications.setActiveThread(MessageThreadKey.CaseThread(currentCaseId))
        } else {
            notifications.clearActiveThread(ifMatching = MessageThreadKey.CaseThread(currentCaseId))
        }
    }

    suspend fun loadDetail(
        showSpinner: Boolean,
        isBackgroundPoll: Boolean = false,
        isUserRefresh: Boolean = false,
    ): Boolean {
        val targetCaseId = currentCaseId
        val expectedUserId = appState.currentSession?.userId
        val epochAtStart = mutationEpoch
        val generation: Int
        if (!isBackgroundPoll) {
            loadGeneration += 1
            generation = loadGeneration
            if (showSpinner) {
                isLoading = true
            }
            if (isUserRefresh) {
                isPullRefreshing = true
            }
            loadError = null
        } else {
            generation = loadGeneration
        }

        return try {
            val loaded = appState.authorized { auth ->
                appState.api.caseDetail(id = targetCaseId, auth = auth)
            }
            if (
                isScreenDisposed.get() ||
                currentCaseId != targetCaseId ||
                appState.currentSession?.userId != expectedUserId ||
                epochAtStart != mutationEpoch ||
                loadGeneration != generation
            ) {
                return true
            }

            val previousLastId = detail?.messages?.lastOrNull()?.id
            if (detail != loaded) {
                detail = loaded
                appState.upsertCachedCase(loaded.caseItem)
                currentOnCaseUpdated(loaded.caseItem)
            }

            val isViewingChat = selectedTab == CaseDetailTab.CHAT &&
                currentIsForeground() &&
                latestIsTabVisible
            if (isViewingChat) {
                syncActiveNotificationThread()
                markCurrentCaseSeen(loaded)
            }

            val newestId = loaded.messages.lastOrNull()?.id
            if (newestId != null && newestId != previousLastId) {
                if (previousLastId != null) {
                    if (isNearLatest) {
                        lastScrolledMessageId = newestId
                    } else {
                        hasUnseenReply = true
                    }
                }

                if (isViewingChat && previousLastId != null) {
                    val previousIndex = loaded.messages.indexOfLast { message ->
                        message.id == previousLastId
                    }
                    if (previousIndex >= 0 && previousIndex + 1 < loaded.messages.size) {
                        val latestIncoming = loaded.messages
                            .subList(previousIndex + 1, loaded.messages.size)
                            .lastOrNull { message -> message.senderRole != STUDENT_ROLE }
                        if (latestIncoming != null) {
                            AppHaptics.lightImpact(view)
                            notifications.playIncomingPop()
                            val senderName = CaseTextFormat.roleDisplayName(latestIncoming.senderRole)
                            postAnnouncement("Tin nhắn mới từ $senderName: ${latestIncoming.body}")
                        }
                    }
                }
            }

            loadError = null
            if (loaded.caseItem.category == CaseCategory.SENSITIVE_MEDIA) {
                sensitiveUnder18 = true
                stripSensitiveStagedBytes()
            }
            true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Exception) {
            if (
                isScreenDisposed.get() ||
                currentCaseId != targetCaseId ||
                appState.currentSession?.userId != expectedUserId ||
                loadGeneration != generation
            ) {
                return true
            }
            if (error is ApiError.Server && error.statusCode == 404 && detail != null) {
                appState.removeCachedCase(targetCaseId)
                currentOnCaseDeleted(targetCaseId)
                return true
            }
            if (!isBackgroundPoll || detail == null) {
                loadError = CaseLoadError(
                    message = resolveCaseErrorMessage(error, appState),
                    isNetwork = error is IOException,
                )
            }
            false
        } finally {
            if (
                !isBackgroundPoll &&
                !isScreenDisposed.get() &&
                loadGeneration == generation &&
                currentCaseId == targetCaseId
            ) {
                isLoading = false
                isPullRefreshing = false
            }
        }
    }

    fun handleSensitiveToggleChanged(checked: Boolean) {
        if (isSensitiveCategory) {
            return
        }
        AppHaptics.selection(view)
        sensitiveUnder18 = checked
        if (checked) {
            stripSensitiveStagedBytes()
        } else {
            val existing = stagedEvidence
            if (existing != null) {
                if (existing.strippedForSensitivity) {
                    zeroStagedEvidenceBytes(existing)
                    stagedEvidence = null
                    revealStagedPreview = false
                    attachmentError = SENSITIVE_REPICK_ERROR
                } else if (existing.isSensitiveUnder18) {
                    stagedEvidence = existing.copy(isSensitiveUnder18 = false)
                }
            }
        }
    }

    fun loadPickedUri(uri: Uri) {
        mediaLoadJob?.cancel()
        mediaLoadGeneration += 1
        val generation = mediaLoadGeneration
        val sensitiveAtStart = effectiveSensitiveUnder18
        isLoadingFromVault = false
        isLoadingPhoto = true
        attachmentError = null
        attachmentSuccessMessage = null

        mediaLoadJob = coroutineScope.launch {
            try {
                val loaded = CaseEvidenceSupport.stageFromUri(
                    context = context,
                    uri = uri,
                    sensitiveUnder18 = sensitiveAtStart,
                )
                if (mediaLoadGeneration != generation || isInBackground.get()) {
                    zeroStagedEvidenceBytes(loaded)
                    return@launch
                }
                val sensitiveNow = currentEffectiveSensitiveUnder18()
                if (sensitiveAtStart && !sensitiveNow) {
                    zeroStagedEvidenceBytes(loaded)
                    zeroStagedEvidenceBytes(stagedEvidence)
                    stagedEvidence = null
                    revealStagedPreview = false
                    return@launch
                }
                val finalized = if (sensitiveNow) {
                    zeroStagedEvidenceBytes(loaded)
                    loaded.strippedForSensitiveMode()
                } else {
                    loaded
                }
                zeroStagedEvidenceBytes(stagedEvidence)
                stagedEvidence = finalized
                if (!sensitiveNow && !finalized.hasUploadPayload) {
                    attachmentError = CaseEvidenceSupport.metadataOnlyNotice(
                        evidence = finalized,
                        forReportFlow = false,
                    )
                }
                revealStagedPreview = false
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (mediaLoadGeneration == generation && !isInBackground.get()) {
                    zeroStagedEvidenceBytes(stagedEvidence)
                    stagedEvidence = null
                    revealStagedPreview = false
                    attachmentError = resolveCaseErrorMessage(error, appState)
                }
            } finally {
                if (mediaLoadGeneration == generation) {
                    isLoadingPhoto = false
                    mediaLoadJob = null
                }
            }
        }
    }

    fun loadPickedVaultItem(item: VaultItem) {
        if (!vault.isUnlocked.value) {
            return
        }
        mediaLoadJob?.cancel()
        mediaLoadGeneration += 1
        val generation = mediaLoadGeneration
        attachmentError = null
        attachmentSuccessMessage = null

        if (effectiveSensitiveUnder18) {
            isLoadingFromVault = false
            isLoadingPhoto = false
            zeroStagedEvidenceBytes(stagedEvidence)
            stagedEvidence = StagedCaseEvidence(
                filename = item.filename,
                mimeType = item.mimeType,
                sha256Hash = item.sha256Hash,
                byteCount = 0L,
                uploadBytes = null,
                blurredPreview = null,
                clearPreview = null,
                isVideo = item.isVideo,
                isFromVault = true,
                isSensitiveUnder18 = true,
                strippedForSensitivity = true,
                metadataOnlyDueToFormat = item.isVideo &&
                    !CaseEvidenceSupport.isSupportedUploadVideoMime(item.mimeType),
            )
            revealStagedPreview = false
            if (attachmentNote.trim().isEmpty()) {
                attachmentNote = CaseTextFormat.truncateUnicodeScalars(
                    item.combinedMetadataNote,
                    CaseEvidenceSupport.MAX_METADATA_NOTE_SCALARS,
                )
            }
            return
        }

        isLoadingFromVault = true
        isLoadingPhoto = true
        mediaLoadJob = coroutineScope.launch {
            try {
                val loaded = CaseEvidenceSupport.stageFromVaultItem(
                    vault = vault,
                    item = item,
                    sensitiveUnder18 = false,
                )
                if (
                    mediaLoadGeneration != generation ||
                    isInBackground.get() ||
                    !vault.isUnlocked.value
                ) {
                    zeroStagedEvidenceBytes(loaded)
                    return@launch
                }
                if (currentEffectiveSensitiveUnder18()) {
                    zeroStagedEvidenceBytes(loaded)
                    zeroStagedEvidenceBytes(stagedEvidence)
                    stagedEvidence = loaded.strippedForSensitiveMode()
                    revealStagedPreview = false
                } else {
                    zeroStagedEvidenceBytes(stagedEvidence)
                    if (!loaded.hasUploadPayload) {
                        stagedEvidence = loaded.copy(
                            blurredPreview = null,
                            clearPreview = null,
                        )
                        attachmentError = CaseEvidenceSupport.metadataOnlyNotice(
                            evidence = loaded,
                            forReportFlow = false,
                        )
                    } else {
                        stagedEvidence = loaded
                    }
                    revealStagedPreview = false
                }
                if (attachmentNote.trim().isEmpty()) {
                    attachmentNote = CaseTextFormat.truncateUnicodeScalars(
                        item.combinedMetadataNote,
                        CaseEvidenceSupport.MAX_METADATA_NOTE_SCALARS,
                    )
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (
                    mediaLoadGeneration == generation &&
                    !isInBackground.get() &&
                    vault.isUnlocked.value
                ) {
                    attachmentError = resolveCaseErrorMessage(error, appState)
                }
            } finally {
                if (mediaLoadGeneration == generation) {
                    isLoadingFromVault = false
                    isLoadingPhoto = false
                    mediaLoadJob = null
                }
            }
        }
    }

    fun uploadStagedEvidence(item: CaseItem) {
        val targetCaseId = currentCaseId
        val evidence = stagedEvidence
        if (
            item.id != targetCaseId ||
            isUploadingAttachment ||
            item.status == CaseStatus.CLOSED ||
            evidence == null
        ) {
            return
        }
        val expectedUserId = appState.currentSession?.userId
        val wasSensitive = item.category == CaseCategory.SENSITIVE_MEDIA || sensitiveUnder18
        val noteSnapshot = attachmentNote
        val ownedUploadBytes = if (wasSensitive) {
            null
        } else {
            evidence.uploadBytes?.copyOf()
        }
        val effectiveEvidence = if (wasSensitive && !evidence.isSensitiveUnder18) {
            evidence.copy(
                uploadBytes = null,
                vaultSourceItem = null,
                blurredPreview = null,
                clearPreview = null,
                isSensitiveUnder18 = true,
            )
        } else {
            evidence.copy(
                uploadBytes = ownedUploadBytes,
                vaultSourceItem = if (wasSensitive) null else evidence.vaultSourceItem,
            )
        }

        mutationEpoch += 1
        dismissKeyboard()
        isUploadingAttachment = true
        attachmentError = null
        attachmentSuccessMessage = null

        coroutineScope.launch {
            try {
                val uploaded = appState.authorized { auth ->
                    CaseEvidenceSupport.uploadStagedEvidence(
                        api = appState.api,
                        session = auth,
                        caseId = item.id,
                        evidence = effectiveEvidence,
                        note = noteSnapshot,
                        forceMetadataOnly = wasSensitive,
                        vault = vault,
                    )
                }
                if (appState.currentSession?.userId != expectedUserId) {
                    return@launch
                }
                if (currentCaseId != targetCaseId) {
                    appState.invalidateCasesCache()
                    return@launch
                }

                clearStagedEvidence(clearNote = true)
                showsAttachmentUploader = false
                attachmentSuccessMessage = if (wasSensitive) {
                    "Đã ghi nhận mô tả và xác thực tệp (không tải tệp nhạy cảm lên máy chủ)."
                } else {
                    "Đã đính kèm bằng chứng vào hồ sơ."
                }
                AppHaptics.success(view)

                val laneBeforeUpload = detail?.caseItem?.lane
                val currentLoaded = detail
                if (currentLoaded != null && currentLoaded.caseItem.id == targetCaseId) {
                    val updatedCase = currentLoaded.caseItem.copy(
                        lane = if (wasSensitive) CaseLane.RED else currentLoaded.caseItem.lane,
                        updatedAt = uploaded.createdAt.ifBlank { currentLoaded.caseItem.updatedAt },
                    )
                    val nextAttachments = if (
                        currentLoaded.attachments.any { existing -> existing.id == uploaded.id }
                    ) {
                        currentLoaded.attachments
                    } else {
                        currentLoaded.attachments + uploaded
                    }
                    detail = currentLoaded.copy(
                        caseItem = updatedCase,
                        attachments = nextAttachments,
                    )
                    appState.upsertCachedCase(updatedCase)
                    currentOnCaseUpdated(updatedCase)
                } else {
                    appState.invalidateCasesCache()
                }

                mutationEpoch += 1
                if (wasSensitive && laneBeforeUpload != CaseLane.RED) {
                    loadDetail(showSpinner = false, isBackgroundPoll = true)
                    if (
                        currentCaseId != targetCaseId ||
                        appState.currentSession?.userId != expectedUserId
                    ) {
                        return@launch
                    }
                    val refreshed = detail
                    if (
                        refreshed != null &&
                        refreshed.caseItem.id == targetCaseId &&
                        refreshed.caseItem.lane != CaseLane.RED
                    ) {
                        val escalated = refreshed.caseItem.withLane(CaseLane.RED)
                        detail = refreshed.copy(caseItem = escalated)
                        appState.upsertCachedCase(escalated)
                        currentOnCaseUpdated(escalated)
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (apiError: ApiError) {
                if (
                    currentCaseId != targetCaseId ||
                    appState.currentSession?.userId != expectedUserId
                ) {
                    return@launch
                }
                attachmentError = apiError.message
                AppHaptics.error(view)
                if (
                    apiError is ApiError.Server &&
                    apiError.statusCode == 400 &&
                    apiError.serverMessage.contains("transition", ignoreCase = true)
                ) {
                    coroutineScope.launch {
                        loadDetail(showSpinner = false, isBackgroundPoll = true)
                    }
                }
            } catch (error: Exception) {
                if (
                    currentCaseId != targetCaseId ||
                    appState.currentSession?.userId != expectedUserId
                ) {
                    return@launch
                }
                attachmentError = resolveCaseErrorMessage(error, appState)
                AppHaptics.error(view)
            } finally {
                ownedUploadBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
                if (currentCaseId == targetCaseId) {
                    isUploadingAttachment = false
                }
            }
        }
    }

    fun validateMessageSend(text: String): Boolean {
        val trimmed = text.trim()
        if (trimmed.isEmpty() || isSendingMessage || currentIsClosed()) {
            return false
        }
        val spamCheck = spamGuard.evaluate(text = trimmed, bypassUrgent = true)
        if (spamCheck is SpamCheckResult.Blocked) {
            val nowMillis = caseDetailMonotonicClockMillis()
            val seconds = spamCheck.retryAfterSeconds.coerceAtLeast(1)
            showRateLimitCooldown(
                CaseRateLimitNotice(
                    message = extractCooldownSummary(spamCheck.message),
                    expiresAtElapsedMillis = nowMillis + seconds * 1000L,
                    totalSeconds = seconds,
                ),
            )
            return false
        }
        return true
    }

    suspend fun sendMessage(text: String): Boolean {
        val trimmed = text.trim()
        if (trimmed.isEmpty() || isSendingMessage || currentIsClosed()) {
            return false
        }
        clearRateLimitCooldown()

        val targetCaseId = currentCaseId
        val expectedUserId = appState.currentSession?.userId
        sendMessageGeneration += 1
        val activeSendGeneration = sendMessageGeneration
        mutationEpoch += 1
        messageError = null
        isSendingMessage = true
        hasUnseenReply = false
        scrollRequest += 1

        return try {
            val sent = appState.authorized { auth ->
                appState.api.sendCaseMessage(
                    caseId = targetCaseId,
                    body = trimmed,
                    auth = auth,
                )
            }
            if (appState.currentSession?.userId != expectedUserId) {
                return false
            }
            if (isScreenDisposed.get() || currentCaseId != targetCaseId) {
                if (appState.caseChatDrafts[targetCaseId] == text) {
                    appState.caseChatDrafts.remove(targetCaseId)
                }
                appState.invalidateCasesCache()
                return true
            }
            if (draftCache.text.trim().isEmpty()) {
                appState.caseChatDrafts.remove(targetCaseId)
            }
            spamGuard.recordSent(trimmed)
            notifications.playOutgoingSend()
            mutationEpoch += 1

            val currentLoaded = detail
            if (currentLoaded != null && currentLoaded.caseItem.id == targetCaseId) {
                val nextMessages = if (
                    currentLoaded.messages.any { existing -> existing.id == sent.id }
                ) {
                    currentLoaded.messages
                } else {
                    currentLoaded.messages + sent
                }
                val updatedCase = currentLoaded.caseItem.copy(
                    updatedAt = sent.createdAt.ifBlank { currentLoaded.caseItem.updatedAt },
                )
                detail = currentLoaded.copy(
                    caseItem = updatedCase,
                    messages = nextMessages,
                )
                appState.upsertCachedCase(updatedCase)
                currentOnCaseUpdated(updatedCase)
            } else {
                appState.invalidateCasesCache()
            }

            lastScrolledMessageId = sent.id
            notifications.markCaseSeen(
                caseId = targetCaseId,
                updatedAt = sent.createdAt.ifBlank { detail?.caseItem?.updatedAt.orEmpty() },
                latestIncomingMessageId = detail?.messages
                    ?.lastOrNull { message -> message.senderRole != STUDENT_ROLE }
                    ?.id,
            )

            if (
                detail?.caseItem?.lane != CaseLane.RED &&
                ChatSpamGuard.containsUrgentHelpSignal(trimmed)
            ) {
                loadDetail(showSpinner = false, isBackgroundPoll = true)
            }
            true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (apiError: ApiError) {
            if (
                isScreenDisposed.get() ||
                currentCaseId != targetCaseId ||
                appState.currentSession?.userId != expectedUserId
            ) {
                return false
            }
            if (apiError.isRateLimited) {
                val waitSeconds = (apiError.retryAfter ?: 5).coerceIn(2, 15)
                spamGuard.applyServerCooldown(waitSeconds)
                val nowMillis = caseDetailMonotonicClockMillis()
                showRateLimitCooldown(
                    CaseRateLimitNotice(
                        message = extractCooldownSummary(apiError.message),
                        expiresAtElapsedMillis = nowMillis + waitSeconds * 1000L,
                        totalSeconds = waitSeconds,
                    ),
                )
            } else {
                messageError = apiError.message
                AppHaptics.error(view)
            }
            if (
                apiError is ApiError.Server &&
                apiError.statusCode == 400 &&
                apiError.serverMessage.contains("transition", ignoreCase = true)
            ) {
                loadDetail(showSpinner = false)
            }
            false
        } catch (error: Exception) {
            if (
                isScreenDisposed.get() ||
                currentCaseId != targetCaseId ||
                appState.currentSession?.userId != expectedUserId
            ) {
                return false
            }
            messageError = resolveCaseErrorMessage(error, appState)
            AppHaptics.error(view)
            false
        } finally {
            if (
                !isScreenDisposed.get() &&
                currentCaseId == targetCaseId &&
                sendMessageGeneration == activeSendGeneration
            ) {
                isSendingMessage = false
            }
        }
    }

    fun closeCurrentCase(note: String) {
        if (currentIsClosed() || modalSubmitting) {
            return
        }
        val targetCaseId = currentCaseId
        val expectedUserId = appState.currentSession?.userId
        val trimmedNote = note.trim()
        modalSubmitting = true
        modalErrorMessage = null
        mutationEpoch += 1

        coroutineScope.launch {
            try {
                val closed = appState.authorized { auth ->
                    appState.api.closeCase(
                        id = targetCaseId,
                        note = trimmedNote,
                        auth = auth,
                    )
                }
                if (appState.currentSession?.userId != expectedUserId) {
                    return@launch
                }
                appState.upsertCachedCase(closed)
                if (currentCaseId != targetCaseId) {
                    return@launch
                }
                mutationEpoch += 1
                clearStagedEvidence(clearNote = true)
                clearRateLimitCooldown()

                val currentLoaded = detail
                detail = if (currentLoaded != null && currentLoaded.caseItem.id == targetCaseId) {
                    currentLoaded.copy(caseItem = closed)
                } else {
                    CaseDetail(
                        caseItem = closed,
                        messages = emptyList(),
                        attachments = emptyList(),
                    )
                }
                currentOnCaseUpdated(closed)
                activeSheet = null
                modalErrorMessage = null
                AppHaptics.success(view)
                postAnnouncement("Đã đóng hồ sơ ${closed.caseCode}.")
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (apiError: ApiError) {
                if (
                    currentCaseId == targetCaseId &&
                    appState.currentSession?.userId == expectedUserId
                ) {
                    if (
                        apiError is ApiError.Server &&
                        apiError.statusCode == 400 &&
                        apiError.serverMessage.contains("transition", ignoreCase = true)
                    ) {
                        loadDetail(showSpinner = false)
                    }
                    modalErrorMessage = apiError.message
                    AppHaptics.error(view)
                }
            } catch (error: Exception) {
                if (
                    currentCaseId == targetCaseId &&
                    appState.currentSession?.userId == expectedUserId
                ) {
                    modalErrorMessage = resolveCaseErrorMessage(error, appState)
                    AppHaptics.error(view)
                }
            } finally {
                modalSubmitting = false
            }
        }
    }

    fun reopenCurrentCase(note: String, imminentDanger: Boolean) {
        if (!currentIsClosed() || modalSubmitting) {
            return
        }
        val targetCaseId = currentCaseId
        val expectedUserId = appState.currentSession?.userId
        val trimmedNote = note.trim()
        modalSubmitting = true
        modalErrorMessage = null
        mutationEpoch += 1

        coroutineScope.launch {
            try {
                val reopened = appState.authorized { auth ->
                    appState.api.reopenCase(
                        id = targetCaseId,
                        note = trimmedNote,
                        imminentDanger = imminentDanger,
                        auth = auth,
                    )
                }
                if (appState.currentSession?.userId != expectedUserId) {
                    return@launch
                }
                appState.upsertCachedCase(reopened.caseItem)
                if (currentCaseId != targetCaseId) {
                    return@launch
                }
                mutationEpoch += 1
                clearRateLimitCooldown()
                detail = reopened
                lastScrolledMessageId = reopened.messages.lastOrNull()?.id
                markCurrentCaseSeen(reopened)
                currentOnCaseUpdated(reopened.caseItem)
                selectedTab = CaseDetailTab.CHAT
                activeSheet = null
                modalErrorMessage = null
                AppHaptics.success(view)
                postAnnouncement("Đã mở lại hồ sơ ${reopened.caseItem.caseCode}.")
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (apiError: ApiError) {
                if (
                    currentCaseId == targetCaseId &&
                    appState.currentSession?.userId == expectedUserId
                ) {
                    if (
                        apiError is ApiError.Server &&
                        apiError.statusCode == 400 &&
                        apiError.serverMessage.contains(
                            "only closed cases can be reopened",
                            ignoreCase = true,
                        )
                    ) {
                        loadDetail(showSpinner = false)
                    }
                    modalErrorMessage = apiError.message
                    AppHaptics.error(view)
                }
            } catch (error: Exception) {
                if (
                    currentCaseId == targetCaseId &&
                    appState.currentSession?.userId == expectedUserId
                ) {
                    modalErrorMessage = resolveCaseErrorMessage(error, appState)
                    AppHaptics.error(view)
                }
            } finally {
                modalSubmitting = false
            }
        }
    }

    fun deleteCurrentCase(confirmCaseCode: String) {
        if (modalSubmitting) {
            return
        }
        val targetCaseId = currentCaseId
        val deletedCode = detail?.caseItem?.caseCode.orEmpty()
        val expectedUserId = appState.currentSession?.userId
        modalSubmitting = true
        modalErrorMessage = null
        mutationEpoch += 1

        coroutineScope.launch {
            try {
                appState.authorized { auth ->
                    appState.api.deleteCase(
                        id = targetCaseId,
                        confirmCaseCode = confirmCaseCode,
                        auth = auth,
                    )
                }
                if (appState.currentSession?.userId != expectedUserId) {
                    return@launch
                }
                appState.caseChatDrafts.remove(targetCaseId)
                appState.removeCachedCase(targetCaseId)
                if (currentCaseId != targetCaseId) {
                    return@launch
                }
                mutationEpoch += 1
                activeSheet = null
                modalErrorMessage = null
                AppHaptics.success(view)
                postAnnouncement("Đã xóa hồ sơ $deletedCode.")
                currentOnCaseDeleted(targetCaseId)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (
                    currentCaseId == targetCaseId &&
                    appState.currentSession?.userId == expectedUserId
                ) {
                    modalErrorMessage = resolveCaseErrorMessage(error, appState)
                    AppHaptics.error(view)
                }
            } finally {
                modalSubmitting = false
            }
        }
    }

    val mediaPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickVisualMedia(),
    ) { selectedUri ->
        if (selectedUri != null) {
            loadPickedUri(selectedUri)
        }
    }

    LaunchedEffect(caseId) {
        clearStagedEvidence(clearNote = true)
        clearRateLimitCooldown()
        detail = null
        isLoading = false
        isPullRefreshing = false
        loadError = null
        sensitiveUnder18 = false
        showsAttachmentUploader = false
        showsOptionsMenu = false
        activeSheet = null
        modalSubmitting = false
        modalErrorMessage = null
        isUploadingAttachment = false
        attachmentError = null
        attachmentSuccessMessage = null
        sendMessageGeneration += 1
        isSendingMessage = false
        isComposerFocused = false
        messageError = null
        spamGuard.reset()
        lastScrolledMessageId = null
        lastHandledScrollMessageId = null
        hasUnseenReply = false
        hasAutoScrolledInitial = false
        pendingRealtimeRefresh = false
        statusToast = null
        mutationEpoch += 1
        loadGeneration += 1

        val confirmation = appState.consumePendingReportConfirmation(caseId)
        if (confirmation != null) {
            statusToast = StatusToastData(
                message = if (confirmation.savedOnly) {
                    "Đã lưu hồ sơ"
                } else {
                    "Đã có người nhận được"
                },
                tone = StatusToastTone.INFO,
                reaction = ReactionShieldKind.Nod,
            )
        }

        syncActiveNotificationThread()
        loadDetail(showSpinner = true)

        if (
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            appState.currentSession?.role == STUDENT_ROLE &&
            notifications.shouldPromptPermissionForCurrentUser()
        ) {
            notifications.markPermissionPrompted()
            notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    LaunchedEffect(openChatTabNonce) {
        if (openChatTabNonce != lastObservedOpenChatTabNonce) {
            lastObservedOpenChatTabNonce = openChatTabNonce
            selectedTab = CaseDetailTab.CHAT
            val currentLoaded = detail
            if (
                isTabVisible &&
                isForeground &&
                currentLoaded != null &&
                currentLoaded.caseItem.id == caseId
            ) {
                markCurrentCaseSeen(currentLoaded)
            }
            scrollRequest += 1
        }
    }

    LaunchedEffect(isTabVisible) {
        if (!isTabVisible) {
            revealStagedPreview = false
            dismissKeyboard()
        }
    }

    LaunchedEffect(caseId, isForeground, isTabVisible, selectedTab, session?.userId, detail != null) {
        syncActiveNotificationThread()
        val currentLoaded = detail
        if (
            isForeground &&
            isTabVisible &&
            selectedTab == CaseDetailTab.CHAT &&
            currentLoaded != null &&
            currentLoaded.caseItem.id == caseId
        ) {
            markCurrentCaseSeen(currentLoaded)
        }
    }

    LaunchedEffect(caseId, isForeground, isTabVisible, session?.userId, isClosed, isCaseRealtimeConnected) {
        if (!isForeground || !isTabVisible || session == null || isClosed || isCaseRealtimeConnected) {
            return@LaunchedEffect
        }
        var consecutiveErrors = 0
        while (isActive) {
            val baseSeconds = if (consecutiveErrors == 0) {
                POLL_BASE_SECONDS
            } else {
                minOf(POLL_MAX_SECONDS, POLL_BASE_SECONDS * (1 shl minOf(consecutiveErrors, 3)))
            }
            val jitteredMillis = (
                baseSeconds * Random.nextDouble(POLL_JITTER_MIN, POLL_JITTER_MAX) * 1000.0
                ).toLong()
            delay(jitteredMillis)
            if (
                !currentIsForeground() ||
                !latestIsTabVisible ||
                appState.currentSession == null ||
                currentIsClosed() ||
                appState.isCaseRealtimeConnected.value
            ) {
                break
            }
            if (isLoading || isUploadingAttachment || isSendingMessage) {
                continue
            }
            val succeeded = loadDetail(showSpinner = false, isBackgroundPoll = true)
            consecutiveErrors = if (succeeded) 0 else minOf(consecutiveErrors + 1, 4)
        }
    }

    LaunchedEffect(caseId) {
        appState.caseSseEvents.collect { event ->
            val eventCaseId = event.caseId?.trim().orEmpty()
            val isResync = event.type == "resync"
            if (!isResync && eventCaseId != currentCaseId) {
                return@collect
            }
            if (event.type == "case_deleted" && eventCaseId == currentCaseId) {
                appState.caseChatDrafts.remove(currentCaseId)
                appState.removeCachedCase(currentCaseId)
                currentOnCaseDeleted(currentCaseId)
                return@collect
            }
            if (
                !currentIsForeground() ||
                !latestIsTabVisible ||
                isLoading ||
                isUploadingAttachment ||
                isSendingMessage
            ) {
                pendingRealtimeRefresh = true
            } else {
                loadDetail(showSpinner = false, isBackgroundPoll = true)
            }
        }
    }

    LaunchedEffect(
        isForeground,
        isTabVisible,
        isLoading,
        isUploadingAttachment,
        isSendingMessage,
        pendingRealtimeRefresh,
    ) {
        if (
            pendingRealtimeRefresh &&
            isForeground &&
            isTabVisible &&
            !isLoading &&
            !isUploadingAttachment &&
            !isSendingMessage &&
            appState.currentSession != null
        ) {
            pendingRealtimeRefresh = false
            loadDetail(showSpinner = false, isBackgroundPoll = true)
        }
    }

    LaunchedEffect(isVaultUnlocked) {
        if (!isVaultUnlocked) {
            wipeVaultStagedEvidence()
        }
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

    LaunchedEffect(detail?.caseItem?.id, detail?.messages?.size, selectedTab) {
        val currentLoaded = detail
        if (
            selectedTab == CaseDetailTab.CHAT &&
            currentLoaded != null &&
            currentLoaded.messages.isNotEmpty() &&
            !hasAutoScrolledInitial
        ) {
            hasAutoScrolledInitial = true
            val anchorIndex = currentLoaded.messages.size
            chatListState.scrollToItem(anchorIndex)
        }
    }

    LaunchedEffect(lastScrolledMessageId, selectedTab) {
        val targetId = lastScrolledMessageId ?: return@LaunchedEffect
        if (targetId == lastHandledScrollMessageId) {
            return@LaunchedEffect
        }
        val currentLoaded = detail ?: return@LaunchedEffect
        if (selectedTab != CaseDetailTab.CHAT || currentLoaded.messages.isEmpty()) {
            return@LaunchedEffect
        }
        if (currentLoaded.messages.none { message -> message.id == targetId }) {
            return@LaunchedEffect
        }
        lastHandledScrollMessageId = targetId
        val anchorIndex = currentLoaded.messages.size
        if (reduceMotion) {
            chatListState.scrollToItem(anchorIndex)
        } else {
            chatListState.animateScrollToItem(anchorIndex)
        }
    }

    LaunchedEffect(scrollRequest) {
        if (scrollRequest <= 0) {
            return@LaunchedEffect
        }
        val currentLoaded = detail ?: return@LaunchedEffect
        if (selectedTab != CaseDetailTab.CHAT || currentLoaded.messages.isEmpty()) {
            return@LaunchedEffect
        }
        val anchorIndex = currentLoaded.messages.size
        try {
            if (reduceMotion) {
                chatListState.scrollToItem(anchorIndex)
            } else {
                chatListState.animateScrollToItem(anchorIndex)
            }
        } finally {
            ignoreNextNearLatestDrop = false
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> {
                    isInBackground.set(false)
                }
                Lifecycle.Event.ON_PAUSE -> {
                    revealStagedPreview = false
                    if (currentEffectiveSensitiveUnder18()) {
                        stripSensitiveStagedBytes()
                    }
                }
                Lifecycle.Event.ON_STOP -> {
                    isInBackground.set(true)
                    revealStagedPreview = false
                    if (currentEffectiveSensitiveUnder18()) {
                        stripSensitiveStagedBytes()
                    }
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            isScreenDisposed.set(true)
        }
    }

    DisposableEffect(caseId) {
        onDispose {
            notifications.clearActiveThread(ifMatching = MessageThreadKey.CaseThread(caseId))
            mediaLoadJob?.cancel()
            zeroStagedEvidenceBytes(stagedEvidence)
        }
    }

    ComposerImeDismissObserver(
        isComposerFocused = isComposerFocused,
        onImeDismissed = ::dismissKeyboard,
    )

    Scaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = colors.canvasBackground,
        contentColor = colors.textPrimary,
        contentWindowInsets = WindowInsets.safeDrawing.only(
            WindowInsetsSides.Horizontal + WindowInsetsSides.Top,
        ),
        topBar = {
            CenterAlignedTopAppBar(
                title = {
                    Text(
                        text = detail?.caseItem?.caseCode ?: "Chi tiết hồ sơ",
                        style = typography.action.copy(fontFeatureSettings = "tnum"),
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.semantics { heading() },
                    )
                },
                navigationIcon = {
                    IconButton(
                        onClick = {
                            dismissKeyboard()
                            currentOnBack()
                        },
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                            contentDescription = "Quay lại",
                            tint = colors.textPrimary,
                        )
                    }
                },
                actions = {
                    if (detail != null) {
                        Box {
                            IconButton(
                                onClick = { showsOptionsMenu = true },
                                modifier = Modifier.size(AppLayout.minTouchTarget),
                            ) {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_more),
                                    contentDescription = "Tùy chọn hồ sơ",
                                    tint = colors.textPrimary,
                                    modifier = Modifier.size(22.dp),
                                )
                            }

                            DropdownMenu(
                                expanded = showsOptionsMenu,
                                onDismissRequest = { showsOptionsMenu = false },
                                containerColor = colors.cardBackground,
                            ) {
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = "Làm mới",
                                            style = typography.subheadline,
                                            color = if (isLoading) {
                                                colors.textTertiary
                                            } else {
                                                colors.textPrimary
                                            },
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_refresh),
                                            contentDescription = null,
                                            tint = if (isLoading) {
                                                colors.textTertiary
                                            } else {
                                                colors.textPrimary
                                            },
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                    enabled = !isLoading,
                                    onClick = {
                                        showsOptionsMenu = false
                                        coroutineScope.launch {
                                            loadDetail(showSpinner = false)
                                        }
                                    },
                                )

                                if (!isClosed) {
                                    val canClose = !isUploadingAttachment && !isSendingMessage
                                    DropdownMenuItem(
                                        text = {
                                            Text(
                                                text = "Đóng hồ sơ",
                                                style = typography.subheadline,
                                                color = if (canClose) {
                                                    colors.statusCritical
                                                } else {
                                                    colors.textTertiary
                                                },
                                            )
                                        },
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(
                                                    id = R.drawable.ic_keben_check_circle,
                                                ),
                                                contentDescription = null,
                                                tint = if (canClose) {
                                                    colors.statusCritical
                                                } else {
                                                    colors.textTertiary
                                                },
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                        enabled = canClose,
                                        onClick = {
                                            showsOptionsMenu = false
                                            dismissKeyboard()
                                            modalErrorMessage = null
                                            activeSheet = ActiveCaseDetailSheet.CLOSE_CASE
                                        },
                                    )
                                } else {
                                    DropdownMenuItem(
                                        text = {
                                            Text(
                                                text = "Chuyện vẫn tiếp diễn",
                                                style = typography.subheadline,
                                                color = colors.textPrimary,
                                            )
                                        },
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_refresh),
                                                contentDescription = null,
                                                tint = colors.textPrimary,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                        onClick = {
                                            showsOptionsMenu = false
                                            dismissKeyboard()
                                            modalErrorMessage = null
                                            activeSheet = ActiveCaseDetailSheet.REOPEN_CASE
                                        },
                                    )

                                    DropdownMenuItem(
                                        text = {
                                            Text(
                                                text = "Xóa hồ sơ",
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
                                            dismissKeyboard()
                                            modalErrorMessage = null
                                            activeSheet = ActiveCaseDetailSheet.DELETE_CASE
                                        },
                                    )
                                }
                            }
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = colors.canvasBackground,
                    scrolledContainerColor = colors.canvasBackground,
                    navigationIconContentColor = colors.textPrimary,
                    titleContentColor = colors.textPrimary,
                    actionIconContentColor = colors.textPrimary,
                ),
                windowInsets = WindowInsets.safeDrawing.only(
                    WindowInsetsSides.Horizontal + WindowInsetsSides.Top,
                ),
            )
        },
    ) { innerPadding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(colors.canvasBackground)
                .padding(innerPadding)
                .consumeWindowInsets(innerPadding)
                .windowInsetsPadding(
                    WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom),
                ),
        ) {
            if (liveAnnouncement.isNotEmpty()) {
                key(liveAnnouncementNonce) {
                    Box(
                        modifier = Modifier
                            .size(1.dp)
                            .alpha(0f)
                            .semantics {
                                liveRegion = LiveRegionMode.Polite
                                contentDescription = liveAnnouncement
                            },
                    )
                }
            }

            val loadedDetail = detail
            val activeLoadError = loadError

            when {
                loadedDetail != null -> {
                    val isChatTab = selectedTab == CaseDetailTab.CHAT
                    val compactHeaderForKeyboard = isComposerFocused && isChatTab
                    val showEmergencyBanner = loadedDetail.caseItem.lane == CaseLane.RED &&
                        loadedDetail.caseItem.status != CaseStatus.CLOSED &&
                        !compactHeaderForKeyboard
                    val retryLoadDetail: () -> Unit = {
                        coroutineScope.launch {
                            loadDetail(showSpinner = false)
                        }
                    }
                    val dismissLoadError: () -> Unit = {
                        loadError = null
                    }
                    val chatTabAlphaState = animateFloatAsState(
                        targetValue = if (isChatTab) 1f else 0f,
                        animationSpec = AppMotion.motionSpec(
                            AppMotion.snappySpring(),
                            reduceMotion,
                        ),
                        label = "caseChatTabAlpha",
                    )

                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .horizontalShake(triggerKey = rateLimitShakeCount),
                    ) {
                        PinnedCaseHeader(
                            detail = loadedDetail,
                            selectedTab = selectedTab,
                            compact = compactHeaderForKeyboard,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            reduceMotion = reduceMotion,
                            onSelectTab = { nextTab ->
                                if (nextTab != selectedTab) {
                                    dismissKeyboard()
                                    AppHaptics.selection(view)
                                    selectedTab = nextTab
                                }
                            },
                        )

                        AnimatedVisibility(
                            visible = showEmergencyBanner,
                            enter = if (reduceMotion) {
                                EnterTransition.None
                            } else {
                                expandVertically(
                                    animationSpec = AppMotion.snappySpring(),
                                    expandFrom = Alignment.Top,
                                ) + fadeIn(animationSpec = AppMotion.feedbackTween())
                            },
                            exit = if (reduceMotion) {
                                ExitTransition.None
                            } else {
                                shrinkVertically(
                                    animationSpec = AppMotion.snappySpring(),
                                    shrinkTowards = Alignment.Top,
                                ) + fadeOut(animationSpec = AppMotion.feedbackTween())
                            },
                        ) {
                            EmergencyHotlineBanner(
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                onCallHotline = {
                                    if (!launchHotlineDial(context = context, hotline = HOTLINE_NUMBER)) {
                                        showsDialFallbackDialog = true
                                    }
                                },
                            )
                        }

                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxSize()
                                    .graphicsLayer {
                                        alpha = chatTabAlphaState.value
                                    }
                                    .then(
                                        if (isChatTab) {
                                            Modifier
                                        } else {
                                            Modifier
                                                .clearAndSetSemantics {
                                                    hideFromAccessibility()
                                                }
                                                .pointerInput(Unit) {
                                                    awaitPointerEventScope {
                                                        while (true) {
                                                            awaitPointerEvent(PointerEventPass.Initial)
                                                                .changes
                                                                .forEach { change -> change.consume() }
                                                        }
                                                    }
                                                }
                                        },
                                    ),
                            ) {
                                if (activeLoadError != null && loadedDetail.messages.isNotEmpty()) {
                                    ReadingWidthBox(
                                        modifier = Modifier.padding(
                                            horizontal = AppLayout.pageHorizontal,
                                            vertical = 8.dp,
                                        ),
                                    ) {
                                        CaseInlineLoadErrorBanner(
                                            message = activeLoadError.message,
                                            isLoading = isLoading,
                                            onRetry = retryLoadDetail,
                                            onDismiss = dismissLoadError,
                                        )
                                    }
                                }

                                CaseChatTabContent(
                                    detail = loadedDetail,
                                    loadError = if (loadedDetail.messages.isEmpty()) activeLoadError else null,
                                    listState = chatListState,
                                    isTabActive = isChatTab,
                                    isRefreshing = isPullRefreshing,
                                    isLoading = isLoading,
                                    isNearLatest = isNearLatest,
                                    hasUnseenReply = hasUnseenReply,
                                    reduceMotion = reduceMotion,
                                    onRefresh = {
                                        coroutineScope.launch {
                                            loadDetail(
                                                showSpinner = false,
                                                isUserRefresh = true,
                                            )
                                        }
                                    },
                                    onRetryLoad = retryLoadDetail,
                                    onDismissLoadError = dismissLoadError,
                                    onDismissKeyboard = ::dismissKeyboard,
                                    onViewportHeightChanged = { newHeightPx ->
                                        if (
                                            selectedTab == CaseDetailTab.CHAT &&
                                            previousViewportHeightPx > 0 &&
                                            newHeightPx < previousViewportHeightPx &&
                                            lastStableNearLatest &&
                                            loadedDetail.messages.isNotEmpty()
                                        ) {
                                            ignoreNextNearLatestDrop = true
                                            val anchorIndex = loadedDetail.messages.size
                                            coroutineScope.launch {
                                                try {
                                                    chatListState.scrollToItem(anchorIndex)
                                                } finally {
                                                    ignoreNextNearLatestDrop = false
                                                }
                                            }
                                        } else if (newHeightPx >= previousViewportHeightPx) {
                                            ignoreNextNearLatestDrop = false
                                        }
                                        if (selectedTab == CaseDetailTab.CHAT) {
                                            previousViewportHeightPx = newHeightPx
                                        }
                                    },
                                    onCopyMessage = { messageBody ->
                                        PrivateClipboard.copy(
                                            context = context,
                                            text = messageBody,
                                        )
                                        AppHaptics.success(view)
                                        statusToast = StatusToastData(
                                            message = "Đã sao chép tin nhắn",
                                            tone = StatusToastTone.SUCCESS,
                                            symbolRes = R.drawable.ic_keben_check_circle,
                                        )
                                    },
                                    onJumpToLatest = {
                                        hasUnseenReply = false
                                        scrollRequest += 1
                                    },
                                    modifier = Modifier
                                        .weight(1f)
                                        .fillMaxWidth(),
                                )

                                HorizontalDivider(color = colors.cardStroke)

                                CaseChatComposerBar(
                                    caseId = caseId,
                                    draftCache = draftCache,
                                    onPersistDraft = { persistedText ->
                                        val expectedUserId = appState.currentSession?.userId
                                        if (persistedText.trim().isEmpty()) {
                                            appState.caseChatDrafts.remove(caseId)
                                        } else if (appState.canPersistSensitiveDraft(expectedUserId)) {
                                            appState.caseChatDrafts[caseId] = persistedText
                                        }
                                    },
                                    isClosed = loadedDetail.caseItem.status == CaseStatus.CLOSED,
                                    isTabActive = isChatTab,
                                    isSendingMessage = isSendingMessage,
                                    messageError = messageError,
                                    rateLimitNotice = rateLimitNotice,
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                    reduceMotion = reduceMotion,
                                    onComposerFocusChanged = { focused ->
                                        isComposerFocused = focused
                                    },
                                    onClearMessageError = {
                                        if (messageError != null) {
                                            messageError = null
                                        }
                                    },
                                    onValidateSend = ::validateMessageSend,
                                    onSendMessage = { textToSend, onRestoreDraft ->
                                        val sentCaseId = currentCaseId
                                        val expectedUserId = appState.currentSession?.userId
                                        appState.caseChatDrafts.remove(sentCaseId)
                                        appState.launchSensitiveSessionTask(
                                            context = Dispatchers.Main.immediate,
                                            expectedUserId = expectedUserId,
                                        ) {
                                            val sent = sendMessage(textToSend)
                                            if (
                                                !sent &&
                                                appState.canPersistSensitiveDraft(expectedUserId)
                                            ) {
                                                if (!isScreenDisposed.get() && currentCaseId == sentCaseId) {
                                                    onRestoreDraft()
                                                } else if (appState.caseChatDrafts[sentCaseId] != textToSend) {
                                                    val existingDraft =
                                                        appState.caseChatDrafts[sentCaseId].orEmpty()
                                                    appState.caseChatDrafts[sentCaseId] =
                                                        mergeFailedDraft(
                                                            failedText = textToSend,
                                                            currentDraft = existingDraft,
                                                        )
                                                }
                                            }
                                        }
                                    },
                                    onRateLimitExpired = { expiredNotice ->
                                        if (rateLimitNotice == expiredNotice) {
                                            rateLimitNotice = null
                                        }
                                    },
                                    onRequestReopenClosedCase = {
                                        dismissKeyboard()
                                        modalErrorMessage = null
                                        activeSheet = ActiveCaseDetailSheet.REOPEN_CASE
                                    },
                                    onRequestDeleteClosedCase = {
                                        dismissKeyboard()
                                        modalErrorMessage = null
                                        activeSheet = ActiveCaseDetailSheet.DELETE_CASE
                                    },
                                )
                            }

                            androidx.compose.animation.AnimatedVisibility(
                                visible = !isChatTab,
                                enter = if (reduceMotion) {
                                    EnterTransition.None
                                } else {
                                    fadeIn(animationSpec = AppMotion.feedbackTween())
                                },
                                exit = if (reduceMotion) {
                                    ExitTransition.None
                                } else {
                                    fadeOut(animationSpec = AppMotion.feedbackTween())
                                },
                                modifier = Modifier.fillMaxSize(),
                            ) {
                                CaseInfoTabContent(
                                    detail = loadedDetail,
                                    loadError = activeLoadError,
                                    isRefreshing = isPullRefreshing,
                                    isLoading = isLoading,
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                    showsAttachmentUploader = showsAttachmentUploader,
                                    isSensitiveCategory = isSensitiveCategory,
                                    effectiveSensitiveUnder18 = effectiveSensitiveUnder18,
                                    stagedEvidence = stagedEvidence,
                                    revealStagedPreview = revealStagedPreview,
                                    attachmentNote = attachmentNote,
                                    isLoadingPhoto = isLoadingPhoto,
                                    isUploadingAttachment = isUploadingAttachment,
                                    attachmentError = attachmentError,
                                    attachmentSuccessMessage = attachmentSuccessMessage,
                                    onRefresh = {
                                        coroutineScope.launch {
                                            loadDetail(
                                                showSpinner = false,
                                                isUserRefresh = true,
                                            )
                                        }
                                    },
                                    onRetryLoad = retryLoadDetail,
                                    onDismissLoadError = dismissLoadError,
                                    onDismissKeyboard = ::dismissKeyboard,
                                    onRequestReopen = {
                                        dismissKeyboard()
                                        modalErrorMessage = null
                                        activeSheet = ActiveCaseDetailSheet.REOPEN_CASE
                                    },
                                    onToggleUploader = { currentlyVisible ->
                                        if (currentlyVisible) {
                                            showsAttachmentUploader = false
                                            attachmentError = null
                                            if (!isLoadingPhoto && !isUploadingAttachment) {
                                                clearStagedEvidence(clearNote = false)
                                            }
                                        } else {
                                            attachmentSuccessMessage = null
                                            showsAttachmentUploader = true
                                        }
                                    },
                                    onDismissAttachmentSuccess = {
                                        attachmentSuccessMessage = null
                                    },
                                    onSensitiveToggleChange = ::handleSensitiveToggleChanged,
                                    onPickFromLibrary = {
                                        dismissKeyboard()
                                        attachmentError = null
                                        mediaPickerLauncher.launch(
                                            PickVisualMediaRequest(
                                                ActivityResultContracts.PickVisualMedia.ImageAndVideo,
                                            ),
                                        )
                                    },
                                    onPickFromVault = {
                                        dismissKeyboard()
                                        activeSheet = ActiveCaseDetailSheet.VAULT_PICKER
                                    },
                                    onToggleRevealPreview = {
                                        revealStagedPreview = !revealStagedPreview
                                    },
                                    onAttachmentNoteChange = { rawValue ->
                                        attachmentNote = CaseTextFormat.truncateUnicodeScalars(
                                            rawValue,
                                            CaseEvidenceSupport.MAX_METADATA_NOTE_SCALARS,
                                        )
                                    },
                                    onUploadStagedEvidence = {
                                        uploadStagedEvidence(loadedDetail.caseItem)
                                    },
                                    onDiscardStagedEvidence = {
                                        clearStagedEvidence(clearNote = false)
                                    },
                                    modifier = Modifier
                                        .fillMaxSize()
                                        .background(colors.canvasBackground),
                                )
                            }
                        }
                    }
                }

                isLoading -> {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(colors.canvasBackground),
                        contentAlignment = Alignment.Center,
                    ) {
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            RunningShield(
                                size = 96.dp,
                                isVisible = isTabVisible,
                            )
                            Text(
                                text = "Đang tải hồ sơ…",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }
                    }
                }

                activeLoadError != null -> {
                    CaseLoadErrorState(
                        error = activeLoadError,
                        onRetry = {
                            coroutineScope.launch {
                                loadDetail(showSpinner = true)
                            }
                        },
                    )
                }

                else -> {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(colors.canvasBackground),
                    )
                }
            }

            StatusToastHost(
                toast = statusToast,
                onDismiss = { statusToast = null },
                modifier = Modifier.align(Alignment.TopCenter),
            )
        }
    }

    if (showsDialFallbackDialog) {
        HotlineFallbackDialog(
            hotline = HOTLINE_NUMBER,
            onCopy = { hotlineNumber ->
                PrivateClipboard.copy(context = context, text = hotlineNumber)
                AppHaptics.success(view)
            },
            onDismiss = { showsDialFallbackDialog = false },
        )
    }

    when (activeSheet) {
        ActiveCaseDetailSheet.VAULT_PICKER -> {
            VaultEvidencePickerSheet(
                vault = vault,
                biometrics = biometrics,
                onPicked = { pickedItem ->
                    activeSheet = null
                    loadPickedVaultItem(pickedItem)
                },
                onDismiss = { activeSheet = null },
            )
        }

        ActiveCaseDetailSheet.CLOSE_CASE -> {
            val currentItem = detail?.caseItem
            if (currentItem != null) {
                CloseCaseSheet(
                    caseItem = currentItem,
                    isSubmitting = modalSubmitting,
                    errorMessage = modalErrorMessage,
                    onConfirm = { note -> closeCurrentCase(note) },
                    onDismiss = {
                        if (!modalSubmitting) {
                            activeSheet = null
                            modalErrorMessage = null
                        }
                    },
                )
            }
        }

        ActiveCaseDetailSheet.REOPEN_CASE -> {
            val currentItem = detail?.caseItem
            if (currentItem != null) {
                ReopenCaseSheet(
                    caseItem = currentItem,
                    isSubmitting = modalSubmitting,
                    errorMessage = modalErrorMessage,
                    onConfirm = { note, imminentDanger ->
                        reopenCurrentCase(note = note, imminentDanger = imminentDanger)
                    },
                    onDismiss = {
                        if (!modalSubmitting) {
                            activeSheet = null
                            modalErrorMessage = null
                        }
                    },
                )
            }
        }

        ActiveCaseDetailSheet.DELETE_CASE -> {
            val currentItem = detail?.caseItem
            if (currentItem != null) {
                DeleteCaseSheet(
                    caseItem = currentItem,
                    isSubmitting = modalSubmitting,
                    errorMessage = modalErrorMessage,
                    onConfirm = { confirmCode -> deleteCurrentCase(confirmCode) },
                    onDismiss = {
                        if (!modalSubmitting) {
                            activeSheet = null
                            modalErrorMessage = null
                        }
                    },
                )
            }
        }

        null -> Unit
    }
}

@Composable
private fun ComposerImeDismissObserver(
    isComposerFocused: Boolean,
    onImeDismissed: () -> Unit,
) {
    val density = LocalDensity.current
    val currentIsComposerFocused by rememberUpdatedState(isComposerFocused)
    val currentOnImeDismissed by rememberUpdatedState(onImeDismissed)
    val isImeVisible = WindowInsets.ime.getBottom(density) > 0
    var wasImeVisible by remember { mutableStateOf(false) }

    LaunchedEffect(isImeVisible) {
        if (wasImeVisible && !isImeVisible && currentIsComposerFocused) {
            currentOnImeDismissed()
        }
        wasImeVisible = isImeVisible
    }
}

@Composable
private fun CaseInlineLoadErrorBanner(
    message: String,
    isLoading: Boolean,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        NoticeBanner(
            message = message,
            tint = colors.statusWarning,
            iconRes = R.drawable.ic_keben_warning,
            onDismiss = onDismiss,
            modifier = Modifier.semantics {
                liveRegion = LiveRegionMode.Polite
            },
        )
        SecondaryCapsuleButton(
            text = "Thử lại",
            onClick = onRetry,
            enabled = !isLoading,
            modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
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

@Composable
private fun PinnedCaseHeader(
    detail: CaseDetail,
    selectedTab: CaseDetailTab,
    compact: Boolean,
    isAccessibilityFontScale: Boolean,
    reduceMotion: Boolean,
    onSelectTab: (CaseDetailTab) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val item = detail.caseItem
    val laneColor = KeBenTheme.laneColor(item.lane.rawValue, colors)

    val chatLabel = if (detail.messages.isEmpty()) {
        "Trao đổi"
    } else {
        "Trao đổi (${detail.messages.size})"
    }
    val infoLabel = if (detail.attachments.isEmpty()) {
        "Thông tin"
    } else {
        "Thông tin (${detail.attachments.size})"
    }

    val topPadding by animateDpAsState(
        targetValue = if (compact) 6.dp else 12.dp,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "pinnedHeaderTopPadding",
    )
    val bottomPadding by animateDpAsState(
        targetValue = if (compact) 8.dp else 14.dp,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "pinnedHeaderBottomPadding",
    )

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(colors.canvasBackground),
    ) {
        ReadingWidthBox {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(
                        start = AppLayout.pageHorizontal,
                        top = topPadding,
                        end = AppLayout.pageHorizontal,
                        bottom = bottomPadding,
                    ),
            ) {
                AnimatedVisibility(
                    visible = !compact,
                    enter = if (reduceMotion) {
                        EnterTransition.None
                    } else {
                        expandVertically(
                            animationSpec = AppMotion.snappySpring(),
                            expandFrom = Alignment.Top,
                        ) + fadeIn(animationSpec = AppMotion.feedbackTween())
                    },
                    exit = if (reduceMotion) {
                        ExitTransition.None
                    } else {
                        shrinkVertically(
                            animationSpec = AppMotion.snappySpring(),
                            shrinkTowards = Alignment.Top,
                        ) + fadeOut(animationSpec = AppMotion.feedbackTween())
                    },
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 10.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        if (isAccessibilityFontScale) {
                            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text(
                                    text = item.category.label,
                                    style = typography.action,
                                    color = colors.textPrimary,
                                )
                                CaseLaneInlineLabel(
                                    lane = item.lane,
                                    laneColor = laneColor,
                                )
                            }
                        } else {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = item.category.label,
                                    style = typography.action,
                                    color = colors.textPrimary,
                                    modifier = Modifier.weight(1f),
                                )
                                CaseLaneInlineLabel(
                                    lane = item.lane,
                                    laneColor = laneColor,
                                )
                            }
                        }

                        CaseStatusProgressStrip(status = item.status)
                    }
                }

                val tabs = listOf(
                    CaseDetailTab.CHAT to chatLabel,
                    CaseDetailTab.INFO to infoLabel,
                )
                SingleChoiceSegmentedButtonRow(
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics {
                            contentDescription = "Mục hồ sơ"
                        },
                ) {
                    tabs.forEachIndexed { index, (tab, label) ->
                        val isSelected = selectedTab == tab
                        SegmentedButton(
                            selected = isSelected,
                            onClick = { onSelectTab(tab) },
                            shape = SegmentedButtonDefaults.itemShape(
                                index = index,
                                count = tabs.size,
                            ),
                            colors = SegmentedButtonDefaults.colors(
                                activeContainerColor = colors.prominentAccentFill,
                                activeContentColor = colors.onProminent,
                                activeBorderColor = colors.prominentAccentFill,
                                inactiveContainerColor = colors.cardBackground,
                                inactiveContentColor = colors.textPrimary,
                                inactiveBorderColor = colors.inputStroke,
                            ),
                            icon = {},
                            modifier = Modifier
                                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                .semantics {
                                    stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
                                },
                        ) {
                            Text(
                                text = label,
                                style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }

        HorizontalDivider(color = colors.cardStroke)
    }
}

@Composable
private fun CaseLaneInlineLabel(
    lane: CaseLane,
    laneColor: Color,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(
            painter = painterResource(id = laneIconRes(lane)),
            contentDescription = null,
            tint = laneColor,
            modifier = Modifier.size(14.dp),
        )
        Text(
            text = lane.label,
            style = typography.captionSemibold,
            color = laneColor,
            maxLines = 1,
        )
    }
}

@Composable
private fun CaseStatusProgressStrip(
    status: CaseStatus,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val completedSteps = status.progressStep
    val activeColor = KeBenTheme.statusColor(status.rawValue, colors)

    Row(
        modifier = modifier
            .fillMaxWidth()
            .clearAndSetSemantics {
                contentDescription = "Tiến độ xử lý: bước $completedSteps trên 4, ${status.label}"
            },
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        for (step in 1..4) {
            val targetColor = if (step <= completedSteps) {
                activeColor
            } else {
                colors.pillTrackBackground
            }
            val segmentColorState = animateColorAsState(
                targetValue = targetColor,
                animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                label = "caseProgressSegmentColor_$step",
            )
            Box(
                modifier = Modifier
                    .weight(1f)
                    .height(5.dp)
                    .drawBehind {
                        val radius = size.height * 0.5f
                        drawRoundRect(
                            color = segmentColorState.value,
                            cornerRadius = CornerRadius(radius, radius),
                        )
                    },
            )
        }
    }
}

@Composable
private fun CaseStatusStepper(
    status: CaseStatus,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val currentStep = status.progressStep
    val statusColor = KeBenTheme.statusColor(status.rawValue, colors)

    if (isAccessibilityFontScale) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            CaseStatusProgressStrip(status = status)
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(
                    painter = painterResource(id = statusIconRes(status)),
                    contentDescription = null,
                    tint = statusColor,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = "Bước $currentStep/4 · ${status.label}",
                    style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                    color = statusColor,
                )
            }
        }
        return
    }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .clearAndSetSemantics {
                contentDescription = "Tiến độ xử lý: bước $currentStep trên 4, ${status.label}"
            },
        verticalAlignment = Alignment.Top,
    ) {
        caseProgressStages.forEachIndexed { index, stage ->
            val isDone = stage.step < currentStep
            val isCurrent = stage.step == currentStep
            val isActive = stage.step <= currentStep

            val circleFillState = animateColorAsState(
                targetValue = if (isActive) {
                    statusColor.copy(alpha = if (isCurrent) 0.20f else 0.14f)
                } else {
                    colors.pillTrackBackground
                },
                animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                label = "stepperCircleFill_${stage.step}",
            )
            val iconTint by animateColorAsState(
                targetValue = if (isActive) statusColor else colors.textSecondary,
                animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                label = "stepperIconTint_${stage.step}",
            )

            Column(
                modifier = Modifier.weight(1f),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(36.dp)
                        .clip(CircleShape)
                        .drawBehind {
                            drawCircle(color = circleFillState.value)
                        }
                        .then(
                            if (isCurrent) {
                                Modifier.border(BorderStroke(1.5.dp, statusColor), CircleShape)
                            } else {
                                Modifier
                            },
                        ),
                    contentAlignment = Alignment.Center,
                ) {
                    if (isDone) {
                        Icon(
                            imageVector = Icons.Rounded.Check,
                            contentDescription = null,
                            tint = iconTint,
                            modifier = Modifier.size(16.dp),
                        )
                    } else {
                        Icon(
                            painter = painterResource(id = stage.iconRes),
                            contentDescription = null,
                            tint = iconTint,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }

                Text(
                    text = stage.title,
                    style = if (isCurrent) typography.captionSemibold else typography.caption,
                    color = if (isActive) colors.textPrimary else colors.textSecondary,
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (index < caseProgressStages.lastIndex) {
                val connectorColorState = animateColorAsState(
                    targetValue = if (stage.step < currentStep) {
                        statusColor
                    } else {
                        colors.pillTrackBackground
                    },
                    animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                    label = "stepperConnector_${stage.step}",
                )
                Box(
                    modifier = Modifier
                        .padding(top = 16.5.dp)
                        .width(24.dp)
                        .height(3.dp)
                        .drawBehind {
                            val radius = size.height * 0.5f
                            drawRoundRect(
                                color = connectorColorState.value,
                                cornerRadius = CornerRadius(radius, radius),
                            )
                        },
                )
            }
        }
    }
}

@Composable
private fun EmergencyHotlineBanner(
    isAccessibilityFontScale: Boolean,
    onCallHotline: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(colors.urgentSurfaceBackground),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        ReadingWidthBox {
            val bannerCopy: @Composable (Modifier) -> Unit = { copyModifier ->
                Row(
                    modifier = copyModifier,
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_warning),
                        contentDescription = null,
                        tint = colors.laneRed,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = "Cần giúp ngay? Gọi 111.",
                        style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                        color = colors.textPrimary,
                    )
                }
            }

            val callButton: @Composable (Boolean) -> Unit = { fullWidth ->
                Button(
                    onClick = onCallHotline,
                    shape = CircleShape,
                    colors = ButtonDefaults.buttonColors(
                        containerColor = colors.prominentRedFill,
                        contentColor = colors.onProminent,
                    ),
                    elevation = ButtonDefaults.buttonElevation(
                        defaultElevation = 0.dp,
                        pressedElevation = 0.dp,
                    ),
                    contentPadding = PaddingValues(
                        horizontal = if (fullWidth) 10.dp else 14.dp,
                        vertical = 10.dp,
                    ),
                    modifier = Modifier
                        .then(if (fullWidth) Modifier.fillMaxWidth() else Modifier)
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                        .semantics {
                            contentDescription = "Gọi Tổng đài 111 miễn phí 24/7"
                        },
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_phone),
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Text(
                            text = "Gọi 111",
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            maxLines = 1,
                        )
                    }
                }
            }

            if (isAccessibilityFontScale) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = AppLayout.pageHorizontal, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    bannerCopy(Modifier.fillMaxWidth())
                    callButton(true)
                }
            } else {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = AppLayout.pageHorizontal, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    bannerCopy(Modifier.weight(1f))
                    callButton(false)
                }
            }
        }

        HorizontalDivider(color = colors.cardStroke)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CaseChatTabContent(
    detail: CaseDetail,
    loadError: CaseLoadError?,
    listState: LazyListState,
    isTabActive: Boolean,
    isRefreshing: Boolean,
    isLoading: Boolean,
    isNearLatest: Boolean,
    hasUnseenReply: Boolean,
    reduceMotion: Boolean,
    onRefresh: () -> Unit,
    onRetryLoad: () -> Unit,
    onDismissLoadError: () -> Unit,
    onDismissKeyboard: () -> Unit,
    onViewportHeightChanged: (Int) -> Unit,
    onCopyMessage: (String) -> Unit,
    onJumpToLatest: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val pullToRefreshState = rememberPullToRefreshState()
    val showJumpButton = detail.messages.isNotEmpty() && !isNearLatest

    Box(
        modifier = modifier
            .onSizeChanged { size -> onViewportHeightChanged(size.height) }
            .pullToRefresh(
                isRefreshing = isRefreshing,
                state = pullToRefreshState,
                enabled = !isLoading && isTabActive,
                onRefresh = onRefresh,
            ),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier
                .fillMaxSize()
                .pointerInput(Unit) {
                    detectTapGestures(onTap = { onDismissKeyboard() })
                },
            verticalArrangement = if (detail.messages.isEmpty()) {
                Arrangement.Top
            } else {
                Arrangement.Bottom
            },
            contentPadding = PaddingValues(
                horizontal = AppLayout.pageHorizontal,
                vertical = 16.dp,
            ),
        ) {
            if (loadError != null) {
                item(key = "chat_load_error", contentType = "chat_load_error") {
                    ReadingWidthBox {
                        CaseInlineLoadErrorBanner(
                            message = loadError.message,
                            isLoading = isLoading,
                            onRetry = onRetryLoad,
                            onDismiss = onDismissLoadError,
                            modifier = Modifier.padding(bottom = 12.dp),
                        )
                    }
                }
            }

            if (detail.messages.isEmpty()) {
                item(key = "chat_empty", contentType = "chat_empty") {
                    ReadingWidthBox {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 24.dp, vertical = 48.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_chat_alert),
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(32.dp),
                            )
                            Text(
                                text = "Nhắn ẩn danh cho tư vấn viên bên dưới.",
                                style = typography.detail,
                                color = colors.textSecondary,
                                textAlign = TextAlign.Center,
                            )
                        }
                    }
                }
            } else {
                itemsIndexed(
                    items = detail.messages,
                    key = { _, message -> message.id },
                    contentType = { _, message ->
                        if (message.senderRole == STUDENT_ROLE) {
                            "message_student"
                        } else {
                            "message_counselor"
                        }
                    },
                ) { index, message ->
                    val previousRole = if (index > 0) detail.messages[index - 1].senderRole else null
                    val nextRole = if (index + 1 < detail.messages.size) {
                        detail.messages[index + 1].senderRole
                    } else {
                        null
                    }
                    val isFirstInRun = previousRole != message.senderRole
                    val isLastInRun = nextRole != message.senderRole
                    val topPadding = when {
                        index == 0 -> 4.dp
                        isFirstInRun -> 12.dp
                        else -> 3.dp
                    }

                    ReadingWidthBox {
                        CaseMessageBubble(
                            message = message,
                            isFirstInRun = isFirstInRun,
                            isLastInRun = isLastInRun,
                            onDismissKeyboard = onDismissKeyboard,
                            onCopy = { onCopyMessage(message.body) },
                            modifier = Modifier.padding(top = topPadding),
                        )
                    }
                }
            }

            item(key = "chat_latest_anchor", contentType = "chat_latest_anchor") {
                Spacer(modifier = Modifier.height(1.dp))
            }
        }

        CaseJumpToLatestOverlay(
            visible = showJumpButton,
            hasUnseenReply = hasUnseenReply,
            reduceMotion = reduceMotion,
            onJumpToLatest = onJumpToLatest,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 8.dp),
        )

        PullToRefreshDefaults.Indicator(
            state = pullToRefreshState,
            isRefreshing = isRefreshing,
            modifier = Modifier.align(Alignment.TopCenter),
            containerColor = colors.cardBackground,
            color = colors.accent,
        )
    }
}

@Composable
private fun CaseJumpToLatestOverlay(
    visible: Boolean,
    hasUnseenReply: Boolean,
    reduceMotion: Boolean,
    onJumpToLatest: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val density = LocalDensity.current
    val jumpOffsetPx = remember(density) { with(density) { 8.dp.roundToPx() } }

    ReadingWidthBox(modifier = modifier) {
        Box(
            modifier = Modifier.fillMaxWidth(),
            contentAlignment = Alignment.BottomEnd,
        ) {
            AnimatedVisibility(
                visible = visible,
                enter = if (reduceMotion) {
                    EnterTransition.None
                } else {
                    fadeIn(animationSpec = AppMotion.feedbackTween()) +
                        slideInVertically(
                            animationSpec = AppMotion.feedbackTween<IntOffset>(),
                        ) { jumpOffsetPx }
                },
                exit = if (reduceMotion) {
                    ExitTransition.None
                } else {
                    fadeOut(animationSpec = AppMotion.feedbackTween())
                },
            ) {
                Surface(
                    onClick = onJumpToLatest,
                    modifier = Modifier
                        .defaultMinSize(
                            minWidth = AppLayout.minTouchTarget,
                            minHeight = AppLayout.minTouchTarget,
                        )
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
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun CaseMessageBubble(
    message: CaseMessage,
    isFirstInRun: Boolean,
    isLastInRun: Boolean,
    onDismissKeyboard: () -> Unit,
    onCopy: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val view = LocalView.current

    var showsContextMenu by remember { mutableStateOf(false) }

    val isStudent = message.senderRole == STUDENT_ROLE
    val senderName = CaseTextFormat.roleDisplayName(message.senderRole)
    val formattedTimestamp = remember(message.createdAt) {
        CaseTextFormat.shortTimestamp(message.createdAt)
    }
    val bubbleShape = bubbleShapeFor(
        isStudent = isStudent,
        isFirstInRun = isFirstInRun,
        isLastInRun = isLastInRun,
    )

    val bubbleBackground = if (isStudent) {
        colors.prominentAccentFill
    } else {
        colors.pillTrackBackground
    }
    val bubbleTextColor = if (isStudent) colors.onProminent else colors.textPrimary
    val bubbleBorder = if (!isStudent && isHighContrast) {
        BorderStroke(1.dp, colors.cardStroke)
    } else {
        null
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .clearAndSetSemantics {
                contentDescription = "$senderName, $formattedTimestamp: ${message.body}"
                customActions = listOf(
                    CustomAccessibilityAction("Sao chép") {
                        onCopy()
                        true
                    },
                )
            },
        horizontalAlignment = if (isStudent) Alignment.End else Alignment.Start,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (!isStudent && isFirstInRun) {
            Text(
                text = senderName,
                style = typography.captionSemibold,
                color = colors.textSecondary,
                modifier = Modifier.padding(start = 4.dp),
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = if (isStudent) Arrangement.End else Arrangement.Start,
        ) {
            if (isStudent) {
                Spacer(modifier = Modifier.width(48.dp))
            }

            Box(modifier = Modifier.weight(1f, fill = false)) {
                Surface(
                    modifier = Modifier
                        .clip(bubbleShape)
                        .combinedClickable(
                            onClick = onDismissKeyboard,
                            onLongClick = {
                                AppHaptics.mediumImpact(view)
                                showsContextMenu = true
                            },
                            onLongClickLabel = "Sao chép tin nhắn",
                        ),
                    shape = bubbleShape,
                    color = bubbleBackground,
                    contentColor = bubbleTextColor,
                    border = bubbleBorder,
                    shadowElevation = 0.dp,
                    tonalElevation = 0.dp,
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 11.dp),
                    ) {
                        Text(
                            text = message.body,
                            style = typography.body,
                            color = bubbleTextColor,
                        )
                    }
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
                    }
                }
            }

            if (!isStudent) {
                Spacer(modifier = Modifier.width(48.dp))
            }
        }

        if (isLastInRun) {
            Text(
                text = formattedTimestamp,
                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
    }
}

@Composable
private fun CaseRateLimitCountdownHost(
    isClosed: Boolean,
    rateLimitNotice: CaseRateLimitNotice?,
    reduceMotion: Boolean,
    onExpired: (CaseRateLimitNotice) -> Unit,
) {
    val currentOnExpired by rememberUpdatedState(onExpired)
    var remainingSeconds by remember(rateLimitNotice) {
        mutableIntStateOf(
            rateLimitNotice?.remainingSeconds(caseDetailMonotonicClockMillis()) ?: 0,
        )
    }

    LaunchedEffect(rateLimitNotice, isClosed) {
        if (isClosed) {
            remainingSeconds = 0
            return@LaunchedEffect
        }
        val activeNotice = rateLimitNotice ?: return@LaunchedEffect
        while (isActive) {
            val remaining = activeNotice.remainingSeconds(caseDetailMonotonicClockMillis())
            remainingSeconds = remaining
            if (remaining <= 0) {
                currentOnExpired(activeNotice)
                break
            }
            delay(RATE_LIMIT_TICK_INTERVAL_MS)
        }
    }

    AnimatedVisibility(
        visible = !isClosed && rateLimitNotice != null && remainingSeconds > 0,
        enter = if (reduceMotion) EnterTransition.None else fadeIn(AppMotion.feedbackTween()),
        exit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween()),
    ) {
        val activeNotice = rateLimitNotice
        if (activeNotice != null) {
            RateLimitCountdownBanner(
                message = activeNotice.message,
                remainingSeconds = remainingSeconds,
                totalSeconds = activeNotice.totalSeconds,
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }
    }
}

@Composable
private fun CaseChatComposerBar(
    caseId: String,
    draftCache: CaseDraftCache,
    onPersistDraft: (String) -> Unit,
    isClosed: Boolean,
    isTabActive: Boolean,
    isSendingMessage: Boolean,
    messageError: String?,
    rateLimitNotice: CaseRateLimitNotice?,
    isAccessibilityFontScale: Boolean,
    reduceMotion: Boolean,
    onComposerFocusChanged: (Boolean) -> Unit,
    onClearMessageError: () -> Unit,
    onValidateSend: (String) -> Boolean,
    onSendMessage: (text: String, onRestoreDraft: () -> Unit) -> Unit,
    onRateLimitExpired: (CaseRateLimitNotice) -> Unit,
    onRequestReopenClosedCase: () -> Unit,
    onRequestDeleteClosedCase: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val focusRequester = remember { FocusRequester() }
    val interactionSource = remember { MutableInteractionSource() }
    val isFocused by interactionSource.collectIsFocusedAsState()
    val sendInteractionSource = remember { MutableInteractionSource() }
    val isSendPressed by sendInteractionSource.collectIsPressedAsState()

    var draftMessage by remember(caseId) { mutableStateOf(draftCache.text) }
    var isComposerActive by remember(caseId) { mutableStateOf(true) }
    val currentOnPersistDraft by rememberUpdatedState(onPersistDraft)
    val currentOnComposerFocusChanged by rememberUpdatedState(onComposerFocusChanged)
    val currentOnClearMessageError by rememberUpdatedState(onClearMessageError)
    val currentOnValidateSend by rememberUpdatedState(onValidateSend)
    val currentOnSendMessage by rememberUpdatedState(onSendMessage)

    LaunchedEffect(isFocused, isClosed, isTabActive) {
        currentOnComposerFocusChanged(isFocused && !isClosed && isTabActive)
    }

    DisposableEffect(caseId) {
        isComposerActive = true
        onDispose {
            isComposerActive = false
            currentOnComposerFocusChanged(false)
        }
    }

    fun handleDraftChange(rawValue: String) {
        if (messageError != null) {
            currentOnClearMessageError()
        }
        val truncated = CaseTextFormat.truncateUnicodeScalars(
            rawValue,
            MAX_CASE_MESSAGE_SCALARS,
        )
        draftMessage = truncated
        draftCache.text = truncated
        currentOnPersistDraft(truncated)
    }

    val canSendDraft = !isClosed && !isSendingMessage && draftMessage.trim().isNotEmpty()
    val draftScalarCount = if (draftMessage.length >= CHAT_COUNTER_VISIBLE_THRESHOLD) {
        CaseTextFormat.unicodeScalarCount(draftMessage)
    } else {
        0
    }
    val showsQuickMeetChip = !isFocused
    val showsDraftCounter = draftScalarCount >= CHAT_COUNTER_VISIBLE_THRESHOLD
    val showsAccessoryRow = showsQuickMeetChip || showsDraftCounter
    val sendButtonScaleState = animateFloatAsState(
        targetValue = if (isSendPressed && canSendDraft && !reduceMotion) {
            SEND_BUTTON_PRESSED_SCALE
        } else {
            1f
        },
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "caseSendButtonScale",
    )
    val borderColor = when {
        isFocused -> colors.accentText
        isHighContrast -> colors.inputStroke
        else -> Color.Transparent
    }
    val borderWidth = if (isFocused) 1.5.dp else 1.dp

    Box(
        modifier = modifier
            .fillMaxWidth()
            .background(colors.canvasBackground),
    ) {
        ReadingWidthBox {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = AppLayout.pageHorizontal, vertical = 12.dp),
            ) {
                AnimatedVisibility(
                    visible = !isClosed && !messageError.isNullOrBlank(),
                    enter = if (reduceMotion) EnterTransition.None else fadeIn(AppMotion.feedbackTween()),
                    exit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween()),
                ) {
                    val activeError = messageError
                    if (!activeError.isNullOrBlank()) {
                        NoticeBanner(
                            message = activeError,
                            tint = colors.statusCritical,
                            iconRes = R.drawable.ic_keben_warning,
                            onDismiss = currentOnClearMessageError,
                            modifier = Modifier
                                .padding(bottom = 8.dp)
                                .semantics {
                                    liveRegion = LiveRegionMode.Assertive
                                },
                        )
                    }
                }

                CaseRateLimitCountdownHost(
                    isClosed = isClosed,
                    rateLimitNotice = rateLimitNotice,
                    reduceMotion = reduceMotion,
                    onExpired = onRateLimitExpired,
                )

                if (!isClosed) {
                    AnimatedVisibility(
                        visible = showsAccessoryRow,
                        enter = if (reduceMotion) {
                            EnterTransition.None
                        } else {
                            expandVertically(
                                animationSpec = AppMotion.snappySpring(),
                                expandFrom = Alignment.Bottom,
                            ) + fadeIn(animationSpec = AppMotion.feedbackTween())
                        },
                        exit = if (reduceMotion) {
                            ExitTransition.None
                        } else {
                            shrinkVertically(
                                animationSpec = AppMotion.snappySpring(),
                                shrinkTowards = Alignment.Bottom,
                            ) + fadeOut(animationSpec = AppMotion.feedbackTween())
                        },
                    ) {
                        val quickMeetChip: @Composable () -> Unit = {
                            Surface(
                                onClick = {
                                    val trimmed = draftMessage.trim()
                                    val nextText = when {
                                        trimmed.isEmpty() -> QUICK_MEET_SNIPPET
                                        !trimmed.contains(QUICK_MEET_SNIPPET, ignoreCase = true) -> {
                                            "$draftMessage\n$QUICK_MEET_SNIPPET"
                                        }
                                        else -> draftMessage
                                    }
                                    handleDraftChange(nextText)
                                    runCatching { focusRequester.requestFocus() }
                                },
                                enabled = !isSendingMessage,
                                shape = CircleShape,
                                color = colors.accentText.copy(alpha = 0.12f),
                                contentColor = colors.accentText,
                                shadowElevation = 0.dp,
                                tonalElevation = 0.dp,
                                modifier = Modifier
                                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                    .semantics {
                                        role = Role.Button
                                        stateDescription =
                                            "Điền sẵn tin nhắn yêu cầu gặp trực tiếp vào ô soạn tin"
                                    },
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_friends),
                                        contentDescription = null,
                                        tint = if (isSendingMessage) colors.textTertiary else colors.accentText,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = QUICK_MEET_SNIPPET,
                                        style = typography.detailSemibold,
                                        color = if (isSendingMessage) colors.textTertiary else colors.accentText,
                                    )
                                }
                            }
                        }

                        val draftCounter: @Composable () -> Unit = {
                            Text(
                                text = "$draftScalarCount/$MAX_CASE_MESSAGE_SCALARS",
                                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                                color = if (draftScalarCount >= CHAT_COUNTER_WARNING_THRESHOLD) {
                                    colors.statusWarning
                                } else {
                                    colors.textSecondary
                                },
                                modifier = Modifier.semantics {
                                    liveRegion = LiveRegionMode.Polite
                                    contentDescription =
                                        "Đã nhập $draftScalarCount trên $MAX_CASE_MESSAGE_SCALARS ký tự"
                                },
                            )
                        }

                        if (isAccessibilityFontScale) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(bottom = 8.dp),
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                if (showsQuickMeetChip || !showsDraftCounter) {
                                    quickMeetChip()
                                }
                                if (showsDraftCounter) {
                                    draftCounter()
                                }
                            }
                        } else {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(bottom = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                if (showsQuickMeetChip || !showsDraftCounter) {
                                    quickMeetChip()
                                }
                                Spacer(modifier = Modifier.weight(1f))
                                if (showsDraftCounter) {
                                    draftCounter()
                                }
                            }
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Bottom,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        BasicTextField(
                            value = draftMessage,
                            onValueChange = ::handleDraftChange,
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = AppLayout.minTouchTarget)
                                .focusRequester(focusRequester)
                                .semantics {
                                    contentDescription = "Nhắn ẩn danh với tư vấn viên"
                                },
                            enabled = isTabActive,
                            readOnly = isSendingMessage,
                            textStyle = typography.body.copy(
                                color = if (isSendingMessage) colors.textTertiary else colors.textPrimary,
                            ),
                            keyboardOptions = KeyboardOptions(
                                capitalization = KeyboardCapitalization.Sentences,
                            ),
                            minLines = 1,
                            maxLines = 4,
                            interactionSource = interactionSource,
                            cursorBrush = SolidColor(colors.accentText),
                            decorationBox = { innerTextField ->
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .heightIn(min = AppLayout.minTouchTarget)
                                        .clip(composerFieldShape)
                                        .background(colors.pillTrackBackground, composerFieldShape)
                                        .border(
                                            BorderStroke(borderWidth, borderColor),
                                            composerFieldShape,
                                        )
                                        .padding(horizontal = 16.dp, vertical = 12.dp),
                                    contentAlignment = Alignment.CenterStart,
                                ) {
                                    if (draftMessage.isEmpty()) {
                                        Text(
                                            text = "Nhắn ẩn danh với tư vấn viên…",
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
                                val textToSend = draftMessage
                                if (!currentOnValidateSend(textToSend)) {
                                    return@IconButton
                                }
                                draftMessage = ""
                                draftCache.text = ""
                                currentOnPersistDraft("")
                                currentOnSendMessage(textToSend) {
                                    val currentDraft = if (isComposerActive) {
                                        draftMessage
                                    } else {
                                        draftCache.text
                                    }
                                    val restored = mergeFailedDraft(
                                        failedText = textToSend,
                                        currentDraft = currentDraft,
                                    )
                                    draftCache.text = restored
                                    currentOnPersistDraft(restored)
                                    if (isComposerActive) {
                                        draftMessage = restored
                                    }
                                }
                            },
                            enabled = canSendDraft,
                            interactionSource = sendInteractionSource,
                            modifier = Modifier
                                .size(AppLayout.minTouchTarget)
                                .semantics {
                                    contentDescription = "Gửi tin nhắn"
                                    if (isSendingMessage) {
                                        stateDescription = "Đang gửi"
                                    }
                                },
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(38.dp)
                                    .graphicsLayer {
                                        scaleX = sendButtonScaleState.value
                                        scaleY = sendButtonScaleState.value
                                        alpha = if (canSendDraft || isSendingMessage) 1f else 0.35f
                                    }
                                    .clip(CircleShape)
                                    .background(colors.prominentAccentFill, CircleShape),
                                contentAlignment = Alignment.Center,
                            ) {
                                if (isSendingMessage) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(18.dp),
                                        color = colors.onProminent,
                                        strokeWidth = 2.dp,
                                    )
                                } else {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_arrow_down),
                                        contentDescription = null,
                                        tint = colors.onProminent,
                                        modifier = Modifier
                                            .size(18.dp)
                                            .graphicsLayer {
                                                rotationZ = 180f
                                            },
                                    )
                                }
                            }
                        }
                    }
                } else {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        ProminentCapsuleButton(
                            text = "Chuyện vẫn tiếp diễn",
                            onClick = onRequestReopenClosedCase,
                            modifier = Modifier.fillMaxWidth(),
                            leadingIcon = {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_refresh),
                                    contentDescription = null,
                                    modifier = Modifier.size(18.dp),
                                )
                            },
                        )

                        val closedNotice: @Composable () -> Unit = {
                            Text(
                                text = "Hồ sơ đã đóng. Không thể gửi thêm tin nhắn.",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }

                        val deleteButton: @Composable () -> Unit = {
                            TextButton(
                                onClick = onRequestDeleteClosedCase,
                                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_trash),
                                        contentDescription = null,
                                        tint = colors.laneRed,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = "Xóa hồ sơ",
                                        style = typography.detailSemibold,
                                        color = colors.laneRed,
                                    )
                                }
                            }
                        }

                        if (isAccessibilityFontScale) {
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                closedNotice()
                                deleteButton()
                            }
                        } else {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Box(modifier = Modifier.weight(1f)) {
                                    closedNotice()
                                }
                                deleteButton()
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CaseInfoTabContent(
    detail: CaseDetail,
    loadError: CaseLoadError?,
    isRefreshing: Boolean,
    isLoading: Boolean,
    isAccessibilityFontScale: Boolean,
    showsAttachmentUploader: Boolean,
    isSensitiveCategory: Boolean,
    effectiveSensitiveUnder18: Boolean,
    stagedEvidence: StagedCaseEvidence?,
    revealStagedPreview: Boolean,
    attachmentNote: String,
    isLoadingPhoto: Boolean,
    isUploadingAttachment: Boolean,
    attachmentError: String?,
    attachmentSuccessMessage: String?,
    onRefresh: () -> Unit,
    onRetryLoad: () -> Unit,
    onDismissLoadError: () -> Unit,
    onDismissKeyboard: () -> Unit,
    onRequestReopen: () -> Unit,
    onToggleUploader: (Boolean) -> Unit,
    onDismissAttachmentSuccess: () -> Unit,
    onSensitiveToggleChange: (Boolean) -> Unit,
    onPickFromLibrary: () -> Unit,
    onPickFromVault: () -> Unit,
    onToggleRevealPreview: () -> Unit,
    onAttachmentNoteChange: (String) -> Unit,
    onUploadStagedEvidence: () -> Unit,
    onDiscardStagedEvidence: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val pullToRefreshState = rememberPullToRefreshState()
    val scrollState = rememberScrollState()

    Box(
        modifier = modifier
            .fillMaxSize()
            .pullToRefresh(
                isRefreshing = isRefreshing,
                state = pullToRefreshState,
                enabled = !isLoading,
                onRefresh = onRefresh,
            ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(scrollState)
                .pointerInput(Unit) {
                    detectTapGestures(onTap = { onDismissKeyboard() })
                }
                .padding(horizontal = AppLayout.pageHorizontal, vertical = 18.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            ReadingWidthBox {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(20.dp),
                ) {
                    if (loadError != null) {
                        CaseInlineLoadErrorBanner(
                            message = loadError.message,
                            isLoading = isLoading,
                            onRetry = onRetryLoad,
                            onDismiss = onDismissLoadError,
                        )
                    }

                    CaseProgressCard(
                        item = detail.caseItem,
                        isAccessibilityFontScale = isAccessibilityFontScale,
                        onRequestReopen = onRequestReopen,
                    )

                    HorizontalDivider(color = colors.cardStroke)

                    CaseInfoDetailsCard(
                        item = detail.caseItem,
                        isAccessibilityFontScale = isAccessibilityFontScale,
                    )

                    HorizontalDivider(color = colors.cardStroke)

                    CaseAttachmentsSection(
                        detail = detail,
                        isAccessibilityFontScale = isAccessibilityFontScale,
                        showsAttachmentUploader = showsAttachmentUploader,
                        isSensitiveCategory = isSensitiveCategory,
                        effectiveSensitiveUnder18 = effectiveSensitiveUnder18,
                        stagedEvidence = stagedEvidence,
                        revealStagedPreview = revealStagedPreview,
                        attachmentNote = attachmentNote,
                        isLoadingPhoto = isLoadingPhoto,
                        isUploadingAttachment = isUploadingAttachment,
                        attachmentError = attachmentError,
                        attachmentSuccessMessage = attachmentSuccessMessage,
                        onToggleUploader = onToggleUploader,
                        onDismissAttachmentSuccess = onDismissAttachmentSuccess,
                        onSensitiveToggleChange = onSensitiveToggleChange,
                        onPickFromLibrary = onPickFromLibrary,
                        onPickFromVault = onPickFromVault,
                        onToggleRevealPreview = onToggleRevealPreview,
                        onAttachmentNoteChange = onAttachmentNoteChange,
                        onUploadStagedEvidence = onUploadStagedEvidence,
                        onDiscardStagedEvidence = onDiscardStagedEvidence,
                    )
                }
            }
        }

        PullToRefreshDefaults.Indicator(
            state = pullToRefreshState,
            isRefreshing = isRefreshing,
            modifier = Modifier.align(Alignment.TopCenter),
            containerColor = colors.cardBackground,
            color = colors.accent,
        )
    }
}

@Composable
private fun CaseProgressCard(
    item: CaseItem,
    isAccessibilityFontScale: Boolean,
    onRequestReopen: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val statusColor = KeBenTheme.statusColor(item.status.rawValue, colors)

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = "Tiến độ",
                style = typography.action,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )
            Text(
                text = item.status.label,
                style = typography.detailSemibold,
                color = statusColor,
            )
        }

        CaseStatusStepper(
            status = item.status,
            isAccessibilityFontScale = isAccessibilityFontScale,
        )

        if (item.status == CaseStatus.CLOSED) {
            HorizontalDivider(color = colors.cardStroke)

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(
                        text = "Kết quả xử lý",
                        style = typography.captionSemibold,
                        color = colors.laneGreen,
                    )
                    Text(
                        text = nonEmptyText(item.resolutionNote) ?: "Hồ sơ đã được xác nhận đóng.",
                        style = typography.body,
                        color = colors.textPrimary,
                    )
                    val closedAt = nonEmptyText(item.closedAt)
                    if (closedAt != null) {
                        val formattedClosedAt = remember(closedAt) {
                            CaseTextFormat.shortTimestamp(closedAt)
                        }
                        Text(
                            text = "Đóng lúc $formattedClosedAt",
                            style = typography.caption.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                        )
                    }
                }

                ProminentCapsuleButton(
                    text = "Chuyện vẫn tiếp diễn",
                    onClick = onRequestReopen,
                    modifier = Modifier.fillMaxWidth(),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_refresh),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
            }
        } else {
            val resolutionNote = nonEmptyText(item.resolutionNote)
            if (resolutionNote != null) {
                HorizontalDivider(color = colors.cardStroke)
                CaseMetadataRow(
                    label = "Ghi chú xử lý",
                    value = resolutionNote,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                )
            }
        }
    }
}

@Composable
private fun CaseInfoDetailsCard(
    item: CaseItem,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = "Thông tin hồ sơ",
            style = typography.action,
            color = colors.textPrimary,
            modifier = Modifier.semantics { heading() },
        )

        val description = nonEmptyText(item.description)
        if (description != null) {
            SelectionContainer {
                Text(
                    text = description,
                    style = typography.body,
                    color = colors.textPrimary,
                )
            }
            HorizontalDivider(color = colors.cardStroke)
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            val formattedCreatedAt = remember(item.createdAt) {
                CaseTextFormat.shortTimestamp(item.createdAt)
            }
            CaseMetadataRow(
                label = "Thời điểm gửi",
                value = formattedCreatedAt,
                isAccessibilityFontScale = isAccessibilityFontScale,
            )

            val slaDueAt = nonEmptyText(item.slaDueAt)
            if (slaDueAt != null) {
                val formattedSlaDueAt = remember(slaDueAt) {
                    CaseTextFormat.shortTimestamp(slaDueAt)
                }
                CaseMetadataRow(
                    label = "Hạn phản hồi",
                    value = formattedSlaDueAt,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                )
            }

            val location = nonEmptyText(item.incidentLocation)
            if (location != null) {
                CaseMetadataRow(
                    label = "Địa điểm",
                    value = location,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                )
            }

            val occurredAt = nonEmptyText(item.occurredAt)
            if (occurredAt != null) {
                val formattedOccurredAt = remember(occurredAt) {
                    CaseTextFormat.shortTimestamp(occurredAt)
                }
                CaseMetadataRow(
                    label = "Thời điểm xảy ra",
                    value = formattedOccurredAt,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                )
            }

            if (item.isWitness) {
                CaseMetadataRow(
                    label = "Hình thức",
                    value = "Báo hộ bạn",
                    isAccessibilityFontScale = isAccessibilityFontScale,
                )
            }

            if (item.escalatedToSchool) {
                CaseMetadataRow(
                    label = "Phối hợp",
                    value = "Đã chuyển đầu mối trường",
                    isAccessibilityFontScale = isAccessibilityFontScale,
                )
            }
        }
    }
}

@Composable
private fun CaseMetadataRow(
    label: String,
    value: String,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    if (isAccessibilityFontScale) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = label,
                style = typography.caption,
                color = colors.textSecondary,
            )
            SelectionContainer {
                Text(
                    text = value,
                    style = typography.detailMedium,
                    color = colors.textPrimary,
                )
            }
        }
    } else {
        Row(
            modifier = modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = label,
                style = typography.detail,
                color = colors.textSecondary,
                modifier = Modifier
                    .weight(0.42f, fill = false)
                    .padding(end = 12.dp),
            )
            SelectionContainer(
                modifier = Modifier.weight(0.58f, fill = false),
            ) {
                Text(
                    text = value,
                    style = typography.detailMedium,
                    color = colors.textPrimary,
                    textAlign = TextAlign.End,
                )
            }
        }
    }
}

@Composable
private fun CaseAttachmentsSection(
    detail: CaseDetail,
    isAccessibilityFontScale: Boolean,
    showsAttachmentUploader: Boolean,
    isSensitiveCategory: Boolean,
    effectiveSensitiveUnder18: Boolean,
    stagedEvidence: StagedCaseEvidence?,
    revealStagedPreview: Boolean,
    attachmentNote: String,
    isLoadingPhoto: Boolean,
    isUploadingAttachment: Boolean,
    attachmentError: String?,
    attachmentSuccessMessage: String?,
    onToggleUploader: (Boolean) -> Unit,
    onDismissAttachmentSuccess: () -> Unit,
    onSensitiveToggleChange: (Boolean) -> Unit,
    onPickFromLibrary: () -> Unit,
    onPickFromVault: () -> Unit,
    onToggleRevealPreview: () -> Unit,
    onAttachmentNoteChange: (String) -> Unit,
    onUploadStagedEvidence: () -> Unit,
    onDiscardStagedEvidence: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isCaseClosed = detail.caseItem.status == CaseStatus.CLOSED
    val uploaderVisible = showsAttachmentUploader ||
        stagedEvidence != null ||
        isLoadingPhoto ||
        attachmentError != null

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = "Bằng chứng",
                style = typography.action,
                color = colors.textPrimary,
                modifier = Modifier
                    .weight(1f)
                    .semantics { heading() },
            )

            if (!isCaseClosed) {
                TextButton(
                    onClick = { onToggleUploader(uploaderVisible) },
                    modifier = Modifier
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                        .semantics {
                            contentDescription = if (uploaderVisible) {
                                "Thu gọn khung thêm bằng chứng"
                            } else {
                                "Mở khung thêm bằng chứng"
                            }
                        },
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
                ) {
                    Text(
                        text = if (uploaderVisible) "Thu gọn" else "Thêm",
                        style = typography.detailSemibold,
                        color = colors.accentText,
                    )
                }
            }
        }

        if (!attachmentSuccessMessage.isNullOrBlank()) {
            NoticeBanner(
                message = attachmentSuccessMessage,
                tint = colors.statusPositive,
                iconRes = R.drawable.ic_keben_check_circle,
                onDismiss = onDismissAttachmentSuccess,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Polite
                },
            )
        }

        if (detail.attachments.isEmpty() && !uploaderVisible) {
            Text(
                text = if (isCaseClosed) {
                    "Không có bằng chứng đính kèm."
                } else {
                    "Chưa có bằng chứng."
                },
                style = typography.detail,
                color = colors.textSecondary,
            )
        } else if (detail.attachments.isNotEmpty()) {
            Column(modifier = Modifier.fillMaxWidth()) {
                detail.attachments.forEachIndexed { index, attachment ->
                    CaseAttachmentRow(
                        attachment = attachment,
                        isAccessibilityFontScale = isAccessibilityFontScale,
                    )
                    if (index < detail.attachments.lastIndex) {
                        HorizontalDivider(color = colors.cardStroke)
                    }
                }
            }
        }

        if (isCaseClosed) {
            Text(
                text = "Hồ sơ đã đóng.",
                style = typography.caption,
                color = colors.textSecondary,
            )
        } else if (uploaderVisible) {
            CaseAttachmentUploadControls(
                isAccessibilityFontScale = isAccessibilityFontScale,
                isSensitiveCategory = isSensitiveCategory,
                effectiveSensitiveUnder18 = effectiveSensitiveUnder18,
                stagedEvidence = stagedEvidence,
                revealStagedPreview = revealStagedPreview,
                attachmentNote = attachmentNote,
                isLoadingPhoto = isLoadingPhoto,
                isUploadingAttachment = isUploadingAttachment,
                attachmentError = attachmentError,
                onSensitiveToggleChange = onSensitiveToggleChange,
                onPickFromLibrary = onPickFromLibrary,
                onPickFromVault = onPickFromVault,
                onToggleRevealPreview = onToggleRevealPreview,
                onAttachmentNoteChange = onAttachmentNoteChange,
                onUploadStagedEvidence = onUploadStagedEvidence,
                onDiscardStagedEvidence = onDiscardStagedEvidence,
            )
        }
    }
}

@Composable
private fun CaseAttachmentUploadControls(
    isAccessibilityFontScale: Boolean,
    isSensitiveCategory: Boolean,
    effectiveSensitiveUnder18: Boolean,
    stagedEvidence: StagedCaseEvidence?,
    revealStagedPreview: Boolean,
    attachmentNote: String,
    isLoadingPhoto: Boolean,
    isUploadingAttachment: Boolean,
    attachmentError: String?,
    onSensitiveToggleChange: (Boolean) -> Unit,
    onPickFromLibrary: () -> Unit,
    onPickFromVault: () -> Unit,
    onToggleRevealPreview: () -> Unit,
    onAttachmentNoteChange: (String) -> Unit,
    onUploadStagedEvidence: () -> Unit,
    onDiscardStagedEvidence: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val toggleEnabled = !isSensitiveCategory && !isUploadingAttachment && !isLoadingPhoto
    val pickersEnabled = !isLoadingPhoto && !isUploadingAttachment

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        HorizontalDivider(color = colors.cardStroke)

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .clip(RoundedCornerShape(AppLayout.innerCornerRadius))
                .toggleable(
                    value = effectiveSensitiveUnder18,
                    enabled = toggleEnabled,
                    role = Role.Switch,
                    onValueChange = onSensitiveToggleChange,
                )
                .padding(vertical = 4.dp)
                .semantics(mergeDescendants = true) {
                    stateDescription = if (effectiveSensitiveUnder18) "Đang bật" else "Đang tắt"
                },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(
                    text = "Ảnh/clip nhạy cảm dưới 18 tuổi",
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
                if (isSensitiveCategory) {
                    Text(
                        text = "Tự động bật theo danh mục Hình ảnh nhạy cảm.",
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                }
            }

            Switch(
                checked = effectiveSensitiveUnder18,
                onCheckedChange = null,
                enabled = toggleEnabled,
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

        if (effectiveSensitiveUnder18) {
            NoticeBanner(
                message = CaseEvidenceSupport.SENSITIVE_PRIVACY_REMINDER,
                tint = colors.laneRed,
                iconRes = R.drawable.ic_keben_hand_stop,
            )
        }

        val libraryButton: @Composable (Modifier) -> Unit = { buttonModifier ->
            SecondaryCapsuleButton(
                text = "Từ thư viện",
                onClick = onPickFromLibrary,
                enabled = pickersEnabled,
                modifier = buttonModifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_photo),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }

        val vaultButton: @Composable (Modifier) -> Unit = { buttonModifier ->
            SecondaryCapsuleButton(
                text = "Từ Két",
                onClick = onPickFromVault,
                enabled = pickersEnabled,
                modifier = buttonModifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_vault),
                        contentDescription = null,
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
                libraryButton(Modifier.fillMaxWidth())
                vaultButton(Modifier.fillMaxWidth())
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                libraryButton(Modifier.weight(1f))
                vaultButton(Modifier.weight(1f))
            }
        }

        if (isLoadingPhoto) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.semantics(mergeDescendants = true) {
                    liveRegion = LiveRegionMode.Polite
                },
            ) {
                CircularProgressIndicator(
                    modifier = Modifier.size(18.dp),
                    color = colors.accent,
                    strokeWidth = 2.dp,
                )
                Text(
                    text = "Đang kiểm tra tệp…",
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }
        }

        if (!attachmentError.isNullOrBlank()) {
            NoticeBanner(
                message = attachmentError,
                tint = colors.statusWarning,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }

        if (stagedEvidence != null) {
            HorizontalDivider(color = colors.cardStroke)

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (
                    !effectiveSensitiveUnder18 &&
                    (stagedEvidence.clearPreview != null || stagedEvidence.blurredPreview != null)
                ) {
                    ProtectedEvidenceImage(
                        blurredBitmap = stagedEvidence.blurredPreview,
                        clearBitmap = stagedEvidence.clearPreview,
                        isRevealed = revealStagedPreview,
                        onToggleReveal = onToggleRevealPreview,
                        showToggleButton = true,
                        isVideo = stagedEvidence.isVideo,
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(160.dp),
                    )
                }

                val mediaKindLabel = CaseEvidenceSupport.attachmentKindLabel(
                    mimeType = stagedEvidence.mimeType,
                    isVideo = stagedEvidence.isVideo,
                )
                val mediaIconRes = when {
                    effectiveSensitiveUnder18 && stagedEvidence.byteCount <= 0L -> R.drawable.ic_keben_lock
                    stagedEvidence.isVideo -> R.drawable.ic_keben_video
                    else -> R.drawable.ic_keben_photo
                }
                val metadataSuffix = if (
                    !effectiveSensitiveUnder18 && !stagedEvidence.hasUploadPayload
                ) {
                    " · Không gửi tệp gốc"
                } else {
                    ""
                }
                val stagedSummaryText = if (
                    effectiveSensitiveUnder18 && stagedEvidence.byteCount <= 0L
                ) {
                    "Mã xác thực · ${CaseEvidenceSupport.shortSha256(stagedEvidence.sha256Hash)}"
                } else {
                    "$mediaKindLabel · ${CaseEvidenceSupport.formattedByteCount(stagedEvidence.byteCount)}$metadataSuffix"
                }

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        painter = painterResource(id = mediaIconRes),
                        contentDescription = null,
                        tint = colors.textSecondary,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = stagedSummaryText,
                        style = typography.detail.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                    )
                }

                AppInputField(
                    value = attachmentNote,
                    onValueChange = onAttachmentNoteChange,
                    placeholder = "Ghi chú bằng chứng",
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics {
                            contentDescription = "Ghi chú bằng chứng"
                        },
                    singleLine = true,
                    enabled = !isUploadingAttachment,
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ProminentCapsuleButton(
                        text = if (effectiveSensitiveUnder18) {
                            "Gửi mã xác thực"
                        } else {
                            "Gửi bằng chứng"
                        },
                        onClick = onUploadStagedEvidence,
                        enabled = !isUploadingAttachment,
                        loading = isUploadingAttachment,
                        isDestructive = effectiveSensitiveUnder18,
                        modifier = Modifier.weight(1f),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_send),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )

                    Surface(
                        onClick = onDiscardStagedEvidence,
                        enabled = !isUploadingAttachment,
                        shape = CircleShape,
                        color = colors.pillTrackBackground,
                        contentColor = if (isUploadingAttachment) {
                            colors.textTertiary
                        } else {
                            colors.textPrimary
                        },
                        border = BorderStroke(1.dp, colors.inputStroke),
                        shadowElevation = 0.dp,
                        tonalElevation = 0.dp,
                        modifier = Modifier
                            .size(AppLayout.minTouchTarget)
                            .semantics {
                                role = Role.Button
                                contentDescription = "Bỏ tệp đã chọn"
                            },
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = null,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun CaseAttachmentRow(
    attachment: CaseAttachment,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isWithheldFromServer = attachment.filePath.orEmpty().trim().isEmpty()
    val normalizedMime = attachment.mimeType.orEmpty().trim().lowercase(Locale.ROOT)

    val mediaIconRes = when {
        normalizedMime.startsWith("image/") -> R.drawable.ic_keben_photo
        normalizedMime.startsWith("video/") -> R.drawable.ic_keben_video
        normalizedMime == "application/pdf" -> R.drawable.ic_keben_pdf
        else -> R.drawable.ic_keben_vault
    }
    val mediaTint = when {
        attachment.isSensitiveUnder18 -> colors.laneRed
        normalizedMime == "application/pdf" -> colors.laneOrange
        else -> colors.accentText
    }
    val displayMediaKind = CaseEvidenceSupport.attachmentKindLabel(attachment.mimeType)
    val displayNote = nonEmptyText(attachment.metadataNote)
    val statusText = if (attachment.isSensitiveUnder18 || isWithheldFromServer) {
        "Chỉ lưu mã"
    } else {
        "Đã lưu"
    }
    val statusTint = when {
        attachment.isSensitiveUnder18 -> colors.laneRed
        isWithheldFromServer -> colors.statusInfo
        else -> colors.laneGreen
    }

    val formattedCreatedAt = remember(attachment.createdAt) {
        CaseTextFormat.shortTimestamp(attachment.createdAt)
    }

    val headerLead: @Composable (Modifier) -> Unit = { leadModifier ->
        Row(
            modifier = leadModifier,
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                painter = painterResource(id = mediaIconRes),
                contentDescription = null,
                tint = mediaTint,
                modifier = Modifier.size(20.dp),
            )
            Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
                Text(
                    text = displayMediaKind,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
                Text(
                    text = formattedCreatedAt,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }
        }
    }

    val statusLabel: @Composable () -> Unit = {
        Text(
            text = statusText,
            style = typography.captionSemibold,
            color = statusTint,
        )
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (isAccessibilityFontScale) {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                headerLead(Modifier.fillMaxWidth())
                statusLabel()
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                headerLead(Modifier.weight(1f))
                statusLabel()
            }
        }

        if (displayNote != null) {
            Text(
                text = displayNote,
                style = typography.detail,
                color = colors.textPrimary,
            )
        }
    }
}

@Composable
private fun CaseLoadErrorState(
    error: CaseLoadError,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.canvasBackground)
            .verticalScroll(rememberScrollState())
            .padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = 460.dp)
                .fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            if (error.isNetwork) {
                ShieldPose(
                    pose = ShieldPoseKind.UMBRELLA,
                    size = 104.dp,
                )
            } else {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_warning),
                    contentDescription = null,
                    tint = colors.statusWarning,
                    modifier = Modifier.size(44.dp),
                )
            }

            Text(
                text = "Không tải được hồ sơ",
                style = typography.action,
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                modifier = Modifier.semantics { heading() },
            )

            Text(
                text = error.message,
                style = typography.body,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )

            ProminentCapsuleButton(
                text = "Thử lại",
                onClick = onRetry,
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }
    }
}

@DrawableRes
private fun laneIconRes(lane: CaseLane): Int = when (lane) {
    CaseLane.RED -> R.drawable.ic_keben_warning
    CaseLane.ORANGE -> R.drawable.ic_keben_warning
    CaseLane.YELLOW -> R.drawable.ic_keben_info
    CaseLane.GREEN -> R.drawable.ic_keben_shield
}

@DrawableRes
private fun statusIconRes(status: CaseStatus): Int = when (status) {
    CaseStatus.NEW -> R.drawable.ic_keben_send
    CaseStatus.ACCEPTED -> R.drawable.ic_keben_friends
    CaseStatus.IN_PROGRESS -> R.drawable.ic_keben_clock
    CaseStatus.PENDING_VERIFICATION -> R.drawable.ic_keben_clock
    CaseStatus.CLOSED -> R.drawable.ic_keben_check_circle
}

private fun nonEmptyText(raw: String?): String? {
    val trimmed = raw?.trim() ?: return null
    return trimmed.ifEmpty { null }
}

private fun zeroStagedEvidenceBytes(evidence: StagedCaseEvidence?) {
    val bytes = evidence?.uploadBytes ?: return
    Arrays.fill(bytes, 0.toByte())
}

private fun extractCooldownSummary(fullMessage: String): String =
    fullMessage.substringBefore('.').trim().ifEmpty { fullMessage }

private fun resolveCaseErrorMessage(
    error: Throwable,
    appState: AppState,
): String = when (error) {
    is ApiError -> error.message
    is CaseEvidenceError -> error.message
    is VaultError -> error.message
    is IOException -> appState.networkErrorMessage(error)
    else -> error.message?.takeIf { text -> text.isNotBlank() } ?: GENERIC_CASE_ERROR
}

private fun mergeFailedDraft(
    failedText: String,
    currentDraft: String,
): String {
    val combined = if (currentDraft.trim().isEmpty()) {
        failedText
    } else {
        "$failedText\n$currentDraft"
    }
    return CaseTextFormat.truncateUnicodeScalars(combined, MAX_CASE_MESSAGE_SCALARS)
}

private fun caseDetailMonotonicClockMillis(): Long {
    val elapsed = runCatching { SystemClock.elapsedRealtime() }.getOrDefault(0L)
    return if (elapsed > 0L) elapsed else System.currentTimeMillis()
}
