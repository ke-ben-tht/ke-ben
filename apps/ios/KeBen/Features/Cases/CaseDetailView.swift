import PhotosUI
import SwiftUI
import UIKit

struct CaseDetailView: View {
    var app: AppState
    var vault: EvidenceVaultStore
    let caseID: String
    var initialDraft: String = ""
    var selectChatNonce: Int = 0
    var isTabVisible: Bool = true
    var onDraftChanged: (String, String) -> Void = { _, _ in }
    var onCaseUpdated: (CaseItem) -> Void = { _ in }
    var onCaseDeleted: (String) -> Void = { _ in }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var isAttachmentNoteFocused: Bool

    @State private var detail: CaseDetail?
    @State private var messageDisplayItems: [CaseMessageDisplayItem] = []
    @State private var isLoading = false
    @State private var loadError: (message: String, network: Bool)?
    @State private var selectedTab: DetailTab = .chat
    @State private var showsAttachmentUploader = false

    @State private var selectedPhotoItem: PhotosPickerItem?
    @State private var activeSheet: ActiveDetailSheet?
    @State private var stagedEvidence: PickedCaseEvidence?
    @State private var stagedPreviewImage: UIImage?
    @State private var stagedBlurredPreviewImage: UIImage?
    @State private var revealStagedPreview = false
    @State private var sensitiveUnder18 = false
    @State private var attachmentNote = ""
    @State private var isLoadingPhoto = false
    @State private var mediaLoadGeneration = 0
    @State private var isUploadingAttachment = false
    @State private var attachmentError: String?
    @State private var attachmentSuccessMessage: String?
    @State private var vaultLoadTask: Task<Void, Never>?
    @State private var detailRefreshTask: Task<Void, Never>?
    @State private var activeCaseID: String?
    @State private var isViewVisible = false

    @State private var isSendingMessage = false
    @State private var isComposerFocused = false
    @State private var needsRealtimeRefresh = false
    @State private var messageError: String?
    @State private var sendErrorPulse = 0
    @State private var spamGuard = ChatSpamGuard()
    @State private var rateLimitNotice: RateLimitCooldownNotice?
    @State private var rateLimitNoticeTask: Task<Void, Never>?
    @State private var rateLimitShakeCount = 0
    @State private var isNearLatest = true
    @State private var lastStableNearLatest = true
    @State private var lastAnchorBoundsHeight: CGFloat = 0
    @State private var lastScrolledMessageID: String?
    @State private var hasUnseenReply = false
    @State private var scrollRequest = 0
    @State private var scrollViewportHeight: CGFloat = 0
    @State private var copyFeedbackPulse = 0
    @State private var incomingReplyHapticTrigger = 0
    @State private var showsDialFallbackAlert = false
    @State private var statusToast: StatusToast?
    @State private var mutationEpoch = 0
    @State private var loadGeneration = 0

    private enum ActiveDetailSheet: String, Identifiable {
        case vaultPicker
        case closeCase
        case reopenCase
        case deleteCase

        var id: String { rawValue }
    }

    private enum ChatScrollAnchor: Hashable {
        case latest
    }

    private struct DetailPollKey: Equatable {
        let caseID: String
        let isActive: Bool
        let isClosed: Bool
        let isRealtimeConnected: Bool
    }

    private enum DetailTab: Hashable {
        case chat
        case info
    }

    private struct CaseMessageDisplayItem: Identifiable, Equatable {
        let message: CaseMessage
        let isFirstMessage: Bool
        let isFirstInRun: Bool
        let isLastInRun: Bool

        var id: String { message.id }
    }

    private var isClosed: Bool {
        detail?.caseItem.status == .closed
    }

    private var isSensitiveCategory: Bool {
        detail?.caseItem.category == .sensitiveMedia
    }

    private var effectiveSensitiveUnder18: Bool {
        isSensitiveCategory || sensitiveUnder18
    }

    private var isViewingChat: Bool {
        isViewVisible && selectedTab == .chat && isTabVisible && scenePhase == .active
    }

    var body: some View {
        applyFeedbackAndPresentation(to: detailObservedContent)
    }

    private var detailStageContent: some View {
        Group {
            if let detail {
                loadedContent(detail)
            } else if isLoading {
                VStack(spacing: 12) {
                    RunningShield(size: 96, isVisible: isTabVisible && isViewVisible)
                    Text("Đang tải hồ sơ…")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(AppTheme.canvasBackground.ignoresSafeArea())
            } else if let loadError {
                loadErrorState(loadError.message, network: loadError.network)
            } else {
                Color.clear
                    .background(AppTheme.canvasBackground.ignoresSafeArea())
            }
        }
    }

    private var detailObservedContent: some View {
        detailStageContent
        .navigationTitle(detail?.caseItem.case_code ?? "Chi tiết hồ sơ")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.hidden, for: .tabBar)
        .toolbar {
            if detail != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button {
                            startDetailRefreshTask(showSpinner: false)
                        } label: {
                            Label("Làm mới", systemImage: "arrow.clockwise")
                        }
                        .disabled(isLoading)

                        if !isClosed {
                            Button(role: .destructive) {
                                isAttachmentNoteFocused = false
                                AppTheme.dismissKeyboard()
                                activeSheet = .closeCase
                            } label: {
                                Label("Đóng hồ sơ", systemImage: "checkmark.circle")
                            }
                            .disabled(isUploadingAttachment || isSendingMessage)
                        } else {
                            Button {
                                isAttachmentNoteFocused = false
                                AppTheme.dismissKeyboard()
                                activeSheet = .reopenCase
                            } label: {
                                Label("Chuyện vẫn tiếp diễn", systemImage: "arrow.uturn.backward.circle")
                            }

                            Button(role: .destructive) {
                                isAttachmentNoteFocused = false
                                AppTheme.dismissKeyboard()
                                activeSheet = .deleteCase
                            } label: {
                                Label("Xóa hồ sơ", systemImage: "trash")
                            }
                        }
                    } label: {
                        Label("Tùy chọn hồ sơ", systemImage: "ellipsis.circle")
                    }
                }
            }
        }
        .task(id: caseID) {
            if let previousCaseID = activeCaseID, previousCaseID != caseID {
                resetStateForCaseSwitch(previousCaseID: previousCaseID)
            }
            activeCaseID = caseID
            if let confirmation = app.pendingReportConfirmation, confirmation.caseID == caseID {
                app.pendingReportConfirmation = nil
                statusToast = StatusToast(
                    message: confirmation.savedOnly ? "Đã lưu hồ sơ" : "Đã có người nhận được",
                    tone: .info,
                    reaction: .nod
                )
            }
            syncActiveNotificationThread()
            await loadDetail(showSpinner: detail == nil)
            await app.notifications.promptPermissionInContextIfNeeded(for: app.session, api: app.api)
        }
        .task(id: DetailPollKey(
            caseID: caseID,
            isActive: isViewVisible && scenePhase == .active && isTabVisible && app.session != nil,
            isClosed: isClosed,
            isRealtimeConnected: app.isCaseRealtimeConnected
        )) {
            guard isViewVisible,
                  scenePhase == .active,
                  isTabVisible,
                  app.session != nil,
                  !isClosed,
                  !app.isCaseRealtimeConnected else { return }
            var consecutiveErrors = 0
            while !Task.isCancelled {
                let baseSeconds = consecutiveErrors == 0 ? 10.0 : min(60.0, 10.0 * Double(1 << min(consecutiveErrors, 3)))
                let jitteredSeconds = baseSeconds * Double.random(in: 0.85...1.15)
                try? await Task.sleep(for: .seconds(jitteredSeconds))
                guard !Task.isCancelled,
                      isViewVisible,
                      scenePhase == .active,
                      isTabVisible,
                      app.session != nil,
                      !isClosed,
                      !app.isCaseRealtimeConnected else { break }
                if isLoading || isUploadingAttachment || isSendingMessage {
                    continue
                }
                let succeeded = await loadDetail(showSpinner: false, isBackgroundPoll: true)
                consecutiveErrors = succeeded ? 0 : min(consecutiveErrors + 1, 4)
            }
        }
        .task(id: selectedPhotoItem) {
            await loadPickedPhoto(selectedPhotoItem)
        }
        .onChange(of: app.notifications.caseEventSequence(for: caseID)) { _, _ in
            guard isViewVisible,
                  scenePhase == .active,
                  isTabVisible else {
                needsRealtimeRefresh = true
                return
            }
            if isLoading || isUploadingAttachment || isSendingMessage {
                needsRealtimeRefresh = true
                return
            }
            startDetailRefreshTask(showSpinner: false, isBackgroundPoll: true)
        }
        .onChange(of: selectChatNonce) { _, _ in
            if selectedTab != .chat {
                selectedTab = .chat
            }
            if isViewingChat, let current = detail {
                markCurrentCaseSeen(current)
            }
        }
        .onAppear {
            isViewVisible = true
            syncActiveNotificationThread()
            if isViewingChat, let current = detail {
                markCurrentCaseSeen(current)
            }
            drainPendingRealtimeRefreshIfPossible()
        }
        .onChange(of: selectedTab) { _, _ in
            isAttachmentNoteFocused = false
            isComposerFocused = false
            AppTheme.dismissKeyboard()
            syncActiveNotificationThread()
            if isViewingChat, let current = detail {
                markCurrentCaseSeen(current)
            }
        }
        .onChange(of: isTabVisible) { _, visible in
            if !visible {
                revealStagedPreview = false
                isAttachmentNoteFocused = false
                isComposerFocused = false
                AppTheme.dismissKeyboard()
            }
            syncActiveNotificationThread()
            if isViewingChat, let current = detail {
                markCurrentCaseSeen(current)
            }
            if visible {
                drainPendingRealtimeRefreshIfPossible()
            }
        }
        .onChange(of: sensitiveUnder18) { _, newValue in
            if newValue {
                stagedEvidence?.clearUploadPayload()
                stagedPreviewImage = nil
                stagedBlurredPreviewImage = nil
                revealStagedPreview = false
            } else if !isSensitiveCategory,
                      let staged = stagedEvidence,
                      !staged.hasUploadPayload,
                      staged.byteCount <= CaseEvidenceSupport.maxUploadBytes {
                stagedEvidence = nil
                selectedPhotoItem = nil
                stagedPreviewImage = nil
                stagedBlurredPreviewImage = nil
                revealStagedPreview = false
                attachmentError = "Tệp cũ không còn dữ liệu gốc. Hãy chọn lại nếu muốn đính kèm."
            }
        }
        .onChange(of: scenePhase) { _, newPhase in
            syncActiveNotificationThread()
            if newPhase == .active {
                if isViewingChat, let current = detail {
                    markCurrentCaseSeen(current)
                }
                drainPendingRealtimeRefreshIfPossible()
            } else {
                revealStagedPreview = false
                if effectiveSensitiveUnder18 {
                    stagedEvidence?.clearUploadPayload()
                    stagedPreviewImage = nil
                    stagedBlurredPreviewImage = nil
                }
            }
        }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                wipeVaultStagedEvidence()
            }
        }
        .onDisappear {
            isViewVisible = false
            app.notifications.clearActiveThread(ifMatching: .caseThread(caseID))
            detailRefreshTask?.cancel()
            detailRefreshTask = nil
            vaultLoadTask?.cancel()
            vaultLoadTask = nil
            revealStagedPreview = false
            isAttachmentNoteFocused = false
            isComposerFocused = false
            AppTheme.dismissKeyboard()
            clearRateLimitCooldown()
        }
    }

    private func applyFeedbackAndPresentation<Content: View>(to content: Content) -> some View {
        content
            .sensoryFeedback(.error, trigger: rateLimitShakeCount)
            .sensoryFeedback(.error, trigger: sendErrorPulse)
            .sensoryFeedback(.success, trigger: copyFeedbackPulse)
            .sensoryFeedback(.impact(flexibility: .soft), trigger: incomingReplyHapticTrigger)
            .statusToast($statusToast)
            .hotlineFallbackAlert(isPresented: $showsDialFallbackAlert)
            .sheet(item: $activeSheet) { sheet in
            switch sheet {
            case .vaultPicker:
                VaultEvidencePickerSheet(vault: vault) { item in
                    vaultLoadTask?.cancel()
                    vaultLoadTask = Task { await loadPickedVaultItem(item) }
                }
            case .closeCase:
                CloseCaseSheet(
                    caseCode: detail?.caseItem.case_code ?? "",
                    onConfirmClose: { note in
                        try await closeCurrentCase(note: note)
                    }
                )
            case .reopenCase:
                ReopenCaseSheet(
                    caseCode: detail?.caseItem.case_code ?? "",
                    onConfirmReopen: { note, imminentDanger in
                        try await reopenCurrentCase(note: note, imminentDanger: imminentDanger)
                    }
                )
            case .deleteCase:
                DeleteCaseSheet(
                    caseCode: detail?.caseItem.case_code ?? "",
                    onConfirmDelete: { confirmCode in
                        try await deleteCurrentCase(confirmCaseCode: confirmCode)
                    }
                )
            }
        }
    }

    private func loadedContent(_ detail: CaseDetail) -> some View {
        let compactHeaderForKeyboard = isComposerFocused && selectedTab == .chat
        return VStack(spacing: 0) {
            pinnedCaseHeader(for: detail, compact: compactHeaderForKeyboard)

            if detail.caseItem.lane == .red && detail.caseItem.status != .closed && !compactHeaderForKeyboard {
                emergencyHotlineBanner
            }

            if let loadError, !detail.messages.isEmpty, selectedTab == .chat {
                Group {
                    if dynamicTypeSize.isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 8) {
                            NoticeBanner(
                                symbol: "exclamationmark.triangle.fill",
                                tint: AppTheme.statusWarning,
                                text: loadError.message,
                                onDismiss: {
                                    self.loadError = nil
                                }
                            )
                            inlineLoadRetryButton(fullWidth: true)
                        }
                    } else {
                        HStack(spacing: 10) {
                            NoticeBanner(
                                symbol: "exclamationmark.triangle.fill",
                                tint: AppTheme.statusWarning,
                                text: loadError.message,
                                onDismiss: {
                                    self.loadError = nil
                                }
                            )
                            inlineLoadRetryButton(fullWidth: false)
                        }
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 8)
                .frame(maxWidth: AppLayout.readingMaxWidth)
                .frame(maxWidth: .infinity)
            }

            ZStack {
                VStack(spacing: 0) {
                    chatTabContent(for: detail)
                    Divider()
                    CaseChatComposerBar(
                        caseID: caseID,
                        initialDraft: initialDraft,
                        isClosed: detail.caseItem.status == .closed,
                        isSendingMessage: isSendingMessage,
                        messageError: messageError,
                        rateLimitNotice: rateLimitNotice,
                        isFocusedExternal: $isComposerFocused,
                        onClearError: {
                            if messageError != nil {
                                messageError = nil
                            }
                        },
                        onValidateSend: { text in
                            validateSendBeforeDispatch(text: text)
                        },
                        onSendMessage: { text in
                            await sendMessage(text: text)
                        },
                        onDraftChanged: onDraftChanged,
                        onPersistFailedDraft: { targetCaseID, text in
                            onDraftChanged(targetCaseID, text)
                        },
                        onRequestReopenClosedCase: {
                            isAttachmentNoteFocused = false
                            isComposerFocused = false
                            AppTheme.dismissKeyboard()
                            activeSheet = .reopenCase
                        },
                        onRequestDeleteClosedCase: {
                            isAttachmentNoteFocused = false
                            isComposerFocused = false
                            AppTheme.dismissKeyboard()
                            activeSheet = .deleteCase
                        }
                    )
                }
                .opacity(selectedTab == .chat ? 1 : 0)
                .allowsHitTesting(selectedTab == .chat)
                .accessibilityHidden(selectedTab != .chat)

                if selectedTab == .info {
                    infoTabContent(for: detail)
                }
            }
            .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: selectedTab)
        }
        .modifier(HorizontalShakeEffect(amount: reduceMotion ? 0 : 10, animatableData: CGFloat(rateLimitShakeCount)))
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private func pinnedCaseHeader(for detail: CaseDetail, compact: Bool) -> some View {
        let item = detail.caseItem
        let chatLabel = detail.messages.isEmpty ? "Trao đổi" : "Trao đổi (\(detail.messages.count))"
        let infoLabel = detail.attachments.isEmpty ? "Thông tin" : "Thông tin (\(detail.attachments.count))"

        return VStack(alignment: .leading, spacing: compact ? 6 : 10) {
            if !compact {
                if dynamicTypeSize.isAccessibilitySize {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(item.category.label)
                            .font(AppTheme.action)
                            .foregroundStyle(.primary)
                            .fixedSize(horizontal: false, vertical: true)

                        Label(item.lane.label, systemImage: item.lane.symbolName)
                            .font(AppTheme.captionSemibold)
                            .symbolRenderingMode(.hierarchical)
                            .foregroundStyle(item.lane.color)
                    }
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(item.category.label)
                            .font(AppTheme.action)
                            .foregroundStyle(.primary)
                            .fixedSize(horizontal: false, vertical: true)

                        Spacer(minLength: 8)

                        Label(item.lane.label, systemImage: item.lane.symbolName)
                            .font(AppTheme.captionSemibold)
                            .symbolRenderingMode(.hierarchical)
                            .foregroundStyle(item.lane.color)
                    }
                }

                CaseStatusProgressStrip(status: item.status)
            }

            Picker("Mục hồ sơ", selection: $selectedTab) {
                Text(chatLabel).tag(DetailTab.chat)
                Text(infoLabel).tag(DetailTab.info)
            }
            .pickerStyle(.segmented)
        }
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.top, compact ? 6 : 12)
        .padding(.bottom, compact ? 8 : 14)
        .frame(maxWidth: AppLayout.readingMaxWidth)
        .frame(maxWidth: .infinity)
        .background(AppTheme.canvasBackground)
        .overlay(alignment: .bottom) {
            Divider()
        }
    }

    private func chatTabContent(for detail: CaseDetail) -> some View {
        ScrollViewReader { proxy in
            ScrollView {
                ZStack(alignment: detail.messages.isEmpty ? .top : .bottom) {
                    Color.clear
                        .frame(width: 1)
                        .containerRelativeFrame(.vertical)
                        .accessibilityHidden(true)

                    LazyVStack(alignment: .leading, spacing: 0) {
                        if let loadError, detail.messages.isEmpty {
                            VStack(alignment: .leading, spacing: 8) {
                                NoticeBanner(
                                    symbol: "exclamationmark.triangle.fill",
                                    tint: AppTheme.statusWarning,
                                    text: loadError.message,
                                    onDismiss: {
                                        self.loadError = nil
                                    }
                                )
                                Button {
                                    startDetailRefreshTask(showSpinner: false)
                                } label: {
                                    Text("Thử lại")
                                        .font(AppTheme.detailSemibold)
                                        .frame(minHeight: AppLayout.minTouchTarget)
                                        .padding(.horizontal, 14)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                            }
                            .padding(.bottom, 12)
                        }

                        if messageDisplayItems.isEmpty {
                            VStack(spacing: 8) {
                                Image(systemName: "bubble.left.and.bubble.right")
                                    .font(.title2)
                                    .foregroundStyle(.secondary)
                                    .accessibilityHidden(true)
                                Text("Nhắn ẩn danh bên dưới.")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                                    .multilineTextAlignment(.center)
                            }
                            .padding(.horizontal, 24)
                            .padding(.vertical, 48)
                            .frame(maxWidth: .infinity)
                        } else {
                            ForEach(messageDisplayItems) { item in
                                CaseMessageBubble(
                                    message: item.message,
                                    isFirstInRun: item.isFirstInRun,
                                    isLastInRun: item.isLastInRun,
                                    onCopy: {
                                        PrivateClipboard.copy(item.message.body)
                                        copyFeedbackPulse += 1
                                        statusToast = StatusToast(message: "Đã sao chép tin nhắn")
                                    }
                                )
                                .equatable()
                                .id(item.id)
                                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                                .padding(.top, item.isFirstMessage ? 4 : (item.isFirstInRun ? 12 : 3))
                            }
                        }

                        Color.clear.frame(height: 1)
                            .id(ChatScrollAnchor.latest)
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
                    isAttachmentNoteFocused = false
                    AppTheme.dismissKeyboard()
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .scrollBounceBehavior(.always)
            .defaultScrollAnchor(detail.messages.isEmpty ? .top : .bottom)
            .refreshable {
                await loadDetail(showSpinner: false)
            }
            .onAppear {
                if !detail.messages.isEmpty {
                    proxy.scrollTo(ChatScrollAnchor.latest, anchor: .bottom)
                }
            }
            .onGeometryChange(for: CGFloat.self) { geometry in
                geometry.size.height
            } action: { newHeight in
                let oldHeight = scrollViewportHeight
                scrollViewportHeight = newHeight
                if oldHeight > 0 && newHeight < oldHeight && lastStableNearLatest && !detail.messages.isEmpty {
                    proxy.scrollTo(ChatScrollAnchor.latest, anchor: .bottom)
                }
            }
            .onChange(of: lastScrolledMessageID) { _, newMessageID in
                guard newMessageID != nil else { return }
                withAnimation(reduceMotion ? nil : .easeOut(duration: 0.2)) {
                    proxy.scrollTo(ChatScrollAnchor.latest, anchor: .bottom)
                }
            }
            .onChange(of: scrollRequest) { _, _ in
                withAnimation(reduceMotion ? nil : .easeOut(duration: 0.2)) {
                    proxy.scrollTo(ChatScrollAnchor.latest, anchor: .bottom)
                }
            }
            .overlay(alignment: .bottom) {
                let showJump = !detail.messages.isEmpty && !isNearLatest
                Group {
                    if showJump {
                        jumpToLatestButton
                            .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                    }
                }
                .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: showJump)
            }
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

    private func infoTabContent(for detail: CaseDetail) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                if let loadError {
                    VStack(alignment: .leading, spacing: 8) {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusWarning,
                            text: loadError.message,
                            onDismiss: {
                                self.loadError = nil
                            }
                        )
                        Button {
                            startDetailRefreshTask(showSpinner: false)
                        } label: {
                            Text("Thử lại")
                                .font(AppTheme.detailSemibold)
                                .frame(minHeight: AppLayout.minTouchTarget)
                                .padding(.horizontal, 14)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                    }
                }

                progressCard(for: detail.caseItem)

                Divider()

                caseInfoCard(for: detail.caseItem)

                Divider()

                attachmentsSection(for: detail)
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 18)
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
            .onTapGesture {
                if isAttachmentNoteFocused {
                    isAttachmentNoteFocused = false
                    AppTheme.dismissKeyboard()
                }
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .scrollBounceBehavior(.always)
        .refreshable {
            await loadDetail(showSpinner: false)
        }
    }

    private func loadErrorState(_ errorText: String, network: Bool) -> some View {
        ScrollView {
            VStack(spacing: 14) {
                if network {
                    ShieldPose(.umbrella, size: 104)
                } else {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.largeTitle)
                        .foregroundStyle(AppTheme.statusWarning)
                        .accessibilityHidden(true)
                }
                Text("Không tải được hồ sơ")
                    .font(AppTheme.action)
                    .accessibilityAddTraits(.isHeader)
                Text(errorText)
                    .font(AppTheme.body)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
                Button {
                    startDetailRefreshTask(showSpinner: true)
                } label: {
                    Label("Thử lại", systemImage: "arrow.clockwise")
                        .font(AppTheme.action)
                        .frame(minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(AppTheme.prominentAccentFill)
            }
            .padding(24)
            .frame(maxWidth: 460)
            .frame(maxWidth: .infinity)
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private func progressCard(for item: CaseItem) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("Tiến độ")
                    .font(AppTheme.action)
                    .accessibilityAddTraits(.isHeader)
                Spacer(minLength: 0)
                Text(item.status.label)
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(item.status.color)
            }

            CaseStatusStepper(status: item.status)

            if item.status == .closed {
                Divider()
                VStack(alignment: .leading, spacing: 10) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Kết quả xử lý")
                            .font(AppTheme.captionSemibold)
                            .foregroundStyle(AppTheme.laneGreen)
                        Text(nonEmpty(item.resolution_note) ?? "Hồ sơ đã được xác nhận đóng.")
                            .font(AppTheme.body)
                            .fixedSize(horizontal: false, vertical: true)
                        if let closedAt = nonEmpty(item.closed_at) {
                            Text("Đóng lúc \(CaseTextFormat.shortTimestamp(closedAt))")
                                .font(AppTheme.caption)
                                .foregroundStyle(.secondary)
                        }
                    }

                    Button {
                        isAttachmentNoteFocused = false
                        AppTheme.dismissKeyboard()
                        activeSheet = .reopenCase
                    } label: {
                        Label("Chuyện vẫn tiếp diễn", systemImage: "arrow.uturn.backward.circle.fill")
                            .font(AppTheme.action)
                            .frame(maxWidth: .infinity, minHeight: 46)
                    }
                    .appProminentCapsuleButton(
                        tint: AppTheme.prominentAccentFill,
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                }
            } else if let resolutionNote = nonEmpty(item.resolution_note) {
                Divider()
                metadataRow(label: "Ghi chú xử lý", value: resolutionNote)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func caseInfoCard(for item: CaseItem) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Thông tin hồ sơ")
                .font(AppTheme.action)
                .accessibilityAddTraits(.isHeader)

            if let description = nonEmpty(item.description) {
                Text(description)
                    .font(AppTheme.body)
                    .foregroundStyle(.primary)
                    .fixedSize(horizontal: false, vertical: true)

                Divider()
            }

            VStack(alignment: .leading, spacing: 10) {
                metadataRow(label: "Thời điểm gửi", value: CaseTextFormat.shortTimestamp(item.created_at))

                if let slaDueAt = nonEmpty(item.sla_due_at) {
                    metadataRow(label: "Hạn phản hồi", value: CaseTextFormat.shortTimestamp(slaDueAt))
                }

                if let location = nonEmpty(item.incident_location) {
                    metadataRow(label: "Địa điểm", value: location)
                }

                if let occurredAt = nonEmpty(item.occurred_at) {
                    metadataRow(label: "Thời điểm xảy ra", value: CaseTextFormat.shortTimestamp(occurredAt))
                }

                if item.is_witness {
                    metadataRow(label: "Hình thức", value: "Báo hộ bạn")
                }

                if item.escalated_to_school {
                    metadataRow(label: "Phối hợp", value: "Đã chuyển đầu mối trường")
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var emergencyHotlineBanner: some View {
        Group {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 10) {
                    emergencyBannerCopy
                    emergencyCallButton(fullWidth: true)
                }
            } else {
                HStack(spacing: 12) {
                    emergencyBannerCopy
                    Spacer(minLength: 8)
                    emergencyCallButton(fullWidth: false)
                }
            }
        }
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.vertical, 10)
        .frame(maxWidth: AppLayout.readingMaxWidth, alignment: .leading)
        .frame(maxWidth: .infinity)
        .background(AppTheme.urgentSurfaceBackground)
        .overlay(alignment: .bottom) {
            Divider()
        }
    }

    private var emergencyBannerCopy: some View {
        HStack(alignment: .center, spacing: 8) {
            Image(systemName: "exclamationmark.octagon.fill")
                .font(.body.weight(.semibold))
                .foregroundStyle(AppTheme.laneRed)
                .accessibilityHidden(true)
            Text("Cần giúp ngay? Gọi 111.")
                .font(AppTheme.detailMedium.monospacedDigit())
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func emergencyCallButton(fullWidth: Bool) -> some View {
        Button {
            if let url = URL(string: "tel://111") {
                openURL(url) { accepted in
                    if !accepted {
                        showsDialFallbackAlert = true
                    }
                }
            } else {
                showsDialFallbackAlert = true
            }
        } label: {
            Label("Gọi 111", systemImage: "phone.fill")
                .font(AppTheme.detailSemibold.monospacedDigit())
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: 44)
                .padding(.horizontal, fullWidth ? 10 : 14)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(AppTheme.prominentRedFill)
        .accessibilityLabel("Gọi Tổng đài 111 miễn phí 24/7")
    }

    private func attachmentsSection(for detail: CaseDetail) -> some View {
        let uploaderVisible = showsAttachmentUploader ||
            stagedEvidence != nil ||
            isLoadingPhoto ||
            attachmentError != nil

        return VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Text("Bằng chứng")
                    .font(AppTheme.action)
                    .accessibilityAddTraits(.isHeader)

                Spacer(minLength: 0)

                if detail.caseItem.status != .closed {
                    Button {
                        withAnimation(reduceMotion ? nil : AppTheme.feedbackAnimation) {
                            if uploaderVisible {
                                showsAttachmentUploader = false
                                attachmentError = nil
                                if !isLoadingPhoto && !isUploadingAttachment {
                                    clearStagedEvidence(clearNote: false)
                                }
                            } else {
                                attachmentSuccessMessage = nil
                                showsAttachmentUploader = true
                            }
                        }
                    } label: {
                        Text(uploaderVisible ? "Thu gọn" : "Thêm")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(AppTheme.accentText)
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(uploaderVisible ? "Thu gọn khung thêm bằng chứng" : "Mở khung thêm bằng chứng")
                }
            }

            if let attachmentSuccessMessage {
                NoticeBanner(
                    symbol: "checkmark.circle.fill",
                    tint: AppTheme.statusPositive,
                    text: attachmentSuccessMessage,
                    onDismiss: {
                        withAnimation(reduceMotion ? nil : AppTheme.feedbackAnimation) {
                            self.attachmentSuccessMessage = nil
                        }
                    }
                )
            }

            if detail.attachments.isEmpty && !uploaderVisible {
                Text(
                    detail.caseItem.status == .closed
                        ? "Không có bằng chứng đính kèm."
                        : "Chưa có bằng chứng."
                )
                .font(AppTheme.detail)
                .foregroundStyle(.secondary)
            } else if !detail.attachments.isEmpty {
                VStack(spacing: 0) {
                    let lastAttachmentID = detail.attachments.last?.id
                    ForEach(detail.attachments) { attachment in
                        CaseAttachmentRow(attachment: attachment)
                        if attachment.id != lastAttachmentID {
                            Divider()
                        }
                    }
                }
            }

            if detail.caseItem.status == .closed {
                Text("Hồ sơ đã đóng.")
                    .font(AppTheme.caption)
                    .foregroundStyle(.secondary)
            } else if uploaderVisible {
                attachmentUploadControls(for: detail.caseItem)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func attachmentUploadControls(for item: CaseItem) -> some View {
        let sensitiveBinding = Binding<Bool>(
            get: { effectiveSensitiveUnder18 },
            set: { newValue in
                if !isSensitiveCategory {
                    sensitiveUnder18 = newValue
                }
            }
        )

        return VStack(alignment: .leading, spacing: 10) {
            Divider()

            Toggle(isOn: sensitiveBinding) {
                Text("Ảnh/clip nhạy cảm dưới 18 tuổi")
                    .font(AppTheme.detailSemibold)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .tint(AppTheme.laneRed)
            .disabled(isSensitiveCategory || isUploadingAttachment || isLoadingPhoto)

            if effectiveSensitiveUnder18 {
                NoticeBanner(
                    symbol: "hand.raised.fill",
                    tint: AppTheme.laneRed,
                    text: CaseEvidenceSupport.sensitivePrivacyReminder
                )
            }

            let pickerButtonFont = AppTheme.detailSemibold
            let pickerLayout = dynamicTypeSize.isAccessibilitySize
                ? AnyLayout(VStackLayout(spacing: 8))
                : AnyLayout(HStackLayout(spacing: 8))
            pickerLayout {
                PhotosPicker(
                    selection: $selectedPhotoItem,
                    matching: .any(of: [.images, .videos]),
                    photoLibrary: .shared()
                ) {
                    Label("Từ thư viện", systemImage: "photo.on.rectangle.angled")
                        .font(pickerButtonFont)
                        .frame(maxWidth: .infinity, minHeight: 46)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .disabled(isLoadingPhoto || isUploadingAttachment)

                Button {
                    activeSheet = .vaultPicker
                } label: {
                    Label("Từ Két", systemImage: "lock.doc.fill")
                        .font(AppTheme.detailSemibold)
                        .frame(maxWidth: .infinity, minHeight: 46)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .disabled(isLoadingPhoto || isUploadingAttachment)
            }

            if isLoadingPhoto {
                HStack(spacing: 8) {
                    ProgressView()
                        .accessibilityHidden(true)
                    Text("Đang kiểm tra tệp…")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                }
            }

            if let attachmentError {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusWarning,
                    text: attachmentError
                )
            }

            if let staged = stagedEvidence {
                Divider()

                VStack(alignment: .leading, spacing: 10) {
                    if !effectiveSensitiveUnder18, let stagedPreviewImage {
                        ZStack(alignment: .topTrailing) {
                            ProtectedEvidenceImage(
                                image: stagedPreviewImage,
                                isRevealed: revealStagedPreview,
                                blurredImage: stagedBlurredPreviewImage,
                                blurRadius: 24,
                                blurredHeight: 160,
                                maxRevealedHeight: 160,
                                cornerRadius: 12
                            )
                            .accessibilityElement(children: .ignore)
                            .accessibilityLabel(
                                revealStagedPreview
                                    ? (staged.isVideo ? "Hình thu nhỏ video bằng chứng chuẩn bị gửi" : "Ảnh bằng chứng chuẩn bị gửi")
                                    : (staged.isVideo ? "Hình thu nhỏ video bằng chứng đang được làm mờ" : "Ảnh bằng chứng đang được làm mờ")
                            )

                            Button {
                                revealStagedPreview.toggle()
                            } label: {
                                Image(systemName: revealStagedPreview ? "eye.slash.fill" : "eye.fill")
                                    .font(.callout.weight(.semibold))
                                    .foregroundStyle(.white)
                                    .frame(width: 44, height: 44)
                                    .background(Color.black.opacity(0.62), in: Circle())
                                    .overlay {
                                        Circle()
                                            .strokeBorder(Color.white.opacity(0.24), lineWidth: 1)
                                            .allowsHitTesting(false)
                                    }
                            }
                            .buttonStyle(.plain)
                            .padding(8)
                            .accessibilityLabel(revealStagedPreview ? "Làm mờ lại" : "Hiện tạm thời")
                        }
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }

                    let mediaKindLabel = staged.isVideo ? "Video" : "Ảnh"
                    let mediaSymbol = staged.isVideo ? "video.fill" : "photo.fill"
                    let metadataSuffix = (!effectiveSensitiveUnder18 && !staged.hasUploadPayload)
                        ? " · Không gửi tệp gốc"
                        : ""
                    Label(
                        "\(mediaKindLabel) · \(CaseEvidenceSupport.formattedByteCount(staged.byteCount))\(metadataSuffix)",
                        systemImage: mediaSymbol
                    )
                    .font(AppTheme.detail.monospacedDigit())
                    .foregroundStyle(.secondary)

                    TextField(
                        "Ghi chú bằng chứng",
                        text: $attachmentNote
                    )
                    .submitLabel(.done)
                    .onSubmit {
                        isAttachmentNoteFocused = false
                    }
                    .focused($isAttachmentNoteFocused)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 12)
                    .appInputField(isFocused: isAttachmentNoteFocused, cornerRadius: 14)
                    .onChange(of: attachmentNote) { _, newValue in
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 950)
                        if capped != newValue {
                            attachmentNote = capped
                        }
                    }

                    HStack(spacing: 8) {
                        uploadEvidenceButton(for: item)
                        discardStagedEvidenceButton
                    }
                }
            }
        }
    }

    private func metadataRow(label: String, value: String) -> some View {
        Group {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 2) {
                    Text(label)
                        .font(AppTheme.caption)
                        .foregroundStyle(.secondary)
                    Text(value)
                        .font(AppTheme.detailMedium)
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    Text(label)
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 8)
                    Text(value)
                        .font(AppTheme.detailMedium)
                        .foregroundStyle(.primary)
                        .multilineTextAlignment(.trailing)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func inlineLoadRetryButton(fullWidth: Bool) -> some View {
        Button {
            startDetailRefreshTask(showSpinner: false)
        } label: {
            Text("Thử lại")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: AppLayout.minTouchTarget)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
    }

    private func startDetailRefreshTask(showSpinner: Bool, isBackgroundPoll: Bool = false) {
        guard isViewVisible else { return }
        detailRefreshTask?.cancel()
        detailRefreshTask = Task {
            _ = await loadDetail(showSpinner: showSpinner, isBackgroundPoll: isBackgroundPoll)
        }
    }

    private func resetStateForCaseSwitch(previousCaseID: String) {
        app.notifications.clearActiveThread(ifMatching: .caseThread(previousCaseID))
        detailRefreshTask?.cancel()
        detailRefreshTask = nil
        clearStagedEvidence(clearNote: true)
        clearRateLimitCooldown()
        setDetail(nil)
        isLoading = false
        loadError = nil
        sensitiveUnder18 = false
        selectedTab = .chat
        showsAttachmentUploader = false
        activeSheet = nil
        isUploadingAttachment = false
        attachmentError = nil
        attachmentSuccessMessage = nil
        isSendingMessage = false
        isComposerFocused = false
        needsRealtimeRefresh = false
        messageError = nil
        spamGuard = ChatSpamGuard()
        isNearLatest = true
        lastStableNearLatest = true
        lastAnchorBoundsHeight = 0
        lastScrolledMessageID = nil
        hasUnseenReply = false
        mutationEpoch += 1
        loadGeneration += 1
    }

    private func nonEmpty(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else {
            return nil
        }
        return trimmed
    }

    @discardableResult
    private func loadDetail(showSpinner: Bool, isBackgroundPoll: Bool = false) async -> Bool {
        let targetCaseID = caseID
        let expectedUserID = app.session?.userID
        let epochAtStart = mutationEpoch
        let generation: Int
        if !isBackgroundPoll {
            loadGeneration += 1
            generation = loadGeneration
            if showSpinner {
                isLoading = true
            }
            loadError = nil
        } else {
            generation = loadGeneration
        }
        defer {
            if !isBackgroundPoll && loadGeneration == generation && self.caseID == targetCaseID {
                isLoading = false
            }
            if needsRealtimeRefresh && isViewVisible && self.caseID == targetCaseID && !isLoading && !isUploadingAttachment && !isSendingMessage {
                needsRealtimeRefresh = false
                startDetailRefreshTask(showSpinner: false, isBackgroundPoll: true)
            }
        }

        do {
            let loaded = try await app.authorized { auth in
                try await app.api.caseDetail(id: targetCaseID, for: auth)
            }
            guard !Task.isCancelled,
                  self.caseID == targetCaseID,
                  app.session?.userID == expectedUserID,
                  epochAtStart == mutationEpoch,
                  loadGeneration == generation else {
                return true
            }
            let previousLastID = detail?.messages.last?.id
            if detail != loaded {
                setDetail(loaded)
                onCaseUpdated(loaded.caseItem)
            }
            if isViewingChat {
                markCurrentCaseSeen(loaded)
            }
            if let newestID = loaded.messages.last?.id, newestID != previousLastID {
                if previousLastID == nil || isNearLatest {
                    lastScrolledMessageID = newestID
                } else {
                    hasUnseenReply = true
                }
                if isViewingChat,
                   let previousLastID,
                   let previousIndex = loaded.messages.lastIndex(where: { $0.id == previousLastID }) {
                    let incomingMessages = loaded.messages
                        .suffix(from: loaded.messages.index(after: previousIndex))
                        .filter { $0.sender_role != "student" }
                    if let latestIncoming = incomingMessages.last {
                        incomingReplyHapticTrigger += 1
                        NotificationSoundPlayer.shared.play(
                            .incomingPop,
                            respectPreference: app.notifications.isSoundEnabled
                        )
                        let sender = CaseTextFormat.roleDisplayName(latestIncoming.sender_role)
                        AccessibilityNotification.Announcement("Tin nhắn mới từ \(sender): \(latestIncoming.body)").post()
                    }
                }
            }
            loadError = nil
            if loaded.caseItem.category == .sensitiveMedia {
                sensitiveUnder18 = true
                stagedEvidence?.clearUploadPayload()
                stagedPreviewImage = nil
                stagedBlurredPreviewImage = nil
                revealStagedPreview = false
            }
            return true
        } catch is CancellationError {
            return true
        } catch {
            guard !Task.isCancelled,
                  self.caseID == targetCaseID,
                  app.session?.userID == expectedUserID,
                  loadGeneration == generation else { return true }
            if !isBackgroundPoll || detail == nil {
                loadError = (error.localizedDescription, APIErr.isNetworkFailure(error))
            }
            return false
        }
    }

    private func uploadEvidenceButton(for item: CaseItem) -> some View {
        Button {
            Task { await uploadStagedEvidence(to: item) }
        } label: {
            HStack(spacing: 6) {
                if isUploadingAttachment {
                    ProgressView()
                        .tint(.white)
                        .accessibilityHidden(true)
                } else {
                    Image(systemName: "paperplane.fill")
                        .accessibilityHidden(true)
                }
                Text(effectiveSensitiveUnder18 ? "Gửi mã xác thực" : "Gửi bằng chứng")
                    .font(AppTheme.detailSemibold)
            }
            .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(effectiveSensitiveUnder18 ? AppTheme.prominentRedFill : AppTheme.prominentAccentFill)
        .disabled(isUploadingAttachment)
    }

    private var discardStagedEvidenceButton: some View {
        Button(role: .cancel) {
            clearStagedEvidence(clearNote: false)
        } label: {
            Image(systemName: "xmark")
                .font(.callout.weight(.semibold))
                .frame(width: 44, height: 44)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.circle)
        .disabled(isUploadingAttachment)
        .accessibilityLabel("Bỏ tệp đã chọn")
    }

    private func loadPickedPhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        vaultLoadTask?.cancel()
        vaultLoadTask = nil
        mediaLoadGeneration += 1
        let generation = mediaLoadGeneration
        isLoadingPhoto = true
        attachmentError = nil
        attachmentSuccessMessage = nil
        defer {
            if mediaLoadGeneration == generation {
                isLoadingPhoto = false
            }
            if selectedPhotoItem == item {
                selectedPhotoItem = nil
            }
        }

        do {
            let retainBytes = !effectiveSensitiveUnder18
            let (loaded, preview, blurred) = try await CaseEvidenceSupport.load(from: item, retainRawData: retainBytes)
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background else { return }
            if !retainBytes && !effectiveSensitiveUnder18 {
                stagedEvidence = nil
                stagedPreviewImage = nil
                stagedBlurredPreviewImage = nil
                revealStagedPreview = false
                return
            }

            var finalized = loaded
            if effectiveSensitiveUnder18 {
                finalized.clearUploadPayload()
            }
            stagedEvidence = finalized
            revealStagedPreview = false
            stagedPreviewImage = effectiveSensitiveUnder18 ? nil : preview
            stagedBlurredPreviewImage = effectiveSensitiveUnder18 ? nil : blurred
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background else { return }
            stagedEvidence = nil
            stagedPreviewImage = nil
            stagedBlurredPreviewImage = nil
            attachmentError = error.localizedDescription
        }
    }

    private func drainPendingRealtimeRefreshIfPossible() {
        guard needsRealtimeRefresh,
              isViewVisible,
              scenePhase == .active,
              isTabVisible,
              app.session != nil,
              !isLoading,
              !isUploadingAttachment,
              !isSendingMessage else {
            return
        }
        needsRealtimeRefresh = false
        startDetailRefreshTask(showSpinner: false, isBackgroundPoll: true)
    }

    private func wipeVaultStagedEvidence() {
        let hadVaultTask = vaultLoadTask != nil
        if hadVaultTask {
            mediaLoadGeneration += 1
            vaultLoadTask?.cancel()
            vaultLoadTask = nil
            isLoadingPhoto = false
        }
        guard stagedEvidence?.isFromVault == true else { return }
        mediaLoadGeneration += 1
        stagedEvidence?.clearUploadPayload()
        stagedEvidence = nil
        stagedPreviewImage = nil
        stagedBlurredPreviewImage = nil
        revealStagedPreview = false
        attachmentError = nil
    }

    private func loadPickedVaultItem(_ item: VaultItem) async {
        guard vault.isUnlocked else { return }
        mediaLoadGeneration += 1
        let generation = mediaLoadGeneration
        attachmentError = nil
        attachmentSuccessMessage = nil
        selectedPhotoItem = nil

        if effectiveSensitiveUnder18 {
            isLoadingPhoto = false
            stagedEvidence = PickedCaseEvidence(
                uploadData: nil,
                mimeType: item.mimeType,
                filename: item.filename,
                sha256Hash: item.sha256Hash,
                byteCount: 0,
                isFromVault: true
            )
            stagedPreviewImage = nil
            stagedBlurredPreviewImage = nil
            revealStagedPreview = false
            if attachmentNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                attachmentNote = item.combinedMetadataNote
            }
            return
        }

        isLoadingPhoto = true
        defer {
            if mediaLoadGeneration == generation {
                isLoadingPhoto = false
            }
        }

        do {
            let preparedEvidence: PickedCaseEvidence
            if item.isVideo {
                let estimatedBytes = try await vault.estimatedPlaintextByteCountAsync(for: item)
                guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }
                if estimatedBytes > CaseEvidenceSupport.maxUploadBytes {
                    stagedEvidence = PickedCaseEvidence(
                        uploadData: nil,
                        mimeType: item.mimeType,
                        filename: item.filename,
                        sha256Hash: item.sha256Hash,
                        byteCount: estimatedBytes,
                        isFromVault: true
                    )
                    stagedPreviewImage = nil
                    stagedBlurredPreviewImage = nil
                    attachmentError = "Tệp vượt quá 5 MB. Chỉ gửi được mã đối chiếu, hoặc chọn tệp nhẹ hơn."
                    return
                }
                preparedEvidence = PickedCaseEvidence(
                    uploadData: nil,
                    mimeType: item.mimeType,
                    filename: item.filename,
                    sha256Hash: item.sha256Hash,
                    byteCount: estimatedBytes,
                    isFromVault: true,
                    vaultSourceItem: item
                )
            } else {
                let preparedOutcome: (evidence: PickedCaseEvidence?, originalByteCount: Int) = try await {
                    let data = try await vault.decryptedImageDataAsync(for: item)
                    guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else {
                        throw CancellationError()
                    }
                    let originalCount = data.count
                    let preparedImage = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                        CaseEvidenceSupport.prepareVaultImageForUpload(
                            data: data,
                            mimeType: item.mimeType,
                            filename: item.filename,
                            sha256Hash: item.sha256Hash
                        )
                    }
                    return (preparedImage, originalCount)
                }()
                guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }
                guard let preparedImage = preparedOutcome.evidence else {
                    stagedEvidence = PickedCaseEvidence(
                        uploadData: nil,
                        mimeType: item.mimeType,
                        filename: item.filename,
                        sha256Hash: item.sha256Hash,
                        byteCount: preparedOutcome.originalByteCount,
                        isFromVault: true
                    )
                    stagedPreviewImage = nil
                    stagedBlurredPreviewImage = nil
                    attachmentError = "Tệp vượt quá 5 MB. Chỉ gửi được mã đối chiếu, hoặc chọn tệp nhẹ hơn."
                    return
                }
                preparedEvidence = preparedImage
            }

            let cachedBlurred = vault.cachedBlurredThumbnail(for: item.id, maxDimension: 420)
            let preview: UIImage?
            let blurred: UIImage?
            if item.isVideo {
                if let cachedPoster = vault.cachedThumbnail(for: item.id, maxDimension: EvidenceVaultStore.persistedVideoPosterDimension) {
                    preview = cachedPoster
                } else {
                    preview = try? await vault.thumbnailImageAsync(
                        for: item,
                        maxDimension: EvidenceVaultStore.persistedVideoPosterDimension
                    )
                }
                if let cachedBlurred {
                    blurred = cachedBlurred
                } else if let preview {
                    blurred = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                        EvidenceVaultStore.makeBlurredImage(from: preview)
                    }
                } else {
                    blurred = nil
                }
            } else if let previewSource = preparedEvidence.uploadData {
                let generated: (UIImage?, UIImage?) = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                    let downscaled = CaseEvidenceSupport.downscaledPreview(from: previewSource)
                    let computedBlur = cachedBlurred ?? downscaled.flatMap { EvidenceVaultStore.makeBlurredImage(from: $0) }
                    return (downscaled, computedBlur)
                }
                preview = generated.0
                blurred = generated.1
            } else {
                preview = nil
                blurred = nil
            }
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }

            if effectiveSensitiveUnder18 {
                stagedEvidence = PickedCaseEvidence(
                    uploadData: nil,
                    mimeType: item.mimeType,
                    filename: item.filename,
                    sha256Hash: item.sha256Hash,
                    byteCount: 0,
                    isFromVault: true
                )
                stagedPreviewImage = nil
                stagedBlurredPreviewImage = nil
            } else {
                stagedEvidence = preparedEvidence
                stagedPreviewImage = preview
                stagedBlurredPreviewImage = blurred
            }
            revealStagedPreview = false
            if attachmentNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                attachmentNote = item.combinedMetadataNote
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }
            attachmentError = error.localizedDescription
        }
    }

    private func uploadStagedEvidence(to item: CaseItem) async {
        let targetCaseID = caseID
        guard item.id == targetCaseID, !isUploadingAttachment, item.status != .closed, let evidence = stagedEvidence else { return }
        let expectedUserID = app.session?.userID
        let wasSensitive = item.category == .sensitiveMedia || sensitiveUnder18
        mutationEpoch += 1
        isAttachmentNoteFocused = false
        isUploadingAttachment = true
        attachmentError = nil
        attachmentSuccessMessage = nil
        defer {
            if self.caseID == targetCaseID {
                isUploadingAttachment = false
                if needsRealtimeRefresh && isViewVisible && !isLoading && !isSendingMessage {
                    needsRealtimeRefresh = false
                    startDetailRefreshTask(showSpinner: false, isBackgroundPoll: true)
                }
            }
        }

        do {
            let uploaded = try await CaseEvidenceSupport.upload(
                evidence: evidence,
                toCaseID: item.id,
                caseCategory: item.category,
                sensitiveUnder18Toggle: sensitiveUnder18,
                metadataNote: attachmentNote,
                using: app,
                vault: vault
            )
            guard app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            guard self.caseID == targetCaseID else { return }
            clearStagedEvidence(clearNote: true)
            showsAttachmentUploader = false
            attachmentSuccessMessage = wasSensitive
                ? "Đã lưu mô tả và mã xác thực. Tệp nhạy cảm không được tải lên."
                : "Đã đính kèm bằng chứng vào hồ sơ."

            let laneBeforeUpload = detail?.caseItem.lane
            if let current = detail, current.caseItem.id == targetCaseID {
                let updatedCase = wasSensitive ? current.caseItem.withLane(.red) : current.caseItem
                let nextAttachments = current.attachments.contains(where: { $0.id == uploaded.id })
                    ? current.attachments
                    : current.attachments + [uploaded]
                setDetail(
                    CaseDetail(
                        caseItem: updatedCase,
                        messages: current.messages,
                        attachments: nextAttachments
                    )
                )
                onCaseUpdated(updatedCase)
            }
            mutationEpoch += 1
            if wasSensitive && laneBeforeUpload != .red {
                await loadDetail(showSpinner: false, isBackgroundPoll: true)
                guard self.caseID == targetCaseID, app.session?.userID == expectedUserID else { return }
                if let current = detail, current.caseItem.id == targetCaseID, current.caseItem.lane != .red {
                    let escalated = current.caseItem.withLane(.red)
                    setDetail(
                        CaseDetail(
                            caseItem: escalated,
                            messages: current.messages,
                            attachments: current.attachments
                        )
                    )
                    onCaseUpdated(escalated)
                }
            }
        } catch let apiError as APIErr {
            guard self.caseID == targetCaseID, app.session?.userID == expectedUserID else { return }
            attachmentError = apiError.localizedDescription
            if case .server(400, let message) = apiError, message.lowercased().contains("transition") {
                startDetailRefreshTask(showSpinner: false, isBackgroundPoll: true)
            }
        } catch {
            guard self.caseID == targetCaseID, app.session?.userID == expectedUserID else { return }
            attachmentError = error.localizedDescription
        }
    }

    private func clearStagedEvidence(clearNote: Bool = false) {
        mediaLoadGeneration += 1
        vaultLoadTask?.cancel()
        vaultLoadTask = nil
        isLoadingPhoto = false
        selectedPhotoItem = nil
        stagedEvidence = nil
        stagedPreviewImage = nil
        stagedBlurredPreviewImage = nil
        revealStagedPreview = false
        if clearNote {
            attachmentNote = ""
        }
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

    private func closeCurrentCase(note: String) async throws {
        guard !isClosed else { return }
        let targetCaseID = caseID
        let expectedUserID = app.session?.userID
        mutationEpoch += 1
        let trimmedNote = note.trimmingCharacters(in: .whitespacesAndNewlines)

        do {
            let closed = try await app.authorized { auth in
                try await app.api.closeCase(id: targetCaseID, note: trimmedNote, for: auth)
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            guard self.caseID == targetCaseID else { return }
            mutationEpoch += 1
            clearStagedEvidence(clearNote: true)
            clearRateLimitCooldown()
            if let current = detail, current.caseItem.id == targetCaseID {
                setDetail(
                    CaseDetail(
                        caseItem: closed,
                        messages: current.messages,
                        attachments: current.attachments
                    )
                )
            } else {
                setDetail(CaseDetail(caseItem: closed, messages: [], attachments: []))
            }
            onCaseUpdated(closed)
            AccessibilityNotification.Announcement("Đã đóng hồ sơ \(closed.case_code).").post()
        } catch let apiErr as APIErr {
            if self.caseID == targetCaseID,
               app.session?.userID == expectedUserID,
               case .server(400, let msg) = apiErr,
               msg.lowercased().contains("transition") {
                await loadDetail(showSpinner: false)
            }
            throw apiErr
        }
    }

    private func deleteCurrentCase(confirmCaseCode: String) async throws {
        let targetCaseID = caseID
        let deletedCode = detail?.caseItem.case_code ?? ""
        let expectedUserID = app.session?.userID
        mutationEpoch += 1
        try await app.authorized { auth in
            try await app.api.deleteCase(id: targetCaseID, confirmCaseCode: confirmCaseCode, for: auth)
        }
        guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
        app.invalidateCasesCache()
        guard self.caseID == targetCaseID else { return }
        mutationEpoch += 1
        activeSheet = nil
        AccessibilityNotification.Announcement("Đã xóa hồ sơ \(deletedCode).").post()
        onCaseDeleted(targetCaseID)
    }

    private func reopenCurrentCase(note: String, imminentDanger: Bool) async throws {
        guard isClosed else { return }
        let targetCaseID = caseID
        let expectedUserID = app.session?.userID
        mutationEpoch += 1
        let trimmedNote = note.trimmingCharacters(in: .whitespacesAndNewlines)

        do {
            let reopened = try await app.authorized { auth in
                try await app.api.reopenCase(
                    id: targetCaseID,
                    note: trimmedNote,
                    imminentDanger: imminentDanger,
                    for: auth
                )
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            guard self.caseID == targetCaseID else { return }
            mutationEpoch += 1
            clearRateLimitCooldown()
            withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                setDetail(reopened)
            }
            lastScrolledMessageID = reopened.messages.last?.id
            markCurrentCaseSeen(reopened)
            onCaseUpdated(reopened.caseItem)
            selectedTab = .chat
            AccessibilityNotification.Announcement("Đã mở lại hồ sơ \(reopened.caseItem.case_code).").post()
        } catch let apiErr as APIErr {
            if self.caseID == targetCaseID,
               app.session?.userID == expectedUserID,
               case .server(400, let msg) = apiErr,
               msg.lowercased().contains("only closed cases can be reopened") {
                await loadDetail(showSpinner: false)
            }
            throw apiErr
        }
    }

    private func validateSendBeforeDispatch(text: String) -> Bool {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !isSendingMessage, !isClosed else { return false }
        if let notice = spamGuard.evaluateCooldown(text: trimmed, bypassUrgent: true) {
            showRateLimitCooldown(notice)
            return false
        }
        clearRateLimitCooldown()
        return true
    }

    @discardableResult
    private func sendMessage(text: String) async -> Bool {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !isSendingMessage, !isClosed else { return false }
        if let notice = spamGuard.evaluateCooldown(text: trimmed, bypassUrgent: true) {
            showRateLimitCooldown(notice)
            return false
        }
        clearRateLimitCooldown()

        let targetCaseID = caseID
        let expectedUserID = app.session?.userID
        mutationEpoch += 1
        messageError = nil
        isSendingMessage = true
        isNearLatest = true
        lastStableNearLatest = true
        hasUnseenReply = false
        scrollRequest += 1
        defer {
            if self.caseID == targetCaseID {
                isSendingMessage = false
                if needsRealtimeRefresh && isViewVisible && !isLoading && !isUploadingAttachment {
                    needsRealtimeRefresh = false
                    startDetailRefreshTask(showSpinner: false, isBackgroundPoll: true)
                }
            }
        }

        do {
            let sent = try await app.authorized { auth in
                try await app.api.sendCaseMessage(caseID: targetCaseID, body: trimmed, for: auth)
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return false }
            app.invalidateCasesCache()
            guard self.caseID == targetCaseID else { return false }
            spamGuard.recordSent(text: trimmed)
            NotificationSoundPlayer.shared.play(
                .outgoingSend,
                respectPreference: app.notifications.isSoundEnabled
            )
            mutationEpoch += 1
            if let current = detail, current.caseItem.id == targetCaseID {
                let nextMessages = current.messages.contains(where: { $0.id == sent.id })
                    ? current.messages
                    : current.messages + [sent]
                withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                    setDetail(
                        CaseDetail(
                            caseItem: current.caseItem,
                            messages: nextMessages,
                            attachments: current.attachments
                        )
                    )
                }
            }
            lastScrolledMessageID = sent.id
            app.notifications.markCaseSeen(
                caseID: targetCaseID,
                updatedAt: sent.created_at,
                latestIncomingMessageID: detail?.messages.last(where: { $0.sender_role != "student" })?.id
            )
            if detail?.caseItem.lane != .red && ChatSpamGuard.containsUrgentHelpSignal(trimmed) {
                await loadDetail(showSpinner: false, isBackgroundPoll: true)
            }
            return true
        } catch let apiErr as APIErr {
            guard !Task.isCancelled,
                  self.caseID == targetCaseID,
                  app.session?.userID == expectedUserID else { return false }
            if apiErr.isRateLimited {
                let wait = min(15, max(2, apiErr.retryAfterSeconds ?? 5))
                let notice = spamGuard.applyServerCooldown(seconds: TimeInterval(wait))
                showRateLimitCooldown(notice)
            } else {
                let message = apiErr.localizedDescription
                messageError = message
                sendErrorPulse += 1
                AccessibilityNotification.Announcement(message).post()
            }
            if case .server(400, let msg) = apiErr, msg.lowercased().contains("transition") {
                await loadDetail(showSpinner: false)
            }
            return false
        } catch {
            guard !Task.isCancelled,
                  self.caseID == targetCaseID,
                  app.session?.userID == expectedUserID else { return false }
            let message = error.localizedDescription
            messageError = message
            sendErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            return false
        }
    }

    private func setDetail(_ next: CaseDetail?) {
        let previousMessages = detail?.messages
        detail = next
        if next?.messages != previousMessages {
            messageDisplayItems = Self.buildMessageDisplayItems(from: next?.messages ?? [])
        }
    }

    private static func buildMessageDisplayItems(from messages: [CaseMessage]) -> [CaseMessageDisplayItem] {
        guard !messages.isEmpty else { return [] }
        var items: [CaseMessageDisplayItem] = []
        items.reserveCapacity(messages.count)
        for index in messages.indices {
            let message = messages[index]
            let previousRole = index > 0 ? messages[index - 1].sender_role : nil
            let nextRole = index + 1 < messages.count ? messages[index + 1].sender_role : nil
            items.append(
                CaseMessageDisplayItem(
                    message: message,
                    isFirstMessage: index == 0,
                    isFirstInRun: previousRole != message.sender_role,
                    isLastInRun: nextRole != message.sender_role
                )
            )
        }
        return items
    }

    private func syncActiveNotificationThread() {
        if isViewingChat && app.session != nil {
            app.notifications.setActiveThread(.caseThread(caseID))
        } else {
            app.notifications.clearActiveThread(ifMatching: .caseThread(caseID))
        }
    }

    private func markCurrentCaseSeen(_ loaded: CaseDetail) {
        app.notifications.markCaseSeen(
            caseID: loaded.caseItem.id,
            updatedAt: loaded.caseItem.updated_at,
            latestIncomingMessageID: loaded.messages.last(where: { $0.sender_role != "student" })?.id
        )
    }
}

private struct CaseChatComposerBar: View {
    let caseID: String
    let initialDraft: String
    let isClosed: Bool
    let isSendingMessage: Bool
    let messageError: String?
    let rateLimitNotice: RateLimitCooldownNotice?
    @Binding var isFocusedExternal: Bool
    let onClearError: () -> Void
    let onValidateSend: (String) -> Bool
    let onSendMessage: (String) async -> Bool
    let onDraftChanged: (String, String) -> Void
    let onPersistFailedDraft: (String, String) -> Void
    let onRequestReopenClosedCase: () -> Void
    let onRequestDeleteClosedCase: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var isComposerFocused: Bool
    @State private var draftMessage: String
    @State private var lastSyncedDraft: String
    @State private var draftSyncTask: Task<Void, Never>?
    @State private var isRestoringFailedDraft = false
    @State private var isComposerVisible = true

    init(
        caseID: String,
        initialDraft: String = "",
        isClosed: Bool,
        isSendingMessage: Bool,
        messageError: String?,
        rateLimitNotice: RateLimitCooldownNotice?,
        isFocusedExternal: Binding<Bool>,
        onClearError: @escaping () -> Void,
        onValidateSend: @escaping (String) -> Bool,
        onSendMessage: @escaping (String) async -> Bool,
        onDraftChanged: @escaping (String, String) -> Void,
        onPersistFailedDraft: @escaping (String, String) -> Void,
        onRequestReopenClosedCase: @escaping () -> Void,
        onRequestDeleteClosedCase: @escaping () -> Void
    ) {
        self.caseID = caseID
        self.initialDraft = initialDraft
        self.isClosed = isClosed
        self.isSendingMessage = isSendingMessage
        self.messageError = messageError
        self.rateLimitNotice = rateLimitNotice
        _isFocusedExternal = isFocusedExternal
        self.onClearError = onClearError
        self.onValidateSend = onValidateSend
        self.onSendMessage = onSendMessage
        self.onDraftChanged = onDraftChanged
        self.onPersistFailedDraft = onPersistFailedDraft
        self.onRequestReopenClosedCase = onRequestReopenClosedCase
        self.onRequestDeleteClosedCase = onRequestDeleteClosedCase
        _draftMessage = State(initialValue: initialDraft)
        _lastSyncedDraft = State(initialValue: initialDraft)
    }

    private func scheduleDebouncedDraftSync(for targetCaseID: String, text: String) {
        draftSyncTask?.cancel()
        draftSyncTask = nil
        guard text != lastSyncedDraft else { return }
        draftSyncTask = Task {
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            if lastSyncedDraft != text {
                lastSyncedDraft = text
                onDraftChanged(targetCaseID, text)
            }
            draftSyncTask = nil
        }
    }

    private func flushDraftSync(for targetCaseID: String, text: String) {
        draftSyncTask?.cancel()
        draftSyncTask = nil
        if lastSyncedDraft != text {
            lastSyncedDraft = text
            onDraftChanged(targetCaseID, text)
        }
    }

    private var canSendDraft: Bool {
        !isClosed
            && !isSendingMessage
            && !draftMessage.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var scalarCount: Int {
        draftMessage.utf8.count >= 3200 ? draftMessage.unicodeScalars.count : 0
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let messageError, !isClosed {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusCritical,
                    text: messageError,
                    onDismiss: onClearError
                )
                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }

            if let rateLimitNotice, !isClosed {
                RateLimitCountdownBanner(notice: rateLimitNotice)
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }

            if !isClosed {
                if !isComposerFocused || scalarCount >= 3200 {
                    HStack(alignment: .center, spacing: 8) {
                        if !isComposerFocused {
                            Button {
                                let snippet = "Mình muốn gặp trực tiếp"
                                let trimmed = draftMessage.trimmingCharacters(in: .whitespacesAndNewlines)
                                if trimmed.isEmpty {
                                    draftMessage = snippet
                                } else if !trimmed.localizedCaseInsensitiveContains(snippet) {
                                    draftMessage = "\(draftMessage)\n\(snippet)"
                                }
                                isComposerFocused = true
                            } label: {
                                Label("Mình muốn gặp trực tiếp", systemImage: "person.2.fill")
                                    .font(AppTheme.detailSemibold)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 7)
                                    .background(AppTheme.accentText.opacity(0.12), in: Capsule())
                                    .foregroundStyle(AppTheme.accentText)
                                    .frame(minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(CardPressButtonStyle())
                            .disabled(isSendingMessage)
                            .accessibilityHint("Điền sẵn tin nhắn yêu cầu gặp trực tiếp vào ô soạn tin")
                        }

                        Spacer(minLength: 0)

                        if scalarCount >= 3200 {
                            Text("\(scalarCount)/4000")
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(scalarCount >= 3800 ? AppTheme.statusWarning : .secondary)
                        }
                    }
                }

                HStack(alignment: .bottom, spacing: 10) {
                    TextField(
                        "Nhắn ẩn danh…",
                        text: $draftMessage,
                        axis: .vertical
                    )
                    .lineLimit(1...4)
                    .focused($isComposerFocused)
                    .accessibilityLabel("Soạn tin nhắn ẩn danh")
                    .padding(.horizontal, 16)
                    .padding(.vertical, 11)
                    .frame(minHeight: 46)
                    .background(Color(.secondarySystemFill), in: RoundedRectangle(cornerRadius: 22, style: .continuous))
                    .onChange(of: draftMessage) { _, newValue in
                        if isRestoringFailedDraft {
                            isRestoringFailedDraft = false
                        } else if messageError != nil {
                            onClearError()
                        }
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 4000)
                        if capped != newValue {
                            draftMessage = capped
                            return
                        }
                        scheduleDebouncedDraftSync(for: caseID, text: capped)
                    }

                    Button {
                        let text = draftMessage
                        guard onValidateSend(text) else { return }
                        let sentCaseID = caseID
                        draftMessage = ""
                        flushDraftSync(for: sentCaseID, text: "")
                        Task {
                            let sent = await onSendMessage(text)
                            if !sent {
                                if isComposerVisible && caseID == sentCaseID {
                                    isRestoringFailedDraft = true
                                    let restored: String
                                    if draftMessage.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                        restored = text
                                    } else {
                                        restored = "\(text)\n\(draftMessage)"
                                    }
                                    draftMessage = restored
                                    flushDraftSync(for: sentCaseID, text: restored)
                                } else {
                                    onPersistFailedDraft(sentCaseID, text)
                                }
                            }
                        }
                    } label: {
                        Group {
                            if isSendingMessage {
                                ProgressView()
                                    .tint(.white)
                                    .accessibilityHidden(true)
                            } else {
                                Image(systemName: "arrow.up")
                                    .font(.body.weight(.semibold))
                                    .foregroundStyle(.white)
                            }
                        }
                        .frame(width: 38, height: 38)
                        .background(AppTheme.prominentAccentFill, in: Circle())
                        .opacity(canSendDraft || isSendingMessage ? 1 : 0.35)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(CardPressButtonStyle(pressedScale: 0.92))
                    .disabled(!canSendDraft)
                    .accessibilityLabel("Gửi tin nhắn")
                }
            } else {
                VStack(alignment: .leading, spacing: 10) {
                    Button {
                        isComposerFocused = false
                        onRequestReopenClosedCase()
                    } label: {
                        Label("Chuyện vẫn tiếp diễn", systemImage: "arrow.uturn.backward.circle.fill")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.white)
                            .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                            .padding(.horizontal, 16)
                            .background(AppTheme.prominentAccentFill, in: Capsule())
                    }
                    .buttonStyle(CardPressButtonStyle(pressedScale: 0.97))

                    if dynamicTypeSize.isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 6) {
                            closedCaseNoticeText
                            deleteClosedCaseButton
                        }
                    } else {
                        HStack(spacing: 12) {
                            closedCaseNoticeText
                            Spacer(minLength: 8)
                            deleteClosedCaseButton
                        }
                    }
                }
            }
        }
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.vertical, 12)
        .frame(maxWidth: AppLayout.readingMaxWidth)
        .frame(maxWidth: .infinity)
        .background(AppTheme.canvasBackground)
        .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: rateLimitNotice != nil)
        .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: messageError != nil)
        .onChange(of: isComposerFocused) { _, focused in
            if isFocusedExternal != focused {
                isFocusedExternal = focused
            }
        }
        .onChange(of: isFocusedExternal) { _, focused in
            if !focused && isComposerFocused {
                isComposerFocused = false
            }
        }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase != .active {
                flushDraftSync(for: caseID, text: draftMessage)
            }
        }
        .onAppear {
            isComposerVisible = true
        }
        .onDisappear {
            isComposerVisible = false
            flushDraftSync(for: caseID, text: draftMessage)
        }
        .onChange(of: caseID) { oldCaseID, newCaseID in
            guard oldCaseID != newCaseID else { return }
            flushDraftSync(for: oldCaseID, text: draftMessage)
            isRestoringFailedDraft = false
            draftMessage = initialDraft
            lastSyncedDraft = initialDraft
        }
    }

    private var closedCaseNoticeText: some View {
        Text("Hồ sơ đã đóng.")
            .font(AppTheme.detail)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var deleteClosedCaseButton: some View {
        Button(role: .destructive) {
            isComposerFocused = false
            onRequestDeleteClosedCase()
        } label: {
            Label("Xóa hồ sơ", systemImage: "trash")
                .font(AppTheme.detailSemibold)
                .foregroundStyle(AppTheme.laneRed)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

private struct CloseCaseSheet: View {
    let caseCode: String
    let onConfirmClose: (String) async throws -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.dismiss) private var dismiss
    @FocusState private var isNoteFocused: Bool

    @State private var closeNote = ""
    @State private var isClosing = false
    @State private var errorMessage: String?

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text("Sau khi đóng\(caseCode.isEmpty ? "" : " \(caseCode)"), bạn vẫn xem lại được nhưng không nhắn thêm được.")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                    VStack(alignment: .leading, spacing: 8) {
                        Text("Ghi chú (tùy chọn)")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.secondary)

                        TextField(
                            "Ví dụ: Sự việc đã ổn",
                            text: $closeNote,
                            axis: .vertical
                        )
                        .lineLimit(2...5)
                        .focused($isNoteFocused)
                        .disabled(isClosing)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .appInputField(isFocused: isNoteFocused, cornerRadius: 14)
                        .onChange(of: closeNote) { _, newValue in
                            errorMessage = nil
                            let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 500)
                            if capped != newValue {
                                closeNote = capped
                            }
                        }

                        let remaining = 500 - closeNote.unicodeScalars.count
                        if remaining <= 60 {
                            Text("Còn \(max(0, remaining)) ký tự")
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    }

                    if let errorMessage {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: errorMessage
                        )
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 20)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .bottom) {
                Button {
                    Task { await confirmClose() }
                } label: {
                    HStack(spacing: 8) {
                        if isClosing {
                            ProgressView()
                                .tint(.white)
                                .accessibilityHidden(true)
                        } else {
                            Image(systemName: "checkmark.circle.fill")
                                .accessibilityHidden(true)
                        }
                        Text(isClosing ? "Đang đóng…" : "Đóng hồ sơ")
                            .font(AppTheme.action)
                    }
                    .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                    .appButtonContentPadding()
                }
                .appProminentCapsuleButton(
                    reduceTransparency: reduceTransparency,
                    increasedContrast: contrast == .increased
                )
                .disabled(isClosing)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 12)
                .padding(.bottom, 14)
                .background(.bar)
                .overlay(alignment: .top) { Divider() }
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Đóng hồ sơ?")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Hủy", systemImage: "xmark")
                    }
                    .disabled(isClosing)
                }
            }
        }
        .interactiveDismissDisabled(isClosing)
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }

    private func confirmClose() async {
        guard !isClosing else { return }
        isNoteFocused = false
        isClosing = true
        errorMessage = nil
        defer { isClosing = false }
        do {
            try await onConfirmClose(closeNote)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

private struct ReopenCaseSheet: View {
    let caseCode: String
    let onConfirmReopen: (String, Bool) async throws -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.dismiss) private var dismiss
    @FocusState private var isNoteFocused: Bool

    @State private var reopenNote = ""
    @State private var imminentDanger = false
    @State private var isReopening = false
    @State private var errorMessage: String?

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text("Mở lại\(caseCode.isEmpty ? "" : " \(caseCode)") để tiếp tục trao đổi và gửi thêm bằng chứng.")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                    Toggle(isOn: $imminentDanger) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Đang gặp nguy hiểm lúc này?")
                                .font(AppTheme.bodyMedium)
                                .foregroundStyle(.primary)
                            Text("Chuyển lên mức Khẩn cấp")
                                .font(AppTheme.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .tint(AppTheme.laneRed)
                    .disabled(isReopening)
                    .padding(.vertical, 4)

                    Divider()

                    VStack(alignment: .leading, spacing: 8) {
                        Text("Chuyện gì đang xảy ra? (tùy chọn)")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.secondary)

                        TextField(
                            "Mô tả ngắn…",
                            text: $reopenNote,
                            axis: .vertical
                        )
                        .lineLimit(3...6)
                        .focused($isNoteFocused)
                        .disabled(isReopening)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .appInputField(isFocused: isNoteFocused, cornerRadius: 14)
                        .onChange(of: reopenNote) { _, newValue in
                            errorMessage = nil
                            let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 4000)
                            if capped != newValue {
                                reopenNote = capped
                            }
                        }

                        let remaining = 4000 - reopenNote.unicodeScalars.count
                        if remaining <= 400 {
                            Text("Còn \(max(0, remaining)) ký tự")
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    }

                    if let errorMessage {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: errorMessage
                        )
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 20)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .bottom) {
                Button {
                    Task { await confirmReopen() }
                } label: {
                    HStack(spacing: 8) {
                        if isReopening {
                            ProgressView()
                                .tint(.white)
                                .accessibilityHidden(true)
                        } else {
                            Image(systemName: "arrow.uturn.backward.circle.fill")
                                .accessibilityHidden(true)
                        }
                        Text(isReopening ? "Đang mở lại…" : "Mở lại hồ sơ")
                            .font(AppTheme.action)
                    }
                    .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                    .appButtonContentPadding()
                }
                .appProminentCapsuleButton(
                    tint: imminentDanger ? AppTheme.prominentRedFill : AppTheme.prominentAccentFill,
                    reduceTransparency: reduceTransparency,
                    increasedContrast: contrast == .increased
                )
                .disabled(isReopening)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 12)
                .padding(.bottom, 14)
                .background(.bar)
                .overlay(alignment: .top) { Divider() }
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Chuyện vẫn tiếp diễn?")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Hủy", systemImage: "xmark")
                    }
                    .disabled(isReopening)
                }
            }
        }
        .interactiveDismissDisabled(isReopening)
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }

    private func confirmReopen() async {
        guard !isReopening else { return }
        isNoteFocused = false
        isReopening = true
        errorMessage = nil
        defer { isReopening = false }
        do {
            try await onConfirmReopen(reopenNote, imminentDanger)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

private struct DeleteCaseSheet: View {
    let caseCode: String
    let onConfirmDelete: (String) async throws -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.dismiss) private var dismiss
    @FocusState private var isCodeFieldFocused: Bool

    @State private var typedCaseCode = ""
    @State private var isDeleting = false
    @State private var errorMessage: String?

    private var expectedCode: String {
        caseCode.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var isCodeMatched: Bool {
        !expectedCode.isEmpty
            && typedCaseCode.trimmingCharacters(in: .whitespacesAndNewlines).uppercased() == expectedCode.uppercased()
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text("Xóa vĩnh viễn hồ sơ, tin nhắn và bằng chứng. Không thể khôi phục.")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                    Divider()

                    VStack(alignment: .leading, spacing: 8) {
                        let promptLabel = Text("Nhập lại mã")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.secondary)
                        let codeLabel = Text(expectedCode)
                            .font(AppTheme.bodySemibold.monospacedDigit())
                            .foregroundStyle(.primary)
                            .accessibilityLabel("Mã hồ sơ \(expectedCode)")

                        if dynamicTypeSize.isAccessibilitySize {
                            VStack(alignment: .leading, spacing: 4) {
                                promptLabel
                                codeLabel
                            }
                        } else {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                promptLabel
                                codeLabel
                            }
                        }

                        TextField(expectedCode, text: $typedCaseCode)
                            .font(AppTheme.body.monospacedDigit())
                            .textInputAutocapitalization(.characters)
                            .autocorrectionDisabled(true)
                            .submitLabel(.done)
                            .focused($isCodeFieldFocused)
                            .disabled(isDeleting)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)
                            .appInputField(isFocused: isCodeFieldFocused, cornerRadius: 14)
                            .onChange(of: typedCaseCode) { _, newValue in
                                errorMessage = nil
                                let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 64)
                                if capped != newValue {
                                    typedCaseCode = capped
                                }
                            }
                            .onSubmit {
                                if isCodeMatched && !isDeleting {
                                    Task { await confirmDelete() }
                                }
                            }

                        if isCodeMatched {
                            Label("Mã khớp", systemImage: "checkmark.circle.fill")
                                .font(AppTheme.captionSemibold)
                                .foregroundStyle(AppTheme.laneGreen)
                        } else if !typedCaseCode.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                            Text("Chưa khớp \(expectedCode)")
                                .font(AppTheme.caption)
                                .foregroundStyle(.secondary)
                        }
                    }

                    if let errorMessage {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: errorMessage
                        )
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 20)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .bottom) {
                Button(role: .destructive) {
                    Task { await confirmDelete() }
                } label: {
                    HStack(spacing: 8) {
                        if isDeleting {
                            ProgressView()
                                .tint(.white)
                                .accessibilityHidden(true)
                        } else {
                            Image(systemName: "trash.fill")
                                .accessibilityHidden(true)
                        }
                        Text(isDeleting ? "Đang xóa…" : "Xóa vĩnh viễn")
                            .font(AppTheme.action)
                    }
                    .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                    .appButtonContentPadding()
                }
                .appProminentCapsuleButton(
                    tint: AppTheme.prominentRedFill,
                    reduceTransparency: reduceTransparency,
                    increasedContrast: contrast == .increased
                )
                .disabled(!isCodeMatched || isDeleting)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 12)
                .padding(.bottom, 14)
                .background(.bar)
                .overlay(alignment: .top) { Divider() }
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Xóa hồ sơ?")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Hủy", systemImage: "xmark")
                    }
                    .disabled(isDeleting)
                }
            }
        }
        .interactiveDismissDisabled(isDeleting)
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }

    private func confirmDelete() async {
        guard isCodeMatched, !isDeleting else { return }
        isCodeFieldFocused = false
        isDeleting = true
        errorMessage = nil
        defer { isDeleting = false }
        do {
            try await onConfirmDelete(typedCaseCode.trimmingCharacters(in: .whitespacesAndNewlines))
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

private struct CaseAttachmentRow: View {
    let attachment: CaseAttachment
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @ScaledMetric(relativeTo: .body) private var mediaIconWidth: CGFloat = 22

    private var isWithheldFromServer: Bool {
        (attachment.file_path ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var normalizedMime: String {
        (attachment.mime_type ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    private var mediaSymbol: String {
        if normalizedMime.hasPrefix("image/") { return "photo.fill" }
        if normalizedMime.hasPrefix("video/") { return "video.fill" }
        if normalizedMime == "application/pdf" { return "doc.richtext.fill" }
        return "doc.fill"
    }

    private var mediaTint: Color {
        if attachment.isSensitiveUnder18 { return AppTheme.laneRed }
        if normalizedMime == "application/pdf" { return AppTheme.laneOrange }
        return AppTheme.accentText
    }

    private var displayMediaKind: String {
        if normalizedMime.hasPrefix("image/") { return "Ảnh" }
        if normalizedMime.hasPrefix("video/") { return "Video" }
        if normalizedMime == "application/pdf" { return "Gói PDF" }
        return "Tệp"
    }

    private var displayNote: String? {
        let trimmed = attachment.metadata_note?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return trimmed.isEmpty ? nil : trimmed
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 6) {
                    attachmentHeaderLead
                    attachmentStatusLabel
                }
            } else {
                HStack(alignment: .center, spacing: 10) {
                    attachmentHeaderLead
                    Spacer(minLength: 8)
                    attachmentStatusLabel
                }
            }

            if let displayNote {
                Text(displayNote)
                    .font(AppTheme.detail)
                    .foregroundStyle(.primary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private var attachmentHeaderLead: some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: mediaSymbol)
                .font(.body.weight(.semibold))
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(mediaTint)
                .frame(minWidth: mediaIconWidth)
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 1) {
                Text(displayMediaKind)
                    .font(AppTheme.detailSemibold)
                    .fixedSize(horizontal: false, vertical: true)
                Text(CaseTextFormat.shortTimestamp(attachment.created_at))
                    .font(AppTheme.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    @ViewBuilder
    private var attachmentStatusLabel: some View {
        if attachment.isSensitiveUnder18 {
            Text("Chỉ lưu mã")
                .font(AppTheme.captionSemibold)
                .foregroundStyle(AppTheme.laneRed)
        } else if isWithheldFromServer {
            Text("Chỉ lưu mã")
                .font(AppTheme.captionSemibold)
                .foregroundStyle(AppTheme.statusInfo)
        } else {
            Text("Đã lưu")
                .font(AppTheme.captionSemibold)
                .foregroundStyle(AppTheme.laneGreen)
        }
    }
}

private struct CaseMessageBubble: View, Equatable {
    let message: CaseMessage
    let isFirstInRun: Bool
    let isLastInRun: Bool
    var onCopy: () -> Void = {}

    nonisolated static func == (lhs: CaseMessageBubble, rhs: CaseMessageBubble) -> Bool {
        lhs.message == rhs.message
            && lhs.isFirstInRun == rhs.isFirstInRun
            && lhs.isLastInRun == rhs.isLastInRun
    }

    private var isStudent: Bool {
        message.sender_role == "student"
    }

    private var bubbleShape: UnevenRoundedRectangle {
        let full: CGFloat = 18
        let tight: CGFloat = 5
        if isStudent {
            return UnevenRoundedRectangle(
                topLeadingRadius: full,
                bottomLeadingRadius: full,
                bottomTrailingRadius: isLastInRun ? full : tight,
                topTrailingRadius: isFirstInRun ? full : tight,
                style: .continuous
            )
        }
        return UnevenRoundedRectangle(
            topLeadingRadius: isFirstInRun ? full : tight,
            bottomLeadingRadius: isLastInRun ? full : tight,
            bottomTrailingRadius: full,
            topTrailingRadius: full,
            style: .continuous
        )
    }

    var body: some View {
        let formattedTimestamp = CaseTextFormat.shortTimestamp(message.created_at)

        VStack(alignment: isStudent ? .trailing : .leading, spacing: 4) {
            if !isStudent && isFirstInRun {
                Text(CaseTextFormat.roleDisplayName(message.sender_role))
                    .font(AppTheme.captionSemibold)
                    .foregroundStyle(.secondary)
                    .padding(.leading, 4)
            }

            HStack {
                if isStudent {
                    Spacer(minLength: 48)
                }

                Text(message.body)
                    .font(AppTheme.body)
                    .lineSpacing(3)
                    .foregroundStyle(isStudent ? .white : .primary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 11)
                    .background(
                        isStudent ? AppTheme.prominentAccentFill : Color(.secondarySystemFill),
                        in: bubbleShape
                    )
                    .contextMenu {
                        Button(action: onCopy) {
                            Label("Sao chép", systemImage: "doc.on.doc")
                        }
                    }

                if !isStudent {
                    Spacer(minLength: 48)
                }
            }

            if isLastInRun {
                Text(formattedTimestamp)
                    .font(AppTheme.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 4)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(CaseTextFormat.roleDisplayName(message.sender_role)), \(formattedTimestamp): \(message.body)")
        .accessibilityAction(named: "Sao chép", onCopy)
    }
}
