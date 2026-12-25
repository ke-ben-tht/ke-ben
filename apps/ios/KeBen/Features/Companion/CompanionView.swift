import Observation
import SwiftUI

struct CompanionDisplayItem: Identifiable, Equatable {
    let message: CompanionMessage
    let isFirstMessage: Bool
    let isFirstInRun: Bool
    let isLastInRun: Bool
    let showsAvatar: Bool

    var id: UUID { message.id }
}

@MainActor
@Observable
final class CompanionSessionState {
    var messages: [CompanionMessage] = [] {
        didSet {
            rebuildDisplayItems()
        }
    }
    private(set) var displayItems: [CompanionDisplayItem] = []
    var sessionID: String?
    var draftFlow: CompanionFlow?
    var draftText = ""
    var pendingMessageID: UUID? {
        didSet {
            if (oldValue == nil) != (pendingMessageID == nil) {
                rebuildDisplayItems()
            }
        }
    }
    var latestResponse: AITurnResponse?
    var failedSendAttempt: FailedSendAttempt?
    var animatingAssistantMessageID: UUID?
    @ObservationIgnored var sendTask: Task<Void, Never>?
    @ObservationIgnored private var sendToken: UInt64 = 0
    var spamGuard = ChatSpamGuard()
    var replyEventNonce = 0
    var lastReplyAnnouncement: String?
    var lastReplyWasCrisis = false
    var scrollNonce = 0
    var rateLimitEventNonce = 0
    var lastRateLimitNotice: RateLimitCooldownNotice?

    var isRedCrisisActive: Bool {
        guard let latestResponse else { return false }
        return latestResponse.create_red_case || latestResponse.level == "red"
    }

    func isTurnLimitReached(_ response: AITurnResponse) -> Bool {
        response.turn_limit_reached || (response.max_turns > 0 && response.turn >= response.max_turns)
    }

    var isConversationClosed: Bool {
        guard let latestResponse else { return false }
        return isRedCrisisActive || isTurnLimitReached(latestResponse)
    }

    var hasConversation: Bool {
        !messages.isEmpty
            || latestResponse != nil
            || !draftText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    func cancelPendingSend() {
        sendTask?.cancel()
    }

    func reset() {
        sendToken &+= 1
        sendTask?.cancel()
        sendTask = nil
        animatingAssistantMessageID = nil
        messages = []
        sessionID = nil
        latestResponse = nil
        draftFlow = nil
        draftText = ""
        pendingMessageID = nil
        failedSendAttempt = nil
        spamGuard.reset()
        lastReplyAnnouncement = nil
        lastReplyWasCrisis = false
        lastRateLimitNotice = nil
    }

    private func rebuildDisplayItems() {
        guard !messages.isEmpty else {
            if !displayItems.isEmpty {
                displayItems = []
            }
            return
        }
        let hasPendingReply = pendingMessageID != nil
        var items: [CompanionDisplayItem] = []
        items.reserveCapacity(messages.count)
        let lastIndex = messages.count - 1
        for index in messages.indices {
            let message = messages[index]
            let prevRole = index > 0 ? messages[index - 1].role : nil
            let nextRole = index < lastIndex ? messages[index + 1].role : nil
            let isFirstInRun = prevRole != message.role
            let isLastInRun = nextRole != message.role
                || (hasPendingReply && index == lastIndex && message.role == .user)
            items.append(
                CompanionDisplayItem(
                    message: message,
                    isFirstMessage: index == 0,
                    isFirstInRun: isFirstInRun,
                    isLastInRun: isLastInRun,
                    showsAvatar: message.role == .assistant && isLastInRun
                )
            )
        }
        if displayItems != items {
            displayItems = items
        }
    }

    func send(
        _ message: CompanionMessage,
        flow: String,
        turnID: String = UUID().uuidString,
        who5AssessmentID: String? = nil,
        app: AppState,
        nickname: String,
        messageAnimation: Animation?
    ) {
        guard app.session?.role == "student",
              !isConversationClosed,
              pendingMessageID == nil,
              let userID = app.session?.userID else {
            return
        }
        failedSendAttempt = nil
        animatingAssistantMessageID = nil
        withAnimation(messageAnimation) {
            pendingMessageID = message.id
        }
        scrollNonce += 1

        let currentSessionID = sessionID ?? UUID().uuidString
        sessionID = currentSessionID
        let request = AITurnRequest(
            session_id: currentSessionID,
            turn_id: turnID,
            message: message.text,
            flow: flow,
            ai_nickname: nickname,
            who5_assessment_id: who5AssessmentID
        )

        sendToken &+= 1
        let currentSendToken = sendToken
        sendTask = Task { [weak self] in
            guard let self else { return }
            defer {
                if self.sendToken == currentSendToken {
                    self.sendTask = nil
                }
                if self.pendingMessageID == message.id {
                    withAnimation(messageAnimation) {
                        self.pendingMessageID = nil
                    }
                    self.scrollNonce += 1
                }
            }
            guard app.session?.userID == userID else { return }

            do {
                let response = try await app.authorized { auth in
                    try await app.api.aiTurn(request, for: auth)
                }
                guard app.session?.userID == userID, self.pendingMessageID == message.id else { return }
                if !response.create_red_case && response.level != "red" {
                    try Task.checkCancellation()
                }
                let isCrisis = response.create_red_case || response.level == "red"
                if !isCrisis {
                    self.spamGuard.recordSent(text: message.text)
                }
                self.latestResponse = response
                self.sessionID = isCrisis ? nil : response.session_id
                if !response.reply.isEmpty {
                    let replyMessage = CompanionMessage(role: .assistant, text: response.reply)
                    self.animatingAssistantMessageID = isCrisis ? nil : replyMessage.id
                    withAnimation(isCrisis ? nil : messageAnimation) {
                        self.pendingMessageID = nil
                        self.messages.append(replyMessage)
                    }
                    self.lastReplyAnnouncement = "\(nickname): \(response.reply)"
                    self.lastReplyWasCrisis = isCrisis
                    self.replyEventNonce += 1
                    self.scrollNonce += 1
                }
            } catch {
                guard app.session?.userID == userID, self.pendingMessageID == message.id else { return }
                if let apiError = error as? APIErr, apiError.isRateLimited {
                    let wait = min(15, max(2, apiError.retryAfterSeconds ?? 5))
                    let notice = self.spamGuard.applyServerCooldown(seconds: TimeInterval(wait))
                    self.lastRateLimitNotice = notice
                    self.rateLimitEventNonce += 1
                }
                let retryAction: RetryAction
                if case APIErr.server(409, "chat session interrupted") = error {
                    self.sessionID = nil
                    retryAction = .newSessionAndTurnID
                } else if case APIErr.server(409, "chat turn ID already used") = error {
                    retryAction = .freshTurnID
                } else {
                    retryAction = .sameTurn
                }
                self.failedSendAttempt = FailedSendAttempt(
                    message: message,
                    flow: flow,
                    turnID: turnID,
                    who5AssessmentID: who5AssessmentID,
                    retryAction: retryAction,
                    error: Task.isCancelled || error is CancellationError
                        ? "Đã dừng chờ phản hồi."
                        : error.localizedDescription
                )
            }
        }
    }
}

struct CompanionView: View {
    var app: AppState
    var sessionState: CompanionSessionState
    var isTabVisible: Bool = true
    @Binding var pendingWHO5Handoff: WHO5ChatHandoff?
    var onTriggerRedReport: () -> Void = {}
    var onOpenReport: (_ prefilledDraft: String) -> Void = { _ in }
    var onOpenCases: () -> Void = {}

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.openURL) private var openURL
    @AccessibilityFocusState(for: .voiceOver) private var crisisTitleFocused: Bool

    @State private var hasNonEmptyDraft = false
    @State private var composerCommand: CompanionComposerCommand?
    @State private var nextComposerCommandID = 0
    @State private var isNearLatest = true
    @State private var lastStableNearLatest = true
    @State private var lastAnchorBoundsHeight: CGFloat = 0
    @State private var hasUnseenReply = false
    @State private var scrollViewportHeight: CGFloat = 0
    @State private var scrollRequest = 0
    @State private var showsProfile = false
    @State private var confirmsNewSession = false
    @State private var hasAnnouncedCrisisCard = false
    @State private var pendingGuidedFlow: CompanionFlow?
    @State private var pendingWHO5Confirmation: WHO5ChatHandoff?
    @State private var pendingEditFailedAttempt: FailedSendAttempt?
    @State private var pendingDiscardFailedAttempt: FailedSendAttempt?
    @State private var aiReplyHapticTrigger = 0
    @State private var copyFeedbackPulse = 0
    @State private var sendErrorPulse = 0
    @State private var statusToast: StatusToast?
    @State private var rateLimitNotice: RateLimitCooldownNotice?
    @State private var rateLimitNoticeTask: Task<Void, Never>?
    @State private var rateLimitShakeCount = 0
    @State private var dialFallbackNumber = "111"
    @State private var showsDialFallbackAlert = false
    @State private var isViewVisible = true

    private enum TranscriptAnchor: Hashable {
        case latest
    }

    private var isStudentAccount: Bool {
        app.session?.role == "student"
    }

    private var nickname: String {
        app.session?.prefs.effectiveAINickname ?? UserPreferences().effectiveAINickname
    }

    private var isRedCrisisActive: Bool {
        sessionState.isRedCrisisActive
    }

    private func isTurnLimitReached(_ response: AITurnResponse) -> Bool {
        sessionState.isTurnLimitReached(response)
    }

    private var isConversationClosed: Bool {
        sessionState.isConversationClosed
    }

    private var canSend: Bool {
        isStudentAccount
            && !isConversationClosed
            && sessionState.pendingMessageID == nil
            && sessionState.failedSendAttempt == nil
    }

    private var hasConversation: Bool {
        sessionState.hasConversation || hasNonEmptyDraft
    }

    private var showsWelcomeState: Bool {
        sessionState.messages.isEmpty && sessionState.pendingMessageID == nil && !isConversationClosed
    }

    private var chatCanvasBackground: Color {
        AppTheme.canvasBackground
    }

    private var prefilledReportDraft: String {
        guard sessionState.latestResponse?.flow == CompanionFlow.draftMessage.rawValue,
              let lastAssistant = sessionState.messages.last(where: { $0.role == .assistant }) else {
            return ""
        }
        return lastAssistant.text
    }

    @ViewBuilder
    private var mainContent: some View {
        Group {
            if isStudentAccount {
                VStack(spacing: 0) {
                    transcript

                    if showsWelcomeState && !dynamicTypeSize.isAccessibilitySize {
                        quickSuggestionStrip
                    }

                    if !isConversationClosed {
                        if let rateLimitNotice {
                            RateLimitCountdownBanner(notice: rateLimitNotice)
                                .padding(.horizontal, AppLayout.pageHorizontal)
                                .padding(.top, 8)
                                .frame(maxWidth: AppLayout.readingMaxWidth)
                                .frame(maxWidth: .infinity)
                        }
                        CompanionComposerBar(
                            initialDraft: sessionState.draftText,
                            canSend: canSend,
                            isInputDisabled: false,
                            backgroundColor: chatCanvasBackground,
                            command: composerCommand,
                            onStartGuidedFlow: { flow in
                                startGuidedFlow(flow)
                            },
                            onDraftPresenceChanged: { isNonEmpty in
                                if hasNonEmptyDraft != isNonEmpty {
                                    hasNonEmptyDraft = isNonEmpty
                                }
                                if !isNonEmpty && sessionState.draftFlow != nil {
                                    sessionState.draftFlow = nil
                                }
                            },
                            onSyncDraftText: { text in
                                sessionState.draftText = text
                            },
                            onSendDraft: { text in
                                sendDraft(text: text)
                            }
                        )
                    }
                }
                .modifier(HorizontalShakeEffect(amount: reduceMotion ? 0 : 10, animatableData: CGFloat(rateLimitShakeCount)))
            } else {
                ContentUnavailableView {
                    Label("Dành cho học sinh", systemImage: "bubble.left.and.bubble.right")
                } description: {
                    Text("Hãy dùng tài khoản học sinh để trò chuyện.")
                }
            }
        }
        .background(chatCanvasBackground.ignoresSafeArea())
        .navigationTitle(isStudentAccount ? nickname : "AI đồng hành")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.hidden, for: .tabBar)
        .toolbar {
            if isStudentAccount {
                ToolbarItem(placement: .principal) {
                    conversationTitle
                }

                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button {
                        dialHotline("111")
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "phone.fill")
                                .font(.caption.weight(.semibold))
                                .accessibilityHidden(true)
                            Text("111")
                                .font(AppTheme.captionSemibold.monospacedDigit())
                        }
                        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                        .foregroundStyle(AppTheme.laneRed)
                    }
                    .accessibilityLabel("Gọi Tổng đài khẩn cấp 111")

                    conversationInfoButton
                }
            }
        }
    }

    var body: some View {
        mainContent
        .sheet(isPresented: $showsProfile) {
            CompanionProfileSheet(
                app: app,
                isSending: sessionState.pendingMessageID != nil,
                hasConversation: hasConversation,
                onStartNewSession: startNewSession
            )
        }
        .confirmationDialog("Bắt đầu phiên mới?", isPresented: $confirmsNewSession, titleVisibility: .visible) {
            Button("Bắt đầu phiên mới", role: .destructive, action: startNewSession)
            Button("Hủy", role: .cancel) {}
        } message: {
            Text("Cuộc trò chuyện hiện tại và bản nháp sẽ được xóa.")
        }
        .confirmationDialog(
            "Bắt đầu phiên chia sẻ mới?",
            isPresented: Binding(
                get: { pendingWHO5Confirmation != nil },
                set: { if !$0 { pendingWHO5Confirmation = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let handoff = pendingWHO5Confirmation {
                Button("Bắt đầu phiên mới") {
                    pendingWHO5Confirmation = nil
                    startWHO5HandoffSession(handoff)
                }
            }
            Button("Giữ cuộc trò chuyện cũ", role: .cancel) {
                pendingWHO5Confirmation = nil
            }
        } message: {
            Text("Cuộc trò chuyện hoặc bản nháp hiện tại sẽ bị thay bằng kết quả Nhìn lại 2 tuần.")
        }
        .confirmationDialog(
            "Thay thế bản nháp hiện tại?",
            isPresented: Binding(
                get: { pendingEditFailedAttempt != nil },
                set: { if !$0 { pendingEditFailedAttempt = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let attempt = pendingEditFailedAttempt {
                Button("Thay thế và sửa") {
                    pendingEditFailedAttempt = nil
                    restoreFailedMessageForEditing(attempt)
                }
            }
            Button("Hủy", role: .cancel) {
                pendingEditFailedAttempt = nil
            }
        } message: {
            Text("Ô nhập tin đang có nội dung chưa gửi. Bạn muốn thay bằng tin nhắn lỗi để sửa lại không?")
        }
        .confirmationDialog(
            "Bỏ tin nhắn chưa gửi?",
            isPresented: Binding(
                get: { pendingDiscardFailedAttempt != nil },
                set: { if !$0 { pendingDiscardFailedAttempt = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let attempt = pendingDiscardFailedAttempt {
                Button("Bỏ tin nhắn", role: .destructive) {
                    pendingDiscardFailedAttempt = nil
                    removeFailedMessage(attempt)
                }
            }
            Button("Giữ lại", role: .cancel) {
                pendingDiscardFailedAttempt = nil
            }
        } message: {
            Text("Tin nhắn này sẽ bị xóa khỏi cuộc trò chuyện.")
        }
        .confirmationDialog(
            "Thay thế bản nháp hiện tại?",
            isPresented: Binding(
                get: { pendingGuidedFlow != nil },
                set: { if !$0 { pendingGuidedFlow = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let flow = pendingGuidedFlow {
                Button("Gửi gợi ý này") {
                    pendingGuidedFlow = nil
                    performGuidedFlow(flow)
                }
            }
            Button("Hủy", role: .cancel) {
                pendingGuidedFlow = nil
            }
        } message: {
            Text("Ô nhập tin đang có nội dung chưa gửi. Chọn gợi ý sẽ thay thế bản nháp hiện tại.")
        }
        .statusToast($statusToast)
        .hotlineFallbackAlert(isPresented: $showsDialFallbackAlert, number: dialFallbackNumber)
        .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.45), trigger: aiReplyHapticTrigger)
        .sensoryFeedback(.error, trigger: rateLimitShakeCount)
        .sensoryFeedback(.error, trigger: sendErrorPulse)
        .sensoryFeedback(.success, trigger: copyFeedbackPulse)
        .onChange(of: sessionState.failedSendAttempt?.message.id) { _, nextID in
            guard nextID != nil, let attempt = sessionState.failedSendAttempt else { return }
            if attempt.error != "Đã dừng chờ phản hồi." {
                sendErrorPulse += 1
                AccessibilityNotification.Announcement(attempt.error).post()
            }
        }
        .onChange(of: app.session?.userID) { _, _ in
            startNewSession()
        }
        .onChange(of: isRedCrisisActive) { _, active in
            if !active {
                hasAnnouncedCrisisCard = false
            }
        }
        .onChange(of: sessionState.replyEventNonce) { _, _ in
            if !sessionState.lastReplyWasCrisis && isViewVisible && isTabVisible {
                aiReplyHapticTrigger += 1
            }
            if isViewVisible && isTabVisible, let announcement = sessionState.lastReplyAnnouncement {
                AccessibilityNotification.Announcement(announcement).post()
            }
            hasUnseenReply = !isNearLatest
            if isNearLatest || sessionState.lastReplyWasCrisis {
                scrollRequest += 1
            }
            if isConversationClosed {
                dismissKeyboard()
            }
        }
        .onChange(of: sessionState.scrollNonce) { _, _ in
            if isNearLatest || isRedCrisisActive {
                scrollRequest += 1
            }
        }
        .onChange(of: sessionState.rateLimitEventNonce) { _, _ in
            if let notice = sessionState.lastRateLimitNotice {
                showRateLimitCooldown(notice)
            }
        }
        .onAppear {
            isViewVisible = true
            hasNonEmptyDraft = !sessionState.draftText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            consumePendingWHO5HandoffIfReady()
        }
        .onChange(of: pendingWHO5Handoff) { _, _ in
            consumePendingWHO5HandoffIfReady()
        }
        .onChange(of: isTabVisible) { _, _ in
            consumePendingWHO5HandoffIfReady()
        }
        .onDisappear {
            isViewVisible = false
            dismissKeyboard()
            sessionState.animatingAssistantMessageID = nil
            clearRateLimitCooldown()
        }
    }

    private var conversationTitle: some View {
        HStack(spacing: 8) {
            if !dynamicTypeSize.isAccessibilitySize {
                CompanionAvatar(size: 30, showsOnlineDot: true, dotBorderColor: chatCanvasBackground)
            }

            VStack(alignment: .leading, spacing: 0) {
                Text(nickname)
                    .font(AppTheme.font(.subheadline, weight: .semibold))
                    .foregroundStyle(.primary)
                    .lineLimit(1)

                if !dynamicTypeSize.isAccessibilitySize {
                    Text("AI đồng hành")
                        .font(AppTheme.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(nickname), trợ lý AI")
        .accessibilityAddTraits(.isHeader)
    }

    private var conversationInfoButton: some View {
        Button(action: openProfile) {
            Label("Thông tin trợ lý AI", systemImage: "info.circle")
        }
        .accessibilityLabel("Thông tin và tùy chọn trợ lý AI")
    }

    private var transcript: some View {
        ScrollViewReader { proxy in
            ScrollView {
                ZStack(alignment: showsWelcomeState ? .center : .bottom) {
                    Color.clear
                        .frame(width: 1)
                        .containerRelativeFrame(.vertical)
                        .accessibilityHidden(true)

                    LazyVStack(alignment: showsWelcomeState ? .center : .leading, spacing: 0) {
                        if showsWelcomeState {
                            welcomeHeader
                            if dynamicTypeSize.isAccessibilitySize {
                                quickSuggestionStrip
                                    .padding(.top, 12)
                            }
                        } else {
                            ForEach(sessionState.displayItems) { item in
                                let message = item.message
                                let shouldAnimateText = message.role == .assistant &&
                                    sessionState.animatingAssistantMessageID == message.id &&
                                    !isRedCrisisActive &&
                                    !reduceMotion

                                CompanionBubble(
                                    text: message.text,
                                    sender: message.role == .user ? "Bạn" : nickname,
                                    timeLabel: message.timeLabel,
                                    isOutgoing: message.role == .user,
                                    isFirstInRun: item.isFirstInRun,
                                    isLastInRun: item.isLastInRun,
                                    showsAvatar: item.showsAvatar,
                                    increasedContrast: contrast == .increased,
                                    animateReveal: shouldAnimateText,
                                    isVisible: isTabVisible && isViewVisible,
                                    canUseInReport: message.role == .assistant && !isRedCrisisActive,
                                    onCopy: {
                                        PrivateClipboard.copy(message.text)
                                        copyFeedbackPulse += 1
                                        statusToast = StatusToast(message: "Đã sao chép tin nhắn")
                                    },
                                    onUseInReport: {
                                        onOpenReport(message.text)
                                    },
                                    onRevealComplete: {
                                        if sessionState.animatingAssistantMessageID == message.id {
                                            sessionState.animatingAssistantMessageID = nil
                                        }
                                    }
                                )
                                .equatable()
                                .transition(bubbleTransition(isOutgoing: message.role == .user))
                                .padding(.top, item.isFirstMessage ? 4 : (item.isFirstInRun ? 12 : 3))

                                if let failedSendAttempt = sessionState.failedSendAttempt, failedSendAttempt.message.id == message.id {
                                    failedMessageActions(failedSendAttempt)
                                        .padding(.top, 4)
                                }
                            }

                            if sessionState.pendingMessageID != nil {
                                waitingForReply
                                    .transition(AppTheme.typingTransition(reduceMotion: reduceMotion))
                                    .padding(.top, 12)
                            } else if sessionState.failedSendAttempt == nil, let latestResponse = sessionState.latestResponse {
                                responseCards(for: latestResponse)
                                    .transition(reduceMotion ? .identity : .opacity.combined(with: .offset(y: 6)))
                                    .padding(.top, 12)

                                let remaining = latestResponse.max_turns - latestResponse.turn
                                if !isConversationClosed, (1...2).contains(remaining) {
                                    Text("Còn \(remaining) lượt trong phiên.")
                                        .font(AppTheme.caption)
                                        .foregroundStyle(.secondary)
                                        .padding(.top, 8)
                                        .padding(.leading, 36)
                                }
                            }
                        }

                        Color.clear.frame(height: 1)
                            .id(TranscriptAnchor.latest)
                            .accessibilityHidden(true)
                            .onGeometryChange(for: ScrollBottomMetrics.self) { geometry in
                                guard let bounds = geometry.bounds(of: .scrollView), bounds.height > 0 else {
                                    return ScrollBottomMetrics(isNearLatest: true, boundsHeight: 0)
                                }
                                let distance = geometry.frame(in: .scrollView).maxY - bounds.height
                                return ScrollBottomMetrics(
                                    isNearLatest: distance <= 64,
                                    boundsHeight: bounds.height
                                )
                            } action: { metrics in
                                let boundsHeight = metrics.boundsHeight
                                guard boundsHeight > 0 else {
                                    if !isNearLatest {
                                        isNearLatest = true
                                    }
                                    if !lastStableNearLatest {
                                        lastStableNearLatest = true
                                    }
                                    return
                                }
                                let nearLatest = metrics.isNearLatest
                                let didShrink = lastAnchorBoundsHeight > 0 && boundsHeight < lastAnchorBoundsHeight - 1
                                if lastAnchorBoundsHeight != boundsHeight {
                                    lastAnchorBoundsHeight = boundsHeight
                                }
                                if isNearLatest != nearLatest {
                                    isNearLatest = nearLatest
                                }
                                if !didShrink && lastStableNearLatest != nearLatest {
                                    lastStableNearLatest = nearLatest
                                }
                                if nearLatest && hasUnseenReply {
                                    hasUnseenReply = false
                                }
                            }
                    }
                    .padding(.horizontal, AppLayout.pageHorizontal)
                    .padding(.vertical, 16)
                    .frame(maxWidth: AppLayout.readingMaxWidth)
                    .frame(maxWidth: .infinity)
                }
                .contentShape(Rectangle())
                .onTapGesture {
                    dismissKeyboard()
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .scrollBounceBehavior(.always)
            .defaultScrollAnchor(.bottom)
            .onGeometryChange(for: CGFloat.self) { geometry in
                geometry.size.height
            } action: { newHeight in
                let oldHeight = scrollViewportHeight
                scrollViewportHeight = newHeight
                if oldHeight > 0 && newHeight < oldHeight && !showsWelcomeState && lastStableNearLatest {
                    proxy.scrollTo(TranscriptAnchor.latest, anchor: .bottom)
                }
            }
            .overlay(alignment: .bottom) {
                let showJump = !showsWelcomeState && !isNearLatest && !isRedCrisisActive
                Group {
                    if showJump {
                        jumpToLatestButton
                            .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                    }
                }
                .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: showJump)
            }
            .onChange(of: scrollRequest) { _, _ in
                withAnimation(reduceMotion || isRedCrisisActive ? nil : AppTheme.feedbackAnimation) {
                    proxy.scrollTo(TranscriptAnchor.latest, anchor: .bottom)
                }
            }
        }
    }

    private var welcomeHeader: some View {
        VStack(spacing: 10) {
            ShieldPose(.listen, size: 88)

            VStack(spacing: 4) {
                Text(nickname)
                    .font(AppTheme.title2)
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.center)

                Text("Tự xóa khi hết phiên")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
        }
        .padding(.horizontal, 24)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder
    private var quickSuggestionStrip: some View {
        if dynamicTypeSize.isAccessibilitySize {
            VStack(spacing: 10) {
                ForEach(CompanionFlow.allCases) { flow in
                    suggestionPill(flow, fullWidth: true)
                }
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.bottom, 10)
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
        } else {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ForEach(CompanionFlow.allCases) { flow in
                        suggestionPill(flow, fullWidth: false)
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 8)
            }
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
        }
    }

    private func suggestionPill(_ flow: CompanionFlow, fullWidth: Bool) -> some View {
        Button {
            startGuidedFlow(flow)
        } label: {
            Label(flow.title, systemImage: flow.symbol)
                .font(AppTheme.detailMedium)
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(.primary)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: 44, alignment: .leading)
                .background(Color(.secondarySystemFill), in: Capsule())
        }
        .buttonStyle(CardPressButtonStyle())
        .disabled(!canSend)
    }

    private var messageSpring: Animation? {
        reduceMotion ? nil : .spring(response: 0.34, dampingFraction: 0.84)
    }

    private func bubbleTransition(isOutgoing: Bool) -> AnyTransition {
        guard !reduceMotion else { return .identity }
        let anchor: UnitPoint = isOutgoing ? .bottomTrailing : .bottomLeading
        return .asymmetric(
            insertion: .scale(scale: 0.90, anchor: anchor)
                .combined(with: .opacity)
                .combined(with: .offset(y: 10)),
            removal: .opacity
        )
    }

    private func startGuidedFlow(_ flow: CompanionFlow) {
        guard canSend else { return }
        if hasNonEmptyDraft {
            pendingGuidedFlow = flow
            return
        }
        performGuidedFlow(flow)
    }

    private func performGuidedFlow(_ flow: CompanionFlow) {
        guard canSend else { return }
        if let notice = sessionState.spamGuard.evaluateCooldown(text: flow.starterMessage, bypassUrgent: true) {
            showRateLimitCooldown(notice)
            return
        }
        clearRateLimitCooldown()
        dismissKeyboard()
        let message = CompanionMessage(role: .user, text: flow.starterMessage)
        withAnimation(messageSpring) {
            sessionState.messages.append(message)
        }
        if hasNonEmptyDraft {
            sessionState.draftText = ""
            issueComposerCommand(.clear)
        }
        sessionState.draftFlow = nil
        send(message, flow: flow.rawValue)
    }

    private var waitingForReply: some View {
        HStack(alignment: .bottom, spacing: 8) {
            ShieldPose(.listen, size: 32)

            TypingIndicatorBubble(reduceMotion: reduceMotion, isVisible: isTabVisible && isViewVisible)

            Button {
                sessionState.cancelPendingSend()
            } label: {
                Image(systemName: "stop.circle.fill")
                    .font(.body)
                    .symbolRenderingMode(.hierarchical)
                    .foregroundStyle(.secondary)
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Dừng chờ phản hồi")

            Spacer(minLength: 32)
        }
    }

    private var jumpToLatestButton: some View {
        Button {
            hasUnseenReply = false
            scrollRequest += 1
        } label: {
            Group {
                if hasUnseenReply {
                    Label("Tin nhắn mới", systemImage: "arrow.down")
                        .font(AppTheme.detailSemibold)
                        .padding(.horizontal, 8)
                } else {
                    Image(systemName: "arrow.down")
                        .font(.body.weight(.semibold))
                        .frame(minWidth: 44)
                }
            }
            .frame(minWidth: 44, minHeight: 44)
            .foregroundStyle(.white)
        }
        .appProminentCapsuleButton(
            tint: AppTheme.prominentAccentFill,
            reduceTransparency: reduceTransparency,
            increasedContrast: contrast == .increased
        )
        .accessibilityLabel(hasUnseenReply ? "Đọc tin nhắn mới" : "Đến tin nhắn mới nhất")
        .frame(maxWidth: AppLayout.readingMaxWidth, alignment: .trailing)
        .padding(.horizontal, 14)
        .padding(.bottom, 8)
    }

    private func failedMessageActions(_ attempt: FailedSendAttempt) -> some View {
        VStack(alignment: .trailing, spacing: 4) {
            Label(attempt.error, systemImage: "exclamationmark.circle")
                .font(AppTheme.detail)
                .foregroundStyle(AppTheme.statusCritical)
                .multilineTextAlignment(.trailing)

            let layout = dynamicTypeSize.isAccessibilitySize
                ? AnyLayout(VStackLayout(alignment: .trailing, spacing: 4))
                : AnyLayout(HStackLayout(spacing: 12))
            layout {
                Menu {
                    Button {
                        if hasNonEmptyDraft {
                            pendingEditFailedAttempt = attempt
                        } else {
                            restoreFailedMessageForEditing(attempt)
                        }
                    } label: {
                        Label("Sửa tin nhắn", systemImage: "pencil")
                    }

                    Button(role: .destructive) {
                        pendingDiscardFailedAttempt = attempt
                    } label: {
                        Label("Bỏ tin nhắn", systemImage: "trash")
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel("Tùy chọn tin nhắn lỗi")

                Button {
                    if let notice = sessionState.spamGuard.evaluateCooldown(text: attempt.message.text, bypassUrgent: true) {
                        showRateLimitCooldown(notice)
                        return
                    }
                    clearRateLimitCooldown()
                    let nextTurnID: String
                    switch attempt.retryAction {
                    case .sameTurn:
                        nextTurnID = attempt.turnID
                    case .freshTurnID:
                        nextTurnID = UUID().uuidString
                    case .newSessionAndTurnID:
                        sessionState.sessionID = nil
                        nextTurnID = UUID().uuidString
                    }
                    send(
                        attempt.message,
                        flow: attempt.flow,
                        turnID: nextTurnID,
                        who5AssessmentID: attempt.who5AssessmentID
                    )
                } label: {
                    Label("Gửi lại", systemImage: "arrow.clockwise")
                        .frame(minHeight: 44)
                }
            }
            .buttonStyle(.borderless)
            .font(AppTheme.detailSemibold)
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
    }

    private func restoreFailedMessageForEditing(_ attempt: FailedSendAttempt) {
        let restoredText = attempt.message.text
        sessionState.draftFlow = CompanionFlow(rawValue: attempt.flow)
        sessionState.draftText = restoredText
        removeFailedMessage(attempt)
        issueComposerCommand(.prefill(restoredText, focus: true))
        scrollRequest += 1
    }

    private func removeFailedMessage(_ attempt: FailedSendAttempt) {
        sessionState.messages.removeAll { $0.id == attempt.message.id }
        sessionState.failedSendAttempt = nil
    }

    @ViewBuilder
    private func responseCards(for response: AITurnResponse) -> some View {
        if response.create_red_case || response.level == "red" {
            crisisCard(hotline: response.hotline)
        } else if isTurnLimitReached(response) {
            turnLimitCard
        } else if response.suggest_counselor {
            counselorButton
        }
    }

    private func crisisCard(hotline: String?) -> some View {
        let number = Self.digitsOnly(hotline)
        let dialNumber = number.isEmpty ? "111" : number
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)

        return VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: "exclamationmark.octagon.fill")
                    .font(.title3)
                    .foregroundStyle(AppTheme.laneRed)
                    .accessibilityHidden(true)
                Text("Cần hỗ trợ ngay")
                    .font(AppTheme.action)
                    .foregroundStyle(AppTheme.laneRed)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityFocused($crisisTitleFocused)
                    .task {
                        guard !hasAnnouncedCrisisCard else { return }
                        hasAnnouncedCrisisCard = true
                        AccessibilityNotification.ScreenChanged(nil).post()
                        try? await Task.sleep(for: .milliseconds(120))
                        guard !Task.isCancelled else { return }
                        crisisTitleFocused = true
                    }
            }

            Text("AI đã dừng. Tìm người lớn tin cậy hoặc gọi tổng đài.")
                .font(AppTheme.detail)
                .foregroundStyle(.primary)

            Button {
                dialHotline(dialNumber)
            } label: {
                Label("Gọi \(dialNumber) (24/7, miễn phí)", systemImage: "phone.fill")
                    .font(AppTheme.action)
                    .frame(maxWidth: .infinity, minHeight: 48)
            }
            .buttonStyle(.borderedProminent)
            .buttonBorderShape(.capsule)
            .tint(AppTheme.prominentRedFill)

            Button(action: onTriggerRedReport) {
                Label("Báo khẩn cấp", systemImage: "exclamationmark.shield.fill")
                    .font(AppTheme.action)
                    .frame(maxWidth: .infinity, minHeight: 48)
            }
            .buttonStyle(.bordered)
            .buttonBorderShape(.capsule)
            .tint(AppTheme.laneRed)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AppTheme.urgentSurfaceBackground, in: shape)
        .overlay {
            if contrast == .increased {
                shape
                    .strokeBorder(AppTheme.laneRed.opacity(0.65), lineWidth: 1.5)
                    .allowsHitTesting(false)
            }
        }
    }

    private var counselorButton: some View {
        Group {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(spacing: 8) {
                    counselorActionButtons
                }
            } else {
                HStack(spacing: 10) {
                    counselorActionButtons
                }
            }
        }
    }

    @ViewBuilder
    private var counselorActionButtons: some View {
        Button {
            onOpenReport(prefilledReportDraft)
        } label: {
            Label("Nhắn tư vấn viên", systemImage: "bubble.left.and.text.bubble.right.fill")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 46)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(AppTheme.prominentAccentFill)

        Button(action: onOpenCases) {
            Label("Xem hồ sơ đã gửi", systemImage: "folder.fill")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 46)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
    }

    private var turnLimitCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Divider()

            Text("Phiên đã hết lượt")
                .font(AppTheme.detailSemibold)
                .foregroundStyle(.secondary)
                .accessibilityAddTraits(.isHeader)

            if dynamicTypeSize.isAccessibilitySize {
                VStack(spacing: 8) {
                    turnLimitButtons
                }
            } else {
                HStack(spacing: 10) {
                    turnLimitButtons
                }
            }
        }
        .padding(.top, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private var turnLimitButtons: some View {
        Button {
            onOpenReport(prefilledReportDraft)
        } label: {
            Label("Nhắn tư vấn viên", systemImage: "bubble.left.and.text.bubble.right.fill")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(AppTheme.prominentAccentFill)

        Button {
            confirmsNewSession = true
        } label: {
            Label("Phiên mới", systemImage: "arrow.clockwise")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
    }

    private func triggerRateLimitShake() {
        if reduceMotion {
            rateLimitShakeCount += 1
        } else {
            withAnimation(.linear(duration: 0.38)) {
                rateLimitShakeCount += 1
            }
        }
    }

    private func showRateLimitCooldown(_ incoming: RateLimitCooldownNotice) {
        triggerRateLimitShake()
        let merged = incoming.merged(with: rateLimitNotice)
        rateLimitNotice = merged
        rateLimitNoticeTask?.cancel()
        rateLimitNoticeTask = Task {
            let remaining = max(0.2, merged.expiresAt.timeIntervalSinceNow + 0.05)
            try? await Task.sleep(for: .seconds(remaining))
            guard !Task.isCancelled else { return }
            rateLimitNotice = nil
            rateLimitNoticeTask = nil
        }
    }

    private func clearRateLimitCooldown() {
        rateLimitNoticeTask?.cancel()
        rateLimitNoticeTask = nil
        rateLimitNotice = nil
    }

    private func issueComposerCommand(_ kind: CompanionComposerCommand.Kind) {
        nextComposerCommandID += 1
        composerCommand = CompanionComposerCommand(id: nextComposerCommandID, kind: kind)
    }

    @discardableResult
    private func sendDraft(text rawText: String) -> Bool {
        let text = rawText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard canSend, !text.isEmpty else { return false }
        if let notice = sessionState.spamGuard.evaluateCooldown(text: text, bypassUrgent: true) {
            showRateLimitCooldown(notice)
            return false
        }
        clearRateLimitCooldown()
        let message = CompanionMessage(role: .user, text: text)
        let flow = sessionState.draftFlow.flatMap { $0.starterMessage == text ? $0.rawValue : nil } ?? "auto"
        withAnimation(messageSpring) {
            sessionState.messages.append(message)
        }
        sessionState.draftFlow = nil
        sessionState.draftText = ""
        send(message, flow: flow)
        return true
    }

    private func send(
        _ message: CompanionMessage,
        flow: String,
        turnID: String = UUID().uuidString,
        who5AssessmentID: String? = nil
    ) {
        sessionState.send(
            message,
            flow: flow,
            turnID: turnID,
            who5AssessmentID: who5AssessmentID,
            app: app,
            nickname: nickname,
            messageAnimation: messageSpring
        )
        isNearLatest = true
        hasUnseenReply = false
        scrollRequest += 1
    }

    private func consumePendingWHO5HandoffIfReady() {
        guard isViewVisible,
              isTabVisible,
              isStudentAccount,
              let handoff = pendingWHO5Handoff else {
            return
        }
        pendingWHO5Handoff = nil
        if hasConversation {
            pendingWHO5Confirmation = handoff
        } else {
            startWHO5HandoffSession(handoff)
        }
    }

    private func startWHO5HandoffSession(_ handoff: WHO5ChatHandoff) {
        startNewSession()
        let trimmedOpener = handoff.openerMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        let openerText = trimmedOpener.isEmpty ? WHO5LocalFallbackBuilder.defaultOpener : trimmedOpener
        let message = CompanionMessage(role: .user, text: openerText)
        withAnimation(messageSpring) {
            sessionState.messages.append(message)
        }
        send(message, flow: "auto", who5AssessmentID: handoff.assessmentId)
    }

    private func openProfile() {
        dismissKeyboard()
        showsProfile = true
    }

    private func startNewSession() {
        sessionState.reset()
        hasAnnouncedCrisisCard = false
        hasNonEmptyDraft = false
        issueComposerCommand(.clear)
        showsProfile = false
        confirmsNewSession = false
        clearRateLimitCooldown()
        dismissKeyboard()
        hasUnseenReply = false
        scrollRequest += 1
    }

    private func dismissKeyboard() {
        AppTheme.dismissKeyboard()
    }

    private func dialHotline(_ number: String) {
        let digits = Self.digitsOnly(number)
        let target = digits.isEmpty ? "111" : digits
        if let url = URL(string: "tel://\(target)") {
            openURL(url) { accepted in
                if !accepted {
                    dialFallbackNumber = target
                    showsDialFallbackAlert = true
                }
            }
        } else {
            dialFallbackNumber = target
            showsDialFallbackAlert = true
        }
    }

    private static func digitsOnly(_ raw: String?) -> String {
        guard let raw else { return "" }
        return String(raw.filter(\.isNumber))
    }
}

private struct CompanionComposerCommand: Equatable {
    enum Kind: Equatable {
        case clear
        case prefill(String, focus: Bool)
    }

    let id: Int
    let kind: Kind
}

private struct CompanionComposerBar: View {
    let initialDraft: String
    let canSend: Bool
    let isInputDisabled: Bool
    let backgroundColor: Color
    let command: CompanionComposerCommand?
    let onStartGuidedFlow: (CompanionFlow) -> Void
    let onDraftPresenceChanged: (Bool) -> Void
    let onSyncDraftText: (String) -> Void
    let onSendDraft: (String) -> Bool

    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var composerFocused: Bool
    @State private var draftMessage: String

    init(
        initialDraft: String = "",
        canSend: Bool,
        isInputDisabled: Bool,
        backgroundColor: Color,
        command: CompanionComposerCommand?,
        onStartGuidedFlow: @escaping (CompanionFlow) -> Void,
        onDraftPresenceChanged: @escaping (Bool) -> Void,
        onSyncDraftText: @escaping (String) -> Void,
        onSendDraft: @escaping (String) -> Bool
    ) {
        self.initialDraft = initialDraft
        self.canSend = canSend
        self.isInputDisabled = isInputDisabled
        self.backgroundColor = backgroundColor
        self.command = command
        self.onStartGuidedFlow = onStartGuidedFlow
        self.onDraftPresenceChanged = onDraftPresenceChanged
        self.onSyncDraftText = onSyncDraftText
        self.onSendDraft = onSendDraft
        _draftMessage = State(initialValue: initialDraft)
    }

    private var trimmedDraft: String {
        draftMessage.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var readyToSend: Bool {
        canSend && !trimmedDraft.isEmpty
    }

    var body: some View {
        let fieldShape = RoundedRectangle(cornerRadius: 22, style: .continuous)
        let scalarCount = draftMessage.utf8.count >= 1600 ? draftMessage.unicodeScalars.count : 0

        VStack(alignment: .trailing, spacing: 6) {
            if scalarCount >= 1600 {
                Text("\(scalarCount)/2000")
                    .font(AppTheme.caption.monospacedDigit())
                    .foregroundStyle(scalarCount >= 1950 ? AppTheme.statusWarning : .secondary)
                    .padding(.horizontal, AppLayout.pageHorizontal)
            }

            HStack(alignment: .bottom, spacing: 8) {
                Menu {
                    ForEach(CompanionFlow.allCases) { flow in
                        Button {
                            onStartGuidedFlow(flow)
                        } label: {
                            Label(flow.title, systemImage: flow.symbol)
                        }
                    }
                } label: {
                    Image(systemName: "plus.circle.fill")
                        .font(.title2)
                        .foregroundStyle(AppTheme.accentText)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel("Bài tập và gợi ý")
                .disabled(!canSend)

                TextField("Nhắn tin…", text: $draftMessage, axis: .vertical)
                    .font(AppTheme.body)
                    .lineLimit(1...5)
                    .focused($composerFocused)
                    .disabled(isInputDisabled)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 11)
                    .frame(minHeight: 46)
                    .background(Color(.secondarySystemFill), in: fieldShape)
                    .accessibilityLabel("Soạn tin nhắn")
                    .onChange(of: draftMessage) { _, newValue in
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 2000)
                        if capped != newValue {
                            draftMessage = capped
                            return
                        }
                        onDraftPresenceChanged(!capped.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }

                Button {
                    if onSendDraft(draftMessage) {
                        draftMessage = ""
                    }
                } label: {
                    Image(systemName: "paperplane.fill")
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(readyToSend ? AppTheme.accentText : Color(.tertiaryLabel))
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.90))
                .accessibilityLabel("Gửi tin nhắn")
                .disabled(!readyToSend)
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 12)
        }
        .frame(maxWidth: AppLayout.readingMaxWidth)
        .frame(maxWidth: .infinity)
        .background(backgroundColor)
        .tint(AppTheme.accentText)
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase != .active {
                onSyncDraftText(draftMessage)
            }
        }
        .onDisappear {
            onSyncDraftText(draftMessage)
        }
        .onChange(of: command) { _, nextCommand in
            guard let nextCommand else { return }
            switch nextCommand.kind {
            case .clear:
                if !draftMessage.isEmpty {
                    draftMessage = ""
                }
                onSyncDraftText("")
                onDraftPresenceChanged(false)
            case .prefill(let text, let focus):
                draftMessage = text
                onSyncDraftText(text)
                onDraftPresenceChanged(!text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                if focus {
                    composerFocused = true
                }
            }
        }
    }
}

enum RetryAction {
    case sameTurn
    case freshTurnID
    case newSessionAndTurnID
}

struct FailedSendAttempt {
    let message: CompanionMessage
    let flow: String
    let turnID: String
    let who5AssessmentID: String?
    let retryAction: RetryAction
    let error: String
}

enum CompanionFlow: String, CaseIterable, Identifiable {
    case draftMessage = "draft_message"
    case practiceReply = "practice_reply"
    case grounding = "grounding_54321"
    case breathing = "breathing"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .draftMessage: "Soạn tin nhắn"
        case .practiceReply: "Luyện đáp trả"
        case .grounding: "5-4-3-2-1"
        case .breathing: "Thở chậm 4-4-6"
        }
    }

    var subtitle: String {
        switch self {
        case .draftMessage: "Nhờ thầy cô hỗ trợ"
        case .practiceReply: "Khi bị trêu chọc"
        case .grounding: "Tập trung hiện tại"
        case .breathing: "Hít thở nhịp chậm"
        }
    }

    var symbol: String {
        switch self {
        case .draftMessage: "square.and.pencil"
        case .practiceReply: "text.bubble"
        case .grounding: "hand.point.up.left.fill"
        case .breathing: "wind"
        }
    }

    var tint: Color {
        switch self {
        case .draftMessage: AppTheme.accentText
        case .practiceReply: AppTheme.laneOrange
        case .grounding: AppTheme.laneGreen
        case .breathing: AppTheme.statusInfo
        }
    }

    var starterMessage: String {
        switch self {
        case .draftMessage: "Giúp mình soạn tin nhắn ngắn gửi thầy cô hoặc tư vấn viên nha"
        case .practiceReply: "Giúp mình tập vài câu đáp gọn, bình tĩnh khi bị trêu chọc nha"
        case .grounding: "Hướng dẫn mình bài tập nối đất 5-4-3-2-1 nha"
        case .breathing: "Hướng dẫn mình thở chậm 4-4-6 nha"
        }
    }
}

struct CompanionMessage: Identifiable, Equatable {
    enum Role: Equatable {
        case user
        case assistant
    }

    private static let timeFormat = Date.FormatStyle()
        .hour(.twoDigits(amPM: .omitted))
        .minute(.twoDigits)
        .locale(Locale(identifier: "vi_VN"))

    let id = UUID()
    let role: Role
    let text: String
    let createdAt: Date
    let timeLabel: String

    init(role: Role, text: String, createdAt: Date = Date()) {
        self.role = role
        self.text = text
        self.createdAt = createdAt
        self.timeLabel = createdAt.formatted(Self.timeFormat)
    }
}

struct CompanionAvatar: View {
    let size: CGFloat
    var showsOnlineDot: Bool = false
    var dotBorderColor: Color = Color(.systemBackground)

    var body: some View {
        let dotSize = max(9, size * 0.28)
        KeBenVectorMark(
            strokeColor: AppTheme.accentText,
            strokeScale: 0.025,
            minimumLineWidth: 0.9
        )
        .frame(width: size * 0.78, height: size * 0.78)
        .frame(width: size, height: size)
        .background(AppTheme.accentText.opacity(0.09), in: Circle())
        .overlay(alignment: .bottomTrailing) {
            if showsOnlineDot {
                Circle()
                    .fill(AppTheme.laneGreen)
                    .frame(width: dotSize, height: dotSize)
                    .overlay {
                        Circle().stroke(dotBorderColor, lineWidth: max(1.5, dotSize * 0.2))
                    }
            }
        }
        .accessibilityHidden(true)
    }
}

private struct CompanionBubble: View, Equatable {
    let text: String
    let sender: String
    let timeLabel: String
    let isOutgoing: Bool
    let isFirstInRun: Bool
    let isLastInRun: Bool
    let showsAvatar: Bool
    let increasedContrast: Bool
    var animateReveal: Bool = false
    var isVisible: Bool = true
    let canUseInReport: Bool
    var onCopy: () -> Void = {}
    var onUseInReport: () -> Void = {}
    var onRevealComplete: () -> Void = {}

    nonisolated static func == (lhs: CompanionBubble, rhs: CompanionBubble) -> Bool {
        lhs.text == rhs.text
            && lhs.sender == rhs.sender
            && lhs.timeLabel == rhs.timeLabel
            && lhs.isOutgoing == rhs.isOutgoing
            && lhs.isFirstInRun == rhs.isFirstInRun
            && lhs.isLastInRun == rhs.isLastInRun
            && lhs.showsAvatar == rhs.showsAvatar
            && lhs.increasedContrast == rhs.increasedContrast
            && lhs.animateReveal == rhs.animateReveal
            && lhs.isVisible == rhs.isVisible
            && lhs.canUseInReport == rhs.canUseInReport
    }

    private var bubbleShape: UnevenRoundedRectangle {
        let full: CGFloat = 20
        let tight: CGFloat = 6
        return UnevenRoundedRectangle(
            topLeadingRadius: isOutgoing ? full : (isFirstInRun ? full : tight),
            bottomLeadingRadius: isOutgoing ? full : (isLastInRun ? full : tight),
            bottomTrailingRadius: isOutgoing ? (isLastInRun ? full : tight) : full,
            topTrailingRadius: isOutgoing ? (isFirstInRun ? full : tight) : full,
            style: .continuous
        )
    }

    var body: some View {
        VStack(alignment: isOutgoing ? .trailing : .leading, spacing: 4) {
            HStack(alignment: .bottom, spacing: 10) {
                if isOutgoing {
                    Spacer(minLength: 52)
                } else if showsAvatar {
                    CompanionAvatar(size: 32)
                } else {
                    Color.clear
                        .frame(width: 32, height: 1)
                        .accessibilityHidden(true)
                }

                CompanionMessageText(
                    fullText: text,
                    animateReveal: animateReveal,
                    isVisible: isVisible,
                    onRevealComplete: onRevealComplete
                )
                .font(AppTheme.body)
                .lineSpacing(3)
                .foregroundStyle(isOutgoing ? .white : .primary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 16)
                .padding(.vertical, 11)
                .background {
                    if isOutgoing {
                        bubbleShape.fill(AppTheme.prominentAccentFill)
                    } else {
                        bubbleShape.fill(Color(.secondarySystemFill))
                    }
                }
                .contextMenu {
                    Button(action: onCopy) {
                        Label("Sao chép", systemImage: "doc.on.doc")
                    }
                    if canUseInReport {
                        Button(action: onUseInReport) {
                            Label("Đưa vào nội dung báo cáo", systemImage: "shield.lefthalf.filled")
                        }
                    }
                }
                .accessibilityLabel("\(sender), \(timeLabel): \(text)")
                .accessibilityAction(named: Text("Sao chép")) {
                    onCopy()
                }
                .modifier(OptionalReportAccessibilityAction(isEnabled: canUseInReport, action: onUseInReport))

                if !isOutgoing {
                    Spacer(minLength: 44)
                }
            }

            if isLastInRun {
                Text(timeLabel)
                    .font(AppTheme.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .padding(.leading, isOutgoing ? 0 : 42)
                    .padding(.trailing, isOutgoing ? 4 : 0)
                    .accessibilityHidden(true)
            }
        }
    }
}

private struct OptionalReportAccessibilityAction: ViewModifier {
    let isEnabled: Bool
    let action: () -> Void

    func body(content: Content) -> some View {
        if isEnabled {
            content.accessibilityAction(named: Text("Đưa vào nội dung báo cáo"), action)
        } else {
            content
        }
    }
}

@MainActor
private final class CompanionRevealCache {
    private(set) var cachedText = ""
    private(set) var baseAttributed = AttributedString()
    private(set) var tokenEndIndices: [AttributedString.Index] = []
    private var lastTokenIndex = -1
    private var lastRenderedAttributed = AttributedString()

    func prepare(for text: String) {
        guard cachedText != text || tokenEndIndices.isEmpty else { return }
        let base = AttributedString(text)
        let stringBoundaries = Self.wordEndIndices(in: text)
        var attributedBoundaries: [AttributedString.Index] = []
        attributedBoundaries.reserveCapacity(stringBoundaries.count)
        for boundary in stringBoundaries {
            if let attributedIndex = AttributedString.Index(boundary, within: base) {
                attributedBoundaries.append(attributedIndex)
            }
        }
        if attributedBoundaries.last != base.endIndex {
            attributedBoundaries.append(base.endIndex)
        }
        cachedText = text
        baseAttributed = base
        tokenEndIndices = attributedBoundaries
        lastTokenIndex = -1
        lastRenderedAttributed = base
    }

    func attributed(forTokenIndex tokenIndex: Int) -> AttributedString {
        guard !tokenEndIndices.isEmpty else { return baseAttributed }
        let clampedIndex = min(max(0, tokenIndex), tokenEndIndices.count - 1)
        if clampedIndex == lastTokenIndex {
            return lastRenderedAttributed
        }
        let hiddenStart = tokenEndIndices[clampedIndex]
        let rendered: AttributedString
        if hiddenStart < baseAttributed.endIndex {
            var copy = baseAttributed
            copy[hiddenStart..<copy.endIndex].foregroundColor = .clear
            rendered = copy
        } else {
            rendered = baseAttributed
        }
        lastTokenIndex = clampedIndex
        lastRenderedAttributed = rendered
        return rendered
    }

    private static func wordEndIndices(in text: String) -> [String.Index] {
        var indices: [String.Index] = []
        var index = text.startIndex
        var inWhitespace = false
        while index < text.endIndex {
            let next = text.index(after: index)
            let isSpace = text[index].isWhitespace
            if isSpace && !inWhitespace {
                indices.append(next)
            }
            inWhitespace = isSpace
            index = next
        }
        if indices.last != text.endIndex {
            indices.append(text.endIndex)
        }
        return indices
    }
}

private struct CompanionMessageText: View {
    let fullText: String
    let animateReveal: Bool
    var isVisible: Bool = true
    let onRevealComplete: () -> Void

    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var revealStartDate: Date?
    @State private var revealCache = CompanionRevealCache()
    @State private var isRevealPrepared = false
    @State private var didComplete: Bool

    init(
        fullText: String,
        animateReveal: Bool,
        isVisible: Bool = true,
        onRevealComplete: @escaping () -> Void
    ) {
        self.fullText = fullText
        self.animateReveal = animateReveal
        self.isVisible = isVisible
        self.onRevealComplete = onRevealComplete
        _didComplete = State(initialValue: !animateReveal)
    }

    private var targetDuration: TimeInterval {
        min(1.35, max(0.28, Double(revealCache.tokenEndIndices.count) * 0.03))
    }

    private var isCriticallyThrottled: Bool {
        SystemPerformanceMonitor.shared.thermalState == .critical
    }

    private var shouldShowFullTextImmediately: Bool {
        didComplete || !animateReveal || reduceMotion || isCriticallyThrottled
    }

    private var revealInterval: TimeInterval {
        SystemPerformanceMonitor.shared.isConstrained ? (1.0 / 15.0) : (1.0 / 30.0)
    }

    private var isActivelyRevealing: Bool {
        !shouldShowFullTextImmediately && isVisible && scenePhase == .active
    }

    private func completeRevealImmediatelyIfNeeded() {
        guard !didComplete else { return }
        didComplete = true
        onRevealComplete()
    }

    private func attributedText(at date: Date) -> AttributedString {
        guard !didComplete,
              !revealCache.tokenEndIndices.isEmpty else {
            return revealCache.baseAttributed
        }
        guard let startDate = revealStartDate else {
            return revealCache.attributed(forTokenIndex: 0)
        }
        let elapsed = max(0, date.timeIntervalSince(startDate))
        let fraction = min(1.0, elapsed / targetDuration)
        if fraction >= 1.0 {
            return revealCache.baseAttributed
        }
        let tokenCount = revealCache.tokenEndIndices.count
        let tokenIndex = min(
            tokenCount - 1,
            max(0, Int((fraction * Double(tokenCount)).rounded(.down)))
        )
        return revealCache.attributed(forTokenIndex: tokenIndex)
    }

    var body: some View {
        Group {
            if shouldShowFullTextImmediately {
                Text(fullText)
            } else if !isRevealPrepared {
                Text(fullText)
                    .hidden()
            } else {
                TimelineView(.animation(minimumInterval: revealInterval, paused: !isActivelyRevealing)) { context in
                    Text(attributedText(at: context.date))
                }
            }
        }
        .task(id: animateReveal) {
            guard animateReveal, !didComplete else { return }
            if reduceMotion || isCriticallyThrottled {
                completeRevealImmediatelyIfNeeded()
                return
            }
            revealCache.prepare(for: fullText)
            isRevealPrepared = true
            guard revealCache.tokenEndIndices.count > 1 else {
                completeRevealImmediatelyIfNeeded()
                return
            }
            let start = Date()
            revealStartDate = start
            let sleepMs = Int((targetDuration * 1000).rounded(.up)) + 34
            try? await Task.sleep(for: .milliseconds(sleepMs))
            guard !Task.isCancelled else { return }
            completeRevealImmediatelyIfNeeded()
        }
        .onChange(of: fullText) { _, nextText in
            if animateReveal && !didComplete {
                revealCache.prepare(for: nextText)
                isRevealPrepared = true
            }
        }
        .onChange(of: animateReveal) { _, shouldAnimate in
            if !shouldAnimate {
                didComplete = true
            }
        }
        .onChange(of: reduceMotion) { _, reduced in
            if reduced && animateReveal && !didComplete {
                completeRevealImmediatelyIfNeeded()
            }
        }
        .onChange(of: SystemPerformanceMonitor.shared.thermalState) { _, state in
            if state == .critical && animateReveal && !didComplete {
                completeRevealImmediatelyIfNeeded()
            }
        }
    }
}

private struct CompanionProfileSheet: View {
    var app: AppState
    let isSending: Bool
    let hasConversation: Bool
    let onStartNewSession: () -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var confirmsNewSession = false

    private var nickname: String {
        app.session?.prefs.effectiveAINickname ?? UserPreferences().effectiveAINickname
    }

    private var canStartNewSession: Bool {
        !isSending && hasConversation
    }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    VStack(spacing: 10) {
                        CompanionAvatar(
                            size: 80,
                            showsOnlineDot: true,
                            dotBorderColor: AppTheme.surfaceBackground
                        )

                        VStack(spacing: 4) {
                            Text(nickname)
                                .font(AppTheme.title2)
                                .foregroundStyle(.primary)
                                .multilineTextAlignment(.center)
                                .accessibilityAddTraits(.isHeader)

                            Text("Tự xóa khi hết phiên")
                                .font(AppTheme.detail)
                                .foregroundStyle(.secondary)
                                .multilineTextAlignment(.center)
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 8)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets(top: 4, leading: 16, bottom: 4, trailing: 16))
                }

                Section {
                    NavigationLink {
                        CompanionNicknameEditor(app: app)
                    } label: {
                        LabeledContent {
                            Text(nickname)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        } label: {
                            Label("Đổi tên", systemImage: "pencil")
                        }
                    }
                    .disabled(isSending)

                    Button(role: .destructive) {
                        confirmsNewSession = true
                    } label: {
                        Label("Bắt đầu phiên mới", systemImage: "arrow.clockwise")
                    }
                    .disabled(!canStartNewSession)
                } footer: {
                    Text("AI không thay thế chuyên gia. Nếu gặp nguy hiểm, ưu tiên gọi 111 hoặc báo tư vấn viên.")
                }
            }
            .listStyle(.insetGrouped)
            .scrollContentBackground(.hidden)
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .navigationTitle("Thông tin trợ lý")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Xong") {
                        dismiss()
                    }
                }
            }
            .confirmationDialog("Bắt đầu phiên mới?", isPresented: $confirmsNewSession, titleVisibility: .visible) {
                Button("Bắt đầu phiên mới", role: .destructive) {
                    onStartNewSession()
                    dismiss()
                }
                Button("Hủy", role: .cancel) {}
            } message: {
                Text("Cuộc trò chuyện hiện tại và bản nháp sẽ được xóa.")
            }
        }
        .presentationDragIndicator(.visible)
    }
}
