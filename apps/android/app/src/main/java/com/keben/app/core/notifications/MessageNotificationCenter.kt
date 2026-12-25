package com.keben.app.core.notifications

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentResolver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.AudioManager
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.RemoteInput
import androidx.core.content.ContextCompat
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.emptyPreferences
import androidx.datastore.preferences.core.intPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import com.keben.app.MainActivity
import com.keben.app.R
import com.keben.app.app.AppNotificationCoordinator
import com.keben.app.app.MessageSyncOutcome
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseSseEvent
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendMessagesResponse
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.APIClient
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.AndroidKeystoreKeyValueStore
import com.keben.app.core.security.KeystoreLockedException
import com.keben.app.core.security.Pbkdf2Crypto
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import java.text.BreakIterator
import java.util.Base64
import java.util.Locale
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext

const val CHANNEL_MESSAGES_SOUND: String = "keben_messages_sound_v2"
const val CHANNEL_MESSAGES_SILENT: String = "keben_messages_silent"
const val CHANNEL_DAILY_REMINDER: String = "keben_daily_reminder"
private const val LEGACY_CHANNEL_MESSAGES_SOUND: String = "keben_messages_sound"
private const val NOTIFY_RAW_RESOURCE_NAME: String = "keben_notify"

const val ACTION_REPLY: String = MessageNotificationPayload.replyActionIdentifier
const val ACTION_MARK_READ: String = MessageNotificationPayload.markReadActionIdentifier
const val REMOTE_INPUT_KEY_REPLY: String = "keben_reply_text"

const val EXTRA_NOTIFICATION_TAG: String = "keben_notif_tag"
const val EXTRA_NOTIFICATION_ID: String = "keben_notif_id"
const val EXTRA_NOTIFICATION_NONCE: String = "keben_notif_nonce"
const val MESSAGE_NOTIFICATION_ID: Int = 1001

internal val Context.notificationPreferencesDataStore: DataStore<Preferences> by preferencesDataStore(
    name = "keben_notifications",
)

internal val KEY_DAILY_REMINDER_ENABLED: Preferences.Key<Boolean> =
    booleanPreferencesKey("keben.daily_reminder.enabled")
internal val KEY_DAILY_REMINDER_HOUR: Preferences.Key<Int> =
    intPreferencesKey("keben.daily_reminder.hour")
internal val KEY_DAILY_REMINDER_MINUTE: Preferences.Key<Int> =
    intPreferencesKey("keben.daily_reminder.minute")

private const val MESSAGE_NOTIFICATION_GROUP: String = "com.keben.messages"
private const val ACTION_OPEN_THREAD_PREFIX: String = "com.keben.app.OPEN_THREAD."
private const val APP_DISPLAY_NAME: String = "Kề Bên"
private const val LOCKSCREEN_PUBLIC_TEXT: String = "Tin nhắn mới"
private const val QUICK_REPLY_LABEL: String = "Trả lời"
private const val QUICK_REPLY_HINT: String = "Nhắn lại..."
private const val MARK_READ_LABEL: String = "Đánh dấu đã đọc"
private const val QUICK_REPLY_FAILURE_BODY: String =
    "Không gửi được trả lời nhanh. Mở Kề Bên để thử lại."
private const val QUICK_REPLY_LOCKED_BODY: String =
    "Mở khóa Kề Bên để trả lời tin nhắn."
private const val REPLY_ERROR_SUFFIX: String = ".reply_err"
private const val STUDENT_ROLE: String = "student"

@Immutable
data class InAppMessageBanner(
    val id: String,
    val route: MessageNotificationRoute,
    val title: String,
    val body: String,
    val avatarInitial: String?,
    val isCase: Boolean,
)

private val notificationChannelsCreated = AtomicBoolean(false)

internal fun buildNotificationSoundUriString(packageName: String): String {
    return "${ContentResolver.SCHEME_ANDROID_RESOURCE}://$packageName/raw/$NOTIFY_RAW_RESOURCE_NAME"
}

internal fun buildNotificationSoundUri(packageName: String): Uri {
    return Uri.Builder()
        .scheme(ContentResolver.SCHEME_ANDROID_RESOURCE)
        .authority(packageName)
        .appendPath("raw")
        .appendPath(NOTIFY_RAW_RESOURCE_NAME)
        .build()
}

fun createNotificationChannels(context: Context) {
    if (notificationChannelsCreated.get()) {
        return
    }
    val appContext = context.applicationContext ?: context
    val notificationManager = runCatching {
        appContext.getSystemService(NotificationManager::class.java)
    }.getOrNull() ?: return
    if (!notificationChannelsCreated.compareAndSet(false, true)) {
        return
    }

    val soundUri = buildNotificationSoundUri(appContext.packageName)
    val soundAttributes = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_NOTIFICATION)
        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
        .build()

    val messagesSoundChannel = NotificationChannel(
        CHANNEL_MESSAGES_SOUND,
        "Tin nhắn",
        NotificationManager.IMPORTANCE_HIGH,
    ).apply {
        description = "Thông báo tin nhắn và phản hồi có âm thanh"
        lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        setSound(soundUri, soundAttributes)
        enableVibration(true)
        setShowBadge(true)
    }

    val messagesSilentChannel = NotificationChannel(
        CHANNEL_MESSAGES_SILENT,
        "Tin nhắn (im lặng)",
        NotificationManager.IMPORTANCE_DEFAULT,
    ).apply {
        description = "Thông báo tin nhắn và phản hồi không phát âm thanh"
        lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        setSound(null, null)
        enableVibration(false)
        setShowBadge(true)
    }

    val dailyReminderChannel = NotificationChannel(
        CHANNEL_DAILY_REMINDER,
        "Nhắc nhở hằng ngày",
        NotificationManager.IMPORTANCE_DEFAULT,
    ).apply {
        description = "Lời nhắc nhẹ nhàng mỗi ngày"
        lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        setShowBadge(false)
    }

    val created = runCatching {
        runCatching {
            notificationManager.deleteNotificationChannel(LEGACY_CHANNEL_MESSAGES_SOUND)
        }
        notificationManager.createNotificationChannels(
            listOf(
                messagesSoundChannel,
                messagesSilentChannel,
                dailyReminderChannel,
            ),
        )
    }.isSuccess
    if (!created) {
        notificationChannelsCreated.set(false)
    }
}

internal fun canPostSystemNotifications(context: Context): Boolean {
    val appContext = context.applicationContext ?: context
    return runCatching {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val permissionState = ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.POST_NOTIFICATIONS,
            )
            if (permissionState != PackageManager.PERMISSION_GRANTED) {
                return@runCatching false
            }
        }
        NotificationManagerCompat.from(appContext).areNotificationsEnabled()
    }.getOrDefault(false)
}

fun parseNotificationRoute(intent: Intent?): MessageNotificationRoute? {
    if (intent == null) {
        return null
    }
    val routeExtras = hashMapOf<String, Any?>(
        MessageNotificationRoute.kindKey to intent.getStringExtra(MessageNotificationRoute.kindKey),
        MessageNotificationRoute.targetIdKey to intent.getStringExtra(MessageNotificationRoute.targetIdKey),
        MessageNotificationRoute.userIdKey to intent.getStringExtra(MessageNotificationRoute.userIdKey),
    )
    return MessageNotificationRoute.fromRouteExtras(routeExtras)
}

@Stable
class MessageNotificationCenter private constructor(
    context: Context?,
    private val apiProvider: () -> APIClient,
    private val soundPlayer: NotificationSoundPlayer,
    private val scope: CoroutineScope,
    dataStoreOverride: DataStore<Preferences>?,
    private val secureStore: SecureKeyValueStore?,
    private val storedSessionLoader: (() -> AuthSession?)?,
    private val permissionChecker: (() -> Boolean)?,
    private val foregroundChecker: (() -> Boolean)?,
    private val notificationDeliverer: ((MessageNotificationPayload, Boolean, Boolean, Boolean) -> Unit)?,
    private val notificationTagCanceller: ((String) -> Unit)?,
    private val notificationTagAndIdCanceller: ((String, Int) -> Unit)?,
    private val friendNotificationsCanceller: (() -> Unit)?,
    private val allNotificationsCanceller: (() -> Unit)?,
    private val backgroundRefreshHandler: ((Boolean) -> Unit)?,
    @Suppress("UNUSED_PARAMETER") lazyApiMarker: Unit,
) {
    constructor(
        context: Context,
        api: APIClient,
        soundPlayer: NotificationSoundPlayer,
        scope: CoroutineScope,
        secureStore: SecureKeyValueStore = AndroidKeystoreKeyValueStore(context.applicationContext ?: context),
    ) : this(
        context = context,
        apiProvider = { api },
        soundPlayer = soundPlayer,
        scope = scope,
        dataStoreOverride = null,
        secureStore = secureStore,
        storedSessionLoader = null,
        permissionChecker = null,
        foregroundChecker = null,
        notificationDeliverer = null,
        notificationTagCanceller = null,
        notificationTagAndIdCanceller = null,
        friendNotificationsCanceller = null,
        allNotificationsCanceller = null,
        backgroundRefreshHandler = null,
        lazyApiMarker = Unit,
    )

    internal constructor(
        context: Context,
        apiProvider: () -> APIClient,
        soundPlayer: NotificationSoundPlayer,
        scope: CoroutineScope,
        secureStore: SecureKeyValueStore = AndroidKeystoreKeyValueStore(context.applicationContext ?: context),
    ) : this(
        context = context,
        apiProvider = apiProvider,
        soundPlayer = soundPlayer,
        scope = scope,
        dataStoreOverride = null,
        secureStore = secureStore,
        storedSessionLoader = null,
        permissionChecker = null,
        foregroundChecker = null,
        notificationDeliverer = null,
        notificationTagCanceller = null,
        notificationTagAndIdCanceller = null,
        friendNotificationsCanceller = null,
        allNotificationsCanceller = null,
        backgroundRefreshHandler = null,
        lazyApiMarker = Unit,
    )

    internal constructor(
        dataStore: DataStore<Preferences>,
        apiProvider: () -> APIClient,
        soundPlayer: NotificationSoundPlayer,
        scope: CoroutineScope,
        secureStore: SecureKeyValueStore? = null,
        storedSessionLoader: (() -> AuthSession?)? = null,
        permissionChecker: (() -> Boolean)? = { true },
        foregroundChecker: (() -> Boolean)? = { false },
        notificationDeliverer: ((MessageNotificationPayload, Boolean, Boolean, Boolean) -> Unit)? = null,
        notificationTagCanceller: ((String) -> Unit)? = null,
        notificationTagAndIdCanceller: ((String, Int) -> Unit)? = null,
        friendNotificationsCanceller: (() -> Unit)? = null,
        allNotificationsCanceller: (() -> Unit)? = null,
        backgroundRefreshHandler: ((Boolean) -> Unit)? = {},
    ) : this(
        context = null,
        apiProvider = apiProvider,
        soundPlayer = soundPlayer,
        scope = scope,
        dataStoreOverride = dataStore,
        secureStore = secureStore,
        storedSessionLoader = storedSessionLoader,
        permissionChecker = permissionChecker,
        foregroundChecker = foregroundChecker,
        notificationDeliverer = notificationDeliverer,
        notificationTagCanceller = notificationTagCanceller,
        notificationTagAndIdCanceller = notificationTagAndIdCanceller,
        friendNotificationsCanceller = friendNotificationsCanceller,
        allNotificationsCanceller = allNotificationsCanceller,
        backgroundRefreshHandler = backgroundRefreshHandler,
        lazyApiMarker = Unit,
    )

    private val appContext: Context? = context?.applicationContext ?: context
    private val dataStore: DataStore<Preferences> =
        dataStoreOverride ?: requireNotNull(appContext).notificationPreferencesDataStore
    private val stateLock = Any()
    private val nonceLock = Any()
    private val hydrationMutex = Mutex()
    private val persistWriteMutex = Mutex()
    private val workManagerMutex = Mutex()
    private val notificationSystemMutex = Mutex()

    @Volatile
    private var cachedIntentNonce: String? = null

    private val _isEnabled = MutableStateFlow(false)
    val isEnabled: StateFlow<Boolean> = _isEnabled.asStateFlow()

    private val _isInAppTrackingEnabled = MutableStateFlow(false)
    val isInAppTrackingEnabled: StateFlow<Boolean> = _isInAppTrackingEnabled.asStateFlow()

    private val _isPermissionGranted = MutableStateFlow(false)
    val isPermissionGranted: StateFlow<Boolean> = _isPermissionGranted.asStateFlow()

    private val _isPermissionDenied = MutableStateFlow(false)
    val isPermissionDenied: StateFlow<Boolean> = _isPermissionDenied.asStateFlow()

    private val _isSoundEnabled = MutableStateFlow(true)
    val isSoundEnabled: StateFlow<Boolean> = _isSoundEnabled.asStateFlow()

    private val _isDiscreetEnabled = MutableStateFlow(false)
    val isDiscreetEnabled: StateFlow<Boolean> = _isDiscreetEnabled.asStateFlow()

    private val _unreadFriendIds = MutableStateFlow<Set<String>>(emptySet())
    val unreadFriendIds: StateFlow<Set<String>> = _unreadFriendIds.asStateFlow()

    private val _unreadCaseIds = MutableStateFlow<Set<String>>(emptySet())
    val unreadCaseIds: StateFlow<Set<String>> = _unreadCaseIds.asStateFlow()

    private val _unreadFriendCount = MutableStateFlow(0)
    val unreadFriendCount: StateFlow<Int> = _unreadFriendCount.asStateFlow()

    private val _unreadCaseCount = MutableStateFlow(0)
    val unreadCaseCount: StateFlow<Int> = _unreadCaseCount.asStateFlow()

    private val _activeBanner = MutableStateFlow<InAppMessageBanner?>(null)
    val activeBanner: StateFlow<InAppMessageBanner?> = _activeBanner.asStateFlow()

    private val _pendingRoute = MutableStateFlow<MessageNotificationRoute?>(null)
    val pendingRoute: StateFlow<MessageNotificationRoute?> = _pendingRoute.asStateFlow()

    private val _caseEventNonce = MutableStateFlow(0)
    val caseEventNonce: StateFlow<Int> = _caseEventNonce.asStateFlow()

    private val _lastUpdatedCaseId = MutableStateFlow<String?>(null)
    val lastUpdatedCaseId: StateFlow<String?> = _lastUpdatedCaseId.asStateFlow()

    private val _requiresFriendsReconcile = MutableStateFlow(true)
    val requiresFriendsReconcile: StateFlow<Boolean> = _requiresFriendsReconcile.asStateFlow()

    private val _requiresCasesReconcile = MutableStateFlow(true)
    val requiresCasesReconcile: StateFlow<Boolean> = _requiresCasesReconcile.asStateFlow()

    private val _dailyReminderEnabled = MutableStateFlow(false)
    val dailyReminderEnabled: StateFlow<Boolean> = _dailyReminderEnabled.asStateFlow()

    private val _dailyReminderHour = MutableStateFlow(DEFAULT_DAILY_REMINDER_HOUR)
    val dailyReminderHour: StateFlow<Int> = _dailyReminderHour.asStateFlow()

    private val _dailyReminderMinute = MutableStateFlow(DEFAULT_DAILY_REMINDER_MINUTE)
    val dailyReminderMinute: StateFlow<Int> = _dailyReminderMinute.asStateFlow()

    val totalUnreadCount: Int
        get() = _unreadFriendIds.value.size + _unreadCaseIds.value.size

    val hasFriendsBaseline: Boolean
        get() = synchronized(stateLock) { tracker.snapshot.hasFriendsBaseline }

    val hasCasesBaseline: Boolean
        get() = synchronized(stateLock) { tracker.snapshot.hasCasesBaseline }

    val isSyncInProgress: Boolean
        get() = synchronized(stateLock) { isSyncing }

    fun isFriendUnreadFlow(friendshipId: String): Flow<Boolean> =
        unreadFriendIds
            .map { ids -> friendshipId in ids }
            .distinctUntilChanged()

    fun isCaseUnreadFlow(caseId: String): Flow<Boolean> =
        unreadCaseIds
            .map { ids -> caseId in ids }
            .distinctUntilChanged()

    private var hasConfiguredLaunch: Boolean = false
    private var boundUserId: String? = null
    private var boundSession: AuthSession? = null
    private var bindGeneration: Long = 0L
    private var pendingHydrationGeneration: Long? = null
    private var tracker: MessageNotificationTracker = MessageNotificationTracker()
    private var activeThread: MessageThreadKey? = null
    private var isPasscodeLocked: Boolean = true
    private var passcodeLockEpoch: Long = 0L
    private var activeBannerMessageId: String? = null
    private var isSyncing: Boolean = false
    private var inFlightSyncDeferred: CompletableDeferred<MessageSyncOutcome?>? = null
    private var lastSyncStartedAtElapsedMs: Long = Long.MIN_VALUE
    private var syncEpoch: Long = 0L
    private var needsFriendsReconcile: Boolean = true
    private var friendsReconcileEpoch: Long = 0L
    private var needsCasesReconcile: Boolean = true
    private var casesReconcileEpoch: Long = 0L

    private var persistGeneration: Long = 0L
    private var persistDebounceJob: Job? = null
    private var pendingPersistSnapshot: MessageNotificationSnapshot? = null
    private var pendingPersistUserId: String? = null
    private var pendingPersistJob: Job? = null
    private val latestAppliedGenerationByKey = HashMap<String, Long>()
    private var backgroundRefreshGeneration: Long = 0L
    private var dailyReminderMutationEpoch: Long = 0L
    private var dailyReminderHydrated: Boolean = false

    private var cachedPreferences: Preferences? = null
    private val enabledPreferenceOverrides = HashMap<String, Boolean?>()
    private val promptedOverrides = HashMap<String, Boolean>()
    private var dailyReminderMutatedInSession: Boolean = false
    private var processForegroundState: Boolean? = null

    private val processLifecycleObserver = object : DefaultLifecycleObserver {
        override fun onStart(owner: LifecycleOwner) {
            synchronized(stateLock) {
                processForegroundState = true
            }
            refreshPermissionState()
        }

        override fun onStop(owner: LifecycleOwner) {
            synchronized(stateLock) {
                processForegroundState = false
            }
            flushSnapshot()
        }
    }

    fun configureOnLaunch() {
        val shouldConfigure = synchronized(stateLock) {
            if (hasConfiguredLaunch) {
                false
            } else {
                hasConfiguredLaunch = true
                true
            }
        }
        if (!shouldConfigure) {
            return
        }

        activeInstanceRef.set(this)
        attachProcessLifecycleObserver()

        scope.launch(Dispatchers.IO) {
            appContext?.let(::createNotificationChannels)
            loadExistingIntentNonce()
            refreshPermissionStateInternal()
            val prefs = loadPreferencesIfNeeded()
            applyDailyReminderFromPreferencesIfUntouched(prefs)
            ensureHydratedForCurrentUser()
        }
    }

    fun asAppNotificationCoordinator(): AppNotificationCoordinator =
        object : AppNotificationCoordinator {
            override val isEnabled: Boolean
                get() = this@MessageNotificationCenter.isEnabled.value

            override val isInAppTrackingEnabled: Boolean
                get() = this@MessageNotificationCenter.isInAppTrackingEnabled.value

            override val hasFriendsBaseline: Boolean
                get() = this@MessageNotificationCenter.hasFriendsBaseline

            override val hasCasesBaseline: Boolean
                get() = this@MessageNotificationCenter.hasCasesBaseline

            override val isSyncInProgress: Boolean
                get() = this@MessageNotificationCenter.isSyncInProgress

            override val requiresFriendsReconcile: Boolean
                get() = this@MessageNotificationCenter.requiresFriendsReconcile.value

            override val requiresCasesReconcile: Boolean
                get() = this@MessageNotificationCenter.requiresCasesReconcile.value

            override fun bindSession(session: AuthSession?) {
                this@MessageNotificationCenter.bindSession(session)
            }

            override fun syncUserPreferences(prefs: UserPreferences) {
                this@MessageNotificationCenter.syncUserPreferences(prefs)
            }

            override fun setPasscodeLocked(locked: Boolean) {
                this@MessageNotificationCenter.setPasscodeLocked(locked)
            }

            override fun clearForSignOut(userId: String?) {
                this@MessageNotificationCenter.clearForSignOut(userId)
            }

            override fun requestFriendsReconcile() {
                this@MessageNotificationCenter.requestFriendsReconcile()
            }

            override fun requestCasesReconcile() {
                this@MessageNotificationCenter.requestCasesReconcile()
            }

            override suspend fun awaitInFlightSync(): MessageSyncOutcome? =
                this@MessageNotificationCenter.awaitInFlightSync()

            override suspend fun handleRealtimeFriendMessage(
                message: FriendMessage,
                friendshipId: String,
                userId: String,
            ) {
                this@MessageNotificationCenter.handleRealtimeFriendMessage(
                    message = message,
                    friendshipId = friendshipId,
                    userId = userId,
                )
            }

            override suspend fun handleRealtimeFriendMessageRecalled(
                friendshipId: String,
                messageId: String?,
                isLatestMessage: Boolean,
                userId: String,
            ) {
                this@MessageNotificationCenter.handleRealtimeFriendMessageRecalled(
                    friendshipId = friendshipId,
                    messageId = messageId,
                    isLatestMessage = isLatestMessage,
                    userId = userId,
                )
            }

            override suspend fun handleRealtimeFriendshipRemoved(
                friendshipId: String,
                userId: String,
            ) {
                this@MessageNotificationCenter.handleRealtimeFriendshipRemoved(
                    friendshipId = friendshipId,
                    userId = userId,
                )
            }

            override suspend fun handleRealtimeCaseEvent(
                event: CaseSseEvent,
                session: AuthSession,
                api: APIClient,
            ) {
                this@MessageNotificationCenter.handleRealtimeCaseEvent(
                    event = event,
                    session = session,
                    api = api,
                )
            }

            override suspend fun syncNow(
                api: APIClient,
                session: AuthSession,
                force: Boolean,
                skipFriendsFetch: Boolean,
                skipCasesFetch: Boolean,
                casesProvider: (suspend () -> List<CaseItem>)?,
                onAuthError: ((ApiError) -> Unit)?,
            ): MessageSyncOutcome = this@MessageNotificationCenter.syncNow(
                session = session,
                force = force,
                skipFriends = skipFriendsFetch,
                skipCases = skipCasesFetch,
                casesProvider = casesProvider,
                onAuthError = onAuthError,
                api = api,
            )
        }

    fun syncUserPreferences(prefs: UserPreferences) {
        _isSoundEnabled.value = prefs.isNotificationSoundEnabled
        _isDiscreetEnabled.value = prefs.isDiscreetNotificationsEnabled
    }

    fun setPasscodeLocked(locked: Boolean) {
        synchronized(stateLock) {
            if (locked && !isPasscodeLocked) {
                passcodeLockEpoch += 1L
            }
            isPasscodeLocked = locked
        }
        if (locked) {
            dismissBanner()
            scope.launch(Dispatchers.IO) {
                cancelActiveNotificationsOnPasscodeLock()
            }
        }
    }

    private fun isEffectiveDiscreetLocked(): Boolean =
        _isDiscreetEnabled.value || isPasscodeLocked

    fun bindSession(session: AuthSession?) {
        val studentSession = session?.takeIf { it.role == STUDENT_ROLE }
        if (studentSession != null) {
            syncUserPreferences(studentSession.prefs)
        } else {
            _isSoundEnabled.value = true
            _isDiscreetEnabled.value = false
        }

        val nextUserId = studentSession?.userId
        var flushNeeded = false
        var deferredToCancel: CompletableDeferred<MessageSyncOutcome?>? = null
        var shouldLaunchHydration = false
        var shouldClearNotifications = false

        synchronized(stateLock) {
            if (nextUserId == boundUserId) {
                boundSession = if (nextUserId != null) session else null
                return
            }

            flushNeeded = pendingPersistSnapshot != null && pendingPersistUserId != null
            syncEpoch += 1L
            needsFriendsReconcile = true
            friendsReconcileEpoch += 1L
            needsCasesReconcile = true
            casesReconcileEpoch += 1L
            bindGeneration += 1L
            boundUserId = nextUserId
            boundSession = if (nextUserId != null) session else null
            activeThread = null
            isSyncing = false
            deferredToCancel = inFlightSyncDeferred
            inFlightSyncDeferred = null
            lastSyncStartedAtElapsedMs = Long.MIN_VALUE

            if (nextUserId == null) {
                pendingHydrationGeneration = null
                tracker = MessageNotificationTracker()
                publishUnreadStateLocked()
                _isEnabled.value = false
                _isInAppTrackingEnabled.value = false
                _isPermissionDenied.value = false
                _pendingRoute.value = null
                updateRequiresFriendsReconcileLocked()
                updateRequiresCasesReconcileLocked()
                shouldClearNotifications = true
            } else {
                val existingRoute = _pendingRoute.value
                if (existingRoute != null && existingRoute.userId != nextUserId) {
                    _pendingRoute.value = null
                }
                pendingHydrationGeneration = bindGeneration
                tracker = MessageNotificationTracker()
                publishUnreadStateLocked()
                _isInAppTrackingEnabled.value = readEnabledPreferenceLocked(nextUserId) != false
                updateRequiresFriendsReconcileLocked()
                updateRequiresCasesReconcileLocked()
                shouldLaunchHydration = true
            }
        }

        dismissBanner()
        deferredToCancel?.complete(null)
        if (flushNeeded) {
            flushSnapshot()
        }
        if (shouldClearNotifications) {
            cancelBackgroundRefresh()
            scope.launch(Dispatchers.IO) {
                cancelAllActiveMessageNotifications()
            }
            return
        }
        if (shouldLaunchHydration) {
            scope.launch(Dispatchers.IO) {
                ensureHydratedForCurrentUser()
            }
        }
    }

    fun setActiveThread(thread: MessageThreadKey?) {
        val shouldDismissBanner = synchronized(stateLock) {
            activeThread = thread
            thread != null && _activeBanner.value?.route?.thread == thread
        }
        if (shouldDismissBanner) {
            dismissBanner()
        }
        if (thread != null) {
            val tag = thread.notificationIdentifier
            scope.launch(Dispatchers.IO) {
                cancelNotificationTag(tag)
            }
        }
    }

    fun clearActiveThread(ifMatching: MessageThreadKey) {
        synchronized(stateLock) {
            if (activeThread == ifMatching) {
                activeThread = null
            }
        }
    }

    fun requestFriendsReconcile() {
        synchronized(stateLock) {
            needsFriendsReconcile = true
            friendsReconcileEpoch += 1L
            updateRequiresFriendsReconcileLocked()
        }
    }

    fun requestCasesReconcile() {
        synchronized(stateLock) {
            needsCasesReconcile = true
            casesReconcileEpoch += 1L
            updateRequiresCasesReconcileLocked()
        }
    }

    suspend fun awaitInFlightSync(): MessageSyncOutcome? {
        val activeDeferred = synchronized(stateLock) {
            if (isSyncing) inFlightSyncDeferred else null
        } ?: return null
        return activeDeferred.await()
    }

    suspend fun syncNow(
        session: AuthSession,
        force: Boolean = false,
        skipFriends: Boolean = false,
        skipCases: Boolean = false,
        casesProvider: (suspend () -> List<CaseItem>)? = null,
        onAuthError: ((ApiError) -> Unit)? = null,
        api: APIClient = apiProvider(),
    ): MessageSyncOutcome {
        if (session.role != STUDENT_ROLE) {
            return MessageSyncOutcome.Skipped
        }
        val currentBoundId = synchronized(stateLock) { boundUserId }
        if (currentBoundId != session.userId) {
            bindSession(session)
        }
        ensureHydratedForSession(session.userId)

        val expectedUserId = session.userId
        val startState = synchronized(stateLock) {
            if (boundUserId != expectedUserId || !_isInAppTrackingEnabled.value || isSyncing) {
                return MessageSyncOutcome.Skipped
            }
            val shouldFetchFriends = !skipFriends || needsFriendsReconcile || !tracker.snapshot.hasFriendsBaseline
            val shouldFetchCases = !skipCases || needsCasesReconcile || !tracker.snapshot.hasCasesBaseline
            if (!shouldFetchFriends && !shouldFetchCases) {
                return MessageSyncOutcome.Skipped
            }
            val nowElapsedMs = monotonicElapsedMs()
            if (
                !force &&
                lastSyncStartedAtElapsedMs != Long.MIN_VALUE &&
                nowElapsedMs - lastSyncStartedAtElapsedMs < MINIMUM_FOREGROUND_SYNC_GAP_MS
            ) {
                return MessageSyncOutcome.Skipped
            }
            isSyncing = true
            lastSyncStartedAtElapsedMs = nowElapsedMs
            val deferred = CompletableDeferred<MessageSyncOutcome?>()
            inFlightSyncDeferred = deferred
            SyncStartState(
                epochAtStart = syncEpoch,
                reconcileEpochAtStart = friendsReconcileEpoch,
                casesReconcileEpochAtStart = casesReconcileEpoch,
                shouldFetchFriends = shouldFetchFriends,
                shouldFetchCases = shouldFetchCases,
                previousSnapshot = tracker.snapshot,
                deferred = deferred,
            )
        }

        var finalOutcome: MessageSyncOutcome = MessageSyncOutcome.Skipped
        try {
            val fetched = coroutineScope {
                val friendsDeferred = if (startState.shouldFetchFriends) {
                    async { fetchFriendsSafe(api, session) }
                } else {
                    null
                }
                val casesDeferred = if (startState.shouldFetchCases) {
                    async { fetchCasesSafe(api, session, casesProvider) }
                } else {
                    null
                }
                friendsDeferred?.await() to casesDeferred?.await()
            }
            val friendsOutcome = fetched.first
            val casesOutcome = fetched.second

            if (!isSyncStillValid(expectedUserId, startState.epochAtStart)) {
                return MessageSyncOutcome.Skipped
            }

            var hadAnySuccess = false
            var friendsFetchedSuccessfully = false
            var friendDetailsHadFailure = false
            var casesFetchedSuccessfully = false
            var caseDetailsHadFailure = false
            var friendsList: List<FriendEntry>? = null
            var casesList: List<CaseItem>? = null

            if (friendsOutcome != null) {
                friendsOutcome.fold(
                    onSuccess = { friends ->
                        hadAnySuccess = true
                        friendsFetchedSuccessfully = true
                        friendsList = friends
                    },
                    onFailure = { error ->
                        if (error is ApiError) {
                            onAuthError?.invoke(error)
                            if (!isSyncStillValid(expectedUserId, startState.epochAtStart)) {
                                return MessageSyncOutcome.Skipped
                            }
                        }
                    },
                )
            }

            if (casesOutcome != null) {
                casesOutcome.fold(
                    onSuccess = { cases ->
                        hadAnySuccess = true
                        casesFetchedSuccessfully = true
                        casesList = cases
                    },
                    onFailure = { error ->
                        if (error is ApiError) {
                            onAuthError?.invoke(error)
                            if (!isSyncStillValid(expectedUserId, startState.epochAtStart)) {
                                return MessageSyncOutcome.Skipped
                            }
                        }
                    },
                )
            }

            val reconcileBatch = synchronized(stateLock) {
                if (boundUserId != expectedUserId || syncEpoch != startState.epochAtStart || !_isInAppTrackingEnabled.value) {
                    null
                } else {
                    val currentActiveThread = activeThread
                    val removedTags = ArrayList<String>()
                    var nextHasMoreChangedFriends = false
                    var nextChangedFriendIds: List<String> = emptyList()
                    var nextFriendMap: Map<String, FriendEntry> = emptyMap()
                    var nextHasMoreChangedCases = false
                    var nextChangedCaseIds: List<String> = emptyList()

                    val loadedFriends = friendsList
                    if (loadedFriends != null) {
                        val result = tracker.reconcileFriends(loadedFriends, activeThread = currentActiveThread)
                        for (prunedId in result.prunedFriendIds) {
                            removedTags.add(MessageThreadKey.Friend(prunedId).notificationIdentifier)
                        }
                        nextHasMoreChangedFriends = result.changedFriendIds.size > MAX_DETAIL_CHECKS_PER_SYNC
                        nextChangedFriendIds = result.changedFriendIds.take(MAX_DETAIL_CHECKS_PER_SYNC)
                        if (nextChangedFriendIds.isNotEmpty()) {
                            nextFriendMap = loadedFriends.associateBy { entry -> entry.friendshipId }
                        }
                    }

                    val loadedCases = casesList
                    if (loadedCases != null) {
                        val result = tracker.reconcileCases(loadedCases, activeThread = currentActiveThread)
                        for (prunedId in result.prunedCaseIds) {
                            removedTags.add(MessageThreadKey.CaseThread(prunedId).notificationIdentifier)
                        }
                        nextHasMoreChangedCases = result.changedCaseIds.size > MAX_DETAIL_CHECKS_PER_SYNC
                        nextChangedCaseIds = result.changedCaseIds.take(MAX_DETAIL_CHECKS_PER_SYNC)
                    }

                    SyncReconcileBatch(
                        notificationIdsToRemove = removedTags,
                        hasMoreChangedFriends = nextHasMoreChangedFriends,
                        changedFriendIds = nextChangedFriendIds,
                        friendMap = nextFriendMap,
                        hasMoreChangedCases = nextHasMoreChangedCases,
                        changedCaseIds = nextChangedCaseIds,
                    )
                }
            } ?: return MessageSyncOutcome.Skipped

            val fetchedFriendDetails = ArrayList<Pair<String, FriendMessagesResponse>>()
            val fetchedCaseDetails = ArrayList<Pair<String, CaseDetail>>()

            if (reconcileBatch.changedFriendIds.isNotEmpty() || reconcileBatch.changedCaseIds.isNotEmpty()) {
                val detailSemaphore = Semaphore(MAX_CONCURRENT_DETAIL_FETCHES)
                val detailResults = coroutineScope {
                    val friendDetailsDeferred = async {
                        fetchFriendDetailsSafe(reconcileBatch.changedFriendIds, api, session, detailSemaphore)
                    }
                    val caseDetailsDeferred = async {
                        fetchCaseDetailsSafe(reconcileBatch.changedCaseIds, api, session, detailSemaphore)
                    }
                    friendDetailsDeferred.await() to caseDetailsDeferred.await()
                }

                if (!isSyncStillValid(expectedUserId, startState.epochAtStart)) {
                    return MessageSyncOutcome.Skipped
                }

                for ((friendshipId, result) in detailResults.first) {
                    result.fold(
                        onSuccess = { response ->
                            fetchedFriendDetails.add(friendshipId to response)
                        },
                        onFailure = { error ->
                            friendDetailsHadFailure = true
                            if (error is ApiError) {
                                onAuthError?.invoke(error)
                                if (!isSyncStillValid(expectedUserId, startState.epochAtStart)) {
                                    return MessageSyncOutcome.Skipped
                                }
                            }
                        },
                    )
                }

                for ((caseId, result) in detailResults.second) {
                    result.fold(
                        onSuccess = { detail ->
                            fetchedCaseDetails.add(caseId to detail)
                        },
                        onFailure = { error ->
                            caseDetailsHadFailure = true
                            if (error is ApiError) {
                                onAuthError?.invoke(error)
                                if (!isSyncStillValid(expectedUserId, startState.epochAtStart)) {
                                    return MessageSyncOutcome.Skipped
                                }
                            }
                        },
                    )
                }
            }

            if (!currentCoroutineContext().isActive) {
                return MessageSyncOutcome.Skipped
            }

            val commitResult = synchronized(stateLock) {
                if (boundUserId != expectedUserId || syncEpoch != startState.epochAtStart || !_isInAppTrackingEnabled.value) {
                    null
                } else {
                    val currentActiveThread = activeThread
                    val isDiscreet = isEffectiveDiscreetLocked()
                    val routesToNotify = ArrayList<Pair<MessageNotificationRoute, MessageNotificationPayload>>()

                    for ((friendshipId, response) in fetchedFriendDetails) {
                        val latest = response.messages.lastOrNull()
                        val lastMessageAt = response.friendship.lastMessageAt
                            ?: reconcileBatch.friendMap[friendshipId]?.lastMessageAt
                        val shouldNotify = tracker.applyLatestFriendMessage(
                            message = latest,
                            friendshipId = friendshipId,
                            lastMessageAt = lastMessageAt,
                            activeThread = currentActiveThread,
                        )
                        if (shouldNotify) {
                            val route = MessageNotificationRoute(
                                userId = expectedUserId,
                                thread = MessageThreadKey.Friend(friendshipId),
                            )
                            val payload = MessageNotificationPayload.make(
                                route = route,
                                senderName = latest?.senderName ?: reconcileBatch.friendMap[friendshipId]?.displayName,
                                messageBody = latest?.body,
                                isRecalled = latest?.recalled == true,
                                isDiscreet = isDiscreet,
                                serverTimestamp = lastMessageAt ?: latest?.createdAt,
                                messageId = latest?.id,
                            )
                            routesToNotify.add(route to payload)
                        }
                    }

                    for ((caseId, detail) in fetchedCaseDetails) {
                        val shouldNotify = tracker.applyCaseDetail(
                            detail = detail,
                            activeThread = currentActiveThread,
                        )
                        if (shouldNotify) {
                            val route = MessageNotificationRoute(
                                userId = expectedUserId,
                                thread = MessageThreadKey.CaseThread(caseId),
                            )
                            val payload = MessageNotificationPayload.make(
                                route = route,
                                isDiscreet = isDiscreet,
                                serverTimestamp = detail.caseItem.updatedAt,
                                messageId = tracker.snapshot.lastNotifiedCaseMessageId[caseId],
                            )
                            routesToNotify.add(route to payload)
                        }
                    }

                    val reconciled = friendsFetchedSuccessfully &&
                        !friendDetailsHadFailure &&
                        !reconcileBatch.hasMoreChangedFriends &&
                        friendsReconcileEpoch == startState.reconcileEpochAtStart
                    if (reconciled) {
                        needsFriendsReconcile = false
                    }
                    updateRequiresFriendsReconcileLocked()

                    val reconciledCases = casesFetchedSuccessfully &&
                        !caseDetailsHadFailure &&
                        !reconcileBatch.hasMoreChangedCases &&
                        casesReconcileEpoch == startState.casesReconcileEpochAtStart
                    if (reconciledCases) {
                        needsCasesReconcile = false
                    }
                    updateRequiresCasesReconcileLocked()

                    publishUnreadStateLocked()
                    val currentSnapshot = tracker.snapshot
                    SyncCommitResult(
                        reconciledFriends = reconciled,
                        snapshotToPersist = currentSnapshot.takeIf { it !== startState.previousSnapshot },
                        routesToNotify = routesToNotify,
                        lockEpochAtCommit = passcodeLockEpoch,
                    )
                }
            } ?: return MessageSyncOutcome.Skipped

            if (commitResult.snapshotToPersist != null) {
                scheduleSnapshotPersist(snapshot = commitResult.snapshotToPersist, userId = expectedUserId)
            }

            if (reconcileBatch.notificationIdsToRemove.isNotEmpty()) {
                withContext(Dispatchers.IO) {
                    cancelNotificationTags(reconcileBatch.notificationIdsToRemove)
                }
            }

            for ((route, payload) in commitResult.routesToNotify) {
                presentIncomingNotification(
                    route = route,
                    payload = payload,
                    lockEpochAtCommit = commitResult.lockEpochAtCommit,
                )
            }

            val madeForwardFriendsPagination = friendsFetchedSuccessfully &&
                !friendDetailsHadFailure &&
                reconcileBatch.hasMoreChangedFriends
            val friendsFailed = startState.shouldFetchFriends &&
                (!friendsFetchedSuccessfully || friendDetailsHadFailure)
            val casesFailed = startState.shouldFetchCases &&
                (!casesFetchedSuccessfully || caseDetailsHadFailure)

            finalOutcome = MessageSyncOutcome(
                hadAnySuccess = hadAnySuccess,
                reconciledFriends = commitResult.reconciledFriends,
                hasMoreChangedFriends = madeForwardFriendsPagination,
                failed = !hadAnySuccess || friendsFailed || casesFailed,
            )
            return finalOutcome
        } finally {
            val outcomeToComplete = synchronized(stateLock) {
                val stillMatchingEpoch = syncEpoch == startState.epochAtStart
                if (stillMatchingEpoch) {
                    isSyncing = false
                }
                if (inFlightSyncDeferred === startState.deferred) {
                    inFlightSyncDeferred = null
                }
                if (stillMatchingEpoch) finalOutcome else null
            }
            startState.deferred.complete(outcomeToComplete)
        }
    }

    suspend fun handleRealtimeFriendMessage(
        message: FriendMessage,
        friendshipId: String,
        userId: String,
    ) {
        ensureHydratedForSession(userId)
        val commit = synchronized(stateLock) {
            if (!_isInAppTrackingEnabled.value || boundUserId != userId) {
                null
            } else {
                val previousSnapshot = tracker.snapshot
                val shouldNotify = tracker.applyLatestFriendMessage(
                    message = message,
                    friendshipId = friendshipId,
                    lastMessageAt = message.createdAt,
                    activeThread = activeThread,
                )
                val updatedSnapshot = tracker.snapshot
                publishUnreadStateLocked()
                val notificationTarget = if (shouldNotify) {
                    val route = MessageNotificationRoute(
                        userId = userId,
                        thread = MessageThreadKey.Friend(friendshipId),
                    )
                    val payload = MessageNotificationPayload.make(
                        route = route,
                        senderName = message.senderName,
                        messageBody = message.body,
                        isRecalled = message.recalled,
                        isDiscreet = isEffectiveDiscreetLocked(),
                        serverTimestamp = message.createdAt,
                        messageId = message.id,
                    )
                    route to payload
                } else {
                    null
                }
                RealtimeNotificationCommit(
                    snapshotToPersist = updatedSnapshot.takeIf { it !== previousSnapshot },
                    notificationTarget = notificationTarget,
                    lockEpochAtCommit = passcodeLockEpoch,
                )
            }
        } ?: return

        if (commit.snapshotToPersist != null) {
            scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = userId)
        }
        val target = commit.notificationTarget
        if (target != null) {
            presentIncomingNotification(
                route = target.first,
                payload = target.second,
                lockEpochAtCommit = commit.lockEpochAtCommit,
            )
        }
    }

    suspend fun handleRealtimeFriendMessageRecalled(
        friendshipId: String,
        messageId: String?,
        isLatestMessage: Boolean,
        userId: String,
    ) {
        ensureHydratedForSession(userId)
        val normalizedMessageId = messageId?.trim()?.ifEmpty { null }
        val commit = synchronized(stateLock) {
            if (boundUserId != userId) {
                null
            } else {
                val hadKnownLastNotified = tracker.snapshot.lastNotifiedFriendMessageId[friendshipId] != null
                val outcome = tracker.applyFriendMessageRecalled(
                    friendshipId = friendshipId,
                    messageId = normalizedMessageId,
                    isLatestMessage = isLatestMessage,
                )
                val snapshotToPersist = if (outcome.snapshotChanged) tracker.snapshot else null
                publishUnreadStateLocked()
                val banner = _activeBanner.value
                val shouldDismissCurrentBanner = if (
                    banner != null && banner.route.thread == MessageThreadKey.Friend(friendshipId)
                ) {
                    outcome.matchesNotifiedOrLatest ||
                        normalizedMessageId == null ||
                        activeBannerMessageId == null ||
                        activeBannerMessageId == normalizedMessageId
                } else {
                    false
                }
                val shouldRemoveDelivered = outcome.matchesNotifiedOrLatest ||
                    normalizedMessageId == null ||
                    !hadKnownLastNotified
                RecallCommit(
                    snapshotToPersist = snapshotToPersist,
                    shouldDismissBanner = shouldDismissCurrentBanner,
                    shouldRemoveDelivered = shouldRemoveDelivered,
                )
            }
        } ?: return

        if (commit.snapshotToPersist != null) {
            scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = userId)
        }
        if (commit.shouldDismissBanner) {
            dismissBanner()
        }
        if (commit.shouldRemoveDelivered) {
            val tag = MessageThreadKey.Friend(friendshipId).notificationIdentifier
            withContext(Dispatchers.IO) {
                cancelNotificationTag(tag)
            }
        }
    }

    suspend fun handleRealtimeFriendshipRemoved(
        friendshipId: String,
        userId: String,
    ) {
        ensureHydratedForSession(userId)
        val commit = synchronized(stateLock) {
            if (boundUserId != userId) {
                null
            } else {
                val shouldDismissCurrentBanner =
                    _activeBanner.value?.route?.thread == MessageThreadKey.Friend(friendshipId)
                val changed = tracker.removeFriendship(friendshipId)
                val snapshotToPersist = if (changed) {
                    publishUnreadStateLocked()
                    tracker.snapshot
                } else {
                    null
                }
                RemovalCommit(
                    changed = changed,
                    snapshotToPersist = snapshotToPersist,
                    shouldDismissBanner = shouldDismissCurrentBanner,
                )
            }
        } ?: return

        if (commit.shouldDismissBanner) {
            dismissBanner()
        }
        if (!commit.changed) {
            return
        }
        if (commit.snapshotToPersist != null) {
            scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = userId)
        }
        val tag = MessageThreadKey.Friend(friendshipId).notificationIdentifier
        withContext(Dispatchers.IO) {
            cancelNotificationTag(tag)
        }
    }

    suspend fun handleRealtimeCaseEvent(
        event: CaseSseEvent,
        session: AuthSession,
        api: APIClient = apiProvider(),
    ) {
        ensureHydratedForSession(session.userId)
        val matchesUser = synchronized(stateLock) { boundUserId == session.userId }
        if (!matchesUser) {
            return
        }

        val caseId = event.caseId?.trim().orEmpty()
        if (event.type == EVENT_RESYNC) {
            _lastUpdatedCaseId.value = null
            _caseEventNonce.update { current -> current + 1 }
            return
        }
        if (caseId.isNotEmpty()) {
            _lastUpdatedCaseId.value = caseId
        }
        _caseEventNonce.update { current -> current + 1 }

        if (caseId.isEmpty()) {
            return
        }

        if (event.type == EVENT_CASE_DELETED) {
            val deleteCommit = synchronized(stateLock) {
                if (!_isInAppTrackingEnabled.value || boundUserId != session.userId) {
                    null
                } else {
                    val removed = tracker.removeCase(caseId)
                    val snapshotToPersist = if (removed) {
                        publishUnreadStateLocked()
                        tracker.snapshot
                    } else {
                        null
                    }
                    val shouldDismissBanner =
                        _activeBanner.value?.route?.thread == MessageThreadKey.CaseThread(caseId)
                    RemovalCommit(
                        changed = removed,
                        snapshotToPersist = snapshotToPersist,
                        shouldDismissBanner = shouldDismissBanner,
                    )
                }
            } ?: return

            if (deleteCommit.snapshotToPersist != null) {
                scheduleSnapshotPersist(snapshot = deleteCommit.snapshotToPersist, userId = session.userId)
            }
            if (deleteCommit.shouldDismissBanner) {
                dismissBanner()
            }
            val tag = MessageThreadKey.CaseThread(caseId).notificationIdentifier
            withContext(Dispatchers.IO) {
                cancelNotificationTag(tag)
            }
            return
        }

        if (event.type != EVENT_CASE_MESSAGE || event.senderRole == STUDENT_ROLE) {
            return
        }
        val shouldFetchDetail = synchronized(stateLock) {
            _isInAppTrackingEnabled.value &&
                boundUserId == session.userId &&
                activeThread != MessageThreadKey.CaseThread(caseId)
        }
        if (!shouldFetchDetail) {
            return
        }

        val detail = try {
            api.caseDetail(id = caseId, auth = session)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            return
        }

        val commit = synchronized(stateLock) {
            if (!_isInAppTrackingEnabled.value || boundUserId != session.userId) {
                null
            } else {
                val previousSnapshot = tracker.snapshot
                val shouldNotify = tracker.applyCaseDetail(detail = detail, activeThread = activeThread)
                val updatedSnapshot = tracker.snapshot
                publishUnreadStateLocked()
                val notificationTarget = if (shouldNotify) {
                    val route = MessageNotificationRoute(
                        userId = session.userId,
                        thread = MessageThreadKey.CaseThread(caseId),
                    )
                    val payload = MessageNotificationPayload.make(
                        route = route,
                        isDiscreet = isEffectiveDiscreetLocked(),
                        serverTimestamp = detail.caseItem.updatedAt,
                        messageId = updatedSnapshot.lastNotifiedCaseMessageId[caseId],
                    )
                    route to payload
                } else {
                    null
                }
                RealtimeNotificationCommit(
                    snapshotToPersist = updatedSnapshot.takeIf { it !== previousSnapshot },
                    notificationTarget = notificationTarget,
                    lockEpochAtCommit = passcodeLockEpoch,
                )
            }
        } ?: return

        if (commit.snapshotToPersist != null) {
            scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = session.userId)
        }
        val target = commit.notificationTarget
        if (target != null) {
            presentIncomingNotification(
                route = target.first,
                payload = target.second,
                lockEpochAtCommit = commit.lockEpochAtCommit,
            )
        }
    }

    fun markFriendSeen(
        friendshipId: String,
        lastMessageAt: String? = null,
        latestMessageId: String? = null,
    ) {
        val (capturedUserId, pendingHydration) = synchronized(stateLock) {
            boundUserId to (boundUserId != null && pendingHydrationGeneration != null)
        }
        if (pendingHydration && capturedUserId != null) {
            scope.launch(Dispatchers.IO) {
                ensureHydratedForSession(capturedUserId)
                val matches = synchronized(stateLock) { boundUserId == capturedUserId }
                if (matches) {
                    applyMarkFriendSeenInternal(
                        friendshipId = friendshipId,
                        lastMessageAt = lastMessageAt,
                        latestMessageId = latestMessageId,
                        expectedUserId = capturedUserId,
                    )
                    cancelNotificationTag(MessageThreadKey.Friend(friendshipId).notificationIdentifier)
                }
            }
            return
        }
        applyMarkFriendSeenInternal(
            friendshipId = friendshipId,
            lastMessageAt = lastMessageAt,
            latestMessageId = latestMessageId,
            expectedUserId = capturedUserId,
        )
        val tag = MessageThreadKey.Friend(friendshipId).notificationIdentifier
        scope.launch(Dispatchers.IO) {
            cancelNotificationTag(tag)
        }
    }

    fun markCaseSeen(
        caseId: String,
        updatedAt: String? = null,
        latestIncomingMessageId: String? = null,
    ) {
        val (capturedUserId, pendingHydration) = synchronized(stateLock) {
            boundUserId to (boundUserId != null && pendingHydrationGeneration != null)
        }
        if (pendingHydration && capturedUserId != null) {
            scope.launch(Dispatchers.IO) {
                ensureHydratedForSession(capturedUserId)
                val matches = synchronized(stateLock) { boundUserId == capturedUserId }
                if (matches) {
                    applyMarkCaseSeenInternal(
                        caseId = caseId,
                        updatedAt = updatedAt,
                        latestIncomingMessageId = latestIncomingMessageId,
                        expectedUserId = capturedUserId,
                    )
                    cancelNotificationTag(MessageThreadKey.CaseThread(caseId).notificationIdentifier)
                }
            }
            return
        }
        applyMarkCaseSeenInternal(
            caseId = caseId,
            updatedAt = updatedAt,
            latestIncomingMessageId = latestIncomingMessageId,
            expectedUserId = capturedUserId,
        )
        val tag = MessageThreadKey.CaseThread(caseId).notificationIdentifier
        scope.launch(Dispatchers.IO) {
            cancelNotificationTag(tag)
        }
    }

    fun dismissBanner() {
        synchronized(stateLock) {
            activeBannerMessageId = null
            _activeBanner.value = null
        }
    }

    fun activateBanner(banner: InAppMessageBanner) {
        dismissBanner()
        _pendingRoute.value = banner.route
    }

    fun consumePendingRoute(userId: String): MessageThreadKey? {
        val route = synchronized(stateLock) {
            val current = _pendingRoute.value ?: return null
            _pendingRoute.value = null
            current
        }
        if (route.userId != userId) {
            return null
        }
        return route.thread
    }

    fun setPendingRoute(route: MessageNotificationRoute?) {
        if (route != null) {
            dismissBanner()
        }
        _pendingRoute.value = route
    }

    fun handleNotificationIntent(intent: Intent?): Boolean {
        if (intent == null) {
            return false
        }
        val route = parseNotificationRoute(intent) ?: return false
        val nonceCandidate = intent.getStringExtra(EXTRA_NOTIFICATION_NONCE)
            ?.takeIf { value -> value.isNotEmpty() }
            ?: return false
        val cachedExpected = cachedIntentNonce
        if (cachedExpected != null) {
            val matches = Pbkdf2Crypto.constantTimeEquals(
                nonceCandidate.toByteArray(Charsets.UTF_8),
                cachedExpected.toByteArray(Charsets.UTF_8),
            )
            if (!matches) {
                return false
            }
            setPendingRoute(route)
            return true
        }
        scope.launch(Dispatchers.IO) {
            if (verifyIntentNonce(nonceCandidate)) {
                setPendingRoute(route)
            }
        }
        return true
    }

    internal fun handleNotificationRouteWithNonce(
        route: MessageNotificationRoute?,
        nonceCandidate: String?,
    ): Boolean {
        if (route == null || !verifyIntentNonce(nonceCandidate)) {
            return false
        }
        setPendingRoute(route)
        return true
    }

    internal fun hasValidIntentNonce(intent: Intent?): Boolean {
        return verifyIntentNonce(intent?.getStringExtra(EXTRA_NOTIFICATION_NONCE))
    }

    internal fun verifyIntentNonce(candidate: String?): Boolean {
        val cleanCandidate = candidate?.takeIf { value -> value.isNotEmpty() }
            ?: return false
        val expected = loadExistingIntentNonce() ?: return false
        return Pbkdf2Crypto.constantTimeEquals(
            cleanCandidate.toByteArray(Charsets.UTF_8),
            expected.toByteArray(Charsets.UTF_8),
        )
    }

    internal fun stampNotificationIntent(intent: Intent): Intent {
        getOrCreateIntentNonce()?.let { nonce ->
            intent.putExtra(EXTRA_NOTIFICATION_NONCE, nonce)
        }
        return intent
    }

    internal fun getOrCreateIntentNonce(): String? {
        cachedIntentNonce?.let { existing -> return existing }
        synchronized(nonceLock) {
            cachedIntentNonce?.let { existing -> return existing }
            val store = secureStore
            if (store != null) {
                val loaded = try {
                    store.loadItem(NOTIFICATION_KEYSTORE_SERVICE, INTENT_NONCE_ACCOUNT)
                        ?.toString(Charsets.UTF_8)
                        ?.trim()
                        ?.takeIf { value -> value.isNotEmpty() }
                } catch (_: Exception) {
                    return null
                }
                if (loaded != null) {
                    cachedIntentNonce = loaded
                    return loaded
                }
                val freshNonce = Base64.getUrlEncoder()
                    .withoutPadding()
                    .encodeToString(AesGcmCrypto.generateRandomBytes(INTENT_NONCE_BYTES))
                return try {
                    store.saveItem(
                        freshNonce.toByteArray(Charsets.UTF_8),
                        NOTIFICATION_KEYSTORE_SERVICE,
                        INTENT_NONCE_ACCOUNT,
                    )
                    cachedIntentNonce = freshNonce
                    freshNonce
                } catch (_: Exception) {
                    null
                }
            }
            val freshNonce = Base64.getUrlEncoder()
                .withoutPadding()
                .encodeToString(AesGcmCrypto.generateRandomBytes(INTENT_NONCE_BYTES))
            cachedIntentNonce = freshNonce
            return freshNonce
        }
    }

    private fun loadExistingIntentNonce(): String? {
        cachedIntentNonce?.let { existing -> return existing }
        synchronized(nonceLock) {
            cachedIntentNonce?.let { existing -> return existing }
            val store = secureStore ?: return null
            val loaded = try {
                store.loadItem(NOTIFICATION_KEYSTORE_SERVICE, INTENT_NONCE_ACCOUNT)
                    ?.toString(Charsets.UTF_8)
                    ?.trim()
                    ?.takeIf { value -> value.isNotEmpty() }
            } catch (_: Exception) {
                null
            }
            if (loaded != null) {
                cachedIntentNonce = loaded
            }
            return loaded
        }
    }

    fun setNotificationsEnabled(
        enabled: Boolean,
        session: AuthSession? = null,
    ) {
        if (session != null && session.role == STUDENT_ROLE) {
            val currentBound = synchronized(stateLock) { boundUserId }
            if (currentBound != session.userId) {
                bindSession(session)
            }
        }
        val activeSession = synchronized(stateLock) { session ?: boundSession }
        val userId = synchronized(stateLock) { boundUserId ?: activeSession?.userId }
        if (userId == null || (activeSession != null && activeSession.role != STUDENT_ROLE)) {
            _isEnabled.value = false
            _isInAppTrackingEnabled.value = false
            _isPermissionDenied.value = false
            return
        }

        if (!enabled) {
            var deferredToCancel: CompletableDeferred<MessageSyncOutcome?>? = null
            var debounceToCancel: Job? = null
            val deleteGeneration = synchronized(stateLock) {
                syncEpoch += 1L
                isSyncing = false
                deferredToCancel = inFlightSyncDeferred
                inFlightSyncDeferred = null
                needsFriendsReconcile = true
                friendsReconcileEpoch += 1L
                needsCasesReconcile = true
                casesReconcileEpoch += 1L
                persistGeneration += 1L
                debounceToCancel = persistDebounceJob
                persistDebounceJob = null
                pendingPersistSnapshot = null
                pendingPersistUserId = null
                enabledPreferenceOverrides[userId] = false
                tracker = MessageNotificationTracker()
                publishUnreadStateLocked()
                updateRequiresFriendsReconcileLocked()
                updateRequiresCasesReconcileLocked()
                _isEnabled.value = false
                _isInAppTrackingEnabled.value = false
                _isPermissionDenied.value = false
                persistGeneration
            }
            debounceToCancel?.cancel()
            deferredToCancel?.complete(null)
            dismissBanner()
            cancelBackgroundRefresh()
            scope.launch(Dispatchers.IO) {
                cancelAllActiveMessageNotifications()
                writeEnabledAndDeleteSnapshot(
                    userId = userId,
                    enabled = false,
                    generation = deleteGeneration,
                )
            }
            return
        }

        val granted = checkSystemNotificationPermission()
        _isPermissionGranted.value = granted
        if (!granted) {
            synchronized(stateLock) {
                _isEnabled.value = false
                _isInAppTrackingEnabled.value = readEnabledPreferenceLocked(userId) != false
                _isPermissionDenied.value = true
            }
            return
        }

        synchronized(stateLock) {
            enabledPreferenceOverrides[userId] = true
            _isEnabled.value = true
            _isInAppTrackingEnabled.value = true
            _isPermissionDenied.value = false
        }
        scope.launch(Dispatchers.IO) {
            writeEnabledPreference(userId = userId, enabled = true)
            if (activeSession != null && activeSession.role == STUDENT_ROLE) {
                scheduleBackgroundRefreshIfNeeded(activeSession)
                syncNow(session = activeSession, force = true)
            }
        }
    }

    fun setDailyReminder(
        enabled: Boolean,
        hour: Int = DEFAULT_DAILY_REMINDER_HOUR,
        minute: Int = DEFAULT_DAILY_REMINDER_MINUTE,
    ) {
        val clampedHour = hour.coerceIn(0, 23)
        val clampedMinute = minute.coerceIn(0, 59)
        val mutationEpoch = synchronized(stateLock) {
            dailyReminderMutatedInSession = true
            dailyReminderMutationEpoch += 1L
            _dailyReminderEnabled.value = enabled
            _dailyReminderHour.value = clampedHour
            _dailyReminderMinute.value = clampedMinute
            dailyReminderMutationEpoch
        }
        scope.launch(Dispatchers.IO) {
            applyDailyReminderOnIo(
                enabled = enabled,
                hour = clampedHour,
                minute = clampedMinute,
                cancelNotification = false,
                expectedEpoch = mutationEpoch,
            )
        }
    }

    fun clearDailyReminder() {
        val currentHour: Int
        val currentMinute: Int
        val mutationEpoch = synchronized(stateLock) {
            dailyReminderMutatedInSession = true
            dailyReminderMutationEpoch += 1L
            _dailyReminderEnabled.value = false
            currentHour = _dailyReminderHour.value
            currentMinute = _dailyReminderMinute.value
            dailyReminderMutationEpoch
        }
        scope.launch(Dispatchers.IO) {
            applyDailyReminderOnIo(
                enabled = false,
                hour = currentHour,
                minute = currentMinute,
                cancelNotification = true,
                expectedEpoch = mutationEpoch,
            )
        }
    }

    fun clearForSignOut(userId: String? = null) {
        var targetUserId: String?
        var deferredToCancel: CompletableDeferred<MessageSyncOutcome?>?
        var debounceToCancel: Job?
        val clearGeneration = synchronized(stateLock) {
            targetUserId = userId ?: boundUserId
            syncEpoch += 1L
            bindGeneration += 1L
            pendingHydrationGeneration = null
            needsFriendsReconcile = true
            friendsReconcileEpoch += 1L
            needsCasesReconcile = true
            casesReconcileEpoch += 1L
            persistGeneration += 1L
            debounceToCancel = persistDebounceJob
            persistDebounceJob = null
            pendingPersistSnapshot = null
            pendingPersistUserId = null
            deferredToCancel = inFlightSyncDeferred
            inFlightSyncDeferred = null
            isSyncing = false
            lastSyncStartedAtElapsedMs = Long.MIN_VALUE
            boundUserId = null
            boundSession = null
            activeThread = null
            tracker = MessageNotificationTracker()
            publishUnreadStateLocked()
            updateRequiresFriendsReconcileLocked()
            updateRequiresCasesReconcileLocked()
            _isEnabled.value = false
            _isInAppTrackingEnabled.value = false
            _isPermissionDenied.value = false
            _pendingRoute.value = null
            if (!targetUserId.isNullOrEmpty()) {
                enabledPreferenceOverrides.remove(targetUserId)
                promptedOverrides.remove(targetUserId)
            }
            persistGeneration
        }

        debounceToCancel?.cancel()
        deferredToCancel?.complete(null)
        dismissBanner()
        cancelBackgroundRefresh()
        clearDailyReminder()

        val userIdToDelete = targetUserId
        scope.launch(Dispatchers.IO) {
            cancelAllActiveMessageNotifications()
            if (!userIdToDelete.isNullOrEmpty()) {
                deletePersistedUserState(userId = userIdToDelete, generation = clearGeneration)
            }
        }
    }

    fun playTestSound() {
        soundPlayer.play(
            kind = NotificationSoundKind.IN_APP_NOTIFY,
            isSoundEnabled = true,
            force = true,
        )
    }

    fun playIncomingPop() {
        soundPlayer.play(
            kind = NotificationSoundKind.INCOMING_POP,
            isSoundEnabled = _isSoundEnabled.value,
            force = false,
        )
    }

    fun playOutgoingSend() {
        soundPlayer.play(
            kind = NotificationSoundKind.OUTGOING_SEND,
            isSoundEnabled = _isSoundEnabled.value,
            force = false,
        )
    }

    fun shouldPromptPermissionForCurrentUser(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return false
        }
        val granted = checkSystemNotificationPermission()
        _isPermissionGranted.value = granted
        if (granted) {
            return false
        }
        return synchronized(stateLock) {
            val userId = boundUserId ?: return false
            val storedEnabled = readEnabledPreferenceLocked(userId)
            val alreadyPrompted = readPromptedFlagLocked(userId)
            storedEnabled == null && !alreadyPrompted
        }
    }

    fun markPermissionPrompted() {
        val userId = synchronized(stateLock) {
            val activeUserId = boundUserId ?: return
            promptedOverrides[activeUserId] = true
            activeUserId
        }
        scope.launch(Dispatchers.IO) {
            writePromptedFlag(userId = userId)
        }
    }

    fun refreshPermissionState() {
        if (isOnMainThread()) {
            scope.launch(Dispatchers.IO) {
                refreshPermissionStateInternal()
            }
        } else {
            refreshPermissionStateInternal()
        }
    }

    private fun refreshPermissionStateInternal() {
        val granted = checkSystemNotificationPermission()
        _isPermissionGranted.value = granted
        val shouldCancelBackground = synchronized(stateLock) {
            val userId = boundUserId
            if (userId == null) {
                _isEnabled.value = false
                _isInAppTrackingEnabled.value = false
                _isPermissionDenied.value = false
                false
            } else {
                val storedPreference = readEnabledPreferenceLocked(userId)
                _isInAppTrackingEnabled.value = storedPreference != false
                if (granted) {
                    _isPermissionDenied.value = false
                    _isEnabled.value = storedPreference ?: true
                } else {
                    _isEnabled.value = false
                    _isPermissionDenied.value = storedPreference == true
                }
                !_isEnabled.value
            }
        }
        if (shouldCancelBackground) {
            cancelBackgroundRefresh()
        }
    }

    fun scheduleBackgroundRefreshIfNeeded(session: AuthSession?) {
        val shouldSchedule = session != null && session.role == STUDENT_ROLE && _isEnabled.value
        val generation = synchronized(stateLock) {
            backgroundRefreshGeneration += 1L
            backgroundRefreshGeneration
        }
        scope.launch(Dispatchers.IO) {
            workManagerMutex.withLock {
                val isLatest = synchronized(stateLock) {
                    backgroundRefreshGeneration == generation
                }
                if (!isLatest) {
                    return@withLock
                }
                val refreshHandler = backgroundRefreshHandler
                if (refreshHandler != null) {
                    refreshHandler(shouldSchedule)
                } else {
                    val context = appContext
                    if (context != null) {
                        if (shouldSchedule) {
                            MessageRefreshWorker.schedule(context)
                        } else {
                            MessageRefreshWorker.cancel(context)
                        }
                    }
                }
            }
        }
    }

    fun cancelBackgroundRefresh() {
        val generation = synchronized(stateLock) {
            backgroundRefreshGeneration += 1L
            backgroundRefreshGeneration
        }
        scope.launch(Dispatchers.IO) {
            workManagerMutex.withLock {
                val isLatest = synchronized(stateLock) {
                    backgroundRefreshGeneration == generation
                }
                if (!isLatest) {
                    return@withLock
                }
                val refreshHandler = backgroundRefreshHandler
                if (refreshHandler != null) {
                    refreshHandler(false)
                } else {
                    appContext?.let(MessageRefreshWorker::cancel)
                }
            }
        }
    }

    fun flushSnapshot() {
        val snapshotToWrite: MessageNotificationSnapshot?
        val userIdToWrite: String?
        val generation: Long
        val debounceToCancel: Job?

        synchronized(stateLock) {
            persistGeneration += 1L
            generation = persistGeneration
            debounceToCancel = persistDebounceJob
            persistDebounceJob = null
            snapshotToWrite = pendingPersistSnapshot
            userIdToWrite = pendingPersistUserId
            pendingPersistSnapshot = null
            pendingPersistUserId = null
        }

        debounceToCancel?.cancel()
        if (snapshotToWrite == null || userIdToWrite == null) {
            return
        }
        val writeJob = scope.launch(Dispatchers.IO + NonCancellable) {
            writeSnapshotIfLatest(
                userId = userIdToWrite,
                snapshot = snapshotToWrite,
                generation = generation,
            )
        }
        synchronized(stateLock) {
            pendingPersistJob = writeJob
        }
    }

    internal suspend fun flushSnapshotNow() {
        flushSnapshot()
        val jobToJoin = synchronized(stateLock) { pendingPersistJob }
        jobToJoin?.join()
    }

    internal suspend fun ensureHydratedForSession(userId: String) {
        val needsHydration = synchronized(stateLock) {
            boundUserId == userId && pendingHydrationGeneration != null
        }
        if (needsHydration) {
            ensureHydratedForCurrentUser()
        }
    }

    internal suspend fun handleMarkReadAction(
        route: MessageNotificationRoute,
        serverTimestamp: String?,
        messageId: String?,
        notificationTag: String,
        notificationId: Int,
    ) {
        val auth = synchronized(stateLock) {
            boundSession?.takeIf { session -> session.userId == route.userId }
        } ?: withContext(Dispatchers.IO) {
            loadStoredSession()
        }?.takeIf { session -> session.userId == route.userId }

        val (wasUnbound, isLockedAtStart) = synchronized(stateLock) {
            (boundUserId == null) to isPasscodeLocked
        }
        if (auth == null || (!wasUnbound && isLockedAtStart) || (wasUnbound && auth.hasPasscode)) {
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
                cancelNotificationTag(route.thread.notificationIdentifier)
            }
            return
        }
        if (wasUnbound) {
            bindSession(auth)
            synchronized(stateLock) {
                if (boundUserId == route.userId && boundSession?.hasPasscode == false) {
                    isPasscodeLocked = false
                }
            }
        }
        ensureHydratedForSession(route.userId)
        val commit = synchronized(stateLock) {
            if (isPasscodeLocked || boundUserId != route.userId) {
                null
            } else {
                val previousSnapshot = tracker.snapshot
                val unreadChanged = when (val thread = route.thread) {
                    is MessageThreadKey.Friend -> {
                        val existingWatermark = previousSnapshot.friendLastMessageAt[thread.friendshipId]
                        val existingMessageId = previousSnapshot.lastNotifiedFriendMessageId[thread.friendshipId]
                        val resolvedMessageId = if (
                            existingMessageId == null ||
                            existingWatermark == null ||
                            MessageNotificationTracker.isNewerTimestamp(serverTimestamp, existingWatermark)
                        ) {
                            messageId
                        } else {
                            null
                        }
                        tracker.markFriendSeen(
                            friendshipId = thread.friendshipId,
                            lastMessageAt = serverTimestamp,
                            latestMessageId = resolvedMessageId,
                        )
                    }

                    is MessageThreadKey.CaseThread -> {
                        val existingWatermark = previousSnapshot.caseUpdatedAt[thread.caseId]
                        val isAtLeastCurrent = existingWatermark == null ||
                            serverTimestamp == null ||
                            !MessageNotificationTracker.isNewerTimestamp(existingWatermark, serverTimestamp)
                        val resolvedMessageId = if (isAtLeastCurrent) {
                            messageId ?: previousSnapshot.lastNotifiedCaseMessageId[thread.caseId]
                        } else {
                            null
                        }
                        tracker.markCaseSeen(
                            caseId = thread.caseId,
                            updatedAt = serverTimestamp,
                            latestIncomingMessageId = resolvedMessageId,
                        )
                    }
                }
                val currentSnapshot = tracker.snapshot
                val snapshotChanged = currentSnapshot !== previousSnapshot
                if (unreadChanged) {
                    publishUnreadStateLocked()
                }
                val shouldDismissBanner = _activeBanner.value?.route?.thread == route.thread
                MarkSeenCommit(
                    userId = route.userId,
                    unreadChanged = unreadChanged,
                    snapshotToPersist = currentSnapshot.takeIf { snapshotChanged },
                    shouldDismissBanner = shouldDismissBanner,
                )
            }
        }

        if (commit != null) {
            if (commit.snapshotToPersist != null) {
                scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = commit.userId)
            }
            if (commit.shouldDismissBanner) {
                dismissBanner()
            }
            flushSnapshotNow()
            if (wasUnbound) {
                withContext(Dispatchers.IO) {
                    refreshPermissionStateInternal()
                }
            }
        }
        withContext(Dispatchers.IO) {
            cancelNotificationWithId(notificationTag, notificationId)
            cancelNotificationTag(route.thread.notificationIdentifier)
        }
    }

    internal suspend fun handleQuickReplyAction(
        route: MessageNotificationRoute,
        text: String,
        notificationTag: String,
        notificationId: Int,
    ) {
        val friendThread = route.thread as? MessageThreadKey.Friend ?: return
        val trimmed = text.trim()
        if (trimmed.isEmpty()) {
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
            }
            return
        }

        val auth = synchronized(stateLock) {
            boundSession?.takeIf { session -> session.userId == route.userId }
        } ?: withContext(Dispatchers.IO) {
            loadStoredSession()
        }?.takeIf { session -> session.userId == route.userId }

        if (auth == null) {
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
            }
            postQuickReplyFailureNotification(route)
            return
        }

        val (wasUnbound, isLockedAtStart) = synchronized(stateLock) {
            (boundUserId == null) to isPasscodeLocked
        }
        if ((!wasUnbound && isLockedAtStart) || (wasUnbound && auth.hasPasscode)) {
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
                cancelNotificationTag(route.thread.notificationIdentifier)
            }
            postQuickReplyLockedNotification(route)
            return
        }
        if (wasUnbound) {
            bindSession(auth)
            synchronized(stateLock) {
                if (boundUserId == route.userId && boundSession?.hasPasscode == false) {
                    isPasscodeLocked = false
                }
            }
        }
        ensureHydratedForSession(route.userId)
        val blockedAfterHydration = synchronized(stateLock) {
            isPasscodeLocked || boundUserId != route.userId
        }
        if (blockedAfterHydration) {
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
                cancelNotificationTag(route.thread.notificationIdentifier)
            }
            postQuickReplyLockedNotification(route)
            return
        }

        try {
            val sent = apiProvider().sendFriendMessage(
                friendshipId = friendThread.friendshipId,
                body = trimmed,
                auth = auth,
            )
            val marked = applyMarkFriendSeenInternal(
                friendshipId = friendThread.friendshipId,
                lastMessageAt = sent.createdAt,
                latestMessageId = sent.id,
                expectedUserId = route.userId,
            )
            if (marked.matchedExpectedUser) {
                flushSnapshotNow()
                if (wasUnbound) {
                    withContext(Dispatchers.IO) {
                        refreshPermissionStateInternal()
                    }
                }
            }
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
                cancelNotificationTag(route.thread.notificationIdentifier)
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Throwable) {
            withContext(Dispatchers.IO) {
                cancelNotificationWithId(notificationTag, notificationId)
                cancelNotificationTag(route.thread.notificationIdentifier)
            }
            postQuickReplyFailureNotification(route)
        }
    }

    private fun applyMarkFriendSeenInternal(
        friendshipId: String,
        lastMessageAt: String?,
        latestMessageId: String?,
        expectedUserId: String? = null,
    ): MarkSeenOutcome {
        val commit = synchronized(stateLock) {
            val userId = boundUserId ?: return MarkSeenOutcome(
                matchedExpectedUser = false,
                unreadChanged = false,
                snapshotChanged = false,
            )
            if (expectedUserId != null && userId != expectedUserId) {
                return MarkSeenOutcome(
                    matchedExpectedUser = false,
                    unreadChanged = false,
                    snapshotChanged = false,
                )
            }
            val previousSnapshot = tracker.snapshot
            val unreadChanged = tracker.markFriendSeen(
                friendshipId = friendshipId,
                lastMessageAt = lastMessageAt,
                latestMessageId = latestMessageId,
            )
            val currentSnapshot = tracker.snapshot
            val snapshotChanged = currentSnapshot !== previousSnapshot
            if (unreadChanged) {
                publishUnreadStateLocked()
            }
            val shouldDismissBanner =
                _activeBanner.value?.route?.thread == MessageThreadKey.Friend(friendshipId)
            MarkSeenCommit(
                userId = userId,
                unreadChanged = unreadChanged,
                snapshotToPersist = currentSnapshot.takeIf { snapshotChanged },
                shouldDismissBanner = shouldDismissBanner,
            )
        }
        if (commit.snapshotToPersist != null) {
            scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = commit.userId)
        }
        if (commit.shouldDismissBanner) {
            dismissBanner()
        }
        return MarkSeenOutcome(
            matchedExpectedUser = true,
            unreadChanged = commit.unreadChanged,
            snapshotChanged = commit.snapshotToPersist != null,
        )
    }

    private fun applyMarkCaseSeenInternal(
        caseId: String,
        updatedAt: String?,
        latestIncomingMessageId: String?,
        expectedUserId: String? = null,
    ): MarkSeenOutcome {
        val commit = synchronized(stateLock) {
            val userId = boundUserId ?: return MarkSeenOutcome(
                matchedExpectedUser = false,
                unreadChanged = false,
                snapshotChanged = false,
            )
            if (expectedUserId != null && userId != expectedUserId) {
                return MarkSeenOutcome(
                    matchedExpectedUser = false,
                    unreadChanged = false,
                    snapshotChanged = false,
                )
            }
            val previousSnapshot = tracker.snapshot
            val unreadChanged = tracker.markCaseSeen(
                caseId = caseId,
                updatedAt = updatedAt,
                latestIncomingMessageId = latestIncomingMessageId,
            )
            val currentSnapshot = tracker.snapshot
            val snapshotChanged = currentSnapshot !== previousSnapshot
            if (unreadChanged) {
                publishUnreadStateLocked()
            }
            val shouldDismissBanner =
                _activeBanner.value?.route?.thread == MessageThreadKey.CaseThread(caseId)
            MarkSeenCommit(
                userId = userId,
                unreadChanged = unreadChanged,
                snapshotToPersist = currentSnapshot.takeIf { snapshotChanged },
                shouldDismissBanner = shouldDismissBanner,
            )
        }
        if (commit.snapshotToPersist != null) {
            scheduleSnapshotPersist(snapshot = commit.snapshotToPersist, userId = commit.userId)
        }
        if (commit.shouldDismissBanner) {
            dismissBanner()
        }
        return MarkSeenOutcome(
            matchedExpectedUser = true,
            unreadChanged = commit.unreadChanged,
            snapshotChanged = commit.snapshotToPersist != null,
        )
    }

    private suspend fun presentIncomingNotification(
        route: MessageNotificationRoute,
        payload: MessageNotificationPayload,
        lockEpochAtCommit: Long,
    ) {
        val inForeground = isAppInForeground()
        if (inForeground) {
            val foregroundState = synchronized(stateLock) {
                if (boundUserId != route.userId || !_isInAppTrackingEnabled.value) {
                    null
                } else {
                    ForegroundPresentationState(
                        shouldAlert = activeThread != route.thread,
                        isLocked = isPasscodeLocked,
                        isDiscreet = isEffectiveDiscreetLocked(),
                        isStalePreLock = isPasscodeLocked && lockEpochAtCommit != passcodeLockEpoch,
                    )
                }
            } ?: return

            if (!foregroundState.shouldAlert || foregroundState.isStalePreLock) {
                return
            }

            if (!foregroundState.isLocked) {
                val bannerPayload = if (foregroundState.isDiscreet) {
                    redactPayloadToDiscreet(route = route, payload = payload)
                } else {
                    payload
                }
                val isCase = route.thread is MessageThreadKey.CaseThread
                val bannerTitle = bannerPayload.title.ifEmpty { APP_DISPLAY_NAME }
                val avatarInitial = if (!isCase && bannerPayload.title.isNotEmpty()) {
                    extractAvatarInitial(bannerPayload.title)
                } else {
                    null
                }
                val banner = InAppMessageBanner(
                    id = UUID.randomUUID().toString(),
                    route = route,
                    title = bannerTitle,
                    body = bannerPayload.body,
                    avatarInitial = avatarInitial,
                    isCase = isCase,
                )
                val shown = showInAppBanner(
                    banner = banner,
                    messageId = bannerPayload.routeExtras[MessageNotificationRoute.messageIdKey],
                    lockEpochAtCommit = lockEpochAtCommit,
                )
                if (!shown) {
                    return
                }
                soundPlayer.play(
                    kind = NotificationSoundKind.IN_APP_NOTIFY,
                    isSoundEnabled = _isSoundEnabled.value,
                    force = false,
                )
            }
            withContext(Dispatchers.IO) {
                val (shouldHaptic, shouldDeliverSystem) = synchronized(stateLock) {
                    val sameUser = boundUserId == route.userId
                    val haptic = sameUser && _isInAppTrackingEnabled.value && !isPasscodeLocked
                    val deliverSystem = sameUser && _isEnabled.value
                    haptic to deliverSystem
                }
                if (shouldHaptic) {
                    performLightIncomingHaptic()
                }
                if (shouldDeliverSystem) {
                    deliverSystemNotification(
                        payload = payload,
                        soundEnabled = false,
                        silentHeadsUp = true,
                        isReplyError = false,
                        route = route,
                        lockEpochAtCommit = lockEpochAtCommit,
                    )
                }
            }
        } else {
            val shouldAttempt = synchronized(stateLock) {
                boundUserId == route.userId &&
                    _isEnabled.value &&
                    !(isPasscodeLocked && lockEpochAtCommit != passcodeLockEpoch)
            }
            if (!shouldAttempt) {
                return
            }
            val soundEnabled = _isSoundEnabled.value
            withContext(Dispatchers.IO) {
                deliverSystemNotification(
                    payload = payload,
                    soundEnabled = soundEnabled,
                    silentHeadsUp = false,
                    isReplyError = false,
                    route = route,
                    lockEpochAtCommit = lockEpochAtCommit,
                )
            }
        }
    }

    private fun showInAppBanner(
        banner: InAppMessageBanner,
        messageId: String?,
        lockEpochAtCommit: Long,
    ): Boolean {
        return synchronized(stateLock) {
            if (
                boundUserId != banner.route.userId ||
                !_isInAppTrackingEnabled.value ||
                isPasscodeLocked ||
                activeThread == banner.route.thread ||
                lockEpochAtCommit != passcodeLockEpoch
            ) {
                false
            } else {
                val effectiveBanner = if (_isDiscreetEnabled.value) {
                    val discreetPayload = MessageNotificationPayload.make(
                        route = banner.route,
                        isDiscreet = true,
                    )
                    banner.copy(
                        title = discreetPayload.title.ifEmpty { APP_DISPLAY_NAME },
                        body = discreetPayload.body,
                        avatarInitial = null,
                    )
                } else {
                    banner
                }
                activeBannerMessageId = messageId
                _activeBanner.value = effectiveBanner
                true
            }
        }
    }

    private suspend fun postQuickReplyFailureNotification(route: MessageNotificationRoute) {
        val failurePayload = MessageNotificationPayload(
            identifier = "${route.thread.notificationIdentifier}$REPLY_ERROR_SUFFIX",
            threadIdentifier = route.thread.notificationIdentifier,
            categoryIdentifier = MessageNotificationPayload.messageCategoryIdentifier,
            title = "",
            body = QUICK_REPLY_FAILURE_BODY,
            routeExtras = route.routeExtras,
        )
        withContext(Dispatchers.IO) {
            deliverSystemNotification(
                payload = failurePayload,
                soundEnabled = false,
                silentHeadsUp = false,
                isReplyError = true,
            )
        }
    }

    private suspend fun postQuickReplyLockedNotification(route: MessageNotificationRoute) {
        val lockedPayload = MessageNotificationPayload(
            identifier = "${route.thread.notificationIdentifier}$REPLY_ERROR_SUFFIX",
            threadIdentifier = route.thread.notificationIdentifier,
            categoryIdentifier = MessageNotificationPayload.discreetMessageCategoryIdentifier,
            title = "",
            body = QUICK_REPLY_LOCKED_BODY,
            routeExtras = route.routeExtras,
        )
        withContext(Dispatchers.IO) {
            deliverSystemNotification(
                payload = lockedPayload,
                soundEnabled = false,
                silentHeadsUp = false,
                isReplyError = true,
            )
        }
    }

    @SuppressLint("MissingPermission")
    private suspend fun deliverSystemNotification(
        payload: MessageNotificationPayload,
        soundEnabled: Boolean,
        silentHeadsUp: Boolean,
        isReplyError: Boolean,
        route: MessageNotificationRoute? = null,
        lockEpochAtCommit: Long? = null,
    ) {
        notificationSystemMutex.withLock {
            val resolvedDelivery = resolveSystemDelivery(
                payload = payload,
                isReplyError = isReplyError,
                route = route,
                lockEpochAtCommit = lockEpochAtCommit,
            ) ?: return@withLock

            val effectivePayload = resolvedDelivery.payload
            val allowAuthenticatedActions = resolvedDelivery.allowAuthenticatedActions

            val customDeliverer = notificationDeliverer
            if (customDeliverer != null) {
                customDeliverer(effectivePayload, soundEnabled, silentHeadsUp, isReplyError)
                return@withLock
            }
            val context = appContext ?: return@withLock
            createNotificationChannels(context)
            if (!canPostSystemNotifications(context)) {
                return@withLock
            }

            val channelId = if (soundEnabled && !silentHeadsUp) {
                CHANNEL_MESSAGES_SOUND
            } else {
                CHANNEL_MESSAGES_SILENT
            }
            val displayTitle = effectivePayload.title.ifEmpty { APP_DISPLAY_NAME }
            val publicNotification = NotificationCompat.Builder(context, channelId)
                .setSmallIcon(R.drawable.ic_notification_shield)
                .setContentTitle(APP_DISPLAY_NAME)
                .setContentText(LOCKSCREEN_PUBLIC_TEXT)
                .setCategory(NotificationCompat.CATEGORY_MESSAGE)
                .build()

            val contentPendingIntent = buildContentPendingIntent(context, effectivePayload)
            val priority = if (silentHeadsUp) {
                NotificationCompat.PRIORITY_DEFAULT
            } else {
                NotificationCompat.PRIORITY_HIGH
            }

            val builder = NotificationCompat.Builder(context, channelId)
                .setSmallIcon(R.drawable.ic_notification_shield)
                .setContentTitle(displayTitle)
                .setContentText(effectivePayload.body)
                .setStyle(NotificationCompat.BigTextStyle().bigText(effectivePayload.body))
                .setCategory(NotificationCompat.CATEGORY_MESSAGE)
                .setPriority(priority)
                .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
                .setPublicVersion(publicNotification)
                .setAutoCancel(true)
                .setGroup(MESSAGE_NOTIFICATION_GROUP)
                .setContentIntent(contentPendingIntent)
                .setSilent(silentHeadsUp || !soundEnabled)

            val unreadCount = totalUnreadCount
            if (unreadCount > 0) {
                builder.setNumber(unreadCount)
            }

            if (!isReplyError && allowAuthenticatedActions) {
                if (effectivePayload.categoryIdentifier == MessageNotificationPayload.messageCategoryIdentifier) {
                    builder.addAction(buildQuickReplyAction(context, effectivePayload))
                    builder.addAction(buildMarkReadAction(context, effectivePayload))
                } else if (effectivePayload.categoryIdentifier == MessageNotificationPayload.caseCategoryIdentifier) {
                    builder.addAction(buildMarkReadAction(context, effectivePayload))
                }
            }

            runCatching {
                NotificationManagerCompat.from(context).notify(
                    effectivePayload.identifier,
                    MESSAGE_NOTIFICATION_ID,
                    builder.build(),
                )
            }
        }
    }

    private fun resolveSystemDelivery(
        payload: MessageNotificationPayload,
        isReplyError: Boolean,
        route: MessageNotificationRoute?,
        lockEpochAtCommit: Long?,
    ): SystemNotificationDelivery? {
        if (isReplyError) {
            return SystemNotificationDelivery(
                payload = payload,
                allowAuthenticatedActions = false,
            )
        }
        val effectiveRoute = route ?: MessageNotificationRoute.fromRouteExtras(payload.routeExtras)
            ?: return null
        return synchronized(stateLock) {
            if (boundUserId != effectiveRoute.userId || !_isEnabled.value) {
                null
            } else if (
                isPasscodeLocked &&
                lockEpochAtCommit != null &&
                lockEpochAtCommit != passcodeLockEpoch
            ) {
                null
            } else {
                val isDiscreet = isEffectiveDiscreetLocked()
                val effectivePayload = if (isDiscreet) {
                    redactPayloadToDiscreet(route = effectiveRoute, payload = payload)
                } else {
                    payload
                }
                val isDiscreetPayload =
                    effectivePayload.categoryIdentifier == MessageNotificationPayload.discreetMessageCategoryIdentifier
                SystemNotificationDelivery(
                    payload = effectivePayload,
                    allowAuthenticatedActions = !isPasscodeLocked && !isDiscreet && !isDiscreetPayload,
                )
            }
        }
    }

    private fun redactPayloadToDiscreet(
        route: MessageNotificationRoute,
        payload: MessageNotificationPayload,
    ): MessageNotificationPayload {
        return MessageNotificationPayload.make(
            route = route,
            isDiscreet = true,
            serverTimestamp = payload.routeExtras[MessageNotificationRoute.serverTimestampKey],
            messageId = payload.routeExtras[MessageNotificationRoute.messageIdKey],
        )
    }

    private fun buildContentPendingIntent(
        context: Context,
        payload: MessageNotificationPayload,
    ): PendingIntent {
        val intent = Intent(context, MainActivity::class.java).apply {
            action = "$ACTION_OPEN_THREAD_PREFIX${payload.identifier}"
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            putPayloadExtras(payload)
            stampNotificationIntent(this)
        }
        val requestCode = stableRequestCode(payload.identifier, REQUEST_SLOT_CONTENT)
        return PendingIntent.getActivity(
            context,
            requestCode,
            intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    private fun buildQuickReplyAction(
        context: Context,
        payload: MessageNotificationPayload,
    ): NotificationCompat.Action {
        val remoteInput = RemoteInput.Builder(REMOTE_INPUT_KEY_REPLY)
            .setLabel(QUICK_REPLY_HINT)
            .build()
        val replyIntent = Intent(context, NotificationActionReceiver::class.java).apply {
            action = ACTION_REPLY
            data = Uri.Builder()
                .scheme("keben-action")
                .authority("reply")
                .appendPath(payload.identifier)
                .build()
            putPayloadExtras(payload)
            putExtra(EXTRA_NOTIFICATION_TAG, payload.identifier)
            putExtra(EXTRA_NOTIFICATION_ID, MESSAGE_NOTIFICATION_ID)
        }
        val mutableFlag = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            PendingIntent.FLAG_MUTABLE
        } else {
            0
        }
        val replyPendingIntent = PendingIntent.getBroadcast(
            context,
            stableRequestCode(payload.identifier, REQUEST_SLOT_REPLY),
            replyIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or mutableFlag,
        )
        return NotificationCompat.Action.Builder(
            R.drawable.ic_keben_reply,
            QUICK_REPLY_LABEL,
            replyPendingIntent,
        )
            .addRemoteInput(remoteInput)
            .setAllowGeneratedReplies(false)
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setAuthenticationRequired(true)
            .build()
    }

    internal fun shouldAttachAuthenticatedNotificationActions(): Boolean =
        synchronized(stateLock) { !isPasscodeLocked && !_isDiscreetEnabled.value }

    internal fun shouldAttachAuthenticatedNotificationActions(
        payload: MessageNotificationPayload,
    ): Boolean = synchronized(stateLock) {
        !isPasscodeLocked &&
            !_isDiscreetEnabled.value &&
            payload.categoryIdentifier != MessageNotificationPayload.discreetMessageCategoryIdentifier
    }

    private fun buildMarkReadAction(
        context: Context,
        payload: MessageNotificationPayload,
    ): NotificationCompat.Action {
        val markReadIntent = Intent(context, NotificationActionReceiver::class.java).apply {
            action = ACTION_MARK_READ
            data = Uri.Builder()
                .scheme("keben-action")
                .authority("mark-read")
                .appendPath(payload.identifier)
                .build()
            putPayloadExtras(payload)
            putExtra(EXTRA_NOTIFICATION_TAG, payload.identifier)
            putExtra(EXTRA_NOTIFICATION_ID, MESSAGE_NOTIFICATION_ID)
        }
        val markReadPendingIntent = PendingIntent.getBroadcast(
            context,
            stableRequestCode(payload.identifier, REQUEST_SLOT_MARK_READ),
            markReadIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Action.Builder(
            R.drawable.ic_keben_check_circle,
            MARK_READ_LABEL,
            markReadPendingIntent,
        )
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ)
            .setAuthenticationRequired(true)
            .build()
    }

    private fun Intent.putPayloadExtras(payload: MessageNotificationPayload) {
        for ((key, value) in payload.routeExtras) {
            putExtra(key, value)
        }
    }

    private fun scheduleSnapshotPersist(
        snapshot: MessageNotificationSnapshot,
        userId: String,
    ) {
        val previousJob: Job?
        val generation: Long
        synchronized(stateLock) {
            if (boundUserId != userId) {
                return
            }
            persistGeneration += 1L
            generation = persistGeneration
            pendingPersistSnapshot = snapshot
            pendingPersistUserId = userId
            previousJob = persistDebounceJob
            persistDebounceJob = scope.launch(Dispatchers.IO) {
                delay(SNAPSHOT_PERSIST_DEBOUNCE_MS)
                val targetSnapshot: MessageNotificationSnapshot?
                val targetUserId: String?
                synchronized(stateLock) {
                    if (
                        persistGeneration != generation ||
                        pendingPersistUserId != userId ||
                        boundUserId != userId
                    ) {
                        return@launch
                    }
                    targetSnapshot = pendingPersistSnapshot
                    targetUserId = pendingPersistUserId
                    pendingPersistSnapshot = null
                    pendingPersistUserId = null
                    persistDebounceJob = null
                }
                if (targetSnapshot != null && targetUserId != null) {
                    writeSnapshotIfLatest(
                        userId = targetUserId,
                        snapshot = targetSnapshot,
                        generation = generation,
                    )
                }
            }
        }
        previousJob?.cancel()
    }

    private suspend fun ensureHydratedForCurrentUser() {
        hydrationMutex.withLock {
            val target = synchronized(stateLock) {
                val generation = pendingHydrationGeneration ?: return
                val userId = boundUserId ?: return
                generation to userId
            }
            val targetGeneration = target.first
            val activeUserId = target.second
            val hydratedInputs = withContext(Dispatchers.IO) {
                val prefs = loadPreferencesIfNeeded()
                applyDailyReminderFromPreferencesIfUntouched(prefs)
                val decodedSnapshot = loadAndMigrateSnapshotOrNullIfLocked(
                    userId = activeUserId,
                    preferences = prefs,
                )
                val granted = checkSystemNotificationPermission()
                Triple(prefs, decodedSnapshot, granted)
            }
            val shouldCancelBackgroundRefresh = synchronized(stateLock) {
                if (
                    boundUserId != activeUserId ||
                    pendingHydrationGeneration != targetGeneration ||
                    bindGeneration != targetGeneration
                ) {
                    false
                } else {
                    val decodedSnapshot = hydratedInputs.second
                    if (decodedSnapshot == null) {
                        false
                    } else {
                        pendingHydrationGeneration = null
                        applyHydratedUserLocked(
                            userId = activeUserId,
                            preferences = hydratedInputs.first,
                            decodedSnapshot = decodedSnapshot,
                            permissionGranted = hydratedInputs.third,
                        )
                        !_isEnabled.value
                    }
                }
            }
            if (shouldCancelBackgroundRefresh) {
                cancelBackgroundRefresh()
            }
        }
    }

    private suspend fun loadPreferencesIfNeeded(): Preferences {
        val existing = synchronized(stateLock) { cachedPreferences }
        if (existing != null) {
            return existing
        }
        val loaded = dataStore.data
            .catch { emit(emptyPreferences()) }
            .first()
        synchronized(stateLock) {
            if (cachedPreferences == null) {
                cachedPreferences = loaded
            }
        }
        return loaded
    }

    private fun applyDailyReminderFromPreferencesIfUntouched(preferences: Preferences) {
        val shouldSchedule = synchronized(stateLock) {
            if (dailyReminderMutatedInSession || dailyReminderHydrated) {
                return
            }
            dailyReminderHydrated = true
            val enabled = preferences[KEY_DAILY_REMINDER_ENABLED] ?: false
            val hour = (preferences[KEY_DAILY_REMINDER_HOUR] ?: DEFAULT_DAILY_REMINDER_HOUR).coerceIn(0, 23)
            val minute = (preferences[KEY_DAILY_REMINDER_MINUTE] ?: DEFAULT_DAILY_REMINDER_MINUTE).coerceIn(0, 59)
            _dailyReminderEnabled.value = enabled
            _dailyReminderHour.value = hour
            _dailyReminderMinute.value = minute
            if (enabled) hour to minute else null
        }
        if (shouldSchedule != null) {
            appContext?.let { context ->
                DailyReminderScheduler.schedule(
                    context = context,
                    hour = shouldSchedule.first,
                    minute = shouldSchedule.second,
                )
            }
        }
    }

    private suspend fun loadAndMigrateSnapshotOrNullIfLocked(
        userId: String,
        preferences: Preferences,
    ): MessageNotificationSnapshot? {
        val store = secureStore ?: return decodeSnapshotFromPreferences(userId, preferences)
        val account = snapshotAccount(userId)
        val encryptedLoaded = try {
            store.loadItem(NOTIFICATION_KEYSTORE_SERVICE, account)
        } catch (_: KeystoreLockedException) {
            return null
        } catch (_: Exception) {
            return MessageNotificationSnapshot()
        }
        val legacyKey = snapshotKey(userId)
        if (encryptedLoaded != null) {
            val decoded = runCatching {
                KeBenJson.decodeFromString(
                    MessageNotificationSnapshot.serializer(),
                    encryptedLoaded.toString(Charsets.UTF_8),
                )
            }.getOrDefault(MessageNotificationSnapshot())
            if (preferences[legacyKey] != null) {
                removeLegacySnapshotFromDataStore(legacyKey)
            }
            return decoded
        }
        val legacyRaw = preferences[legacyKey]
        if (legacyRaw.isNullOrBlank()) {
            return MessageNotificationSnapshot()
        }
        val decodedLegacy = runCatching {
            KeBenJson.decodeFromString(MessageNotificationSnapshot.serializer(), legacyRaw)
        }.getOrDefault(MessageNotificationSnapshot())
        val migrated = try {
            store.saveItem(
                legacyRaw.toByteArray(Charsets.UTF_8),
                NOTIFICATION_KEYSTORE_SERVICE,
                account,
            )
            true
        } catch (_: Exception) {
            false
        }
        if (migrated) {
            removeLegacySnapshotFromDataStore(legacyKey)
        }
        return decodedLegacy
    }

    private suspend fun removeLegacySnapshotFromDataStore(legacyKey: Preferences.Key<String>) {
        persistWriteMutex.withLock {
            runCatching {
                val updated = dataStore.edit { mutablePrefs ->
                    mutablePrefs.remove(legacyKey)
                }
                synchronized(stateLock) {
                    cachedPreferences = updated
                }
            }
        }
    }

    private fun decodeSnapshotFromPreferences(
        userId: String,
        preferences: Preferences,
    ): MessageNotificationSnapshot {
        val rawSnapshot = preferences[snapshotKey(userId)]
        if (rawSnapshot.isNullOrBlank()) {
            return MessageNotificationSnapshot()
        }
        return runCatching {
            KeBenJson.decodeFromString(MessageNotificationSnapshot.serializer(), rawSnapshot)
        }.getOrDefault(MessageNotificationSnapshot())
    }

    private fun applyHydratedUserLocked(
        userId: String,
        preferences: Preferences,
        decodedSnapshot: MessageNotificationSnapshot,
        permissionGranted: Boolean,
    ) {
        tracker = MessageNotificationTracker(decodedSnapshot)
        publishUnreadStateLocked()
        updateRequiresFriendsReconcileLocked()
        updateRequiresCasesReconcileLocked()

        _isPermissionGranted.value = permissionGranted
        val storedPreference = readEnabledPreferenceLocked(userId, preferences)
        _isInAppTrackingEnabled.value = storedPreference != false
        if (permissionGranted) {
            _isPermissionDenied.value = false
            _isEnabled.value = storedPreference ?: true
        } else {
            _isEnabled.value = false
            _isPermissionDenied.value = storedPreference == true
        }
    }

    private fun readEnabledPreferenceLocked(
        userId: String,
        preferences: Preferences? = cachedPreferences,
    ): Boolean? {
        if (enabledPreferenceOverrides.containsKey(userId)) {
            return enabledPreferenceOverrides[userId]
        }
        return preferences?.get(enabledPreferenceKey(userId))
    }

    private fun readPromptedFlagLocked(
        userId: String,
        preferences: Preferences? = cachedPreferences,
    ): Boolean {
        if (promptedOverrides.containsKey(userId)) {
            return promptedOverrides[userId] == true
        }
        return preferences?.get(promptedKey(userId)) == true
    }

    private suspend fun writeSnapshotIfLatest(
        userId: String,
        snapshot: MessageNotificationSnapshot,
        generation: Long,
    ) {
        val key = snapshotKey(userId)
        persistWriteMutex.withLock {
            val latest = latestAppliedGenerationByKey[key.name]
            if (latest != null && generation < latest) {
                return
            }
            val encoded = runCatching {
                KeBenJson.encodeToString(MessageNotificationSnapshot.serializer(), snapshot)
            }.getOrNull() ?: return
            latestAppliedGenerationByKey[key.name] = generation
            val store = secureStore
            if (store != null) {
                runCatching {
                    store.saveItem(
                        encoded.toByteArray(Charsets.UTF_8),
                        NOTIFICATION_KEYSTORE_SERVICE,
                        snapshotAccount(userId),
                    )
                }
            } else {
                runCatching {
                    val updated = dataStore.edit { mutablePrefs ->
                        mutablePrefs[key] = encoded
                    }
                    synchronized(stateLock) {
                        cachedPreferences = updated
                    }
                }
            }
        }
    }

    private suspend fun writeEnabledPreference(
        userId: String,
        enabled: Boolean,
    ) {
        val key = enabledPreferenceKey(userId)
        persistWriteMutex.withLock {
            runCatching {
                val updated = dataStore.edit { mutablePrefs ->
                    mutablePrefs[key] = enabled
                }
                synchronized(stateLock) {
                    cachedPreferences = updated
                }
            }
        }
    }

    private suspend fun writeEnabledAndDeleteSnapshot(
        userId: String,
        enabled: Boolean,
        generation: Long,
    ) {
        val snapshotPrefKey = snapshotKey(userId)
        val enabledPrefKey = enabledPreferenceKey(userId)
        persistWriteMutex.withLock {
            val latest = latestAppliedGenerationByKey[snapshotPrefKey.name]
            val shouldRemoveSnapshot = latest == null || generation >= latest
            if (shouldRemoveSnapshot) {
                latestAppliedGenerationByKey[snapshotPrefKey.name] = generation
                runCatching {
                    secureStore?.deleteItem(NOTIFICATION_KEYSTORE_SERVICE, snapshotAccount(userId))
                }
            }
            runCatching {
                val updated = dataStore.edit { mutablePrefs ->
                    mutablePrefs[enabledPrefKey] = enabled
                    if (shouldRemoveSnapshot) {
                        mutablePrefs.remove(snapshotPrefKey)
                    }
                }
                synchronized(stateLock) {
                    cachedPreferences = updated
                }
            }
        }
    }

    private suspend fun writePromptedFlag(userId: String) {
        val key = promptedKey(userId)
        persistWriteMutex.withLock {
            runCatching {
                val updated = dataStore.edit { mutablePrefs ->
                    mutablePrefs[key] = true
                }
                synchronized(stateLock) {
                    cachedPreferences = updated
                }
            }
        }
    }

    private suspend fun applyDailyReminderOnIo(
        enabled: Boolean,
        hour: Int,
        minute: Int,
        cancelNotification: Boolean,
        expectedEpoch: Long,
    ) {
        persistWriteMutex.withLock {
            val isLatest = synchronized(stateLock) {
                dailyReminderMutationEpoch == expectedEpoch
            }
            if (!isLatest) {
                return
            }
            val context = appContext
            if (context != null) {
                if (enabled) {
                    createNotificationChannels(context)
                    DailyReminderScheduler.schedule(
                        context = context,
                        hour = hour,
                        minute = minute,
                    )
                } else {
                    DailyReminderScheduler.cancel(context)
                    if (cancelNotification) {
                        DailyReminderScheduler.cancelNotification(context)
                    }
                }
            }
            runCatching {
                val updated = dataStore.edit { mutablePrefs ->
                    mutablePrefs[KEY_DAILY_REMINDER_ENABLED] = enabled
                    mutablePrefs[KEY_DAILY_REMINDER_HOUR] = hour
                    mutablePrefs[KEY_DAILY_REMINDER_MINUTE] = minute
                }
                synchronized(stateLock) {
                    cachedPreferences = updated
                }
            }
        }
    }

    private suspend fun deletePersistedUserState(
        userId: String,
        generation: Long,
    ) {
        val snapshotPrefKey = snapshotKey(userId)
        val enabledPrefKey = enabledPreferenceKey(userId)
        val promptedPrefKey = promptedKey(userId)
        persistWriteMutex.withLock {
            val latest = latestAppliedGenerationByKey[snapshotPrefKey.name]
            val shouldRemoveSnapshot = latest == null || generation >= latest
            if (shouldRemoveSnapshot) {
                latestAppliedGenerationByKey[snapshotPrefKey.name] = generation
                runCatching {
                    secureStore?.deleteItem(NOTIFICATION_KEYSTORE_SERVICE, snapshotAccount(userId))
                }
            }
            runCatching {
                val updated = dataStore.edit { mutablePrefs ->
                    if (shouldRemoveSnapshot) {
                        mutablePrefs.remove(snapshotPrefKey)
                    }
                    mutablePrefs.remove(enabledPrefKey)
                    mutablePrefs.remove(promptedPrefKey)
                }
                synchronized(stateLock) {
                    cachedPreferences = updated
                }
            }
        }
    }

    private fun publishUnreadStateLocked() {
        val friendIds = tracker.unreadFriendIds
        val caseIds = tracker.unreadCaseIds
        if (_unreadFriendIds.value != friendIds) {
            _unreadFriendIds.value = friendIds
        }
        if (_unreadCaseIds.value != caseIds) {
            _unreadCaseIds.value = caseIds
        }
        if (_unreadFriendCount.value != friendIds.size) {
            _unreadFriendCount.value = friendIds.size
        }
        if (_unreadCaseCount.value != caseIds.size) {
            _unreadCaseCount.value = caseIds.size
        }
    }

    private fun updateRequiresFriendsReconcileLocked() {
        val required = needsFriendsReconcile || !tracker.snapshot.hasFriendsBaseline
        if (_requiresFriendsReconcile.value != required) {
            _requiresFriendsReconcile.value = required
        }
    }

    private fun updateRequiresCasesReconcileLocked() {
        val required = needsCasesReconcile || !tracker.snapshot.hasCasesBaseline
        if (_requiresCasesReconcile.value != required) {
            _requiresCasesReconcile.value = required
        }
    }

    private suspend fun isSyncStillValid(
        expectedUserId: String,
        epochAtStart: Long,
    ): Boolean {
        if (!currentCoroutineContext().isActive) {
            return false
        }
        return synchronized(stateLock) {
            boundUserId == expectedUserId && syncEpoch == epochAtStart && _isInAppTrackingEnabled.value
        }
    }

    private suspend fun fetchFriendsSafe(
        activeApi: APIClient,
        session: AuthSession,
    ): Result<List<FriendEntry>> {
        return try {
            Result.success(activeApi.listFriends(auth = session))
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            Result.failure(error)
        }
    }

    private suspend fun fetchCasesSafe(
        activeApi: APIClient,
        session: AuthSession,
        casesProvider: (suspend () -> List<CaseItem>)?,
    ): Result<List<CaseItem>> {
        return try {
            val items = if (casesProvider != null) {
                casesProvider()
            } else {
                activeApi.listCases(auth = session)
            }
            Result.success(items)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Throwable) {
            Result.failure(error)
        }
    }

    private suspend fun fetchFriendDetailsSafe(
        friendshipIds: List<String>,
        activeApi: APIClient,
        session: AuthSession,
        semaphore: Semaphore,
    ): List<Pair<String, Result<FriendMessagesResponse>>> {
        if (friendshipIds.isEmpty()) {
            return emptyList()
        }
        return coroutineScope {
            friendshipIds.map { friendshipId ->
                async {
                    semaphore.withPermit {
                        val outcome = try {
                            Result.success(
                                activeApi.listFriendMessages(
                                    friendshipId = friendshipId,
                                    limit = 1,
                                    auth = session,
                                ),
                            )
                        } catch (cancellation: CancellationException) {
                            throw cancellation
                        } catch (error: Throwable) {
                            Result.failure(error)
                        }
                        friendshipId to outcome
                    }
                }
            }.awaitAll()
        }
    }

    private suspend fun fetchCaseDetailsSafe(
        caseIds: List<String>,
        activeApi: APIClient,
        session: AuthSession,
        semaphore: Semaphore,
    ): List<Pair<String, Result<CaseDetail>>> {
        if (caseIds.isEmpty()) {
            return emptyList()
        }
        return coroutineScope {
            caseIds.map { caseId ->
                async {
                    semaphore.withPermit {
                        val outcome = try {
                            Result.success(activeApi.caseDetail(id = caseId, auth = session))
                        } catch (cancellation: CancellationException) {
                            throw cancellation
                        } catch (error: Throwable) {
                            Result.failure(error)
                        }
                        caseId to outcome
                    }
                }
            }.awaitAll()
        }
    }

    private fun checkSystemNotificationPermission(): Boolean =
        permissionChecker?.invoke() ?: appContext?.let(::canPostSystemNotifications) ?: false

    private fun isOnMainThread(): Boolean {
        val mainLooper = runCatching { Looper.getMainLooper() }.getOrNull() ?: return false
        return Looper.myLooper() == mainLooper
    }

    private fun isAppInForeground(): Boolean {
        foregroundChecker?.let { checker -> return checker() }
        val observed = synchronized(stateLock) { processForegroundState }
        if (observed != null) {
            return observed
        }
        return runCatching {
            ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)
        }.getOrDefault(false)
    }

    private fun attachProcessLifecycleObserver() {
        val attachBlock = Runnable {
            runCatching {
                val lifecycle = ProcessLifecycleOwner.get().lifecycle
                lifecycle.addObserver(processLifecycleObserver)
                synchronized(stateLock) {
                    processForegroundState = lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
                }
            }
        }
        if (Looper.myLooper() == Looper.getMainLooper()) {
            attachBlock.run()
        } else {
            runCatching {
                Handler(Looper.getMainLooper()).post(attachBlock)
            }
        }
    }

    private fun performLightIncomingHaptic() {
        val context = appContext ?: return
        runCatching {
            val audioManager = context.getSystemService(AudioManager::class.java)
            if (audioManager?.ringerMode == AudioManager.RINGER_MODE_SILENT) {
                return
            }
            val vibrator = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                context.getSystemService(VibratorManager::class.java)?.defaultVibrator
            } else {
                @Suppress("DEPRECATION")
                context.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
            } ?: return
            if (!vibrator.hasVibrator()) {
                return
            }
            val effect = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                VibrationEffect.createPredefined(VibrationEffect.EFFECT_TICK)
            } else {
                VibrationEffect.createOneShot(LIGHT_HAPTIC_DURATION_MS, LIGHT_HAPTIC_AMPLITUDE)
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                val attributes = VibrationAttributes.createForUsage(VibrationAttributes.USAGE_NOTIFICATION)
                vibrator.vibrate(effect, attributes)
            } else {
                vibrator.vibrate(effect)
            }
        }
    }

    private fun loadStoredSession(): AuthSession? {
        storedSessionLoader?.let { loader -> return loader() }
        val context = appContext ?: return null
        return runCatching {
            SessionStore(AndroidKeystoreKeyValueStore(context)).load()
        }.getOrNull()
    }

    private suspend fun cancelNotificationTag(tag: String) {
        notificationSystemMutex.withLock {
            cancelNotificationTagUnlocked(tag)
        }
    }

    private suspend fun cancelNotificationTags(tags: List<String>) {
        if (tags.isEmpty()) {
            return
        }
        notificationSystemMutex.withLock {
            for (tag in tags) {
                cancelNotificationTagUnlocked(tag)
            }
        }
    }

    private suspend fun cancelNotificationWithId(tag: String, notificationId: Int) {
        notificationSystemMutex.withLock {
            cancelNotificationWithIdUnlocked(tag, notificationId)
        }
    }

    private suspend fun cancelActiveNotificationsOnPasscodeLock() {
        notificationSystemMutex.withLock {
            val customAllCanceller = allNotificationsCanceller
            val customFriendCanceller = friendNotificationsCanceller
            if (customAllCanceller != null || customFriendCanceller != null) {
                customAllCanceller?.invoke()
                customFriendCanceller?.invoke()
                return@withLock
            }
            appContext?.let(::cancelAllMessageNotifications)
        }
    }

    private suspend fun cancelAllActiveMessageNotifications() {
        notificationSystemMutex.withLock {
            val customCanceller = allNotificationsCanceller
            if (customCanceller != null) {
                customCanceller()
                return@withLock
            }
            appContext?.let(::cancelAllMessageNotifications)
        }
    }

    private fun cancelNotificationTagUnlocked(tag: String) {
        val customCanceller = notificationTagCanceller
        if (customCanceller != null) {
            customCanceller(tag)
            return
        }
        appContext?.let { context -> cancelNotificationByTag(context, tag) }
    }

    private fun cancelNotificationWithIdUnlocked(tag: String, notificationId: Int) {
        val customCanceller = notificationTagAndIdCanceller
        if (customCanceller != null) {
            customCanceller(tag, notificationId)
            return
        }
        appContext?.let { context -> cancelNotificationByTagAndId(context, tag, notificationId) }
    }

    private data class ForegroundPresentationState(
        val shouldAlert: Boolean,
        val isLocked: Boolean,
        val isDiscreet: Boolean,
        val isStalePreLock: Boolean,
    )

    private data class SystemNotificationDelivery(
        val payload: MessageNotificationPayload,
        val allowAuthenticatedActions: Boolean,
    )

    private data class SyncStartState(
        val epochAtStart: Long,
        val reconcileEpochAtStart: Long,
        val casesReconcileEpochAtStart: Long,
        val shouldFetchFriends: Boolean,
        val shouldFetchCases: Boolean,
        val previousSnapshot: MessageNotificationSnapshot,
        val deferred: CompletableDeferred<MessageSyncOutcome?>,
    )

    private data class SyncReconcileBatch(
        val notificationIdsToRemove: List<String>,
        val hasMoreChangedFriends: Boolean,
        val changedFriendIds: List<String>,
        val friendMap: Map<String, FriendEntry>,
        val hasMoreChangedCases: Boolean,
        val changedCaseIds: List<String>,
    )

    private data class SyncCommitResult(
        val reconciledFriends: Boolean,
        val snapshotToPersist: MessageNotificationSnapshot?,
        val routesToNotify: List<Pair<MessageNotificationRoute, MessageNotificationPayload>>,
        val lockEpochAtCommit: Long,
    )

    private data class RealtimeNotificationCommit(
        val snapshotToPersist: MessageNotificationSnapshot?,
        val notificationTarget: Pair<MessageNotificationRoute, MessageNotificationPayload>?,
        val lockEpochAtCommit: Long,
    )

    private data class RecallCommit(
        val snapshotToPersist: MessageNotificationSnapshot?,
        val shouldDismissBanner: Boolean,
        val shouldRemoveDelivered: Boolean,
    )

    private data class RemovalCommit(
        val changed: Boolean,
        val snapshotToPersist: MessageNotificationSnapshot?,
        val shouldDismissBanner: Boolean,
    )

    private data class MarkSeenCommit(
        val userId: String,
        val unreadChanged: Boolean,
        val snapshotToPersist: MessageNotificationSnapshot?,
        val shouldDismissBanner: Boolean,
    )

    private data class MarkSeenOutcome(
        val matchedExpectedUser: Boolean,
        val unreadChanged: Boolean,
        val snapshotChanged: Boolean,
    )

    companion object {
        const val CHANNEL_MESSAGES_SOUND: String = "keben_messages_sound_v2"
        const val CHANNEL_MESSAGES_SILENT: String = "keben_messages_silent"
        const val CHANNEL_DAILY_REMINDER: String = "keben_daily_reminder"

        private const val MAX_DETAIL_CHECKS_PER_SYNC: Int = 5
        private const val MAX_CONCURRENT_DETAIL_FETCHES: Int = 3
        private const val MINIMUM_FOREGROUND_SYNC_GAP_MS: Long = 3_000L
        private const val SNAPSHOT_PERSIST_DEBOUNCE_MS: Long = 5_000L
        private const val LIGHT_HAPTIC_DURATION_MS: Long = 12L
        private const val LIGHT_HAPTIC_AMPLITUDE: Int = 80
        private const val REQUEST_SLOT_CONTENT: Int = 1
        private const val REQUEST_SLOT_REPLY: Int = 2
        private const val REQUEST_SLOT_MARK_READ: Int = 3

        private val VIETNAMESE_LOCALE: Locale = Locale.forLanguageTag("vi")
        private val activeInstanceRef = AtomicReference<MessageNotificationCenter?>(null)

        fun activeInstanceOrCreate(context: Context): MessageNotificationCenter {
            activeInstanceRef.get()?.let { existing -> return existing }
            val appContext = context.applicationContext ?: context
            val created = MessageNotificationCenter(
                context = appContext,
                apiProvider = { APIClient.shared },
                soundPlayer = NotificationSoundPlayer(appContext),
                scope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
                secureStore = AndroidKeystoreKeyValueStore(appContext),
            )
            if (activeInstanceRef.compareAndSet(null, created)) {
                createNotificationChannels(appContext)
                return created
            }
            return activeInstanceRef.get() ?: created
        }

        internal const val NOTIFICATION_KEYSTORE_SERVICE: String = "com.keben.notifications"
        internal const val SNAPSHOT_ACCOUNT_PREFIX: String = "notification.snapshot.v1."
        internal const val INTENT_NONCE_ACCOUNT: String = "notification.intent.nonce.v1"
        private const val INTENT_NONCE_BYTES: Int = 32

        internal fun snapshotAccount(userId: String): String = "$SNAPSHOT_ACCOUNT_PREFIX$userId"

        private fun snapshotKey(userId: String): Preferences.Key<String> =
            stringPreferencesKey("keben.msg.snapshot.$userId")

        private fun enabledPreferenceKey(userId: String): Preferences.Key<Boolean> =
            booleanPreferencesKey("keben.msg.enabled.$userId")

        private fun promptedKey(userId: String): Preferences.Key<Boolean> =
            booleanPreferencesKey("keben.msg.prompted.$userId")

        private fun stableRequestCode(identifier: String, slot: Int): Int {
            return (identifier.hashCode() * 31) xor slot
        }

        private fun extractAvatarInitial(rawTitle: String): String? {
            val trimmed = rawTitle.trim()
            if (trimmed.isEmpty()) {
                return null
            }
            val iterator = BreakIterator.getCharacterInstance(VIETNAMESE_LOCALE)
            iterator.setText(trimmed)
            val start = iterator.first()
            val end = iterator.next()
            if (start == BreakIterator.DONE || end == BreakIterator.DONE) {
                return null
            }
            val firstCluster = trimmed.substring(start, end)
            return firstCluster.uppercase(VIETNAMESE_LOCALE).ifEmpty { null }
        }

        private fun monotonicElapsedMs(): Long {
            val elapsed = SystemClock.elapsedRealtime()
            return if (elapsed > 0L) elapsed else System.nanoTime() / 1_000_000L
        }

        private fun cancelNotificationByTag(context: Context, tag: String) {
            cancelNotificationByTagAndId(context, tag, MESSAGE_NOTIFICATION_ID)
            if (!tag.endsWith(REPLY_ERROR_SUFFIX)) {
                cancelNotificationByTagAndId(context, "$tag$REPLY_ERROR_SUFFIX", MESSAGE_NOTIFICATION_ID)
            }
        }

        private fun cancelNotificationByTagAndId(
            context: Context,
            tag: String,
            notificationId: Int,
        ) {
            runCatching {
                NotificationManagerCompat.from(context).cancel(tag, notificationId)
            }
        }

        internal fun isMessageNotificationTag(tag: String?): Boolean =
            tag != null && tag.startsWith(MessageThreadKey.messageNotificationPrefix)

        private fun cancelAllMessageNotifications(context: Context) {
            runCatching {
                val notificationManager = context.getSystemService(NotificationManager::class.java)
                    ?: return
                for (active in notificationManager.activeNotifications) {
                    val tag = active.tag
                    if (isMessageNotificationTag(tag)) {
                        notificationManager.cancel(tag, active.id)
                    }
                }
            }
        }

        private const val EVENT_CASE_DELETED: String = "case_deleted"
        private const val EVENT_CASE_MESSAGE: String = "case_message"
        private const val EVENT_RESYNC: String = "resync"
    }
}
