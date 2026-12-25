import Foundation
import Security
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct UserPreferences: Codable, Equatable, Sendable {
    var quick_report_label: String?
    var ai_nickname: String?
    var silent_vibrate: Bool?
    var notification_sound_off: Bool?
    var discreet_notifications: Bool?
    var avatar_id: String?

    init(
        quick_report_label: String? = nil,
        ai_nickname: String? = nil,
        silent_vibrate: Bool? = nil,
        notification_sound_off: Bool? = nil,
        discreet_notifications: Bool? = nil,
        avatar_id: String? = nil
    ) {
        self.quick_report_label = quick_report_label
        self.ai_nickname = ai_nickname
        self.silent_vibrate = silent_vibrate
        self.notification_sound_off = notification_sound_off
        self.discreet_notifications = discreet_notifications
        self.avatar_id = avatar_id
    }

    var effectiveQuickReportLabel: String {
        let trimmed = quick_report_label?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return trimmed.isEmpty ? "Nói ra ngay" : trimmed
    }

    var effectiveAINickname: String {
        let trimmed = ai_nickname?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return trimmed.isEmpty ? "Bạn đồng hành" : trimmed
    }

    var isSilentVibrateEnabled: Bool {
        silent_vibrate ?? false
    }

    var isNotificationSoundEnabled: Bool {
        !(notification_sound_off ?? false)
    }

    var isDiscreetNotificationsEnabled: Bool {
        discreet_notifications ?? false
    }
}

struct AuthSession: Codable, Equatable, Sendable {
    let userID: String
    let username: String
    let name: String
    let role: String
    let schoolID: String?
    let schoolName: String?
    let anonCode: String?
    let friendCode: String?
    let prefs: UserPreferences
    let hasPasscode: Bool
    let token: String
    let serverHost: String

    var displayName: String { name.isEmpty ? username : name }

    init(
        userID: String,
        username: String,
        name: String,
        role: String = "student",
        schoolID: String? = nil,
        schoolName: String? = nil,
        anonCode: String? = nil,
        friendCode: String? = nil,
        prefs: UserPreferences = UserPreferences(),
        hasPasscode: Bool = false,
        token: String,
        serverHost: String
    ) {
        self.userID = userID
        self.username = username
        self.name = name
        self.role = role
        self.schoolID = schoolID
        self.schoolName = schoolName
        self.anonCode = anonCode
        self.friendCode = friendCode
        self.prefs = prefs
        self.hasPasscode = hasPasscode
        self.token = token
        self.serverHost = serverHost
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        userID = try container.decode(String.self, forKey: .userID)
        username = try container.decode(String.self, forKey: .username)
        name = try container.decode(String.self, forKey: .name)
        role = try container.decodeIfPresent(String.self, forKey: .role) ?? "student"
        schoolID = try container.decodeIfPresent(String.self, forKey: .schoolID)
        schoolName = try container.decodeIfPresent(String.self, forKey: .schoolName)
        anonCode = try container.decodeIfPresent(String.self, forKey: .anonCode)
        friendCode = try container.decodeIfPresent(String.self, forKey: .friendCode)
        prefs = try container.decodeIfPresent(UserPreferences.self, forKey: .prefs) ?? UserPreferences()
        hasPasscode = try container.decodeIfPresent(Bool.self, forKey: .hasPasscode) ?? false
        token = try container.decode(String.self, forKey: .token)
        serverHost = try container.decode(String.self, forKey: .serverHost)
    }
}

struct UserProfile: Codable, Equatable, Sendable {
    let id: String
    let username: String?
    let name: String?
    let role: String?
    let school_id: String?
    let school_name: String?
    let anon_code: String?
    let friend_code: String?
    let prefs: UserPreferences?
    let has_passcode: Bool?
    let status: String?
    let created_at: String?

    init(
        id: String,
        username: String? = nil,
        name: String? = nil,
        role: String? = nil,
        school_id: String? = nil,
        school_name: String? = nil,
        anon_code: String? = nil,
        friend_code: String? = nil,
        prefs: UserPreferences? = nil,
        has_passcode: Bool? = nil,
        status: String? = nil,
        created_at: String? = nil
    ) {
        self.id = id
        self.username = username
        self.name = name
        self.role = role
        self.school_id = school_id
        self.school_name = school_name
        self.anon_code = anon_code
        self.friend_code = friend_code
        self.prefs = prefs
        self.has_passcode = has_passcode
        self.status = status
        self.created_at = created_at
    }
}

struct SetPasscodeRequest: Encodable, Equatable, Sendable {
    let current_passcode: String?
    let new_passcode: String
}

struct VerifyPasscodeRequest: Encodable, Equatable, Sendable {
    let passcode: String
}

struct VerifyPasscodeResponse: Decodable, Equatable, Sendable {
    let valid: Bool
}

struct AuthResponse: Codable, Equatable, Sendable {
    let user: UserProfile
    let token: String
}

struct RegisterStudentRequest: Codable, Equatable, Sendable {
    let invite_code: String
    let username: String
    let password: String
    let name: String

    init(invite_code: String, username: String, password: String, name: String = "") {
        self.invite_code = invite_code
        self.username = username
        self.password = password
        self.name = name
    }
}

enum CaseCategory: String, Codable, CaseIterable, Identifiable, Equatable, Sendable {
    case physicalAssault = "physical_assault"
    case cyberbullying = "cyberbullying"
    case sensitiveMedia = "sensitive_media"
    case isolation = "isolation"
    case witness = "witness"
    case selfHarm = "self_harm"
    case other = "other"

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let rawValue = try container.decode(String.self)
        self = Self(rawValue: rawValue) ?? .other
    }

    var id: String { rawValue }

    var label: String {
        switch self {
        case .physicalAssault: "Bạo lực thể chất"
        case .cyberbullying: "Bắt nạt trên mạng"
        case .sensitiveMedia: "Hình ảnh nhạy cảm"
        case .isolation: "Cô lập, tẩy chay"
        case .witness: "Chứng kiến sự việc"
        case .selfHarm: "Tự làm hại bản thân"
        case .other: "Tình huống khác"
        }
    }

    var symbolName: String {
        switch self {
        case .physicalAssault: "hand.raised.fill"
        case .cyberbullying: "exclamationmark.bubble.fill"
        case .sensitiveMedia: "eye.slash.fill"
        case .isolation: "person.fill.xmark"
        case .witness: "eye.fill"
        case .selfHarm: "heart.text.square.fill"
        case .other: "ellipsis.circle.fill"
        }
    }

    var accentColor: Color {
        switch self {
        case .physicalAssault: AppTheme.laneOrange
        case .cyberbullying: AppTheme.statusInfo
        case .sensitiveMedia: AppTheme.laneRed
        case .isolation: AppTheme.laneYellow
        case .witness: AppTheme.accentText
        case .selfHarm: AppTheme.laneRed
        case .other: .secondary
        }
    }
}

enum CaseLane: String, Codable, CaseIterable, Identifiable, Equatable, Sendable {
    case red
    case orange
    case yellow
    case green

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let rawValue = try container.decode(String.self)
        self = Self(rawValue: rawValue) ?? .yellow
    }

    var id: String { rawValue }
    var label: String { AppTheme.laneLabel(rawValue) }
    var symbolName: String { AppTheme.laneSymbol(rawValue) }
    var color: Color { AppTheme.laneColor(rawValue) }

    var severityLevel: Int {
        switch self {
        case .green: 1
        case .yellow: 2
        case .orange: 3
        case .red: 4
        }
    }

    var slaExpectationText: String {
        switch self {
        case .red: "Tức thời · gọi 111"
        case .orange: "Phản hồi 2–4 giờ"
        case .yellow: "Phản hồi trong 24 giờ"
        case .green: "Chỉ lưu hồ sơ"
        }
    }
}

enum CaseTriageClassifier {
    static func classifyLane(
        category: CaseCategory,
        isWitness: Bool,
        imminentDanger: Bool,
        repeated: Bool,
        sleepOrSchoolFear: Bool,
        saveOnly: Bool,
        hasSensitiveUnder18Attachment: Bool = false
    ) -> CaseLane {
        if imminentDanger || category == .selfHarm || category == .sensitiveMedia || hasSensitiveUnder18Attachment {
            return .red
        }
        if category == .physicalAssault || (repeated && sleepOrSchoolFear) {
            return .orange
        }
        if saveOnly {
            return .green
        }
        if repeated || sleepOrSchoolFear || isWitness ||
            category == .cyberbullying || category == .isolation || category == .witness {
            return .yellow
        }
        return .green
    }
}

enum OccurredAtFormatter {
    static let vietnamTimeZone: TimeZone = TimeZone(identifier: "Asia/Ho_Chi_Minh") ?? .current
    static let vietnamCalendar: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = vietnamTimeZone
        return calendar
    }()

    static func formatLocalRFC3339(_ date: Date, timeZone: TimeZone = vietnamTimeZone) -> String {
        Date.ISO8601FormatStyle(includingFractionalSeconds: false, timeZone: timeZone)
            .timeZoneSeparator(.colon)
            .format(date)
    }

    static func dateForTimeBucketPreset(
        hour: Int,
        referenceDate: Date = Date(),
        timeZone: TimeZone = vietnamTimeZone
    ) -> Date {
        let calendar: Calendar
        if timeZone == vietnamTimeZone {
            calendar = vietnamCalendar
        } else {
            var customCalendar = Calendar(identifier: .gregorian)
            customCalendar.timeZone = timeZone
            calendar = customCalendar
        }
        guard let candidate = calendar.date(bySettingHour: hour, minute: 0, second: 0, of: referenceDate) else {
            return referenceDate
        }
        if candidate > referenceDate,
           let previousDay = calendar.date(byAdding: .day, value: -1, to: candidate) {
            return previousDay
        }
        return candidate
    }
}

enum CaseStatus: String, Codable, CaseIterable, Identifiable, Equatable, Sendable {
    case new
    case accepted
    case inProgress = "in_progress"
    case pendingVerification = "pending_verification"
    case closed

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let rawValue = try container.decode(String.self)
        self = Self(rawValue: rawValue) ?? .inProgress
    }

    var id: String { rawValue }
    var label: String { AppTheme.statusLabel(rawValue) }
    var symbolName: String { AppTheme.statusSymbol(rawValue) }
    var color: Color { AppTheme.statusColor(rawValue) }

    var progressStep: Int {
        switch self {
        case .new: 1
        case .accepted: 2
        case .inProgress, .pendingVerification: 3
        case .closed: 4
        }
    }
}

struct CreateCaseRequest: Codable, Equatable, Sendable {
    let is_witness: Bool
    let category: CaseCategory
    let imminent_danger: Bool
    let repeated: Bool
    let sleep_or_school_fear: Bool
    let save_only: Bool
    let description: String
    let incident_location: String
    let occurred_at: String

    init(
        is_witness: Bool = false,
        category: CaseCategory,
        imminent_danger: Bool = false,
        repeated: Bool = false,
        sleep_or_school_fear: Bool = false,
        save_only: Bool = false,
        description: String = "",
        incident_location: String = "",
        occurred_at: String = ""
    ) {
        self.is_witness = is_witness
        self.category = category
        self.imminent_danger = imminent_danger
        self.repeated = repeated
        self.sleep_or_school_fear = sleep_or_school_fear
        self.save_only = save_only
        self.description = description
        self.incident_location = incident_location
        self.occurred_at = occurred_at
    }
}

struct CaseItem: Codable, Identifiable, Equatable, Sendable {
    let id: String
    let case_code: String
    let school_id: String
    let reporter_anon_code: String
    let is_witness: Bool
    let category: CaseCategory
    let imminent_danger: Bool
    let repeated: Bool
    let sleep_or_school_fear: Bool
    let lane: CaseLane
    let status: CaseStatus
    let assigned_to: String?
    let assigned_to_name: String?
    let escalated_to_school: Bool
    let description: String?
    let incident_location: String?
    let occurred_at: String?
    let sla_due_at: String?
    let resolution_note: String?
    let flagged_unreliable: Bool
    let created_at: String
    let updated_at: String
    let closed_at: String?

    init(
        id: String,
        case_code: String,
        school_id: String,
        reporter_anon_code: String,
        is_witness: Bool,
        category: CaseCategory,
        imminent_danger: Bool,
        repeated: Bool,
        sleep_or_school_fear: Bool,
        lane: CaseLane,
        status: CaseStatus,
        assigned_to: String? = nil,
        assigned_to_name: String? = nil,
        escalated_to_school: Bool,
        description: String? = nil,
        incident_location: String? = nil,
        occurred_at: String? = nil,
        sla_due_at: String? = nil,
        resolution_note: String? = nil,
        flagged_unreliable: Bool,
        created_at: String,
        updated_at: String,
        closed_at: String? = nil
    ) {
        self.id = id
        self.case_code = case_code
        self.school_id = school_id
        self.reporter_anon_code = reporter_anon_code
        self.is_witness = is_witness
        self.category = category
        self.imminent_danger = imminent_danger
        self.repeated = repeated
        self.sleep_or_school_fear = sleep_or_school_fear
        self.lane = lane
        self.status = status
        self.assigned_to = assigned_to
        self.assigned_to_name = assigned_to_name
        self.escalated_to_school = escalated_to_school
        self.description = description
        self.incident_location = incident_location
        self.occurred_at = occurred_at
        self.sla_due_at = sla_due_at
        self.resolution_note = resolution_note
        self.flagged_unreliable = flagged_unreliable
        self.created_at = created_at
        self.updated_at = updated_at
        self.closed_at = closed_at
    }

    func withLane(_ newLane: CaseLane) -> CaseItem {
        CaseItem(
            id: id,
            case_code: case_code,
            school_id: school_id,
            reporter_anon_code: reporter_anon_code,
            is_witness: is_witness,
            category: category,
            imminent_danger: imminent_danger,
            repeated: repeated,
            sleep_or_school_fear: sleep_or_school_fear,
            lane: newLane,
            status: status,
            assigned_to: assigned_to,
            assigned_to_name: assigned_to_name,
            escalated_to_school: escalated_to_school,
            description: description,
            incident_location: incident_location,
            occurred_at: occurred_at,
            sla_due_at: sla_due_at,
            resolution_note: resolution_note,
            flagged_unreliable: flagged_unreliable,
            created_at: created_at,
            updated_at: updated_at,
            closed_at: closed_at
        )
    }
}

struct CaseMessage: Codable, Identifiable, Equatable, Sendable {
    let id: String
    let case_id: String
    let sender_role: String
    let body: String
    let created_at: String
}

struct CaseAttachment: Codable, Identifiable, Equatable, Sendable {
    let id: String
    let case_id: String
    let sha256_hash: String
    let file_path: String?
    let mime_type: String?
    let metadata_note: String?
    let sensitive_under_18: Bool?
    let created_at: String

    var isSensitiveUnder18: Bool {
        sensitive_under_18 == true
    }

    init(
        id: String,
        case_id: String,
        sha256_hash: String,
        file_path: String? = nil,
        mime_type: String? = nil,
        metadata_note: String? = nil,
        sensitive_under_18: Bool? = nil,
        created_at: String
    ) {
        self.id = id
        self.case_id = case_id
        self.sha256_hash = sha256_hash
        self.file_path = file_path
        self.mime_type = mime_type
        self.metadata_note = metadata_note
        self.sensitive_under_18 = sensitive_under_18
        self.created_at = created_at
    }
}

struct CaseDetail: Codable, Identifiable, Equatable, Sendable {
    let caseItem: CaseItem
    let messages: [CaseMessage]
    let attachments: [CaseAttachment]

    var id: String { caseItem.id }

    enum CodingKeys: String, CodingKey {
        case caseItem = "case"
        case messages
        case attachments
    }
}

struct MoodCheckinRequest: Codable, Equatable, Sendable {
    let mood_level: Int
    let context_tag: String?
    let note: String?

    init(mood_level: Int, context_tag: String? = nil, note: String? = nil) {
        self.mood_level = mood_level
        self.context_tag = context_tag
        self.note = note
    }
}

struct MoodCheckin: Codable, Identifiable, Equatable, Sendable {
    let id: String
    let user_id: String
    let school_id: String?
    let mood_level: Int
    let context_tag: String?
    let note: String?
    let created_at: String
}

struct MoodCheckinResult: Codable, Equatable, Sendable {
    let checkin: MoodCheckin
    let suggest_support: Bool
}

struct MoodCheckinsResponse: Codable, Equatable, Sendable {
    let checkins: [MoodCheckin]
}

struct WHO5Request: Codable, Equatable, Sendable {
    let q1: Int
    let q2: Int
    let q3: Int
    let q4: Int
    let q5: Int
}

struct WHO5Assessment: Codable, Identifiable, Equatable, Sendable {
    let id: String
    let user_id: String
    let q1: Int
    let q2: Int
    let q3: Int
    let q4: Int
    let q5: Int
    let total_score: Int
    let created_at: String
}

struct WHO5Result: Codable, Equatable, Sendable {
    let assessment: WHO5Assessment
    let suggest_counselor: Bool
    let guidance_note: String
    let previous_total_score: Int?
    let previous_created_at: String?
    let score_delta: Int?
    let deteriorated: Bool?

    init(
        assessment: WHO5Assessment,
        suggest_counselor: Bool,
        guidance_note: String,
        previous_total_score: Int? = nil,
        previous_created_at: String? = nil,
        score_delta: Int? = nil,
        deteriorated: Bool? = nil
    ) {
        self.assessment = assessment
        self.suggest_counselor = suggest_counselor
        self.guidance_note = guidance_note
        self.previous_total_score = previous_total_score
        self.previous_created_at = previous_created_at
        self.score_delta = score_delta
        self.deteriorated = deteriorated
    }
}

enum WHO5AnalysisTone: String, Codable, Equatable, Hashable, Sendable {
    case positive
    case balanced
    case supportive

    init(rawTone: String) {
        let normalized = rawTone.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        self = Self(rawValue: normalized) ?? .balanced
    }
}

struct WHO5AnalysisResult: Codable, Equatable, Sendable {
    let assessment_id: String
    let source: String
    let tone: String
    let headline: String
    let summary: String
    let chat_opener: String
    let suggest_counselor: Bool
    let previous_total_score: Int?
    let previous_created_at: String?
    let score_delta: Int?

    var resolvedTone: WHO5AnalysisTone {
        WHO5AnalysisTone(rawTone: tone)
    }

    init(
        assessment_id: String,
        source: String,
        tone: String,
        headline: String,
        summary: String,
        chat_opener: String,
        suggest_counselor: Bool,
        previous_total_score: Int? = nil,
        previous_created_at: String? = nil,
        score_delta: Int? = nil
    ) {
        self.assessment_id = assessment_id
        self.source = source
        self.tone = tone
        self.headline = headline
        self.summary = summary
        self.chat_opener = chat_opener
        self.suggest_counselor = suggest_counselor
        self.previous_total_score = previous_total_score
        self.previous_created_at = previous_created_at
        self.score_delta = score_delta
    }
}

struct WHO5ChatHandoff: Equatable, Hashable, Sendable {
    let assessmentId: String
    let openerMessage: String
}

struct WHO5ListResponse: Codable, Equatable, Sendable {
    let assessments: [WHO5Assessment]
}

struct AITurnRequest: Codable, Equatable, Sendable {
    let session_id: String?
    let turn_id: String?
    let message: String
    let flow: String?
    let ai_nickname: String?
    let who5_assessment_id: String?

    init(
        session_id: String? = nil,
        turn_id: String? = nil,
        message: String,
        flow: String? = nil,
        ai_nickname: String? = nil,
        who5_assessment_id: String? = nil
    ) {
        self.session_id = session_id
        self.turn_id = turn_id
        self.message = message
        self.flow = flow
        self.ai_nickname = ai_nickname
        self.who5_assessment_id = who5_assessment_id
    }
}

struct AITurnResponse: Codable, Equatable, Sendable {
    let session_id: String
    let reply: String
    let level: String
    let flow: String
    let turn: Int
    let max_turns: Int
    let turn_limit_reached: Bool
    let suggest_counselor: Bool
    let create_red_case: Bool
    let hotline: String?
    let blocked_by: String?
}

struct FriendLookupResult: Codable, Equatable, Sendable {
    let friend_code: String
    let display_name: String
    let relation: String
    let friendship_id: String?
}

struct FriendEntry: Codable, Identifiable, Equatable, Sendable {
    let friendship_id: String
    let friend_code: String
    let display_name: String
    let status: String
    let direction: String?
    let last_message_body: String?
    let last_message_at: String?
    let last_message_recalled: Bool?
    let created_at: String
    let updated_at: String

    var id: String { friendship_id }

    init(
        friendship_id: String,
        friend_code: String,
        display_name: String,
        status: String,
        direction: String?,
        last_message_body: String?,
        last_message_at: String?,
        last_message_recalled: Bool? = nil,
        created_at: String,
        updated_at: String
    ) {
        self.friendship_id = friendship_id
        self.friend_code = friend_code
        self.display_name = display_name
        self.status = status
        self.direction = direction
        self.last_message_body = last_message_body
        self.last_message_at = last_message_at
        self.last_message_recalled = last_message_recalled
        self.created_at = created_at
        self.updated_at = updated_at
    }
}

struct FriendsListResponse: Codable, Equatable, Sendable {
    let friends: [FriendEntry]
}

enum FriendReactionPalette {
    static let emojis: [String] = ["👍", "❤️", "😂", "😮", "😢", "🙏"]

    static func sortIndex(for emoji: String) -> Int {
        emojis.firstIndex(of: emoji) ?? emojis.count
    }

    static func accessibilityLabel(for emoji: String) -> String {
        switch emoji {
        case "👍": "Thích"
        case "❤️": "Yêu thích"
        case "😂": "Haha"
        case "😮": "Bất ngờ"
        case "😢": "Buồn"
        case "🙏": "Cảm ơn"
        default: emoji
        }
    }

    static func ordered(_ reactions: [FriendMessageReaction]) -> [FriendMessageReaction] {
        reactions
            .filter { $0.count > 0 }
            .sorted { lhs, rhs in
                if lhs.count != rhs.count {
                    return lhs.count > rhs.count
                }
                let leftIndex = sortIndex(for: lhs.emoji)
                let rightIndex = sortIndex(for: rhs.emoji)
                if leftIndex != rightIndex {
                    return leftIndex < rightIndex
                }
                return lhs.emoji < rhs.emoji
            }
    }

    static func applyingOptimisticToggle(
        emoji: String,
        to current: [FriendMessageReaction]
    ) -> [FriendMessageReaction] {
        var counts: [String: (count: Int, reactedByMe: Bool)] = [:]
        var previousMine: String?
        for item in current where item.count > 0 {
            counts[item.emoji] = (item.count, item.reacted_by_me)
            if item.reacted_by_me {
                previousMine = item.emoji
            }
        }

        if previousMine == emoji {
            if let existing = counts[emoji] {
                let nextCount = existing.count - 1
                if nextCount > 0 {
                    counts[emoji] = (nextCount, false)
                } else {
                    counts.removeValue(forKey: emoji)
                }
            }
        } else {
            if let previousMine, let existingPrevious = counts[previousMine] {
                let nextPreviousCount = existingPrevious.count - 1
                if nextPreviousCount > 0 {
                    counts[previousMine] = (nextPreviousCount, false)
                } else {
                    counts.removeValue(forKey: previousMine)
                }
            }
            if let existingTarget = counts[emoji] {
                counts[emoji] = (existingTarget.count + 1, true)
            } else {
                counts[emoji] = (1, true)
            }
        }

        let mapped = counts.map { key, value in
            FriendMessageReaction(
                emoji: key,
                count: value.count,
                reacted_by_me: value.reactedByMe
            )
        }
        return ordered(mapped)
    }
}

struct FriendMessageReaction: Codable, Equatable, Hashable, Sendable {
    let emoji: String
    let count: Int
    let reacted_by_me: Bool

    init(emoji: String, count: Int, reacted_by_me: Bool = false) {
        self.emoji = emoji
        self.count = count
        self.reacted_by_me = reacted_by_me
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        emoji = try container.decode(String.self, forKey: .emoji)
        count = try container.decode(Int.self, forKey: .count)
        reacted_by_me = try container.decodeIfPresent(Bool.self, forKey: .reacted_by_me) ?? false
    }
}

struct FriendMessageReply: Codable, Equatable, Hashable, Sendable {
    let messageID: String
    let senderName: String
    let body: String
    let recalled: Bool

    enum CodingKeys: String, CodingKey {
        case messageID = "message_id"
        case senderName = "sender_name"
        case body
        case recalled
    }

    init(
        messageID: String,
        senderName: String,
        body: String,
        recalled: Bool = false
    ) {
        self.messageID = messageID
        self.senderName = senderName
        self.body = recalled ? "" : body
        self.recalled = recalled
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        messageID = try container.decode(String.self, forKey: .messageID)
        senderName = try container.decodeIfPresent(String.self, forKey: .senderName) ?? ""
        let decodedBody = try container.decodeIfPresent(String.self, forKey: .body) ?? ""
        let decodedRecalled = try container.decodeIfPresent(Bool.self, forKey: .recalled) ?? false
        recalled = decodedRecalled
        body = decodedRecalled ? "" : decodedBody
    }
}

struct FriendMessage: Codable, Identifiable, Equatable, Sendable {
    static let recallWindowSeconds: TimeInterval = 15 * 60
    static let recalledPlaceholder = "Tin nhắn đã được thu hồi"

    let id: String
    let friendship_id: String
    let is_mine: Bool
    let sender_name: String
    let body: String
    let created_at: String
    let recalled: Bool
    let recalled_at: String?
    var reactions: [FriendMessageReaction]
    var replyTo: FriendMessageReply?

    enum CodingKeys: String, CodingKey {
        case id
        case friendship_id
        case is_mine
        case sender_name
        case body
        case created_at
        case recalled
        case recalled_at
        case reactions
        case replyTo = "reply_to"
    }

    init(
        id: String,
        friendship_id: String,
        is_mine: Bool,
        sender_name: String,
        body: String,
        created_at: String,
        recalled: Bool = false,
        recalled_at: String? = nil,
        reactions: [FriendMessageReaction] = [],
        replyTo: FriendMessageReply? = nil
    ) {
        let isRecalled = recalled || (recalled_at?.isEmpty == false)
        self.id = id
        self.friendship_id = friendship_id
        self.is_mine = is_mine
        self.sender_name = sender_name
        self.body = isRecalled ? "" : body
        self.created_at = created_at
        self.recalled = isRecalled
        self.recalled_at = recalled_at
        self.reactions = isRecalled ? [] : reactions
        self.replyTo = isRecalled ? nil : replyTo
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        friendship_id = try container.decode(String.self, forKey: .friendship_id)
        is_mine = try container.decode(Bool.self, forKey: .is_mine)
        sender_name = try container.decode(String.self, forKey: .sender_name)
        let decodedBody = try container.decode(String.self, forKey: .body)
        created_at = try container.decode(String.self, forKey: .created_at)
        let decodedRecalled = try container.decodeIfPresent(Bool.self, forKey: .recalled) ?? false
        let decodedRecalledAt = try container.decodeIfPresent(String.self, forKey: .recalled_at)
        let isRecalled = decodedRecalled || (decodedRecalledAt?.isEmpty == false)
        recalled = isRecalled
        recalled_at = decodedRecalledAt
        body = isRecalled ? "" : decodedBody
        reactions = isRecalled
            ? []
            : (try container.decodeIfPresent([FriendMessageReaction].self, forKey: .reactions) ?? [])
        replyTo = isRecalled
            ? nil
            : (try container.decodeIfPresent(FriendMessageReply.self, forKey: .replyTo))
    }

    func isWithinRecallWindow(relativeTo now: Date = Date()) -> Bool {
        guard is_mine, !recalled, let createdDate = CaseTextFormat.parseTimestamp(created_at) else {
            return false
        }
        return now.timeIntervalSince(createdDate) <= Self.recallWindowSeconds
    }
}

struct FriendMessageReactionResult: Codable, Equatable, Sendable {
    let friendship_id: String
    let message_id: String
    let my_reaction: String?
    let reactions: [FriendMessageReaction]

    init(
        friendship_id: String,
        message_id: String,
        my_reaction: String?,
        reactions: [FriendMessageReaction]
    ) {
        self.friendship_id = friendship_id
        self.message_id = message_id
        self.my_reaction = my_reaction
        self.reactions = reactions
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        friendship_id = try container.decode(String.self, forKey: .friendship_id)
        message_id = try container.decode(String.self, forKey: .message_id)
        my_reaction = try container.decodeIfPresent(String.self, forKey: .my_reaction)
        reactions = try container.decodeIfPresent([FriendMessageReaction].self, forKey: .reactions) ?? []
    }
}

struct FriendMessagesResponse: Codable, Equatable, Sendable {
    let friendship: FriendEntry
    let messages: [FriendMessage]
    let has_more: Bool?

    init(friendship: FriendEntry, messages: [FriendMessage], has_more: Bool? = nil) {
        self.friendship = friendship
        self.messages = messages
        self.has_more = has_more
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        friendship = try container.decode(FriendEntry.self, forKey: .friendship)
        messages = try container.decode([FriendMessage].self, forKey: .messages)
        has_more = try container.decodeIfPresent(Bool.self, forKey: .has_more)
    }
}

struct FriendSSEEvent: Codable, Equatable, Sendable {
    let type: String
    let friendship_id: String?
    let action: String?
    let message: FriendMessage?
    let message_id: String?
    let reactions: [FriendMessageReaction]?
    let is_latest_message: Bool?
    let recalled_at: String?
    let is_typing: Bool?
    let expires_in_ms: Int?
    let friendship: FriendEntry?
    let created_at: String?

    init(
        type: String,
        friendship_id: String? = nil,
        action: String? = nil,
        message: FriendMessage? = nil,
        message_id: String? = nil,
        reactions: [FriendMessageReaction]? = nil,
        is_latest_message: Bool? = nil,
        recalled_at: String? = nil,
        is_typing: Bool? = nil,
        expires_in_ms: Int? = nil,
        friendship: FriendEntry? = nil,
        created_at: String? = nil
    ) {
        self.type = type
        self.friendship_id = friendship_id
        self.action = action
        self.message = message
        self.message_id = message_id
        self.reactions = reactions
        self.is_latest_message = is_latest_message
        self.recalled_at = recalled_at
        self.is_typing = is_typing
        self.expires_in_ms = expires_in_ms
        self.friendship = friendship
        self.created_at = created_at
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        type = try container.decodeIfPresent(String.self, forKey: .type) ?? ""
        friendship_id = try container.decodeIfPresent(String.self, forKey: .friendship_id)
        action = try container.decodeIfPresent(String.self, forKey: .action)
        message = try container.decodeIfPresent(FriendMessage.self, forKey: .message)
        message_id = try container.decodeIfPresent(String.self, forKey: .message_id)
        reactions = try container.decodeIfPresent([FriendMessageReaction].self, forKey: .reactions)
        is_latest_message = try container.decodeIfPresent(Bool.self, forKey: .is_latest_message)
        recalled_at = try container.decodeIfPresent(String.self, forKey: .recalled_at)
        is_typing = try container.decodeIfPresent(Bool.self, forKey: .is_typing)
        expires_in_ms = try container.decodeIfPresent(Int.self, forKey: .expires_in_ms)
        friendship = try container.decodeIfPresent(FriendEntry.self, forKey: .friendship)
        created_at = try container.decodeIfPresent(String.self, forKey: .created_at)
    }
}

struct CaseSSEEvent: Codable, Equatable, Sendable {
    let type: String
    let case_id: String?
    let case_code: String?
    let school_id: String?
    let lane: String?
    let sender_role: String?
    let created_at: String?

    init(
        type: String,
        case_id: String? = nil,
        case_code: String? = nil,
        school_id: String? = nil,
        lane: String? = nil,
        sender_role: String? = nil,
        created_at: String? = nil
    ) {
        self.type = type
        self.case_id = case_id
        self.case_code = case_code
        self.school_id = school_id
        self.lane = lane
        self.sender_role = sender_role
        self.created_at = created_at
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        type = try container.decodeIfPresent(String.self, forKey: .type) ?? ""
        case_id = try container.decodeIfPresent(String.self, forKey: .case_id)
        case_code = try container.decodeIfPresent(String.self, forKey: .case_code)
        school_id = try container.decodeIfPresent(String.self, forKey: .school_id)
        lane = try container.decodeIfPresent(String.self, forKey: .lane)
        sender_role = try container.decodeIfPresent(String.self, forKey: .sender_role)
        created_at = try container.decodeIfPresent(String.self, forKey: .created_at)
    }
}

enum DeviceCapabilities {
    static var isDesktop: Bool {
        #if targetEnvironment(macCatalyst)
        return true
        #else
        return ProcessInfo.processInfo.isiOSAppOnMac
        #endif
    }

    static var supportsQRScanning: Bool {
        !isDesktop
    }
}

enum FriendCodeParser {
    static let qrSchemePrefix = "keben://friend/"

    static func encodeQRPayload(_ code: String) -> String {
        let normalized = code.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        return "\(qrSchemePrefix)\(normalized)"
    }

    private static func isASCIIUppercaseAlphanumeric(_ scalar: UnicodeScalar) -> Bool {
        (scalar.value >= 65 && scalar.value <= 90) || (scalar.value >= 48 && scalar.value <= 57)
    }

    private static func isAllowedBodyScalar(_ scalar: UnicodeScalar) -> Bool {
        isASCIIUppercaseAlphanumeric(scalar) || scalar.value == 45 || scalar.value == 95
    }

    static func parse(_ raw: String) -> String? {
        var candidate = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !candidate.isEmpty else { return nil }
        if let prefixRange = candidate.range(of: qrSchemePrefix, options: [.anchored, .caseInsensitive]) {
            candidate = String(candidate[prefixRange.upperBound...])
        }
        candidate = candidate.trimmingCharacters(in: .whitespacesAndNewlines)
        while candidate.hasSuffix("/") {
            candidate.removeLast()
        }
        candidate = candidate.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        let scalars = candidate.unicodeScalars
        guard scalars.count >= 2,
              scalars.count <= 32,
              let first = scalars.first,
              isASCIIUppercaseAlphanumeric(first),
              scalars.dropFirst().allSatisfy(isAllowedBodyScalar) else {
            return nil
        }
        return candidate
    }

    static func parseQRPayload(_ raw: String) -> String? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        if trimmed.range(of: qrSchemePrefix, options: [.anchored, .caseInsensitive]) != nil {
            return parse(trimmed)
        }
        let upper = trimmed.uppercased()
        guard upper.hasPrefix("FR-") else { return nil }
        let suffix = upper.dropFirst(3).unicodeScalars
        guard suffix.count >= 4,
              suffix.count <= 29,
              suffix.allSatisfy(isASCIIUppercaseAlphanumeric) else {
            return nil
        }
        return upper
    }
}

enum KeychainLoadResult: Equatable, Sendable {
    case loaded(AuthSession)
    case interactionNotAllowed
    case notFound
}

enum SharedStore {
    static let installInitializedKey = "keben.install.initialized.v1"
    static let keychainService = "com.keben.session"
    private static let appGroup = "group.keben.shared"
    private static let sessionKey = "keben.session.v2"
    private static let keychainAccount = "current"

    private enum KeychainReadOutcome {
        case success(Data)
        case interactionNotAllowed
        case notFound
    }

    private nonisolated(unsafe) static let legacyDefaults: UserDefaults = {
        if FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup) != nil,
           let shared = UserDefaults(suiteName: appGroup) {
            return shared
        }
        return .standard
    }()

    @discardableResult
    static func clearKeychainOnFreshInstallIfNeeded(
        isProtectedDataAvailable: Bool,
        defaults: UserDefaults = .standard,
        legacySessionDefaults: UserDefaults? = nil,
        hasExistingInstallArtifacts: (() -> Bool)? = nil,
        deleteService: (String) -> Bool = deleteAllKeychainItems(forService:)
    ) -> Bool {
        if defaults.bool(forKey: installInitializedKey) {
            return false
        }
        guard isProtectedDataAvailable else {
            return false
        }
        let resolvedLegacyDefaults = legacySessionDefaults ?? legacyDefaults
        let hasLegacySession = defaults.object(forKey: sessionKey) != nil
            || resolvedLegacyDefaults.object(forKey: sessionKey) != nil
        let hasExistingDefaultsKey = hasExistingKebenDefaultsKey(in: defaults)
            || (resolvedLegacyDefaults !== defaults && hasExistingKebenDefaultsKey(in: resolvedLegacyDefaults))
        let hasSandboxArtifacts = (hasExistingInstallArtifacts ?? { hasExistingSandboxInstallArtifacts() })()
        if hasLegacySession || hasExistingDefaultsKey || hasSandboxArtifacts {
            defaults.set(true, forKey: installInitializedKey)
            return false
        }
        let clearedSession = deleteService(keychainService)
        let clearedVault = deleteService(EvidenceVaultStore.keychainService)
        if clearedSession && clearedVault {
            defaults.set(true, forKey: installInitializedKey)
            return true
        }
        return false
    }

    static func hasExistingSandboxInstallArtifacts(
        in appSupportURL: URL? = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
    ) -> Bool {
        guard let appSupportURL else {
            return false
        }
        let fileManager = FileManager.default
        let artifactDirectoryNames = ["KeBenVault", "KeBenNotifications"]
        return artifactDirectoryNames.contains { directoryName in
            let candidateURL = appSupportURL.appendingPathComponent(directoryName, isDirectory: true)
            return fileManager.fileExists(atPath: candidateURL.path)
        }
    }

    private static func hasExistingKebenDefaultsKey(in defaults: UserDefaults) -> Bool {
        defaults.dictionaryRepresentation().keys.contains { key in
            key.hasPrefix("keben.") && key != installInitializedKey
        }
    }

    private static let ioQueue = DispatchQueue(label: "keben.sharedstore.keychain", qos: .userInitiated)

    static func loadWithStatus() -> KeychainLoadResult {
        ioQueue.sync {
            loadWithStatusLocked()
        }
    }

    private static func loadWithStatusLocked() -> KeychainLoadResult {
        switch readKeychainDataWithStatus() {
        case .success(let data):
            if let session = try? SharedJSONCodec.persistence.decode(AuthSession.self, from: data) {
                return .loaded(session)
            }
        case .interactionNotAllowed:
            return .interactionNotAllowed
        case .notFound:
            break
        }

        if let legacyData = legacyDefaults.data(forKey: sessionKey),
           let migrated = try? SharedJSONCodec.persistence.decode(AuthSession.self, from: legacyData) {
            saveLocked(migrated)
            return .loaded(migrated)
        }
        return .notFound
    }

    static func load() -> AuthSession? {
        if case .loaded(let session) = loadWithStatus() {
            return session
        }
        return nil
    }

    static func save(_ auth: AuthSession) {
        ioQueue.sync {
            saveLocked(auth)
        }
    }

    static func saveAsync(_ auth: AuthSession) {
        ioQueue.async {
            saveLocked(auth)
        }
    }

    private static func saveLocked(_ auth: AuthSession) {
        guard let data = try? SharedJSONCodec.persistence.encode(auth) else { return }
        if writeKeychainData(data) {
            legacyDefaults.removeObject(forKey: sessionKey)
        }
    }

    static func clear() {
        ioQueue.sync {
            clearLocked()
        }
    }

    static func clearAsync() {
        ioQueue.async {
            clearLocked()
        }
    }

    private static func clearLocked() {
        deleteKeychainData()
        legacyDefaults.removeObject(forKey: sessionKey)
    }

    private static func readKeychainDataWithStatus() -> KeychainReadOutcome {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: keychainService,
            kSecAttrAccount as String: keychainAccount,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecSuccess, let data = result as? Data {
            return .success(data)
        }
        if status == errSecInteractionNotAllowed {
            return .interactionNotAllowed
        }
        return .notFound
    }

    @discardableResult
    private static func writeKeychainData(_ data: Data) -> Bool {
        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: keychainService,
            kSecAttrAccount as String: keychainAccount,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]
        let attributes: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        ]
        let updateStatus = SecItemUpdate(baseQuery as CFDictionary, attributes as CFDictionary)
        if updateStatus == errSecSuccess {
            return true
        }
        if updateStatus == errSecItemNotFound {
            var addQuery = baseQuery
            addQuery[kSecValueData as String] = data
            addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
            return SecItemAdd(addQuery as CFDictionary, nil) == errSecSuccess
        }
        return false
    }

    private static func deleteKeychainData() {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: keychainService,
            kSecAttrAccount as String: keychainAccount,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]
        SecItemDelete(query as CFDictionary)
    }

    private static func deleteAllKeychainItems(forService service: String) -> Bool {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]
        let status = SecItemDelete(query as CFDictionary)
        return status == errSecSuccess || status == errSecItemNotFound
    }
}

@MainActor
enum PrivateClipboard {
    static let defaultExpirationSeconds: TimeInterval = 120

    static func copy(_ text: String, expiresAfter seconds: TimeInterval = defaultExpirationSeconds) {
        let expiration = Date().addingTimeInterval(max(1, seconds))
        UIPasteboard.general.setItems(
            [[UTType.plainText.identifier: text]],
            options: [
                .localOnly: true,
                .expirationDate: expiration
            ]
        )
    }
}
