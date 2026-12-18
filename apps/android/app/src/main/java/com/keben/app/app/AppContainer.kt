package com.keben.app.app

import android.content.ComponentCallbacks2
import android.content.Context
import androidx.compose.runtime.Stable
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.preferencesDataStore
import androidx.lifecycle.ProcessLifecycleOwner
import com.keben.app.core.networking.APIClient
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.NotificationSoundPlayer
import com.keben.app.core.security.AndroidBiometricAuthenticator
import com.keben.app.core.security.AndroidKeystoreKeyValueStore
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.companion.CompanionSessionState
import com.keben.app.features.friends.QrCodeGenerator
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.VaultPdfExporter
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val Context.appearancePreferencesDataStore: DataStore<Preferences> by preferencesDataStore(
    name = "keben.appearance",
)

@Stable
class AppContainer(context: Context) {
    private val appContext: Context = context.applicationContext ?: context
    private val applicationScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val mainScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val vaultTransitionLock = Any()
    private val launchInitialized = AtomicBoolean(false)

    val appearanceStore: DataStore<Preferences> = appContext.appearancePreferencesDataStore
    val apiClient: APIClient by lazy(LazyThreadSafetyMode.PUBLICATION) { APIClient.shared }
    val secureKeyValueStore: SecureKeyValueStore = AndroidKeystoreKeyValueStore(appContext)
    val sessionStore: SessionStore = SessionStore(secureKeyValueStore)
    val soundPlayer: NotificationSoundPlayer = NotificationSoundPlayer(appContext)
    val biometrics: BiometricAuthenticator = AndroidBiometricAuthenticator(appContext)
    val notifications: MessageNotificationCenter = MessageNotificationCenter(
        context = appContext,
        apiProvider = { apiClient },
        soundPlayer = soundPlayer,
        scope = applicationScope,
    )
    val appState: AppState = AppState(
        sessionStore = sessionStore,
        apiProvider = { apiClient },
        notifications = notifications.asAppNotificationCoordinator(),
        friendRealtime = FriendRealtimeHub(externalScope = applicationScope),
        appearanceDataStore = appearanceStore,
        clearDailyReminderAction = { notifications.clearDailyReminder() },
        externalScope = applicationScope,
        loadInitialSessionAsync = true,
    )
    val companionSessionState: CompanionSessionState = CompanionSessionState(
        externalScope = mainScope,
    )

    private val vaultRootDirectory: File = File(
        resolveVaultBaseDirectory(appContext),
        VAULT_ROOT_DIRECTORY_NAME,
    )
    private val vaultTempDirectory: File = File(
        appContext.cacheDir,
        VAULT_TEMP_DIRECTORY_NAME,
    )
    private val vaultShareDirectory: File = File(
        appContext.cacheDir,
        VAULT_SHARE_DIRECTORY_NAME,
    )

    private var trackedVaultUserId: String? = appState.currentSession?.userId
    private val _vaultStore = MutableStateFlow(
        createVaultStore(userScope = trackedVaultUserId),
    )
    val vaultStore: StateFlow<EvidenceVaultStore> = _vaultStore.asStateFlow()

    private val _foregroundResumeNonce = MutableStateFlow(0L)
    val foregroundResumeNonce: StateFlow<Long> = _foregroundResumeNonce.asStateFlow()

    val privacyAutoLockController: PrivacyAutoLockController = PrivacyAutoLockController(
        coroutineScope = mainScope,
        processLifecycleOwner = ProcessLifecycleOwner.get(),
        isSessionActiveProvider = { appState.currentSession != null },
        onEnterBackground = { handleEnterBackground() },
        onAutoLock = { handleAutoLock() },
        onReturnToForeground = { didAutoLockInBackground ->
            handleReturnToForeground(didAutoLockInBackground = didAutoLockInBackground)
        },
    )

    init {
        observeSessionScopeChanges()
    }

    fun initializeOnLaunch() {
        if (!launchInitialized.compareAndSet(false, true)) {
            return
        }
        notifications.configureOnLaunch()
        privacyAutoLockController.start()
        purgeStaleTemporaryVaultFilesAsync(delayMillis = LAUNCH_TEMP_VAULT_PURGE_DELAY_MS)
        applicationScope.launch {
            appState.isInitialSessionLoaded.first { loaded -> loaded }
            reconcileVaultForUser(appState.currentSession?.userId)
            _vaultStore.value.hydrateInitialStateIfNeeded()
        }
    }

    fun reconcileVaultForUser(nextUserId: String?) {
        val oldUserId: String?
        val oldVault: EvidenceVaultStore?
        val newVault: EvidenceVaultStore?
        synchronized(vaultTransitionLock) {
            if (trackedVaultUserId == nextUserId && _vaultStore.value.matchesUserScope(nextUserId)) {
                oldUserId = null
                oldVault = null
                newVault = null
            } else {
                oldUserId = trackedVaultUserId
                trackedVaultUserId = nextUserId
                oldVault = _vaultStore.value
                val createdVault = createVaultStore(userScope = nextUserId)
                _vaultStore.value = createdVault
                newVault = createdVault
            }
        }
        if (oldVault != null) {
            privacyAutoLockController.resetForSessionChange()
            companionSessionState.reset()
            if (oldUserId != null || oldVault.isUnlocked.value) {
                oldVault.lock()
                applicationScope.launch(Dispatchers.IO) {
                    oldVault.purgeAllTemporaryArtifacts()
                    purgeDirectoryFiles(vaultTempDirectory)
                    purgeDirectoryFiles(vaultShareDirectory)
                }
            }
        }
        if (newVault != null) {
            applicationScope.launch {
                newVault.hydrateInitialStateIfNeeded()
            }
        }
    }

    fun purgeStaleTemporaryVaultFiles() {
        _vaultStore.value.purgeAllTemporaryArtifacts()
        purgeDirectoryFiles(vaultTempDirectory)
        purgeDirectoryFiles(vaultShareDirectory)
    }

    fun purgeStaleTemporaryVaultFilesAsync(delayMillis: Long = 0L) {
        applicationScope.launch(Dispatchers.IO) {
            if (delayMillis > 0L) {
                delay(delayMillis)
            }
            purgeStaleTemporaryVaultFiles()
        }
    }

    @Suppress("DEPRECATION")
    fun onTrimMemory(level: Int) {
        if (level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW) {
            _vaultStore.value.clearMemoryCaches()
            QrCodeGenerator.clearCache()
        }
    }

    private fun observeSessionScopeChanges() {
        applicationScope.launch {
            appState.session
                .map { session -> session?.userId }
                .distinctUntilChanged()
                .collect { nextUserId ->
                    reconcileVaultForUser(nextUserId)
                }
        }
    }

    private fun handleEnterBackground() {
        notifications.setActiveThread(null)
        notifications.requestFriendsReconcile()
        notifications.flushSnapshot()
        notifications.scheduleBackgroundRefreshIfNeeded(appState.currentSession)
    }

    private fun handleAutoLock() {
        _vaultStore.value.lock()
        appState.lockPasscodeSession(manual = false)
        companionSessionState.reset()
        purgeStaleTemporaryVaultFilesAsync()
    }

    private fun handleReturnToForeground(didAutoLockInBackground: Boolean) {
        applicationScope.launch {
            val restoredPendingSession = withContext(Dispatchers.IO) {
                appState.reloadPendingKeystoreSessionIfNeeded()
            }
            if (!restoredPendingSession) {
                _foregroundResumeNonce.update { current -> current + 1L }
            }
            _vaultStore.value.refreshBiometryStateAsync()
            if (restoredPendingSession || didAutoLockInBackground) {
                appState.restoreSession()
            }
            notifications.refreshPermissionState()
        }
    }

    private fun createVaultStore(userScope: String?): EvidenceVaultStore {
        return EvidenceVaultStore(
            rootDir = vaultRootDirectory,
            tempDir = vaultTempDirectory,
            secureStore = secureKeyValueStore,
            userScope = userScope,
            biometricsAvailable = { biometrics.canAuthenticate() },
            pdfExporter = VaultPdfExporter(context = appContext),
            deferInitialProbe = true,
            shareDir = vaultShareDirectory,
        )
    }

    companion object {
        private const val VAULT_ROOT_DIRECTORY_NAME: String = "keben_vault"
        private const val VAULT_TEMP_DIRECTORY_NAME: String = "vault_temp"
        private const val VAULT_SHARE_DIRECTORY_NAME: String = "vault_share"
        private const val LAUNCH_TEMP_VAULT_PURGE_DELAY_MS: Long = 1_500L

        private fun resolveVaultBaseDirectory(context: Context): File {
            return runCatching { context.noBackupFilesDir }.getOrNull() ?: context.filesDir
        }

        private fun purgeDirectoryFiles(directory: File) {
            if (!directory.exists() || !directory.isDirectory) {
                return
            }
            val entries = directory.listFiles() ?: return
            for (entry in entries) {
                if (entry.isFile) {
                    runCatching { entry.delete() }
                }
            }
        }
    }
}
