package com.keben.app.app

import android.content.ComponentCallbacks2
import android.content.Context
import androidx.compose.runtime.Stable
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.preferencesDataStore
import androidx.lifecycle.ProcessLifecycleOwner
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.networking.APIClient
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.NotificationSoundPlayer
import com.keben.app.core.security.AndroidBiometricAuthenticator
import com.keben.app.core.security.AndroidKeystoreBiometricStrongGate
import com.keben.app.core.security.AndroidKeystoreKeyValueStore
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.companion.CompanionSessionState
import com.keben.app.features.friends.QrCodeGenerator
import com.keben.app.features.staff.StaffRestorativeProgressStore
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
    private val apiClientLazy: Lazy<APIClient> = lazy(LazyThreadSafetyMode.PUBLICATION) { APIClient.shared }
    val apiClient: APIClient
        get() = apiClientLazy.value
    val secureKeyValueStore: SecureKeyValueStore = AndroidKeystoreKeyValueStore(appContext)
    val sessionStore: SessionStore = SessionStore(secureKeyValueStore)
    val soundPlayer: NotificationSoundPlayer = NotificationSoundPlayer(appContext)
    val biometrics: BiometricAuthenticator = AndroidBiometricAuthenticator(appContext)
    val notifications: MessageNotificationCenter = MessageNotificationCenter(
        context = appContext,
        apiProvider = { apiClient },
        soundPlayer = soundPlayer,
        scope = applicationScope,
        secureStore = secureKeyValueStore,
    )
    val appState: AppState = AppState(
        sessionStore = sessionStore,
        apiProvider = { apiClient },
        notifications = notifications.asAppNotificationCoordinator(),
        friendRealtime = FriendRealtimeHub(externalScope = applicationScope),
        appearanceDataStore = appearanceStore,
        clearDailyReminderAction = { notifications.clearDailyReminder() },
        clearStaffRestorativeProgressAction = { userId ->
            StaffRestorativeProgressStore.clear(
                context = appContext,
                secureStore = secureKeyValueStore,
                userId = userId,
            )
        },
        externalScope = applicationScope,
        loadInitialSessionAsync = true,
    )
    val companionSessionState: CompanionSessionState = CompanionSessionState(
        externalScope = mainScope,
    )

    private val vaultRootDirectory: File by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
        File(
            resolveVaultBaseDirectory(appContext),
            VAULT_ROOT_DIRECTORY_NAME,
        )
    }
    private val vaultTempDirectory: File by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
        File(
            appContext.cacheDir,
            VAULT_TEMP_DIRECTORY_NAME,
        )
    }
    private val vaultShareDirectory: File by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
        File(
            appContext.cacheDir,
            VAULT_SHARE_DIRECTORY_NAME,
        )
    }
    private val staffExportsDirectory: File by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
        File(
            appContext.cacheDir,
            STAFF_EXPORTS_DIRECTORY_NAME,
        )
    }

    private var trackedVaultUserId: String? = appState.currentSession?.userId
    private val _vaultStore = MutableStateFlow(
        createVaultStore(userScope = trackedVaultUserId),
    )
    val vaultStore: StateFlow<EvidenceVaultStore> = _vaultStore.asStateFlow()

    private val _foregroundResumeNonce = MutableStateFlow(0L)
    val foregroundResumeNonce: StateFlow<Long> = _foregroundResumeNonce.asStateFlow()

    private val _isStaffSessionLocked = MutableStateFlow(false)
    val isStaffSessionLocked: StateFlow<Boolean> = _isStaffSessionLocked.asStateFlow()

    fun lockStaffSession() {
        val role = appState.currentSession?.role ?: return
        if (StaffPortalHelpers.isStaffPortalRole(role)) {
            _isStaffSessionLocked.value = true
        }
    }

    fun unlockStaffSession() {
        _isStaffSessionLocked.value = false
    }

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
        val launchCutoffMillis = (System.currentTimeMillis() - LAUNCH_TEMP_CUTOFF_MARGIN_MS)
            .coerceAtLeast(0L)
        notifications.configureOnLaunch()
        privacyAutoLockController.start()
        purgeStaleTemporaryVaultFilesAsync(
            delayMillis = LAUNCH_TEMP_VAULT_PURGE_DELAY_MS,
            modifiedBeforeMillis = launchCutoffMillis,
        )
        applicationScope.launch {
            biometrics.refreshCanAuthenticate()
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
            _isStaffSessionLocked.value = false
            companionSessionState.reset()
            val shouldPurgeTemps = oldUserId != null || oldVault.isUnlocked.value
            oldVault.close()
            if (oldUserId != null) {
                PrivateClipboard.clearIfOwnedOrExpired(appContext)
            }
            if (shouldPurgeTemps) {
                applicationScope.launch(Dispatchers.IO) {
                    oldVault.purgeAllTemporaryArtifacts()
                    val activeProtectedPaths = _vaultStore.value.snapshotActiveTempFilePaths()
                    val oldScopedTempDir = vaultTempDirectoryFor(oldUserId)
                    val newScopedTempDir = vaultTempDirectoryFor(nextUserId)
                    if (oldScopedTempDir != newScopedTempDir) {
                        purgeDirectoryFiles(
                            directory = oldScopedTempDir,
                            protectedPaths = activeProtectedPaths,
                        )
                    }
                    purgeDirectoryFiles(
                        directory = vaultShareDirectory,
                        protectedPaths = activeProtectedPaths,
                    )
                    purgeDirectoryFiles(directory = staffExportsDirectory)
                }
            }
        }
        if (newVault != null) {
            applicationScope.launch {
                newVault.hydrateInitialStateIfNeeded()
            }
        }
    }

    fun purgeStaleTemporaryVaultFiles(modifiedBeforeMillis: Long? = null) {
        val activeVault = _vaultStore.value
        val protectedPaths = if (modifiedBeforeMillis != null) {
            activeVault.snapshotActiveTempFilePaths()
        } else {
            emptySet()
        }
        if (modifiedBeforeMillis != null) {
            activeVault.purgeStaleTemporaryArtifacts(modifiedBeforeMillis)
        } else {
            activeVault.purgeAllTemporaryArtifacts()
        }
        purgeDirectoryTreeFiles(
            directory = vaultTempDirectory,
            modifiedBeforeMillis = modifiedBeforeMillis,
            protectedPaths = protectedPaths,
        )
        purgeDirectoryFiles(
            directory = vaultShareDirectory,
            modifiedBeforeMillis = modifiedBeforeMillis,
            protectedPaths = protectedPaths,
        )
        purgeDirectoryFiles(
            directory = staffExportsDirectory,
            modifiedBeforeMillis = modifiedBeforeMillis,
        )
        (secureKeyValueStore as? AndroidKeystoreKeyValueStore)
            ?.purgeStaleStagingFiles(modifiedBeforeMillis)
    }

    fun purgeStaleTemporaryVaultFilesAsync(
        delayMillis: Long = 0L,
        modifiedBeforeMillis: Long? = null,
    ) {
        applicationScope.launch(Dispatchers.IO) {
            if (delayMillis > 0L) {
                delay(delayMillis)
            }
            purgeStaleTemporaryVaultFiles(modifiedBeforeMillis = modifiedBeforeMillis)
        }
    }

    @Suppress("DEPRECATION")
    fun onTrimMemory(level: Int) {
        if (level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW) {
            _vaultStore.value.clearMemoryCaches()
            QrCodeGenerator.clearCache()
            if (apiClientLazy.isInitialized()) {
                apiClient.trimMemoryCaches()
            }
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
        notifications.requestCasesReconcile()
        notifications.flushSnapshot()
        notifications.scheduleBackgroundRefreshIfNeeded(appState.currentSession)
    }

    private fun handleAutoLock() {
        _vaultStore.value.lock()
        appState.lockPasscodeSession(manual = false)
        lockStaffSession()
        companionSessionState.reset()
        PrivateClipboard.clearIfOwnedOrExpired(appContext)
        purgeStaleTemporaryVaultFilesAsync()
    }

    private fun handleReturnToForeground(didAutoLockInBackground: Boolean) {
        PrivateClipboard.clearIfExpired(appContext)
        applicationScope.launch {
            val restoredPendingSession = withContext(Dispatchers.IO) {
                appState.reloadPendingKeystoreSessionIfNeeded()
            }
            if (!restoredPendingSession) {
                _foregroundResumeNonce.update { current -> current + 1L }
            }
            biometrics.refreshCanAuthenticate()
            _vaultStore.value.hydrateInitialStateIfNeeded()
            _vaultStore.value.refreshExistingVaultDataAsync()
            if (restoredPendingSession || didAutoLockInBackground) {
                appState.restoreSession()
            }
            notifications.refreshPermissionState()
        }
    }

    private fun vaultTempDirectoryFor(userScope: String?): File {
        val scopeSegment = EvidenceVaultStore.sanitizedScope(userScope) ?: DEFAULT_TEMP_SCOPE_NAME
        return File(vaultTempDirectory, scopeSegment)
    }

    private fun createVaultStore(userScope: String?): EvidenceVaultStore {
        return EvidenceVaultStore(
            rootDirProvider = { vaultRootDirectory },
            tempDirProvider = { vaultTempDirectoryFor(userScope) },
            secureStore = secureKeyValueStore,
            userScope = userScope,
            biometricsAvailable = { biometrics.canAuthenticateState.value },
            biometricsState = biometrics.canAuthenticateState,
            refreshBiometricsAction = { biometrics.refreshCanAuthenticate() },
            pdfExporter = VaultPdfExporter(context = appContext),
            deferInitialProbe = true,
            shareDirProvider = { vaultShareDirectory },
            onPinUnlocked = {
                biometrics.resetEnrollmentInvalidation(BiometricGateDomain.VAULT)
            },
            biometricGate = AndroidKeystoreBiometricStrongGate,
            isBiometricEnrollmentValid = {
                biometrics.isEnrollmentValid(BiometricGateDomain.VAULT)
            },
        )
    }

    companion object {
        private const val VAULT_ROOT_DIRECTORY_NAME: String = "keben_vault"
        private const val VAULT_TEMP_DIRECTORY_NAME: String = "vault_temp"
        private const val VAULT_SHARE_DIRECTORY_NAME: String = "vault_share"
        private const val STAFF_EXPORTS_DIRECTORY_NAME: String = "staff_exports"
        private const val DEFAULT_TEMP_SCOPE_NAME: String = "default"
        private const val LAUNCH_TEMP_VAULT_PURGE_DELAY_MS: Long = 1_500L
        private const val LAUNCH_TEMP_CUTOFF_MARGIN_MS: Long = 2_000L

        private fun resolveVaultBaseDirectory(context: Context): File {
            return runCatching { context.noBackupFilesDir }.getOrNull() ?: context.filesDir
        }

        internal fun purgeDirectoryFiles(
            directory: File,
            modifiedBeforeMillis: Long? = null,
            protectedPaths: Set<String> = emptySet(),
        ) {
            if (!directory.exists() || !directory.isDirectory) {
                return
            }
            val entries = directory.listFiles() ?: return
            for (entry in entries) {
                if (!entry.isFile) {
                    continue
                }
                if (EvidenceVaultStore.isProtectedTempFileOrStaging(entry, protectedPaths)) {
                    continue
                }
                if (modifiedBeforeMillis != null && entry.lastModified() >= modifiedBeforeMillis) {
                    continue
                }
                runCatching { entry.delete() }
            }
        }

        internal fun purgeDirectoryTreeFiles(
            directory: File,
            modifiedBeforeMillis: Long? = null,
            protectedPaths: Set<String> = emptySet(),
        ) {
            if (!directory.exists() || !directory.isDirectory) {
                return
            }
            val entries = directory.listFiles() ?: return
            for (entry in entries) {
                if (entry.isDirectory) {
                    purgeDirectoryTreeFiles(
                        directory = entry,
                        modifiedBeforeMillis = modifiedBeforeMillis,
                        protectedPaths = protectedPaths,
                    )
                } else if (entry.isFile) {
                    if (EvidenceVaultStore.isProtectedTempFileOrStaging(entry, protectedPaths)) {
                        continue
                    }
                    if (modifiedBeforeMillis != null && entry.lastModified() >= modifiedBeforeMillis) {
                        continue
                    }
                    runCatching { entry.delete() }
                }
            }
        }
    }
}
