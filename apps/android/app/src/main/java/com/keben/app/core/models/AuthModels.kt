package com.keben.app.core.models

import androidx.compose.runtime.Immutable
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNames

@OptIn(ExperimentalSerializationApi::class)
val KeBenJson: Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
    encodeDefaults = true
}

@Immutable
@Serializable
data class UserPreferences(
    @SerialName("quick_report_label")
    val quickReportLabel: String? = null,
    @SerialName("ai_nickname")
    val aiNickname: String? = null,
    @SerialName("silent_vibrate")
    val silentVibrate: Boolean? = null,
    @SerialName("notification_sound_off")
    val notificationSoundOff: Boolean? = null,
    @SerialName("discreet_notifications")
    val discreetNotifications: Boolean? = null,
    @SerialName("avatar_id")
    val avatarId: String? = null,
) {
    val effectiveQuickReportLabel: String
        get() = quickReportLabel?.trim()
            .orEmpty()
            .ifEmpty { "Nói ra ngay" }

    val effectiveAiNickname: String
        get() = aiNickname?.trim()
            .orEmpty()
            .ifEmpty { "Bạn đồng hành" }

    val isSilentVibrateEnabled: Boolean
        get() = silentVibrate == true

    val isNotificationSoundEnabled: Boolean
        get() = notificationSoundOff != true

    val isDiscreetNotificationsEnabled: Boolean
        get() = discreetNotifications == true
}

@Immutable
@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class AuthSession(
    @SerialName("user_id")
    @JsonNames("userID", "userId")
    val userId: String,
    val username: String,
    val name: String,
    val role: String = "student",
    @SerialName("school_id")
    @JsonNames("schoolID", "schoolId")
    val schoolId: String? = null,
    @SerialName("school_name")
    @JsonNames("schoolName")
    val schoolName: String? = null,
    @SerialName("anon_code")
    @JsonNames("anonCode")
    val anonCode: String? = null,
    @SerialName("friend_code")
    @JsonNames("friendCode")
    val friendCode: String? = null,
    val prefs: UserPreferences = UserPreferences(),
    @SerialName("has_passcode")
    @JsonNames("hasPasscode")
    val hasPasscode: Boolean = false,
    val token: String,
    @SerialName("server_host")
    @JsonNames("serverHost")
    val serverHost: String,
) {
    val displayName: String
        get() = name.ifEmpty { username }
}

@Immutable
@Serializable
data class UserProfile(
    val id: String,
    val username: String? = null,
    val name: String? = null,
    val role: String? = null,
    @SerialName("school_id")
    val schoolId: String? = null,
    @SerialName("school_name")
    val schoolName: String? = null,
    @SerialName("anon_code")
    val anonCode: String? = null,
    @SerialName("friend_code")
    val friendCode: String? = null,
    val prefs: UserPreferences? = null,
    @SerialName("has_passcode")
    val hasPasscode: Boolean? = null,
    val status: String? = null,
    @SerialName("created_at")
    val createdAt: String? = null,
)

@Serializable
data class AuthResponse(
    val user: UserProfile,
    val token: String,
)

@Serializable
data class LoginRequest(
    val username: String,
    val password: String,
)

@Serializable
data class RegisterStudentRequest(
    @SerialName("invite_code")
    val inviteCode: String,
    val username: String,
    val password: String,
    val name: String = "",
)

@Serializable
data class SetPasscodeRequest(
    @SerialName("current_passcode")
    val currentPasscode: String? = null,
    @SerialName("new_passcode")
    val newPasscode: String,
)

@Serializable
data class VerifyPasscodeRequest(
    val passcode: String,
)

@Serializable
data class VerifyPasscodeResponse(
    val valid: Boolean,
)
