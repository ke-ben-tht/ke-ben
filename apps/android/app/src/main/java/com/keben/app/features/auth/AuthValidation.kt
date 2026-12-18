package com.keben.app.features.auth

import com.keben.app.core.models.CaseTextFormat

private const val minRegisterPasswordCodePoints = 6
private const val maxPasswordUtf8Bytes = 72
private const val maxDisplayNameScalars = 120

private val usernamePattern = Regex("^[a-zA-Z0-9._-]{3,32}$")

internal enum class LoginValidationField {
    USERNAME,
    PASSWORD,
}

internal data class LoginValidationFailure(
    val field: LoginValidationField,
    val message: String,
)

internal enum class RegisterValidationField {
    INVITE_CODE,
    USERNAME,
    DISPLAY_NAME,
    PASSWORD,
    CONFIRM_PASSWORD,
}

internal data class RegisterValidationFailure(
    val field: RegisterValidationField,
    val message: String,
)

fun normalizeUsername(raw: String): String {
    val trimmed = trimWhitespace(raw)
    return if (trimmed.startsWith("@")) {
        trimWhitespace(trimmed.substring(1))
    } else {
        trimmed
    }
}

fun validateLogin(
    username: String,
    password: String,
): String? = validateLoginDetailed(
    username = username,
    password = password,
)?.message

fun validateRegister(
    inviteCode: String,
    username: String,
    displayName: String,
    password: String,
    confirmPassword: String,
): String? = validateRegisterDetailed(
    inviteCode = inviteCode,
    username = username,
    displayName = displayName,
    password = password,
    confirmPassword = confirmPassword,
)?.message

internal fun validateLoginDetailed(
    username: String,
    password: String,
): LoginValidationFailure? {
    val normalizedUsername = normalizeUsername(username)
    if (normalizedUsername.isEmpty()) {
        return LoginValidationFailure(
            field = LoginValidationField.USERNAME,
            message = "Nhập tên đăng nhập để tiếp tục.",
        )
    }
    if (!isValidUsername(normalizedUsername)) {
        return LoginValidationFailure(
            field = LoginValidationField.USERNAME,
            message = "Tên đăng nhập dài 3–32 ký tự, gồm chữ không dấu, số hoặc . _ -",
        )
    }
    if (password.isEmpty()) {
        return LoginValidationFailure(
            field = LoginValidationField.PASSWORD,
            message = "Nhập mật khẩu để tiếp tục.",
        )
    }
    if (utf8ByteLength(password) > maxPasswordUtf8Bytes) {
        return LoginValidationFailure(
            field = LoginValidationField.PASSWORD,
            message = "Mật khẩu tối đa 72 byte UTF-8.",
        )
    }
    return null
}

internal fun validateRegisterDetailed(
    inviteCode: String,
    username: String,
    displayName: String,
    password: String,
    confirmPassword: String,
): RegisterValidationFailure? {
    val cleanedInviteCode = trimWhitespace(inviteCode)
    if (cleanedInviteCode.isEmpty()) {
        return RegisterValidationFailure(
            field = RegisterValidationField.INVITE_CODE,
            message = "Nhập mã mời của trường.",
        )
    }
    val normalizedUsername = normalizeUsername(username)
    if (normalizedUsername.isEmpty()) {
        return RegisterValidationFailure(
            field = RegisterValidationField.USERNAME,
            message = "Nhập tên đăng nhập để tiếp tục.",
        )
    }
    if (!isValidUsername(normalizedUsername)) {
        return RegisterValidationFailure(
            field = RegisterValidationField.USERNAME,
            message = "Tên đăng nhập dài 3–32 ký tự, gồm chữ không dấu, số hoặc . _ -",
        )
    }
    val cleanedDisplayName = trimWhitespace(displayName)
    if (CaseTextFormat.unicodeScalarCount(cleanedDisplayName) > maxDisplayNameScalars) {
        return RegisterValidationFailure(
            field = RegisterValidationField.DISPLAY_NAME,
            message = "Tên hiển thị tối đa 120 ký tự.",
        )
    }
    val passwordCodePoints = password.codePointCount(0, password.length)
    if (passwordCodePoints < minRegisterPasswordCodePoints) {
        return RegisterValidationFailure(
            field = RegisterValidationField.PASSWORD,
            message = "Mật khẩu cần tối thiểu 6 ký tự.",
        )
    }
    if (utf8ByteLength(password) > maxPasswordUtf8Bytes) {
        return RegisterValidationFailure(
            field = RegisterValidationField.PASSWORD,
            message = "Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8.",
        )
    }
    if (confirmPassword != password) {
        return RegisterValidationFailure(
            field = RegisterValidationField.CONFIRM_PASSWORD,
            message = "Mật khẩu xác nhận chưa khớp.",
        )
    }
    return null
}

internal fun isValidUsername(username: String): Boolean = usernamePattern.matches(username)

internal fun utf8ByteLength(text: String): Int = text.toByteArray(Charsets.UTF_8).size

internal fun trimWhitespace(raw: String): String = raw.trim { character -> character.isWhitespace() }
