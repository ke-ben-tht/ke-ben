import Foundation
import Observation
import os
import UserNotifications
import XCTest
@testable import KeBen

private final class NotificationStubURLProtocol: URLProtocol, @unchecked Sendable {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var handler: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?

    static func setHandler(_ newHandler: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?) {
        lock.lock()
        defer { lock.unlock() }
        handler = newHandler
    }

    override class func canInit(with request: URLRequest) -> Bool {
        true
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest {
        request
    }

    override func startLoading() {
        Self.lock.lock()
        let activeHandler = Self.handler
        Self.lock.unlock()

        guard let activeHandler else {
            client?.urlProtocol(self, didFailWithError: URLError(.unknown))
            return
        }

        do {
            let (response, data) = try activeHandler(request)
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: data)
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}

final class MessageNotificationTests: XCTestCase {
    func testDiscreetPayloadPrivacyAndRouteRoundTrip() {
        let friendRoute = MessageNotificationRoute(userID: "usr_1", thread: .friend("frd_secret_42"))
        let friendPayload = MessageNotificationPayload.make(for: friendRoute)

        XCTAssertEqual(friendPayload.identifier, "keben.msg.friend.frd_secret_42")
        XCTAssertEqual(friendPayload.threadIdentifier, friendPayload.identifier)
        XCTAssertEqual(friendPayload.categoryIdentifier, MessageNotificationCenter.messageCategoryIdentifier)
        XCTAssertEqual(friendPayload.title, "")
        XCTAssertEqual(friendPayload.body, "Bạn có tin nhắn mới.")
        XCTAssertFalse(friendPayload.body.contains("frd_secret_42"))
        XCTAssertEqual(MessageNotificationRoute(userInfo: friendPayload.userInfo), friendRoute)

        let caseRoute = MessageNotificationRoute(userID: "usr_1", thread: .caseThread("case_kb_99"))
        let casePayload = MessageNotificationPayload.make(for: caseRoute)

        XCTAssertEqual(casePayload.identifier, "keben.msg.case.case_kb_99")
        XCTAssertEqual(casePayload.categoryIdentifier, MessageNotificationCenter.caseCategoryIdentifier)
        XCTAssertEqual(casePayload.title, "")
        XCTAssertEqual(casePayload.body, "Bạn có phản hồi mới.")
        XCTAssertFalse(casePayload.body.lowercased().contains("hồ sơ"))
        XCTAssertFalse(casePayload.body.lowercased().contains("tư vấn"))
        XCTAssertFalse(casePayload.body.contains("case_kb_99"))
        XCTAssertEqual(MessageNotificationRoute(userInfo: casePayload.userInfo), caseRoute)

        let discreetCasePayload = MessageNotificationPayload.make(for: caseRoute, isDiscreet: true)
        XCTAssertEqual(discreetCasePayload.categoryIdentifier, MessageNotificationCenter.discreetMessageCategoryIdentifier)

        XCTAssertNil(MessageNotificationRoute(userInfo: [:]))
        XCTAssertNil(MessageNotificationRoute(userInfo: [
            MessageNotificationRoute.kindKey: "unknown",
            MessageNotificationRoute.targetIDKey: "id_1",
            MessageNotificationRoute.userIDKey: "usr_1"
        ]))
        XCTAssertNil(MessageNotificationRoute(userInfo: [
            MessageNotificationRoute.kindKey: "friend",
            MessageNotificationRoute.targetIDKey: "   ",
            MessageNotificationRoute.userIDKey: "usr_1"
        ]))

        let friendMessagePayload = MessageNotificationPayload.make(
            for: friendRoute,
            senderName: "Minh Anh",
            messageBody: "Cậu ơi tan học chưa?",
            isRecalled: false,
            isDiscreet: false
        )
        XCTAssertEqual(friendMessagePayload.title, "Minh Anh")
        XCTAssertEqual(friendMessagePayload.body, "Cậu ơi tan học chưa?")

        let recalledPayload = MessageNotificationPayload.make(
            for: friendRoute,
            senderName: "Minh Anh",
            messageBody: "Ẩn đi",
            isRecalled: true,
            isDiscreet: false
        )
        XCTAssertEqual(recalledPayload.title, "Minh Anh")
        XCTAssertEqual(recalledPayload.body, "Đã thu hồi một tin nhắn.")

        let forcedDiscreetPayload = MessageNotificationPayload.make(
            for: friendRoute,
            senderName: "Minh Anh",
            messageBody: "Tin nhắn riêng tư",
            isRecalled: false,
            isDiscreet: true
        )
        XCTAssertEqual(forcedDiscreetPayload.categoryIdentifier, MessageNotificationCenter.discreetMessageCategoryIdentifier)
        XCTAssertEqual(forcedDiscreetPayload.title, "")
        XCTAssertEqual(forcedDiscreetPayload.body, "Bạn có tin nhắn mới.")
    }

    func testFriendTrackerBaselineIncomingDeduplicationAndSuppression() {
        var tracker = MessageNotificationTracker()
        let initialFriend = makeFriend(id: "frd_1", lastMessageAt: "2026-12-08T01:00:00.000000Z")

        let baseline = tracker.reconcileFriends([initialFriend], activeThread: nil)
        XCTAssertTrue(baseline.changedFriendIDs.isEmpty)
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)

        let updatedFriend = makeFriend(id: "frd_1", lastMessageAt: "2026-12-08T01:05:00.000000Z")
        let next = tracker.reconcileFriends([updatedFriend], activeThread: nil)
        XCTAssertEqual(next.changedFriendIDs, ["frd_1"])

        let incoming = FriendMessage(
            id: "fmsg_1",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Chào cậu",
            created_at: "2026-12-08T01:05:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyLatestFriendMessage(
                incoming,
                for: "frd_1",
                lastMessageAt: incoming.created_at,
                activeThread: nil
            )
        )
        XCTAssertEqual(tracker.unreadFriendIDs, ["frd_1"])

        XCTAssertFalse(
            tracker.applyLatestFriendMessage(
                incoming,
                for: "frd_1",
                lastMessageAt: incoming.created_at,
                activeThread: nil
            )
        )

        let incomingWhileActive = FriendMessage(
            id: "fmsg_2",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Đang mở chat",
            created_at: "2026-12-08T01:06:00.000000Z"
        )
        XCTAssertFalse(
            tracker.applyLatestFriendMessage(
                incomingWhileActive,
                for: "frd_1",
                lastMessageAt: incomingWhileActive.created_at,
                activeThread: .friend("frd_1")
            )
        )
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)

        let incomingAgain = FriendMessage(
            id: "fmsg_3",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Tin mới",
            created_at: "2026-12-08T01:07:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyLatestFriendMessage(
                incomingAgain,
                for: "frd_1",
                lastMessageAt: incomingAgain.created_at,
                activeThread: nil
            )
        )
        XCTAssertEqual(tracker.unreadFriendIDs, ["frd_1"])

        let outgoingFromWeb = FriendMessage(
            id: "fmsg_4",
            friendship_id: "frd_1",
            is_mine: true,
            sender_name: "Bạn",
            body: "Trả lời từ Web",
            created_at: "2026-12-08T01:08:00.000000Z"
        )
        XCTAssertFalse(
            tracker.applyLatestFriendMessage(
                outgoingFromWeb,
                for: "frd_1",
                lastMessageAt: outgoingFromWeb.created_at,
                activeThread: nil
            )
        )
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)

        let incomingBeforeUnfriend = FriendMessage(
            id: "fmsg_5",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Tạm biệt",
            created_at: "2026-12-08T01:09:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyLatestFriendMessage(
                incomingBeforeUnfriend,
                for: "frd_1",
                lastMessageAt: incomingBeforeUnfriend.created_at,
                activeThread: nil
            )
        )
        let pruned = tracker.reconcileFriends([], activeThread: nil)
        XCTAssertEqual(pruned.prunedFriendIDs, ["frd_1"])
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)

        let incomingForSeen = FriendMessage(
            id: "fmsg_6",
            friendship_id: "frd_2",
            is_mine: false,
            sender_name: "An",
            body: "Chào",
            created_at: "2026-12-08T01:10:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyLatestFriendMessage(
                incomingForSeen,
                for: "frd_2",
                lastMessageAt: incomingForSeen.created_at,
                activeThread: nil
            )
        )
        XCTAssertTrue(
            tracker.markFriendSeen(
                friendshipID: "frd_2",
                lastMessageAt: incomingForSeen.created_at,
                latestMessageID: incomingForSeen.id
            )
        )
        let snapshotAfterFirstSeen = tracker.snapshot
        XCTAssertFalse(
            tracker.markFriendSeen(
                friendshipID: "frd_2",
                lastMessageAt: incomingForSeen.created_at,
                latestMessageID: incomingForSeen.id
            )
        )
        XCTAssertEqual(tracker.snapshot, snapshotAfterFirstSeen)
        XCTAssertTrue(tracker.removeFriendship(friendshipID: "frd_2"))
        XCTAssertFalse(tracker.removeFriendship(friendshipID: "frd_2"))

        let recalledIncoming = FriendMessage(
            id: "fmsg_recalled",
            friendship_id: "frd_3",
            is_mine: false,
            sender_name: "Minh",
            body: "",
            created_at: "2026-12-08T01:12:00.000000Z",
            recalled: true,
            recalled_at: "2026-12-08T01:13:00.000000Z"
        )
        XCTAssertFalse(
            tracker.applyLatestFriendMessage(
                recalledIncoming,
                for: "frd_3",
                lastMessageAt: recalledIncoming.created_at,
                activeThread: nil
            )
        )
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)
    }

    func testCaseTrackerBaselineStatusOnlySuppressionAndCounselorReply() {
        var tracker = MessageNotificationTracker()
        let initialCase = makeCase(id: "case_1", updatedAt: "2026-12-08T02:00:00.000000Z")

        let baseline = tracker.reconcileCases([initialCase], activeThread: nil)
        XCTAssertTrue(baseline.changedCaseIDs.isEmpty)
        XCTAssertTrue(tracker.unreadCaseIDs.isEmpty)

        let statusOnlyUpdate = makeCase(id: "case_1", updatedAt: "2026-12-08T02:05:00.000000Z")
        let changedForStatus = tracker.reconcileCases([statusOnlyUpdate], activeThread: nil)
        XCTAssertEqual(changedForStatus.changedCaseIDs, ["case_1"])

        let olderCounselorMessage = CaseMessage(
            id: "msg_old",
            case_id: "case_1",
            sender_role: "counselor",
            body: "Tin nhắn cũ trước baseline",
            created_at: "2026-12-08T01:55:00.000000Z"
        )
        XCTAssertFalse(
            tracker.applyCaseDetail(
                CaseDetail(caseItem: statusOnlyUpdate, messages: [olderCounselorMessage], attachments: []),
                activeThread: nil
            )
        )
        XCTAssertTrue(tracker.unreadCaseIDs.isEmpty)

        let repliedCase = makeCase(id: "case_1", updatedAt: "2026-12-08T02:10:00.000000Z")
        let newerCounselorMessage = CaseMessage(
            id: "msg_new",
            case_id: "case_1",
            sender_role: "counselor",
            body: "Cô đã nhận được thông tin của em.",
            created_at: "2026-12-08T02:10:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyCaseDetail(
                CaseDetail(caseItem: repliedCase, messages: [olderCounselorMessage, newerCounselorMessage], attachments: []),
                activeThread: nil
            )
        )
        XCTAssertEqual(tracker.unreadCaseIDs, ["case_1"])

        XCTAssertFalse(
            tracker.applyCaseDetail(
                CaseDetail(caseItem: repliedCase, messages: [olderCounselorMessage, newerCounselorMessage], attachments: []),
                activeThread: nil
            )
        )

        XCTAssertTrue(
            tracker.markCaseSeen(
                caseID: "case_1",
                updatedAt: repliedCase.updated_at,
                latestIncomingMessageID: newerCounselorMessage.id
            )
        )
        XCTAssertTrue(tracker.unreadCaseIDs.isEmpty)

        let secondReplyCase = makeCase(id: "case_1", updatedAt: "2026-12-08T02:15:00.000000Z")
        let staffReply = CaseMessage(
            id: "msg_staff",
            case_id: "case_1",
            sender_role: "school_staff",
            body: "Phản hồi từ nhà trường",
            created_at: "2026-12-08T02:15:00.000000Z"
        )
        XCTAssertFalse(
            tracker.applyCaseDetail(
                CaseDetail(
                    caseItem: secondReplyCase,
                    messages: [olderCounselorMessage, newerCounselorMessage, staffReply],
                    attachments: []
                ),
                activeThread: .caseThread("case_1")
            )
        )
        XCTAssertTrue(tracker.unreadCaseIDs.isEmpty)

        let thirdReplyCase = makeCase(id: "case_1", updatedAt: "2026-12-08T02:20:00.000000Z")
        let thirdReply = CaseMessage(
            id: "msg_third",
            case_id: "case_1",
            sender_role: "counselor",
            body: "Em ổn chứ?",
            created_at: "2026-12-08T02:20:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyCaseDetail(
                CaseDetail(
                    caseItem: thirdReplyCase,
                    messages: [olderCounselorMessage, newerCounselorMessage, staffReply, thirdReply],
                    attachments: []
                ),
                activeThread: nil
            )
        )
        let pruned = tracker.reconcileCases([], activeThread: nil)
        XCTAssertEqual(pruned.prunedCaseIDs, ["case_1"])
        XCTAssertTrue(tracker.unreadCaseIDs.isEmpty)
    }

    func testPayloadPreservesServerTimestampAndMessageIDInUserInfo() {
        let route = MessageNotificationRoute(userID: "usr_1", thread: .friend("frd_42"))
        let payload = MessageNotificationPayload.make(
            for: route,
            senderName: "Minh",
            messageBody: "Chào cậu",
            serverTimestamp: "2026-12-16T08:00:00Z",
            messageID: "fmsg_42"
        )
        XCTAssertEqual(MessageNotificationRoute(userInfo: payload.userInfo), route)
        XCTAssertEqual(payload.userInfo[MessageNotificationRoute.serverTimestampKey], "2026-12-16T08:00:00Z")
        XCTAssertEqual(payload.userInfo[MessageNotificationRoute.messageIDKey], "fmsg_42")
    }

    func testTrackerRecallAndNilWatermarkMarkSeenPreserveServerWatermarks() {
        var tracker = MessageNotificationTracker()
        let firstIncoming = FriendMessage(
            id: "fmsg_1",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Tin 1",
            created_at: "2026-12-16T08:00:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyLatestFriendMessage(
                firstIncoming,
                for: "frd_1",
                lastMessageAt: firstIncoming.created_at,
                activeThread: nil
            )
        )
        XCTAssertEqual(tracker.unreadFriendIDs, ["frd_1"])

        let olderRecall = tracker.applyFriendMessageRecalled(
            friendshipID: "frd_1",
            messageID: "fmsg_0",
            isLatestMessage: false
        )
        XCTAssertFalse(olderRecall.matchesNotifiedOrLatest)
        XCTAssertFalse(olderRecall.unreadChanged)
        XCTAssertEqual(tracker.unreadFriendIDs, ["frd_1"])

        let matchingRecall = tracker.applyFriendMessageRecalled(
            friendshipID: "frd_1",
            messageID: "fmsg_1",
            isLatestMessage: true
        )
        XCTAssertTrue(matchingRecall.matchesNotifiedOrLatest)
        XCTAssertTrue(matchingRecall.unreadChanged)
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)

        let secondIncoming = FriendMessage(
            id: "fmsg_2",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Tin 2",
            created_at: "2026-12-16T08:05:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyLatestFriendMessage(
                secondIncoming,
                for: "frd_1",
                lastMessageAt: secondIncoming.created_at,
                activeThread: nil
            )
        )
        XCTAssertTrue(
            tracker.markFriendSeen(
                friendshipID: "frd_1",
                lastMessageAt: nil,
                latestMessageID: nil
            )
        )
        XCTAssertTrue(tracker.unreadFriendIDs.isEmpty)
        XCTAssertEqual(tracker.snapshot.friendLastMessageAt["frd_1"], "2026-12-16T08:05:00.000000Z")

        let caseItem = makeCase(id: "case_1", updatedAt: "2026-12-16T09:00:00.000000Z")
        let caseReply = CaseMessage(
            id: "cmsg_1",
            case_id: "case_1",
            sender_role: "counselor",
            body: "Phản hồi",
            created_at: "2026-12-16T09:00:00.000000Z"
        )
        XCTAssertTrue(
            tracker.applyCaseDetail(
                CaseDetail(caseItem: caseItem, messages: [caseReply], attachments: []),
                activeThread: nil
            )
        )
        XCTAssertTrue(
            tracker.markCaseSeen(
                caseID: "case_1",
                updatedAt: nil,
                latestIncomingMessageID: "cmsg_1"
            )
        )
        XCTAssertTrue(tracker.unreadCaseIDs.isEmpty)
        XCTAssertEqual(tracker.snapshot.caseUpdatedAt["case_1"], "2026-12-16T09:00:00.000000Z")
        XCTAssertEqual(tracker.snapshot.lastSeenCaseMessageID["case_1"], "cmsg_1")
    }

    @MainActor
    func testLockedQuickReplyAndMarkReadRefuseMutationAndRouteToPasscodeGate() async {
        actor NotificationCapture {
            struct DeliveredNotice: Equatable, Sendable {
                let payload: MessageNotificationPayload
                let badgeCount: Int
                let soundEnabled: Bool
            }

            private(set) var delivered: [DeliveredNotice] = []
            private(set) var removedIdentifierBatches: [[String]] = []

            func recordDelivery(payload: MessageNotificationPayload, badgeCount: Int, soundEnabled: Bool) {
                delivered.append(
                    DeliveredNotice(
                        payload: payload,
                        badgeCount: badgeCount,
                        soundEnabled: soundEnabled
                    )
                )
            }

            func recordRemoval(identifiers: [String]) {
                removedIdentifierBatches.append(identifiers)
            }

            func reset() {
                delivered = []
                removedIdentifierBatches = []
            }
        }

        XCTAssertTrue(
            MessageNotificationCenter.isInteractiveNotificationCategory(
                MessageNotificationCenter.messageCategoryIdentifier
            )
        )
        XCTAssertTrue(
            MessageNotificationCenter.isInteractiveNotificationCategory(
                MessageNotificationCenter.caseCategoryIdentifier
            )
        )
        XCTAssertFalse(
            MessageNotificationCenter.isInteractiveNotificationCategory(
                MessageNotificationCenter.discreetMessageCategoryIdentifier
            )
        )
        XCTAssertFalse(MessageNotificationCenter.isInteractiveNotificationCategory(""))

        let suiteName = "keben.notif.test.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifLocked-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let capture = NotificationCapture()
        let center = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { payload, badgeCount, soundEnabled in
                await capture.recordDelivery(
                    payload: payload,
                    badgeCount: badgeCount,
                    soundEnabled: soundEnabled
                )
            },
            removeNotificationsHandler: { identifiers in
                await capture.recordRemoval(identifiers: identifiers)
            },
            authorizationStatusHandler: { .authorized }
        )
        let session = AuthSession(
            userID: "usr_locked",
            username: "hs01",
            name: "HS 01",
            role: "student",
            hasPasscode: true,
            token: "tok",
            serverHost: "http://localhost:8080"
        )
        center.bindSession(session)
        await center.refreshAuthorizationState(for: session.userID)
        XCTAssertTrue(center.isPasscodeLocked)
        XCTAssertTrue(center.isEnabled)

        let incoming = FriendMessage(
            id: "fmsg_unread",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Lan Anh",
            body: "Bí mật",
            created_at: "2026-12-16T10:00:00Z"
        )
        await center.handleRealtimeFriendMessage(incoming, friendshipID: "frd_1", userID: "usr_locked")
        XCTAssertEqual(center.unreadFriendIDs, ["frd_1"])

        await capture.reset()

        let friendRoute = MessageNotificationRoute(userID: "usr_locked", thread: .friend("frd_1"))
        await center.handleMarkReadAction(
            route: friendRoute,
            serverTimestamp: incoming.created_at,
            messageID: incoming.id,
            sessionOverride: session
        )
        XCTAssertEqual(center.unreadFriendIDs, ["frd_1"])
        XCTAssertNil(center.pendingRoute)
        let friendMarkReadRemovals = await capture.removedIdentifierBatches
        let friendMarkReadDeliveries = await capture.delivered
        XCTAssertEqual(friendMarkReadRemovals, [[friendRoute.thread.notificationIdentifier]])
        XCTAssertTrue(friendMarkReadDeliveries.isEmpty)

        await capture.reset()

        let caseRoute = MessageNotificationRoute(userID: "usr_locked", thread: .caseThread("case_locked_1"))
        await center.handleMarkReadAction(
            route: caseRoute,
            serverTimestamp: "2026-12-16T10:05:00Z",
            messageID: "cmsg_1",
            sessionOverride: session
        )
        XCTAssertNil(center.pendingRoute)
        let caseMarkReadRemovals = await capture.removedIdentifierBatches
        let caseMarkReadDeliveries = await capture.delivered
        XCTAssertEqual(caseMarkReadRemovals, [[caseRoute.thread.notificationIdentifier]])
        XCTAssertTrue(caseMarkReadDeliveries.isEmpty)

        await capture.reset()

        await center.handleQuickReplyAction(
            route: friendRoute,
            text: "Không được phép gửi khi khóa",
            sessionOverride: session
        )
        XCTAssertEqual(center.unreadFriendIDs, ["frd_1"])
        XCTAssertNil(center.pendingRoute)
        let quickReplyRemovals = await capture.removedIdentifierBatches
        let quickReplyDeliveries = await capture.delivered
        XCTAssertEqual(quickReplyRemovals, [[friendRoute.thread.notificationIdentifier]])
        XCTAssertEqual(quickReplyDeliveries.count, 1)
        if let lockedNotice = quickReplyDeliveries.first {
            XCTAssertEqual(lockedNotice.payload.identifier, friendRoute.thread.replyLockedNotificationIdentifier)
            XCTAssertEqual(lockedNotice.payload.threadIdentifier, friendRoute.thread.notificationIdentifier)
            XCTAssertEqual(
                lockedNotice.payload.categoryIdentifier,
                MessageNotificationCenter.discreetMessageCategoryIdentifier
            )
            XCTAssertEqual(lockedNotice.payload.title, "")
            XCTAssertEqual(lockedNotice.payload.body, "Mở Kề Bên và nhập mã khóa để trả lời tin nhắn.")
            XCTAssertEqual(MessageNotificationRoute(userInfo: lockedNotice.payload.userInfo), friendRoute)
            XCTAssertEqual(lockedNotice.badgeCount, 1)
            XCTAssertFalse(lockedNotice.soundEnabled)
        }
        center.flushPendingSnapshot(synchronous: true)

        let deniedCapture = NotificationCapture()
        let deniedCenter = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { payload, badgeCount, soundEnabled in
                await deniedCapture.recordDelivery(
                    payload: payload,
                    badgeCount: badgeCount,
                    soundEnabled: soundEnabled
                )
            },
            removeNotificationsHandler: { identifiers in
                await deniedCapture.recordRemoval(identifiers: identifiers)
            },
            authorizationStatusHandler: { .denied }
        )
        deniedCenter.bindSession(session)
        await deniedCenter.refreshAuthorizationState(for: session.userID)
        await deniedCapture.reset()

        await deniedCenter.handleQuickReplyAction(
            route: friendRoute,
            text: "Không gửi thông báo khi chưa cấp quyền",
            sessionOverride: session
        )
        XCTAssertNil(deniedCenter.pendingRoute)
        let deniedRemovals = await deniedCapture.removedIdentifierBatches
        let deniedDeliveries = await deniedCapture.delivered
        XCTAssertEqual(deniedRemovals, [[friendRoute.thread.notificationIdentifier]])
        XCTAssertTrue(deniedDeliveries.isEmpty)

        let coldCapture = NotificationCapture()
        let coldCenter = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { payload, badgeCount, soundEnabled in
                await coldCapture.recordDelivery(
                    payload: payload,
                    badgeCount: badgeCount,
                    soundEnabled: soundEnabled
                )
            },
            removeNotificationsHandler: { identifiers in
                await coldCapture.recordRemoval(identifiers: identifiers)
            },
            authorizationStatusHandler: { .authorized }
        )
        coldCenter.setPasscodeLocked(false)
        await coldCenter.handleQuickReplyAction(
            route: friendRoute,
            text: "Gửi khi app vừa khởi chạy nền",
            sessionOverride: session
        )
        XCTAssertEqual(coldCenter.unreadFriendIDs, ["frd_1"])
        XCTAssertNil(coldCenter.pendingRoute)
        let coldRemovals = await coldCapture.removedIdentifierBatches
        let coldDeliveries = await coldCapture.delivered
        XCTAssertEqual(coldRemovals, [[friendRoute.thread.notificationIdentifier]])
        XCTAssertEqual(coldDeliveries.count, 1)
        XCTAssertEqual(coldDeliveries.first?.badgeCount, 1)
        XCTAssertEqual(
            coldDeliveries.first?.payload.body,
            "Mở Kề Bên và nhập mã khóa để trả lời tin nhắn."
        )
        XCTAssertEqual(
            coldDeliveries.first?.payload.categoryIdentifier,
            MessageNotificationCenter.discreetMessageCategoryIdentifier
        )
    }

    @MainActor
    func testSnapshotMigratesFromUserDefaultsToProtectedBackupExcludedFile() async throws {
        let suiteName = "keben.notif.snapshot.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifSnapshot-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let userID = "usr_migrate_1"
        let legacyKey = "keben.msg.snapshot.\(userID)"
        var legacySnapshot = MessageNotificationSnapshot()
        legacySnapshot.hasFriendsBaseline = true
        legacySnapshot.unreadFriendIDs = ["frd_migrated"]
        let encodedLegacy = try JSONEncoder().encode(legacySnapshot)
        testDefaults.set(encodedLegacy, forKey: legacyKey)

        let center = MessageNotificationCenter(defaults: testDefaults, snapshotDirectoryURL: temporaryDirectory)
        let session = AuthSession(
            userID: userID,
            username: "hs01",
            name: "HS 01",
            role: "student",
            hasPasscode: false,
            token: "tok",
            serverHost: "http://localhost:8080"
        )
        center.bindSession(session)
        XCTAssertEqual(center.unreadFriendIDs, ["frd_migrated"])
        XCTAssertNil(testDefaults.data(forKey: legacyKey))

        let files = try FileManager.default.contentsOfDirectory(at: temporaryDirectory, includingPropertiesForKeys: [.isExcludedFromBackupKey])
        XCTAssertEqual(files.count, 1)
        let resourceValues = try files[0].resourceValues(forKeys: [.isExcludedFromBackupKey])
        XCTAssertEqual(resourceValues.isExcludedFromBackup, true)

        center.markFriendSeen(friendshipID: "frd_migrated", lastMessageAt: "2026-12-16T11:00:00Z", latestMessageID: "fmsg_1")
        center.flushPendingSnapshot(synchronous: true)
        XCTAssertNil(testDefaults.data(forKey: legacyKey))
    }

    @MainActor
    func testLegacySnapshotMigrationDefersUntilProtectedDataAvailableAndDrainsOnFlush() async throws {
        let suiteName = "keben.notif.lockedboot.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifLockedBoot-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let userID = "usr_locked_boot"
        let legacyKey = "keben.msg.snapshot.\(userID)"
        var legacySnapshot = MessageNotificationSnapshot()
        legacySnapshot.hasFriendsBaseline = true
        legacySnapshot.unreadFriendIDs = ["frd_deferred"]
        let encodedLegacy = try JSONEncoder().encode(legacySnapshot)
        testDefaults.set(encodedLegacy, forKey: legacyKey)

        let center = MessageNotificationCenter(defaults: testDefaults, snapshotDirectoryURL: temporaryDirectory)
        center.migrateLegacySnapshotsIfAvailable(isProtectedDataAvailable: false)
        center.flushPendingSnapshot(synchronous: true)
        XCTAssertNotNil(testDefaults.data(forKey: legacyKey))

        center.migrateLegacySnapshotsIfAvailable(isProtectedDataAvailable: true)
        center.flushPendingSnapshot(synchronous: true)
        XCTAssertNil(testDefaults.data(forKey: legacyKey))

        let migratedFiles = try FileManager.default.contentsOfDirectory(
            at: temporaryDirectory,
            includingPropertiesForKeys: [.isExcludedFromBackupKey]
        )
        XCTAssertEqual(migratedFiles.count, 1)
        let resourceValues = try migratedFiles[0].resourceValues(forKeys: [.isExcludedFromBackupKey])
        XCTAssertEqual(resourceValues.isExcludedFromBackup, true)

        let session = AuthSession(
            userID: userID,
            username: "hs01",
            name: "HS 01",
            role: "student",
            hasPasscode: false,
            token: "tok",
            serverHost: "http://localhost:8080"
        )
        center.bindSession(session)
        XCTAssertEqual(center.unreadFriendIDs, ["frd_deferred"])

        center.clearForSignOut(userID: userID)
        center.flushPendingSnapshot(synchronous: true)
        let filesAfterSignOut = (try? FileManager.default.contentsOfDirectory(atPath: temporaryDirectory.path)) ?? []
        XCTAssertTrue(filesAfterSignOut.isEmpty)
    }

    @MainActor
    func testInFlightSyncWaitersIsolateEpochsAndResumeOnDisable() async throws {
        final class EmptyFriendsURLProtocol: URLProtocol, @unchecked Sendable {
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

            override func startLoading() {
                let response = HTTPURLResponse(
                    url: request.url ?? URL(string: "http://localhost:8080/api/friends")!,
                    statusCode: 200,
                    httpVersion: nil,
                    headerFields: ["Content-Type": "application/json"]
                )!
                client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
                client?.urlProtocol(self, didLoad: Data("{\"friends\":[]}".utf8))
                client?.urlProtocolDidFinishLoading(self)
            }

            override func stopLoading() {}
        }

        let suiteName = "keben.notif.waiters.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifWaiters-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [EmptyFriendsURLProtocol.self]
        let stubAPI = APIClient(configuration: config)

        let center = MessageNotificationCenter(defaults: testDefaults, snapshotDirectoryURL: temporaryDirectory)
        let sessionA = AuthSession(
            userID: "usr_sync_a",
            username: "hs_a",
            name: "HS A",
            role: "student",
            hasPasscode: false,
            token: "tok_a",
            serverHost: "http://localhost:8080"
        )
        let sessionB = AuthSession(
            userID: "usr_sync_b",
            username: "hs_b",
            name: "HS B",
            role: "student",
            hasPasscode: false,
            token: "tok_b",
            serverHost: "http://localhost:8080"
        )

        center.bindSession(sessionA)

        let (disableGateStream, disableGateContinuation) = AsyncStream<Void>.makeStream()
        let syncBeforeDisable = Task { @MainActor in
            await center.syncNow(
                using: stubAPI,
                session: sessionA,
                force: true,
                casesProvider: {
                    for await _ in disableGateStream {
                        break
                    }
                    return []
                }
            )
        }
        await Task.yield()
        XCTAssertTrue(center.isSyncInProgress)

        let waiterBeforeDisable = Task { @MainActor in
            await center.awaitInFlightSync()
        }
        await Task.yield()

        let toggleResult = await center.setUserEnabled(false, for: sessionA, api: stubAPI)
        XCTAssertEqual(toggleResult, .disabled)
        let outcomeOnDisable = await waiterBeforeDisable.value
        XCTAssertNil(outcomeOnDisable)

        disableGateContinuation.yield(())
        disableGateContinuation.finish()
        _ = await syncBeforeDisable.value

        center.bindSession(sessionB)
        let (syncAGateStream, syncAGateContinuation) = AsyncStream<Void>.makeStream()
        let syncBFirst = Task { @MainActor in
            await center.syncNow(
                using: stubAPI,
                session: sessionB,
                force: true,
                casesProvider: {
                    for await _ in syncAGateStream {
                        break
                    }
                    return []
                }
            )
        }
        await Task.yield()
        XCTAssertTrue(center.isSyncInProgress)

        let sessionC = AuthSession(
            userID: "usr_sync_c",
            username: "hs_c",
            name: "HS C",
            role: "student",
            hasPasscode: false,
            token: "tok_c",
            serverHost: "http://localhost:8080"
        )
        center.bindSession(sessionC)

        let (syncCGateStream, syncCGateContinuation) = AsyncStream<Void>.makeStream()
        let syncC = Task { @MainActor in
            await center.syncNow(
                using: stubAPI,
                session: sessionC,
                force: true,
                casesProvider: {
                    for await _ in syncCGateStream {
                        break
                    }
                    return []
                }
            )
        }
        await Task.yield()
        XCTAssertTrue(center.isSyncInProgress)

        let waiterForSyncC = Task { @MainActor in
            await center.awaitInFlightSync()
        }
        await Task.yield()

        syncAGateContinuation.yield(())
        syncAGateContinuation.finish()
        _ = await syncBFirst.value

        XCTAssertTrue(center.isSyncInProgress)

        syncCGateContinuation.yield(())
        syncCGateContinuation.finish()
        let expectedOutcomeC = await syncC.value
        let observedOutcomeC = await waiterForSyncC.value
        XCTAssertEqual(observedOutcomeC, expectedOutcomeC)
        XCTAssertTrue(observedOutcomeC?.hadAnySuccess == true)
    }

    func testTrackerO1DirtyFlagsRemoveCaseAndMostRecentOrdering() {
        var tracker = MessageNotificationTracker()
        let incomingFriend = FriendMessage(
            id: "fmsg_1",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Minh",
            body: "Xin chào",
            created_at: "2026-12-16T08:00:00.000000Z"
        )
        let firstApply = tracker.applyLatestFriendMessageWithChanges(
            incomingFriend,
            for: "frd_1",
            lastMessageAt: incomingFriend.created_at,
            activeThread: nil
        )
        XCTAssertTrue(firstApply.shouldNotify)
        XCTAssertTrue(firstApply.unreadChanged)
        XCTAssertTrue(firstApply.snapshotChanged)

        let repeatApply = tracker.applyLatestFriendMessageWithChanges(
            incomingFriend,
            for: "frd_1",
            lastMessageAt: incomingFriend.created_at,
            activeThread: nil
        )
        XCTAssertFalse(repeatApply.shouldNotify)
        XCTAssertFalse(repeatApply.unreadChanged)
        XCTAssertFalse(repeatApply.snapshotChanged)

        let firstSeen = tracker.markFriendSeenWithChanges(
            friendshipID: "frd_1",
            lastMessageAt: incomingFriend.created_at,
            latestMessageID: incomingFriend.id
        )
        XCTAssertTrue(firstSeen.unreadChanged)
        XCTAssertTrue(firstSeen.snapshotChanged)

        let repeatSeen = tracker.markFriendSeenWithChanges(
            friendshipID: "frd_1",
            lastMessageAt: incomingFriend.created_at,
            latestMessageID: incomingFriend.id
        )
        XCTAssertFalse(repeatSeen.unreadChanged)
        XCTAssertFalse(repeatSeen.snapshotChanged)

        let caseItem = makeCase(id: "case_remove", updatedAt: "2026-12-16T09:00:00.000000Z")
        let caseReply = CaseMessage(
            id: "cmsg_1",
            case_id: "case_remove",
            sender_role: "counselor",
            body: "Phản hồi",
            created_at: "2026-12-16T09:00:00.000000Z"
        )
        let caseApply = tracker.applyCaseDetailWithChanges(
            CaseDetail(caseItem: caseItem, messages: [caseReply], attachments: []),
            activeThread: nil
        )
        XCTAssertTrue(caseApply.shouldNotify)
        XCTAssertTrue(caseApply.unreadChanged)
        XCTAssertTrue(caseApply.snapshotChanged)

        let caseSeen = tracker.markCaseSeenWithChanges(
            caseID: "case_remove",
            updatedAt: caseItem.updated_at,
            latestIncomingMessageID: caseReply.id
        )
        XCTAssertTrue(caseSeen.unreadChanged)
        XCTAssertTrue(caseSeen.snapshotChanged)
        XCTAssertEqual(tracker.snapshot.caseUpdatedAt["case_remove"], caseItem.updated_at)
        XCTAssertEqual(tracker.snapshot.lastSeenCaseMessageID["case_remove"], caseReply.id)
        XCTAssertEqual(tracker.snapshot.lastNotifiedCaseMessageID["case_remove"], caseReply.id)

        XCTAssertTrue(tracker.removeCase(caseID: "case_remove"))
        XCTAssertFalse(tracker.removeCase(caseID: "case_remove"))
        XCTAssertNil(tracker.snapshot.caseUpdatedAt["case_remove"])
        XCTAssertNil(tracker.snapshot.lastSeenCaseMessageID["case_remove"])
        XCTAssertNil(tracker.snapshot.lastNotifiedCaseMessageID["case_remove"])
        XCTAssertFalse(tracker.unreadCaseIDs.contains("case_remove"))

        var orderingTracker = MessageNotificationTracker()
        _ = orderingTracker.reconcileFriends(
            [
                makeFriend(id: "frd_a", lastMessageAt: "2026-12-16T01:00:00Z"),
                makeFriend(id: "frd_b", lastMessageAt: "2026-12-16T01:00:00Z"),
                makeFriend(id: "frd_c", lastMessageAt: "2026-12-16T01:00:00Z")
            ],
            activeThread: nil
        )
        let orderedFriends = orderingTracker.reconcileFriends(
            [
                makeFriend(id: "frd_a", lastMessageAt: "2026-12-16T02:01:00Z"),
                makeFriend(id: "frd_b", lastMessageAt: "2026-12-16T02:05:00Z"),
                makeFriend(id: "frd_c", lastMessageAt: "2026-12-16T02:03:00Z")
            ],
            activeThread: nil
        )
        XCTAssertEqual(orderedFriends.changedFriendIDs, ["frd_b", "frd_c", "frd_a"])

        _ = orderingTracker.reconcileCases(
            [
                makeCase(id: "case_a", updatedAt: "2026-12-16T01:00:00Z"),
                makeCase(id: "case_b", updatedAt: "2026-12-16T01:00:00Z"),
                makeCase(id: "case_c", updatedAt: "2026-12-16T01:00:00Z")
            ],
            activeThread: nil
        )
        let orderedCases = orderingTracker.reconcileCases(
            [
                makeCase(id: "case_a", updatedAt: "2026-12-16T02:01:00Z"),
                makeCase(id: "case_b", updatedAt: "2026-12-16T02:05:00Z"),
                makeCase(id: "case_c", updatedAt: "2026-12-16T02:03:00Z")
            ],
            activeThread: nil
        )
        XCTAssertEqual(orderedCases.changedCaseIDs, ["case_b", "case_c", "case_a"])
    }

    @MainActor
    func testSyncNowReportsHasMoreChangedCasesBacksOffPersistent404sAndCleansUpDeletedCase() async throws {
        let suiteName = "keben.notif.casebackoff.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifCaseBackoff-\(UUID().uuidString)", isDirectory: true)
        defer {
            NotificationStubURLProtocol.setHandler(nil)
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [NotificationStubURLProtocol.self]
        let stubAPI = APIClient(configuration: config)

        let lock = NSLock()
        nonisolated(unsafe) var requestedCaseIDs: [String] = []
        nonisolated(unsafe) var removedNotificationBatches: [[String]] = []

        NotificationStubURLProtocol.setHandler { req in
            let path = req.url?.path ?? ""
            if path == "/api/friends" {
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, Data("{\"friends\":[]}".utf8))
            }
            if path.hasPrefix("/api/cases/") {
                let caseID = String(path.dropFirst("/api/cases/".count))
                lock.withLock { requestedCaseIDs.append(caseID) }
                if ["case_3", "case_4", "case_5", "case_6", "case_7"].contains(caseID) {
                    let response = HTTPURLResponse(url: req.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!
                    return (response, Data(#"{"error":"not found"}"#.utf8))
                }
                let updatedAt = caseID == "case_2" ? "2026-12-16T02:02:00Z" : "2026-12-16T02:01:00Z"
                let payload = """
                {
                  "case": {
                    "id": "\(caseID)",
                    "case_code": "KB-1001",
                    "school_id": "sch_1",
                    "reporter_anon_code": "KB-ANON01",
                    "is_witness": false,
                    "category": "cyberbullying",
                    "imminent_danger": false,
                    "repeated": false,
                    "sleep_or_school_fear": false,
                    "lane": "yellow",
                    "status": "accepted",
                    "escalated_to_school": false,
                    "flagged_unreliable": false,
                    "created_at": "2026-12-16T01:00:00Z",
                    "updated_at": "\(updatedAt)"
                  },
                  "messages": [
                    {
                      "id": "msg_\(caseID)",
                      "case_id": "\(caseID)",
                      "sender_role": "counselor",
                      "body": "Phản hồi mới",
                      "created_at": "\(updatedAt)"
                    }
                  ],
                  "attachments": []
                }
                """
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, Data(payload.utf8))
            }
            throw URLError(.badURL)
        }

        let center = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { _, _, _ in },
            removeNotificationsHandler: { ids in
                lock.withLock { removedNotificationBatches.append(ids) }
            },
            authorizationStatusHandler: { .authorized }
        )
        let session = AuthSession(
            userID: "usr_case_backoff",
            username: "hs01",
            name: "HS 01",
            role: "student",
            hasPasscode: false,
            token: "tok_backoff",
            serverHost: "http://localhost:8080"
        )
        await center.bindSessionAsync(session)

        let baselineCases = (1...7).map { makeCase(id: "case_\($0)", updatedAt: "2026-12-16T01:00:00Z") }
        _ = await center.syncNow(
            using: stubAPI,
            session: session,
            force: true,
            casesProvider: { baselineCases }
        )
        XCTAssertTrue(center.unreadCaseIDs.isEmpty)

        let updatedCases = (1...7).map { index in
            makeCase(id: "case_\(index)", updatedAt: "2026-12-16T02:0\(index):00Z")
        }
        let firstSync = await center.syncNow(
            using: stubAPI,
            session: session,
            force: true,
            skipFriendsFetch: true,
            casesProvider: { updatedCases }
        )
        let firstRequested = lock.withLock {
            let captured = requestedCaseIDs
            requestedCaseIDs = []
            return captured
        }
        XCTAssertEqual(Set(firstRequested), Set(["case_3", "case_4", "case_5", "case_6", "case_7"]))
        XCTAssertTrue(firstSync.hasMoreChangedCases)

        let secondSync = await center.syncNow(
            using: stubAPI,
            session: session,
            force: true,
            skipFriendsFetch: true,
            casesProvider: { updatedCases }
        )
        let secondRequested = lock.withLock { requestedCaseIDs }
        XCTAssertEqual(Set(secondRequested), Set(["case_1", "case_2"]))
        XCTAssertFalse(secondSync.hasMoreChangedCases)
        XCTAssertEqual(center.unreadCaseIDs, Set(["case_1", "case_2"]))

        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "case_deleted", case_id: "case_2"),
            session: session,
            api: stubAPI
        )
        XCTAssertEqual(center.unreadCaseIDs, Set(["case_1"]))
        let removedIDs = lock.withLock { removedNotificationBatches.flatMap { $0 } }
        XCTAssertTrue(removedIDs.contains(MessageThreadKey.caseThread("case_2").notificationIdentifier))
    }

    @MainActor
    func testAsyncBindSessionAndNonBlockingSnapshotPersistenceRoundTrip() async throws {
        let suiteName = "keben.notif.asyncsnapshot.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifAsyncSnapshot-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        var snapshotOne = MessageNotificationSnapshot()
        snapshotOne.hasFriendsBaseline = true
        snapshotOne.unreadFriendIDs = ["frd_async"]
        testDefaults.set(try JSONEncoder().encode(snapshotOne), forKey: "keben.msg.snapshot.usr_async_1")

        var snapshotOther = MessageNotificationSnapshot()
        snapshotOther.hasFriendsBaseline = true
        snapshotOther.unreadFriendIDs = ["frd_other"]
        testDefaults.set(try JSONEncoder().encode(snapshotOther), forKey: "keben.msg.snapshot.usr_async_2")

        let center = MessageNotificationCenter(defaults: testDefaults, snapshotDirectoryURL: temporaryDirectory)
        let session = AuthSession(
            userID: "usr_async_1",
            username: "hs_async",
            name: "HS Async",
            role: "student",
            hasPasscode: false,
            token: "tok_async",
            serverHost: "http://localhost:8080"
        )

        center.migrateLegacySnapshotsIfAvailable(isProtectedDataAvailable: true)
        await center.bindSessionAsync(session)
        XCTAssertEqual(center.unreadFriendIDs, ["frd_async"])

        center.markFriendSeen(
            friendshipID: "frd_async",
            lastMessageAt: "2026-12-16T12:00:00Z",
            latestMessageID: "fmsg_async"
        )
        center.flushPendingSnapshot(synchronous: false)
        try await Task.sleep(for: .milliseconds(100))
        center.flushPendingSnapshot(synchronous: true)

        XCTAssertNil(testDefaults.data(forKey: "keben.msg.snapshot.usr_async_1"))
        XCTAssertNil(testDefaults.data(forKey: "keben.msg.snapshot.usr_async_2"))

        let reloadedCenter = MessageNotificationCenter(defaults: testDefaults, snapshotDirectoryURL: temporaryDirectory)
        await reloadedCenter.bindSessionAsync(session)
        XCTAssertTrue(reloadedCenter.unreadFriendIDs.isEmpty)
        XCTAssertTrue(reloadedCenter.hasFriendsBaseline)
    }

    @MainActor
    func testClearForSignOutResetsLastUpdatedCaseIDBannerAndPreferences() async throws {
        let suiteName = "keben.notif.signout.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifSignOut-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [NotificationStubURLProtocol.self]
        let stubAPI = APIClient(configuration: config)
        let center = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { _, _, _ in },
            removeNotificationsHandler: { _ in },
            authorizationStatusHandler: { .authorized }
        )
        let session = AuthSession(
            userID: "usr_signout_clean",
            username: "hs01",
            name: "HS 01",
            role: "student",
            prefs: UserPreferences(notification_sound_off: true, discreet_notifications: true),
            hasPasscode: false,
            token: "tok_signout",
            serverHost: "http://localhost:8080"
        )
        await center.bindSessionAsync(session)
        XCTAssertFalse(center.isSoundEnabled)
        XCTAssertTrue(center.isDiscreetFriendMode)

        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "case_updated", case_id: "case_stale_99"),
            session: session,
            api: stubAPI
        )
        XCTAssertEqual(center.lastUpdatedCaseID, "case_stale_99")

        center.clearForSignOut(userID: session.userID)
        XCTAssertNil(center.lastUpdatedCaseID)
        XCTAssertNil(center.activeBanner)
        XCTAssertTrue(center.isSoundEnabled)
        XCTAssertFalse(center.isDiscreetFriendMode)
    }

    @MainActor
    func testCaseRealtimeReconnectAndResyncInvalidateCacheAndTriggerNotificationSync() async throws {
        let suiteName = "keben.notif.caseresync.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifCaseResync-\(UUID().uuidString)", isDirectory: true)
        defer {
            NotificationStubURLProtocol.setHandler(nil)
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let lock = NSLock()
        nonisolated(unsafe) var casesListRequestCount = 0
        NotificationStubURLProtocol.setHandler { req in
            if req.url?.path == "/api/cases" {
                lock.withLock { casesListRequestCount += 1 }
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, Data("[]".utf8))
            }
            if req.url?.path == "/api/friends" {
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, Data("{\"friends\":[]}".utf8))
            }
            throw URLError(.badURL)
        }

        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [NotificationStubURLProtocol.self]
        let stubAPI = APIClient(configuration: config)
        let center = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { _, _, _ in },
            removeNotificationsHandler: { _ in },
            authorizationStatusHandler: { .denied }
        )
        let session = AuthSession(
            userID: "usr_case_resync",
            username: "hs01",
            name: "HS 01",
            role: "student",
            hasPasscode: false,
            token: "tok_resync",
            serverHost: "http://localhost:8080"
        )
        let appState = AppState(
            api: stubAPI,
            notifications: center,
            friendRealtime: FriendRealtimeHub(),
            initialSession: session
        )
        await center.bindSessionAsync(session)
        appState.recordFetchedCases([makeCase(id: "case_cached", updatedAt: "2026-12-16T01:00:00Z")])
        XCTAssertNotNil(appState.cachedCasesAge())

        await appState.processCaseRealtimeUpdate(.connected(isReconnect: false), for: session)
        XCTAssertNotNil(appState.cachedCasesAge())

        await appState.processCaseRealtimeUpdate(.connected(isReconnect: false), for: session)
        XCTAssertNil(appState.cachedCasesAge())
        try await Task.sleep(for: .milliseconds(100))
        let countAfterForegroundReconnect = lock.withLock { casesListRequestCount }
        XCTAssertGreaterThanOrEqual(countAfterForegroundReconnect, 1)

        appState.recordFetchedCases([makeCase(id: "case_cached_2", updatedAt: "2026-12-16T02:00:00Z")])
        await appState.processCaseRealtimeUpdate(
            .event(id: nil, event: CaseSSEEvent(type: "resync")),
            for: session
        )
        XCTAssertNil(appState.cachedCasesAge())
        try await Task.sleep(for: .milliseconds(100))
        let countAfterResync = lock.withLock { casesListRequestCount }
        XCTAssertGreaterThan(countAfterResync, countAfterForegroundReconnect)
    }

    @MainActor
    func testWave5PerCaseSSESequencePreventsOverwriteRaceAndScopedTypingUnread() async {
        let suiteName = "keben.notif.wave5.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifWave5-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let center = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: temporaryDirectory,
            deliverNotificationHandler: { _, _, _ in },
            removeNotificationsHandler: { _ in },
            authorizationStatusHandler: { .authorized }
        )
        let session = AuthSession(
            userID: "usr_wave5_sse",
            username: "hs05",
            name: "HS 05",
            role: "student",
            prefs: UserPreferences(),
            hasPasscode: false,
            token: "tok_wave5",
            serverHost: "http://localhost:8080"
        )
        await center.bindSessionAsync(session)
        let config = URLSessionConfiguration.ephemeral
        let api = APIClient(configuration: config)

        let seqABefore = center.caseEventSequence(for: "case_A")
        let seqBBefore = center.caseEventSequence(for: "case_B")
        let seqCBefore = center.caseEventSequence(for: "case_C")

        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "case_updated", case_id: "case_A"),
            session: session,
            api: api
        )
        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "case_updated", case_id: "case_B"),
            session: session,
            api: api
        )

        XCTAssertGreaterThan(center.caseEventSequence(for: "case_A"), seqABefore)
        XCTAssertGreaterThan(center.caseEventSequence(for: "case_B"), seqBBefore)
        XCTAssertEqual(center.caseEventSequence(for: "case_C"), seqCBefore)
        XCTAssertGreaterThanOrEqual(center.caseListEventSequence, 2)

        let seqAAfterTargeted = center.caseEventSequence(for: "case_A")
        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "resync", case_id: nil),
            session: session,
            api: api
        )
        XCTAssertGreaterThan(center.caseEventSequence(for: "case_A"), seqAAfterTargeted)
        XCTAssertGreaterThan(center.caseEventSequence(for: "case_C"), seqCBefore)

        let hub = FriendRealtimeHub()
        hub.prepareForStream(userID: session.userID)
        XCTAssertFalse(hub.isPeerTyping("frd_A"))
        XCTAssertFalse(hub.isPeerTyping("frd_B"))
        hub.handleIncoming(
            event: FriendSSEEvent(type: "friend_typing", friendship_id: "frd_A", is_typing: true, expires_in_ms: 4000),
            eventID: "evt_1",
            userID: session.userID
        )
        XCTAssertTrue(hub.isPeerTyping("frd_A"))
        XCTAssertFalse(hub.isPeerTyping("frd_B"))
        hub.handleDisconnected()
        XCTAssertFalse(hub.isPeerTyping("frd_A"))
    }

    @MainActor
    func testWave7RealtimeLeavesSurvivePrepareForStreamAndEvictionWithObservationTracking() async {
        let hub = FriendRealtimeHub()
        let preStreamFired = OSAllocatedUnfairLock(initialState: false)
        withObservationTracking {
            _ = hub.eventSequence(for: "frd_open")
            _ = hub.isPeerTyping("frd_open")
        } onChange: {
            preStreamFired.withLock { $0 = true }
        }
        hub.prepareForStream(userID: "usr_obs_1")
        hub.handleIncoming(
            event: FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_open", action: "accepted"),
            eventID: "evt_obs_1",
            userID: "usr_obs_1"
        )
        XCTAssertTrue(preStreamFired.withLock { $0 })
        XCTAssertGreaterThan(hub.eventSequence(for: "frd_open"), 0)

        hub.setPinnedFriendship("frd_pinned")
        let pinnedFired = OSAllocatedUnfairLock(initialState: false)
        let evictedFired = OSAllocatedUnfairLock(initialState: false)
        withObservationTracking {
            _ = hub.eventSequence(for: "frd_pinned")
        } onChange: {
            pinnedFired.withLock { $0 = true }
        }
        withObservationTracking {
            _ = hub.eventSequence(for: "frd_evicted")
        } onChange: {
            evictedFired.withLock { $0 = true }
        }

        for index in 0..<300 {
            _ = hub.eventSequence(for: "frd_bulk_\(index)")
        }
        XCTAssertLessThanOrEqual(hub.allocatedFriendshipStateCount, 256)

        hub.handleIncoming(
            event: FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_pinned", action: "accepted"),
            eventID: "evt_obs_2",
            userID: "usr_obs_1"
        )
        XCTAssertTrue(pinnedFired.withLock { $0 })

        hub.handleIncoming(
            event: FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_evicted", action: "accepted"),
            eventID: "evt_obs_3",
            userID: "usr_obs_1"
        )
        XCTAssertTrue(evictedFired.withLock { $0 })
        XCTAssertGreaterThan(hub.eventSequence(for: "frd_evicted"), 0)

        let suiteName = "keben.notifications.wave7obs.\(UUID().uuidString)"
        let isolatedDefaults = UserDefaults(suiteName: suiteName)!
        let snapshotDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenWave7Obs-\(UUID().uuidString)", isDirectory: true)
        defer {
            isolatedDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: snapshotDir)
        }
        let center = MessageNotificationCenter(
            defaults: isolatedDefaults,
            snapshotDirectoryURL: snapshotDir,
            deliverNotificationHandler: { _, _, _ in },
            removeNotificationsHandler: { _ in },
            authorizationStatusHandler: { .authorized }
        )
        let caseSeqFired = OSAllocatedUnfairLock(initialState: false)
        withObservationTracking {
            _ = center.caseEventSequence(for: "case_prebind")
        } onChange: {
            caseSeqFired.withLock { $0 = true }
        }
        let session = AuthSession(
            userID: "usr_obs_1",
            username: "student_obs",
            name: "An",
            role: "student",
            prefs: UserPreferences(),
            hasPasscode: false,
            token: "tok_obs",
            serverHost: "http://localhost:8080"
        )
        await center.bindSessionAsync(session)
        let api = APIClient(configuration: .ephemeral)
        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "case_updated", case_id: "case_prebind"),
            session: session,
            api: api
        )
        XCTAssertTrue(caseSeqFired.withLock { $0 })
        XCTAssertGreaterThan(center.caseEventSequence(for: "case_prebind"), 0)

        let evictedCaseFired = OSAllocatedUnfairLock(initialState: false)
        withObservationTracking {
            _ = center.caseEventSequence(for: "case_evict_target")
        } onChange: {
            evictedCaseFired.withLock { $0 = true }
        }
        for index in 0..<300 {
            _ = center.caseEventSequence(for: "case_bulk_\(index)")
        }
        await center.handleRealtimeCaseEvent(
            CaseSSEEvent(type: "case_updated", case_id: "case_evict_target"),
            session: session,
            api: api
        )
        XCTAssertTrue(evictedCaseFired.withLock { $0 })
        XCTAssertGreaterThan(center.caseEventSequence(for: "case_evict_target"), 0)
    }

    @MainActor
    func testDiscreetModePurgesDeliveredMessageCategoryAndHashesPreferenceKeys() async throws {
        let suiteName = "keben.notif.security.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        let snapshotDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenNotifSecurity-\(UUID().uuidString)", isDirectory: true)
        defer {
            testDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: snapshotDir)
        }

        let userID = "usr_sec_hash_42"
        let legacyEnabledKey = "keben.msg.enabled.\(userID)"
        let legacyPromptedKey = "keben.msg.prompted.\(userID)"
        let hashedSuffix = MessageNotificationCenter.hashedPreferenceKeySuffix(for: userID)
        let hashedEnabledKey = "keben.msg.enabled.\(hashedSuffix)"
        let hashedPromptedKey = "keben.msg.prompted.\(hashedSuffix)"

        testDefaults.set(true, forKey: legacyEnabledKey)
        testDefaults.set(true, forKey: legacyPromptedKey)

        let removedCategoriesLock = OSAllocatedUnfairLock<[Set<String>]>(initialState: [])
        let center = MessageNotificationCenter(
            defaults: testDefaults,
            snapshotDirectoryURL: snapshotDir,
            deliverNotificationHandler: { _, _, _ in },
            removeNotificationsHandler: { _ in },
            authorizationStatusHandler: { .authorized },
            removeCategoryNotificationsHandler: { categories in
                removedCategoriesLock.withLock { $0.append(categories) }
            }
        )

        center.migrateLegacySnapshotsIfAvailable(isProtectedDataAvailable: true)
        XCTAssertNil(testDefaults.object(forKey: legacyEnabledKey))
        XCTAssertNil(testDefaults.object(forKey: legacyPromptedKey))
        XCTAssertEqual(testDefaults.object(forKey: hashedEnabledKey) as? Bool, true)
        XCTAssertEqual(testDefaults.object(forKey: hashedPromptedKey) as? Bool, true)

        let session = AuthSession(
            userID: userID,
            username: "hs42",
            name: "An",
            role: "student",
            prefs: UserPreferences(discreet_notifications: false),
            hasPasscode: false,
            token: "tok_sec_42",
            serverHost: "https://kebenba.example.com"
        )
        await center.bindSessionAsync(session)
        XCTAssertTrue(center.isEnabled)

        center.syncUserPreferences(UserPreferences(discreet_notifications: true))
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertNil(center.activeBanner)
        let categoriesAfterDiscreet = removedCategoriesLock.withLock { $0 }
        XCTAssertTrue(
            categoriesAfterDiscreet.contains([MessageNotificationCenter.messageCategoryIdentifier])
        )

        await center.removeDeliveredQuickReplyNotifications()
        let categoriesAfterQuickReply = removedCategoriesLock.withLock { $0 }
        XCTAssertTrue(
            categoriesAfterQuickReply.contains([
                MessageNotificationCenter.messageCategoryIdentifier,
                MessageNotificationCenter.caseCategoryIdentifier
            ])
        )
    }

    private func makeFriend(id: String, lastMessageAt: String?) -> FriendEntry {
        FriendEntry(
            friendship_id: id,
            friend_code: "FR-TEST1234",
            display_name: "Minh",
            status: "accepted",
            direction: nil,
            last_message_body: "Xin chào",
            last_message_at: lastMessageAt,
            created_at: "2026-12-08T00:00:00.000000Z",
            updated_at: lastMessageAt ?? "2026-12-08T00:00:00.000000Z"
        )
    }

    private func makeCase(id: String, updatedAt: String) -> CaseItem {
        CaseItem(
            id: id,
            case_code: "KB-1001",
            school_id: "sch_1",
            reporter_anon_code: "KB-ANON01",
            is_witness: false,
            category: .cyberbullying,
            imminent_danger: false,
            repeated: false,
            sleep_or_school_fear: false,
            lane: .yellow,
            status: .accepted,
            assigned_to: nil,
            escalated_to_school: false,
            description: "Mô tả",
            incident_location: nil,
            occurred_at: nil,
            sla_due_at: nil,
            resolution_note: nil,
            flagged_unreliable: false,
            created_at: "2026-12-08T00:00:00.000000Z",
            updated_at: updatedAt,
            closed_at: nil
        )
    }
}
