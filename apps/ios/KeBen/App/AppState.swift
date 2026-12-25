import Foundation
import Observation
import UIKit
import UserNotifications

struct FriendRealtimeEnvelope: Equatable, Sendable {
    let sequence: Int
    let eventID: String?
    let event: FriendSSEEvent
}

@MainActor
@Observable
private final class PeerFriendshipState {
    var eventSequence = 0
    var isPeerTyping = false
}

@MainActor
@Observable
final class FriendRealtimeHub {
    private static let maxBufferedEvents = 128
    private static let maxTrackedFriendshipStates = 256

    private(set) var isConnected = false
    private(set) var eventSequence = 0
    private(set) var reconnectNonce = 0
    private(set) var stateEpoch = 0

    @ObservationIgnored private var activeUserID: String?
    @ObservationIgnored private var lastEventID: String?
    @ObservationIgnored private var hasConnectedOnceForActiveUser = false
    @ObservationIgnored private var ringBuffer: [FriendRealtimeEnvelope?] = Array(repeating: nil, count: maxBufferedEvents)
    @ObservationIgnored private var ringHeadIndex = 0
    @ObservationIgnored private var ringCount = 0
    @ObservationIgnored private var activeTypingFriendshipIDs: Set<String> = []
    @ObservationIgnored private var typingExpiryTasks: [String: Task<Void, Never>] = [:]
    @ObservationIgnored private var friendshipStates: [String: PeerFriendshipState] = [:]
    @ObservationIgnored private var pinnedFriendshipID: String?
    @ObservationIgnored private var hasEvictedTrackedState = false

    var earliestSequence: Int {
        guard ringCount > 0 else { return 0 }
        return ringBuffer[ringHeadIndex]?.sequence ?? 0
    }

    var trackedFriendshipStateCount: Int {
        friendshipStates.values.reduce(0) { partial, state in
            partial + (state.eventSequence > 0 ? 1 : 0)
        }
    }

    var allocatedFriendshipStateCount: Int {
        friendshipStates.count
    }

    func setPinnedFriendship(_ friendshipID: String?) {
        pinnedFriendshipID = friendshipID
    }

    func clearPinnedFriendship(ifMatching friendshipID: String) {
        if pinnedFriendshipID == friendshipID {
            pinnedFriendshipID = nil
        }
    }

    private func selectEvictionCandidateID() -> String? {
        let nonPinned = friendshipStates.filter { $0.key != pinnedFriendshipID }
        if let nonTyping = nonPinned
            .filter({ !$0.value.isPeerTyping })
            .min(by: { $0.value.eventSequence < $1.value.eventSequence })?.key {
            return nonTyping
        }
        if let fallbackNonPinned = nonPinned
            .min(by: { $0.value.eventSequence < $1.value.eventSequence })?.key {
            return fallbackNonPinned
        }
        return friendshipStates.min(by: { $0.value.eventSequence < $1.value.eventSequence })?.key
    }

    private func friendshipState(for friendshipID: String, allowObservableMutation: Bool) -> PeerFriendshipState {
        if let existing = friendshipStates[friendshipID] {
            return existing
        }
        if friendshipStates.count >= Self.maxTrackedFriendshipStates,
           let evictedID = selectEvictionCandidateID() {
            typingExpiryTasks[evictedID]?.cancel()
            typingExpiryTasks.removeValue(forKey: evictedID)
            activeTypingFriendshipIDs.remove(evictedID)
            if let evictedState = friendshipStates.removeValue(forKey: evictedID),
               allowObservableMutation,
               evictedState.isPeerTyping {
                evictedState.isPeerTyping = false
            }
            hasEvictedTrackedState = true
        }
        let created = PeerFriendshipState()
        friendshipStates[friendshipID] = created
        return created
    }

    private func appendToRingBuffer(_ envelope: FriendRealtimeEnvelope) {
        if ringCount < Self.maxBufferedEvents {
            let writeIndex = (ringHeadIndex + ringCount) % Self.maxBufferedEvents
            ringBuffer[writeIndex] = envelope
            ringCount += 1
        } else {
            ringBuffer[ringHeadIndex] = envelope
            ringHeadIndex = (ringHeadIndex + 1) % Self.maxBufferedEvents
        }
    }

    private func clearRingBuffer() {
        for index in 0..<Self.maxBufferedEvents {
            ringBuffer[index] = nil
        }
        ringHeadIndex = 0
        ringCount = 0
    }

    func isPeerTyping(_ friendshipID: String) -> Bool {
        _ = stateEpoch
        return friendshipState(for: friendshipID, allowObservableMutation: false).isPeerTyping
    }

    func eventSequence(for friendshipID: String) -> Int {
        _ = stateEpoch
        return friendshipState(for: friendshipID, allowObservableMutation: false).eventSequence
    }

    func events(after sequence: Int) -> [FriendRealtimeEnvelope] {
        guard sequence < eventSequence,
              ringCount > 0,
              let oldest = ringBuffer[ringHeadIndex] else {
            return []
        }
        let oldestSequence = oldest.sequence
        let hasGap = sequence > 0 && sequence < oldestSequence - 1
        var result: [FriendRealtimeEnvelope] = []
        if hasGap {
            result.reserveCapacity(ringCount + 1)
            result.append(
                FriendRealtimeEnvelope(
                    sequence: eventSequence,
                    eventID: nil,
                    event: FriendSSEEvent(type: "resync")
                )
            )
            for offset in 0..<ringCount {
                let index = (ringHeadIndex + offset) % Self.maxBufferedEvents
                if let envelope = ringBuffer[index] {
                    result.append(envelope)
                }
            }
            return result
        }
        let startOffset = max(0, (sequence + 1) - oldestSequence)
        guard startOffset < ringCount else { return [] }
        result.reserveCapacity(ringCount - startOffset)
        for offset in startOffset..<ringCount {
            let index = (ringHeadIndex + offset) % Self.maxBufferedEvents
            if let envelope = ringBuffer[index], envelope.sequence > sequence {
                result.append(envelope)
            }
        }
        return result
    }

    func events(after sequence: Int, for friendshipID: String) -> [FriendRealtimeEnvelope] {
        guard sequence < eventSequence,
              ringCount > 0,
              let oldest = ringBuffer[ringHeadIndex] else {
            return []
        }
        let oldestSequence = oldest.sequence
        let hasGap = sequence > 0 && sequence < oldestSequence - 1
        var result: [FriendRealtimeEnvelope] = []
        let startOffset: Int
        if hasGap {
            result.append(
                FriendRealtimeEnvelope(
                    sequence: eventSequence,
                    eventID: nil,
                    event: FriendSSEEvent(type: "resync")
                )
            )
            startOffset = 0
        } else {
            startOffset = max(0, (sequence + 1) - oldestSequence)
        }
        guard startOffset < ringCount else { return result }
        for offset in startOffset..<ringCount {
            let index = (ringHeadIndex + offset) % Self.maxBufferedEvents
            guard let envelope = ringBuffer[index], envelope.sequence > sequence else { continue }
            if envelope.event.type == "resync" {
                result.append(envelope)
                continue
            }
            let targetID = envelope.event.friendship_id ?? envelope.event.message?.friendship_id
            if targetID == nil || targetID == friendshipID {
                result.append(envelope)
            }
        }
        return result
    }

    func lastEventID(for userID: String) -> String? {
        activeUserID == userID ? lastEventID : nil
    }

    func bindUser(_ userID: String?) {
        guard let userID, !userID.isEmpty else {
            resetForSignOut()
            return
        }
        prepareForStream(userID: userID)
    }

    func prepareForStream(userID: String) {
        guard activeUserID != userID else { return }
        let previousUserID = activeUserID
        activeUserID = userID
        lastEventID = nil
        hasConnectedOnceForActiveUser = false
        clearRingBuffer()
        clearAllTyping()
        if previousUserID == nil {
            for state in friendshipStates.values {
                if state.eventSequence != 0 {
                    state.eventSequence = 0
                }
                if state.isPeerTyping {
                    state.isPeerTyping = false
                }
            }
            if hasEvictedTrackedState {
                hasEvictedTrackedState = false
                stateEpoch &+= 1
            }
        } else {
            let hadTrackedStates = !friendshipStates.isEmpty || hasEvictedTrackedState
            pinnedFriendshipID = nil
            friendshipStates.removeAll()
            hasEvictedTrackedState = false
            if hadTrackedStates {
                stateEpoch &+= 1
            }
        }
    }

    func handleConnected(isReconnect: Bool) {
        isConnected = true
        if (isReconnect || hasConnectedOnceForActiveUser) && lastEventID == nil {
            reconnectNonce += 1
        }
        hasConnectedOnceForActiveUser = true
    }

    func handleDisconnected() {
        isConnected = false
        clearAllTyping()
    }

    func handleStreamEnded(for userID: String) {
        guard activeUserID == userID || activeUserID == nil else { return }
        isConnected = false
        clearAllTyping()
    }

    func resetForSignOut() {
        let hadTrackedStates = !friendshipStates.isEmpty || hasEvictedTrackedState
        isConnected = false
        activeUserID = nil
        lastEventID = nil
        hasConnectedOnceForActiveUser = false
        pinnedFriendshipID = nil
        clearRingBuffer()
        clearAllTyping()
        friendshipStates.removeAll()
        hasEvictedTrackedState = false
        if hadTrackedStates {
            stateEpoch &+= 1
        }
    }

    func handleIncoming(event: FriendSSEEvent, eventID: String?, userID: String) {
        guard activeUserID == userID else { return }
        if let eventID, !eventID.isEmpty {
            lastEventID = eventID
        }

        var removedFriendshipID: String?
        switch event.type {
        case "friend_typing":
            if let friendshipID = event.friendship_id, !friendshipID.isEmpty {
                if event.is_typing == true {
                    markPeerTyping(friendshipID: friendshipID, expiresInMs: event.expires_in_ms)
                } else {
                    clearPeerTyping(friendshipID: friendshipID)
                }
            }
            return
        case "friend_message":
            if let message = event.message, !message.is_mine {
                let friendshipID = event.friendship_id ?? message.friendship_id
                clearPeerTyping(friendshipID: friendshipID)
            }
        case "friendship_updated":
            if event.action == "removed", let friendshipID = event.friendship_id {
                clearPeerTyping(friendshipID: friendshipID)
                removedFriendshipID = friendshipID
            }
        default:
            break
        }

        eventSequence += 1
        let envelope = FriendRealtimeEnvelope(
            sequence: eventSequence,
            eventID: eventID,
            event: event
        )
        appendToRingBuffer(envelope)

        if let removedFriendshipID {
            if let removedState = friendshipStates.removeValue(forKey: removedFriendshipID) {
                removedState.eventSequence = eventSequence
                hasEvictedTrackedState = true
            } else if hasEvictedTrackedState {
                stateEpoch &+= 1
            }
            return
        }

        let targetID = event.friendship_id ?? event.message?.friendship_id
        if event.type == "resync" || targetID == nil {
            for state in friendshipStates.values {
                state.eventSequence = eventSequence
            }
            if hasEvictedTrackedState {
                stateEpoch &+= 1
            }
        } else if let targetID {
            let existed = friendshipStates[targetID] != nil
            friendshipState(for: targetID, allowObservableMutation: true).eventSequence = eventSequence
            if !existed && hasEvictedTrackedState {
                stateEpoch &+= 1
            }
        }
    }

    private func markPeerTyping(friendshipID: String, expiresInMs: Int?) {
        typingExpiryTasks[friendshipID]?.cancel()
        activeTypingFriendshipIDs.insert(friendshipID)
        let existed = friendshipStates[friendshipID] != nil
        let state = friendshipState(for: friendshipID, allowObservableMutation: true)
        if !state.isPeerTyping {
            state.isPeerTyping = true
        }
        if !existed && hasEvictedTrackedState {
            stateEpoch &+= 1
        }
        let expiryMilliseconds = max(1000, min(15_000, expiresInMs ?? 4500))
        typingExpiryTasks[friendshipID] = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(expiryMilliseconds))
            guard !Task.isCancelled else { return }
            self?.clearPeerTyping(friendshipID: friendshipID)
        }
    }

    private func clearPeerTyping(friendshipID: String) {
        typingExpiryTasks[friendshipID]?.cancel()
        typingExpiryTasks.removeValue(forKey: friendshipID)
        let wasTyping = activeTypingFriendshipIDs.remove(friendshipID) != nil
        if let state = friendshipStates[friendshipID] {
            if state.isPeerTyping {
                state.isPeerTyping = false
            }
        } else if wasTyping && hasEvictedTrackedState {
            stateEpoch &+= 1
        }
    }

    private func clearAllTyping() {
        for task in typingExpiryTasks.values {
            task.cancel()
        }
        typingExpiryTasks.removeAll()
        if !activeTypingFriendshipIDs.isEmpty {
            let typingIDs = activeTypingFriendshipIDs
            activeTypingFriendshipIDs.removeAll()
            for friendshipID in typingIDs {
                if let state = friendshipStates[friendshipID], state.isPeerTyping {
                    state.isPeerTyping = false
                }
            }
        }
    }
}

@MainActor
@Observable
final class AppState {
    static let dailyReminderIdentifier = "keben.daily.reminder"

    private(set) var session: AuthSession?
    private(set) var sessionPendingKeychainUnlock = false
    private(set) var isPasscodeUnlocked = false
    private(set) var passcodeLockEpoch = 0
    private(set) var lastLockWasManual = false
    private(set) var signingIn = false
    private(set) var friendsRefreshNonce = 0
    private(set) var authoritativeProfileSyncNonce = 0
    private(set) var lastTrustedServerDate: Date?
    private(set) var isCaseRealtimeConnected = false
    @ObservationIgnored private var authoritativeProfileUserID: String?
    var pendingReportConfirmation: (caseID: String, savedOnly: Bool)?

    var hasAuthoritativeProfileForCurrentSession: Bool {
        guard let userID = session?.userID else { return false }
        return authoritativeProfileUserID == userID
    }
    private(set) var isNetworkError = false
    var errorMessage: String? {
        didSet {
            if errorMessage == nil { isNetworkError = false }
        }
    }

    let api: APIClient
    let notifications: MessageNotificationCenter
    let friendRealtime: FriendRealtimeHub
    private static let maxCasesFetchRestarts = 2

    @MainActor
    private final class InFlightCasesFetch {
        let userID: String
        let token: String
        var waiters: [UUID: CheckedContinuation<[CaseItem], Error>] = [:]
        var task: Task<Void, Never>?
        var attemptGeneration: UInt64 = 0
        var restartCount = 0
        var cacheEpochAtStart: UInt64

        init(userID: String, token: String, cacheEpochAtStart: UInt64) {
            self.userID = userID
            self.token = token
            self.cacheEpochAtStart = cacheEpochAtStart
        }
    }

    @ObservationIgnored private var sessionMutationEpoch = 0
    @ObservationIgnored private var casesCacheEpoch: UInt64 = 0
    @ObservationIgnored private var cachedCases: [CaseItem]?
    @ObservationIgnored private var cachedCasesFetchedAt: Date = .distantPast
    @ObservationIgnored private var cachedCasesUserID: String?
    @ObservationIgnored private var inFlightCasesFetch: InFlightCasesFetch?
    @ObservationIgnored private var pendingFriendReconcileTask: Task<Void, Never>?
    @ObservationIgnored private var pendingCaseReconnectSyncTask: Task<Void, Never>?
    @ObservationIgnored private var pendingCaseEventTasks: [String: (id: UInt64, task: Task<Void, Never>)] = [:]
    @ObservationIgnored private var nextCaseEventTaskID: UInt64 = 0
    @ObservationIgnored private var friendRealtimeGeneration: UInt64 = 0
    @ObservationIgnored private var caseRealtimeGeneration: UInt64 = 0
    @ObservationIgnored private var caseLastEventID: String?
    @ObservationIgnored private var caseLastEventUserID: String?
    @ObservationIgnored private var hasConnectedCaseStreamForActiveUser = false

    init(
        api: APIClient = .shared,
        notifications: MessageNotificationCenter = .shared,
        friendRealtime: FriendRealtimeHub = FriendRealtimeHub(),
        initialSession: AuthSession? = nil
    ) {
        self.api = api
        self.notifications = notifications
        self.friendRealtime = friendRealtime
        if let initialSession {
            self.session = initialSession
            self.sessionPendingKeychainUnlock = false
            friendRealtime.bindUser(initialSession.role == "student" ? initialSession.userID : nil)
            notifications.bindSessionDeferred(initialSession)
            return
        }
        SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: UIApplication.shared.isProtectedDataAvailable
        )
        switch SharedStore.loadWithStatus() {
        case .loaded(let loadedSession):
            self.session = loadedSession
            self.sessionPendingKeychainUnlock = false
            friendRealtime.bindUser(loadedSession.role == "student" ? loadedSession.userID : nil)
            notifications.bindSessionDeferred(loadedSession)
        case .interactionNotAllowed:
            self.session = nil
            self.sessionPendingKeychainUnlock = true
        case .notFound:
            self.session = nil
            self.sessionPendingKeychainUnlock = false
            friendRealtime.bindUser(nil)
            notifications.bindSessionDeferred(nil)
        }
    }

    @discardableResult
    func reloadPendingKeychainSessionIfNeeded() -> Bool {
        guard session == nil, sessionPendingKeychainUnlock else { return false }
        SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: UIApplication.shared.isProtectedDataAvailable
        )
        switch SharedStore.loadWithStatus() {
        case .loaded(let loadedSession):
            sessionMutationEpoch += 1
            authoritativeProfileUserID = nil
            session = loadedSession
            sessionPendingKeychainUnlock = false
            friendRealtime.bindUser(loadedSession.role == "student" ? loadedSession.userID : nil)
            notifications.bindSessionDeferred(loadedSession)
            return true
        case .interactionNotAllowed:
            return false
        case .notFound:
            sessionPendingKeychainUnlock = false
            friendRealtime.bindUser(nil)
            notifications.bindSessionDeferred(nil)
            return false
        }
    }

    func restoreSession() async {
        if session == nil && sessionPendingKeychainUnlock {
            reloadPendingKeychainSessionIfNeeded()
        }
        guard var auth = session else { return }
        #if !targetEnvironment(simulator)
        if let legacyHost = APIClient.legacyHost,
           auth.serverHost == legacyHost,
           !APIClient.defaultHost.isEmpty {
            let migrated = AuthSession(
                userID: auth.userID,
                username: auth.username,
                name: auth.name,
                role: auth.role,
                schoolID: auth.schoolID,
                schoolName: auth.schoolName,
                anonCode: auth.anonCode,
                friendCode: auth.friendCode,
                prefs: auth.prefs,
                hasPasscode: auth.hasPasscode,
                token: auth.token,
                serverHost: APIClient.defaultHost
            )
            session = migrated
            SharedStore.saveAsync(migrated)
            auth = migrated
        }
        #endif
        let epochAtStart = sessionMutationEpoch
        do {
            let user = try await api.profile(for: auth)
            guard sessionMutationEpoch == epochAtStart,
                  session?.token == auth.token && session?.userID == auth.userID,
                  !Task.isCancelled else { return }
            let updated = makeSession(
                from: user,
                fallbackUsername: auth.username,
                token: auth.token,
                serverHost: auth.serverHost
            )
            if updated != session {
                session = updated
                SharedStore.saveAsync(updated)
            }
            friendRealtime.bindUser(updated.role == "student" ? updated.userID : nil)
            if let serverDate = api.latestServerDate {
                lastTrustedServerDate = serverDate
            }
            markAuthoritativeProfileSynced(for: updated.userID)
            await notifications.bindSessionAsync(updated)
            notifications.syncUserPreferences(updated.prefs)
        } catch let error as APIErr {
            guard session?.token == auth.token && session?.userID == auth.userID, !Task.isCancelled else { return }
            handleAuthTerminationIfNeeded(error)
        } catch {
        }
    }

    func login(username: String, password: String) async {
        await authenticate(fallbackUsername: username) {
            try await api.login(username: username, password: password)
        }
    }

    func registerStudent(inviteCode: String, username: String, password: String, name: String = "") async {
        await authenticate(fallbackUsername: username) {
            try await api.registerStudent(
                inviteCode: inviteCode,
                username: username,
                password: password,
                name: name
            )
        }
    }

    @discardableResult
    func updatePreferences(_ prefs: UserPreferences) async throws -> UserProfile {
        try await authorized { auth in
            let user = try await api.updatePreferences(prefs, for: auth)
            if session?.token == auth.token && session?.userID == auth.userID {
                let updated = makeSession(
                    from: user,
                    fallbackUsername: auth.username,
                    token: auth.token,
                    serverHost: auth.serverHost
                )
                sessionMutationEpoch += 1
                if updated != session {
                    session = updated
                    SharedStore.saveAsync(updated)
                }
                markAuthoritativeProfileSynced(for: updated.userID)
                notifications.syncUserPreferences(updated.prefs)
            }
            return user
        }
    }

    @discardableResult
    func setPasscode(currentPasscode: String? = nil, newPasscode: String) async throws -> UserProfile {
        try await authorized { auth in
            let user = try await api.setPasscode(
                currentPasscode: currentPasscode,
                newPasscode: newPasscode,
                for: auth
            )
            if session?.token == auth.token && session?.userID == auth.userID {
                let updated = makeSession(
                    from: user,
                    fallbackUsername: auth.username,
                    token: auth.token,
                    serverHost: auth.serverHost
                )
                sessionMutationEpoch += 1
                if updated != session {
                    session = updated
                    SharedStore.saveAsync(updated)
                }
                markAuthoritativeProfileSynced(for: updated.userID)
                notifications.syncUserPreferences(updated.prefs)
            }
            return user
        }
    }

    func clearPasscodeFlagAfterServerReset(for userID: String) {
        guard let current = session, current.userID == userID else { return }
        if current.hasPasscode {
            let updated = AuthSession(
                userID: current.userID,
                username: current.username,
                name: current.name,
                role: current.role,
                schoolID: current.schoolID,
                schoolName: current.schoolName,
                anonCode: current.anonCode,
                friendCode: current.friendCode,
                prefs: current.prefs,
                hasPasscode: false,
                token: current.token,
                serverHost: current.serverHost
            )
            sessionMutationEpoch += 1
            session = updated
            SharedStore.saveAsync(updated)
            Task { [api] in
                await api.invalidateCachedPath("/api/me")
            }
        }
        markAuthoritativeProfileSynced(for: userID)
    }

    private func markAuthoritativeProfileSynced(for userID: String) {
        authoritativeProfileUserID = userID
        authoritativeProfileSyncNonce &+= 1
    }

    func verifyPasscode(_ passcode: String) async throws -> Bool {
        try await authorized { auth in
            try await api.verifyPasscode(passcode, for: auth)
        }
    }

    func unlockPasscodeSession() {
        guard session != nil else { return }
        lastLockWasManual = false
        isPasscodeUnlocked = true
        notifications.setPasscodeLocked(false)
    }

    func lockPasscodeSession(manual: Bool = true) {
        lastLockWasManual = manual
        isPasscodeUnlocked = false
        passcodeLockEpoch &+= 1
        friendRealtimeGeneration &+= 1
        pendingFriendReconcileTask?.cancel()
        pendingFriendReconcileTask = nil
        friendRealtime.handleDisconnected()
        notifications.setPasscodeLocked(true)
        notifications.requestFriendsReconcile()
    }

    func bumpFriendsRefresh() {
        friendsRefreshNonce += 1
    }

    func runFriendRealtime(for auth: AuthSession) async {
        guard auth.role == "student", isPasscodeUnlocked else { return }
        friendRealtimeGeneration &+= 1
        let streamGeneration = friendRealtimeGeneration
        friendRealtime.prepareForStream(userID: auth.userID)
        let resumeID = friendRealtime.lastEventID(for: auth.userID)
        defer {
            if friendRealtimeGeneration == streamGeneration {
                pendingFriendReconcileTask?.cancel()
                pendingFriendReconcileTask = nil
                friendRealtime.handleStreamEnded(for: auth.userID)
            }
        }

        let stream = api.friendEventStream(for: auth, lastEventID: resumeID)
        for await update in stream {
            guard !Task.isCancelled,
                  isPasscodeUnlocked,
                  friendRealtimeGeneration == streamGeneration,
                  session?.token == auth.token,
                  session?.userID == auth.userID else {
                break
            }
            switch update {
            case .connected(let isReconnect):
                let hasLastEventID = friendRealtime.lastEventID(for: auth.userID) != nil
                friendRealtime.handleConnected(isReconnect: isReconnect)
                if !notifications.hasFriendsBaseline || !hasLastEventID || notifications.requiresFriendsReconcile {
                    scheduleFriendNotificationReconcile(for: auth, forceReconcileEpoch: isReconnect)
                }
            case .disconnected:
                friendRealtime.handleDisconnected()
            case .unauthorized(let apiError):
                friendRealtime.handleDisconnected()
                handleAuthTerminationIfNeeded(apiError)
                return
            case .event(let eventID, let event):
                friendRealtime.handleIncoming(event: event, eventID: eventID, userID: auth.userID)
                if event.type == "friend_message", let message = event.message {
                    let friendshipID = event.friendship_id ?? message.friendship_id
                    await notifications.handleRealtimeFriendMessage(
                        message,
                        friendshipID: friendshipID,
                        userID: auth.userID
                    )
                } else if event.type == "friend_message_recalled",
                          let friendshipID = event.friendship_id ?? event.message?.friendship_id {
                    let messageID = event.message_id ?? event.message?.id
                    await notifications.handleRealtimeFriendMessageRecalled(
                        friendshipID: friendshipID,
                        messageID: messageID,
                        isLatestMessage: event.is_latest_message == true,
                        userID: auth.userID
                    )
                } else if event.type == "friendship_updated",
                          event.action == "removed",
                          let friendshipID = event.friendship_id {
                    await notifications.handleRealtimeFriendshipRemoved(
                        friendshipID: friendshipID,
                        userID: auth.userID
                    )
                } else if event.type == "resync" {
                    scheduleFriendNotificationReconcile(for: auth)
                }
            }
        }
    }

    func runCaseRealtime(for auth: AuthSession) async {
        guard auth.role == "student" else { return }
        caseRealtimeGeneration &+= 1
        let streamGeneration = caseRealtimeGeneration
        if caseLastEventUserID != auth.userID {
            caseLastEventUserID = auth.userID
            caseLastEventID = nil
            hasConnectedCaseStreamForActiveUser = false
        }
        defer {
            if caseRealtimeGeneration == streamGeneration {
                isCaseRealtimeConnected = false
                cancelPendingCaseRealtimeWork()
            }
        }
        let stream = api.caseEventStream(for: auth, lastEventID: caseLastEventID)
        for await update in stream {
            guard !Task.isCancelled,
                  caseRealtimeGeneration == streamGeneration,
                  session?.token == auth.token,
                  session?.userID == auth.userID else {
                break
            }
            let shouldContinue = await processCaseRealtimeUpdate(
                update,
                for: auth,
                generation: streamGeneration
            )
            if !shouldContinue {
                return
            }
        }
    }

    @discardableResult
    func processCaseRealtimeUpdate(
        _ update: CaseStreamUpdate,
        for auth: AuthSession,
        generation: UInt64? = nil
    ) async -> Bool {
        let activeGeneration = generation ?? caseRealtimeGeneration
        if caseLastEventUserID != auth.userID {
            caseLastEventUserID = auth.userID
            caseLastEventID = nil
            hasConnectedCaseStreamForActiveUser = false
        }
        switch update {
        case .connected(let isReconnect):
            isCaseRealtimeConnected = true
            let shouldReconcile = isReconnect || hasConnectedCaseStreamForActiveUser
            hasConnectedCaseStreamForActiveUser = true
            if shouldReconcile {
                invalidateCasesCache()
                scheduleCaseReconnectSync(for: auth, generation: activeGeneration)
            }
            return true
        case .disconnected:
            isCaseRealtimeConnected = false
            notifications.requestCasesReconcile()
            return true
        case .unauthorized(let apiError):
            isCaseRealtimeConnected = false
            handleAuthTerminationIfNeeded(apiError)
            return false
        case .event(let eventID, let event):
            if let eventID, !eventID.isEmpty, caseLastEventUserID == auth.userID {
                caseLastEventID = eventID
            }
            invalidateCasesCache()
            await dispatchRealtimeCaseEvent(event, auth: auth, generation: activeGeneration)
            if event.type == "resync" {
                scheduleCaseReconnectSync(for: auth, generation: activeGeneration)
            }
            return true
        }
    }

    private func cancelPendingCaseRealtimeWork() {
        pendingCaseReconnectSyncTask?.cancel()
        pendingCaseReconnectSyncTask = nil
        for entry in pendingCaseEventTasks.values {
            entry.task.cancel()
        }
        pendingCaseEventTasks.removeAll()
    }

    private func scheduleCaseReconnectSync(for auth: AuthSession, generation: UInt64) {
        pendingCaseReconnectSyncTask?.cancel()
        pendingCaseReconnectSyncTask = Task { @MainActor [weak self] in
            guard let self else { return }
            let maxPages = 4
            for page in 0..<maxPages {
                guard !Task.isCancelled,
                      self.caseRealtimeGeneration == generation,
                      self.session?.token == auth.token,
                      self.session?.userID == auth.userID else {
                    return
                }
                let outcome = await self.syncMessageNotificationsWithOutcome(force: true)
                guard outcome.hasMoreChangedCases && !outcome.failed && page + 1 < maxPages else {
                    return
                }
                try? await Task.sleep(for: .milliseconds(250))
            }
        }
    }

    private func dispatchRealtimeCaseEvent(
        _ event: CaseSSEEvent,
        auth: AuthSession,
        generation: UInt64
    ) async {
        let shouldDispatchAsync = (event.type == "case_message" || event.type == "case_deleted")
            && (event.case_id?.isEmpty == false)
        guard shouldDispatchAsync, let caseID = event.case_id else {
            await notifications.handleRealtimeCaseEvent(event, session: auth, api: api)
            return
        }
        pendingCaseEventTasks[caseID]?.task.cancel()
        nextCaseEventTaskID &+= 1
        let taskID = nextCaseEventTaskID
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.pendingCaseEventTasks[caseID]?.id == taskID {
                    self.pendingCaseEventTasks.removeValue(forKey: caseID)
                }
            }
            guard !Task.isCancelled,
                  self.caseRealtimeGeneration == generation,
                  self.session?.token == auth.token,
                  self.session?.userID == auth.userID else {
                return
            }
            await self.notifications.handleRealtimeCaseEvent(event, session: auth, api: self.api)
        }
        pendingCaseEventTasks[caseID] = (id: taskID, task: task)
    }

    private func scheduleFriendNotificationReconcile(
        for auth: AuthSession,
        forceReconcileEpoch: Bool = true
    ) {
        if forceReconcileEpoch || !notifications.requiresFriendsReconcile {
            notifications.requestFriendsReconcile()
        }
        pendingFriendReconcileTask?.cancel()
        pendingFriendReconcileTask = Task { @MainActor [weak self] in
            guard let self else { return }
            let retryBackoffSeconds = [1, 3, 8]
            var failedRetries = 0
            var stalledRetries = 0
            while !Task.isCancelled,
                  self.session?.token == auth.token,
                  self.session?.userID == auth.userID,
                  self.notifications.isInAppTrackingEnabled,
                  self.notifications.requiresFriendsReconcile {
                if self.notifications.isSyncInProgress {
                    if let inFlightOutcome = await self.notifications.awaitInFlightSync(),
                       inFlightOutcome.reconciledFriends || !self.notifications.requiresFriendsReconcile {
                        break
                    }
                    continue
                }
                let outcome = await self.syncMessageNotificationsWithOutcome(force: true)
                if outcome.reconciledFriends || !self.notifications.requiresFriendsReconcile {
                    break
                }
                if outcome.hasMoreChangedFriends && !outcome.failed {
                    failedRetries = 0
                    stalledRetries = 0
                    try? await Task.sleep(for: .milliseconds(250))
                    continue
                }
                if outcome.failed {
                    guard failedRetries < retryBackoffSeconds.count else {
                        break
                    }
                    let delay = retryBackoffSeconds[failedRetries]
                    failedRetries += 1
                    try? await Task.sleep(for: .seconds(delay))
                    continue
                }
                guard stalledRetries < retryBackoffSeconds.count else {
                    break
                }
                let delay = retryBackoffSeconds[stalledRetries]
                stalledRetries += 1
                try? await Task.sleep(for: .seconds(delay))
            }
        }
    }

    func fetchCasesCoalesced(maxAge: TimeInterval = 0) async throws -> [CaseItem] {
        try Task.checkCancellation()
        guard let auth = session else {
            throw APIErr.server(401, "unauthorized")
        }
        let userID = auth.userID
        if maxAge > 0,
           cachedCasesUserID == userID,
           let cached = cachedCases,
           Date().timeIntervalSince(cachedCasesFetchedAt) < maxAge {
            return cached
        }

        let activeFetch: InFlightCasesFetch
        if let existing = inFlightCasesFetch,
           existing.userID == userID,
           existing.token == auth.token {
            activeFetch = existing
        } else {
            if let stale = inFlightCasesFetch {
                cancelCasesFetch(stale, failWaiters: true)
            }
            let created = InFlightCasesFetch(
                userID: userID,
                token: auth.token,
                cacheEpochAtStart: casesCacheEpoch
            )
            inFlightCasesFetch = created
            startCasesFetchTask(for: created, auth: auth, invalidateNetworkCache: false)
            activeFetch = created
        }

        let waiterID = UUID()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                if Task.isCancelled {
                    continuation.resume(throwing: CancellationError())
                    if activeFetch.waiters.isEmpty {
                        cancelCasesFetch(activeFetch, failWaiters: false)
                    }
                    return
                }
                activeFetch.waiters[waiterID] = continuation
            }
        } onCancel: {
            Task { @MainActor [weak self, weak activeFetch] in
                guard let self, let activeFetch else { return }
                self.cancelCasesWaiter(id: waiterID, on: activeFetch)
            }
        }
    }

    private func startCasesFetchTask(
        for fetch: InFlightCasesFetch,
        auth: AuthSession,
        invalidateNetworkCache: Bool
    ) {
        fetch.task?.cancel()
        fetch.attemptGeneration &+= 1
        fetch.cacheEpochAtStart = casesCacheEpoch
        let attemptGeneration = fetch.attemptGeneration
        let apiClient = api
        fetch.task = Task { @MainActor [weak self, weak fetch] in
            let outcome: Result<[CaseItem], Error>
            do {
                if invalidateNetworkCache {
                    await apiClient.invalidateCachedPath("/api/cases")
                    try Task.checkCancellation()
                }
                outcome = .success(try await apiClient.listCases(for: auth))
            } catch {
                outcome = .failure(error)
            }
            guard let self, let fetch else { return }
            self.finishCasesFetch(fetch, attemptGeneration: attemptGeneration, outcome: outcome)
        }
    }

    private func cancelCasesWaiter(id: UUID, on fetch: InFlightCasesFetch) {
        guard let continuation = fetch.waiters.removeValue(forKey: id) else { return }
        continuation.resume(throwing: CancellationError())
        if fetch.waiters.isEmpty {
            cancelCasesFetch(fetch, failWaiters: false)
        }
    }

    private func cancelCasesFetch(_ fetch: InFlightCasesFetch, failWaiters: Bool) {
        if inFlightCasesFetch === fetch {
            inFlightCasesFetch = nil
        }
        fetch.attemptGeneration &+= 1
        fetch.task?.cancel()
        fetch.task = nil
        if failWaiters {
            let waiters = fetch.waiters
            fetch.waiters.removeAll()
            for continuation in waiters.values {
                continuation.resume(throwing: CancellationError())
            }
        }
    }

    private func finishCasesFetch(
        _ fetch: InFlightCasesFetch,
        attemptGeneration: UInt64,
        outcome: Result<[CaseItem], Error>
    ) {
        guard inFlightCasesFetch === fetch,
              fetch.attemptGeneration == attemptGeneration else {
            return
        }
        inFlightCasesFetch = nil
        fetch.task = nil
        switch outcome {
        case .success(let items):
            if session?.userID == fetch.userID
                && session?.token == fetch.token
                && casesCacheEpoch == fetch.cacheEpochAtStart {
                recordFetchedCases(items, for: fetch.userID)
            }
        case .failure(let error):
            if let apiError = error as? APIErr,
               session?.token == fetch.token && session?.userID == fetch.userID {
                handleAuthTerminationIfNeeded(apiError)
            }
        }
        let waiters = fetch.waiters
        fetch.waiters.removeAll()
        for continuation in waiters.values {
            continuation.resume(with: outcome)
        }
    }

    func recordFetchedCases(_ items: [CaseItem], for userID: String? = nil) {
        let resolvedUserID = userID ?? session?.userID
        guard let resolvedUserID else { return }
        cachedCases = items
        cachedCasesFetchedAt = Date()
        cachedCasesUserID = resolvedUserID
    }

    func cachedCasesAge(for userID: String? = nil) -> TimeInterval? {
        let resolvedUserID = userID ?? session?.userID
        guard let resolvedUserID,
              cachedCasesUserID == resolvedUserID,
              cachedCases != nil else {
            return nil
        }
        return Date().timeIntervalSince(cachedCasesFetchedAt)
    }

    func invalidateCasesCache() {
        invalidateCasesCache(restartActiveFetch: true)
    }

    private func invalidateCasesCache(restartActiveFetch: Bool) {
        casesCacheEpoch &+= 1
        cachedCases = nil
        cachedCasesFetchedAt = .distantPast
        cachedCasesUserID = nil
        guard let active = inFlightCasesFetch else { return }

        if restartActiveFetch,
           let auth = session,
           auth.userID == active.userID,
           auth.token == active.token,
           !active.waiters.isEmpty {
            if active.restartCount < Self.maxCasesFetchRestarts {
                active.restartCount += 1
                startCasesFetchTask(for: active, auth: auth, invalidateNetworkCache: true)
            }
            return
        }

        cancelCasesFetch(active, failWaiters: true)
    }

    @discardableResult
    func syncMessageNotifications(force: Bool = false) async -> Bool {
        await syncMessageNotificationsWithOutcome(force: force).hadAnySuccess
    }

    @discardableResult
    func syncMessageNotificationsWithOutcome(force: Bool = false) async -> MessageSyncOutcome {
        guard let auth = session, auth.role == "student" else { return .skipped }
        let skipFriends = !force && friendRealtime.isConnected && !notifications.requiresFriendsReconcile
        let skipCases = !force && isCaseRealtimeConnected && !notifications.requiresCasesReconcile
        return await notifications.syncNow(
            using: api,
            session: auth,
            force: force,
            skipFriendsFetch: skipFriends,
            skipCasesFetch: skipCases,
            casesProvider: { [weak self, apiClient = api] in
                guard let self else {
                    return try await apiClient.listCases(for: auth)
                }
                return try await self.fetchCasesCoalesced(maxAge: force ? 0 : 12)
            }
        ) { [weak self] error in
            guard let self,
                  self.session?.token == auth.token,
                  self.session?.userID == auth.userID else { return }
            self.handleAuthTerminationIfNeeded(error)
        }
    }

    static func clearDailyReminder() {
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [dailyReminderIdentifier])
        center.removeDeliveredNotifications(withIdentifiers: [dailyReminderIdentifier])
    }

    func authorized<Value>(_ operation: (AuthSession) async throws -> Value) async throws -> Value {
        guard let auth = session else {
            throw APIErr.server(401, "unauthorized")
        }
        do {
            return try await operation(auth)
        } catch let error as APIErr {
            if session?.token == auth.token && session?.userID == auth.userID {
                handleAuthTerminationIfNeeded(error)
            }
            throw error
        }
    }

    func signOut() {
        let activeSession = session
        sessionMutationEpoch += 1
        friendRealtimeGeneration &+= 1
        caseRealtimeGeneration &+= 1
        pendingFriendReconcileTask?.cancel()
        pendingFriendReconcileTask = nil
        cancelPendingCaseRealtimeWork()
        isCaseRealtimeConnected = false
        SharedStore.clearAsync()
        Self.clearDailyReminder()
        QRCodeImageRenderer.clearCache()
        notifications.clearForSignOut(userID: activeSession?.userID)
        friendRealtime.resetForSignOut()
        caseLastEventID = nil
        caseLastEventUserID = nil
        hasConnectedCaseStreamForActiveUser = false
        invalidateCasesCache(restartActiveFetch: false)
        authoritativeProfileUserID = nil
        session = nil
        pendingReportConfirmation = nil
        sessionPendingKeychainUnlock = false
        lastLockWasManual = true
        isPasscodeUnlocked = false
        passcodeLockEpoch &+= 1
        notifications.setPasscodeLocked(true)
        errorMessage = nil
        let tokenToClear = activeSession?.token
        Task { [api] in
            await api.clearETagCache(matchingToken: tokenToClear)
            if let activeSession {
                try? await api.logout(for: activeSession)
            }
        }
    }

    private func authenticate(
        fallbackUsername: String,
        operation: () async throws -> AuthResponse
    ) async {
        guard !signingIn, session == nil else { return }
        signingIn = true
        errorMessage = nil
        defer { signingIn = false }

        do {
            let auth = try await operation()
            let next = makeSession(
                from: auth.user,
                fallbackUsername: fallbackUsername,
                token: auth.token,
                serverHost: APIClient.defaultHost
            )
            await api.clearETagCache(activatingToken: next.token)
            sessionMutationEpoch += 1
            SharedStore.saveAsync(next)
            notifications.setPasscodeLocked(true)
            await notifications.bindSessionAsync(next)
            friendRealtime.bindUser(next.role == "student" ? next.userID : nil)
            if let serverDate = api.latestServerDate {
                lastTrustedServerDate = serverDate
            }
            session = next
            markAuthoritativeProfileSynced(for: next.userID)
            sessionPendingKeychainUnlock = false
            lastLockWasManual = false
            isPasscodeUnlocked = false
        } catch let error as APIErr where error.isNetworkError {
            isNetworkError = true
            errorMessage = error.localizedDescription
        } catch let error as URLError {
            isNetworkError = true
            errorMessage = Self.networkErrorMessage(for: error)
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func makeSession(
        from user: UserProfile,
        fallbackUsername: String,
        token: String,
        serverHost: String
    ) -> AuthSession {
        AuthSession(
            userID: user.id,
            username: user.username ?? fallbackUsername,
            name: user.name ?? "",
            role: user.role ?? "student",
            schoolID: user.school_id,
            schoolName: user.school_name,
            anonCode: user.anon_code,
            friendCode: user.friend_code,
            prefs: user.prefs ?? UserPreferences(),
            hasPasscode: user.has_passcode ?? false,
            token: token,
            serverHost: serverHost
        )
    }

    private func handleAuthTerminationIfNeeded(_ error: APIErr) {
        if case .server(401, _) = error {
            expireSession(message: "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại.")
        } else if APIClient.isAccountDisabledError(error) {
            expireSession(message: "Tài khoản này đã tạm khóa. Hãy liên hệ nhà trường để được hỗ trợ.")
        }
    }

    private func expireSession(message: String) {
        let previousUserID = session?.userID
        let tokenToClear = session?.token
        sessionMutationEpoch += 1
        friendRealtimeGeneration &+= 1
        caseRealtimeGeneration &+= 1
        pendingFriendReconcileTask?.cancel()
        pendingFriendReconcileTask = nil
        cancelPendingCaseRealtimeWork()
        isCaseRealtimeConnected = false
        SharedStore.clearAsync()
        Self.clearDailyReminder()
        QRCodeImageRenderer.clearCache()
        notifications.clearForSignOut(userID: previousUserID)
        friendRealtime.resetForSignOut()
        caseLastEventID = nil
        caseLastEventUserID = nil
        hasConnectedCaseStreamForActiveUser = false
        invalidateCasesCache(restartActiveFetch: false)
        Task { [api] in
            await api.clearETagCache(matchingToken: tokenToClear)
        }
        authoritativeProfileUserID = nil
        session = nil
        pendingReportConfirmation = nil
        sessionPendingKeychainUnlock = false
        lastLockWasManual = true
        isPasscodeUnlocked = false
        passcodeLockEpoch &+= 1
        notifications.setPasscodeLocked(true)
        errorMessage = message
    }

    private static func networkErrorMessage(for error: URLError) -> String {
        error.code == .timedOut
            ? "Máy chủ phản hồi quá chậm. Vui lòng thử lại."
            : "Không thể kết nối tới máy chủ. Kiểm tra mạng rồi thử lại."
    }
}
