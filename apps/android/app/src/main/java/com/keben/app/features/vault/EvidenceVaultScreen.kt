package com.keben.app.features.vault

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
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
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Clear
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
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
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ProtectedEvidenceImage
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.horizontalShake
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val VAULT_SEARCH_DEBOUNCE_MS = 150L
private const val VAULT_WIDE_GRID_BREAKPOINT_DP = 600
private const val VAULT_CARD_THUMBNAIL_DIMENSION = 420
private const val VAULT_CARD_PRESSED_SCALE = 0.985f
private const val VAULT_CARD_PRESSED_ALPHA = 0.92f

@Immutable
private data class PreservedSensitiveReport(
    val sha256: String,
    val note: String,
)

@Immutable
private sealed class ActiveVaultSheet {
    data object Add : ActiveVaultSheet()

    data class Detail(val item: VaultItem) : ActiveVaultSheet()

    data class EditMetadata(val item: VaultItem) : ActiveVaultSheet()

    data class SendToCase(val item: VaultItem) : ActiveVaultSheet()

    data class SendPdfPack(val items: List<VaultItem>) : ActiveVaultSheet()
}

@Immutable
private sealed class PendingVaultTransition {
    data class EditMetadata(val item: VaultItem) : PendingVaultTransition()

    data class SendToCase(val item: VaultItem) : PendingVaultTransition()

    data class CreateNewCaseWithItem(val item: VaultItem) : PendingVaultTransition()

    data object CreateBlankCase : PendingVaultTransition()

    data class DeleteItem(val item: VaultItem) : PendingVaultTransition()

    data class SensitiveRedReport(
        val sha256: String,
        val note: String,
    ) : PendingVaultTransition()
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EvidenceVaultScreen(
    appState: AppState,
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    onOpenSettings: () -> Unit,
    onTriggerSensitiveRedReport: (sha256: String, note: String) -> Unit,
    onCreateReportWithVaultItem: (VaultItem) -> Unit,
    modifier: Modifier = Modifier,
    onCreateBlankReport: (() -> Unit)? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val windowInfo = LocalWindowInfo.current
    val windowWidthDp = windowInfo.containerSize.width / density.density
    val isAccessibilityFontScale = density.fontScale >= VAULT_ACCESSIBILITY_FONT_SCALE

    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnOpenSettings by rememberUpdatedState(onOpenSettings)
    val currentOnTriggerSensitiveRedReport by rememberUpdatedState(onTriggerSensitiveRedReport)
    val currentOnCreateReportWithVaultItem by rememberUpdatedState(onCreateReportWithVaultItem)
    val currentOnCreateBlankReport by rememberUpdatedState(onCreateBlankReport)

    val session by appState.session.collectAsStateWithLifecycle()
    val isStudentAccount = (session?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
    val currentIsStudentAccount by rememberUpdatedState(isStudentAccount)
    val isUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()
    val vaultItems by vault.items.collectAsStateWithLifecycle()
    val hasPin by vault.hasPin.collectAsStateWithLifecycle()
    val hasExistingVaultData by vault.hasExistingVaultData.collectAsStateWithLifecycle()
    val pinLockoutRemaining by vault.pinLockoutRemainingSeconds.collectAsStateWithLifecycle()
    val canUseBiometrics by vault.canUseBiometrics.collectAsStateWithLifecycle()

    var pinInput by remember { mutableStateOf("") }
    var showPin by remember { mutableStateOf(false) }
    var unlockError by remember { mutableStateOf<String?>(null) }
    var isUnlockingBiometrics by remember { mutableStateOf(false) }
    var isUnlockingPin by remember { mutableStateOf(false) }
    var pinLockoutTotalSeconds by remember { mutableIntStateOf(0) }
    var shakeTrigger by remember { mutableIntStateOf(0) }
    var showsForgotPinDialog by remember { mutableStateOf(false) }

    var revealedItemIds by remember { mutableStateOf<Set<String>>(emptySet()) }
    var searchQuery by remember { mutableStateOf("") }
    var cachedFilteredItems by remember { mutableStateOf<List<VaultItem>>(emptyList()) }
    var isSelecting by remember { mutableStateOf(false) }
    var selectedItemIds by remember { mutableStateOf<Set<String>>(emptySet()) }

    var activeSheet by remember { mutableStateOf<ActiveVaultSheet?>(null) }
    var pendingTransition by remember { mutableStateOf<PendingVaultTransition?>(null) }
    var itemPendingDelete by remember { mutableStateOf<VaultItem?>(null) }
    var actionFeedback by remember { mutableStateOf<String?>(null) }
    var actionError by remember { mutableStateOf<String?>(null) }
    var preservedSensitiveReport by remember { mutableStateOf<PreservedSensitiveReport?>(null) }

    var pendingExportPdfItems by remember { mutableStateOf<List<VaultItem>?>(null) }
    var isExportingPdf by remember { mutableStateOf(false) }
    var exportPdfJob by remember { mutableStateOf<Job?>(null) }
    var lastExportedPdfFile by remember { mutableStateOf<File?>(null) }
    var observedUserId by remember { mutableStateOf(session?.userId) }

    val displayedItems = if (isUnlocked) cachedFilteredItems else emptyList()
    val allFilteredSelected = remember(isSelecting, displayedItems, selectedItemIds) {
        isSelecting &&
            displayedItems.isNotEmpty() &&
            displayedItems.all { item -> item.id in selectedItemIds }
    }

    val columnCount = when {
        isAccessibilityFontScale -> 1
        windowWidthDp >= VAULT_WIDE_GRID_BREAKPOINT_DP -> 3
        else -> 2
    }

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun clearTransientStateOnLock() {
        dismissKeyboard()
        isUnlockingPin = false
        revealedItemIds = emptySet()
        searchQuery = ""
        cachedFilteredItems = emptyList()
        isSelecting = false
        selectedItemIds = emptySet()
        pinInput = ""
        showPin = false
        unlockError = null
        showsForgotPinDialog = false
        actionFeedback = null
        actionError = null
        pendingTransition = null
        activeSheet = null
        itemPendingDelete = null
        pendingExportPdfItems = null
        exportPdfJob?.cancel()
        exportPdfJob = null
        isExportingPdf = false
        val activePdf = lastExportedPdfFile
        lastExportedPdfFile = null
        val appContext = context.applicationContext ?: context
        vault.deleteTemporaryFileAsync(activePdf)
        vault.runTemporaryCleanupAsync {
            cleanupSharedVaultPdfDirectory(appContext)
        }
    }

    fun lockVaultAndClearTransientState() {
        preservedSensitiveReport = null
        clearTransientStateOnLock()
        vault.lock()
        AppHaptics.selection(view)
    }

    fun toggleSelection(itemId: String) {
        selectedItemIds = if (itemId in selectedItemIds) {
            selectedItemIds - itemId
        } else {
            selectedItemIds + itemId
        }
        AppHaptics.selection(view)
    }

    fun toggleReveal(itemId: String) {
        revealedItemIds = if (itemId in revealedItemIds) {
            revealedItemIds - itemId
        } else {
            revealedItemIds + itemId
        }
        AppHaptics.selection(view)
    }

    fun unlockWithBiometrics() {
        if (!isStudentAccount || isUnlockingBiometrics || isUnlockingPin) {
            return
        }
        val hostActivity = context.findVaultHostFragmentActivity()
        if (hostActivity == null) {
            unlockError = "Không thể mở xác thực sinh trắc học trên thiết bị này."
            return
        }
        dismissKeyboard()
        isUnlockingBiometrics = true
        unlockError = null
        coroutineScope.launch {
            try {
                var biometricOutcome: BiometricOutcome? = null
                val result = vault.unlockWithBiometrics(
                    activity = hostActivity,
                    biometrics = biometrics,
                    title = "Mở khóa Két bằng chứng",
                    subtitle = "Xác thực sinh trắc học để mở Két bằng chứng.",
                    onOutcome = { outcome -> biometricOutcome = outcome },
                )
                when {
                    result is VaultUnlockResult.Unlocked -> {
                        pinInput = ""
                        showPin = false
                        unlockError = null
                        pinLockoutTotalSeconds = 0
                        AppHaptics.success(view)
                    }
                    result is VaultUnlockResult.CorruptedData -> {
                        AppHaptics.error(view)
                        unlockError = VaultError.CorruptedData.message
                    }
                    biometricOutcome == BiometricOutcome.CANCELLED -> Unit
                    biometricOutcome == BiometricOutcome.UNAVAILABLE -> {
                        vault.refreshBiometricsStateAsync()
                        unlockError = biometrics.lastErrorMessage()
                            ?.takeIf { message -> message.isNotBlank() }
                            ?: "${biometrics.label()} hiện không khả dụng trên thiết bị này."
                    }
                    else -> {
                        AppHaptics.error(view)
                        unlockError = biometrics.lastErrorMessage()
                            ?.takeIf { message -> message.isNotBlank() }
                            ?: "Không thể mở khóa Két bằng ${biometrics.label()}."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isUnlockingBiometrics = false
            }
        }
    }

    fun unlockWithPin() {
        if (!isStudentAccount || isUnlockingPin || isUnlockingBiometrics) {
            return
        }
        val remainingBefore = vault.pinLockoutRemainingSeconds.value
        if (remainingBefore > 0) {
            if (remainingBefore > pinLockoutTotalSeconds) {
                pinLockoutTotalSeconds = remainingBefore
            }
            unlockError = null
            return
        }
        val candidate = pinInput.trim()
        if (candidate.isEmpty()) {
            return
        }
        dismissKeyboard()
        isUnlockingPin = true
        unlockError = null
        pinInput = ""
        showPin = false
        coroutineScope.launch {
            try {
                when (val result = vault.unlockWithPin(candidate)) {
                    VaultUnlockResult.Unlocked -> {
                        unlockError = null
                        pinLockoutTotalSeconds = 0
                        AppHaptics.success(view)
                        if (vault.needsBiometricSlotRewrap.value && vault.canUseBiometrics.value) {
                            context.findVaultHostFragmentActivity()?.let { hostActivity ->
                                vault.rewrapBiometricSlotWithBiometrics(
                                    activity = hostActivity,
                                    biometrics = biometrics,
                                    title = "Cập nhật sinh trắc học",
                                    subtitle = "Xác thực để tiếp tục mở khóa Két bằng sinh trắc học.",
                                )
                            }
                        }
                    }
                    VaultUnlockResult.InvalidPin -> {
                        AppHaptics.error(view)
                        shakeTrigger += 1
                        unlockError = resolveInvalidVaultPinMessage(vault)
                    }
                    is VaultUnlockResult.LockedOut -> {
                        AppHaptics.error(view)
                        if (result.remainingSeconds > pinLockoutTotalSeconds) {
                            pinLockoutTotalSeconds = result.remainingSeconds
                        }
                        unlockError = null
                    }
                    VaultUnlockResult.CorruptedData -> {
                        AppHaptics.error(view)
                        unlockError = VaultError.CorruptedData.message
                    }
                    VaultUnlockResult.Failed -> {
                        AppHaptics.error(view)
                        unlockError = "Không thể mở khóa Két. Vui lòng thử lại."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isUnlockingPin = false
            }
        }
    }

    fun startExportPdf(targets: List<VaultItem>) {
        if (isExportingPdf || targets.isEmpty() || !vault.isUnlocked.value) {
            return
        }
        exportPdfJob?.cancel()
        isExportingPdf = true
        actionError = null
        exportPdfJob = coroutineScope.launch {
            try {
                val exportedFile = vault.writeShareablePdfFile(targets)
                if (!vault.isUnlocked.value) {
                    vault.deleteTemporaryFileAsync(exportedFile)
                    return@launch
                }
                val previousFile = lastExportedPdfFile
                val sharedFile = shareVaultPdfFile(context, exportedFile, vault)
                lastExportedPdfFile = sharedFile
                if (previousFile != null && previousFile != sharedFile) {
                    vault.deleteTemporaryFileAsync(previousFile)
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (vault.isUnlocked.value) {
                    AppHaptics.error(view)
                    actionError = resolveVaultErrorMessage(error)
                }
            } finally {
                isExportingPdf = false
                exportPdfJob = null
            }
        }
    }

    fun deleteVaultItem(target: VaultItem) {
        coroutineScope.launch {
            try {
                vault.deleteItem(target)
                revealedItemIds = revealedItemIds - target.id
                selectedItemIds = selectedItemIds - target.id
                if (vault.items.value.size <= 1) {
                    isSelecting = false
                    selectedItemIds = emptySet()
                }
                AppHaptics.success(view)
                actionFeedback = "Đã xóa bằng chứng khỏi Két."
                actionError = null
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                actionError = resolveVaultErrorMessage(error)
            }
        }
    }

    LaunchedEffect(vault, isStudentAccount) {
        if (!isStudentAccount) {
            preservedSensitiveReport = null
            pinLockoutTotalSeconds = 0
            clearTransientStateOnLock()
            if (vault.isUnlocked.value) {
                vault.lock()
            }
            return@LaunchedEffect
        }
        vault.hydrateInitialStateIfNeeded()
        vault.refreshBiometricsStateAsync()
        vault.refreshLockoutState()
    }

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (currentUserId != observedUserId) {
            observedUserId = currentUserId
            preservedSensitiveReport = null
            pinLockoutTotalSeconds = 0
            clearTransientStateOnLock()
        }
    }

    LaunchedEffect(isUnlocked) {
        if (!isUnlocked) {
            clearTransientStateOnLock()
            vault.refreshLockoutState()
        } else {
            pinLockoutTotalSeconds = 0
            unlockError = null
            showsForgotPinDialog = false
        }
    }

    LaunchedEffect(isUnlocked, vaultItems, searchQuery) {
        if (!isUnlocked) {
            cachedFilteredItems = emptyList()
            return@LaunchedEffect
        }
        val trimmed = searchQuery.trim()
        if (trimmed.isEmpty()) {
            cachedFilteredItems = vaultItems
            return@LaunchedEffect
        }
        delay(VAULT_SEARCH_DEBOUNCE_MS)
        cachedFilteredItems = filterVaultItems(vaultItems, trimmed)
    }

    LaunchedEffect(vaultItems) {
        val validIds = vaultItems.mapTo(HashSet(vaultItems.size)) { item -> item.id }
        val prunedSelection = selectedItemIds.filterTo(HashSet()) { id -> id in validIds }
        if (prunedSelection.size != selectedItemIds.size) {
            selectedItemIds = prunedSelection
        }
        val prunedRevealed = revealedItemIds.filterTo(HashSet()) { id -> id in validIds }
        if (prunedRevealed.size != revealedItemIds.size) {
            revealedItemIds = prunedRevealed
        }
    }

    LaunchedEffect(activeSheet, pendingTransition, isStudentAccount) {
        if (!isStudentAccount) {
            pendingTransition = null
            return@LaunchedEffect
        }
        if (activeSheet != null) {
            return@LaunchedEffect
        }
        val next = pendingTransition ?: return@LaunchedEffect
        pendingTransition = null
        when (next) {
            is PendingVaultTransition.SensitiveRedReport -> {
                currentOnTriggerSensitiveRedReport(next.sha256, next.note)
            }
            is PendingVaultTransition.CreateNewCaseWithItem -> {
                currentOnCreateReportWithVaultItem(next.item)
            }
            PendingVaultTransition.CreateBlankCase -> {
                currentOnCreateBlankReport?.invoke()
            }
            is PendingVaultTransition.EditMetadata -> {
                if (vault.isUnlocked.value) {
                    activeSheet = ActiveVaultSheet.EditMetadata(next.item)
                }
            }
            is PendingVaultTransition.SendToCase -> {
                if (vault.isUnlocked.value) {
                    activeSheet = ActiveVaultSheet.SendToCase(next.item)
                }
            }
            is PendingVaultTransition.DeleteItem -> {
                if (vault.isUnlocked.value) {
                    itemPendingDelete = next.item
                }
            }
        }
    }

    LaunchedEffect(pinLockoutRemaining) {
        if (pinLockoutRemaining > pinLockoutTotalSeconds) {
            pinLockoutTotalSeconds = pinLockoutRemaining
        } else if (pinLockoutRemaining == 0) {
            pinLockoutTotalSeconds = 0
        }
    }

    LaunchedEffect(pinLockoutRemaining > 0) {
        if (pinLockoutRemaining <= 0) {
            return@LaunchedEffect
        }
        while (isActive) {
            delay(VAULT_LOCKOUT_POLL_INTERVAL_MS)
            val remaining = vault.pinLockoutRemainingSeconds.value
            if (remaining <= 0) {
                break
            }
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> {
                    if (currentIsStudentAccount) {
                        vault.refreshLockoutState()
                        coroutineScope.launch {
                            vault.refreshBiometricsStateAsync()
                        }
                    }
                }
                Lifecycle.Event.ON_PAUSE,
                Lifecycle.Event.ON_STOP -> {
                    dismissKeyboard()
                    revealedItemIds = emptySet()
                    showPin = false
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            revealedItemIds = emptySet()
            pinInput = ""
            showPin = false
            exportPdfJob?.cancel()
            exportPdfJob = null
            isExportingPdf = false
        }
    }

    Scaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = colors.canvasBackground,
        contentColor = colors.textPrimary,
        contentWindowInsets = WindowInsets.safeDrawing.only(
            WindowInsetsSides.Horizontal + WindowInsetsSides.Top,
        ),
        topBar = {
            TopAppBar(
                title = {
                    Text(
                        text = "Két",
                        style = typography.title2,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.semantics { heading() },
                    )
                },
                navigationIcon = {
                    if (isStudentAccount && isUnlocked && isSelecting) {
                        TextButton(
                            onClick = {
                                selectedItemIds = if (allFilteredSelected) {
                                    selectedItemIds - displayedItems.mapTo(HashSet()) { item -> item.id }
                                } else {
                                    selectedItemIds + displayedItems.mapTo(HashSet()) { item -> item.id }
                                }
                                AppHaptics.selection(view)
                            },
                            enabled = displayedItems.isNotEmpty(),
                            modifier = Modifier.defaultMinSize(
                                minWidth = AppLayout.minTouchTarget,
                                minHeight = AppLayout.minTouchTarget,
                            ),
                        ) {
                            Text(
                                text = if (allFilteredSelected) "Bỏ chọn" else "Chọn hết",
                                style = typography.detailSemibold,
                                color = if (displayedItems.isNotEmpty()) {
                                    colors.accentText
                                } else {
                                    colors.textTertiary
                                },
                            )
                        }
                    } else {
                        IconButton(
                            onClick = {
                                dismissKeyboard()
                                currentOnOpenSettings()
                            },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.Settings,
                                contentDescription = "Cài đặt",
                                tint = colors.textPrimary,
                            )
                        }
                    }
                },
                actions = {
                    if (isStudentAccount && isUnlocked) {
                        if (isSelecting) {
                            TextButton(
                                onClick = {
                                    isSelecting = false
                                    selectedItemIds = emptySet()
                                    AppHaptics.selection(view)
                                },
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
                        } else {
                            if (vaultItems.size > 1) {
                                IconButton(
                                    onClick = {
                                        isSelecting = true
                                        selectedItemIds = emptySet()
                                        AppHaptics.selection(view)
                                    },
                                    modifier = Modifier.size(AppLayout.minTouchTarget),
                                ) {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_check_circle),
                                        contentDescription = "Chọn nhiều mục",
                                        tint = colors.textPrimary,
                                        modifier = Modifier.size(22.dp),
                                    )
                                }
                            }

                            IconButton(
                                onClick = { lockVaultAndClearTransientState() },
                                modifier = Modifier.size(AppLayout.minTouchTarget),
                            ) {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_lock),
                                    contentDescription = "Khóa Két ngay",
                                    tint = colors.textPrimary,
                                    modifier = Modifier.size(22.dp),
                                )
                            }

                            IconButton(
                                onClick = {
                                    dismissKeyboard()
                                    activeSheet = ActiveVaultSheet.Add
                                },
                                modifier = Modifier.size(AppLayout.minTouchTarget),
                            ) {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_plus),
                                    contentDescription = "Thêm bằng chứng",
                                    tint = colors.accentText,
                                    modifier = Modifier.size(22.dp),
                                )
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
        if (!isStudentAccount) {
            NonStudentVaultNotice(
                role = session?.role.orEmpty(),
                modifier = Modifier
                    .fillMaxSize()
                    .padding(innerPadding),
            )
        } else {
            AnimatedContent(
                targetState = isUnlocked,
                transitionSpec = {
                    if (reduceMotion) {
                        EnterTransition.None togetherWith ExitTransition.None
                    } else {
                        fadeIn(AppMotion.feedbackTween()) togetherWith fadeOut(AppMotion.feedbackTween())
                    }
                },
                label = "vaultLockState",
                modifier = Modifier
                    .fillMaxSize()
                    .padding(innerPadding)
                    .imePadding(),
            ) { unlocked ->
                if (!unlocked) {
                    VaultLockedContent(
                        vault = vault,
                        biometrics = biometrics,
                        canUseBiometrics = canUseBiometrics,
                        hasPin = hasPin,
                        hasExistingVaultData = hasExistingVaultData,
                        hasPreservedSensitiveReport = preservedSensitiveReport != null,
                        pinInput = pinInput,
                        onPinInputChange = { rawValue ->
                            val cleaned = filterVaultPinDigits(rawValue)
                            if (cleaned != pinInput) {
                                pinInput = cleaned
                            }
                            if (cleaned.isNotEmpty()) {
                                unlockError = null
                            }
                        },
                        showPin = showPin,
                        onToggleShowPin = { showPin = !showPin },
                        isUnlockingBiometrics = isUnlockingBiometrics,
                        isUnlockingPin = isUnlockingPin,
                        pinLockoutRemaining = pinLockoutRemaining,
                        pinLockoutTotalSeconds = pinLockoutTotalSeconds,
                        unlockError = unlockError,
                        onUnlockErrorChange = { message -> unlockError = message },
                        shakeTrigger = shakeTrigger,
                        onUnlockWithBiometrics = { unlockWithBiometrics() },
                        onUnlockWithPin = { unlockWithPin() },
                        onForgotPin = {
                            dismissKeyboard()
                            showsForgotPinDialog = true
                        },
                        onOpenDeviceSettings = { openAndroidSecuritySettings(context) },
                        onDismissKeyboard = { dismissKeyboard() },
                    )
                } else {
                    val actionTargets = remember(isSelecting, vaultItems, selectedItemIds, displayedItems) {
                        if (isSelecting) {
                            vaultItems.filter { item -> item.id in selectedItemIds }
                        } else {
                            displayedItems
                        }
                    }

                    Box(
                        modifier = Modifier.fillMaxSize(),
                        contentAlignment = Alignment.TopCenter,
                    ) {
                        LazyVerticalGrid(
                            columns = GridCells.Fixed(columnCount),
                            modifier = Modifier
                                .widthIn(max = 720.dp)
                                .fillMaxSize(),
                            contentPadding = PaddingValues(
                                start = AppLayout.pageHorizontal,
                                top = AppLayout.pageTop,
                                end = AppLayout.pageHorizontal,
                                bottom = AppLayout.pageBottom,
                            ),
                            horizontalArrangement = Arrangement.spacedBy(14.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            if (vaultItems.isNotEmpty()) {
                                item(
                                    key = "vault-search-bar",
                                    span = { GridItemSpan(maxLineSpan) },
                                    contentType = "vault-search-bar",
                                ) {
                                    AppInputField(
                                        value = searchQuery,
                                        onValueChange = { next -> searchQuery = next },
                                        placeholder = "Tìm nền tảng, người liên quan, ghi chú…",
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .semantics {
                                                contentDescription = "Tìm kiếm bằng chứng trong Két"
                                            },
                                        singleLine = true,
                                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                                        keyboardActions = KeyboardActions(
                                            onSearch = { dismissKeyboard() },
                                        ),
                                        leadingIcon = {
                                            Icon(
                                                imageVector = Icons.Rounded.Search,
                                                contentDescription = null,
                                                modifier = Modifier.size(20.dp),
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
                                }
                            }

                            val preserved = preservedSensitiveReport
                            if (preserved != null) {
                                item(
                                    key = "vault-preserved-sensitive",
                                    span = { GridItemSpan(maxLineSpan) },
                                    contentType = "vault-preserved-sensitive",
                                ) {
                                    PreservedSensitiveReportCard(
                                        preserved = preserved,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                        onOpenRedReport = {
                                            preservedSensitiveReport = null
                                            currentOnTriggerSensitiveRedReport(
                                                preserved.sha256,
                                                preserved.note,
                                            )
                                        },
                                        onDismiss = { preservedSensitiveReport = null },
                                    )
                                }
                            }

                            if (vaultItems.isNotEmpty()) {
                                item(
                                    key = "vault-action-strip",
                                    span = { GridItemSpan(maxLineSpan) },
                                    contentType = "vault-action-strip",
                                ) {
                                    VaultActionStrip(
                                        itemCount = actionTargets.size,
                                        isSelectionMode = isSelecting,
                                        isExportingPdf = isExportingPdf,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                        onRequestExportPdf = {
                                            if (actionTargets.isNotEmpty() && !isExportingPdf) {
                                                pendingExportPdfItems = actionTargets
                                            }
                                        },
                                        onSendPdfPack = {
                                            if (actionTargets.isNotEmpty()) {
                                                activeSheet = ActiveVaultSheet.SendPdfPack(actionTargets)
                                            }
                                        },
                                    )
                                }
                            }

                            val feedbackText = actionFeedback
                            if (feedbackText != null) {
                                item(
                                    key = "vault-action-feedback",
                                    span = { GridItemSpan(maxLineSpan) },
                                    contentType = "vault-notice-banner",
                                ) {
                                    NoticeBanner(
                                        message = feedbackText,
                                        tint = colors.statusPositive,
                                        iconRes = R.drawable.ic_keben_check_circle,
                                        onDismiss = { actionFeedback = null },
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Polite
                                        },
                                    )
                                }
                            }

                            val errorText = actionError
                            if (errorText != null) {
                                item(
                                    key = "vault-action-error",
                                    span = { GridItemSpan(maxLineSpan) },
                                    contentType = "vault-notice-banner",
                                ) {
                                    NoticeBanner(
                                        message = errorText,
                                        tint = colors.statusCritical,
                                        iconRes = R.drawable.ic_keben_warning,
                                        onDismiss = { actionError = null },
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Assertive
                                        },
                                    )
                                }
                            }

                            when {
                                vaultItems.isEmpty() -> {
                                    item(
                                        key = "vault-empty-state",
                                        span = { GridItemSpan(maxLineSpan) },
                                        contentType = "vault-empty-state",
                                    ) {
                                        VaultEmptyCard(
                                            onAdd = { activeSheet = ActiveVaultSheet.Add },
                                        )
                                    }
                                }

                                displayedItems.isEmpty() -> {
                                    item(
                                        key = "vault-search-empty",
                                        span = { GridItemSpan(maxLineSpan) },
                                        contentType = "vault-search-empty",
                                    ) {
                                        VaultSearchEmptyCard(
                                            query = searchQuery.trim(),
                                        )
                                    }
                                }

                                else -> {
                                    items(
                                        items = displayedItems,
                                        key = { item -> item.id },
                                        contentType = { "vault-item-card" },
                                    ) { item ->
                                        VaultItemCard(
                                            item = item,
                                            vault = vault,
                                            isVaultUnlocked = isUnlocked,
                                            isRevealed = item.id in revealedItemIds,
                                            isSelecting = isSelecting,
                                            isSelected = item.id in selectedItemIds,
                                            onToggleSelect = { toggleSelection(item.id) },
                                            onToggleReveal = { toggleReveal(item.id) },
                                            onOpenDetail = { activeSheet = ActiveVaultSheet.Detail(item) },
                                            onEditMetadata = {
                                                activeSheet = ActiveVaultSheet.EditMetadata(item)
                                            },
                                            onSendToCase = {
                                                activeSheet = ActiveVaultSheet.SendToCase(item)
                                            },
                                            onRequestDelete = { itemPendingDelete = item },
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

    if (isStudentAccount) {
        when (val sheet = activeSheet) {
            ActiveVaultSheet.Add -> {
                AddEvidenceSheet(
                    vault = vault,
                    onDismiss = { activeSheet = null },
                    onSaved = {
                        actionFeedback = "Đã mã hóa và lưu bằng chứng vào Két."
                        actionError = null
                    },
                    onSensitiveBlocked = { sha256, note ->
                        preservedSensitiveReport = PreservedSensitiveReport(
                            sha256 = sha256,
                            note = note,
                        )
                    },
                    onTriggerSensitiveRedReport = { sha256, note ->
                        preservedSensitiveReport = null
                        pendingTransition = PendingVaultTransition.SensitiveRedReport(
                            sha256 = sha256,
                            note = note,
                        )
                    },
                )
            }

            is ActiveVaultSheet.Detail -> {
                VaultItemDetailSheet(
                    item = sheet.item,
                    vault = vault,
                    isRevealed = sheet.item.id in revealedItemIds,
                    onToggleReveal = { toggleReveal(sheet.item.id) },
                    onEditMetadata = { latestItem ->
                        pendingTransition = PendingVaultTransition.EditMetadata(latestItem)
                        activeSheet = null
                    },
                    onSendToCase = { latestItem ->
                        pendingTransition = PendingVaultTransition.SendToCase(latestItem)
                        activeSheet = null
                    },
                    onRequestDelete = { latestItem ->
                        pendingTransition = PendingVaultTransition.DeleteItem(latestItem)
                        activeSheet = null
                    },
                    onDismiss = { activeSheet = null },
                )
            }

            is ActiveVaultSheet.EditMetadata -> {
                EditVaultItemMetadataSheet(
                    item = sheet.item,
                    vault = vault,
                    onSaved = {
                        actionFeedback = "Đã cập nhật ghi chú bằng chứng."
                        actionError = null
                    },
                    onDismiss = { activeSheet = null },
                )
            }

            is ActiveVaultSheet.SendToCase -> {
                SendVaultItemToCaseSheet(
                    appState = appState,
                    vault = vault,
                    item = sheet.item,
                    onCreateNewCaseWithItem = { chosenItem ->
                        pendingTransition = PendingVaultTransition.CreateNewCaseWithItem(chosenItem)
                        activeSheet = null
                    },
                    onAttached = { caseCode ->
                        actionFeedback = "Đã gửi bằng chứng vào hồ sơ $caseCode."
                        actionError = null
                    },
                    onDismiss = { activeSheet = null },
                )
            }

            is ActiveVaultSheet.SendPdfPack -> {
                val stableSheetItems = remember(sheet.items) { StableList(sheet.items) }
                SendVaultPdfPackToCaseSheet(
                    appState = appState,
                    vault = vault,
                    items = stableSheetItems,
                    onCreateNewReport = {
                        pendingTransition = if (sheet.items.size == 1) {
                            PendingVaultTransition.CreateNewCaseWithItem(sheet.items.first())
                        } else {
                            PendingVaultTransition.CreateBlankCase
                        }
                        activeSheet = null
                    },
                    onAttached = { caseCode ->
                        isSelecting = false
                        selectedItemIds = emptySet()
                        actionFeedback = "Đã gửi gói bằng chứng PDF vào hồ sơ $caseCode."
                        actionError = null
                    },
                    onDismiss = { activeSheet = null },
                )
            }

            null -> Unit
        }

        val deleteTarget = itemPendingDelete
        if (deleteTarget != null) {
            AlertDialog(
                onDismissRequest = { itemPendingDelete = null },
                shape = RoundedCornerShape(AppLayout.cardCornerRadius),
                containerColor = colors.cardBackground,
                titleContentColor = colors.textPrimary,
                textContentColor = colors.textSecondary,
                title = {
                    Text(
                        text = "Xóa bằng chứng khỏi Két?",
                        style = typography.title3,
                        color = colors.textPrimary,
                    )
                },
                text = {
                    Text(
                        text = "Tệp đã mã hóa trên thiết bị sẽ bị xóa hoàn toàn và không thể khôi phục.",
                        style = typography.subheadline,
                        color = colors.textSecondary,
                    )
                },
                confirmButton = {
                    TextButton(
                        onClick = {
                            itemPendingDelete = null
                            deleteVaultItem(deleteTarget)
                        },
                    ) {
                        Text(
                            text = "Xóa vĩnh viễn",
                            style = typography.action,
                            color = colors.statusCritical,
                        )
                    }
                },
                dismissButton = {
                    TextButton(onClick = { itemPendingDelete = null }) {
                        Text(
                            text = "Hủy",
                            style = typography.bodyMedium,
                            color = colors.textSecondary,
                        )
                    }
                },
            )
        }

        val exportTargets = pendingExportPdfItems
        if (exportTargets != null) {
            VaultPdfShareConfirmationDialog(
                onConfirm = {
                    pendingExportPdfItems = null
                    startExportPdf(exportTargets)
                },
                onDismiss = { pendingExportPdfItems = null },
            )
        }

        if (showsForgotPinDialog) {
            VaultForgotPinDialog(
                canUseBiometrics = canUseBiometrics,
                biometricLabel = biometrics.label(),
                onOpenSettings = { openAndroidSecuritySettings(context) },
                onDismiss = { showsForgotPinDialog = false },
            )
        }
    }
}

@Composable
private fun NonStudentVaultNotice(
    role: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState()),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = AppLayout.readingMaxWidth)
                .fillMaxWidth()
                .padding(horizontal = AppLayout.pageHorizontal)
                .padding(top = AppLayout.pageTop, bottom = AppLayout.pageBottom),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Icon(
                    painter = painterResource(id = R.drawable.ic_keben_info),
                    contentDescription = null,
                    tint = colors.statusInfo,
                    modifier = Modifier.size(22.dp),
                )
                Text(
                    text = CaseTextFormat.roleDisplayName(role),
                    style = typography.action,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics { heading() },
                )
            }

            Text(
                text = "Két bằng chứng mã hóa chỉ dành cho tài khoản học sinh.",
                style = typography.body,
                color = colors.textSecondary,
            )
        }
    }
}

@Composable
private fun VaultLockedContent(
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    canUseBiometrics: Boolean,
    hasPin: Boolean,
    hasExistingVaultData: Boolean,
    hasPreservedSensitiveReport: Boolean,
    pinInput: String,
    onPinInputChange: (String) -> Unit,
    showPin: Boolean,
    onToggleShowPin: () -> Unit,
    isUnlockingBiometrics: Boolean,
    isUnlockingPin: Boolean,
    pinLockoutRemaining: Int,
    pinLockoutTotalSeconds: Int,
    unlockError: String?,
    onUnlockErrorChange: (String?) -> Unit,
    shakeTrigger: Int,
    onUnlockWithBiometrics: () -> Unit,
    onUnlockWithPin: () -> Unit,
    onForgotPin: () -> Unit,
    onOpenDeviceSettings: () -> Unit,
    onDismissKeyboard: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isPinLockedOut = pinLockoutRemaining > 0

    Box(
        modifier = modifier
            .fillMaxSize()
            .pointerInput(Unit) {
                detectTapGestures {
                    onDismissKeyboard()
                }
            },
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = 460.dp)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = AppLayout.pageHorizontal, vertical = 24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            ShieldPose(
                pose = ShieldPoseKind.PRIVACY,
                size = 84.dp,
            )

            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = "Két đang khóa",
                    style = typography.title,
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.semantics { heading() },
                )
                Text(
                    text = "Mã hóa riêng trên thiết bị này.",
                    style = typography.body,
                    color = colors.textSecondary,
                    textAlign = TextAlign.Center,
                )
            }

            if (hasPreservedSensitiveReport) {
                NoticeBanner(
                    message = "Bạn có phiên hỗ trợ khẩn cấp chưa hoàn tất. Mở khóa Két để tiếp tục.",
                    tint = colors.laneRed,
                    iconRes = R.drawable.ic_keben_shield,
                )
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (canUseBiometrics) {
                    ProminentCapsuleButton(
                        text = "Mở khóa bằng ${biometrics.label()}",
                        onClick = onUnlockWithBiometrics,
                        enabled = !isUnlockingBiometrics && !isUnlockingPin,
                        loading = isUnlockingBiometrics,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_fingerprint),
                                contentDescription = null,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                    )
                }

                if (hasPin) {
                    VaultPinInputField(
                        value = pinInput,
                        onValueChange = onPinInputChange,
                        placeholder = "Nhập mã PIN Két",
                        isVisible = showPin,
                        onToggleVisibility = onToggleShowPin,
                        visibilityLabel = if (showPin) "Ẩn mã PIN" else "Hiện mã PIN",
                        enabled = !isUnlockingPin && !isUnlockingBiometrics && !isPinLockedOut,
                        isError = unlockError != null,
                        imeAction = ImeAction.Done,
                        onDone = onUnlockWithPin,
                        modifier = Modifier.horizontalShake(shakeTrigger),
                    )

                    SecondaryCapsuleButton(
                        text = if (isUnlockingPin) "Đang kiểm tra…" else "Mở khóa bằng mã PIN",
                        onClick = onUnlockWithPin,
                        enabled = !isUnlockingPin &&
                            !isUnlockingBiometrics &&
                            !isPinLockedOut &&
                            pinInput.trim().isNotEmpty(),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    TextButton(
                        onClick = onForgotPin,
                        modifier = Modifier
                            .align(Alignment.CenterHorizontally)
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                    ) {
                        Text(
                            text = "Quên mã PIN?",
                            style = typography.detailMedium,
                            color = colors.textSecondary,
                        )
                    }
                }

                if (!hasPin && !canUseBiometrics) {
                    if (hasExistingVaultData) {
                        VaultBiometricsRequiredRecoverySection(
                            onOpenSettings = onOpenDeviceSettings,
                        )
                    } else {
                        VaultPinSetupForm(
                            vault = vault,
                            onErrorChange = onUnlockErrorChange,
                        )
                    }
                }
            }

            if (pinLockoutRemaining > 0) {
                RateLimitCountdownBanner(
                    message = "Nhập sai PIN quá nhiều lần",
                    remainingSeconds = pinLockoutRemaining,
                    totalSeconds = pinLockoutTotalSeconds.coerceAtLeast(pinLockoutRemaining),
                )
            } else if (unlockError != null) {
                NoticeBanner(
                    message = unlockError,
                    tint = colors.statusCritical,
                    iconRes = R.drawable.ic_keben_warning,
                    modifier = Modifier.semantics {
                        liveRegion = LiveRegionMode.Assertive
                    },
                )
            }
        }
    }
}

@Composable
private fun PreservedSensitiveReportCard(
    preserved: PreservedSensitiveReport,
    isAccessibilityFontScale: Boolean,
    onOpenRedReport: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        NoticeBanner(
            message = "Mã đối chiếu cho tệp nhạy cảm vẫn được giữ để bạn mở báo cáo khẩn cấp.",
            tint = colors.laneRed,
            iconRes = R.drawable.ic_keben_shield,
        )

        SelectionContainer {
            Text(
                text = "SHA-256: ${EvidenceVaultStore.shortSha256(preserved.sha256)}",
                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                modifier = Modifier.semantics {
                    contentDescription = "Mã SHA-256: ${preserved.sha256}"
                },
            )
        }

        if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ProminentCapsuleButton(
                    text = "Mở báo cáo khẩn cấp",
                    onClick = onOpenRedReport,
                    isDestructive = true,
                    modifier = Modifier.fillMaxWidth(),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_shield),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
                SecondaryCapsuleButton(
                    text = "Bỏ qua",
                    onClick = onDismiss,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ProminentCapsuleButton(
                    text = "Mở báo cáo khẩn cấp",
                    onClick = onOpenRedReport,
                    isDestructive = true,
                    modifier = Modifier.weight(1f),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_shield),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
                SecondaryCapsuleButton(
                    text = "Bỏ qua",
                    onClick = onDismiss,
                )
            }
        }
    }
}

@Composable
private fun VaultActionStrip(
    itemCount: Int,
    isSelectionMode: Boolean,
    isExportingPdf: Boolean,
    isAccessibilityFontScale: Boolean,
    onRequestExportPdf: () -> Unit,
    onSendPdfPack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val sendTitle = if (isSelectionMode && itemCount == 0) {
        "Chọn mục để gửi PDF"
    } else {
        "Gửi gói PDF ($itemCount)"
    }
    val actionEnabled = itemCount > 0 && !isExportingPdf

    if (isAccessibilityFontScale) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ProminentCapsuleButton(
                text = sendTitle,
                onClick = onSendPdfPack,
                enabled = actionEnabled,
                modifier = Modifier.fillMaxWidth(),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_send),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            SecondaryCapsuleButton(
                text = if (isExportingPdf) "Đang tạo PDF…" else "Xuất gói PDF",
                onClick = onRequestExportPdf,
                enabled = actionEnabled,
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics {
                        contentDescription = "Xuất gói PDF gồm $itemCount mục"
                    },
                leadingIcon = {
                    if (isExportingPdf) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(16.dp),
                            color = colors.accentText,
                            strokeWidth = 2.dp,
                        )
                    } else {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_share),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                },
            )
        }
    } else {
        Row(
            modifier = modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ProminentCapsuleButton(
                text = sendTitle,
                onClick = onSendPdfPack,
                enabled = actionEnabled,
                modifier = Modifier.weight(1f),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_send),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            Surface(
                onClick = onRequestExportPdf,
                enabled = actionEnabled,
                shape = CircleShape,
                color = colors.pillTrackBackground,
                contentColor = if (actionEnabled) colors.accentText else colors.textTertiary,
                border = BorderStroke(
                    1.dp,
                    if (actionEnabled) colors.inputStroke else colors.cardStroke,
                ),
                shadowElevation = 0.dp,
                tonalElevation = 0.dp,
                modifier = Modifier
                    .size(AppLayout.minTouchTarget)
                    .semantics {
                        role = Role.Button
                        contentDescription = if (isExportingPdf) {
                            "Đang xuất gói PDF"
                        } else {
                            "Xuất gói PDF gồm $itemCount mục"
                        }
                    },
            ) {
                Box(contentAlignment = Alignment.Center) {
                    if (isExportingPdf) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(18.dp),
                            color = colors.accentText,
                            strokeWidth = 2.dp,
                        )
                    } else {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_share),
                            contentDescription = null,
                            tint = if (actionEnabled) colors.accentText else colors.textTertiary,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun VaultEmptyCard(
    onAdd: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 40.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_photo),
            contentDescription = null,
            tint = colors.textSecondary,
            modifier = Modifier.size(44.dp),
        )
        Text(
            text = "Chưa có bằng chứng",
            style = typography.title3,
            color = colors.textPrimary,
            textAlign = TextAlign.Center,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            text = "Lưu ảnh hoặc video mã hóa riêng trên máy.",
            style = typography.detail,
            color = colors.textSecondary,
            textAlign = TextAlign.Center,
        )
        ProminentCapsuleButton(
            text = "Thêm bằng chứng",
            onClick = onAdd,
            modifier = Modifier.padding(top = 6.dp),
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

@Composable
private fun VaultSearchEmptyCard(
    query: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 40.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(
            imageVector = Icons.Rounded.Search,
            contentDescription = null,
            tint = colors.textSecondary,
            modifier = Modifier.size(40.dp),
        )
        Text(
            text = "Không tìm thấy bằng chứng",
            style = typography.title3,
            color = colors.textPrimary,
            textAlign = TextAlign.Center,
        )
        Text(
            text = "Không có mục nào khớp với “$query”.",
            style = typography.detail,
            color = colors.textSecondary,
            textAlign = TextAlign.Center,
        )
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun VaultItemCard(
    item: VaultItem,
    vault: EvidenceVaultStore,
    isVaultUnlocked: Boolean,
    isRevealed: Boolean,
    isSelecting: Boolean,
    isSelected: Boolean,
    onToggleSelect: () -> Unit,
    onToggleReveal: () -> Unit,
    onOpenDetail: () -> Unit,
    onEditMetadata: () -> Unit,
    onSendToCase: () -> Unit,
    onRequestDelete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val view = LocalView.current

    var thumbnailBitmap by remember(item.id) { mutableStateOf<ImageBitmap?>(null) }
    var blurredThumbnailBitmap by remember(item.id) { mutableStateOf<ImageBitmap?>(null) }
    var loadFailed by remember(item.id) { mutableStateOf(false) }
    var showsMenu by remember(item.id) { mutableStateOf(false) }

    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) VAULT_CARD_PRESSED_SCALE else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "vaultCardScale",
    )
    val alphaState = animateFloatAsState(
        targetValue = if (isPressed) VAULT_CARD_PRESSED_ALPHA else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "vaultCardAlpha",
    )

    val displayTitle = item.platform.ifEmpty { item.filename }
    val formattedDate = remember(item.createdAtIso) {
        VaultFormatters.displayDate(item.createdAtIso)
    }
    val hasPreview = blurredThumbnailBitmap != null || thumbnailBitmap != null
    val cardAccessibilityLabel = remember(item.isVideo, displayTitle, formattedDate, isSelecting, isSelected, isRevealed) {
        val kindLabel = if (item.isVideo) "Video" else "Ảnh"
        if (isSelecting) {
            val selectedText = if (isSelected) "đang chọn" else "chưa chọn"
            "$kindLabel $displayTitle, $formattedDate, $selectedText"
        } else {
            val visibilityText = if (isRevealed) "đang hiển thị" else "nội dung đang được làm mờ"
            "$kindLabel $displayTitle, $formattedDate, $visibilityText"
        }
    }

    LaunchedEffect(item.id, isVaultUnlocked) {
        if (!isVaultUnlocked) {
            thumbnailBitmap = null
            blurredThumbnailBitmap = null
            loadFailed = false
            return@LaunchedEffect
        }
        loadFailed = false
        val cachedBlur = vault.cachedBlurredThumbnailBitmap(item.id, VAULT_CARD_THUMBNAIL_DIMENSION)
        val cachedClear = vault.cachedThumbnailBitmap(item.id, VAULT_CARD_THUMBNAIL_DIMENSION)
        if (cachedBlur != null) {
            blurredThumbnailBitmap = cachedBlur.asImageBitmap()
            thumbnailBitmap = cachedClear?.asImageBitmap()
            return@LaunchedEffect
        }
        blurredThumbnailBitmap = null
        thumbnailBitmap = cachedClear?.asImageBitmap()
        try {
            val blurred = vault.loadBlurredThumbnailBitmap(item, VAULT_CARD_THUMBNAIL_DIMENSION)
            val clearAfter = vault.cachedThumbnailBitmap(item.id, VAULT_CARD_THUMBNAIL_DIMENSION)
            if (blurred != null) {
                blurredThumbnailBitmap = blurred.asImageBitmap()
                thumbnailBitmap = clearAfter?.asImageBitmap()
            } else if (clearAfter != null) {
                thumbnailBitmap = clearAfter.asImageBitmap()
            } else if (!item.isVideo) {
                loadFailed = true
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            loadFailed = true
        }
    }

    LaunchedEffect(isRevealed, isVaultUnlocked) {
        if (!isVaultUnlocked || !isRevealed || thumbnailBitmap != null) {
            return@LaunchedEffect
        }
        val cached = vault.cachedThumbnailBitmap(item.id, VAULT_CARD_THUMBNAIL_DIMENSION)
        if (cached != null) {
            thumbnailBitmap = cached.asImageBitmap()
            return@LaunchedEffect
        }
        val loaded = try {
            vault.loadThumbnailBitmap(item, VAULT_CARD_THUMBNAIL_DIMENSION)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            null
        }
        if (loaded != null) {
            thumbnailBitmap = loaded.asImageBitmap()
        }
    }

    val thumbnailShape = RoundedCornerShape(16.dp)
    val accessibilityActions = remember(item, isSelecting, hasPreview, isRevealed) {
        if (isSelecting) {
            emptyList()
        } else {
            buildList {
                add(
                    CustomAccessibilityAction("Xem chi tiết") {
                        onOpenDetail()
                        true
                    },
                )
                if (hasPreview) {
                    add(
                        CustomAccessibilityAction(
                            if (isRevealed) "Làm mờ lại" else "Hiện tạm thời",
                        ) {
                            onToggleReveal()
                            true
                        },
                    )
                }
                add(
                    CustomAccessibilityAction("Sửa ghi chú") {
                        onEditMetadata()
                        true
                    },
                )
                add(
                    CustomAccessibilityAction("Gửi vào hồ sơ") {
                        onSendToCase()
                        true
                    },
                )
                add(
                    CustomAccessibilityAction("Xóa khỏi Két") {
                        onRequestDelete()
                        true
                    },
                )
            }
        }
    }

    Box(modifier = modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .graphicsLayer {
                    scaleX = scaleState.value
                    scaleY = scaleState.value
                    alpha = alphaState.value
                }
                .clip(thumbnailShape)
                .combinedClickable(
                    interactionSource = interactionSource,
                    indication = null,
                    onClickLabel = if (isSelecting) {
                        "Nhấn để bật hoặc tắt chọn"
                    } else {
                        "Nhấn để xem chi tiết bằng chứng"
                    },
                    onLongClickLabel = if (!isSelecting) "Mở menu thao tác" else null,
                    onClick = {
                        if (isSelecting) {
                            onToggleSelect()
                        } else {
                            onOpenDetail()
                        }
                    },
                    onLongClick = if (!isSelecting) {
                        {
                            AppHaptics.mediumImpact(view)
                            showsMenu = true
                        }
                    } else {
                        null
                    },
                )
                .semantics(mergeDescendants = true) {
                    contentDescription = cardAccessibilityLabel
                    role = Role.Button
                    if (isSelecting) {
                        selected = isSelected
                        stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
                    }
                    if (accessibilityActions.isNotEmpty()) {
                        customActions = accessibilityActions
                    }
                },
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(164.dp)
                    .clip(thumbnailShape)
                    .then(
                        if (isSelecting && isSelected) {
                            Modifier.border(
                                BorderStroke(2.5.dp, colors.prominentAccentFill),
                                thumbnailShape,
                            )
                        } else {
                            Modifier
                        },
                    ),
            ) {
                if (hasPreview) {
                    ProtectedEvidenceImage(
                        blurredBitmap = blurredThumbnailBitmap,
                        clearBitmap = thumbnailBitmap,
                        isRevealed = isRevealed && !isSelecting,
                        onToggleReveal = onToggleReveal,
                        showToggleButton = false,
                        isVideo = item.isVideo,
                        fillWhenRevealed = true,
                        showCenterBlurIndicator = isSelecting,
                        showBottomRevealPill = false,
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(colors.pillTrackBackground),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            painter = painterResource(
                                id = when {
                                    loadFailed -> R.drawable.ic_keben_warning
                                    item.isVideo -> R.drawable.ic_keben_video
                                    else -> R.drawable.ic_keben_photo
                                },
                            ),
                            contentDescription = null,
                            tint = colors.textSecondary,
                            modifier = Modifier.size(28.dp),
                        )
                    }
                }

                if (isSelecting) {
                    Box(
                        modifier = Modifier
                            .align(Alignment.TopEnd)
                            .padding(8.dp)
                            .size(28.dp)
                            .clip(CircleShape)
                            .background(
                                if (isSelected) {
                                    colors.prominentAccentFill
                                } else {
                                    Color.Black.copy(alpha = 0.48f)
                                },
                            )
                            .border(BorderStroke(1.75.dp, Color.White), CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (isSelected) {
                            Icon(
                                imageVector = Icons.Rounded.Check,
                                contentDescription = null,
                                tint = Color.White,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    }
                }
            }

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 4.dp, vertical = 2.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = displayTitle,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = formattedDate,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    maxLines = 1,
                )
            }
        }

        if (!isSelecting && hasPreview) {
            IconButton(
                onClick = onToggleReveal,
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .padding(2.dp)
                    .size(AppLayout.minTouchTarget),
            ) {
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(CircleShape)
                        .background(Color.Black.copy(alpha = 0.55f)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        painter = painterResource(
                            id = if (isRevealed) R.drawable.ic_keben_eye_off else R.drawable.ic_keben_eye,
                        ),
                        contentDescription = if (isRevealed) {
                            "Làm mờ lại $displayTitle"
                        } else {
                            "Hiện tạm thời $displayTitle"
                        },
                        tint = Color.White,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
        }

        if (showsMenu && !isSelecting) {
            DropdownMenu(
                expanded = showsMenu,
                onDismissRequest = { showsMenu = false },
                containerColor = colors.cardBackground,
            ) {
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Xem chi tiết",
                            style = typography.subheadline,
                            color = colors.textPrimary,
                        )
                    },
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_info),
                            contentDescription = null,
                            tint = colors.textSecondary,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    onClick = {
                        showsMenu = false
                        onOpenDetail()
                    },
                )
                if (hasPreview) {
                    DropdownMenuItem(
                        text = {
                            Text(
                                text = if (isRevealed) "Làm mờ lại" else "Hiện tạm thời",
                                style = typography.subheadline,
                                color = colors.textPrimary,
                            )
                        },
                        leadingIcon = {
                            Icon(
                                painter = painterResource(
                                    id = if (isRevealed) {
                                        R.drawable.ic_keben_eye_off
                                    } else {
                                        R.drawable.ic_keben_eye
                                    },
                                ),
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                        onClick = {
                            showsMenu = false
                            onToggleReveal()
                        },
                    )
                }
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Sửa ghi chú",
                            style = typography.subheadline,
                            color = colors.textPrimary,
                        )
                    },
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_edit),
                            contentDescription = null,
                            tint = colors.textSecondary,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    onClick = {
                        showsMenu = false
                        onEditMetadata()
                    },
                )
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Gửi vào hồ sơ",
                            style = typography.subheadline,
                            color = colors.textPrimary,
                        )
                    },
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_send),
                            contentDescription = null,
                            tint = colors.textSecondary,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    onClick = {
                        showsMenu = false
                        onSendToCase()
                    },
                )
                HorizontalDivider(color = colors.cardStroke)
                DropdownMenuItem(
                    text = {
                        Text(
                            text = "Xóa khỏi Két",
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
                        showsMenu = false
                        onRequestDelete()
                    },
                )
            }
        }
    }
}

private fun filterVaultItems(
    items: List<VaultItem>,
    query: String,
): List<VaultItem> {
    if (query.isEmpty()) {
        return items
    }
    return items.filter { item ->
        item.platform.contains(query, ignoreCase = true) ||
            item.who.contains(query, ignoreCase = true) ||
            item.occurredNote.contains(query, ignoreCase = true) ||
            item.filename.contains(query, ignoreCase = true) ||
            item.sha256Hash.contains(query, ignoreCase = true)
    }
}
