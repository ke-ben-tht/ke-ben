package com.keben.app.core.security

import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.KeBenJson

sealed class SessionLoadResult {
    data class Loaded(val session: AuthSession) : SessionLoadResult()
    data object Locked : SessionLoadResult()
    data object NotFound : SessionLoadResult()
}

class SessionStore(private val store: SecureKeyValueStore) {
    fun loadWithStatus(): SessionLoadResult {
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
        }
    }

    fun load(): AuthSession? {
        return when (val result = loadWithStatus()) {
            is SessionLoadResult.Loaded -> result.session
            SessionLoadResult.Locked,
            SessionLoadResult.NotFound -> null
        }
    }

    fun save(session: AuthSession) {
        val encoded = KeBenJson.encodeToString(AuthSession.serializer(), session)
            .toByteArray(Charsets.UTF_8)
        try {
            store.saveItem(encoded, SERVICE, ACCOUNT)
        } catch (_: Exception) {
        }
    }

    fun clear() {
        try {
            store.deleteItem(SERVICE, ACCOUNT)
        } catch (_: Exception) {
        }
    }

    companion object {
        const val SERVICE = "com.keben.session"
        const val ACCOUNT = "current"
    }
}
