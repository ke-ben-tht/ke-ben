import AVFoundation
import BackgroundTasks
import CryptoKit
import Foundation
import Observation
import os
import UIKit
import UserNotifications

enum MessageThreadKey: Hashable, Codable, Sendable {
    case friend(String)
    case caseThread(String)

    var kindRawValue: String {
        switch self {
        case .friend: "friend"
        case .caseThread: "case"
        }
    }

    var targetID: String {
        switch self {
        case .friend(let id), .caseThread(let id): id
        }
    }

    var notificationIdentifier: String {
        switch self {
        case .friend(let id): "\(MessageNotificationCenter.messageNotificationPrefix)friend.\(id)"
        case .caseThread(let id): "\(MessageNotificationCenter.messageNotificationPrefix)case.\(id)"
        }
    }

    var replyLockedNotificationIdentifier: String {
        "\(notificationIdentifier).reply_locked"
    }

    var replyErrorNotificationIdentifier: String {
        "\(notificationIdentifier).reply_err"
    }

    var allNotificationIdentifiers: [String] {
        switch self {
        case .friend:
            [
                notificationIdentifier,
                replyLockedNotificationIdentifier,
                replyErrorNotificationIdentifier
            ]
        case .caseThread:
            [notificationIdentifier]
        }
    }
}

struct MessageNotificationRoute: Equatable, Sendable {
    static let kindKey = "keben_notif_kind"
    static let targetIDKey = "keben_notif_target_id"
    static let userIDKey = "keben_notif_user_id"
    static let serverTimestampKey = "keben_notif_server_ts"
    static let messageIDKey = "keben_notif_msg_id"

    let userID: String
    let thread: MessageThreadKey

    init(userID: String, thread: MessageThreadKey) {
        self.userID = userID
        self.thread = thread
    }

    init?(userInfo: [AnyHashable: Any]) {
        guard let kind = userInfo[Self.kindKey] as? String,
              let rawTargetID = userInfo[Self.targetIDKey] as? String,
              let rawUserID = userInfo[Self.userIDKey] as? String else {
            return nil
        }
        let targetID = rawTargetID.trimmingCharacters(in: .whitespacesAndNewlines)
        let userID = rawUserID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !targetID.isEmpty, !userID.isEmpty else {
            return nil
        }
        switch kind {
        case "friend":
            self.thread = .friend(targetID)
        case "case":
            self.thread = .caseThread(targetID)
        default:
            return nil
        }
        self.userID = userID
    }

    var userInfo: [String: String] {
        [
            Self.kindKey: thread.kindRawValue,
            Self.targetIDKey: thread.targetID,
            Self.userIDKey: userID
        ]
    }
}

struct MessageNotificationPayload: Equatable, Sendable {
    let identifier: String
    let threadIdentifier: String
    let categoryIdentifier: String
    let title: String
    let body: String
    let userInfo: [String: String]

    static func make(
        for route: MessageNotificationRoute,
        senderName: String? = nil,
        messageBody: String? = nil,
        isRecalled: Bool = false,
        isDiscreet: Bool = false,
        serverTimestamp: String? = nil,
        messageID: String? = nil
    ) -> MessageNotificationPayload {
        let identifier = route.thread.notificationIdentifier
        let categoryIdentifier: String
        let title: String
        let body: String
        switch route.thread {
        case .friend:
            let cleanSender = senderName?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let cleanBody = messageBody?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            categoryIdentifier = isDiscreet
                ? MessageNotificationCenter.discreetMessageCategoryIdentifier
                : MessageNotificationCenter.messageCategoryIdentifier
            if isDiscreet || (cleanSender.isEmpty && cleanBody.isEmpty) {
                title = ""
                body = "Bạn có tin nhắn mới."
            } else {
                title = cleanSender.isEmpty ? "Bạn bè" : cleanSender
                if isRecalled {
                    body = "Đã thu hồi một tin nhắn."
                } else if cleanBody.isEmpty {
                    body = "Đã gửi một tin nhắn mới."
                } else {
                    body = String(cleanBody.prefix(140))
                }
            }
        case .caseThread:
            categoryIdentifier = isDiscreet
                ? MessageNotificationCenter.discreetMessageCategoryIdentifier
                : MessageNotificationCenter.caseCategoryIdentifier
            title = ""
            body = "Bạn có phản hồi mới."
        }
        var info = route.userInfo
        if let cleanTimestamp = serverTimestamp?.trimmingCharacters(in: .whitespacesAndNewlines),
           !cleanTimestamp.isEmpty {
            info[MessageNotificationRoute.serverTimestampKey] = cleanTimestamp
        }
        if let cleanMessageID = messageID?.trimmingCharacters(in: .whitespacesAndNewlines),
           !cleanMessageID.isEmpty {
            info[MessageNotificationRoute.messageIDKey] = cleanMessageID
        }
        return MessageNotificationPayload(
            identifier: identifier,
            threadIdentifier: identifier,
            categoryIdentifier: categoryIdentifier,
            title: title,
            body: body,
            userInfo: info
        )
    }
}

struct InAppMessageBanner: Equatable, Identifiable, Sendable {
    let id: UUID
    let route: MessageNotificationRoute
    let title: String
    let body: String
    let avatarInitial: String
    let isFriend: Bool
    let createdAt: Date
    let messageID: String?

    init(
        id: UUID,
        route: MessageNotificationRoute,
        title: String,
        body: String,
        avatarInitial: String,
        isFriend: Bool,
        createdAt: Date,
        messageID: String? = nil
    ) {
        self.id = id
        self.route = route
        self.title = title
        self.body = body
        self.avatarInitial = avatarInitial
        self.isFriend = isFriend
        self.createdAt = createdAt
        self.messageID = messageID
    }
}

struct MessageNotificationSnapshot: Codable, Equatable, Sendable {
    var hasFriendsBaseline = false
    var hasCasesBaseline = false
    var friendLastMessageAt: [String: String] = [:]
    var lastNotifiedFriendMessageID: [String: String] = [:]
    var unreadFriendIDs: Set<String> = []
    var caseUpdatedAt: [String: String] = [:]
    var lastSeenCaseMessageID: [String: String] = [:]
    var lastNotifiedCaseMessageID: [String: String] = [:]
    var unreadCaseIDs: Set<String> = []
}

struct MessageNotificationTracker: Equatable, Sendable {
    private(set) var snapshot: MessageNotificationSnapshot

    init(snapshot: MessageNotificationSnapshot = MessageNotificationSnapshot()) {
        self.snapshot = snapshot
    }

    var unreadFriendIDs: Set<String> { snapshot.unreadFriendIDs }
    var unreadCaseIDs: Set<String> { snapshot.unreadCaseIDs }

    static func isNewerTimestamp(_ candidate: String?, than baseline: String?) -> Bool {
        let trimmedCandidate = candidate?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !trimmedCandidate.isEmpty else { return false }
        let trimmedBaseline = baseline?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !trimmedBaseline.isEmpty else { return true }
        if trimmedCandidate == trimmedBaseline {
            return false
        }
        if let candidateDate = CaseTextFormat.parseTimestamp(trimmedCandidate),
           let baselineDate = CaseTextFormat.parseTimestamp(trimmedBaseline) {
            return candidateDate > baselineDate
        }
        return trimmedCandidate > trimmedBaseline
    }

    private static func timestampSortDate(_ raw: String?) -> Date {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines),
              !trimmed.isEmpty,
              let parsed = CaseTextFormat.parseTimestamp(trimmed) else {
            return .distantPast
        }
        return parsed
    }

    mutating func reconcileFriends(
        _ friends: [FriendEntry],
        activeThread: MessageThreadKey?
    ) -> (changedFriendIDs: [String], prunedFriendIDs: [String]) {
        let outcome = reconcileFriendsWithChanges(friends, activeThread: activeThread)
        return (outcome.changedFriendIDs, outcome.prunedFriendIDs)
    }

    mutating func reconcileFriendsWithChanges(
        _ friends: [FriendEntry],
        activeThread: MessageThreadKey?
    ) -> (changedFriendIDs: [String], prunedFriendIDs: [String], snapshotChanged: Bool) {
        let accepted = friends.filter { $0.status == "accepted" }
        let activeIDs = Set(accepted.map(\.friendship_id))
        let trackedIDs = Set(snapshot.friendLastMessageAt.keys)
            .union(snapshot.lastNotifiedFriendMessageID.keys)
            .union(snapshot.unreadFriendIDs)
        let pruned = trackedIDs.subtracting(activeIDs)
        var snapshotChanged = !pruned.isEmpty
        for removedID in pruned {
            snapshot.friendLastMessageAt.removeValue(forKey: removedID)
            snapshot.lastNotifiedFriendMessageID.removeValue(forKey: removedID)
            snapshot.unreadFriendIDs.remove(removedID)
        }

        if !snapshot.hasFriendsBaseline {
            for entry in accepted {
                if let lastAt = nonEmpty(entry.last_message_at) {
                    snapshot.friendLastMessageAt[entry.friendship_id] = lastAt
                }
            }
            snapshot.hasFriendsBaseline = true
            return ([], Array(pruned), true)
        }

        var changedEntries: [(id: String, timestamp: String, parsedDate: Date)] = []
        for entry in accepted {
            let id = entry.friendship_id
            guard let lastAt = nonEmpty(entry.last_message_at) else { continue }
            guard Self.isNewerTimestamp(lastAt, than: snapshot.friendLastMessageAt[id]) else {
                continue
            }
            if activeThread == .friend(id) {
                snapshot.friendLastMessageAt[id] = lastAt
                snapshot.unreadFriendIDs.remove(id)
                snapshotChanged = true
                continue
            }
            changedEntries.append((id: id, timestamp: lastAt, parsedDate: Self.timestampSortDate(lastAt)))
        }
        changedEntries.sort { lhs, rhs in
            if lhs.parsedDate != rhs.parsedDate {
                return lhs.parsedDate > rhs.parsedDate
            }
            if lhs.timestamp != rhs.timestamp {
                return lhs.timestamp > rhs.timestamp
            }
            return lhs.id < rhs.id
        }
        return (changedEntries.map(\.id), Array(pruned), snapshotChanged)
    }

    mutating func applyLatestFriendMessage(
        _ message: FriendMessage?,
        for friendshipID: String,
        lastMessageAt: String?,
        activeThread: MessageThreadKey?
    ) -> Bool {
        applyLatestFriendMessageWithChanges(
            message,
            for: friendshipID,
            lastMessageAt: lastMessageAt,
            activeThread: activeThread
        ).shouldNotify
    }

    mutating func applyLatestFriendMessageWithChanges(
        _ message: FriendMessage?,
        for friendshipID: String,
        lastMessageAt: String?,
        activeThread: MessageThreadKey?
    ) -> (shouldNotify: Bool, unreadChanged: Bool, snapshotChanged: Bool) {
        var snapshotChanged = false
        if let watermark = nonEmpty(lastMessageAt) ?? nonEmpty(message?.created_at),
           Self.isNewerTimestamp(watermark, than: snapshot.friendLastMessageAt[friendshipID]) {
            snapshot.friendLastMessageAt[friendshipID] = watermark
            snapshotChanged = true
        }
        guard let message else {
            return (false, false, snapshotChanged)
        }
        if message.is_mine || message.recalled || activeThread == .friend(friendshipID) {
            if snapshot.lastNotifiedFriendMessageID[friendshipID] != message.id {
                snapshot.lastNotifiedFriendMessageID[friendshipID] = message.id
                snapshotChanged = true
            }
            let unreadChanged = snapshot.unreadFriendIDs.remove(friendshipID) != nil
            if unreadChanged {
                snapshotChanged = true
            }
            return (false, unreadChanged, snapshotChanged)
        }
        if snapshot.lastNotifiedFriendMessageID[friendshipID] == message.id {
            return (false, false, snapshotChanged)
        }
        snapshot.lastNotifiedFriendMessageID[friendshipID] = message.id
        let unreadChanged = snapshot.unreadFriendIDs.insert(friendshipID).inserted
        return (true, unreadChanged, true)
    }

    mutating func removeFriendship(friendshipID: String) -> Bool {
        let removedWatermark = snapshot.friendLastMessageAt.removeValue(forKey: friendshipID) != nil
        let removedNotified = snapshot.lastNotifiedFriendMessageID.removeValue(forKey: friendshipID) != nil
        let removedUnread = snapshot.unreadFriendIDs.remove(friendshipID) != nil
        return removedWatermark || removedNotified || removedUnread
    }

    mutating func applyFriendMessageRecalled(
        friendshipID: String,
        messageID: String?,
        isLatestMessage: Bool
    ) -> (matchesNotifiedOrLatest: Bool, unreadChanged: Bool, snapshotChanged: Bool) {
        let cleanMessageID = nonEmpty(messageID)
        let matchesNotified = cleanMessageID != nil
            && snapshot.lastNotifiedFriendMessageID[friendshipID] == cleanMessageID
        let matchesNotifiedOrLatest = isLatestMessage || matchesNotified
        guard matchesNotifiedOrLatest else {
            return (false, false, false)
        }
        var snapshotChanged = false
        if isLatestMessage, let cleanMessageID,
           snapshot.lastNotifiedFriendMessageID[friendshipID] != cleanMessageID {
            snapshot.lastNotifiedFriendMessageID[friendshipID] = cleanMessageID
            snapshotChanged = true
        }
        let unreadChanged = snapshot.unreadFriendIDs.remove(friendshipID) != nil
        if unreadChanged {
            snapshotChanged = true
        }
        return (true, unreadChanged, snapshotChanged)
    }

    @discardableResult
    mutating func markFriendSeen(
        friendshipID: String,
        lastMessageAt: String?,
        latestMessageID: String?
    ) -> Bool {
        markFriendSeenWithChanges(
            friendshipID: friendshipID,
            lastMessageAt: lastMessageAt,
            latestMessageID: latestMessageID
        ).unreadChanged
    }

    mutating func markFriendSeenWithChanges(
        friendshipID: String,
        lastMessageAt: String?,
        latestMessageID: String?
    ) -> (unreadChanged: Bool, snapshotChanged: Bool) {
        var snapshotChanged = false
        if let watermark = nonEmpty(lastMessageAt),
           Self.isNewerTimestamp(watermark, than: snapshot.friendLastMessageAt[friendshipID]) {
            snapshot.friendLastMessageAt[friendshipID] = watermark
            snapshotChanged = true
        }
        if let messageID = nonEmpty(latestMessageID),
           snapshot.lastNotifiedFriendMessageID[friendshipID] != messageID {
            snapshot.lastNotifiedFriendMessageID[friendshipID] = messageID
            snapshotChanged = true
        }
        let unreadChanged = snapshot.unreadFriendIDs.remove(friendshipID) != nil
        if unreadChanged {
            snapshotChanged = true
        }
        return (unreadChanged, snapshotChanged)
    }

    mutating func reconcileCases(
        _ cases: [CaseItem],
        activeThread: MessageThreadKey?
    ) -> (changedCaseIDs: [String], prunedCaseIDs: [String]) {
        let outcome = reconcileCasesWithChanges(cases, activeThread: activeThread)
        return (outcome.changedCaseIDs, outcome.prunedCaseIDs)
    }

    mutating func reconcileCasesWithChanges(
        _ cases: [CaseItem],
        activeThread: MessageThreadKey?
    ) -> (changedCaseIDs: [String], prunedCaseIDs: [String], snapshotChanged: Bool) {
        let activeIDs = Set(cases.map(\.id))
        let trackedIDs = Set(snapshot.caseUpdatedAt.keys)
            .union(snapshot.lastSeenCaseMessageID.keys)
            .union(snapshot.lastNotifiedCaseMessageID.keys)
            .union(snapshot.unreadCaseIDs)
        let pruned = trackedIDs.subtracting(activeIDs)
        var snapshotChanged = !pruned.isEmpty
        for removedID in pruned {
            snapshot.caseUpdatedAt.removeValue(forKey: removedID)
            snapshot.lastSeenCaseMessageID.removeValue(forKey: removedID)
            snapshot.lastNotifiedCaseMessageID.removeValue(forKey: removedID)
            snapshot.unreadCaseIDs.remove(removedID)
        }

        if !snapshot.hasCasesBaseline {
            for item in cases {
                if let updatedAt = nonEmpty(item.updated_at) {
                    snapshot.caseUpdatedAt[item.id] = updatedAt
                }
            }
            snapshot.hasCasesBaseline = true
            return ([], Array(pruned), true)
        }

        var changedEntries: [(id: String, timestamp: String, parsedDate: Date)] = []
        for item in cases {
            guard let updatedAt = nonEmpty(item.updated_at) else { continue }
            guard Self.isNewerTimestamp(updatedAt, than: snapshot.caseUpdatedAt[item.id]) else {
                continue
            }
            if activeThread == .caseThread(item.id) {
                snapshot.caseUpdatedAt[item.id] = updatedAt
                snapshot.unreadCaseIDs.remove(item.id)
                snapshotChanged = true
                continue
            }
            changedEntries.append((id: item.id, timestamp: updatedAt, parsedDate: Self.timestampSortDate(updatedAt)))
        }
        changedEntries.sort { lhs, rhs in
            if lhs.parsedDate != rhs.parsedDate {
                return lhs.parsedDate > rhs.parsedDate
            }
            if lhs.timestamp != rhs.timestamp {
                return lhs.timestamp > rhs.timestamp
            }
            return lhs.id < rhs.id
        }
        return (changedEntries.map(\.id), Array(pruned), snapshotChanged)
    }

    @discardableResult
    mutating func removeCase(caseID: String) -> Bool {
        let removedUpdatedAt = snapshot.caseUpdatedAt.removeValue(forKey: caseID) != nil
        let removedLastSeen = snapshot.lastSeenCaseMessageID.removeValue(forKey: caseID) != nil
        let removedLastNotified = snapshot.lastNotifiedCaseMessageID.removeValue(forKey: caseID) != nil
        let removedUnread = snapshot.unreadCaseIDs.remove(caseID) != nil
        return removedUpdatedAt || removedLastSeen || removedLastNotified || removedUnread
    }

    mutating func applyCaseDetail(
        _ detail: CaseDetail,
        activeThread: MessageThreadKey?
    ) -> Bool {
        applyCaseDetailWithChanges(detail, activeThread: activeThread).shouldNotify
    }

    mutating func applyCaseDetailWithChanges(
        _ detail: CaseDetail,
        activeThread: MessageThreadKey?
    ) -> (shouldNotify: Bool, unreadChanged: Bool, snapshotChanged: Bool) {
        let caseID = detail.caseItem.id
        let previousWatermark = snapshot.caseUpdatedAt[caseID]
        var snapshotChanged = false
        if let updatedAt = nonEmpty(detail.caseItem.updated_at),
           Self.isNewerTimestamp(updatedAt, than: previousWatermark) {
            snapshot.caseUpdatedAt[caseID] = updatedAt
            snapshotChanged = true
        }

        let latestIncoming = detail.messages.last(where: { $0.sender_role != "student" })
        if detail.messages.last?.sender_role == "student" {
            if let incomingID = latestIncoming?.id {
                if snapshot.lastSeenCaseMessageID[caseID] != incomingID {
                    snapshot.lastSeenCaseMessageID[caseID] = incomingID
                    snapshotChanged = true
                }
                if snapshot.lastNotifiedCaseMessageID[caseID] != incomingID {
                    snapshot.lastNotifiedCaseMessageID[caseID] = incomingID
                    snapshotChanged = true
                }
            }
            let unreadChanged = snapshot.unreadCaseIDs.remove(caseID) != nil
            if unreadChanged {
                snapshotChanged = true
            }
            return (false, unreadChanged, snapshotChanged)
        }
        guard let latestIncoming else {
            return (false, false, snapshotChanged)
        }
        if let previousWatermark,
           !Self.isNewerTimestamp(latestIncoming.created_at, than: previousWatermark) {
            if snapshot.lastSeenCaseMessageID[caseID] != latestIncoming.id {
                snapshot.lastSeenCaseMessageID[caseID] = latestIncoming.id
                snapshotChanged = true
            }
            if snapshot.lastNotifiedCaseMessageID[caseID] != latestIncoming.id {
                snapshot.lastNotifiedCaseMessageID[caseID] = latestIncoming.id
                snapshotChanged = true
            }
            return (false, false, snapshotChanged)
        }
        if activeThread == .caseThread(caseID) {
            if snapshot.lastSeenCaseMessageID[caseID] != latestIncoming.id {
                snapshot.lastSeenCaseMessageID[caseID] = latestIncoming.id
                snapshotChanged = true
            }
            if snapshot.lastNotifiedCaseMessageID[caseID] != latestIncoming.id {
                snapshot.lastNotifiedCaseMessageID[caseID] = latestIncoming.id
                snapshotChanged = true
            }
            let unreadChanged = snapshot.unreadCaseIDs.remove(caseID) != nil
            if unreadChanged {
                snapshotChanged = true
            }
            return (false, unreadChanged, snapshotChanged)
        }
        if snapshot.lastSeenCaseMessageID[caseID] == latestIncoming.id
            || snapshot.lastNotifiedCaseMessageID[caseID] == latestIncoming.id {
            return (false, false, snapshotChanged)
        }
        snapshot.lastNotifiedCaseMessageID[caseID] = latestIncoming.id
        let unreadChanged = snapshot.unreadCaseIDs.insert(caseID).inserted
        return (true, unreadChanged, true)
    }

    @discardableResult
    mutating func markCaseSeen(
        caseID: String,
        updatedAt: String?,
        latestIncomingMessageID: String?
    ) -> Bool {
        markCaseSeenWithChanges(
            caseID: caseID,
            updatedAt: updatedAt,
            latestIncomingMessageID: latestIncomingMessageID
        ).unreadChanged
    }

    mutating func markCaseSeenWithChanges(
        caseID: String,
        updatedAt: String?,
        latestIncomingMessageID: String?
    ) -> (unreadChanged: Bool, snapshotChanged: Bool) {
        var snapshotChanged = false
        if let watermark = nonEmpty(updatedAt),
           Self.isNewerTimestamp(watermark, than: snapshot.caseUpdatedAt[caseID]) {
            snapshot.caseUpdatedAt[caseID] = watermark
            snapshotChanged = true
        }
        if let messageID = nonEmpty(latestIncomingMessageID) {
            if snapshot.lastSeenCaseMessageID[caseID] != messageID {
                snapshot.lastSeenCaseMessageID[caseID] = messageID
                snapshotChanged = true
            }
            if snapshot.lastNotifiedCaseMessageID[caseID] != messageID {
                snapshot.lastNotifiedCaseMessageID[caseID] = messageID
                snapshotChanged = true
            }
        }
        let unreadChanged = snapshot.unreadCaseIDs.remove(caseID) != nil
        if unreadChanged {
            snapshotChanged = true
        }
        return (unreadChanged, snapshotChanged)
    }

    private func nonEmpty(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else {
            return nil
        }
        return trimmed
    }
}

enum MessageNotificationToggleResult: Equatable, Sendable {
    case enabled
    case disabled
    case permissionDenied
}

private final class BackgroundRefreshCompletion: @unchecked Sendable {
    private let lock = NSLock()
    private var task: BGAppRefreshTask?
    private var workTask: Task<Void, Never>?
    private var completed = false

    init(_ task: BGAppRefreshTask) {
        self.task = task
    }

    func attachWork(_ work: Task<Void, Never>) {
        lock.lock()
        let alreadyCompleted = completed
        if !alreadyCompleted {
            workTask = work
        }
        lock.unlock()
        if alreadyCompleted {
            work.cancel()
        }
    }

    func finish(success: Bool) {
        lock.lock()
        guard !completed else {
            lock.unlock()
            return
        }
        completed = true
        let activeTask = task
        let activeWork = workTask
        task = nil
        workTask = nil
        lock.unlock()
        if !success {
            activeWork?.cancel()
        }
        activeTask?.setTaskCompleted(success: success)
    }
}

struct MessageSyncOutcome: Equatable, Sendable {
    let hadAnySuccess: Bool
    let reconciledFriends: Bool
    let hasMoreChangedFriends: Bool
    let hasMoreChangedCases: Bool
    let failed: Bool

    init(
        hadAnySuccess: Bool,
        reconciledFriends: Bool,
        hasMoreChangedFriends: Bool,
        hasMoreChangedCases: Bool = false,
        failed: Bool
    ) {
        self.hadAnySuccess = hadAnySuccess
        self.reconciledFriends = reconciledFriends
        self.hasMoreChangedFriends = hasMoreChangedFriends
        self.hasMoreChangedCases = hasMoreChangedCases
        self.failed = failed
    }

    static let skipped = MessageSyncOutcome(
        hadAnySuccess: true,
        reconciledFriends: false,
        hasMoreChangedFriends: false,
        hasMoreChangedCases: false,
        failed: false
    )
}

@MainActor
@Observable
private final class PerCaseRealtimeState {
    var eventSequence = 0
    var isUnread = false
}

@MainActor
@Observable
private final class PerFriendUnreadState {
    var isUnread = false
}

@MainActor
@Observable
final class MessageNotificationCenter: NSObject, UNUserNotificationCenterDelegate {
    static let shared = MessageNotificationCenter()
    nonisolated static let messageCategoryIdentifier = "keben.message"
    nonisolated static let discreetMessageCategoryIdentifier = "keben.message.discreet"
    nonisolated static let caseCategoryIdentifier = "keben.case"
    nonisolated static let replyActionIdentifier = "keben.action.reply"
    nonisolated static let markReadActionIdentifier = "keben.action.mark_read"
    nonisolated static let messageNotificationPrefix = "keben.msg."
    nonisolated static let notificationSoundFileName = "keben_notify.caf"
    nonisolated static let backgroundRefreshTaskIdentifier = "com.keben.message-refresh"

    private static let maxDetailChecksPerSync = 5
    private static let minimumForegroundSyncGap: TimeInterval = 3
    private static let backgroundRefreshInterval: TimeInterval = 15 * 60
    private static let maxTrackedPerCaseStates = 256
    private static let maxTrackedPerFriendUnreadStates = 512
    private static let legacyMigrationCompletedKey = "keben.msg.legacy_migration_done.v1"

    private(set) var unreadFriendIDs: Set<String> = []
    private(set) var unreadCaseIDs: Set<String> = []
    private(set) var isEnabled = false
    private(set) var isPermissionDenied = false
    private(set) var pendingRoute: MessageNotificationRoute?
    private(set) var activeBanner: InAppMessageBanner?
    private(set) var isSoundEnabled = true
    private(set) var isDiscreetFriendMode = false
    private(set) var isPasscodeLocked = true
    private(set) var isInAppTrackingEnabled = false
    private(set) var caseEventNonce = 0
    private(set) var caseListEventSequence = 0
    private(set) var lastUpdatedCaseID: String?
    private(set) var realtimeStateEpoch = 0
    private var reconcileStateVersion = 0

    @ObservationIgnored private var caseRealtimeStates: [String: PerCaseRealtimeState] = [:]
    @ObservationIgnored private var friendUnreadStates: [String: PerFriendUnreadState] = [:]
    @ObservationIgnored private var hasEvictedCaseState = false
    @ObservationIgnored private var hasEvictedFriendUnreadState = false

    func caseEventSequence(for caseID: String) -> Int {
        _ = realtimeStateEpoch
        return caseRealtimeState(for: caseID).eventSequence
    }

    func isFriendUnread(_ friendshipID: String) -> Bool {
        _ = realtimeStateEpoch
        return friendUnreadState(for: friendshipID).isUnread
    }

    func isCaseUnread(_ caseID: String) -> Bool {
        _ = realtimeStateEpoch
        return caseRealtimeState(for: caseID).isUnread
    }

    private func caseRealtimeState(for caseID: String) -> PerCaseRealtimeState {
        if let existing = caseRealtimeStates[caseID] {
            return existing
        }
        if caseRealtimeStates.count >= Self.maxTrackedPerCaseStates {
            let activeCaseID: String?
            if case .caseThread(let id) = activeThread {
                activeCaseID = id
            } else {
                activeCaseID = nil
            }
            let candidates = caseRealtimeStates.filter { $0.key != activeCaseID }
            if let evictedID = candidates
                .filter({ !$0.value.isUnread })
                .min(by: { $0.value.eventSequence < $1.value.eventSequence })?.key
                ?? candidates.min(by: { $0.value.eventSequence < $1.value.eventSequence })?.key
                ?? caseRealtimeStates.min(by: { $0.value.eventSequence < $1.value.eventSequence })?.key {
                caseRealtimeStates.removeValue(forKey: evictedID)
                hasEvictedCaseState = true
            }
        }
        let created = PerCaseRealtimeState()
        created.isUnread = unreadCaseIDs.contains(caseID)
        caseRealtimeStates[caseID] = created
        return created
    }

    private func friendUnreadState(for friendshipID: String) -> PerFriendUnreadState {
        if let existing = friendUnreadStates[friendshipID] {
            return existing
        }
        if friendUnreadStates.count >= Self.maxTrackedPerFriendUnreadStates {
            let activeFriendID: String?
            if case .friend(let id) = activeThread {
                activeFriendID = id
            } else {
                activeFriendID = nil
            }
            let candidates = friendUnreadStates.filter { $0.key != activeFriendID }
            if let evictedID = candidates.first(where: { !$0.value.isUnread })?.key
                ?? candidates.keys.first
                ?? friendUnreadStates.keys.first {
                friendUnreadStates.removeValue(forKey: evictedID)
                hasEvictedFriendUnreadState = true
            }
        }
        let created = PerFriendUnreadState()
        created.isUnread = unreadFriendIDs.contains(friendshipID)
        friendUnreadStates[friendshipID] = created
        return created
    }

    private func applyUnreadFriendIDs(_ next: Set<String>) {
        let previous = unreadFriendIDs
        guard previous != next else { return }
        unreadFriendIDs = next
        var shouldBumpEpoch = false
        for removedID in previous.subtracting(next) {
            if let state = friendUnreadStates[removedID] {
                if state.isUnread {
                    state.isUnread = false
                }
            } else if hasEvictedFriendUnreadState {
                shouldBumpEpoch = true
            }
        }
        for addedID in next.subtracting(previous) {
            if let state = friendUnreadStates[addedID] {
                if !state.isUnread {
                    state.isUnread = true
                }
            } else if hasEvictedFriendUnreadState {
                shouldBumpEpoch = true
            }
        }
        if shouldBumpEpoch {
            realtimeStateEpoch &+= 1
        }
    }

    private func applyUnreadCaseIDs(_ next: Set<String>) {
        let previous = unreadCaseIDs
        guard previous != next else { return }
        unreadCaseIDs = next
        var shouldBumpEpoch = false
        for removedID in previous.subtracting(next) {
            if let state = caseRealtimeStates[removedID] {
                if state.isUnread {
                    state.isUnread = false
                }
            } else if hasEvictedCaseState {
                shouldBumpEpoch = true
            }
        }
        for addedID in next.subtracting(previous) {
            if let state = caseRealtimeStates[addedID] {
                if !state.isUnread {
                    state.isUnread = true
                }
            } else if hasEvictedCaseState {
                shouldBumpEpoch = true
            }
        }
        if shouldBumpEpoch {
            realtimeStateEpoch &+= 1
        }
    }

    private func resetScopedRealtimeStates() {
        let hadTrackedStates = !caseRealtimeStates.isEmpty
            || !friendUnreadStates.isEmpty
            || hasEvictedCaseState
            || hasEvictedFriendUnreadState
        for state in caseRealtimeStates.values {
            if state.isUnread {
                state.isUnread = false
            }
        }
        caseRealtimeStates.removeAll()
        for state in friendUnreadStates.values {
            if state.isUnread {
                state.isUnread = false
            }
        }
        friendUnreadStates.removeAll()
        hasEvictedCaseState = false
        hasEvictedFriendUnreadState = false
        if hadTrackedStates {
            realtimeStateEpoch &+= 1
        }
    }

    private var effectiveDiscreetFriendMode: Bool {
        isDiscreetFriendMode || isPasscodeLocked
    }

    func setPasscodeLocked(_ locked: Bool) {
        isPasscodeLocked = locked
        if locked {
            dismissBanner()
            Task {
                await removeDeliveredQuickReplyNotifications()
            }
        }
    }

    func removeDeliveredQuickReplyNotifications() async {
        await removeCategoryNotificationsHandler([
            Self.messageCategoryIdentifier,
            Self.caseCategoryIdentifier
        ])
    }

    var unreadFriendCount: Int { unreadFriendIDs.count }
    var unreadCaseCount: Int { unreadCaseIDs.count }
    var totalUnreadCount: Int { unreadFriendIDs.count + unreadCaseIDs.count }
    var hasFriendsBaseline: Bool { tracker.snapshot.hasFriendsBaseline }
    var hasCasesBaseline: Bool { tracker.snapshot.hasCasesBaseline }
    var isSyncInProgress: Bool { isSyncing }
    var requiresFriendsReconcile: Bool {
        _ = reconcileStateVersion
        return needsFriendsReconcile || !tracker.snapshot.hasFriendsBaseline
    }
    var requiresCasesReconcile: Bool {
        _ = reconcileStateVersion
        return needsCasesReconcile || !tracker.snapshot.hasCasesBaseline
    }

    private func syncObservedReconcileState() {
        let nextFriends = needsFriendsReconcile || !tracker.snapshot.hasFriendsBaseline
        let nextCases = needsCasesReconcile || !tracker.snapshot.hasCasesBaseline
        if nextFriends != observedRequiresFriendsReconcile || nextCases != observedRequiresCasesReconcile {
            observedRequiresFriendsReconcile = nextFriends
            observedRequiresCasesReconcile = nextCases
            reconcileStateVersion &+= 1
        }
    }

    private struct InFlightSyncWaiter {
        let id: UUID
        let epoch: Int
        let continuation: CheckedContinuation<MessageSyncOutcome?, Never>
    }

    private struct DetailFailureBackoff {
        var consecutiveFailures: Int
        var retryAfter: Date
    }

    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let snapshotWriter: NotificationSnapshotWriter
    @ObservationIgnored private let deliverNotificationHandler: @Sendable (MessageNotificationPayload, Int, Bool) async -> Void
    @ObservationIgnored private let removeNotificationsHandler: @Sendable ([String]) async -> Void
    @ObservationIgnored private let removeCategoryNotificationsHandler: @Sendable (Set<String>) async -> Void
    @ObservationIgnored private let authorizationStatusHandler: @Sendable () async -> UNAuthorizationStatus
    @ObservationIgnored private let incomingImpactGenerator = UIImpactFeedbackGenerator(style: .light)
    @ObservationIgnored private var boundUserID: String?
    @ObservationIgnored private var tracker = MessageNotificationTracker()
    @ObservationIgnored private var trackerMutationVersion: UInt64 = 0
    @ObservationIgnored private var pendingSnapshotLoad: (userID: String, epoch: Int, task: Task<Void, Never>)?
    @ObservationIgnored private var activeThread: MessageThreadKey?
    @ObservationIgnored private var isSyncing = false
    @ObservationIgnored private var inFlightSyncWaiters: [InFlightSyncWaiter] = []
    @ObservationIgnored private var lastSyncStartedAt: Date = .distantPast
    @ObservationIgnored private var syncEpoch = 0
    @ObservationIgnored private var needsFriendsReconcile = true
    @ObservationIgnored private var friendsReconcileEpoch = 0
    @ObservationIgnored private var needsCasesReconcile = true
    @ObservationIgnored private var casesReconcileEpoch = 0
    @ObservationIgnored private var observedRequiresFriendsReconcile = true
    @ObservationIgnored private var observedRequiresCasesReconcile = true
    @ObservationIgnored private var friendDetailFailureBackoff: [String: DetailFailureBackoff] = [:]
    @ObservationIgnored private var caseDetailFailureBackoff: [String: DetailFailureBackoff] = [:]
    @ObservationIgnored private var lastAppliedBadgeCount: Int?
    @ObservationIgnored private var badgeSyncEpoch: UInt64 = 0
    @ObservationIgnored private var badgeSyncTask: Task<Void, Never>?
    @ObservationIgnored private var bannerDismissTask: Task<Void, Never>?
    @ObservationIgnored private var hasConfiguredLaunch = false
    @ObservationIgnored private var hasCompletedLegacySnapshotMigration = false
    @ObservationIgnored private var pendingPersistSnapshot: MessageNotificationSnapshot?
    @ObservationIgnored private var pendingPersistUserID: String?
    @ObservationIgnored private var persistGeneration: UInt64 = 0
    @ObservationIgnored private var persistTask: Task<Void, Never>?

    init(
        defaults: UserDefaults = .standard,
        snapshotDirectoryURL: URL? = nil,
        deliverNotificationHandler: @escaping @Sendable (MessageNotificationPayload, Int, Bool) async -> Void = { payload, badgeCount, soundEnabled in
            await MessageNotificationCenter.deliver(
                payload: payload,
                badgeCount: badgeCount,
                soundEnabled: soundEnabled
            )
        },
        removeNotificationsHandler: @escaping @Sendable ([String]) async -> Void = { identifiers in
            await MessageNotificationCenter.removeMessageNotifications(withIdentifiers: identifiers)
        },
        authorizationStatusHandler: @escaping @Sendable () async -> UNAuthorizationStatus = {
            await MessageNotificationCenter.authorizationStatus()
        },
        removeCategoryNotificationsHandler: @escaping @Sendable (Set<String>) async -> Void = { categories in
            await MessageNotificationCenter.removeNotifications(matchingCategories: categories)
        }
    ) {
        self.defaults = defaults
        let resolvedDirectoryURL: URL
        if let snapshotDirectoryURL {
            resolvedDirectoryURL = snapshotDirectoryURL
        } else {
            let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
                ?? FileManager.default.temporaryDirectory
            resolvedDirectoryURL = appSupport.appendingPathComponent("KeBenNotifications", isDirectory: true)
        }
        self.snapshotWriter = NotificationSnapshotWriter(
            defaults: defaults,
            directoryURL: resolvedDirectoryURL
        )
        self.deliverNotificationHandler = deliverNotificationHandler
        self.removeNotificationsHandler = removeNotificationsHandler
        self.removeCategoryNotificationsHandler = removeCategoryNotificationsHandler
        self.authorizationStatusHandler = authorizationStatusHandler
        super.init()
        self.incomingImpactGenerator.prepare()
    }

    func migrateLegacySnapshotsIfAvailable(
        isProtectedDataAvailable: Bool = UIApplication.shared.isProtectedDataAvailable
    ) {
        guard !hasCompletedLegacySnapshotMigration, isProtectedDataAvailable else { return }
        if defaults.bool(forKey: Self.legacyMigrationCompletedKey) {
            hasCompletedLegacySnapshotMigration = true
            return
        }
        hasCompletedLegacySnapshotMigration = true
        migrateLegacyPreferenceKeys()
        snapshotWriter.migrateLegacyUserDefaultsSnapshotsAsync(
            completionMarkerKey: Self.legacyMigrationCompletedKey
        )
    }

    func configureOnLaunch() {
        guard !hasConfiguredLaunch else { return }
        hasConfiguredLaunch = true

        migrateLegacySnapshotsIfAvailable()

        let center = UNUserNotificationCenter.current()
        let replyAction = UNTextInputNotificationAction(
            identifier: Self.replyActionIdentifier,
            title: "Trả lời",
            options: [.authenticationRequired],
            textInputButtonTitle: "Gửi",
            textInputPlaceholder: "Nhắn lại..."
        )
        let markReadAction = UNNotificationAction(
            identifier: Self.markReadActionIdentifier,
            title: "Đánh dấu đã đọc",
            options: [.authenticationRequired]
        )
        let messageCategory = UNNotificationCategory(
            identifier: Self.messageCategoryIdentifier,
            actions: [replyAction, markReadAction],
            intentIdentifiers: [],
            hiddenPreviewsBodyPlaceholder: "Tin nhắn mới",
            options: []
        )
        let discreetMessageCategory = UNNotificationCategory(
            identifier: Self.discreetMessageCategoryIdentifier,
            actions: [],
            intentIdentifiers: [],
            hiddenPreviewsBodyPlaceholder: "Tin nhắn mới",
            options: []
        )
        let caseCategory = UNNotificationCategory(
            identifier: Self.caseCategoryIdentifier,
            actions: [markReadAction],
            intentIdentifiers: [],
            hiddenPreviewsBodyPlaceholder: "Tin nhắn mới",
            options: []
        )
        center.setNotificationCategories([messageCategory, discreetMessageCategory, caseCategory])
        center.delegate = self

        BGTaskScheduler.shared.register(
            forTaskWithIdentifier: Self.backgroundRefreshTaskIdentifier,
            using: .main
        ) { [weak self] task in
            guard let refreshTask = task as? BGAppRefreshTask else {
                task.setTaskCompleted(success: false)
                return
            }
            guard let self else {
                refreshTask.setTaskCompleted(success: false)
                return
            }
            let completion = BackgroundRefreshCompletion(refreshTask)
            refreshTask.expirationHandler = { @Sendable in
                completion.finish(success: false)
            }
            let work = Task { @MainActor [weak self] in
                guard let self else {
                    completion.finish(success: false)
                    return
                }
                let success = await self.performBackgroundRefresh()
                completion.finish(success: success)
            }
            completion.attachWork(work)
        }
    }

    func syncUserPreferences(_ prefs: UserPreferences) {
        let wasDiscreet = isDiscreetFriendMode
        isSoundEnabled = prefs.isNotificationSoundEnabled
        isDiscreetFriendMode = prefs.isDiscreetNotificationsEnabled
        if isDiscreetFriendMode && !wasDiscreet {
            dismissBanner()
            let handler = removeCategoryNotificationsHandler
            Task {
                await handler([Self.messageCategoryIdentifier])
            }
        }
        preloadSoundIfActiveAndEnabled()
    }

    func preloadSoundIfActiveAndEnabled() {
        guard isSoundEnabled, UIApplication.shared.applicationState == .active else { return }
        NotificationSoundPlayer.shared.preloadIfNeeded()
    }

    func dismissBanner() {
        bannerDismissTask?.cancel()
        bannerDismissTask = nil
        activeBanner = nil
    }

    func activateBanner(_ banner: InAppMessageBanner) {
        dismissBanner()
        pendingRoute = banner.route
    }

    private func prepareSessionSwitch(to session: AuthSession?) -> String? {
        if let session, session.role == "student" {
            syncUserPreferences(session.prefs)
        } else {
            isSoundEnabled = true
            isDiscreetFriendMode = false
        }
        let nextUserID = session?.role == "student" ? session?.userID : nil
        guard nextUserID != boundUserID else { return nil }

        dismissBanner()
        pendingSnapshotLoad?.task.cancel()
        pendingSnapshotLoad = nil

        syncEpoch += 1
        needsFriendsReconcile = true
        friendsReconcileEpoch += 1
        needsCasesReconcile = true
        casesReconcileEpoch += 1
        friendDetailFailureBackoff.removeAll()
        caseDetailFailureBackoff.removeAll()
        flushPendingSnapshot(synchronous: false)
        boundUserID = nextUserID
        activeThread = nil
        lastUpdatedCaseID = nil
        resetScopedRealtimeStates()
        isSyncing = false
        resumeInFlightSyncWaiters(matchingEpoch: nil, with: nil)
        lastSyncStartedAt = .distantPast

        guard let nextUserID else {
            tracker = MessageNotificationTracker()
            trackerMutationVersion &+= 1
            syncObservedReconcileState()
            applyUnreadFriendIDs([])
            applyUnreadCaseIDs([])
            isEnabled = false
            isInAppTrackingEnabled = false
            isPermissionDenied = false
            pendingRoute = nil
            cancelBackgroundRefresh()
            Task {
                await Self.removeAllMessageNotifications()
                await syncBadgeCount(0, force: true)
            }
            return nil
        }

        if let route = pendingRoute, route.userID != nextUserID {
            pendingRoute = nil
        }
        return nextUserID
    }

    func bindSession(_ session: AuthSession?) {
        guard let nextUserID = prepareSessionSwitch(to: session) else { return }

        tracker = MessageNotificationTracker(snapshot: loadSnapshot(for: nextUserID))
        trackerMutationVersion &+= 1
        syncObservedReconcileState()
        applyUnreadFriendIDs(tracker.unreadFriendIDs)
        applyUnreadCaseIDs(tracker.unreadCaseIDs)
        isInAppTrackingEnabled = readEnabledPreference(for: nextUserID) != false

        Task {
            await refreshAuthorizationState(for: nextUserID)
        }
    }

    func bindSessionDeferred(_ session: AuthSession?) {
        _ = startDeferredSessionBind(session)
    }

    private func startDeferredSessionBind(_ session: AuthSession?) -> (userID: String, epoch: Int, task: Task<Void, Never>)? {
        let candidateUserID = session?.role == "student" ? session?.userID : nil
        if let candidateUserID,
           candidateUserID == boundUserID,
           let pendingLoad = pendingSnapshotLoad,
           pendingLoad.userID == candidateUserID {
            if let session, session.role == "student" {
                syncUserPreferences(session.prefs)
            }
            return pendingLoad
        }
        guard let nextUserID = prepareSessionSwitch(to: session) else { return nil }

        tracker = MessageNotificationTracker()
        trackerMutationVersion &+= 1
        syncObservedReconcileState()
        applyUnreadFriendIDs([])
        applyUnreadCaseIDs([])
        isInAppTrackingEnabled = readEnabledPreference(for: nextUserID) != false

        let bindEpoch = syncEpoch
        let versionAtStart = trackerMutationVersion
        let writer = snapshotWriter
        let legacyKey = snapshotKey(for: nextUserID)
        let loadTask = Task { @MainActor [weak self] in
            let decodedSnapshot = await writer.readSnapshotAsync(forUserID: nextUserID, legacyKey: legacyKey)
            guard let self else { return }
            if self.pendingSnapshotLoad?.epoch == bindEpoch {
                self.pendingSnapshotLoad = nil
            }
            guard self.boundUserID == nextUserID,
                  self.syncEpoch == bindEpoch else {
                return
            }
            if self.trackerMutationVersion == versionAtStart, let decodedSnapshot {
                self.tracker = MessageNotificationTracker(snapshot: decodedSnapshot)
                self.syncObservedReconcileState()
                self.applyUnreadFriendIDs(self.tracker.unreadFriendIDs)
                self.applyUnreadCaseIDs(self.tracker.unreadCaseIDs)
            }
            await self.refreshAuthorizationState(for: nextUserID)
        }
        let pending = (userID: nextUserID, epoch: bindEpoch, task: loadTask)
        pendingSnapshotLoad = pending
        return pending
    }

    func bindSessionAsync(_ session: AuthSession?) async {
        guard let pending = startDeferredSessionBind(session) else { return }
        await pending.task.value
    }

    func clearForSignOut(userID: String?) {
        syncEpoch += 1
        needsFriendsReconcile = true
        friendsReconcileEpoch += 1
        needsCasesReconcile = true
        casesReconcileEpoch += 1
        dismissBanner()
        pendingSnapshotLoad?.task.cancel()
        pendingSnapshotLoad = nil
        friendDetailFailureBackoff.removeAll()
        caseDetailFailureBackoff.removeAll()
        cancelPendingPersist()
        if let userID, !userID.isEmpty {
            deletePersistedState(for: userID)
        }
        boundUserID = nil
        tracker = MessageNotificationTracker()
        trackerMutationVersion &+= 1
        syncObservedReconcileState()
        applyUnreadFriendIDs([])
        applyUnreadCaseIDs([])
        resetScopedRealtimeStates()
        activeThread = nil
        lastUpdatedCaseID = nil
        isSoundEnabled = true
        isDiscreetFriendMode = false
        isEnabled = false
        isInAppTrackingEnabled = false
        isPermissionDenied = false
        pendingRoute = nil
        isSyncing = false
        resumeInFlightSyncWaiters(matchingEpoch: nil, with: nil)
        lastSyncStartedAt = .distantPast
        cancelBackgroundRefresh()
        Task {
            await Self.removeAllMessageNotifications()
            await syncBadgeCount(0, force: true)
        }
    }

    func refreshAuthorizationState(for userID: String?) async {
        guard let userID, userID == boundUserID else {
            isEnabled = false
            isInAppTrackingEnabled = false
            isPermissionDenied = false
            return
        }
        let status = await authorizationStatusHandler()
        guard userID == boundUserID else { return }

        let storedPreference = readEnabledPreference(for: userID)
        isInAppTrackingEnabled = storedPreference != false
        switch status {
        case .authorized, .provisional, .ephemeral:
            isPermissionDenied = false
            isEnabled = storedPreference ?? true
        case .denied:
            isEnabled = false
            isPermissionDenied = storedPreference == true
        case .notDetermined:
            isEnabled = false
            isPermissionDenied = false
        @unknown default:
            isEnabled = false
            isPermissionDenied = false
        }

        if isEnabled {
            await syncBadgeCount(totalUnreadCount, force: false)
        } else {
            cancelBackgroundRefresh()
            await syncBadgeCount(0, force: false)
        }
    }

    func setUserEnabled(
        _ enabled: Bool,
        for session: AuthSession?,
        api: APIClient
    ) async -> MessageNotificationToggleResult {
        guard let session, session.role == "student" else {
            isEnabled = false
            isPermissionDenied = false
            return .disabled
        }
        let userID = session.userID
        if boundUserID != userID {
            await bindSessionAsync(session)
        }

        if !enabled {
            syncEpoch += 1
            pendingSnapshotLoad?.task.cancel()
            pendingSnapshotLoad = nil
            isSyncing = false
            resumeInFlightSyncWaiters(matchingEpoch: nil, with: nil)
            needsFriendsReconcile = true
            friendsReconcileEpoch += 1
            friendDetailFailureBackoff.removeAll()
            caseDetailFailureBackoff.removeAll()
            cancelPendingPersist()
            writeEnabledPreference(false, for: userID)
            isEnabled = false
            isInAppTrackingEnabled = false
            isPermissionDenied = false
            tracker = MessageNotificationTracker()
            trackerMutationVersion &+= 1
            applyUnreadFriendIDs([])
            applyUnreadCaseIDs([])
            deleteSnapshot(for: userID)
            cancelBackgroundRefresh()
            await Self.removeAllMessageNotifications()
            await syncBadgeCount(0, force: true)
            return .disabled
        }

        let granted = await Self.requestAuthorization()
        guard boundUserID == userID else { return .disabled }
        guard granted else {
            isEnabled = false
            isPermissionDenied = true
            return .permissionDenied
        }

        writeEnabledPreference(true, for: userID)
        isEnabled = true
        isInAppTrackingEnabled = true
        isPermissionDenied = false
        _ = await syncNow(using: api, session: session, force: true)
        return .enabled
    }

    func promptPermissionInContextIfNeeded(for session: AuthSession?, api: APIClient) async {
        guard let session, session.role == "student" else { return }
        let userID = session.userID
        guard readEnabledPreference(for: userID) == nil,
              !hasPromptedInContext(for: userID) else {
            return
        }
        let status = await authorizationStatusHandler()
        guard boundUserID == userID, status == .notDetermined else { return }
        markPromptedInContext(for: userID)

        let granted = await Self.requestAuthorization()
        guard boundUserID == userID else { return }
        if granted {
            writeEnabledPreference(true, for: userID)
            isEnabled = true
            isInAppTrackingEnabled = true
            isPermissionDenied = false
            _ = await syncNow(using: api, session: session, force: true)
        } else {
            isEnabled = false
            isPermissionDenied = false
        }
    }

    func setActiveThread(_ thread: MessageThreadKey?) {
        activeThread = thread
        if let activeBanner, activeBanner.route.thread == thread {
            dismissBanner()
        }
        guard let thread else { return }
        let removedIDs = thread.allNotificationIdentifiers
        let removeHandler = removeNotificationsHandler
        Task {
            await removeHandler(removedIDs)
        }
    }

    func clearActiveThread(ifMatching thread: MessageThreadKey) {
        if activeThread == thread {
            activeThread = nil
        }
    }

    @discardableResult
    private func applyMarkFriendSeen(
        friendshipID: String,
        lastMessageAt: String?,
        latestMessageID: String?
    ) -> (unreadChanged: Bool, snapshotChanged: Bool) {
        guard let userID = boundUserID else { return (false, false) }
        let outcome = tracker.markFriendSeenWithChanges(
            friendshipID: friendshipID,
            lastMessageAt: lastMessageAt,
            latestMessageID: latestMessageID
        )
        guard outcome.unreadChanged || outcome.snapshotChanged else { return (false, false) }

        trackerMutationVersion &+= 1
        if outcome.snapshotChanged {
            persistSnapshot(tracker.snapshot, for: userID)
        }
        if outcome.unreadChanged {
            applyUnreadFriendIDs(tracker.unreadFriendIDs)
        }
        if activeBanner?.route.thread == .friend(friendshipID) {
            dismissBanner()
        }
        return outcome
    }

    @discardableResult
    private func applyMarkCaseSeen(
        caseID: String,
        updatedAt: String?,
        latestIncomingMessageID: String?
    ) -> (unreadChanged: Bool, snapshotChanged: Bool) {
        guard let userID = boundUserID else { return (false, false) }
        let outcome = tracker.markCaseSeenWithChanges(
            caseID: caseID,
            updatedAt: updatedAt,
            latestIncomingMessageID: latestIncomingMessageID
        )
        guard outcome.unreadChanged || outcome.snapshotChanged else { return (false, false) }

        trackerMutationVersion &+= 1
        if outcome.snapshotChanged {
            persistSnapshot(tracker.snapshot, for: userID)
        }
        if outcome.unreadChanged {
            applyUnreadCaseIDs(tracker.unreadCaseIDs)
        }
        if activeBanner?.route.thread == .caseThread(caseID) {
            dismissBanner()
        }
        return outcome
    }

    func markFriendSeen(
        friendshipID: String,
        lastMessageAt: String?,
        latestMessageID: String?
    ) {
        let result = applyMarkFriendSeen(
            friendshipID: friendshipID,
            lastMessageAt: lastMessageAt,
            latestMessageID: latestMessageID
        )
        if result.unreadChanged {
            let notificationIDs = MessageThreadKey.friend(friendshipID).allNotificationIdentifiers
            let removeHandler = removeNotificationsHandler
            Task {
                await removeHandler(notificationIDs)
                await syncBadgeCount(isEnabled ? totalUnreadCount : 0, force: false)
            }
        }
    }

    func markCaseSeen(
        caseID: String,
        updatedAt: String?,
        latestIncomingMessageID: String?
    ) {
        let result = applyMarkCaseSeen(
            caseID: caseID,
            updatedAt: updatedAt,
            latestIncomingMessageID: latestIncomingMessageID
        )
        if result.unreadChanged {
            let notificationIDs = MessageThreadKey.caseThread(caseID).allNotificationIdentifiers
            let removeHandler = removeNotificationsHandler
            Task {
                await removeHandler(notificationIDs)
                await syncBadgeCount(isEnabled ? totalUnreadCount : 0, force: false)
            }
        }
    }

    func handleRealtimeFriendMessage(
        _ message: FriendMessage,
        friendshipID: String,
        userID: String
    ) async {
        guard isInAppTrackingEnabled, boundUserID == userID else { return }
        let outcome = tracker.applyLatestFriendMessageWithChanges(
            message,
            for: friendshipID,
            lastMessageAt: message.created_at,
            activeThread: activeThread
        )
        if outcome.snapshotChanged {
            trackerMutationVersion &+= 1
            persistSnapshot(tracker.snapshot, for: userID)
        }
        if outcome.unreadChanged {
            applyUnreadFriendIDs(tracker.unreadFriendIDs)
        }
        let badgeCount = totalUnreadCount
        if outcome.shouldNotify {
            let route = MessageNotificationRoute(userID: userID, thread: .friend(friendshipID))
            let payload = MessageNotificationPayload.make(
                for: route,
                senderName: message.sender_name,
                messageBody: message.body,
                isRecalled: message.recalled,
                isDiscreet: effectiveDiscreetFriendMode,
                serverTimestamp: message.created_at,
                messageID: message.id
            )
            await presentIncomingNotification(route: route, payload: payload, badgeCount: badgeCount)
        }
        if isEnabled {
            await syncBadgeCount(badgeCount, force: false)
        }
    }

    func handleRealtimeFriendMessageRecalled(
        friendshipID: String,
        messageID: String?,
        isLatestMessage: Bool,
        userID: String
    ) async {
        guard boundUserID == userID else { return }
        let trimmedMessageID = messageID?.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalizedMessageID = (trimmedMessageID?.isEmpty == false) ? trimmedMessageID : nil
        let hadKnownLastNotified = tracker.snapshot.lastNotifiedFriendMessageID[friendshipID] != nil
        let outcome = tracker.applyFriendMessageRecalled(
            friendshipID: friendshipID,
            messageID: normalizedMessageID,
            isLatestMessage: isLatestMessage
        )
        if outcome.snapshotChanged {
            trackerMutationVersion &+= 1
            persistSnapshot(tracker.snapshot, for: userID)
        }
        if outcome.unreadChanged {
            applyUnreadFriendIDs(tracker.unreadFriendIDs)
        }
        if let banner = activeBanner, banner.route.thread == .friend(friendshipID) {
            if outcome.matchesNotifiedOrLatest
                || normalizedMessageID == nil
                || banner.messageID == nil
                || banner.messageID == normalizedMessageID {
                dismissBanner()
            }
        }
        let shouldRemoveDelivered = outcome.matchesNotifiedOrLatest
            || normalizedMessageID == nil
            || !hadKnownLastNotified
        if shouldRemoveDelivered {
            let notificationIDs = MessageThreadKey.friend(friendshipID).allNotificationIdentifiers
            await removeNotificationsHandler(notificationIDs)
        }
        if outcome.matchesNotifiedOrLatest || outcome.unreadChanged {
            await syncBadgeCount(isEnabled ? totalUnreadCount : 0, force: false)
        }
    }

    func handleRealtimeCaseEvent(
        _ event: CaseSSEEvent,
        session: AuthSession,
        api: APIClient
    ) async {
        guard boundUserID == session.userID else { return }
        caseEventNonce &+= 1
        caseListEventSequence &+= 1
        if event.type == "resync" {
            lastUpdatedCaseID = nil
            for state in caseRealtimeStates.values {
                state.eventSequence = caseListEventSequence
            }
            if hasEvictedCaseState {
                realtimeStateEpoch &+= 1
            }
        } else if let cid = event.case_id, !cid.isEmpty {
            lastUpdatedCaseID = cid
            let existed = caseRealtimeStates[cid] != nil
            caseRealtimeState(for: cid).eventSequence = caseListEventSequence
            if !existed && hasEvictedCaseState {
                realtimeStateEpoch &+= 1
            }
        } else {
            lastUpdatedCaseID = nil
            for state in caseRealtimeStates.values {
                state.eventSequence = caseListEventSequence
            }
            if hasEvictedCaseState {
                realtimeStateEpoch &+= 1
            }
        }

        guard isInAppTrackingEnabled, let caseID = event.case_id, !caseID.isEmpty else { return }

        if event.type == "case_deleted" {
            caseDetailFailureBackoff.removeValue(forKey: caseID)
            let changed = tracker.removeCase(caseID: caseID)
            if changed {
                trackerMutationVersion &+= 1
                persistSnapshot(tracker.snapshot, for: session.userID)
                applyUnreadCaseIDs(tracker.unreadCaseIDs)
            }
            if activeBanner?.route.thread == .caseThread(caseID) {
                dismissBanner()
            }
            await removeNotificationsHandler(MessageThreadKey.caseThread(caseID).allNotificationIdentifiers)
            if isEnabled {
                await syncBadgeCount(totalUnreadCount, force: false)
            }
            return
        }

        guard event.type == "case_message", event.sender_role != "student" else { return }
        guard activeThread != .caseThread(caseID) else { return }

        guard let detail = try? await api.caseDetail(id: caseID, for: session),
              boundUserID == session.userID else {
            return
        }
        caseDetailFailureBackoff.removeValue(forKey: caseID)
        let outcome = tracker.applyCaseDetailWithChanges(detail, activeThread: activeThread)
        if outcome.snapshotChanged {
            trackerMutationVersion &+= 1
            persistSnapshot(tracker.snapshot, for: session.userID)
        }
        if outcome.unreadChanged {
            applyUnreadCaseIDs(tracker.unreadCaseIDs)
        }
        let badgeCount = totalUnreadCount
        if outcome.shouldNotify {
            let route = MessageNotificationRoute(userID: session.userID, thread: .caseThread(caseID))
            let payload = MessageNotificationPayload.make(
                for: route,
                isDiscreet: effectiveDiscreetFriendMode,
                serverTimestamp: detail.caseItem.updated_at,
                messageID: tracker.snapshot.lastNotifiedCaseMessageID[caseID]
            )
            await presentIncomingNotification(route: route, payload: payload, badgeCount: badgeCount)
        }
        if isEnabled {
            await syncBadgeCount(badgeCount, force: false)
        }
    }

    func handleRealtimeFriendshipRemoved(
        friendshipID: String,
        userID: String
    ) async {
        guard boundUserID == userID else { return }
        friendDetailFailureBackoff.removeValue(forKey: friendshipID)
        let changed = tracker.removeFriendship(friendshipID: friendshipID)
        guard changed else { return }
        trackerMutationVersion &+= 1
        persistSnapshot(tracker.snapshot, for: userID)
        applyUnreadFriendIDs(tracker.unreadFriendIDs)
        let notificationIDs = MessageThreadKey.friend(friendshipID).allNotificationIdentifiers
        await removeNotificationsHandler(notificationIDs)
        await syncBadgeCount(isEnabled ? totalUnreadCount : 0, force: false)
    }

    func consumePendingRoute(matching userID: String) -> MessageThreadKey? {
        guard let route = pendingRoute else { return nil }
        pendingRoute = nil
        guard route.userID == userID else { return nil }
        return route.thread
    }

    func requestFriendsReconcile() {
        needsFriendsReconcile = true
        friendsReconcileEpoch += 1
        syncObservedReconcileState()
    }

    func requestCasesReconcile() {
        needsCasesReconcile = true
        casesReconcileEpoch += 1
        syncObservedReconcileState()
    }

    func awaitInFlightSync() async -> MessageSyncOutcome? {
        guard isSyncing else { return nil }
        let waiterID = UUID()
        return await withTaskCancellationHandler {
            await withCheckedContinuation { continuation in
                if Task.isCancelled || !isSyncing {
                    continuation.resume(returning: nil)
                    return
                }
                inFlightSyncWaiters.append(
                    InFlightSyncWaiter(id: waiterID, epoch: syncEpoch, continuation: continuation)
                )
            }
        } onCancel: {
            Task { @MainActor [weak self] in
                self?.cancelInFlightSyncWaiter(id: waiterID)
            }
        }
    }

    private func cancelInFlightSyncWaiter(id: UUID) {
        if let index = inFlightSyncWaiters.firstIndex(where: { $0.id == id }) {
            let waiter = inFlightSyncWaiters.remove(at: index)
            waiter.continuation.resume(returning: nil)
        }
    }

    private func resumeInFlightSyncWaiters(
        matchingEpoch: Int?,
        with outcome: MessageSyncOutcome?
    ) {
        guard !inFlightSyncWaiters.isEmpty else { return }
        var remaining: [InFlightSyncWaiter] = []
        var matching: [InFlightSyncWaiter] = []
        for waiter in inFlightSyncWaiters {
            let shouldResume: Bool
            if let matchingEpoch {
                shouldResume = waiter.epoch == matchingEpoch
            } else {
                shouldResume = waiter.epoch < syncEpoch
            }
            if shouldResume {
                matching.append(waiter)
            } else {
                remaining.append(waiter)
            }
        }
        inFlightSyncWaiters = remaining
        for waiter in matching {
            waiter.continuation.resume(returning: outcome)
        }
    }

    func scheduleBackgroundRefreshIfNeeded(for session: AuthSession?) {
        guard let session, session.role == "student", isEnabled else {
            cancelBackgroundRefresh()
            return
        }
        submitBackgroundRefreshRequest()
    }

    private func submitBackgroundRefreshRequest() {
        let request = BGAppRefreshTaskRequest(identifier: Self.backgroundRefreshTaskIdentifier)
        request.earliestBeginDate = Date(timeIntervalSinceNow: Self.backgroundRefreshInterval)
        try? BGTaskScheduler.shared.submit(request)
    }

    func cancelBackgroundRefresh() {
        BGTaskScheduler.shared.cancel(taskRequestWithIdentifier: Self.backgroundRefreshTaskIdentifier)
    }

    private static func isPersistentDetailFailure(_ error: Error) -> Bool {
        guard let apiError = error as? APIErr else { return false }
        switch apiError {
        case .server(403, _):
            return !APIClient.isAccountDisabledError(apiError)
        case .server(404, _):
            return true
        default:
            return false
        }
    }

    private static func recordPersistentDetailFailure(
        for id: String,
        in backoffMap: inout [String: DetailFailureBackoff],
        now: Date
    ) {
        let nextCount = (backoffMap[id]?.consecutiveFailures ?? 0) + 1
        let backoffSeconds = min(3600.0, 60.0 * pow(2.0, Double(min(nextCount - 1, 6))))
        backoffMap[id] = DetailFailureBackoff(
            consecutiveFailures: nextCount,
            retryAfter: now.addingTimeInterval(backoffSeconds)
        )
    }

    private static func filterEligibleIDs(
        _ ids: [String],
        backoffMap: [String: DetailFailureBackoff],
        now: Date
    ) -> [String] {
        ids.filter { id in
            guard let backoff = backoffMap[id] else { return true }
            return backoff.retryAfter <= now
        }
    }

    @discardableResult
    func syncNow(
        using api: APIClient,
        session: AuthSession,
        force: Bool = false,
        skipFriendsFetch: Bool = false,
        skipCasesFetch: Bool = false,
        casesProvider: (@MainActor () async throws -> [CaseItem])? = nil,
        onAuthError: (@MainActor (APIErr) -> Void)? = nil
    ) async -> MessageSyncOutcome {
        guard session.role == "student" else { return .skipped }
        if boundUserID != session.userID || pendingSnapshotLoad?.userID == session.userID {
            await bindSessionAsync(session)
        }
        guard boundUserID == session.userID, isInAppTrackingEnabled else { return .skipped }
        guard !isSyncing else { return .skipped }
        if !force, Date().timeIntervalSince(lastSyncStartedAt) < Self.minimumForegroundSyncGap {
            return .skipped
        }

        let expectedUserID = session.userID
        let epochAtStart = syncEpoch
        let reconcileEpochAtStart = friendsReconcileEpoch
        let casesReconcileEpochAtStart = casesReconcileEpoch
        let shouldFetchFriends = !skipFriendsFetch || needsFriendsReconcile || !tracker.snapshot.hasFriendsBaseline
        let shouldFetchCases = !skipCasesFetch || needsCasesReconcile || !tracker.snapshot.hasCasesBaseline
        if !shouldFetchFriends && !shouldFetchCases {
            return .skipped
        }
        var snapshotChanged = false
        isSyncing = true
        lastSyncStartedAt = Date()
        var finalOutcome: MessageSyncOutcome = .skipped
        defer {
            if syncEpoch == epochAtStart {
                isSyncing = false
                resumeInFlightSyncWaiters(matchingEpoch: epochAtStart, with: finalOutcome)
            } else {
                resumeInFlightSyncWaiters(matchingEpoch: epochAtStart, with: nil)
            }
        }

        let friendsOutcome: Result<[FriendEntry], Error>?
        let casesOutcome: Result<[CaseItem], Error>?
        if shouldFetchFriends && shouldFetchCases {
            async let friendsResult = fetchFriends(using: api, session: session)
            async let casesResult = fetchCases(using: api, session: session, casesProvider: casesProvider)
            let (fetchedFriends, fetchedCases) = await (friendsResult, casesResult)
            friendsOutcome = fetchedFriends
            casesOutcome = fetchedCases
        } else if shouldFetchFriends {
            friendsOutcome = await fetchFriends(using: api, session: session)
            casesOutcome = nil
        } else {
            friendsOutcome = nil
            casesOutcome = await fetchCases(using: api, session: session, casesProvider: casesProvider)
        }

        guard !Task.isCancelled,
              boundUserID == expectedUserID,
              syncEpoch == epochAtStart,
              isInAppTrackingEnabled else {
            return .skipped
        }

        let evaluationNow = Date()
        var hadAnySuccess = false
        var friendsFetchedSuccessfully = false
        var casesFetchedSuccessfully = false
        var friendDetailsHadTransientFailure = false
        var caseDetailsHadTransientFailure = false
        var friendDetailSuccessCount = 0
        var newlyBackedOffFriendCount = 0
        var caseDetailSuccessCount = 0
        var newlyBackedOffCaseCount = 0
        var hasMoreChangedFriends = false
        var hasMoreChangedCases = false
        var routesToNotify: [(route: MessageNotificationRoute, payload: MessageNotificationPayload)] = []
        var notificationIDsToRemove: [String] = []
        var changedFriendIDs: [String] = []
        var friendMap: [String: FriendEntry] = [:]
        var changedCaseIDs: [String] = []

        if let friendsOutcome {
            switch friendsOutcome {
            case .success(let friends):
                hadAnySuccess = true
                friendsFetchedSuccessfully = true
                let result = tracker.reconcileFriendsWithChanges(friends, activeThread: activeThread)
                if result.snapshotChanged {
                    snapshotChanged = true
                }
                for prunedID in result.prunedFriendIDs {
                    friendDetailFailureBackoff.removeValue(forKey: prunedID)
                }
                notificationIDsToRemove.append(
                    contentsOf: result.prunedFriendIDs.flatMap { MessageThreadKey.friend($0).allNotificationIdentifiers }
                )
                let eligibleFriendIDs = Self.filterEligibleIDs(
                    result.changedFriendIDs,
                    backoffMap: friendDetailFailureBackoff,
                    now: evaluationNow
                )
                hasMoreChangedFriends = eligibleFriendIDs.count > Self.maxDetailChecksPerSync
                changedFriendIDs = Array(eligibleFriendIDs.prefix(Self.maxDetailChecksPerSync))
                if !changedFriendIDs.isEmpty {
                    friendMap = Dictionary(uniqueKeysWithValues: friends.map { ($0.friendship_id, $0) })
                }
            case .failure(let error):
                if let apiError = error as? APIErr {
                    onAuthError?(apiError)
                    guard boundUserID == expectedUserID, syncEpoch == epochAtStart, isInAppTrackingEnabled else {
                        return .skipped
                    }
                }
            }
        }

        if let casesOutcome {
            switch casesOutcome {
            case .success(let cases):
                hadAnySuccess = true
                casesFetchedSuccessfully = true
                let result = tracker.reconcileCasesWithChanges(cases, activeThread: activeThread)
                if result.snapshotChanged {
                    snapshotChanged = true
                }
                for prunedID in result.prunedCaseIDs {
                    caseDetailFailureBackoff.removeValue(forKey: prunedID)
                }
                notificationIDsToRemove.append(
                    contentsOf: result.prunedCaseIDs.map { MessageThreadKey.caseThread($0).notificationIdentifier }
                )
                let eligibleCaseIDs = Self.filterEligibleIDs(
                    result.changedCaseIDs,
                    backoffMap: caseDetailFailureBackoff,
                    now: evaluationNow
                )
                hasMoreChangedCases = eligibleCaseIDs.count > Self.maxDetailChecksPerSync
                changedCaseIDs = Array(eligibleCaseIDs.prefix(Self.maxDetailChecksPerSync))
            case .failure(let error):
                if let apiError = error as? APIErr {
                    onAuthError?(apiError)
                    guard boundUserID == expectedUserID, syncEpoch == epochAtStart, isInAppTrackingEnabled else {
                        return .skipped
                    }
                }
            }
        }

        if !changedFriendIDs.isEmpty || !changedCaseIDs.isEmpty {
            async let friendDetailsTask = fetchFriendDetails(
                friendshipIDs: changedFriendIDs,
                using: api,
                session: session
            )
            async let caseDetailsTask = fetchCaseDetails(
                caseIDs: changedCaseIDs,
                using: api,
                session: session
            )
            let (friendDetails, caseDetails) = await (friendDetailsTask, caseDetailsTask)

            guard !Task.isCancelled,
                  boundUserID == expectedUserID,
                  syncEpoch == epochAtStart,
                  isInAppTrackingEnabled else {
                return .skipped
            }

            let failureTimestamp = Date()
            for item in friendDetails {
                switch item.result {
                case .success(let response):
                    friendDetailFailureBackoff.removeValue(forKey: item.friendshipID)
                    friendDetailSuccessCount += 1
                    let outcome = tracker.applyLatestFriendMessageWithChanges(
                        response.messages.last,
                        for: item.friendshipID,
                        lastMessageAt: response.friendship.last_message_at ?? friendMap[item.friendshipID]?.last_message_at,
                        activeThread: activeThread
                    )
                    if outcome.snapshotChanged {
                        snapshotChanged = true
                    }
                    if outcome.shouldNotify {
                        let latest = response.messages.last
                        let route = MessageNotificationRoute(userID: expectedUserID, thread: .friend(item.friendshipID))
                        let payload = MessageNotificationPayload.make(
                            for: route,
                            senderName: latest?.sender_name ?? friendMap[item.friendshipID]?.display_name,
                            messageBody: latest?.body,
                            isRecalled: latest?.recalled ?? false,
                            isDiscreet: effectiveDiscreetFriendMode,
                            serverTimestamp: response.friendship.last_message_at
                                ?? friendMap[item.friendshipID]?.last_message_at
                                ?? latest?.created_at,
                            messageID: latest?.id
                        )
                        routesToNotify.append((route: route, payload: payload))
                    }
                case .failure(let error):
                    if let apiError = error as? APIErr {
                        onAuthError?(apiError)
                        guard boundUserID == expectedUserID, syncEpoch == epochAtStart, isInAppTrackingEnabled else {
                            return .skipped
                        }
                    }
                    if Self.isPersistentDetailFailure(error) {
                        Self.recordPersistentDetailFailure(
                            for: item.friendshipID,
                            in: &friendDetailFailureBackoff,
                            now: failureTimestamp
                        )
                        newlyBackedOffFriendCount += 1
                    } else {
                        friendDetailsHadTransientFailure = true
                    }
                }
            }

            for item in caseDetails {
                switch item.result {
                case .success(let detail):
                    caseDetailFailureBackoff.removeValue(forKey: item.caseID)
                    caseDetailSuccessCount += 1
                    let outcome = tracker.applyCaseDetailWithChanges(detail, activeThread: activeThread)
                    if outcome.snapshotChanged {
                        snapshotChanged = true
                    }
                    if outcome.shouldNotify {
                        let route = MessageNotificationRoute(userID: expectedUserID, thread: .caseThread(item.caseID))
                        let payload = MessageNotificationPayload.make(
                            for: route,
                            isDiscreet: effectiveDiscreetFriendMode,
                            serverTimestamp: detail.caseItem.updated_at,
                            messageID: tracker.snapshot.lastNotifiedCaseMessageID[item.caseID]
                        )
                        routesToNotify.append((route: route, payload: payload))
                    }
                case .failure(let error):
                    if let apiError = error as? APIErr {
                        onAuthError?(apiError)
                        guard boundUserID == expectedUserID, syncEpoch == epochAtStart, isInAppTrackingEnabled else {
                            return .skipped
                        }
                    }
                    if Self.isPersistentDetailFailure(error) {
                        Self.recordPersistentDetailFailure(
                            for: item.caseID,
                            in: &caseDetailFailureBackoff,
                            now: failureTimestamp
                        )
                        newlyBackedOffCaseCount += 1
                    } else {
                        caseDetailsHadTransientFailure = true
                    }
                }
            }
        }

        guard !Task.isCancelled,
              boundUserID == expectedUserID,
              syncEpoch == epochAtStart,
              isInAppTrackingEnabled else {
            return .skipped
        }

        let reconciledFriends = friendsFetchedSuccessfully
            && !friendDetailsHadTransientFailure
            && !hasMoreChangedFriends
            && friendsReconcileEpoch == reconcileEpochAtStart
        if reconciledFriends {
            needsFriendsReconcile = false
        }
        let reconciledCases = casesFetchedSuccessfully
            && !caseDetailsHadTransientFailure
            && !hasMoreChangedCases
            && casesReconcileEpoch == casesReconcileEpochAtStart
        if reconciledCases {
            needsCasesReconcile = false
        }
        syncObservedReconcileState()
        let madeForwardFriendsPagination = friendsFetchedSuccessfully
            && hasMoreChangedFriends
            && (friendDetailSuccessCount > 0 || newlyBackedOffFriendCount > 0)
        let madeForwardCasesPagination = casesFetchedSuccessfully
            && hasMoreChangedCases
            && (caseDetailSuccessCount > 0 || newlyBackedOffCaseCount > 0)
        let friendsFailed = shouldFetchFriends && (!friendsFetchedSuccessfully || friendDetailsHadTransientFailure)

        if snapshotChanged {
            trackerMutationVersion &+= 1
            persistSnapshot(tracker.snapshot, for: expectedUserID)
        }
        applyUnreadFriendIDs(tracker.unreadFriendIDs)
        applyUnreadCaseIDs(tracker.unreadCaseIDs)

        if !notificationIDsToRemove.isEmpty {
            await removeNotificationsHandler(notificationIDsToRemove)
        }

        let badgeCount = totalUnreadCount
        for entry in routesToNotify {
            await presentIncomingNotification(route: entry.route, payload: entry.payload, badgeCount: badgeCount)
        }
        if isEnabled {
            await syncBadgeCount(badgeCount, force: false)
        }

        finalOutcome = MessageSyncOutcome(
            hadAnySuccess: hadAnySuccess,
            reconciledFriends: reconciledFriends,
            hasMoreChangedFriends: madeForwardFriendsPagination,
            hasMoreChangedCases: madeForwardCasesPagination,
            failed: !hadAnySuccess || friendsFailed
        )
        return finalOutcome
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        let requestID = notification.request.identifier
        let route = MessageNotificationRoute(userInfo: notification.request.content.userInfo)
        return await MainActor.run {
            if let route {
                guard route.userID == self.boundUserID else {
                    return []
                }
                if self.activeThread == route.thread {
                    return []
                }
                if UIApplication.shared.applicationState == .active {
                    return [.list, .badge]
                }
                return isSoundEnabled ? [.banner, .list, .sound, .badge] : [.banner, .list, .badge]
            }
            if requestID == AppState.dailyReminderIdentifier {
                return [.banner, .list, .sound]
            }
            return [.banner, .list, .sound]
        }
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse
    ) async {
        let userInfo = response.notification.request.content.userInfo
        guard let route = MessageNotificationRoute(userInfo: userInfo) else {
            return
        }
        switch response.actionIdentifier {
        case UNNotificationDefaultActionIdentifier:
            await MainActor.run {
                self.dismissBanner()
                self.pendingRoute = route
            }
        case Self.markReadActionIdentifier:
            let serverTimestamp = userInfo[MessageNotificationRoute.serverTimestampKey] as? String
            let messageID = userInfo[MessageNotificationRoute.messageIDKey] as? String
            await self.handleMarkReadAction(
                route: route,
                serverTimestamp: serverTimestamp,
                messageID: messageID
            )
        case Self.replyActionIdentifier:
            guard let textResponse = response as? UNTextInputNotificationResponse else { return }
            let replyText = textResponse.userText
            await self.handleQuickReplyAction(route: route, text: replyText)
        default:
            return
        }
    }

    private func performBackgroundRefresh() async -> Bool {
        switch SharedStore.loadWithStatus() {
        case .interactionNotAllowed:
            submitBackgroundRefreshRequest()
            return true
        case .notFound:
            cancelBackgroundRefresh()
            return true
        case .loaded(let session):
            guard session.role == "student" else {
                cancelBackgroundRefresh()
                return true
            }
            guard !Task.isCancelled else { return false }
            await bindSessionAsync(session)
            guard !Task.isCancelled else { return false }
            await refreshAuthorizationState(for: session.userID)
            guard !Task.isCancelled else { return false }
            guard isEnabled else {
                cancelBackgroundRefresh()
                return true
            }
            scheduleBackgroundRefreshIfNeeded(for: session)
            var hitAuthTermination = false
            let outcome = await syncNow(
                using: APIClient.shared,
                session: session,
                force: true,
                onAuthError: { [weak self] apiError in
                    let isFatalAuth: Bool
                    if case .server(401, _) = apiError {
                        isFatalAuth = true
                    } else {
                        isFatalAuth = APIClient.isAccountDisabledError(apiError)
                    }
                    if isFatalAuth {
                        hitAuthTermination = true
                        self?.cancelBackgroundRefresh()
                    }
                }
            )
            if hitAuthTermination {
                cancelBackgroundRefresh()
                return false
            }
            guard !Task.isCancelled else {
                return false
            }
            await flushPendingSnapshotAsync()
            return outcome.hadAnySuccess
        }
    }

    private func fetchFriends(using api: APIClient, session: AuthSession) async -> Result<[FriendEntry], Error> {
        do {
            let entries = try await api.listFriends(for: session)
            return .success(entries)
        } catch {
            return .failure(error)
        }
    }

    private func fetchCases(
        using api: APIClient,
        session: AuthSession,
        casesProvider: (@MainActor () async throws -> [CaseItem])?
    ) async -> Result<[CaseItem], Error> {
        do {
            let items: [CaseItem]
            if let casesProvider {
                items = try await casesProvider()
            } else {
                items = try await api.listCases(for: session)
            }
            return .success(items)
        } catch {
            return .failure(error)
        }
    }

    private func fetchFriendDetails(
        friendshipIDs: [String],
        using api: APIClient,
        session: AuthSession
    ) async -> [(friendshipID: String, result: Result<FriendMessagesResponse, Error>)] {
        guard !friendshipIDs.isEmpty else { return [] }
        return await withTaskGroup(
            of: (String, Result<FriendMessagesResponse, Error>).self,
            returning: [(friendshipID: String, result: Result<FriendMessagesResponse, Error>)].self
        ) { group in
            for friendshipID in friendshipIDs {
                group.addTask {
                    do {
                        let response = try await api.listFriendMessages(
                            friendshipID: friendshipID,
                            limit: 1,
                            for: session
                        )
                        return (friendshipID, .success(response))
                    } catch {
                        return (friendshipID, .failure(error))
                    }
                }
            }
            var results: [(friendshipID: String, result: Result<FriendMessagesResponse, Error>)] = []
            results.reserveCapacity(friendshipIDs.count)
            for await item in group {
                results.append((friendshipID: item.0, result: item.1))
            }
            return results
        }
    }

    private func fetchCaseDetails(
        caseIDs: [String],
        using api: APIClient,
        session: AuthSession
    ) async -> [(caseID: String, result: Result<CaseDetail, Error>)] {
        guard !caseIDs.isEmpty else { return [] }
        return await withTaskGroup(
            of: (String, Result<CaseDetail, Error>).self,
            returning: [(caseID: String, result: Result<CaseDetail, Error>)].self
        ) { group in
            for caseID in caseIDs {
                group.addTask {
                    do {
                        let detail = try await api.caseDetail(id: caseID, for: session)
                        return (caseID, .success(detail))
                    } catch {
                        return (caseID, .failure(error))
                    }
                }
            }
            var results: [(caseID: String, result: Result<CaseDetail, Error>)] = []
            results.reserveCapacity(caseIDs.count)
            for await item in group {
                results.append((caseID: item.0, result: item.1))
            }
            return results
        }
    }

    private func syncBadgeCount(_ count: Int, force: Bool) async {
        let clamped = max(0, count)
        if !force && lastAppliedBadgeCount == clamped && badgeSyncTask == nil {
            return
        }
        badgeSyncEpoch &+= 1
        let epoch = badgeSyncEpoch
        badgeSyncTask?.cancel()
        let task = Task { @MainActor [weak self] in
            do {
                try await UNUserNotificationCenter.current().setBadgeCount(clamped)
                guard !Task.isCancelled, let self, self.badgeSyncEpoch == epoch else { return }
                self.lastAppliedBadgeCount = clamped
            } catch {
                return
            }
        }
        badgeSyncTask = task
        await task.value
        if badgeSyncEpoch == epoch {
            badgeSyncTask = nil
        }
    }

    private func snapshotKey(for userID: String) -> String {
        "keben.msg.snapshot.\(userID)"
    }

    nonisolated private static let hexLookupTable: [UInt8] = Array("0123456789abcdef".utf8)
    nonisolated private static let hashedSuffixCache = OSAllocatedUnfairLock<[String: String]>(initialState: [:])
    nonisolated private static let maxHashedSuffixCacheEntries = 64

    nonisolated static func hashedPreferenceKeySuffix(for userID: String) -> String {
        if let cached = hashedSuffixCache.withLock({ $0[userID] }) {
            return cached
        }
        let digest = SHA256.hash(data: Data(userID.utf8))
        var utf8Bytes: [UInt8] = []
        utf8Bytes.reserveCapacity(64)
        let table = hexLookupTable
        for byte in digest {
            utf8Bytes.append(table[Int(byte >> 4)])
            utf8Bytes.append(table[Int(byte & 0x0F)])
        }
        let hexString = String(decoding: utf8Bytes, as: UTF8.self)
        hashedSuffixCache.withLock { cache in
            if cache.count >= maxHashedSuffixCacheEntries {
                cache.removeAll(keepingCapacity: true)
            }
            cache[userID] = hexString
        }
        return hexString
    }

    nonisolated private static func isSHA256HexDigest(_ value: String) -> Bool {
        guard value.utf8.count == 64 else { return false }
        return value.utf8.allSatisfy { byte in
            (byte >= 48 && byte <= 57) || (byte >= 97 && byte <= 102)
        }
    }

    private func legacyEnabledPreferenceKey(for userID: String) -> String {
        "keben.msg.enabled.\(userID)"
    }

    private func legacyPromptedInContextKey(for userID: String) -> String {
        "keben.msg.prompted.\(userID)"
    }

    private func enabledPreferenceKey(for userID: String) -> String {
        "keben.msg.enabled.\(Self.hashedPreferenceKeySuffix(for: userID))"
    }

    private func promptedInContextKey(for userID: String) -> String {
        "keben.msg.prompted.\(Self.hashedPreferenceKeySuffix(for: userID))"
    }

    private func migrateLegacyPreferenceKeys() {
        let prefixes = ["keben.msg.enabled.", "keben.msg.prompted."]
        let existingKeys = Array(defaults.dictionaryRepresentation().keys)
        for key in existingKeys {
            for prefix in prefixes where key.hasPrefix(prefix) {
                let suffix = String(key.dropFirst(prefix.count))
                guard !suffix.isEmpty, !Self.isSHA256HexDigest(suffix) else {
                    continue
                }
                let hashedKey = "\(prefix)\(Self.hashedPreferenceKeySuffix(for: suffix))"
                if defaults.object(forKey: hashedKey) == nil,
                   let legacyValue = defaults.object(forKey: key) {
                    defaults.set(legacyValue, forKey: hashedKey)
                }
                defaults.removeObject(forKey: key)
            }
        }
    }

    func flushPendingSnapshotAsync() async {
        persistGeneration &+= 1
        let generation = persistGeneration
        persistTask?.cancel()
        persistTask = nil
        guard let snapshot = pendingPersistSnapshot,
              let userID = pendingPersistUserID else {
            await snapshotWriter.drainAsync()
            return
        }
        pendingPersistSnapshot = nil
        pendingPersistUserID = nil
        let legacyKey = snapshotKey(for: userID)
        let writer = snapshotWriter
        await Task.detached(priority: .utility) {
            if let encoded = try? SharedJSONCodec.persistence.encode(snapshot) {
                await writer.writeIfLatestAsync(
                    encoded,
                    forUserID: userID,
                    legacyKey: legacyKey,
                    generation: generation
                )
            } else {
                await writer.drainAsync()
            }
        }.value
    }

    func flushPendingSnapshot(synchronous: Bool = false) {
        persistGeneration &+= 1
        let generation = persistGeneration
        persistTask?.cancel()
        persistTask = nil
        guard let snapshot = pendingPersistSnapshot,
              let userID = pendingPersistUserID else {
            if synchronous {
                snapshotWriter.drain()
            }
            return
        }
        pendingPersistSnapshot = nil
        pendingPersistUserID = nil
        let legacyKey = snapshotKey(for: userID)
        if synchronous {
            if let data = try? SharedJSONCodec.encodeOnMainActor(snapshot) {
                snapshotWriter.writeIfLatest(
                    data,
                    forUserID: userID,
                    legacyKey: legacyKey,
                    generation: generation,
                    synchronous: true
                )
            } else {
                snapshotWriter.drain()
            }
            return
        }
        let writer = snapshotWriter
        let taskIDBox = NotificationBackgroundTaskBox()
        let startedTaskID = UIApplication.shared.beginBackgroundTask(withName: "NotificationSnapshotFlush") {
            let expiredID = taskIDBox.claimForEnd(expired: true)
            if expiredID != .invalid {
                UIApplication.shared.endBackgroundTask(expiredID)
            }
        }
        if !taskIDBox.store(startedTaskID), startedTaskID != .invalid {
            UIApplication.shared.endBackgroundTask(startedTaskID)
        }
        Task.detached(priority: .utility) {
            if let encoded = try? SharedJSONCodec.persistence.encode(snapshot) {
                await writer.writeIfLatestAsync(
                    encoded,
                    forUserID: userID,
                    legacyKey: legacyKey,
                    generation: generation
                )
            }
            let finishedID = taskIDBox.claimForEnd()
            if finishedID != .invalid {
                await MainActor.run {
                    UIApplication.shared.endBackgroundTask(finishedID)
                }
            }
        }
    }

    private func cancelPendingPersist() {
        persistGeneration &+= 1
        persistTask?.cancel()
        persistTask = nil
        pendingPersistSnapshot = nil
        pendingPersistUserID = nil
    }

    private func loadSnapshot(for userID: String) -> MessageNotificationSnapshot {
        guard let data = snapshotWriter.readData(forUserID: userID, legacyKey: snapshotKey(for: userID)),
              let decoded = try? SharedJSONCodec.decodeOnMainActor(MessageNotificationSnapshot.self, from: data) else {
            return MessageNotificationSnapshot()
        }
        return decoded
    }

    private func persistSnapshot(_ snapshot: MessageNotificationSnapshot, for userID: String) {
        persistGeneration &+= 1
        let generation = persistGeneration
        pendingPersistSnapshot = snapshot
        pendingPersistUserID = userID
        persistTask?.cancel()
        let writer = snapshotWriter
        let legacyKey = snapshotKey(for: userID)
        persistTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled, let self else { return }
            guard self.persistGeneration == generation,
                  let pending = self.pendingPersistSnapshot,
                  let targetUserID = self.pendingPersistUserID,
                  targetUserID == userID,
                  self.boundUserID == userID else {
                return
            }
            let encoded = await Task.detached(priority: .utility) {
                try? SharedJSONCodec.persistence.encode(pending)
            }.value
            if let encoded {
                await writer.writeIfLatestAsync(
                    encoded,
                    forUserID: targetUserID,
                    legacyKey: legacyKey,
                    generation: generation
                )
            }
            guard !Task.isCancelled,
                  self.persistGeneration == generation,
                  self.boundUserID == targetUserID else {
                return
            }
            self.pendingPersistSnapshot = nil
            self.pendingPersistUserID = nil
        }
    }

    private func deleteSnapshot(for userID: String) {
        persistGeneration &+= 1
        snapshotWriter.removeIfLatest(
            forUserID: userID,
            legacyKey: snapshotKey(for: userID),
            generation: persistGeneration
        )
    }

    private func readEnabledPreference(for userID: String) -> Bool? {
        let key = enabledPreferenceKey(for: userID)
        let legacyKey = legacyEnabledPreferenceKey(for: userID)
        if defaults.object(forKey: key) != nil {
            if legacyKey != key && defaults.object(forKey: legacyKey) != nil {
                defaults.removeObject(forKey: legacyKey)
            }
            return defaults.bool(forKey: key)
        }
        if legacyKey != key, defaults.object(forKey: legacyKey) != nil {
            let legacyValue = defaults.bool(forKey: legacyKey)
            defaults.set(legacyValue, forKey: key)
            defaults.removeObject(forKey: legacyKey)
            return legacyValue
        }
        return nil
    }

    private func writeEnabledPreference(_ enabled: Bool, for userID: String) {
        let key = enabledPreferenceKey(for: userID)
        let legacyKey = legacyEnabledPreferenceKey(for: userID)
        defaults.set(enabled, forKey: key)
        if legacyKey != key {
            defaults.removeObject(forKey: legacyKey)
        }
    }

    private func hasPromptedInContext(for userID: String) -> Bool {
        let key = promptedInContextKey(for: userID)
        let legacyKey = legacyPromptedInContextKey(for: userID)
        if defaults.object(forKey: key) != nil {
            if legacyKey != key && defaults.object(forKey: legacyKey) != nil {
                defaults.removeObject(forKey: legacyKey)
            }
            return defaults.bool(forKey: key)
        }
        if legacyKey != key, defaults.object(forKey: legacyKey) != nil {
            let legacyValue = defaults.bool(forKey: legacyKey)
            defaults.set(legacyValue, forKey: key)
            defaults.removeObject(forKey: legacyKey)
            return legacyValue
        }
        return false
    }

    private func markPromptedInContext(for userID: String) {
        let key = promptedInContextKey(for: userID)
        let legacyKey = legacyPromptedInContextKey(for: userID)
        defaults.set(true, forKey: key)
        if legacyKey != key {
            defaults.removeObject(forKey: legacyKey)
        }
    }

    private func deletePersistedState(for userID: String) {
        persistGeneration &+= 1
        snapshotWriter.removeIfLatest(
            forUserID: userID,
            legacyKey: snapshotKey(for: userID),
            generation: persistGeneration
        )
        defaults.removeObject(forKey: enabledPreferenceKey(for: userID))
        defaults.removeObject(forKey: promptedInContextKey(for: userID))
        defaults.removeObject(forKey: legacyEnabledPreferenceKey(for: userID))
        defaults.removeObject(forKey: legacyPromptedInContextKey(for: userID))
    }

    nonisolated static func authorizationStatus() async -> UNAuthorizationStatus {
        let settings = await UNUserNotificationCenter.current().notificationSettings()
        return settings.authorizationStatus
    }

    nonisolated private static func isAuthorizedStatus(_ status: UNAuthorizationStatus) -> Bool {
        switch status {
        case .authorized, .provisional, .ephemeral:
            return true
        case .notDetermined, .denied:
            return false
        @unknown default:
            return false
        }
    }

    nonisolated static func isAuthorized() async -> Bool {
        isAuthorizedStatus(await authorizationStatus())
    }

    nonisolated static func requestAuthorization() async -> Bool {
        let center = UNUserNotificationCenter.current()
        let settings = await center.notificationSettings()
        switch settings.authorizationStatus {
        case .authorized, .provisional, .ephemeral:
            return true
        case .notDetermined:
            return (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) ?? false
        case .denied:
            return false
        @unknown default:
            return false
        }
    }

    private func presentIncomingNotification(
        route: MessageNotificationRoute,
        payload: MessageNotificationPayload,
        badgeCount: Int
    ) async {
        if UIApplication.shared.applicationState == .active {
            if activeThread != route.thread {
                let bannerTitle = payload.title.isEmpty ? "Kề Bên" : payload.title
                let initialSource = payload.title.trimmingCharacters(in: .whitespacesAndNewlines)
                let initial = initialSource.first.map { String($0).uppercased() } ?? ""
                showInAppBanner(InAppMessageBanner(
                    id: UUID(),
                    route: route,
                    title: bannerTitle,
                    body: payload.body,
                    avatarInitial: initial,
                    isFriend: route.thread.kindRawValue == "friend",
                    createdAt: Date(),
                    messageID: payload.userInfo[MessageNotificationRoute.messageIDKey]
                ))
                NotificationSoundPlayer.shared.play(.inAppNotify, respectPreference: isSoundEnabled)
                incomingImpactGenerator.impactOccurred()
                incomingImpactGenerator.prepare()
            }
            if isEnabled {
                await deliverNotificationHandler(payload, badgeCount, false)
            }
        } else if isEnabled {
            await deliverNotificationHandler(payload, badgeCount, isSoundEnabled)
        }
    }

    private func showInAppBanner(_ banner: InAppMessageBanner) {
        bannerDismissTask?.cancel()
        activeBanner = banner
        AccessibilityNotification.Announcement("\(banner.title): \(banner.body)").post()
        let bannerID = banner.id
        bannerDismissTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(4.5))
            guard !Task.isCancelled, let self, self.activeBanner?.id == bannerID else { return }
            self.activeBanner = nil
        }
    }

    func handleMarkReadAction(
        route: MessageNotificationRoute,
        serverTimestamp: String? = nil,
        messageID: String? = nil,
        sessionOverride: AuthSession? = nil
    ) async {
        let wasUnbound = boundUserID == nil
        var resolvedSession = sessionOverride
        if wasUnbound {
            if resolvedSession == nil {
                resolvedSession = SharedStore.load()
            }
            if let stored = resolvedSession {
                await bindSessionAsync(stored)
            }
        }
        guard boundUserID == route.userID else {
            if isPasscodeLocked {
                dismissBanner()
                await removeNotificationsHandler([route.thread.notificationIdentifier])
            }
            return
        }
        if isPasscodeLocked || (wasUnbound && (resolvedSession?.hasPasscode ?? true)) {
            dismissBanner()
            await removeNotificationsHandler([route.thread.notificationIdentifier])
            return
        }
        switch route.thread {
        case .friend(let friendshipID):
            let existingWatermark = tracker.snapshot.friendLastMessageAt[friendshipID]
            let existingMessageID = tracker.snapshot.lastNotifiedFriendMessageID[friendshipID]
            let resolvedMessageID: String?
            if existingMessageID == nil
                || existingWatermark == nil
                || MessageNotificationTracker.isNewerTimestamp(serverTimestamp, than: existingWatermark) {
                resolvedMessageID = messageID
            } else {
                resolvedMessageID = nil
            }
            _ = applyMarkFriendSeen(
                friendshipID: friendshipID,
                lastMessageAt: serverTimestamp,
                latestMessageID: resolvedMessageID
            )
        case .caseThread(let caseID):
            let existingWatermark = tracker.snapshot.caseUpdatedAt[caseID]
            let isAtLeastCurrent = existingWatermark == nil
                || serverTimestamp == nil
                || !MessageNotificationTracker.isNewerTimestamp(existingWatermark, than: serverTimestamp)
            let resolvedMessageID = isAtLeastCurrent
                ? (messageID ?? tracker.snapshot.lastNotifiedCaseMessageID[caseID])
                : nil
            _ = applyMarkCaseSeen(
                caseID: caseID,
                updatedAt: serverTimestamp,
                latestIncomingMessageID: resolvedMessageID
            )
        }
        if activeBanner?.route.thread == route.thread {
            dismissBanner()
        }
        flushPendingSnapshot(synchronous: false)
        if wasUnbound {
            await refreshAuthorizationState(for: route.userID)
        }
        await removeNotificationsHandler(route.thread.allNotificationIdentifiers)
        await syncBadgeCount(isEnabled ? totalUnreadCount : 0, force: false)
    }

    static func makeLockedQuickReplyPayload(for route: MessageNotificationRoute) -> MessageNotificationPayload {
        MessageNotificationPayload(
            identifier: route.thread.replyLockedNotificationIdentifier,
            threadIdentifier: route.thread.notificationIdentifier,
            categoryIdentifier: discreetMessageCategoryIdentifier,
            title: "",
            body: "Mở Kề Bên và nhập mã khóa để trả lời tin nhắn.",
            userInfo: route.userInfo
        )
    }

    private func canDeliverLockedReplyFeedback(for userID: String) async -> Bool {
        if isEnabled {
            return true
        }
        guard readEnabledPreference(for: userID) != false else {
            return false
        }
        return Self.isAuthorizedStatus(await authorizationStatusHandler())
    }

    private func handleLockedQuickReply(
        for route: MessageNotificationRoute,
        allowFeedback: Bool
    ) async {
        dismissBanner()
        await removeNotificationsHandler([route.thread.notificationIdentifier])
        guard allowFeedback, boundUserID == route.userID else { return }
        guard await canDeliverLockedReplyFeedback(for: route.userID) else { return }
        guard boundUserID == route.userID else { return }
        let lockedPayload = Self.makeLockedQuickReplyPayload(for: route)
        await deliverNotificationHandler(lockedPayload, totalUnreadCount, false)
    }

    func handleQuickReplyAction(
        route: MessageNotificationRoute,
        text: String,
        api: APIClient = .shared,
        sessionOverride: AuthSession? = nil
    ) async {
        guard case .friend(let friendshipID) = route.thread else { return }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }

        let wasUnbound = boundUserID == nil
        var resolvedAuth: AuthSession?
        if let sessionOverride, sessionOverride.userID == route.userID {
            resolvedAuth = sessionOverride
        } else if wasUnbound || !isPasscodeLocked {
            if let loaded = SharedStore.load(), loaded.userID == route.userID {
                resolvedAuth = loaded
            }
        }
        if wasUnbound, let auth = resolvedAuth {
            await bindSessionAsync(auth)
        }

        if isPasscodeLocked || (wasUnbound && (resolvedAuth?.hasPasscode ?? true)) {
            await handleLockedQuickReply(for: route, allowFeedback: boundUserID == route.userID)
            return
        }

        guard let auth = resolvedAuth, boundUserID == route.userID else { return }

        let bgTaskBox = NotificationBackgroundTaskBox()
        let startedTaskID = UIApplication.shared.beginBackgroundTask(withName: "KebenQuickReply") {
            let expiredID = bgTaskBox.claimForEnd(expired: true)
            if expiredID != .invalid {
                UIApplication.shared.endBackgroundTask(expiredID)
            }
        }
        if !bgTaskBox.store(startedTaskID), startedTaskID != .invalid {
            UIApplication.shared.endBackgroundTask(startedTaskID)
        }
        defer {
            let finishedID = bgTaskBox.claimForEnd()
            if finishedID != .invalid {
                UIApplication.shared.endBackgroundTask(finishedID)
            }
        }

        do {
            let sent = try await api.sendFriendMessage(
                friendshipID: friendshipID,
                body: trimmed,
                for: auth
            )
            if boundUserID == route.userID {
                _ = applyMarkFriendSeen(
                    friendshipID: friendshipID,
                    lastMessageAt: sent.created_at,
                    latestMessageID: sent.id
                )
                if activeBanner?.route.thread == route.thread {
                    dismissBanner()
                }
                flushPendingSnapshot(synchronous: false)
                if wasUnbound {
                    await refreshAuthorizationState(for: route.userID)
                }
            }
            await removeNotificationsHandler(route.thread.allNotificationIdentifiers)
            if boundUserID == route.userID {
                await syncBadgeCount(isEnabled ? totalUnreadCount : 0, force: false)
            }
        } catch {
            if boundUserID == route.userID && isEnabled {
                let failurePayload = MessageNotificationPayload(
                    identifier: route.thread.replyErrorNotificationIdentifier,
                    threadIdentifier: route.thread.notificationIdentifier,
                    categoryIdentifier: Self.discreetMessageCategoryIdentifier,
                    title: "",
                    body: "Không gửi được trả lời nhanh. Mở Kề Bên để thử lại.",
                    userInfo: route.userInfo
                )
                await deliverNotificationHandler(failurePayload, totalUnreadCount, false)
            }
        }
    }

    nonisolated private static func deliver(
        payload: MessageNotificationPayload,
        badgeCount: Int,
        soundEnabled: Bool = true
    ) async {
        let content = UNMutableNotificationContent()
        content.title = payload.title
        content.body = payload.body
        if soundEnabled {
            content.sound = UNNotificationSound(named: UNNotificationSoundName(notificationSoundFileName))
        }
        content.threadIdentifier = payload.threadIdentifier
        content.categoryIdentifier = payload.categoryIdentifier
        content.interruptionLevel = .active
        content.userInfo = payload.userInfo
        if badgeCount > 0 {
            content.badge = NSNumber(value: badgeCount)
        }
        let request = UNNotificationRequest(
            identifier: payload.identifier,
            content: content,
            trigger: nil
        )
        try? await UNUserNotificationCenter.current().add(request)
    }

    nonisolated private static func removeMessageNotifications(withIdentifiers identifiers: [String]) async {
        guard !identifiers.isEmpty else { return }
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: identifiers)
        center.removeDeliveredNotifications(withIdentifiers: identifiers)
    }

    nonisolated static func isInteractiveNotificationCategory(_ categoryIdentifier: String) -> Bool {
        categoryIdentifier == messageCategoryIdentifier || categoryIdentifier == caseCategoryIdentifier
    }

    nonisolated private static func removeNotifications(matchingCategories categories: Set<String>) async {
        guard !categories.isEmpty else { return }
        let center = UNUserNotificationCenter.current()
        let pending = await center.pendingNotificationRequests()
        let pendingMatchingIDs = pending
            .filter { categories.contains($0.content.categoryIdentifier) }
            .map(\.identifier)
        if !pendingMatchingIDs.isEmpty {
            center.removePendingNotificationRequests(withIdentifiers: pendingMatchingIDs)
        }

        let delivered = await center.deliveredNotifications()
        let deliveredMatchingIDs = delivered
            .filter { categories.contains($0.request.content.categoryIdentifier) }
            .map(\.request.identifier)
        if !deliveredMatchingIDs.isEmpty {
            center.removeDeliveredNotifications(withIdentifiers: deliveredMatchingIDs)
        }
    }

    nonisolated private static func removeAllMessageNotifications() async {
        let center = UNUserNotificationCenter.current()
        let pending = await center.pendingNotificationRequests()
        let pendingMessageIDs = pending
            .map(\.identifier)
            .filter { $0.hasPrefix(messageNotificationPrefix) }
        if !pendingMessageIDs.isEmpty {
            center.removePendingNotificationRequests(withIdentifiers: pendingMessageIDs)
        }

        let delivered = await center.deliveredNotifications()
        let deliveredMessageIDs = delivered
            .map(\.request.identifier)
            .filter { $0.hasPrefix(messageNotificationPrefix) }
        if !deliveredMessageIDs.isEmpty {
            center.removeDeliveredNotifications(withIdentifiers: deliveredMessageIDs)
        }
    }
}

private final class NotificationSnapshotWriter: @unchecked Sendable {
    private static let legacySnapshotPrefix = "keben.msg.snapshot."

    private let defaults: UserDefaults
    private let directoryURL: URL
    private let ioQueue = DispatchQueue(label: "keben.notifications.snapshot", qos: .utility)
    private let generationLock = OSAllocatedUnfairLock(initialState: [String: UInt64]())

    init(defaults: UserDefaults, directoryURL: URL) {
        self.defaults = defaults
        self.directoryURL = directoryURL
    }

    func drain() {
        ioQueue.sync {}
    }

    func drainAsync() async {
        await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
            ioQueue.async {
                continuation.resume()
            }
        }
    }

    func readData(forUserID userID: String, legacyKey: String) -> Data? {
        ioQueue.sync {
            readDataLocked(forUserID: userID, legacyKey: legacyKey)
        }
    }

    func readDataAsync(forUserID userID: String, legacyKey: String) async -> Data? {
        await withCheckedContinuation { continuation in
            ioQueue.async { [self] in
                continuation.resume(returning: self.readDataLocked(forUserID: userID, legacyKey: legacyKey))
            }
        }
    }

    func readSnapshotAsync(forUserID userID: String, legacyKey: String) async -> MessageNotificationSnapshot? {
        await withCheckedContinuation { continuation in
            ioQueue.async { [self] in
                guard let data = self.readDataLocked(forUserID: userID, legacyKey: legacyKey) else {
                    continuation.resume(returning: nil)
                    return
                }
                let decoded = try? SharedJSONCodec.persistence.decode(MessageNotificationSnapshot.self, from: data)
                continuation.resume(returning: decoded)
            }
        }
    }

    private func readDataLocked(forUserID userID: String, legacyKey: String) -> Data? {
        let targetURL = snapshotFileURL(forUserID: userID)
        if let fileData = try? Data(contentsOf: targetURL) {
            defaults.removeObject(forKey: legacyKey)
            return fileData
        }
        guard let legacyData = defaults.data(forKey: legacyKey) else {
            return nil
        }
        if writeProtectedFile(legacyData, to: targetURL) {
            defaults.removeObject(forKey: legacyKey)
        }
        return legacyData
    }

    func writeIfLatest(
        _ data: Data,
        forUserID userID: String,
        legacyKey: String,
        generation: UInt64,
        synchronous: Bool = false
    ) {
        guard recordIfLatest(generation: generation, forUserID: userID) else {
            return
        }
        let performWrite: @Sendable () -> Void = { [self] in
            self.performWriteIfLatest(data, forUserID: userID, legacyKey: legacyKey, generation: generation)
        }
        if synchronous {
            ioQueue.sync(execute: performWrite)
        } else {
            ioQueue.async(execute: performWrite)
        }
    }

    func writeIfLatestAsync(
        _ data: Data,
        forUserID userID: String,
        legacyKey: String,
        generation: UInt64
    ) async {
        guard recordIfLatest(generation: generation, forUserID: userID) else {
            return
        }
        await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
            ioQueue.async { [self] in
                defer { continuation.resume() }
                self.performWriteIfLatest(data, forUserID: userID, legacyKey: legacyKey, generation: generation)
            }
        }
    }

    private func performWriteIfLatest(
        _ data: Data,
        forUserID userID: String,
        legacyKey: String,
        generation: UInt64
    ) {
        guard isStillLatest(generation: generation, forUserID: userID) else {
            return
        }
        let targetURL = snapshotFileURL(forUserID: userID)
        if writeProtectedFile(data, to: targetURL) {
            defaults.removeObject(forKey: legacyKey)
        }
    }

    func removeIfLatest(forUserID userID: String, legacyKey: String, generation: UInt64) {
        guard recordIfLatest(generation: generation, forUserID: userID) else {
            return
        }
        ioQueue.async { [self] in
            guard self.isStillLatest(generation: generation, forUserID: userID) else {
                return
            }
            try? FileManager.default.removeItem(at: self.snapshotFileURL(forUserID: userID))
            self.defaults.removeObject(forKey: legacyKey)
        }
    }

    func migrateLegacyUserDefaultsSnapshotsAsync(completionMarkerKey: String? = nil) {
        ioQueue.async { [self] in
            let keys = self.defaults.dictionaryRepresentation().keys.filter {
                $0.hasPrefix(Self.legacySnapshotPrefix)
            }
            var allMigrated = true
            for key in keys {
                let userID = String(key.dropFirst(Self.legacySnapshotPrefix.count))
                guard !userID.isEmpty else {
                    self.defaults.removeObject(forKey: key)
                    continue
                }
                guard let legacyData = self.defaults.data(forKey: key) else {
                    self.defaults.removeObject(forKey: key)
                    continue
                }
                if self.hasRecordedGeneration(forUserID: userID) {
                    self.defaults.removeObject(forKey: key)
                    continue
                }
                let targetURL = self.snapshotFileURL(forUserID: userID)
                if FileManager.default.fileExists(atPath: targetURL.path) {
                    self.defaults.removeObject(forKey: key)
                    continue
                }
                if self.writeProtectedFile(legacyData, to: targetURL) {
                    self.defaults.removeObject(forKey: key)
                } else {
                    allMigrated = false
                }
            }
            if allMigrated, let completionMarkerKey {
                self.defaults.set(true, forKey: completionMarkerKey)
            }
        }
    }

    private func hasRecordedGeneration(forUserID userID: String) -> Bool {
        generationLock.withLock { latestByUser in
            latestByUser[userID] != nil
        }
    }

    private func recordIfLatest(generation: UInt64, forUserID userID: String) -> Bool {
        generationLock.withLock { latestByUser in
            if let current = latestByUser[userID], generation < current {
                return false
            }
            latestByUser[userID] = generation
            return true
        }
    }

    private func isStillLatest(generation: UInt64, forUserID userID: String) -> Bool {
        generationLock.withLock { latestByUser in
            guard let current = latestByUser[userID] else { return true }
            return generation >= current
        }
    }

    private func snapshotFileURL(forUserID userID: String) -> URL {
        let hashHex = MessageNotificationCenter.hashedPreferenceKeySuffix(for: userID)
        return directoryURL.appendingPathComponent("snapshot-\(hashHex).json", isDirectory: false)
    }

    private func ensureDirectoryProtected() -> Bool {
        let manager = FileManager.default
        let attributes: [FileAttributeKey: Any] = [
            .protectionKey: FileProtectionType.complete
        ]
        if !manager.fileExists(atPath: directoryURL.path) {
            do {
                try manager.createDirectory(
                    at: directoryURL,
                    withIntermediateDirectories: true,
                    attributes: attributes
                )
            } catch {
                return false
            }
        }
        try? manager.setAttributes(attributes, ofItemAtPath: directoryURL.path)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        var mutableDirectory = directoryURL
        try? mutableDirectory.setResourceValues(values)
        return true
    }

    private func writeProtectedFile(_ data: Data, to fileURL: URL) -> Bool {
        guard ensureDirectoryProtected() else { return false }
        do {
            try data.write(to: fileURL, options: [.atomic, .completeFileProtection])
            var values = URLResourceValues()
            values.isExcludedFromBackup = true
            var mutableFile = fileURL
            try? mutableFile.setResourceValues(values)
            return true
        } catch {
            return false
        }
    }
}

private final class NotificationBackgroundTaskBox: @unchecked Sendable {
    private struct State {
        var taskID: UIBackgroundTaskIdentifier = .invalid
        var didExpire = false
    }

    private let lock = OSAllocatedUnfairLock(initialState: State())

    func store(_ taskID: UIBackgroundTaskIdentifier) -> Bool {
        lock.withLock { state in
            if state.didExpire {
                return false
            }
            state.taskID = taskID
            return true
        }
    }

    func claimForEnd(expired: Bool = false) -> UIBackgroundTaskIdentifier {
        lock.withLock { state in
            if expired {
                state.didExpire = true
            }
            let captured = state.taskID
            state.taskID = .invalid
            return captured
        }
    }
}
