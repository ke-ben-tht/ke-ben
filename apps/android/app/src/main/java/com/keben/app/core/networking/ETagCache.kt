package com.keben.app.core.networking

import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

data class CachedEtagEntry(
    val etag: String,
    val rawBytes: ByteArray,
    val decoded: Any,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is CachedEtagEntry) return false
        return etag == other.etag &&
            rawBytes.contentEquals(other.rawBytes) &&
            decoded == other.decoded
    }

    override fun hashCode(): Int {
        var result = etag.hashCode()
        result = 31 * result + rawBytes.contentHashCode()
        result = 31 * result + decoded.hashCode()
        return result
    }
}

class ETagCache(
    private val maxEntries: Int = defaultMaxEntries,
    private val maxTotalBytes: Int = defaultMaxTotalBytes,
) {
    private class StoredEntry(
        var entry: CachedEtagEntry,
        val encodedPath: String?,
        val weightBytes: Long,
    )

    private val lock = Any()
    private val entries = LinkedHashMap<String, StoredEntry>(16, 0.75f, true)
    private val keysByPath = HashMap<String, MutableSet<String>>()
    private var activeToken: String? = null
    private var totalBytes: Long = 0L
    private var unindexedEntryCount: Int = 0

    fun get(
        token: String,
        key: String,
    ): CachedEtagEntry? = synchronized(lock) {
        if (activeToken != token) {
            resetStorageLocked(token)
            return null
        }
        entries[key]?.entry
    }

    fun put(
        token: String,
        key: String,
        etag: String,
        rawBytes: ByteArray,
        decoded: Any,
    ) {
        val resolvedPath = extractHttpUrlPath(key)
        val canStore = maxEntries > 0 && rawBytes.size.toLong() <= maxTotalBytes.toLong()
        val storedBytes = if (canStore) rawBytes.copyOf() else rawBytes
        putInternal(
            token = token,
            key = key,
            encodedPath = resolvedPath,
            etag = etag,
            storedBytes = storedBytes,
            decoded = decoded,
            weightBytes = storedBytes.size.toLong(),
        )
    }

    internal fun putOwned(
        token: String,
        key: String,
        encodedPath: String?,
        etag: String,
        rawBytes: ByteArray,
        decoded: Any,
        estimatedBytes: Long = rawBytes.size.toLong(),
    ) {
        val resolvedPath = encodedPath ?: extractHttpUrlPath(key)
        putInternal(
            token = token,
            key = key,
            encodedPath = resolvedPath,
            etag = etag,
            storedBytes = rawBytes,
            decoded = decoded,
            weightBytes = maxOf(rawBytes.size.toLong(), estimatedBytes),
        )
    }

    fun updateEtag(
        token: String,
        key: String,
        etag: String,
    ) {
        synchronized(lock) {
            if (activeToken != token) {
                return
            }
            val existingEntry = entries[key] ?: return
            existingEntry.entry = existingEntry.entry.copy(etag = etag)
        }
    }

    fun invalidate(key: String) {
        synchronized(lock) {
            removeKeyLocked(key)
            if (key.startsWith("/")) {
                removeMatchingPathLocked(key)
            }
        }
    }

    fun invalidatePath(path: String) {
        synchronized(lock) {
            removeMatchingPathLocked(path)
        }
    }

    fun invalidatePrefix(prefix: String) {
        if (prefix.isEmpty()) {
            return
        }
        synchronized(lock) {
            if (prefix.startsWith("/")) {
                val pathIterator = keysByPath.entries.iterator()
                while (pathIterator.hasNext()) {
                    val pathEntry = pathIterator.next()
                    if (pathEntry.key.startsWith(prefix)) {
                        pathIterator.remove()
                        for (matchingKey in pathEntry.value) {
                            val removed = entries.remove(matchingKey)
                            if (removed != null) {
                                totalBytes = maxOf(0L, totalBytes - removed.weightBytes)
                            }
                        }
                    }
                }
                if (unindexedEntryCount > 0) {
                    val entryIterator = entries.entries.iterator()
                    while (entryIterator.hasNext()) {
                        val entry = entryIterator.next()
                        if (entry.value.encodedPath == null && entry.key.startsWith(prefix)) {
                            entryIterator.remove()
                            totalBytes = maxOf(0L, totalBytes - entry.value.weightBytes)
                            unindexedEntryCount = maxOf(0, unindexedEntryCount - 1)
                        }
                    }
                }
                return
            }
            val entryIterator = entries.entries.iterator()
            while (entryIterator.hasNext()) {
                val entry = entryIterator.next()
                val stored = entry.value
                val matchesKey = entry.key.startsWith(prefix)
                val matchesPath = stored.encodedPath != null && stored.encodedPath.startsWith(prefix)
                if (matchesKey || matchesPath) {
                    entryIterator.remove()
                    totalBytes = maxOf(0L, totalBytes - stored.weightBytes)
                    untrackRemovedEntryLocked(entry.key, stored.encodedPath)
                }
            }
        }
    }

    fun clear(matchingToken: String? = null): Boolean = synchronized(lock) {
        if (matchingToken != null && activeToken != matchingToken) {
            return@synchronized false
        }
        resetStorageLocked(null)
        true
    }

    private fun putInternal(
        token: String,
        key: String,
        encodedPath: String?,
        etag: String,
        storedBytes: ByteArray,
        decoded: Any,
        weightBytes: Long,
    ) {
        synchronized(lock) {
            if (activeToken != token) {
                resetStorageLocked(token)
            }
            removeKeyLocked(key)
            val entryByteCount = weightBytes.coerceAtLeast(0L)
            if (maxEntries <= 0 || entryByteCount > maxTotalBytes.toLong()) {
                return
            }
            val iterator = entries.entries.iterator()
            while (
                iterator.hasNext() &&
                (entries.size >= maxEntries || totalBytes + entryByteCount > maxTotalBytes.toLong())
            ) {
                val oldestEntry = iterator.next()
                iterator.remove()
                totalBytes = maxOf(0L, totalBytes - oldestEntry.value.weightBytes)
                untrackRemovedEntryLocked(oldestEntry.key, oldestEntry.value.encodedPath)
            }
            entries[key] = StoredEntry(
                entry = CachedEtagEntry(
                    etag = etag,
                    rawBytes = storedBytes,
                    decoded = decoded,
                ),
                encodedPath = encodedPath,
                weightBytes = entryByteCount,
            )
            if (encodedPath != null) {
                keysByPath.getOrPut(encodedPath) { HashSet() }.add(key)
            } else {
                unindexedEntryCount += 1
            }
            totalBytes += entryByteCount
        }
    }

    private fun resetStorageLocked(nextToken: String?) {
        entries.clear()
        keysByPath.clear()
        totalBytes = 0L
        unindexedEntryCount = 0
        activeToken = nextToken
    }

    private fun removeKeyLocked(key: String) {
        val removed = entries.remove(key) ?: return
        totalBytes = maxOf(0L, totalBytes - removed.weightBytes)
        untrackRemovedEntryLocked(key, removed.encodedPath)
    }

    private fun untrackRemovedEntryLocked(
        key: String,
        encodedPath: String?,
    ) {
        if (encodedPath == null) {
            unindexedEntryCount = maxOf(0, unindexedEntryCount - 1)
            return
        }
        val bucket = keysByPath[encodedPath] ?: return
        bucket.remove(key)
        if (bucket.isEmpty()) {
            keysByPath.remove(encodedPath)
        }
    }

    private fun removeMatchingPathLocked(path: String) {
        val matchingKeys = keysByPath.remove(path) ?: return
        for (matchingKey in matchingKeys) {
            val removed = entries.remove(matchingKey)
            if (removed != null) {
                totalBytes = maxOf(0L, totalBytes - removed.weightBytes)
            }
        }
    }

    companion object {
        const val defaultMaxEntries: Int = 64
        const val defaultMaxTotalBytes: Int = 6 * 1024 * 1024
    }
}

internal fun extractHttpUrlPath(rawUrl: String): String? =
    rawUrl.toHttpUrlOrNull()?.encodedPath
