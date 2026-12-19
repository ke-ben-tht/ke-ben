package com.keben.app.core.models

import androidx.compose.runtime.Immutable
import java.security.SecureRandom
import java.text.Normalizer
import java.time.Instant
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.abs
import kotlin.math.floor
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder

@Serializable(with = SchoolLevelSerializer::class)
enum class SchoolLevel(
    val rawValue: String,
    val label: String,
) {
    THCS("thcs", "THCS"),
    THPT("thpt", "THPT");

    val id: String
        get() = rawValue

    companion object {
        fun fromRawOrNull(raw: String): SchoolLevel? =
            entries.firstOrNull { entry -> entry.rawValue.equals(raw.trim(), ignoreCase = true) }

        fun fromRaw(raw: String): SchoolLevel =
            fromRawOrNull(raw) ?: THPT
    }
}

object SchoolLevelSerializer : KSerializer<SchoolLevel> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("com.keben.app.core.models.SchoolLevel", PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: SchoolLevel) {
        encoder.encodeString(value.rawValue)
    }

    override fun deserialize(decoder: Decoder): SchoolLevel =
        SchoolLevel.fromRaw(decoder.decodeString())
}

@Immutable
@Serializable
data class School(
    val id: String,
    val name: String,
    val level: String,
    @SerialName("sla_orange_mins")
    val slaOrangeMins: Int,
    @SerialName("sla_yellow_mins")
    val slaYellowMins: Int,
    @SerialName("created_at")
    val createdAt: String,
)

@Immutable
@Serializable
data class InviteCode(
    val code: String,
    @SerialName("school_id")
    val schoolId: String,
    @SerialName("max_uses")
    val maxUses: Int,
    @SerialName("used_count")
    val usedCount: Int,
    @SerialName("expires_at")
    val expiresAt: String,
    @SerialName("created_at")
    val createdAt: String,
)

@Immutable
@Serializable
data class CreateSchoolRequest(
    val name: String,
    val level: SchoolLevel,
    @SerialName("sla_orange_mins")
    val slaOrangeMins: Int? = null,
    @SerialName("sla_yellow_mins")
    val slaYellowMins: Int? = null,
    @SerialName("invite_code")
    val inviteCode: String? = null,
    @SerialName("max_uses")
    val maxUses: Int? = null,
    @SerialName("expires_days")
    val expiresDays: Int? = null,
)

@Immutable
@Serializable
data class CreateSchoolResponse(
    val school: School,
    @SerialName("invite_code")
    val inviteCode: InviteCode,
)

@Immutable
@Serializable
data class UpdateSchoolRequest(
    val name: String? = null,
    val level: SchoolLevel? = null,
    @SerialName("sla_orange_mins")
    val slaOrangeMins: Int? = null,
    @SerialName("sla_yellow_mins")
    val slaYellowMins: Int? = null,
)

@Immutable
@Serializable
data class CreateInviteCodeRequest(
    val code: String? = null,
    @SerialName("max_uses")
    val maxUses: Int? = null,
    @SerialName("expires_days")
    val expiresDays: Int? = null,
)

@Immutable
@Serializable
data class AdminManagedUser(
    val id: String,
    val username: String,
    val name: String? = null,
    val role: String,
    @SerialName("school_id")
    val schoolId: String? = null,
    @SerialName("school_ids")
    val schoolIds: List<String>? = null,
    val status: String,
    @SerialName("created_at")
    val createdAt: String? = null,
)

@Immutable
@Serializable
data class CreateAdminUserRequest(
    val username: String,
    val name: String? = null,
    val password: String,
    val role: String,
    @SerialName("school_id")
    val schoolId: String? = null,
    @SerialName("school_ids")
    val schoolIds: List<String>? = null,
)

@Immutable
@Serializable
data class UpdateUserStatusRequest(
    val status: String,
)

@Immutable
@Serializable
data class ResetUserPasswordRequest(
    val password: String,
)

@Immutable
@Serializable
data class SetCounselorSchoolsRequest(
    @SerialName("school_ids")
    val schoolIds: List<String>,
)

@Immutable
@Serializable
data class CounselorCasePatch(
    val status: CaseStatus? = null,
    val lane: CaseLane? = null,
    @SerialName("lane_reason")
    val laneReason: String? = null,
    @SerialName("assigned_to")
    val assignedTo: String? = null,
    @SerialName("resolution_note")
    val resolutionNote: String? = null,
    @SerialName("flagged_unreliable")
    val flaggedUnreliable: Boolean? = null,
    @SerialName("escalated_to_school")
    val escalatedToSchool: Boolean? = null,
) {
    fun shaped(): CounselorCasePatch = CounselorCasePatch(
        status = status,
        lane = lane,
        laneReason = laneReason?.trim()?.ifEmpty { null },
        assignedTo = assignedTo?.trim(),
        resolutionNote = resolutionNote?.trim(),
        flaggedUnreliable = flaggedUnreliable,
        escalatedToSchool = escalatedToSchool,
    )
}

@Immutable
@Serializable
data class CounselorCaseFilter(
    @SerialName("school_id")
    val schoolId: String? = null,
    val lane: CaseLane? = null,
    val status: CaseStatus? = null,
    val limit: Int? = null,
    val offset: Int? = null,
    @SerialName("after_id")
    val afterId: String? = null,
)

@Immutable
@Serializable
data class HeatmapBucket(
    val key: String,
    val count: Int,
)

@Immutable
@Serializable
data class SchoolHeatmap(
    @SerialName("school_id")
    val schoolId: String,
    val days: Int,
    @SerialName("min_reporters")
    val minReporters: Int,
    @SerialName("sufficient_sample")
    val sufficientSample: Boolean,
    @SerialName("distinct_reporters")
    val distinctReporters: Int,
    @SerialName("total_cases")
    val totalCases: Int,
    @SerialName("by_location")
    val byLocation: List<HeatmapBucket> = emptyList(),
    @SerialName("by_time_bucket")
    val byTimeBucket: List<HeatmapBucket> = emptyList(),
    @SerialName("by_category")
    val byCategory: List<HeatmapBucket> = emptyList(),
)

@Immutable
@Serializable
data class DailyMoodStat(
    val date: String,
    @SerialName("avg_mood")
    val avgMood: Double,
    @SerialName("checkin_count")
    val checkinCount: Int,
)

@Immutable
@Serializable
data class SchoolMoodSummary(
    @SerialName("school_id")
    val schoolId: String,
    val days: Int,
    @SerialName("min_students")
    val minStudents: Int,
    @SerialName("sufficient_sample")
    val sufficientSample: Boolean,
    @SerialName("unique_students")
    val uniqueStudents: Int? = null,
    val daily: List<DailyMoodStat> = emptyList(),
)

enum class SlaState {
    NONE,
    NORMAL,
    WARNING,
    OVERDUE,
    CLOSED,
}

@Immutable
data class SlaRemainingInfo(
    val label: String,
    val state: SlaState,
)

enum class StaffWorkspaceTab {
    CASES,
    ANALYTICS,
    SCHOOLS,
    USERS,
}

enum class StaffSseStatus {
    CONNECTING,
    CONNECTED,
    RECONNECTING,
    DISCONNECTED,
    UNAUTHORIZED,
    FORBIDDEN,
}

@Immutable
data class RestorativeStep(
    val id: String,
    val title: String,
    val detail: String,
)

@Immutable
data class StaffQuickReply(
    val id: String,
    val label: String,
    val body: String,
)

object StaffPortalHelpers {
    private const val roleCounselor: String = "counselor"
    private const val roleSchoolStaff: String = "school_staff"
    private const val roleAdmin: String = "admin"
    private const val slaWarningThresholdMinutes: Double = 30.0
    private const val upperAlphabet: String = "ABCDEFGHJKLMNPQRSTUVWXYZ"
    private const val lowerAlphabet: String = "abcdefghjkmnpqrstuvwxyz"
    private const val digitAlphabet: String = "23456789"
    private const val symbolAlphabet: String = "!@#\$%^&*-_"
    private const val fullPasswordAlphabet: String =
        upperAlphabet + lowerAlphabet + digitAlphabet + symbolAlphabet

    private val secureRandom = SecureRandom()
    private val combiningDiacriticsRegex = Regex("[\\u0300-\\u036f]+")
    private val csvFormulaPrefixRegex =
        Regex("^[\\s\\u0000-\\u001f\\u200b-\\u200f\\u2028\\u2029\\u2060\\ufeff]*[=+\\-@|\\t\\r]")
    private val csvNeedsQuotingRegex = Regex("[\",;\\t\\n\\r]")
    private val dateOnlyRegex = Regex("^(\\d{4})-(\\d{2})-(\\d{2})$")
    private val shortDateFormatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern("dd/MM/yyyy", Locale.ROOT)

    val restorativeSteps: List<RestorativeStep> = listOf(
        RestorativeStep(
            id = "meet_harmed",
            title = "Gặp bạn bị hại",
            detail = "Lắng nghe, trấn an và chốt cách bảo vệ ngay.",
        ),
        RestorativeStep(
            id = "meet_initiator",
            title = "Gặp bạn gây hại",
            detail = "Trao đổi riêng, không dán nhãn, làm rõ tác động.",
        ),
        RestorativeStep(
            id = "restorative_mediation",
            title = "Hòa giải phục hồi",
            detail = "Thống nhất ranh giới và cách sửa sai khi hai bên sẵn sàng.",
        ),
        RestorativeStep(
            id = "followup_2_weeks",
            title = "Theo dõi sau 2 tuần",
            detail = "Hỏi lại mức độ an toàn, giấc ngủ và xem có tái diễn không.",
        ),
    )

    val staffQuickReplies: List<StaffQuickReply> = listOf(
        StaffQuickReply(
            id = "acknowledge_receipt",
            label = "Xác nhận tiếp nhận",
            body = "Thầy/cô đã nhận báo cáo và đang xử lý.",
        ),
        StaffQuickReply(
            id = "check_safety",
            label = "Hỏi tình trạng an toàn",
            body = "Em đang ở nơi an toàn chứ? Nhắn thêm địa điểm hoặc giờ xảy ra nếu được nhé.",
        ),
        StaffQuickReply(
            id = "invite_meeting",
            label = "Mời gặp trực tiếp",
            body = "Nếu muốn gặp trao đổi riêng, em nhắn khung giờ tiện nhé.",
        ),
    )

    fun isStaffPortalRole(role: String): Boolean =
        role == roleCounselor || role == roleSchoolStaff || role == roleAdmin

    fun isCaseResponderRole(role: String): Boolean =
        role == roleCounselor || role == roleSchoolStaff

    fun allowedCaseTransitions(status: CaseStatus): List<CaseStatus> = when (status) {
        CaseStatus.NEW -> listOf(
            CaseStatus.ACCEPTED,
            CaseStatus.IN_PROGRESS,
            CaseStatus.CLOSED,
        )
        CaseStatus.ACCEPTED -> listOf(
            CaseStatus.IN_PROGRESS,
            CaseStatus.PENDING_VERIFICATION,
            CaseStatus.CLOSED,
        )
        CaseStatus.IN_PROGRESS -> listOf(
            CaseStatus.PENDING_VERIFICATION,
            CaseStatus.CLOSED,
        )
        CaseStatus.PENDING_VERIFICATION -> listOf(
            CaseStatus.IN_PROGRESS,
            CaseStatus.CLOSED,
        )
        CaseStatus.CLOSED -> emptyList()
    }

    fun sortCasesByPriority(items: List<CaseItem>): List<CaseItem> {
        if (items.size <= 1) {
            return items.toList()
        }
        val keyed = ArrayList<CaseSortKey>(items.size)
        for (item in items) {
            val slaTrimmed = item.slaDueAt?.trim().orEmpty()
            val createdTrimmed = item.createdAt.trim()
            keyed.add(
                CaseSortKey(
                    item = item,
                    closedRank = if (item.status == CaseStatus.CLOSED) 1 else 0,
                    laneRank = lanePriorityRank(item.lane),
                    hasSla = slaTrimmed.isNotEmpty(),
                    slaTrimmed = slaTrimmed,
                    slaMillis = if (slaTrimmed.isNotEmpty()) {
                        CaseTextFormat.parseTimestamp(slaTrimmed)?.toEpochMilli()
                    } else {
                        null
                    },
                    createdTrimmed = createdTrimmed,
                    createdMillis = if (createdTrimmed.isNotEmpty()) {
                        CaseTextFormat.parseTimestamp(createdTrimmed)?.toEpochMilli()
                    } else {
                        null
                    },
                ),
            )
        }
        keyed.sortWith { left, right ->
            if (left.closedRank != right.closedRank) {
                return@sortWith left.closedRank.compareTo(right.closedRank)
            }
            if (left.laneRank != right.laneRank) {
                return@sortWith left.laneRank.compareTo(right.laneRank)
            }
            if (left.hasSla != right.hasSla) {
                return@sortWith if (left.hasSla) -1 else 1
            }
            if (left.hasSla && right.hasSla) {
                val slaComparison = compareParsedTimestampsAsc(
                    leftTrimmed = left.slaTrimmed,
                    leftMillis = left.slaMillis,
                    rightTrimmed = right.slaTrimmed,
                    rightMillis = right.slaMillis,
                )
                if (slaComparison != 0) {
                    return@sortWith slaComparison
                }
            }
            val createdComparison = compareParsedTimestampsAsc(
                leftTrimmed = left.createdTrimmed,
                leftMillis = left.createdMillis,
                rightTrimmed = right.createdTrimmed,
                rightMillis = right.createdMillis,
            )
            if (createdComparison != 0) {
                return@sortWith createdComparison
            }
            left.item.id.compareTo(right.item.id)
        }
        val sorted = ArrayList<CaseItem>(keyed.size)
        for (entry in keyed) {
            sorted.add(entry.item)
        }
        return sorted
    }

    fun computeSlaRemaining(
        caseItem: CaseItem,
        nowMillis: Long = System.currentTimeMillis(),
    ): SlaRemainingInfo {
        if (caseItem.status == CaseStatus.CLOSED) {
            return SlaRemainingInfo(label = "Đã đóng", state = SlaState.CLOSED)
        }
        val rawDue = caseItem.slaDueAt
        if (rawDue.isNullOrBlank()) {
            return SlaRemainingInfo(label = "Chỉ lưu", state = SlaState.NONE)
        }
        val dueInstant = CaseTextFormat.parseTimestamp(rawDue)
            ?: return SlaRemainingInfo(label = rawDue, state = SlaState.NONE)
        val diffMinutes = (dueInstant.toEpochMilli() - nowMillis).toDouble() / 60_000.0
        if (diffMinutes < 0.0) {
            return SlaRemainingInfo(
                label = "Quá hạn ${formatDurationMinutesVi(diffMinutes)}",
                state = SlaState.OVERDUE,
            )
        }
        if (diffMinutes <= slaWarningThresholdMinutes) {
            return SlaRemainingInfo(
                label = "Còn ${formatDurationMinutesVi(diffMinutes)}",
                state = SlaState.WARNING,
            )
        }
        return SlaRemainingInfo(
            label = "Còn ${formatDurationMinutesVi(diffMinutes)}",
            state = SlaState.NORMAL,
        )
    }

    fun normalizeSearchText(input: String): String {
        if (input.isEmpty()) {
            return ""
        }
        val decomposed = Normalizer.normalize(input, Normalizer.Form.NFD)
        val stripped = combiningDiacriticsRegex.replace(decomposed, "")
        return stripped
            .replace('đ', 'd')
            .replace('Đ', 'd')
            .lowercase(Locale.ROOT)
    }

    fun formatSchoolLevel(level: String): String {
        val normalized = level.trim().lowercase(Locale.ROOT)
        return when (normalized) {
            SchoolLevel.THCS.rawValue -> SchoolLevel.THCS.label
            SchoolLevel.THPT.rawValue -> SchoolLevel.THPT.label
            else -> level.uppercase(Locale.ROOT)
        }
    }

    fun formatSchoolDisplay(school: School): String {
        val levelLabel = formatSchoolLevel(school.level)
        return if (levelLabel.isNotEmpty()) "${school.name} ($levelLabel)" else school.name
    }

    fun resolveSchoolName(
        schoolId: String?,
        schools: List<School>,
        session: AuthSession? = null,
    ): String? {
        if (schoolId.isNullOrBlank()) {
            return null
        }
        val found = schools.firstOrNull { school -> school.id == schoolId }
        if (found != null && found.name.isNotEmpty()) {
            return found.name
        }
        if (session != null && schoolId == session.schoolId) {
            val trimmedName = session.schoolName?.trim()
            if (!trimmedName.isNullOrEmpty()) {
                return trimmedName
            }
        }
        return null
    }

    fun heatmapTimeBucketLabel(key: String): String = when (key) {
        "06-12" -> "Sáng (06:00–12:00)"
        "12-18" -> "Chiều (12:00–18:00)"
        "18-22" -> "Tối (18:00–22:00)"
        "22-06" -> "Đêm (22:00–06:00)"
        "unknown" -> "Chưa rõ giờ"
        else -> key
    }

    fun heatmapLocationLabel(key: String): String =
        if (key.isBlank() || key == "unknown") "Chưa ghi địa điểm" else key

    fun staffCategoryLabel(category: String): String = when (category) {
        CaseCategory.PHYSICAL_ASSAULT.rawValue -> "Đe dọa / hành hung"
        CaseCategory.CYBERBULLYING.rawValue -> "Bắt nạt trên mạng"
        CaseCategory.SENSITIVE_MEDIA.rawValue -> "Ảnh / video nhạy cảm"
        CaseCategory.ISOLATION.rawValue -> "Cô lập / tẩy chay"
        CaseCategory.WITNESS.rawValue -> "Báo giúp bạn"
        CaseCategory.SELF_HARM.rawValue -> "Nguy cơ tự hại"
        CaseCategory.OTHER.rawValue -> "Sự việc khác"
        else -> category.ifBlank { "Không xác định" }
    }

    fun sanitizeCsvCell(raw: String): String {
        val safe = if (csvFormulaPrefixRegex.containsMatchIn(raw)) "'$raw" else raw
        return if (csvNeedsQuotingRegex.containsMatchIn(safe)) {
            val escaped = safe.replace("\"", "\"\"")
            "\"$escaped\""
        } else {
            safe
        }
    }

    fun buildAnalyticsCsv(
        schoolName: String,
        days: Int,
        moodSummary: SchoolMoodSummary?,
        heatmap: SchoolHeatmap?,
        exportedAt: Instant = Instant.now(),
    ): String {
        val lines = ArrayList<String>()

        fun pushRow(vararg cells: String) {
            lines.add(cells.joinToString(",") { cell -> sanitizeCsvCell(cell) })
        }

        pushRow("Báo cáo thống kê ẩn danh - Kề Bên")
        pushRow("Trường", schoolName)
        pushRow("Chu kỳ", "$days ngày")
        pushRow("Ngày xuất", formatShortDateVi(exportedAt))
        lines.add("")

        if (moodSummary?.sufficientSample == true) {
            pushRow("CẢM XÚC HỌC SINH THEO NGÀY")
            pushRow("Học sinh tham gia", (moodSummary.uniqueStudents ?: 0).toString())
            pushRow("Ngày", "Điểm trung bình (/5)", "Lượt ghi nhận")
            for (day in moodSummary.daily) {
                pushRow(
                    formatShortDateVi(day.date),
                    String.format(Locale.ROOT, "%.1f", day.avgMood),
                    day.checkinCount.toString(),
                )
            }
            lines.add("")
        }

        if (heatmap?.sufficientSample == true) {
            val total = heatmap.totalCases
            pushRow("THỐNG KÊ SỰ VIỆC TẠI TRƯỜNG")
            pushRow("Người gửi báo cáo", heatmap.distinctReporters.toString())
            pushRow("Tổng số vụ việc", total.toString())
            pushRow("Phân loại", "Nhóm", "Số vụ việc", "Tỷ lệ (%)")

            fun pushDimension(
                dimensionLabel: String,
                buckets: List<HeatmapBucket>,
                labelFormatter: (String) -> String,
            ) {
                for (bucket in buckets) {
                    val share = if (total > 0) {
                        floor((bucket.count.toDouble() / total.toDouble()) * 100.0 + 0.5).toInt()
                    } else {
                        0
                    }
                    pushRow(
                        dimensionLabel,
                        labelFormatter(bucket.key),
                        bucket.count.toString(),
                        share.toString(),
                    )
                }
            }

            pushDimension("Địa điểm", heatmap.byLocation, ::heatmapLocationLabel)
            pushDimension("Khung giờ", heatmap.byTimeBucket, ::heatmapTimeBucketLabel)
            pushDimension("Loại sự việc", heatmap.byCategory, ::staffCategoryLabel)
        }

        return "\uFEFF${lines.joinToString("\r\n")}"
    }

    fun generateSecurePassword(length: Int = 14): String {
        val effectiveLength = length.coerceAtLeast(4)
        val characters = CharArray(effectiveLength)
        characters[0] = upperAlphabet[secureRandom.nextInt(upperAlphabet.length)]
        characters[1] = lowerAlphabet[secureRandom.nextInt(lowerAlphabet.length)]
        characters[2] = digitAlphabet[secureRandom.nextInt(digitAlphabet.length)]
        characters[3] = symbolAlphabet[secureRandom.nextInt(symbolAlphabet.length)]
        for (index in 4 until effectiveLength) {
            characters[index] = fullPasswordAlphabet[secureRandom.nextInt(fullPasswordAlphabet.length)]
        }
        for (index in effectiveLength - 1 downTo 1) {
            val swapIndex = secureRandom.nextInt(index + 1)
            val current = characters[index]
            characters[index] = characters[swapIndex]
            characters[swapIndex] = current
        }
        return String(characters)
    }

    private fun lanePriorityRank(lane: CaseLane): Int = when (lane) {
        CaseLane.RED -> 1
        CaseLane.ORANGE -> 2
        CaseLane.YELLOW -> 3
        CaseLane.GREEN -> 4
    }

    private fun compareParsedTimestampsAsc(
        leftTrimmed: String,
        leftMillis: Long?,
        rightTrimmed: String,
        rightMillis: Long?,
    ): Int {
        if (leftMillis != null && rightMillis != null) {
            return leftMillis.compareTo(rightMillis)
        }
        if ((leftMillis != null) != (rightMillis != null)) {
            return if (leftMillis != null) -1 else 1
        }
        return leftTrimmed.compareTo(rightTrimmed)
    }

    private fun formatDurationMinutesVi(totalMinutes: Double): String {
        val absMinutes = floor(abs(totalMinutes) + 0.5).toLong().coerceAtLeast(1L)
        if (absMinutes < 60L) {
            return "$absMinutes phút"
        }
        val hours = absMinutes / 60L
        val minutes = absMinutes % 60L
        if (hours >= 24L) {
            val days = hours / 24L
            val remainingHours = hours % 24L
            return if (remainingHours > 0L) "$days ngày $remainingHours giờ" else "$days ngày"
        }
        return if (minutes > 0L) "$hours giờ $minutes phút" else "$hours giờ"
    }

    private fun formatShortDateVi(instant: Instant): String =
        shortDateFormatter.format(instant.atZone(OccurredAtFormatter.vietnamZone))

    private fun formatShortDateVi(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) {
            return "—"
        }
        val dateOnlyMatch = dateOnlyRegex.matchEntire(trimmed)
        if (dateOnlyMatch != null) {
            val year = dateOnlyMatch.groupValues[1]
            val month = dateOnlyMatch.groupValues[2]
            val day = dateOnlyMatch.groupValues[3]
            return "$day/$month/$year"
        }
        val parsed = CaseTextFormat.parseTimestamp(trimmed) ?: return raw
        return formatShortDateVi(parsed)
    }

    private class CaseSortKey(
        val item: CaseItem,
        val closedRank: Int,
        val laneRank: Int,
        val hasSla: Boolean,
        val slaTrimmed: String,
        val slaMillis: Long?,
        val createdTrimmed: String,
        val createdMillis: Long?,
    )
}
