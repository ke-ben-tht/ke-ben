package com.keben.app.core.notifications

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.SoundPool
import android.os.SystemClock
import androidx.annotation.RawRes
import androidx.compose.runtime.Stable
import com.keben.app.R
import java.util.EnumMap
import java.util.EnumSet
import java.util.concurrent.Executor
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

enum class NotificationSoundKind(
    val rawName: String,
    @param:RawRes
    val rawResId: Int,
    val defaultVolume: Float,
) {
    IN_APP_NOTIFY(
        rawName = "keben_notify",
        rawResId = R.raw.keben_notify,
        defaultVolume = 0.86f,
    ),
    INCOMING_POP(
        rawName = "keben_pop",
        rawResId = R.raw.keben_pop,
        defaultVolume = 0.72f,
    ),
    OUTGOING_SEND(
        rawName = "keben_send",
        rawResId = R.raw.keben_send,
        defaultVolume = 0.46f,
    );

    internal val isIncomingDebounced: Boolean
        get() = this == IN_APP_NOTIFY || this == INCOMING_POP
}

internal interface SoundPoolBackend {
    fun load(context: Context?, @RawRes rawResId: Int): Int
    fun play(sampleId: Int, volume: Float): Int
    fun release()
}

private class AndroidSoundPoolBackend(
    private val soundPool: SoundPool,
) : SoundPoolBackend {
    override fun load(context: Context?, @RawRes rawResId: Int): Int {
        val loadContext = context ?: return 0
        return runCatching {
            soundPool.load(loadContext, rawResId, loadPriority)
        }.getOrDefault(0)
    }

    override fun play(sampleId: Int, volume: Float): Int = runCatching {
        soundPool.play(
            sampleId,
            volume,
            volume,
            streamPriority,
            noLoop,
            normalPlaybackRate,
        )
    }.getOrDefault(0)

    override fun release() {
        runCatching {
            soundPool.setOnLoadCompleteListener(null)
            soundPool.release()
        }
    }

    companion object {
        private const val maxStreams: Int = 4
        private const val loadPriority: Int = 1
        private const val streamPriority: Int = 1
        private const val noLoop: Int = 0
        private const val normalPlaybackRate: Float = 1.0f

        fun create(onSampleLoaded: (sampleId: Int, success: Boolean) -> Unit): SoundPoolBackend? =
            runCatching {
                val audioAttributes = AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_ASSISTANCE_SONIFICATION)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                    .build()
                val pool = SoundPool.Builder()
                    .setMaxStreams(maxStreams)
                    .setAudioAttributes(audioAttributes)
                    .build()
                pool.setOnLoadCompleteListener { _, sampleId, status ->
                    onSampleLoaded(sampleId, status == 0)
                }
                AndroidSoundPoolBackend(pool)
            }.getOrNull()
    }
}

@Stable
class NotificationSoundPlayer internal constructor(
    private val appContext: Context?,
    private val clockElapsedMs: () -> Long,
    private val isRingerNormalProvider: (Context?) -> Boolean,
    private val backendFactory: (onSampleLoaded: (sampleId: Int, success: Boolean) -> Unit) -> SoundPoolBackend?,
    private val injectedExecutor: Executor?,
) {
    constructor(context: Context) : this(
        appContext = context.applicationContext ?: context,
        clockElapsedMs = { SystemClock.elapsedRealtime() },
        isRingerNormalProvider = ::isDeviceRingerNormal,
        backendFactory = AndroidSoundPoolBackend::create,
        injectedExecutor = null,
    )

    private data class PendingPlayback(
        val kind: NotificationSoundKind,
        val requestedAtElapsedMs: Long,
    )

    private sealed class PlayDecision {
        data class PlayNow(val backend: SoundPoolBackend, val sampleId: Int) : PlayDecision()
        data object LoadAndPlay : PlayDecision()
        data object WaitForLoad : PlayDecision()
    }

    private val released = AtomicBoolean(false)
    private val executorLock = Any()
    private val stateLock = Any()
    private val soundIdByKind = EnumMap<NotificationSoundKind, Int>(NotificationSoundKind::class.java)
    private val loadingKinds = EnumSet.noneOf(NotificationSoundKind::class.java)
    private val loadedSampleIds = HashSet<Int>()
    private val failedSampleIds = HashSet<Int>()
    private val pendingPlayBySampleId = HashMap<Int, PendingPlayback>()
    private val pendingPlayByKind = EnumMap<NotificationSoundKind, PendingPlayback>(
        NotificationSoundKind::class.java,
    )
    private var ownedExecutor: ExecutorService? = null
    private var backend: SoundPoolBackend? = null
    private var lastIncomingPlayElapsedMs: Long? = null

    fun preloadIfNeeded() {
        dispatchWork {
            preloadInternal()
        }
    }

    fun play(
        kind: NotificationSoundKind,
        isSoundEnabled: Boolean = true,
        force: Boolean = false,
    ) {
        if (!force && !isSoundEnabled) {
            return
        }
        dispatchWork {
            playInternal(
                kind = kind,
                isSoundEnabled = isSoundEnabled,
                force = force,
            )
        }
    }

    fun release() {
        if (!released.compareAndSet(false, true)) {
            return
        }
        val executorToShutdown = synchronized(executorLock) {
            val existing = ownedExecutor
            ownedExecutor = null
            existing
        }
        val backendToRelease = synchronized(stateLock) {
            val existing = backend
            backend = null
            soundIdByKind.clear()
            loadingKinds.clear()
            loadedSampleIds.clear()
            failedSampleIds.clear()
            pendingPlayBySampleId.clear()
            pendingPlayByKind.clear()
            lastIncomingPlayElapsedMs = null
            existing
        }
        runCatching {
            backendToRelease?.release()
        }
        runCatching {
            executorToShutdown?.shutdown()
        }
    }

    private fun dispatchWork(action: () -> Unit) {
        if (released.get()) {
            return
        }
        val targetExecutor = injectedExecutor ?: synchronized(executorLock) {
            if (released.get()) {
                return
            }
            ensureOwnedExecutorLocked()
        }
        runCatching {
            targetExecutor.execute(action)
        }
    }

    private fun ensureOwnedExecutorLocked(): ExecutorService {
        val existing = ownedExecutor
        if (existing != null) {
            return existing
        }
        val created = Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, audioThreadName).apply {
                isDaemon = true
                priority = Thread.NORM_PRIORITY - 1
            }
        }
        ownedExecutor = created
        return created
    }

    private fun preloadInternal() {
        if (released.get()) {
            return
        }
        val activeBackend = ensureBackend() ?: return
        for (kind in NotificationSoundKind.entries) {
            if (released.get()) {
                return
            }
            val shouldLoad = synchronized(stateLock) {
                if (released.get() || backend !== activeBackend || soundIdByKind.containsKey(kind)) {
                    false
                } else {
                    loadingKinds.add(kind)
                }
            }
            if (!shouldLoad) {
                continue
            }
            val readyTarget = loadSampleAndResolvePending(
                activeBackend = activeBackend,
                kind = kind,
            )
            if (readyTarget != null && !released.get() && isRingerNormalProvider(appContext)) {
                runCatching {
                    readyTarget.first.play(readyTarget.second, readyTarget.third.defaultVolume)
                }
            }
        }
    }

    private fun playInternal(
        kind: NotificationSoundKind,
        isSoundEnabled: Boolean,
        force: Boolean,
    ) {
        if (!force && !isSoundEnabled) {
            return
        }
        if (released.get()) {
            return
        }
        if (!isRingerNormalProvider(appContext)) {
            return
        }

        val decision: PlayDecision = synchronized(stateLock) {
            if (released.get()) {
                return
            }
            val nowElapsedMs = clockElapsedMs()
            if (!force && kind.isIncomingDebounced) {
                val previousElapsedMs = lastIncomingPlayElapsedMs
                if (previousElapsedMs != null && nowElapsedMs - previousElapsedMs < minimumIncomingGapMs) {
                    return
                }
                lastIncomingPlayElapsedMs = nowElapsedMs
            }

            val existingSampleId = soundIdByKind[kind]
            val existingBackend = backend
            if (existingSampleId != null && existingBackend != null) {
                if (existingSampleId in loadedSampleIds) {
                    PlayDecision.PlayNow(existingBackend, existingSampleId)
                } else {
                    pendingPlayBySampleId[existingSampleId] = PendingPlayback(
                        kind = kind,
                        requestedAtElapsedMs = nowElapsedMs,
                    )
                    PlayDecision.WaitForLoad
                }
            } else {
                pendingPlayByKind[kind] = PendingPlayback(
                    kind = kind,
                    requestedAtElapsedMs = nowElapsedMs,
                )
                if (loadingKinds.add(kind)) {
                    PlayDecision.LoadAndPlay
                } else {
                    PlayDecision.WaitForLoad
                }
            }
        }

        when (decision) {
            is PlayDecision.PlayNow -> {
                runCatching {
                    decision.backend.play(decision.sampleId, kind.defaultVolume)
                }
            }

            PlayDecision.WaitForLoad -> Unit

            PlayDecision.LoadAndPlay -> {
                val activeBackend = ensureBackend()
                if (activeBackend == null) {
                    synchronized(stateLock) {
                        loadingKinds.remove(kind)
                        pendingPlayByKind.remove(kind)
                    }
                    return
                }
                val readyTarget = loadSampleAndResolvePending(
                    activeBackend = activeBackend,
                    kind = kind,
                )
                if (readyTarget != null && !released.get()) {
                    runCatching {
                        readyTarget.first.play(readyTarget.second, readyTarget.third.defaultVolume)
                    }
                }
            }
        }
    }

    private fun ensureBackend(): SoundPoolBackend? {
        synchronized(stateLock) {
            if (released.get()) {
                return null
            }
            backend?.let { existing -> return existing }
        }
        val created = backendFactory { sampleId, success ->
            handleSampleLoadComplete(sampleId, success)
        } ?: return null

        var discardCreated = false
        val resolved = synchronized(stateLock) {
            if (released.get()) {
                discardCreated = true
                null
            } else {
                val existing = backend
                if (existing != null) {
                    discardCreated = true
                    existing
                } else {
                    backend = created
                    created
                }
            }
        }
        if (discardCreated) {
            runCatching {
                created.release()
            }
        }
        return resolved
    }

    private fun loadSampleAndResolvePending(
        activeBackend: SoundPoolBackend,
        kind: NotificationSoundKind,
    ): Triple<SoundPoolBackend, Int, NotificationSoundKind>? {
        val loadedSampleId = runCatching {
            activeBackend.load(appContext, kind.rawResId)
        }.getOrDefault(0)

        return synchronized(stateLock) {
            loadingKinds.remove(kind)
            val pending = pendingPlayByKind.remove(kind)
            if (released.get() || backend !== activeBackend || loadedSampleId == 0) {
                return@synchronized null
            }
            if (failedSampleIds.remove(loadedSampleId)) {
                return@synchronized null
            }
            soundIdByKind[kind] = loadedSampleId
            if (loadedSampleId in loadedSampleIds) {
                val isFreshPending = pending != null &&
                    clockElapsedMs() - pending.requestedAtElapsedMs <= pendingPlaybackMaxAgeMs
                if (pending != null && isFreshPending) {
                    Triple(activeBackend, loadedSampleId, pending.kind)
                } else {
                    null
                }
            } else {
                if (pending != null) {
                    pendingPlayBySampleId[loadedSampleId] = pending
                }
                null
            }
        }
    }

    private fun handleSampleLoadComplete(sampleId: Int, success: Boolean) {
        if (released.get()) {
            return
        }
        val deferredPlayTarget: Triple<SoundPoolBackend, Int, NotificationSoundKind>? = synchronized(stateLock) {
            if (released.get()) {
                return
            }
            if (!success) {
                loadedSampleIds.remove(sampleId)
                pendingPlayBySampleId.remove(sampleId)
                var removedKnown = false
                val iterator = soundIdByKind.entries.iterator()
                while (iterator.hasNext()) {
                    if (iterator.next().value == sampleId) {
                        iterator.remove()
                        removedKnown = true
                    }
                }
                if (!removedKnown && loadingKinds.isNotEmpty()) {
                    failedSampleIds.add(sampleId)
                }
                return
            }
            failedSampleIds.remove(sampleId)
            loadedSampleIds.add(sampleId)
            val pending = pendingPlayBySampleId.remove(sampleId)
            val activeBackend = backend
            val isFreshPending = pending != null &&
                clockElapsedMs() - pending.requestedAtElapsedMs <= pendingPlaybackMaxAgeMs
            if (pending != null && isFreshPending && activeBackend != null) {
                Triple(activeBackend, sampleId, pending.kind)
            } else {
                null
            }
        }

        if (deferredPlayTarget != null && !released.get() && isRingerNormalProvider(appContext)) {
            runCatching {
                deferredPlayTarget.first.play(
                    deferredPlayTarget.second,
                    deferredPlayTarget.third.defaultVolume,
                )
            }
        }
    }

    companion object {
        const val minimumIncomingGapMs: Long = 180L
        private const val pendingPlaybackMaxAgeMs: Long = 1000L
        private const val audioThreadName: String = "keben-audio"

        private fun isDeviceRingerNormal(context: Context?): Boolean = runCatching {
            val audioManager = context?.getSystemService(AudioManager::class.java)
            audioManager?.ringerMode == AudioManager.RINGER_MODE_NORMAL
        }.getOrDefault(false)
    }
}
