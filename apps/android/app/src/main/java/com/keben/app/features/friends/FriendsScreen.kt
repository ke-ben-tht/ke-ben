package com.keben.app.features.friends

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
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
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalInspectionMode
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
import androidx.compose.ui.semantics.text as semanticsText
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.app.rememberIsActivityResumed
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.DeviceCapabilities
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.ShieldConfettiOverlay
import com.keben.app.core.design.ShieldHighFive
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendLookupResult
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.features.companion.CompanionAvatar
import com.keben.app.features.companion.CompanionScreen
import com.keben.app.features.companion.CompanionSessionState
import com.keben.app.features.settings.PasscodeSheet
import com.keben.app.features.settings.PasscodeSheetMode
import com.keben.app.features.vault.EvidenceVaultStore
import java.time.Instant
import java.time.ZoneId
import java.util.UUID
import kotlin.random.Random
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

private const val ACCEPTED_TOAST_DURATION_MS: Long = 2_500L
private const val STATUS_ACCEPTED: String = "accepted"
private const val STATUS_PENDING: String = "pending"
private const val DIRECTION_INCOMING: String = "incoming"
private const val DIRECTION_OUTGOING: String = "outgoing"
private const val RELATION_NONE: String = "none"
private const val RELATION_INCOMING_PENDING: String = "incoming_pending"
private const val RELATION_OUTGOING_PENDING: String = "outgoing_pending"
private const val RELATION_FRIENDS: String = "friends"
private const val MAX_EPOCH_MAP_ENTRIES: Int = 256
private const val EPOCH_RETENTION_WINDOW: Int = 128

@Immutable
sealed class FriendDestination {
    @Immutable
    data object Companion : FriendDestination()

    @Immutable
    data class Friend(val friendshipId: String) : FriendDestination()
}

private sealed class FriendSyncEventKind {
    data class Upserted(val entry: FriendEntry) : FriendSyncEventKind()
    data class Removed(val friendshipId: String) : FriendSyncEventKind()
}

@Immutable
private data class FriendSyncEvent(
    val id: Int,
    val kind: FriendSyncEventKind,
)

@Immutable
private data class PendingRemoveRequest(
    val entry: FriendEntry,
    val isIncoming: Boolean,
)

@Immutable
private data class FriendAcceptedToast(
    val id: String = UUID.randomUUID().toString(),
    val message: String,
)

private val friendDestinationSaver: Saver<FriendDestination?, String> = Saver(
    save = { destination ->
        when (destination) {
            null -> ""
            FriendDestination.Companion -> "companion"
            is FriendDestination.Friend -> "friend:${destination.friendshipId}"
        }
    },
    restore = { encoded ->
        when {
            encoded == "companion" -> FriendDestination.Companion
            encoded.startsWith("friend:") -> {
                val id = encoded.removePrefix("friend:")
                if (id.isNotEmpty()) FriendDestination.Friend(id) else null
            }
            else -> null
        }
    },
)

@Stable
private class FriendsInlineSearchState {
    var searchQuery by mutableStateOf("")
    var lookupResult by mutableStateOf<FriendLookupResult?>(null)
    var newFriendshipId by mutableStateOf<String?>(null)
    var isLookingUp by mutableStateOf(false)
    var isMutatingLookup by mutableStateOf(false)
    var lookupError by mutableStateOf<String?>(null)
    var showsQrScanner by mutableStateOf(false)
    var pendingDeleteLookup by mutableStateOf<FriendLookupResult?>(null)
    var lookupJob: Job? = null
    var mutationJob: Job? = null
    var lookupGeneration: Int = 0
    var mutationGeneration: Int = 0

    fun cancelLookup() {
        lookupJob?.cancel()
        lookupJob = null
        lookupGeneration += 1
        isLookingUp = false
    }

    fun cancelMutation() {
        mutationJob?.cancel()
        mutationJob = null
        mutationGeneration += 1
        isMutatingLookup = false
    }

    fun reset() {
        cancelLookup()
        cancelMutation()
        showsQrScanner = false
        pendingDeleteLookup = null
        searchQuery = ""
        lookupResult = null
        newFriendshipId = null
        lookupError = null
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FriendsScreen(
    appState: AppState,
    vault: EvidenceVaultStore,
    notifications: MessageNotificationCenter,
    biometrics: BiometricAuthenticator,
    companionSession: CompanionSessionState,
    isTabVisible: Boolean,
    pendingDestination: FriendDestination?,
    onConsumeDestination: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenProfile: () -> Unit,
    onTriggerRedReport: () -> Unit,
    onOpenReport: (String?) -> Unit,
    onOpenCases: () -> Unit,
    modifier: Modifier = Modifier,
    onActiveDestinationChanged: (Boolean) -> Unit = {},
    pendingWho5Handoff: Who5ChatHandoff? = null,
    onConsumeWho5Handoff: () -> Unit = {},
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val isInspectionMode = LocalInspectionMode.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnConsumeDestination by rememberUpdatedState(onConsumeDestination)
    val currentOnOpenSettings by rememberUpdatedState(onOpenSettings)
    val currentOnOpenProfile by rememberUpdatedState(onOpenProfile)
    val currentOnTriggerRedReport by rememberUpdatedState(onTriggerRedReport)
    val currentOnOpenReport by rememberUpdatedState(onOpenReport)
    val currentOnOpenCases by rememberUpdatedState(onOpenCases)
    val currentOnActiveDestinationChanged by rememberUpdatedState(onActiveDestinationChanged)
    val currentOnConsumeWho5Handoff by rememberUpdatedState(onConsumeWho5Handoff)
    val currentIsTabVisible by rememberUpdatedState(isTabVisible)

    val session by appState.session.collectAsStateWithLifecycle()
    val isUnlocked by appState.isPasscodeUnlocked.collectAsStateWithLifecycle()
    val vaultHasSharedPasscode by vault.hasSharedPasscode.collectAsStateWithLifecycle()
    val friendsRefreshNonce by appState.friendsRefreshNonce.collectAsStateWithLifecycle()
    val realtimeReconnectNonce by appState.friendRealtime.reconnectNonce.collectAsStateWithLifecycle()
    val isRealtimeConnected by appState.friendRealtime.isConnected.collectAsStateWithLifecycle()
    val isActivityResumed = rememberIsActivityResumed(lifecycleOwner = lifecycleOwner)

    val isStudentAccount = (session?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
    val hasSharedPasscode = (session?.hasPasscode == true) || vaultHasSharedPasscode
    val defaultCompanionNickname = remember { UserPreferences().effectiveAiNickname }
    val companionNickname = session?.prefs?.effectiveAiNickname ?: defaultCompanionNickname
    val isAccessibilityFontScale = density.fontScale >= FRIEND_ACCESSIBILITY_FONT_SCALE

    val listState = rememberLazyListState()
    val pullToRefreshState = rememberPullToRefreshState()
    val friendChatDrafts = appState.friendChatDrafts
    val inlineSearchState = remember { FriendsInlineSearchState() }

    var canUseBiometrics by remember(biometrics) { mutableStateOf(biometrics.canAuthenticate()) }
    var showsPasscodeSheet by remember { mutableStateOf(false) }
    var hasAutoPromptedCurrentVisit by remember { mutableStateOf(false) }
    var isAuthenticatingBiometrics by remember { mutableStateOf(false) }
    var biometricUnlockError by remember { mutableStateOf<String?>(null) }

    var activeDestination by rememberSaveable(stateSaver = friendDestinationSaver) {
        mutableStateOf<FriendDestination?>(null)
    }
    var resumeDestinationAfterUnlock by remember { mutableStateOf<FriendDestination?>(null) }
    var isManualLockInProgress by remember { mutableStateOf(false) }
    var pendingRemoveRequest by remember { mutableStateOf<PendingRemoveRequest?>(null) }

    var friends by remember { mutableStateOf<List<FriendEntry>>(emptyList()) }
    var incomingRequests by remember { mutableStateOf<List<FriendEntry>>(emptyList()) }
    var outgoingRequests by remember { mutableStateOf<List<FriendEntry>>(emptyList()) }
    var acceptedFriends by remember { mutableStateOf<List<FriendEntry>>(emptyList()) }
    var isLoadingFriends by remember { mutableStateOf(false) }
    var isRefreshingFriends by remember { mutableStateOf(false) }
    var hasLoadedOnce by remember { mutableStateOf(false) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var actionError by remember { mutableStateOf<String?>(null) }
    var actionFeedback by remember { mutableStateOf<String?>(null) }
    var acceptedToast by remember { mutableStateOf<FriendAcceptedToast?>(null) }
    var mutatingFriendshipIds by remember { mutableStateOf<Set<String>>(emptySet()) }
    var mutationEpoch by remember { mutableIntStateOf(0) }
    var loadGeneration by remember { mutableIntStateOf(0) }
    var searchResetToken by remember { mutableIntStateOf(0) }
    var lastFriendSyncEvent by remember { mutableStateOf<FriendSyncEvent?>(null) }
    var lastRealtimeSequence by remember {
        mutableIntStateOf(appState.friendRealtime.eventSequence.value)
    }
    val parsedInstantByTimestamp = remember { HashMap<String, Instant>() }
    var relativeTimeByFriendshipId by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    var needsRefreshOnReturn by remember { mutableStateOf(false) }
    val upsertedEpochByFriendshipId = remember { HashMap<String, Int>() }
    val removedEpochByFriendshipId = remember { HashMap<String, Int>() }

    var confettiTrigger by remember { mutableIntStateOf(0) }
    var confettiOrigin by remember { mutableStateOf<Offset?>(null) }
    var lastObservedUserId by remember { mutableStateOf(session?.userId) }
    var lastObservedUnlocked by remember { mutableStateOf(isUnlocked) }
    var lastObservedRefreshNonce by remember { mutableIntStateOf(friendsRefreshNonce) }
    var lastObservedReconnectNonce by remember { mutableIntStateOf(realtimeReconnectNonce) }
    var lastObservedDestination by remember { mutableStateOf(activeDestination) }
    var lastConsumedPendingDestination by remember { mutableStateOf<FriendDestination?>(null) }

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun parseTimestampCached(raw: String, cache: MutableMap<String, Instant>): Instant? {
        cache[raw]?.let { cached -> return cached }
        val parsed = CaseTextFormat.parseTimestamp(raw) ?: return null
        cache[raw] = parsed
        return parsed
    }

    fun resolveSortInstant(entry: FriendEntry, cache: MutableMap<String, Instant>): Instant {
        val lastMessageAt = entry.lastMessageAt
        if (lastMessageAt != null) {
            parseTimestampCached(lastMessageAt, cache)?.let { instant -> return instant }
        }
        return parseTimestampCached(entry.updatedAt, cache) ?: Instant.MIN
    }

    fun refreshFriendRelativeTimes(
        sortedAccepted: List<Pair<FriendEntry, Instant>>? = null,
    ) {
        val now = Instant.now()
        val zoneId = ZoneId.systemDefault()
        val formatted = HashMap<String, String>()
        if (sortedAccepted != null) {
            for ((entry, _) in sortedAccepted) {
                val raw = entry.lastMessageAt ?: entry.updatedAt
                val parsed = parsedInstantByTimestamp[raw]
                formatted[entry.friendshipId] = if (parsed != null) {
                    formatFriendRelativeTime(instant = parsed, referenceInstant = now, zoneId = zoneId)
                } else {
                    CaseTextFormat.relativeTimestamp(raw = raw, referenceInstant = now, zoneId = zoneId)
                }
            }
        } else {
            if (acceptedFriends.isEmpty()) {
                if (relativeTimeByFriendshipId.isNotEmpty()) {
                    relativeTimeByFriendshipId = emptyMap()
                }
                return
            }
            for (friend in acceptedFriends) {
                val raw = friend.lastMessageAt ?: friend.updatedAt
                val parsed = parsedInstantByTimestamp[raw]
                formatted[friend.friendshipId] = if (parsed != null) {
                    formatFriendRelativeTime(instant = parsed, referenceInstant = now, zoneId = zoneId)
                } else {
                    CaseTextFormat.relativeTimestamp(raw = raw, referenceInstant = now, zoneId = zoneId)
                }
            }
        }
        if (relativeTimeByFriendshipId != formatted) {
            relativeTimeByFriendshipId = formatted
        }
    }

    fun applyFriends(nextFriends: List<FriendEntry>) {
        friends = nextFriends
        val incoming = ArrayList<FriendEntry>()
        val outgoing = ArrayList<FriendEntry>()
        val acceptedWithInstants = ArrayList<Pair<FriendEntry, Instant>>()

        for (entry in nextFriends) {
            when (entry.status) {
                STATUS_ACCEPTED -> {
                    val sortInstant = resolveSortInstant(entry, parsedInstantByTimestamp)
                    acceptedWithInstants.add(entry to sortInstant)
                }

                STATUS_PENDING -> {
                    when (entry.direction) {
                        DIRECTION_INCOMING -> incoming.add(entry)
                        DIRECTION_OUTGOING -> outgoing.add(entry)
                    }
                }
            }
        }

        if (parsedInstantByTimestamp.size > MAX_EPOCH_MAP_ENTRIES) {
            val activeKeys = HashSet<String>(nextFriends.size)
            for (entry in nextFriends) {
                activeKeys.add(entry.lastMessageAt ?: entry.updatedAt)
            }
            parsedInstantByTimestamp.keys.retainAll(activeKeys)
        }

        acceptedWithInstants.sortWith { lhs, rhs ->
            val dateCompare = rhs.second.compareTo(lhs.second)
            if (dateCompare != 0) {
                dateCompare
            } else {
                lhs.first.displayName.compareTo(rhs.first.displayName, ignoreCase = true)
            }
        }

        incomingRequests = incoming
        outgoingRequests = outgoing
        acceptedFriends = acceptedWithInstants.map { pair -> pair.first }
        refreshFriendRelativeTimes(sortedAccepted = acceptedWithInstants)
    }

    fun pruneMutationEpochMapsIfNeeded() {
        val cutoff = mutationEpoch - EPOCH_RETENTION_WINDOW
        if (upsertedEpochByFriendshipId.size > MAX_EPOCH_MAP_ENTRIES) {
            upsertedEpochByFriendshipId.entries.removeAll { entry -> entry.value <= cutoff }
        }
        if (removedEpochByFriendshipId.size > MAX_EPOCH_MAP_ENTRIES) {
            removedEpochByFriendshipId.entries.removeAll { entry -> entry.value <= cutoff }
        }
    }

    fun upsertFriend(entry: FriendEntry) {
        if (!appState.isPasscodeUnlocked.value) {
            return
        }
        val existing = friends.firstOrNull { candidate -> candidate.friendshipId == entry.friendshipId }
        if (existing != null) {
            if (existing.status == STATUS_ACCEPTED && entry.status == STATUS_PENDING) {
                return
            }
            if (existing.status == entry.status) {
                val existingUpdated = parseTimestampCached(existing.updatedAt, parsedInstantByTimestamp)
                val incomingUpdated = parseTimestampCached(entry.updatedAt, parsedInstantByTimestamp)
                if (
                    existingUpdated != null &&
                    incomingUpdated != null &&
                    incomingUpdated.isBefore(existingUpdated)
                ) {
                    return
                }
                val existingSort = resolveSortInstant(existing, parsedInstantByTimestamp)
                val incomingSort = resolveSortInstant(entry, parsedInstantByTimestamp)
                if (incomingSort.isBefore(existingSort)) {
                    return
                }
            }
        }
        mutationEpoch += 1
        upsertedEpochByFriendshipId[entry.friendshipId] = mutationEpoch
        removedEpochByFriendshipId.remove(entry.friendshipId)
        pruneMutationEpochMapsIfNeeded()
        val updated = friends.toMutableList()
        val existingIndex = updated.indexOfFirst { item -> item.friendshipId == entry.friendshipId }
        if (existingIndex >= 0) {
            updated[existingIndex] = entry
        } else {
            updated.add(0, entry)
        }
        applyFriends(updated)
        lastFriendSyncEvent = FriendSyncEvent(
            id = mutationEpoch,
            kind = FriendSyncEventKind.Upserted(entry),
        )
    }

    fun removeFriend(friendshipId: String) {
        if (!appState.isPasscodeUnlocked.value) {
            return
        }
        mutationEpoch += 1
        removedEpochByFriendshipId[friendshipId] = mutationEpoch
        upsertedEpochByFriendshipId.remove(friendshipId)
        pruneMutationEpochMapsIfNeeded()
        val updated = friends.filterNot { item -> item.friendshipId == friendshipId }
        applyFriends(updated)
        lastFriendSyncEvent = FriendSyncEvent(
            id = mutationEpoch,
            kind = FriendSyncEventKind.Removed(friendshipId),
        )
    }

    fun mergeLoadedFriends(loaded: List<FriendEntry>, epochAtStart: Int): List<FriendEntry> {
        val currentById = HashMap<String, FriendEntry>(friends.size)
        for (entry in friends) {
            currentById[entry.friendshipId] = entry
        }
        val merged = ArrayList<FriendEntry>(loaded.size + friends.size)
        val includedIds = HashSet<String>(loaded.size + friends.size)

        for (entry in loaded) {
            val fid = entry.friendshipId
            if ((removedEpochByFriendshipId[fid] ?: 0) > epochAtStart) {
                continue
            }
            val local = currentById[fid]
            if ((upsertedEpochByFriendshipId[fid] ?: 0) > epochAtStart && local != null) {
                val loadedInstant = resolveSortInstant(entry, parsedInstantByTimestamp)
                val localInstant = resolveSortInstant(local, parsedInstantByTimestamp)
                val preferLoaded = loadedInstant.isAfter(localInstant) &&
                    !(local.status == STATUS_ACCEPTED && entry.status == STATUS_PENDING)
                merged.add(if (preferLoaded) entry else local)
            } else {
                merged.add(entry)
            }
            includedIds.add(fid)
        }

        for (local in friends) {
            val fid = local.friendshipId
            if (
                fid !in includedIds &&
                (upsertedEpochByFriendshipId[fid] ?: 0) > epochAtStart &&
                (removedEpochByFriendshipId[fid] ?: 0) <= epochAtStart
            ) {
                merged.add(local)
                includedIds.add(fid)
            }
        }
        return merged
    }

    suspend fun loadFriends(
        showSpinner: Boolean,
        isBackgroundPoll: Boolean = false,
        isUserRefresh: Boolean = false,
    ): Boolean {
        val expectedUserId = appState.currentSession?.userId
        val currentlyStudent = (appState.currentSession?.role ?: AppState.STUDENT_ROLE) == AppState.STUDENT_ROLE
        if (!appState.isPasscodeUnlocked.value || !currentlyStudent || expectedUserId == null) {
            return true
        }
        val epochAtStart = mutationEpoch
        val activeGeneration = if (!isBackgroundPoll) {
            loadGeneration += 1
            if (showSpinner) {
                isLoadingFriends = true
            }
            if (isUserRefresh) {
                isRefreshingFriends = true
            }
            loadError = null
            loadGeneration
        } else {
            loadGeneration
        }

        try {
            val loaded = appState.authorized { auth ->
                appState.api.listFriends(auth = auth)
            }
            if (
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                activeGeneration != loadGeneration
            ) {
                return true
            }
            val resolvedFriends = if (epochAtStart == mutationEpoch) {
                loaded
            } else {
                mergeLoadedFriends(loaded = loaded, epochAtStart = epochAtStart)
            }
            if (friends != resolvedFriends) {
                applyFriends(resolvedFriends)
            }
            hasLoadedOnce = true
            if (activeDestination == null) {
                needsRefreshOnReturn = false
            }
            loadError = null
            return true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                activeGeneration != loadGeneration
            ) {
                return true
            }
            if (!isBackgroundPoll || friends.isEmpty()) {
                loadError = resolveFriendErrorMessage(error, appState)
            }
            return false
        } finally {
            if (!isBackgroundPoll && activeGeneration == loadGeneration) {
                isLoadingFriends = false
            }
            if (isUserRefresh && activeGeneration == loadGeneration) {
                isRefreshingFriends = false
            }
        }
    }

    suspend fun unlockWithBiometrics() {
        if (isAuthenticatingBiometrics || appState.isPasscodeUnlocked.value) {
            return
        }
        val hostActivity = context.findHostFragmentActivity()
        if (hostActivity == null) {
            showsPasscodeSheet = true
            return
        }
        val expectedUserId = appState.currentSession?.userId
        isAuthenticatingBiometrics = true
        biometricUnlockError = null
        val effectiveHasSharedPasscode = (appState.currentSession?.hasPasscode == true) ||
            vault.hasSharedPasscode.value
        val outcome = try {
            vault.authenticateBiometrics {
                biometrics.authenticate(
                    activity = hostActivity,
                    title = "Mở khóa Bạn bè",
                    subtitle = "Mở khóa mục Bạn bè và tin nhắn riêng tư.",
                    requireUnchangedEnrollment = effectiveHasSharedPasscode,
                    domain = BiometricGateDomain.PASSCODE,
                )
            }
        } finally {
            isAuthenticatingBiometrics = false
        }
        if (
            !currentIsTabVisible ||
            !lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED) ||
            appState.currentSession?.userId != expectedUserId ||
            appState.isPasscodeUnlocked.value
        ) {
            return
        }
        when (outcome) {
            BiometricOutcome.SUCCESS -> {
                biometricUnlockError = null
                showsPasscodeSheet = false
                appState.unlockPasscodeSession()
            }

            BiometricOutcome.CANCELLED -> Unit
            BiometricOutcome.UNAVAILABLE -> {
                canUseBiometrics = biometrics.canAuthenticate()
                biometricUnlockError = biometrics.lastErrorMessage()
                showsPasscodeSheet = true
            }

            BiometricOutcome.FAILED -> {
                biometricUnlockError = biometrics.lastErrorMessage()
                showsPasscodeSheet = true
            }
        }
    }

    suspend fun requestUnlock() {
        vault.hydrateInitialStateIfNeeded()
        if (
            !currentIsTabVisible ||
            !isStudentAccount ||
            appState.currentSession == null ||
            !isActivityResumed ||
            appState.isPasscodeUnlocked.value ||
            showsPasscodeSheet ||
            isAuthenticatingBiometrics
        ) {
            return
        }
        val effectiveHasSharedPasscode = (appState.currentSession?.hasPasscode == true) ||
            vault.hasSharedPasscode.value
        if (effectiveHasSharedPasscode && canUseBiometrics) {
            unlockWithBiometrics()
            return
        }
        showsPasscodeSheet = true
    }

    fun promptPasscodeIfNeeded() {
        if (
            !currentIsTabVisible ||
            !isStudentAccount ||
            appState.currentSession == null ||
            !isActivityResumed ||
            appState.isPasscodeUnlocked.value ||
            showsPasscodeSheet ||
            isAuthenticatingBiometrics ||
            hasAutoPromptedCurrentVisit
        ) {
            return
        }
        hasAutoPromptedCurrentVisit = true
        coroutineScope.launch {
            requestUnlock()
        }
    }

    fun clearUnlockedFriendsState(resetAutoPrompt: Boolean) {
        showsPasscodeSheet = false
        pendingRemoveRequest = null
        isAuthenticatingBiometrics = false
        biometricUnlockError = null
        dismissKeyboard()
        activeDestination = null
        applyFriends(emptyList())
        isLoadingFriends = false
        isRefreshingFriends = false
        hasLoadedOnce = false
        loadError = null
        actionError = null
        actionFeedback = null
        acceptedToast = null
        mutatingFriendshipIds = emptySet()
        lastFriendSyncEvent = null
        needsRefreshOnReturn = false
        upsertedEpochByFriendshipId.clear()
        removedEpochByFriendshipId.clear()
        inlineSearchState.reset()
        searchResetToken += 1
        mutationEpoch += 1
        loadGeneration += 1
        hasAutoPromptedCurrentVisit = !resetAutoPrompt
    }

    fun lockFriends(resetAutoPrompt: Boolean) {
        isManualLockInProgress = true
        resumeDestinationAfterUnlock = null
        currentOnConsumeWho5Handoff()
        companionSession.reset()
        friendChatDrafts.clear()
        appState.lockPasscodeSession()
        clearUnlockedFriendsState(resetAutoPrompt = resetAutoPrompt)
        isManualLockInProgress = false
    }

    fun openDestination(destination: FriendDestination) {
        if (!appState.isPasscodeUnlocked.value) {
            coroutineScope.launch { requestUnlock() }
            return
        }
        if (activeDestination != destination) {
            dismissKeyboard()
            activeDestination = destination
        }
    }

    fun consumePendingOrResumedDestinationIfReady() {
        if (!appState.isPasscodeUnlocked.value) {
            return
        }
        val target = pendingDestination
        if (target != null && target != lastConsumedPendingDestination) {
            lastConsumedPendingDestination = target
            currentOnConsumeDestination()
            resumeDestinationAfterUnlock = null
            if (target is FriendDestination.Friend && target.friendshipId.isEmpty()) {
                return
            }
            openDestination(target)
            return
        }
        val resumed = resumeDestinationAfterUnlock
        if (resumed != null) {
            resumeDestinationAfterUnlock = null
            openDestination(resumed)
        }
    }

    suspend fun acceptIncomingRequest(request: FriendEntry) {
        val expectedUserId = appState.currentSession?.userId ?: return
        if (!appState.isPasscodeUnlocked.value || request.friendshipId in mutatingFriendshipIds) {
            return
        }
        mutatingFriendshipIds = mutatingFriendshipIds + request.friendshipId
        actionError = null
        actionFeedback = null
        try {
            val accepted = appState.authorized { auth ->
                appState.api.acceptFriendRequest(friendshipId = request.friendshipId, auth = auth)
            }
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            upsertFriend(accepted)
            AppHaptics.success(view)
            if (currentIsTabVisible && activeDestination == null) {
                acceptedToast = FriendAcceptedToast(
                    message = "Đã kết bạn với ${accepted.displayName}",
                )
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            AppHaptics.error(view)
            actionError = resolveFriendErrorMessage(error, appState)
        } finally {
            mutatingFriendshipIds = mutatingFriendshipIds - request.friendshipId
        }
    }

    suspend fun removeFriendship(entry: FriendEntry, feedback: String) {
        val expectedUserId = appState.currentSession?.userId ?: return
        if (!appState.isPasscodeUnlocked.value || entry.friendshipId in mutatingFriendshipIds) {
            return
        }
        mutatingFriendshipIds = mutatingFriendshipIds + entry.friendshipId
        actionError = null
        actionFeedback = null
        try {
            appState.authorized { auth ->
                appState.api.deleteFriendship(friendshipId = entry.friendshipId, auth = auth)
            }
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            removeFriend(entry.friendshipId)
            AppHaptics.success(view)
            actionFeedback = feedback
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            AppHaptics.error(view)
            actionError = resolveFriendErrorMessage(error, appState)
        } finally {
            mutatingFriendshipIds = mutatingFriendshipIds - entry.friendshipId
        }
    }

    fun consumeRealtimeFriendEvents() {
        val previousSequence = lastRealtimeSequence
        val result = appState.friendRealtime.eventsAfterWithGap(
            sequence = previousSequence,
            friendshipId = null,
        )
        val batch = result.events
        if (batch.isEmpty()) {
            if (result.gapDetected) {
                lastRealtimeSequence = appState.friendRealtime.eventSequence.value
                if (appState.isPasscodeUnlocked.value && isStudentAccount) {
                    coroutineScope.launch {
                        loadFriends(showSpinner = false, isBackgroundPoll = true)
                    }
                }
            }
            return
        }
        lastRealtimeSequence = batch.last().sequence
        if (!appState.isPasscodeUnlocked.value || !isStudentAccount) {
            return
        }

        var needsReload = result.gapDetected
        for (envelope in batch) {
            val event = envelope.event
            when (event.type) {
                "friend_message" -> {
                    val message = event.message ?: continue
                    val fid = event.friendshipId ?: message.friendshipId
                    val existing = friends.firstOrNull { item -> item.friendshipId == fid }
                    if (existing != null) {
                        val updated = existing.copy(
                            lastMessageBody = if (message.recalled) "" else message.body,
                            lastMessageAt = message.createdAt,
                            lastMessageRecalled = if (message.recalled) true else null,
                            updatedAt = message.createdAt,
                        )
                        upsertFriend(updated)
                    } else {
                        needsReload = true
                    }
                }

                "friend_message_recalled" -> {
                    if (event.isLatestMessage != true) {
                        continue
                    }
                    val fid = event.friendshipId ?: event.message?.friendshipId ?: continue
                    val existing = friends.firstOrNull { item -> item.friendshipId == fid }
                    if (existing != null) {
                        val nextUpdatedAt = event.recalledAt
                            ?: event.message?.recalledAt
                            ?: event.createdAt
                            ?: existing.updatedAt
                        val updated = existing.copy(
                            lastMessageBody = "",
                            lastMessageRecalled = true,
                            updatedAt = nextUpdatedAt,
                        )
                        upsertFriend(updated)
                    }
                }

                "friendship_updated" -> {
                    if (event.action == "removed") {
                        val fid = event.friendshipId
                        if (fid != null) {
                            removeFriend(fid)
                        } else {
                            needsReload = true
                        }
                    } else if (event.friendship != null) {
                        upsertFriend(event.friendship)
                    } else {
                        needsReload = true
                    }
                }

                "resync" -> {
                    needsReload = true
                }
            }
        }
        if (needsReload) {
            coroutineScope.launch {
                loadFriends(showSpinner = false, isBackgroundPoll = true)
            }
        }
    }

    LaunchedEffect(vault) {
        vault.hydrateInitialStateIfNeeded()
    }

    LaunchedEffect(session?.userId) {
        val currentUserId = session?.userId
        if (lastObservedUserId != currentUserId) {
            lastObservedUserId = currentUserId
            resumeDestinationAfterUnlock = null
            companionSession.reset()
            friendChatDrafts.clear()
            clearUnlockedFriendsState(resetAutoPrompt = true)
            if (pendingDestination != null) {
                currentOnConsumeDestination()
            }
            if (pendingWho5Handoff != null) {
                currentOnConsumeWho5Handoff()
            }
        }
    }

    LaunchedEffect(isUnlocked) {
        if (lastObservedUnlocked != isUnlocked) {
            lastObservedUnlocked = isUnlocked
            if (isUnlocked) {
                biometricUnlockError = null
                showsPasscodeSheet = false
                if (currentIsTabVisible) {
                    consumePendingOrResumedDestinationIfReady()
                    if (!hasLoadedOnce && !isLoadingFriends) {
                        loadFriends(showSpinner = friends.isEmpty())
                    }
                }
            } else {
                if (
                    !isManualLockInProgress &&
                    !appState.lastLockWasManual.value &&
                    appState.currentSession != null
                ) {
                    val active = activeDestination
                    if (active != null) {
                        resumeDestinationAfterUnlock = active
                    }
                    clearUnlockedFriendsState(resetAutoPrompt = !currentIsTabVisible)
                } else {
                    resumeDestinationAfterUnlock = null
                    currentOnConsumeWho5Handoff()
                    companionSession.reset()
                    friendChatDrafts.clear()
                    clearUnlockedFriendsState(resetAutoPrompt = !currentIsTabVisible)
                }
            }
        }
    }

    LaunchedEffect(isTabVisible, isActivityResumed) {
        if (isTabVisible && isActivityResumed) {
            refreshFriendRelativeTimes()
            if (isUnlocked) {
                consumePendingOrResumedDestinationIfReady()
                if (!hasLoadedOnce && !isLoadingFriends) {
                    loadFriends(showSpinner = friends.isEmpty())
                }
            } else if (pendingDestination != null && isStudentAccount && session != null) {
                requestUnlock()
            } else {
                promptPasscodeIfNeeded()
            }
        } else if (!isTabVisible) {
            dismissKeyboard()
            acceptedToast = null
            biometricUnlockError = null
            showsPasscodeSheet = false
            hasAutoPromptedCurrentVisit = false
            if (!isUnlocked && pendingDestination != null) {
                currentOnConsumeDestination()
                if (pendingWho5Handoff != null) {
                    currentOnConsumeWho5Handoff()
                }
            }
        } else {
            dismissKeyboard()
        }
    }

    LaunchedEffect(pendingDestination, isUnlocked, isTabVisible, isActivityResumed) {
        if (pendingDestination == null) {
            lastConsumedPendingDestination = null
            return@LaunchedEffect
        }
        if (isUnlocked) {
            consumePendingOrResumedDestinationIfReady()
        } else if (isTabVisible && isStudentAccount && session != null && isActivityResumed) {
            requestUnlock()
        }
    }

    LaunchedEffect(friendsRefreshNonce) {
        if (friendsRefreshNonce != lastObservedRefreshNonce) {
            lastObservedRefreshNonce = friendsRefreshNonce
            if (isUnlocked && isStudentAccount) {
                loadFriends(showSpinner = false)
            }
        }
    }

    LaunchedEffect(activeDestination) {
        if (lastObservedDestination != activeDestination) {
            lastObservedDestination = activeDestination
            if (
                activeDestination == null &&
                isUnlocked &&
                isStudentAccount &&
                (!hasLoadedOnce || needsRefreshOnReturn || !isRealtimeConnected)
            ) {
                needsRefreshOnReturn = false
                loadFriends(showSpinner = friends.isEmpty() && !hasLoadedOnce)
            }
        }
    }

    LaunchedEffect(realtimeReconnectNonce) {
        if (realtimeReconnectNonce != lastObservedReconnectNonce) {
            lastObservedReconnectNonce = realtimeReconnectNonce
            if (isUnlocked && isStudentAccount) {
                if (activeDestination == null) {
                    if (hasLoadedOnce) {
                        needsRefreshOnReturn = false
                        loadFriends(showSpinner = false, isBackgroundPoll = true)
                    }
                } else {
                    needsRefreshOnReturn = true
                }
            }
        }
    }

    LaunchedEffect(
        session?.userId,
        isUnlocked,
        isTabVisible,
        isActivityResumed,
        isStudentAccount,
        activeDestination,
        isRealtimeConnected,
    ) {
        if (
            !isUnlocked ||
            !isTabVisible ||
            !isActivityResumed ||
            !isStudentAccount ||
            activeDestination != null ||
            isRealtimeConnected ||
            session?.userId == null
        ) {
            return@LaunchedEffect
        }
        var consecutiveErrors = 0
        while (isActive) {
            val baseSeconds = if (consecutiveErrors == 0) {
                10.0
            } else {
                minOf(60.0, 10.0 * (1 shl minOf(consecutiveErrors, 3)).toDouble())
            }
            val jitter = 0.85 + Random.Default.nextDouble() * 0.30
            delay((baseSeconds * jitter * 1_000.0).toLong())
            if (
                !isActive ||
                !appState.isPasscodeUnlocked.value ||
                !currentIsTabVisible ||
                !isActivityResumed ||
                !isStudentAccount ||
                activeDestination != null ||
                appState.friendRealtime.isConnected.value
            ) {
                break
            }
            if (isLoadingFriends) {
                continue
            }
            val succeeded = loadFriends(showSpinner = false, isBackgroundPoll = true)
            consecutiveErrors = if (succeeded) 0 else minOf(consecutiveErrors + 1, 4)
        }
    }

    LaunchedEffect(acceptedToast?.id) {
        val currentToast = acceptedToast ?: return@LaunchedEffect
        delay(ACCEPTED_TOAST_DURATION_MS)
        if (acceptedToast?.id == currentToast.id) {
            acceptedToast = null
        }
    }

    DisposableEffect(lifecycleOwner, biometrics) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                canUseBiometrics = biometrics.canAuthenticate()
                refreshFriendRelativeTimes()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            acceptedToast = null
            inlineSearchState.cancelLookup()
            inlineSearchState.cancelMutation()
            currentOnActiveDestinationChanged(false)
        }
    }

    if (!isInspectionMode) {
        DisposableEffect(context) {
            val receiver = object : BroadcastReceiver() {
                override fun onReceive(receiverContext: Context?, intent: Intent?) {
                    refreshFriendRelativeTimes()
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

    val currentDestination = if (isStudentAccount && isUnlocked) activeDestination else null
    LaunchedEffect(currentDestination != null) {
        currentOnActiveDestinationChanged(currentDestination != null)
    }
    if (currentDestination != null) {
        when (currentDestination) {
            FriendDestination.Companion -> {
                BackHandler(enabled = isTabVisible) {
                    activeDestination = null
                }
                CompanionScreen(
                    appState = appState,
                    sessionState = companionSession,
                    isTabVisible = isTabVisible,
                    pendingWho5Handoff = pendingWho5Handoff,
                    onConsumeWho5Handoff = currentOnConsumeWho5Handoff,
                    onBack = { activeDestination = null },
                    onTriggerRedReport = currentOnTriggerRedReport,
                    onOpenReport = currentOnOpenReport,
                    onOpenCases = currentOnOpenCases,
                    modifier = modifier,
                )
            }

            is FriendDestination.Friend -> {
                val targetFriendshipId = currentDestination.friendshipId
                val stableFriendDraftStore = remember(friendChatDrafts) {
                    StableFriendDraftStore(friendChatDrafts)
                }
                key(targetFriendshipId) {
                    FriendChatScreenContent(
                        friendshipId = targetFriendshipId,
                        initialEntry = friends.firstOrNull { item ->
                            item.friendshipId == targetFriendshipId
                        },
                        appState = appState,
                        notifications = notifications,
                        draftStore = stableFriendDraftStore,
                        isTabVisible = isTabVisible && isUnlocked,
                        onBack = { activeDestination = null },
                        onFriendUpdated = { updated -> upsertFriend(updated) },
                        onFriendshipRemoved = { removedId ->
                            if (appState.isPasscodeUnlocked.value) {
                                friendChatDrafts.remove(removedId)
                                removeFriend(removedId)
                                actionFeedback = "Đã hủy kết bạn."
                            }
                        },
                        modifier = modifier,
                    )
                }
            }
        }
        return
    }

    val compactTitleThresholdPx = remember(density) { with(density) { 44.dp.roundToPx() } }
    val showCompactTopBarTitle by remember(
        listState,
        isUnlocked,
        isStudentAccount,
        compactTitleThresholdPx,
    ) {
        derivedStateOf {
            isUnlocked && isStudentAccount && (
                listState.firstVisibleItemIndex > 0 ||
                    listState.firstVisibleItemScrollOffset > compactTitleThresholdPx
                )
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
                    AnimatedVisibility(
                        visible = showCompactTopBarTitle,
                        enter = if (reduceMotion) EnterTransition.None else fadeIn(AppMotion.feedbackTween()),
                        exit = if (reduceMotion) ExitTransition.None else fadeOut(AppMotion.feedbackTween()),
                    ) {
                        Text(
                            text = "Bạn bè",
                            style = typography.action,
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.semantics { hideFromAccessibility() },
                        )
                    }
                },
                navigationIcon = {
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
                },
                actions = {
                    if (isStudentAccount && isUnlocked) {
                        IconButton(
                            onClick = { lockFriends(resetAutoPrompt = false) },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = "Khóa mục Bạn bè",
                                tint = colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }

                        IconButton(
                            onClick = {
                                dismissKeyboard()
                                currentOnOpenProfile()
                            },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.Person,
                                contentDescription = "Hồ sơ của bạn",
                                tint = colors.textPrimary,
                            )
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
                .padding(innerPadding)
                .imePadding(),
        ) {
            if (session != null && !isStudentAccount) {
                FriendsNonStudentNotice(role = session?.role.orEmpty())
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
                    label = "friendsLockState",
                ) { unlocked ->
                    if (!unlocked) {
                        FriendsLockedContent(
                            hasSharedPasscode = hasSharedPasscode,
                            canUseBiometrics = canUseBiometrics,
                            biometricLabel = biometrics.label(),
                            isAuthenticatingBiometrics = isAuthenticatingBiometrics,
                            hasResumableDestination = resumeDestinationAfterUnlock != null,
                            biometricError = biometricUnlockError,
                            onDismissBiometricError = { biometricUnlockError = null },
                            onOpenPasscode = {
                                biometricUnlockError = null
                                showsPasscodeSheet = true
                            },
                            onUnlockBiometrics = {
                                coroutineScope.launch { unlockWithBiometrics() }
                            },
                        )
                    } else {
                        Box(
                            modifier = Modifier
                                .fillMaxSize()
                                .pullToRefresh(
                                    isRefreshing = isRefreshingFriends,
                                    state = pullToRefreshState,
                                    enabled = isUnlocked && isStudentAccount,
                                    onRefresh = {
                                        if (isUnlocked && isStudentAccount && !isRefreshingFriends) {
                                            actionFeedback = null
                                            actionError = null
                                            coroutineScope.launch {
                                                loadFriends(showSpinner = false, isUserRefresh = true)
                                            }
                                        }
                                    },
                                ),
                        ) {
                            val unlockedListData = remember(
                                friends,
                                incomingRequests,
                                outgoingRequests,
                                acceptedFriends,
                                relativeTimeByFriendshipId,
                                mutatingFriendshipIds,
                            ) {
                                FriendsUnlockedListData(
                                    friends = friends,
                                    incomingRequests = incomingRequests,
                                    outgoingRequests = outgoingRequests,
                                    acceptedFriends = acceptedFriends,
                                    relativeTimeByFriendshipId = relativeTimeByFriendshipId,
                                    mutatingFriendshipIds = mutatingFriendshipIds,
                                )
                            }
                            FriendsUnlockedList(
                                listState = listState,
                                inlineSearchState = inlineSearchState,
                                appState = appState,
                                notifications = notifications,
                                isUnlocked = isUnlocked,
                                isStudentAccount = isStudentAccount,
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                reduceMotion = reduceMotion,
                                searchResetToken = searchResetToken,
                                lastFriendSyncEvent = lastFriendSyncEvent,
                                companionNickname = companionNickname,
                                listData = unlockedListData,
                                isLoadingFriends = isLoadingFriends,
                                loadError = loadError,
                                actionFeedback = actionFeedback,
                                actionError = actionError,
                                onDismissKeyboard = ::dismissKeyboard,
                                onActionFeedbackChange = { message -> actionFeedback = message },
                                onDismissActionError = { actionError = null },
                                onRetryLoad = {
                                    coroutineScope.launch { loadFriends(showSpinner = true) }
                                },
                                onUpsertFriend = ::upsertFriend,
                                onRemoveFriendLocal = ::removeFriend,
                                onAcceptIncoming = { request ->
                                    coroutineScope.launch { acceptIncomingRequest(request) }
                                },
                                onRequestRemoveIncoming = { request ->
                                    pendingRemoveRequest = PendingRemoveRequest(
                                        entry = request,
                                        isIncoming = true,
                                    )
                                },
                                onRequestCancelOutgoing = { request ->
                                    pendingRemoveRequest = PendingRemoveRequest(
                                        entry = request,
                                        isIncoming = false,
                                    )
                                },
                                onOpenCompanion = {
                                    openDestination(FriendDestination.Companion)
                                },
                                onOpenChat = { friendshipId ->
                                    openDestination(FriendDestination.Friend(friendshipId))
                                },
                                onHighFiveImpact = { impactOffset ->
                                    confettiOrigin = impactOffset
                                    confettiTrigger += 1
                                },
                                onConsumeRealtimeEvents = ::consumeRealtimeFriendEvents,
                            )

                            PullToRefreshDefaults.Indicator(
                                state = pullToRefreshState,
                                isRefreshing = isRefreshingFriends,
                                modifier = Modifier.align(Alignment.TopCenter),
                                containerColor = colors.cardBackground,
                                color = colors.accentText,
                            )

                            AnimatedVisibility(
                                visible = acceptedToast != null,
                                enter = if (reduceMotion) {
                                    EnterTransition.None
                                } else {
                                    fadeIn(AppMotion.feedbackTween())
                                },
                                exit = if (reduceMotion) {
                                    ExitTransition.None
                                } else {
                                    fadeOut(AppMotion.feedbackTween())
                                },
                                modifier = Modifier.align(Alignment.BottomCenter),
                            ) {
                                val currentToast = acceptedToast
                                if (currentToast != null) {
                                    key(currentToast.id) {
                                        FriendshipAcceptedToastCard(
                                            message = currentToast.message,
                                            isAccessibilityFontScale = isAccessibilityFontScale,
                                            onHighFiveImpact = { impactOffset ->
                                                confettiOrigin = impactOffset
                                                confettiTrigger += 1
                                            },
                                        )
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
            }
        }
    }

    if (showsPasscodeSheet) {
        PasscodeSheet(
            mode = if (hasSharedPasscode) PasscodeSheetMode.UNLOCK else PasscodeSheetMode.SETUP,
            appState = appState,
            vault = vault,
            biometrics = biometrics,
            reason = "Nhập mã khóa 4 chữ số để mở AI đồng hành và khung chat bạn bè.",
            biometricReason = "Mở khóa mục Bạn bè, AI đồng hành và tin nhắn riêng tư.",
            onDismiss = { showsPasscodeSheet = false },
            onUnlocked = {
                showsPasscodeSheet = false
                appState.unlockPasscodeSession()
            },
        )
    }

    val pendingRemove = pendingRemoveRequest
    if (isUnlocked && isStudentAccount && pendingRemove != null) {
        FriendRequestRemoveConfirmDialog(
            title = if (pendingRemove.isIncoming) {
                "Từ chối lời mời của ${pendingRemove.entry.displayName}?"
            } else {
                "Hủy lời mời đã gửi cho ${pendingRemove.entry.displayName}?"
            },
            message = if (pendingRemove.isIncoming) {
                "Bạn sẽ cần mã kết bạn của người này nếu muốn kết bạn lại sau."
            } else {
                "Người nhận sẽ không còn thấy lời mời này và bạn sẽ cần mã kết bạn để gửi lại."
            },
            confirmLabel = if (pendingRemove.isIncoming) "Từ chối lời mời" else "Hủy lời mời",
            onConfirm = {
                pendingRemoveRequest = null
                val feedback = if (pendingRemove.isIncoming) {
                    "Đã từ chối lời mời kết bạn."
                } else {
                    "Đã hủy lời mời kết bạn."
                }
                coroutineScope.launch {
                    removeFriendship(entry = pendingRemove.entry, feedback = feedback)
                }
            },
            onDismiss = { pendingRemoveRequest = null },
        )
    }
}

@Composable
private fun FriendsNonStudentNotice(
    role: String,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState()),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = AppLayout.readingMaxWidth)
                .fillMaxWidth()
                .padding(horizontal = AppLayout.pageHorizontal)
                .padding(top = 4.dp, bottom = AppLayout.pageBottom),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Text(
                text = "Bạn bè",
                style = typography.largeTitle,
                color = colors.textPrimary,
                modifier = Modifier.semantics { heading() },
            )
            Column(
                modifier = Modifier.fillMaxWidth(),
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
                    text = "Bạn bè và trò chuyện riêng chỉ dành cho tài khoản học sinh.",
                    style = typography.body,
                    color = colors.textSecondary,
                )
            }
        }
    }
}

@Composable
private fun FriendsLockedContent(
    hasSharedPasscode: Boolean,
    canUseBiometrics: Boolean,
    biometricLabel: String,
    isAuthenticatingBiometrics: Boolean,
    hasResumableDestination: Boolean,
    biometricError: String?,
    onDismissBiometricError: () -> Unit,
    onOpenPasscode: () -> Unit,
    onUnlockBiometrics: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    BoxWithConstraints(
        modifier = modifier.fillMaxSize(),
    ) {
        val viewportMinHeight = maxHeight
        Box(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState()),
            contentAlignment = Alignment.TopCenter,
        ) {
            Column(
                modifier = Modifier
                    .widthIn(max = 460.dp)
                    .fillMaxWidth()
                    .heightIn(min = viewportMinHeight)
                    .padding(horizontal = AppLayout.pageHorizontal, vertical = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(20.dp, Alignment.CenterVertically),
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
                        text = "Bạn bè đang khóa",
                        style = typography.title,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.semantics { heading() },
                    )

                    Text(
                        text = if (hasSharedPasscode) {
                            "Nhập mã khóa 4 chữ số để mở AI đồng hành, danh sách bạn bè và trò chuyện riêng tư."
                        } else {
                            "Tạo mã khóa 4 chữ số dùng chung để bảo vệ AI đồng hành, danh sách bạn bè và tin nhắn riêng tư."
                        },
                        style = typography.detail,
                        color = colors.textSecondary,
                        textAlign = TextAlign.Center,
                    )
                }

                if (hasResumableDestination) {
                    NoticeBanner(
                        message = "Phiên trò chuyện trước đang được giữ tạm. Mở khóa để quay lại ngay.",
                        tint = colors.statusInfo,
                        iconRes = R.drawable.ic_keben_reply,
                    )
                }

                if (!biometricError.isNullOrBlank()) {
                    NoticeBanner(
                        message = biometricError,
                        tint = colors.statusWarning,
                        iconRes = R.drawable.ic_keben_warning,
                        onDismiss = onDismissBiometricError,
                        modifier = Modifier.semantics {
                            liveRegion = LiveRegionMode.Polite
                        },
                    )
                }

                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    ProminentCapsuleButton(
                        text = if (hasSharedPasscode) {
                            "Mở khóa bằng mã 4 chữ số"
                        } else {
                            "Tạo mã khóa 4 chữ số"
                        },
                        onClick = onOpenPasscode,
                        leadingIcon = {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_unlock),
                                contentDescription = null,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )

                    if (hasSharedPasscode && canUseBiometrics) {
                        SecondaryCapsuleButton(
                            text = "Mở nhanh bằng $biometricLabel",
                            onClick = onUnlockBiometrics,
                            enabled = !isAuthenticatingBiometrics,
                            leadingIcon = {
                                if (isAuthenticatingBiometrics) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(16.dp),
                                        color = colors.accentText,
                                        strokeWidth = 2.dp,
                                    )
                                } else {
                                    Icon(
                                        painter = painterResource(id = R.drawable.ic_keben_fingerprint),
                                        contentDescription = null,
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
        }
    }
}

@Immutable
private data class FriendsUnlockedListData(
    val friends: List<FriendEntry>,
    val incomingRequests: List<FriendEntry>,
    val outgoingRequests: List<FriendEntry>,
    val acceptedFriends: List<FriendEntry>,
    val relativeTimeByFriendshipId: Map<String, String>,
    val mutatingFriendshipIds: Set<String>,
)

@Composable
private fun FriendsUnlockedList(
    listState: LazyListState,
    inlineSearchState: FriendsInlineSearchState,
    appState: AppState,
    notifications: MessageNotificationCenter,
    isUnlocked: Boolean,
    isStudentAccount: Boolean,
    isAccessibilityFontScale: Boolean,
    reduceMotion: Boolean,
    searchResetToken: Int,
    lastFriendSyncEvent: FriendSyncEvent?,
    companionNickname: String,
    listData: FriendsUnlockedListData,
    isLoadingFriends: Boolean,
    loadError: String?,
    actionFeedback: String?,
    actionError: String?,
    onDismissKeyboard: () -> Unit,
    onActionFeedbackChange: (String?) -> Unit,
    onDismissActionError: () -> Unit,
    onRetryLoad: () -> Unit,
    onUpsertFriend: (FriendEntry) -> Unit,
    onRemoveFriendLocal: (String) -> Unit,
    onAcceptIncoming: (FriendEntry) -> Unit,
    onRequestRemoveIncoming: (FriendEntry) -> Unit,
    onRequestCancelOutgoing: (FriendEntry) -> Unit,
    onOpenCompanion: () -> Unit,
    onOpenChat: (String) -> Unit,
    onHighFiveImpact: (Offset) -> Unit,
    onConsumeRealtimeEvents: () -> Unit,
) {
    val friends = listData.friends
    val incomingRequests = listData.incomingRequests
    val outgoingRequests = listData.outgoingRequests
    val acceptedFriends = listData.acceptedFriends
    val relativeTimeByFriendshipId = listData.relativeTimeByFriendshipId
    val mutatingFriendshipIds = listData.mutatingFriendshipIds
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val supportsQrScanning = remember(context) {
        DeviceCapabilities.supportsQrScanning(context)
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

    FriendsRealtimeEventSyncEffect(
        friendRealtime = appState.friendRealtime,
        onConsumeRealtimeEvents = onConsumeRealtimeEvents,
    )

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
                start = AppLayout.pageHorizontal,
                top = 4.dp,
                end = AppLayout.pageHorizontal,
                bottom = AppLayout.pageBottom,
            ),
        ) {
            item(
                key = "friends_large_title",
                contentType = "friends_large_title",
            ) {
                Text(
                    text = "Bạn bè",
                    style = typography.largeTitle,
                    color = colors.textPrimary,
                    modifier = Modifier
                        .padding(bottom = 16.dp)
                        .semantics { heading() },
                )
            }

            item(
                key = "friends_inline_search",
                contentType = "friends_inline_search",
            ) {
                FriendsInlineSearchSection(
                    state = inlineSearchState,
                    appState = appState,
                    isUnlocked = isUnlocked,
                    isStudentAccount = isStudentAccount,
                    resetToken = searchResetToken,
                    lastFriendEvent = lastFriendSyncEvent,
                    onActionFeedback = onActionFeedbackChange,
                    onUpsertFriend = onUpsertFriend,
                    onRemoveFriend = onRemoveFriendLocal,
                    onOpenChat = onOpenChat,
                    onHighFiveImpact = onHighFiveImpact,
                    modifier = Modifier.padding(bottom = AppLayout.sectionSpacing),
                )
            }

            if (actionFeedback != null) {
                item(
                    key = "friends_action_feedback",
                    contentType = "friends_notice_banner",
                ) {
                    AnimatedVisibility(
                        visible = true,
                        enter = feedbackEnter,
                        exit = feedbackExit,
                    ) {
                        NoticeBanner(
                            message = actionFeedback,
                            tint = colors.statusPositive,
                            iconRes = R.drawable.ic_keben_check_circle,
                            onDismiss = { onActionFeedbackChange(null) },
                            modifier = Modifier
                                .padding(bottom = 16.dp)
                                .semantics { liveRegion = LiveRegionMode.Polite },
                        )
                    }
                }
            }

            if (actionError != null) {
                item(
                    key = "friends_action_error",
                    contentType = "friends_notice_banner",
                ) {
                    AnimatedVisibility(
                        visible = true,
                        enter = feedbackEnter,
                        exit = feedbackExit,
                    ) {
                        NoticeBanner(
                            message = actionError,
                            tint = colors.statusCritical,
                            iconRes = R.drawable.ic_keben_warning,
                            onDismiss = onDismissActionError,
                            modifier = Modifier
                                .padding(bottom = 16.dp)
                                .semantics { liveRegion = LiveRegionMode.Polite },
                        )
                    }
                }
            }

            if (loadError != null) {
                item(
                    key = "friends_load_error",
                    contentType = "friends_load_error",
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 20.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        NoticeBanner(
                            message = loadError,
                            tint = colors.statusWarning,
                            iconRes = R.drawable.ic_keben_warning,
                        )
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

            if (incomingRequests.isNotEmpty()) {
                item(
                    key = "friends_incoming_header",
                    contentType = "friends_section_header",
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = "Lời mời kết bạn",
                            style = typography.title3,
                            color = colors.textPrimary,
                            modifier = Modifier
                                .weight(1f)
                                .semantics { heading() },
                        )
                        Box(
                            modifier = Modifier
                                .clip(CircleShape)
                                .background(colors.accent.copy(alpha = 0.12f), CircleShape)
                                .padding(horizontal = 9.dp, vertical = 3.dp),
                        ) {
                            Text(
                                text = "${incomingRequests.size}",
                                style = typography.captionBold.copy(fontFeatureSettings = "tnum"),
                                color = colors.accentText,
                            )
                        }
                    }
                }

                itemsIndexed(
                    items = incomingRequests,
                    key = { _, item -> "incoming-${item.friendshipId}" },
                    contentType = { _, _ -> "friends_incoming_row" },
                ) { index, request ->
                    val isBusy = request.friendshipId in mutatingFriendshipIds
                    Column(modifier = Modifier.fillMaxWidth()) {
                        if (index > 0) {
                            HorizontalDivider(color = colors.cardStroke)
                        }
                        IncomingFriendRequestRow(
                            request = request,
                            isBusy = isBusy,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            onAccept = { onAcceptIncoming(request) },
                            onReject = { onRequestRemoveIncoming(request) },
                        )
                    }
                }

                item(
                    key = "friends_incoming_divider",
                    contentType = "friends_section_divider",
                ) {
                    HorizontalDivider(
                        color = colors.cardStroke,
                        modifier = Modifier.padding(top = 10.dp, bottom = AppLayout.sectionSpacing),
                    )
                }
            }

            if (outgoingRequests.isNotEmpty()) {
                item(
                    key = "friends_outgoing_header",
                    contentType = "friends_section_header",
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = "Lời mời đã gửi",
                            style = typography.action,
                            color = colors.textSecondary,
                            modifier = Modifier
                                .weight(1f)
                                .semantics { heading() },
                        )
                        Text(
                            text = "${outgoingRequests.size}",
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                        )
                    }
                }

                itemsIndexed(
                    items = outgoingRequests,
                    key = { _, item -> "outgoing-${item.friendshipId}" },
                    contentType = { _, _ -> "friends_outgoing_row" },
                ) { index, request ->
                    val isBusy = request.friendshipId in mutatingFriendshipIds
                    Column(modifier = Modifier.fillMaxWidth()) {
                        OutgoingFriendRequestRow(
                            request = request,
                            isBusy = isBusy,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            onCancel = { onRequestCancelOutgoing(request) },
                        )
                        if (index < outgoingRequests.lastIndex) {
                            HorizontalDivider(color = colors.cardStroke)
                        }
                    }
                }

                item(
                    key = "friends_outgoing_divider",
                    contentType = "friends_section_divider",
                ) {
                    HorizontalDivider(
                        color = colors.cardStroke,
                        modifier = Modifier.padding(top = 10.dp, bottom = AppLayout.sectionSpacing),
                    )
                }
            }

            item(
                key = "friends_conversations_header",
                contentType = "friends_section_header",
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(bottom = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = "Trò chuyện",
                        style = typography.title3,
                        color = colors.textPrimary,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )
                    if (isLoadingFriends && friends.isNotEmpty()) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(16.dp),
                            color = colors.accentText,
                            strokeWidth = 2.dp,
                        )
                    } else if (acceptedFriends.isNotEmpty()) {
                        Text(
                            text = "${acceptedFriends.size} bạn bè",
                            style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                        )
                    }
                }
            }

            item(
                key = "friends_companion_row",
                contentType = "friends_companion_row",
            ) {
                CompanionConversationRow(
                    nickname = companionNickname,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                    onClick = onOpenCompanion,
                )
            }

            if (isLoadingFriends && friends.isEmpty()) {
                item(
                    key = "friends_list_loading",
                    contentType = "friends_list_loading",
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(start = 62.dp),
                        )
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 24.dp),
                            horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                color = colors.accentText,
                                strokeWidth = 2.dp,
                            )
                            Text(
                                text = "Đang tải danh sách bạn bè…",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }
                    }
                }
            } else if (acceptedFriends.isEmpty() && loadError == null) {
                item(
                    key = "friends_list_empty",
                    contentType = "friends_list_empty",
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        HorizontalDivider(
                            color = colors.cardStroke,
                            modifier = Modifier.padding(start = 62.dp),
                        )
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 28.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            ShieldPose(pose = ShieldPoseKind.WAVE)
                            Text(
                                text = "Chưa có bạn bè khác",
                                style = typography.detailSemibold,
                                color = colors.textSecondary,
                            )
                            Text(
                                text = if (supportsQrScanning) {
                                    "Nhập mã kết bạn hoặc chạm biểu tượng QR ở trên để kết bạn."
                                } else {
                                    "Nhập mã kết bạn ở trên để kết bạn."
                                },
                                style = typography.caption,
                                color = colors.textSecondary,
                                textAlign = TextAlign.Center,
                            )
                        }
                    }
                }
            } else if (acceptedFriends.isNotEmpty()) {
                item(
                    key = "friends_companion_divider",
                    contentType = "friends_divider",
                ) {
                    HorizontalDivider(
                        color = colors.cardStroke,
                        modifier = Modifier.padding(start = 62.dp),
                    )
                }

                itemsIndexed(
                    items = acceptedFriends,
                    key = { _, friend -> friend.friendshipId },
                    contentType = { _, _ -> "friends_conversation_row" },
                ) { index, friend ->
                    Column(modifier = Modifier.fillMaxWidth()) {
                        FriendConversationRow(
                            friend = friend,
                            relativeTime = relativeTimeByFriendshipId[friend.friendshipId].orEmpty(),
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            notifications = notifications,
                            friendRealtime = appState.friendRealtime,
                            onClick = { onOpenChat(friend.friendshipId) },
                        )
                        if (index < acceptedFriends.lastIndex) {
                            HorizontalDivider(
                                color = colors.cardStroke,
                                modifier = Modifier.padding(start = 62.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FriendsRealtimeEventSyncEffect(
    friendRealtime: FriendRealtimeHub,
    onConsumeRealtimeEvents: () -> Unit,
) {
    val currentOnConsumeRealtimeEvents by rememberUpdatedState(onConsumeRealtimeEvents)
    val realtimeEventSequence by friendRealtime.eventSequence.collectAsStateWithLifecycle()

    LaunchedEffect(realtimeEventSequence) {
        currentOnConsumeRealtimeEvents()
    }
}

@Composable
private fun FriendsInlineSearchSection(
    state: FriendsInlineSearchState,
    appState: AppState,
    isUnlocked: Boolean,
    isStudentAccount: Boolean,
    resetToken: Int,
    lastFriendEvent: FriendSyncEvent?,
    onActionFeedback: (String?) -> Unit,
    onUpsertFriend: (FriendEntry) -> Unit,
    onRemoveFriend: (String) -> Unit,
    onOpenChat: (String) -> Unit,
    onHighFiveImpact: (Offset) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val reduceMotion = LocalReduceMotion.current
    val isAccessibilityFontScale = LocalDensity.current.fontScale >= FRIEND_ACCESSIBILITY_FONT_SCALE
    val supportsQrScanning = remember(context) {
        DeviceCapabilities.supportsQrScanning(context)
    }

    val currentOnActionFeedback by rememberUpdatedState(onActionFeedback)
    val currentOnUpsertFriend by rememberUpdatedState(onUpsertFriend)
    val currentOnRemoveFriend by rememberUpdatedState(onRemoveFriend)
    val currentOnOpenChat by rememberUpdatedState(onOpenChat)

    var lastObservedResetToken by remember { mutableIntStateOf(resetToken) }

    val canLookupInline = !state.isLookingUp && !state.isMutatingLookup && state.searchQuery.trim().isNotEmpty()

    fun dismissKeyboard() {
        focusManager.clearFocus()
        keyboardController?.hide()
    }

    fun startInlineLookup(rawInput: String) {
        if (!isUnlocked || !isStudentAccount) {
            return
        }
        val expectedUserId = appState.currentSession?.userId ?: return
        state.lookupJob?.cancel()
        state.lookupGeneration += 1
        val activeGeneration = state.lookupGeneration
        state.lookupJob = appState.launchSessionTask(kotlinx.coroutines.Dispatchers.Main.immediate) {
            state.newFriendshipId = null
            state.lookupError = null
            currentOnActionFeedback(null)

            val parsedCode = FriendCodeParser.parse(rawInput)
            if (parsedCode == null) {
                state.isLookingUp = false
                state.lookupResult = null
                state.lookupError = "Mã kết bạn chưa đúng định dạng. Hãy kiểm tra lại."
                return@launchSessionTask
            }

            state.searchQuery = parsedCode
            state.isLookingUp = true
            try {
                val result = appState.authorized { auth ->
                    appState.api.lookupFriend(code = parsedCode, auth = auth)
                }
                if (
                    activeGeneration != state.lookupGeneration ||
                    !appState.isPasscodeUnlocked.value ||
                    appState.currentSession?.userId != expectedUserId
                ) {
                    return@launchSessionTask
                }
                state.lookupResult = result
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Throwable) {
                if (
                    activeGeneration != state.lookupGeneration ||
                    !appState.isPasscodeUnlocked.value ||
                    appState.currentSession?.userId != expectedUserId
                ) {
                    return@launchSessionTask
                }
                state.lookupResult = null
                state.lookupError = resolveFriendErrorMessage(error, appState)
            } finally {
                if (activeGeneration == state.lookupGeneration) {
                    state.isLookingUp = false
                    state.lookupJob = null
                }
            }
        }
    }

    fun startInlineMutation(operation: suspend (Int) -> Unit) {
        if (!isUnlocked || state.isMutatingLookup) {
            return
        }
        state.mutationJob?.cancel()
        state.mutationGeneration += 1
        val currentMutationGeneration = state.mutationGeneration
        state.isMutatingLookup = true
        state.mutationJob = appState.launchSessionTask(kotlinx.coroutines.Dispatchers.Main.immediate) {
            try {
                operation(currentMutationGeneration)
            } finally {
                if (state.mutationGeneration == currentMutationGeneration) {
                    state.isMutatingLookup = false
                    state.mutationJob = null
                }
            }
        }
    }

    suspend fun reconcileInlineConflict(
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
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                generation != state.lookupGeneration ||
                state.lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            state.lookupResult = refreshed
            state.lookupError = null
            currentOnActionFeedback(
                when (refreshed.relation) {
                    RELATION_FRIENDS -> "Hai bạn đã là bạn bè rồi."
                    RELATION_OUTGOING_PENDING -> "Lời mời kết bạn đang chờ phản hồi."
                    RELATION_INCOMING_PENDING -> "Người này đã gửi lời mời kết bạn cho bạn."
                    else -> null
                },
            )
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            if (
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                generation != state.lookupGeneration ||
                state.lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            state.lookupError = resolveFriendErrorMessage(fallbackError, appState)
        }
    }

    suspend fun sendLookupRequest(
        target: FriendLookupResult,
        currentMutationGeneration: Int,
    ) {
        val expectedUserId = appState.currentSession?.userId ?: return
        if (state.mutationGeneration != currentMutationGeneration || !appState.isPasscodeUnlocked.value) {
            return
        }
        val generation = state.lookupGeneration
        state.lookupError = null
        currentOnActionFeedback(null)

        try {
            val entry = appState.authorized { auth ->
                appState.api.sendFriendRequest(friendCode = target.friendCode, auth = auth)
            }
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            currentOnUpsertFriend(entry)
            if (generation != state.lookupGeneration || state.lookupResult?.friendCode != target.friendCode) {
                return
            }
            val nextRelation = if (entry.status == STATUS_ACCEPTED) {
                RELATION_FRIENDS
            } else {
                RELATION_OUTGOING_PENDING
            }
            state.newFriendshipId = if (entry.status == STATUS_ACCEPTED) entry.friendshipId else null
            state.lookupResult = FriendLookupResult(
                friendCode = target.friendCode,
                displayName = target.displayName,
                relation = nextRelation,
                friendshipId = entry.friendshipId,
            )
            AppHaptics.success(view)
            currentOnActionFeedback(
                if (entry.status == STATUS_ACCEPTED) {
                    "Hai bạn đã trở thành bạn bè!"
                } else {
                    "Đã gửi lời mời kết bạn."
                },
            )
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                generation != state.lookupGeneration ||
                state.lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            if (isFriendshipStateConflict(error)) {
                reconcileInlineConflict(
                    target = target,
                    fallbackError = error,
                    expectedUserId = expectedUserId,
                    generation = generation,
                )
                return
            }
            AppHaptics.error(view)
            state.lookupError = resolveFriendErrorMessage(error, appState)
        }
    }

    suspend fun acceptLookupRequest(
        target: FriendLookupResult,
        currentMutationGeneration: Int,
    ) {
        val friendshipId = target.friendshipId ?: return
        val expectedUserId = appState.currentSession?.userId ?: return
        if (state.mutationGeneration != currentMutationGeneration || !appState.isPasscodeUnlocked.value) {
            return
        }
        val generation = state.lookupGeneration
        state.lookupError = null
        currentOnActionFeedback(null)

        try {
            val entry = appState.authorized { auth ->
                appState.api.acceptFriendRequest(friendshipId = friendshipId, auth = auth)
            }
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            currentOnUpsertFriend(entry)
            if (generation != state.lookupGeneration || state.lookupResult?.friendCode != target.friendCode) {
                return
            }
            state.lookupResult = FriendLookupResult(
                friendCode = target.friendCode,
                displayName = target.displayName,
                relation = RELATION_FRIENDS,
                friendshipId = entry.friendshipId,
            )
            state.newFriendshipId = entry.friendshipId
            AppHaptics.success(view)
            currentOnActionFeedback("Đã chấp nhận lời mời kết bạn.")
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                generation != state.lookupGeneration ||
                state.lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            if (isFriendshipStateConflict(error)) {
                reconcileInlineConflict(
                    target = target,
                    fallbackError = error,
                    expectedUserId = expectedUserId,
                    generation = generation,
                )
                return
            }
            AppHaptics.error(view)
            state.lookupError = resolveFriendErrorMessage(error, appState)
        }
    }

    suspend fun deleteLookupFriendship(
        target: FriendLookupResult,
        currentMutationGeneration: Int,
    ) {
        val friendshipId = target.friendshipId ?: return
        val expectedUserId = appState.currentSession?.userId ?: return
        if (state.mutationGeneration != currentMutationGeneration || !appState.isPasscodeUnlocked.value) {
            return
        }
        val generation = state.lookupGeneration
        state.lookupError = null
        currentOnActionFeedback(null)

        try {
            appState.authorized { auth ->
                appState.api.deleteFriendship(friendshipId = friendshipId, auth = auth)
            }
            if (!appState.isPasscodeUnlocked.value || appState.currentSession?.userId != expectedUserId) {
                return
            }
            currentOnRemoveFriend(friendshipId)
            if (generation != state.lookupGeneration || state.lookupResult?.friendCode != target.friendCode) {
                return
            }
            state.lookupResult = FriendLookupResult(
                friendCode = target.friendCode,
                displayName = target.displayName,
                relation = RELATION_NONE,
                friendshipId = null,
            )
            AppHaptics.success(view)
            currentOnActionFeedback(
                if (target.relation == RELATION_INCOMING_PENDING) {
                    "Đã từ chối lời mời kết bạn."
                } else {
                    "Đã hủy lời mời kết bạn."
                },
            )
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            if (
                !appState.isPasscodeUnlocked.value ||
                appState.currentSession?.userId != expectedUserId ||
                generation != state.lookupGeneration ||
                state.lookupResult?.friendCode != target.friendCode
            ) {
                return
            }
            AppHaptics.error(view)
            state.lookupError = resolveFriendErrorMessage(error, appState)
        }
    }

    LaunchedEffect(resetToken) {
        if (resetToken != lastObservedResetToken) {
            lastObservedResetToken = resetToken
            dismissKeyboard()
            state.reset()
        }
    }

    LaunchedEffect(lastFriendEvent) {
        val event = lastFriendEvent ?: return@LaunchedEffect
        val currentLookup = state.lookupResult ?: return@LaunchedEffect
        when (val kind = event.kind) {
            is FriendSyncEventKind.Upserted -> {
                val entry = kind.entry
                val matches = currentLookup.friendshipId == entry.friendshipId ||
                    currentLookup.friendCode.equals(entry.friendCode, ignoreCase = true)
                if (!matches) {
                    return@LaunchedEffect
                }
                val nextRelation = when {
                    entry.status == STATUS_ACCEPTED -> RELATION_FRIENDS
                    entry.direction == DIRECTION_INCOMING -> RELATION_INCOMING_PENDING
                    else -> RELATION_OUTGOING_PENDING
                }
                val nextLookup = FriendLookupResult(
                    friendCode = currentLookup.friendCode,
                    displayName = currentLookup.displayName,
                    relation = nextRelation,
                    friendshipId = entry.friendshipId,
                )
                if (state.lookupResult != nextLookup) {
                    state.lookupResult = nextLookup
                }
            }

            is FriendSyncEventKind.Removed -> {
                if (currentLookup.friendshipId != kind.friendshipId) {
                    return@LaunchedEffect
                }
                state.newFriendshipId = null
                val nextLookup = FriendLookupResult(
                    friendCode = currentLookup.friendCode,
                    displayName = currentLookup.displayName,
                    relation = RELATION_NONE,
                    friendshipId = null,
                )
                if (state.lookupResult != nextLookup) {
                    state.lookupResult = nextLookup
                }
            }
        }
    }

    val cardEnter = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(AppMotion.feedbackTween()) + expandVertically(AppMotion.gentleSpring())
    }
    val cardExit = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(AppMotion.feedbackTween()) + shrinkVertically(AppMotion.gentleSpring())
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                FriendCodeSearchInputRow(
                    query = state.searchQuery,
                    onQueryChange = { next ->
                        state.searchQuery = next
                        if (state.lookupError != null) {
                            state.lookupError = null
                        }
                    },
                    onClear = {
                        state.cancelLookup()
                        state.searchQuery = ""
                        state.lookupResult = null
                        state.lookupError = null
                    },
                    onSubmit = {
                        if (canLookupInline) {
                            dismissKeyboard()
                            startInlineLookup(state.searchQuery)
                        }
                    },
                    canLookup = canLookupInline,
                    isLookingUp = state.isLookingUp,
                    showsInlineSubmit = false,
                    showsQrAction = supportsQrScanning,
                    isQrEnabled = supportsQrScanning && !state.isLookingUp && !state.isMutatingLookup,
                    onOpenQrScanner = {
                        dismissKeyboard()
                        state.showsQrScanner = true
                    },
                    accessibilityFieldLabel = "Tìm bằng mã kết bạn",
                    enabled = !state.isMutatingLookup,
                )
                FriendSearchSubmitPill(
                    canLookup = canLookupInline,
                    isLookingUp = state.isLookingUp,
                    fullWidth = true,
                    onClick = {
                        dismissKeyboard()
                        startInlineLookup(state.searchQuery)
                    },
                )
            }
        } else {
            FriendCodeSearchInputRow(
                query = state.searchQuery,
                onQueryChange = { next ->
                    state.searchQuery = next
                    if (state.lookupError != null) {
                        state.lookupError = null
                    }
                },
                onClear = {
                    state.cancelLookup()
                    state.searchQuery = ""
                    state.lookupResult = null
                    state.lookupError = null
                },
                onSubmit = {
                    if (canLookupInline) {
                        dismissKeyboard()
                        startInlineLookup(state.searchQuery)
                    }
                },
                canLookup = canLookupInline,
                isLookingUp = state.isLookingUp,
                showsInlineSubmit = true,
                showsQrAction = supportsQrScanning,
                isQrEnabled = supportsQrScanning && !state.isLookingUp && !state.isMutatingLookup,
                onOpenQrScanner = {
                    dismissKeyboard()
                    state.showsQrScanner = true
                },
                accessibilityFieldLabel = "Tìm bằng mã kết bạn",
                enabled = !state.isMutatingLookup,
            )
        }

        val currentLookupError = state.lookupError
        if (currentLookupError != null) {
            NoticeBanner(
                message = currentLookupError,
                tint = colors.statusCritical,
                iconRes = R.drawable.ic_keben_warning,
                onDismiss = { state.lookupError = null },
                modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
        }

        AnimatedVisibility(
            visible = state.lookupResult != null,
            enter = cardEnter,
            exit = cardExit,
        ) {
            val activeLookup = state.lookupResult
            if (activeLookup != null) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    FriendLookupResultCard(
                        result = activeLookup,
                        isBusy = state.isMutatingLookup,
                        newFriendshipId = state.newFriendshipId,
                        showsCard = false,
                        onDismiss = {
                            state.lookupGeneration += 1
                            state.lookupResult = null
                            state.lookupError = null
                        },
                        onSendRequest = {
                            startInlineMutation { currentMutationGeneration ->
                                sendLookupRequest(
                                    target = activeLookup,
                                    currentMutationGeneration = currentMutationGeneration,
                                )
                            }
                        },
                        onAcceptRequest = {
                            startInlineMutation { currentMutationGeneration ->
                                acceptLookupRequest(
                                    target = activeLookup,
                                    currentMutationGeneration = currentMutationGeneration,
                                )
                            }
                        },
                        onDeleteFriendship = {
                            state.pendingDeleteLookup = activeLookup
                        },
                        onOpenChat = { friendshipId ->
                            state.lookupGeneration += 1
                            state.lookupResult = null
                            currentOnOpenChat(friendshipId)
                        },
                        onHighFiveImpact = onHighFiveImpact,
                    )
                    HorizontalDivider(color = colors.cardStroke)
                }
            }
        }
    }

    if (state.showsQrScanner && supportsQrScanning) {
        QrScannerSheet(
            onScannedCode = { scannedCode ->
                state.showsQrScanner = false
                state.searchQuery = scannedCode
                startInlineLookup(scannedCode)
            },
            onDismiss = { state.showsQrScanner = false },
        )
    }

    val deleteTarget = state.pendingDeleteLookup
    if (deleteTarget != null) {
        val isIncoming = deleteTarget.relation == RELATION_INCOMING_PENDING
        FriendRequestRemoveConfirmDialog(
            title = if (isIncoming) {
                "Từ chối lời mời của ${deleteTarget.displayName}?"
            } else {
                "Hủy lời mời đã gửi cho ${deleteTarget.displayName}?"
            },
            message = if (isIncoming) {
                "Nếu từ chối, hai bạn sẽ cần nhập lại mã kết bạn để gửi lời mời mới."
            } else {
                "Lời mời đang chờ sẽ bị thu hồi."
            },
            confirmLabel = if (isIncoming) "Từ chối lời mời" else "Hủy lời mời",
            onConfirm = {
                state.pendingDeleteLookup = null
                startInlineMutation { currentMutationGeneration ->
                    deleteLookupFriendship(
                        target = deleteTarget,
                        currentMutationGeneration = currentMutationGeneration,
                    )
                }
            },
            onDismiss = { state.pendingDeleteLookup = null },
        )
    }
}

@Composable
private fun IncomingFriendRequestRow(
    request: FriendEntry,
    isBusy: Boolean,
    isAccessibilityFontScale: Boolean,
    onAccept: () -> Unit,
    onReject: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            FriendAvatarBadge(displayName = request.displayName, size = 42.dp)
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = request.displayName,
                    style = typography.bodySemibold,
                    color = colors.textPrimary,
                )
                Text(
                    text = request.friendCode,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }
        }

        if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ProminentCapsuleButton(
                    text = "Chấp nhận",
                    onClick = onAccept,
                    enabled = !isBusy,
                    loading = isBusy,
                    modifier = Modifier.fillMaxWidth(),
                )
                SecondaryCapsuleButton(
                    text = "Từ chối",
                    onClick = onReject,
                    enabled = !isBusy,
                    tint = colors.statusCritical,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ProminentCapsuleButton(
                    text = "Chấp nhận",
                    onClick = onAccept,
                    enabled = !isBusy,
                    loading = isBusy,
                    modifier = Modifier.weight(1f),
                )
                SecondaryCapsuleButton(
                    text = "Từ chối",
                    onClick = onReject,
                    enabled = !isBusy,
                    tint = colors.statusCritical,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun OutgoingFriendRequestRow(
    request: FriendEntry,
    isBusy: Boolean,
    isAccessibilityFontScale: Boolean,
    onCancel: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    if (isAccessibilityFontScale) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                FriendAvatarBadge(displayName = request.displayName, size = 40.dp)
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = request.displayName,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = "Đang chờ phản hồi · ${request.friendCode}",
                        style = typography.caption.copy(fontFeatureSettings = "tnum"),
                        color = colors.textSecondary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            SecondaryCapsuleButton(
                text = "Hủy",
                onClick = onCancel,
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
                modifier = Modifier.fillMaxWidth(),
            )
        }
    } else {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            FriendAvatarBadge(displayName = request.displayName, size = 40.dp)
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = request.displayName,
                    style = typography.bodySemibold,
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = "Đang chờ phản hồi · ${request.friendCode}",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            SecondaryCapsuleButton(
                text = "Hủy",
                onClick = onCancel,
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
            )
        }
    }
}

@Composable
private fun CompanionConversationRow(
    nickname: String,
    isAccessibilityFontScale: Boolean,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) 0.985f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "companionRowScale",
    )

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 68.dp)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clip(RoundedCornerShape(12.dp))
            .clickable(
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            )
            .padding(vertical = 14.dp)
            .semantics(mergeDescendants = true) {
                contentDescription = "$nickname, AI đồng hành"
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        CompanionAvatar(
            size = 48.dp,
            showsOnlineDot = true,
            dotBorderColor = colors.canvasBackground,
        )

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (isAccessibilityFontScale) {
                Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Text(
                        text = nickname,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    CompanionAiBadge()
                }
            } else {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = nickname,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    CompanionAiBadge()
                }
            }

            Text(
                text = "AI đồng hành · Tự xóa khi hết phiên",
                style = typography.detail,
                color = colors.textSecondary,
                maxLines = if (isAccessibilityFontScale) 2 else 1,
                overflow = TextOverflow.Ellipsis,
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
private fun CompanionAiBadge() {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(colors.accent.copy(alpha = 0.12f), CircleShape)
            .padding(horizontal = 8.dp, vertical = 2.dp),
    ) {
        Text(
            text = "AI",
            style = typography.captionBold,
            color = colors.accentText,
            maxLines = 1,
        )
    }
}

@Composable
private fun FriendConversationRow(
    friend: FriendEntry,
    relativeTime: String,
    isAccessibilityFontScale: Boolean,
    notifications: MessageNotificationCenter,
    friendRealtime: FriendRealtimeHub,
    onClick: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()
    val scaleState = animateFloatAsState(
        targetValue = if (isPressed && !reduceMotion) 0.985f else 1f,
        animationSpec = AppMotion.motionSpec(AppMotion.snappySpring(), reduceMotion),
        label = "friendRowScale",
    )
    val isUnread by remember(notifications, friend.friendshipId) {
        notifications.isFriendUnreadFlow(friend.friendshipId)
    }.collectAsStateWithLifecycle(initialValue = false)

    val isLastMessageRecalled = friend.lastMessageRecalled == true
    val trimmedPreview = friend.lastMessageBody?.trim().orEmpty()
    val fallbackPreview = when {
        isLastMessageRecalled -> FriendMessage.recalledPlaceholder
        trimmedPreview.isNotEmpty() -> trimmedPreview
        else -> "Nhấn để bắt đầu trò chuyện"
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 62.dp)
            .graphicsLayer {
                val currentScale = scaleState.value
                scaleX = currentScale
                scaleY = currentScale
            }
            .clip(RoundedCornerShape(12.dp))
            .clickable(
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            )
            .padding(vertical = 12.dp)
            .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        FriendAvatarBadge(displayName = friend.displayName, size = 48.dp)

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (isAccessibilityFontScale) {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = friend.displayName,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (relativeTime.isNotEmpty()) {
                        FriendRowTimestamp(
                            relativeTime = relativeTime,
                            isUnread = isUnread,
                        )
                    }
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = friend.displayName,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    if (relativeTime.isNotEmpty()) {
                        FriendRowTimestamp(
                            relativeTime = relativeTime,
                            isUnread = isUnread,
                        )
                    }
                }
            }

            FriendRowSubtitle(
                friendshipId = friend.friendshipId,
                fallbackPreview = fallbackPreview,
                isLastMessageRecalled = isLastMessageRecalled,
                isUnread = isUnread,
                maxLines = if (isAccessibilityFontScale) 2 else 1,
                friendRealtime = friendRealtime,
            )
        }

        FriendRowUnreadDot(isUnread = isUnread)

        Icon(
            painter = painterResource(id = R.drawable.ic_keben_chevron_right),
            contentDescription = null,
            tint = colors.textTertiary,
            modifier = Modifier.size(16.dp),
        )
    }
}

@Composable
private fun FriendRowTimestamp(
    relativeTime: String,
    isUnread: Boolean,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Text(
        text = relativeTime,
        style = if (isUnread) typography.captionSemibold else typography.caption,
        color = if (isUnread) colors.accentText else colors.textSecondary,
        maxLines = 1,
    )
}

@Composable
private fun FriendRowSubtitle(
    friendshipId: String,
    fallbackPreview: String,
    isLastMessageRecalled: Boolean,
    isUnread: Boolean,
    maxLines: Int,
    friendRealtime: FriendRealtimeHub,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val typingFlow = remember(friendRealtime, friendshipId) {
        friendRealtime.isPeerTypingFlow(friendshipId)
    }
    val isPeerTyping by typingFlow.collectAsStateWithLifecycle()
    val text = if (isPeerTyping) "Đang soạn tin…" else fallbackPreview

    val baseStyle = when {
        isPeerTyping -> typography.detailMedium
        isUnread && !isLastMessageRecalled -> typography.detailSemibold
        else -> typography.detail
    }
    val resolvedStyle = if (isLastMessageRecalled && !isPeerTyping) {
        baseStyle.copy(fontStyle = FontStyle.Italic)
    } else {
        baseStyle
    }
    val textColor = when {
        isPeerTyping -> colors.accentText
        isUnread && !isLastMessageRecalled -> colors.textPrimary
        else -> colors.textSecondary
    }
    val accessibilityText = when {
        isPeerTyping -> "đang soạn tin"
        isUnread -> "có tin nhắn mới, $text"
        else -> text
    }

    Text(
        text = text,
        style = resolvedStyle,
        color = textColor,
        maxLines = maxLines,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.clearAndSetSemantics {
            semanticsText = AnnotatedString(accessibilityText)
        },
    )
}

@Composable
private fun FriendRowUnreadDot(
    isUnread: Boolean,
) {
    val colors = KeBenTheme.colors
    if (isUnread) {
        Box(
            modifier = Modifier
                .size(8.dp)
                .clip(CircleShape)
                .background(colors.accent, CircleShape)
                .clearAndSetSemantics { hideFromAccessibility() },
        )
    }
}

@Composable
private fun FriendshipAcceptedToastCard(
    message: String,
    isAccessibilityFontScale: Boolean,
    onHighFiveImpact: (Offset) -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = Modifier
            .padding(horizontal = AppLayout.pageHorizontal)
            .padding(bottom = 16.dp)
            .semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
                contentDescription = message
            },
        shape = RoundedCornerShape(20.dp),
        color = colors.cardBackground,
        contentColor = colors.textPrimary,
        border = BorderStroke(1.dp, colors.cardStroke),
        shadowElevation = 8.dp,
        tonalElevation = 0.dp,
    ) {
        if (isAccessibilityFontScale) {
            Column(
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                ShieldHighFive(
                    size = 64.dp,
                    onImpactPosition = onHighFiveImpact,
                )
                Text(
                    text = message,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                    textAlign = TextAlign.Center,
                )
            }
        } else {
            Row(
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ShieldHighFive(
                    size = 64.dp,
                    onImpactPosition = onHighFiveImpact,
                )
                Text(
                    text = message,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                )
            }
        }
    }
}
