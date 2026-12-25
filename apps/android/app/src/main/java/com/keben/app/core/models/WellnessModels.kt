package com.keben.app.core.models

import androidx.compose.runtime.Immutable
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class MoodCheckinRequest(
    @SerialName("mood_level")
    val moodLevel: Int,
    @SerialName("context_tag")
    val contextTag: String? = null,
    val note: String? = null,
)

@Immutable
@Serializable
data class MoodCheckin(
    val id: String,
    @SerialName("user_id")
    val userId: String,
    @SerialName("school_id")
    val schoolId: String? = null,
    @SerialName("mood_level")
    val moodLevel: Int,
    @SerialName("context_tag")
    val contextTag: String? = null,
    val note: String? = null,
    @SerialName("created_at")
    val createdAt: String,
)

@Immutable
@Serializable
data class MoodCheckinResult(
    val checkin: MoodCheckin,
    @SerialName("suggest_support")
    val suggestSupport: Boolean,
)

@Serializable
data class MoodCheckinsResponse(
    val checkins: List<MoodCheckin> = emptyList(),
)

@Serializable
data class Who5Request(
    val q1: Int,
    val q2: Int,
    val q3: Int,
    val q4: Int,
    val q5: Int,
)

@Immutable
@Serializable
data class Who5Assessment(
    val id: String,
    @SerialName("user_id")
    val userId: String,
    val q1: Int,
    val q2: Int,
    val q3: Int,
    val q4: Int,
    val q5: Int,
    @SerialName("total_score")
    val totalScore: Int,
    @SerialName("created_at")
    val createdAt: String,
)

@Immutable
@Serializable
data class Who5Result(
    val assessment: Who5Assessment,
    @SerialName("suggest_counselor")
    val suggestCounselor: Boolean,
    @SerialName("guidance_note")
    val guidanceNote: String,
    @SerialName("previous_total_score")
    val previousTotalScore: Int? = null,
    @SerialName("previous_created_at")
    val previousCreatedAt: String? = null,
    @SerialName("score_delta")
    val scoreDelta: Int? = null,
    val deteriorated: Boolean = false,
)

@Immutable
@Serializable
data class Who5AnalysisResult(
    @SerialName("assessment_id")
    val assessmentId: String,
    val source: String = "fallback",
    val tone: String = "balanced",
    val headline: String,
    val summary: String,
    @SerialName("chat_opener")
    val chatOpener: String,
    @SerialName("suggest_counselor")
    val suggestCounselor: Boolean = false,
    @SerialName("previous_total_score")
    val previousTotalScore: Int? = null,
    @SerialName("previous_created_at")
    val previousCreatedAt: String? = null,
    @SerialName("score_delta")
    val scoreDelta: Int? = null,
)

@Immutable
data class Who5ChatHandoff(
    val assessmentId: String,
    val openerMessage: String,
)

@Serializable
data class Who5ListResponse(
    val assessments: List<Who5Assessment> = emptyList(),
)

@Serializable
data class AiTurnRequest(
    @SerialName("session_id")
    val sessionId: String? = null,
    @SerialName("turn_id")
    val turnId: String? = null,
    val message: String,
    val flow: String? = null,
    @SerialName("ai_nickname")
    val aiNickname: String? = null,
    @SerialName("who5_assessment_id")
    val who5AssessmentId: String? = null,
)

@Immutable
@Serializable
data class AiTurnResponse(
    @SerialName("session_id")
    val sessionId: String,
    val reply: String,
    val level: String,
    val flow: String,
    val turn: Int,
    @SerialName("max_turns")
    val maxTurns: Int,
    @SerialName("turn_limit_reached")
    val turnLimitReached: Boolean,
    @SerialName("suggest_counselor")
    val suggestCounselor: Boolean,
    @SerialName("create_red_case")
    val createRedCase: Boolean,
    val hotline: String? = null,
    @SerialName("blocked_by")
    val blockedBy: String? = null,
)

@Immutable
data class MoodTrendDayBucket(
    val id: String,
    val date: LocalDate,
    val dayNumber: String,
    val fullDayLabel: String,
    val isToday: Boolean,
    val checkin: MoodCheckin?,
)

object MoodTrendCalendar {
    fun buildBuckets(
        checkins: List<MoodCheckin>,
        referenceInstant: Instant = Instant.now(),
        zoneId: ZoneId = ZoneId.systemDefault(),
        days: Int = 7,
    ): List<MoodTrendDayBucket> {
        if (days <= 0) {
            return emptyList()
        }

        val today = referenceInstant.atZone(zoneId).toLocalDate()
        val windowStartDay = today.minusDays((days - 1).toLong())
        val windowStartEpochDay = windowStartDay.toEpochDay()
        val windowStartInstant = windowStartDay.atStartOfDay(zoneId).toInstant()
        val windowEndExclusiveInstant = today.plusDays(1L).atStartOfDay(zoneId).toInstant()

        val latestInstants = arrayOfNulls<Instant>(days)
        val latestCheckins = arrayOfNulls<MoodCheckin>(days)

        for (item in checkins) {
            val createdInstant = CaseTextFormat.parseTimestamp(item.createdAt) ?: continue
            if (createdInstant.isBefore(windowStartInstant) ||
                !createdInstant.isBefore(windowEndExclusiveInstant)
            ) {
                continue
            }
            val localDay = createdInstant.atZone(zoneId).toLocalDate()
            val slotIndex = (localDay.toEpochDay() - windowStartEpochDay).toInt()
            if (slotIndex !in 0 until days) {
                continue
            }
            val existingInstant = latestInstants[slotIndex]
            if (existingInstant == null || createdInstant.isAfter(existingInstant)) {
                latestInstants[slotIndex] = createdInstant
                latestCheckins[slotIndex] = item
            }
        }

        return List(days) { offset ->
            val day = windowStartDay.plusDays(offset.toLong())
            MoodTrendDayBucket(
                id = formatDayId(day),
                date = day,
                dayNumber = day.dayOfMonth.toString(),
                fullDayLabel = formatShortDay(day),
                isToday = offset == days - 1,
                checkin = latestCheckins[offset],
            )
        }
    }

    private fun formatDayId(day: LocalDate): String {
        val year = day.year.toString().padStart(4, '0')
        val month = day.monthValue.toString().padStart(2, '0')
        val dayOfMonth = day.dayOfMonth.toString().padStart(2, '0')
        return "$year-$month-$dayOfMonth"
    }

    private fun formatShortDay(day: LocalDate): String {
        val dayOfMonth = day.dayOfMonth.toString().padStart(2, '0')
        val month = day.monthValue.toString().padStart(2, '0')
        return "$dayOfMonth/$month"
    }
}
