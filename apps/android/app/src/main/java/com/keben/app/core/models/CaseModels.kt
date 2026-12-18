package com.keben.app.core.models

import androidx.compose.runtime.Immutable
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder

@Serializable(with = CaseCategorySerializer::class)
enum class CaseCategory(
    val rawValue: String,
    val label: String,
) {
    PHYSICAL_ASSAULT("physical_assault", "Bạo lực thể chất"),
    CYBERBULLYING("cyberbullying", "Bắt nạt trên mạng"),
    SENSITIVE_MEDIA("sensitive_media", "Hình ảnh nhạy cảm"),
    ISOLATION("isolation", "Cô lập, tẩy chay"),
    WITNESS("witness", "Chứng kiến sự việc"),
    SELF_HARM("self_harm", "Tự làm hại bản thân"),
    OTHER("other", "Tình huống khác");

    val id: String
        get() = rawValue

    companion object {
        fun fromRaw(raw: String): CaseCategory =
            entries.firstOrNull { entry -> entry.rawValue == raw } ?: OTHER
    }
}

object CaseCategorySerializer : KSerializer<CaseCategory> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("com.keben.app.core.models.CaseCategory", PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: CaseCategory) {
        encoder.encodeString(value.rawValue)
    }

    override fun deserialize(decoder: Decoder): CaseCategory =
        CaseCategory.fromRaw(decoder.decodeString())
}

@Serializable(with = CaseLaneSerializer::class)
enum class CaseLane(
    val rawValue: String,
    val label: String,
    val severityLevel: Int,
    val slaExpectationText: String,
) {
    RED("red", "Khẩn cấp", 4, "Tức thời · gọi 111"),
    ORANGE("orange", "Ưu tiên cao", 3, "Phản hồi 2–4 giờ"),
    YELLOW("yellow", "Cần theo dõi", 2, "Phản hồi trong 24 giờ"),
    GREEN("green", "Đã lưu", 1, "Chỉ lưu hồ sơ");

    val id: String
        get() = rawValue

    companion object {
        fun fromRaw(raw: String): CaseLane =
            entries.firstOrNull { entry -> entry.rawValue == raw } ?: YELLOW
    }
}

object CaseLaneSerializer : KSerializer<CaseLane> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("com.keben.app.core.models.CaseLane", PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: CaseLane) {
        encoder.encodeString(value.rawValue)
    }

    override fun deserialize(decoder: Decoder): CaseLane =
        CaseLane.fromRaw(decoder.decodeString())
}

@Serializable(with = CaseStatusSerializer::class)
enum class CaseStatus(
    val rawValue: String,
    val label: String,
    val progressStep: Int,
) {
    NEW("new", "Mới gửi", 1),
    ACCEPTED("accepted", "Đã tiếp nhận", 2),
    IN_PROGRESS("in_progress", "Đang xử lý", 3),
    PENDING_VERIFICATION("pending_verification", "Chờ xác minh", 3),
    CLOSED("closed", "Đã đóng", 4);

    val id: String
        get() = rawValue

    companion object {
        fun fromRaw(raw: String): CaseStatus =
            entries.firstOrNull { entry -> entry.rawValue == raw } ?: IN_PROGRESS
    }
}

object CaseStatusSerializer : KSerializer<CaseStatus> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("com.keben.app.core.models.CaseStatus", PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: CaseStatus) {
        encoder.encodeString(value.rawValue)
    }

    override fun deserialize(decoder: Decoder): CaseStatus =
        CaseStatus.fromRaw(decoder.decodeString())
}

@Serializable
data class CreateCaseRequest(
    @SerialName("is_witness")
    val isWitness: Boolean = false,
    val category: CaseCategory,
    @SerialName("imminent_danger")
    val imminentDanger: Boolean = false,
    val repeated: Boolean = false,
    @SerialName("sleep_or_school_fear")
    val sleepOrSchoolFear: Boolean = false,
    @SerialName("save_only")
    val saveOnly: Boolean = false,
    val description: String = "",
    @SerialName("incident_location")
    val incidentLocation: String = "",
    @SerialName("occurred_at")
    val occurredAt: String = "",
)

@Immutable
@Serializable
data class CaseItem(
    val id: String,
    @SerialName("case_code")
    val caseCode: String,
    @SerialName("school_id")
    val schoolId: String,
    @SerialName("reporter_anon_code")
    val reporterAnonCode: String,
    @SerialName("is_witness")
    val isWitness: Boolean,
    val category: CaseCategory,
    @SerialName("imminent_danger")
    val imminentDanger: Boolean,
    val repeated: Boolean,
    @SerialName("sleep_or_school_fear")
    val sleepOrSchoolFear: Boolean,
    val lane: CaseLane,
    val status: CaseStatus,
    @SerialName("assigned_to")
    val assignedTo: String? = null,
    @SerialName("assigned_to_name")
    val assignedToName: String? = null,
    @SerialName("escalated_to_school")
    val escalatedToSchool: Boolean,
    val description: String? = null,
    @SerialName("incident_location")
    val incidentLocation: String? = null,
    @SerialName("occurred_at")
    val occurredAt: String? = null,
    @SerialName("sla_due_at")
    val slaDueAt: String? = null,
    @SerialName("resolution_note")
    val resolutionNote: String? = null,
    @SerialName("flagged_unreliable")
    val flaggedUnreliable: Boolean,
    @SerialName("created_at")
    val createdAt: String,
    @SerialName("updated_at")
    val updatedAt: String,
    @SerialName("closed_at")
    val closedAt: String? = null,
) {
    val needsEmergencySupport: Boolean
        get() = lane == CaseLane.RED || category == CaseCategory.SELF_HARM

    fun withLane(newLane: CaseLane): CaseItem = copy(lane = newLane)
}

@Immutable
@Serializable
data class CaseMessage(
    val id: String,
    @SerialName("case_id")
    val caseId: String,
    @SerialName("sender_role")
    val senderRole: String,
    val body: String,
    @SerialName("created_at")
    val createdAt: String,
)

@Immutable
@Serializable
data class CaseAttachment(
    val id: String,
    @SerialName("case_id")
    val caseId: String,
    @SerialName("sha256_hash")
    val sha256Hash: String,
    @SerialName("file_path")
    val filePath: String? = null,
    @SerialName("mime_type")
    val mimeType: String? = null,
    @SerialName("metadata_note")
    val metadataNote: String? = null,
    @SerialName("sensitive_under_18")
    val sensitiveUnder18: Boolean? = null,
    @SerialName("created_at")
    val createdAt: String,
) {
    val isSensitiveUnder18: Boolean
        get() = sensitiveUnder18 == true
}

@Immutable
@Serializable
data class CaseDetail(
    @SerialName("case")
    val caseItem: CaseItem,
    val messages: List<CaseMessage> = emptyList(),
    val attachments: List<CaseAttachment> = emptyList(),
) {
    val id: String
        get() = caseItem.id
}

@Serializable
data class CaseSseEvent(
    val type: String = "",
    @SerialName("case_id")
    val caseId: String? = null,
    @SerialName("case_code")
    val caseCode: String? = null,
    @SerialName("school_id")
    val schoolId: String? = null,
    val lane: String? = null,
    @SerialName("sender_role")
    val senderRole: String? = null,
    @SerialName("created_at")
    val createdAt: String? = null,
)
