package com.keben.app.core.design

import android.os.SystemClock
import java.text.Normalizer
import java.util.Locale

private const val nanosPerMillisecond: Long = 1_000_000L

private fun defaultSpamGuardClockMillis(): Long {
    val elapsed = runCatching { SystemClock.elapsedRealtime() }.getOrDefault(0L)
    return if (elapsed > 0L) elapsed else System.nanoTime() / nanosPerMillisecond
}

sealed class SpamCheckResult {
    data object Allowed : SpamCheckResult()

    data class Blocked(
        val message: String,
        val retryAfterSeconds: Int,
    ) : SpamCheckResult()
}

class ChatSpamGuard(
    val minimumIntervalMs: Long = 1000L,
    val burstLimit: Int = 4,
    val burstWindowMs: Long = 6000L,
    val duplicateWindowMs: Long = 5000L,
    val bypassUrgent: Boolean = false,
    private val clockMillis: () -> Long = ::defaultSpamGuardClockMillis,
) {
    private val stateLock = Any()
    private val burstTimestampsMs = LongArray(burstLimit.coerceAtLeast(0))
    private var burstHead: Int = 0
    private var burstCount: Int = 0
    private var lastRawText: String? = null
    private var lastNormalizedText: String? = null
    private var lastSentAtMs: Long? = null
    private var serverCooldownUntilMs: Long? = null

    @JvmOverloads
    fun evaluate(text: String, bypassUrgent: Boolean = this.bypassUrgent): SpamCheckResult {
        synchronized(stateLock) {
            val nowMs = clockMillis()
            pruneLocked(nowMs)

            val activeServerCooldownUntil = serverCooldownUntilMs
            if (activeServerCooldownUntil != null && activeServerCooldownUntil > nowMs) {
                if (bypassUrgent && containsUrgentHelpSignal(text)) {
                    return SpamCheckResult.Allowed
                }
                val remainingSeconds = ceilSeconds(activeServerCooldownUntil - nowMs)
                return SpamCheckResult.Blocked(
                    message = "Tạm dừng gửi trong chốc lát. Chờ $remainingSeconds giây rồi gửi tiếp nhé.",
                    retryAfterSeconds = remainingSeconds,
                )
            }

            val previousSentAt = lastSentAtMs
            if (previousSentAt != null) {
                val cooldownUntilMs = previousSentAt + minimumIntervalMs
                if (cooldownUntilMs > nowMs) {
                    if (bypassUrgent && containsUrgentHelpSignal(text)) {
                        return SpamCheckResult.Allowed
                    }
                    val remainingSeconds = ceilSeconds(cooldownUntilMs - nowMs)
                    return SpamCheckResult.Blocked(
                        message = "Bạn đang nhắn hơi nhanh. Chờ $remainingSeconds giây rồi gửi tiếp nhé.",
                        retryAfterSeconds = remainingSeconds,
                    )
                }
            }

            val burstUntilMs = activeBurstUntilLocked(nowMs)
            if (burstUntilMs != null) {
                if (bypassUrgent && containsUrgentHelpSignal(text)) {
                    return SpamCheckResult.Allowed
                }
                val remainingSeconds = ceilSeconds(burstUntilMs - nowMs)
                return SpamCheckResult.Blocked(
                    message = "Bạn gửi nhiều tin liên tiếp quá. Chờ $remainingSeconds giây rồi nhắn tiếp nhé.",
                    retryAfterSeconds = remainingSeconds,
                )
            }

            if (previousSentAt != null) {
                val duplicateUntilMs = previousSentAt + duplicateWindowMs
                if (duplicateUntilMs > nowMs) {
                    val normalizedText = normalizeForDuplicate(text)
                    if (normalizedText.isNotEmpty()) {
                        val previousNormalized = lastNormalizedText
                            ?: lastRawText?.let { raw ->
                                normalizeForDuplicate(raw).also { normalized ->
                                    lastNormalizedText = normalized
                                }
                            }
                        if (previousNormalized == normalizedText) {
                            if (bypassUrgent && containsUrgentHelpSignal(text)) {
                                return SpamCheckResult.Allowed
                            }
                            val remainingSeconds = ceilSeconds(duplicateUntilMs - nowMs)
                            return SpamCheckResult.Blocked(
                                message = "Bạn vừa gửi nội dung giống hệt. Chờ $remainingSeconds giây rồi thử lại nhé.",
                                retryAfterSeconds = remainingSeconds,
                            )
                        }
                    }
                }
            }

            return SpamCheckResult.Allowed
        }
    }

    fun recordSent(text: String) {
        synchronized(stateLock) {
            val nowMs = clockMillis()
            pruneLocked(nowMs)
            appendBurstTimestampLocked(nowMs)
            lastRawText = text
            lastNormalizedText = null
            lastSentAtMs = nowMs
        }
    }

    fun applyServerCooldown(retryAfterSeconds: Int?) {
        synchronized(stateLock) {
            val nowMs = clockMillis()
            pruneLocked(nowMs)
            val clampedSeconds = (retryAfterSeconds ?: defaultServerCooldownSeconds)
                .coerceIn(minServerCooldownSeconds, maxServerCooldownSeconds)
            val candidateUntilMs = nowMs + clampedSeconds * millisPerSecond
            val existingUntilMs = serverCooldownUntilMs
            if (existingUntilMs == null || candidateUntilMs > existingUntilMs) {
                serverCooldownUntilMs = candidateUntilMs
            }
        }
    }

    fun remainingCooldownSeconds(): Int {
        synchronized(stateLock) {
            val nowMs = clockMillis()
            pruneLocked(nowMs)

            var maxRemainingMs = 0L

            val activeServerCooldownUntil = serverCooldownUntilMs
            if (activeServerCooldownUntil != null && activeServerCooldownUntil > nowMs) {
                maxRemainingMs = maxOf(maxRemainingMs, activeServerCooldownUntil - nowMs)
            }

            val previousSentAt = lastSentAtMs
            if (previousSentAt != null) {
                val minimumIntervalRemainingMs = (previousSentAt + minimumIntervalMs) - nowMs
                if (minimumIntervalRemainingMs > maxRemainingMs) {
                    maxRemainingMs = minimumIntervalRemainingMs
                }
            }

            val burstUntilMs = activeBurstUntilLocked(nowMs)
            if (burstUntilMs != null) {
                val burstRemainingMs = burstUntilMs - nowMs
                if (burstRemainingMs > maxRemainingMs) {
                    maxRemainingMs = burstRemainingMs
                }
            }

            if (maxRemainingMs <= 0L) {
                return 0
            }
            return ceilSeconds(maxRemainingMs)
        }
    }

    fun reset() {
        synchronized(stateLock) {
            burstHead = 0
            burstCount = 0
            lastRawText = null
            lastNormalizedText = null
            lastSentAtMs = null
            serverCooldownUntilMs = null
        }
    }

    private fun pruneLocked(nowMs: Long) {
        val capacity = burstTimestampsMs.size
        if (capacity > 0) {
            val cutoffMs = nowMs - burstWindowMs
            while (burstCount > 0 && burstTimestampsMs[burstHead] <= cutoffMs) {
                burstHead = (burstHead + 1) % capacity
                burstCount -= 1
            }
            while (burstCount > 0) {
                val tailIndex = (burstHead + burstCount - 1) % capacity
                if (burstTimestampsMs[tailIndex] > nowMs) {
                    burstCount -= 1
                } else {
                    break
                }
            }
            if (burstCount == 0) {
                burstHead = 0
            }
        }
        val previousSentAt = lastSentAtMs
        if (previousSentAt != null && previousSentAt > nowMs) {
            lastSentAtMs = null
            lastRawText = null
            lastNormalizedText = null
        }
        val activeServerCooldownUntil = serverCooldownUntilMs
        if (activeServerCooldownUntil != null) {
            val maxAllowedCooldownUntilMs = nowMs + maxServerCooldownSeconds * millisPerSecond
            if (activeServerCooldownUntil <= nowMs) {
                serverCooldownUntilMs = null
            } else if (activeServerCooldownUntil > maxAllowedCooldownUntilMs) {
                serverCooldownUntilMs = maxAllowedCooldownUntilMs
            }
        }
    }

    private fun appendBurstTimestampLocked(nowMs: Long) {
        val capacity = burstTimestampsMs.size
        if (capacity == 0) {
            return
        }
        if (burstCount == capacity && nowMs <= burstTimestampsMs[burstHead]) {
            return
        }
        val writeOffset = if (burstCount < capacity) {
            val offset = burstCount
            burstCount += 1
            offset
        } else {
            burstHead = (burstHead + 1) % capacity
            capacity - 1
        }
        var logicalIndex = writeOffset
        while (logicalIndex > 0) {
            val previousPhysical = (burstHead + logicalIndex - 1) % capacity
            val previousValue = burstTimestampsMs[previousPhysical]
            if (previousValue <= nowMs) {
                break
            }
            val currentPhysical = (burstHead + logicalIndex) % capacity
            burstTimestampsMs[currentPhysical] = previousValue
            logicalIndex -= 1
        }
        burstTimestampsMs[(burstHead + logicalIndex) % capacity] = nowMs
    }

    private fun activeBurstUntilLocked(nowMs: Long): Long? {
        if (burstLimit <= 0 || burstCount < burstLimit) {
            return null
        }
        val windowEndMs = burstTimestampsMs[burstHead] + burstWindowMs
        return if (windowEndMs > nowMs) windowEndMs else null
    }

    private fun ceilSeconds(remainingMs: Long): Int {
        if (remainingMs <= 0L) {
            return 0
        }
        return ((remainingMs + millisPerSecond - 1L) / millisPerSecond)
            .coerceAtLeast(1L)
            .toInt()
    }

    companion object {
        private const val millisPerSecond: Long = 1000L
        private const val defaultServerCooldownSeconds: Int = 5
        private const val minServerCooldownSeconds: Int = 2
        private const val maxServerCooldownSeconds: Int = 15

        private const val alphabetSize: Int = 27
        private const val spaceSymbol: Int = 26
        private const val latinRangeStart: Int = 0x00C0
        private const val latinRangeEnd: Int = 0x024F
        private const val latinExtendedStart: Int = 0x1E00
        private const val latinExtendedEnd: Int = 0x1EFF
        private const val combiningMarksStart: Int = 0x0300
        private const val combiningMarksEnd: Int = 0x036F
        private const val kelvinSignCode: Int = 0x212A
        private const val angstromSignCode: Int = 0x212B

        private val vietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")

        private val urgentHelpSignals: List<String> = listOf(
            "tu tu",
            "tu hai",
            "tu sat",
            "cat tay",
            "rach tay",
            "muon chet",
            "nhay lau",
            "dang bi danh",
            "dang bi nhot",
            "cuu em",
            "cuu minh",
            "cuu voi",
            "xam hai",
            "hiep dam",
            "tong tien",
            "anh nong",
            "clip nong",
            "suicide",
            "kill myself",
        )

        private val latinFoldTable: ByteArray by lazy {
            buildLatinFoldTable(latinRangeStart, latinRangeEnd)
        }
        private val latinExtendedFoldTable: ByteArray by lazy {
            buildLatinFoldTable(latinExtendedStart, latinExtendedEnd)
        }
        private val urgentSignalAutomaton: UrgentSignalAutomaton by lazy {
            UrgentSignalAutomaton(urgentHelpSignals)
        }

        fun containsUrgentHelpSignal(text: String): Boolean {
            if (text.isEmpty()) {
                return false
            }
            return urgentSignalAutomaton.matches(text)
        }

        private fun normalizeForDuplicate(rawText: String): String {
            val composed = Normalizer.normalize(rawText, Normalizer.Form.NFC)
            return collapseWhitespace(composed.lowercase(vietnameseLocale))
        }

        private fun foldNonAsciiSymbol(code: Int): Int = when {
            code in latinRangeStart..latinRangeEnd -> latinFoldTable[code - latinRangeStart].toInt()
            code in latinExtendedStart..latinExtendedEnd -> latinExtendedFoldTable[code - latinExtendedStart].toInt()
            code == kelvinSignCode -> 'k'.code - 'a'.code
            code == angstromSignCode -> 0
            else -> -1
        }

        private fun buildLatinFoldTable(startCode: Int, endCode: Int): ByteArray {
            val table = ByteArray(endCode - startCode + 1) { -1 }
            for (code in startCode..endCode) {
                val character = code.toChar()
                val mappedChar = when (character) {
                    'đ', 'Đ' -> 'd'
                    else -> {
                        val decomposed = Normalizer.normalize(character.toString(), Normalizer.Form.NFD)
                        var baseChar: Char? = null
                        var baseCount = 0
                        for (index in 0 until decomposed.length) {
                            val part = decomposed[index]
                            if (part == 'đ' || part == 'Đ') {
                                baseChar = 'd'
                                baseCount += 1
                            } else if (!isCombiningMark(part)) {
                                baseChar = part
                                baseCount += 1
                            }
                        }
                        if (baseCount == 1 && baseChar != null) {
                            val lowered = baseChar.toString().lowercase(vietnameseLocale)
                            if (lowered.length == 1) lowered[0] else null
                        } else {
                            null
                        }
                    }
                }
                if (mappedChar != null && mappedChar in 'a'..'z') {
                    table[code - startCode] = (mappedChar.code - 'a'.code).toByte()
                }
            }
            return table
        }

        private fun isCombiningMark(character: Char): Boolean {
            val type = Character.getType(character)
            return type == Character.NON_SPACING_MARK.toInt() ||
                type == Character.COMBINING_SPACING_MARK.toInt() ||
                type == Character.ENCLOSING_MARK.toInt()
        }

        private fun collapseWhitespace(input: String): String {
            val builder = StringBuilder(input.length)
            var pendingSpace = false
            for (character in input) {
                if (character.isWhitespace()) {
                    if (builder.isNotEmpty()) {
                        pendingSpace = true
                    }
                } else {
                    if (pendingSpace) {
                        builder.append(' ')
                        pendingSpace = false
                    }
                    builder.append(character)
                }
            }
            return builder.toString()
        }

        private class UrgentSignalAutomaton(
            patterns: List<String>,
        ) {
            private val transitions: IntArray
            private val terminal: BooleanArray

            init {
                val maxStates = patterns.sumOf { pattern -> pattern.length } + 1
                val rawTransitions = IntArray(maxStates * alphabetSize) { -1 }
                val rawTerminal = BooleanArray(maxStates)
                var stateCount = 1

                for (pattern in patterns) {
                    var currentState = 0
                    for (index in 0 until pattern.length) {
                        val symbol = patternSymbol(pattern[index])
                        val edgeIndex = currentState * alphabetSize + symbol
                        var nextState = rawTransitions[edgeIndex]
                        if (nextState < 0) {
                            nextState = stateCount
                            stateCount += 1
                            rawTransitions[edgeIndex] = nextState
                        }
                        currentState = nextState
                    }
                    rawTerminal[currentState] = true
                }

                val finalTransitions = rawTransitions.copyOf(stateCount * alphabetSize)
                val finalTerminal = rawTerminal.copyOf(stateCount)
                val failure = IntArray(stateCount)
                val queue = IntArray(stateCount)
                var queueHead = 0
                var queueTail = 0

                for (symbol in 0 until alphabetSize) {
                    val child = finalTransitions[symbol]
                    if (child >= 0) {
                        failure[child] = 0
                        queue[queueTail] = child
                        queueTail += 1
                    } else {
                        finalTransitions[symbol] = 0
                    }
                }

                while (queueHead < queueTail) {
                    val currentState = queue[queueHead]
                    queueHead += 1
                    val currentBase = currentState * alphabetSize
                    val failureBase = failure[currentState] * alphabetSize
                    if (finalTerminal[failure[currentState]]) {
                        finalTerminal[currentState] = true
                    }
                    for (symbol in 0 until alphabetSize) {
                        val child = finalTransitions[currentBase + symbol]
                        if (child >= 0) {
                            failure[child] = finalTransitions[failureBase + symbol]
                            queue[queueTail] = child
                            queueTail += 1
                        } else {
                            finalTransitions[currentBase + symbol] = finalTransitions[failureBase + symbol]
                        }
                    }
                }

                transitions = finalTransitions
                terminal = finalTerminal
            }

            fun matches(text: String): Boolean {
                var state = 0
                var hasEmitted = false
                var pendingSpace = false
                val length = text.length
                var index = 0

                while (index < length) {
                    val character = text[index]
                    index += 1
                    val code = character.code

                    if (code < 128) {
                        val symbol = when {
                            code in 'a'.code..'z'.code -> code - 'a'.code
                            code in 'A'.code..'Z'.code -> code - 'A'.code
                            code == ' '.code || code in 9..13 || code in 28..31 -> {
                                if (hasEmitted) {
                                    pendingSpace = true
                                }
                                continue
                            }
                            else -> {
                                pendingSpace = false
                                hasEmitted = true
                                state = 0
                                continue
                            }
                        }
                        if (pendingSpace) {
                            state = transitions[state * alphabetSize + spaceSymbol]
                            pendingSpace = false
                        }
                        hasEmitted = true
                        state = transitions[state * alphabetSize + symbol]
                        if (terminal[state]) {
                            return true
                        }
                        continue
                    }

                    if (code in combiningMarksStart..combiningMarksEnd) {
                        continue
                    }

                    val mappedSymbol = foldNonAsciiSymbol(code)
                    if (mappedSymbol >= 0) {
                        if (pendingSpace) {
                            state = transitions[state * alphabetSize + spaceSymbol]
                            pendingSpace = false
                        }
                        hasEmitted = true
                        state = transitions[state * alphabetSize + mappedSymbol]
                        if (terminal[state]) {
                            return true
                        }
                        continue
                    }

                    if (isCombiningMark(character)) {
                        continue
                    }
                    if (character.isWhitespace()) {
                        if (hasEmitted) {
                            pendingSpace = true
                        }
                        continue
                    }
                    pendingSpace = false
                    hasEmitted = true
                    state = 0
                }
                return false
            }

            private fun patternSymbol(character: Char): Int = when {
                character == ' ' -> spaceSymbol
                character in 'a'..'z' -> character.code - 'a'.code
                else -> throw IllegalArgumentException("Unsupported signal character: $character")
            }
        }
    }
}
