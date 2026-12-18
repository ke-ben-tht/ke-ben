package com.keben.app.core.models

import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeFormatterBuilder
import java.time.format.DateTimeParseException
import java.time.format.FormatStyle
import java.time.temporal.ChronoUnit
import java.util.LinkedHashMap
import java.util.Locale

object OccurredAtFormatter {
    val vietnamZone: ZoneId = ZoneId.of("Asia/Ho_Chi_Minh")

    private val localRfc3339Formatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.ROOT)

    fun formatLocalRfc3339(
        instant: Instant,
        zone: ZoneId = vietnamZone,
    ): String = instant
        .truncatedTo(ChronoUnit.SECONDS)
        .atZone(zone)
        .format(localRfc3339Formatter)

    fun instantForTimeBucketPreset(
        hour: Int,
        referenceInstant: Instant = Instant.now(),
        zone: ZoneId = vietnamZone,
    ): Instant {
        if (hour !in 0..23) {
            return referenceInstant
        }
        val referenceZoned = referenceInstant.atZone(zone)
        val candidate = referenceZoned
            .withHour(hour)
            .withMinute(0)
            .withSecond(0)
            .withNano(0)
        val resolved = if (candidate.toInstant().isAfter(referenceInstant)) {
            candidate.minusDays(1)
        } else {
            candidate
        }
        return resolved.toInstant()
    }
}

object CaseTextFormat {
    private const val maxParsedCacheEntries = 2048
    private const val maxInvalidCacheEntries = 512
    private const val maxShortCacheEntries = 1024
    private val vietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")

    private val isoOffsetParser: DateTimeFormatter = DateTimeFormatterBuilder()
        .parseCaseInsensitive()
        .append(DateTimeFormatter.ISO_OFFSET_DATE_TIME)
        .toFormatter(Locale.ROOT)

    private val compactOffsetParser: DateTimeFormatter = DateTimeFormatterBuilder()
        .parseCaseInsensitive()
        .append(DateTimeFormatter.ISO_LOCAL_DATE_TIME)
        .appendOffset("+HHMM", "Z")
        .toFormatter(Locale.ROOT)

    private val shortStyleFormatter: DateTimeFormatter =
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
            .withLocale(vietnameseLocale)

    private val parseCacheLock = Any()
    private val defaultZoneLock = Any()
    private val customZoneCacheLock = Any()

    private var cachedDefaultZone: ZoneId = ZoneId.systemDefault()

    private val parsedCache = BoundedLruMap<String, Instant>(128, maxParsedCacheEntries)
    private val invalidCache = BoundedLruMap<String, Boolean>(64, maxInvalidCacheEntries)
    private val defaultZoneShortCache = BoundedLruMap<Long, String>(128, maxShortCacheEntries)
    private val customZoneShortCache = BoundedLruMap<ZoneMinuteCacheKey, String>(64, maxShortCacheEntries)

    private class BoundedLruMap<K, V>(
        initialCapacity: Int,
        private val maxEntries: Int,
    ) : LinkedHashMap<K, V>(initialCapacity, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<K, V>?): Boolean =
            size > maxEntries
    }

    private data class ZoneMinuteCacheKey(
        val minuteBucket: Long,
        val zoneId: String,
    )

    fun parseTimestamp(raw: String): Instant? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) {
            return null
        }

        synchronized(parseCacheLock) {
            parsedCache[trimmed]?.let { cached -> return cached }
            if (invalidCache[trimmed] == true) {
                return null
            }
        }

        val parsed = parseIsoOffset(trimmed)
        synchronized(parseCacheLock) {
            if (parsed != null) {
                parsedCache[trimmed] = parsed
            } else {
                invalidCache[trimmed] = true
            }
        }
        return parsed
    }

    fun shortTimestamp(
        raw: String,
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): String {
        val parsed = parseTimestamp(raw) ?: return raw
        return shortTimestamp(parsed, zoneId)
    }

    fun shortTimestamp(
        instant: Instant,
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): String {
        val minuteBucket = Math.floorDiv(instant.epochSecond, 60L)
        val systemZone = ZoneId.systemDefault()
        if (zoneId == systemZone) {
            synchronized(defaultZoneLock) {
                if (cachedDefaultZone != systemZone) {
                    defaultZoneShortCache.clear()
                    cachedDefaultZone = systemZone
                }
                defaultZoneShortCache[minuteBucket]?.let { cached -> return cached }
            }
            val formatted = shortStyleFormatter.format(instant.atZone(zoneId))
            synchronized(defaultZoneLock) {
                if (cachedDefaultZone == systemZone) {
                    defaultZoneShortCache[minuteBucket] = formatted
                }
            }
            return formatted
        }

        val cacheKey = ZoneMinuteCacheKey(minuteBucket = minuteBucket, zoneId = zoneId.id)
        synchronized(customZoneCacheLock) {
            customZoneShortCache[cacheKey]?.let { cached -> return cached }
        }
        val formatted = shortStyleFormatter.format(instant.atZone(zoneId))
        synchronized(customZoneCacheLock) {
            customZoneShortCache[cacheKey] = formatted
        }
        return formatted
    }

    fun relativeTimestamp(
        raw: String,
        referenceInstant: Instant = Instant.now(),
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): String {
        val parsed = parseTimestamp(raw) ?: return ""
        return relativeTimestamp(
            instant = parsed,
            referenceInstant = referenceInstant,
            zoneId = zoneId,
        )
    }

    fun relativeTimestamp(
        instant: Instant,
        referenceInstant: Instant = Instant.now(),
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): String {
        val elapsed = Duration.between(instant, referenceInstant)
        if (elapsed.isNegative) {
            return shortTimestamp(instant, zoneId)
        }
        val elapsedSeconds = elapsed.seconds
        if (elapsedSeconds < 60L) {
            return "Vừa xong"
        }
        val minutes = elapsedSeconds / 60L
        if (minutes < 60L) {
            return "$minutes phút trước"
        }
        val hours = elapsedSeconds / 3600L
        if (hours < 24L) {
            return "$hours giờ trước"
        }
        val days = elapsedSeconds / 86_400L
        if (days == 1L) {
            return "Hôm qua"
        }
        if (days < 7L) {
            return "$days ngày trước"
        }
        return shortTimestamp(instant, zoneId)
    }

    internal fun parsedCacheSizeForTesting(): Int =
        synchronized(parseCacheLock) { parsedCache.size }

    internal fun isTimestampCachedForTesting(raw: String): Boolean =
        synchronized(parseCacheLock) { parsedCache.containsKey(raw.trim()) }

    internal fun clearCachesForTesting() {
        synchronized(parseCacheLock) {
            parsedCache.clear()
            invalidCache.clear()
        }
        synchronized(defaultZoneLock) {
            defaultZoneShortCache.clear()
            cachedDefaultZone = ZoneId.systemDefault()
        }
        synchronized(customZoneCacheLock) {
            customZoneShortCache.clear()
        }
    }

    fun roleDisplayName(role: String): String = when (role) {
        "student" -> "Học sinh"
        "counselor" -> "Tư vấn viên"
        "school_staff" -> "Đầu mối nhà trường"
        "admin" -> "Quản trị viên"
        else -> role
    }

    fun unicodeScalarCount(text: String): Int = text.codePointCount(0, text.length)

    fun truncateUnicodeScalars(text: String, maxScalars: Int): String {
        if (maxScalars <= 0) {
            return ""
        }
        if (text.length <= maxScalars) {
            return text
        }
        var scalarCount = 0
        var charIndex = 0
        while (charIndex < text.length && scalarCount < maxScalars) {
            val codePoint = text.codePointAt(charIndex)
            charIndex += Character.charCount(codePoint)
            scalarCount += 1
        }
        return if (charIndex >= text.length) text else text.substring(0, charIndex)
    }

    private fun parseIsoOffset(candidate: String): Instant? {
        val length = candidate.length
        if (length < 6) {
            return null
        }
        val lastChar = candidate[length - 1]
        if (lastChar == 'Z' || lastChar == 'z') {
            try {
                return Instant.parse(candidate)
            } catch (_: DateTimeParseException) {
            }
            return try {
                OffsetDateTime.parse(candidate, isoOffsetParser).toInstant()
            } catch (_: DateTimeParseException) {
                null
            }
        }
        val parser = if (candidate[length - 3] == ':') {
            isoOffsetParser
        } else {
            compactOffsetParser
        }
        return try {
            OffsetDateTime.parse(candidate, parser).toInstant()
        } catch (_: DateTimeParseException) {
            null
        }
    }
}
