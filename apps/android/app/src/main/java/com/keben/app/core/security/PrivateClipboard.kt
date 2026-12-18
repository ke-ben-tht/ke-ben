package com.keben.app.core.security

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PersistableBundle

object PrivateClipboard {
    const val DEFAULT_EXPIRATION_MS = 120_000L

    private const val MIN_EXPIRATION_MS = 1_000L
    private const val CLIP_LABEL = "Kề Bên"
    private const val EXTRA_IS_SENSITIVE_COMPAT = "android.content.extra.IS_SENSITIVE"

    private val lock = Any()
    private var mainHandler: Handler? = null
    private var pendingClearRunnable: Runnable? = null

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
        val clearTask = object : Runnable {
            override fun run() {
                synchronized(lock) {
                    if (pendingClearRunnable === this) {
                        pendingClearRunnable = null
                    }
                }
                clearIfHashMatches(appContext, expectedHash, expectedLength)
            }
        }
        synchronized(lock) {
            val handler = mainHandler ?: Looper.getMainLooper()?.let { Handler(it) }?.also {
                mainHandler = it
            } ?: return
            pendingClearRunnable?.let { existingTask ->
                handler.removeCallbacks(existingTask)
            }
            pendingClearRunnable = clearTask
            handler.postDelayed(clearTask, delayMs)
        }
    }

    private fun clearIfHashMatches(
        appContext: Context,
        expectedHash: String,
        expectedLength: Int,
    ) {
        val clipboardManager = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
            ?: return
        val currentText = readCurrentClipText(clipboardManager) ?: return
        if (currentText.length != expectedLength) {
            return
        }
        val currentHash = AesGcmCrypto.sha256Hex(currentText.toByteArray(Charsets.UTF_8))
        if (currentHash != expectedHash) {
            return
        }
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                clipboardManager.clearPrimaryClip()
            } else {
                clipboardManager.setPrimaryClip(ClipData.newPlainText("", ""))
            }
        } catch (_: RuntimeException) {
        }
    }

    private fun readCurrentClipText(clipboardManager: ClipboardManager): String? {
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
}
