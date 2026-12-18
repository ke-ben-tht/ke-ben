package com.keben.app.core.networking

import com.keben.app.core.models.KeBenJson
import java.util.Locale
import kotlin.math.ceil
import kotlinx.serialization.Serializable

@Serializable
private data class ApiErrorBody(
    val error: String? = null,
    val code: String? = null,
)

sealed class ApiError : Exception() {
    data object BadUrl : ApiError()

    data class Server(
        val statusCode: Int,
        val serverMessage: String,
    ) : ApiError()

    data class RateLimited(
        val serverMessage: String,
        val retryAfterSeconds: Int?,
    ) : ApiError()

    data class ProfanityBlocked(
        val serverMessage: String,
    ) : ApiError()

    data object Decode : ApiError()

    val isRateLimited: Boolean
        get() = when (this) {
            is RateLimited -> true
            is Server -> statusCode == 429
            else -> false
        }

    val retryAfter: Int?
        get() = when (this) {
            is RateLimited -> retryAfterSeconds
            else -> null
        }

    val isAccountDisabled: Boolean
        get() = this is Server &&
            statusCode == 403 &&
            serverMessage.trim().lowercase(Locale.ROOT) == "account disabled"

    val isAuthTermination: Boolean
        get() = (this is Server && statusCode == 401) || isAccountDisabled

    override val message: String
        get() = when (this) {
            BadUrl -> "Địa chỉ máy chủ không hợp lệ."
            is ProfanityBlocked -> "Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi."
            Decode -> "Phản hồi từ máy chủ không đúng định dạng."
            is RateLimited -> rateLimitedMessage(serverMessage, retryAfterSeconds)
            is Server -> serverErrorMessage(statusCode, serverMessage)
        }

    companion object {
        fun fromHttpResponse(
            statusCode: Int,
            responseBody: String?,
            retryAfterHeader: String? = null,
        ): ApiError {
            val decodedBody = if (responseBody.isNullOrBlank()) {
                null
            } else {
                try {
                    KeBenJson.decodeFromString(ApiErrorBody.serializer(), responseBody)
                } catch (_: Exception) {
                    null
                }
            }
            val parsedMessage = decodedBody?.error.orEmpty()
            val normalizedCode = decodedBody?.code?.trim()?.lowercase(Locale.ROOT).orEmpty()
            if (
                normalizedCode == "profanity_blocked" ||
                parsedMessage.lowercase(Locale.ROOT).contains("profanity")
            ) {
                return ProfanityBlocked(parsedMessage)
            }
            if (statusCode == 429) {
                val parsedRetryAfter = retryAfterHeader?.trim()?.toIntOrNull()
                return RateLimited(parsedMessage, parsedRetryAfter)
            }
            return Server(statusCode, parsedMessage)
        }

        private fun serverErrorMessage(
            statusCode: Int,
            serverMessage: String,
        ): String {
            if (statusCode == 429) {
                return rateLimitedMessage(serverMessage, null)
            }
            if (serverMessage == "invalid username or password") {
                return "Tên đăng nhập hoặc mật khẩu không đúng."
            }
            return when (statusCode) {
                401 -> "Phiên đăng nhập đã hết hạn."
                400 -> validationMessage(serverMessage)
                403 -> forbiddenMessage(serverMessage)
                404 -> notFoundMessage(serverMessage)
                409 -> conflictMessage(serverMessage)
                413 -> "Tệp đính kèm vượt quá dung lượng cho phép (tối đa 5 MB)."
                503 -> serviceUnavailableMessage(serverMessage)
                else -> "Đã có lỗi xảy ra từ máy chủ. Vui lòng thử lại."
            }
        }

        private fun forbiddenMessage(serverMessage: String): String {
            if (serverMessage == "account disabled") {
                return "Tài khoản này đã tạm khóa. Hãy liên hệ nhà trường để được hỗ trợ."
            }
            if (serverMessage.contains("cannot accept own friend request")) {
                return "Bạn không thể tự chấp nhận lời mời do mình gửi."
            }
            if (serverMessage.contains("friendship is not accepted")) {
                return "Hai bạn chưa phải bạn bè."
            }
            if (serverMessage.contains("cannot recall another user's message")) {
                return "Bạn chỉ có thể thu hồi tin nhắn do chính mình gửi."
            }
            return "Bạn không có quyền thực hiện thao tác này."
        }

        private fun notFoundMessage(serverMessage: String): String {
            if (serverMessage.contains("friend not found")) {
                return "Không tìm thấy người dùng với mã kết bạn này."
            }
            return "Không tìm thấy dữ liệu yêu cầu."
        }

        private fun conflictMessage(serverMessage: String): String {
            if (serverMessage == "chat turn in progress") {
                return "Lượt trước đang được xử lý. Bạn có thể gửi lại sau giây lát."
            }
            if (serverMessage == "chat turn ID already used") {
                return "Mã tin nhắn đã được dùng. Bạn có thể bấm Gửi lại."
            }
            if (serverMessage == "chat session interrupted") {
                return "Phiên đã bị gián đoạn. Bạn có thể bắt đầu phiên mới."
            }
            if (
                serverMessage.contains("already friends") ||
                serverMessage.contains("friendship already accepted")
            ) {
                return "Hai bạn đã là bạn bè rồi."
            }
            if (serverMessage.contains("friend request already pending")) {
                return "Lời mời kết bạn đang chờ phản hồi."
            }
            if (serverMessage.contains("cannot react to recalled message")) {
                return "Tin nhắn đã được thu hồi nên không thể thả biểu cảm."
            }
            return if (serverMessage.contains("username")) {
                "Tên đăng nhập này đã được sử dụng. Hãy chọn tên khác."
            } else {
                "Dữ liệu bị trùng lặp. Vui lòng thử lại."
            }
        }

        private fun serviceUnavailableMessage(serverMessage: String): String {
            if (serverMessage.lowercase(Locale.ROOT).contains("ai companion")) {
                return "Trợ lý hiện đang bận. Vui lòng thử lại sau ít phút."
            }
            return "Hệ thống hiện đang bận. Vui lòng thử lại sau ít phút."
        }

        private fun rateLimitedMessage(
            serverMessage: String,
            retryAfter: Int?,
        ): String {
            val normalized = serverMessage.lowercase(Locale.ROOT)
            if (normalized.contains("passcode temporarily locked")) {
                if (retryAfter == null || retryAfter <= 0) {
                    return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ít phút."
                }
                if (retryAfter < 60) {
                    return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau $retryAfter giây."
                }
                if (retryAfter >= 3600 && retryAfter % 3600 == 0) {
                    return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ${retryAfter / 3600} giờ."
                }
                val minutes = ceil(retryAfter.toDouble() / 60.0).toInt()
                return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau $minutes phút."
            }
            if (normalized.contains("duplicate message")) {
                return "Bạn vừa gửi nội dung giống hệt. Chờ vài giây rồi gửi lại nhé."
            }
            if (normalized.contains("sending too fast")) {
                if (retryAfter != null && retryAfter > 0 && retryAfter <= 15) {
                    return "Bạn đang nhắn hơi nhanh. Chờ $retryAfter giây rồi gửi tiếp nhé."
                }
                return "Bạn đang nhắn hơi nhanh. Chờ vài giây rồi gửi tiếp nhé."
            }
            if (retryAfter != null && retryAfter > 0 && retryAfter <= 15) {
                return "Bạn thao tác quá nhanh. Chờ $retryAfter giây rồi thử lại nhé."
            }
            return "Bạn thao tác quá nhiều lần. Vui lòng chờ một chút rồi thử lại."
        }

        private fun validationMessage(serverMessage: String): String {
            val normalized = serverMessage.lowercase(Locale.ROOT)
            if (normalized.contains("reply target unavailable")) {
                return "Tin nhắn gốc không còn để trả lời. Bạn có thể sửa và gửi lại."
            }
            if (normalized.contains("recall window expired")) {
                return "Chỉ có thể thu hồi tin nhắn trong vòng 15 phút sau khi gửi."
            }
            if (normalized.contains("invalid characters")) {
                return if (normalized.contains("message body")) {
                    "Tin nhắn chứa ký tự không hợp lệ."
                } else {
                    "Nội dung chứa ký tự không hợp lệ."
                }
            }
            if (normalized.contains("invite code")) {
                return "Mã mời trường không hợp lệ hoặc đã hết hạn."
            }
            if (normalized.contains("invite_code")) {
                return "Vui lòng nhập mã mời của trường."
            }
            if (normalized.contains("username")) {
                return "Tên đăng nhập cần 3–32 ký tự (chữ không dấu, số, . _ -)."
            }
            if (normalized.contains("invalid current passcode")) {
                return "Mã khóa hiện tại không đúng."
            }
            if (normalized.contains("passcode")) {
                return "Mã khóa cần đúng 4 chữ số."
            }
            if (normalized.contains("password")) {
                return "Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8."
            }
            if (normalized.contains("only closed cases can be reopened")) {
                return "Chỉ có thể mở lại hồ sơ đã đóng."
            }
            if (normalized.contains("only closed cases can be deleted")) {
                return "Chỉ có thể xóa hồ sơ đã đóng."
            }
            if (normalized.contains("confirm_case_code")) {
                return "Mã hồ sơ xác nhận không khớp."
            }
            if (normalized.contains("transition")) {
                return "Hồ sơ đã đóng nên không thể cập nhật thêm."
            }
            if (
                normalized.contains("quick_report_label") ||
                normalized.contains("ai_nickname")
            ) {
                return "Tên tùy chỉnh tối đa 40 ký tự."
            }
            if (normalized.contains("cannot add yourself")) {
                return "Bạn không thể tự kết bạn với chính mình."
            }
            if (normalized.contains("cannot accept own friend request")) {
                return "Bạn không thể tự chấp nhận lời mời do mình gửi."
            }
            if (normalized.contains("already friends")) {
                return "Hai bạn đã là bạn bè rồi."
            }
            if (normalized.contains("friend request already pending")) {
                return "Lời mời kết bạn đang chờ phản hồi."
            }
            if (normalized.contains("friend not found")) {
                return "Không tìm thấy người dùng với mã kết bạn này."
            }
            if (normalized.contains("friend_code") || normalized.contains("friend code")) {
                return "Mã kết bạn không hợp lệ."
            }
            if (normalized.contains("maximum friendships")) {
                return "Đã đạt giới hạn số lượng bạn bè."
            }
            if (normalized.contains("maximum attachments")) {
                return "Hồ sơ đã đạt số lượng tệp đính kèm tối đa."
            }
            if (normalized.contains("mime_type") || normalized.contains("attachment content type")) {
                return "Định dạng tệp không được hỗ trợ."
            }
            if (normalized.contains("name")) {
                return "Tên hiển thị tối đa 120 ký tự."
            }
            if (normalized.contains("invalid json")) {
                return "Dữ liệu gửi lên không đúng định dạng."
            }
            if (
                normalized.contains("1 to 2000") ||
                normalized.contains("message must be at most")
            ) {
                return "Tin nhắn tối đa 2.000 ký tự."
            }
            if (normalized.contains("message body") || normalized.contains("body is required")) {
                return "Vui lòng nhập nội dung tin nhắn."
            }
            return "Thông tin gửi lên chưa hợp lệ. Vui lòng kiểm tra lại."
        }
    }
}
