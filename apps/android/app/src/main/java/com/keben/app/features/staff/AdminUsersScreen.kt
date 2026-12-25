package com.keben.app.features.staff

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.StableMap
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.keBenColors
import com.keben.app.core.models.AdminManagedUser
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.CreateAdminUserRequest
import com.keben.app.core.models.School
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.PrivateClipboard
import java.io.IOException
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val USERS_SERVER_LIMIT = 200
private const val USERS_MAX_NAME_SCALARS = 120
private const val USERS_MIN_PASSWORD_SCALARS = 6
private const val USERS_MAX_PASSWORD_BYTES = 72
private const val USERS_MAX_CONTENT_WIDTH_DP = 960
private const val USERS_SCHOOL_SEARCH_THRESHOLD = 6

private val usersUsernamePattern = Regex("^[a-z0-9_.-]{3,32}$")

@Immutable
private data class CreatableRoleOption(
    val value: String,
    val label: String,
    val hint: String,
)

private val USERS_CREATABLE_ROLES = listOf(
    CreatableRoleOption(
        value = "school_staff",
        label = "Nhà trường",
        hint = "Xem vụ việc chuyển về trường và thống kê trường.",
    ),
    CreatableRoleOption(
        value = "counselor",
        label = "Tư vấn viên",
        hint = "Tiếp nhận, phân mức và nhắn tin ẩn danh với học sinh.",
    ),
    CreatableRoleOption(
        value = "student",
        label = "Học sinh",
        hint = "Gửi báo cáo, ghi cảm xúc và dùng trợ lý AI.",
    ),
)

private val USERS_ROLE_FILTERS = listOf(
    "" to "Tất cả",
    "counselor" to "Tư vấn viên",
    "school_staff" to "Nhà trường",
    "student" to "Học sinh",
    "admin" to "Quản trị viên",
)

private val USERS_STATUS_FILTERS = listOf(
    "" to "Tất cả",
    "active" to "Đang hoạt động",
    "disabled" to "Đã khóa",
)

@Immutable
private sealed class ActiveAdminUserSheet {
    data object CreateUser : ActiveAdminUserSheet()

    data class AssignSchools(val user: AdminManagedUser) : ActiveAdminUserSheet()

    data class ResetPassword(val user: AdminManagedUser) : ActiveAdminUserSheet()
}

@Immutable
private data class PendingStatusChangeDialog(
    val user: AdminManagedUser,
    val nextStatus: String,
)

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
internal fun AdminUsersScreen(
    session: AuthSession,
    appState: AppState,
    schools: StableList<School>,
    refreshNonce: Int,
    modifier: Modifier = Modifier,
    onLoadingChanged: (Boolean) -> Unit = {},
    tabMemory: StaffPortalTabMemory? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val context = LocalContext.current
    val view = LocalView.current
    val bottomContentInset = LocalStaffContentBottomInset.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnLoadingChanged by rememberUpdatedState(onLoadingChanged)

    val scopedSchoolId = session.schoolId?.trim().orEmpty()
    val isGlobalAdmin = scopedSchoolId.isEmpty()

    var users by remember { mutableStateOf<List<AdminManagedUser>>(emptyList()) }
    var loadingUsers by remember { mutableStateOf(true) }
    var isPullRefreshing by remember { mutableStateOf(false) }
    var usersError by remember { mutableStateOf<String?>(null) }
    var localReloadNonce by remember { mutableIntStateOf(0) }

    var roleFilter by rememberSaveable { mutableStateOf("") }
    var schoolFilter by rememberSaveable { mutableStateOf("") }
    var statusFilter by rememberSaveable { mutableStateOf("") }
    var searchQuery by rememberSaveable { mutableStateOf("") }
    var advancedFiltersExpanded by rememberSaveable { mutableStateOf(false) }
    var schoolFilterExpanded by remember { mutableStateOf(false) }

    var activeSheet by remember { mutableStateOf<ActiveAdminUserSheet?>(null) }
    var pendingStatusDialog by remember { mutableStateOf<PendingStatusChangeDialog?>(null) }
    var sheetSubmitting by remember { mutableStateOf(false) }
    var statusSubmittingUserId by remember { mutableStateOf<String?>(null) }
    var sheetError by remember { mutableStateOf<String?>(null) }
    var localCredentialBanner by remember(session.userId) {
        mutableStateOf<StaffOneTimeCredentialBanner?>(null)
    }
    val credentialBanner = tabMemory?.oneTimeCredentialBanner ?: localCredentialBanner
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }
    val lifecycleOwner = LocalLifecycleOwner.current

    fun updateCredentialBanner(next: StaffOneTimeCredentialBanner?) {
        if (tabMemory != null) {
            tabMemory.oneTimeCredentialBanner = next
        } else {
            localCredentialBanner = next
        }
    }

    if (tabMemory == null) {
        DisposableEffect(lifecycleOwner) {
            val observer = LifecycleEventObserver { _, event ->
                if (event == Lifecycle.Event.ON_STOP) {
                    localCredentialBanner = null
                }
            }
            lifecycleOwner.lifecycle.addObserver(observer)
            onDispose {
                lifecycleOwner.lifecycle.removeObserver(observer)
            }
        }

        LaunchedEffect(localCredentialBanner?.bannerId) {
            val activeBanner = localCredentialBanner ?: return@LaunchedEffect
            delay(STAFF_CREDENTIAL_BANNER_AUTO_DISMISS_MS)
            if (localCredentialBanner?.bannerId == activeBanner.bannerId) {
                localCredentialBanner = null
            }
        }
    }

    LaunchedEffect(
        session.userId,
        refreshNonce,
        localReloadNonce,
        roleFilter,
        schoolFilter,
        isGlobalAdmin,
    ) {
        loadingUsers = true
        usersError = null
        try {
            val loaded = runAdminUsersRequest(appState, session) { auth ->
                appState.api.listAdminUsers(
                    auth = auth,
                    role = roleFilter.ifEmpty { null },
                    schoolId = if (isGlobalAdmin) schoolFilter.ifEmpty { null } else null,
                )
            }
            users = loaded
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            usersError = error.message
        } catch (error: IOException) {
            usersError = appState.networkErrorMessage(error)
        } catch (_: Exception) {
            usersError = "Không tải được danh sách tài khoản."
        } finally {
            loadingUsers = false
            isPullRefreshing = false
        }
    }

    LaunchedEffect(loadingUsers) {
        currentOnLoadingChanged(loadingUsers)
    }

    DisposableEffect(Unit) {
        onDispose {
            currentOnLoadingChanged(false)
        }
    }

    val schoolsById = remember(schools) {
        val map = HashMap<String, School>(schools.size)
        for (school in schools) {
            map[school.id] = school
        }
        StableMap(map)
    }

    val normalizedQuery = remember(searchQuery) {
        StaffPortalHelpers.normalizeSearchText(searchQuery.trim())
    }

    val normalizedUserSearchById = remember(users, schoolsById) {
        val index = HashMap<String, String>(users.size * 2)
        for (item in users) {
            val searchable = buildString {
                append(item.username)
                append(' ')
                append(item.name.orEmpty())
                append(' ')
                item.schoolId?.let { id ->
                    append(id)
                    append(' ')
                    append(schoolsById[id]?.name.orEmpty())
                    append(' ')
                }
                for (id in item.schoolIds.orEmpty()) {
                    append(id)
                    append(' ')
                    append(schoolsById[id]?.name.orEmpty())
                    append(' ')
                }
            }
            index[item.id] = StaffPortalHelpers.normalizeSearchText(searchable)
        }
        index
    }

    val filteredUsers = remember(
        users,
        normalizedUserSearchById,
        roleFilter,
        schoolFilter,
        statusFilter,
        normalizedQuery,
    ) {
        if (
            roleFilter.isEmpty() &&
            schoolFilter.isEmpty() &&
            statusFilter.isEmpty() &&
            normalizedQuery.isEmpty()
        ) {
            users
        } else {
            users.filter { item ->
                if (roleFilter.isNotEmpty() && item.role != roleFilter) {
                    return@filter false
                }
                if (statusFilter.isNotEmpty() && item.status != statusFilter) {
                    return@filter false
                }
                if (
                    schoolFilter.isNotEmpty() &&
                    item.schoolId != schoolFilter &&
                    !(item.schoolIds.orEmpty().contains(schoolFilter))
                ) {
                    return@filter false
                }
                if (normalizedQuery.isNotEmpty()) {
                    val normalizedSearchable = normalizedUserSearchById[item.id].orEmpty()
                    if (!normalizedSearchable.contains(normalizedQuery)) {
                        return@filter false
                    }
                }
                true
            }
        }
    }

    fun copyCredentials(banner: StaffOneTimeCredentialBanner) {
        val formattedText = "Tên đăng nhập: ${banner.username}\nMật khẩu: ${banner.password}"
        PrivateClipboard.copy(
            context = context,
            text = formattedText,
        )
        AppHaptics.success(view)
        statusToast = StatusToastData(
            message = "Đã sao chép thông tin đăng nhập (tự xóa sau 2 phút).",
            tone = StatusToastTone.SUCCESS,
        )
    }

    fun replaceUserRow(updated: AdminManagedUser) {
        users = users.map { item -> if (item.id == updated.id) updated else item }
    }

    fun submitCreateUser(request: CreateAdminUserRequest) {
        if (sheetSubmitting) {
            return
        }
        sheetSubmitting = true
        sheetError = null
        coroutineScope.launch {
            try {
                val created = runAdminUsersRequest(appState, session) { auth ->
                    appState.api.createAdminUser(auth = auth, request = request)
                }
                val matchesRole = roleFilter.isEmpty() || created.role == roleFilter
                val matchesSchool = schoolFilter.isEmpty() ||
                    created.schoolId == schoolFilter ||
                    created.schoolIds.orEmpty().contains(schoolFilter)
                if (matchesRole && matchesSchool) {
                    users = listOf(created) + users.filterNot { item -> item.id == created.id }
                }
                activeSheet = null
                updateCredentialBanner(
                    StaffOneTimeCredentialBanner(
                        username = created.username,
                        password = request.password,
                        summary = "Đã tạo tài khoản ${created.username} (${adminUserRoleLabel(created.role)}).",
                    ),
                )
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã tạo tài khoản ${created.username}",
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
                sheetError = "Không tạo được tài khoản. Vui lòng thử lại."
            } finally {
                sheetSubmitting = false
            }
        }
    }

    fun submitAssignCounselorSchools(target: AdminManagedUser, selectedSchoolIds: List<String>) {
        if (sheetSubmitting) {
            return
        }
        sheetSubmitting = true
        sheetError = null
        coroutineScope.launch {
            try {
                val updated = runAdminUsersRequest(appState, session) { auth ->
                    appState.api.setAdminCounselorSchools(
                        auth = auth,
                        userId = target.id,
                        schoolIds = selectedSchoolIds,
                    )
                }
                replaceUserRow(updated)
                activeSheet = null
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã cập nhật trường phụ trách cho ${updated.username}",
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
                sheetError = "Không cập nhật được trường phụ trách."
            } finally {
                sheetSubmitting = false
            }
        }
    }

    fun submitResetPassword(target: AdminManagedUser, newPassword: String) {
        if (sheetSubmitting) {
            return
        }
        sheetSubmitting = true
        sheetError = null
        coroutineScope.launch {
            try {
                val updated = runAdminUsersRequest(appState, session) { auth ->
                    appState.api.resetAdminUserPassword(
                        auth = auth,
                        userId = target.id,
                        password = newPassword,
                    )
                }
                replaceUserRow(updated)
                activeSheet = null
                updateCredentialBanner(
                    StaffOneTimeCredentialBanner(
                        username = updated.username,
                        password = newPassword,
                        summary = "Đã đặt lại mật khẩu ${updated.username} và đăng xuất các phiên cũ.",
                    ),
                )
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã đặt lại mật khẩu cho ${updated.username}",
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
                sheetError = "Không đặt lại được mật khẩu."
            } finally {
                sheetSubmitting = false
            }
        }
    }

    fun confirmStatusChange(target: AdminManagedUser, nextStatus: String) {
        if (statusSubmittingUserId != null) {
            return
        }
        statusSubmittingUserId = target.id
        pendingStatusDialog = null
        coroutineScope.launch {
            try {
                val updated = runAdminUsersRequest(appState, session) { auth ->
                    appState.api.updateAdminUserStatus(
                        auth = auth,
                        userId = target.id,
                        status = nextStatus,
                    )
                }
                replaceUserRow(updated)
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = if (nextStatus == "disabled") {
                        "Đã khóa tài khoản ${updated.username} và đăng xuất phiên hiện tại."
                    } else {
                        "Đã mở lại tài khoản ${updated.username}."
                    },
                    tone = StatusToastTone.SUCCESS,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = error.message,
                    tone = StatusToastTone.ERROR,
                )
            } catch (error: IOException) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = appState.networkErrorMessage(error),
                    tone = StatusToastTone.ERROR,
                )
            } catch (_: Exception) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = "Không cập nhật được trạng thái tài khoản.",
                    tone = StatusToastTone.ERROR,
                )
            } finally {
                statusSubmittingUserId = null
            }
        }
    }

    val hasActiveFilters = roleFilter.isNotEmpty() ||
        schoolFilter.isNotEmpty() ||
        statusFilter.isNotEmpty() ||
        searchQuery.isNotBlank()
    val secondaryActiveFilterCount = (if (statusFilter.isNotEmpty()) 1 else 0) +
        (if (isGlobalAdmin && schoolFilter.isNotEmpty()) 1 else 0)

    val selectedSchoolFilterLabel = remember(schoolFilter, schoolsById) {
        if (schoolFilter.isEmpty()) {
            "Tất cả trường"
        } else {
            schoolsById[schoolFilter]?.let { StaffPortalHelpers.formatSchoolDisplay(it) } ?: schoolFilter
        }
    }

    val filterExpandEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val filterExpandExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }
    val pullToRefreshState = rememberPullToRefreshState()
    val listState = rememberLazyListState()

    LaunchedEffect(credentialBanner) {
        if (credentialBanner != null) {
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
            onRefresh = {
                if (!loadingUsers) {
                    AppHaptics.selection(view)
                    isPullRefreshing = true
                    localReloadNonce += 1
                }
            },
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
                item(key = "users_header") {
                    Column(
                        modifier = Modifier
                            .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(
                                text = "Quản lý tài khoản",
                                style = typography.title2,
                                color = colors.textPrimary,
                                modifier = Modifier.semantics { heading() },
                            )
                            Text(
                                text = "Tạo tài khoản mới, phân công trường cho tư vấn viên, đặt lại mật khẩu hoặc khóa tài khoản.",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }

                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            ProminentCapsuleButton(
                                text = "Tạo tài khoản",
                                onClick = {
                                    AppHaptics.selection(view)
                                    sheetError = null
                                    activeSheet = ActiveAdminUserSheet.CreateUser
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

                val activeCredential = credentialBanner
                if (activeCredential != null) {
                    item(key = "users_credential_banner") {
                        OneTimeCredentialBannerCard(
                            credential = activeCredential,
                            onCopy = { copyCredentials(activeCredential) },
                            onDismiss = { updateCredentialBanner(null) },
                            modifier = Modifier
                                .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        )
                    }
                }

                item(key = "users_filters") {
                    AppCard(
                        modifier = Modifier
                            .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
                            .fillMaxWidth(),
                        padding = PaddingValues(AppLayout.compactCardPadding),
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Text(
                                    text = "Danh sách tài khoản",
                                    style = typography.bodySemibold,
                                    color = colors.textPrimary,
                                    modifier = Modifier.semantics { heading() },
                                )
                                Text(
                                    text = "${filteredUsers.size}/${users.size} tài khoản",
                                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                                    color = colors.textSecondary,
                                )
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                AppInputField(
                                    value = searchQuery,
                                    onValueChange = { next -> searchQuery = next },
                                    placeholder = "Tìm tên đăng nhập, họ tên…",
                                    modifier = Modifier
                                        .weight(1f)
                                        .semantics {
                                            contentDescription = "Tìm kiếm tài khoản theo tên đăng nhập hoặc họ tên"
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

                                val filterLabel = if (secondaryActiveFilterCount > 0) {
                                    "Lọc ($secondaryActiveFilterCount)"
                                } else {
                                    "Lọc"
                                }
                                val isFilterToggleHighlighted = advancedFiltersExpanded || secondaryActiveFilterCount > 0
                                Surface(
                                    onClick = {
                                        AppHaptics.selection(view)
                                        advancedFiltersExpanded = !advancedFiltersExpanded
                                    },
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                        .semantics(mergeDescendants = true) {
                                            role = Role.Button
                                            stateDescription = if (advancedFiltersExpanded) {
                                                "Đang mở bộ lọc nâng cao"
                                            } else {
                                                "Đang thu gọn bộ lọc nâng cao"
                                            }
                                        },
                                    shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                                    color = if (isFilterToggleHighlighted) {
                                        colors.accent.copy(alpha = 0.14f)
                                    } else {
                                        colors.inputBackground
                                    },
                                    border = BorderStroke(
                                        width = 1.dp,
                                        color = if (isFilterToggleHighlighted) {
                                            colors.accentText
                                        } else {
                                            colors.inputStroke
                                        },
                                    ),
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        Text(
                                            text = filterLabel,
                                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                                            color = if (isFilterToggleHighlighted) {
                                                colors.accentText
                                            } else {
                                                colors.textPrimary
                                            },
                                            maxLines = 1,
                                        )
                                        Icon(
                                            imageVector = if (advancedFiltersExpanded) {
                                                Icons.Rounded.KeyboardArrowUp
                                            } else {
                                                Icons.Rounded.KeyboardArrowDown
                                            },
                                            contentDescription = null,
                                            tint = if (isFilterToggleHighlighted) {
                                                colors.accentText
                                            } else {
                                                colors.textSecondary
                                            },
                                            modifier = Modifier.size(18.dp),
                                        )
                                    }
                                }
                            }

                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                for ((roleKey, roleLabel) in USERS_ROLE_FILTERS) {
                                    AdminUserFilterChip(
                                        label = roleLabel,
                                        isSelected = roleFilter == roleKey,
                                        onClick = {
                                            AppHaptics.selection(view)
                                            roleFilter = if (roleKey.isNotEmpty() && roleFilter == roleKey) {
                                                ""
                                            } else {
                                                roleKey
                                            }
                                        },
                                    )
                                }
                            }

                            AnimatedVisibility(
                                visible = advancedFiltersExpanded,
                                enter = filterExpandEnter,
                                exit = filterExpandExit,
                            ) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(top = 2.dp),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        Text(
                                            text = "Trạng thái",
                                            style = typography.captionSemibold,
                                            color = colors.textSecondary,
                                        )
                                        FlowRow(
                                            modifier = Modifier.fillMaxWidth(),
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            for ((statusKey, statusLabel) in USERS_STATUS_FILTERS) {
                                                AdminUserFilterChip(
                                                    label = statusLabel,
                                                    isSelected = statusFilter == statusKey,
                                                    onClick = {
                                                        AppHaptics.selection(view)
                                                        statusFilter = statusKey
                                                    },
                                                )
                                            }
                                        }
                                    }

                                    if (isGlobalAdmin && schools.isNotEmpty()) {
                                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                            Text(
                                                text = "Lọc theo trường",
                                                style = typography.captionSemibold,
                                                color = colors.textSecondary,
                                            )
                                            Box(modifier = Modifier.fillMaxWidth()) {
                                                Surface(
                                                    onClick = { schoolFilterExpanded = true },
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                                        .semantics {
                                                            role = Role.DropdownList
                                                            contentDescription = "Lọc theo trường, đang chọn $selectedSchoolFilterLabel"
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
                                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                    ) {
                                                        Text(
                                                            text = selectedSchoolFilterLabel,
                                                            style = typography.detailSemibold,
                                                            color = colors.textPrimary,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                            modifier = Modifier.weight(1f),
                                                        )
                                                        Icon(
                                                            imageVector = if (schoolFilterExpanded) {
                                                                Icons.Rounded.KeyboardArrowUp
                                                            } else {
                                                                Icons.Rounded.KeyboardArrowDown
                                                            },
                                                            contentDescription = null,
                                                            tint = colors.textSecondary,
                                                            modifier = Modifier.size(20.dp),
                                                        )
                                                    }
                                                }

                                                DropdownMenu(
                                                    expanded = schoolFilterExpanded,
                                                    onDismissRequest = { schoolFilterExpanded = false },
                                                    containerColor = colors.cardBackground,
                                                    modifier = Modifier.widthIn(min = 220.dp, max = 320.dp),
                                                ) {
                                                    DropdownMenuItem(
                                                        text = {
                                                            Text(
                                                                text = "Tất cả trường",
                                                                style = if (schoolFilter.isEmpty()) {
                                                                    typography.detailSemibold
                                                                } else {
                                                                    typography.detail
                                                                },
                                                                color = if (schoolFilter.isEmpty()) {
                                                                    colors.accentText
                                                                } else {
                                                                    colors.textPrimary
                                                                },
                                                                maxLines = 1,
                                                                overflow = TextOverflow.Ellipsis,
                                                            )
                                                        },
                                                        trailingIcon = if (schoolFilter.isEmpty()) {
                                                            {
                                                                Icon(
                                                                    imageVector = Icons.Rounded.Check,
                                                                    contentDescription = null,
                                                                    tint = colors.accentText,
                                                                    modifier = Modifier.size(18.dp),
                                                                )
                                                            }
                                                        } else {
                                                            null
                                                        },
                                                        onClick = {
                                                            schoolFilterExpanded = false
                                                            AppHaptics.selection(view)
                                                            schoolFilter = ""
                                                        },
                                                    )
                                                    for (school in schools) {
                                                        val isCurrent = school.id == schoolFilter
                                                        DropdownMenuItem(
                                                            text = {
                                                                Text(
                                                                    text = StaffPortalHelpers.formatSchoolDisplay(school),
                                                                    style = if (isCurrent) {
                                                                        typography.detailSemibold
                                                                    } else {
                                                                        typography.detail
                                                                    },
                                                                    color = if (isCurrent) {
                                                                        colors.accentText
                                                                    } else {
                                                                        colors.textPrimary
                                                                    },
                                                                    maxLines = 1,
                                                                    overflow = TextOverflow.Ellipsis,
                                                                )
                                                            },
                                                            trailingIcon = if (isCurrent) {
                                                                {
                                                                    Icon(
                                                                        imageVector = Icons.Rounded.Check,
                                                                        contentDescription = null,
                                                                        tint = colors.accentText,
                                                                        modifier = Modifier.size(18.dp),
                                                                    )
                                                                }
                                                            } else {
                                                                null
                                                            },
                                                            onClick = {
                                                                schoolFilterExpanded = false
                                                                AppHaptics.selection(view)
                                                                schoolFilter = school.id
                                                            },
                                                        )
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            if (loadingUsers && users.isNotEmpty()) {
                                LinearProgressIndicator(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(2.dp)
                                        .clip(CircleShape),
                                    color = colors.accentText,
                                    trackColor = colors.pillTrackBackground,
                                )
                            }
                        }
                    }
                }

                if (users.size >= USERS_SERVER_LIMIT) {
                    item(key = "users_limit_notice") {
                        NoticeBanner(
                            message = "Đang hiển thị tối đa $USERS_SERVER_LIMIT tài khoản gần nhất. Chọn bộ lọc vai trò hoặc trường để thu hẹp danh sách.",
                            tint = colors.statusWarning,
                            iconRes = R.drawable.ic_keben_info,
                            modifier = Modifier
                                .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        )
                    }
                }

                if (usersError != null) {
                    item(key = "users_error") {
                        NoticeBanner(
                            message = usersError.orEmpty(),
                            tint = colors.statusCritical,
                            iconRes = R.drawable.ic_keben_warning,
                            actionLabel = "Thử lại",
                            onAction = {
                                AppHaptics.selection(view)
                                localReloadNonce += 1
                            },
                            modifier = Modifier
                                .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
                                .fillMaxWidth()
                                .semantics {
                                    liveRegion = LiveRegionMode.Assertive
                                },
                        )
                    }
                }

                if (loadingUsers && filteredUsers.isEmpty()) {
                    item(key = "users_loading") {
                        AppCard(
                            modifier = Modifier
                                .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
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
                                    text = "Đang tải danh sách tài khoản…",
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                )
                            }
                        }
                    }
                } else if (!loadingUsers && filteredUsers.isEmpty() && usersError == null) {
                    item(key = "users_empty") {
                        AppCard(
                            modifier = Modifier
                                .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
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
                                    text = if (hasActiveFilters) {
                                        "Không có tài khoản nào khớp bộ lọc hiện tại."
                                    } else {
                                        "Chưa có tài khoản nào trong hệ thống."
                                    },
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                    textAlign = TextAlign.Center,
                                )
                                if (hasActiveFilters) {
                                    SecondaryCapsuleButton(
                                        text = "Xóa bộ lọc",
                                        onClick = {
                                            AppHaptics.selection(view)
                                            roleFilter = ""
                                            schoolFilter = ""
                                            statusFilter = ""
                                            searchQuery = ""
                                        },
                                    )
                                }
                            }
                        }
                    }
                } else {
                    items(
                        items = filteredUsers,
                        key = { user -> user.id },
                        contentType = { "admin_user_card" },
                    ) { user ->
                        val isSelf = user.id == session.userId
                        val isStatusBusy = statusSubmittingUserId == user.id
                        AdminUserDirectoryCard(
                            user = user,
                            schoolsById = schoolsById,
                            isGlobalAdmin = isGlobalAdmin,
                            isSelf = isSelf,
                            isStatusBusy = isStatusBusy,
                            anyRowBusy = statusSubmittingUserId != null,
                            onAssignSchools = {
                                AppHaptics.selection(view)
                                sheetError = null
                                activeSheet = ActiveAdminUserSheet.AssignSchools(user)
                            },
                            onResetPassword = {
                                AppHaptics.selection(view)
                                sheetError = null
                                activeSheet = ActiveAdminUserSheet.ResetPassword(user)
                            },
                            onRequestToggleStatus = {
                                if (!isSelf) {
                                    AppHaptics.selection(view)
                                    val nextStatus = if (user.status == "disabled") "active" else "disabled"
                                    pendingStatusDialog = PendingStatusChangeDialog(
                                        user = user,
                                        nextStatus = nextStatus,
                                    )
                                }
                            },
                            modifier = Modifier
                                .widthIn(max = USERS_MAX_CONTENT_WIDTH_DP.dp)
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
        ActiveAdminUserSheet.CreateUser -> {
            CreateAdminUserModalSheet(
                session = session,
                schools = schools,
                scopedSchoolId = scopedSchoolId,
                isSubmitting = sheetSubmitting,
                errorMessage = sheetError,
                onClearError = { sheetError = null },
                onSubmit = { request -> submitCreateUser(request) },
                onDismiss = {
                    if (!sheetSubmitting) {
                        activeSheet = null
                        sheetError = null
                    }
                },
            )
        }

        is ActiveAdminUserSheet.AssignSchools -> {
            AssignCounselorSchoolsModalSheet(
                user = sheet.user,
                schools = schools,
                isSubmitting = sheetSubmitting,
                errorMessage = sheetError,
                onClearError = { sheetError = null },
                onSubmit = { selectedIds ->
                    submitAssignCounselorSchools(sheet.user, selectedIds)
                },
                onDismiss = {
                    if (!sheetSubmitting) {
                        activeSheet = null
                        sheetError = null
                    }
                },
            )
        }

        is ActiveAdminUserSheet.ResetPassword -> {
            ResetUserPasswordModalSheet(
                user = sheet.user,
                isSubmitting = sheetSubmitting,
                errorMessage = sheetError,
                onClearError = { sheetError = null },
                onSubmit = { newPassword ->
                    submitResetPassword(sheet.user, newPassword)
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

    val activeDialog = pendingStatusDialog
    if (activeDialog != null) {
        val isDisabling = activeDialog.nextStatus == "disabled"
        AlertDialog(
            onDismissRequest = { pendingStatusDialog = null },
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = if (isDisabling) "Khóa tài khoản?" else "Mở lại tài khoản?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = if (isDisabling) {
                        "Tài khoản ${activeDialog.user.username} sẽ bị đăng xuất ngay lập tức và không thể đăng nhập cho đến khi được mở lại."
                    } else {
                        "Tài khoản ${activeDialog.user.username} sẽ được mở khóa và có thể đăng nhập lại vào hệ thống."
                    },
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirmStatusChange(activeDialog.user, activeDialog.nextStatus)
                    },
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = if (isDisabling) "Khóa tài khoản" else "Mở lại tài khoản",
                        style = typography.detailBold,
                        color = if (isDisabling) colors.statusCritical else colors.accentText,
                    )
                }
            },
            dismissButton = {
                TextButton(
                    onClick = { pendingStatusDialog = null },
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Hủy",
                        style = typography.detailSemibold,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }
}

@Composable
private fun OneTimeCredentialBannerCard(
    credential: StaffOneTimeCredentialBanner,
    onCopy: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = modifier.fillMaxWidth(),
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
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    Text(
                        text = credential.summary,
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                        modifier = Modifier.semantics {
                            liveRegion = LiveRegionMode.Polite
                        },
                    )
                    Text(
                        text = "Mật khẩu chỉ hiển thị một lần. Hãy sao chép và gửi qua kênh riêng.",
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_close),
                        contentDescription = "Đóng thông tin đăng nhập",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }

            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(end = 10.dp),
                shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                color = colors.cardBackground,
                border = BorderStroke(1.dp, colors.cardStroke),
            ) {
                SelectionContainer {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = "Tên đăng nhập: ${credential.username}",
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                        )
                        Text(
                            text = "Mật khẩu: ${credential.password}",
                            style = typography.detailBold.copy(fontFeatureSettings = "tnum"),
                            color = colors.accentText,
                        )
                    }
                }
            }

            Box(modifier = Modifier.padding(end = 10.dp)) {
                SecondaryCapsuleButton(
                    text = "Sao chép thông tin đăng nhập",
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
private fun AdminUserDirectoryCard(
    user: AdminManagedUser,
    schoolsById: StableMap<String, School>,
    isGlobalAdmin: Boolean,
    isSelf: Boolean,
    isStatusBusy: Boolean,
    anyRowBusy: Boolean,
    onAssignSchools: () -> Unit,
    onResetPassword: () -> Unit,
    onRequestToggleStatus: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDisabled = user.status == "disabled"
    val roleTint = adminUserRoleTint(user.role, colors)
    val statusTint = if (isDisabled) colors.statusCritical else colors.laneGreen
    val canManageNonAdmin = user.role != "admin"
    val canAssignSchools = user.role == "counselor" && isGlobalAdmin

    val assignedSchoolsSummary = remember(user, schoolsById) {
        when (user.role) {
            "counselor" -> {
                val names = user.schoolIds.orEmpty().map { id -> schoolsById[id]?.name ?: id }
                if (names.isEmpty()) "Chưa gắn trường" else names.joinToString(", ")
            }

            "admin" -> {
                val id = user.schoolId?.trim().orEmpty()
                if (id.isEmpty()) "Quản trị toàn hệ thống" else schoolsById[id]?.name ?: id
            }

            else -> {
                val id = user.schoolId?.trim().orEmpty()
                if (id.isEmpty()) "Chưa gắn trường" else schoolsById[id]?.name ?: id
            }
        }
    }

    val createdLabel = remember(user.createdAt) {
        val raw = user.createdAt?.trim().orEmpty()
        if (raw.isEmpty()) null else CaseTextFormat.shortTimestamp(raw)
    }

    AppCard(
        modifier = modifier,
        padding = PaddingValues(AppLayout.compactCardPadding),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = user.username,
                        style = typography.bodySemibold.copy(fontFeatureSettings = "tnum"),
                        color = colors.textPrimary,
                    )
                    if (!user.name.isNullOrBlank()) {
                        Text(
                            text = user.name,
                            style = typography.detail,
                            color = colors.textSecondary,
                        )
                    }
                }

                Surface(
                    shape = CircleShape,
                    color = statusTint.copy(alpha = 0.14f),
                    border = BorderStroke(1.dp, statusTint.copy(alpha = 0.30f)),
                ) {
                    Text(
                        text = if (isDisabled) "Đã khóa" else "Đang hoạt động",
                        style = typography.caption2Semibold,
                        color = statusTint,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                    )
                }
            }

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Surface(
                    shape = CircleShape,
                    color = roleTint.copy(alpha = 0.14f),
                    border = BorderStroke(1.dp, roleTint.copy(alpha = 0.28f)),
                ) {
                    Text(
                        text = adminUserRoleLabel(user.role),
                        style = typography.captionSemibold,
                        color = roleTint,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                    )
                }

                if (isSelf) {
                    Surface(
                        shape = CircleShape,
                        color = colors.pillTrackBackground,
                    ) {
                        Text(
                            text = "Tài khoản của bạn",
                            style = typography.captionMedium,
                            color = colors.textSecondary,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                    }
                }
            }

            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = assignedSchoolsSummary,
                    style = typography.detail,
                    color = colors.textSecondary,
                )
                if (createdLabel != null) {
                    Text(
                        text = "Tạo lúc $createdLabel",
                        style = typography.caption.copy(fontFeatureSettings = "tnum"),
                        color = colors.textTertiary,
                    )
                }
            }

            if (canManageNonAdmin) {
                HorizontalDivider(color = colors.cardStroke)

                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (canAssignSchools) {
                        SecondaryCapsuleButton(
                            text = "Phân công trường",
                            onClick = onAssignSchools,
                            enabled = !anyRowBusy,
                            leadingIcon = {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_shield),
                                    contentDescription = null,
                                    modifier = Modifier.size(16.dp),
                                )
                            },
                        )
                    }

                    SecondaryCapsuleButton(
                        text = "Đặt lại mật khẩu",
                        onClick = onResetPassword,
                        enabled = !anyRowBusy,
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )

                    if (!isSelf) {
                        SecondaryCapsuleButton(
                            text = when {
                                isStatusBusy && isDisabled -> "Đang mở lại…"
                                isStatusBusy -> "Đang khóa…"
                                isDisabled -> "Mở lại tài khoản"
                                else -> "Khóa tài khoản"
                            },
                            onClick = onRequestToggleStatus,
                            enabled = !anyRowBusy,
                            tint = if (isDisabled) colors.laneGreen else colors.statusCritical,
                            leadingIcon = {
                                Icon(
                                    painter = painterResource(
                                        id = if (isDisabled) {
                                            R.drawable.ic_keben_unlock
                                        } else {
                                            R.drawable.ic_keben_person_off
                                        },
                                    ),
                                    contentDescription = null,
                                    modifier = Modifier.size(16.dp),
                                )
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun AdminUserFilterChip(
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
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (isSelected) {
                Icon(
                    imageVector = Icons.Rounded.Check,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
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
private fun CreateAdminUserModalSheet(
    session: AuthSession,
    schools: StableList<School>,
    scopedSchoolId: String,
    isSubmitting: Boolean,
    errorMessage: String?,
    onClearError: () -> Unit,
    onSubmit: (CreateAdminUserRequest) -> Unit,
    onDismiss: () -> Unit,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnSubmit by rememberUpdatedState(onSubmit)
    val isScopedAdmin = scopedSchoolId.isNotEmpty()

    var selectedRole by remember { mutableStateOf("school_staff") }
    var username by remember { mutableStateOf("") }
    var fullName by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var showPassword by remember { mutableStateOf(false) }
    var selectedSchoolId by remember(scopedSchoolId) {
        mutableStateOf(scopedSchoolId.ifEmpty { schools.firstOrNull()?.id.orEmpty() })
    }
    LaunchedEffect(scopedSchoolId, schools) {
        if (scopedSchoolId.isNotEmpty()) {
            selectedSchoolId = scopedSchoolId
        } else if (
            schools.isNotEmpty() &&
            (selectedSchoolId.isEmpty() || schools.none { item -> item.id == selectedSchoolId })
        ) {
            selectedSchoolId = schools.first().id
        }
    }
    var schoolDropdownExpanded by remember { mutableStateOf(false) }
    var counselorSchoolIds by remember(scopedSchoolId) {
        mutableStateOf(if (isScopedAdmin) listOf(scopedSchoolId) else emptyList())
    }
    var schoolSearchQuery by remember { mutableStateOf("") }
    var localError by remember { mutableStateOf<String?>(null) }

    val selectedRoleMeta = remember(selectedRole) {
        USERS_CREATABLE_ROLES.firstOrNull { option -> option.value == selectedRole }
            ?: USERS_CREATABLE_ROLES.first()
    }
    val displayedError = localError ?: errorMessage
    val lockedSchoolLabel = remember(scopedSchoolId, schools, session) {
        StaffPortalHelpers.resolveSchoolName(scopedSchoolId, schools, session) ?: scopedSchoolId
    }
    val selectedSingleSchoolLabel = remember(selectedSchoolId, schools, isScopedAdmin, lockedSchoolLabel) {
        if (isScopedAdmin) {
            lockedSchoolLabel
        } else {
            schools.firstOrNull { item -> item.id == selectedSchoolId }
                ?.let { StaffPortalHelpers.formatSchoolDisplay(it) }
                ?: "Chọn trường học"
        }
    }

    fun clearErrors() {
        localError = null
        onClearError()
    }

    fun handleConfirm() {
        if (isSubmitting) {
            return
        }
        val normalizedUsername = username.trim().lowercase(Locale.ROOT)
        if (!usersUsernamePattern.matches(normalizedUsername)) {
            localError = "Tên đăng nhập cần 3–32 ký tự (chữ thường không dấu, số, _, ., -)."
            return
        }
        val trimmedName = fullName.trim()
        if (CaseTextFormat.unicodeScalarCount(trimmedName) > USERS_MAX_NAME_SCALARS) {
            localError = "Họ và tên tối đa 120 ký tự."
            return
        }
        val passwordError = validateUserPassword(password)
        if (passwordError != null) {
            localError = passwordError
            return
        }
        val effectiveSingleSchoolId = scopedSchoolId.ifEmpty { selectedSchoolId.trim() }
        if (selectedRole != "counselor" && effectiveSingleSchoolId.isEmpty()) {
            localError = "Vui lòng chọn trường cho tài khoản này."
            return
        }
        focusManager.clearFocus()
        clearErrors()
        AppHaptics.mediumImpact(view)
        val request = if (selectedRole == "counselor") {
            CreateAdminUserRequest(
                username = normalizedUsername,
                name = trimmedName.ifEmpty { null },
                password = password,
                role = selectedRole,
                schoolIds = if (isScopedAdmin) listOf(scopedSchoolId) else counselorSchoolIds,
            )
        } else {
            CreateAdminUserRequest(
                username = normalizedUsername,
                name = trimmedName.ifEmpty { null },
                password = password,
                role = selectedRole,
                schoolId = effectiveSingleSchoolId,
            )
        }
        currentOnSubmit(request)
    }

    AdminUsersModalScaffold(
        title = "Tạo tài khoản",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang tạo tài khoản…" else "Tạo tài khoản",
                onClick = { handleConfirm() },
                enabled = !isSubmitting && (selectedRole == "counselor" || isScopedAdmin || schools.isNotEmpty()),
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
                text = "Vai trò tài khoản",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                for (option in USERS_CREATABLE_ROLES) {
                    AdminUserFilterChip(
                        label = option.label,
                        isSelected = selectedRole == option.value,
                        onClick = {
                            if (!isSubmitting) {
                                AppHaptics.selection(view)
                                selectedRole = option.value
                                clearErrors()
                            }
                        },
                    )
                }
            }
            Text(
                text = selectedRoleMeta.hint,
                style = typography.caption,
                color = colors.textSecondary,
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Tên đăng nhập",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            AppInputField(
                value = username,
                onValueChange = { next ->
                    clearErrors()
                    username = next
                },
                placeholder = "vd. doan.nguyen_du hoặc hs.an",
                enabled = !isSubmitting,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Tên đăng nhập" },
                keyboardOptions = KeyboardOptions(
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Next,
                ),
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Họ và tên (tùy chọn)",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )
            AppInputField(
                value = fullName,
                onValueChange = { next ->
                    clearErrors()
                    fullName = CaseTextFormat.truncateUnicodeScalars(next, USERS_MAX_NAME_SCALARS)
                },
                placeholder = "vd. Thầy Nam",
                enabled = !isSubmitting,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Họ và tên tùy chọn" },
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
            )
        }

        PasswordEditorSection(
            label = "Mật khẩu",
            password = password,
            showPassword = showPassword,
            enabled = !isSubmitting,
            onPasswordChange = { next ->
                clearErrors()
                password = next
            },
            onToggleShowPassword = { showPassword = !showPassword },
            onGenerateRandom = {
                AppHaptics.selection(view)
                clearErrors()
                password = StaffPortalHelpers.generateSecurePassword()
                showPassword = true
            },
        )

        if (selectedRole == "counselor") {
            val stableCounselorSchoolIds = remember(counselorSchoolIds) {
                StableList(counselorSchoolIds)
            }
            CounselorMultiSchoolPicker(
                title = "Trường phụ trách",
                schools = schools,
                selectedIds = stableCounselorSchoolIds,
                lockedSchoolId = scopedSchoolId.ifEmpty { null },
                lockedSchoolLabel = lockedSchoolLabel,
                searchQuery = schoolSearchQuery,
                enabled = !isSubmitting,
                onSearchQueryChange = { next -> schoolSearchQuery = next },
                onToggleSchool = { id ->
                    if (!isScopedAdmin) {
                        AppHaptics.selection(view)
                        counselorSchoolIds = if (id in counselorSchoolIds) {
                            counselorSchoolIds - id
                        } else {
                            counselorSchoolIds + id
                        }
                    }
                },
                onSelectAll = {
                    if (!isScopedAdmin) {
                        AppHaptics.selection(view)
                        counselorSchoolIds = schools.map { item -> item.id }
                    }
                },
                onClearAll = {
                    if (!isScopedAdmin) {
                        AppHaptics.selection(view)
                        counselorSchoolIds = emptyList()
                    }
                },
            )
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = "Trường học",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                )
                if (isScopedAdmin) {
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget),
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
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(16.dp),
                            )
                            Text(
                                text = lockedSchoolLabel,
                                style = typography.detailSemibold,
                                color = colors.textPrimary,
                            )
                        }
                    }
                } else if (schools.isEmpty()) {
                    Text(
                        text = "Chưa có trường khả dụng. Hãy tạo trường trước khi thêm tài khoản.",
                        style = typography.caption,
                        color = colors.statusWarning,
                    )
                } else {
                    Box(modifier = Modifier.fillMaxWidth()) {
                        Surface(
                            onClick = {
                                if (!isSubmitting) {
                                    schoolDropdownExpanded = true
                                }
                            },
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                .semantics {
                                    role = Role.DropdownList
                                    contentDescription = "Chọn trường học, đang chọn $selectedSingleSchoolLabel"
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
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = selectedSingleSchoolLabel,
                                    style = typography.detailSemibold,
                                    color = colors.textPrimary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    imageVector = if (schoolDropdownExpanded) {
                                        Icons.Rounded.KeyboardArrowUp
                                    } else {
                                        Icons.Rounded.KeyboardArrowDown
                                    },
                                    contentDescription = null,
                                    tint = colors.textSecondary,
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        }

                        DropdownMenu(
                            expanded = schoolDropdownExpanded,
                            onDismissRequest = { schoolDropdownExpanded = false },
                            containerColor = colors.cardBackground,
                            modifier = Modifier.widthIn(min = 220.dp, max = 320.dp),
                        ) {
                            for (school in schools) {
                                val isCurrent = school.id == selectedSchoolId
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = StaffPortalHelpers.formatSchoolDisplay(school),
                                            style = if (isCurrent) {
                                                typography.detailSemibold
                                            } else {
                                                typography.detail
                                            },
                                            color = if (isCurrent) colors.accentText else colors.textPrimary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    },
                                    trailingIcon = if (isCurrent) {
                                        {
                                            Icon(
                                                imageVector = Icons.Rounded.Check,
                                                contentDescription = null,
                                                tint = colors.accentText,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        }
                                    } else {
                                        null
                                    },
                                    onClick = {
                                        schoolDropdownExpanded = false
                                        AppHaptics.selection(view)
                                        selectedSchoolId = school.id
                                        clearErrors()
                                    },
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
private fun AssignCounselorSchoolsModalSheet(
    user: AdminManagedUser,
    schools: StableList<School>,
    isSubmitting: Boolean,
    errorMessage: String?,
    onClearError: () -> Unit,
    onSubmit: (List<String>) -> Unit,
    onDismiss: () -> Unit,
) {
    val view = LocalView.current
    val currentOnSubmit by rememberUpdatedState(onSubmit)
    var selectedSchoolIds by remember(user.id) {
        mutableStateOf(user.schoolIds.orEmpty())
    }
    var searchQuery by remember(user.id) { mutableStateOf("") }

    AdminUsersModalScaffold(
        title = "Phân công trường",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang lưu phân công…" else "Lưu phân công",
                onClick = {
                    if (!isSubmitting && schools.isNotEmpty()) {
                        AppHaptics.mediumImpact(view)
                        currentOnSubmit(selectedSchoolIds)
                    }
                },
                enabled = !isSubmitting && schools.isNotEmpty(),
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

        Text(
            text = "Chọn các trường phụ trách cho tư vấn viên ${user.username}.",
            style = typography.detail,
            color = colors.textSecondary,
        )

        if (!errorMessage.isNullOrBlank()) {
            NoticeBanner(
                message = errorMessage,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Assertive
                },
            )
        }

        val stableSelectedSchoolIds = remember(selectedSchoolIds) {
            StableList(selectedSchoolIds)
        }
        CounselorMultiSchoolPicker(
            title = "Danh sách trường (${selectedSchoolIds.size} đã chọn)",
            schools = schools,
            selectedIds = stableSelectedSchoolIds,
            lockedSchoolId = null,
            lockedSchoolLabel = "",
            searchQuery = searchQuery,
            enabled = !isSubmitting,
            onSearchQueryChange = { next -> searchQuery = next },
            onToggleSchool = { id ->
                onClearError()
                AppHaptics.selection(view)
                selectedSchoolIds = if (id in selectedSchoolIds) {
                    selectedSchoolIds - id
                } else {
                    selectedSchoolIds + id
                }
            },
            onSelectAll = {
                onClearError()
                AppHaptics.selection(view)
                selectedSchoolIds = schools.map { item -> item.id }
            },
            onClearAll = {
                onClearError()
                AppHaptics.selection(view)
                selectedSchoolIds = emptyList()
            },
        )
    }
}

@Composable
private fun ResetUserPasswordModalSheet(
    user: AdminManagedUser,
    isSubmitting: Boolean,
    errorMessage: String?,
    onClearError: () -> Unit,
    onSubmit: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val currentOnSubmit by rememberUpdatedState(onSubmit)

    var newPassword by remember(user.id) { mutableStateOf("") }
    var showPassword by remember(user.id) { mutableStateOf(false) }
    var localError by remember(user.id) { mutableStateOf<String?>(null) }
    val displayedError = localError ?: errorMessage

    fun clearErrors() {
        localError = null
        onClearError()
    }

    fun handleConfirm() {
        if (isSubmitting) {
            return
        }
        val validationError = validateUserPassword(newPassword)
        if (validationError != null) {
            localError = validationError
            return
        }
        focusManager.clearFocus()
        clearErrors()
        AppHaptics.mediumImpact(view)
        currentOnSubmit(newPassword)
    }

    AdminUsersModalScaffold(
        title = "Đặt lại mật khẩu",
        isSubmitting = isSubmitting,
        onDismiss = onDismiss,
        bottomBar = {
            ProminentCapsuleButton(
                text = if (isSubmitting) "Đang lưu mật khẩu…" else "Lưu mật khẩu mới",
                onClick = { handleConfirm() },
                enabled = !isSubmitting,
                loading = isSubmitting,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_lock),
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
            text = "Đặt mật khẩu mới cho tài khoản ${user.username}. Tất cả phiên đang đăng nhập của người dùng này sẽ bị đăng xuất ngay lập tức.",
            style = typography.detail,
            color = colors.textSecondary,
        )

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

        PasswordEditorSection(
            label = "Mật khẩu mới",
            password = newPassword,
            showPassword = showPassword,
            enabled = !isSubmitting,
            onPasswordChange = { next ->
                clearErrors()
                newPassword = next
            },
            onToggleShowPassword = { showPassword = !showPassword },
            onGenerateRandom = {
                AppHaptics.selection(view)
                clearErrors()
                newPassword = StaffPortalHelpers.generateSecurePassword()
                showPassword = true
            },
        )
    }
}

@Composable
private fun PasswordEditorSection(
    label: String,
    password: String,
    showPassword: Boolean,
    enabled: Boolean,
    onPasswordChange: (String) -> Unit,
    onToggleShowPassword: () -> Unit,
    onGenerateRandom: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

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
            TextButton(
                onClick = onGenerateRandom,
                enabled = enabled,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_sparkle),
                    contentDescription = null,
                    tint = colors.accentText,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(modifier = Modifier.size(6.dp))
                Text(
                    text = "Tạo ngẫu nhiên",
                    style = typography.detailSemibold,
                    color = colors.accentText,
                )
            }
        }

        AppInputField(
            value = password,
            onValueChange = onPasswordChange,
            placeholder = "Tối thiểu 6 ký tự",
            enabled = enabled,
            singleLine = true,
            visualTransformation = if (showPassword) {
                VisualTransformation.None
            } else {
                PasswordVisualTransformation()
            },
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Password,
                autoCorrectEnabled = false,
                imeAction = ImeAction.Done,
            ),
            modifier = Modifier
                .fillMaxWidth()
                .semantics { contentDescription = label },
            trailingIcon = {
                IconButton(
                    onClick = onToggleShowPassword,
                    enabled = enabled,
                    modifier = Modifier.size(AppLayout.minTouchTarget),
                ) {
                    Icon(
                        painter = painterResource(
                            id = if (showPassword) R.drawable.ic_keben_eye_off else R.drawable.ic_keben_eye,
                        ),
                        contentDescription = if (showPassword) "Ẩn mật khẩu" else "Hiện mật khẩu",
                        modifier = Modifier.size(20.dp),
                    )
                }
            },
        )
    }
}

@Composable
private fun CounselorMultiSchoolPicker(
    title: String,
    schools: StableList<School>,
    selectedIds: StableList<String>,
    lockedSchoolId: String?,
    lockedSchoolLabel: String,
    searchQuery: String,
    enabled: Boolean,
    onSearchQueryChange: (String) -> Unit,
    onToggleSchool: (String) -> Unit,
    onSelectAll: () -> Unit,
    onClearAll: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isLocked = !lockedSchoolId.isNullOrBlank()
    val selectedSet = remember(selectedIds) { selectedIds.toSet() }
    val normalizedSearch = remember(searchQuery) {
        StaffPortalHelpers.normalizeSearchText(searchQuery.trim())
    }
    val filteredSchools = remember(schools, normalizedSearch) {
        if (normalizedSearch.isEmpty()) {
            schools
        } else {
            schools.filter { school ->
                StaffPortalHelpers.normalizeSearchText("${school.name} ${school.id} ${school.level}")
                    .contains(normalizedSearch)
            }
        }
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = title,
            style = typography.detailSemibold,
            color = colors.textSecondary,
        )

        if (isLocked) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                color = colors.inputBackground,
                border = BorderStroke(1.dp, colors.cardStroke),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Checkbox(
                        checked = true,
                        onCheckedChange = null,
                        enabled = false,
                        colors = CheckboxDefaults.colors(
                            checkedColor = colors.prominentAccentFill,
                            uncheckedColor = colors.inputStroke,
                            checkmarkColor = colors.onProminent,
                            disabledCheckedColor = colors.prominentAccentFill.copy(alpha = 0.55f),
                            disabledUncheckedColor = colors.cardStroke,
                        ),
                    )
                    Text(
                        text = lockedSchoolLabel,
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                    )
                }
            }
            return
        }

        if (schools.isEmpty()) {
            Text(
                text = "Chưa có danh sách trường.",
                style = typography.caption,
                color = colors.textSecondary,
            )
            return
        }

        if (schools.size > USERS_SCHOOL_SEARCH_THRESHOLD) {
            AppInputField(
                value = searchQuery,
                onValueChange = onSearchQueryChange,
                placeholder = "Lọc tên trường…",
                enabled = enabled,
                singleLine = true,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Lọc trường phân công" },
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Rounded.Search,
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            TextButton(
                onClick = onSelectAll,
                enabled = enabled,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Chọn tất cả",
                    style = typography.captionSemibold,
                    color = colors.accentText,
                )
            }
            TextButton(
                onClick = onClearAll,
                enabled = enabled && selectedIds.isNotEmpty(),
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Bỏ chọn",
                    style = typography.captionSemibold,
                    color = colors.textSecondary,
                )
            }
        }

        if (filteredSchools.isEmpty()) {
            Text(
                text = "Không tìm thấy trường phù hợp.",
                style = typography.caption,
                color = colors.textSecondary,
            )
        } else {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                for (school in filteredSchools) {
                    val isChecked = school.id in selectedSet
                    val schoolLabel = StaffPortalHelpers.formatSchoolDisplay(school)
                    val rowShape = RoundedCornerShape(AppLayout.inputCornerRadius)
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .clip(rowShape)
                            .toggleable(
                                value = isChecked,
                                enabled = enabled,
                                role = Role.Checkbox,
                                onValueChange = { onToggleSchool(school.id) },
                            )
                            .semantics(mergeDescendants = true) {
                                stateDescription = if (isChecked) "Đã chọn" else "Chưa chọn"
                            },
                        shape = rowShape,
                        color = if (isChecked) colors.accent.copy(alpha = 0.08f) else colors.inputBackground,
                        border = BorderStroke(
                            width = 1.dp,
                            color = if (isChecked) colors.accent.copy(alpha = 0.36f) else colors.cardStroke,
                        ),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Checkbox(
                                checked = isChecked,
                                onCheckedChange = null,
                                enabled = enabled,
                                colors = CheckboxDefaults.colors(
                                    checkedColor = colors.prominentAccentFill,
                                    uncheckedColor = colors.inputStroke,
                                    checkmarkColor = colors.onProminent,
                                    disabledCheckedColor = colors.prominentAccentFill.copy(alpha = 0.42f),
                                    disabledUncheckedColor = colors.cardStroke,
                                ),
                            )
                            Text(
                                text = schoolLabel,
                                style = typography.detailMedium,
                                color = colors.textPrimary,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }

        if (selectedIds.isEmpty()) {
            Text(
                text = "Tư vấn viên chưa gắn trường nào sẽ không thấy vụ việc.",
                style = typography.captionSemibold,
                color = colors.statusWarning,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AdminUsersModalScaffold(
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

private suspend fun <T> runAdminUsersRequest(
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

private fun validateUserPassword(password: String): String? {
    val scalarCount = CaseTextFormat.unicodeScalarCount(password)
    val utf8Bytes = password.toByteArray(Charsets.UTF_8).size
    if (scalarCount < USERS_MIN_PASSWORD_SCALARS || utf8Bytes > USERS_MAX_PASSWORD_BYTES) {
        return "Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8."
    }
    return null
}

private fun adminUserRoleLabel(role: String): String = when (role) {
    "school_staff" -> "Nhà trường"
    "counselor" -> "Tư vấn viên"
    "student" -> "Học sinh"
    "admin" -> "Quản trị viên"
    else -> role
}

private fun adminUserRoleTint(
    role: String,
    colors: KeBenColors,
): Color = when (role) {
    "admin" -> colors.laneRed
    "counselor" -> colors.accentText
    "school_staff" -> colors.laneOrange
    "student" -> colors.laneGreen
    else -> colors.textSecondary
}
