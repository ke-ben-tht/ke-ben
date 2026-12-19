package com.keben.app.features.report

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDefaults
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SelectableDates
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchColors
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimePicker
import androidx.compose.material3.TimePickerDefaults
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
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
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.HotlineFallbackDialog
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ProtectedEvidenceImage
import com.keben.app.core.design.ReadingWidthBox
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.keBenColors
import com.keben.app.core.design.launchHotlineDial
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.CaseTriageClassifier
import com.keben.app.core.models.CreateCaseRequest
import com.keben.app.core.models.OccurredAtFormatter
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.features.cases.CaseEvidenceError
import com.keben.app.features.cases.CaseEvidenceSupport
import com.keben.app.features.cases.StagedCaseEvidence
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.VaultError
import com.keben.app.features.vault.VaultEvidencePickerSheet
import com.keben.app.features.vault.VaultItem
import java.io.IOException
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZoneOffset
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Arrays
import java.util.Locale
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

private const val REPORT_HOTLINE_NUMBER = "111"
private const val MAX_DESCRIPTION_SCALARS = 8000
private const val MAX_LOCATION_SCALARS = 500
private const val MAX_OCCURRED_CONTEXT_SCALARS = 128
private const val REPORT_GENERIC_ERROR = "Đã có lỗi xảy ra. Vui lòng thử lại."
private const val SENSITIVE_RE_PICK_MESSAGE =
    "Tệp cũ không giữ dữ liệu gốc để bảo vệ quyền riêng tư; hãy chọn lại nếu bạn muốn đính kèm tệp."
private const val SHA256_HEX_LENGTH = 64

private val quickLocationChips: List<String> = listOf(
    "Lớp học",
    "Hành lang",
    "Cổng trường",
    "Zalo",
    "Facebook",
    "TikTok",
)

private val vietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")
private val customDateFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("dd/MM/yyyy", vietnameseLocale)
private val customTimeFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("HH:mm", Locale.US)

@Immutable
data class CrossTabReportDraft(
    val id: String = UUID.randomUUID().toString(),
    val initialImminentDanger: Boolean = false,
    val initialCategory: CaseCategory? = null,
    val initialDescription: String = "",
    val initialVaultItem: VaultItem? = null,
    val initialSensitiveSha256: String? = null,
    val initialSensitiveNote: String? = null,
    val initialIsWitness: Boolean = false,
)

internal enum class ReportStep(
    val shortTitle: String,
    val headingTitle: String,
) {
    CATEGORY("Sự việc", "Chuyện gì xảy ra?"),
    TRIAGE("Mức độ", "Mức độ"),
    DETAILS("Chi tiết", "Chi tiết"),
}

private val emergencyReportSteps: List<ReportStep> = listOf(
    ReportStep.CATEGORY,
    ReportStep.DETAILS,
)

private val categoryRowShape: RoundedCornerShape = RoundedCornerShape(AppLayout.innerCornerRadius)
private val emergencyRedLaneNoticeShape: RoundedCornerShape = RoundedCornerShape(14.dp)
private val customDateTimeButtonShape: RoundedCornerShape =
    RoundedCornerShape(AppLayout.inputCornerRadius)

internal enum class OccurredTimePreset(
    val shortLabel: String,
    val timeRangeLabel: String,
    val hour: Int,
) {
    MORNING("Sáng", "6–12h", 9),
    AFTERNOON("Chiều", "12–18h", 14),
    EVENING("Tối", "18–22h", 20),
    NIGHT("Đêm", "22–6h", 23),
}

@Immutable
internal sealed class OccurredAtMode {
    data object Unspecified : OccurredAtMode()

    data class Preset(val preset: OccurredTimePreset) : OccurredAtMode()

    data object Custom : OccurredAtMode()
}

@Immutable
private data class OrderedLaneDisplay(
    val lane: CaseLane,
    val shortName: String,
)

@Stable
internal class ReportFlowDraftState(
    initialStep: ReportStep,
    initialEmergencyFlow: Boolean,
    initialIsWitness: Boolean,
    initialCategory: CaseCategory?,
    initialImminentDanger: Boolean,
    initialDescription: String,
    initialLocation: String,
    initialStagedEvidence: StagedCaseEvidence?,
    initialAttachmentNote: String,
    initialSensitiveUnder18: Boolean,
) {
    val currentStepState = mutableStateOf(initialStep)
    val isEmergencyFlowState = mutableStateOf(initialEmergencyFlow)
    val isWitnessState = mutableStateOf(initialIsWitness)
    val selectedCategoryState = mutableStateOf(initialCategory)
    val imminentDangerState = mutableStateOf(initialImminentDanger)
    val repeatedState = mutableStateOf(false)
    val sleepOrSchoolFearState = mutableStateOf(false)
    val saveOnlyState = mutableStateOf(false)
    val descriptionState = mutableStateOf(initialDescription)
    val incidentLocationState = mutableStateOf(initialLocation)
    val occurredAtModeState = mutableStateOf<OccurredAtMode>(OccurredAtMode.Unspecified)
    val customOccurredDateTimeState = mutableStateOf(ZonedDateTime.now().truncatedTo(ChronoUnit.MINUTES))
    val occurredContextNoteState = mutableStateOf("")
    val stagedEvidenceState = mutableStateOf(initialStagedEvidence)
    val attachmentNoteState = mutableStateOf(initialAttachmentNote)
    val sensitiveUnder18State = mutableStateOf(initialSensitiveUnder18)
    val submitErrorMessageState = mutableStateOf<String?>(null)
    val createdCasePendingAttachmentState = mutableStateOf<CaseItem?>(null)
    val redInterventionCaseState = mutableStateOf<CaseItem?>(null)
    val redAttachmentFailureMessageState = mutableStateOf<String?>(null)

    fun wipeSensitiveContent() {
        stagedEvidenceState.value?.uploadBytes?.let { bytes ->
            Arrays.fill(bytes, 0.toByte())
        }
        stagedEvidenceState.value = null
        descriptionState.value = ""
        incidentLocationState.value = ""
        occurredContextNoteState.value = ""
        attachmentNoteState.value = ""
        submitErrorMessageState.value = null
        createdCasePendingAttachmentState.value = null
        redInterventionCaseState.value = null
        redAttachmentFailureMessageState.value = null
    }

    fun wipeVaultPickedMedia() {
        val current = stagedEvidenceState.value ?: return
        if (current.isFromVault) {
            current.uploadBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
            stagedEvidenceState.value = null
        }
    }

    fun stripSensitiveUploadBytesIfNeeded() {
        val isSensitive = sensitiveUnder18State.value ||
            selectedCategoryState.value == CaseCategory.SENSITIVE_MEDIA
        if (!isSensitive) {
            return
        }
        val current = stagedEvidenceState.value ?: return
        if (current.uploadBytes != null || current.vaultSourceItem != null || !current.isSensitiveUnder18) {
            current.uploadBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
            stagedEvidenceState.value = current.strippedForSensitiveMode()
        }
    }
}

@Stable
internal class ReportFlowDraftViewModel : ViewModel() {
    private var boundUserId: String? = null
    private var boundDraftId: String? = null
    private var activeDraftState: ReportFlowDraftState? = null

    fun stateFor(
        userId: String?,
        draftId: String,
        factory: () -> ReportFlowDraftState,
    ): ReportFlowDraftState {
        val existing = activeDraftState
        if (existing != null && boundUserId == userId && boundDraftId == draftId) {
            return existing
        }
        existing?.wipeSensitiveContent()
        val created = factory()
        boundUserId = userId
        boundDraftId = draftId
        activeDraftState = created
        return created
    }

    fun wipeVaultPickedMedia() {
        activeDraftState?.wipeVaultPickedMedia()
    }

    fun stripSensitiveUploadBytesIfNeeded() {
        activeDraftState?.stripSensitiveUploadBytesIfNeeded()
    }

    fun clearIfMatches(draftId: String) {
        if (boundDraftId == draftId) {
            clearAll()
        }
    }

    fun clearAll() {
        activeDraftState?.wipeSensitiveContent()
        activeDraftState = null
        boundDraftId = null
        boundUserId = null
    }

    override fun onCleared() {
        clearAll()
    }
}

private tailrec fun Context.findReportActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findReportActivity()
    else -> null
}

private tailrec fun Context.findReportViewModelStoreOwner(): ViewModelStoreOwner? = when (this) {
    is ViewModelStoreOwner -> this
    is ContextWrapper -> baseContext.findReportViewModelStoreOwner()
    else -> null
}

private val orderedLanesDisplay: List<OrderedLaneDisplay> = listOf(
    OrderedLaneDisplay(CaseLane.GREEN, "Lưu"),
    OrderedLaneDisplay(CaseLane.YELLOW, "Theo dõi"),
    OrderedLaneDisplay(CaseLane.ORANGE, "Ưu tiên"),
    OrderedLaneDisplay(CaseLane.RED, "Khẩn cấp"),
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ReportFlowSheet(
    draft: CrossTabReportDraft,
    appState: AppState,
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    onCaseCreated: (CaseItem) -> Unit,
    onOpenCase: (CaseItem) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val reduceMotion = LocalReduceMotion.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnCaseCreated by rememberUpdatedState(onCaseCreated)
    val currentOnOpenCase by rememberUpdatedState(onOpenCase)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val session by appState.session.collectAsStateWithLifecycle()
    val passcodeLockEpoch by appState.passcodeLockEpoch.collectAsStateWithLifecycle()
    val isVaultUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()
    val isSilentVibrate = session?.prefs?.isSilentVibrateEnabled == true
    val draftViewModel = remember(context) {
        context.findReportViewModelStoreOwner()?.let { owner ->
            ViewModelProvider(owner)[ReportFlowDraftViewModel::class.java]
        }
    }

    val trimmedSensitiveSha256 = remember(draft.id) {
        draft.initialSensitiveSha256?.trim().orEmpty()
    }
    val trimmedSensitiveNote = remember(draft.id) {
        draft.initialSensitiveNote?.trim().orEmpty()
    }
    val hasValidInitialSensitiveSha256 = remember(draft.id) {
        isValidSha256Hex(trimmedSensitiveSha256)
    }
    val hasInitialSensitivePayload = remember(draft.id) {
        trimmedSensitiveSha256.isNotEmpty() || trimmedSensitiveNote.isNotEmpty()
    }
    val resolvedInitialCategory = remember(draft.id) {
        draft.initialCategory ?: when {
            hasInitialSensitivePayload -> CaseCategory.SENSITIVE_MEDIA
            draft.initialIsWitness -> CaseCategory.WITNESS
            else -> null
        }
    }
    val resolvedInitialIsWitness = remember(draft.id) {
        draft.initialIsWitness || resolvedInitialCategory == CaseCategory.WITNESS
    }
    val resolvedInitialDescription = remember(draft.id) {
        val raw = draft.initialDescription.ifBlank {
            buildInitialSensitiveDescription(
                sensitiveNote = trimmedSensitiveNote,
                sensitiveSha256 = trimmedSensitiveSha256,
            )
        }
        CaseTextFormat.truncateUnicodeScalars(raw, MAX_DESCRIPTION_SCALARS)
    }
    val resolvedInitialLocation = remember(draft.id) {
        CaseTextFormat.truncateUnicodeScalars(
            draft.initialVaultItem?.platform.orEmpty(),
            MAX_LOCATION_SCALARS,
        )
    }
    val resolvedInitialAttachmentNote = remember(draft.id) {
        CaseTextFormat.truncateUnicodeScalars(
            draft.initialVaultItem?.combinedMetadataNote ?: trimmedSensitiveNote,
            CaseEvidenceSupport.MAX_METADATA_NOTE_SCALARS,
        )
    }
    val initialSensitiveEvidence = remember(draft.id) {
        if (draft.initialVaultItem == null && hasValidInitialSensitiveSha256) {
            StagedCaseEvidence(
                filename = "bang-chung.bin",
                mimeType = "application/octet-stream",
                sha256Hash = trimmedSensitiveSha256.lowercase(Locale.ROOT),
                byteCount = 0L,
                uploadBytes = null,
                blurredPreview = null,
                clearPreview = null,
                isVideo = false,
                isFromVault = false,
                isSensitiveUnder18 = true,
                strippedForSensitivity = true,
            )
        } else {
            null
        }
    }
    val initialStep = remember(draft.id) {
        if (resolvedInitialCategory != null && draft.initialVaultItem == null) {
            if (draft.initialImminentDanger) ReportStep.DETAILS else ReportStep.TRIAGE
        } else {
            ReportStep.CATEGORY
        }
    }

    val draftHolder = remember(draftViewModel, draft.id, session?.userId) {
        val initialSensitiveFlag =
            resolvedInitialCategory == CaseCategory.SENSITIVE_MEDIA || hasInitialSensitivePayload
        val factory = {
            ReportFlowDraftState(
                initialStep = initialStep,
                initialEmergencyFlow = draft.initialImminentDanger,
                initialIsWitness = resolvedInitialIsWitness,
                initialCategory = resolvedInitialCategory,
                initialImminentDanger = draft.initialImminentDanger,
                initialDescription = resolvedInitialDescription,
                initialLocation = resolvedInitialLocation,
                initialStagedEvidence = initialSensitiveEvidence,
                initialAttachmentNote = resolvedInitialAttachmentNote,
                initialSensitiveUnder18 = initialSensitiveFlag,
            )
        }
        draftViewModel?.stateFor(
            userId = session?.userId,
            draftId = draft.id,
            factory = factory,
        ) ?: factory()
    }

    var currentStep by draftHolder.currentStepState
    var isEmergencyFlow by draftHolder.isEmergencyFlowState
    var isWitness by draftHolder.isWitnessState
    var selectedCategory by draftHolder.selectedCategoryState
    var imminentDanger by draftHolder.imminentDangerState
    var repeated by draftHolder.repeatedState
    var sleepOrSchoolFear by draftHolder.sleepOrSchoolFearState
    var saveOnly by draftHolder.saveOnlyState
    var description by draftHolder.descriptionState
    var incidentLocation by draftHolder.incidentLocationState
    var occurredAtMode by draftHolder.occurredAtModeState
    var customOccurredDateTime by draftHolder.customOccurredDateTimeState
    var occurredContextNote by draftHolder.occurredContextNoteState

    var stagedEvidence by draftHolder.stagedEvidenceState
    var revealDraftPreview by remember(draft.id) { mutableStateOf(false) }
    var attachmentNote by draftHolder.attachmentNoteState
    var sensitiveUnder18 by draftHolder.sensitiveUnder18State
    var isLoadingMedia by remember(draft.id) { mutableStateOf(false) }
    var mediaLoadGeneration by remember(draft.id) { mutableIntStateOf(0) }
    var mediaLoadJob by remember(draft.id) { mutableStateOf<Job?>(null) }
    var isLoadingFromVault by remember(draft.id) { mutableStateOf(false) }
    var photoErrorMessage by remember(draft.id) { mutableStateOf<String?>(null) }
    val isInBackground = remember(draft.id) { AtomicBoolean(false) }

    var isSubmitting by remember(draft.id) { mutableStateOf(false) }
    var submitErrorMessage by draftHolder.submitErrorMessageState
    var createdCasePendingAttachment by draftHolder.createdCasePendingAttachmentState
    var redInterventionCase by draftHolder.redInterventionCaseState
    var redAttachmentFailureMessage by draftHolder.redAttachmentFailureMessageState

    var initialUserId by remember(draft.id) { mutableStateOf(session?.userId) }
    var observedLockEpoch by remember(draft.id) { mutableIntStateOf(passcodeLockEpoch) }

    var showsVaultPicker by remember(draft.id) { mutableStateOf(false) }
    var showsDialFallbackDialog by remember(draft.id) { mutableStateOf(false) }
    var showsDiscardConfirm by remember(draft.id) { mutableStateOf(false) }
    var showsCustomDatePicker by remember(draft.id) { mutableStateOf(false) }
    var showsCustomTimePicker by remember(draft.id) { mutableStateOf(false) }

    val effectiveCategory = selectedCategory ?: CaseCategory.OTHER
    val isSensitiveCategory = selectedCategory == CaseCategory.SENSITIVE_MEDIA
    val effectiveSensitiveUnder18 = isSensitiveCategory || sensitiveUnder18
    val forcesRedLaneBySelection = imminentDanger ||
        selectedCategory == CaseCategory.SELF_HARM ||
        selectedCategory == CaseCategory.SENSITIVE_MEDIA
    val willTriggerRedLane = forcesRedLaneBySelection || effectiveSensitiveUnder18
    val forcesOrangeLane = effectiveCategory == CaseCategory.PHYSICAL_ASSAULT ||
        (repeated && sleepOrSchoolFear)
    val disablesSaveOnly = willTriggerRedLane || forcesOrangeLane
    val visibleSteps = remember(isEmergencyFlow) {
        if (isEmergencyFlow) emergencyReportSteps else ReportStep.entries
    }
    val effectiveSaveOnly = if (disablesSaveOnly) false else saveOnly
    val predictedLane = remember(
        effectiveCategory,
        isWitness,
        imminentDanger,
        repeated,
        sleepOrSchoolFear,
        effectiveSaveOnly,
        effectiveSensitiveUnder18,
    ) {
        CaseTriageClassifier.classifyLane(
            category = effectiveCategory,
            isWitness = isWitness,
            imminentDanger = imminentDanger,
            repeated = repeated,
            sleepOrSchoolFear = sleepOrSchoolFear,
            saveOnly = effectiveSaveOnly,
            hasSensitiveUnder18Attachment = effectiveSensitiveUnder18,
        )
    }

    val trimmedInitialDescription = remember(draft.id) { resolvedInitialDescription.trim() }
    val trimmedInitialLocation = remember(draft.id) { resolvedInitialLocation.trim() }
    val trimmedInitialAttachmentNote = remember(draft.id) { resolvedInitialAttachmentNote.trim() }
    val hasUnsavedDraftState = remember(draft.id) {
        derivedStateOf {
            when {
                redInterventionCase != null -> false
                createdCasePendingAttachment != null -> true
                else -> {
                    val categoryChanged = selectedCategory != resolvedInitialCategory
                    val textChanged = description.trim() != trimmedInitialDescription
                    val locationChanged = incidentLocation.trim() != trimmedInitialLocation
                    val timeChanged = occurredAtMode != OccurredAtMode.Unspecified ||
                        occurredContextNote.trim().isNotEmpty()
                    val triageChanged = repeated ||
                        sleepOrSchoolFear ||
                        saveOnly ||
                        imminentDanger != draft.initialImminentDanger ||
                        isWitness != resolvedInitialIsWitness
                    val evidenceChanged = (
                        stagedEvidence != null &&
                            draft.initialVaultItem == null &&
                            stagedEvidence != initialSensitiveEvidence
                        ) || (attachmentNote.trim() != trimmedInitialAttachmentNote)
                    categoryChanged ||
                        textChanged ||
                        locationChanged ||
                        timeChanged ||
                        triageChanged ||
                        evidenceChanged
                }
            }
        }
    }

    fun currentEffectiveSensitiveUnder18(): Boolean =
        selectedCategory == CaseCategory.SENSITIVE_MEDIA || sensitiveUnder18

    fun currentIsSilentVibrate(): Boolean =
        appState.currentSession?.prefs?.isSilentVibrateEnabled == true

    fun zeroEvidenceBytes(evidence: StagedCaseEvidence?) {
        evidence?.uploadBytes?.let { bytes ->
            Arrays.fill(bytes, 0.toByte())
        }
    }

    fun stripUploadBytesForSensitiveMode() {
        val existing = stagedEvidence ?: return
        zeroEvidenceBytes(existing)
        stagedEvidence = existing.strippedForSensitiveMode()
        revealDraftPreview = false
    }

    fun clearPickedMedia(clearNote: Boolean = false) {
        mediaLoadGeneration += 1
        mediaLoadJob?.cancel()
        mediaLoadJob = null
        isLoadingFromVault = false
        isLoadingMedia = false
        zeroEvidenceBytes(stagedEvidence)
        stagedEvidence = null
        revealDraftPreview = false
        if (clearNote) {
            attachmentNote = ""
        }
        photoErrorMessage = null
    }

    fun wipeVaultPickedMedia() {
        if (mediaLoadJob != null && isLoadingFromVault) {
            mediaLoadGeneration += 1
            mediaLoadJob?.cancel()
            mediaLoadJob = null
            isLoadingFromVault = false
            isLoadingMedia = false
        }
        val current = stagedEvidence
        if (current?.isFromVault == true) {
            mediaLoadGeneration += 1
            zeroEvidenceBytes(current)
            stagedEvidence = null
            revealDraftPreview = false
            photoErrorMessage = null
        }
    }

    fun handleCategorySelected(option: CaseCategory) {
        val oldCategory = selectedCategory
        val nextCategory = if (oldCategory == option) null else option
        submitErrorMessage = null
        if (!isSilentVibrate) {
            AppHaptics.selection(view)
        }
        selectedCategory = nextCategory
        if (nextCategory == CaseCategory.WITNESS) {
            isWitness = true
        }
        if (nextCategory == CaseCategory.SENSITIVE_MEDIA) {
            sensitiveUnder18 = true
            saveOnly = false
            stripUploadBytesForSensitiveMode()
        } else if (oldCategory == CaseCategory.SENSITIVE_MEDIA) {
            sensitiveUnder18 = false
            val existing = stagedEvidence
            if (existing != null) {
                if (existing.strippedForSensitivity) {
                    zeroEvidenceBytes(existing)
                    stagedEvidence = null
                    revealDraftPreview = false
                    photoErrorMessage = SENSITIVE_RE_PICK_MESSAGE
                } else if (existing.isSensitiveUnder18) {
                    stagedEvidence = existing.copy(isSensitiveUnder18 = false)
                }
            }
        }
        val nextEffectiveCategory = nextCategory ?: CaseCategory.OTHER
        val nextEffectiveSensitive = nextCategory == CaseCategory.SENSITIVE_MEDIA ||
            (if (oldCategory == CaseCategory.SENSITIVE_MEDIA) false else sensitiveUnder18)
        val nextDisablesSaveOnly = imminentDanger ||
            nextCategory == CaseCategory.SELF_HARM ||
            nextCategory == CaseCategory.SENSITIVE_MEDIA ||
            nextEffectiveSensitive ||
            nextEffectiveCategory == CaseCategory.PHYSICAL_ASSAULT ||
            (repeated && sleepOrSchoolFear)
        if (nextDisablesSaveOnly) {
            saveOnly = false
        }
    }

    fun handleSensitiveToggleChanged(checked: Boolean) {
        if (isSensitiveCategory) {
            return
        }
        submitErrorMessage = null
        if (!isSilentVibrate) {
            AppHaptics.selection(view)
        }
        sensitiveUnder18 = checked
        if (checked) {
            stripUploadBytesForSensitiveMode()
            saveOnly = false
        } else {
            val existing = stagedEvidence
            if (existing != null) {
                if (existing.strippedForSensitivity) {
                    zeroEvidenceBytes(existing)
                    stagedEvidence = null
                    revealDraftPreview = false
                    photoErrorMessage = SENSITIVE_RE_PICK_MESSAGE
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
        isLoadingMedia = true
        photoErrorMessage = null
        mediaLoadJob = coroutineScope.launch {
            try {
                val loaded = CaseEvidenceSupport.stageFromUri(
                    context = context,
                    uri = uri,
                    sensitiveUnder18 = sensitiveAtStart,
                )
                if (mediaLoadGeneration != generation || isInBackground.get()) {
                    zeroEvidenceBytes(loaded)
                    return@launch
                }
                val sensitiveNow = currentEffectiveSensitiveUnder18()
                if (sensitiveAtStart && !sensitiveNow) {
                    zeroEvidenceBytes(loaded)
                    zeroEvidenceBytes(stagedEvidence)
                    stagedEvidence = null
                    revealDraftPreview = false
                    return@launch
                }
                val finalized = if (sensitiveNow) {
                    zeroEvidenceBytes(loaded)
                    loaded.strippedForSensitiveMode()
                } else {
                    loaded
                }
                zeroEvidenceBytes(stagedEvidence)
                stagedEvidence = finalized
                if (!sensitiveNow && !finalized.hasUploadPayload) {
                    photoErrorMessage = CaseEvidenceSupport.metadataOnlyNotice(
                        evidence = finalized,
                        forReportFlow = true,
                    )
                }
                revealDraftPreview = false
                if (sensitiveNow) {
                    saveOnly = false
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (mediaLoadGeneration == generation && !isInBackground.get()) {
                    zeroEvidenceBytes(stagedEvidence)
                    stagedEvidence = null
                    revealDraftPreview = false
                    photoErrorMessage = resolveReportErrorMessage(error, appState)
                }
            } finally {
                if (mediaLoadGeneration == generation) {
                    isLoadingMedia = false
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
        photoErrorMessage = null

        if (incidentLocation.trim().isEmpty() && item.platform.trim().isNotEmpty()) {
            incidentLocation = CaseTextFormat.truncateUnicodeScalars(
                item.platform,
                MAX_LOCATION_SCALARS,
            )
        }
        if (attachmentNote.trim().isEmpty()) {
            attachmentNote = CaseTextFormat.truncateUnicodeScalars(
                item.combinedMetadataNote,
                CaseEvidenceSupport.MAX_METADATA_NOTE_SCALARS,
            )
        }

        if (effectiveSensitiveUnder18) {
            isLoadingMedia = false
            zeroEvidenceBytes(stagedEvidence)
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
            revealDraftPreview = false
            saveOnly = false
            return
        }

        isLoadingFromVault = true
        isLoadingMedia = true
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
                    zeroEvidenceBytes(loaded)
                    return@launch
                }
                if (currentEffectiveSensitiveUnder18()) {
                    zeroEvidenceBytes(loaded)
                    zeroEvidenceBytes(stagedEvidence)
                    stagedEvidence = loaded.strippedForSensitiveMode()
                    revealDraftPreview = false
                    saveOnly = false
                } else {
                    zeroEvidenceBytes(stagedEvidence)
                    if (!loaded.hasUploadPayload) {
                        stagedEvidence = loaded.copy(
                            blurredPreview = null,
                            clearPreview = null,
                        )
                        photoErrorMessage = CaseEvidenceSupport.metadataOnlyNotice(
                            evidence = loaded,
                            forReportFlow = true,
                        )
                    } else {
                        stagedEvidence = loaded
                    }
                    revealDraftPreview = false
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (
                    mediaLoadGeneration == generation &&
                    !isInBackground.get() &&
                    vault.isUnlocked.value
                ) {
                    photoErrorMessage = resolveReportErrorMessage(error, appState)
                }
            } finally {
                if (mediaLoadGeneration == generation) {
                    isLoadingFromVault = false
                    isLoadingMedia = false
                    mediaLoadJob = null
                }
            }
        }
    }

    fun clearDraftAndDismiss() {
        mediaLoadJob?.cancel()
        mediaLoadJob = null
        zeroEvidenceBytes(stagedEvidence)
        draftHolder.wipeSensitiveContent()
        draftViewModel?.clearIfMatches(draft.id)
        currentOnDismiss()
    }

    fun finishSubmission(created: CaseItem) {
        if (created.needsEmergencySupport) {
            redInterventionCase = created
        } else {
            appState.setPendingReportConfirmation(
                caseId = created.id,
                savedOnly = created.lane == CaseLane.GREEN,
            )
            if (!currentIsSilentVibrate()) {
                AppHaptics.success(view)
            }
            currentOnOpenCase(created)
            clearDraftAndDismiss()
        }
    }

    fun submitReport() {
        if (isSubmitting || (createdCasePendingAttachment == null && selectedCategory == null)) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        submitErrorMessage = null

        val rawDescription = description.trim()
        val cleanContextNote = occurredContextNote.trim()
        val combinedDescription = when {
            cleanContextNote.isEmpty() -> rawDescription
            rawDescription.isEmpty() -> "Thời điểm ghi chú: $cleanContextNote"
            else -> "$rawDescription\nThời điểm ghi chú: $cleanContextNote"
        }
        val cleanDescription = CaseTextFormat.truncateUnicodeScalars(
            combinedDescription,
            MAX_DESCRIPTION_SCALARS,
        )
        val cleanLocation = incidentLocation.trim()

        val cleanOccurredAt = when (val mode = occurredAtMode) {
            OccurredAtMode.Unspecified -> ""
            is OccurredAtMode.Preset -> {
                val presetInstant = OccurredAtFormatter.instantForTimeBucketPreset(
                    hour = mode.preset.hour,
                    zone = OccurredAtFormatter.vietnamZone,
                )
                OccurredAtFormatter.formatLocalRfc3339(
                    instant = presetInstant,
                    zone = OccurredAtFormatter.vietnamZone,
                )
            }
            OccurredAtMode.Custom -> {
                val nowInstant = Instant.now()
                val chosenInstant = customOccurredDateTime.toInstant()
                val clampedInstant = if (chosenInstant.isAfter(nowInstant)) {
                    nowInstant
                } else {
                    chosenInstant
                }
                OccurredAtFormatter.formatLocalRfc3339(
                    instant = clampedInstant,
                    zone = ZoneId.systemDefault(),
                )
            }
        }

        if (CaseTextFormat.unicodeScalarCount(cleanDescription) > MAX_DESCRIPTION_SCALARS) {
            submitErrorMessage = "Mô tả tối đa 8.000 ký tự."
            return
        }
        if (CaseTextFormat.unicodeScalarCount(cleanLocation) > MAX_LOCATION_SCALARS) {
            submitErrorMessage = "Địa điểm tối đa 500 ký tự."
            return
        }

        isSubmitting = true
        coroutineScope.launch {
            try {
                val submittedCategory = if (effectiveSensitiveUnder18) {
                    CaseCategory.SENSITIVE_MEDIA
                } else {
                    effectiveCategory
                }
                val targetCase = createdCasePendingAttachment ?: run {
                    val request = CreateCaseRequest(
                        isWitness = isWitness,
                        category = submittedCategory,
                        imminentDanger = imminentDanger,
                        repeated = repeated,
                        sleepOrSchoolFear = sleepOrSchoolFear,
                        saveOnly = if (disablesSaveOnly) false else saveOnly,
                        description = cleanDescription,
                        incidentLocation = cleanLocation,
                        occurredAt = cleanOccurredAt,
                    )
                    val created = appState.authorized { auth ->
                        appState.api.createCase(input = request, auth = auth)
                    }
                    appState.invalidateCasesCache()
                    createdCasePendingAttachment = created
                    currentOnCaseCreated(created)
                    created
                }

                val evidenceToUpload = stagedEvidence
                if (evidenceToUpload != null) {
                    val uploadedSensitive = effectiveSensitiveUnder18
                    val ownedUploadBytes = if (uploadedSensitive) {
                        null
                    } else {
                        evidenceToUpload.uploadBytes?.copyOf()
                    }
                    val sanitizedEvidence = if (
                        uploadedSensitive && !evidenceToUpload.isSensitiveUnder18
                    ) {
                        evidenceToUpload.copy(
                            uploadBytes = null,
                            vaultSourceItem = null,
                            blurredPreview = null,
                            clearPreview = null,
                            isSensitiveUnder18 = true,
                        )
                    } else {
                        evidenceToUpload.copy(
                            uploadBytes = ownedUploadBytes,
                            vaultSourceItem = if (uploadedSensitive) null else evidenceToUpload.vaultSourceItem,
                        )
                    }
                    try {
                        appState.authorized { auth ->
                            CaseEvidenceSupport.uploadStagedEvidence(
                                api = appState.api,
                                session = auth,
                                caseId = targetCase.id,
                                evidence = sanitizedEvidence,
                                note = attachmentNote,
                                forceMetadataOnly = uploadedSensitive,
                                vault = vault,
                            )
                        }
                        appState.invalidateCasesCache()
                        val refreshedCase = if (
                            targetCase.lane != CaseLane.RED && uploadedSensitive
                        ) {
                            val detail = try {
                                appState.authorized { auth ->
                                    appState.api.caseDetail(id = targetCase.id, auth = auth)
                                }
                            } catch (cancellation: CancellationException) {
                                throw cancellation
                            } catch (_: Exception) {
                                null
                            }
                            val resolved = detail?.caseItem ?: targetCase
                            if (resolved.lane == CaseLane.RED) {
                                resolved
                            } else {
                                resolved.withLane(CaseLane.RED)
                            }
                        } else {
                            targetCase
                        }
                        currentOnCaseCreated(refreshedCase)
                        clearPickedMedia(clearNote = true)
                        createdCasePendingAttachment = null
                        finishSubmission(refreshedCase)
                    } catch (cancellation: CancellationException) {
                        throw cancellation
                    } catch (error: Exception) {
                        val errorText = resolveReportErrorMessage(error, appState)
                        if (targetCase.needsEmergencySupport) {
                            redAttachmentFailureMessage = errorText
                            clearPickedMedia(clearNote = true)
                            createdCasePendingAttachment = null
                            redInterventionCase = targetCase
                        } else {
                            currentStep = ReportStep.DETAILS
                            submitErrorMessage =
                                "Đã tạo hồ sơ ${targetCase.caseCode}, nhưng chưa gửi được tệp đính kèm: $errorText"
                            if (!currentIsSilentVibrate()) {
                                AppHaptics.error(view)
                            }
                        }
                    } finally {
                        ownedUploadBytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
                    }
                } else {
                    createdCasePendingAttachment = null
                    finishSubmission(targetCase)
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                submitErrorMessage = resolveReportErrorMessage(error, appState)
                if (!currentIsSilentVibrate()) {
                    AppHaptics.error(view)
                }
            } finally {
                isSubmitting = false
            }
        }
    }

    fun handleRequestClose() {
        if (isSubmitting) {
            return
        }
        if (hasUnsavedDraftState.value) {
            showsDiscardConfirm = true
        } else {
            clearDraftAndDismiss()
        }
    }

    val mediaPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickVisualMedia(),
    ) { selectedUri ->
        if (selectedUri != null) {
            loadPickedUri(selectedUri)
        }
    }

    LaunchedEffect(draft.id, draft.initialVaultItem?.id) {
        val initialVaultItem = draft.initialVaultItem
        if (initialVaultItem != null && stagedEvidence == null) {
            loadPickedVaultItem(initialVaultItem)
        }
    }

    LaunchedEffect(isVaultUnlocked) {
        if (!isVaultUnlocked) {
            wipeVaultPickedMedia()
        }
    }

    LaunchedEffect(disablesSaveOnly) {
        if (disablesSaveOnly && saveOnly) {
            saveOnly = false
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> {
                    isInBackground.set(false)
                }
                Lifecycle.Event.ON_PAUSE -> {
                    revealDraftPreview = false
                    if (currentEffectiveSensitiveUnder18()) {
                        stripUploadBytesForSensitiveMode()
                    }
                }
                Lifecycle.Event.ON_STOP -> {
                    isInBackground.set(true)
                    revealDraftPreview = false
                    if (currentEffectiveSensitiveUnder18()) {
                        stripUploadBytesForSensitiveMode()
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

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (currentUserId == null || (initialUserId != null && currentUserId != initialUserId)) {
            draftViewModel?.clearAll()
            clearDraftAndDismiss()
        } else if (initialUserId == null) {
            initialUserId = currentUserId
        }
    }

    LaunchedEffect(passcodeLockEpoch) {
        if (passcodeLockEpoch != observedLockEpoch) {
            observedLockEpoch = passcodeLockEpoch
            if (appState.lastLockWasManual.value) {
                draftViewModel?.clearAll()
                clearDraftAndDismiss()
            }
        }
    }

    DisposableEffect(draftViewModel, draft.id) {
        onDispose {
            mediaLoadJob?.cancel()
            val isConfigChange = context.findReportActivity()?.isChangingConfigurations == true
            if (!isConfigChange) {
                zeroEvidenceBytes(stagedEvidence)
                draftHolder.wipeSensitiveContent()
                draftViewModel?.clearIfMatches(draft.id)
            }
        }
    }

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            if (targetValue == SheetValue.Hidden) {
                when {
                    isSubmitting -> false
                    hasUnsavedDraftState.value -> {
                        showsDiscardConfirm = true
                        false
                    }
                    else -> true
                }
            } else {
                true
            }
        },
    )

    ModalBottomSheet(
        onDismissRequest = { handleRequestClose() },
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
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isSubmitting,
            shouldDismissOnClickOutside = !isSubmitting,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        val currentStepIndex = visibleSteps.indexOf(currentStep)
        val canStepBack = !isSubmitting &&
            redInterventionCase == null &&
            createdCasePendingAttachment == null &&
            currentStepIndex > 0
        BackHandler(enabled = canStepBack) {
            focusManager.clearFocus()
            keyboardController?.hide()
            submitErrorMessage = null
            val previousIndex = visibleSteps.indexOf(currentStep) - 1
            if (previousIndex >= 0) {
                currentStep = visibleSteps[previousIndex]
            }
        }

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography
            val scrollState = rememberScrollState()

            LaunchedEffect(currentStep) {
                scrollState.scrollTo(0)
            }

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
                val topTitle = when {
                    redInterventionCase != null -> "Hỗ trợ khẩn cấp"
                    isEmergencyFlow -> "Báo khẩn cấp"
                    else -> "Gửi báo cáo"
                }

                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { handleRequestClose() },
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

                    Text(
                        text = topTitle,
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

                HorizontalDivider(color = colors.cardStroke)

                val activeRedCase = redInterventionCase
                if (activeRedCase != null) {
                    RedLaneInterventionView(
                        createdCase = activeRedCase,
                        attachmentFailureMessage = redAttachmentFailureMessage,
                        isSensitiveUnder18 = effectiveSensitiveUnder18,
                        onOpenCase = { openedCase ->
                            currentOnOpenCase(openedCase)
                            clearDraftAndDismiss()
                        },
                        isSilentVibrate = isSilentVibrate,
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f, fill = false),
                    )
                } else {
                    val noticeEnter = if (reduceMotion) {
                        EnterTransition.None
                    } else {
                        fadeIn(AppMotion.feedbackTween()) + expandVertically()
                    }
                    val noticeExit = if (reduceMotion) {
                        ExitTransition.None
                    } else {
                        fadeOut(AppMotion.feedbackTween()) + shrinkVertically()
                    }

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f, fill = false)
                            .pointerInput(Unit) {
                                detectTapGestures {
                                    focusManager.clearFocus()
                                    keyboardController?.hide()
                                }
                            }
                            .verticalScroll(scrollState),
                    ) {
                        ReadingWidthBox(maxWidth = AppLayout.readingMaxWidth) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(
                                        start = AppLayout.pageHorizontal,
                                        top = 6.dp,
                                        end = AppLayout.pageHorizontal,
                                        bottom = 20.dp,
                                    ),
                                verticalArrangement = Arrangement.spacedBy(16.dp),
                            ) {
                                Column(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    val stableVisibleSteps = remember(visibleSteps) {
                                        StableList(visibleSteps)
                                    }
                                    ReportStepIndicatorBar(
                                        visibleSteps = stableVisibleSteps,
                                        currentStep = currentStep,
                                        hasSelectedCategory = selectedCategory != null,
                                        lockedForRetry = createdCasePendingAttachment != null,
                                        isSubmitting = isSubmitting,
                                        onSelectStep = { nextStep ->
                                            submitErrorMessage = null
                                            currentStep = nextStep
                                        },
                                    )

                                    ReportStepHeader(
                                        visibleSteps = stableVisibleSteps,
                                        currentStep = currentStep,
                                    )
                                }

                                if (isEmergencyFlow && currentStep == ReportStep.CATEGORY) {
                                    EmergencyRedLaneNotice(
                                        isEmergencyFlow = isEmergencyFlow,
                                        canSwitchToNormal = createdCasePendingAttachment == null,
                                        isSubmitting = isSubmitting,
                                        onCallHotline = {
                                            if (!isSilentVibrate) {
                                                AppHaptics.mediumImpact(view)
                                            }
                                            if (!launchHotlineDial(context, REPORT_HOTLINE_NUMBER)) {
                                                showsDialFallbackDialog = true
                                            }
                                        },
                                        onSwitchToNormal = {
                                            isEmergencyFlow = false
                                            imminentDanger = false
                                        },
                                    )
                                }

                                when (currentStep) {
                                    ReportStep.CATEGORY -> {
                                        CategorySelectionSection(
                                            selectedCategory = selectedCategory,
                                            enabled = createdCasePendingAttachment == null,
                                            onSelect = { option -> handleCategorySelected(option) },
                                        )

                                        HorizontalDivider(color = colors.cardStroke)

                                        ReportToggleRow(
                                            title = "Báo hộ bạn",
                                            subtitle = null,
                                            checked = isWitness,
                                            enabled = createdCasePendingAttachment == null,
                                            activeTint = colors.accent,
                                            onCheckedChange = { checked ->
                                                submitErrorMessage = null
                                                if (!isSilentVibrate) {
                                                    AppHaptics.selection(view)
                                                }
                                                isWitness = checked
                                            },
                                        )
                                    }

                                    ReportStep.TRIAGE -> {
                                        PredictedLanePreviewCard(predictedLane = predictedLane)

                                        AnimatedVisibility(
                                            visible = willTriggerRedLane,
                                            enter = noticeEnter,
                                            exit = noticeExit,
                                        ) {
                                            EmergencyRedLaneNotice(
                                                isEmergencyFlow = isEmergencyFlow,
                                                canSwitchToNormal =
                                                    createdCasePendingAttachment == null,
                                                isSubmitting = isSubmitting,
                                                onCallHotline = {
                                                    if (!isSilentVibrate) {
                                                        AppHaptics.mediumImpact(view)
                                                    }
                                                    if (
                                                        !launchHotlineDial(
                                                            context,
                                                            REPORT_HOTLINE_NUMBER,
                                                        )
                                                    ) {
                                                        showsDialFallbackDialog = true
                                                    }
                                                },
                                                onSwitchToNormal = {
                                                    isEmergencyFlow = false
                                                    imminentDanger = false
                                                },
                                            )
                                        }

                                        HorizontalDivider(color = colors.cardStroke)

                                        TriageQuestionsSection(
                                            imminentDanger = imminentDanger,
                                            repeated = repeated,
                                            sleepOrSchoolFear = sleepOrSchoolFear,
                                            enabled = createdCasePendingAttachment == null,
                                            onImminentDangerChange = { checked ->
                                                submitErrorMessage = null
                                                if (!isSilentVibrate) {
                                                    AppHaptics.selection(view)
                                                }
                                                imminentDanger = checked
                                            },
                                            onRepeatedChange = { checked ->
                                                submitErrorMessage = null
                                                if (!isSilentVibrate) {
                                                    AppHaptics.selection(view)
                                                }
                                                repeated = checked
                                            },
                                            onSleepOrSchoolFearChange = { checked ->
                                                submitErrorMessage = null
                                                if (!isSilentVibrate) {
                                                    AppHaptics.selection(view)
                                                }
                                                sleepOrSchoolFear = checked
                                            },
                                        )

                                        HorizontalDivider(color = colors.cardStroke)

                                        ReportToggleRow(
                                            title = "Chỉ lưu hồ sơ",
                                            subtitle = if (disablesSaveOnly) {
                                                "Không dùng với mức này"
                                            } else {
                                                "Chưa cần can thiệp ngay"
                                            },
                                            checked = if (disablesSaveOnly) false else saveOnly,
                                            enabled = !disablesSaveOnly &&
                                                createdCasePendingAttachment == null,
                                            activeTint = colors.laneGreen,
                                            onCheckedChange = { checked ->
                                                if (!disablesSaveOnly) {
                                                    submitErrorMessage = null
                                                    if (!isSilentVibrate) {
                                                        AppHaptics.selection(view)
                                                    }
                                                    saveOnly = checked
                                                }
                                            },
                                        )
                                    }

                                    ReportStep.DETAILS -> {
                                        PredictedLanePreviewCard(predictedLane = predictedLane)

                                        AnimatedVisibility(
                                            visible = willTriggerRedLane,
                                            enter = noticeEnter,
                                            exit = noticeExit,
                                        ) {
                                            EmergencyRedLaneNotice(
                                                isEmergencyFlow = isEmergencyFlow,
                                                canSwitchToNormal =
                                                    createdCasePendingAttachment == null,
                                                isSubmitting = isSubmitting,
                                                onCallHotline = {
                                                    if (!isSilentVibrate) {
                                                        AppHaptics.mediumImpact(view)
                                                    }
                                                    if (
                                                        !launchHotlineDial(
                                                            context,
                                                            REPORT_HOTLINE_NUMBER,
                                                        )
                                                    ) {
                                                        showsDialFallbackDialog = true
                                                    }
                                                },
                                                onSwitchToNormal = {
                                                    isEmergencyFlow = false
                                                    imminentDanger = false
                                                },
                                            )
                                        }

                                        HorizontalDivider(color = colors.cardStroke)

                                        ReportDetailsSection(
                                            description = description,
                                            incidentLocation = incidentLocation,
                                            occurredAtMode = occurredAtMode,
                                            customOccurredDateTime = customOccurredDateTime,
                                            occurredContextNote = occurredContextNote,
                                            enabled = createdCasePendingAttachment == null,
                                            onDescriptionChange = { rawValue ->
                                                submitErrorMessage = null
                                                description = CaseTextFormat.truncateUnicodeScalars(
                                                    rawValue,
                                                    MAX_DESCRIPTION_SCALARS,
                                                )
                                            },
                                            onIncidentLocationChange = { rawValue ->
                                                submitErrorMessage = null
                                                incidentLocation =
                                                    CaseTextFormat.truncateUnicodeScalars(
                                                        rawValue,
                                                        MAX_LOCATION_SCALARS,
                                                    )
                                            },
                                            onSelectQuickLocation = { chipName ->
                                                submitErrorMessage = null
                                                if (!isSilentVibrate) {
                                                    AppHaptics.selection(view)
                                                }
                                                val alreadySelected =
                                                    incidentLocation.trim() == chipName
                                                incidentLocation = if (alreadySelected) {
                                                    ""
                                                } else {
                                                    chipName
                                                }
                                            },
                                            onOccurredAtModeChange = { nextMode ->
                                                submitErrorMessage = null
                                                if (!isSilentVibrate) {
                                                    AppHaptics.selection(view)
                                                }
                                                if (nextMode == OccurredAtMode.Custom) {
                                                    val now = ZonedDateTime.now()
                                                        .truncatedTo(ChronoUnit.MINUTES)
                                                    if (customOccurredDateTime.isAfter(now)) {
                                                        customOccurredDateTime = now
                                                    }
                                                }
                                                occurredAtMode = nextMode
                                            },
                                            onOpenDatePicker = { showsCustomDatePicker = true },
                                            onOpenTimePicker = { showsCustomTimePicker = true },
                                            onOccurredContextNoteChange = { rawValue ->
                                                submitErrorMessage = null
                                                occurredContextNote =
                                                    CaseTextFormat.truncateUnicodeScalars(
                                                        rawValue,
                                                        MAX_OCCURRED_CONTEXT_SCALARS,
                                                    )
                                            },
                                        )

                                        HorizontalDivider(color = colors.cardStroke)

                                        ReportAttachmentSection(
                                            effectiveSensitiveUnder18 = effectiveSensitiveUnder18,
                                            isSensitiveCategory = isSensitiveCategory,
                                            stagedEvidence = stagedEvidence,
                                            revealDraftPreview = revealDraftPreview,
                                            attachmentNote = attachmentNote,
                                            isLoadingMedia = isLoadingMedia,
                                            isSubmitting = isSubmitting,
                                            photoErrorMessage = photoErrorMessage,
                                            onSensitiveToggleChange = { checked ->
                                                handleSensitiveToggleChanged(checked)
                                            },
                                            onPickFromLibrary = {
                                                focusManager.clearFocus()
                                                submitErrorMessage = null
                                                photoErrorMessage = null
                                                mediaPickerLauncher.launch(
                                                    PickVisualMediaRequest(
                                                        ActivityResultContracts.PickVisualMedia.ImageAndVideo,
                                                    ),
                                                )
                                            },
                                            onPickFromVault = {
                                                focusManager.clearFocus()
                                                submitErrorMessage = null
                                                showsVaultPicker = true
                                            },
                                            onToggleRevealPreview = {
                                                revealDraftPreview = !revealDraftPreview
                                            },
                                            onClearMedia = {
                                                submitErrorMessage = null
                                                clearPickedMedia(clearNote = false)
                                            },
                                            onAttachmentNoteChange = { rawValue ->
                                                submitErrorMessage = null
                                                attachmentNote =
                                                    CaseTextFormat.truncateUnicodeScalars(
                                                        rawValue,
                                                        CaseEvidenceSupport.MAX_METADATA_NOTE_SCALARS,
                                                    )
                                            },
                                        )
                                    }
                                }
                            }
                        }
                    }

                    ReportStickyActionBar(
                        currentStep = currentStep,
                        isEmergencyFlow = isEmergencyFlow,
                        selectedCategory = selectedCategory,
                        willTriggerRedLane = willTriggerRedLane,
                        effectiveSensitiveUnder18 = effectiveSensitiveUnder18,
                        createdCasePendingAttachment = createdCasePendingAttachment,
                        hasStagedEvidence = stagedEvidence != null,
                        isSubmitting = isSubmitting,
                        isLoadingMedia = isLoadingMedia,
                        submitErrorMessage = submitErrorMessage,
                        onDismissSubmitError = { submitErrorMessage = null },
                        onSubmit = { submitReport() },
                        onOpenPendingCase = { pendingCase ->
                            currentOnOpenCase(pendingCase)
                            clearDraftAndDismiss()
                        },
                        onGoToStep = { nextStep ->
                            submitErrorMessage = null
                            currentStep = nextStep
                        },
                    )
                }
            }

            if (showsVaultPicker) {
                VaultEvidencePickerSheet(
                    vault = vault,
                    biometrics = biometrics,
                    onPicked = { pickedItem ->
                        showsVaultPicker = false
                        loadPickedVaultItem(pickedItem)
                    },
                    onDismiss = { showsVaultPicker = false },
                )
            }

            if (showsDialFallbackDialog) {
                HotlineFallbackDialog(
                    hotline = REPORT_HOTLINE_NUMBER,
                    onCopy = { number ->
                        PrivateClipboard.copy(context = context, text = number)
                        if (!isSilentVibrate) {
                            AppHaptics.success(view)
                        }
                    },
                    onDismiss = { showsDialFallbackDialog = false },
                )
            }

            if (showsDiscardConfirm) {
                ReportDiscardConfirmDialog(
                    pendingCase = createdCasePendingAttachment,
                    onOpenPendingCase = { pendingCase ->
                        showsDiscardConfirm = false
                        currentOnOpenCase(pendingCase)
                        clearDraftAndDismiss()
                    },
                    onConfirmDiscard = {
                        showsDiscardConfirm = false
                        clearDraftAndDismiss()
                    },
                    onDismiss = { showsDiscardConfirm = false },
                )
            }

            if (showsCustomDatePicker) {
                ReportDatePickerDialog(
                    initialDateTime = customOccurredDateTime,
                    onConfirm = { pickedDate ->
                        submitErrorMessage = null
                        val zone = ZoneId.systemDefault()
                        val now = ZonedDateTime.now(zone).truncatedTo(ChronoUnit.MINUTES)
                        val candidate = ZonedDateTime.of(
                            pickedDate,
                            customOccurredDateTime.toLocalTime(),
                            zone,
                        )
                        customOccurredDateTime = if (candidate.isAfter(now)) now else candidate
                        showsCustomDatePicker = false
                    },
                    onDismiss = { showsCustomDatePicker = false },
                )
            }

            if (showsCustomTimePicker) {
                ReportTimePickerDialog(
                    initialHour = customOccurredDateTime.hour,
                    initialMinute = customOccurredDateTime.minute,
                    onConfirm = { hour, minute ->
                        submitErrorMessage = null
                        val zone = ZoneId.systemDefault()
                        val now = ZonedDateTime.now(zone).truncatedTo(ChronoUnit.MINUTES)
                        val candidate = ZonedDateTime.of(
                            customOccurredDateTime.toLocalDate(),
                            LocalTime.of(hour, minute),
                            zone,
                        )
                        customOccurredDateTime = if (candidate.isAfter(now)) now else candidate
                        showsCustomTimePicker = false
                    },
                    onDismiss = { showsCustomTimePicker = false },
                )
            }
        }
    }
}

@Composable
private fun ReportStepIndicatorBar(
    visibleSteps: StableList<ReportStep>,
    currentStep: ReportStep,
    hasSelectedCategory: Boolean,
    lockedForRetry: Boolean,
    isSubmitting: Boolean,
    onSelectStep: (ReportStep) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val stepItems = visibleSteps.items
    val currentIndex = stepItems.indexOf(currentStep).coerceAtLeast(0)

    Row(
        modifier = modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        stepItems.forEachIndexed { index, step ->
            val isReached = index <= currentIndex
            val isCurrent = step == currentStep
            val canJump = !lockedForRetry &&
                (step == ReportStep.CATEGORY || hasSelectedCategory)
            val barColorState = animateColorAsState(
                targetValue = if (isReached) colors.accentText else colors.pillTrackBackground,
                animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
                label = "reportStepBarColor",
            )
            val stepStateDescription = when {
                isCurrent -> "Đang chọn"
                isReached -> "Đã qua"
                else -> "Chưa mở"
            }

            Box(
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                    .clickable(
                        enabled = canJump && !isSubmitting,
                        role = Role.Tab,
                        onClick = { onSelectStep(step) },
                    )
                    .semantics {
                        contentDescription = "Bước ${index + 1}: ${step.shortTitle}"
                        stateDescription = stepStateDescription
                        selected = isCurrent
                    },
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(5.dp)
                        .clip(CircleShape)
                        .drawBehind {
                            drawRect(color = barColorState.value)
                        },
                )
            }
        }
    }
}

@Composable
private fun ReportStepHeader(
    visibleSteps: StableList<ReportStep>,
    currentStep: ReportStep,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val stepItems = visibleSteps.items
    val currentIndex = stepItems.indexOf(currentStep).coerceAtLeast(0)

    Row(
        modifier = modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = currentStep.headingTitle,
            style = typography.title2,
            color = colors.textPrimary,
            modifier = Modifier
                .weight(1f)
                .semantics { heading() },
        )

        Text(
            text = "${currentIndex + 1}/${stepItems.size}",
            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
            color = colors.textSecondary,
            modifier = Modifier.semantics {
                contentDescription = "Bước ${currentIndex + 1} trên ${stepItems.size}"
            },
        )
    }
}

@Composable
private fun CategorySelectionSection(
    selectedCategory: CaseCategory?,
    enabled: Boolean,
    onSelect: (CaseCategory) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val categories = CaseCategory.entries

    Column(modifier = modifier.fillMaxWidth()) {
        categories.forEachIndexed { index, option ->
            CategorySelectionRow(
                option = option,
                isSelected = selectedCategory == option,
                enabled = enabled,
                onClick = { onSelect(option) },
            )

            if (index < categories.lastIndex) {
                HorizontalDivider(
                    modifier = Modifier.padding(start = 64.dp),
                    color = colors.cardStroke,
                )
            }
        }
    }
}

@Composable
private fun CategorySelectionRow(
    option: CaseCategory,
    isSelected: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val highlightTint = categoryAccentColor(option = option, colors = colors)
    val rowBackgroundState = animateColorAsState(
        targetValue = if (isSelected) highlightTint.copy(alpha = 0.08f) else Color.Transparent,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "categoryRowBackground",
    )

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 60.dp)
            .clip(categoryRowShape)
            .drawBehind {
                drawRect(color = rowBackgroundState.value)
            }
            .selectable(
                selected = isSelected,
                enabled = enabled,
                role = Role.RadioButton,
                onClick = onClick,
            )
            .padding(horizontal = 12.dp, vertical = 14.dp)
            .semantics(mergeDescendants = true) {
                stateDescription = if (isSelected) "Đã chọn" else "Chưa chọn"
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        IconBadge(
            iconRes = categoryIconRes(option),
            tint = highlightTint,
            size = 38.dp,
            circular = false,
        )

        Text(
            text = option.label,
            style = if (isSelected) typography.bodySemibold else typography.bodyMedium,
            color = if (enabled) colors.textPrimary else colors.textTertiary,
            modifier = Modifier.weight(1f),
        )

        if (isSelected) {
            Icon(
                imageVector = Icons.Rounded.Check,
                contentDescription = null,
                tint = highlightTint,
                modifier = Modifier.size(20.dp),
            )
        }
    }
}

@Composable
private fun TriageQuestionsSection(
    imminentDanger: Boolean,
    repeated: Boolean,
    sleepOrSchoolFear: Boolean,
    enabled: Boolean,
    onImminentDangerChange: (Boolean) -> Unit,
    onRepeatedChange: (Boolean) -> Unit,
    onSleepOrSchoolFearChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Column(modifier = modifier.fillMaxWidth()) {
        ReportToggleRow(
            title = "Đang gặp nguy hiểm lúc này?",
            subtitle = null,
            checked = imminentDanger,
            enabled = enabled,
            activeTint = colors.laneRed,
            useRegularTitleStyle = true,
            verticalPaddingDp = 12,
            onCheckedChange = onImminentDangerChange,
        )

        HorizontalDivider(color = colors.cardStroke)

        ReportToggleRow(
            title = "Xảy ra lặp lại nhiều ngày?",
            subtitle = null,
            checked = repeated,
            enabled = enabled,
            activeTint = colors.laneOrange,
            useRegularTitleStyle = true,
            verticalPaddingDp = 12,
            onCheckedChange = onRepeatedChange,
        )

        HorizontalDivider(color = colors.cardStroke)

        ReportToggleRow(
            title = "Mất ngủ hoặc sợ đến trường?",
            subtitle = null,
            checked = sleepOrSchoolFear,
            enabled = enabled,
            activeTint = colors.laneOrange,
            useRegularTitleStyle = true,
            verticalPaddingDp = 12,
            onCheckedChange = onSleepOrSchoolFearChange,
        )
    }
}

@Composable
private fun ReportToggleRow(
    title: String,
    subtitle: String?,
    checked: Boolean,
    enabled: Boolean,
    activeTint: Color,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    useRegularTitleStyle: Boolean = false,
    verticalPaddingDp: Int = 6,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .toggleable(
                value = checked,
                enabled = enabled,
                role = Role.Switch,
                onValueChange = onCheckedChange,
            )
            .padding(vertical = verticalPaddingDp.dp)
            .semantics(mergeDescendants = true) {
                stateDescription = if (checked) "Đang bật" else "Đang tắt"
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = title,
                style = if (useRegularTitleStyle) typography.body else typography.bodyMedium,
                color = if (enabled) colors.textPrimary else colors.textTertiary,
            )
            if (!subtitle.isNullOrBlank()) {
                Text(
                    text = subtitle,
                    style = typography.caption,
                    color = colors.textSecondary,
                )
            }
        }

        Switch(
            checked = checked,
            onCheckedChange = null,
            enabled = enabled,
            colors = reportSwitchColors(activeTint = activeTint),
        )
    }
}

@Composable
private fun PredictedLanePreviewCard(
    predictedLane: CaseLane,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val fontScale = LocalDensity.current.fontScale

    val laneColor = laneColorFor(lane = predictedLane, colors = colors)
    val animatedLaneColorState = animateColorAsState(
        targetValue = laneColor,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "predictedLaneColor",
    )
    val useStackedHeader = fontScale >= 1.35f
    val hideSegmentLabels = fontScale >= 1.5f

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 4.dp)
            .clearAndSetSemantics {
                contentDescription =
                    "Mức ưu tiên dự kiến: ${predictedLane.label}, ${predictedLane.slaExpectationText}"
                liveRegion = LiveRegionMode.Polite
            },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (useStackedHeader) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                PredictedLaneTitleRow(
                    predictedLane = predictedLane,
                    laneColorState = animatedLaneColorState,
                )
                Text(
                    text = predictedLane.slaExpectationText,
                    style = typography.caption,
                    color = colors.textSecondary,
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                PredictedLaneTitleRow(
                    predictedLane = predictedLane,
                    laneColorState = animatedLaneColorState,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = predictedLane.slaExpectationText,
                    style = typography.caption,
                    color = colors.textSecondary,
                    textAlign = TextAlign.End,
                )
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            orderedLanesDisplay.forEach { entry ->
                val isReached = entry.lane.severityLevel <= predictedLane.severityLevel
                val isActive = entry.lane == predictedLane
                val entryColor = laneColorFor(lane = entry.lane, colors = colors)
                val segmentColorState = animateColorAsState(
                    targetValue = if (isReached) entryColor else colors.pillTrackBackground,
                    animationSpec = AppMotion.motionSpec(
                        AppMotion.snappySpring(),
                        reduceMotion,
                    ),
                    label = "laneSegmentColor",
                )

                Column(
                    modifier = Modifier.weight(1f),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(5.dp)
                            .clip(CircleShape)
                            .drawBehind {
                                drawRect(color = segmentColorState.value)
                            },
                    )
                    if (!hideSegmentLabels) {
                        Text(
                            text = entry.shortName,
                            style = if (isActive) {
                                typography.captionSemibold
                            } else {
                                typography.caption
                            },
                            color = if (isActive) entryColor else colors.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun PredictedLaneTitleRow(
    predictedLane: CaseLane,
    laneColorState: State<Color>,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(
            painter = painterResource(id = laneIconRes(predictedLane)),
            tint = { laneColorState.value },
            contentDescription = null,
            modifier = Modifier.size(16.dp),
        )
        BasicText(
            text = predictedLane.label,
            style = typography.action,
            color = { laneColorState.value },
        )
    }
}

@Composable
private fun EmergencyRedLaneNotice(
    isEmergencyFlow: Boolean,
    canSwitchToNormal: Boolean,
    isSubmitting: Boolean,
    onCallHotline: () -> Unit,
    onSwitchToNormal: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val fontScale = LocalDensity.current.fontScale
    val stackActions = fontScale >= 1.3f
    val showNormalAction = isEmergencyFlow && canSwitchToNormal

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = emergencyRedLaneNoticeShape,
        color = colors.urgentSurfaceBackground,
        contentColor = colors.textPrimary,
        border = if (isHighContrast) {
            BorderStroke(1.dp, colors.laneRed.copy(alpha = 0.55f))
        } else {
            null
        },
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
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
                    text = "Báo cáo khẩn cấp",
                    style = typography.action,
                    color = colors.laneRed,
                    modifier = Modifier.semantics { heading() },
                )
            }

            Text(
                text = "Báo tư vấn viên trực ngay. Mã vẫn ẩn danh với trường.",
                style = typography.detail,
                color = colors.textPrimary,
            )

            if (stackActions) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ProminentCapsuleButton(
                        text = "Gọi 111",
                        onClick = onCallHotline,
                        isDestructive = true,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .semantics {
                                contentDescription = "Gọi Tổng đài 111 miễn phí 24/7"
                            },
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_phone),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )

                    if (showNormalAction) {
                        TextButton(
                            onClick = onSwitchToNormal,
                            enabled = !isSubmitting,
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                        ) {
                            Text(
                                text = "Báo thường",
                                style = typography.detailSemibold,
                                color = if (isSubmitting) colors.textTertiary else colors.accentText,
                            )
                        }
                    }
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    ProminentCapsuleButton(
                        text = "Gọi 111",
                        onClick = onCallHotline,
                        isDestructive = true,
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .semantics {
                                contentDescription = "Gọi Tổng đài 111 miễn phí 24/7"
                            },
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_phone),
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                    )

                    if (showNormalAction) {
                        TextButton(
                            onClick = onSwitchToNormal,
                            enabled = !isSubmitting,
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                            modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                        ) {
                            Text(
                                text = "Báo thường",
                                style = typography.detailSemibold,
                                color = if (isSubmitting) colors.textTertiary else colors.accentText,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ReportDetailsSection(
    description: String,
    incidentLocation: String,
    occurredAtMode: OccurredAtMode,
    customOccurredDateTime: ZonedDateTime,
    occurredContextNote: String,
    enabled: Boolean,
    onDescriptionChange: (String) -> Unit,
    onIncidentLocationChange: (String) -> Unit,
    onSelectQuickLocation: (String) -> Unit,
    onOccurredAtModeChange: (OccurredAtMode) -> Unit,
    onOpenDatePicker: () -> Unit,
    onOpenTimePicker: () -> Unit,
    onOccurredContextNoteChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val fontScale = LocalDensity.current.fontScale

    val locationColumnCount = when {
        fontScale >= 1.5f -> 1
        fontScale >= 1.25f -> 2
        else -> 3
    }
    val presetColumnCount = if (fontScale >= 1.3f) 2 else 4

    val locationChipRows = remember(locationColumnCount) {
        quickLocationChips.chunked(locationColumnCount)
    }
    val trimmedIncidentLocation = remember(incidentLocation) {
        incidentLocation.trim()
    }
    val presetChipRows = remember(presetColumnCount) {
        OccurredTimePreset.entries.chunked(presetColumnCount)
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = "Mô tả",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )

            AppInputField(
                value = description,
                onValueChange = onDescriptionChange,
                placeholder = "Kể ngắn gọn chuyện đã xảy ra…",
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Mô tả" },
                singleLine = false,
                minLines = 3,
                maxLines = 6,
                enabled = enabled,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Sentences,
                ),
            )
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = "Địa điểm",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                locationChipRows.forEach { rowChips ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        rowChips.forEach { chipName ->
                            val isSelected = trimmedIncidentLocation == chipName
                            QuickLocationChip(
                                label = chipName,
                                isSelected = isSelected,
                                enabled = enabled,
                                onClick = { onSelectQuickLocation(chipName) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                        repeat(locationColumnCount - rowChips.size) {
                            Spacer(modifier = Modifier.weight(1f))
                        }
                    }
                }
            }

            AppInputField(
                value = incidentLocation,
                onValueChange = onIncidentLocationChange,
                placeholder = "Lớp học, hành lang, Zalo…",
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Địa điểm" },
                singleLine = true,
                enabled = enabled,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Sentences,
                    imeAction = ImeAction.Next,
                ),
            )
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "Thời điểm",
                    style = typography.detailSemibold,
                    color = colors.textSecondary,
                    modifier = Modifier.weight(1f),
                )

                TextButton(
                    onClick = {
                        val nextMode = if (occurredAtMode == OccurredAtMode.Custom) {
                            OccurredAtMode.Unspecified
                        } else {
                            OccurredAtMode.Custom
                        }
                        onOccurredAtModeChange(nextMode)
                    },
                    enabled = enabled,
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 4.dp),
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = if (occurredAtMode == OccurredAtMode.Custom) {
                            "Bỏ giờ cụ thể"
                        } else {
                            "Giờ cụ thể"
                        },
                        style = typography.captionSemibold,
                        color = when {
                            !enabled -> colors.textTertiary
                            occurredAtMode == OccurredAtMode.Custom -> colors.textSecondary
                            else -> colors.accentText
                        },
                    )
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                presetChipRows.forEach { rowPresets ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        rowPresets.forEach { preset ->
                            val isSelected = occurredAtMode == OccurredAtMode.Preset(preset)
                            OccurredTimePresetChip(
                                preset = preset,
                                isSelected = isSelected,
                                enabled = enabled,
                                onClick = {
                                    val nextMode = if (isSelected) {
                                        OccurredAtMode.Unspecified
                                    } else {
                                        OccurredAtMode.Preset(preset)
                                    }
                                    onOccurredAtModeChange(nextMode)
                                },
                                modifier = Modifier.weight(1f),
                            )
                        }
                        repeat(presetColumnCount - rowPresets.size) {
                            Spacer(modifier = Modifier.weight(1f))
                        }
                    }
                }
            }

            val detailEnter = if (reduceMotion) {
                EnterTransition.None
            } else {
                fadeIn(AppMotion.feedbackTween()) + expandVertically()
            }
            val detailExit = if (reduceMotion) {
                ExitTransition.None
            } else {
                fadeOut(AppMotion.feedbackTween()) + shrinkVertically()
            }

            AnimatedVisibility(
                visible = occurredAtMode is OccurredAtMode.Preset,
                enter = detailEnter,
                exit = detailExit,
            ) {
                val presetMode = occurredAtMode as? OccurredAtMode.Preset
                if (presetMode != null) {
                    val captionText = remember(presetMode.preset) {
                        resolvedPresetCaption(presetMode.preset)
                    }
                    Text(
                        text = captionText,
                        style = typography.caption.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                    )
                }
            }

            AnimatedVisibility(
                visible = occurredAtMode == OccurredAtMode.Custom,
                enter = detailEnter,
                exit = detailExit,
            ) {
                CustomOccurredDateTimeRow(
                    dateTime = customOccurredDateTime,
                    enabled = enabled,
                    onPickDate = onOpenDatePicker,
                    onPickTime = onOpenTimePicker,
                )
            }

            AppInputField(
                value = occurredContextNote,
                onValueChange = onOccurredContextNoteChange,
                placeholder = "Ghi chú thời điểm (tùy chọn)",
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = "Ghi chú thời điểm" },
                singleLine = true,
                enabled = enabled,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Sentences,
                    imeAction = ImeAction.Done,
                ),
            )
        }
    }
}

@Composable
private fun QuickLocationChip(
    label: String,
    isSelected: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val backgroundState = animateColorAsState(
        targetValue = if (isSelected) {
            colors.accent.copy(alpha = 0.14f)
        } else {
            colors.pillTrackBackground
        },
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "locationChipBackground",
    )

    Box(
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .clip(CircleShape)
            .drawBehind {
                drawRect(color = backgroundState.value)
            }
            .selectable(
                selected = isSelected,
                enabled = enabled,
                role = Role.Checkbox,
                onClick = onClick,
            )
            .padding(horizontal = 12.dp, vertical = 10.dp)
            .semantics {
                stateDescription = if (isSelected) "Đã chọn" else "Chưa chọn"
            },
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            style = typography.captionMedium,
            color = when {
                !enabled -> colors.textTertiary
                isSelected -> colors.accentText
                else -> colors.textPrimary
            },
            textAlign = TextAlign.Center,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun OccurredTimePresetChip(
    preset: OccurredTimePreset,
    isSelected: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val backgroundState = animateColorAsState(
        targetValue = if (isSelected) {
            colors.accent.copy(alpha = 0.14f)
        } else {
            colors.pillTrackBackground
        },
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "occurredChipBackground",
    )
    val contentColor = when {
        !enabled -> colors.textTertiary
        isSelected -> colors.accentText
        else -> colors.textPrimary
    }

    Box(
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .clip(CircleShape)
            .drawBehind {
                drawRect(color = backgroundState.value)
            }
            .selectable(
                selected = isSelected,
                enabled = enabled,
                role = Role.Checkbox,
                onClick = onClick,
            )
            .padding(horizontal = 8.dp, vertical = 10.dp)
            .semantics(mergeDescendants = true) {
                contentDescription = "${preset.shortLabel}, ${preset.timeRangeLabel}"
                stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
            },
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = preset.shortLabel,
            style = typography.captionMedium,
            color = contentColor,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun CustomOccurredDateTimeRow(
    dateTime: ZonedDateTime,
    enabled: Boolean,
    onPickDate: () -> Unit,
    onPickTime: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val fontScale = LocalDensity.current.fontScale
    val formattedDate = remember(dateTime) { customDateFormatter.format(dateTime) }
    val formattedTime = remember(dateTime) { customTimeFormatter.format(dateTime) }
    val buttonShape = customDateTimeButtonShape

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = "Ngày và giờ",
            style = typography.captionMedium,
            color = colors.textSecondary,
        )

        if (fontScale >= 1.4f) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                CustomDateTimeButton(
                    iconRes = R.drawable.ic_keben_calendar,
                    label = formattedDate,
                    accessibilityLabel = "Chọn ngày xảy ra, đang chọn $formattedDate",
                    shape = buttonShape,
                    enabled = enabled,
                    onClick = onPickDate,
                    modifier = Modifier.fillMaxWidth(),
                )
                CustomDateTimeButton(
                    iconRes = R.drawable.ic_keben_clock,
                    label = formattedTime,
                    accessibilityLabel = "Chọn giờ xảy ra, đang chọn $formattedTime",
                    shape = buttonShape,
                    enabled = enabled,
                    onClick = onPickTime,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                CustomDateTimeButton(
                    iconRes = R.drawable.ic_keben_calendar,
                    label = formattedDate,
                    accessibilityLabel = "Chọn ngày xảy ra, đang chọn $formattedDate",
                    shape = buttonShape,
                    enabled = enabled,
                    onClick = onPickDate,
                    modifier = Modifier.weight(1f),
                )
                CustomDateTimeButton(
                    iconRes = R.drawable.ic_keben_clock,
                    label = formattedTime,
                    accessibilityLabel = "Chọn giờ xảy ra, đang chọn $formattedTime",
                    shape = buttonShape,
                    enabled = enabled,
                    onClick = onPickTime,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun CustomDateTimeButton(
    @DrawableRes iconRes: Int,
    label: String,
    accessibilityLabel: String,
    shape: RoundedCornerShape,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics {
                role = Role.Button
                contentDescription = accessibilityLabel
            },
        shape = shape,
        color = colors.inputBackground,
        contentColor = if (enabled) colors.textPrimary else colors.textTertiary,
        border = BorderStroke(1.dp, colors.inputStroke),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                painter = painterResource(id = iconRes),
                contentDescription = null,
                tint = if (enabled) colors.accentText else colors.textTertiary,
                modifier = Modifier.size(18.dp),
            )
            Text(
                text = label,
                style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                color = if (enabled) colors.textPrimary else colors.textTertiary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun ReportAttachmentSection(
    effectiveSensitiveUnder18: Boolean,
    isSensitiveCategory: Boolean,
    stagedEvidence: StagedCaseEvidence?,
    revealDraftPreview: Boolean,
    attachmentNote: String,
    isLoadingMedia: Boolean,
    isSubmitting: Boolean,
    photoErrorMessage: String?,
    onSensitiveToggleChange: (Boolean) -> Unit,
    onPickFromLibrary: () -> Unit,
    onPickFromVault: () -> Unit,
    onToggleRevealPreview: () -> Unit,
    onClearMedia: () -> Unit,
    onAttachmentNoteChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val fontScale = LocalDensity.current.fontScale
    val stackPickers = fontScale >= 1.4f
    val pickerTitle = if (stagedEvidence == null) "Từ thư viện" else "Đổi tệp"

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = "Bằng chứng",
            style = typography.action,
            color = colors.textPrimary,
            modifier = Modifier.semantics { heading() },
        )

        ReportToggleRow(
            title = "Ảnh/clip nhạy cảm dưới 18 tuổi",
            subtitle = null,
            checked = effectiveSensitiveUnder18,
            enabled = !isSensitiveCategory && !isSubmitting && !isLoadingMedia,
            activeTint = colors.laneRed,
            onCheckedChange = onSensitiveToggleChange,
        )

        if (effectiveSensitiveUnder18) {
            NoticeBanner(
                message = CaseEvidenceSupport.SENSITIVE_PRIVACY_REMINDER,
                tint = colors.laneRed,
                iconRes = R.drawable.ic_keben_hand_stop,
            )
            if (!isSensitiveCategory) {
                Text(
                    text = "Tự chuyển sang mức Khẩn cấp và không tải tệp gốc lên máy chủ.",
                    style = typography.caption,
                    color = colors.textSecondary,
                )
            }
        }

        if (stackPickers) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SecondaryCapsuleButton(
                    text = pickerTitle,
                    onClick = onPickFromLibrary,
                    enabled = !isLoadingMedia && !isSubmitting,
                    modifier = Modifier.fillMaxWidth(),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_photo),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
                SecondaryCapsuleButton(
                    text = "Từ Két",
                    onClick = onPickFromVault,
                    enabled = !isLoadingMedia && !isSubmitting,
                    modifier = Modifier.fillMaxWidth(),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_vault),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SecondaryCapsuleButton(
                    text = pickerTitle,
                    onClick = onPickFromLibrary,
                    enabled = !isLoadingMedia && !isSubmitting,
                    modifier = Modifier.weight(1f),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_photo),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
                SecondaryCapsuleButton(
                    text = "Từ Két",
                    onClick = onPickFromVault,
                    enabled = !isLoadingMedia && !isSubmitting,
                    modifier = Modifier.weight(1f),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_vault),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
            }
        }

        if (isLoadingMedia) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                CircularProgressIndicator(
                    modifier = Modifier.size(18.dp),
                    color = colors.accentText,
                    strokeWidth = 2.dp,
                )
                Text(
                    text = "Đang kiểm tra tệp…",
                    style = typography.detail,
                    color = colors.textSecondary,
                )
            }
        }

        if (!photoErrorMessage.isNullOrBlank()) {
            NoticeBanner(
                message = photoErrorMessage,
                tint = colors.statusWarning,
                iconRes = R.drawable.ic_keben_warning,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Polite
                },
            )
        }

        if (stagedEvidence != null) {
            HorizontalDivider(color = colors.cardStroke)

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                val hasVisualPreview = !effectiveSensitiveUnder18 &&
                    (stagedEvidence.clearPreview != null || stagedEvidence.blurredPreview != null)
                if (hasVisualPreview) {
                    ProtectedEvidenceImage(
                        blurredBitmap = stagedEvidence.blurredPreview,
                        clearBitmap = stagedEvidence.clearPreview,
                        isRevealed = revealDraftPreview,
                        onToggleReveal = onToggleRevealPreview,
                        showToggleButton = true,
                        isVideo = stagedEvidence.isVideo,
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(180.dp),
                    )
                }

                val mediaKindLabel = if (stagedEvidence.isVideo) "Video" else "Ảnh"
                val mediaIconRes = when {
                    effectiveSensitiveUnder18 && stagedEvidence.byteCount <= 0L ->
                        R.drawable.ic_keben_lock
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
                val summaryText = if (
                    effectiveSensitiveUnder18 && stagedEvidence.byteCount <= 0L
                ) {
                    "Mã xác thực · ${CaseEvidenceSupport.shortSha256(stagedEvidence.sha256Hash)}"
                } else {
                    "$mediaKindLabel · ${CaseEvidenceSupport.formattedByteCount(stagedEvidence.byteCount)}$metadataSuffix"
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        painter = painterResource(id = mediaIconRes),
                        contentDescription = null,
                        tint = colors.textSecondary,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = summaryText,
                        style = typography.detail.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(
                        onClick = onClearMedia,
                        enabled = !isSubmitting,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_trash),
                            contentDescription = "Bỏ tệp đã chọn",
                            tint = if (isSubmitting) colors.textTertiary else colors.statusCritical,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }

                AppInputField(
                    value = attachmentNote,
                    onValueChange = onAttachmentNoteChange,
                    placeholder = "Ghi chú bằng chứng",
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics { contentDescription = "Ghi chú bằng chứng" },
                    singleLine = true,
                    enabled = !isSubmitting,
                    keyboardOptions = KeyboardOptions(
                        capitalization = KeyboardCapitalization.Sentences,
                        imeAction = ImeAction.Done,
                    ),
                )
            }
        }
    }
}

@Composable
private fun ReportStickyActionBar(
    currentStep: ReportStep,
    isEmergencyFlow: Boolean,
    selectedCategory: CaseCategory?,
    willTriggerRedLane: Boolean,
    effectiveSensitiveUnder18: Boolean,
    createdCasePendingAttachment: CaseItem?,
    hasStagedEvidence: Boolean,
    isSubmitting: Boolean,
    isLoadingMedia: Boolean,
    submitErrorMessage: String?,
    onDismissSubmitError: () -> Unit,
    onSubmit: () -> Unit,
    onOpenPendingCase: (CaseItem) -> Unit,
    onGoToStep: (ReportStep) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(colors.canvasBackground),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        HorizontalDivider(color = colors.cardStroke)

        ReadingWidthBox(maxWidth = AppLayout.readingMaxWidth) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(
                        start = AppLayout.pageHorizontal,
                        top = 12.dp,
                        end = AppLayout.pageHorizontal,
                        bottom = 14.dp,
                    ),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (!submitErrorMessage.isNullOrBlank()) {
                    NoticeBanner(
                        message = submitErrorMessage,
                        tint = colors.statusCritical,
                        iconRes = R.drawable.ic_keben_warning,
                        onDismiss = onDismissSubmitError,
                        modifier = Modifier.semantics {
                            liveRegion = LiveRegionMode.Assertive
                        },
                    )
                }

                if (createdCasePendingAttachment != null) {
                    val primaryText = if (hasStagedEvidence) {
                        "Gửi lại bằng chứng"
                    } else {
                        "Mở hồ sơ ${createdCasePendingAttachment.caseCode}"
                    }
                    ProminentCapsuleButton(
                        text = primaryText,
                        onClick = onSubmit,
                        enabled = !isSubmitting && !isLoadingMedia,
                        loading = isSubmitting,
                        isDestructive = false,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = {
                            if (hasStagedEvidence) {
                                Icon(
                                    painter = painterResource(id = R.drawable.ic_keben_refresh),
                                    contentDescription = null,
                                    modifier = Modifier.size(18.dp),
                                )
                            } else {
                                Icon(
                                    imageVector = Icons.AutoMirrored.Rounded.ArrowForward,
                                    contentDescription = null,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        },
                    )

                    if (!effectiveSensitiveUnder18) {
                        SecondaryCapsuleButton(
                            text = "Mở hồ sơ ${createdCasePendingAttachment.caseCode} (bỏ qua tệp)",
                            onClick = { onOpenPendingCase(createdCasePendingAttachment) },
                            enabled = !isSubmitting,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                } else {
                    when (currentStep) {
                        ReportStep.CATEGORY -> {
                            if (isEmergencyFlow) {
                                ProminentCapsuleButton(
                                    text = if (isSubmitting) "Đang gửi…" else "Gửi khẩn cấp",
                                    onClick = onSubmit,
                                    enabled = selectedCategory != null &&
                                        !isSubmitting &&
                                        !isLoadingMedia,
                                    loading = isSubmitting,
                                    isDestructive = true,
                                    modifier = Modifier.fillMaxWidth(),
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(
                                                id = R.drawable.ic_keben_warning,
                                            ),
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                )

                                SecondaryCapsuleButton(
                                    text = "Thêm chi tiết",
                                    onClick = { onGoToStep(ReportStep.DETAILS) },
                                    enabled = selectedCategory != null && !isSubmitting,
                                    modifier = Modifier.fillMaxWidth(),
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(
                                                id = R.drawable.ic_keben_photo,
                                            ),
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                )
                            } else {
                                ProminentCapsuleButton(
                                    text = "Tiếp tục",
                                    onClick = { onGoToStep(ReportStep.TRIAGE) },
                                    enabled = selectedCategory != null,
                                    modifier = Modifier.fillMaxWidth(),
                                    trailingIcon = {
                                        Icon(
                                            imageVector = Icons.AutoMirrored.Rounded.ArrowForward,
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                )
                            }
                        }

                        ReportStep.TRIAGE -> {
                            ProminentCapsuleButton(
                                text = when {
                                    isSubmitting -> "Đang gửi…"
                                    willTriggerRedLane -> "Gửi khẩn cấp"
                                    else -> "Gửi báo cáo"
                                },
                                onClick = onSubmit,
                                enabled = !isSubmitting && !isLoadingMedia,
                                loading = isSubmitting,
                                isDestructive = willTriggerRedLane,
                                modifier = Modifier.fillMaxWidth(),
                                leadingIcon = {
                                    Icon(
                                        painter = painterResource(
                                            id = if (willTriggerRedLane) {
                                                R.drawable.ic_keben_warning
                                            } else {
                                                R.drawable.ic_keben_send
                                            },
                                        ),
                                        contentDescription = null,
                                        modifier = Modifier.size(18.dp),
                                    )
                                },
                            )

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                CircularStepBackButton(
                                    enabled = !isSubmitting,
                                    contentDescription = "Quay lại bước Sự việc",
                                    onClick = { onGoToStep(ReportStep.CATEGORY) },
                                )

                                SecondaryCapsuleButton(
                                    text = "Thêm chi tiết",
                                    onClick = { onGoToStep(ReportStep.DETAILS) },
                                    enabled = !isSubmitting,
                                    modifier = Modifier.weight(1f),
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(
                                                id = R.drawable.ic_keben_photo,
                                            ),
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    },
                                )
                            }
                        }

                        ReportStep.DETAILS -> {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                CircularStepBackButton(
                                    enabled = !isSubmitting,
                                    contentDescription = "Quay lại bước trước",
                                    onClick = {
                                        onGoToStep(
                                            if (isEmergencyFlow) {
                                                ReportStep.CATEGORY
                                            } else {
                                                ReportStep.TRIAGE
                                            },
                                        )
                                    },
                                )

                                ProminentCapsuleButton(
                                    text = when {
                                        isSubmitting -> "Đang gửi…"
                                        willTriggerRedLane -> "Gửi khẩn cấp"
                                        else -> "Gửi báo cáo"
                                    },
                                    onClick = onSubmit,
                                    enabled = selectedCategory != null &&
                                        !isSubmitting &&
                                        !isLoadingMedia,
                                    loading = isSubmitting,
                                    isDestructive = willTriggerRedLane,
                                    modifier = Modifier.weight(1f),
                                    leadingIcon = {
                                        Icon(
                                            painter = painterResource(
                                                id = if (willTriggerRedLane) {
                                                    R.drawable.ic_keben_warning
                                                } else {
                                                    R.drawable.ic_keben_send
                                                },
                                            ),
                                            contentDescription = null,
                                            modifier = Modifier.size(18.dp),
                                        )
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
private fun CircularStepBackButton(
    enabled: Boolean,
    contentDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier
            .size(50.dp)
            .semantics {
                role = Role.Button
                this.contentDescription = contentDescription
            },
        shape = CircleShape,
        color = colors.pillTrackBackground,
        contentColor = if (enabled) colors.accentText else colors.textTertiary,
        border = BorderStroke(1.dp, if (enabled) colors.inputStroke else colors.cardStroke),
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                imageVector = Icons.AutoMirrored.Rounded.KeyboardArrowLeft,
                contentDescription = null,
                modifier = Modifier.size(24.dp),
            )
        }
    }
}

@Composable
private fun ReportDiscardConfirmDialog(
    pendingCase: CaseItem?,
    onOpenPendingCase: (CaseItem) -> Unit,
    onConfirmDiscard: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    if (pendingCase != null) {
        AlertDialog(
            onDismissRequest = onDismiss,
            properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Đóng khi chưa tải xong bằng chứng?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(
                        text = "Hồ sơ ${pendingCase.caseCode} đã được gửi nhưng bằng chứng chưa tải lên. Bạn có thể gửi lại ngay hoặc mở hồ sơ để bổ sung sau.",
                        style = typography.subheadline,
                        color = colors.textSecondary,
                    )
                    SecondaryCapsuleButton(
                        text = "Mở hồ sơ ${pendingCase.caseCode}",
                        onClick = { onOpenPendingCase(pendingCase) },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            confirmButton = {
                TextButton(
                    onClick = onConfirmDiscard,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Đóng ngay",
                        style = typography.action,
                        color = colors.statusCritical,
                    )
                }
            },
            dismissButton = {
                TextButton(
                    onClick = onDismiss,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Tiếp tục",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    } else {
        AlertDialog(
            onDismissRequest = onDismiss,
            properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Bỏ bản nháp báo cáo?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Nội dung bạn đã điền trong báo cáo sẽ không được lưu.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = onConfirmDiscard,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Bỏ bản nháp",
                        style = typography.action,
                        color = colors.statusCritical,
                    )
                }
            },
            dismissButton = {
                TextButton(
                    onClick = onDismiss,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Tiếp tục viết",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ReportDatePickerDialog(
    initialDateTime: ZonedDateTime,
    onConfirm: (LocalDate) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val todayLocalDate = remember { LocalDate.now(ZoneId.systemDefault()) }
    val maxDateUtcMillis = remember(todayLocalDate) {
        todayLocalDate.atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli()
    }
    val initialSelectedDateMillis = remember(initialDateTime, maxDateUtcMillis) {
        val candidateMillis = initialDateTime
            .toLocalDate()
            .atStartOfDay(ZoneOffset.UTC)
            .toInstant()
            .toEpochMilli()
        candidateMillis.coerceAtMost(maxDateUtcMillis)
    }
    val selectableDates = remember(maxDateUtcMillis, todayLocalDate.year) {
        object : SelectableDates {
            override fun isSelectableDate(utcTimeMillis: Long): Boolean {
                return utcTimeMillis <= maxDateUtcMillis
            }

            override fun isSelectableYear(year: Int): Boolean {
                return year <= todayLocalDate.year
            }
        }
    }
    val datePickerState = rememberDatePickerState(
        initialSelectedDateMillis = initialSelectedDateMillis,
        yearRange = 2000..todayLocalDate.year,
        selectableDates = selectableDates,
    )
    val pickerColors = DatePickerDefaults.colors(
        containerColor = colors.cardBackground,
        titleContentColor = colors.textSecondary,
        headlineContentColor = colors.textPrimary,
        weekdayContentColor = colors.textSecondary,
        subheadContentColor = colors.textPrimary,
        navigationContentColor = colors.textPrimary,
        yearContentColor = colors.textPrimary,
        currentYearContentColor = colors.accentText,
        selectedYearContentColor = colors.onProminent,
        selectedYearContainerColor = colors.prominentAccentFill,
        dayContentColor = colors.textPrimary,
        disabledDayContentColor = colors.textTertiary.copy(alpha = 0.45f),
        selectedDayContentColor = colors.onProminent,
        selectedDayContainerColor = colors.prominentAccentFill,
        todayContentColor = colors.accentText,
        todayDateBorderColor = colors.accentText,
    )

    DatePickerDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        colors = pickerColors,
        properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
        confirmButton = {
            TextButton(
                onClick = {
                    val selectedMillis = datePickerState.selectedDateMillis
                        ?: initialSelectedDateMillis
                    val pickedDate = Instant.ofEpochMilli(selectedMillis)
                        .atZone(ZoneOffset.UTC)
                        .toLocalDate()
                    onConfirm(pickedDate)
                },
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Xong",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Hủy",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    ) {
        DatePicker(
            state = datePickerState,
            colors = pickerColors,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ReportTimePickerDialog(
    initialHour: Int,
    initialMinute: Int,
    onConfirm: (hour: Int, minute: Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val timePickerState = rememberTimePickerState(
        initialHour = initialHour.coerceIn(0, 23),
        initialMinute = initialMinute.coerceIn(0, 59),
        is24Hour = true,
    )

    AlertDialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Giờ xảy ra",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                contentAlignment = Alignment.Center,
            ) {
                TimePicker(
                    state = timePickerState,
                    colors = TimePickerDefaults.colors(
                        clockDialColor = colors.inputBackground,
                        clockDialSelectedContentColor = colors.onProminent,
                        clockDialUnselectedContentColor = colors.textPrimary,
                        selectorColor = colors.prominentAccentFill,
                        containerColor = colors.cardBackground,
                        timeSelectorSelectedContainerColor = colors.accent.copy(alpha = 0.16f),
                        timeSelectorUnselectedContainerColor = colors.inputBackground,
                        timeSelectorSelectedContentColor = colors.accentText,
                        timeSelectorUnselectedContentColor = colors.textPrimary,
                    ),
                )
            }
        },
        confirmButton = {
            TextButton(
                onClick = { onConfirm(timePickerState.hour, timePickerState.minute) },
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Xong",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            ) {
                Text(
                    text = "Hủy",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

@Composable
private fun reportSwitchColors(activeTint: Color): SwitchColors {
    val colors = KeBenTheme.colors
    return SwitchDefaults.colors(
        checkedThumbColor = colors.onProminent,
        checkedTrackColor = activeTint,
        checkedBorderColor = activeTint,
        uncheckedThumbColor = colors.textSecondary,
        uncheckedTrackColor = colors.pillTrackBackground,
        uncheckedBorderColor = colors.inputStroke,
        disabledCheckedThumbColor = colors.onProminent.copy(alpha = 0.72f),
        disabledCheckedTrackColor = activeTint.copy(alpha = 0.42f),
        disabledCheckedBorderColor = activeTint.copy(alpha = 0.42f),
        disabledUncheckedThumbColor = colors.textTertiary,
        disabledUncheckedTrackColor = colors.pillTrackBackground.copy(alpha = 0.50f),
        disabledUncheckedBorderColor = colors.cardStroke,
    )
}

@DrawableRes
private fun categoryIconRes(option: CaseCategory): Int = when (option) {
    CaseCategory.PHYSICAL_ASSAULT -> R.drawable.ic_keben_hand_stop
    CaseCategory.CYBERBULLYING -> R.drawable.ic_keben_chat_alert
    CaseCategory.SENSITIVE_MEDIA -> R.drawable.ic_keben_eye_off
    CaseCategory.ISOLATION -> R.drawable.ic_keben_person_off
    CaseCategory.WITNESS -> R.drawable.ic_keben_eye
    CaseCategory.SELF_HARM -> R.drawable.ic_keben_heart
    CaseCategory.OTHER -> R.drawable.ic_keben_more
}

private fun categoryAccentColor(
    option: CaseCategory,
    colors: KeBenColors,
): Color = when (option) {
    CaseCategory.PHYSICAL_ASSAULT -> colors.laneOrange
    CaseCategory.CYBERBULLYING -> colors.statusInfo
    CaseCategory.SENSITIVE_MEDIA -> colors.laneRed
    CaseCategory.ISOLATION -> colors.laneYellow
    CaseCategory.WITNESS -> colors.accentText
    CaseCategory.SELF_HARM -> colors.laneRed
    CaseCategory.OTHER -> colors.textSecondary
}

@DrawableRes
private fun laneIconRes(lane: CaseLane): Int = when (lane) {
    CaseLane.RED -> R.drawable.ic_keben_warning
    CaseLane.ORANGE -> R.drawable.ic_keben_warning
    CaseLane.YELLOW -> R.drawable.ic_keben_info
    CaseLane.GREEN -> R.drawable.ic_keben_shield
}

private fun laneColorFor(
    lane: CaseLane,
    colors: KeBenColors,
): Color = when (lane) {
    CaseLane.RED -> colors.laneRed
    CaseLane.ORANGE -> colors.laneOrange
    CaseLane.YELLOW -> colors.laneYellow
    CaseLane.GREEN -> colors.laneGreen
}

private fun resolvedPresetCaption(preset: OccurredTimePreset): String {
    val vietnamZone = OccurredAtFormatter.vietnamZone
    val now = Instant.now()
    val resolved = OccurredAtFormatter.instantForTimeBucketPreset(
        hour = preset.hour,
        referenceInstant = now,
        zone = vietnamZone,
    )
    val nowDate = now.atZone(vietnamZone).toLocalDate()
    val resolvedDate = resolved.atZone(vietnamZone).toLocalDate()
    val dayLabel = when (resolvedDate) {
        nowDate -> "Hôm nay"
        nowDate.minusDays(1) -> "Hôm qua"
        else -> CaseTextFormat.shortTimestamp(resolved, vietnamZone)
    }
    val hourText = String.format(Locale.US, "%02d:00", preset.hour)
    return "$dayLabel · khoảng $hourText"
}

private fun buildInitialSensitiveDescription(
    sensitiveNote: String,
    sensitiveSha256: String,
): String {
    return buildList {
        if (sensitiveNote.isNotEmpty()) {
            add(sensitiveNote)
        }
        if (sensitiveSha256.isNotEmpty()) {
            add("SHA-256: $sensitiveSha256")
        }
    }.joinToString("\n")
}

private fun isValidSha256Hex(candidate: String): Boolean {
    if (candidate.length != SHA256_HEX_LENGTH) {
        return false
    }
    for (character in candidate) {
        val isHex = character in '0'..'9' || character in 'a'..'f' || character in 'A'..'F'
        if (!isHex) {
            return false
        }
    }
    return true
}

private fun resolveReportErrorMessage(
    error: Throwable,
    appState: AppState,
): String {
    return when (error) {
        is CaseEvidenceError -> error.message
        is VaultError -> error.message
        is ApiError -> error.message
        is IOException -> appState.networkErrorMessage(error)
        else -> error.message?.takeIf { text -> text.isNotBlank() } ?: REPORT_GENERIC_ERROR
    }
}
