package com.keben.app.core.security

import android.content.Context
import android.os.Build
import android.util.Log
import androidx.core.content.edit
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.KeBenJson
import java.io.IOException
import java.util.Arrays
import java.util.concurrent.atomic.AtomicBoolean

sealed class SessionLoadResult {
    data class Loaded(val session: AuthSession) : SessionLoadResult()
    data object Locked : SessionLoadResult()
    data object NotFound : SessionLoadResult()
}

internal interface SessionPendingClearStore {
    fun isPendingClear(): Boolean
    fun setPendingClear(pending: Boolean)
}

internal class InMemorySessionPendingClearStore : SessionPendingClearStore {
    private val pending = AtomicBoolean(false)

    override fun isPendingClear(): Boolean = pending.get()

    override fun setPendingClear(pending: Boolean) {
        this.pending.set(pending)
    }
}

private class DeviceProtectedSessionPendingClearStore(
    private val context: Context,
) : SessionPendingClearStore {
    private val deviceProtectedContext: Context by lazy(LazyThreadSafetyMode.PUBLICATION) {
        context.createDeviceProtectedStorageContext()
    }

    override fun isPendingClear(): Boolean {
        return try {
            deviceProtectedContext
                .getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
                .getBoolean(KEY_PENDING_CLEAR, false)
        } catch (_: Throwable) {
            false
        }
    }

    override fun setPendingClear(pending: Boolean) {
        try {
            deviceProtectedContext
                .getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
                .edit(commit = true) {
                    putBoolean(KEY_PENDING_CLEAR, pending)
                }
        } catch (_: Throwable) {
        }
    }

    companion object {
        private const val PREFS_NAME = "keben_session_flags"
        private const val KEY_PENDING_CLEAR = "pending_clear"
    }
}

class SessionStore internal constructor(
    private val store: SecureKeyValueStore,
    private val pendingClearStore: SessionPendingClearStore,
) {
    constructor(store: SecureKeyValueStore) : this(
        store = store,
        pendingClearStore = defaultPendingClearStore(store),
    )

    fun loadWithStatus(): SessionLoadResult {
        if (pendingClearStore.isPendingClear()) {
            tryDeleteWithRetry()
            return SessionLoadResult.NotFound
        }
        val rawBytes = try {
            store.loadItem(SERVICE, ACCOUNT)
        } catch (_: KeystoreLockedException) {
            return SessionLoadResult.Locked
        } catch (_: KeystoreCorruptionException) {
            return SessionLoadResult.NotFound
        } catch (_: Exception) {
            return SessionLoadResult.NotFound
        } ?: return SessionLoadResult.NotFound

        return try {
            val decoded = KeBenJson.decodeFromString(
                AuthSession.serializer(),
                rawBytes.toString(Charsets.UTF_8),
            )
            SessionLoadResult.Loaded(decoded)
        } catch (_: Exception) {
            SessionLoadResult.NotFound
        } finally {
            Arrays.fill(rawBytes, 0.toByte())
        }
    }

    fun load(): AuthSession? {
        return when (val result = loadWithStatus()) {
            is SessionLoadResult.Loaded -> result.session
            SessionLoadResult.Locked,
            SessionLoadResult.NotFound -> null
        }
    }

    fun save(session: AuthSession): Boolean {
        val encoded = KeBenJson.encodeToString(AuthSession.serializer(), session)
            .toByteArray(Charsets.UTF_8)
        return try {
            store.saveItem(encoded, SERVICE, ACCOUNT)
            pendingClearStore.setPendingClear(false)
            true
        } catch (error: Exception) {
            logStorageWarning("Failed to persist session", error)
            false
        } finally {
            Arrays.fill(encoded, 0.toByte())
        }
    }

    fun clear(): Boolean {
        pendingClearStore.setPendingClear(true)
        return tryDeleteWithRetry()
    }

    private fun tryDeleteWithRetry(): Boolean {
        repeat(DELETE_MAX_ATTEMPTS) { attempt ->
            try {
                store.deleteItem(SERVICE, ACCOUNT)
                pendingClearStore.setPendingClear(false)
                return true
            } catch (locked: KeystoreLockedException) {
                logStorageWarning("Keystore locked while clearing session", locked)
                return false
            } catch (ioError: IOException) {
                if (attempt == DELETE_MAX_ATTEMPTS - 1) {
                    logStorageWarning("IO error while clearing session", ioError)
                }
            } catch (error: Exception) {
                logStorageWarning("Failed to clear session", error)
                return false
            }
        }
        return false
    }

    private fun logStorageWarning(message: String, error: Throwable) {
        if (Build.VERSION.SDK_INT > 0) {
            runCatching {
                Log.w(LOG_TAG, "$message (${error.javaClass.simpleName})")
            }
        }
    }

    companion object {
        const val SERVICE = "com.keben.session"
        const val ACCOUNT = "current"
        private const val DELETE_MAX_ATTEMPTS = 2
        private const val LOG_TAG = "KeBenSessionStore"

        private fun defaultPendingClearStore(store: SecureKeyValueStore): SessionPendingClearStore {
            return if (store is AndroidKeystoreKeyValueStore && Build.VERSION.SDK_INT > 0) {
                DeviceProtectedSessionPendingClearStore(store.appContext)
            } else {
                InMemorySessionPendingClearStore()
            }
        }
    }
}
