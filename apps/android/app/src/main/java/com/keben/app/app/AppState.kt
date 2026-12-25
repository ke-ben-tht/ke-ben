package com.keben.app.app

import android.os.SystemClock
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.keben.app.BuildConfig
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.models.AuthResponse
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseSseEvent
import com.keben.app.core.models.FriendLookupResult
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendSseEvent
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.models.UserProfile
import com.keben.app.core.networking.APIClient
import com.keben.app.core.networking.ApiError
import com.keben.app.core.networking.CaseStreamUpdate
import com.keben.app.core.networking.FriendStreamUpdate
import com.keben.app.core.security.SessionLoadResult
import com.keben.app.core.security.SessionStore
import java.io.IOException
import java.io.InterruptedIOException
import java.net.SocketTimeoutException
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CompletableJob
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.transformWhile
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlin.coroutines.CoroutineContext
import kotlin.coroutines.EmptyCoroutineContext

data class PendingReportConfirmation(
    val caseId: String,
    val savedOnly: Boolean,
)

@Immutable
sealed class CaseMutationEvent {
    abstract val sequence: Long
    abstract val userId: String?

    @Immutable
    data class Upserted(
        override val sequence: Long,
        override val userId: String?,
        val item: CaseItem,
    ) : CaseMutationEvent()

    @Immutable
    data class Removed(
        override val sequence: Long,
        override val userId: String?,
        val caseId: String,
    ) : CaseMutationEvent()
}

@Stable
class FriendLookupPreflight(
    val code: String,
    val userId: String,
    appState: AppState,
) {
    private val deferred: Deferred<FriendLookupResult> = appState.launchSessionAsync {
        appState.authorized { auth ->
            if (auth.userId != userId) {
                throw CancellationException("Session changed")
            }
            appState.api.lookupFriend(code = code, auth = auth)
        }
    }

    val isActive: Boolean
        get() = deferred.isActive

    val isCancelled: Boolean
        get() = deferred.isCancelled

    val isCompleted: Boolean
        get() = deferred.isCompleted

    suspend fun await(): FriendLookupResult = deferred.await()

    fun cancel() {
        deferred.cancel()
    }
}

data class MessageSyncOutcome(
    val hadAnySuccess: Boolean,
    val reconciledFriends: Boolean,
    val hasMoreChangedFriends: Boolean,
    val failed: Boolean,
) {
    companion object {
        val Skipped = MessageSyncOutcome(
            hadAnySuccess = true,
            reconciledFriends = false,
            hasMoreChangedFriends = false,
            failed = false,
        )
    }
}

interface AppNotificationCoordinator {
    val isEnabled: Boolean
    val isInAppTrackingEnabled: Boolean
        get() = isEnabled
    val hasFriendsBaseline: Boolean
    val hasCasesBaseline: Boolean
        get() = true
    val isSyncInProgress: Boolean
    val requiresFriendsReconcile: Boolean
    val requiresCasesReconcile: Boolean
        get() = false

    fun bindSession(session: AuthSession?)
    fun syncUserPreferences(prefs: UserPreferences)
    fun setPasscodeLocked(locked: Boolean) = Unit
    fun clearForSignOut(userId: String?)
    fun requestFriendsReconcile()
    fun requestCasesReconcile() = Unit
    suspend fun awaitInFlightSync(): MessageSyncOutcome?

    suspend fun handleRealtimeFriendMessage(
        message: FriendMessage,
        friendshipId: String,
        userId: String,
    )

    suspend fun handleRealtimeFriendMessageRecalled(
        friendshipId: String,
        messageId: String?,
        isLatestMessage: Boolean,
        userId: String,
    )

    suspend fun handleRealtimeFriendshipRemoved(
        friendshipId: String,
        userId: String,
    )

    suspend fun handleRealtimeCaseEvent(
        event: CaseSseEvent,
        session: AuthSession,
        api: APIClient,
    )

    suspend fun syncNow(
        api: APIClient,
        session: AuthSession,
        force: Boolean = false,
        skipFriendsFetch: Boolean = false,
        skipCasesFetch: Boolean = false,
        casesProvider: (suspend () -> List<CaseItem>)? = null,
        onAuthError: ((ApiError) -> Unit)? = null,
    ): MessageSyncOutcome
}

object NoOpAppNotificationCoordinator : AppNotificationCoordinator {
    override val isEnabled: Boolean = false
    override val isInAppTrackingEnabled: Boolean = false
    override val hasFriendsBaseline: Boolean = true
    override val hasCasesBaseline: Boolean = true
    override val isSyncInProgress: Boolean = false
    override val requiresFriendsReconcile: Boolean = false
    override val requiresCasesReconcile: Boolean = false

    override fun bindSession(session: AuthSession?) = Unit

    override fun syncUserPreferences(prefs: UserPreferences) = Unit

    override fun clearForSignOut(userId: String?) = Unit

    override fun requestFriendsReconcile() = Unit

    override fun requestCasesReconcile() = Unit

    override suspend fun awaitInFlightSync(): MessageSyncOutcome? = null

    override suspend fun handleRealtimeFriendMessage(
        message: FriendMessage,
        friendshipId: String,
        userId: String,
    ) = Unit

    override suspend fun handleRealtimeFriendMessageRecalled(
        friendshipId: String,
        messageId: String?,
        isLatestMessage: Boolean,
        userId: String,
    ) = Unit

    override suspend fun handleRealtimeFriendshipRemoved(
        friendshipId: String,
        userId: String,
    ) = Unit

    override suspend fun handleRealtimeCaseEvent(
        event: CaseSseEvent,
        session: AuthSession,
        api: APIClient,
    ) = Unit

    override suspend fun syncNow(
        api: APIClient,
        session: AuthSession,
        force: Boolean,
        skipFriendsFetch: Boolean,
        skipCasesFetch: Boolean,
        casesProvider: (suspend () -> List<CaseItem>)?,
        onAuthError: ((ApiError) -> Unit)?,
    ): MessageSyncOutcome = MessageSyncOutcome.Skipped
}

@Stable
class AppState internal constructor(
    private val sessionStore: SessionStore,
    private val apiProvider: () -> APIClient,
    val notifications: AppNotificationCoordinator = NoOpAppNotificationCoordinator,
    val friendRealtime: FriendRealtimeHub = FriendRealtimeHub(),
    private val appearanceDataStore: DataStore<Preferences>? = null,
    initialAppearance: AppAppearance = AppAppearance.SYSTEM,
    private val clearDailyReminderAction: () -> Unit = {},
    private val clearStaffRestorativeProgressAction: (String?) -> Unit = {},
    private val defaultHost: String = APIClient.defaultHost,
    private val legacyHost: String? = APIClient.legacyHost,
    private val allowLegacyHostMigration: Boolean =
        !BuildConfig.DEBUG || defaultHost.startsWith("https://"),
    private val monotonicClockMillis: () -> Long = ::defaultMonotonicClockMillis,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    defaultDispatcher: CoroutineDispatcher = Dispatchers.Default,
    externalScope: CoroutineScope? = null,
    loadInitialSessionAsync: Boolean = false,
) {
    constructor(
        sessionStore: SessionStore,
        api: APIClient = APIClient.shared,
        notifications: AppNotificationCoordinator = NoOpAppNotificationCoordinator,
        friendRealtime: FriendRealtimeHub = FriendRealtimeHub(),
        appearanceDataStore: DataStore<Preferences>? = null,
        initialAppearance: AppAppearance = AppAppearance.SYSTEM,
        clearDailyReminderAction: () -> Unit = {},
        defaultHost: String = APIClient.defaultHost,
        legacyHost: String? = APIClient.legacyHost,
        allowLegacyHostMigration: Boolean =
            !BuildConfig.DEBUG || defaultHost.startsWith("https://"),
        monotonicClockMillis: () -> Long = ::defaultMonotonicClockMillis,
        ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
        defaultDispatcher: CoroutineDispatcher = Dispatchers.Default,
        externalScope: CoroutineScope? = null,
        loadInitialSessionAsync: Boolean = false,
    ) : this(
        sessionStore = sessionStore,
        apiProvider = { api },
        notifications = notifications,
        friendRealtime = friendRealtime,
        appearanceDataStore = appearanceDataStore,
        initialAppearance = initialAppearance,
        clearDailyReminderAction = clearDailyReminderAction,
        defaultHost = defaultHost,
        legacyHost = legacyHost,
        allowLegacyHostMigration = allowLegacyHostMigration,
        monotonicClockMillis = monotonicClockMillis,
        ioDispatcher = ioDispatcher,
        defaultDispatcher = defaultDispatcher,
        externalScope = externalScope,
        loadInitialSessionAsync = loadInitialSessionAsync,
    )

    val api: APIClient
        get() = apiProvider()

    private val ownsScope: Boolean = externalScope == null
    private val backgroundScope: CoroutineScope =
        externalScope ?: CoroutineScope(SupervisorJob() + defaultDispatcher)
    private val stateLock = Any()
    private val persistenceLock = Any()

    private val _isInitialSessionLoaded = MutableStateFlow(!loadInitialSessionAsync)
    val isInitialSessionLoaded: StateFlow<Boolean> = _isInitialSessionLoaded.asStateFlow()
    private val initialSessionLoadDeferred = CompletableDeferred<Unit>().apply {
        if (!loadInitialSessionAsync) {
            complete(Unit)
        }
    }

    private val _session = MutableStateFlow<AuthSession?>(null)
    val session: StateFlow<AuthSession?> = _session.asStateFlow()

    val currentSession: AuthSession?
        get() = _session.value

    private val _sessionPendingKeystoreUnlock = MutableStateFlow(false)
    val sessionPendingKeystoreUnlock: StateFlow<Boolean> = _sessionPendingKeystoreUnlock.asStateFlow()

    private val _isCaseRealtimeConnected = MutableStateFlow(false)
    val isCaseRealtimeConnected: StateFlow<Boolean> = _isCaseRealtimeConnected.asStateFlow()

    private val _isPasscodeUnlocked = MutableStateFlow(false)
    val isPasscodeUnlocked: StateFlow<Boolean> = _isPasscodeUnlocked.asStateFlow()

    private val _passcodeLockEpoch = MutableStateFlow(0)
    val passcodeLockEpoch: StateFlow<Int> = _passcodeLockEpoch.asStateFlow()

    private val _lastLockWasManual = MutableStateFlow(false)
    val lastLockWasManual: StateFlow<Boolean> = _lastLockWasManual.asStateFlow()

    private val _caseSseEvents = MutableSharedFlow<CaseSseEvent>(extraBufferCapacity = 64)
    val caseSseEvents: SharedFlow<CaseSseEvent> = _caseSseEvents.asSharedFlow()

    private val _caseMutationSignal = MutableStateFlow<CaseMutationEvent?>(null)
    val caseMutationSignal: StateFlow<CaseMutationEvent?> = _caseMutationSignal.asStateFlow()

    val friendChatDrafts: MutableMap<String, String> = ConcurrentHashMap()
    val caseChatDrafts: MutableMap<String, String> = ConcurrentHashMap()

    private var sessionTaskJob: CompletableJob = SupervisorJob(backgroundScope.coroutineContext[Job])
    private var sensitiveSessionTaskJob: CompletableJob = SupervisorJob(sessionTaskJob)

    private val _signingIn = MutableStateFlow(false)
    val signingIn: StateFlow<Boolean> = _signingIn.asStateFlow()

    private val _friendsRefreshNonce = MutableStateFlow(0)
    val friendsRefreshNonce: StateFlow<Int> = _friendsRefreshNonce.asStateFlow()

    private val _authoritativeProfileSyncNonce = MutableStateFlow(0)
    val authoritativeProfileSyncNonce: StateFlow<Int> = _authoritativeProfileSyncNonce.asStateFlow()

    private val _pendingReportConfirmation = MutableStateFlow<PendingReportConfirmation?>(null)
    val pendingReportConfirmation: StateFlow<PendingReportConfirmation?> =
        _pendingReportConfirmation.asStateFlow()

    private val _isNetworkError = MutableStateFlow(false)
    val isNetworkError: StateFlow<Boolean> = _isNetworkError.asStateFlow()

    private val _errorMessage = MutableStateFlow<String?>(null)
    val errorMessage: StateFlow<String?> = _errorMessage.asStateFlow()

    private val _appearance = MutableStateFlow(initialAppearance)
    val appearance: StateFlow<AppAppearance> = _appearance.asStateFlow()

    private var appearanceMutationEpoch: Long = 0L
    private var authoritativeProfileUserId: String? = null
    private var sessionMutationEpoch: Long = 0L
    private var caseMutationSequence: Long = 0L
    private var casesCacheEpoch: Long = 0L
    private var cachedCases: List<CaseItem>? = null
    private var cachedCasesFetchedAtMillis: Long? = null
    private var cachedCasesUserId: String? = null
    private var inFlightCasesDeferred: Deferred<List<CaseItem>>? = null
    private var inFlightCasesUserId: String? = null
    private var pendingFriendReconcileJob: Job? = null
    private var friendRealtimeGeneration: Long = 0L
    private var caseRealtimeGeneration: Long = 0L
    private var caseLastEventId: String? = null
    private var caseLastEventUserId: String? = null
    private val activeRealtimeCaseJobs = HashMap<String, Job>()
    private val pendingRealtimeCaseEvents = HashMap<String, CaseSseEvent>()

    val hasAuthoritativeProfile: Boolean
        get() = synchronized(stateLock) {
            val userId = _session.value?.userId ?: return false
            authoritativeProfileUserId == userId
        }

    val hasAuthoritativeProfileForCurrentSession: Boolean
        get() = hasAuthoritativeProfile

    init {
        if (loadInitialSessionAsync) {
            backgroundScope.launch(ioDispatcher) {
                try {
                    loadInitialSession()
                } finally {
                    _isInitialSessionLoaded.value = true
                    initialSessionLoadDeferred.complete(Unit)
                }
            }
        } else {
            loadInitialSession()
            _isInitialSessionLoaded.value = true
            initialSessionLoadDeferred.complete(Unit)
        }
        if (appearanceDataStore != null) {
            backgroundScope.launch(ioDispatcher) {
                loadPersistedAppearance(appearanceDataStore)
            }
        }
    }

    private fun loadInitialSession() {
        val result = synchronized(persistenceLock) {
            sessionStore.loadWithStatus()
        }
        var shouldBindNotifications = false
        var sessionToBind: AuthSession? = null
        synchronized(stateLock) {
            if (sessionMutationEpoch == 0L) {
                when (result) {
                    is SessionLoadResult.Loaded -> {
                        _session.value = result.session
                        _sessionPendingKeystoreUnlock.value = false
                        shouldBindNotifications = true
                        sessionToBind = result.session
                    }

                    SessionLoadResult.Locked -> {
                        _session.value = null
                        _sessionPendingKeystoreUnlock.value = true
                    }

                    SessionLoadResult.NotFound -> {
                        _session.value = null
                        _sessionPendingKeystoreUnlock.value = false
                        shouldBindNotifications = true
                        sessionToBind = null
                    }
                }
            }
        }
        if (shouldBindNotifications) {
            notifications.bindSession(sessionToBind)
        }
    }

    fun setAppearance(appearance: AppAppearance) {
        val writeEpoch = synchronized(stateLock) {
            appearanceMutationEpoch += 1L
            _appearance.value = appearance
            appearanceMutationEpoch
        }
        val dataStore = appearanceDataStore ?: return
        backgroundScope.launch(ioDispatcher) {
            persistAppearanceIfEpochMatches(
                dataStore = dataStore,
                appearance = appearance,
                expectedEpoch = writeEpoch,
            )
        }
    }

    fun networkErrorMessage(error: Throwable): String =
        Companion.networkErrorMessage(error)

    fun setErrorMessage(message: String?, isNetworkError: Boolean = false) {
        synchronized(stateLock) {
            if (message == null) {
                _errorMessage.value = null
                _isNetworkError.value = false
            } else {
                _isNetworkError.value = isNetworkError
                _errorMessage.value = message
            }
        }
    }

    fun clearError() {
        setErrorMessage(message = null, isNetworkError = false)
    }

    fun setPendingReportConfirmation(confirmation: PendingReportConfirmation?) {
        _pendingReportConfirmation.value = confirmation
    }

    fun setPendingReportConfirmation(
        caseId: String,
        savedOnly: Boolean,
    ) {
        _pendingReportConfirmation.value = PendingReportConfirmation(
            caseId = caseId,
            savedOnly = savedOnly,
        )
    }

    fun clearPendingReportConfirmation() {
        _pendingReportConfirmation.value = null
    }

    fun consumePendingReportConfirmation(caseId: String? = null): PendingReportConfirmation? =
        synchronized(stateLock) {
            val current = _pendingReportConfirmation.value ?: return null
            if (caseId == null || current.caseId == caseId) {
                _pendingReportConfirmation.value = null
                current
            } else {
                null
            }
        }

    fun reloadPendingKeystoreSessionIfNeeded(): Boolean {
        val shouldAttempt = synchronized(stateLock) {
            _session.value == null && _sessionPendingKeystoreUnlock.value
        }
        if (!shouldAttempt) {
            return false
        }

        val outcome = synchronized(persistenceLock) {
            val stillPending = synchronized(stateLock) {
                _session.value == null && _sessionPendingKeystoreUnlock.value
            }
            if (!stillPending) {
                return false
            }
            val loadResult = sessionStore.loadWithStatus()
            synchronized(stateLock) {
                if (_session.value != null || !_sessionPendingKeystoreUnlock.value) {
                    return false
                }
                when (loadResult) {
                    is SessionLoadResult.Loaded -> {
                        sessionMutationEpoch += 1L
                        authoritativeProfileUserId = null
                        _session.value = loadResult.session
                        _sessionPendingKeystoreUnlock.value = false
                        ReloadOutcome.Loaded(loadResult.session)
                    }

                    SessionLoadResult.Locked -> ReloadOutcome.StillLocked

                    SessionLoadResult.NotFound -> {
                        _sessionPendingKeystoreUnlock.value = false
                        ReloadOutcome.NotFound
                    }
                }
            }
        }

        return when (outcome) {
            is ReloadOutcome.Loaded -> {
                notifications.bindSession(outcome.session)
                true
            }

            ReloadOutcome.StillLocked -> false

            ReloadOutcome.NotFound -> {
                notifications.bindSession(null)
                false
            }
        }
    }

    suspend fun restoreSession() {
        if (!initialSessionLoadDeferred.isCompleted) {
            initialSessionLoadDeferred.await()
        }
        val shouldReloadPending = synchronized(stateLock) {
            _session.value == null && _sessionPendingKeystoreUnlock.value
        }
        if (shouldReloadPending) {
            withContext(ioDispatcher) {
                reloadPendingKeystoreSessionIfNeeded()
            }
        }

        var auth = _session.value ?: return
        if (
            allowLegacyHostMigration &&
            legacyHost != null &&
            auth.serverHost == legacyHost &&
            defaultHost.isNotEmpty() &&
            defaultHost != legacyHost
        ) {
            val migratedState: Pair<AuthSession, Long>? = synchronized(stateLock) {
                val live = _session.value
                if (live != null && live.token == auth.token && live.userId == auth.userId) {
                    val migrated = live.copy(serverHost = defaultHost)
                    _session.value = migrated
                    migrated to sessionMutationEpoch
                } else {
                    null
                }
            }
            if (migratedState == null) {
                return
            }
            auth = migratedState.first
            withContext(ioDispatcher) {
                persistSessionIfEpochMatches(migratedState.first, migratedState.second)
            }
        }

        val epochAtStart = synchronized(stateLock) { sessionMutationEpoch }
        try {
            val user = api.profile(auth = auth)
            if (!currentCoroutineContext().isActive) {
                return
            }
            val commitResult = synchronized(stateLock) {
                if (sessionMutationEpoch != epochAtStart || !isSameActiveSessionLocked(auth)) {
                    null
                } else {
                    val updated = makeSession(
                        user = user,
                        fallbackUsername = auth.username,
                        token = auth.token,
                        serverHost = auth.serverHost,
                    )
                    val changed = updated != _session.value
                    if (changed) {
                        _session.value = updated
                    }
                    markAuthoritativeProfileSyncedLocked(updated.userId)
                    ProfileCommitResult(updatedSession = updated, shouldPersist = changed)
                }
            } ?: return

            if (commitResult.shouldPersist) {
                withContext(ioDispatcher) {
                    persistSessionIfEpochMatches(commitResult.updatedSession, epochAtStart)
                }
            }
            if (isSameActiveSession(auth)) {
                notifications.bindSession(commitResult.updatedSession)
                notifications.syncUserPreferences(commitResult.updatedSession.prefs)
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            if (isSameActiveSession(auth) && currentCoroutineContext().isActive) {
                handleAuthTerminationIfNeeded(error)
            }
        } catch (_: Exception) {
        }
    }

    suspend fun login(username: String, password: String) {
        authenticate(fallbackUsername = username) {
            api.login(
                username = username,
                password = password,
                host = defaultHost,
            )
        }
    }

    suspend fun registerStudent(
        inviteCode: String,
        username: String,
        password: String,
        name: String = "",
    ) {
        authenticate(fallbackUsername = username) {
            api.registerStudent(
                inviteCode = inviteCode,
                username = username,
                password = password,
                name = name,
                host = defaultHost,
            )
        }
    }

    suspend fun updatePreferences(preferences: UserPreferences): UserProfile =
        authorized { auth ->
            val user = api.updatePreferences(preferences = preferences, auth = auth)
            commitProfileMutation(auth = auth, user = user)
            user
        }

    suspend fun setPasscode(
        currentPasscode: String? = null,
        newPasscode: String,
    ): UserProfile = authorized { auth ->
        val user = api.setPasscode(
            currentPasscode = currentPasscode,
            newPasscode = newPasscode,
            auth = auth,
        )
        commitProfileMutation(auth = auth, user = user)
        user
    }

    fun clearPasscodeFlagAfterServerReset(userId: String) {
        val persistedUpdate: Pair<AuthSession, Long>? = synchronized(stateLock) {
            val current = _session.value ?: return
            if (current.userId != userId) {
                return
            }
            val result = if (current.hasPasscode) {
                val updated = current.copy(hasPasscode = false)
                sessionMutationEpoch += 1L
                _session.value = updated
                updated to sessionMutationEpoch
            } else {
                null
            }
            markAuthoritativeProfileSyncedLocked(userId)
            result
        }
        if (persistedUpdate != null) {
            launchSessionTask(
                context = ioDispatcher,
                expectedUserId = userId,
            ) {
                persistSessionIfEpochMatches(persistedUpdate.first, persistedUpdate.second)
            }
        }
    }

    suspend fun verifyPasscode(passcode: String): Boolean =
        authorized { auth ->
            api.verifyPasscode(passcode = passcode, auth = auth)
        }

    fun unlockPasscodeSession() {
        var didUnlock = false
        synchronized(stateLock) {
            if (_session.value != null) {
                _lastLockWasManual.value = false
                _isPasscodeUnlocked.value = true
                didUnlock = true
            }
        }
        if (didUnlock) {
            notifications.setPasscodeLocked(false)
        }
    }

    fun canPersistSensitiveDraft(expectedUserId: String?): Boolean =
        expectedUserId != null &&
            _session.value?.userId == expectedUserId &&
            (_isPasscodeUnlocked.value || !_lastLockWasManual.value)

    fun lockPasscodeSession(manual: Boolean = true) {
        val sensitiveTasksToCancel = synchronized(stateLock) {
            _lastLockWasManual.value = manual
            _isPasscodeUnlocked.value = false
            _passcodeLockEpoch.value += 1
            if (manual) {
                friendChatDrafts.clear()
                caseChatDrafts.clear()
                val previousSensitiveTasks = sensitiveSessionTaskJob
                sensitiveSessionTaskJob = SupervisorJob(sessionTaskJob)
                previousSensitiveTasks
            } else {
                null
            }
        }
        sensitiveTasksToCancel?.cancel()
        notifications.setPasscodeLocked(true)
    }

    fun launchSessionTask(
        context: CoroutineContext = EmptyCoroutineContext,
        expectedUserId: String? = null,
        block: suspend CoroutineScope.() -> Unit,
    ): Job {
        val parentJob = synchronized(stateLock) {
            if (expectedUserId != null && _session.value?.userId != expectedUserId) {
                return Job().apply { cancel() }
            }
            sessionTaskJob
        }
        return backgroundScope.launch(context + parentJob, block = block)
    }

    fun launchSensitiveSessionTask(
        context: CoroutineContext = EmptyCoroutineContext,
        expectedUserId: String? = null,
        block: suspend CoroutineScope.() -> Unit,
    ): Job {
        val parentJob = synchronized(stateLock) {
            if (expectedUserId != null && _session.value?.userId != expectedUserId) {
                return Job().apply { cancel() }
            }
            sensitiveSessionTaskJob
        }
        return backgroundScope.launch(context + parentJob, block = block)
    }

    fun <Value> launchSessionAsync(
        context: CoroutineContext = ioDispatcher,
        block: suspend CoroutineScope.() -> Value,
    ): Deferred<Value> {
        val parentJob = synchronized(stateLock) { sessionTaskJob }
        return backgroundScope.async(context + parentJob, block = block)
    }

    fun startFriendLookupPreflight(code: String): FriendLookupPreflight? {
        val activeSession = _session.value ?: return null
        return FriendLookupPreflight(
            code = code,
            userId = activeSession.userId,
            appState = this,
        )
    }

    fun bumpFriendsRefresh() {
        synchronized(stateLock) {
            _friendsRefreshNonce.value += 1
        }
    }

    suspend fun runFriendRealtime(auth: AuthSession) {
        if (auth.role != STUDENT_ROLE) {
            return
        }
        withContext(ioDispatcher) {
            val streamGeneration = synchronized(stateLock) {
                if (!isSameActiveSessionLocked(auth)) {
                    return@withContext
                }
                friendRealtimeGeneration += 1L
                friendRealtimeGeneration
            }
            var hasConnectedInStream = false

            try {
                friendRealtime.prepareForStream(userId = auth.userId)
                val resumeId = friendRealtime.lastEventIdFor(auth.userId)
                api.friendEventStream(auth = auth, lastEventId = resumeId).collectWhile { update ->
                    val isCurrentStream = synchronized(stateLock) {
                        friendRealtimeGeneration == streamGeneration && isSameActiveSessionLocked(auth)
                    }
                    if (!currentCoroutineContext().isActive || !isCurrentStream) {
                        return@collectWhile false
                    }
                    when (update) {
                        FriendStreamUpdate.Connected -> {
                            val isReconnect = hasConnectedInStream
                            hasConnectedInStream = true
                            val hasLastEventId = friendRealtime.lastEventIdFor(auth.userId) != null
                            friendRealtime.handleConnected(isReconnect = isReconnect)
                            if (
                                !notifications.hasFriendsBaseline ||
                                !hasLastEventId ||
                                notifications.requiresFriendsReconcile
                            ) {
                                scheduleFriendNotificationReconcile(
                                    auth = auth,
                                    streamGeneration = streamGeneration,
                                    forceReconcileEpoch = isReconnect,
                                )
                            }
                            true
                        }

                        FriendStreamUpdate.Disconnected -> {
                            friendRealtime.handleDisconnected()
                            true
                        }

                        is FriendStreamUpdate.Unauthorized -> {
                            friendRealtime.handleDisconnected()
                            handleAuthTerminationIfNeeded(update.error)
                            false
                        }

                        is FriendStreamUpdate.Event -> {
                            val event = update.frame.event
                            val eventId = update.frame.eventId
                            friendRealtime.handleIncoming(
                                event = event,
                                eventId = eventId,
                                userId = auth.userId,
                            )
                            dispatchFriendRealtimeNotification(
                                event = event,
                                auth = auth,
                                streamGeneration = streamGeneration,
                            )
                            true
                        }
                    }
                }
            } finally {
                val isCurrentStream = synchronized(stateLock) {
                    friendRealtimeGeneration == streamGeneration
                }
                if (isCurrentStream) {
                    cancelPendingFriendReconcile(expectedGeneration = streamGeneration)
                    val stillCurrentStream = synchronized(stateLock) {
                        friendRealtimeGeneration == streamGeneration
                    }
                    if (stillCurrentStream) {
                        friendRealtime.handleStreamEnded(userId = auth.userId)
                    }
                }
            }
        }
    }

    suspend fun runCaseRealtime(auth: AuthSession) {
        if (auth.role != STUDENT_ROLE) {
            return
        }
        withContext(ioDispatcher) {
            val (streamGeneration, resumeId) = synchronized(stateLock) {
                if (!isSameActiveSessionLocked(auth)) {
                    return@withContext
                }
                caseRealtimeGeneration += 1L
                val nextGeneration = caseRealtimeGeneration
                if (caseLastEventUserId != auth.userId) {
                    caseLastEventUserId = auth.userId
                    caseLastEventId = null
                }
                nextGeneration to caseLastEventId
            }
            var hasConnectedInStream = false

            try {
                api.caseEventStream(auth = auth, lastEventId = resumeId).collectWhile { update ->
                    val isCurrentStream = synchronized(stateLock) {
                        caseRealtimeGeneration == streamGeneration && isSameActiveSessionLocked(auth)
                    }
                    if (!currentCoroutineContext().isActive || !isCurrentStream) {
                        return@collectWhile false
                    }
                    when (update) {
                        CaseStreamUpdate.Connected -> {
                            synchronized(stateLock) {
                                if (caseRealtimeGeneration == streamGeneration && isSameActiveSessionLocked(auth)) {
                                    _isCaseRealtimeConnected.value = true
                                }
                            }
                            val isReconnect = hasConnectedInStream
                            hasConnectedInStream = true
                            if (isReconnect) {
                                notifications.requestCasesReconcile()
                                invalidateCasesCache()
                                _caseSseEvents.tryEmit(CaseSseEvent(type = EVENT_TYPE_RESYNC))
                                launchSessionTask(
                                    context = ioDispatcher,
                                    expectedUserId = auth.userId,
                                ) {
                                    val stillCurrentStream = synchronized(stateLock) {
                                        caseRealtimeGeneration == streamGeneration &&
                                            isSameActiveSessionLocked(auth)
                                    }
                                    if (stillCurrentStream) {
                                        syncMessageNotifications(force = true)
                                    }
                                }
                            }
                            true
                        }

                        CaseStreamUpdate.Disconnected -> {
                            synchronized(stateLock) {
                                if (caseRealtimeGeneration == streamGeneration) {
                                    _isCaseRealtimeConnected.value = false
                                }
                            }
                            notifications.requestCasesReconcile()
                            true
                        }

                        is CaseStreamUpdate.Unauthorized -> {
                            synchronized(stateLock) {
                                if (caseRealtimeGeneration == streamGeneration) {
                                    _isCaseRealtimeConnected.value = false
                                }
                            }
                            handleAuthTerminationIfNeeded(update.error)
                            false
                        }

                        is CaseStreamUpdate.Event -> {
                            val shouldDeliver = synchronized(stateLock) {
                                if (
                                    caseRealtimeGeneration != streamGeneration ||
                                    !isSameActiveSessionLocked(auth)
                                ) {
                                    false
                                } else {
                                    val eventId = update.frame.eventId
                                    if (!eventId.isNullOrEmpty() && caseLastEventUserId == auth.userId) {
                                        caseLastEventId = eventId
                                    }
                                    true
                                }
                            }
                            if (!shouldDeliver) {
                                return@collectWhile false
                            }
                            invalidateCasesCache()
                            _caseSseEvents.tryEmit(update.frame.event)
                            enqueueRealtimeCaseEvent(
                                event = update.frame.event,
                                auth = auth,
                            )
                            true
                        }
                    }
                }
            } finally {
                synchronized(stateLock) {
                    if (caseRealtimeGeneration == streamGeneration) {
                        _isCaseRealtimeConnected.value = false
                    }
                }
            }
        }
    }

    suspend fun fetchCasesCoalesced(maxAgeMillis: Long = 0L): List<CaseItem> {
        val auth = _session.value ?: throw ApiError.Server(401, "unauthorized")
        val userId = auth.userId
        var deferredToStart: Deferred<List<CaseItem>>? = null

        val activeDeferred: Deferred<List<CaseItem>> = synchronized(stateLock) {
            val cached = cachedCases
            val fetchedAtMillis = cachedCasesFetchedAtMillis
            if (
                maxAgeMillis > 0L &&
                cachedCasesUserId == userId &&
                cached != null &&
                fetchedAtMillis != null &&
                (monotonicClockMillis() - fetchedAtMillis) < maxAgeMillis
            ) {
                return cached
            }

            val existing = inFlightCasesDeferred
            if (existing != null && inFlightCasesUserId == userId && existing.isActive) {
                existing
            } else {
                val cacheEpochAtStart = casesCacheEpoch
                lateinit var createdDeferred: Deferred<List<CaseItem>>
                createdDeferred = backgroundScope.async(start = CoroutineStart.LAZY) {
                    try {
                        val items = api.listCases(auth = auth)
                        synchronized(stateLock) {
                            if (casesCacheEpoch == cacheEpochAtStart && isSameActiveSessionLocked(auth)) {
                                cachedCases = items
                                cachedCasesFetchedAtMillis = monotonicClockMillis()
                                cachedCasesUserId = userId
                            }
                        }
                        items
                    } catch (cancellation: CancellationException) {
                        throw cancellation
                    } catch (error: ApiError) {
                        if (isSameActiveSession(auth)) {
                            handleAuthTerminationIfNeeded(error)
                        }
                        throw error
                    } finally {
                        synchronized(stateLock) {
                            if (inFlightCasesDeferred === createdDeferred) {
                                inFlightCasesDeferred = null
                                inFlightCasesUserId = null
                            }
                        }
                    }
                }
                inFlightCasesDeferred = createdDeferred
                inFlightCasesUserId = userId
                deferredToStart = createdDeferred
                createdDeferred
            }
        }

        deferredToStart?.start()
        return activeDeferred.await()
    }

    fun currentCasesCacheEpoch(): Long =
        synchronized(stateLock) {
            casesCacheEpoch
        }

    fun recordFetchedCases(
        items: List<CaseItem>,
        userId: String? = null,
        expectedEpoch: Long? = null,
    ) {
        synchronized(stateLock) {
            val resolvedUserId = userId ?: _session.value?.userId ?: return
            if (expectedEpoch != null && expectedEpoch != casesCacheEpoch) {
                return
            }
            casesCacheEpoch += 1L
            if (inFlightCasesUserId == resolvedUserId) {
                inFlightCasesDeferred = null
                inFlightCasesUserId = null
            }
            cachedCases = items
            cachedCasesFetchedAtMillis = monotonicClockMillis()
            cachedCasesUserId = resolvedUserId
        }
    }

    fun upsertCachedCase(item: CaseItem, userId: String? = null) {
        synchronized(stateLock) {
            val resolvedUserId = userId ?: _session.value?.userId
            casesCacheEpoch += 1L
            if (resolvedUserId != null && inFlightCasesUserId == resolvedUserId) {
                inFlightCasesDeferred = null
                inFlightCasesUserId = null
            }
            if (resolvedUserId != null && cachedCasesUserId == resolvedUserId) {
                val existing = cachedCases
                if (existing != null) {
                    val updated = ArrayList<CaseItem>(existing.size + 1)
                    var replaced = false
                    for (candidate in existing) {
                        if (candidate.id == item.id) {
                            updated.add(item)
                            replaced = true
                        } else {
                            updated.add(candidate)
                        }
                    }
                    if (!replaced) {
                        updated.add(0, item)
                    }
                    cachedCases = updated
                    cachedCasesFetchedAtMillis = monotonicClockMillis()
                }
            }
            caseMutationSequence += 1L
            _caseMutationSignal.value = CaseMutationEvent.Upserted(
                sequence = caseMutationSequence,
                userId = resolvedUserId,
                item = item,
            )
        }
    }

    fun removeCachedCase(caseId: String, userId: String? = null) {
        synchronized(stateLock) {
            val resolvedUserId = userId ?: _session.value?.userId
            casesCacheEpoch += 1L
            if (resolvedUserId != null && inFlightCasesUserId == resolvedUserId) {
                inFlightCasesDeferred = null
                inFlightCasesUserId = null
            }
            if (resolvedUserId != null && cachedCasesUserId == resolvedUserId) {
                val existing = cachedCases
                if (existing != null) {
                    cachedCases = existing.filter { candidate -> candidate.id != caseId }
                    cachedCasesFetchedAtMillis = monotonicClockMillis()
                }
            }
            caseMutationSequence += 1L
            _caseMutationSignal.value = CaseMutationEvent.Removed(
                sequence = caseMutationSequence,
                userId = resolvedUserId,
                caseId = caseId,
            )
        }
    }

    fun cachedCasesSnapshot(userId: String? = null): List<CaseItem>? =
        synchronized(stateLock) {
            val resolvedUserId = userId ?: _session.value?.userId ?: return null
            if (cachedCasesUserId != resolvedUserId) {
                return null
            }
            cachedCases
        }

    fun cachedCasesAgeMillis(userId: String? = null): Long? =
        synchronized(stateLock) {
            val resolvedUserId = userId ?: _session.value?.userId ?: return null
            val fetchedAtMillis = cachedCasesFetchedAtMillis
            if (cachedCasesUserId != resolvedUserId || cachedCases == null || fetchedAtMillis == null) {
                return null
            }
            (monotonicClockMillis() - fetchedAtMillis).coerceAtLeast(0L)
        }

    fun invalidateCasesCache() {
        synchronized(stateLock) {
            invalidateCasesCacheLocked()
        }
    }

    suspend fun syncMessageNotifications(force: Boolean = false): Boolean =
        syncMessageNotificationsWithOutcome(force = force).hadAnySuccess

    suspend fun syncMessageNotificationsWithOutcome(force: Boolean = false): MessageSyncOutcome {
        val auth = _session.value ?: return MessageSyncOutcome.Skipped
        if (auth.role != STUDENT_ROLE) {
            return MessageSyncOutcome.Skipped
        }
        val skipFriends = !force &&
            friendRealtime.isConnected.value &&
            !notifications.requiresFriendsReconcile
        val skipCases = !force &&
            _isCaseRealtimeConnected.value &&
            !notifications.requiresCasesReconcile
        return notifications.syncNow(
            api = api,
            session = auth,
            force = force,
            skipFriendsFetch = skipFriends,
            skipCasesFetch = skipCases,
            casesProvider = {
                fetchCasesCoalesced(
                    maxAgeMillis = if (force) 0L else FOREGROUND_SYNC_CASES_MAX_AGE_MS,
                )
            },
            onAuthError = { error ->
                if (isSameActiveSession(auth)) {
                    handleAuthTerminationIfNeeded(error)
                }
            },
        )
    }

    fun clearDailyReminder() {
        clearDailyReminderAction()
    }

    suspend fun <Value> authorized(
        operation: suspend (AuthSession) -> Value,
    ): Value {
        val auth = _session.value ?: throw ApiError.Server(401, "unauthorized")
        return try {
            operation(auth)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: ApiError) {
            if (isSameActiveSession(auth)) {
                handleAuthTerminationIfNeeded(error)
            }
            throw error
        }
    }

    fun signOut() {
        val snapshot = synchronized(stateLock) {
            val activeSession = _session.value
            sessionMutationEpoch += 1L
            friendRealtimeGeneration += 1L
            caseRealtimeGeneration += 1L
            val nextEpoch = sessionMutationEpoch
            val reconcileToCancel = pendingFriendReconcileJob
            pendingFriendReconcileJob = null
            caseLastEventId = null
            caseLastEventUserId = null
            val caseJobsToCancel = detachRealtimeCaseJobsLocked()
            val casesToCancel = invalidateCasesCacheLocked()
            val previousSessionTasks = rotateSessionTaskJobLocked()
            friendChatDrafts.clear()
            caseChatDrafts.clear()
            authoritativeProfileUserId = null
            _session.value = null
            _isCaseRealtimeConnected.value = false
            _pendingReportConfirmation.value = null
            _caseMutationSignal.value = null
            _sessionPendingKeystoreUnlock.value = false
            _isPasscodeUnlocked.value = false
            _passcodeLockEpoch.value += 1
            _lastLockWasManual.value = true
            _errorMessage.value = null
            _isNetworkError.value = false
            SessionClearSnapshot(
                previousSession = activeSession,
                epoch = nextEpoch,
                reconcileJobToCancel = reconcileToCancel,
                casesDeferredToCancel = casesToCancel,
                realtimeCaseJobsToCancel = caseJobsToCancel,
                sessionTaskJobToCancel = previousSessionTasks,
            )
        }

        snapshot.reconcileJobToCancel?.cancel()
        snapshot.casesDeferredToCancel?.cancel()
        snapshot.sessionTaskJobToCancel.cancel()
        for (job in snapshot.realtimeCaseJobsToCancel) {
            job.cancel()
        }
        notifications.setPasscodeLocked(true)
        notifications.clearForSignOut(userId = snapshot.previousSession?.userId)
        friendRealtime.resetForSignOut()

        val activeSession = snapshot.previousSession
        val tokenToClear = activeSession?.token
        val userIdToClear = activeSession?.userId
        backgroundScope.launch(ioDispatcher) {
            clearPersistedSessionIfEpochMatches(snapshot.epoch)
            runCatching { clearStaffRestorativeProgressAction(userIdToClear) }
            api.clearETagCache(matchingToken = tokenToClear)
            if (activeSession != null) {
                try {
                    api.logout(auth = activeSession)
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (_: Exception) {
                }
            }
        }
    }

    fun close() {
        val cleanup = synchronized(stateLock) {
            friendRealtimeGeneration += 1L
            caseRealtimeGeneration += 1L
            _isCaseRealtimeConnected.value = false
            val reconcile = pendingFriendReconcileJob
            pendingFriendReconcileJob = null
            val caseJobs = detachRealtimeCaseJobsLocked()
            val inFlightCases = invalidateCasesCacheLocked()
            val tasksToCancel = sessionTaskJob
            CloseCleanupSnapshot(
                reconcileJob = reconcile,
                inFlightCases = inFlightCases,
                realtimeCaseJobs = caseJobs,
                sessionTasks = tasksToCancel,
            )
        }
        cleanup.reconcileJob?.cancel()
        cleanup.inFlightCases?.cancel()
        cleanup.sessionTasks.cancel()
        for (job in cleanup.realtimeCaseJobs) {
            job.cancel()
        }
        friendRealtime.close()
        if (ownsScope) {
            backgroundScope.cancel()
        }
    }

    private suspend fun authenticate(
        fallbackUsername: String,
        operation: suspend () -> AuthResponse,
    ) {
        val started = synchronized(stateLock) {
            if (_signingIn.value || _session.value != null) {
                false
            } else {
                _signingIn.value = true
                _errorMessage.value = null
                _isNetworkError.value = false
                true
            }
        }
        if (!started) {
            return
        }

        try {
            val authResponse = operation()
            currentCoroutineContext().ensureActive()
            val nextSession = makeSession(
                user = authResponse.user,
                fallbackUsername = fallbackUsername,
                token = authResponse.token,
                serverHost = defaultHost,
            )
            withContext(NonCancellable) {
                val nextEpoch = synchronized(stateLock) {
                    sessionMutationEpoch += 1L
                    _session.value = nextSession
                    markAuthoritativeProfileSyncedLocked(nextSession.userId)
                    _sessionPendingKeystoreUnlock.value = false
                    _lastLockWasManual.value = false
                    _isPasscodeUnlocked.value = false
                    sessionMutationEpoch
                }
                val stillCurrentBeforePersist = synchronized(stateLock) {
                    sessionMutationEpoch == nextEpoch && _session.value == nextSession
                }
                if (stillCurrentBeforePersist) {
                    notifications.setPasscodeLocked(true)
                    notifications.bindSession(nextSession)
                }
                withContext(ioDispatcher) {
                    persistSessionIfEpochMatches(nextSession, nextEpoch)
                }
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: IOException) {
            synchronized(stateLock) {
                _isNetworkError.value = true
                _errorMessage.value = networkErrorMessage(error)
            }
        } catch (error: ApiError) {
            synchronized(stateLock) {
                _isNetworkError.value = false
                _errorMessage.value = error.message
            }
        } catch (error: Exception) {
            synchronized(stateLock) {
                _isNetworkError.value = false
                _errorMessage.value = error.message?.takeIf { text -> text.isNotBlank() }
                    ?: GENERIC_ERROR_MESSAGE
            }
        } finally {
            synchronized(stateLock) {
                _signingIn.value = false
            }
        }
    }

    private suspend fun commitProfileMutation(
        auth: AuthSession,
        user: UserProfile,
    ) {
        val commit = synchronized(stateLock) {
            if (!isSameActiveSessionLocked(auth)) {
                null
            } else {
                val updated = makeSession(
                    user = user,
                    fallbackUsername = auth.username,
                    token = auth.token,
                    serverHost = auth.serverHost,
                )
                sessionMutationEpoch += 1L
                val nextEpoch = sessionMutationEpoch
                val changed = updated != _session.value
                if (changed) {
                    _session.value = updated
                }
                markAuthoritativeProfileSyncedLocked(updated.userId)
                ProfileMutationCommit(
                    updatedSession = updated,
                    epoch = nextEpoch,
                    shouldPersist = changed,
                )
            }
        } ?: return

        withContext(NonCancellable) {
            if (commit.shouldPersist) {
                withContext(ioDispatcher) {
                    persistSessionIfEpochMatches(commit.updatedSession, commit.epoch)
                }
            }
            if (isSameActiveSession(auth)) {
                notifications.syncUserPreferences(commit.updatedSession.prefs)
            }
        }
    }

    private suspend fun dispatchFriendRealtimeNotification(
        event: FriendSseEvent,
        auth: AuthSession,
        streamGeneration: Long,
    ) {
        when (event.type) {
            EVENT_TYPE_FRIEND_MESSAGE -> {
                val message = event.message ?: return
                val friendshipId = event.friendshipId ?: message.friendshipId
                notifications.handleRealtimeFriendMessage(
                    message = message,
                    friendshipId = friendshipId,
                    userId = auth.userId,
                )
            }

            EVENT_TYPE_FRIEND_MESSAGE_RECALLED -> {
                val friendshipId = event.friendshipId ?: event.message?.friendshipId ?: return
                val messageId = event.messageId ?: event.message?.id
                notifications.handleRealtimeFriendMessageRecalled(
                    friendshipId = friendshipId,
                    messageId = messageId,
                    isLatestMessage = event.isLatestMessage == true,
                    userId = auth.userId,
                )
            }

            EVENT_TYPE_FRIENDSHIP_UPDATED -> {
                val friendshipId = event.friendshipId ?: return
                if (event.action == ACTION_REMOVED) {
                    notifications.handleRealtimeFriendshipRemoved(
                        friendshipId = friendshipId,
                        userId = auth.userId,
                    )
                }
            }

            EVENT_TYPE_RESYNC -> {
                scheduleFriendNotificationReconcile(
                    auth = auth,
                    streamGeneration = streamGeneration,
                )
            }
        }
    }

    private fun scheduleFriendNotificationReconcile(
        auth: AuthSession,
        streamGeneration: Long,
        forceReconcileEpoch: Boolean = true,
    ) {
        val canSchedule = synchronized(stateLock) {
            friendRealtimeGeneration == streamGeneration && isSameActiveSessionLocked(auth)
        }
        if (!canSchedule) {
            return
        }
        if (forceReconcileEpoch || !notifications.requiresFriendsReconcile) {
            notifications.requestFriendsReconcile()
        }
        val previousJob = synchronized(stateLock) {
            if (friendRealtimeGeneration != streamGeneration || !isSameActiveSessionLocked(auth)) {
                return
            }
            val existingJob = pendingFriendReconcileJob
            pendingFriendReconcileJob = null
            existingJob
        }
        previousJob?.cancel()

        lateinit var reconcileJob: Job
        reconcileJob = backgroundScope.launch(start = CoroutineStart.LAZY) {
            try {
                var failedRetries = 0
                var stalledRetries = 0
                while (
                    currentCoroutineContext().isActive &&
                    synchronized(stateLock) {
                        friendRealtimeGeneration == streamGeneration && isSameActiveSessionLocked(auth)
                    } &&
                    notifications.isInAppTrackingEnabled &&
                    notifications.requiresFriendsReconcile
                ) {
                    if (notifications.isSyncInProgress) {
                        val inFlightOutcome = notifications.awaitInFlightSync()
                        if (
                            inFlightOutcome != null &&
                            (inFlightOutcome.reconciledFriends || !notifications.requiresFriendsReconcile)
                        ) {
                            break
                        }
                        if (inFlightOutcome == null || inFlightOutcome.failed) {
                            if (failedRetries >= reconcileRetryBackoffMillis.size) {
                                break
                            }
                            val waitMillis = reconcileRetryBackoffMillis[failedRetries]
                            failedRetries += 1
                            delay(waitMillis)
                        }
                        continue
                    }

                    val outcome = syncMessageNotificationsWithOutcome(force = true)
                    if (outcome.reconciledFriends || !notifications.requiresFriendsReconcile) {
                        break
                    }
                    if (outcome.hasMoreChangedFriends && !outcome.failed) {
                        failedRetries = 0
                        stalledRetries = 0
                        delay(RECONCILE_PAGINATION_DELAY_MS)
                        continue
                    }
                    if (outcome.failed) {
                        if (failedRetries >= reconcileRetryBackoffMillis.size) {
                            break
                        }
                        val waitMillis = reconcileRetryBackoffMillis[failedRetries]
                        failedRetries += 1
                        delay(waitMillis)
                        continue
                    }
                    if (stalledRetries >= reconcileRetryBackoffMillis.size) {
                        break
                    }
                    val waitMillis = reconcileRetryBackoffMillis[stalledRetries]
                    stalledRetries += 1
                    delay(waitMillis)
                }
            } finally {
                synchronized(stateLock) {
                    if (pendingFriendReconcileJob === reconcileJob) {
                        pendingFriendReconcileJob = null
                    }
                }
            }
        }

        val shouldStart = synchronized(stateLock) {
            if (friendRealtimeGeneration == streamGeneration && isSameActiveSessionLocked(auth)) {
                pendingFriendReconcileJob = reconcileJob
                true
            } else {
                false
            }
        }
        if (shouldStart) {
            reconcileJob.start()
        } else {
            reconcileJob.cancel()
        }
    }

    private fun enqueueRealtimeCaseEvent(
        event: CaseSseEvent,
        auth: AuthSession,
    ) {
        val caseKey = event.caseId?.trim().orEmpty()
        var jobToStart: Job? = null
        synchronized(stateLock) {
            if (!isSameActiveSessionLocked(auth)) {
                return
            }
            val existingJob = activeRealtimeCaseJobs[caseKey]
            if (existingJob != null && existingJob.isActive) {
                pendingRealtimeCaseEvents[caseKey] = mergePendingRealtimeCaseEvent(
                    existing = pendingRealtimeCaseEvents[caseKey],
                    incoming = event,
                )
                return
            }
            lateinit var workerJob: Job
            workerJob = backgroundScope.launch(ioDispatcher, start = CoroutineStart.LAZY) {
                var currentEvent: CaseSseEvent? = event
                try {
                    while (currentEvent != null && currentCoroutineContext().isActive && isSameActiveSession(auth)) {
                        notifications.handleRealtimeCaseEvent(
                            event = currentEvent,
                            session = auth,
                            api = api,
                        )
                        currentEvent = synchronized(stateLock) {
                            val next = pendingRealtimeCaseEvents.remove(caseKey)
                            if (next == null && activeRealtimeCaseJobs[caseKey] === workerJob) {
                                activeRealtimeCaseJobs.remove(caseKey)
                            }
                            next
                        }
                    }
                } finally {
                    synchronized(stateLock) {
                        if (activeRealtimeCaseJobs[caseKey] === workerJob) {
                            activeRealtimeCaseJobs.remove(caseKey)
                            pendingRealtimeCaseEvents.remove(caseKey)
                        }
                    }
                }
            }
            activeRealtimeCaseJobs[caseKey] = workerJob
            jobToStart = workerJob
        }
        jobToStart?.start()
    }

    private fun mergePendingRealtimeCaseEvent(
        existing: CaseSseEvent?,
        incoming: CaseSseEvent,
    ): CaseSseEvent {
        if (existing == null) {
            return incoming
        }
        if (incoming.type == EVENT_TYPE_CASE_DELETED) {
            return incoming
        }
        if (existing.type == EVENT_TYPE_CASE_DELETED) {
            return existing
        }
        if (incoming.type == EVENT_TYPE_CASE_MESSAGE && incoming.senderRole != STUDENT_ROLE) {
            return incoming
        }
        if (existing.type == EVENT_TYPE_CASE_MESSAGE && existing.senderRole != STUDENT_ROLE) {
            return existing
        }
        return incoming
    }

    private fun rotateSessionTaskJobLocked(): CompletableJob {
        val previous = sessionTaskJob
        sessionTaskJob = SupervisorJob(backgroundScope.coroutineContext[Job])
        sensitiveSessionTaskJob = SupervisorJob(sessionTaskJob)
        return previous
    }

    private fun detachRealtimeCaseJobsLocked(): List<Job> {
        val jobs = activeRealtimeCaseJobs.values.toList()
        activeRealtimeCaseJobs.clear()
        pendingRealtimeCaseEvents.clear()
        return jobs
    }

    private fun cancelPendingFriendReconcile(expectedGeneration: Long) {
        val jobToCancel = synchronized(stateLock) {
            if (friendRealtimeGeneration != expectedGeneration) {
                return
            }
            val existing = pendingFriendReconcileJob
            pendingFriendReconcileJob = null
            existing
        }
        jobToCancel?.cancel()
    }

    private fun handleAuthTerminationIfNeeded(error: ApiError) {
        if (error is ApiError.Server && error.statusCode == 401) {
            expireSession(message = SESSION_EXPIRED_MESSAGE)
        } else if (APIClient.isAccountDisabledError(error)) {
            expireSession(message = ACCOUNT_DISABLED_MESSAGE)
        }
    }

    fun expireSession(message: String = SESSION_EXPIRED_MESSAGE) {
        val snapshot = synchronized(stateLock) {
            val previousSession = _session.value
            sessionMutationEpoch += 1L
            friendRealtimeGeneration += 1L
            caseRealtimeGeneration += 1L
            val nextEpoch = sessionMutationEpoch
            val reconcileToCancel = pendingFriendReconcileJob
            pendingFriendReconcileJob = null
            caseLastEventId = null
            caseLastEventUserId = null
            val caseJobsToCancel = detachRealtimeCaseJobsLocked()
            val casesToCancel = invalidateCasesCacheLocked()
            val previousSessionTasks = rotateSessionTaskJobLocked()
            friendChatDrafts.clear()
            caseChatDrafts.clear()
            authoritativeProfileUserId = null
            _session.value = null
            _isCaseRealtimeConnected.value = false
            _pendingReportConfirmation.value = null
            _caseMutationSignal.value = null
            _sessionPendingKeystoreUnlock.value = false
            _isPasscodeUnlocked.value = false
            _passcodeLockEpoch.value += 1
            _lastLockWasManual.value = true
            _isNetworkError.value = false
            _errorMessage.value = message
            SessionClearSnapshot(
                previousSession = previousSession,
                epoch = nextEpoch,
                reconcileJobToCancel = reconcileToCancel,
                casesDeferredToCancel = casesToCancel,
                realtimeCaseJobsToCancel = caseJobsToCancel,
                sessionTaskJobToCancel = previousSessionTasks,
            )
        }

        snapshot.reconcileJobToCancel?.cancel()
        snapshot.casesDeferredToCancel?.cancel()
        snapshot.sessionTaskJobToCancel.cancel()
        for (job in snapshot.realtimeCaseJobsToCancel) {
            job.cancel()
        }
        notifications.setPasscodeLocked(true)
        notifications.clearForSignOut(userId = snapshot.previousSession?.userId)
        friendRealtime.resetForSignOut()

        val tokenToClear = snapshot.previousSession?.token
        val userIdToClear = snapshot.previousSession?.userId
        backgroundScope.launch(ioDispatcher) {
            clearPersistedSessionIfEpochMatches(snapshot.epoch)
            runCatching { clearStaffRestorativeProgressAction(userIdToClear) }
            api.clearETagCache(matchingToken = tokenToClear)
        }
    }

    private fun markAuthoritativeProfileSyncedLocked(userId: String) {
        authoritativeProfileUserId = userId
        _authoritativeProfileSyncNonce.value += 1
    }

    private fun invalidateCasesCacheLocked(): Deferred<List<CaseItem>>? {
        casesCacheEpoch += 1L
        cachedCases = null
        cachedCasesFetchedAtMillis = null
        cachedCasesUserId = null
        val existingDeferred = inFlightCasesDeferred
        inFlightCasesDeferred = null
        inFlightCasesUserId = null
        return existingDeferred
    }

    private fun isSameActiveSession(auth: AuthSession): Boolean =
        synchronized(stateLock) {
            isSameActiveSessionLocked(auth)
        }

    private fun isSameActiveSessionLocked(auth: AuthSession): Boolean {
        val current = _session.value ?: return false
        return current.token == auth.token && current.userId == auth.userId
    }

    private fun persistSessionIfEpochMatches(
        sessionToPersist: AuthSession,
        expectedEpoch: Long,
    ) {
        synchronized(persistenceLock) {
            val shouldWrite = synchronized(stateLock) {
                sessionMutationEpoch == expectedEpoch && _session.value == sessionToPersist
            }
            if (shouldWrite) {
                sessionStore.save(sessionToPersist)
            }
        }
    }

    private fun clearPersistedSessionIfEpochMatches(expectedEpoch: Long) {
        synchronized(persistenceLock) {
            val shouldClear = synchronized(stateLock) {
                sessionMutationEpoch == expectedEpoch && _session.value == null
            }
            if (shouldClear) {
                sessionStore.clear()
            }
        }
    }

    private fun makeSession(
        user: UserProfile,
        fallbackUsername: String,
        token: String,
        serverHost: String,
    ): AuthSession = AuthSession(
        userId = user.id,
        username = user.username ?: fallbackUsername,
        name = user.name ?: "",
        role = user.role ?: STUDENT_ROLE,
        schoolId = user.schoolId,
        schoolName = user.schoolName,
        anonCode = user.anonCode,
        friendCode = user.friendCode,
        prefs = user.prefs ?: UserPreferences(),
        hasPasscode = user.hasPasscode ?: false,
        token = token,
        serverHost = serverHost,
    )

    private suspend fun loadPersistedAppearance(dataStore: DataStore<Preferences>) {
        try {
            val preferences = dataStore.data.first()
            val loaded = AppAppearance.fromRaw(preferences[APPEARANCE_PREF_KEY])
            synchronized(stateLock) {
                if (appearanceMutationEpoch == 0L) {
                    _appearance.value = loaded
                }
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
        }
    }

    private suspend fun persistAppearanceIfEpochMatches(
        dataStore: DataStore<Preferences>,
        appearance: AppAppearance,
        expectedEpoch: Long,
    ) {
        try {
            dataStore.edit { preferences ->
                val shouldWrite = synchronized(stateLock) {
                    appearanceMutationEpoch == expectedEpoch
                }
                if (shouldWrite) {
                    preferences[APPEARANCE_PREF_KEY] = appearance.rawValue
                }
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
        }
    }

    private suspend fun <T> Flow<T>.collectWhile(
        action: suspend (T) -> Boolean,
    ) {
        transformWhile<T, Unit> { value ->
            action(value)
        }.collect()
    }

    private sealed class ReloadOutcome {
        data class Loaded(val session: AuthSession) : ReloadOutcome()
        data object StillLocked : ReloadOutcome()
        data object NotFound : ReloadOutcome()
    }

    private data class ProfileCommitResult(
        val updatedSession: AuthSession,
        val shouldPersist: Boolean,
    )

    private data class ProfileMutationCommit(
        val updatedSession: AuthSession,
        val epoch: Long,
        val shouldPersist: Boolean,
    )

    private data class SessionClearSnapshot(
        val previousSession: AuthSession?,
        val epoch: Long,
        val reconcileJobToCancel: Job?,
        val casesDeferredToCancel: Deferred<List<CaseItem>>?,
        val realtimeCaseJobsToCancel: List<Job>,
        val sessionTaskJobToCancel: CompletableJob,
    )

    private data class CloseCleanupSnapshot(
        val reconcileJob: Job?,
        val inFlightCases: Deferred<List<CaseItem>>?,
        val realtimeCaseJobs: List<Job>,
        val sessionTasks: CompletableJob,
    )

    companion object {
        const val DAILY_REMINDER_IDENTIFIER: String = "keben.daily.reminder"
        const val STUDENT_ROLE: String = "student"
        val APPEARANCE_PREF_KEY: Preferences.Key<String> = stringPreferencesKey("keben.appearance")

        private const val FOREGROUND_SYNC_CASES_MAX_AGE_MS: Long = 12_000L
        private const val RECONCILE_PAGINATION_DELAY_MS: Long = 250L
        private val reconcileRetryBackoffMillis: LongArray = longArrayOf(1_000L, 3_000L, 8_000L)

        private const val EVENT_TYPE_FRIEND_MESSAGE: String = "friend_message"
        private const val EVENT_TYPE_FRIEND_MESSAGE_RECALLED: String = "friend_message_recalled"
        private const val EVENT_TYPE_FRIENDSHIP_UPDATED: String = "friendship_updated"
        private const val EVENT_TYPE_RESYNC: String = "resync"
        private const val EVENT_TYPE_CASE_DELETED: String = "case_deleted"
        private const val EVENT_TYPE_CASE_MESSAGE: String = "case_message"
        private const val ACTION_REMOVED: String = "removed"

        private const val SESSION_EXPIRED_MESSAGE: String =
            "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại."
        private const val ACCOUNT_DISABLED_MESSAGE: String =
            "Tài khoản này đã tạm khóa. Hãy liên hệ nhà trường để được hỗ trợ."
        private const val NETWORK_TIMEOUT_MESSAGE: String =
            "Máy chủ phản hồi quá chậm. Vui lòng thử lại."
        private const val NETWORK_CONNECTION_MESSAGE: String =
            "Không thể kết nối tới máy chủ. Kiểm tra mạng rồi thử lại."
        private const val GENERIC_ERROR_MESSAGE: String =
            "Đã có lỗi xảy ra. Vui lòng thử lại."

        fun networkErrorMessage(error: Throwable): String {
            return if (isTimeoutException(error)) {
                NETWORK_TIMEOUT_MESSAGE
            } else {
                NETWORK_CONNECTION_MESSAGE
            }
        }

        private fun isTimeoutException(error: Throwable): Boolean {
            var current: Throwable? = error
            var depth = 0
            while (current != null && depth < 16) {
                if (current is SocketTimeoutException) {
                    return true
                }
                if (
                    current is InterruptedIOException &&
                    current.message?.contains("timeout", ignoreCase = true) == true
                ) {
                    return true
                }
                val next = current.cause
                if (next === current) {
                    break
                }
                current = next
                depth += 1
            }
            return false
        }

        private fun defaultMonotonicClockMillis(): Long {
            val elapsed = SystemClock.elapsedRealtime()
            return if (elapsed > 0L) elapsed else System.nanoTime() / 1_000_000L
        }
    }
}
