package com.keben.app.features.staff

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Clear
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.VerticalDivider
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseMessage
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.CounselorCaseFilter
import com.keben.app.core.models.School
import com.keben.app.core.models.SlaRemainingInfo
import com.keben.app.core.models.SlaState
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.networking.ApiError
import com.keben.app.core.notifications.NotificationSoundPlayer
import java.io.IOException
import java.time.Instant
import kotlin.math.abs
import kotlin.math.floor
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val WORKBENCH_ROLE_COUNSELOR: String = "counselor"
private const val WORKBENCH_SLA_TICK_MS: Long = 30_000L
private const val WORKBENCH_SLA_WARNING_THRESHOLD_MINUTES: Double = 30.0
private val expandedBreakpointWidth = 840.dp
private val queueRailWidth = 360.dp
private val compactKpiGridBreakpointWidth = 400.dp
private val kpiTileShape = RoundedCornerShape(14.dp)
private val queueRowShape = RoundedCornerShape(16.dp)
private val filterChipShape = RoundedCornerShape(999.dp)
private val filterDropdownShape = RoundedCornerShape(AppLayout.inputCornerRadius)
private val workbenchLaneOrder: List<CaseLane> = listOf(
    CaseLane.RED,
    CaseLane.ORANGE,
    CaseLane.YELLOW,
    CaseLane.GREEN,
)

private enum class StaffStatusFilter(val label: String) {
    OPEN("Đang mở"),
    ALL("Tất cả"),
    NEW("Mới"),
    ACCEPTED("Đã tiếp nhận"),
    IN_PROGRESS("Đang xử lý"),
    PENDING_VERIFICATION("Chờ xác minh"),
    CLOSED("Đã đóng");

    fun matches(status: CaseStatus): Boolean = when (this) {
        OPEN -> status != CaseStatus.CLOSED
        ALL -> true
        NEW -> status == CaseStatus.NEW
        ACCEPTED -> status == CaseStatus.ACCEPTED
        IN_PROGRESS -> status == CaseStatus.IN_PROGRESS
        PENDING_VERIFICATION -> status == CaseStatus.PENDING_VERIFICATION
        CLOSED -> status == CaseStatus.CLOSED
    }
}

private enum class StaffQueueSortMode(val label: String) {
    PRIORITY("Ưu tiên"),
    UPDATED_DESC("Mới cập nhật"),
    CREATED_DESC("Mới tạo"),
}

@Immutable
internal data class StaffWorkbenchQueueSummary(
    val total: Int,
    val openRedCount: Int,
    val unassignedCount: Int,
    val urgentSlaCount: Int,
    val topCaseId: String?,
)

@Immutable
private data class WorkbenchStaticCaseEntry(
    val item: CaseItem,
    val schoolName: String?,
    val categoryLabel: String,
    val searchText: String,
    val isUnassigned: Boolean,
    val updatedMillis: Long,
    val createdInstant: Instant?,
    val createdMillis: Long,
    val slaDueMillis: Long?,
)

@Immutable
private data class WorkbenchCaseEntry(
    val item: CaseItem,
    val schoolName: String?,
    val categoryLabel: String,
    val searchText: String,
    val sla: SlaRemainingInfo,
    val isUnassigned: Boolean,
    val isUrgentSla: Boolean,
    val updatedMillis: Long,
    val createdMillis: Long,
    val relativeCreatedLabel: String,
)

private fun resolveSchoolNameFromMap(
    schoolId: String?,
    schoolsById: Map<String, School>,
    session: AuthSession,
): String? {
    if (schoolId.isNullOrBlank()) {
        return null
    }
    val mappedName = schoolsById[schoolId]?.name
    if (!mappedName.isNullOrEmpty()) {
        return mappedName
    }
    if (schoolId == session.schoolId) {
        val trimmedName = session.schoolName?.trim()
        if (!trimmedName.isNullOrEmpty()) {
            return trimmedName
        }
    }
    return null
}

private fun formatWorkbenchDurationMinutesVi(totalMinutes: Double): String {
    val absMinutes = floor(abs(totalMinutes) + 0.5).toLong().coerceAtLeast(1L)
    if (absMinutes < 60L) {
        return "$absMinutes phút"
    }
    val hours = absMinutes / 60L
    val minutes = absMinutes % 60L
    if (hours >= 24L) {
        val days = hours / 24L
        val remainingHours = hours % 24L
        return if (remainingHours > 0L) "$days ngày $remainingHours giờ" else "$days ngày"
    }
    return if (minutes > 0L) "$hours giờ $minutes phút" else "$hours giờ"
}

private fun computeSlaRemainingFromDueMillis(
    item: CaseItem,
    slaDueMillis: Long?,
    nowMillis: Long,
): SlaRemainingInfo {
    if (item.status == CaseStatus.CLOSED) {
        return SlaRemainingInfo(label = "Đã đóng", state = SlaState.CLOSED)
    }
    val rawDue = item.slaDueAt
    if (rawDue.isNullOrBlank()) {
        return SlaRemainingInfo(label = "Chỉ lưu", state = SlaState.NONE)
    }
    if (slaDueMillis == null) {
        return SlaRemainingInfo(label = rawDue, state = SlaState.NONE)
    }
    val diffMinutes = (slaDueMillis - nowMillis).toDouble() / 60_000.0
    if (diffMinutes < 0.0) {
        return SlaRemainingInfo(
            label = "Quá hạn ${formatWorkbenchDurationMinutesVi(diffMinutes)}",
            state = SlaState.OVERDUE,
        )
    }
    if (diffMinutes <= WORKBENCH_SLA_WARNING_THRESHOLD_MINUTES) {
        return SlaRemainingInfo(
            label = "Còn ${formatWorkbenchDurationMinutesVi(diffMinutes)}",
            state = SlaState.WARNING,
        )
    }
    return SlaRemainingInfo(
        label = "Còn ${formatWorkbenchDurationMinutesVi(diffMinutes)}",
        state = SlaState.NORMAL,
    )
}

@Composable
internal fun StaffCaseWorkbenchScreen(
    session: AuthSession,
    appState: AppState,
    soundPlayer: NotificationSoundPlayer,
    isSoundMuted: Boolean,
    cases: List<CaseItem>,
    schools: List<School>,
    selectedSchoolId: String,
    loading: Boolean,
    isRefreshing: Boolean,
    error: String?,
    selectedCaseId: String?,
    onSelectCase: (String?) -> Unit,
    onRefresh: () -> Unit,
    onCaseUpdated: (CaseItem) -> Unit,
    onCaseMessageSent: (String, CaseMessage) -> Unit,
    restorativeByCase: Map<String, Set<String>>,
    onToggleRestorativeStep: (String, String) -> Unit,
    chatDraftsByCase: MutableMap<String, String>,
    unreadCaseIds: Set<String>,
    deletedCaseEvents: List<StaffDeletedCaseEvent>,
    queueResetNonce: Int,
    sseResyncNonce: Int,
    activeCaseSyncNonce: Int,
    onCompactDetailVisibleChanged: (Boolean) -> Unit,
    onShowToast: (StatusToastData) -> Unit,
    modifier: Modifier = Modifier,
    applyCompactDetailTopInsets: Boolean = true,
    tabMemory: StaffPortalTabMemory? = null,
) {
    val colors = KeBenTheme.colors
    val lifecycleOwner = LocalLifecycleOwner.current
    val lifecycleState by lifecycleOwner.lifecycle.currentStateFlow.collectAsStateWithLifecycle()
    val isForegroundVisible = lifecycleState.isAtLeast(Lifecycle.State.STARTED)
    val coroutineScope = rememberCoroutineScope()

    val isCounselor = session.role == WORKBENCH_ROLE_COUNSELOR

    var laneFilter by rememberSaveable(session.userId) { mutableStateOf<CaseLane?>(null) }
    var statusFilter by rememberSaveable(session.userId) { mutableStateOf(StaffStatusFilter.ALL) }
    var unassignedOnly by rememberSaveable(session.userId) { mutableStateOf(false) }
    var assignedToMeOnly by rememberSaveable(session.userId) { mutableStateOf(false) }
    var urgentSlaOnly by rememberSaveable(session.userId) { mutableStateOf(false) }
    var sortMode by rememberSaveable(session.userId) { mutableStateOf(StaffQueueSortMode.PRIORITY) }
    var searchQuery by rememberSaveable(session.userId) { mutableStateOf("") }

    var extraCases by remember(session.userId, selectedSchoolId) {
        mutableStateOf(
            if (tabMemory != null && tabMemory.workbenchExtraSchoolId == selectedSchoolId) {
                tabMemory.workbenchExtraCases
            } else {
                emptyList()
            },
        )
    }
    var localCaseOverrides by remember(session.userId, selectedSchoolId) {
        mutableStateOf<Map<String, CaseItem>>(emptyMap())
    }
    var extraExhausted by remember(session.userId, selectedSchoolId) {
        mutableStateOf(
            if (tabMemory != null && tabMemory.workbenchExtraSchoolId == selectedSchoolId) {
                tabMemory.workbenchExtraExhausted
            } else {
                false
            },
        )
    }
    var loadingMoreCases by remember(session.userId, selectedSchoolId) { mutableStateOf(false) }
    var loadMoreError by remember(session.userId, selectedSchoolId) { mutableStateOf<String?>(null) }
    var lastHandledQueueResetNonce by remember(session.userId) {
        mutableIntStateOf(tabMemory?.workbenchQueueResetNonce ?: queueResetNonce)
    }
    var lastHandledDeletedSeq by remember(session.userId) { mutableLongStateOf(0L) }
    var nowMillis by remember { mutableLongStateOf(System.currentTimeMillis()) }

    val queueListState = rememberLazyListState()

    LaunchedEffect(selectedSchoolId, extraCases, extraExhausted) {
        if (tabMemory != null) {
            tabMemory.workbenchExtraSchoolId = selectedSchoolId
            tabMemory.workbenchExtraCases = extraCases
            tabMemory.workbenchExtraExhausted = extraExhausted
        }
    }

    LaunchedEffect(cases) {
        localCaseOverrides = emptyMap()
        val pageOneIds = cases.mapTo(HashSet(cases.size)) { item -> item.id }
        if (extraCases.any { item -> item.id in pageOneIds }) {
            extraCases = extraCases.filterNot { item -> item.id in pageOneIds }
        }
        if (cases.size < STAFF_CASE_PAGE_SIZE) {
            extraCases = emptyList()
            extraExhausted = false
            loadMoreError = null
        }
    }

    LaunchedEffect(queueResetNonce) {
        if (queueResetNonce == lastHandledQueueResetNonce) {
            return@LaunchedEffect
        }
        lastHandledQueueResetNonce = queueResetNonce
        tabMemory?.workbenchQueueResetNonce = queueResetNonce
        extraCases = emptyList()
        localCaseOverrides = emptyMap()
        extraExhausted = false
        loadingMoreCases = false
        loadMoreError = null
    }

    LaunchedEffect(deletedCaseEvents) {
        var highestSeq = lastHandledDeletedSeq
        val removedIds = HashSet<String>()
        for (event in deletedCaseEvents) {
            if (event.seq > lastHandledDeletedSeq) {
                removedIds.add(event.caseId)
                if (event.seq > highestSeq) {
                    highestSeq = event.seq
                }
            }
        }
        if (removedIds.isNotEmpty()) {
            lastHandledDeletedSeq = highestSeq
            extraCases = extraCases.filterNot { item -> item.id in removedIds }
            localCaseOverrides = localCaseOverrides.filterKeys { caseId -> caseId !in removedIds }
        }
    }

    LaunchedEffect(isForegroundVisible) {
        if (!isForegroundVisible) {
            return@LaunchedEffect
        }
        nowMillis = System.currentTimeMillis()
        while (isActive) {
            delay(WORKBENCH_SLA_TICK_MS)
            nowMillis = System.currentTimeMillis()
        }
    }

    val schoolsById = remember(schools) {
        schools.associateBy { school -> school.id }
    }

    val mergedCases = remember(cases, extraCases, localCaseOverrides) {
        val seenIds = HashSet<String>(cases.size + extraCases.size)
        val combined = ArrayList<CaseItem>(cases.size + extraCases.size)
        for (item in cases) {
            if (seenIds.add(item.id)) {
                combined.add(localCaseOverrides[item.id] ?: item)
            }
        }
        for (item in extraCases) {
            if (seenIds.add(item.id)) {
                combined.add(localCaseOverrides[item.id] ?: item)
            }
        }
        StaffPortalHelpers.sortCasesByPriority(combined)
    }

    val openLaneCounts = remember(mergedCases) {
        val counts = HashMap<CaseLane, Int>(4)
        for (lane in workbenchLaneOrder) {
            counts[lane] = 0
        }
        for (item in mergedCases) {
            if (item.status != CaseStatus.CLOSED) {
                counts[item.lane] = (counts[item.lane] ?: 0) + 1
            }
        }
        counts
    }

    val closedLaneCounts = remember(mergedCases) {
        val counts = HashMap<CaseLane, Int>(4)
        for (lane in workbenchLaneOrder) {
            counts[lane] = 0
        }
        for (item in mergedCases) {
            if (item.status == CaseStatus.CLOSED) {
                counts[item.lane] = (counts[item.lane] ?: 0) + 1
            }
        }
        counts
    }

    val staticEntries = remember(mergedCases, schoolsById, session) {
        mergedCases.map { item ->
            val schoolName = resolveSchoolNameFromMap(
                schoolId = item.schoolId,
                schoolsById = schoolsById,
                session = session,
            )
            val categoryLabel = StaffPortalHelpers.staffCategoryLabel(item.category.rawValue)
            val isUnassigned = item.status != CaseStatus.CLOSED && item.assignedTo.isNullOrBlank()
            val rawSearch = buildString {
                append(item.caseCode)
                append('\u0000')
                append(item.reporterAnonCode)
                append('\u0000')
                append(item.description.orEmpty())
                append('\u0000')
                append(item.incidentLocation.orEmpty())
                append('\u0000')
                append(item.assignedToName.orEmpty())
                append('\u0000')
                append(categoryLabel)
                append('\u0000')
                append(schoolName.orEmpty())
                append('\u0000')
                append(item.schoolId)
            }
            val createdInstant = CaseTextFormat.parseTimestamp(item.createdAt)
            val updatedMillis = CaseTextFormat.parseTimestamp(item.updatedAt)?.toEpochMilli() ?: 0L
            val slaDueMillis = item.slaDueAt
                ?.takeIf { raw -> raw.isNotBlank() }
                ?.let { raw -> CaseTextFormat.parseTimestamp(raw)?.toEpochMilli() }
            WorkbenchStaticCaseEntry(
                item = item,
                schoolName = schoolName,
                categoryLabel = categoryLabel,
                searchText = StaffPortalHelpers.normalizeSearchText(rawSearch),
                isUnassigned = isUnassigned,
                updatedMillis = updatedMillis,
                createdInstant = createdInstant,
                createdMillis = createdInstant?.toEpochMilli() ?: 0L,
                slaDueMillis = slaDueMillis,
            )
        }
    }

    val allEntries = remember(staticEntries, nowMillis) {
        val referenceInstant = Instant.ofEpochMilli(nowMillis)
        staticEntries.map { staticEntry ->
            val sla = computeSlaRemainingFromDueMillis(
                item = staticEntry.item,
                slaDueMillis = staticEntry.slaDueMillis,
                nowMillis = nowMillis,
            )
            val isUrgentSla = sla.state == SlaState.WARNING || sla.state == SlaState.OVERDUE
            val relativeCreatedLabel = staticEntry.createdInstant?.let { instant ->
                CaseTextFormat.relativeTimestamp(
                    instant = instant,
                    referenceInstant = referenceInstant,
                )
            }.orEmpty()
            WorkbenchCaseEntry(
                item = staticEntry.item,
                schoolName = staticEntry.schoolName,
                categoryLabel = staticEntry.categoryLabel,
                searchText = staticEntry.searchText,
                sla = sla,
                isUnassigned = staticEntry.isUnassigned,
                isUrgentSla = isUrgentSla,
                updatedMillis = staticEntry.updatedMillis,
                createdMillis = staticEntry.createdMillis,
                relativeCreatedLabel = relativeCreatedLabel,
            )
        }
    }

    val unassignedCount = remember(staticEntries) {
        staticEntries.count { entry -> entry.isUnassigned }
    }
    val assignedToMeCount = remember(staticEntries, session.userId) {
        staticEntries.count { entry ->
            entry.item.status != CaseStatus.CLOSED && entry.item.assignedTo == session.userId
        }
    }
    val urgentSlaCount = remember(allEntries) {
        allEntries.count { entry -> entry.isUrgentSla }
    }
    val openRedCount = openLaneCounts[CaseLane.RED] ?: 0

    val filteredEntries = remember(
        allEntries,
        laneFilter,
        statusFilter,
        unassignedOnly,
        assignedToMeOnly,
        urgentSlaOnly,
        searchQuery,
        sortMode,
        session.userId,
    ) {
        val normalizedQuery = StaffPortalHelpers.normalizeSearchText(searchQuery.trim())
        val matching = allEntries.filter { entry ->
            val item = entry.item
            if (laneFilter != null && item.lane != laneFilter) {
                return@filter false
            }
            if (!statusFilter.matches(item.status)) {
                return@filter false
            }
            if (unassignedOnly && !entry.isUnassigned) {
                return@filter false
            }
            if (assignedToMeOnly && (item.status == CaseStatus.CLOSED || item.assignedTo != session.userId)) {
                return@filter false
            }
            if (urgentSlaOnly && !entry.isUrgentSla) {
                return@filter false
            }
            if (normalizedQuery.isNotEmpty() && !entry.searchText.contains(normalizedQuery)) {
                return@filter false
            }
            true
        }
        when (sortMode) {
            StaffQueueSortMode.PRIORITY -> matching
            StaffQueueSortMode.UPDATED_DESC -> matching.sortedByDescending { entry -> entry.updatedMillis }
            StaffQueueSortMode.CREATED_DESC -> matching.sortedByDescending { entry -> entry.createdMillis }
        }
    }

    val hasActiveFilters = laneFilter != null ||
        statusFilter != StaffStatusFilter.ALL ||
        unassignedOnly ||
        assignedToMeOnly ||
        urgentSlaOnly ||
        sortMode != StaffQueueSortMode.PRIORITY ||
        searchQuery.isNotBlank()

    fun clearAllFilters() {
        laneFilter = null
        statusFilter = StaffStatusFilter.ALL
        unassignedOnly = false
        assignedToMeOnly = false
        urgentSlaOnly = false
        sortMode = StaffQueueSortMode.PRIORITY
        searchQuery = ""
    }

    val queueSummary = remember(
        mergedCases.size,
        openRedCount,
        unassignedCount,
        urgentSlaCount,
        filteredEntries,
        mergedCases,
    ) {
        StaffWorkbenchQueueSummary(
            total = mergedCases.size,
            openRedCount = openRedCount,
            unassignedCount = unassignedCount,
            urgentSlaCount = urgentSlaCount,
            topCaseId = filteredEntries.firstOrNull()?.item?.id ?: mergedCases.firstOrNull()?.id,
        )
    }

    val canLoadMore = isCounselor && (
        (!extraExhausted && cases.size >= STAFF_CASE_PAGE_SIZE) || loadMoreError != null
        )

    fun handleLoadMoreCases() {
        if (!isCounselor || loadingMoreCases) {
            return
        }
        val cursorCaseId = extraCases.lastOrNull()?.id ?: cases.lastOrNull()?.id
        if (cursorCaseId.isNullOrBlank()) {
            extraExhausted = true
            return
        }
        loadingMoreCases = true
        loadMoreError = null
        coroutineScope.launch {
            try {
                val nextPage = appState.authorized { auth ->
                    appState.api.listCounselorCases(
                        auth = auth,
                        filter = CounselorCaseFilter(
                            schoolId = selectedSchoolId.ifBlank { null },
                            limit = STAFF_CASE_PAGE_SIZE,
                            afterId = cursorCaseId,
                        ),
                    )
                }
                val existingIds = HashSet<String>(cases.size + extraCases.size)
                for (item in cases) {
                    existingIds.add(item.id)
                }
                for (item in extraCases) {
                    existingIds.add(item.id)
                }
                val appended = nextPage.filter { candidate -> existingIds.add(candidate.id) }
                if (appended.isNotEmpty()) {
                    extraCases = extraCases + appended
                }
                if (nextPage.size < STAFF_CASE_PAGE_SIZE || appended.isEmpty()) {
                    extraExhausted = true
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                loadMoreError = error.message
            } catch (error: IOException) {
                loadMoreError = appState.networkErrorMessage(error)
            } catch (_: Exception) {
                loadMoreError = "Không tải thêm được vụ việc."
            } finally {
                loadingMoreCases = false
            }
        }
    }

    fun handleLocalCaseUpdated(updated: CaseItem) {
        localCaseOverrides = localCaseOverrides + (updated.id to updated)
        if (extraCases.any { item -> item.id == updated.id }) {
            extraCases = extraCases.map { item -> if (item.id == updated.id) updated else item }
        }
        onCaseUpdated(updated)
    }

    fun handleLocalCaseMessageSent(caseId: String, message: CaseMessage) {
        if (message.createdAt.isNotBlank()) {
            val existingOverride = localCaseOverrides[caseId]
            if (existingOverride != null) {
                localCaseOverrides = localCaseOverrides + (
                    caseId to existingOverride.copy(updatedAt = message.createdAt)
                    )
            }
            if (extraCases.any { item -> item.id == caseId }) {
                extraCases = extraCases.map { item ->
                    if (item.id == caseId) item.copy(updatedAt = message.createdAt) else item
                }
            }
        }
        onCaseMessageSent(caseId, message)
    }

    val detailSyncNonce = activeCaseSyncNonce + sseResyncNonce

    BoxWithConstraints(modifier = modifier.fillMaxSize()) {
        val isExpanded = maxWidth >= expandedBreakpointWidth
        val isCompactDetailOpen = !isExpanded && selectedCaseId != null

        LaunchedEffect(isCompactDetailOpen) {
            onCompactDetailVisibleChanged(isCompactDetailOpen)
        }

        if (!isExpanded) {
            BackHandler(enabled = selectedCaseId != null) {
                onSelectCase(null)
            }
        }

        if (isExpanded) {
            Row(modifier = Modifier.fillMaxSize()) {
                StaffCaseQueuePane(
                    session = session,
                    isCounselor = isCounselor,
                    listState = queueListState,
                    openLaneCounts = openLaneCounts,
                    closedLaneCounts = closedLaneCounts,
                    unassignedCount = unassignedCount,
                    assignedToMeCount = assignedToMeCount,
                    urgentSlaCount = urgentSlaCount,
                    totalCasesCount = mergedCases.size,
                    filteredEntries = filteredEntries,
                    selectedCaseId = selectedCaseId,
                    laneFilter = laneFilter,
                    statusFilter = statusFilter,
                    unassignedOnly = unassignedOnly,
                    assignedToMeOnly = assignedToMeOnly,
                    urgentSlaOnly = urgentSlaOnly,
                    sortMode = sortMode,
                    searchQuery = searchQuery,
                    hasActiveFilters = hasActiveFilters,
                    unreadCaseIds = unreadCaseIds,
                    chatDraftsByCase = chatDraftsByCase,
                    loading = loading,
                    isRefreshing = isRefreshing,
                    error = error,
                    canLoadMore = canLoadMore,
                    loadingMoreCases = loadingMoreCases,
                    loadMoreError = loadMoreError,
                    onToggleLaneFilter = { lane ->
                        laneFilter = if (laneFilter == lane) null else lane
                    },
                    onToggleUnassignedOnly = {
                        val next = !unassignedOnly
                        unassignedOnly = next
                        if (next) {
                            assignedToMeOnly = false
                        }
                    },
                    onToggleAssignedToMeOnly = {
                        val next = !assignedToMeOnly
                        assignedToMeOnly = next
                        if (next) {
                            unassignedOnly = false
                        }
                    },
                    onToggleUrgentSlaOnly = { urgentSlaOnly = !urgentSlaOnly },
                    onSelectStatusFilter = { next -> statusFilter = next },
                    onSelectSortMode = { next -> sortMode = next },
                    onSearchQueryChange = { next -> searchQuery = next },
                    onClearAllFilters = ::clearAllFilters,
                    onSelectCase = { caseId -> onSelectCase(caseId) },
                    onRefresh = onRefresh,
                    onLoadMore = ::handleLoadMoreCases,
                    modifier = Modifier
                        .width(queueRailWidth)
                        .fillMaxHeight(),
                )

                VerticalDivider(
                    thickness = 1.dp,
                    color = colors.cardStroke,
                )

                StaffCaseDetailScreen(
                    selectedCaseId = selectedCaseId,
                    session = session,
                    appState = appState,
                    soundPlayer = soundPlayer,
                    isSoundMuted = isSoundMuted,
                    schoolsById = schoolsById,
                    nowMillis = nowMillis,
                    queueSummary = queueSummary,
                    showCompactBackButton = false,
                    applyTopSafeInsets = false,
                    syncNonce = detailSyncNonce,
                    restorativeSteps = selectedCaseId?.let { id -> restorativeByCase[id] }.orEmpty(),
                    onToggleRestorativeStep = onToggleRestorativeStep,
                    chatDraftsByCase = chatDraftsByCase,
                    onBack = { onSelectCase(null) },
                    onOpenTopCase = { topId -> onSelectCase(topId) },
                    onCaseUpdated = ::handleLocalCaseUpdated,
                    onCaseMessageSent = ::handleLocalCaseMessageSent,
                    onShowToast = onShowToast,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight(),
                )
            }
        } else if (selectedCaseId != null) {
            StaffCaseDetailScreen(
                selectedCaseId = selectedCaseId,
                session = session,
                appState = appState,
                soundPlayer = soundPlayer,
                isSoundMuted = isSoundMuted,
                schoolsById = schoolsById,
                nowMillis = nowMillis,
                queueSummary = queueSummary,
                showCompactBackButton = true,
                applyTopSafeInsets = applyCompactDetailTopInsets,
                syncNonce = detailSyncNonce,
                restorativeSteps = restorativeByCase[selectedCaseId].orEmpty(),
                onToggleRestorativeStep = onToggleRestorativeStep,
                chatDraftsByCase = chatDraftsByCase,
                onBack = { onSelectCase(null) },
                onOpenTopCase = { topId -> onSelectCase(topId) },
                onCaseUpdated = ::handleLocalCaseUpdated,
                onCaseMessageSent = ::handleLocalCaseMessageSent,
                onShowToast = onShowToast,
                modifier = Modifier.fillMaxSize(),
            )
        } else {
            StaffCaseQueuePane(
                session = session,
                isCounselor = isCounselor,
                listState = queueListState,
                openLaneCounts = openLaneCounts,
                closedLaneCounts = closedLaneCounts,
                unassignedCount = unassignedCount,
                assignedToMeCount = assignedToMeCount,
                urgentSlaCount = urgentSlaCount,
                totalCasesCount = mergedCases.size,
                filteredEntries = filteredEntries,
                selectedCaseId = selectedCaseId,
                laneFilter = laneFilter,
                statusFilter = statusFilter,
                unassignedOnly = unassignedOnly,
                assignedToMeOnly = assignedToMeOnly,
                urgentSlaOnly = urgentSlaOnly,
                sortMode = sortMode,
                searchQuery = searchQuery,
                hasActiveFilters = hasActiveFilters,
                unreadCaseIds = unreadCaseIds,
                chatDraftsByCase = chatDraftsByCase,
                loading = loading,
                isRefreshing = isRefreshing,
                error = error,
                canLoadMore = canLoadMore,
                loadingMoreCases = loadingMoreCases,
                loadMoreError = loadMoreError,
                onToggleLaneFilter = { lane ->
                    laneFilter = if (laneFilter == lane) null else lane
                },
                onToggleUnassignedOnly = {
                    val next = !unassignedOnly
                    unassignedOnly = next
                    if (next) {
                        assignedToMeOnly = false
                    }
                },
                onToggleAssignedToMeOnly = {
                    val next = !assignedToMeOnly
                    assignedToMeOnly = next
                    if (next) {
                        unassignedOnly = false
                    }
                },
                onToggleUrgentSlaOnly = { urgentSlaOnly = !urgentSlaOnly },
                onSelectStatusFilter = { next -> statusFilter = next },
                onSelectSortMode = { next -> sortMode = next },
                onSearchQueryChange = { next -> searchQuery = next },
                onClearAllFilters = ::clearAllFilters,
                onSelectCase = { caseId -> onSelectCase(caseId) },
                onRefresh = onRefresh,
                onLoadMore = ::handleLoadMoreCases,
                modifier = Modifier.fillMaxSize(),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun StaffCaseQueuePane(
    session: AuthSession,
    isCounselor: Boolean,
    listState: LazyListState,
    openLaneCounts: Map<CaseLane, Int>,
    closedLaneCounts: Map<CaseLane, Int>,
    unassignedCount: Int,
    assignedToMeCount: Int,
    urgentSlaCount: Int,
    totalCasesCount: Int,
    filteredEntries: List<WorkbenchCaseEntry>,
    selectedCaseId: String?,
    laneFilter: CaseLane?,
    statusFilter: StaffStatusFilter,
    unassignedOnly: Boolean,
    assignedToMeOnly: Boolean,
    urgentSlaOnly: Boolean,
    sortMode: StaffQueueSortMode,
    searchQuery: String,
    hasActiveFilters: Boolean,
    unreadCaseIds: Set<String>,
    chatDraftsByCase: Map<String, String>,
    loading: Boolean,
    isRefreshing: Boolean,
    error: String?,
    canLoadMore: Boolean,
    loadingMoreCases: Boolean,
    loadMoreError: String?,
    onToggleLaneFilter: (CaseLane) -> Unit,
    onToggleUnassignedOnly: () -> Unit,
    onToggleAssignedToMeOnly: () -> Unit,
    onToggleUrgentSlaOnly: () -> Unit,
    onSelectStatusFilter: (StaffStatusFilter) -> Unit,
    onSelectSortMode: (StaffQueueSortMode) -> Unit,
    onSearchQueryChange: (String) -> Unit,
    onClearAllFilters: () -> Unit,
    onSelectCase: (String) -> Unit,
    onRefresh: () -> Unit,
    onLoadMore: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val bottomContentInset = LocalStaffContentBottomInset.current
    val pullToRefreshState = rememberPullToRefreshState()

    Box(
        modifier = modifier
            .background(colors.surfaceBackground)
            .pullToRefresh(
                isRefreshing = isRefreshing,
                state = pullToRefreshState,
                enabled = !loading,
                onRefresh = onRefresh,
            ),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                start = AppLayout.compactHorizontal,
                end = AppLayout.compactHorizontal,
                top = 12.dp,
                bottom = AppLayout.pageBottom + bottomContentInset,
            ),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item(key = "queue_kpi_strip", contentType = "kpi_strip") {
                StaffLaneKpiStrip(
                    openLaneCounts = openLaneCounts,
                    closedLaneCounts = closedLaneCounts,
                    selectedLane = laneFilter,
                    onToggleLane = onToggleLaneFilter,
                )
            }

            if (!error.isNullOrBlank()) {
                item(key = "queue_error_banner", contentType = "error_banner") {
                    NoticeBanner(
                        message = error,
                        tint = colors.statusCritical,
                        iconRes = R.drawable.ic_keben_warning,
                        actionLabel = "Thử lại",
                        onAction = onRefresh,
                    )
                }
            }

            item(key = "queue_filters", contentType = "filters") {
                StaffQueueFilterToolbar(
                    isCounselor = isCounselor,
                    unassignedCount = unassignedCount,
                    assignedToMeCount = assignedToMeCount,
                    urgentSlaCount = urgentSlaCount,
                    unassignedOnly = unassignedOnly,
                    assignedToMeOnly = assignedToMeOnly,
                    urgentSlaOnly = urgentSlaOnly,
                    statusFilter = statusFilter,
                    sortMode = sortMode,
                    searchQuery = searchQuery,
                    onToggleUnassignedOnly = onToggleUnassignedOnly,
                    onToggleAssignedToMeOnly = onToggleAssignedToMeOnly,
                    onToggleUrgentSlaOnly = onToggleUrgentSlaOnly,
                    onSelectStatusFilter = onSelectStatusFilter,
                    onSelectSortMode = onSelectSortMode,
                    onSearchQueryChange = onSearchQueryChange,
                )
            }

            item(key = "queue_count_row", contentType = "count_row") {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = "Danh sách · ${filteredEntries.size}/$totalCasesCount vụ việc",
                        style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        modifier = Modifier.semantics { heading() },
                    )
                    if (hasActiveFilters) {
                        TextButton(
                            onClick = onClearAllFilters,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                        ) {
                            Text(
                                text = "Đặt lại",
                                style = typography.detailSemibold,
                                color = colors.accentText,
                            )
                        }
                    }
                }
            }

            if (loading && filteredEntries.isEmpty()) {
                item(key = "queue_loading_state", contentType = "loading_state") {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 36.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        RunningShield(size = 68.dp)
                        Text(
                            text = "Đang tải danh sách vụ việc…",
                            style = typography.subheadline,
                            color = colors.textSecondary,
                        )
                    }
                }
            } else if (filteredEntries.isEmpty()) {
                item(key = "queue_empty_state", contentType = "empty_state") {
                    StaffQueueEmptyState(
                        hasError = !error.isNullOrBlank(),
                        hasAnyCases = totalCasesCount > 0,
                        hasActiveFilters = hasActiveFilters,
                        onRetry = onRefresh,
                        onClearFilters = onClearAllFilters,
                    )
                }
            } else {
                items(
                    items = filteredEntries,
                    key = { entry -> entry.item.id },
                    contentType = { "case_rail_item" },
                ) { entry ->
                    val hasDraft = !chatDraftsByCase[entry.item.id].isNullOrBlank()
                    StaffCaseRailItem(
                        entry = entry,
                        isSelected = selectedCaseId == entry.item.id,
                        isCounselor = isCounselor,
                        currentUserId = session.userId,
                        hasUnread = entry.item.id in unreadCaseIds,
                        hasDraft = hasDraft,
                        onClick = { onSelectCase(entry.item.id) },
                    )
                }
            }

            if (canLoadMore) {
                item(key = "queue_load_more", contentType = "load_more") {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 6.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (!loadMoreError.isNullOrBlank()) {
                            NoticeBanner(
                                message = loadMoreError,
                                tint = colors.statusCritical,
                                iconRes = R.drawable.ic_keben_warning,
                            )
                        }
                        SecondaryCapsuleButton(
                            text = if (loadingMoreCases) "Đang tải thêm…" else "Tải thêm vụ việc",
                            onClick = onLoadMore,
                            enabled = !loadingMoreCases,
                            leadingIcon = if (loadingMoreCases) {
                                {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(16.dp),
                                        color = colors.accentText,
                                        strokeWidth = 2.dp,
                                    )
                                }
                            } else {
                                null
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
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
private fun StaffLaneKpiStrip(
    openLaneCounts: Map<CaseLane, Int>,
    closedLaneCounts: Map<CaseLane, Int>,
    selectedLane: CaseLane?,
    onToggleLane: (CaseLane) -> Unit,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current

    BoxWithConstraints(modifier = modifier.fillMaxWidth()) {
        val useTwoByTwoGrid = maxWidth < compactKpiGridBreakpointWidth || density.fontScale >= 1.25f
        if (useTwoByTwoGrid) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    StaffLaneKpiTile(
                        lane = CaseLane.RED,
                        openCount = openLaneCounts[CaseLane.RED] ?: 0,
                        closedCount = closedLaneCounts[CaseLane.RED] ?: 0,
                        isSelected = selectedLane == CaseLane.RED,
                        onClick = { onToggleLane(CaseLane.RED) },
                        modifier = Modifier.weight(1f),
                    )
                    StaffLaneKpiTile(
                        lane = CaseLane.ORANGE,
                        openCount = openLaneCounts[CaseLane.ORANGE] ?: 0,
                        closedCount = closedLaneCounts[CaseLane.ORANGE] ?: 0,
                        isSelected = selectedLane == CaseLane.ORANGE,
                        onClick = { onToggleLane(CaseLane.ORANGE) },
                        modifier = Modifier.weight(1f),
                    )
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    StaffLaneKpiTile(
                        lane = CaseLane.YELLOW,
                        openCount = openLaneCounts[CaseLane.YELLOW] ?: 0,
                        closedCount = closedLaneCounts[CaseLane.YELLOW] ?: 0,
                        isSelected = selectedLane == CaseLane.YELLOW,
                        onClick = { onToggleLane(CaseLane.YELLOW) },
                        modifier = Modifier.weight(1f),
                    )
                    StaffLaneKpiTile(
                        lane = CaseLane.GREEN,
                        openCount = openLaneCounts[CaseLane.GREEN] ?: 0,
                        closedCount = closedLaneCounts[CaseLane.GREEN] ?: 0,
                        isSelected = selectedLane == CaseLane.GREEN,
                        onClick = { onToggleLane(CaseLane.GREEN) },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                for (lane in workbenchLaneOrder) {
                    StaffLaneKpiTile(
                        lane = lane,
                        openCount = openLaneCounts[lane] ?: 0,
                        closedCount = closedLaneCounts[lane] ?: 0,
                        isSelected = selectedLane == lane,
                        onClick = { onToggleLane(lane) },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

@Composable
private fun StaffLaneKpiTile(
    lane: CaseLane,
    openCount: Int,
    closedCount: Int,
    isSelected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val view = LocalView.current
    val laneTint = KeBenTheme.laneColor(lane.rawValue, colors)
    val laneTitle = staffLaneTitle(lane)
    val isUrgentRed = lane == CaseLane.RED && openCount > 0
    val containerColor = when {
        isSelected -> laneTint.copy(alpha = 0.16f)
        isUrgentRed -> colors.urgentSurfaceBackground
        else -> colors.cardBackground
    }
    val borderColor = when {
        isSelected -> laneTint
        isUrgentRed -> laneTint.copy(alpha = 0.42f)
        else -> colors.cardStroke
    }
    val borderWidth = if (isSelected) 1.5.dp else 1.dp
    val tileDescription = if (closedCount > 0) {
        "$laneTitle: $openCount đang mở, $closedCount đã đóng"
    } else {
        "$laneTitle: $openCount đang mở"
    }

    Surface(
        onClick = {
            AppHaptics.selection(view)
            onClick()
        },
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics(mergeDescendants = true) {
                role = Role.Button
                selected = isSelected
                contentDescription = tileDescription
                stateDescription = if (isSelected) "Đang lọc theo $laneTitle" else "Không lọc"
            },
        shape = kpiTileShape,
        color = containerColor,
        contentColor = colors.textPrimary,
        border = BorderStroke(borderWidth, borderColor),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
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
                    text = laneTitle,
                    style = typography.captionSemibold,
                    color = laneTint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Row(
                verticalAlignment = Alignment.Bottom,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = openCount.toString(),
                    style = typography.title2.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                    maxLines = 1,
                )
                if (closedCount > 0) {
                    Text(
                        text = "+$closedCount đóng",
                        style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                        color = colors.textTertiary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(bottom = 3.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun StaffQueueFilterToolbar(
    isCounselor: Boolean,
    unassignedCount: Int,
    assignedToMeCount: Int,
    urgentSlaCount: Int,
    unassignedOnly: Boolean,
    assignedToMeOnly: Boolean,
    urgentSlaOnly: Boolean,
    statusFilter: StaffStatusFilter,
    sortMode: StaffQueueSortMode,
    searchQuery: String,
    onToggleUnassignedOnly: () -> Unit,
    onToggleAssignedToMeOnly: () -> Unit,
    onToggleUrgentSlaOnly: () -> Unit,
    onSelectStatusFilter: (StaffStatusFilter) -> Unit,
    onSelectSortMode: (StaffQueueSortMode) -> Unit,
    onSearchQueryChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val scrollState = rememberScrollState()

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(scrollState),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (isCounselor) {
                StaffQuickFilterChip(
                    label = "Chưa ai nhận ($unassignedCount)",
                    selected = unassignedOnly,
                    accentTint = colors.accentText,
                    onClick = onToggleUnassignedOnly,
                )
                StaffQuickFilterChip(
                    label = "Của tôi ($assignedToMeCount)",
                    selected = assignedToMeOnly,
                    accentTint = colors.accentText,
                    onClick = onToggleAssignedToMeOnly,
                )
            }
            StaffQuickFilterChip(
                label = "Sắp hết hạn ($urgentSlaCount)",
                selected = urgentSlaOnly,
                accentTint = colors.laneRed,
                onClick = onToggleUrgentSlaOnly,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            StaffCompactDropdownSelector(
                prefixLabel = "Trạng thái",
                selectedLabel = statusFilter.label,
                options = StaffStatusFilter.entries.map { entry -> entry to entry.label },
                selectedValue = statusFilter,
                onSelect = onSelectStatusFilter,
                modifier = Modifier.weight(1f),
            )
            StaffCompactDropdownSelector(
                prefixLabel = "Sắp xếp",
                selectedLabel = sortMode.label,
                options = StaffQueueSortMode.entries.map { entry -> entry to entry.label },
                selectedValue = sortMode,
                onSelect = onSelectSortMode,
                modifier = Modifier.weight(1f),
            )
        }

        AppInputField(
            value = searchQuery,
            onValueChange = onSearchQueryChange,
            placeholder = "Tìm mã vụ, trường, địa điểm…",
            singleLine = true,
            leadingIcon = {
                Icon(
                    imageVector = Icons.Rounded.Search,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
            },
            trailingIcon = if (searchQuery.isNotEmpty()) {
                {
                    IconButton(
                        onClick = { onSearchQueryChange("") },
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Clear,
                            contentDescription = "Xóa từ khóa tìm kiếm",
                            tint = colors.textSecondary,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }
            } else {
                null
            },
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun StaffQuickFilterChip(
    label: String,
    selected: Boolean,
    accentTint: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val view = LocalView.current

    Surface(
        onClick = {
            AppHaptics.selection(view)
            onClick()
        },
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics(mergeDescendants = true) {
                role = Role.Button
                this.selected = selected
                stateDescription = if (selected) "Đang bật" else "Đang tắt"
            },
        shape = filterChipShape,
        color = if (selected) accentTint.copy(alpha = 0.16f) else colors.cardBackground,
        contentColor = if (selected) accentTint else colors.textPrimary,
        border = BorderStroke(
            width = if (selected) 1.5.dp else 1.dp,
            color = if (selected) accentTint else colors.inputStroke,
        ),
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
                color = if (selected) accentTint else colors.textPrimary,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun <Value> StaffCompactDropdownSelector(
    prefixLabel: String,
    selectedLabel: String,
    options: List<Pair<Value, String>>,
    selectedValue: Value,
    onSelect: (Value) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    var expanded by remember { mutableStateOf(false) }

    Box(modifier = modifier) {
        Surface(
            onClick = { expanded = true },
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                .semantics(mergeDescendants = true) {
                    role = Role.DropdownList
                    contentDescription = "$prefixLabel: $selectedLabel"
                },
            shape = filterDropdownShape,
            color = colors.cardBackground,
            contentColor = colors.textPrimary,
            border = BorderStroke(1.dp, colors.inputStroke),
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = prefixLabel,
                        style = typography.caption2,
                        color = colors.textTertiary,
                        maxLines = 1,
                    )
                    Text(
                        text = selectedLabel,
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Icon(
                    imageVector = Icons.Rounded.KeyboardArrowDown,
                    contentDescription = null,
                    tint = colors.textSecondary,
                    modifier = Modifier.size(18.dp),
                )
            }
        }

        DropdownMenu(
            expanded = expanded,
            onDismissRequest = { expanded = false },
            containerColor = colors.cardBackground,
            modifier = Modifier.widthIn(min = 180.dp),
        ) {
            for ((optionValue, optionLabel) in options) {
                val isCurrent = optionValue == selectedValue
                DropdownMenuItem(
                    text = {
                        Text(
                            text = optionLabel,
                            style = if (isCurrent) typography.detailSemibold else typography.detail,
                            color = if (isCurrent) colors.accentText else colors.textPrimary,
                        )
                    },
                    onClick = {
                        expanded = false
                        onSelect(optionValue)
                    },
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StaffCaseRailItem(
    entry: WorkbenchCaseEntry,
    isSelected: Boolean,
    isCounselor: Boolean,
    currentUserId: String,
    hasUnread: Boolean,
    hasDraft: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val item = entry.item
    val laneTint = KeBenTheme.laneColor(item.lane.rawValue, colors)
    val slaTint = staffSlaColor(entry.sla.state, colors)
    val isUrgentRed = item.lane == CaseLane.RED && item.status != CaseStatus.CLOSED
    val isMine = !item.assignedTo.isNullOrBlank() && item.assignedTo == currentUserId
    val otherAssigneeName = if (!item.assignedTo.isNullOrBlank() && !isMine) {
        item.assignedToName?.trim()?.ifEmpty { null }
    } else {
        null
    }

    val containerColor = when {
        isSelected -> colors.accent.copy(alpha = 0.10f)
        isUrgentRed -> colors.urgentSurfaceBackground
        else -> colors.cardBackground
    }
    val borderColor = when {
        isSelected -> colors.accent
        isUrgentRed -> laneTint.copy(alpha = 0.42f)
        else -> colors.cardStroke
    }
    val borderWidth = if (isSelected) 1.5.dp else 1.dp
    val schoolDisplay = entry.schoolName ?: item.schoolId

    val rowAccessibilitySummary = buildString {
        if (hasUnread) {
            append("Có tin nhắn mới. ")
        }
        append("Hồ sơ ${item.caseCode}, ${staffLaneTitle(item.lane)}, ${KeBenTheme.statusLabel(item.status.rawValue)}, ")
        append("${entry.categoryLabel}, $schoolDisplay, ${entry.sla.label}")
    }

    Surface(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = true) {
                role = Role.Button
                selected = isSelected
                contentDescription = rowAccessibilitySummary
            },
        shape = queueRowShape,
        color = containerColor,
        contentColor = colors.textPrimary,
        border = BorderStroke(borderWidth, borderColor),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(IntrinsicSize.Min),
        ) {
            Box(
                modifier = Modifier
                    .width(5.dp)
                    .fillMaxHeight()
                    .background(laneTint),
            )

            Column(
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Row(
                        modifier = Modifier.weight(1f),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (hasUnread) {
                            Box(
                                modifier = Modifier
                                    .size(8.dp)
                                    .clip(CircleShape)
                                    .background(colors.laneRed),
                            )
                        }
                        Text(
                            text = item.caseCode,
                            style = typography.detailBold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                            maxLines = 1,
                        )
                        Text(
                            text = "· $schoolDisplay",
                            style = typography.caption,
                            color = colors.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    StaffLanePill(
                        lane = item.lane,
                        compact = true,
                    )
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = entry.categoryLabel,
                        style = typography.subheadline,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    StaffStatusPill(status = item.status)
                }

                val metaLine = buildList {
                    add(item.reporterAnonCode)
                    item.incidentLocation?.trim()?.takeIf { loc -> loc.isNotEmpty() }?.let(::add)
                }.joinToString(" · ")
                Text(
                    text = metaLine,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textTertiary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )

                val hasAnyTag = hasDraft ||
                    item.isWitness ||
                    item.escalatedToSchool ||
                    item.flaggedUnreliable ||
                    (isCounselor && (entry.isUnassigned || isMine || otherAssigneeName != null))

                if (hasAnyTag) {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (isCounselor && entry.isUnassigned) {
                            StaffMetaTag(label = "Chưa nhận", tint = colors.statusWarning, outlined = false)
                        }
                        if (isCounselor && isMine) {
                            StaffMetaTag(label = "Của bạn", tint = colors.accentText, outlined = false)
                        }
                        if (isCounselor && otherAssigneeName != null) {
                            StaffMetaTag(label = otherAssigneeName, tint = colors.textSecondary, outlined = false)
                        }
                        if (hasDraft) {
                            StaffMetaTag(label = "Bản nháp", tint = colors.statusInfo, outlined = false)
                        }
                        if (item.isWitness) {
                            StaffMetaTag(label = "Báo giúp bạn", tint = colors.statusInfo, outlined = false)
                        }
                        if (item.escalatedToSchool) {
                            StaffMetaTag(label = "Đã chuyển về trường", tint = colors.laneOrange, outlined = false)
                        }
                        if (item.flaggedUnreliable) {
                            StaffMetaTag(label = "Cần xác minh", tint = colors.laneYellow, outlined = false)
                        }
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Surface(
                        shape = filterChipShape,
                        color = slaTint.copy(alpha = 0.12f),
                        shadowElevation = 0.dp,
                        tonalElevation = 0.dp,
                    ) {
                        Text(
                            text = entry.sla.label,
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = slaTint,
                            maxLines = 1,
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                        )
                    }
                    if (entry.relativeCreatedLabel.isNotEmpty()) {
                        Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) {
                            Text(
                                text = entry.relativeCreatedLabel,
                                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                                color = colors.textTertiary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun StaffQueueEmptyState(
    hasError: Boolean,
    hasAnyCases: Boolean,
    hasActiveFilters: Boolean,
    onRetry: () -> Unit,
    onClearFilters: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val message = when {
        hasError && !hasAnyCases -> "Không thể tải danh sách vụ việc."
        !hasAnyCases -> "Chưa có vụ việc nào trong phạm vi này."
        else -> "Không có vụ việc nào khớp với bộ lọc hiện tại."
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 24.dp, vertical = 36.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (!hasError && !hasAnyCases) {
            ShieldPose(pose = ShieldPoseKind.REST, size = 72.dp)
        }
        Text(
            text = message,
            style = typography.subheadline,
            color = colors.textSecondary,
            textAlign = TextAlign.Center,
        )
        if (hasError && !hasAnyCases) {
            SecondaryCapsuleButton(
                text = "Thử lại",
                onClick = onRetry,
            )
        } else if (hasActiveFilters) {
            SecondaryCapsuleButton(
                text = "Xóa bộ lọc",
                onClick = onClearFilters,
            )
        }
    }
}
