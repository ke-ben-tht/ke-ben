package com.keben.app.core.security

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PersistableBundle
import android.os.SystemClock

internal interface ClipboardAccess {
    fun hasGuaranteedClipboardAccess(): Boolean
    fun hasPrimaryClip(): Boolean
    fun readPrimaryClipText(): String?
    fun readPrimaryClipLabel(): String?
    fun clearPrimaryClip(): Boolean
}

private class AndroidClipboardAccess(
    private val clipboardManager: ClipboardManager,
    private val hasWindowFocus: Boolean,
) : ClipboardAccess {
    override fun hasGuaranteedClipboardAccess(): Boolean {
        return Build.VERSION.SDK_INT < Build.VERSION_CODES.Q || hasWindowFocus
    }

    override fun hasPrimaryClip(): Boolean {
        return try {
            clipboardManager.hasPrimaryClip()
        } catch (_: RuntimeException) {
            false
        }
    }

    override fun readPrimaryClipText(): String? {
        return try {
            if (!clipboardManager.hasPrimaryClip()) {
                return null
            }
            val primaryClip = clipboardManager.primaryClip ?: return null
            if (primaryClip.itemCount <= 0) {
                return null
            }
            primaryClip.getItemAt(0)?.text?.toString()
        } catch (_: RuntimeException) {
            null
        }
    }

    override fun readPrimaryClipLabel(): String? {
        return try {
            clipboardManager.primaryClipDescription?.label?.toString()
        } catch (_: RuntimeException) {
            null
        }
    }

    override fun clearPrimaryClip(): Boolean {
        return try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                clipboardManager.clearPrimaryClip()
            } else {
                clipboardManager.setPrimaryClip(ClipData.newPlainText("", ""))
            }
            true
        } catch (_: RuntimeException) {
            false
        }
    }
}

object PrivateClipboard {
    const val DEFAULT_EXPIRATION_MS = 120_000L

    internal const val CLIP_LABEL = "Kề Bên"
    private const val MIN_EXPIRATION_MS = 1_000L
    private const val EXTRA_IS_SENSITIVE_COMPAT = "android.content.extra.IS_SENSITIVE"

    private data class PendingClipboardExpiry(
        val expectedHash: String,
        val expectedLength: Int,
        val expiresAtElapsedMs: Long,
    )

    private val lock = Any()
    private var mainHandler: Handler? = null
    private var pendingClearRunnable: Runnable? = null
    private var pendingExpiry: PendingClipboardExpiry? = null
    @Volatile
    private var hasAppWindowFocus: Boolean = false

    internal var elapsedRealtimeProvider: () -> Long = ::defaultElapsedRealtimeMs

    fun copy(
        context: Context,
        text: String,
        expiresAfterMs: Long = DEFAULT_EXPIRATION_MS,
    ) {
        val appContext = context.applicationContext ?: context
        val clipboardManager = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
            ?: return
        val clipData = ClipData.newPlainText(CLIP_LABEL, text)
        val extras = PersistableBundle()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            extras.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
        } else {
            extras.putBoolean(EXTRA_IS_SENSITIVE_COMPAT, true)
        }
        clipData.description.extras = extras
        try {
            clipboardManager.setPrimaryClip(clipData)
        } catch (_: RuntimeException) {
            return
        }

        val delayMs = expiresAfterMs.coerceAtLeast(MIN_EXPIRATION_MS)
        val expectedLength = text.length
        val expectedHash = AesGcmCrypto.sha256Hex(text.toByteArray(Charsets.UTF_8))
        val expiresAtElapsedMs = elapsedRealtimeProvider() + delayMs
        val entry = PendingClipboardExpiry(
            expectedHash = expectedHash,
            expectedLength = expectedLength,
            expiresAtElapsedMs = expiresAtElapsedMs,
        )
        val clearTask = object : Runnable {
            override fun run() {
                synchronized(lock) {
                    if (pendingClearRunnable === this) {
                        pendingClearRunnable = null
                    }
                }
                clearIfExpired(appContext)
            }
        }
        synchronized(lock) {
            pendingExpiry = entry
            val handler = mainHandler ?: Looper.getMainLooper()?.let { Handler(it) }?.also {
                mainHandler = it
            }
            if (handler != null) {
                pendingClearRunnable?.let { existingTask ->
                    handler.removeCallbacks(existingTask)
                }
                pendingClearRunnable = clearTask
                handler.postDelayed(clearTask, delayMs)
            }
        }
    }

    fun onWindowFocusChanged(context: Context, hasFocus: Boolean) {
        hasAppWindowFocus = hasFocus
        if (hasFocus) {
            clearIfExpired(context)
        }
    }

    fun clearIfExpired(context: Context) {
        val appContext = context.applicationContext ?: context
        val clipboardManager = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
            ?: return
        clearWithAccess(
            access = AndroidClipboardAccess(
                clipboardManager = clipboardManager,
                hasWindowFocus = hasAppWindowFocus,
            ),
            forceImmediate = false,
            nowElapsedMs = elapsedRealtimeProvider(),
        )
    }

    fun clearIfOwnedOrExpired(context: Context) {
        val appContext = context.applicationContext ?: context
        val clipboardManager = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
            ?: return
        clearWithAccess(
            access = AndroidClipboardAccess(
                clipboardManager = clipboardManager,
                hasWindowFocus = hasAppWindowFocus,
            ),
            forceImmediate = true,
            nowElapsedMs = elapsedRealtimeProvider(),
        )
    }

    internal fun recordPendingCopyForTesting(
        text: String,
        expiresAfterMs: Long,
    ) {
        val delayMs = expiresAfterMs.coerceAtLeast(MIN_EXPIRATION_MS)
        val entry = PendingClipboardExpiry(
            expectedHash = AesGcmCrypto.sha256Hex(text.toByteArray(Charsets.UTF_8)),
            expectedLength = text.length,
            expiresAtElapsedMs = elapsedRealtimeProvider() + delayMs,
        )
        synchronized(lock) {
            pendingExpiry = entry
        }
    }

    internal fun hasPendingClearForTesting(): Boolean = synchronized(lock) {
        pendingExpiry != null
    }

    internal fun resetForTesting() {
        synchronized(lock) {
            val handler = mainHandler
            val existing = pendingClearRunnable
            if (handler != null && existing != null) {
                handler.removeCallbacks(existing)
            }
            pendingClearRunnable = null
            pendingExpiry = null
        }
        hasAppWindowFocus = false
        elapsedRealtimeProvider = ::defaultElapsedRealtimeMs
    }

    internal fun clearWithAccess(
        access: ClipboardAccess,
        forceImmediate: Boolean,
        nowElapsedMs: Long = elapsedRealtimeProvider(),
    ): Boolean {
        val entry = synchronized(lock) {
            val current = pendingExpiry ?: return false
            if (!forceImmediate && nowElapsedMs < current.expiresAtElapsedMs) {
                return false
            }
            if (forceImmediate) {
                val handler = mainHandler
                val existingTask = pendingClearRunnable
                if (handler != null && existingTask != null) {
                    handler.removeCallbacks(existingTask)
                }
                pendingClearRunnable = null
                val expiredNow = current.copy(expiresAtElapsedMs = 0L)
                pendingExpiry = expiredNow
                expiredNow
            } else {
                current
            }
        }

        val clipLabel = access.readPrimaryClipLabel()
        if (clipLabel != null && clipLabel != CLIP_LABEL) {
            clearPendingEntryIfSame(entry)
            return false
        }
        if (clipLabel == null) {
            if (!access.hasPrimaryClip()) {
                if (access.hasGuaranteedClipboardAccess()) {
                    clearPendingEntryIfSame(entry)
                    return true
                }
                return false
            }
            if (access.hasGuaranteedClipboardAccess()) {
                clearPendingEntryIfSame(entry)
                return false
            }
            return false
        }

        val currentText = access.readPrimaryClipText()
        if (currentText != null) {
            val matches = currentText.length == entry.expectedLength &&
                AesGcmCrypto.sha256Hex(currentText.toByteArray(Charsets.UTF_8)) == entry.expectedHash
            if (!matches) {
                clearPendingEntryIfSame(entry)
                return false
            }
            val cleared = access.clearPrimaryClip()
            if (cleared) {
                clearPendingEntryIfSame(entry)
            }
            return cleared
        }

        if (!access.hasPrimaryClip()) {
            if (access.hasGuaranteedClipboardAccess()) {
                clearPendingEntryIfSame(entry)
                return true
            }
            return false
        }

        val attempted = access.clearPrimaryClip()
        if (attempted && !access.hasPrimaryClip()) {
            clearPendingEntryIfSame(entry)
            return true
        }
        return false
    }

    private fun clearPendingEntryIfSame(expected: PendingClipboardExpiry) {
        synchronized(lock) {
            val current = pendingExpiry
            if (
                current != null &&
                current.expectedHash == expected.expectedHash &&
                current.expectedLength == expected.expectedLength &&
                current.expiresAtElapsedMs == expected.expiresAtElapsedMs
            ) {
                pendingExpiry = null
            }
        }
    }

    private fun defaultElapsedRealtimeMs(): Long {
        val elapsed = try {
            SystemClock.elapsedRealtime()
        } catch (_: Throwable) {
            0L
        }
        return if (elapsed > 0L) elapsed else System.nanoTime() / 1_000_000L
    }
}
