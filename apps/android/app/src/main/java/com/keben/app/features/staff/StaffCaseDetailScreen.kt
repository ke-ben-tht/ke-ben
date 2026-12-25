package com.keben.app.features.staff

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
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
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LabeledValue
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.StableList
import com.keben.app.core.design.StableMap
import com.keben.app.core.design.StableSet
import com.keben.app.core.design.StableStringDraftStore
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseAttachment
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseMessage
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.CounselorCasePatch
import com.keben.app.core.models.OccurredAtFormatter
import com.keben.app.core.models.School
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.networking.ApiError
import com.keben.app.core.notifications.NotificationSoundKind
import com.keben.app.core.notifications.NotificationSoundPlayer
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.features.vault.EvidenceVaultStore
import java.io.IOException
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

private const val DETAIL_ROLE_COUNSELOR: String = "counselor"
private const val DETAIL_ROLE_SCHOOL_STAFF: String = "school_staff"
private const val DETAIL_ROLE_ADMIN: String = "admin"
private const val DETAIL_ROLE_STUDENT: String = "student"
private const val MAX_LANE_REASON_SCALARS: Int = 1000
private const val LANE_REASON_COUNTER_THRESHOLD: Int = 800
private const val MAX_RESOLUTION_NOTE_SCALARS: Int = 4000
private const val RESOLUTION_COUNTER_THRESHOLD: Int = 3200
private const val MAX_CHAT_MESSAGE_SCALARS: Int = 4000
private const val CHAT_COUNTER_THRESHOLD: Int = 3200
private const val SENSITIVE_SENTINEL_NOTE: String = "under-18 sensitive media blocked from disk storage"
private const val DETAIL_STACK_FONT_SCALE: Float = 1.25f
private const val DETAIL_SECTION_INDEX_INFO: Int = 1
private const val DETAIL_SECTION_INDEX_EVIDENCE: Int = 2
private const val DETAIL_SECTION_INDEX_TRIAGE: Int = 3
private const val DETAIL_SECTION_INDEX_RESTORATIVE: Int = 4

private val detailContentMaxWidth = 760.dp
private val detailStackBreakpointWidth = 340.dp
private val detailSectionShape = RoundedCornerShape(AppLayout.innerCornerRadius)
private val detailChipShape = RoundedCornerShape(999.dp)
private val detailDialogShape = RoundedCornerShape(AppLayout.cardCornerRadius)
private val detailChatBubbleShape = RoundedCornerShape(16.dp)
private val detailLaneOptions: List<CaseLane> = listOf(
    CaseLane.RED,
    CaseLane.ORANGE,
    CaseLane.YELLOW,
    CaseLane.GREEN,
)
private val detailDateOnlyRegex = Regex("^(\\d{4})-(\\d{2})-(\\d{2})$")
private val detailDayKeyFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("yyyy-MM-dd", Locale.ROOT)
private val detailShortDateFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("dd/MM/yyyy", Locale.ROOT)

private enum class StaffDetailMode(val label: String) {
    DETAILS("Chi tiết & Xử lý"),
    CHAT("Trao đổi"),
}

@Stable
private class StaffCaseTriageFormState(initialCase: CaseItem) {
    private var syncedStatus: CaseStatus = initialCase.status
    private var syncedLane: CaseLane = initialCase.lane
    private var syncedResolutionNote: String = initialCase.resolutionNote.orEmpty()
    private var syncedEscalated: Boolean = initialCase.escalatedToSchool
    private var syncedFlaggedUnreliable: Boolean = initialCase.flaggedUnreliable

    var draftStatus by mutableStateOf(initialCase.status)
    var draftLane by mutableStateOf(initialCase.lane)
    var draftLaneReason by mutableStateOf("")
    var draftResolutionNote by mutableStateOf(initialCase.resolutionNote.orEmpty())
    var draftEscalated by mutableStateOf(initialCase.escalatedToSchool)
    var draftFlaggedUnreliable by mutableStateOf(initialCase.flaggedUnreliable)
    var submitAttempted by mutableStateOf(false)
    var isSaving by mutableStateOf(false)
    var saveError by mutableStateOf<String?>(null)
    var saveReloadRecommended by mutableStateOf(false)
    var showsHighImpactConfirmDialog by mutableStateOf(false)

    fun syncFromServer(serverCase: CaseItem) {
        if (draftStatus == syncedStatus) {
            draftStatus = serverCase.status
        }
        if (draftLane == syncedLane) {
            draftLane = serverCase.lane
            if (serverCase.lane != syncedLane) {
                draftLaneReason = ""
            }
        }
        val nextResolution = serverCase.resolutionNote.orEmpty()
        if (draftResolutionNote == syncedResolutionNote) {
            draftResolutionNote = nextResolution
        }
        if (draftEscalated == syncedEscalated) {
            draftEscalated = serverCase.escalatedToSchool
        }
        if (draftFlaggedUnreliable == syncedFlaggedUnreliable) {
            draftFlaggedUnreliable = serverCase.flaggedUnreliable
        }
        syncedStatus = serverCase.status
        syncedLane = serverCase.lane
        syncedResolutionNote = nextResolution
        syncedEscalated = serverCase.escalatedToSchool
        syncedFlaggedUnreliable = serverCase.flaggedUnreliable
    }

    fun resetToServer(serverCase: CaseItem) {
        syncedStatus = serverCase.status
        syncedLane = serverCase.lane
        syncedResolutionNote = serverCase.resolutionNote.orEmpty()
        syncedEscalated = serverCase.escalatedToSchool
        syncedFlaggedUnreliable = serverCase.flaggedUnreliable
        draftStatus = serverCase.status
        draftLane = serverCase.lane
        draftLaneReason = ""
        draftResolutionNote = syncedResolutionNote
        draftEscalated = serverCase.escalatedToSchool
        draftFlaggedUnreliable = serverCase.flaggedUnreliable
        submitAttempted = false
        saveError = null
        saveReloadRecommended = false
    }
}

@Stable
private class StaffCaseAssignState {
    var isAssigning by mutableStateOf(false)
    var assignError by mutableStateOf<String?>(null)
    var assignReloadRecommended by mutableStateOf(false)
    var showsTakeoverDialog by mutableStateOf(false)
}

@Stable
private class StaffCaseChatState {
    var isSending by mutableStateOf(false)
    var chatError by mutableStateOf<String?>(null)
    var chatReloadRecommended by mutableStateOf(false)
}

@Stable
private class StaffMutationRunner(
    private val scope: CoroutineScope,
) {
    fun launch(block: suspend CoroutineScope.() -> Unit) {
        scope.launch(block = block)
    }
}

@Composable
internal fun StaffCaseDetailScreen(
    selectedCaseId: String?,
    session: AuthSession,
    appState: AppState,
    soundPlayer: NotificationSoundPlayer,
    isSoundMuted: Boolean,
    schoolsById: StableMap<String, School>,
    nowMillisState: State<Long>,
    queueSummary: StaffWorkbenchQueueSummary,
    showCompactBackButton: Boolean,
    syncNonce: Int,
    restorativeSteps: StableSet<String>,
    onToggleRestorativeStep: (String, String) -> Unit,
    chatDraftsByCase: StableStringDraftStore,
    onBack: () -> Unit,
    onOpenTopCase: (String) -> Unit,
    onCaseUpdated: (CaseItem) -> Unit,
    onCaseMessageSent: (String, CaseMessage) -> Unit,
    onShowToast: (StatusToastData) -> Unit,
    modifier: Modifier = Modifier,
    applyTopSafeInsets: Boolean = showCompactBackButton,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isCounselor = session.role == DETAIL_ROLE_COUNSELOR
    val isSchoolStaff = session.role == DETAIL_ROLE_SCHOOL_STAFF
    val isAdmin = session.role == DETAIL_ROLE_ADMIN

    if (selectedCaseId == null) {
        StaffDetailEmptyPlaceholder(
            isCounselor = isCounselor,
            queueSummary = queueSummary,
            onOpenTopCase = onOpenTopCase,
            modifier = modifier,
        )
        return
    }

    var detail by remember(selectedCaseId) { mutableStateOf<CaseDetail?>(null) }
    var isLoading by remember(selectedCaseId) { mutableStateOf(false) }
    var loadError by remember(selectedCaseId) { mutableStateOf<String?>(null) }
    var manualReloadNonce by remember(selectedCaseId) { mutableIntStateOf(0) }
    var skipCacheOnNextLoad by remember(selectedCaseId) { mutableStateOf(false) }
    var requestGeneration by remember(selectedCaseId) { mutableLongStateOf(0L) }
    var selectedMode by rememberSaveable(selectedCaseId) { mutableStateOf(StaffDetailMode.DETAILS) }

    LaunchedEffect(selectedCaseId, manualReloadNonce, syncNonce, isCounselor) {
        val generation = requestGeneration + 1L
        requestGeneration = generation
        val shouldSkipCache = skipCacheOnNextLoad
        skipCacheOnNextLoad = false
        isLoading = true
        loadError = null

        try {
            val loaded = appState.authorized { auth ->
                if (isCounselor) {
                    appState.api.getCounselorCase(
                        auth = auth,
                        caseId = selectedCaseId,
                        skipCache = shouldSkipCache,
                    )
                } else {
                    appState.api.getSchoolCase(
                        auth = auth,
                        caseId = selectedCaseId,
                        skipCache = shouldSkipCache,
                    )
                }
            }
            if (requestGeneration == generation) {
                detail = loaded
                loadError = null
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            if (requestGeneration == generation) {
                if (error is ApiError.Server && (error.statusCode == 404 || error.statusCode == 403)) {
                    detail = null
                }
                loadError = error.message
            }
        } catch (error: IOException) {
            if (requestGeneration == generation) {
                loadError = appState.networkErrorMessage(error)
            }
        } catch (_: Exception) {
            if (requestGeneration == generation) {
                loadError = "Không tải được chi tiết vụ việc."
            }
        } finally {
            if (requestGeneration == generation) {
                isLoading = false
            }
        }
    }

    fun triggerReload() {
        skipCacheOnNextLoad = true
        manualReloadNonce += 1
    }

    val activeDetail = detail?.takeIf { candidate -> candidate.caseItem.id == selectedCaseId }
    val caseItem = activeDetail?.caseItem

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceBackground),
    ) {
        StaffCaseDetailTopBar(
            caseItem = caseItem,
            showCompactBackButton = showCompactBackButton,
            applyTopSafeInsets = applyTopSafeInsets,
            isLoading = isLoading,
            onBack = onBack,
            onRefresh = ::triggerReload,
        )

        HorizontalDivider(thickness = 1.dp, color = colors.cardStroke)

        when {
            activeDetail == null && !loadError.isNullOrBlank() -> {
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .padding(AppLayout.compactHorizontal),
                    contentAlignment = Alignment.TopCenter,
                ) {
                    NoticeBanner(
                        message = loadError.orEmpty(),
                        tint = colors.statusCritical,
                        iconRes = R.drawable.ic_keben_warning,
                        actionLabel = "Thử lại",
                        onAction = ::triggerReload,
                        modifier = Modifier
                            .widthIn(max = detailContentMaxWidth)
                            .fillMaxWidth(),
                    )
                }
            }

            activeDetail == null || caseItem == null -> {
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
                ) {
                    RunningShield(size = 72.dp)
                    Text(
                        text = "Đang tải chi tiết hồ sơ…",
                        style = typography.subheadline,
                        color = colors.textSecondary,
                    )
                }
            }

            else -> {
                key(caseItem.id) {
                    StaffCaseDetailLoadedBody(
                        session = session,
                        appState = appState,
                        soundPlayer = soundPlayer,
                        isSoundMuted = isSoundMuted,
                        isCounselor = isCounselor,
                        isSchoolStaff = isSchoolStaff,
                        isAdmin = isAdmin,
                        detail = activeDetail,
                        caseItem = caseItem,
                        nowMillisState = nowMillisState,
                        school = schoolsById[caseItem.schoolId],
                        loadError = loadError,
                        selectedMode = selectedMode,
                        onSelectMode = { mode -> selectedMode = mode },
                        restorativeSteps = restorativeSteps,
                        onToggleRestorativeStep = onToggleRestorativeStep,
                        chatDraftsByCase = chatDraftsByCase,
                        onReload = ::triggerReload,
                        onUpdateDetail = { transform ->
                            val current = detail
                            if (current != null && current.caseItem.id == selectedCaseId) {
                                detail = transform(current)
                            }
                        },
                        onCaseUpdated = onCaseUpdated,
                        onCaseMessageSent = onCaseMessageSent,
                        onShowToast = onShowToast,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth(),
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StaffCaseDetailTopBar(
    caseItem: CaseItem?,
    showCompactBackButton: Boolean,
    applyTopSafeInsets: Boolean,
    isLoading: Boolean,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = modifier.fillMaxWidth(),
        color = colors.cardBackground,
        contentColor = colors.textPrimary,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .then(
                    if (applyTopSafeInsets) {
                        Modifier.windowInsetsPadding(
                            WindowInsets.safeDrawing.only(WindowInsetsSides.Top),
                        )
                    } else {
                        Modifier
                    },
                )
                .padding(horizontal = 8.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (showCompactBackButton) {
                IconButton(
                    onClick = onBack,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                        contentDescription = "Quay lại danh sách vụ việc",
                        tint = colors.textPrimary,
                    )
                }
            }

            Column(
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = if (showCompactBackButton) 0.dp else 8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = caseItem?.caseCode ?: "Chi tiết hồ sơ",
                    style = typography.title3.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.semantics { heading() },
                )
                if (caseItem != null) {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        StaffLanePill(lane = caseItem.lane, compact = true)
                        StaffStatusPill(status = caseItem.status)
                    }
                }
            }

            IconButton(
                onClick = onRefresh,
                enabled = !isLoading,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                if (isLoading) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        color = colors.accentText,
                        strokeWidth = 2.dp,
                    )
                } else {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_refresh),
                        contentDescription = "Làm mới hồ sơ",
                        tint = colors.textPrimary,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun StaffCaseDetailLoadedBody(
    session: AuthSession,
    appState: AppState,
    soundPlayer: NotificationSoundPlayer,
    isSoundMuted: Boolean,
    isCounselor: Boolean,
    isSchoolStaff: Boolean,
    isAdmin: Boolean,
    detail: CaseDetail,
    caseItem: CaseItem,
    nowMillisState: State<Long>,
    school: School?,
    loadError: String?,
    selectedMode: StaffDetailMode,
    onSelectMode: (StaffDetailMode) -> Unit,
    restorativeSteps: StableSet<String>,
    onToggleRestorativeStep: (String, String) -> Unit,
    chatDraftsByCase: StableStringDraftStore,
    onReload: () -> Unit,
    onUpdateDetail: ((CaseDetail) -> CaseDetail) -> Unit,
    onCaseUpdated: (CaseItem) -> Unit,
    onCaseMessageSent: (String, CaseMessage) -> Unit,
    onShowToast: (StatusToastData) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val bottomContentInset = LocalStaffContentBottomInset.current
    val coroutineScope = rememberCoroutineScope()
    val mutationRunner = remember(coroutineScope) { StaffMutationRunner(coroutineScope) }
    val stableAttachments = remember(detail.attachments) { StableList(detail.attachments) }
    val stableMessages = remember(detail.messages) { StableList(detail.messages) }
    val detailListState = rememberLazyListState()
    val triageFormState = remember(caseItem.id) { StaffCaseTriageFormState(caseItem) }
    val assignState = remember(caseItem.id) { StaffCaseAssignState() }
    val chatState = remember(caseItem.id) { StaffCaseChatState() }

    LaunchedEffect(
        caseItem.status,
        caseItem.lane,
        caseItem.resolutionNote,
        caseItem.escalatedToSchool,
        caseItem.flaggedUnreliable,
    ) {
        triageFormState.syncFromServer(caseItem)
    }

    val completedRestorativeCount = remember(restorativeSteps) {
        StaffPortalHelpers.restorativeSteps.count { step -> step.id in restorativeSteps }
    }
    val modeOptions = listOf(
        StaffDetailMode.DETAILS to StaffDetailMode.DETAILS.label,
        StaffDetailMode.CHAT to "${StaffDetailMode.CHAT.label} (${detail.messages.size})",
    )
    val contentColumnModifier = Modifier
        .widthIn(max = detailContentMaxWidth)
        .fillMaxWidth()

    Column(modifier = modifier.fillMaxSize()) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.cardBackground),
            contentAlignment = Alignment.Center,
        ) {
            Column(
                modifier = contentColumnModifier
                    .padding(horizontal = AppLayout.compactHorizontal, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (!loadError.isNullOrBlank()) {
                    NoticeBanner(
                        message = loadError,
                        tint = colors.statusCritical,
                        iconRes = R.drawable.ic_keben_warning,
                        actionLabel = "Thử lại",
                        onAction = onReload,
                    )
                }

                SingleChoiceSegmentedButtonRow(
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics {
                            contentDescription = "Chế độ xem hồ sơ"
                        },
                ) {
                    modeOptions.forEachIndexed { index, (mode, label) ->
                        val isSelected = selectedMode == mode
                        SegmentedButton(
                            selected = isSelected,
                            onClick = { onSelectMode(mode) },
                            shape = SegmentedButtonDefaults.itemShape(
                                index = index,
                                count = modeOptions.size,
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

                if (selectedMode == StaffDetailMode.DETAILS) {
                    val jumpRowScroll = rememberScrollState()
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(jumpRowScroll),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        StaffJumpChip(
                            label = "Thông tin",
                            onClick = {
                                coroutineScope.launch {
                                    scrollSectionToIndex(detailListState, DETAIL_SECTION_INDEX_INFO, reduceMotion)
                                }
                            },
                        )
                        StaffJumpChip(
                            label = "Bằng chứng (${detail.attachments.size})",
                            onClick = {
                                coroutineScope.launch {
                                    scrollSectionToIndex(detailListState, DETAIL_SECTION_INDEX_EVIDENCE, reduceMotion)
                                }
                            },
                        )
                        StaffJumpChip(
                            label = "Xử lý",
                            onClick = {
                                coroutineScope.launch {
                                    scrollSectionToIndex(detailListState, DETAIL_SECTION_INDEX_TRIAGE, reduceMotion)
                                }
                            },
                        )
                        if (!isAdmin) {
                            StaffJumpChip(
                                label = "Phục hồi ($completedRestorativeCount/${StaffPortalHelpers.restorativeSteps.size})",
                                onClick = {
                                    coroutineScope.launch {
                                        scrollSectionToIndex(detailListState, DETAIL_SECTION_INDEX_RESTORATIVE, reduceMotion)
                                    }
                                },
                            )
                        }
                    }
                }
            }
        }

        HorizontalDivider(thickness = 1.dp, color = colors.cardStroke)

        when (selectedMode) {
            StaffDetailMode.DETAILS -> {
                LazyColumn(
                    state = detailListState,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .imePadding(),
                    contentPadding = PaddingValues(
                        start = AppLayout.compactHorizontal,
                        end = AppLayout.compactHorizontal,
                        top = 14.dp,
                        bottom = AppLayout.pageBottom + bottomContentInset,
                    ),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    item(key = "section_overview") {
                        AppCard(
                            modifier = contentColumnModifier,
                            padding = PaddingValues(AppLayout.compactCardPadding),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                StaffCaseLifecycleStepper(status = caseItem.status)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(detailSectionShape)
                                        .background(colors.pillTrackBackground)
                                        .padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_lock),
                                        contentDescription = null,
                                        tint = colors.textSecondary,
                                        modifier = Modifier.size(14.dp),
                                    )
                                    Text(
                                        text = "Lượt xem và thao tác trên hồ sơ này được ghi nhận nhật ký kiểm toán.",
                                        style = typography.caption,
                                        color = colors.textSecondary,
                                    )
                                }
                            }
                        }
                    }

                    item(key = "section_info") {
                        StaffCaseInfoSection(
                            session = session,
                            appState = appState,
                            isCounselor = isCounselor,
                            caseItem = caseItem,
                            nowMillisState = nowMillisState,
                            school = school,
                            assignState = assignState,
                            mutationRunner = mutationRunner,
                            onReload = onReload,
                            onCasePatched = { updatedItem ->
                                onUpdateDetail { latest -> latest.copy(caseItem = updatedItem) }
                                onCaseUpdated(updatedItem)
                            },
                            onShowToast = onShowToast,
                            modifier = contentColumnModifier,
                        )
                    }

                    item(key = "section_evidence") {
                        StaffCaseEvidenceSection(
                            caseCategory = caseItem.category,
                            attachments = stableAttachments,
                            onShowToast = onShowToast,
                            modifier = contentColumnModifier,
                        )
                    }

                    item(key = "section_triage") {
                        StaffCaseTriageSection(
                            appState = appState,
                            isCounselor = isCounselor,
                            isAdmin = isAdmin,
                            caseItem = caseItem,
                            school = school,
                            formState = triageFormState,
                            mutationRunner = mutationRunner,
                            onReload = onReload,
                            onCasePatched = { updatedItem ->
                                onUpdateDetail { latest -> latest.copy(caseItem = updatedItem) }
                                onCaseUpdated(updatedItem)
                            },
                            onShowToast = onShowToast,
                            modifier = contentColumnModifier,
                        )
                    }

                    if (!isAdmin) {
                        item(key = "section_restorative") {
                            StaffRestorativeChecklistSection(
                                caseId = caseItem.id,
                                checkedSteps = restorativeSteps,
                                onToggleStep = onToggleRestorativeStep,
                                modifier = contentColumnModifier,
                            )
                        }
                    }
                }
            }

            StaffDetailMode.CHAT -> {
                StaffCaseChatTab(
                    caseId = caseItem.id,
                    messages = stableMessages,
                    currentUserRole = session.role,
                    isCounselor = isCounselor,
                    isWritable = (isCounselor || isSchoolStaff) && caseItem.status != CaseStatus.CLOSED,
                    isAdmin = isAdmin,
                    isClosed = caseItem.status == CaseStatus.CLOSED,
                    appState = appState,
                    soundPlayer = soundPlayer,
                    isSoundMuted = isSoundMuted,
                    chatDraftsByCase = chatDraftsByCase,
                    chatState = chatState,
                    mutationRunner = mutationRunner,
                    onReload = onReload,
                    onMessageCreated = { created ->
                        onUpdateDetail { latest ->
                            if (latest.messages.any { item -> item.id == created.id }) {
                                latest
                            } else {
                                val updatedCase = if (created.createdAt.isNotBlank()) {
                                    latest.caseItem.copy(updatedAt = created.createdAt)
                                } else {
                                    latest.caseItem
                                }
                                latest.copy(
                                    caseItem = updatedCase,
                                    messages = latest.messages + created,
                                )
                            }
                        }
                        onCaseMessageSent(caseItem.id, created)
                    },
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun StaffCaseLifecycleStepper(
    status: CaseStatus,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val onCompletedGreen = if (isDark) colors.surfaceBackground else colors.onProminent
    val currentStep = status.progressStep
    val stageLabels = listOf(
        "Mới",
        "Tiếp nhận",
        if (status == CaseStatus.PENDING_VERIFICATION) "Chờ xác minh" else "Xử lý",
        "Đóng",
    )
    val stepperDescription = "Tiến độ xử lý: bước $currentStep trên 4, ${KeBenTheme.statusLabel(status.rawValue)}"

    Row(
        modifier = modifier
            .fillMaxWidth()
            .clearAndSetSemantics {
                contentDescription = stepperDescription
            },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        stageLabels.forEachIndexed { index, label ->
            val stepNumber = index + 1
            val isCompleted = stepNumber < currentStep || (status == CaseStatus.CLOSED && stepNumber == 4)
            val isCurrent = stepNumber == currentStep && status != CaseStatus.CLOSED
            val dotContainer = when {
                isCompleted -> colors.laneGreen
                isCurrent -> colors.prominentAccentFill
                else -> colors.pillTrackBackground
            }
            val dotContent = when {
                isCompleted -> onCompletedGreen
                isCurrent -> colors.onProminent
                else -> colors.textTertiary
            }

            Column(
                modifier = Modifier.weight(1f),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(24.dp)
                        .clip(CircleShape)
                        .background(dotContainer),
                    contentAlignment = Alignment.Center,
                ) {
                    if (isCompleted) {
                        Icon(
                            imageVector = Icons.Rounded.Check,
                            contentDescription = null,
                            tint = dotContent,
                            modifier = Modifier.size(14.dp),
                        )
                    } else {
                        Text(
                            text = stepNumber.toString(),
                            style = typography.caption2Bold.copy(fontFeatureSettings = "tnum"),
                            color = dotContent,
                            maxLines = 1,
                        )
                    }
                }
                Text(
                    text = label,
                    style = if (isCurrent || isCompleted) {
                        typography.caption2Semibold
                    } else {
                        typography.caption2
                    },
                    color = if (isCurrent) {
                        colors.accentText
                    } else if (isCompleted) {
                        colors.textPrimary
                    } else {
                        colors.textTertiary
                    },
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center,
                )
            }
            if (index < stageLabels.lastIndex) {
                Box(
                    modifier = Modifier
                        .padding(bottom = 18.dp)
                        .height(2.dp)
                        .weight(0.35f)
                        .background(
                            if (stepNumber < currentStep) colors.laneGreen else colors.cardStroke,
                        ),
                )
            }
        }
    }
}

@Composable
private fun StaffJumpChip(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        onClick = onClick,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics(mergeDescendants = true) {
                role = Role.Button
            },
        shape = detailChipShape,
        color = colors.pillTrackBackground,
        contentColor = colors.textPrimary,
        border = BorderStroke(1.dp, colors.cardStroke),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                color = colors.textPrimary,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun StaffDetailSlaBadge(
    caseItem: CaseItem,
    nowMillisState: State<Long>,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val sla = StaffPortalHelpers.computeSlaRemaining(caseItem, nowMillisState.value)
    val slaTint = staffSlaColor(sla.state, colors)

    Surface(
        shape = detailChipShape,
        color = slaTint.copy(alpha = 0.14f),
        border = BorderStroke(1.dp, slaTint.copy(alpha = 0.30f)),
        modifier = modifier,
    ) {
        Text(
            text = sla.label,
            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
            color = slaTint,
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StaffCaseInfoSection(
    session: AuthSession,
    appState: AppState,
    isCounselor: Boolean,
    caseItem: CaseItem,
    nowMillisState: State<Long>,
    school: School?,
    assignState: StaffCaseAssignState,
    mutationRunner: StaffMutationRunner,
    onReload: () -> Unit,
    onCasePatched: (CaseItem) -> Unit,
    onShowToast: (StatusToastData) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val view = LocalView.current

    val isClosed = caseItem.status == CaseStatus.CLOSED
    val isAssignedToSelf = !caseItem.assignedTo.isNullOrBlank() && caseItem.assignedTo == session.userId
    val isAssignedToOther = !caseItem.assignedTo.isNullOrBlank() && caseItem.assignedTo != session.userId
    val otherAssigneeLabel = caseItem.assignedToName?.trim()?.ifEmpty { null }
        ?: caseItem.assignedTo?.let { id -> "tư vấn viên ($id)" }.orEmpty()
    val assigneeDisplay = when {
        isAssignedToSelf -> "Bạn (${session.displayName})"
        isAssignedToOther -> otherAssigneeLabel
        else -> "Chưa ai nhận"
    }
    val schoolDisplay = school?.let { record -> StaffPortalHelpers.formatSchoolDisplay(record) }
        ?: caseItem.schoolId

    val isAssigning = assignState.isAssigning
    val assignError = assignState.assignError
    val assignReloadRecommended = assignState.assignReloadRecommended
    val showsTakeoverDialog = assignState.showsTakeoverDialog

    fun submitAssignment(nextAssignee: String, successToastMessage: String) {
        if (assignState.isAssigning || isClosed) {
            return
        }
        assignState.isAssigning = true
        assignState.assignError = null
        assignState.assignReloadRecommended = false
        mutationRunner.launch {
            try {
                val updated = appState.authorized { auth ->
                    appState.api.patchCounselorCase(
                        auth = auth,
                        caseId = caseItem.id,
                        patch = CounselorCasePatch(assignedTo = nextAssignee),
                    )
                }
                onCasePatched(updated)
                AppHaptics.success(view)
                onShowToast(
                    StatusToastData(
                        message = successToastMessage,
                        tone = StatusToastTone.SUCCESS,
                    ),
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                assignState.assignReloadRecommended = staffIsReloadRecommendedError(error)
                assignState.assignError = error.message
                AppHaptics.error(view)
            } catch (error: IOException) {
                assignState.assignError = appState.networkErrorMessage(error)
                AppHaptics.error(view)
            } catch (_: Exception) {
                assignState.assignError = "Không cập nhật được người phụ trách."
                AppHaptics.error(view)
            } finally {
                assignState.isAssigning = false
            }
        }
    }

    AppCard(modifier = modifier) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = "Thông tin sự việc",
                    style = typography.title3,
                    color = colors.textPrimary,
                    modifier = Modifier
                        .align(Alignment.CenterVertically)
                        .semantics { heading() },
                )
                StaffDetailSlaBadge(
                    caseItem = caseItem,
                    nowMillisState = nowMillisState,
                    modifier = Modifier.align(Alignment.CenterVertically),
                )
            }

            if (isCounselor && !isClosed) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = detailSectionShape,
                    color = colors.surfaceBackground,
                    border = BorderStroke(1.dp, colors.cardStroke),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = "Người phụ trách",
                                    style = typography.caption,
                                    color = colors.textTertiary,
                                )
                                Text(
                                    text = assigneeDisplay,
                                    style = typography.detailBold,
                                    color = colors.textPrimary,
                                )
                            }
                            if (isAssignedToSelf) {
                                StaffMetaTag(label = "Đang phụ trách", tint = colors.accentText)
                            }
                        }

                        if (!assignError.isNullOrBlank()) {
                            NoticeBanner(
                                message = assignError.orEmpty(),
                                tint = colors.statusCritical,
                                iconRes = R.drawable.ic_keben_warning,
                                actionLabel = if (assignReloadRecommended) "Tải lại" else null,
                                onAction = if (assignReloadRecommended) onReload else null,
                            )
                        }

                        when {
                            caseItem.assignedTo.isNullOrBlank() -> {
                                ProminentCapsuleButton(
                                    text = "Nhận xử lý",
                                    onClick = {
                                        submitAssignment(
                                            nextAssignee = session.userId,
                                            successToastMessage = "Đã nhận xử lý vụ việc.",
                                        )
                                    },
                                    loading = isAssigning,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }

                            isAssignedToSelf -> {
                                SecondaryCapsuleButton(
                                    text = if (isAssigning) "Đang bỏ nhận…" else "Bỏ nhận",
                                    onClick = {
                                        submitAssignment(
                                            nextAssignee = "",
                                            successToastMessage = "Đã bỏ nhận phụ trách.",
                                        )
                                    },
                                    enabled = !isAssigning,
                                    tint = colors.statusWarning,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }

                            else -> {
                                SecondaryCapsuleButton(
                                    text = if (isAssigning) {
                                        "Đang tiếp quản…"
                                    } else {
                                        "Nhận lại từ $otherAssigneeLabel"
                                    },
                                    onClick = { assignState.showsTakeoverDialog = true },
                                    enabled = !isAssigning,
                                    modifier = Modifier.fillMaxWidth(),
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
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    StaffRiskFlagTile(
                        label = "Nguy hiểm ngay",
                        value = if (caseItem.imminentDanger) "Có" else "Không",
                        highlightTint = if (caseItem.imminentDanger) colors.laneRed else null,
                        modifier = Modifier.weight(1f),
                    )
                    StaffRiskFlagTile(
                        label = "Xảy ra nhiều lần",
                        value = if (caseItem.repeated) "Có" else "Không",
                        highlightTint = if (caseItem.repeated) colors.laneOrange else null,
                        modifier = Modifier.weight(1f),
                    )
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    StaffRiskFlagTile(
                        label = "Mất ngủ / sợ đi học",
                        value = if (caseItem.sleepOrSchoolFear) "Có" else "Không",
                        highlightTint = if (caseItem.sleepOrSchoolFear) colors.laneOrange else null,
                        modifier = Modifier.weight(1f),
                    )
                    StaffRiskFlagTile(
                        label = "Người gửi",
                        value = if (caseItem.isWitness) "Báo giúp bạn" else "Người gặp sự việc",
                        highlightTint = if (caseItem.isWitness) colors.statusInfo else null,
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            val caseFacts = remember(caseItem, schoolDisplay, assigneeDisplay) {
                StableList(
                    listOf(
                        LabeledValue("Mã ẩn danh", caseItem.reporterAnonCode),
                        LabeledValue("Trường", schoolDisplay),
                        LabeledValue(
                            "Loại sự việc",
                            StaffPortalHelpers.staffCategoryLabel(caseItem.category.rawValue),
                        ),
                        LabeledValue(
                            "Địa điểm",
                            caseItem.incidentLocation?.trim()?.ifEmpty { null } ?: "Chưa ghi địa điểm",
                        ),
                        LabeledValue("Thời gian xảy ra", formatStaffOccurredAt(caseItem.occurredAt)),
                        LabeledValue("Ngày tạo", CaseTextFormat.shortTimestamp(caseItem.createdAt)),
                        LabeledValue(
                            "Hạn phản hồi",
                            caseItem.slaDueAt?.trim()?.takeIf { raw -> raw.isNotEmpty() }
                                ?.let { due -> CaseTextFormat.shortTimestamp(due) }
                                ?: "Chỉ lưu hồ sơ",
                        ),
                        LabeledValue("Phụ trách", assigneeDisplay),
                    ),
                )
            }
            StaffFactPairGrid(facts = caseFacts)

            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = detailSectionShape,
                color = colors.surfaceBackground,
                border = BorderStroke(1.dp, colors.cardStroke),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = "Nội dung báo cáo",
                        style = typography.captionSemibold,
                        color = colors.textTertiary,
                    )
                    SelectionContainer {
                        Text(
                            text = caseItem.description?.trim()?.ifEmpty { null } ?: "Không có mô tả thêm.",
                            style = typography.subheadline,
                            color = colors.textPrimary,
                        )
                    }
                }
            }

            val existingResolution = caseItem.resolutionNote?.trim().orEmpty()
            if (existingResolution.isNotEmpty()) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = detailSectionShape,
                    color = colors.laneGreen.copy(alpha = 0.08f),
                    border = BorderStroke(1.dp, colors.laneGreen.copy(alpha = 0.28f)),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        val headerText = if (!caseItem.closedAt.isNullOrBlank()) {
                            "Kết quả xử lý · Đóng lúc ${CaseTextFormat.shortTimestamp(caseItem.closedAt)}"
                        } else {
                            "Kết quả xử lý"
                        }
                        Text(
                            text = headerText,
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.laneGreen,
                        )
                        SelectionContainer {
                            Text(
                                text = existingResolution,
                                style = typography.subheadline,
                                color = colors.textPrimary,
                            )
                        }
                    }
                }
            }
        }
    }

    if (showsTakeoverDialog) {
        AlertDialog(
            onDismissRequest = { assignState.showsTakeoverDialog = false },
            shape = detailDialogShape,
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Xác nhận tiếp quản hồ sơ?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Vụ việc đang do $otherAssigneeLabel phụ trách. Bạn có chắc muốn nhận lại quyền xử lý hồ sơ này không?",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        assignState.showsTakeoverDialog = false
                        submitAssignment(
                            nextAssignee = session.userId,
                            successToastMessage = "Đã tiếp quản xử lý vụ việc.",
                        )
                    },
                ) {
                    Text(
                        text = "Xác nhận tiếp quản",
                        style = typography.action,
                        color = colors.accentText,
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { assignState.showsTakeoverDialog = false }) {
                    Text(
                        text = "Hủy",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }
}

@Composable
private fun StaffRiskFlagTile(
    label: String,
    value: String,
    highlightTint: Color?,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val backgroundColor = highlightTint?.copy(alpha = 0.12f) ?: colors.surfaceBackground
    val borderColor = highlightTint?.copy(alpha = 0.34f) ?: colors.cardStroke

    Surface(
        modifier = modifier.semantics(mergeDescendants = true) {},
        shape = detailSectionShape,
        color = backgroundColor,
        border = BorderStroke(1.dp, borderColor),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = label,
                style = typography.caption,
                color = colors.textSecondary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = value,
                style = typography.detailBold,
                color = highlightTint ?: colors.textPrimary,
            )
        }
    }
}

@Composable
private fun StaffFactPairGrid(
    facts: StableList<LabeledValue>,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        for (pairIndex in facts.indices step 2) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                val left = facts[pairIndex]
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = left.label,
                        style = typography.caption,
                        color = colors.textTertiary,
                    )
                    Text(
                        text = left.value,
                        style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                        color = colors.textPrimary,
                    )
                }
                if (pairIndex + 1 < facts.size) {
                    val right = facts[pairIndex + 1]
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = right.label,
                            style = typography.caption,
                            color = colors.textTertiary,
                        )
                        Text(
                            text = right.value,
                            style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun StaffCaseEvidenceSection(
    caseCategory: CaseCategory,
    attachments: StableList<CaseAttachment>,
    onShowToast: (StatusToastData) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val view = LocalView.current
    val fontScale = LocalDensity.current.fontScale

    AppCard(modifier = modifier) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = "Bằng chứng",
                    style = typography.title3,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics { heading() },
                )
                Text(
                    text = "${attachments.size} tệp",
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }

            if (attachments.isEmpty()) {
                Text(
                    text = "Chưa có bằng chứng đính kèm.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            } else {
                for (attachment in attachments) {
                    val hasEmptyPath = attachment.filePath.isNullOrBlank()
                    val normalizedNote = attachment.metadataNote?.trim()?.lowercase(Locale.ROOT).orEmpty()
                    val hasSensitiveMarker = normalizedNote == SENSITIVE_SENTINEL_NOTE ||
                        normalizedNote.contains("under-18 sensitive media") ||
                        normalizedNote.contains("tệp nhạy cảm dưới 18 tuổi")
                    val isSensitiveBlocked = attachment.isSensitiveUnder18 || (
                        attachment.sensitiveUnder18 != false &&
                            hasEmptyPath &&
                            (caseCategory == CaseCategory.SENSITIVE_MEDIA || hasSensitiveMarker)
                        )
                    val mimeLabel = attachment.mimeType?.trim()?.ifEmpty { null } ?: "Tệp đính kèm"

                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = detailSectionShape,
                        color = colors.surfaceBackground,
                        border = BorderStroke(1.dp, colors.cardStroke),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Text(
                                    text = mimeLabel,
                                    style = typography.detailSemibold,
                                    color = colors.textPrimary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Text(
                                    text = CaseTextFormat.shortTimestamp(attachment.createdAt),
                                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                                    color = colors.textTertiary,
                                )
                            }

                            if (isSensitiveBlocked) {
                                NoticeBanner(
                                    message = "Nội dung nhạy cảm dưới 18 tuổi — không lưu tệp gốc. Chỉ lưu mã SHA-256 và mô tả để xác minh.",
                                    tint = colors.statusWarning,
                                    iconRes = R.drawable.ic_keben_warning,
                                )
                            } else if (hasEmptyPath) {
                                Text(
                                    text = "Chỉ lưu mã SHA-256 và ghi chú (không có tệp gốc).",
                                    style = typography.caption,
                                    color = colors.textSecondary,
                                )
                            } else {
                                Text(
                                    text = "Tệp đã lưu an toàn: ${extractStaffAttachmentFilename(attachment.filePath)}",
                                    style = typography.captionMedium,
                                    color = colors.textSecondary,
                                )
                            }

                            BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                                val stackShaRow = maxWidth < detailStackBreakpointWidth ||
                                    fontScale >= DETAIL_STACK_FONT_SCALE
                                val onCopySha = {
                                    PrivateClipboard.copy(
                                        context = context,
                                        text = attachment.sha256Hash,
                                    )
                                    AppHaptics.success(view)
                                    onShowToast(
                                        StatusToastData(
                                            message = "Đã sao chép mã SHA-256 vào bộ nhớ tạm.",
                                            tone = StatusToastTone.SUCCESS,
                                        ),
                                    )
                                }
                                if (stackShaRow) {
                                    Column(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Column {
                                            Text(
                                                text = "SHA-256",
                                                style = typography.caption2,
                                                color = colors.textTertiary,
                                            )
                                            SelectionContainer {
                                                Text(
                                                    text = EvidenceVaultStore.shortSha256(attachment.sha256Hash),
                                                    style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                                                    color = colors.textPrimary,
                                                )
                                            }
                                        }
                                        SecondaryCapsuleButton(
                                            text = "Sao chép SHA-256",
                                            onClick = onCopySha,
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_copy),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(15.dp),
                                                )
                                            },
                                        )
                                    }
                                } else {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(
                                                text = "SHA-256",
                                                style = typography.caption2,
                                                color = colors.textTertiary,
                                            )
                                            SelectionContainer {
                                                Text(
                                                    text = EvidenceVaultStore.shortSha256(attachment.sha256Hash),
                                                    style = typography.detailMedium.copy(fontFeatureSettings = "tnum"),
                                                    color = colors.textPrimary,
                                                )
                                            }
                                        }
                                        SecondaryCapsuleButton(
                                            text = "Sao chép SHA-256",
                                            onClick = onCopySha,
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_copy),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(15.dp),
                                                )
                                            },
                                        )
                                    }
                                }
                            }

                            val rawNote = attachment.metadataNote?.trim().orEmpty()
                            if (rawNote.isNotEmpty() && normalizedNote != SENSITIVE_SENTINEL_NOTE) {
                                Text(
                                    text = rawNote,
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StaffCaseTriageSection(
    appState: AppState,
    isCounselor: Boolean,
    isAdmin: Boolean,
    caseItem: CaseItem,
    school: School?,
    formState: StaffCaseTriageFormState,
    mutationRunner: StaffMutationRunner,
    onReload: () -> Unit,
    onCasePatched: (CaseItem) -> Unit,
    onShowToast: (StatusToastData) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val view = LocalView.current
    val fontScale = LocalDensity.current.fontScale

    if (!isCounselor) {
        AppCard(modifier = modifier) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = "Tình trạng xử lý",
                    style = typography.title3,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics { heading() },
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    StaffLanePill(
                        lane = caseItem.lane,
                        slaHintOverride = resolveSchoolLaneSlaHint(caseItem.lane, school),
                    )
                    StaffStatusPill(status = caseItem.status)
                }
                if (caseItem.escalatedToSchool || caseItem.flaggedUnreliable) {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (caseItem.escalatedToSchool) {
                            StaffMetaTag(label = "Đã chuyển về trường", tint = colors.laneOrange)
                        }
                        if (caseItem.flaggedUnreliable) {
                            StaffMetaTag(label = "Cần xác minh thêm", tint = colors.laneYellow)
                        }
                    }
                }
                Text(
                    text = if (isAdmin) {
                        "Tài khoản quản trị chỉ xem tiến độ xử lý, không chỉnh sửa trạng thái hồ sơ."
                    } else {
                        "Đầu mối nhà trường theo dõi tiến độ xử lý và phối hợp nhắn tin ẩn danh cùng học sinh."
                    },
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }
        }
        return
    }

    val isClosed = caseItem.status == CaseStatus.CLOSED
    val allowedNextStatuses = remember(caseItem.status) {
        StaffPortalHelpers.allowedCaseTransitions(caseItem.status)
    }

    val draftStatus = formState.draftStatus
    val draftLane = formState.draftLane
    val draftLaneReason = formState.draftLaneReason
    val draftResolutionNote = formState.draftResolutionNote
    val draftEscalated = formState.draftEscalated
    val draftFlaggedUnreliable = formState.draftFlaggedUnreliable

    var statusMenuExpanded by remember(caseItem.id) { mutableStateOf(false) }
    val submitAttempted = formState.submitAttempted
    val isSaving = formState.isSaving
    val saveError = formState.saveError
    val saveReloadRecommended = formState.saveReloadRecommended
    val showsHighImpactConfirmDialog = formState.showsHighImpactConfirmDialog

    val statusChanged = draftStatus != caseItem.status
    val laneChanged = draftLane != caseItem.lane
    val trimmedLaneReason = draftLaneReason.trim()
    val laneReasonScalars = CaseTextFormat.unicodeScalarCount(trimmedLaneReason)
    val trimmedResolution = draftResolutionNote.trim()
    val resolutionScalars = CaseTextFormat.unicodeScalarCount(trimmedResolution)
    val resolutionChanged = trimmedResolution != caseItem.resolutionNote.orEmpty().trim()
    val escalatedChanged = draftEscalated != caseItem.escalatedToSchool
    val flaggedChanged = draftFlaggedUnreliable != caseItem.flaggedUnreliable

    val needsLaneReason = !isClosed && laneChanged && trimmedLaneReason.isEmpty()
    val laneReasonTooLong = !isClosed && laneChanged && laneReasonScalars > MAX_LANE_REASON_SCALARS
    val needsResolutionNote = !isClosed && draftStatus == CaseStatus.CLOSED && trimmedResolution.isEmpty()
    val resolutionTooLong = !isClosed && resolutionScalars > MAX_RESOLUTION_NOTE_SCALARS
    val hasPatchChanges = statusChanged ||
        laneChanged ||
        resolutionChanged ||
        escalatedChanged ||
        flaggedChanged

    val isClosingCase = !isClosed && draftStatus == CaseStatus.CLOSED
    val isDowngradingFromRed = !isClosed && caseItem.lane == CaseLane.RED && draftLane != CaseLane.RED
    val highImpactNotes = buildList {
        if (isClosingCase) {
            add("Đóng vụ việc sẽ khóa khung nhắn tin với học sinh.")
        }
        if (!isClosed && escalatedChanged) {
            if (draftEscalated) {
                add("Chuyển về trường giúp đầu mối nhà trường xem và phối hợp xử lý (vẫn giữ ẩn danh học sinh).")
            } else {
                add("Thu hồi quyền xem hồ sơ của đầu mối nhà trường.")
            }
        }
        if (isDowngradingFromRed) {
            add("Hạ mức ưu tiên từ Làn Đỏ xuống ${staffLaneTitle(draftLane)}.")
        }
    }
    val requiresHighImpactConfirm = highImpactNotes.isNotEmpty()

    fun resetDrafts() {
        formState.resetToServer(caseItem)
    }

    fun executeTriagePatch() {
        if (isClosed || formState.isSaving) {
            return
        }
        val patch = CounselorCasePatch(
            status = if (statusChanged) formState.draftStatus else null,
            lane = if (laneChanged) formState.draftLane else null,
            laneReason = if (laneChanged) trimmedLaneReason else null,
            resolutionNote = if (resolutionChanged || formState.draftStatus == CaseStatus.CLOSED) trimmedResolution else null,
            escalatedToSchool = if (escalatedChanged) formState.draftEscalated else null,
            flaggedUnreliable = if (flaggedChanged) formState.draftFlaggedUnreliable else null,
        )
        formState.isSaving = true
        formState.saveError = null
        formState.saveReloadRecommended = false
        mutationRunner.launch {
            try {
                val updated = appState.authorized { auth ->
                    appState.api.patchCounselorCase(
                        auth = auth,
                        caseId = caseItem.id,
                        patch = patch,
                    )
                }
                onCasePatched(updated)
                formState.resetToServer(updated)
                AppHaptics.success(view)
                onShowToast(
                    StatusToastData(
                        message = "Đã lưu cập nhật xử lý.",
                        tone = StatusToastTone.SUCCESS,
                    ),
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                formState.saveReloadRecommended = staffIsReloadRecommendedError(error)
                formState.saveError = error.message
                AppHaptics.error(view)
            } catch (error: IOException) {
                formState.saveError = appState.networkErrorMessage(error)
                AppHaptics.error(view)
            } catch (_: Exception) {
                formState.saveError = "Không cập nhật được vụ việc."
                AppHaptics.error(view)
            } finally {
                formState.isSaving = false
            }
        }
    }

    fun validateAndSubmit() {
        formState.submitAttempted = true
        formState.saveError = null
        formState.saveReloadRecommended = false
        when {
            needsLaneReason -> {
                formState.saveError = "Nhập lý do khi đổi mức ưu tiên."
                AppHaptics.error(view)
                return
            }
            laneReasonTooLong -> {
                formState.saveError = "Lý do đổi mức ưu tiên tối đa 1.000 ký tự."
                AppHaptics.error(view)
                return
            }
            needsResolutionNote -> {
                formState.saveError = "Nhập kết quả xử lý trước khi đóng vụ việc."
                AppHaptics.error(view)
                return
            }
            resolutionTooLong -> {
                formState.saveError = "Kết quả xử lý tối đa 4.000 ký tự."
                AppHaptics.error(view)
                return
            }
            !hasPatchChanges -> return
            requiresHighImpactConfirm -> {
                formState.showsHighImpactConfirmDialog = true
            }
            else -> executeTriagePatch()
        }
    }

    AppCard(modifier = modifier) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Text(
                text = "Xử lý vụ việc",
                style = typography.title3,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )

            Text(
                text = "Không phạt học sinh nếu chọn nhầm mức độ ưu tiên.",
                style = typography.caption,
                color = colors.textSecondary,
            )

            if (!saveError.isNullOrBlank()) {
                NoticeBanner(
                    message = saveError.orEmpty(),
                    tint = colors.statusCritical,
                    iconRes = R.drawable.ic_keben_warning,
                    actionLabel = if (saveReloadRecommended) "Tải lại" else null,
                    onAction = if (saveReloadRecommended) onReload else null,
                )
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = "Trạng thái",
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
                Box(modifier = Modifier.fillMaxWidth()) {
                    val statusLabel = if (draftStatus == caseItem.status) {
                        "${KeBenTheme.statusLabel(draftStatus.rawValue)} (Hiện tại)"
                    } else {
                        KeBenTheme.statusLabel(draftStatus.rawValue)
                    }
                    Surface(
                        onClick = { statusMenuExpanded = true },
                        enabled = !isClosed && !isSaving,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .semantics(mergeDescendants = true) {
                                role = Role.DropdownList
                                contentDescription = "Chọn trạng thái: $statusLabel"
                            },
                        shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                        color = colors.inputBackground,
                        border = BorderStroke(1.dp, colors.inputStroke),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 14.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                text = statusLabel,
                                style = typography.body,
                                color = if (isClosed) colors.textTertiary else colors.textPrimary,
                            )
                            Icon(
                                imageVector = Icons.Rounded.KeyboardArrowDown,
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }

                    DropdownMenu(
                        expanded = statusMenuExpanded,
                        onDismissRequest = { statusMenuExpanded = false },
                        containerColor = colors.cardBackground,
                    ) {
                        val selectableStatuses = listOf(caseItem.status) + allowedNextStatuses
                        for (candidate in selectableStatuses) {
                            val isCurrentOption = candidate == caseItem.status
                            val optionLabel = if (isCurrentOption) {
                                "${KeBenTheme.statusLabel(candidate.rawValue)} (Hiện tại)"
                            } else {
                                KeBenTheme.statusLabel(candidate.rawValue)
                            }
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = optionLabel,
                                        style = if (candidate == draftStatus) {
                                            typography.detailSemibold
                                        } else {
                                            typography.detail
                                        },
                                        color = if (candidate == draftStatus) {
                                            colors.accentText
                                        } else {
                                            colors.textPrimary
                                        },
                                    )
                                },
                                onClick = {
                                    statusMenuExpanded = false
                                    formState.draftStatus = candidate
                                    formState.saveError = null
                                },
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
                    text = "Mức ưu tiên (Làn)",
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    for (lane in detailLaneOptions) {
                        val isSelectedLane = draftLane == lane
                        val laneTint = KeBenTheme.laneColor(lane.rawValue, colors)
                        val slaHint = resolveSchoolLaneSlaHint(lane, school)
                        val chipText = if (lane == caseItem.lane) {
                            "${staffLaneTitle(lane)} (Hiện tại)"
                        } else if (slaHint != null) {
                            "${staffLaneTitle(lane)} · $slaHint"
                        } else {
                            staffLaneTitle(lane)
                        }
                        Surface(
                            onClick = {
                                formState.draftLane = lane
                                if (lane == caseItem.lane) {
                                    formState.draftLaneReason = ""
                                }
                                formState.saveError = null
                                AppHaptics.selection(view)
                            },
                            enabled = !isClosed && !isSaving,
                            modifier = Modifier
                                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                .semantics(mergeDescendants = true) {
                                    role = Role.RadioButton
                                    selected = isSelectedLane
                                },
                            shape = detailChipShape,
                            color = if (isSelectedLane) {
                                laneTint.copy(alpha = 0.16f)
                            } else {
                                colors.surfaceBackground
                            },
                            border = BorderStroke(
                                width = if (isSelectedLane) 1.5.dp else 1.dp,
                                color = if (isSelectedLane) laneTint else colors.inputStroke,
                            ),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(8.dp)
                                        .clip(CircleShape)
                                        .background(laneTint),
                                )
                                Text(
                                    text = chipText,
                                    style = typography.captionSemibold,
                                    color = if (isSelectedLane) laneTint else colors.textPrimary,
                                )
                            }
                        }
                    }
                }
            }

            if (laneChanged && !isClosed) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = "Lý do đổi mức ưu tiên *",
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                    )
                    AppInputField(
                        value = draftLaneReason,
                        onValueChange = { next ->
                            formState.draftLaneReason = next
                            formState.saveError = null
                        },
                        placeholder = "Nhập lý do điều chỉnh mức ưu tiên…",
                        singleLine = false,
                        minLines = 2,
                        maxLines = 4,
                        enabled = !isSaving,
                        isError = (submitAttempted && needsLaneReason) || laneReasonTooLong,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        val helperText = when {
                            laneReasonTooLong -> "Lý do tối đa 1.000 ký tự."
                            submitAttempted && needsLaneReason -> "Bắt buộc nhập lý do khi đổi làn."
                            else -> "Ghi rõ căn cứ chuyên môn để lưu nhật ký."
                        }
                        Text(
                            text = helperText,
                            style = typography.caption,
                            color = if ((submitAttempted && needsLaneReason) || laneReasonTooLong) {
                                colors.statusCritical
                            } else {
                                colors.textTertiary
                            },
                            modifier = Modifier.weight(1f),
                        )
                        if (laneReasonScalars >= LANE_REASON_COUNTER_THRESHOLD) {
                            Text(
                                text = "$laneReasonScalars/$MAX_LANE_REASON_SCALARS",
                                style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                                color = if (laneReasonTooLong) colors.statusCritical else colors.textSecondary,
                            )
                        }
                    }
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = if (draftStatus == CaseStatus.CLOSED && !isClosed) {
                        "Kết quả xử lý * (Bắt buộc khi đóng)"
                    } else {
                        "Kết quả xử lý"
                    },
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
                AppInputField(
                    value = draftResolutionNote,
                    onValueChange = { next ->
                        formState.draftResolutionNote = next
                        formState.saveError = null
                    },
                    placeholder = "Tóm tắt biện pháp hỗ trợ và kết quả…",
                    singleLine = false,
                    minLines = 3,
                    maxLines = 6,
                    enabled = !isClosed && !isSaving,
                    isError = (submitAttempted && needsResolutionNote) || resolutionTooLong,
                    modifier = Modifier.fillMaxWidth(),
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    val resolutionHint = when {
                        resolutionTooLong -> "Kết quả xử lý tối đa 4.000 ký tự."
                        submitAttempted && needsResolutionNote -> "Cần nhập kết quả xử lý trước khi đóng vụ việc."
                        else -> ""
                    }
                    if (resolutionHint.isNotEmpty()) {
                        Text(
                            text = resolutionHint,
                            style = typography.caption,
                            color = colors.statusCritical,
                            modifier = Modifier.weight(1f),
                        )
                    } else {
                        Box(modifier = Modifier.weight(1f))
                    }
                    if (resolutionScalars >= RESOLUTION_COUNTER_THRESHOLD) {
                        Text(
                            text = "$resolutionScalars/$MAX_RESOLUTION_NOTE_SCALARS",
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = if (resolutionTooLong) colors.statusCritical else colors.textSecondary,
                        )
                    }
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                StaffTriageSwitchRow(
                    title = "Chuyển về trường cùng xử lý",
                    checked = draftEscalated,
                    enabled = !isClosed && !isSaving,
                    onCheckedChange = { checked ->
                        formState.draftEscalated = checked
                        formState.saveError = null
                    },
                )
                StaffTriageSwitchRow(
                    title = "Cần xác minh thêm",
                    checked = draftFlaggedUnreliable,
                    enabled = !isClosed && !isSaving,
                    onCheckedChange = { checked ->
                        formState.draftFlaggedUnreliable = checked
                        formState.saveError = null
                    },
                )
            }

            if (highImpactNotes.isNotEmpty()) {
                NoticeBanner(
                    title = "Thay đổi có tác động lớn",
                    message = highImpactNotes.joinToString("\n• ", prefix = "• "),
                    tint = colors.statusWarning,
                    iconRes = R.drawable.ic_keben_warning,
                )
            }

            if (isClosed) {
                Text(
                    text = "Hồ sơ đã đóng và không thể cập nhật thêm trạng thái.",
                    style = typography.caption,
                    color = colors.textTertiary,
                )
            } else {
                BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                    val stackButtons = hasPatchChanges && (
                        maxWidth < detailStackBreakpointWidth || fontScale >= DETAIL_STACK_FONT_SCALE
                        )
                    if (stackButtons) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            ProminentCapsuleButton(
                                text = if (isSaving) "Đang lưu…" else "Lưu cập nhật",
                                onClick = ::validateAndSubmit,
                                enabled = hasPatchChanges && !isSaving,
                                loading = isSaving,
                                isDestructive = isClosingCase || isDowngradingFromRed,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            SecondaryCapsuleButton(
                                text = "Hủy thay đổi",
                                onClick = ::resetDrafts,
                                enabled = !isSaving,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    } else {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            if (hasPatchChanges) {
                                SecondaryCapsuleButton(
                                    text = "Hủy thay đổi",
                                    onClick = ::resetDrafts,
                                    enabled = !isSaving,
                                    modifier = Modifier.weight(1f),
                                )
                            }
                            ProminentCapsuleButton(
                                text = if (isSaving) "Đang lưu…" else "Lưu cập nhật",
                                onClick = ::validateAndSubmit,
                                enabled = hasPatchChanges && !isSaving,
                                loading = isSaving,
                                isDestructive = isClosingCase || isDowngradingFromRed,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    }

    if (showsHighImpactConfirmDialog) {
        AlertDialog(
            onDismissRequest = { formState.showsHighImpactConfirmDialog = false },
            shape = detailDialogShape,
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Xác nhận lưu thay đổi quan trọng?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (note in highImpactNotes) {
                        Text(
                            text = "• $note",
                            style = typography.subheadline,
                            color = colors.textSecondary,
                        )
                    }
                }
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        formState.showsHighImpactConfirmDialog = false
                        executeTriagePatch()
                    },
                ) {
                    Text(
                        text = "Xác nhận lưu",
                        style = typography.action,
                        color = if (isClosingCase || isDowngradingFromRed) {
                            colors.statusCritical
                        } else {
                            colors.accentText
                        },
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { formState.showsHighImpactConfirmDialog = false }) {
                    Text(
                        text = "Kiểm tra lại",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }
}

@Composable
private fun StaffTriageSwitchRow(
    title: String,
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .clip(detailSectionShape)
            .toggleable(
                value = checked,
                enabled = enabled,
                role = Role.Switch,
                onValueChange = onCheckedChange,
            )
            .padding(horizontal = 4.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = title,
            style = typography.subheadline,
            color = if (enabled) colors.textPrimary else colors.textTertiary,
            modifier = Modifier
                .weight(1f)
                .padding(end = 12.dp),
        )
        Switch(
            checked = checked,
            onCheckedChange = null,
            enabled = enabled,
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.onProminent,
                checkedTrackColor = colors.prominentAccentFill,
                uncheckedThumbColor = colors.textSecondary,
                uncheckedTrackColor = colors.pillTrackBackground,
            ),
        )
    }
}

@Composable
private fun StaffRestorativeChecklistSection(
    caseId: String,
    checkedSteps: StableSet<String>,
    onToggleStep: (String, String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val reduceMotion = LocalReduceMotion.current
    val view = LocalView.current
    val checkmarkTint = if (isDark) colors.surfaceBackground else colors.onProminent
    val steps = StaffPortalHelpers.restorativeSteps
    val completedCount = steps.count { step -> step.id in checkedSteps }
    val targetFraction = if (steps.isEmpty()) 0f else completedCount.toFloat() / steps.size.toFloat()
    val animatedFractionState = animateFloatAsState(
        targetValue = targetFraction,
        animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
        label = "restorativeProgress",
    )

    AppCard(modifier = modifier) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = "4 bước hỗ trợ phục hồi",
                    style = typography.title3,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics { heading() },
                )
                Text(
                    text = "$completedCount/${steps.size} bước",
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.accentText,
                )
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(6.dp)
                    .clip(CircleShape)
                    .background(colors.pillTrackBackground),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .fillMaxHeight()
                        .graphicsLayer {
                            scaleX = animatedFractionState.value.coerceIn(0f, 1f)
                            transformOrigin = TransformOrigin(0f, 0.5f)
                        }
                        .background(colors.laneGreen, CircleShape),
                )
            }

            Text(
                text = "Gợi ý hỗ trợ phục hồi, không dùng để kỷ luật. Tiến độ được lưu cục bộ trên thiết bị này.",
                style = typography.caption,
                color = colors.textSecondary,
            )

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                for (step in steps) {
                    val isChecked = step.id in checkedSteps
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(detailSectionShape)
                            .toggleable(
                                value = isChecked,
                                role = Role.Checkbox,
                                onValueChange = {
                                    AppHaptics.selection(view)
                                    onToggleStep(caseId, step.id)
                                },
                            )
                            .semantics {
                                stateDescription = if (isChecked) "Đã hoàn thành" else "Chưa hoàn thành"
                            },
                        shape = detailSectionShape,
                        color = if (isChecked) {
                            colors.laneGreen.copy(alpha = 0.10f)
                        } else {
                            colors.surfaceBackground
                        },
                        border = BorderStroke(
                            width = 1.dp,
                            color = if (isChecked) {
                                colors.laneGreen.copy(alpha = 0.34f)
                            } else {
                                colors.cardStroke
                            },
                        ),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.Top,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Checkbox(
                                checked = isChecked,
                                onCheckedChange = null,
                                colors = CheckboxDefaults.colors(
                                    checkedColor = colors.laneGreen,
                                    checkmarkColor = checkmarkTint,
                                    uncheckedColor = colors.textSecondary,
                                ),
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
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
                }
            }
        }
    }
}

@Composable
private fun StaffCaseChatTab(
    caseId: String,
    messages: StableList<CaseMessage>,
    currentUserRole: String,
    isCounselor: Boolean,
    isWritable: Boolean,
    isAdmin: Boolean,
    isClosed: Boolean,
    appState: AppState,
    soundPlayer: NotificationSoundPlayer,
    isSoundMuted: Boolean,
    chatDraftsByCase: StableStringDraftStore,
    chatState: StaffCaseChatState,
    mutationRunner: StaffMutationRunner,
    onReload: () -> Unit,
    onMessageCreated: (CaseMessage) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val view = LocalView.current
    val listState = rememberLazyListState()

    var draftText by remember(caseId) { mutableStateOf(chatDraftsByCase[caseId].orEmpty()) }
    val isSending = chatState.isSending
    val chatError = chatState.chatError
    val chatReloadRecommended = chatState.chatReloadRecommended

    LaunchedEffect(caseId, messages.size) {
        if (messages.isNotEmpty()) {
            val targetIndex = messages.lastIndex
            if (reduceMotion) {
                listState.scrollToItem(targetIndex)
            } else {
                listState.animateScrollToItem(targetIndex)
            }
        }
    }

    fun updateDraft(nextValue: String) {
        draftText = nextValue
        if (nextValue.isBlank()) {
            chatDraftsByCase.remove(caseId)
        } else {
            chatDraftsByCase[caseId] = nextValue
        }
    }

    fun submitMessage() {
        if (!isWritable || chatState.isSending) {
            return
        }
        val trimmed = draftText.trim()
        if (trimmed.isEmpty()) {
            chatState.chatError = "Nhập nội dung tin nhắn."
            chatState.chatReloadRecommended = false
            return
        }
        if (CaseTextFormat.unicodeScalarCount(trimmed) > MAX_CHAT_MESSAGE_SCALARS) {
            chatState.chatError = "Tin nhắn tối đa 4.000 ký tự."
            chatState.chatReloadRecommended = false
            return
        }

        chatState.isSending = true
        chatState.chatError = null
        chatState.chatReloadRecommended = false
        mutationRunner.launch {
            try {
                val created = appState.authorized { auth ->
                    if (isCounselor) {
                        appState.api.sendCounselorMessage(
                            auth = auth,
                            caseId = caseId,
                            body = trimmed,
                        )
                    } else {
                        appState.api.sendSchoolMessage(
                            auth = auth,
                            caseId = caseId,
                            body = trimmed,
                        )
                    }
                }
                updateDraft("")
                onMessageCreated(created)
                soundPlayer.play(
                    kind = NotificationSoundKind.OUTGOING_SEND,
                    isSoundEnabled = !isSoundMuted,
                )
                AppHaptics.success(view)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                val isClosedTransition = error is ApiError.Server &&
                    error.statusCode == 400 &&
                    error.serverMessage.lowercase(Locale.ROOT).contains("transition")
                chatState.chatReloadRecommended = staffIsReloadRecommendedError(error)
                chatState.chatError = if (isClosedTransition) {
                    "Vụ việc đã đóng, không thể gửi thêm tin nhắn."
                } else {
                    error.message
                }
                AppHaptics.error(view)
            } catch (error: IOException) {
                chatState.chatError = appState.networkErrorMessage(error)
                AppHaptics.error(view)
            } catch (_: Exception) {
                chatState.chatError = "Không gửi được tin nhắn. Vui lòng thử lại."
                AppHaptics.error(view)
            } finally {
                chatState.isSending = false
            }
        }
    }

    val messageScalarCount = CaseTextFormat.unicodeScalarCount(draftText)
    val isMessageTooLong = messageScalarCount > MAX_CHAT_MESSAGE_SCALARS

    Column(
        modifier = modifier
            .fillMaxSize()
            .imePadding(),
    ) {
        if (messages.isEmpty()) {
            Column(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            ) {
                ShieldPose(pose = ShieldPoseKind.LISTEN, size = 64.dp)
                Text(
                    text = "Chưa có tin nhắn nào.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
            }
        } else {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .semantics {
                        contentDescription = "Lịch sử tin nhắn ẩn danh"
                    },
                contentPadding = PaddingValues(
                    horizontal = AppLayout.compactHorizontal,
                    vertical = 12.dp,
                ),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                itemsIndexed(
                    items = messages,
                    key = { _, message -> message.id },
                    contentType = { _, _ -> "staff_chat_bubble" },
                ) { index, message ->
                    val currentDayKey = calendarDayKeyForTimestamp(message.createdAt)
                    val previousDayKey = if (index > 0) {
                        calendarDayKeyForTimestamp(messages[index - 1].createdAt)
                    } else {
                        ""
                    }
                    Column(
                        modifier = Modifier
                            .widthIn(max = detailContentMaxWidth)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        if (currentDayKey.isNotEmpty() && currentDayKey != previousDayKey) {
                            StaffChatDateDivider(
                                label = formatShortDayForTimestamp(message.createdAt),
                            )
                        }
                        StaffChatMessageBubble(
                            message = message,
                            currentUserRole = currentUserRole,
                        )
                    }
                }
            }
        }

        HorizontalDivider(thickness = 1.dp, color = colors.cardStroke)

        Surface(
            modifier = Modifier.fillMaxWidth(),
            color = colors.cardBackground,
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom),
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Column(
                    modifier = Modifier
                        .widthIn(max = detailContentMaxWidth)
                        .fillMaxWidth()
                        .padding(horizontal = AppLayout.compactHorizontal, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (isAdmin) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(16.dp),
                            )
                            Text(
                                text = "Quản trị viên chỉ xem, không gửi tin nhắn.",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }
                    } else if (isClosed) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(16.dp),
                            )
                            Text(
                                text = "Vụ việc đã đóng, chỉ xem lại lịch sử trao đổi.",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }
                    } else {
                        if (!chatError.isNullOrBlank()) {
                            NoticeBanner(
                                message = chatError.orEmpty(),
                                tint = colors.statusCritical,
                                iconRes = R.drawable.ic_keben_warning,
                                actionLabel = if (chatReloadRecommended) "Tải lại" else "Thử gửi lại",
                                onAction = {
                                    if (chatReloadRecommended) {
                                        chatState.chatError = null
                                        chatState.chatReloadRecommended = false
                                        onReload()
                                    } else {
                                        submitMessage()
                                    }
                                },
                            )
                        }

                        val quickReplyScroll = rememberScrollState()
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(quickReplyScroll),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            for (reply in StaffPortalHelpers.staffQuickReplies) {
                                Surface(
                                    onClick = {
                                        val combined = if (draftText.isBlank()) {
                                            reply.body
                                        } else {
                                            "${draftText.trimEnd()}\n${reply.body}"
                                        }
                                        updateDraft(
                                            CaseTextFormat.truncateUnicodeScalars(
                                                combined,
                                                MAX_CHAT_MESSAGE_SCALARS,
                                            ),
                                        )
                                        chatState.chatError = null
                                        chatState.chatReloadRecommended = false
                                        AppHaptics.selection(view)
                                    },
                                    enabled = !isSending,
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                        .semantics(mergeDescendants = true) {
                                            role = Role.Button
                                        },
                                    shape = detailChipShape,
                                    color = colors.pillTrackBackground,
                                    border = BorderStroke(1.dp, colors.cardStroke),
                                ) {
                                    Box(
                                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text(
                                            text = reply.label,
                                            style = typography.captionSemibold,
                                            color = colors.accentText,
                                            maxLines = 1,
                                        )
                                    }
                                }
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.Bottom,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            AppInputField(
                                value = draftText,
                                onValueChange = { next ->
                                    if (!isSending) {
                                        updateDraft(next)
                                        if (chatError != null) {
                                            chatState.chatError = null
                                            chatState.chatReloadRecommended = false
                                        }
                                    }
                                },
                                placeholder = "Nhập tin nhắn cho học sinh…",
                                singleLine = false,
                                minLines = 1,
                                maxLines = 4,
                                enabled = !isSending,
                                isError = isMessageTooLong,
                                modifier = Modifier.weight(1f),
                            )

                            val canSend = !isSending && draftText.trim().isNotEmpty() && !isMessageTooLong
                            Surface(
                                onClick = ::submitMessage,
                                enabled = canSend,
                                modifier = Modifier
                                    .size(AppLayout.minTouchTarget)
                                    .semantics {
                                        role = Role.Button
                                        contentDescription = if (isSending) "Đang gửi tin nhắn" else "Gửi tin nhắn"
                                    },
                                shape = CircleShape,
                                color = if (canSend) {
                                    colors.prominentAccentFill
                                } else {
                                    colors.pillTrackBackground
                                },
                                contentColor = if (canSend) colors.onProminent else colors.textTertiary,
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    if (isSending) {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(18.dp),
                                            color = colors.accentText,
                                            strokeWidth = 2.dp,
                                        )
                                    } else {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_send),
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    }
                                }
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "Chỉ hiển thị vai trò, bảo vệ ẩn danh.",
                                style = typography.caption2,
                                color = colors.textTertiary,
                            )
                            if (messageScalarCount >= CHAT_COUNTER_THRESHOLD) {
                                Text(
                                    text = "$messageScalarCount/$MAX_CHAT_MESSAGE_SCALARS",
                                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                                    color = if (isMessageTooLong) colors.statusCritical else colors.textSecondary,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun StaffChatDateDivider(
    label: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 4.dp),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            shape = detailChipShape,
            color = colors.pillTrackBackground,
        ) {
            Text(
                text = label,
                style = typography.caption2Medium.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StaffChatMessageBubble(
    message: CaseMessage,
    currentUserRole: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isStudent = message.senderRole == DETAIL_ROLE_STUDENT
    val isSchoolStaff = message.senderRole == DETAIL_ROLE_SCHOOL_STAFF
    val isSelfRole = !isStudent && message.senderRole == currentUserRole

    val roleLabel = when (message.senderRole) {
        DETAIL_ROLE_STUDENT -> "Học sinh"
        DETAIL_ROLE_COUNSELOR -> "Tư vấn viên"
        DETAIL_ROLE_SCHOOL_STAFF -> "Nhà trường"
        else -> CaseTextFormat.roleDisplayName(message.senderRole)
    }
    val badgeTint = when {
        isStudent -> colors.statusInfo
        isSchoolStaff -> colors.laneOrange
        else -> colors.accentText
    }
    val bubbleColor = when {
        isSelfRole -> colors.accent.copy(alpha = 0.12f)
        isSchoolStaff -> colors.laneOrange.copy(alpha = 0.10f)
        else -> colors.cardBackground
    }
    val bubbleBorder = when {
        isSelfRole -> colors.accent.copy(alpha = 0.30f)
        isSchoolStaff -> colors.laneOrange.copy(alpha = 0.28f)
        else -> colors.cardStroke
    }

    Row(
        modifier = modifier.fillMaxWidth(),
        horizontalArrangement = if (isStudent) Arrangement.Start else Arrangement.End,
    ) {
        Surface(
            modifier = Modifier.widthIn(max = 520.dp),
            shape = detailChatBubbleShape,
            color = bubbleColor,
            contentColor = colors.textPrimary,
            border = BorderStroke(1.dp, bubbleBorder),
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            Column(
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    StaffMetaTag(label = roleLabel, tint = badgeTint)
                    if (isSelfRole) {
                        StaffMetaTag(label = "Bạn", tint = colors.accentText)
                    }
                    Text(
                        text = CaseTextFormat.shortTimestamp(message.createdAt),
                        style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                        color = colors.textTertiary,
                        modifier = Modifier.align(Alignment.CenterVertically),
                    )
                }
                SelectionContainer {
                    Text(
                        text = message.body,
                        style = typography.subheadline,
                        color = colors.textPrimary,
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StaffDetailEmptyPlaceholder(
    isCounselor: Boolean,
    queueSummary: StaffWorkbenchQueueSummary,
    onOpenTopCase: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceBackground)
            .padding(24.dp),
        contentAlignment = Alignment.Center,
    ) {
        AppCard(
            modifier = Modifier.widthIn(max = 460.dp),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                ShieldPose(pose = ShieldPoseKind.LISTEN, size = 76.dp)
                Text(
                    text = "Chọn vụ việc",
                    style = typography.title2,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics { heading() },
                )
                Text(
                    text = "Chọn một vụ việc ở danh sách bên trái để xem chi tiết, xác minh bằng chứng, cập nhật xử lý và trao đổi ẩn danh.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
                if (queueSummary.total > 0) {
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        StaffMetaTag(
                            label = "${queueSummary.total} vụ việc",
                            tint = colors.textSecondary,
                        )
                        if (queueSummary.openRedCount > 0) {
                            StaffMetaTag(
                                label = "${queueSummary.openRedCount} khẩn cấp",
                                tint = colors.laneRed,
                            )
                        }
                        if (isCounselor && queueSummary.unassignedCount > 0) {
                            StaffMetaTag(
                                label = "${queueSummary.unassignedCount} chưa nhận",
                                tint = colors.statusWarning,
                            )
                        }
                    }
                }
                val topCaseId = queueSummary.topCaseId
                if (queueSummary.total > 0 && !topCaseId.isNullOrBlank()) {
                    ProminentCapsuleButton(
                        text = "Mở vụ việc ưu tiên nhất",
                        onClick = { onOpenTopCase(topCaseId) },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }
    }
}

private suspend fun scrollSectionToIndex(
    listState: LazyListState,
    index: Int,
    reduceMotion: Boolean,
) {
    if (reduceMotion) {
        listState.scrollToItem(index)
    } else {
        listState.animateScrollToItem(index)
    }
}

private fun resolveSchoolLaneSlaHint(
    lane: CaseLane,
    school: School?,
): String? {
    if (school == null) {
        return null
    }
    return when {
        lane == CaseLane.ORANGE && school.slaOrangeMins > 0 ->
            "Trong ${formatSchoolSlaDuration(school.slaOrangeMins)}"
        lane == CaseLane.YELLOW && school.slaYellowMins > 0 ->
            "Trong ${formatSchoolSlaDuration(school.slaYellowMins)}"
        else -> null
    }
}

private fun formatSchoolSlaDuration(minutes: Int): String {
    if (minutes <= 0) {
        return ""
    }
    if (minutes < 60) {
        return "$minutes phút"
    }
    val hours = minutes / 60
    val remaining = minutes % 60
    return if (remaining == 0) "$hours giờ" else "$hours giờ $remaining phút"
}

private fun extractStaffAttachmentFilename(filePath: String?): String {
    val trimmed = filePath?.trim().orEmpty()
    if (trimmed.isEmpty()) {
        return "Tệp đính kèm"
    }
    val lastForward = trimmed.lastIndexOf('/')
    val lastBackward = trimmed.lastIndexOf('\\')
    val separatorIndex = maxOf(lastForward, lastBackward)
    val segment = if (separatorIndex >= 0) trimmed.substring(separatorIndex + 1) else trimmed
    return segment.ifBlank { "Tệp đính kèm" }
}

private fun formatStaffOccurredAt(occurredAt: String?): String {
    val raw = occurredAt?.trim().orEmpty()
    if (raw.isEmpty()) {
        return "Chưa ghi thời gian"
    }
    val dateMatch = detailDateOnlyRegex.matchEntire(raw)
    if (dateMatch != null) {
        val year = dateMatch.groupValues[1]
        val month = dateMatch.groupValues[2]
        val day = dateMatch.groupValues[3]
        return "$day/$month/$year"
    }
    return CaseTextFormat.shortTimestamp(raw)
}

private fun calendarDayKeyForTimestamp(raw: String): String {
    val parsed = CaseTextFormat.parseTimestamp(raw) ?: return ""
    return detailDayKeyFormatter.format(parsed.atZone(OccurredAtFormatter.vietnamZone))
}

private fun formatShortDayForTimestamp(raw: String): String {
    val parsed = CaseTextFormat.parseTimestamp(raw) ?: return raw
    return detailShortDateFormatter.format(parsed.atZone(OccurredAtFormatter.vietnamZone))
}
