package com.keben.app.core.models

import java.util.Locale

object FriendCodeParser {
    const val QR_SCHEME_PREFIX: String = "keben://friend/"

    private const val plainQrPrefix = "FR-"
    private const val minCodeLength = 2
    private const val maxCodeLength = 32
    private const val minPlainQrSuffixLength = 4
    private const val maxPlainQrSuffixLength = 29

    fun encodeQrPayload(code: String): String {
        val normalized = code.trim().uppercase(Locale.ROOT)
        return "$QR_SCHEME_PREFIX$normalized"
    }

    fun parse(raw: String): String? {
        var candidate = raw.trim()
        if (candidate.isEmpty()) {
            return null
        }
        if (hasSchemePrefix(candidate)) {
            candidate = candidate.substring(QR_SCHEME_PREFIX.length)
        }
        candidate = candidate
            .trim()
            .trimEnd('/')
            .trim()
            .uppercase(Locale.ROOT)
        if (candidate.length !in minCodeLength..maxCodeLength) {
            return null
        }
        if (!isAsciiUppercaseAlphanumeric(candidate[0])) {
            return null
        }
        for (index in 1 until candidate.length) {
            if (!isAllowedBodyChar(candidate[index])) {
                return null
            }
        }
        return candidate
    }

    fun parseQrPayload(raw: String): String? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) {
            return null
        }
        if (hasSchemePrefix(trimmed)) {
            return parse(trimmed)
        }
        val upper = trimmed.uppercase(Locale.ROOT)
        if (!upper.startsWith(plainQrPrefix)) {
            return null
        }
        val suffix = upper.substring(plainQrPrefix.length)
        if (suffix.length !in minPlainQrSuffixLength..maxPlainQrSuffixLength) {
            return null
        }
        for (character in suffix) {
            if (!isAsciiUppercaseAlphanumeric(character)) {
                return null
            }
        }
        return upper
    }

    private fun hasSchemePrefix(value: String): Boolean =
        value.startsWith(QR_SCHEME_PREFIX, ignoreCase = true)

    private fun isAsciiUppercaseAlphanumeric(character: Char): Boolean =
        character in 'A'..'Z' || character in '0'..'9'

    private fun isAllowedBodyChar(character: Char): Boolean =
        isAsciiUppercaseAlphanumeric(character) || character == '-' || character == '_'
}
