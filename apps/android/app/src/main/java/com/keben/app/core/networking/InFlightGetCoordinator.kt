package com.keben.app.core.networking

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch

class InFlightGetCoordinator(
    private val scope: CoroutineScope? = null,
) {
    private class Entry(
        val generation: Long,
        val urlPart: String,
        val encodedPath: String?,
        var waiters: Int,
        val deferred: CompletableDeferred<Any?>,
    ) {
        var job: Job? = null
    }

    private val lock = Any()
    private val internalScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val entries = HashMap<String, Entry>()
    private var nextGeneration: Long = 0L

    suspend fun <T> run(
        key: String,
        block: suspend () -> T,
    ): T = run(
        key = key,
        encodedPath = null,
        block = block,
    )

    suspend fun <T> run(
        key: String,
        encodedPath: String?,
        block: suspend () -> T,
    ): T {
        currentCoroutineContext().ensureActive()
        val urlPart = extractUrlPart(key)
        val resolvedEncodedPath = encodedPath ?: extractHttpUrlPath(urlPart)

        var entryToStart: Entry? = null
        val entry = synchronized(lock) {
            val existingEntry = entries[key]
            if (existingEntry != null && !existingEntry.deferred.isCompleted) {
                existingEntry.waiters += 1
                existingEntry
            } else {
                nextGeneration += 1L
                val createdEntry = Entry(
                    generation = nextGeneration,
                    urlPart = urlPart,
                    encodedPath = resolvedEncodedPath,
                    waiters = 1,
                    deferred = CompletableDeferred(),
                )
                createdEntry.job = createExecutionJob(
                    key = key,
                    entry = createdEntry,
                    block = block,
                )
                entries[key] = createdEntry
                entryToStart = createdEntry
                createdEntry
            }
        }

        return try {
            entryToStart?.job?.start()
            @Suppress("UNCHECKED_CAST")
            entry.deferred.await() as T
        } finally {
            releaseWaiter(key, entry)
        }
    }

    fun invalidate(key: String) {
        synchronized(lock) {
            entries.remove(key)
            val isPathKey = key.startsWith("/")
            val iterator = entries.entries.iterator()
            while (iterator.hasNext()) {
                val entry = iterator.next().value
                val matchesExactUrl = entry.urlPart == key
                val matchesExactPath = isPathKey && entry.encodedPath == key
                if (matchesExactUrl || matchesExactPath) {
                    iterator.remove()
                }
            }
        }
    }

    fun invalidatePath(path: String) {
        synchronized(lock) {
            val iterator = entries.entries.iterator()
            while (iterator.hasNext()) {
                if (iterator.next().value.encodedPath == path) {
                    iterator.remove()
                }
            }
        }
    }

    fun invalidatePrefix(prefix: String) {
        if (prefix.isEmpty()) {
            return
        }
        synchronized(lock) {
            val iterator = entries.entries.iterator()
            while (iterator.hasNext()) {
                val mapEntry = iterator.next()
                val entry = mapEntry.value
                val matchesKey = mapEntry.key.startsWith(prefix)
                val matchesUrl = entry.urlPart.startsWith(prefix)
                val matchesPath = entry.encodedPath != null && entry.encodedPath.startsWith(prefix)
                if (matchesKey || matchesUrl || matchesPath) {
                    iterator.remove()
                }
            }
        }
    }

    fun clearForAuthKey(authKey: String) {
        val prefix = "$authKey|"
        synchronized(lock) {
            val iterator = entries.entries.iterator()
            while (iterator.hasNext()) {
                if (iterator.next().key.startsWith(prefix)) {
                    iterator.remove()
                }
            }
        }
    }

    fun clear() {
        synchronized(lock) {
            entries.clear()
        }
    }

    private fun <T> createExecutionJob(
        key: String,
        entry: Entry,
        block: suspend () -> T,
    ): Job {
        val targetScope = scope ?: internalScope
        return targetScope.launch(start = CoroutineStart.LAZY) {
            try {
                val value = block()
                finishEntry(key, entry)
                entry.deferred.complete(value)
            } catch (cancellation: CancellationException) {
                finishEntry(key, entry)
                entry.deferred.cancel(cancellation)
                throw cancellation
            } catch (error: Throwable) {
                finishEntry(key, entry)
                entry.deferred.completeExceptionally(error)
            }
        }
    }

    private fun releaseWaiter(
        key: String,
        entry: Entry,
    ) {
        var jobToCancel: Job? = null
        var shouldCancelDeferred = false
        synchronized(lock) {
            entry.waiters = maxOf(0, entry.waiters - 1)
            if (entry.waiters == 0 && !entry.deferred.isCompleted) {
                if (entries[key] === entry) {
                    entries.remove(key)
                }
                jobToCancel = entry.job
                shouldCancelDeferred = true
            }
        }
        if (shouldCancelDeferred) {
            jobToCancel?.cancel()
            entry.deferred.cancel()
        }
    }

    private fun finishEntry(
        key: String,
        entry: Entry,
    ) {
        synchronized(lock) {
            if (entries[key] === entry) {
                entries.remove(key)
            }
        }
    }

    private fun extractUrlPart(key: String): String =
        key.substringAfter('|', missingDelimiterValue = key)

    companion object {
        fun keyFor(
            token: String,
            url: String,
        ): String = "$token|$url"
    }
}
