package com.keben.app.features.staff

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Clear
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.CreateInviteCodeRequest
import com.keben.app.core.models.CreateSchoolRequest
import com.keben.app.core.models.InviteCode
import com.keben.app.core.models.OccurredAtFormatter
import com.keben.app.core.models.School
import com.keben.app.core.models.SchoolLevel
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.models.UpdateSchoolRequest
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.PrivateClipboard
import java.io.IOException
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private const val SCHOOLS_DEFAULT_SLA_ORANGE_MINS = 240
private const val SCHOOLS_DEFAULT_SLA_YELLOW_MINS = 1440
private const val SCHOOLS_DEFAULT_INVITE_MAX_USES = 500
private const val SCHOOLS_DEFAULT_INVITE_EXPIRES_DAYS = 90
private const val SCHOOLS_MAX_SLA_MINS = 43_200
private const val SCHOOLS_MAX_INVITE_USES = 100_000
private const val SCHOOLS_MAX_INVITE_EXPIRES_DAYS = 3_650
private const val SCHOOLS_MAX_NAME_SCALARS = 120
private const val SCHOOLS_MAX_CODE_SCALARS = 64
private const val SCHOOLS_MAX_CONTENT_WIDTH_DP = 960
private const val SCHOOLS_ACCESSIBILITY_FONT_SCALE = 1.5f

private val SCHOOLS_ORANGE_SLA_PRESETS = StableList(listOf(120, 240, 360))
private val SCHOOLS_YELLOW_SLA_PRESETS = StableList(listOf(720, 1440, 2880))
private val schoolsWhitespaceRegex = Regex("\\s")
private val schoolsDigitsOnlyRegex = Regex("^\\d+$")
private val schoolsExpiryDateFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("dd/MM/yyyy", Locale.ROOT)

private enum class InviteVisualTone {
    ACTIVE,
    EXHAUSTED,
    EXPIRED,
}

@Immutable
private data class InviteStatusInfo(
    val label: String,
    val tone: InviteVisualTone,
)

@Immutable
private data class IndexedSchoolInvite(
    val invite: InviteCode,
    val expiresMillis: Long?,
    val formattedExpiry: String,
    val usageFraction: Float,
    val normalizedCode: String,
)

@Immutable
private sealed class ActiveAdminSchoolSheet {
    data object CreateSchool : ActiveAdminSchoolSheet()

    data class EditSchool(val school: School) : ActiveAdminSchoolSheet()

    data class IssueInvite(
        val schoolId: String,
        val schoolName: String,
    ) : ActiveAdminSchoolSheet()
}

private sealed class ParsedInviteValidation {
    data class Invalid(val message: String) : ParsedInviteValidation()

    data class Valid(
        val code: String?,
        val maxUses: Int,
        val expiresDays: Int,
    ) : ParsedInviteValidation()
}

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
internal fun AdminSchoolsScreen(
    session: AuthSession,
    appState: AppState,
    schools: StableList<School>,
    onSchoolsChanged: (List<School>) -> Unit,
    refreshNonce: Int,
    modifier: Modifier = Modifier,
    schoolsLoading: Boolean = false,
    onLoadingChanged: (Boolean) -> Unit = {},
    tabMemory: StaffPortalTabMemory? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val view = LocalView.current
    val density = LocalDensity.current
    val isAccessibilityFontScale = density.fontScale >= SCHOOLS_ACCESSIBILITY_FONT_SCALE
    val bottomContentInset = LocalStaffContentBottomInset.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnSchoolsChanged by rememberUpdatedState(onSchoolsChanged)
    val currentOnLoadingChanged by rememberUpdatedState(onLoadingChanged)
    val currentSchools by rememberUpdatedState(schools)

    val scopedSchoolId = session.schoolId?.trim().orEmpty()
    val isGlobalAdmin = scopedSchoolId.isEmpty()

    var invites by remember { mutableStateOf<List<InviteCode>>(emptyList()) }
    var loadingInvites by remember { mutableStateOf(true) }
    var refreshingSchools by remember { mutableStateOf(false) }
    var isPullRefreshing by remember { mutableStateOf(false) }
    var invitesError by remember { mutableStateOf<String?>(null) }
    var localReloadNonce by remember { mutableIntStateOf(0) }

    var levelFilter by rememberSaveable { mutableStateOf("") }
    var hideInactiveInvites by rememberSaveable { mutableStateOf(false) }
    var searchQuery by rememberSaveable { mutableStateOf("") }

    var activeSheet by remember { mutableStateOf<ActiveAdminSchoolSheet?>(null) }
    var sheetSubmitting by remember { mutableStateOf(false) }
    var sheetError by remember { mutableStateOf<String?>(null) }
    var localCreatedBanner by remember { mutableStateOf<StaffCreatedInviteBanner?>(null) }
    val createdBanner = tabMemory?.createdInviteBanner ?: localCreatedBanner
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }

    fun updateCreatedBanner(next: StaffCreatedInviteBanner?) {
        if (tabMemory != null) {
            tabMemory.createdInviteBanner = next
        } else {
            localCreatedBanner = next
        }
    }

    LaunchedEffect(session.userId, session.schoolId, refreshNonce, localReloadNonce) {
        loadingInvites = true
        invitesError = null
        try {
            val loaded = runAdminSchoolsRequest(appState, session) { auth ->
                appState.api.listAdminInvites(
                    auth = auth,
                    schoolId = session.schoolId?.trim()?.ifEmpty { null },
                )
            }
            invites = loaded
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            invitesError = error.message
        } catch (error: IOException) {
            invitesError = appState.networkErrorMessage(error)
        } catch (_: Exception) {
            invitesError = "Không tải được danh sách mã mời."
        } finally {
            loadingInvites = false
        }
    }

    val isRefreshing = loadingInvites || refreshingSchools

    LaunchedEffect(isRefreshing) {
        currentOnLoadingChanged(isRefreshing)
        if (!isRefreshing) {
            isPullRefreshing = false
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            currentOnLoadingChanged(false)
        }
    }

    val nowMillis = remember(invites, hideInactiveInvites, refreshNonce, localReloadNonce) {
        System.currentTimeMillis()
    }

    val invitesBySchool = remember(invites) {
        val grouped = HashMap<String, MutableList<IndexedSchoolInvite>>()
        for (invite in invites) {
            val expiresInstant = CaseTextFormat.parseTimestamp(invite.expiresAt)
            val expiresMillis = expiresInstant?.toEpochMilli()
            val formattedExpiry = if (expiresInstant != null) {
                schoolsExpiryDateFormatter.format(expiresInstant.atZone(OccurredAtFormatter.vietnamZone))
            } else {
                invite.expiresAt.trim().ifEmpty { "—" }
            }
            val usageFraction = if (invite.maxUses > 0) {
                min(1f, invite.usedCount.toFloat() / invite.maxUses.toFloat()).coerceAtLeast(0f)
            } else {
                0f
            }
            val entry = IndexedSchoolInvite(
                invite = invite,
                expiresMillis = expiresMillis,
                formattedExpiry = formattedExpiry,
                usageFraction = usageFraction,
                normalizedCode = StaffPortalHelpers.normalizeSearchText(invite.code),
            )
            grouped.getOrPut(invite.schoolId) { ArrayList() }.add(entry)
        }
        grouped.mapValues { (_, items) -> StableList(items) }
    }

    val normalizedSchoolMetadataById = remember(schools) {
        val index = HashMap<String, String>(schools.size * 2)
        for (school in schools) {
            val metadata = buildString {
                append(school.name)
                append(' ')
                append(school.id)
                append(' ')
                append(school.level)
            }
            index[school.id] = StaffPortalHelpers.normalizeSearchText(metadata)
        }
        index
    }

    val normalizedQuery = remember(searchQuery) {
        StaffPortalHelpers.normalizeSearchText(searchQuery.trim())
    }

    val displayedSchools = remember(
        schools,
        normalizedSchoolMetadataById,
        invitesBySchool,
        levelFilter,
        hideInactiveInvites,
        normalizedQuery,
        nowMillis,
        isGlobalAdmin,
    ) {
        if (levelFilter.isEmpty() && normalizedQuery.isEmpty()) {
            schools
        } else {
            schools.filter { school ->
                if (levelFilter.isNotEmpty() && !school.level.equals(levelFilter, ignoreCase = true)) {
                    return@filter false
                }
                if (normalizedQuery.isEmpty()) {
                    return@filter true
                }
                if (isGlobalAdmin) {
                    val normalizedSchoolMetadata = normalizedSchoolMetadataById[school.id].orEmpty()
                    if (normalizedSchoolMetadata.contains(normalizedQuery)) {
                        return@filter true
                    }
                }
                val schoolInvites = invitesBySchool[school.id].orEmpty()
                schoolInvites.any { item ->
                    val isVisibleInvite = !hideInactiveInvites ||
                        resolveInviteStatus(item.invite, item.expiresMillis, nowMillis).tone == InviteVisualTone.ACTIVE
                    isVisibleInvite && item.normalizedCode.contains(normalizedQuery)
                }
            }
        }
    }

    fun copyInviteCode(code: String) {
        PrivateClipboard.copy(context = context, text = code)
        AppHaptics.success(view)
        statusToast = StatusToastData(
            message = "Đã sao chép mã mời $code",
            tone = StatusToastTone.SUCCESS,
        )
    }

    fun refreshDirectory(fromPull: Boolean = false) {
        if (loadingInvites || refreshingSchools) {
            return
        }
        AppHaptics.selection(view)
        if (fromPull) {
            isPullRefreshing = true
        }
        localReloadNonce += 1
        refreshingSchools = true
        coroutineScope.launch {
            try {
                val refreshed = runAdminSchoolsRequest(appState, session) { auth ->
                    appState.api.listAdminSchools(auth)
                }
                currentOnSchoolsChanged(refreshed)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
                statusToast = StatusToastData(
                    message = "Không tải lại được danh sách trường.",
                    tone = StatusToastTone.WARNING,
                )
            } finally {
                refreshingSchools = false
            }
        }
    }

    fun submitCreateSchool(request: CreateSchoolRequest) {
        if (sheetSubmitting) {
            return
        }
        sheetSubmitting = true
        sheetError = null
        coroutineScope.launch {
            try {
                val created = runAdminSchoolsRequest(appState, session) { auth ->
                    appState.api.createAdminSchool(auth = auth, request = request)
                }
                invites = listOf(created.inviteCode) + invites.filterNot { item ->
                    item.code == created.inviteCode.code
                }
                val updatedSchools = try {
                    runAdminSchoolsRequest(appState, session) { auth ->
                        appState.api.listAdminSchools(auth)
                    }
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (_: Exception) {
                    listOf(created.school) + currentSchools.filterNot { item ->
                        item.id == created.school.id
                    }
                }
                currentOnSchoolsChanged(updatedSchools)
                activeSheet = null
                updateCreatedBanner(
                    StaffCreatedInviteBanner(
                        message = "Đã thêm ${created.school.name} (${StaffPortalHelpers.formatSchoolLevel(created.school.level)}) và tạo mã mời ban đầu.",
                        inviteCode = created.inviteCode.code,
                    ),
                )
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã thêm trường ${created.school.name}",
                    tone = StatusToastTone.SUCCESS,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                AppHaptics.error(view)
                sheetError = error.message
            } catch (error: IOException) {
                AppHaptics.error(view)
                sheetError = appState.networkErrorMessage(error)
            } catch (_: Exception) {
                AppHaptics.error(view)
                sheetError = "Không thêm được trường học. Vui lòng thử lại."
            } finally {
                sheetSubmitting = false
            }
        }
    }

    fun submitUpdateSchool(schoolId: String, request: UpdateSchoolRequest) {
        if (sheetSubmitting) {
            return
        }
        sheetSubmitting = true
        sheetError = null
        coroutineScope.launch {
            try {
                val updated = runAdminSchoolsRequest(appState, session) { auth ->
                    appState.api.updateAdminSchool(
                        auth = auth,
                        schoolId = schoolId,
                        request = request,
                    )
                }
                val refreshedSchools = try {
                    runAdminSchoolsRequest(appState, session) { auth ->
                        appState.api.listAdminSchools(auth)
                    }
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (_: Exception) {
                    currentSchools.map { item -> if (item.id == updated.id) updated else item }
                }
                currentOnSchoolsChanged(refreshedSchools)
                activeSheet = null
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã lưu thay đổi cho ${updated.name}",
                    tone = StatusToastTone.SUCCESS,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                AppHaptics.error(view)
                sheetError = error.message
            } catch (error: IOException) {
                AppHaptics.error(view)
                sheetError = appState.networkErrorMessage(error)
            } catch (_: Exception) {
                AppHaptics.error(view)
                sheetError = "Không cập nhật được thông tin trường."
            } finally {
                sheetSubmitting = false
            }
        }
    }

    fun submitIssueInvite(
        schoolId: String,
        schoolName: String,
        request: CreateInviteCodeRequest,
    ) {
        if (sheetSubmitting) {
            return
        }
        sheetSubmitting = true
        sheetError = null
        coroutineScope.launch {
            try {
                val created = runAdminSchoolsRequest(appState, session) { auth ->
                    appState.api.createAdminSchoolInvite(
                        auth = auth,
                        schoolId = schoolId,
                        request = request,
                    )
                }
                invites = listOf(created) + invites.filterNot { item -> item.code == created.code }
                activeSheet = null
                updateCreatedBanner(
                    StaffCreatedInviteBanner(
                        message = "Đã tạo mã mời mới cho $schoolName.",
                        inviteCode = created.code,
                    ),
                )
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã tạo mã mời ${created.code}",
                    tone = StatusToastTone.SUCCESS,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                AppHaptics.error(view)
                sheetError = error.message
            } catch (error: IOException) {
                AppHaptics.error(view)
                sheetError = appState.networkErrorMessage(error)
            } catch (_: Exception) {
                AppHaptics.error(view)
                sheetError = "Không tạo được mã mời. Vui lòng thử lại."
            } finally {
                sheetSubmitting = false
            }
        }
    }

    val hasActiveFilters = levelFilter.isNotEmpty() || searchQuery.isNotBlank() || hideInactiveInvites
    val pullToRefreshState = rememberPullToRefreshState()
    val listState = rememberLazyListState()
    val reduceMotion = LocalReduceMotion.current

    LaunchedEffect(createdBanner) {
        if (createdBanner != null) {
            if (reduceMotion) {
                listState.scrollToItem(0)
            } else {
                listState.animateScrollToItem(0)
            }
        }
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceBackground),
    ) {
        PullToRefreshBox(
            isRefreshing = isPullRefreshing,
            onRefresh = { refreshDirectory(fromPull = true) },
            state = pullToRefreshState,
            modifier = Modifier.fillMaxSize(),
            indicator = {
                PullToRefreshDefaults.Indicator(
                    state = pullToRefreshState,
                    isRefreshing = isPullRefreshing,
                    modifier = Modifier.align(Alignment.TopCenter),
                    containerColor = colors.cardBackground,
                    color = colors.accent,
                )
            },
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(
                    start = AppLayout.compactHorizontal,
                    top = AppLayout.pageTop,
                    end = AppLayout.compactHorizontal,
                    bottom = AppLayout.pageBottom + bottomContentInset,
                ),
                verticalArrangement = Arrangement.spacedBy(AppLayout.itemSpacing),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                item(key = "schools_header") {
                    Column(
                        modifier = Modifier
                            .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(
                                text = "Trường học & mã mời",
                                style = typography.title2,
                                color = colors.textPrimary,
                                modifier = Modifier.semantics { heading() },
                            )
                            Text(
                                text = if (isGlobalAdmin) {
                                    "Thêm trường học, cấu hình hạn phản hồi SLA và cấp mã mời học sinh."
                                } else {
                                    "Xem thông tin trường phụ trách và cấp mã mời cho học sinh."
                                },
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }

                        if (isGlobalAdmin) {
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                ProminentCapsuleButton(
                                    text = "Thêm trường học",
                                    onClick = {
                                        AppHaptics.selection(view)
                                        sheetError = null
                                        activeSheet = ActiveAdminSchoolSheet.CreateSchool
                                    },
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_plus),
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                )
                            }
                        }
                    }
                }

                val activeBanner = createdBanner
                if (activeBanner != null) {
                    item(key = "schools_created_banner") {
                        OneTimeInviteBannerCard(
                            banner = activeBanner,
                            onCopy = { copyInviteCode(activeBanner.inviteCode) },
                            onDismiss = { updateCreatedBanner(null) },
                            modifier = Modifier
                                .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        )
                    }
                }

                if (invitesError != null) {
                    item(key = "schools_invites_error") {
                        NoticeBanner(
                            message = invitesError.orEmpty(),
                            tint = colors.statusCritical,
                            iconRes = R.drawable.ic_keben_warning,
                            actionLabel = "Thử lại",
                            onAction = {
                                AppHaptics.selection(view)
                                localReloadNonce += 1
                            },
                            modifier = Modifier
                                .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth()
                                .semantics {
                                    liveRegion = LiveRegionMode.Assertive
                                },
                        )
                    }
                }

                item(key = "schools_filters") {
                    AppCard(
                        modifier = Modifier
                            .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                            .fillMaxWidth(),
                        padding = PaddingValues(AppLayout.compactCardPadding),
                    ) {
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
                                    text = "Danh sách trường học",
                                    style = typography.bodySemibold,
                                    color = colors.textPrimary,
                                    modifier = Modifier.semantics { heading() },
                                )
                                Text(
                                    text = "${displayedSchools.size}/${schools.size} trường",
                                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                                    color = colors.textSecondary,
                                )
                            }

                            AppInputField(
                                value = searchQuery,
                                onValueChange = { next -> searchQuery = next },
                                placeholder = if (isGlobalAdmin) {
                                    "Tìm tên trường, mã trường, mã mời…"
                                } else {
                                    "Tìm mã mời…"
                                },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .semantics {
                                        contentDescription = "Tìm kiếm trường học hoặc mã mời"
                                    },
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
                                            onClick = { searchQuery = "" },
                                            modifier = Modifier.size(AppLayout.minTouchTarget),
                                        ) {
                                            Icon(
                                                imageVector = Icons.Rounded.Clear,
                                                contentDescription = "Xóa từ khóa tìm kiếm",
                                                modifier = Modifier.size(18.dp),
                                            )
                                        }
                                    }
                                } else {
                                    null
                                },
                            )

                            if (isGlobalAdmin) {
                                FlowRow(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    SchoolFilterChip(
                                        label = "Tất cả",
                                        isSelected = levelFilter.isEmpty(),
                                        onClick = {
                                            AppHaptics.selection(view)
                                            levelFilter = ""
                                        },
                                    )
                                    SchoolFilterChip(
                                        label = SchoolLevel.THPT.label,
                                        isSelected = levelFilter == SchoolLevel.THPT.rawValue,
                                        onClick = {
                                            AppHaptics.selection(view)
                                            levelFilter = if (levelFilter == SchoolLevel.THPT.rawValue) {
                                                ""
                                            } else {
                                                SchoolLevel.THPT.rawValue
                                            }
                                        },
                                    )
                                    SchoolFilterChip(
                                        label = SchoolLevel.THCS.label,
                                        isSelected = levelFilter == SchoolLevel.THCS.rawValue,
                                        onClick = {
                                            AppHaptics.selection(view)
                                            levelFilter = if (levelFilter == SchoolLevel.THCS.rawValue) {
                                                ""
                                            } else {
                                                SchoolLevel.THCS.rawValue
                                            }
                                        },
                                    )
                                }
                            }

                            Surface(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                    .clip(RoundedCornerShape(AppLayout.inputCornerRadius))
                                    .toggleable(
                                        value = hideInactiveInvites,
                                        role = Role.Switch,
                                        onValueChange = { checked ->
                                            AppHaptics.selection(view)
                                            hideInactiveInvites = checked
                                        },
                                    )
                                    .semantics(mergeDescendants = true) {
                                        stateDescription = if (hideInactiveInvites) "Đang ẩn" else "Đang hiện tất cả"
                                    },
                                shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                                color = colors.inputBackground,
                                border = BorderStroke(1.dp, colors.cardStroke),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 14.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    Text(
                                        text = "Ẩn mã hết hạn / hết lượt",
                                        style = typography.detailMedium,
                                        color = colors.textPrimary,
                                        modifier = Modifier.weight(1f),
                                    )
                                    Switch(
                                        checked = hideInactiveInvites,
                                        onCheckedChange = null,
                                        colors = SwitchDefaults.colors(
                                            checkedThumbColor = colors.onProminent,
                                            checkedTrackColor = colors.prominentAccentFill,
                                            checkedBorderColor = colors.prominentAccentFill,
                                            uncheckedThumbColor = colors.textSecondary,
                                            uncheckedTrackColor = colors.pillTrackBackground,
                                            uncheckedBorderColor = colors.inputStroke,
                                        ),
                                    )
                                }
                            }
                        }
                    }
                }

                if ((schoolsLoading || loadingInvites) && schools.isEmpty()) {
                    item(key = "schools_loading") {
                        AppCard(
                            modifier = Modifier
                                .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 24.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                RunningShield(size = 64.dp)
                                Text(
                                    text = "Đang tải danh sách trường và mã mời…",
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                )
                            }
                        }
                    }
                } else if (displayedSchools.isEmpty()) {
                    item(key = "schools_empty") {
                        AppCard(
                            modifier = Modifier
                                .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 18.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Text(
                                    text = if (schools.isEmpty()) {
                                        if (isGlobalAdmin) {
                                            "Chưa có trường học nào. Nhấn \"Thêm trường học\" để bắt đầu."
                                        } else {
                                            "Chưa có thông tin trường phụ trách."
                                        }
                                    } else {
                                        "Không tìm thấy trường hoặc mã mời khớp bộ lọc."
                                    },
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                    textAlign = TextAlign.Center,
                                )
                                if (schools.isNotEmpty() && hasActiveFilters) {
                                    SecondaryCapsuleButton(
                                        text = "Xóa bộ lọc",
                                        onClick = {
                                            AppHaptics.selection(view)
                                            levelFilter = ""
                                            hideInactiveInvites = false
                                            searchQuery = ""
                                        },
                                    )
                                }
                            }
                        }
                    }
                } else {
                    items(
                        items = displayedSchools,
                        key = { school -> school.id },
                        contentType = { "admin_school_card" },
                    ) { school ->
                        val allSchoolInvites = invitesBySchool[school.id] ?: StableList()
                        AdminSchoolDirectoryCard(
                            school = school,
                            allSchoolInvites = allSchoolInvites,
                            normalizedQuery = normalizedQuery,
                            hideInactiveInvites = hideInactiveInvites,
                            loadingInvites = loadingInvites,
                            invitesEmpty = invites.isEmpty(),
                            invitesError = invitesError,
                            isGlobalAdmin = isGlobalAdmin,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            nowMillis = nowMillis,
                            onIssueInvite = {
                                AppHaptics.selection(view)
                                sheetError = null
                                activeSheet = ActiveAdminSchoolSheet.IssueInvite(
                                    schoolId = school.id,
                                    schoolName = school.name,
                                )
                            },
                            onEditSchool = {
                                AppHaptics.selection(view)
                                sheetError = null
                                activeSheet = ActiveAdminSchoolSheet.EditSchool(school)
                            },
                            onCopyInvite = { code -> copyInviteCode(code) },
                            modifier = Modifier
                                .widthIn(max = SCHOOLS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        )
                    }
                }
            }
        }

        StatusToastHost(
            toast = statusToast,
            onDismiss = { statusToast = null },
            modifier = Modifier.align(Alignment.TopCenter),
        )
    }

    when (val sheet = activeSheet) {
        ActiveAdminSchoolSheet.CreateSchool -> {
            CreateSchoolModalSheet(
                isSubmitting = sheetSubmitting,
                errorMessage = sheetError,
                onClearError = { sheetError = null },
                onSubmit = { request -> submitCreateSchool(request) },
                onDismiss = {
                    if (!sheetSubmitting) {
                        activeSheet = null
                        sheetError = null
                    }
                },
            )
        }

        is ActiveAdminSchoolSheet.EditSchool -> {
            EditSchoolModalSheet(
                school = sheet.school,
                isSubmitting = sheetSubmitting,
                errorMessage = sheetError,
                onClearError = { sheetError = null },
                onSubmit = { request -> submitUpdateSchool(sheet.school.id, request) },
                onDismiss = {
                    if (!sheetSubmitting) {
                        activeSheet = null
                        sheetError = null
                    }
                },
            )
        }

        is ActiveAdminSchoolSheet.IssueInvite -> {
            IssueInviteModalSheet(
                schoolId = sheet.schoolId,
                schoolName = sheet.schoolName,
                isSubmitting = sheetSubmitting,
                errorMessage = sheetError,
                onClearError = { sheetError = null },
                onSubmit = { request ->
                    submitIssueInvite(
                        schoolId = sheet.schoolId,
                        schoolName = sheet.schoolName,
                        request = request,
                    )
                },
                onDismiss = {
                    if (!sheetSubmitting) {
                        activeSheet = null
                        sheetError = null
                    }
                },
            )
        }

        null -> Unit
    }
}

@Composable
private fun OneTimeInviteBannerCard(
    banner: StaffCreatedInviteBanner,
    onCopy: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .semantics {
                liveRegion = LiveRegionMode.Polite
            },
        shape = RoundedCornerShape(16.dp),
        color = colors.laneGreen.copy(alpha = 0.11f),
        border = BorderStroke(1.dp, colors.laneGreen.copy(alpha = 0.35f)),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 16.dp, top = 12.dp, end = 6.dp, bottom = 14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_check_circle),
                    contentDescription = null,
                    tint = colors.laneGreen,
                    modifier = Modifier
                        .padding(top = 2.dp)
                        .size(18.dp),
                )
                Text(
                    text = banner.message,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                    modifier = Modifier.weight(1f),
                )
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_close),
                        contentDescription = "Đóng thông báo mã mời",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(end = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Surface(
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                    color = colors.cardBackground,
                    border = BorderStroke(1.dp, colors.cardStroke),
                ) {
                    SelectionContainer {
                        Text(
                            text = banner.inviteCode,
                            style = typography.action.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        )
                    }
                }
                SecondaryCapsuleButton(
                    text = "Sao chép mã",
                    onClick = onCopy,
                    tint = colors.laneGreen,
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_copy),
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                    },
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AdminSchoolDirectoryCard(
    school: School,
    allSchoolInvites: StableList<IndexedSchoolInvite>,
    normalizedQuery: String,
    hideInactiveInvites: Boolean,
    loadingInvites: Boolean,
    invitesEmpty: Boolean,
    invitesError: String?,
    isGlobalAdmin: Boolean,
    isAccessibilityFontScale: Boolean,
    nowMillis: Long,
    onIssueInvite: () -> Unit,
    onEditSchool: () -> Unit,
    onCopyInvite: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    val activeScopedInvites = remember(allSchoolInvites, hideInactiveInvites, nowMillis) {
        if (hideInactiveInvites) {
            allSchoolInvites.filter { item ->
                resolveInviteStatus(item.invite, item.expiresMillis, nowMillis).tone == InviteVisualTone.ACTIVE
            }
        } else {
            allSchoolInvites
        }
    }

    val schoolMatchesQuery = remember(school, normalizedQuery) {
        normalizedQuery.isEmpty() ||
            StaffPortalHelpers.normalizeSearchText("${school.name} ${school.id} ${school.level}")
                .contains(normalizedQuery)
    }

    val visibleInvites = remember(activeScopedInvites, normalizedQuery, schoolMatchesQuery) {
        if (normalizedQuery.isNotEmpty() && !schoolMatchesQuery) {
            activeScopedInvites.filter { item ->
                StaffPortalHelpers.normalizeSearchText(item.invite.code).contains(normalizedQuery)
            }
        } else {
            activeScopedInvites
        }
    }

    val levelLabel = StaffPortalHelpers.formatSchoolLevel(school.level)
    val slaText = "SLA Cam ${formatDurationMinutesShort(school.slaOrangeMins)} · Vàng ${formatDurationMinutesShort(school.slaYellowMins)}"

    AppCard(
        modifier = modifier,
        padding = PaddingValues(AppLayout.compactCardPadding),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = school.name,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                        modifier = Modifier.weight(1f),
                    )
                    Surface(
                        shape = CircleShape,
                        color = colors.accent.copy(alpha = 0.14f),
                        border = BorderStroke(1.dp, colors.accent.copy(alpha = 0.28f)),
                    ) {
                        Text(
                            text = levelLabel,
                            style = typography.captionBold,
                            color = colors.accentText,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                    }
                }

                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Surface(
                        shape = RoundedCornerShape(8.dp),
                        color = colors.pillTrackBackground,
                    ) {
                        Text(
                            text = school.id,
                            style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                        )
                    }
                    Text(
                        text = slaText,
                        style = typography.caption.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        modifier = Modifier.align(Alignment.CenterVertically),
                    )
                }
            }

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SecondaryCapsuleButton(
                    text = "Tạo mã mời",
                    onClick = onIssueInvite,
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_plus),
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                    },
                )
                if (isGlobalAdmin) {
                    SecondaryCapsuleButton(
                        text = "Sửa",
                        onClick = onEditSchool,
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_edit),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )
                }
            }

            HorizontalDivider(color = colors.cardStroke)

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = "Mã mời học sinh",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                Text(
                    text = if (loadingInvites && invitesEmpty) {
                        "Đang tải…"
                    } else {
                        "${visibleInvites.size} mã"
                    },
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }

            when {
                loadingInvites && invitesEmpty -> {
                    Text(
                        text = "Đang tải danh sách mã mời…",
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                }

                invitesError != null && invitesEmpty -> {
                    Text(
                        text = "Không tải được danh sách mã mời.",
                        style = typography.caption,
                        color = colors.statusCritical,
                    )
                }

                visibleInvites.isEmpty() -> {
                    Text(
                        text = when {
                            normalizedQuery.isNotEmpty() && !schoolMatchesQuery ->
                                "Không tìm thấy mã mời khớp từ khóa."
                            hideInactiveInvites && allSchoolInvites.isNotEmpty() ->
                                "Không có mã mời đang hoạt động."
                            else -> "Chưa có mã mời nào."
                        },
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                }

                else -> {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        for (entry in visibleInvites) {
                            val status = resolveInviteStatus(
                                invite = entry.invite,
                                expiresMillis = entry.expiresMillis,
                                nowMillis = nowMillis,
                            )
                            SchoolInviteRowCard(
                                entry = entry,
                                status = status,
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                onCopy = { onCopyInvite(entry.invite.code) },
                            )
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SchoolInviteRowCard(
    entry: IndexedSchoolInvite,
    status: InviteStatusInfo,
    isAccessibilityFontScale: Boolean,
    onCopy: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val toneColor = inviteToneColor(status.tone, colors)

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(AppLayout.inputCornerRadius),
        color = colors.inputBackground,
        border = BorderStroke(1.dp, colors.cardStroke),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (isAccessibilityFontScale) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    InviteCodeIdentityBlock(
                        entry = entry,
                        status = status,
                        toneColor = toneColor,
                    )
                    SecondaryCapsuleButton(
                        text = "Sao chép",
                        onClick = onCopy,
                        modifier = Modifier.semantics {
                            contentDescription = "Sao chép mã mời ${entry.invite.code}"
                        },
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_copy),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    InviteCodeIdentityBlock(
                        entry = entry,
                        status = status,
                        toneColor = toneColor,
                        modifier = Modifier.weight(1f),
                    )
                    SecondaryCapsuleButton(
                        text = "Sao chép",
                        onClick = onCopy,
                        modifier = Modifier.semantics {
                            contentDescription = "Sao chép mã mời ${entry.invite.code}"
                        },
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

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "${entry.invite.usedCount}/${entry.invite.maxUses} lượt",
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
                Text(
                    text = "HSD ${entry.formattedExpiry}",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }

            Canvas(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(6.dp)
                    .semantics { hideFromAccessibility() },
            ) {
                val radius = CornerRadius(size.height * 0.5f, size.height * 0.5f)
                drawRoundRect(
                    color = colors.pillTrackBackground,
                    topLeft = Offset.Zero,
                    size = size,
                    cornerRadius = radius,
                )
                if (entry.usageFraction > 0f) {
                    val fillWidth = max(size.height, size.width * entry.usageFraction)
                        .coerceAtMost(size.width)
                    drawRoundRect(
                        color = toneColor,
                        topLeft = Offset.Zero,
                        size = Size(fillWidth, size.height),
                        cornerRadius = radius,
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun InviteCodeIdentityBlock(
    entry: IndexedSchoolInvite,
    status: InviteStatusInfo,
    toneColor: Color,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    FlowRow(
        modifier = modifier,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Text(
            text = entry.invite.code,
            style = typography.detailBold.copy(fontFeatureSettings = "tnum"),
            color = colors.textPrimary,
            modifier = Modifier.align(Alignment.CenterVertically),
        )
        Surface(
            shape = CircleShape,
            color = toneColor.copy(alpha = 0.14f),
            border = BorderStroke(1.dp, toneColor.copy(alpha = 0.28f)),
        ) {
            Text(
                text = status.label,
                style = typography.caption2Semibold,
                color = toneColor,
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
            )
        }
    }
}

@Composable
private fun SchoolFilterChip(
    label: String,
    isSelected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        onClick = onClick,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics {
                role = Role.RadioButton
                selected = isSelected
                stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
            },
        shape = CircleShape,
        color = if (isSelected) colors.prominentAccentFill else colors.inputBackground,
        contentColor = if (isSelected) colors.onProminent else colors.textPrimary,
        border = BorderStroke(
            width = 1.dp,
            color = if (isSelected) colors.prominentAccentFill else colors.inputStroke,
        ),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (isSelected) {
                Icon(
                    imageVector = Icons.Rounded.Check,
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
            }
            Text(
                text = label,
                style = typography.detailSemibold,
                maxLines = 1,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CreateSchoolModalSheet(
    isSubmitting: Boolean,
    errorMessage: String?,
    onClearError: () -> Unit,
    onSubmit: (CreateSchoolRequest) -> Unit,
    onDismiss: () -> Unit,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnSubmit by rememberUpdatedState(onSubmit)

    var schoolName by remember { mutableStateOf("") }
    var level by remember { mutableStateOf(SchoolLevel.THPT) }
    var slaOrangeInput by remember { mutableStateOf(SCHOOLS_DEFAULT_SLA_ORANGE_MINS.toString()) }
    var slaYellowInput by remember { mutableStateOf(SCHOOLS_DEFAULT_SLA_YELLOW_MINS.toString()) }
    var inviteCodeInput by remember { mutableStateOf("") }
    var maxUsesInput by remember { mutableStateOf(SCHOOLS_DEFAULT_INVITE_MAX_USES.toString()) }
    var expiresDaysInput by remember { mutableStateOf(SCHOOLS_DEFAULT_INVITE_EXPIRES_DAYS.toString()) }
    var localError by remember { mutableStateOf<String?>(null) }

    val displayedError = localError ?: errorMessage

    fun clearErrors() {
        localError = null
        onClearError()
    }

    fun handleConfirm() {
        if (isSubmitting) {
            return
        }
        val trimmedName = schoolName.trim()
        if (trimmedName.isEmpty()) {
            localError = "Vui lòng nhập tên trường."
            return
        }
        if (CaseTextFormat.unicodeScalarCount(trimmedName) > SCHOOLS_MAX_NAME_SCALARS) {
            localError = "Tên trường tối đa 120 ký tự."
            return
        }
        val slaOrange = parseSchoolPositiveInt(slaOrangeInput)
        val slaYellow = parseSchoolPositiveInt(slaYellowInput)
        if (
            slaOrange == null ||
            slaOrange > SCHOOLS_MAX_SLA_MINS ||
            slaYellow == null ||
            slaYellow > SCHOOLS_MAX_SLA_MINS
        ) {
            localError = "Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút."
            return
        }
        if (slaOrange > slaYellow) {
            localError = "Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng."
            return
        }
        val inviteValidation = validateInviteFormInputs(
            rawCode = inviteCodeInput,
            rawMaxUses = maxUsesInput,
            rawExpiresDays = expiresDaysInput,
        )
        if (inviteValidation is ParsedInviteValidation.Invalid) {
            localError = inviteValidation.message
            return
        }
        val validInvite = inviteValidation as ParsedInviteValidation.Valid
        focusManager.clearFocus()
        clearErrors()
        AppHaptics.mediumImpact(view)
        currentOnSubmit(
            CreateSchoolRequest(
                name = trimmedName,
                level = level,
                slaOrangeMins = slaOrange,
                slaYellowMins = slaYellow,
                inviteCode = validInvite.code,
                maxUses = validInvite.maxUses,
                expiresDays = validInvite.expiresDays,
            ),
        )
    }

    AdminSchoolModalScaffold(
        title = "Thêm trường học",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang thêm trường…" else "Thêm trường học",
                onClick = { handleConfirm() },
                enabled = !isSubmitting,
                loading = isSubmitting,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_plus),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        },
    ) {
        val colors = KeBenTheme.colors
        val typography = KeBenTheme.typography

        if (!displayedError.isNullOrBlank()) {
            NoticeBanner(
                message = displayedError,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Tên trường",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            AppInputField(
                value = schoolName,
                onValueChange = { raw ->
                    clearErrors()
                    schoolName = CaseTextFormat.truncateUnicodeScalars(raw, SCHOOLS_MAX_NAME_SCALARS)
                },
                placeholder = "vd. THPT Chu Văn An",
                enabled = !isSubmitting,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Tên trường" },
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Cấp học",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                for (candidate in listOf(SchoolLevel.THCS, SchoolLevel.THPT)) {
                    SchoolFilterChip(
                        label = candidate.label,
                        isSelected = level == candidate,
                        onClick = {
                            if (!isSubmitting) {
                                AppHaptics.selection(view)
                                level = candidate
                            }
                        },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }

        SlaMinutesInputSection(
            label = "SLA Cam (phút)",
            value = slaOrangeInput,
            presets = SCHOOLS_ORANGE_SLA_PRESETS,
            enabled = !isSubmitting,
            onValueChange = { next ->
                clearErrors()
                slaOrangeInput = next
            },
        )

        SlaMinutesInputSection(
            label = "SLA Vàng (phút)",
            value = slaYellowInput,
            presets = SCHOOLS_YELLOW_SLA_PRESETS,
            enabled = !isSubmitting,
            onValueChange = { next ->
                clearErrors()
                slaYellowInput = next
            },
        )

        HorizontalDivider(color = colors.cardStroke)

        Text(
            text = "Mã mời ban đầu",
            style = typography.detailSemibold,
            color = colors.accentText,
        )

        InviteFieldsSection(
            code = inviteCodeInput,
            maxUses = maxUsesInput,
            expiresDays = expiresDaysInput,
            enabled = !isSubmitting,
            onCodeChange = { next ->
                clearErrors()
                inviteCodeInput = CaseTextFormat.truncateUnicodeScalars(next, SCHOOLS_MAX_CODE_SCALARS)
            },
            onMaxUsesChange = { next ->
                clearErrors()
                maxUsesInput = next
            },
            onExpiresDaysChange = { next ->
                clearErrors()
                expiresDaysInput = next
            },
        )
    }
}

@Composable
private fun EditSchoolModalSheet(
    school: School,
    isSubmitting: Boolean,
    errorMessage: String?,
    onClearError: () -> Unit,
    onSubmit: (UpdateSchoolRequest) -> Unit,
    onDismiss: () -> Unit,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnSubmit by rememberUpdatedState(onSubmit)

    var schoolName by remember(school.id) { mutableStateOf(school.name) }
    var level by remember(school.id) { mutableStateOf(SchoolLevel.fromRaw(school.level)) }
    var slaOrangeInput by remember(school.id) { mutableStateOf(school.slaOrangeMins.toString()) }
    var slaYellowInput by remember(school.id) { mutableStateOf(school.slaYellowMins.toString()) }
    var localError by remember(school.id) { mutableStateOf<String?>(null) }

    val displayedError = localError ?: errorMessage

    fun clearErrors() {
        localError = null
        onClearError()
    }

    fun handleConfirm() {
        if (isSubmitting) {
            return
        }
        val trimmedName = schoolName.trim()
        if (trimmedName.isEmpty() || CaseTextFormat.unicodeScalarCount(trimmedName) > SCHOOLS_MAX_NAME_SCALARS) {
            localError = "Tên trường từ 1 đến 120 ký tự."
            return
        }
        val slaOrange = parseSchoolPositiveInt(slaOrangeInput)
        val slaYellow = parseSchoolPositiveInt(slaYellowInput)
        if (
            slaOrange == null ||
            slaOrange > SCHOOLS_MAX_SLA_MINS ||
            slaYellow == null ||
            slaYellow > SCHOOLS_MAX_SLA_MINS
        ) {
            localError = "Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút."
            return
        }
        if (slaOrange > slaYellow) {
            localError = "Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng."
            return
        }
        focusManager.clearFocus()
        clearErrors()
        AppHaptics.mediumImpact(view)
        currentOnSubmit(
            UpdateSchoolRequest(
                name = trimmedName,
                level = level,
                slaOrangeMins = slaOrange,
                slaYellowMins = slaYellow,
            ),
        )
    }

    AdminSchoolModalScaffold(
        title = "Chỉnh sửa trường học",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang lưu thay đổi…" else "Lưu thay đổi",
                onClick = { handleConfirm() },
                enabled = !isSubmitting,
                loading = isSubmitting,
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

        if (!displayedError.isNullOrBlank()) {
            NoticeBanner(
                message = displayedError,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Tên trường",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            AppInputField(
                value = schoolName,
                onValueChange = { raw ->
                    clearErrors()
                    schoolName = CaseTextFormat.truncateUnicodeScalars(raw, SCHOOLS_MAX_NAME_SCALARS)
                },
                placeholder = "Tên trường",
                enabled = !isSubmitting,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Tên trường" },
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Cấp học",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                for (candidate in listOf(SchoolLevel.THCS, SchoolLevel.THPT)) {
                    SchoolFilterChip(
                        label = candidate.label,
                        isSelected = level == candidate,
                        onClick = {
                            if (!isSubmitting) {
                                AppHaptics.selection(view)
                                level = candidate
                            }
                        },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }

        SlaMinutesInputSection(
            label = "SLA Cam (phút)",
            value = slaOrangeInput,
            presets = SCHOOLS_ORANGE_SLA_PRESETS,
            enabled = !isSubmitting,
            onValueChange = { next ->
                clearErrors()
                slaOrangeInput = next
            },
        )

        SlaMinutesInputSection(
            label = "SLA Vàng (phút)",
            value = slaYellowInput,
            presets = SCHOOLS_YELLOW_SLA_PRESETS,
            enabled = !isSubmitting,
            onValueChange = { next ->
                clearErrors()
                slaYellowInput = next
            },
        )
    }
}

@Composable
private fun IssueInviteModalSheet(
    schoolId: String,
    schoolName: String,
    isSubmitting: Boolean,
    errorMessage: String?,
    onClearError: () -> Unit,
    onSubmit: (CreateInviteCodeRequest) -> Unit,
    onDismiss: () -> Unit,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnSubmit by rememberUpdatedState(onSubmit)

    var codeInput by remember(schoolId) { mutableStateOf("") }
    var maxUsesInput by remember(schoolId) {
        mutableStateOf(SCHOOLS_DEFAULT_INVITE_MAX_USES.toString())
    }
    var expiresDaysInput by remember(schoolId) {
        mutableStateOf(SCHOOLS_DEFAULT_INVITE_EXPIRES_DAYS.toString())
    }
    var localError by remember(schoolId) { mutableStateOf<String?>(null) }

    val displayedError = localError ?: errorMessage

    fun clearErrors() {
        localError = null
        onClearError()
    }

    fun handleConfirm() {
        if (isSubmitting) {
            return
        }
        val inviteValidation = validateInviteFormInputs(
            rawCode = codeInput,
            rawMaxUses = maxUsesInput,
            rawExpiresDays = expiresDaysInput,
        )
        if (inviteValidation is ParsedInviteValidation.Invalid) {
            localError = inviteValidation.message
            return
        }
        val valid = inviteValidation as ParsedInviteValidation.Valid
        focusManager.clearFocus()
        clearErrors()
        AppHaptics.mediumImpact(view)
        currentOnSubmit(
            CreateInviteCodeRequest(
                code = valid.code,
                maxUses = valid.maxUses,
                expiresDays = valid.expiresDays,
            ),
        )
    }

    AdminSchoolModalScaffold(
        title = "Tạo mã mời học sinh",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang tạo mã mời…" else "Tạo mã mời",
                onClick = { handleConfirm() },
                enabled = !isSubmitting,
                loading = isSubmitting,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_plus),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        },
    ) {
        val colors = KeBenTheme.colors
        val typography = KeBenTheme.typography

        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(AppLayout.inputCornerRadius),
            color = colors.inputBackground,
            border = BorderStroke(1.dp, colors.cardStroke),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                IconBadge(
                    iconRes = R.drawable.ic_keben_shield,
                    tint = colors.accentText,
                    size = 34.dp,
                )
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = "Áp dụng cho trường",
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                    Text(
                        text = schoolName,
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                    )
                }
            }
        }

        if (!displayedError.isNullOrBlank()) {
            NoticeBanner(
                message = displayedError,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }

        InviteFieldsSection(
            code = codeInput,
            maxUses = maxUsesInput,
            expiresDays = expiresDaysInput,
            enabled = !isSubmitting,
            onCodeChange = { next ->
                clearErrors()
                codeInput = CaseTextFormat.truncateUnicodeScalars(next, SCHOOLS_MAX_CODE_SCALARS)
            },
            onMaxUsesChange = { next ->
                clearErrors()
                maxUsesInput = next
            },
            onExpiresDaysChange = { next ->
                clearErrors()
                expiresDaysInput = next
            },
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SlaMinutesInputSection(
    label: String,
    value: String,
    presets: StableList<Int>,
    enabled: Boolean,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val view = LocalView.current
    val previewText = remember(value) { formatSlaMinutesPreview(value) }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = label,
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            if (previewText != null) {
                Text(
                    text = previewText,
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.accentText,
                )
            }
        }

        AppInputField(
            value = value,
            onValueChange = { raw ->
                val filtered = raw.filter { ch -> ch.isDigit() }
                onValueChange(filtered)
            },
            placeholder = "Nhập số phút",
            enabled = enabled,
            modifier = Modifier
                .fillMaxWidth()
                .semantics { contentDescription = label },
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Number,
                imeAction = ImeAction.Next,
            ),
        )

        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for (preset in presets) {
                val presetText = preset.toString()
                val isSelected = value.trim() == presetText
                Surface(
                    onClick = {
                        if (enabled) {
                            AppHaptics.selection(view)
                            onValueChange(presetText)
                        }
                    },
                    modifier = Modifier
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                        .semantics {
                            role = Role.Button
                            selected = isSelected
                            contentDescription = "Đặt $label là $preset phút (${formatDurationMinutesShort(preset)})"
                        },
                    shape = CircleShape,
                    color = if (isSelected) colors.accent.copy(alpha = 0.16f) else colors.inputBackground,
                    border = BorderStroke(
                        width = 1.dp,
                        color = if (isSelected) colors.accentText else colors.inputStroke,
                    ),
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = "${formatDurationMinutesShort(preset)} ($preset)",
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = if (isSelected) colors.accentText else colors.textPrimary,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun InviteFieldsSection(
    code: String,
    maxUses: String,
    expiresDays: String,
    enabled: Boolean,
    onCodeChange: (String) -> Unit,
    onMaxUsesChange: (String) -> Unit,
    onExpiresDaysChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Mã mời tùy chọn",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            AppInputField(
                value = code,
                onValueChange = onCodeChange,
                placeholder = "Để trống để hệ thống tự tạo",
                enabled = enabled,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Mã mời tùy chọn" },
                keyboardOptions = KeyboardOptions(
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Next,
                ),
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "Số lượt dùng tối đa",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                AppInputField(
                    value = maxUses,
                    onValueChange = { raw -> onMaxUsesChange(raw.filter { ch -> ch.isDigit() }) },
                    placeholder = "500",
                    enabled = enabled,
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics { contentDescription = "Số lượt dùng tối đa" },
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Number,
                        imeAction = ImeAction.Next,
                    ),
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "Hạn dùng (ngày)",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                AppInputField(
                    value = expiresDays,
                    onValueChange = { raw -> onExpiresDaysChange(raw.filter { ch -> ch.isDigit() }) },
                    placeholder = "90",
                    enabled = enabled,
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics { contentDescription = "Hạn dùng tính theo ngày" },
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Number,
                        imeAction = ImeAction.Done,
                    ),
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AdminSchoolModalScaffold(
    title: String,
    isSubmitting: Boolean,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    bottomBar: @Composable () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val isSubmittingState = rememberUpdatedState(isSubmitting)
    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !isSubmittingState.value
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
                    Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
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
                            contentDescription = "Đóng",
                            tint = if (isSubmitting) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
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

private suspend fun <T> runAdminSchoolsRequest(
    appState: AppState,
    session: AuthSession,
    operation: suspend (AuthSession) -> T,
): T {
    return if (appState.currentSession != null) {
        appState.authorized(operation)
    } else {
        operation(session)
    }
}

private fun parseSchoolPositiveInt(raw: String): Int? {
    val trimmed = raw.trim()
    if (!schoolsDigitsOnlyRegex.matches(trimmed)) {
        return null
    }
    val parsed = trimmed.toIntOrNull() ?: return null
    return if (parsed > 0) parsed else null
}

private fun formatDurationMinutesShort(minutes: Int): String {
    if (minutes < 60) {
        return "$minutes phút"
    }
    val hours = minutes / 60
    val remainder = minutes % 60
    return if (remainder > 0) "${hours}g ${remainder}p" else "$hours giờ"
}

private fun formatSlaMinutesPreview(raw: String): String? {
    val parsed = parseSchoolPositiveInt(raw) ?: return null
    if (parsed > SCHOOLS_MAX_SLA_MINS) {
        return null
    }
    if (parsed >= 1440 && parsed % 1440 == 0) {
        val days = parsed / 1440
        return "= ${formatDurationMinutesShort(parsed)} ($days ngày)"
    }
    return "= ${formatDurationMinutesShort(parsed)}"
}

private fun validateInviteFormInputs(
    rawCode: String,
    rawMaxUses: String,
    rawExpiresDays: String,
): ParsedInviteValidation {
    val code = rawCode.trim()
    if (code.isNotEmpty() && schoolsWhitespaceRegex.containsMatchIn(code)) {
        return ParsedInviteValidation.Invalid("Mã mời không được chứa khoảng trắng.")
    }
    if (CaseTextFormat.unicodeScalarCount(code) > SCHOOLS_MAX_CODE_SCALARS) {
        return ParsedInviteValidation.Invalid("Mã mời tối đa 64 ký tự.")
    }
    val maxUses = parseSchoolPositiveInt(rawMaxUses)
    if (maxUses == null || maxUses > SCHOOLS_MAX_INVITE_USES) {
        return ParsedInviteValidation.Invalid("Số lượt dùng tối đa từ 1 đến 100.000.")
    }
    val expiresDays = parseSchoolPositiveInt(rawExpiresDays)
    if (expiresDays == null || expiresDays > SCHOOLS_MAX_INVITE_EXPIRES_DAYS) {
        return ParsedInviteValidation.Invalid("Hạn dùng từ 1 đến 3.650 ngày.")
    }
    return ParsedInviteValidation.Valid(
        code = code.ifEmpty { null },
        maxUses = maxUses,
        expiresDays = expiresDays,
    )
}

private fun resolveInviteStatus(
    invite: InviteCode,
    expiresMillis: Long?,
    nowMillis: Long,
): InviteStatusInfo {
    if (expiresMillis != null && expiresMillis <= nowMillis) {
        return InviteStatusInfo(label = "Đã hết hạn", tone = InviteVisualTone.EXPIRED)
    }
    if (invite.usedCount >= invite.maxUses) {
        return InviteStatusInfo(label = "Đã hết lượt", tone = InviteVisualTone.EXHAUSTED)
    }
    return InviteStatusInfo(label = "Đang dùng", tone = InviteVisualTone.ACTIVE)
}

private fun inviteToneColor(
    tone: InviteVisualTone,
    colors: KeBenColors,
): Color = when (tone) {
    InviteVisualTone.ACTIVE -> colors.laneGreen
    InviteVisualTone.EXHAUSTED -> colors.laneOrange
    InviteVisualTone.EXPIRED -> colors.statusCritical
}
