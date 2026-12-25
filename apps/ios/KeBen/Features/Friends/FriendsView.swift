import SwiftUI

struct ScrollBottomMetrics: Equatable {
    let isNearLatest: Bool
    let boundsHeight: CGFloat
}

enum FriendDestination: Hashable, Sendable {
    case companion
    case friend(String)
}

struct FriendsView: View {
    var app: AppState
    var vault: EvidenceVaultStore
    var isTabVisible: Bool
    @Binding var pendingOpenDestination: FriendDestination?
    @Binding var pendingWHO5Handoff: WHO5ChatHandoff?
    var onOpenSettings: () -> Void = {}
    var onOpenProfile: () -> Void = {}
    var onTriggerRedReport: () -> Void = {}
    var onOpenReport: (_ prefilledDraft: String) -> Void = { _ in }
    var onOpenCases: () -> Void = {}

    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    @State private var showsPasscodeSheet = false
    @State private var hasAutoPromptedCurrentVisit = false
    @State private var isAuthenticatingBiometrics = false

    @State private var navigationPath: [FriendDestination] = []
    @State private var companionSession = CompanionSessionState()
    @State private var friendChatDrafts: [String: String] = [:]
    @State private var resumeDestinationAfterUnlock: FriendDestination?
    @State private var isManualLockInProgress = false
    @State private var pendingRemoveRequest: (entry: FriendEntry, isIncoming: Bool)?
    @State private var friends: [FriendEntry] = []
    @State private var incomingRequests: [FriendEntry] = []
    @State private var outgoingRequests: [FriendEntry] = []
    @State private var acceptedFriends: [FriendEntry] = []
    @State private var isLoadingFriends = false
    @State private var hasLoadedOnce = false
    @State private var loadError: String?
    @State private var actionError: String?
    @State private var actionFeedback: String?
    @State private var acceptedToast: StatusToast?
    @State private var mutatingFriendshipIDs: Set<String> = []
    @State private var mutationEpoch = 0
    @State private var loadGeneration = 0
    @State private var searchResetToken = 0
    @State private var lastFriendSyncEvent: FriendSyncEvent?
    @State private var lastRealtimeSequence = 0
    @State private var hasInitializedRealtimeSequence = false
    @State private var parsedDateByTimestamp: [String: Date] = [:]
    @State private var relativeTimeByFriendshipID: [String: String] = [:]
    @State private var needsRefreshOnReturn = false
    @State private var upsertedEpochByFriendshipID: [String: Int] = [:]
    @State private var removedEpochByFriendshipID: [String: Int] = [:]

    private struct FriendsPollKey: Equatable {
        let userID: String?
        let isActive: Bool
        let isRealtimeConnected: Bool
    }

    private var isStudentAccount: Bool {
        (app.session?.role ?? "student") == "student"
    }

    private var isUnlocked: Bool {
        app.isPasscodeUnlocked
    }

    private var hasSharedPasscode: Bool {
        (app.session?.hasPasscode ?? false) || vault.hasSharedPasscode
    }

    private var canUnlockWithBiometrics: Bool {
        vault.hasSharedPasscode && vault.canUseBiometrics
    }

    private var companionNickname: String {
        app.session?.prefs.effectiveAINickname ?? UserPreferences().effectiveAINickname
    }

    var body: some View {
        applySheetsAndDialogs(
            to: applyLifecycleModifiers(to: friendsNavigationStack)
        )
    }

    private var friendsNavigationStack: some View {
        NavigationStack(path: $navigationPath) {
            Group {
                if let session = app.session, session.role != "student" {
                    nonStudentNotice(role: session.role)
                } else if isUnlocked {
                    unlockedContent
                        .transition(.opacity)
                } else {
                    lockedContent
                        .transition(.opacity)
                }
            }
            .animation(
                AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion),
                value: isUnlocked
            )
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Bạn bè")
            .navigationBarTitleDisplayMode(.large)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        AppTheme.dismissKeyboard()
                        onOpenSettings()
                    } label: {
                        Label("Cài đặt", systemImage: "gearshape")
                    }
                }

                if isStudentAccount && isUnlocked {
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        Button {
                            lockFriends(resetAutoPrompt: false)
                        } label: {
                            Label("Khóa", systemImage: "lock.fill")
                        }
                        .accessibilityLabel("Khóa mục Bạn bè")

                        Button {
                            AppTheme.dismissKeyboard()
                            onOpenProfile()
                        } label: {
                            Label("Hồ sơ của bạn", systemImage: "person.crop.circle")
                        }
                        .accessibilityLabel("Hồ sơ của bạn")
                    }
                }
            }
            .navigationDestination(for: FriendDestination.self) { destination in
                switch destination {
                case .companion:
                    CompanionView(
                        app: app,
                        sessionState: companionSession,
                        isTabVisible: isTabVisible && isUnlocked,
                        pendingWHO5Handoff: $pendingWHO5Handoff,
                        onTriggerRedReport: onTriggerRedReport,
                        onOpenReport: onOpenReport,
                        onOpenCases: onOpenCases
                    )
                case .friend(let friendshipID):
                    FriendChatView(
                        app: app,
                        friendshipID: friendshipID,
                        initialFriend: friends.first(where: { $0.friendship_id == friendshipID }),
                        initialDraft: friendChatDrafts[friendshipID] ?? "",
                        isTabVisible: isTabVisible && isUnlocked,
                        onDraftChanged: { targetFriendshipID, updatedDraft in
                            guard app.session != nil,
                                  !isManualLockInProgress,
                                  !(app.lastLockWasManual && !isUnlocked) else {
                                return
                            }
                            if updatedDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                friendChatDrafts.removeValue(forKey: targetFriendshipID)
                            } else {
                                friendChatDrafts[targetFriendshipID] = updatedDraft
                            }
                        },
                        onFriendUpdated: { updated in
                            upsertFriend(updated)
                        },
                        onUnfriended: { removedID in
                            guard isUnlocked else { return }
                            friendChatDrafts.removeValue(forKey: removedID)
                            removeFriend(id: removedID)
                            actionFeedback = "Đã hủy kết bạn."
                        }
                    )
                    .id(friendshipID)
                }
            }
        }
    }

    private func applyLifecycleModifiers<Content: View>(to content: Content) -> some View {
        content
            .onAppear {
                if !hasInitializedRealtimeSequence {
                    hasInitializedRealtimeSequence = true
                    lastRealtimeSequence = app.friendRealtime.eventSequence
                } else {
                    consumeRealtimeFriendEvents()
                }
                refreshFriendRelativeTimes()
                if isUnlocked {
                    consumePendingOrResumedDestinationIfReady()
                    if !hasLoadedOnce && !isLoadingFriends {
                        Task { await loadFriends(showSpinner: friends.isEmpty) }
                    }
                } else {
                    promptPasscodeIfNeeded()
                }
            }
            .onChange(of: isTabVisible) { _, visible in
                if visible {
                    if isUnlocked {
                        consumePendingOrResumedDestinationIfReady()
                        if !hasLoadedOnce && !isLoadingFriends {
                            Task { await loadFriends(showSpinner: friends.isEmpty) }
                        }
                    } else {
                        promptPasscodeIfNeeded()
                    }
                } else {
                    AppTheme.dismissKeyboard()
                    acceptedToast = nil
                    showsPasscodeSheet = false
                    hasAutoPromptedCurrentVisit = false
                    if !isUnlocked {
                        pendingOpenDestination = nil
                        pendingWHO5Handoff = nil
                    }
                }
            }
            .onChange(of: app.isPasscodeUnlocked) { _, unlocked in
                if unlocked {
                    showsPasscodeSheet = false
                    if isTabVisible {
                        consumePendingOrResumedDestinationIfReady()
                        if !hasLoadedOnce && !isLoadingFriends {
                            Task { await loadFriends(showSpinner: friends.isEmpty) }
                        }
                    }
                } else {
                    if !isManualLockInProgress && !app.lastLockWasManual && app.session != nil {
                        if let activeDestination = navigationPath.last {
                            resumeDestinationAfterUnlock = activeDestination
                        }
                        clearUnlockedFriendsState(resetAutoPrompt: !isTabVisible)
                    } else {
                        resumeDestinationAfterUnlock = nil
                        pendingWHO5Handoff = nil
                        companionSession.reset()
                        friendChatDrafts.removeAll()
                        clearUnlockedFriendsState(resetAutoPrompt: !isTabVisible)
                    }
                }
            }
            .onChange(of: scenePhase) { _, newPhase in
                if newPhase != .active {
                    AppTheme.dismissKeyboard()
                } else {
                    refreshFriendRelativeTimes()
                    if !isUnlocked {
                        if pendingOpenDestination != nil,
                           isTabVisible,
                           isStudentAccount,
                           app.session != nil {
                            Task { await requestUnlock() }
                        } else {
                            promptPasscodeIfNeeded()
                        }
                    }
                }
            }
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.significantTimeChangeNotification)) { _ in
                refreshFriendRelativeTimes()
            }
            .onChange(of: app.session?.userID) { oldUserID, newUserID in
                if oldUserID != newUserID {
                    resumeDestinationAfterUnlock = nil
                    companionSession.reset()
                    friendChatDrafts.removeAll()
                    lastRealtimeSequence = app.friendRealtime.eventSequence
                    hasInitializedRealtimeSequence = false
                    clearUnlockedFriendsState(resetAutoPrompt: true)
                    pendingOpenDestination = nil
                    pendingWHO5Handoff = nil
                }
            }
            .onChange(of: pendingOpenDestination) { _, newValue in
                if isUnlocked {
                    consumePendingOrResumedDestinationIfReady()
                } else if newValue != nil,
                          isTabVisible,
                          isStudentAccount,
                          app.session != nil,
                          scenePhase == .active {
                    Task { await requestUnlock() }
                }
            }
            .onChange(of: app.friendsRefreshNonce) { _, _ in
                if isUnlocked && isStudentAccount {
                    Task { await loadFriends(showSpinner: false) }
                }
            }
            .onChange(of: navigationPath) { _, newPath in
                if newPath.isEmpty,
                   isUnlocked,
                   isStudentAccount,
                   (!hasLoadedOnce || needsRefreshOnReturn || !app.friendRealtime.isConnected) {
                    needsRefreshOnReturn = false
                    Task { await loadFriends(showSpinner: friends.isEmpty && !hasLoadedOnce) }
                }
            }
            .onChange(of: app.friendRealtime.eventSequence) { _, _ in
                consumeRealtimeFriendEvents()
            }
            .onChange(of: app.friendRealtime.reconnectNonce) { _, _ in
                guard isUnlocked, isStudentAccount else { return }
                if navigationPath.isEmpty {
                    guard hasLoadedOnce else { return }
                    needsRefreshOnReturn = false
                    Task { await loadFriends(showSpinner: false, isBackgroundPoll: true) }
                } else {
                    needsRefreshOnReturn = true
                }
            }
            .task(id: FriendsPollKey(
                userID: app.session?.userID,
                isActive: isUnlocked
                    && isTabVisible
                    && scenePhase == .active
                    && isStudentAccount
                    && navigationPath.isEmpty,
                isRealtimeConnected: app.friendRealtime.isConnected
            )) {
                await runFriendsFallbackPolling()
            }
    }

    private func runFriendsFallbackPolling() async {
        guard isUnlocked,
              isTabVisible,
              scenePhase == .active,
              isStudentAccount,
              navigationPath.isEmpty,
              !app.friendRealtime.isConnected,
              app.session?.userID != nil else {
            return
        }
        var consecutiveErrors = 0
        while !Task.isCancelled {
            let baseSeconds = consecutiveErrors == 0 ? 10.0 : min(60.0, 10.0 * Double(1 << min(consecutiveErrors, 3)))
            let jitteredSeconds = baseSeconds * Double.random(in: 0.85...1.15)
            try? await Task.sleep(for: .seconds(jitteredSeconds))
            guard !Task.isCancelled,
                  isUnlocked,
                  isTabVisible,
                  scenePhase == .active,
                  isStudentAccount,
                  navigationPath.isEmpty,
                  !app.friendRealtime.isConnected else {
                break
            }
            if isLoadingFriends { continue }
            let succeeded = await loadFriends(showSpinner: false, isBackgroundPoll: true)
            consecutiveErrors = succeeded ? 0 : min(consecutiveErrors + 1, 4)
        }
    }

    private func applySheetsAndDialogs<Content: View>(to content: Content) -> some View {
        content
            .sheet(isPresented: $showsPasscodeSheet) {
                PasscodeSheet(
                    app: app,
                    vault: vault,
                    mode: hasSharedPasscode ? .unlock : .setup,
                    reason: "Nhập mã 4 số để mở Bạn bè.",
                    biometricReason: "Mở khóa mục Bạn bè, AI đồng hành và tin nhắn riêng tư."
                ) {
                    handleUnlocked()
                }
            }
            .confirmationDialog(
                pendingRemoveRequest?.isIncoming == true
                    ? "Từ chối lời mời của \(pendingRemoveRequest?.entry.display_name ?? "")?"
                    : "Hủy lời mời đã gửi cho \(pendingRemoveRequest?.entry.display_name ?? "")?",
                isPresented: Binding(
                    get: { pendingRemoveRequest != nil },
                    set: { if !$0 { pendingRemoveRequest = nil } }
                ),
                titleVisibility: .visible
            ) {
                if let pending = pendingRemoveRequest {
                    Button(
                        pending.isIncoming ? "Từ chối lời mời" : "Hủy lời mời",
                        role: .destructive
                    ) {
                        pendingRemoveRequest = nil
                        let feedback = pending.isIncoming
                            ? "Đã từ chối lời mời kết bạn."
                            : "Đã hủy lời mời kết bạn."
                        Task { await removeFriendship(pending.entry, feedback: feedback) }
                    }
                }
                Button("Giữ lại", role: .cancel) {
                    pendingRemoveRequest = nil
                }
            } message: {
                Text(
                    pendingRemoveRequest?.isIncoming == true
                        ? "Bạn sẽ cần mã kết bạn của người này nếu muốn kết bạn lại sau."
                        : "Người nhận sẽ không còn thấy lời mời này và bạn sẽ cần mã kết bạn để gửi lại."
                )
            }
    }

    private var lockedContent: some View {
        GeometryReader { viewport in
            ScrollView {
                VStack(spacing: 20) {
                    ShieldPose(.privacy, size: 84)

                    VStack(spacing: 6) {
                        Text("Bạn bè đang khóa")
                            .font(AppTheme.title)
                            .multilineTextAlignment(.center)
                            .accessibilityAddTraits(.isHeader)

                        Text(
                            hasSharedPasscode
                                ? "Nhập mã 4 số để mở trò chuyện."
                                : "Tạo mã 4 số để bảo vệ trò chuyện."
                        )
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                    }

                    if resumeDestinationAfterUnlock != nil {
                        NoticeBanner(
                            symbol: "arrow.uturn.backward.circle.fill",
                            tint: AppTheme.statusInfo,
                            text: "Phiên trước đang giữ tạm. Mở khóa để quay lại."
                        )
                    }

                    VStack(spacing: 10) {
                        Button {
                            showsPasscodeSheet = true
                        } label: {
                            Label(
                                hasSharedPasscode ? "Nhập mã 4 số" : "Tạo mã 4 số",
                                systemImage: "key.fill"
                            )
                            .font(AppTheme.action)
                            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                        }
                        .appProminentCapsuleButton(
                            tint: AppTheme.prominentAccentFill,
                            reduceTransparency: reduceTransparency,
                            increasedContrast: contrast == .increased
                        )

                        if canUnlockWithBiometrics {
                            Button {
                                Task { await unlockWithBiometrics() }
                            } label: {
                                HStack(spacing: 8) {
                                    if isAuthenticatingBiometrics {
                                        ProgressView()
                                            .accessibilityHidden(true)
                                    } else {
                                        Image(systemName: vault.biometrySymbol)
                                            .accessibilityHidden(true)
                                    }
                                    Text("Mở bằng \(vault.biometryLabel)")
                                        .font(AppTheme.detailSemibold)
                                }
                                .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .disabled(isAuthenticatingBiometrics)
                        }
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 24)
                .frame(maxWidth: 460)
                .frame(maxWidth: .infinity, minHeight: viewport.size.height, alignment: .center)
            }
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private var unlockedContent: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: AppLayout.sectionSpacing) {
                FriendsInlineSearchSection(
                    app: app,
                    isUnlocked: isUnlocked,
                    isStudentAccount: isStudentAccount,
                    resetToken: searchResetToken,
                    lastFriendEvent: lastFriendSyncEvent,
                    onActionFeedback: { feedback in
                        actionFeedback = feedback
                    },
                    onUpsertFriend: { entry in
                        upsertFriend(entry)
                    },
                    onRemoveFriend: { removedID in
                        removeFriend(id: removedID)
                    },
                    onOpenChat: { friendshipID in
                        openChat(friendshipID: friendshipID)
                    }
                )

                if let actionFeedback {
                    NoticeBanner(
                        symbol: "checkmark.circle.fill",
                        tint: AppTheme.statusPositive,
                        text: actionFeedback,
                        onDismiss: {
                            self.actionFeedback = nil
                        }
                    )
                    .transition(AppTheme.feedbackAppearance)
                }

                if let actionError {
                    NoticeBanner(
                        symbol: "exclamationmark.triangle.fill",
                        tint: AppTheme.statusCritical,
                        text: actionError,
                        onDismiss: {
                            self.actionError = nil
                        }
                    )
                    .transition(AppTheme.feedbackAppearance)
                }

                if let loadError {
                    VStack(alignment: .leading, spacing: 10) {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusWarning,
                            text: loadError
                        )
                        Button {
                            Task { await loadFriends(showSpinner: true) }
                        } label: {
                            Label("Thử lại", systemImage: "arrow.clockwise")
                                .font(AppTheme.detailSemibold)
                                .frame(minHeight: 44)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                    }
                }

                if !incomingRequests.isEmpty {
                    incomingRequestsSection
                    Divider()
                }

                if !outgoingRequests.isEmpty {
                    outgoingRequestsSection
                    Divider()
                }

                conversationsSection
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.top, AppLayout.pageTop)
            .padding(.bottom, AppLayout.pageBottom)
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
            .onTapGesture {
                AppTheme.dismissKeyboard()
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .scrollBounceBehavior(.always)
        .overlay(alignment: .bottom) {
            if let acceptedToast {
                friendshipToast(acceptedToast)
                    .id(acceptedToast.id)
                    .transition(.opacity)
            }
        }
        .shieldConfetti()
        .onDisappear { acceptedToast = nil }
        .refreshable {
            guard isUnlocked, isStudentAccount else { return }
            actionFeedback = nil
            actionError = nil
            await loadFriends(showSpinner: false)
        }
    }

    private func friendshipToast(_ toast: StatusToast) -> some View {
        let layout = dynamicTypeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(spacing: 4))
            : AnyLayout(HStackLayout(spacing: 10))
        return layout {
            ShieldHighFive(size: 128)
            Text(toast.message)
                .font(AppTheme.detailSemibold)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(
            reduceTransparency ? AnyShapeStyle(AppTheme.cardBackground) : AnyShapeStyle(.regularMaterial),
            in: RoundedRectangle(cornerRadius: 20, style: .continuous)
        )
        .overlay {
            if contrast == .increased {
                RoundedRectangle(cornerRadius: 20, style: .continuous)
                    .strokeBorder(AppTheme.cardStroke, lineWidth: 1)
                    .allowsHitTesting(false)
            }
        }
        .shadow(color: .black.opacity(0.10), radius: 12, y: 5)
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.bottom, 16)
        .allowsHitTesting(false)
        .task {
            AccessibilityNotification.Announcement(toast.message).post()
            try? await Task.sleep(for: .seconds(2.5))
            guard !Task.isCancelled, acceptedToast?.id == toast.id else { return }
            withAnimation(AppTheme.motion(.easeOut(duration: 0.2), reduceMotion: reduceMotion)) {
                acceptedToast = nil
            }
        }
    }

    private var incomingRequestsSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Text("Lời mời")
                    .font(AppTheme.title3)
                    .accessibilityAddTraits(.isHeader)

                Spacer(minLength: 0)

                Text("\(incomingRequests.count)")
                    .font(AppTheme.captionBold.monospacedDigit())
                    .foregroundStyle(AppTheme.accentText)
                    .padding(.horizontal, 9)
                    .padding(.vertical, 3)
                    .background(AppTheme.accent.opacity(0.12), in: Capsule())
            }

            LazyVStack(spacing: 0) {
                let firstIncomingID = incomingRequests.first?.id
                ForEach(incomingRequests) { request in
                    let isBusy = mutatingFriendshipIDs.contains(request.friendship_id)
                    if request.id != firstIncomingID {
                        Divider()
                    }
                    VStack(alignment: .leading, spacing: 12) {
                        HStack(spacing: 12) {
                            FriendAvatarBadge(displayName: request.display_name, size: 42)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(request.display_name)
                                    .font(AppTheme.bodySemibold)
                                    .foregroundStyle(.primary)
                                Text(request.friend_code)
                                    .font(AppTheme.caption.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                            Spacer(minLength: 8)
                        }

                        if dynamicTypeSize.isAccessibilitySize {
                            VStack(spacing: 8) {
                                incomingAcceptButton(request: request, isBusy: isBusy)
                                incomingRejectButton(request: request, isBusy: isBusy)
                            }
                        } else {
                            HStack(spacing: 10) {
                                incomingAcceptButton(request: request, isBusy: isBusy)
                                incomingRejectButton(request: request, isBusy: isBusy)
                            }
                        }
                    }
                    .padding(.vertical, 12)
                }
            }
        }
    }

    private func incomingAcceptButton(request: FriendEntry, isBusy: Bool) -> some View {
        Button {
            Task { await acceptIncomingRequest(request) }
        } label: {
            HStack(spacing: 6) {
                if isBusy {
                    ProgressView()
                        .tint(.white)
                        .accessibilityHidden(true)
                }
                Text("Chấp nhận")
                    .font(AppTheme.detailSemibold)
            }
            .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
            .appButtonContentPadding()
        }
        .appProminentCapsuleButton(
            tint: AppTheme.prominentAccentFill,
            reduceTransparency: reduceTransparency,
            increasedContrast: contrast == .increased
        )
        .disabled(isBusy)
        .accessibilityLabel("Chấp nhận lời mời của \(request.display_name)")
    }

    private func incomingRejectButton(request: FriendEntry, isBusy: Bool) -> some View {
        Button(role: .destructive) {
            pendingRemoveRequest = (entry: request, isIncoming: true)
        } label: {
            Text("Từ chối")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                .appButtonContentPadding()
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
        .disabled(isBusy)
        .accessibilityLabel("Từ chối lời mời của \(request.display_name)")
    }

    private var outgoingRequestsSection: some View {
        let outgoingCount = outgoingRequests.count

        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Text("Đã gửi")
                    .font(AppTheme.action)
                    .foregroundStyle(.secondary)
                    .accessibilityAddTraits(.isHeader)

                Spacer(minLength: 0)

                Text("\(outgoingCount)")
                    .font(AppTheme.captionSemibold.monospacedDigit())
                    .foregroundStyle(.secondary)
            }

            LazyVStack(spacing: 0) {
                let lastOutgoingID = outgoingRequests.last?.id
                ForEach(outgoingRequests) { request in
                    let isBusy = mutatingFriendshipIDs.contains(request.friendship_id)
                    Group {
                        if dynamicTypeSize.isAccessibilitySize {
                            VStack(alignment: .leading, spacing: 10) {
                                outgoingRequestInfo(request)
                                outgoingCancelButton(request: request, isBusy: isBusy, fullWidth: true)
                            }
                        } else {
                            HStack(spacing: 12) {
                                outgoingRequestInfo(request)
                                Spacer(minLength: 8)
                                outgoingCancelButton(request: request, isBusy: isBusy, fullWidth: false)
                            }
                        }
                    }
                    .padding(.vertical, 10)

                    if request.id != lastOutgoingID {
                        Divider()
                    }
                }
            }
        }
    }

    private func outgoingRequestInfo(_ request: FriendEntry) -> some View {
        HStack(spacing: 12) {
            FriendAvatarBadge(displayName: request.display_name, size: 40)

            VStack(alignment: .leading, spacing: 2) {
                Text(request.display_name)
                    .font(AppTheme.bodySemibold)
                    .foregroundStyle(.primary)
                    .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
                Text("Đang chờ · \(request.friend_code)")
                    .font(AppTheme.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
            }
        }
    }

    private func outgoingCancelButton(request: FriendEntry, isBusy: Bool, fullWidth: Bool) -> some View {
        Button(role: .destructive) {
            pendingRemoveRequest = (entry: request, isIncoming: false)
        } label: {
            Group {
                if isBusy {
                    ProgressView()
                        .accessibilityHidden(true)
                } else {
                    Text("Hủy")
                        .font(AppTheme.detailSemibold)
                }
            }
            .frame(minWidth: 44, maxWidth: fullWidth ? .infinity : nil, minHeight: 44)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
        .disabled(isBusy)
        .accessibilityLabel("Hủy lời mời đã gửi cho \(request.display_name)")
    }

    private var conversationsSection: some View {
        let acceptedCount = acceptedFriends.count

        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Text("Trò chuyện")
                    .font(AppTheme.title3)
                    .accessibilityAddTraits(.isHeader)

                Spacer(minLength: 0)

                if isLoadingFriends && !friends.isEmpty {
                    ProgressView()
                        .controlSize(.small)
                        .accessibilityHidden(true)
                } else if acceptedCount > 0 {
                    Text("\(acceptedCount) bạn bè")
                        .font(AppTheme.captionSemibold.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }

            LazyVStack(spacing: 0) {
                NavigationLink(value: FriendDestination.companion) {
                    CompanionConversationRow(nickname: companionNickname)
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))

                if isLoadingFriends && friends.isEmpty {
                    Divider()
                        .padding(.leading, 62)

                    HStack(spacing: 10) {
                        ProgressView()
                            .accessibilityHidden(true)
                        Text("Đang tải…")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.vertical, 24)
                } else if acceptedCount == 0 && loadError == nil {
                    Divider()
                        .padding(.leading, 62)

                    VStack(spacing: 6) {
                        ShieldPose(.wave, size: 72)
                        Text("Chưa có bạn bè")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.secondary)
                        Text("Nhập mã hoặc quét QR ở trên.")
                            .font(AppTheme.caption)
                            .foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 24)
                } else {
                    Divider()
                        .padding(.leading, 62)

                    let lastAcceptedID = acceptedFriends.last?.id
                    ForEach(acceptedFriends) { friend in
                        NavigationLink(value: FriendDestination.friend(friend.friendship_id)) {
                            FriendConversationRow(
                                friend: friend,
                                relativeTime: relativeTimeByFriendshipID[friend.friendship_id] ?? "",
                                notifications: app.notifications,
                                friendRealtime: app.friendRealtime
                            )
                            .equatable()
                        }
                        .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))

                        if friend.id != lastAcceptedID {
                            Divider()
                                .padding(.leading, 62)
                        }
                    }
                }
            }
        }
    }

    private func nonStudentNotice(role: String) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 10) {
                    Image(systemName: "desktopcomputer")
                        .font(.title3)
                        .foregroundStyle(AppTheme.statusInfo)
                        .accessibilityHidden(true)
                    Text(CaseTextFormat.roleDisplayName(role))
                        .font(AppTheme.action)
                        .accessibilityAddTraits(.isHeader)
                }

                Text("Bạn bè và trò chuyện riêng chỉ dành cho tài khoản học sinh.")
                    .font(AppTheme.body)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: 620, alignment: .leading)
            .padding(16)
            .frame(maxWidth: .infinity)
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private func promptPasscodeIfNeeded() {
        guard isTabVisible,
              isStudentAccount,
              app.session != nil,
              scenePhase == .active,
              !isUnlocked,
              !showsPasscodeSheet,
              !isAuthenticatingBiometrics,
              !hasAutoPromptedCurrentVisit else {
            return
        }
        hasAutoPromptedCurrentVisit = true
        Task { await requestUnlock() }
    }

    private func requestUnlock() async {
        guard isTabVisible,
              isStudentAccount,
              app.session != nil,
              scenePhase == .active,
              !isUnlocked,
              !showsPasscodeSheet,
              !isAuthenticatingBiometrics else {
            return
        }
        if canUnlockWithBiometrics {
            await unlockWithBiometrics()
            return
        }
        showsPasscodeSheet = true
    }

    private func unlockWithBiometrics() async {
        guard canUnlockWithBiometrics, !isAuthenticatingBiometrics, !isUnlocked else { return }
        let expectedUserID = app.session?.userID
        isAuthenticatingBiometrics = true
        let result = await vault.authenticateBiometrics(
            reason: "Mở khóa mục Bạn bè và tin nhắn riêng tư."
        )
        isAuthenticatingBiometrics = false
        guard !Task.isCancelled,
              isTabVisible,
              scenePhase != .background,
              app.session?.userID == expectedUserID,
              !isUnlocked else {
            return
        }
        switch result {
        case .unlocked:
            handleUnlocked()
        case .cancelled:
            break
        case .unavailable, .failed:
            showsPasscodeSheet = true
        }
    }

    private func handleUnlocked() {
        showsPasscodeSheet = false
        app.unlockPasscodeSession()
    }

    private func lockFriends(resetAutoPrompt: Bool) {
        isManualLockInProgress = true
        resumeDestinationAfterUnlock = nil
        pendingWHO5Handoff = nil
        companionSession.reset()
        friendChatDrafts.removeAll()
        app.lockPasscodeSession()
        clearUnlockedFriendsState(resetAutoPrompt: resetAutoPrompt)
        isManualLockInProgress = false
    }

    private func clearUnlockedFriendsState(resetAutoPrompt: Bool) {
        showsPasscodeSheet = false
        isAuthenticatingBiometrics = false
        AppTheme.dismissKeyboard()
        navigationPath = []
        applyFriends([])
        isLoadingFriends = false
        hasLoadedOnce = false
        loadError = nil
        actionError = nil
        actionFeedback = nil
        acceptedToast = nil
        mutatingFriendshipIDs.removeAll()
        lastFriendSyncEvent = nil
        hasInitializedRealtimeSequence = false
        needsRefreshOnReturn = false
        upsertedEpochByFriendshipID.removeAll()
        removedEpochByFriendshipID.removeAll()
        searchResetToken += 1
        mutationEpoch += 1
        loadGeneration += 1
        if resetAutoPrompt {
            hasAutoPromptedCurrentVisit = false
        } else {
            hasAutoPromptedCurrentVisit = true
        }
    }

    private func consumePendingOrResumedDestinationIfReady() {
        guard isUnlocked else { return }
        if let target = pendingOpenDestination {
            pendingOpenDestination = nil
            resumeDestinationAfterUnlock = nil
            if case .friend(let id) = target, id.isEmpty {
                return
            }
            openDestination(target)
            return
        }
        if let resumed = resumeDestinationAfterUnlock {
            resumeDestinationAfterUnlock = nil
            openDestination(resumed)
        }
    }

    private func openDestination(_ destination: FriendDestination) {
        guard isUnlocked else {
            pendingOpenDestination = destination
            Task { await requestUnlock() }
            return
        }
        if case .friend = destination {
            pendingWHO5Handoff = nil
        }
        if navigationPath.last != destination {
            navigationPath = [destination]
        }
    }

    private func openChat(friendshipID: String) {
        openDestination(.friend(friendshipID))
    }

    @discardableResult
    private func loadFriends(showSpinner: Bool, isBackgroundPoll: Bool = false) async -> Bool {
        guard isUnlocked, isStudentAccount, let expectedUserID = app.session?.userID else { return true }
        let epochAtStart = mutationEpoch
        let activeGeneration: Int
        if !isBackgroundPoll {
            loadGeneration += 1
            activeGeneration = loadGeneration
            if showSpinner {
                isLoadingFriends = true
            }
            loadError = nil
        } else {
            activeGeneration = loadGeneration
        }
        defer {
            if !isBackgroundPoll && activeGeneration == loadGeneration {
                isLoadingFriends = false
            }
        }

        do {
            let loaded = try await app.authorized { auth in
                try await app.api.listFriends(for: auth)
            }
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  activeGeneration == loadGeneration else {
                return true
            }
            let resolvedFriends: [FriendEntry]
            if epochAtStart == mutationEpoch {
                resolvedFriends = loaded
            } else {
                resolvedFriends = mergeLoadedFriends(loaded, epochAtStart: epochAtStart)
            }
            if friends != resolvedFriends {
                applyFriends(resolvedFriends)
            }
            hasLoadedOnce = true
            if navigationPath.isEmpty {
                needsRefreshOnReturn = false
            }
            loadError = nil
            return true
        } catch is CancellationError {
            return true
        } catch {
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  activeGeneration == loadGeneration else { return true }
            if !isBackgroundPoll || friends.isEmpty {
                loadError = error.localizedDescription
            }
            return false
        }
    }

    private func acceptIncomingRequest(_ request: FriendEntry) async {
        guard isUnlocked, !mutatingFriendshipIDs.contains(request.friendship_id),
              let expectedUserID = app.session?.userID else { return }
        mutatingFriendshipIDs.insert(request.friendship_id)
        actionError = nil
        actionFeedback = nil
        defer { mutatingFriendshipIDs.remove(request.friendship_id) }

        do {
            let accepted = try await app.authorized { auth in
                try await app.api.acceptFriendRequest(friendshipID: request.friendship_id, for: auth)
            }
            guard isUnlocked, app.session?.userID == expectedUserID else { return }
            upsertFriend(accepted)
            if isTabVisible, navigationPath.isEmpty {
                acceptedToast = StatusToast(message: "Đã kết bạn với \(accepted.display_name)")
            }
        } catch {
            guard isUnlocked, app.session?.userID == expectedUserID else { return }
            actionError = error.localizedDescription
        }
    }

    private func removeFriendship(_ entry: FriendEntry, feedback: String) async {
        guard isUnlocked, !mutatingFriendshipIDs.contains(entry.friendship_id),
              let expectedUserID = app.session?.userID else { return }
        mutatingFriendshipIDs.insert(entry.friendship_id)
        actionError = nil
        actionFeedback = nil
        defer { mutatingFriendshipIDs.remove(entry.friendship_id) }

        do {
            try await app.authorized { auth in
                try await app.api.deleteFriendship(friendshipID: entry.friendship_id, for: auth)
            }
            guard isUnlocked, app.session?.userID == expectedUserID else { return }
            removeFriend(id: entry.friendship_id)
            actionFeedback = feedback
        } catch {
            guard isUnlocked, app.session?.userID == expectedUserID else { return }
            actionError = error.localizedDescription
        }
    }

    private func applyFriends(_ nextFriends: [FriendEntry]) {
        friends = nextFriends
        var incoming: [FriendEntry] = []
        var outgoing: [FriendEntry] = []
        var acceptedWithDates: [(entry: FriendEntry, sortDate: Date)] = []
        var nextDateCache = parsedDateByTimestamp

        for entry in nextFriends {
            if entry.status == "accepted" {
                let resolvedDate = Self.resolveSortDate(for: entry, cache: &nextDateCache)
                acceptedWithDates.append((entry, resolvedDate))
            } else if entry.status == "pending" {
                if entry.direction == "incoming" {
                    incoming.append(entry)
                } else if entry.direction == "outgoing" {
                    outgoing.append(entry)
                }
            }
        }

        parsedDateByTimestamp = Self.compactedDateCache(nextDateCache, retaining: nextFriends)

        acceptedWithDates.sort { lhs, rhs in
            if lhs.sortDate != rhs.sortDate {
                return lhs.sortDate > rhs.sortDate
            }
            return lhs.entry.display_name.localizedCaseInsensitiveCompare(rhs.entry.display_name) == .orderedAscending
        }

        incomingRequests = incoming
        outgoingRequests = outgoing
        acceptedFriends = acceptedWithDates.map(\.entry)
        refreshFriendRelativeTimes(using: acceptedWithDates)
    }

    private func refreshFriendRelativeTimes(using sortedAccepted: [(entry: FriendEntry, sortDate: Date)]? = nil) {
        let now = Date()
        var formatted: [String: String] = [:]
        if let sortedAccepted {
            formatted.reserveCapacity(sortedAccepted.count)
            for pair in sortedAccepted {
                let raw = pair.entry.last_message_at ?? pair.entry.updated_at
                if let parsed = parsedDateByTimestamp[raw] {
                    formatted[pair.entry.friendship_id] = FriendConversationRow.formatRelative(from: parsed, relativeTo: now)
                } else {
                    formatted[pair.entry.friendship_id] = CaseTextFormat.relativeTimestamp(raw, relativeTo: now)
                }
            }
        } else {
            guard !acceptedFriends.isEmpty else {
                if !relativeTimeByFriendshipID.isEmpty {
                    relativeTimeByFriendshipID = [:]
                }
                return
            }
            formatted.reserveCapacity(acceptedFriends.count)
            for friend in acceptedFriends {
                let raw = friend.last_message_at ?? friend.updated_at
                if let parsed = parsedDateByTimestamp[raw] {
                    formatted[friend.friendship_id] = FriendConversationRow.formatRelative(from: parsed, relativeTo: now)
                } else {
                    formatted[friend.friendship_id] = CaseTextFormat.relativeTimestamp(raw, relativeTo: now)
                }
            }
        }
        if relativeTimeByFriendshipID != formatted {
            relativeTimeByFriendshipID = formatted
        }
    }

    private func consumeRealtimeFriendEvents() {
        let batch = app.friendRealtime.events(after: lastRealtimeSequence)
        guard !batch.isEmpty else { return }
        lastRealtimeSequence = batch.last?.sequence ?? lastRealtimeSequence
        guard isUnlocked, isStudentAccount else { return }

        var workingFriends = friends
        var dateCache = parsedDateByTimestamp
        var nextMutationEpoch = mutationEpoch
        var nextUpsertedEpochs = upsertedEpochByFriendshipID
        var nextRemovedEpochs = removedEpochByFriendshipID

        let outcome = Self.applyRealtimeEventBatch(
            batch.map(\.event),
            to: &workingFriends,
            dateCache: &dateCache,
            mutationEpoch: &nextMutationEpoch,
            upsertedEpochByFriendshipID: &nextUpsertedEpochs,
            removedEpochByFriendshipID: &nextRemovedEpochs
        )

        parsedDateByTimestamp = Self.compactedDateCache(dateCache, retaining: workingFriends)
        if nextMutationEpoch != mutationEpoch {
            mutationEpoch = nextMutationEpoch
            upsertedEpochByFriendshipID = nextUpsertedEpochs
            removedEpochByFriendshipID = nextRemovedEpochs
            pruneMutationEpochMapsIfNeeded()
        }
        if outcome.didMutateFriends {
            applyFriends(workingFriends)
        }
        if let syncEvent = outcome.lastSyncEvent {
            lastFriendSyncEvent = syncEvent
        }
        if outcome.needsReload {
            Task { await loadFriends(showSpinner: false, isBackgroundPoll: true) }
        }
    }

    nonisolated static func applyRealtimeEventBatch(
        _ events: [FriendSSEEvent],
        to friends: inout [FriendEntry],
        dateCache: inout [String: Date],
        mutationEpoch: inout Int,
        upsertedEpochByFriendshipID: inout [String: Int],
        removedEpochByFriendshipID: inout [String: Int]
    ) -> FriendsRealtimeBatchOutcome {
        var entriesByID: [String: FriendEntry] = [:]
        entriesByID.reserveCapacity(friends.count + events.count)
        for entry in friends {
            entriesByID[entry.friendship_id] = entry
        }
        var insertedOrder: [String] = []
        var didMutateFriends = false
        var needsReload = false
        var lastSyncEvent: FriendSyncEvent?

        for event in events {
            switch event.type {
            case "friend_message":
                guard let message = event.message else { continue }
                let friendshipID = event.friendship_id ?? message.friendship_id
                if let existing = entriesByID[friendshipID] {
                    let updated = FriendEntry(
                        friendship_id: existing.friendship_id,
                        friend_code: existing.friend_code,
                        display_name: existing.display_name,
                        status: existing.status,
                        direction: existing.direction,
                        last_message_body: message.recalled ? "" : message.body,
                        last_message_at: message.created_at,
                        last_message_recalled: message.recalled ? true : nil,
                        created_at: existing.created_at,
                        updated_at: message.created_at
                    )
                    guard shouldApplyUpsert(updated, over: existing, dateCache: &dateCache) else {
                        continue
                    }
                    entriesByID[friendshipID] = updated
                    mutationEpoch += 1
                    upsertedEpochByFriendshipID[friendshipID] = mutationEpoch
                    removedEpochByFriendshipID.removeValue(forKey: friendshipID)
                    didMutateFriends = true
                    lastSyncEvent = FriendSyncEvent(id: mutationEpoch, kind: .upserted(updated))
                } else {
                    needsReload = true
                }
            case "friend_message_recalled":
                guard event.is_latest_message == true,
                      let friendshipID = event.friendship_id ?? event.message?.friendship_id else {
                    continue
                }
                if let existing = entriesByID[friendshipID] {
                    let nextUpdatedAt = event.recalled_at ?? event.message?.recalled_at ?? event.created_at ?? existing.updated_at
                    let updated = FriendEntry(
                        friendship_id: existing.friendship_id,
                        friend_code: existing.friend_code,
                        display_name: existing.display_name,
                        status: existing.status,
                        direction: existing.direction,
                        last_message_body: "",
                        last_message_at: existing.last_message_at,
                        last_message_recalled: true,
                        created_at: existing.created_at,
                        updated_at: nextUpdatedAt
                    )
                    guard shouldApplyUpsert(updated, over: existing, dateCache: &dateCache) else {
                        continue
                    }
                    entriesByID[friendshipID] = updated
                    mutationEpoch += 1
                    upsertedEpochByFriendshipID[friendshipID] = mutationEpoch
                    removedEpochByFriendshipID.removeValue(forKey: friendshipID)
                    didMutateFriends = true
                    lastSyncEvent = FriendSyncEvent(id: mutationEpoch, kind: .upserted(updated))
                }
            case "friendship_updated":
                if event.action == "removed" {
                    if let friendshipID = event.friendship_id {
                        let wasPresent = entriesByID.removeValue(forKey: friendshipID) != nil
                        mutationEpoch += 1
                        removedEpochByFriendshipID[friendshipID] = mutationEpoch
                        upsertedEpochByFriendshipID.removeValue(forKey: friendshipID)
                        if wasPresent {
                            didMutateFriends = true
                        }
                        lastSyncEvent = FriendSyncEvent(id: mutationEpoch, kind: .removed(friendshipID))
                    } else {
                        needsReload = true
                    }
                } else if let updated = event.friendship {
                    let friendshipID = updated.friendship_id
                    if let existing = entriesByID[friendshipID] {
                        guard shouldApplyUpsert(updated, over: existing, dateCache: &dateCache) else {
                            continue
                        }
                    } else {
                        insertedOrder.append(friendshipID)
                    }
                    entriesByID[friendshipID] = updated
                    mutationEpoch += 1
                    upsertedEpochByFriendshipID[friendshipID] = mutationEpoch
                    removedEpochByFriendshipID.removeValue(forKey: friendshipID)
                    didMutateFriends = true
                    lastSyncEvent = FriendSyncEvent(id: mutationEpoch, kind: .upserted(updated))
                } else {
                    needsReload = true
                }
            case "resync":
                needsReload = true
            default:
                break
            }
        }

        if didMutateFriends {
            var nextFriends: [FriendEntry] = []
            nextFriends.reserveCapacity(entriesByID.count)
            var seenIDs: Set<String> = []
            seenIDs.reserveCapacity(entriesByID.count)
            for friendshipID in insertedOrder.reversed() {
                if let entry = entriesByID[friendshipID], seenIDs.insert(friendshipID).inserted {
                    nextFriends.append(entry)
                }
            }
            for original in friends {
                let friendshipID = original.friendship_id
                if let entry = entriesByID[friendshipID], seenIDs.insert(friendshipID).inserted {
                    nextFriends.append(entry)
                }
            }
            friends = nextFriends
        }

        return FriendsRealtimeBatchOutcome(
            didMutateFriends: didMutateFriends,
            needsReload: needsReload,
            lastSyncEvent: lastSyncEvent
        )
    }

    nonisolated static func shouldApplyUpsert(
        _ entry: FriendEntry,
        over existing: FriendEntry,
        dateCache: inout [String: Date]
    ) -> Bool {
        if existing.status == "accepted" && entry.status == "pending" {
            return false
        }
        if existing.status == entry.status {
            let existingUpdatedAt = parseTimestampCached(existing.updated_at, cache: &dateCache)
            let incomingUpdatedAt = parseTimestampCached(entry.updated_at, cache: &dateCache)
            if let existingUpdatedAt, let incomingUpdatedAt, incomingUpdatedAt < existingUpdatedAt {
                return false
            }
            let existingSortDate = resolveSortDate(for: existing, cache: &dateCache)
            let incomingSortDate = resolveSortDate(for: entry, cache: &dateCache)
            if incomingSortDate < existingSortDate {
                return false
            }
        }
        return true
    }

    nonisolated static func compactedDateCache(
        _ cache: [String: Date],
        retaining activeFriends: [FriendEntry],
        maxEntries: Int = 256
    ) -> [String: Date] {
        guard cache.count > maxEntries else { return cache }
        var compacted: [String: Date] = [:]
        compacted.reserveCapacity(min(activeFriends.count, maxEntries))
        for entry in activeFriends {
            let primaryRaw = entry.last_message_at ?? entry.updated_at
            if let date = cache[primaryRaw] {
                compacted[primaryRaw] = date
            }
            if compacted.count < maxEntries, let date = cache[entry.updated_at] {
                compacted[entry.updated_at] = date
            }
            if compacted.count >= maxEntries {
                break
            }
        }
        return compacted
    }

    private func upsertFriend(_ entry: FriendEntry) {
        guard isUnlocked else { return }
        var dateCache = parsedDateByTimestamp
        var updated = friends
        if let index = updated.firstIndex(where: { $0.friendship_id == entry.friendship_id }) {
            let shouldApply = Self.shouldApplyUpsert(entry, over: updated[index], dateCache: &dateCache)
            if !shouldApply {
                parsedDateByTimestamp = Self.compactedDateCache(dateCache, retaining: friends)
                return
            }
            updated[index] = entry
        } else {
            updated.insert(entry, at: 0)
        }
        parsedDateByTimestamp = Self.compactedDateCache(dateCache, retaining: updated)
        mutationEpoch += 1
        upsertedEpochByFriendshipID[entry.friendship_id] = mutationEpoch
        removedEpochByFriendshipID.removeValue(forKey: entry.friendship_id)
        pruneMutationEpochMapsIfNeeded()
        applyFriends(updated)
        lastFriendSyncEvent = FriendSyncEvent(id: mutationEpoch, kind: .upserted(entry))
    }

    nonisolated private static func parseTimestampCached(_ raw: String, cache: inout [String: Date]) -> Date? {
        if let cached = cache[raw] {
            return cached
        }
        if let parsed = CaseTextFormat.parseTimestamp(raw) {
            cache[raw] = parsed
            return parsed
        }
        return nil
    }

    private func removeFriend(id: String) {
        guard isUnlocked else { return }
        mutationEpoch += 1
        removedEpochByFriendshipID[id] = mutationEpoch
        upsertedEpochByFriendshipID.removeValue(forKey: id)
        pruneMutationEpochMapsIfNeeded()
        var updated = friends
        updated.removeAll { $0.friendship_id == id }
        applyFriends(updated)
        lastFriendSyncEvent = FriendSyncEvent(id: mutationEpoch, kind: .removed(id))
    }

    private func pruneMutationEpochMapsIfNeeded() {
        let cutoff = mutationEpoch - 128
        if upsertedEpochByFriendshipID.count > 256 {
            upsertedEpochByFriendshipID = upsertedEpochByFriendshipID.filter { $0.value > cutoff }
        }
        if removedEpochByFriendshipID.count > 256 {
            removedEpochByFriendshipID = removedEpochByFriendshipID.filter { $0.value > cutoff }
        }
    }

    private func mergeLoadedFriends(_ loaded: [FriendEntry], epochAtStart: Int) -> [FriendEntry] {
        var currentByID: [String: FriendEntry] = [:]
        currentByID.reserveCapacity(friends.count)
        for entry in friends {
            currentByID[entry.friendship_id] = entry
        }

        var dateCache = parsedDateByTimestamp
        var merged: [FriendEntry] = []
        merged.reserveCapacity(loaded.count + friends.count)
        var includedIDs: Set<String> = []
        includedIDs.reserveCapacity(loaded.count + friends.count)

        for entry in loaded {
            let friendshipID = entry.friendship_id
            if (removedEpochByFriendshipID[friendshipID] ?? 0) > epochAtStart {
                continue
            }
            if (upsertedEpochByFriendshipID[friendshipID] ?? 0) > epochAtStart,
               let local = currentByID[friendshipID] {
                let loadedDate = Self.resolveSortDate(for: entry, cache: &dateCache)
                let localDate = Self.resolveSortDate(for: local, cache: &dateCache)
                let loadedUpdatedDate = Self.parseCachedDate(entry.updated_at, cache: &dateCache) ?? loadedDate
                let localUpdatedDate = Self.parseCachedDate(local.updated_at, cache: &dateCache) ?? localDate
                let isNewerOrFreshRecall = loadedDate > localDate
                    || (loadedDate == localDate && loadedUpdatedDate > localUpdatedDate)
                    || (loadedDate == localDate && entry.last_message_recalled == true && local.last_message_recalled != true)
                let preferLoaded = isNewerOrFreshRecall
                    && !(local.status == "accepted" && entry.status == "pending")
                merged.append(preferLoaded ? entry : local)
            } else {
                merged.append(entry)
            }
            includedIDs.insert(friendshipID)
        }

        for local in friends {
            let friendshipID = local.friendship_id
            if !includedIDs.contains(friendshipID),
               (upsertedEpochByFriendshipID[friendshipID] ?? 0) > epochAtStart,
               (removedEpochByFriendshipID[friendshipID] ?? 0) <= epochAtStart {
                merged.append(local)
                includedIDs.insert(friendshipID)
            }
        }

        parsedDateByTimestamp = Self.compactedDateCache(dateCache, retaining: merged)
        return merged
    }

    nonisolated private static func parseCachedDate(_ raw: String, cache: inout [String: Date]) -> Date? {
        if let cached = cache[raw] {
            return cached
        }
        guard let parsed = CaseTextFormat.parseTimestamp(raw) else {
            return nil
        }
        cache[raw] = parsed
        return parsed
    }

    nonisolated private static func resolveSortDate(for entry: FriendEntry, cache: inout [String: Date]) -> Date {
        if let lastMessageAt = entry.last_message_at,
           let parsed = parseCachedDate(lastMessageAt, cache: &cache) {
            return parsed
        }
        return parseCachedDate(entry.updated_at, cache: &cache) ?? .distantPast
    }
}

struct FriendsRealtimeBatchOutcome: Equatable, Sendable {
    let didMutateFriends: Bool
    let needsReload: Bool
    let lastSyncEvent: FriendSyncEvent?
}

struct FriendSyncEvent: Equatable, Sendable {
    enum Kind: Equatable, Sendable {
        case upserted(FriendEntry)
        case removed(String)
    }

    let id: Int
    let kind: Kind
}

private struct FriendsInlineSearchSection: View {
    var app: AppState
    let isUnlocked: Bool
    let isStudentAccount: Bool
    let resetToken: Int
    let lastFriendEvent: FriendSyncEvent?
    let onActionFeedback: (String?) -> Void
    let onUpsertFriend: (FriendEntry) -> Void
    let onRemoveFriend: (String) -> Void
    let onOpenChat: (String) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @FocusState private var isSearchFocused: Bool

    @State private var searchQuery = ""
    @State private var lookupResult: FriendLookupResult?
    @State private var newFriendshipID: String?
    @State private var isLookingUp = false
    @State private var isMutatingLookup = false
    @State private var lookupError: String?
    @State private var showsQRScanner = false
    @State private var pendingDeleteLookup: FriendLookupResult?
    @State private var lookupTask: Task<Void, Never>?
    @State private var mutationTask: Task<Void, Never>?
    @State private var lookupGeneration = 0
    @State private var mutationGeneration = 0

    private var canLookupInline: Bool {
        !isLookingUp
            && !isMutatingLookup
            && !searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(spacing: 10) {
                    inlineSearchInputRow(showsInlineSearchButton: false)
                    inlineSearchSubmitButton(fullWidth: true)
                }
            } else {
                inlineSearchInputRow(showsInlineSearchButton: true)
            }

            if let lookupError {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusCritical,
                    text: lookupError,
                    onDismiss: {
                        self.lookupError = nil
                    }
                )
            }

            if let lookupResult {
                VStack(spacing: 14) {
                    FriendLookupResultCard(
                        result: lookupResult,
                        isBusy: isMutatingLookup,
                        newFriendshipID: newFriendshipID,
                        showsCard: false,
                        onDismiss: {
                            lookupGeneration += 1
                            self.lookupResult = nil
                            lookupError = nil
                        },
                        onSendRequest: {
                            startInlineMutation { currentMutationGeneration in
                                await sendLookupRequest(lookupResult, currentMutationGeneration: currentMutationGeneration)
                            }
                        },
                        onAcceptRequest: {
                            startInlineMutation { currentMutationGeneration in
                                await acceptLookupRequest(lookupResult, currentMutationGeneration: currentMutationGeneration)
                            }
                        },
                        onDeleteFriendship: {
                            pendingDeleteLookup = lookupResult
                        },
                        onOpenChat: { friendshipID in
                            lookupGeneration += 1
                            self.lookupResult = nil
                            onOpenChat(friendshipID)
                        }
                    )

                    Divider()
                }
                .padding(.top, 4)
                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }
        }
        .onChange(of: resetToken) { _, _ in
            cancelInlineLookup()
            cancelInlineMutation()
            isSearchFocused = false
            showsQRScanner = false
            pendingDeleteLookup = nil
            searchQuery = ""
            lookupResult = nil
            lookupError = nil
        }
        .fullScreenCover(isPresented: $showsQRScanner) {
            QRScannerView { scannedCode in
                searchQuery = scannedCode
                startInlineLookup(rawInput: scannedCode)
            }
        }
        .confirmationDialog(
            pendingDeleteLookup?.relation == "incoming_pending"
                ? "Từ chối lời mời của \(pendingDeleteLookup?.display_name ?? "")?"
                : "Hủy lời mời đã gửi cho \(pendingDeleteLookup?.display_name ?? "")?",
            isPresented: Binding(
                get: { pendingDeleteLookup != nil },
                set: { if !$0 { pendingDeleteLookup = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let target = pendingDeleteLookup {
                Button(
                    target.relation == "incoming_pending" ? "Từ chối lời mời" : "Hủy lời mời",
                    role: .destructive
                ) {
                    pendingDeleteLookup = nil
                    startInlineMutation { currentMutationGeneration in
                        await deleteLookupFriendship(target, currentMutationGeneration: currentMutationGeneration)
                    }
                }
            }
            Button("Giữ lại", role: .cancel) {
                pendingDeleteLookup = nil
            }
        } message: {
            Text(
                pendingDeleteLookup?.relation == "incoming_pending"
                    ? "Nếu từ chối, hai bạn sẽ cần nhập lại mã kết bạn để gửi lời mời mới."
                    : "Lời mời đang chờ sẽ bị thu hồi."
            )
        }
        .onDisappear {
            cancelInlineLookup()
            cancelInlineMutation()
        }
        .onChange(of: lastFriendEvent) { _, event in
            guard let event, let currentLookup = lookupResult else { return }
            switch event.kind {
            case .upserted(let entry):
                guard currentLookup.friendship_id == entry.friendship_id
                    || currentLookup.friend_code.caseInsensitiveCompare(entry.friend_code) == .orderedSame else {
                    return
                }
                let nextRelation: String
                if entry.status == "accepted" {
                    nextRelation = "friends"
                } else if entry.direction == "incoming" {
                    nextRelation = "incoming_pending"
                } else {
                    nextRelation = "outgoing_pending"
                }
                let nextLookup = FriendLookupResult(
                    friend_code: currentLookup.friend_code,
                    display_name: currentLookup.display_name,
                    relation: nextRelation,
                    friendship_id: entry.friendship_id
                )
                if lookupResult != nextLookup {
                    lookupResult = nextLookup
                }
            case .removed(let removedID):
                guard currentLookup.friendship_id == removedID else { return }
                newFriendshipID = nil
                let nextLookup = FriendLookupResult(
                    friend_code: currentLookup.friend_code,
                    display_name: currentLookup.display_name,
                    relation: "none",
                    friendship_id: nil
                )
                if lookupResult != nextLookup {
                    lookupResult = nextLookup
                }
            }
        }
    }

    private func inlineSearchInputRow(showsInlineSearchButton: Bool) -> some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass")
                .font(.subheadline.weight(.medium))
                .foregroundStyle(isSearchFocused ? AppTheme.accentText : .secondary)
                .accessibilityHidden(true)

            TextField("Nhập mã kết bạn", text: $searchQuery)
                .font(AppTheme.body)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled(true)
                .submitLabel(.search)
                .focused($isSearchFocused)
                .padding(.vertical, 4)
                .onChange(of: searchQuery) { _, _ in
                    if lookupError != nil {
                        lookupError = nil
                    }
                }
                .onSubmit {
                    guard canLookupInline else { return }
                    startInlineLookup(rawInput: searchQuery)
                }
                .accessibilityLabel("Tìm bằng mã kết bạn")

            if searchQuery.isEmpty {
                if DeviceCapabilities.supportsQRScanning {
                    Button {
                        isSearchFocused = false
                        AppTheme.dismissKeyboard()
                        showsQRScanner = true
                    } label: {
                        Image(systemName: "qrcode.viewfinder")
                            .font(.body.weight(.medium))
                            .foregroundStyle(AppTheme.accentText)
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isLookingUp || isMutatingLookup)
                    .accessibilityLabel("Quét mã QR kết bạn")
                }
            } else {
                Button {
                    cancelInlineLookup()
                    cancelInlineMutation()
                    searchQuery = ""
                    lookupResult = nil
                    lookupError = nil
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.body)
                        .foregroundStyle(.secondary)
                        .frame(width: AppLayout.minTouchTarget, height: AppLayout.minTouchTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Xóa mã đang nhập")

                if showsInlineSearchButton {
                    inlineSearchSubmitButton(fullWidth: false)
                }
            }
        }
        .padding(.leading, 16)
        .padding(.trailing, (!searchQuery.isEmpty || DeviceCapabilities.supportsQRScanning) ? 8 : 16)
        .padding(.vertical, 3)
        .frame(minHeight: 50)
        .appInputField(isFocused: isSearchFocused, cornerRadius: 25)
    }

    private func inlineSearchSubmitButton(fullWidth: Bool) -> some View {
        Button {
            isSearchFocused = false
            AppTheme.dismissKeyboard()
            startInlineLookup(rawInput: searchQuery)
        } label: {
            Group {
                if isLookingUp {
                    ProgressView()
                        .tint(.white)
                        .controlSize(.small)
                        .accessibilityHidden(true)
                } else {
                    Text("Tìm")
                        .font(AppTheme.detailSemibold)
                }
            }
            .foregroundStyle(canLookupInline || isLookingUp ? .white : .secondary)
            .padding(.horizontal, 16)
            .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: fullWidth ? AppLayout.secondaryButtonMinHeight : 38)
            .background(
                canLookupInline || isLookingUp
                    ? AppTheme.prominentAccentFill
                    : AppTheme.pillTrackBackground,
                in: Capsule()
            )
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.96))
        .disabled(!canLookupInline)
        .accessibilityLabel(isLookingUp ? "Đang tìm mã kết bạn" : "Tìm")
    }

    private func cancelInlineLookup() {
        lookupTask?.cancel()
        lookupTask = nil
        lookupGeneration += 1
        isLookingUp = false
    }

    private func cancelInlineMutation() {
        mutationTask?.cancel()
        mutationTask = nil
        mutationGeneration += 1
        isMutatingLookup = false
    }

    private func startInlineMutation(_ operation: @escaping @MainActor (Int) async -> Void) {
        guard isUnlocked, !isMutatingLookup else { return }
        mutationTask?.cancel()
        mutationGeneration += 1
        let currentMutationGeneration = mutationGeneration
        isMutatingLookup = true
        mutationTask = Task {
            defer {
                if mutationGeneration == currentMutationGeneration {
                    isMutatingLookup = false
                    mutationTask = nil
                }
            }
            await operation(currentMutationGeneration)
        }
    }

    private func startInlineLookup(rawInput: String) {
        guard isUnlocked, isStudentAccount else { return }
        lookupTask?.cancel()
        lookupGeneration += 1
        let activeGeneration = lookupGeneration
        lookupTask = Task(priority: .userInitiated) {
            await performInlineLookup(rawInput: rawInput, generation: activeGeneration)
            if lookupGeneration == activeGeneration {
                lookupTask = nil
            }
        }
    }

    private func performInlineLookup(rawInput: String, generation: Int) async {
        guard !Task.isCancelled,
              generation == lookupGeneration,
              isUnlocked,
              isStudentAccount,
              let expectedUserID = app.session?.userID else { return }
        newFriendshipID = nil
        lookupError = nil
        onActionFeedback(nil)

        guard let parsedCode = FriendCodeParser.parse(rawInput) else {
            isLookingUp = false
            lookupResult = nil
            lookupError = "Mã kết bạn chưa đúng định dạng. Hãy kiểm tra lại."
            return
        }

        searchQuery = parsedCode
        isLookingUp = true
        defer {
            if generation == lookupGeneration {
                isLookingUp = false
            }
        }

        do {
            let result = try await app.authorized { auth in
                try await app.api.lookupFriend(code: parsedCode, for: auth)
            }
            guard !Task.isCancelled,
                  generation == lookupGeneration,
                  isUnlocked,
                  app.session?.userID == expectedUserID else { return }
            lookupResult = result
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  generation == lookupGeneration,
                  isUnlocked,
                  app.session?.userID == expectedUserID else { return }
            lookupResult = nil
            lookupError = error.localizedDescription
        }
    }

    private func isFriendshipStateConflict(_ error: Error) -> Bool {
        guard case let APIErr.server(409, message) = error else { return false }
        let normalized = message.lowercased()
        return normalized.contains("already friends")
            || normalized.contains("friendship already accepted")
            || normalized.contains("friend request already pending")
    }

    private func reconcileInlineFriendshipConflict(
        for target: FriendLookupResult,
        fallbackError: Error,
        expectedUserID: String,
        generation: Int
    ) async {
        app.bumpFriendsRefresh()
        do {
            let refreshed = try await app.authorized { auth in
                try await app.api.lookupFriend(code: target.friend_code, for: auth)
            }
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupResult = refreshed
            lookupError = nil
            switch refreshed.relation {
            case "friends":
                onActionFeedback("Hai bạn đã là bạn bè rồi.")
            case "outgoing_pending":
                onActionFeedback("Lời mời kết bạn đang chờ phản hồi.")
            case "incoming_pending":
                onActionFeedback("Người này đã gửi lời mời kết bạn cho bạn.")
            default:
                onActionFeedback(nil)
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupError = fallbackError.localizedDescription
        }
    }

    private func sendLookupRequest(_ target: FriendLookupResult, currentMutationGeneration: Int) async {
        guard !Task.isCancelled,
              mutationGeneration == currentMutationGeneration,
              isUnlocked,
              let expectedUserID = app.session?.userID else { return }
        let generation = lookupGeneration
        lookupError = nil
        onActionFeedback(nil)

        do {
            let entry = try await app.authorized { auth in
                try await app.api.sendFriendRequest(friendCode: target.friend_code, for: auth)
            }
            guard !Task.isCancelled, isUnlocked, app.session?.userID == expectedUserID else { return }
            onUpsertFriend(entry)
            guard generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            let nextRelation = entry.status == "accepted" ? "friends" : "outgoing_pending"
            newFriendshipID = entry.status == "accepted" ? entry.friendship_id : nil
            lookupResult = FriendLookupResult(
                friend_code: target.friend_code,
                display_name: target.display_name,
                relation: nextRelation,
                friendship_id: entry.friendship_id
            )
            onActionFeedback(
                entry.status == "accepted"
                    ? "Hai bạn đã trở thành bạn bè!"
                    : "Đã gửi lời mời kết bạn."
            )
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            if isFriendshipStateConflict(error) {
                await reconcileInlineFriendshipConflict(
                    for: target,
                    fallbackError: error,
                    expectedUserID: expectedUserID,
                    generation: generation
                )
                return
            }
            lookupError = error.localizedDescription
        }
    }

    private func acceptLookupRequest(_ target: FriendLookupResult, currentMutationGeneration: Int) async {
        guard !Task.isCancelled,
              mutationGeneration == currentMutationGeneration,
              isUnlocked,
              let friendshipID = target.friendship_id,
              let expectedUserID = app.session?.userID else { return }
        let generation = lookupGeneration
        lookupError = nil
        onActionFeedback(nil)

        do {
            let entry = try await app.authorized { auth in
                try await app.api.acceptFriendRequest(friendshipID: friendshipID, for: auth)
            }
            guard !Task.isCancelled, isUnlocked, app.session?.userID == expectedUserID else { return }
            onUpsertFriend(entry)
            guard generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupResult = FriendLookupResult(
                friend_code: target.friend_code,
                display_name: target.display_name,
                relation: "friends",
                friendship_id: entry.friendship_id
            )
            newFriendshipID = entry.friendship_id
            onActionFeedback("Đã chấp nhận lời mời kết bạn.")
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            if isFriendshipStateConflict(error) {
                await reconcileInlineFriendshipConflict(
                    for: target,
                    fallbackError: error,
                    expectedUserID: expectedUserID,
                    generation: generation
                )
                return
            }
            lookupError = error.localizedDescription
        }
    }

    private func deleteLookupFriendship(_ target: FriendLookupResult, currentMutationGeneration: Int) async {
        guard !Task.isCancelled,
              mutationGeneration == currentMutationGeneration,
              isUnlocked,
              let friendshipID = target.friendship_id,
              let expectedUserID = app.session?.userID else { return }
        let generation = lookupGeneration
        lookupError = nil
        onActionFeedback(nil)

        do {
            try await app.authorized { auth in
                try await app.api.deleteFriendship(friendshipID: friendshipID, for: auth)
            }
            guard !Task.isCancelled, isUnlocked, app.session?.userID == expectedUserID else { return }
            onRemoveFriend(friendshipID)
            guard generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupResult = FriendLookupResult(
                friend_code: target.friend_code,
                display_name: target.display_name,
                relation: "none",
                friendship_id: nil
            )
            onActionFeedback(
                target.relation == "incoming_pending"
                    ? "Đã từ chối lời mời kết bạn."
                    : "Đã hủy lời mời kết bạn."
            )
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  isUnlocked,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupError = error.localizedDescription
        }
    }
}

private struct CompanionConversationRow: View {
    let nickname: String

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    var body: some View {
        HStack(spacing: 14) {
            CompanionAvatar(
                size: 48,
                showsOnlineDot: true,
                dotBorderColor: AppTheme.canvasBackground
            )

            VStack(alignment: .leading, spacing: 4) {
                if dynamicTypeSize.isAccessibilitySize {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(nickname)
                            .font(AppTheme.bodySemibold)
                            .foregroundStyle(.primary)
                            .lineLimit(2)

                        aiBadge
                    }
                } else {
                    HStack(alignment: .center, spacing: 6) {
                        Text(nickname)
                            .font(AppTheme.bodySemibold)
                            .foregroundStyle(.primary)
                            .lineLimit(1)

                        aiBadge

                        Spacer(minLength: 8)
                    }
                }

                Text("Tự xóa khi hết phiên")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                    .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
            }

            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
        }
        .padding(.vertical, 14)
        .frame(maxWidth: .infinity, minHeight: 68, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(nickname), AI đồng hành")
    }

    private var aiBadge: some View {
        Text("AI")
            .font(AppTheme.captionBold)
            .foregroundStyle(AppTheme.accentText)
            .padding(.horizontal, 8)
            .padding(.vertical, 2)
            .background(AppTheme.accent.opacity(0.12), in: Capsule())
    }
}

private struct FriendRowTimeLeaf: View {
    let friendshipID: String
    let relativeTime: String
    let notifications: MessageNotificationCenter

    var body: some View {
        let isUnread = notifications.isFriendUnread(friendshipID)
        Text(relativeTime)
            .font(isUnread ? AppTheme.captionSemibold : AppTheme.caption)
            .foregroundStyle(isUnread ? AppTheme.accentText : .secondary)
            .lineLimit(1)
    }
}

private struct FriendRowSubtitleLeaf: View {
    let friendshipID: String
    let fallbackPreview: String
    let isLastMessageRecalled: Bool
    let lineLimit: Int
    let notifications: MessageNotificationCenter
    let friendRealtime: FriendRealtimeHub

    var body: some View {
        let isPeerTyping = friendRealtime.isPeerTyping(friendshipID)
        let isUnread = notifications.isFriendUnread(friendshipID)
        let text = isPeerTyping ? "Đang soạn tin…" : fallbackPreview

        Text(text)
            .font(isPeerTyping ? AppTheme.detailMedium : (isUnread && !isLastMessageRecalled ? AppTheme.detailSemibold : AppTheme.detail))
            .italic(isLastMessageRecalled && !isPeerTyping)
            .foregroundStyle(isPeerTyping ? AppTheme.accentText : (isUnread && !isLastMessageRecalled ? .primary : .secondary))
            .lineLimit(lineLimit)
            .accessibilityLabel(isPeerTyping ? "đang soạn tin" : (isUnread ? "có tin nhắn mới, \(text)" : text))
    }
}

private struct FriendRowUnreadDot: View {
    let friendshipID: String
    let notifications: MessageNotificationCenter

    var body: some View {
        if notifications.isFriendUnread(friendshipID) {
            Circle()
                .fill(AppTheme.accent)
                .frame(width: 8, height: 8)
                .accessibilityHidden(true)
        }
    }
}

private struct FriendConversationRow: View, Equatable {
    let friend: FriendEntry
    let relativeTime: String
    let notifications: MessageNotificationCenter
    let friendRealtime: FriendRealtimeHub

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    nonisolated static func == (lhs: FriendConversationRow, rhs: FriendConversationRow) -> Bool {
        lhs.friend == rhs.friend
            && lhs.relativeTime == rhs.relativeTime
            && lhs.notifications === rhs.notifications
            && lhs.friendRealtime === rhs.friendRealtime
    }

    static func formatRelative(from date: Date, relativeTo referenceDate: Date = Date()) -> String {
        let delta = referenceDate.timeIntervalSince(date)
        if delta < 0 {
            return CaseTextFormat.shortTimestamp(from: date)
        }
        if delta < 60 {
            return "Vừa xong"
        }
        let minutes = Int(delta / 60)
        if minutes < 60 {
            return "\(minutes) phút trước"
        }
        let hours = Int(delta / 3600)
        if hours < 24 {
            return "\(hours) giờ trước"
        }
        let days = Int(delta / 86400)
        if days == 1 {
            return "Hôm qua"
        }
        if days < 7 {
            return "\(days) ngày trước"
        }
        return CaseTextFormat.shortTimestamp(from: date)
    }

    var body: some View {
        let isLastMessageRecalled = friend.last_message_recalled == true
        let trimmedPreview = friend.last_message_body?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let fallbackPreview = isLastMessageRecalled
            ? FriendMessage.recalledPlaceholder
            : (!trimmedPreview.isEmpty ? trimmedPreview : "Chưa có tin nhắn")

        HStack(spacing: 14) {
            FriendAvatarBadge(displayName: friend.display_name, size: 48)

            VStack(alignment: .leading, spacing: 4) {
                if dynamicTypeSize.isAccessibilitySize {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(friend.display_name)
                            .font(AppTheme.bodySemibold)
                            .foregroundStyle(.primary)
                            .lineLimit(2)

                        if !relativeTime.isEmpty {
                            FriendRowTimeLeaf(
                                friendshipID: friend.friendship_id,
                                relativeTime: relativeTime,
                                notifications: notifications
                            )
                        }
                    }
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(friend.display_name)
                            .font(AppTheme.bodySemibold)
                            .foregroundStyle(.primary)
                            .lineLimit(1)

                        Spacer(minLength: 8)

                        if !relativeTime.isEmpty {
                            FriendRowTimeLeaf(
                                friendshipID: friend.friendship_id,
                                relativeTime: relativeTime,
                                notifications: notifications
                            )
                        }
                    }
                }

                FriendRowSubtitleLeaf(
                    friendshipID: friend.friendship_id,
                    fallbackPreview: fallbackPreview,
                    isLastMessageRecalled: isLastMessageRecalled,
                    lineLimit: dynamicTypeSize.isAccessibilitySize ? 2 : 1,
                    notifications: notifications,
                    friendRealtime: friendRealtime
                )
            }

            FriendRowUnreadDot(
                friendshipID: friend.friendship_id,
                notifications: notifications
            )

            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
        }
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, minHeight: 62, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

struct FriendChatView: View {
    var app: AppState
    let friendshipID: String
    let initialFriend: FriendEntry?
    var initialDraft: String = ""
    let isTabVisible: Bool
    var onDraftChanged: (String, String) -> Void = { _, _ in }
    var onFriendUpdated: (FriendEntry) -> Void = { _ in }
    var onUnfriended: (String) -> Void = { _ in }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    @State private var friendship: FriendEntry?
    @State private var messages: [FriendMessage] = []
    @State private var displayItems: [DisplayMessage] = []
    @State private var nextRecallExpiryDate: Date?
    @State private var scrollViewportHeight: CGFloat = 0
    @State private var hasMoreMessages = false
    @State private var hasLoadedInitialMessages = false
    @State private var isLoading = false
    @State private var isLoadingOlder = false
    @State private var olderMessagesTask: Task<Void, Never>?
    @State private var refreshMessagesTask: Task<Void, Never>?
    @State private var olderMessagesGeneration = 0
    @State private var loadError: String?
    @State private var isUnavailable = false

    @State private var hasNonEmptyDraft = false
    @State private var replyingToMessage: FriendMessageReply?
    @State private var composerCommand: FriendComposerCommand?
    @State private var nextComposerCommandID = 0
    @State private var pendingOutgoingMessages: [LocalOutgoingMessage] = []
    @State private var inFlightLocalMessageID: UUID?
    @State private var failedSendAttempt: FailedFriendSend?
    @State private var sendDrainTask: Task<Void, Never>?
    @State private var spamGuard = ChatSpamGuard()
    @State private var rateLimitNotice: RateLimitCooldownNotice?
    @State private var rateLimitNoticeTask: Task<Void, Never>?
    @State private var profanityBannerMessage: String?
    @State private var rateLimitShakeCount = 0
    @State private var sendErrorPulse = 0

    @State private var activeReactionMessageID: String?
    @State private var reactionHapticTrigger = 0
    @State private var confirmedReactionsByMessageID: [String: [FriendMessageReaction]] = [:]
    @State private var desiredReactionByMessageID: [String: DesiredReactionTarget] = [:]
    @State private var reactionTasksByMessageID: [String: Task<Void, Never>] = [:]
    @State private var pendingRecallMessageID: String?
    @State private var recallingMessageIDs: Set<String> = []
    @State private var recallClockDate = Date()

    @State private var stableIDByServerMessageID: [String: String] = [:]
    @State private var liveAnimatedIDs: Set<String> = []
    @State private var messageDates: [String: Date] = [:]
    @State private var messageDateOrder: [String] = []
    @State private var cachedTimestampsByMessageID: [String: CachedMessageTimestamp] = [:]
    @State private var inFlightFullLoadIDs: Set<UUID> = []
    @State private var lastRealtimeSequence = 0
    @State private var hasInitializedRealtimeSequence = false

    @State private var typingFriendshipID: String?
    @State private var lastTypingTrueSentAt: Date = .distantPast
    @State private var typingStopTask: Task<Void, Never>?

    @State private var isNearLatest = true
    @State private var lastStableNearLatest = true
    @State private var lastAnchorBoundsHeight: CGFloat = 0
    @State private var hasUnseenReply = false
    @State private var scrollRequest = 0
    @State private var pendingPrependAnchorID: String?
    @State private var prependAnchorNonce = 0
    @State private var pendingGreetingWithDraft: GreetingStarter?
    @State private var recalledMessageIDs: Set<String> = []
    @State private var reactionMutationEpochByMessageID: [String: Int] = [:]
    @State private var incomingReplyHapticTrigger = 0
    @State private var copyFeedbackPulse = 0
    @State private var mutationEpoch = 0
    @State private var loadGeneration = 0

    @State private var showsProfile = false
    @State private var pendingDismissAfterProfile = false
    @State private var isUnfriending = false
    @State private var statusToast: StatusToast?
    @State private var showsOfflinePill = false
    @State private var needsReconnectRefresh = false
    @State private var pendingEditFailedAttempt: FailedFriendSend?
    @State private var pendingDiscardFailedAttempt: FailedFriendSend?
    @State private var isViewVisible = false

    private struct CachedMessageTimestamp {
        let rawCreatedAt: String
        let date: Date?
        let shortLabel: String
    }

    private enum TranscriptAnchor: Hashable {
        case latest
    }

    private enum DesiredReactionTarget: Equatable {
        case none
        case emoji(String)

        var emojiValue: String? {
            switch self {
            case .none: nil
            case .emoji(let value): value
            }
        }

        var requestPayload: String {
            switch self {
            case .none: ""
            case .emoji(let value): value
            }
        }
    }

    private struct ChatPollKey: Equatable {
        let friendshipID: String
        let userID: String?
        let isActive: Bool
        let isRealtimeConnected: Bool
    }

    private struct LocalOutgoingMessage: Identifiable, Equatable {
        let id: UUID
        let text: String
        let createdAt: Date
        let replyTo: FriendMessageReply?

        init(
            id: UUID = UUID(),
            text: String,
            createdAt: Date = Date(),
            replyTo: FriendMessageReply? = nil
        ) {
            self.id = id
            self.text = text
            self.createdAt = createdAt
            self.replyTo = replyTo
        }

        var stableDisplayID: String {
            "local-\(id.uuidString)"
        }
    }

    private struct FailedFriendSend: Equatable {
        let message: LocalOutgoingMessage
        let error: String
    }

    private struct DisplayMessage: Identifiable, Equatable {
        let id: String
        let serverMessageID: String?
        let isMine: Bool
        let senderName: String
        let body: String
        let replyTo: FriendMessageReply?
        let createdAt: Date?
        let timestampLabel: String
        let isPending: Bool
        let isQueuedBehindFailure: Bool
        let isRecalled: Bool
        let canRecall: Bool
        let localMessageID: UUID?
        var reactions: [FriendMessageReaction]
        var isFirstItem: Bool
        var isFirstInRun: Bool
        var isLastInRun: Bool
        var timestampMarker: String?
    }

    private struct GreetingStarter: Identifiable {
        let id: String
        let title: String
        let symbol: String
    }

    private static let greetingStarters: [GreetingStarter] = [
        GreetingStarter(id: "hi", title: "Chào cậu!", symbol: "hand.wave.fill"),
        GreetingStarter(id: "how", title: "Hôm nay cậu thế nào?", symbol: "sun.max.fill"),
        GreetingStarter(id: "free", title: "Cậu đang rảnh không?", symbol: "bubble.left.fill")
    ]

    private var peerName: String {
        let current = friendship?.display_name ?? initialFriend?.display_name ?? ""
        let trimmed = current.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? "Trò chuyện" : trimmed
    }

    private var peerFriendCode: String {
        let raw = friendship?.friend_code ?? initialFriend?.friend_code ?? ""
        return raw.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var isPeerTyping: Bool {
        !isUnavailable && app.friendRealtime.isPeerTyping(friendshipID)
    }

    private var isActivelyViewingChat: Bool {
        isViewVisible && isTabVisible && scenePhase == .active
    }

    private var canSend: Bool {
        !isUnavailable
            && !isUnfriending
            && failedSendAttempt == nil
    }

    private var showsWelcomeState: Bool {
        hasLoadedInitialMessages && displayItems.isEmpty && !isLoading && loadError == nil && !isUnavailable
    }

    private var messageSpring: Animation? {
        AppTheme.motion(.spring(response: 0.32, dampingFraction: 0.82), reduceMotion: reduceMotion)
    }

    var body: some View {
        applyLifecycleModifiers(
            to: applyTaskModifiers(
                to: applyPresentationModifiers(to: chatContentStack)
            )
        )
    }

    private var chatContentStack: some View {
        VStack(spacing: 0) {
            if showsOfflinePill && !isUnavailable && !isLoading {
                HStack(spacing: 6) {
                    ProgressView()
                        .controlSize(.mini)
                        .accessibilityHidden(true)
                    Text("Đang kết nối lại…")
                        .font(AppTheme.captionMedium)
                        .foregroundStyle(.secondary)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(AppTheme.pillTrackBackground, in: Capsule())
                .padding(.top, 6)
                .padding(.bottom, 2)
                .transition(AppTheme.feedbackAppearance)
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Đang kết nối lại cuộc trò chuyện")
            }

            if let loadError, !displayItems.isEmpty {
                Group {
                    if dynamicTypeSize.isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 8) {
                            NoticeBanner(
                                symbol: "exclamationmark.triangle.fill",
                                tint: AppTheme.statusWarning,
                                text: loadError
                            )
                            if !isUnavailable {
                                inlineLoadRetryButton(fullWidth: true)
                            }
                        }
                    } else {
                        HStack(spacing: 10) {
                            NoticeBanner(
                                symbol: "exclamationmark.triangle.fill",
                                tint: AppTheme.statusWarning,
                                text: loadError
                            )
                            if !isUnavailable {
                                inlineLoadRetryButton(fullWidth: false)
                            }
                        }
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 8)
                .frame(maxWidth: AppLayout.readingMaxWidth)
                .frame(maxWidth: .infinity)
            }

            transcript

            if showsWelcomeState && !dynamicTypeSize.isAccessibilitySize {
                quickGreetingStrip
            }

            if !isUnavailable {
                if let profanityBannerMessage {
                    NoticeBanner(
                        symbol: "hand.raised.fill",
                        tint: AppTheme.statusCritical,
                        text: profanityBannerMessage,
                        onDismiss: {
                            withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                                self.profanityBannerMessage = nil
                            }
                        }
                    )
                    .padding(.horizontal, AppLayout.pageHorizontal)
                    .padding(.top, 8)
                    .frame(maxWidth: AppLayout.readingMaxWidth)
                    .frame(maxWidth: .infinity)
                    .transition(AppTheme.feedbackAppearance)
                }

                if let rateLimitNotice {
                    RateLimitCountdownBanner(notice: rateLimitNotice)
                        .padding(.horizontal, AppLayout.pageHorizontal)
                        .padding(.top, 8)
                        .frame(maxWidth: AppLayout.readingMaxWidth)
                        .frame(maxWidth: .infinity)
                        .transition(AppTheme.feedbackAppearance)
                }

                if failedSendAttempt != nil {
                    HStack(spacing: 6) {
                        Image(systemName: "exclamationmark.circle.fill")
                            .font(.caption)
                            .foregroundStyle(AppTheme.statusWarning)
                            .accessibilityHidden(true)
                        Text("Chưa gửi được. Chọn gửi lại, sửa hoặc bỏ.")
                            .font(AppTheme.caption)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: AppLayout.readingMaxWidth, alignment: .leading)
                    .padding(.horizontal, AppLayout.pageHorizontal)
                    .padding(.top, 8)
                    .frame(maxWidth: .infinity)
                }

                FriendChatComposerBar(
                    friendshipID: friendshipID,
                    peerName: peerName,
                    initialDraft: initialDraft,
                    canSend: canSend,
                    isInputDisabled: isUnavailable || isUnfriending,
                    replyingTo: replyingToMessage,
                    command: composerCommand,
                    onCancelReply: {
                        withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                            replyingToMessage = nil
                        }
                    },
                    onDraftPresenceChanged: { isNonEmpty in
                        if hasNonEmptyDraft != isNonEmpty {
                            hasNonEmptyDraft = isNonEmpty
                        }
                    },
                    onSyncDraftText: { targetID, text in
                        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
                        if trimmed.isEmpty,
                           targetID == friendshipID,
                           app.session != nil,
                           let failed = failedSendAttempt {
                            onDraftChanged(targetID, failed.message.text)
                        } else {
                            onDraftChanged(targetID, text)
                        }
                    },
                    onTypingActivity: { isTyping in
                        handleOutgoingTypingActivity(isTyping: isTyping)
                    },
                    onSend: { text in
                        startSending(text: text)
                    }
                )
            } else {
                unavailableBar
            }
        }
        .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: showsOfflinePill)
        .modifier(HorizontalShakeEffect(amount: reduceMotion ? 0 : 10, animatableData: CGFloat(rateLimitShakeCount)))
        .background(AppTheme.canvasBackground.ignoresSafeArea())
        .statusToast($statusToast)
        .navigationTitle(peerName)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.hidden, for: .tabBar)
        .toolbar {
            ToolbarItem(placement: .principal) {
                conversationTitle
            }

            ToolbarItem(placement: .topBarTrailing) {
                conversationInfoButton
            }
        }
    }

    private func applyPresentationModifiers<Content: View>(to content: Content) -> some View {
        content
            .sheet(isPresented: $showsProfile, onDismiss: {
                if pendingDismissAfterProfile {
                    pendingDismissAfterProfile = false
                    dismiss()
                }
            }) {
                FriendProfileSheet(
                    peerName: peerName,
                    friendCode: peerFriendCode,
                    isUnavailable: isUnavailable,
                    isUnfriending: isUnfriending,
                    onRefresh: {
                        startRefreshMessagesTask(showSpinner: false)
                    },
                    onUnfriend: {
                        try await performUnfriend()
                    }
                )
            }
            .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.45), trigger: incomingReplyHapticTrigger)
            .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.6), trigger: reactionHapticTrigger)
            .sensoryFeedback(.error, trigger: rateLimitShakeCount)
            .sensoryFeedback(.error, trigger: sendErrorPulse)
            .sensoryFeedback(.success, trigger: copyFeedbackPulse)
            .confirmationDialog(
                "Thay thế bản nháp hiện tại?",
                isPresented: Binding(
                    get: { pendingEditFailedAttempt != nil },
                    set: { if !$0 { pendingEditFailedAttempt = nil } }
                ),
                titleVisibility: .visible
            ) {
                if let attempt = pendingEditFailedAttempt {
                    Button("Thay thế bản nháp", role: .destructive) {
                        pendingEditFailedAttempt = nil
                        restoreFailedAttemptToComposer(attempt)
                    }
                }
                Button("Giữ bản nháp", role: .cancel) {
                    pendingEditFailedAttempt = nil
                }
            } message: {
                Text("Nội dung bạn đang soạn sẽ được thay bằng tin nhắn chưa gửi để chỉnh sửa.")
            }
            .confirmationDialog(
                "Bỏ tin nhắn chưa gửi?",
                isPresented: Binding(
                    get: { pendingDiscardFailedAttempt != nil },
                    set: { if !$0 { pendingDiscardFailedAttempt = nil } }
                ),
                titleVisibility: .visible
            ) {
                Button("Bỏ tin nhắn", role: .destructive) {
                    pendingDiscardFailedAttempt = nil
                    failedSendAttempt = nil
                    rebuildDisplayItems()
                    if !pendingOutgoingMessages.isEmpty {
                        ensureSendQueueDraining()
                    }
                }
                Button("Giữ lại", role: .cancel) {
                    pendingDiscardFailedAttempt = nil
                }
            } message: {
                Text("Tin nhắn lỗi sẽ bị xóa và không được gửi đi.")
            }
            .confirmationDialog(
                "Gửi lời chào và xóa bản nháp?",
                isPresented: Binding(
                    get: { pendingGreetingWithDraft != nil },
                    set: { if !$0 { pendingGreetingWithDraft = nil } }
                ),
                titleVisibility: .visible
            ) {
                if let starter = pendingGreetingWithDraft {
                    Button("Gửi lời chào", role: .destructive) {
                        pendingGreetingWithDraft = nil
                        dismissKeyboard()
                        if startSending(text: starter.title) {
                            issueComposerCommand(.clear)
                        }
                    }
                }
                Button("Giữ bản nháp", role: .cancel) {
                    pendingGreetingWithDraft = nil
                }
            } message: {
                Text("Nội dung bạn đang soạn trong ô nhập sẽ bị xóa.")
            }
            .confirmationDialog(
                "Thu hồi tin nhắn này?",
                isPresented: Binding(
                    get: { pendingRecallMessageID != nil },
                    set: { if !$0 { pendingRecallMessageID = nil } }
                ),
                titleVisibility: .visible
            ) {
                if let messageID = pendingRecallMessageID {
                    Button("Thu hồi", role: .destructive) {
                        pendingRecallMessageID = nil
                        Task { await recallMessage(messageID: messageID) }
                    }
                }
                Button("Giữ lại", role: .cancel) {
                    pendingRecallMessageID = nil
                }
            } message: {
                Text("Tin nhắn sẽ bị thu hồi với cả hai người và không thể khôi phục.")
            }
    }

    private func applyTaskModifiers<Content: View>(to content: Content) -> some View {
        content
            .task(id: nextRecallExpiryDate) {
                guard let expiryDate = nextRecallExpiryDate else { return }
                let waitSeconds = max(0.5, expiryDate.timeIntervalSinceNow + 0.5)
                try? await Task.sleep(for: .seconds(waitSeconds))
                guard !Task.isCancelled else { return }
                recallClockDate = Date()
                rebuildDisplayItems()
            }
            .task(id: app.friendRealtime.isConnected) {
                if app.friendRealtime.isConnected {
                    showsOfflinePill = false
                } else {
                    try? await Task.sleep(for: .milliseconds(1500))
                    guard !Task.isCancelled, !app.friendRealtime.isConnected else { return }
                    showsOfflinePill = true
                }
            }
            .task(id: friendshipID) {
                await resetAndLoadThreadForFriendshipChange()
            }
            .task(id: ChatPollKey(
                friendshipID: friendshipID,
                userID: app.session?.userID,
                isActive: isActivelyViewingChat && app.session != nil && !isUnavailable,
                isRealtimeConnected: app.friendRealtime.isConnected
            )) {
                await runChatFallbackPolling()
            }
    }

    private func inlineLoadRetryButton(fullWidth: Bool) -> some View {
        Button {
            startRefreshMessagesTask(showSpinner: false)
        } label: {
            Text("Thử lại")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: AppLayout.minTouchTarget)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
    }

    private func startRefreshMessagesTask(
        showSpinner: Bool,
        isBackgroundPoll: Bool = false,
        resetInitialLoad: Bool = false
    ) {
        refreshMessagesTask?.cancel()
        refreshMessagesTask = Task {
            if resetInitialLoad {
                hasLoadedInitialMessages = false
            }
            _ = await loadMessages(showSpinner: showSpinner, isBackgroundPoll: isBackgroundPoll)
        }
    }

    private func resetAndLoadThreadForFriendshipChange() async {
        stopOutgoingTyping(sendFalseIfActive: true)
        refreshMessagesTask?.cancel()
        refreshMessagesTask = nil
        olderMessagesGeneration += 1
        olderMessagesTask?.cancel()
        olderMessagesTask = nil
        sendDrainTask?.cancel()
        sendDrainTask = nil
        inFlightLocalMessageID = nil
        clearRateLimitCooldown()
        profanityBannerMessage = nil
        activeReactionMessageID = nil
        pendingRecallMessageID = nil
        recallingMessageIDs.removeAll()
        recallClockDate = Date()
        pendingEditFailedAttempt = nil
        pendingDiscardFailedAttempt = nil
        for task in reactionTasksByMessageID.values {
            task.cancel()
        }
        reactionTasksByMessageID.removeAll()
        desiredReactionByMessageID.removeAll()
        confirmedReactionsByMessageID.removeAll()
        recalledMessageIDs.removeAll()
        reactionMutationEpochByMessageID.removeAll()
        stableIDByServerMessageID.removeAll()
        liveAnimatedIDs.removeAll()
        messageDates.removeAll()
        messageDateOrder.removeAll()
        cachedTimestampsByMessageID.removeAll()
        inFlightFullLoadIDs.removeAll()
        spamGuard = ChatSpamGuard()
        statusToast = nil
        scrollViewportHeight = 0
        lastStableNearLatest = true
        lastAnchorBoundsHeight = 0
        pendingPrependAnchorID = nil
        pendingGreetingWithDraft = nil
        hasInitializedRealtimeSequence = true
        lastRealtimeSequence = app.friendRealtime.eventSequence
        friendship = initialFriend
        messages = []
        hasMoreMessages = false
        hasLoadedInitialMessages = false
        isLoadingOlder = false
        let restoredDraft = initialDraft
        replyingToMessage = nil
        composerCommand = nil
        needsReconnectRefresh = false
        hasNonEmptyDraft = !restoredDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        loadError = nil
        pendingOutgoingMessages = []
        failedSendAttempt = nil
        rebuildDisplayItems()
        isUnavailable = false
        isNearLatest = true
        hasUnseenReply = false
        showsProfile = false
        pendingDismissAfterProfile = false
        mutationEpoch += 1
        loadGeneration += 1
        syncActiveNotificationThread()
        await loadMessages(showSpinner: true)
        await app.notifications.promptPermissionInContextIfNeeded(for: app.session, api: app.api)
    }

    private func runChatFallbackPolling() async {
        guard isActivelyViewingChat,
              app.session != nil,
              !isUnavailable,
              !app.friendRealtime.isConnected else {
            return
        }
        var consecutiveErrors = 0
        while !Task.isCancelled {
            let baseSeconds = consecutiveErrors == 0 ? 6.0 : min(48.0, 6.0 * Double(1 << min(consecutiveErrors, 3)))
            let jitteredSeconds = baseSeconds * Double.random(in: 0.85...1.15)
            try? await Task.sleep(for: .seconds(jitteredSeconds))
            guard !Task.isCancelled,
                  isActivelyViewingChat,
                  app.session != nil,
                  !isUnavailable,
                  !app.friendRealtime.isConnected else {
                break
            }
            if isLoading || !pendingOutgoingMessages.isEmpty || isUnfriending { continue }
            let succeeded = await loadMessages(showSpinner: false, isBackgroundPoll: true, incremental: false)
            consecutiveErrors = succeeded ? 0 : min(consecutiveErrors + 1, 4)
        }
    }

    private func applyLifecycleModifiers<Content: View>(to content: Content) -> some View {
        content
            .onAppear {
                isViewVisible = true
                if !hasInitializedRealtimeSequence {
                    hasInitializedRealtimeSequence = true
                    lastRealtimeSequence = app.friendRealtime.eventSequence
                } else {
                    consumeRealtimeEvents()
                }
                syncActiveNotificationThread()
                markLatestLoadedMessageSeenIfVisible()
                consumePendingReconnectRefreshIfVisible()
            }
            .onChange(of: app.friendRealtime.eventSequence(for: friendshipID)) { _, _ in
                consumeRealtimeEvents()
            }
            .onChange(of: app.friendRealtime.reconnectNonce) { _, _ in
                guard app.session != nil, !isUnavailable else { return }
                if isActivelyViewingChat {
                    needsReconnectRefresh = false
                    startRefreshMessagesTask(showSpinner: false, isBackgroundPoll: true)
                } else {
                    needsReconnectRefresh = true
                }
            }
            .onChange(of: scenePhase) { _, newPhase in
                syncActiveNotificationThread()
                if newPhase == .active {
                    rebuildDisplayItems()
                    markLatestLoadedMessageSeenIfVisible()
                    consumePendingReconnectRefreshIfVisible()
                } else {
                    stopOutgoingTyping(sendFalseIfActive: true)
                    activeReactionMessageID = nil
                    pendingRecallMessageID = nil
                }
            }
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.significantTimeChangeNotification)) { _ in
                rebuildDisplayItems()
            }
            .onChange(of: isTabVisible) { _, visible in
                syncActiveNotificationThread()
                if visible {
                    markLatestLoadedMessageSeenIfVisible()
                    consumePendingReconnectRefreshIfVisible()
                } else {
                    stopOutgoingTyping(sendFalseIfActive: true)
                    activeReactionMessageID = nil
                    pendingRecallMessageID = nil
                }
            }
            .onChange(of: isUnavailable) { _, unavailable in
                syncActiveNotificationThread()
                if unavailable {
                    stopOutgoingTyping(sendFalseIfActive: false)
                    activeReactionMessageID = nil
                    pendingRecallMessageID = nil
                    replyingToMessage = nil
                }
            }
            .onDisappear {
                handleViewDisappear()
            }
            .onReceive(NotificationCenter.default.publisher(for: .NSSystemTimeZoneDidChange)) { _ in
                cachedTimestampsByMessageID.removeAll(keepingCapacity: true)
                if !messages.isEmpty {
                    rebuildDisplayItems()
                }
            }
    }

    private func handleViewDisappear() {
        isViewVisible = false
        app.notifications.clearActiveThread(ifMatching: .friend(friendshipID))
        app.friendRealtime.clearPinnedFriendship(ifMatching: friendshipID)
        stopOutgoingTyping(sendFalseIfActive: true)
        refreshMessagesTask?.cancel()
        refreshMessagesTask = nil
        olderMessagesGeneration += 1
        olderMessagesTask?.cancel()
        olderMessagesTask = nil
        isLoadingOlder = false
        dismissKeyboard()
        clearRateLimitCooldown()
        activeReactionMessageID = nil
        pendingRecallMessageID = nil
        if app.session != nil, !hasNonEmptyDraft, let failed = failedSendAttempt {
            onDraftChanged(friendshipID, failed.message.text)
        }
        if app.session == nil {
            sendDrainTask?.cancel()
            sendDrainTask = nil
            inFlightLocalMessageID = nil
            for task in reactionTasksByMessageID.values {
                task.cancel()
            }
            reactionTasksByMessageID.removeAll()
            desiredReactionByMessageID.removeAll()
        }
    }

    private var conversationTitle: some View {
        HStack(spacing: 8) {
            if !dynamicTypeSize.isAccessibilitySize {
                FriendAvatarBadge(displayName: peerName, size: 30)
            }

            VStack(alignment: .leading, spacing: 0) {
                Text(peerName)
                    .font(AppTheme.font(.subheadline, weight: .semibold))
                    .foregroundStyle(.primary)
                    .lineLimit(1)

                FriendChatTitleSubtitle(
                    friendshipID: friendshipID,
                    isUnavailable: isUnavailable,
                    peerFriendCode: peerFriendCode,
                    reduceMotion: reduceMotion,
                    friendRealtime: app.friendRealtime
                )
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    private var conversationInfoButton: some View {
        Button(action: openProfile) {
            Label("Thông tin bạn bè", systemImage: "info.circle")
        }
        .accessibilityLabel("Thông tin và tùy chọn cuộc trò chuyện")
    }

    @ViewBuilder
    private var transcript: some View {
        if !hasLoadedInitialMessages {
            HStack(spacing: 10) {
                ProgressView()
                    .accessibilityHidden(true)
                Text("Đang tải tin nhắn…")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if displayItems.isEmpty {
            emptyTranscript
        } else {
            messagesTranscript
        }
    }

    private var emptyTranscript: some View {
        ScrollView {
            ZStack(alignment: showsWelcomeState ? .center : .bottom) {
                Color.clear
                    .frame(width: 1)
                    .containerRelativeFrame(.vertical)
                    .accessibilityHidden(true)

                VStack(alignment: showsWelcomeState ? .center : .leading, spacing: 0) {
                    if let loadError {
                        VStack(alignment: .leading, spacing: 8) {
                            NoticeBanner(
                                symbol: "exclamationmark.triangle.fill",
                                tint: AppTheme.statusWarning,
                                text: loadError
                            )
                            if !isUnavailable {
                                Button {
                                    startRefreshMessagesTask(showSpinner: messages.isEmpty, resetInitialLoad: true)
                                } label: {
                                    Label("Thử lại", systemImage: "arrow.clockwise")
                                        .font(AppTheme.detailSemibold)
                                        .frame(minHeight: AppLayout.minTouchTarget)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                            }
                        }
                        .padding(.bottom, 12)
                    }

                    if showsWelcomeState {
                        welcomeHeader
                        if dynamicTypeSize.isAccessibilitySize {
                            quickGreetingStrip
                                .padding(.top, 12)
                        }
                        FriendChatTypingRow(
                            friendshipID: friendshipID,
                            peerName: peerName,
                            isUnavailable: isUnavailable,
                            isVisible: isTabVisible && isViewVisible,
                            hasMessages: false,
                            reduceMotion: reduceMotion,
                            friendRealtime: app.friendRealtime,
                            onTypingStarted: {}
                        )
                        .padding(.top, 12)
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
        .refreshable {
            await loadMessages(showSpinner: false)
        }
    }

    private var messagesTranscript: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if hasMoreMessages && !messages.isEmpty {
                        HStack {
                            Spacer()
                            Button {
                                startLoadingOlderMessages()
                            } label: {
                                HStack(spacing: 6) {
                                    if isLoadingOlder {
                                        ProgressView()
                                            .controlSize(.small)
                                            .accessibilityHidden(true)
                                    }
                                    Text(isLoadingOlder ? "Đang tải…" : "Tải tin nhắn cũ hơn")
                                        .font(AppTheme.captionMedium)
                                }
                                .padding(.horizontal, 12)
                                .frame(minHeight: 44)
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .disabled(isLoadingOlder)
                            Spacer()
                        }
                        .padding(.bottom, 10)
                    }

                    ForEach(displayItems) { item in
                        let showsReactionBar = item.serverMessageID != nil && !item.isRecalled && activeReactionMessageID == item.serverMessageID
                        let canRecallItem = item.canRecall && !isUnavailable && item.serverMessageID.map { !recallingMessageIDs.contains($0) } == true

                        FriendMessageBubble(
                            text: item.body,
                            sender: item.senderName,
                            replyTo: item.replyTo,
                            timestampLabel: item.timestampLabel,
                            timestampMarker: item.timestampMarker,
                            isOutgoing: item.isMine,
                            isFirstInRun: item.isFirstInRun,
                            isLastInRun: item.isLastInRun,
                            showsAvatar: !item.isMine && item.isLastInRun,
                            isPending: item.isPending,
                            isQueuedBehindFailure: item.isQueuedBehindFailure,
                            isRecalled: item.isRecalled,
                            canReact: item.serverMessageID != nil && !item.isPending && !item.isRecalled && !isUnavailable,
                            canRecall: canRecallItem,
                            reactions: item.reactions,
                            showsReactionBar: showsReactionBar,
                            increasedContrast: contrast == .increased,
                            onTapBubble: {
                                dismissKeyboard()
                                if activeReactionMessageID != nil {
                                    withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                        activeReactionMessageID = nil
                                    }
                                }
                            },
                            onReply: {
                                guard let serverID = item.serverMessageID, !item.isRecalled, !isUnavailable else { return }
                                if activeReactionMessageID != nil {
                                    withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                        activeReactionMessageID = nil
                                    }
                                }
                                withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                    replyingToMessage = FriendMessageReply(
                                        messageID: serverID,
                                        senderName: item.senderName,
                                        body: item.body,
                                        recalled: false
                                    )
                                }
                                issueComposerCommand(.focus)
                            },
                            onTapReplyQuote: { targetMessageID in
                                guard let target = displayItems.first(where: { $0.serverMessageID == targetMessageID }) else {
                                    return
                                }
                                withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                                    proxy.scrollTo(target.id, anchor: .center)
                                }
                            },
                            onCopy: {
                                guard !item.isRecalled else { return }
                                PrivateClipboard.copy(item.body)
                                copyFeedbackPulse += 1
                                statusToast = StatusToast(message: "Đã sao chép tin nhắn")
                                if activeReactionMessageID != nil {
                                    withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                        activeReactionMessageID = nil
                                    }
                                }
                            },
                            onRecall: {
                                guard let serverID = item.serverMessageID, canRecallItem else { return }
                                dismissKeyboard()
                                if activeReactionMessageID != nil {
                                    withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                        activeReactionMessageID = nil
                                    }
                                }
                                pendingRecallMessageID = serverID
                            },
                            onToggleReactionBar: {
                                guard let serverID = item.serverMessageID, !item.isRecalled, !isUnavailable else { return }
                                dismissKeyboard()
                                reactionHapticTrigger += 1
                                let opening = activeReactionMessageID != serverID
                                withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                    activeReactionMessageID = opening ? serverID : nil
                                }
                                if opening {
                                    Task {
                                        try? await Task.sleep(for: .milliseconds(60))
                                        guard !Task.isCancelled, activeReactionMessageID == serverID else { return }
                                        withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                                            proxy.scrollTo(item.id, anchor: .center)
                                        }
                                    }
                                }
                            },
                            onSelectReaction: { emoji in
                                guard let serverID = item.serverMessageID, !item.isRecalled else { return }
                                if activeReactionMessageID != nil {
                                    withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                        activeReactionMessageID = nil
                                    }
                                }
                                toggleReaction(emoji: emoji, messageID: serverID)
                            }
                        )
                        .equatable()
                        .id(item.id)
                        .transition(
                            liveAnimatedIDs.contains(item.id)
                                ? bubbleTransition(isOutgoing: item.isMine)
                                : .identity
                        )
                        .padding(.top, item.isFirstItem ? 4 : (item.isFirstInRun ? 12 : 3))

                        if let failedSendAttempt,
                           let localID = item.localMessageID,
                           failedSendAttempt.message.id == localID {
                            failedMessageActions(failedSendAttempt)
                                .padding(.top, 4)
                        }
                    }

                    FriendChatTypingRow(
                        friendshipID: friendshipID,
                        peerName: peerName,
                        isUnavailable: isUnavailable,
                        isVisible: isTabVisible && isViewVisible,
                        hasMessages: true,
                        reduceMotion: reduceMotion,
                        friendRealtime: app.friendRealtime,
                        onTypingStarted: {
                            if isNearLatest {
                                scrollRequest += 1
                            }
                        }
                    )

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
                .scrollTargetLayout()
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 16)
                .frame(maxWidth: AppLayout.readingMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .contentShape(Rectangle())
            .onTapGesture {
                dismissKeyboard()
                if activeReactionMessageID != nil {
                    withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                        activeReactionMessageID = nil
                    }
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .scrollBounceBehavior(.always)
            .defaultScrollAnchor(.bottom)
            .refreshable {
                await loadMessages(showSpinner: false)
            }
            .onGeometryChange(for: CGFloat.self) { geometry in
                geometry.size.height
            } action: { newHeight in
                let oldHeight = scrollViewportHeight
                scrollViewportHeight = newHeight
                if oldHeight > 0 && newHeight < oldHeight && lastStableNearLatest {
                    proxy.scrollTo(TranscriptAnchor.latest, anchor: .bottom)
                }
            }
            .overlay(alignment: .bottom) {
                let showJump = !isNearLatest
                Group {
                    if showJump {
                        jumpToLatestButton
                            .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                    }
                }
                .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: showJump)
            }
            .onChange(of: prependAnchorNonce) { _, _ in
                guard let anchorID = pendingPrependAnchorID else { return }
                pendingPrependAnchorID = nil
                var transaction = Transaction()
                transaction.disablesAnimations = true
                withTransaction(transaction) {
                    proxy.scrollTo(anchorID, anchor: .top)
                }
            }
            .onChange(of: scrollRequest) { _, _ in
                withAnimation(reduceMotion ? nil : AppTheme.feedbackAnimation) {
                    proxy.scrollTo(TranscriptAnchor.latest, anchor: .bottom)
                }
            }
        }
    }

    private var welcomeHeader: some View {
        VStack(spacing: 10) {
            FriendAvatarBadge(displayName: peerName, size: 76)

            VStack(spacing: 4) {
                Text(peerName)
                    .font(AppTheme.title2)
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.center)

                Text(peerFriendCode.isEmpty ? "Bạn bè" : peerFriendCode)
                    .font(AppTheme.detail.monospacedDigit())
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
    private var quickGreetingStrip: some View {
        if dynamicTypeSize.isAccessibilitySize {
            VStack(spacing: 10) {
                ForEach(Self.greetingStarters) { starter in
                    greetingPill(starter, fullWidth: true)
                }
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.bottom, 10)
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
        } else {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ForEach(Self.greetingStarters) { starter in
                        greetingPill(starter, fullWidth: false)
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 8)
            }
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
        }
    }

    private func greetingPill(_ starter: GreetingStarter, fullWidth: Bool) -> some View {
        Button {
            if hasNonEmptyDraft {
                pendingGreetingWithDraft = starter
                return
            }
            dismissKeyboard()
            _ = startSending(text: starter.title)
        } label: {
            Label(starter.title, systemImage: starter.symbol)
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
        .frame(maxWidth: 640, alignment: .trailing)
        .padding(.horizontal, 14)
        .padding(.bottom, 8)
    }

    private func failedMessageActions(_ attempt: FailedFriendSend) -> some View {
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
                            restoreFailedAttemptToComposer(attempt)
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
                    retryFailedSend(attempt)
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

    private var unavailableBar: some View {
        NoticeBanner(
            symbol: "person.fill.xmark",
            tint: AppTheme.statusWarning,
            text: loadError ?? "Kết nối bạn bè này không còn tồn tại."
        )
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.vertical, 12)
        .frame(maxWidth: AppLayout.readingMaxWidth)
        .frame(maxWidth: .infinity)
        .background(AppTheme.canvasBackground)
    }

    private func openProfile() {
        dismissKeyboard()
        activeReactionMessageID = nil
        showsProfile = true
    }

    private func dismissKeyboard() {
        AppTheme.dismissKeyboard()
    }

    private func issueComposerCommand(_ kind: FriendComposerCommand.Kind) {
        nextComposerCommandID += 1
        composerCommand = FriendComposerCommand(id: nextComposerCommandID, kind: kind)
    }

    private func restoreFailedAttemptToComposer(_ attempt: FailedFriendSend) {
        let restoredText = attempt.message.text
        let restoredReply = attempt.message.replyTo.flatMap { reply in
            recalledMessageIDs.contains(reply.messageID) ? nil : reply
        }
        failedSendAttempt = nil
        replyingToMessage = restoredReply
        rebuildDisplayItems()
        issueComposerCommand(.prefill(restoredText, focus: true))
        scrollRequest += 1
        if !pendingOutgoingMessages.isEmpty {
            ensureSendQueueDraining()
        }
    }

    private static let maxMessageDateCacheEntries = 512
    private static let messageDateEvictionBatchSize = 64

    private func cachedMessageDate(for raw: String) -> Date? {
        if let cached = messageDates[raw] {
            return cached
        }
        guard let date = CaseTextFormat.parseTimestamp(raw) else { return nil }
        if messageDates.count >= Self.maxMessageDateCacheEntries {
            let countToEvict = min(Self.messageDateEvictionBatchSize, messageDateOrder.count)
            if countToEvict > 0 {
                for evictedKey in messageDateOrder.prefix(countToEvict) {
                    messageDates.removeValue(forKey: evictedKey)
                }
                messageDateOrder.removeFirst(countToEvict)
            } else {
                messageDates.removeAll()
            }
        }
        messageDates[raw] = date
        messageDateOrder.append(raw)
        return date
    }

    private func cachedMessageTimestamp(for message: FriendMessage) -> (date: Date?, shortLabel: String) {
        if let cached = cachedTimestampsByMessageID[message.id],
           cached.rawCreatedAt == message.created_at {
            return (cached.date, cached.shortLabel)
        }
        let date = cachedMessageDate(for: message.created_at)
        let shortLabel = date != nil ? CaseTextFormat.shortTimestamp(message.created_at) : ""
        cachedTimestampsByMessageID[message.id] = CachedMessageTimestamp(
            rawCreatedAt: message.created_at,
            date: date,
            shortLabel: shortLabel
        )
        return (date, shortLabel)
    }

    private func rebuildDisplayItems() {
        let currentPeerName = peerName
        let calendar = Calendar.current
        let now = Date()

        var items: [DisplayMessage] = []
        items.reserveCapacity(messages.count + pendingOutgoingMessages.count + (failedSendAttempt == nil ? 0 : 1))
        var earliestRecallExpiry: Date?

        for message in messages {
            let stableID = stableIDByServerMessageID[message.id] ?? message.id
            let orderedReactions = message.recalled || message.reactions.isEmpty
                ? []
                : FriendReactionPalette.ordered(message.reactions)
            let cachedTimestamp = cachedMessageTimestamp(for: message)
            let createdDate = cachedTimestamp.date
            let timestampLabel = cachedTimestamp.shortLabel
            let canRecall: Bool
            if message.is_mine, !message.recalled, let createdDate {
                canRecall = recallClockDate.timeIntervalSince(createdDate) <= FriendMessage.recallWindowSeconds
                let expiry = createdDate.addingTimeInterval(FriendMessage.recallWindowSeconds)
                if expiry > recallClockDate {
                    if let currentEarliest = earliestRecallExpiry {
                        if expiry < currentEarliest {
                            earliestRecallExpiry = expiry
                        }
                    } else {
                        earliestRecallExpiry = expiry
                    }
                }
            } else {
                canRecall = false
            }
            items.append(
                DisplayMessage(
                    id: stableID,
                    serverMessageID: message.id,
                    isMine: message.is_mine,
                    senderName: message.is_mine ? "Bạn" : (message.sender_name.isEmpty ? currentPeerName : message.sender_name),
                    body: message.recalled ? "" : message.body,
                    replyTo: message.recalled ? nil : message.replyTo,
                    createdAt: createdDate,
                    timestampLabel: timestampLabel,
                    isPending: false,
                    isQueuedBehindFailure: false,
                    isRecalled: message.recalled,
                    canRecall: canRecall,
                    localMessageID: nil,
                    reactions: orderedReactions,
                    isFirstItem: false,
                    isFirstInRun: true,
                    isLastInRun: true
                )
            )
        }

        if let failedSendAttempt {
            let createdDate = failedSendAttempt.message.createdAt
            items.append(
                DisplayMessage(
                    id: failedSendAttempt.message.stableDisplayID,
                    serverMessageID: nil,
                    isMine: true,
                    senderName: "Bạn",
                    body: failedSendAttempt.message.text,
                    replyTo: failedSendAttempt.message.replyTo,
                    createdAt: createdDate,
                    timestampLabel: CaseTextFormat.shortTimestamp(from: createdDate),
                    isPending: false,
                    isQueuedBehindFailure: false,
                    isRecalled: false,
                    canRecall: false,
                    localMessageID: failedSendAttempt.message.id,
                    reactions: [],
                    isFirstItem: false,
                    isFirstInRun: true,
                    isLastInRun: true
                )
            )
        }

        for pending in pendingOutgoingMessages {
            let createdDate = pending.createdAt
            items.append(
                DisplayMessage(
                    id: pending.stableDisplayID,
                    serverMessageID: nil,
                    isMine: true,
                    senderName: "Bạn",
                    body: pending.text,
                    replyTo: pending.replyTo,
                    createdAt: createdDate,
                    timestampLabel: CaseTextFormat.shortTimestamp(from: createdDate),
                    isPending: true,
                    isQueuedBehindFailure: failedSendAttempt != nil,
                    isRecalled: false,
                    canRecall: false,
                    localMessageID: pending.id,
                    reactions: [],
                    isFirstItem: false,
                    isFirstInRun: true,
                    isLastInRun: true
                )
            )
        }

        let total = items.count
        let segmentStarts = items.indices.map { index in
            FriendChatTimestamp.startsSegment(
                at: items[index].createdAt,
                after: index > 0 ? items[index - 1].createdAt : nil,
                calendar: calendar
            )
        }
        for index in 0..<total {
            let currentIsMine = items[index].isMine
            let prevIsMine = index > 0 ? items[index - 1].isMine : nil
            let nextIsMine = index + 1 < total ? items[index + 1].isMine : nil
            items[index].isFirstItem = index == 0
            items[index].isFirstInRun = segmentStarts[index] || prevIsMine != currentIsMine
            items[index].isLastInRun = nextIsMine != currentIsMine || (index + 1 < total && segmentStarts[index + 1])
            if segmentStarts[index], let date = items[index].createdAt {
                items[index].timestampMarker = FriendChatTimestamp.label(for: date, now: now, calendar: calendar)
            }
        }

        if liveAnimatedIDs.count > 64 {
            let recentIDs = Set(items.suffix(64).map(\.id))
            liveAnimatedIDs.formIntersection(recentIDs)
        }
        if stableIDByServerMessageID.count > 256 {
            let activeServerIDs = Set(messages.map(\.id))
            stableIDByServerMessageID = stableIDByServerMessageID.filter { activeServerIDs.contains($0.key) }
        }
        if cachedTimestampsByMessageID.count > 256 {
            let activeServerIDs = Set(messages.map(\.id))
            cachedTimestampsByMessageID = cachedTimestampsByMessageID.filter { activeServerIDs.contains($0.key) }
        }
        if confirmedReactionsByMessageID.count > 256 {
            let activeServerIDs = Set(messages.map(\.id))
            confirmedReactionsByMessageID = confirmedReactionsByMessageID.filter {
                activeServerIDs.contains($0.key) || reactionTasksByMessageID[$0.key] != nil
            }
        }
        if reactionMutationEpochByMessageID.count > 256 {
            let activeServerIDs = Set(messages.map(\.id))
            reactionMutationEpochByMessageID = reactionMutationEpochByMessageID.filter {
                activeServerIDs.contains($0.key) || reactionTasksByMessageID[$0.key] != nil
            }
        }

        nextRecallExpiryDate = earliestRecallExpiry
        displayItems = items
    }

    private func recordConfirmedReactions(from serverMessages: [FriendMessage]) {
        for message in serverMessages {
            if message.recalled {
                reactionTasksByMessageID[message.id]?.cancel()
                reactionTasksByMessageID.removeValue(forKey: message.id)
                desiredReactionByMessageID.removeValue(forKey: message.id)
                confirmedReactionsByMessageID.removeValue(forKey: message.id)
                reactionMutationEpochByMessageID.removeValue(forKey: message.id)
            } else if reactionTasksByMessageID[message.id] == nil {
                confirmedReactionsByMessageID[message.id] = FriendReactionPalette.ordered(message.reactions)
            }
        }
    }

    private func pruneSettledOverrides(
        confirmedServerMessages: [FriendMessage],
        activeMessages: [FriendMessage],
        isFullSnapshot: Bool,
        settledSnapshotEpoch: Int?
    ) {
        if !recalledMessageIDs.isEmpty {
            for serverMessage in confirmedServerMessages where serverMessage.recalled {
                if !recallingMessageIDs.contains(serverMessage.id) {
                    recalledMessageIDs.remove(serverMessage.id)
                }
            }
            if isFullSnapshot || recalledMessageIDs.count > 256 {
                var activeWindowIDs = Set<String>()
                activeWindowIDs.reserveCapacity(activeMessages.count + recallingMessageIDs.count + 4)
                for message in activeMessages {
                    activeWindowIDs.insert(message.id)
                    if let replyID = message.replyTo?.messageID {
                        activeWindowIDs.insert(replyID)
                    }
                }
                for pending in pendingOutgoingMessages {
                    if let replyID = pending.replyTo?.messageID {
                        activeWindowIDs.insert(replyID)
                    }
                }
                if let failedReplyID = failedSendAttempt?.message.replyTo?.messageID {
                    activeWindowIDs.insert(failedReplyID)
                }
                if let activeReplyID = replyingToMessage?.messageID {
                    activeWindowIDs.insert(activeReplyID)
                }
                activeWindowIDs.formUnion(recallingMessageIDs)
                recalledMessageIDs.formIntersection(activeWindowIDs)
            }
        }
        if let settledSnapshotEpoch, !reactionMutationEpochByMessageID.isEmpty {
            reactionMutationEpochByMessageID = reactionMutationEpochByMessageID.filter { messageID, epoch in
                epoch > settledSnapshotEpoch || reactionTasksByMessageID[messageID] != nil
            }
        }
    }

    private func preservingInFlightReactions(
        in serverMessages: [FriendMessage],
        snapshotEpoch: Int
    ) -> [FriendMessage] {
        let hasLocalOverrides = !reactionTasksByMessageID.isEmpty
            || !recalledMessageIDs.isEmpty
            || !reactionMutationEpochByMessageID.isEmpty
        guard hasLocalOverrides else { return serverMessages }
        var localMessagesByID: [String: FriendMessage] = [:]
        for message in messages {
            localMessagesByID[message.id] = message
        }
        return serverMessages.map { rawMessage in
            if recalledMessageIDs.contains(rawMessage.id) && !rawMessage.recalled {
                let local = localMessagesByID[rawMessage.id]
                return FriendMessage(
                    id: rawMessage.id,
                    friendship_id: rawMessage.friendship_id,
                    is_mine: rawMessage.is_mine,
                    sender_name: rawMessage.sender_name,
                    body: "",
                    created_at: rawMessage.created_at,
                    recalled: true,
                    recalled_at: local?.recalled_at ?? rawMessage.recalled_at,
                    reactions: []
                )
            }
            guard !rawMessage.recalled else { return rawMessage }
            var message = rawMessage
            if let reply = message.replyTo,
               !reply.recalled,
               recalledMessageIDs.contains(reply.messageID) {
                message.replyTo = FriendMessageReply(
                    messageID: reply.messageID,
                    senderName: reply.senderName,
                    body: "",
                    recalled: true
                )
            }
            if reactionTasksByMessageID[message.id] != nil,
               let local = localMessagesByID[message.id], !local.recalled {
                message.reactions = local.reactions
                return message
            }
            if let reactionEpoch = reactionMutationEpochByMessageID[message.id],
               reactionEpoch > snapshotEpoch,
               let confirmed = confirmedReactionsByMessageID[message.id] {
                message.reactions = confirmed
                return message
            }
            return message
        }
    }

    private func patchReactionsInPlace(messageID: String, reactions: [FriendMessageReaction]) {
        let ordered = FriendReactionPalette.ordered(reactions)
        if let messageIndex = messages.firstIndex(where: { $0.id == messageID }) {
            guard !messages[messageIndex].recalled else { return }
            messages[messageIndex].reactions = ordered
        }
        if let displayIndex = displayItems.firstIndex(where: { $0.serverMessageID == messageID }) {
            guard !displayItems[displayIndex].isRecalled else { return }
            withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                displayItems[displayIndex].reactions = ordered
            }
        }
    }

    private func applyRecalledMessageInPlace(
        messageID: String,
        recalledAt: String?,
        isLatestHint: Bool
    ) {
        reactionTasksByMessageID[messageID]?.cancel()
        reactionTasksByMessageID.removeValue(forKey: messageID)
        desiredReactionByMessageID.removeValue(forKey: messageID)
        confirmedReactionsByMessageID.removeValue(forKey: messageID)
        reactionMutationEpochByMessageID.removeValue(forKey: messageID)
        if activeReactionMessageID == messageID {
            activeReactionMessageID = nil
        }
        if pendingRecallMessageID == messageID {
            pendingRecallMessageID = nil
        }
        if replyingToMessage?.messageID == messageID {
            replyingToMessage = nil
        }

        let isLatestLoaded = messages.last?.id == messageID
        var didMutateMessages = false
        if let failed = failedSendAttempt,
           failed.message.replyTo?.messageID == messageID {
            let clearedMessage = LocalOutgoingMessage(
                id: failed.message.id,
                text: failed.message.text,
                createdAt: failed.message.createdAt,
                replyTo: nil
            )
            failedSendAttempt = FailedFriendSend(message: clearedMessage, error: failed.error)
            didMutateMessages = true
        }
        for index in pendingOutgoingMessages.indices {
            if pendingOutgoingMessages[index].replyTo?.messageID == messageID {
                let pending = pendingOutgoingMessages[index]
                pendingOutgoingMessages[index] = LocalOutgoingMessage(
                    id: pending.id,
                    text: pending.text,
                    createdAt: pending.createdAt,
                    replyTo: nil
                )
                didMutateMessages = true
            }
        }
        for index in messages.indices {
            let existing = messages[index]
            if existing.id == messageID {
                let resolvedRecalledAt = recalledAt ?? existing.recalled_at
                let updated = FriendMessage(
                    id: existing.id,
                    friendship_id: existing.friendship_id,
                    is_mine: existing.is_mine,
                    sender_name: existing.sender_name,
                    body: "",
                    created_at: existing.created_at,
                    recalled: true,
                    recalled_at: resolvedRecalledAt,
                    reactions: []
                )
                if existing != updated {
                    messages[index] = updated
                    didMutateMessages = true
                }
            } else if let reply = existing.replyTo,
                      reply.messageID == messageID,
                      !reply.recalled {
                messages[index].replyTo = FriendMessageReply(
                    messageID: reply.messageID,
                    senderName: reply.senderName,
                    body: "",
                    recalled: true
                )
                didMutateMessages = true
            }
        }
        if didMutateMessages {
            withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                rebuildDisplayItems()
            }
        }

        if (isLatestHint || isLatestLoaded), let current = friendship {
            let nextUpdatedAt = recalledAt ?? current.updated_at
            let updated = FriendEntry(
                friendship_id: current.friendship_id,
                friend_code: current.friend_code,
                display_name: current.display_name,
                status: current.status,
                direction: current.direction,
                last_message_body: "",
                last_message_at: current.last_message_at,
                last_message_recalled: true,
                created_at: current.created_at,
                updated_at: nextUpdatedAt
            )
            if friendship != updated {
                friendship = updated
                onFriendUpdated(updated)
            }
        }
    }

    private func recallMessage(messageID: String) async {
        guard !isUnavailable,
              !recallingMessageIDs.contains(messageID),
              let expectedUserID = app.session?.userID else {
            return
        }
        let targetFriendshipID = friendshipID
        recallingMessageIDs.insert(messageID)
        mutationEpoch += 1
        defer {
            recallingMessageIDs.remove(messageID)
        }

        do {
            let recalled = try await app.authorized { auth in
                try await app.api.recallFriendMessage(
                    friendshipID: targetFriendshipID,
                    messageID: messageID,
                    for: auth
                )
            }
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID else {
                return
            }
            mutationEpoch += 1
            recalledMessageIDs.insert(messageID)
            reactionHapticTrigger += 1
            applyRecalledMessageInPlace(
                messageID: messageID,
                recalledAt: recalled.recalled_at,
                isLatestHint: messages.last?.id == messageID
            )
        } catch is CancellationError {
            return
        } catch let apiError as APIErr {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID else {
                return
            }
            if case .server(400, let rawMessage) = apiError,
               rawMessage.lowercased().contains("recall window expired") {
                recallClockDate = Date()
                rebuildDisplayItems()
            }
            statusToast = StatusToast(message: apiError.localizedDescription, tone: .warning)
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID else {
                return
            }
            statusToast = StatusToast(message: error.localizedDescription, tone: .warning)
        }
    }

    private func toggleReaction(emoji: String, messageID: String) {
        guard !isUnavailable,
              let expectedUserID = app.session?.userID,
              let currentIndex = messages.firstIndex(where: { $0.id == messageID }),
              !messages[currentIndex].recalled else {
            return
        }
        let currentReactions = messages[currentIndex].reactions
        if confirmedReactionsByMessageID[messageID] == nil {
            confirmedReactionsByMessageID[messageID] = FriendReactionPalette.ordered(currentReactions)
        }
        let currentDisplayedMyReaction = currentReactions.first(where: \.reacted_by_me)?.emoji
        let nextDesired: DesiredReactionTarget = currentDisplayedMyReaction == emoji ? .none : .emoji(emoji)
        desiredReactionByMessageID[messageID] = nextDesired

        let optimistic = FriendReactionPalette.applyingOptimisticToggle(emoji: emoji, to: currentReactions)
        reactionHapticTrigger += 1
        patchReactionsInPlace(messageID: messageID, reactions: optimistic)

        guard reactionTasksByMessageID[messageID] == nil else {
            return
        }

        let targetFriendshipID = friendshipID
        reactionTasksByMessageID[messageID] = Task {
            defer {
                if friendshipID == targetFriendshipID && app.session?.userID == expectedUserID {
                    reactionTasksByMessageID.removeValue(forKey: messageID)
                    desiredReactionByMessageID.removeValue(forKey: messageID)
                }
            }

            while !Task.isCancelled {
                guard app.session?.userID == expectedUserID,
                      friendshipID == targetFriendshipID,
                      !isUnavailable,
                      let desiredTarget = desiredReactionByMessageID[messageID] else {
                    break
                }
                let confirmed = confirmedReactionsByMessageID[messageID] ?? []
                let confirmedMyReaction = confirmed.first(where: \.reacted_by_me)?.emoji
                if desiredTarget.emojiValue == confirmedMyReaction {
                    patchReactionsInPlace(messageID: messageID, reactions: confirmed)
                    break
                }

                do {
                    let result = try await app.authorized { auth in
                        try await app.api.toggleFriendMessageReaction(
                            friendshipID: targetFriendshipID,
                            messageID: messageID,
                            emoji: desiredTarget.requestPayload,
                            for: auth
                        )
                    }
                    guard !Task.isCancelled,
                          app.session?.userID == expectedUserID,
                          friendshipID == targetFriendshipID else {
                        break
                    }
                    let serverReactions = FriendReactionPalette.ordered(result.reactions)
                    mutationEpoch += 1
                    reactionMutationEpochByMessageID[messageID] = mutationEpoch
                    confirmedReactionsByMessageID[messageID] = serverReactions
                    let serverMyReaction = serverReactions.first(where: \.reacted_by_me)?.emoji
                    if let latestDesired = desiredReactionByMessageID[messageID],
                       latestDesired.emojiValue != serverMyReaction {
                        continue
                    }
                    patchReactionsInPlace(messageID: messageID, reactions: serverReactions)
                    break
                } catch is CancellationError {
                    break
                } catch {
                    guard !Task.isCancelled,
                          app.session?.userID == expectedUserID,
                          friendshipID == targetFriendshipID else {
                        break
                    }
                    let rollback = confirmedReactionsByMessageID[messageID] ?? []
                    patchReactionsInPlace(messageID: messageID, reactions: rollback)
                    statusToast = StatusToast(message: "Không thể cập nhật cảm xúc.", tone: .warning)
                    break
                }
            }
        }
    }

    private func consumeRealtimeEvents() {
        let batch = app.friendRealtime.events(after: lastRealtimeSequence, for: friendshipID)
        guard !batch.isEmpty else { return }
        lastRealtimeSequence = batch.last?.sequence ?? lastRealtimeSequence
        guard app.session != nil else { return }

        var needsResync = false
        for envelope in batch {
            let event = envelope.event
            switch event.type {
            case "friend_message":
                guard let incoming = event.message,
                      (event.friendship_id ?? incoming.friendship_id) == friendshipID else {
                    continue
                }
                handleRealtimeIncomingMessage(incoming)
            case "friend_message_recalled":
                guard (event.friendship_id ?? event.message?.friendship_id ?? friendshipID) == friendshipID,
                      let messageID = event.message_id ?? event.message?.id else {
                    continue
                }
                mutationEpoch += 1
                recalledMessageIDs.insert(messageID)
                applyRecalledMessageInPlace(
                    messageID: messageID,
                    recalledAt: event.recalled_at ?? event.message?.recalled_at ?? event.created_at,
                    isLatestHint: event.is_latest_message == true
                )
            case "friend_reaction":
                guard (event.friendship_id ?? friendshipID) == friendshipID,
                      let messageID = event.message_id else {
                    continue
                }
                if messages.first(where: { $0.id == messageID })?.recalled == true {
                    continue
                }
                if reactionTasksByMessageID[messageID] == nil {
                    let ordered = FriendReactionPalette.ordered(event.reactions ?? [])
                    mutationEpoch += 1
                    reactionMutationEpochByMessageID[messageID] = mutationEpoch
                    confirmedReactionsByMessageID[messageID] = ordered
                    patchReactionsInPlace(messageID: messageID, reactions: ordered)
                }
            case "friendship_updated":
                guard event.friendship_id == friendshipID || event.friendship?.friendship_id == friendshipID else {
                    continue
                }
                if event.action == "removed" {
                    isUnavailable = true
                    loadError = "Kết nối bạn bè này không còn tồn tại."
                    pendingOutgoingMessages.removeAll()
                    inFlightLocalMessageID = nil
                    failedSendAttempt = nil
                    activeReactionMessageID = nil
                    replyingToMessage = nil
                    for task in reactionTasksByMessageID.values {
                        task.cancel()
                    }
                    reactionTasksByMessageID.removeAll()
                    desiredReactionByMessageID.removeAll()
                    rebuildDisplayItems()
                } else if let updated = event.friendship {
                    friendship = updated
                    onFriendUpdated(updated)
                }
            case "resync":
                needsResync = true
            default:
                break
            }
        }

        if needsResync && !isUnavailable {
            if isActivelyViewingChat {
                startRefreshMessagesTask(showSpinner: false, isBackgroundPoll: true)
            } else {
                needsReconnectRefresh = true
            }
        }
    }

    private func handleRealtimeIncomingMessage(_ rawIncoming: FriendMessage) {
        if messages.contains(where: { $0.id == rawIncoming.id }) {
            return
        }
        var incoming = rawIncoming
        if let reply = incoming.replyTo,
           !reply.recalled,
           recalledMessageIDs.contains(reply.messageID) {
            incoming.replyTo = FriendMessageReply(
                messageID: reply.messageID,
                senderName: reply.senderName,
                body: "",
                recalled: true
            )
        }

        let insertedIndex: Int
        if incoming.is_mine,
           let activeLocalID = inFlightLocalMessageID,
           let matchedIndex = pendingOutgoingMessages.firstIndex(where: {
               $0.id == activeLocalID
                   && $0.text == incoming.body
                   && $0.replyTo?.messageID == incoming.replyTo?.messageID
           }) {
            let matched = pendingOutgoingMessages[matchedIndex]
            let stableID = matched.stableDisplayID
            stableIDByServerMessageID[incoming.id] = stableID
            liveAnimatedIDs.insert(stableID)
            spamGuard.recordSent(text: matched.text)
            NotificationSoundPlayer.shared.play(
                .outgoingSend,
                respectPreference: app.notifications.isSoundEnabled
            )
            mutationEpoch += 1
            pendingOutgoingMessages.remove(at: matchedIndex)
            inFlightLocalMessageID = nil
            recordConfirmedReactions(from: [incoming])
            insertedIndex = Self.insertMessageChronologically(
                incoming,
                into: &messages,
                dateForTimestamp: { cachedMessageDate(for: $0) }
            )
            rebuildDisplayItems()
        } else if incoming.is_mine,
                  let failed = failedSendAttempt,
                  failed.message.text == incoming.body,
                  failed.message.replyTo?.messageID == incoming.replyTo?.messageID,
                  abs(Date().timeIntervalSince(failed.message.createdAt)) <= 60 {
            let stableID = failed.message.stableDisplayID
            stableIDByServerMessageID[incoming.id] = stableID
            liveAnimatedIDs.insert(stableID)
            spamGuard.recordSent(text: failed.message.text)
            mutationEpoch += 1
            failedSendAttempt = nil
            recordConfirmedReactions(from: [incoming])
            insertedIndex = Self.insertMessageChronologically(
                incoming,
                into: &messages,
                dateForTimestamp: { cachedMessageDate(for: $0) }
            )
            rebuildDisplayItems()
            if !pendingOutgoingMessages.isEmpty {
                ensureSendQueueDraining()
            }
        } else {
            let stableID = stableIDByServerMessageID[incoming.id] ?? incoming.id
            liveAnimatedIDs.insert(stableID)
            mutationEpoch += 1
            recordConfirmedReactions(from: [incoming])
            insertedIndex = withAnimation(messageSpring) {
                let index = Self.insertMessageChronologically(
                    incoming,
                    into: &messages,
                    dateForTimestamp: { cachedMessageDate(for: $0) }
                )
                rebuildDisplayItems()
                return index
            }
            if isNearLatest {
                scrollRequest += 1
            } else {
                hasUnseenReply = true
            }
            if !incoming.is_mine && isActivelyViewingChat {
                incomingReplyHapticTrigger += 1
                NotificationSoundPlayer.shared.play(
                    .incomingPop,
                    respectPreference: app.notifications.isSoundEnabled
                )
                let sender = incoming.sender_name.isEmpty ? peerName : incoming.sender_name
                AccessibilityNotification.Announcement(
                    "Tin nhắn mới từ \(sender): \(incoming.body)"
                ).post()
            }
        }

        if insertedIndex == messages.count - 1, let current = friendship {
            let updated = FriendEntry(
                friendship_id: current.friendship_id,
                friend_code: current.friend_code,
                display_name: current.display_name,
                status: current.status,
                direction: current.direction,
                last_message_body: incoming.recalled ? "" : incoming.body,
                last_message_at: incoming.created_at,
                last_message_recalled: incoming.recalled ? true : nil,
                created_at: current.created_at,
                updated_at: incoming.created_at
            )
            friendship = updated
            onFriendUpdated(updated)
        }
        if isActivelyViewingChat, let latestMessage = messages.last {
            app.notifications.markFriendSeen(
                friendshipID: friendshipID,
                lastMessageAt: latestMessage.created_at,
                latestMessageID: latestMessage.id
            )
        }
    }

    private func handleOutgoingTypingActivity(isTyping: Bool) {
        guard !isUnavailable, !isUnfriending, let auth = app.session else { return }
        if !isTyping {
            stopOutgoingTyping(sendFalseIfActive: true)
            return
        }

        typingStopTask?.cancel()
        typingStopTask = Task {
            try? await Task.sleep(for: .seconds(3.5))
            guard !Task.isCancelled else { return }
            stopOutgoingTyping(sendFalseIfActive: true)
        }

        let now = Date()
        if typingFriendshipID != friendshipID || now.timeIntervalSince(lastTypingTrueSentAt) >= 2.5 {
            typingFriendshipID = friendshipID
            lastTypingTrueSentAt = now
            let targetID = friendshipID
            let api = app.api
            Task {
                try? await api.sendFriendTyping(friendshipID: targetID, isTyping: true, for: auth)
            }
        }
    }

    private func stopOutgoingTyping(sendFalseIfActive: Bool) {
        typingStopTask?.cancel()
        typingStopTask = nil
        let activeTarget = typingFriendshipID
        typingFriendshipID = nil
        lastTypingTrueSentAt = .distantPast
        guard sendFalseIfActive, let targetID = activeTarget, let auth = app.session else { return }
        let api = app.api
        Task {
            try? await api.sendFriendTyping(friendshipID: targetID, isTyping: false, for: auth)
        }
    }

    @discardableResult
    private func loadMessages(
        showSpinner: Bool,
        isBackgroundPoll: Bool = false,
        incremental: Bool = false
    ) async -> Bool {
        guard let expectedUserID = app.session?.userID else { return true }
        let targetFriendshipID = friendshipID
        let epochAtStart = mutationEpoch
        let activeGeneration: Int
        if !isBackgroundPoll {
            loadGeneration += 1
            activeGeneration = loadGeneration
            if showSpinner {
                isLoading = true
            }
            loadError = nil
        } else {
            activeGeneration = loadGeneration
        }
        let afterMessageID = incremental ? messages.last?.id : nil
        let fullLoadToken: UUID? = afterMessageID == nil ? UUID() : nil
        if let fullLoadToken {
            inFlightFullLoadIDs.insert(fullLoadToken)
        }
        defer {
            if let fullLoadToken {
                inFlightFullLoadIDs.remove(fullLoadToken)
            }
            if !isBackgroundPoll && friendshipID == targetFriendshipID && activeGeneration == loadGeneration {
                isLoading = false
            }
        }

        do {
            let response = try await app.authorized { auth in
                try await app.api.listFriendMessages(
                    friendshipID: targetFriendshipID,
                    limit: 100,
                    afterID: afterMessageID,
                    for: auth
                )
            }
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID,
                  activeGeneration == loadGeneration else {
                return true
            }
            let snapshotMessages = preservingInFlightReactions(
                in: response.messages,
                snapshotEpoch: epochAtStart
            )
            recordConfirmedReactions(from: snapshotMessages)
            let previousLast = messages.last
            let previousLastID = previousLast?.id
            let previousIDs = Set(messages.map(\.id))
            let hadLoadedMessages = !messages.isEmpty

            if let afterMessageID, !afterMessageID.isEmpty {
                let incomingNew = snapshotMessages.filter { !previousIDs.contains($0.id) }
                let updatedMessages: [FriendMessage]
                if incomingNew.isEmpty {
                    updatedMessages = messages
                } else if epochAtStart == mutationEpoch {
                    updatedMessages = messages + incomingNew
                } else {
                    updatedMessages = Self.sortMessages(messages + incomingNew)
                }
                let resolvedFriendship = resolveFriendshipSnapshot(
                    response.friendship,
                    latestMessage: updatedMessages.last
                )
                let friendshipChanged = friendship != resolvedFriendship
                if friendshipChanged {
                    friendship = resolvedFriendship
                    onFriendUpdated(resolvedFriendship)
                }
                let latestMerged = updatedMessages.last
                if isActivelyViewingChat {
                    app.notifications.markFriendSeen(
                        friendshipID: targetFriendshipID,
                        lastMessageAt: resolvedFriendship.last_message_at ?? latestMerged?.created_at,
                        latestMessageID: latestMerged?.id
                    )
                }
                if !incomingNew.isEmpty {
                    for message in incomingNew {
                        liveAnimatedIDs.insert(stableIDByServerMessageID[message.id] ?? message.id)
                    }
                    withAnimation(messageSpring) {
                        messages = updatedMessages
                        rebuildDisplayItems()
                    }
                } else if friendshipChanged {
                    rebuildDisplayItems()
                }
                if let newest = incomingNew.last, newest.id != previousLastID {
                    if !hadLoadedMessages || isNearLatest {
                        scrollRequest += 1
                    } else {
                        hasUnseenReply = true
                    }
                    if isBackgroundPoll && !newest.is_mine && isActivelyViewingChat {
                        incomingReplyHapticTrigger += 1
                        let sender = newest.sender_name.isEmpty ? peerName : newest.sender_name
                        AccessibilityNotification.Announcement(
                            "Tin nhắn mới từ \(sender): \(newest.body)"
                        ).post()
                    }
                }
                pruneSettledOverrides(
                    confirmedServerMessages: response.messages,
                    activeMessages: updatedMessages,
                    isFullSnapshot: false,
                    settledSnapshotEpoch: nil
                )
                loadError = nil
                return true
            }

            let responseIDs = Set(snapshotMessages.map(\.id))
            let olderRetained: [FriendMessage]
            let newerRetained: [FriendMessage]
            if let firstSnapshot = snapshotMessages.first {
                let firstSnapshotDate = cachedMessageDate(for: firstSnapshot.created_at) ?? .distantPast
                olderRetained = messages.filter {
                    guard !responseIDs.contains($0.id) else { return false }
                    let date = cachedMessageDate(for: $0.created_at) ?? .distantPast
                    return Self.isOrderedBefore(lhs: $0, lhsDate: date, rhs: firstSnapshot, rhsDate: firstSnapshotDate)
                }
                if epochAtStart != mutationEpoch {
                    newerRetained = messages.filter {
                        guard !responseIDs.contains($0.id) else { return false }
                        let date = cachedMessageDate(for: $0.created_at) ?? .distantPast
                        return !Self.isOrderedBefore(lhs: $0, lhsDate: date, rhs: firstSnapshot, rhsDate: firstSnapshotDate)
                    }
                } else {
                    newerRetained = []
                }
            } else {
                olderRetained = []
                newerRetained = epochAtStart != mutationEpoch ? messages : []
            }

            let mergedMessages: [FriendMessage]
            if newerRetained.isEmpty {
                mergedMessages = olderRetained + snapshotMessages
            } else {
                let sortedTail = Self.sortMessages(snapshotMessages + newerRetained) { raw in
                    cachedMessageDate(for: raw)
                }
                mergedMessages = olderRetained + sortedTail
            }

            let messagesChanged = messages != mergedMessages
            if olderRetained.isEmpty, let hasMore = response.has_more {
                hasMoreMessages = hasMore
            }
            let resolvedFriendship = resolveFriendshipSnapshot(
                response.friendship,
                latestMessage: mergedMessages.last
            )
            let friendshipChanged = friendship != resolvedFriendship
            if friendshipChanged {
                friendship = resolvedFriendship
                onFriendUpdated(resolvedFriendship)
            }
            if isActivelyViewingChat {
                app.notifications.markFriendSeen(
                    friendshipID: targetFriendshipID,
                    lastMessageAt: resolvedFriendship.last_message_at ?? mergedMessages.last?.created_at,
                    latestMessageID: mergedMessages.last?.id
                )
            }
            let isInitialLoad = !hasLoadedInitialMessages
            if messagesChanged {
                if hadLoadedMessages && !isInitialLoad {
                    for message in snapshotMessages where !previousIDs.contains(message.id) {
                        if let previousLast,
                           Self.isMessage(previousLast, orderedBefore: message, dateForTimestamp: { cachedMessageDate(for: $0) }) {
                            liveAnimatedIDs.insert(stableIDByServerMessageID[message.id] ?? message.id)
                        }
                    }
                    withAnimation(messageSpring) {
                        messages = mergedMessages
                        rebuildDisplayItems()
                    }
                } else {
                    messages = mergedMessages
                    rebuildDisplayItems()
                }
            } else if friendshipChanged {
                rebuildDisplayItems()
            }
            hasLoadedInitialMessages = true
            if let newest = mergedMessages.last, newest.id != previousLastID {
                if hadLoadedMessages && !isInitialLoad {
                    if isNearLatest {
                        scrollRequest += 1
                    } else {
                        hasUnseenReply = true
                    }
                }
                if isBackgroundPoll && !newest.is_mine && isActivelyViewingChat {
                    incomingReplyHapticTrigger += 1
                    NotificationSoundPlayer.shared.play(
                        .incomingPop,
                        respectPreference: app.notifications.isSoundEnabled
                    )
                    let sender = newest.sender_name.isEmpty ? peerName : newest.sender_name
                    AccessibilityNotification.Announcement(
                        "Tin nhắn mới từ \(sender): \(newest.body)"
                    ).post()
                }
            } else if hadLoadedMessages && !isInitialLoad && messagesChanged && isNearLatest {
                scrollRequest += 1
            }
            let isOnlyInFlightFullLoad = fullLoadToken.map { inFlightFullLoadIDs == [$0] } ?? false
            pruneSettledOverrides(
                confirmedServerMessages: response.messages,
                activeMessages: mergedMessages,
                isFullSnapshot: true,
                settledSnapshotEpoch: isOnlyInFlightFullLoad ? epochAtStart : nil
            )
            loadError = nil
            return true
        } catch is CancellationError {
            return true
        } catch let apiError as APIErr {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID,
                  activeGeneration == loadGeneration else { return true }
            hasLoadedInitialMessages = true
            if case .server(404, _) = apiError {
                isUnavailable = true
                loadError = "Kết nối bạn bè này không còn tồn tại."
                return true
            }
            if case .server(403, let rawMessage) = apiError,
               rawMessage.lowercased().contains("friendship is not accepted") {
                isUnavailable = true
                loadError = "Hai bạn chưa phải bạn bè."
                return true
            }
            if !isBackgroundPoll || messages.isEmpty {
                loadError = apiError.localizedDescription
            }
            return false
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID,
                  activeGeneration == loadGeneration else { return true }
            hasLoadedInitialMessages = true
            if !isBackgroundPoll || messages.isEmpty {
                loadError = error.localizedDescription
            }
            return false
        }
    }

    private func resolveFriendshipSnapshot(
        _ snapshot: FriendEntry,
        latestMessage: FriendMessage?
    ) -> FriendEntry {
        guard let latestMessage else { return snapshot }
        let shouldPreferLatestMessage: Bool
        if let snapshotLastMessageAt = snapshot.last_message_at,
           let latestDate = cachedMessageDate(for: latestMessage.created_at),
           let snapshotDate = cachedMessageDate(for: snapshotLastMessageAt) {
            shouldPreferLatestMessage =
                latestDate > snapshotDate ||
                (latestDate == snapshotDate && latestMessage.recalled != (snapshot.last_message_recalled == true))
        } else {
            shouldPreferLatestMessage = snapshot.last_message_at == nil
        }
        guard shouldPreferLatestMessage else { return snapshot }
        return FriendEntry(
            friendship_id: snapshot.friendship_id,
            friend_code: snapshot.friend_code,
            display_name: snapshot.display_name,
            status: snapshot.status,
            direction: snapshot.direction,
            last_message_body: latestMessage.recalled ? "" : latestMessage.body,
            last_message_at: latestMessage.created_at,
            last_message_recalled: latestMessage.recalled ? true : nil,
            created_at: snapshot.created_at,
            updated_at: latestMessage.recalled_at ?? latestMessage.created_at
        )
    }

    @discardableResult
    nonisolated static func insertMessageChronologically(
        _ incoming: FriendMessage,
        into messages: inout [FriendMessage],
        dateForTimestamp: (String) -> Date? = { CaseTextFormat.parseTimestamp($0) }
    ) -> Int {
        guard let last = messages.last else {
            messages.append(incoming)
            return 0
        }
        let incomingDate = dateForTimestamp(incoming.created_at) ?? .distantPast
        let lastDate = dateForTimestamp(last.created_at) ?? .distantPast
        if !isOrderedBefore(lhs: incoming, lhsDate: incomingDate, rhs: last, rhsDate: lastDate) {
            messages.append(incoming)
            return messages.count - 1
        }
        var low = 0
        var high = messages.count - 1
        while low < high {
            let mid = low + (high - low) / 2
            let midMessage = messages[mid]
            let midDate = dateForTimestamp(midMessage.created_at) ?? .distantPast
            if isOrderedBefore(lhs: midMessage, lhsDate: midDate, rhs: incoming, rhsDate: incomingDate) {
                low = mid + 1
            } else {
                high = mid
            }
        }
        messages.insert(incoming, at: low)
        return low
    }

    nonisolated static func sortMessages(
        _ items: [FriendMessage],
        dateForTimestamp: (String) -> Date? = { CaseTextFormat.parseTimestamp($0) }
    ) -> [FriendMessage] {
        guard items.count > 1 else { return items }
        let keyed = items.map { item in
            (message: item, date: dateForTimestamp(item.created_at) ?? .distantPast)
        }
        return keyed.sorted { lhs, rhs in
            isOrderedBefore(lhs: lhs.message, lhsDate: lhs.date, rhs: rhs.message, rhsDate: rhs.date)
        }.map(\.message)
    }

    nonisolated private static func isOrderedBefore(
        lhs: FriendMessage,
        lhsDate: Date,
        rhs: FriendMessage,
        rhsDate: Date
    ) -> Bool {
        if lhsDate != rhsDate {
            return lhsDate < rhsDate
        }
        if lhs.created_at != rhs.created_at {
            return lhs.created_at < rhs.created_at
        }
        return lhs.id < rhs.id
    }

    nonisolated private static func isMessage(
        _ lhs: FriendMessage,
        orderedBefore rhs: FriendMessage,
        dateForTimestamp: (String) -> Date? = { CaseTextFormat.parseTimestamp($0) }
    ) -> Bool {
        let leftDate = dateForTimestamp(lhs.created_at) ?? .distantPast
        let rightDate = dateForTimestamp(rhs.created_at) ?? .distantPast
        return isOrderedBefore(lhs: lhs, lhsDate: leftDate, rhs: rhs, rhsDate: rightDate)
    }

    private func startLoadingOlderMessages() {
        guard !isLoadingOlder, olderMessagesTask == nil, hasMoreMessages else { return }
        olderMessagesTask?.cancel()
        olderMessagesGeneration += 1
        let olderGeneration = olderMessagesGeneration
        let activeGeneration = loadGeneration
        olderMessagesTask = Task {
            await loadOlderMessages(activeGeneration: activeGeneration, olderGeneration: olderGeneration)
            if olderMessagesGeneration == olderGeneration {
                olderMessagesTask = nil
            }
        }
    }

    private func loadOlderMessages(activeGeneration: Int, olderGeneration: Int) async {
        guard !isLoadingOlder,
              hasMoreMessages,
              let oldestID = messages.first?.id,
              let expectedUserID = app.session?.userID else {
            return
        }
        let targetFriendshipID = friendshipID
        isLoadingOlder = true
        loadError = nil
        defer {
            if olderMessagesGeneration == olderGeneration {
                isLoadingOlder = false
            }
        }

        do {
            let response = try await app.authorized { auth in
                try await app.api.listFriendMessages(
                    friendshipID: targetFriendshipID,
                    limit: 100,
                    beforeID: oldestID,
                    for: auth
                )
            }
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID,
                  activeGeneration == loadGeneration else {
                return
            }
            hasMoreMessages = response.has_more ?? false
            let existingIDs = Set(messages.map(\.id))
            let older = response.messages.filter { !existingIDs.contains($0.id) }
            guard !older.isEmpty else { return }
            let previousOldestDisplayID = displayItems.first?.id
            recordConfirmedReactions(from: older)
            mutationEpoch += 1
            messages.insert(contentsOf: older, at: 0)
            pruneSettledOverrides(
                confirmedServerMessages: response.messages,
                activeMessages: messages,
                isFullSnapshot: false,
                settledSnapshotEpoch: nil
            )
            rebuildDisplayItems()
            if let anchorID = previousOldestDisplayID {
                pendingPrependAnchorID = anchorID
                prependAnchorNonce += 1
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  friendshipID == targetFriendshipID,
                  activeGeneration == loadGeneration else {
                return
            }
            loadError = error.localizedDescription
        }
    }

    @discardableResult
    private func startSending(text: String) -> Bool {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, canSend else { return false }

        if pendingOutgoingMessages.last?.text == trimmed {
            if let cooldown = spamGuard.evaluateCooldown(text: trimmed) {
                showRateLimitCooldown(cooldown)
            } else {
                showRateLimitCooldown(spamGuard.applyServerCooldown(seconds: 3))
            }
            return false
        }
        if let cooldown = spamGuard.evaluateCooldown(text: trimmed) {
            showRateLimitCooldown(cooldown)
            return false
        }
        clearRateLimitCooldown()
        if profanityBannerMessage != nil {
            profanityBannerMessage = nil
        }
        if activeReactionMessageID != nil {
            activeReactionMessageID = nil
        }
        stopOutgoingTyping(sendFalseIfActive: false)

        let activeReply = replyingToMessage
        replyingToMessage = nil
        let localMessage = LocalOutgoingMessage(text: trimmed, replyTo: activeReply)
        dispatchSend(localMessage)
        return true
    }

    private func retryFailedSend(_ attempt: FailedFriendSend) {
        guard !isUnavailable, !isUnfriending else { return }
        if let cooldown = spamGuard.evaluateCooldown(text: attempt.message.text) {
            showRateLimitCooldown(cooldown)
            return
        }
        clearRateLimitCooldown()
        profanityBannerMessage = nil
        failedSendAttempt = nil
        let messageToRetry: LocalOutgoingMessage
        if let reply = attempt.message.replyTo,
           recalledMessageIDs.contains(reply.messageID) {
            messageToRetry = LocalOutgoingMessage(
                id: attempt.message.id,
                text: attempt.message.text,
                createdAt: attempt.message.createdAt,
                replyTo: nil
            )
        } else {
            messageToRetry = attempt.message
        }
        pendingOutgoingMessages.insert(messageToRetry, at: 0)
        liveAnimatedIDs.insert(messageToRetry.stableDisplayID)
        rebuildDisplayItems()
        ensureSendQueueDraining()
    }

    private func dispatchSend(_ localMessage: LocalOutgoingMessage) {
        guard app.session?.userID != nil else { return }
        failedSendAttempt = nil
        liveAnimatedIDs.insert(localMessage.stableDisplayID)
        withAnimation(messageSpring) {
            pendingOutgoingMessages.append(localMessage)
            rebuildDisplayItems()
        }
        isNearLatest = true
        lastStableNearLatest = true
        hasUnseenReply = false
        scrollRequest += 1
        ensureSendQueueDraining()
    }

    private func ensureSendQueueDraining() {
        guard sendDrainTask == nil,
              let expectedUserID = app.session?.userID else {
            return
        }
        let targetFriendshipID = friendshipID
        sendDrainTask = Task {
            defer {
                if friendshipID == targetFriendshipID && app.session?.userID == expectedUserID {
                    inFlightLocalMessageID = nil
                    sendDrainTask = nil
                }
            }

            while !Task.isCancelled {
                guard app.session?.userID == expectedUserID,
                      friendshipID == targetFriendshipID,
                      !isUnavailable,
                      failedSendAttempt == nil,
                      let localMessage = pendingOutgoingMessages.first else {
                    break
                }

                inFlightLocalMessageID = localMessage.id
                do {
                    var sent = try await app.authorized { auth in
                        try await app.api.sendFriendMessage(
                            friendshipID: targetFriendshipID,
                            body: localMessage.text,
                            replyToMessageID: localMessage.replyTo?.messageID,
                            for: auth
                        )
                    }
                    guard !Task.isCancelled,
                          app.session?.userID == expectedUserID,
                          friendshipID == targetFriendshipID else {
                        break
                    }
                    if let reply = sent.replyTo,
                       !reply.recalled,
                       recalledMessageIDs.contains(reply.messageID) {
                        sent.replyTo = FriendMessageReply(
                            messageID: reply.messageID,
                            senderName: reply.senderName,
                            body: "",
                            recalled: true
                        )
                    }
                    if inFlightLocalMessageID == localMessage.id {
                        inFlightLocalMessageID = nil
                    }
                    let stillPending = pendingOutgoingMessages.contains(where: { $0.id == localMessage.id })
                    if stillPending {
                        spamGuard.recordSent(text: localMessage.text)
                        NotificationSoundPlayer.shared.play(
                            .outgoingSend,
                            respectPreference: app.notifications.isSoundEnabled
                        )
                        mutationEpoch += 1
                        let stableID = localMessage.stableDisplayID
                        stableIDByServerMessageID[sent.id] = stableID
                        liveAnimatedIDs.insert(stableID)
                        pendingOutgoingMessages.removeAll { $0.id == localMessage.id }
                        recordConfirmedReactions(from: [sent])
                        if !messages.contains(where: { $0.id == sent.id }) {
                            Self.insertMessageChronologically(
                                sent,
                                into: &messages,
                                dateForTimestamp: { cachedMessageDate(for: $0) }
                            )
                        }
                        rebuildDisplayItems()
                    }
                    if isNearLatest {
                        scrollRequest += 1
                    }
                    if let current = friendship, messages.last?.id == sent.id {
                        let updated = FriendEntry(
                            friendship_id: current.friendship_id,
                            friend_code: current.friend_code,
                            display_name: current.display_name,
                            status: current.status,
                            direction: current.direction,
                            last_message_body: sent.body,
                            last_message_at: sent.created_at,
                            last_message_recalled: nil,
                            created_at: current.created_at,
                            updated_at: sent.created_at
                        )
                        friendship = updated
                        onFriendUpdated(updated)
                    }
                    if isActivelyViewingChat {
                        app.notifications.markFriendSeen(
                            friendshipID: targetFriendshipID,
                            lastMessageAt: sent.created_at,
                            latestMessageID: sent.id
                        )
                    }
                } catch is CancellationError {
                    if inFlightLocalMessageID == localMessage.id {
                        inFlightLocalMessageID = nil
                    }
                    break
                } catch let apiError as APIErr {
                    guard !Task.isCancelled,
                          app.session?.userID == expectedUserID,
                          friendshipID == targetFriendshipID else {
                        break
                    }
                    if inFlightLocalMessageID == localMessage.id {
                        inFlightLocalMessageID = nil
                    }
                    let wasStillPending = pendingOutgoingMessages.contains(where: { $0.id == localMessage.id })
                    if !wasStillPending {
                        if isUnavailable {
                            break
                        }
                        continue
                    }
                    pendingOutgoingMessages.removeAll { $0.id == localMessage.id }
                    if case .profanityBlocked = apiError {
                        let noticeText = apiError.localizedDescription
                        withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                            profanityBannerMessage = noticeText
                            rebuildDisplayItems()
                        }
                        if !hasNonEmptyDraft {
                            if isViewVisible {
                                issueComposerCommand(.prefill(localMessage.text, focus: true))
                            } else {
                                onDraftChanged(targetFriendshipID, localMessage.text)
                            }
                        }
                        if isActivelyViewingChat {
                            triggerRateLimitShake()
                            AccessibilityNotification.Announcement(noticeText).post()
                        }
                        continue
                    }
                    if case .server(404, _) = apiError {
                        isUnavailable = true
                        loadError = "Kết nối bạn bè này không còn tồn tại."
                        pendingOutgoingMessages.removeAll()
                        rebuildDisplayItems()
                        break
                    }
                    if case .server(403, let rawMessage) = apiError,
                       rawMessage.lowercased().contains("friendship is not accepted") {
                        isUnavailable = true
                        loadError = "Hai bạn chưa phải bạn bè."
                        pendingOutgoingMessages.removeAll()
                        rebuildDisplayItems()
                        break
                    }
                    if apiError.isRateLimited {
                        let wait = min(15, max(2, apiError.retryAfterSeconds ?? 5))
                        let notice = spamGuard.applyServerCooldown(seconds: TimeInterval(wait))
                        showRateLimitCooldown(notice)
                    }
                    let errorMessage = apiError.localizedDescription
                    let shouldClearReply: Bool
                    if case .server(400, let rawMessage) = apiError,
                       rawMessage.lowercased().contains("reply target unavailable") {
                        shouldClearReply = true
                    } else if let reply = localMessage.replyTo,
                              recalledMessageIDs.contains(reply.messageID) {
                        shouldClearReply = true
                    } else {
                        shouldClearReply = false
                    }
                    let failedLocalMessage: LocalOutgoingMessage
                    if shouldClearReply {
                        failedLocalMessage = LocalOutgoingMessage(
                            id: localMessage.id,
                            text: localMessage.text,
                            createdAt: localMessage.createdAt,
                            replyTo: nil
                        )
                    } else {
                        failedLocalMessage = localMessage
                    }
                    failedSendAttempt = FailedFriendSend(
                        message: failedLocalMessage,
                        error: errorMessage
                    )
                    if isActivelyViewingChat {
                        sendErrorPulse += 1
                        AccessibilityNotification.Announcement(errorMessage).post()
                    }
                    if !isViewVisible && !hasNonEmptyDraft {
                        onDraftChanged(targetFriendshipID, localMessage.text)
                    }
                    rebuildDisplayItems()
                    break
                } catch {
                    guard !Task.isCancelled,
                          app.session?.userID == expectedUserID,
                          friendshipID == targetFriendshipID else {
                        break
                    }
                    if inFlightLocalMessageID == localMessage.id {
                        inFlightLocalMessageID = nil
                    }
                    let wasStillPending = pendingOutgoingMessages.contains(where: { $0.id == localMessage.id })
                    if !wasStillPending {
                        if isUnavailable {
                            break
                        }
                        continue
                    }
                    pendingOutgoingMessages.removeAll { $0.id == localMessage.id }
                    let errorMessage = error.localizedDescription
                    let failedLocalMessage: LocalOutgoingMessage
                    if let reply = localMessage.replyTo,
                       recalledMessageIDs.contains(reply.messageID) {
                        failedLocalMessage = LocalOutgoingMessage(
                            id: localMessage.id,
                            text: localMessage.text,
                            createdAt: localMessage.createdAt,
                            replyTo: nil
                        )
                    } else {
                        failedLocalMessage = localMessage
                    }
                    failedSendAttempt = FailedFriendSend(
                        message: failedLocalMessage,
                        error: errorMessage
                    )
                    if isActivelyViewingChat {
                        sendErrorPulse += 1
                        AccessibilityNotification.Announcement(errorMessage).post()
                    }
                    if !isViewVisible && !hasNonEmptyDraft {
                        onDraftChanged(targetFriendshipID, localMessage.text)
                    }
                    rebuildDisplayItems()
                    break
                }
            }
        }
    }

    private func syncActiveNotificationThread() {
        if isActivelyViewingChat && app.session != nil && !isUnavailable {
            app.notifications.setActiveThread(.friend(friendshipID))
            app.friendRealtime.setPinnedFriendship(friendshipID)
        } else {
            app.notifications.clearActiveThread(ifMatching: .friend(friendshipID))
            app.friendRealtime.clearPinnedFriendship(ifMatching: friendshipID)
        }
    }

    private func markLatestLoadedMessageSeenIfVisible() {
        guard isActivelyViewingChat, !isUnavailable, app.session != nil else { return }
        let latestMessage = messages.last
        let latestAt = latestMessage?.created_at ?? friendship?.last_message_at
        let latestID = latestMessage?.id
        guard latestAt != nil || latestID != nil else { return }
        app.notifications.markFriendSeen(
            friendshipID: friendshipID,
            lastMessageAt: latestAt,
            latestMessageID: latestID
        )
    }

    private func performUnfriend() async throws {
        guard !isUnfriending else { return }
        let expectedUserID = app.session?.userID
        isUnfriending = true
        defer { isUnfriending = false }

        try await app.authorized { auth in
            try await app.api.deleteFriendship(friendshipID: friendshipID, for: auth)
        }
        guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
        onUnfriended(friendshipID)
        if showsProfile {
            pendingDismissAfterProfile = true
            showsProfile = false
        } else {
            dismiss()
        }
    }

    private func consumePendingReconnectRefreshIfVisible() {
        guard needsReconnectRefresh,
              isActivelyViewingChat,
              app.session != nil,
              !isUnavailable else {
            return
        }
        needsReconnectRefresh = false
        startRefreshMessagesTask(showSpinner: false, isBackgroundPoll: true)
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

}

private struct FriendChatTitleSubtitle: View {
    let friendshipID: String
    let isUnavailable: Bool
    let peerFriendCode: String
    let reduceMotion: Bool
    let friendRealtime: FriendRealtimeHub

    var body: some View {
        let isTyping = !isUnavailable && friendRealtime.isPeerTyping(friendshipID)
        Text(isTyping ? "Đang soạn tin…" : (peerFriendCode.isEmpty ? "Bạn bè" : peerFriendCode))
            .font(isTyping ? AppTheme.caption2Medium : AppTheme.caption2.monospacedDigit())
            .foregroundStyle(isTyping ? AppTheme.accentText : .secondary)
            .lineLimit(1)
            .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: isTyping)
            .accessibilityLabel(isTyping ? "đang soạn tin" : "bạn bè")
    }
}

private struct FriendChatTypingRow: View {
    let friendshipID: String
    let peerName: String
    let isUnavailable: Bool
    let isVisible: Bool
    let hasMessages: Bool
    let reduceMotion: Bool
    let friendRealtime: FriendRealtimeHub
    let onTypingStarted: () -> Void

    var body: some View {
        let isTyping = !isUnavailable && friendRealtime.isPeerTyping(friendshipID)
        Group {
            if isTyping {
                HStack(alignment: .bottom, spacing: 8) {
                    FriendAvatarBadge(displayName: peerName, size: 28)
                    TypingIndicatorBubble(
                        reduceMotion: reduceMotion,
                        accessibilityLabelText: "\(peerName) đang soạn tin",
                        isVisible: isVisible
                    )
                    Spacer(minLength: 44)
                }
                .transition(AppTheme.typingTransition(reduceMotion: reduceMotion))
                .padding(.top, hasMessages ? 12 : 4)
            }
        }
        .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: isTyping)
        .onChange(of: isTyping) { _, typing in
            if typing {
                onTypingStarted()
            }
        }
    }
}

private enum FriendChatTimestamp {
    private static let defaultWeekdayStyle = Date.FormatStyle(
        locale: Locale(identifier: "vi_VN")
    ).weekday(.abbreviated)

    static func startsSegment(at date: Date?, after previous: Date?, calendar: Calendar) -> Bool {
        guard let date else { return false }
        guard let previous else { return true }
        return date.timeIntervalSince(previous) >= 30 * 60 || !calendar.isDate(date, inSameDayAs: previous)
    }

    static func label(for date: Date, now: Date, calendar: Calendar) -> String {
        let parts = calendar.dateComponents([.day, .month, .year, .hour, .minute], from: date)
        let clock = String(format: "%02d:%02d", parts.hour ?? 0, parts.minute ?? 0)
        let daysOld = calendar.dateComponents([.day], from: calendar.startOfDay(for: date), to: calendar.startOfDay(for: now)).day
        if daysOld == 0 { return clock }

        let weekday: String
        if calendar == .current || calendar == .autoupdatingCurrent {
            weekday = date.formatted(Self.defaultWeekdayStyle)
        } else {
            let customStyle = Date.FormatStyle(
                locale: Locale(identifier: "vi_VN"),
                calendar: calendar,
                timeZone: calendar.timeZone
            ).weekday(.abbreviated)
            weekday = date.formatted(customStyle)
        }
        if let daysOld, (1..<7).contains(daysOld) { return "\(weekday) \(clock)" }

        let dayAndMonth = String(format: "%02d/%02d", parts.day ?? 0, parts.month ?? 0)
        if let year = parts.year, (daysOld ?? 0) >= 365 || year != calendar.component(.year, from: now) {
            return "\(weekday) \(dayAndMonth)/\(year), \(clock)"
        }
        return "\(weekday) \(dayAndMonth), \(clock)"
    }
}

private struct FriendComposerCommand: Equatable {
    enum Kind: Equatable {
        case clear
        case focus
        case prefill(String, focus: Bool)
    }

    let id: Int
    let kind: Kind
}

private struct FriendChatComposerBar: View {
    let friendshipID: String
    let peerName: String
    let initialDraft: String
    let canSend: Bool
    let isInputDisabled: Bool
    let replyingTo: FriendMessageReply?
    let command: FriendComposerCommand?
    let onCancelReply: () -> Void
    let onDraftPresenceChanged: (Bool) -> Void
    let onSyncDraftText: (String, String) -> Void
    let onTypingActivity: (Bool) -> Void
    let onSend: (String) -> Bool

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var isComposerFocused: Bool
    @State private var draftMessage: String
    @State private var suppressNextTypingSignal = false

    init(
        friendshipID: String,
        peerName: String,
        initialDraft: String = "",
        canSend: Bool,
        isInputDisabled: Bool,
        replyingTo: FriendMessageReply? = nil,
        command: FriendComposerCommand?,
        onCancelReply: @escaping () -> Void = {},
        onDraftPresenceChanged: @escaping (Bool) -> Void,
        onSyncDraftText: @escaping (String, String) -> Void = { _, _ in },
        onTypingActivity: @escaping (Bool) -> Void,
        onSend: @escaping (String) -> Bool
    ) {
        self.friendshipID = friendshipID
        self.peerName = peerName
        self.initialDraft = initialDraft
        self.canSend = canSend
        self.isInputDisabled = isInputDisabled
        self.replyingTo = replyingTo
        self.command = command
        self.onCancelReply = onCancelReply
        self.onDraftPresenceChanged = onDraftPresenceChanged
        self.onSyncDraftText = onSyncDraftText
        self.onTypingActivity = onTypingActivity
        self.onSend = onSend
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
            if let replyingTo {
                HStack(spacing: 10) {
                    RoundedRectangle(cornerRadius: 1.5, style: .continuous)
                        .fill(AppTheme.accentText)
                        .frame(width: 3)
                        .padding(.vertical, 2)

                    VStack(alignment: .leading, spacing: 2) {
                        Text("Đang trả lời \(replyingTo.senderName.isEmpty ? peerName : replyingTo.senderName)")
                            .font(AppTheme.captionSemibold)
                            .foregroundStyle(AppTheme.accentText)
                            .lineLimit(1)
                        Text(replyingTo.recalled ? FriendMessage.recalledPlaceholder : replyingTo.body)
                            .font(AppTheme.caption)
                            .italic(replyingTo.recalled)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }

                    Spacer(minLength: 8)

                    Button(action: onCancelReply) {
                        Image(systemName: "xmark.circle.fill")
                            .font(.body)
                            .foregroundStyle(.secondary)
                            .frame(width: AppLayout.minTouchTarget, height: AppLayout.minTouchTarget)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Hủy trả lời")
                }
                .padding(.leading, 12)
                .padding(.trailing, 4)
                .padding(.vertical, 4)
                .fixedSize(horizontal: false, vertical: true)
                .background(Color(.secondarySystemFill), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 8)
                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }

            if scalarCount >= 1600 {
                Text("\(scalarCount)/2000")
                    .font(AppTheme.caption.monospacedDigit())
                    .foregroundStyle(scalarCount >= 1950 ? AppTheme.statusWarning : .secondary)
                    .padding(.horizontal, AppLayout.pageHorizontal)
            }

            HStack(alignment: .bottom, spacing: 8) {
                TextField("Nhắn tin…", text: $draftMessage, axis: .vertical)
                    .font(AppTheme.body)
                    .lineLimit(1...5)
                    .focused($isComposerFocused)
                    .disabled(isInputDisabled)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 11)
                    .frame(minHeight: 46)
                    .background(Color(.secondarySystemFill), in: fieldShape)
                    .accessibilityLabel("Soạn tin nhắn cho \(peerName)")
                    .onChange(of: draftMessage) { _, newValue in
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 2000)
                        if capped != newValue {
                            draftMessage = capped
                            return
                        }
                        let isNonEmpty = !capped.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                        onDraftPresenceChanged(isNonEmpty)
                        if suppressNextTypingSignal {
                            suppressNextTypingSignal = false
                            if !isNonEmpty {
                                onTypingActivity(false)
                            }
                            return
                        }
                        onTypingActivity(isNonEmpty)
                    }

                Button {
                    if onSend(draftMessage) {
                        suppressNextTypingSignal = true
                        draftMessage = ""
                        onSyncDraftText(friendshipID, "")
                    }
                } label: {
                    Image(systemName: "paperplane.fill")
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(readyToSend ? AppTheme.accentText : Color(.tertiaryLabel))
                        .scaleEffect(readyToSend ? 1.0 : 0.92)
                        .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: readyToSend)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.88))
                .accessibilityLabel("Gửi tin nhắn")
                .disabled(!readyToSend)
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 12)
        }
        .frame(maxWidth: AppLayout.readingMaxWidth)
        .frame(maxWidth: .infinity)
        .background(AppTheme.canvasBackground)
        .tint(AppTheme.accentText)
        .onChange(of: friendshipID) { oldID, newID in
            guard oldID != newID else { return }
            onSyncDraftText(oldID, draftMessage)
            if draftMessage != initialDraft {
                suppressNextTypingSignal = true
                draftMessage = initialDraft
            }
            onDraftPresenceChanged(!initialDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
        .onChange(of: command) { _, nextCommand in
            guard let nextCommand else { return }
            switch nextCommand.kind {
            case .clear:
                if !draftMessage.isEmpty {
                    suppressNextTypingSignal = true
                    draftMessage = ""
                }
                onDraftPresenceChanged(false)
                onSyncDraftText(friendshipID, "")
                onTypingActivity(false)
            case .focus:
                isComposerFocused = true
            case .prefill(let text, let focus):
                if draftMessage != text {
                    suppressNextTypingSignal = true
                    draftMessage = text
                }
                onDraftPresenceChanged(!text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                onSyncDraftText(friendshipID, text)
                if focus {
                    isComposerFocused = true
                }
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active {
                onSyncDraftText(friendshipID, draftMessage)
            }
        }
        .onDisappear {
            onSyncDraftText(friendshipID, draftMessage)
        }
    }
}

private struct FriendQuickReactionBar: View {
    let selectedEmoji: String?
    let onSelect: (String) -> Void

    var body: some View {
        let content = HStack(spacing: 4) {
            ForEach(FriendReactionPalette.emojis, id: \.self) { emoji in
                let isSelected = selectedEmoji == emoji
                Button {
                    onSelect(emoji)
                } label: {
                    Text(emoji)
                        .font(AppTheme.title3)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(
                            isSelected ? AppTheme.accent.opacity(0.16) : Color.clear,
                            in: Circle()
                        )
                        .overlay {
                            if isSelected {
                                Circle()
                                    .strokeBorder(AppTheme.accent.opacity(0.35), lineWidth: 1)
                                    .allowsHitTesting(false)
                            }
                        }
                        .contentShape(Circle())
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.84))
                .accessibilityLabel(
                    isSelected
                        ? "\(FriendReactionPalette.accessibilityLabel(for: emoji)), đã chọn"
                        : FriendReactionPalette.accessibilityLabel(for: emoji)
                )
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)

        ScrollView(.horizontal, showsIndicators: false) {
            content
        }
        .fixedSize(horizontal: false, vertical: true)
        .clipShape(Capsule())
        .background {
            Capsule()
                .fill(AppTheme.cardBackground)
                .shadow(color: .black.opacity(0.08), radius: 10, x: 0, y: 4)
        }
        .overlay {
            Capsule()
                .strokeBorder(AppTheme.cardStroke, lineWidth: 1)
                .allowsHitTesting(false)
        }
    }
}

private struct FriendMessageBubble: View, Equatable {
    let text: String
    let sender: String
    let replyTo: FriendMessageReply?
    let timestampLabel: String
    let timestampMarker: String?
    let isOutgoing: Bool
    let isFirstInRun: Bool
    let isLastInRun: Bool
    let showsAvatar: Bool
    let isPending: Bool
    let isQueuedBehindFailure: Bool
    let isRecalled: Bool
    let canReact: Bool
    let canRecall: Bool
    let reactions: [FriendMessageReaction]
    let showsReactionBar: Bool
    let increasedContrast: Bool
    var onTapBubble: () -> Void = {}
    var onReply: () -> Void = {}
    var onTapReplyQuote: (String) -> Void = { _ in }
    var onCopy: () -> Void = {}
    var onRecall: () -> Void = {}
    var onToggleReactionBar: () -> Void = {}
    var onSelectReaction: (String) -> Void = { _ in }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    nonisolated static func == (lhs: FriendMessageBubble, rhs: FriendMessageBubble) -> Bool {
        lhs.text == rhs.text
            && lhs.sender == rhs.sender
            && lhs.replyTo == rhs.replyTo
            && lhs.timestampLabel == rhs.timestampLabel
            && lhs.timestampMarker == rhs.timestampMarker
            && lhs.isOutgoing == rhs.isOutgoing
            && lhs.isFirstInRun == rhs.isFirstInRun
            && lhs.isLastInRun == rhs.isLastInRun
            && lhs.showsAvatar == rhs.showsAvatar
            && lhs.isPending == rhs.isPending
            && lhs.isQueuedBehindFailure == rhs.isQueuedBehindFailure
            && lhs.isRecalled == rhs.isRecalled
            && lhs.canReact == rhs.canReact
            && lhs.canRecall == rhs.canRecall
            && lhs.reactions == rhs.reactions
            && lhs.showsReactionBar == rhs.showsReactionBar
            && lhs.increasedContrast == rhs.increasedContrast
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

    private var myReactionEmoji: String? {
        reactions.first(where: \.reacted_by_me)?.emoji
    }

    private var reactionBarTransition: AnyTransition {
        guard !reduceMotion else { return .identity }
        let anchor: UnitPoint = isOutgoing ? .bottomTrailing : .bottomLeading
        return .scale(scale: 0.86, anchor: anchor).combined(with: .opacity)
    }

    var body: some View {
        VStack(alignment: isOutgoing ? .trailing : .leading, spacing: 4) {
            if let timestampMarker {
                Text(timestampMarker)
                    .font(AppTheme.captionMedium.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 10)
            }

            if showsReactionBar && canReact && !isRecalled {
                FriendQuickReactionBar(
                    selectedEmoji: myReactionEmoji,
                    onSelect: onSelectReaction
                )
                .frame(maxWidth: .infinity, alignment: isOutgoing ? .trailing : .leading)
                .transition(reactionBarTransition)
            }

            HStack(alignment: .bottom, spacing: 10) {
                if isOutgoing {
                    Spacer(minLength: 52)
                } else if showsAvatar {
                    FriendAvatarBadge(displayName: sender, size: 32)
                } else {
                    Color.clear
                        .frame(width: 32, height: 1)
                        .accessibilityHidden(true)
                }

                bubbleContent

                if !isOutgoing {
                    Spacer(minLength: 48)
                }
            }

            if !isRecalled && !reactions.isEmpty {
                reactionSummaryRow
                    .padding(.leading, isOutgoing ? 0 : 42)
                    .padding(.trailing, isOutgoing ? 4 : 0)
            }

            if isPending {
                Text(isQueuedBehindFailure ? "Đang chờ gửi" : "Đang gửi…")
                    .font(AppTheme.captionMedium)
                    .foregroundStyle(.secondary)
                    .padding(.leading, isOutgoing ? 0 : 42)
                    .padding(.trailing, isOutgoing ? 4 : 0)
                    .accessibilityHidden(true)
            }
        }
    }

    @ViewBuilder
    private var bubbleContent: some View {
        if isRecalled {
            Text(FriendMessage.recalledPlaceholder)
                .font(AppTheme.body)
                .italic()
                .lineSpacing(3)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 16)
                .padding(.vertical, 11)
                .background {
                    bubbleShape.fill(Color(.tertiarySystemFill).opacity(increasedContrast ? 0.9 : 0.6))
                }
                .overlay {
                    bubbleShape
                        .strokeBorder(AppTheme.cardStroke, lineWidth: 1)
                        .allowsHitTesting(false)
                }
                .accessibilityLabel("\(sender), \(timestampLabel): \(FriendMessage.recalledPlaceholder)")
        } else {
            let replyAccessibilityPrefix: String = {
                guard let replyTo else { return "" }
                let quotedSender = replyTo.senderName.isEmpty ? "tin nhắn" : replyTo.senderName
                let quotedBody = replyTo.recalled ? FriendMessage.recalledPlaceholder : replyTo.body
                return "trả lời \(quotedSender) (\(quotedBody)), "
            }()
            let bubbleAccessibilityLabel = isPending
                ? "\(sender), \(replyAccessibilityPrefix)đang gửi: \(text)"
                : "\(sender), \(timestampLabel), \(replyAccessibilityPrefix)\(text)"

            let baseBubble = VStack(alignment: .leading, spacing: 6) {
                if let replyTo {
                    Button {
                        onTapReplyQuote(replyTo.messageID)
                    } label: {
                        HStack(spacing: 8) {
                            RoundedRectangle(cornerRadius: 1.5, style: .continuous)
                                .fill(isOutgoing ? Color.white.opacity(0.85) : AppTheme.accentText)
                                .frame(width: 3)

                            VStack(alignment: .leading, spacing: 2) {
                                Text(replyTo.senderName.isEmpty ? "Tin nhắn" : replyTo.senderName)
                                    .font(AppTheme.captionSemibold)
                                    .foregroundStyle(isOutgoing ? Color.white.opacity(0.92) : AppTheme.accentText)
                                    .lineLimit(1)
                                Text(replyTo.recalled ? FriendMessage.recalledPlaceholder : replyTo.body)
                                    .font(AppTheme.caption)
                                    .italic(replyTo.recalled)
                                    .foregroundStyle(isOutgoing ? Color.white.opacity(0.82) : .secondary)
                                    .lineLimit(2)
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .fixedSize(horizontal: false, vertical: true)
                        .background(
                            isOutgoing ? Color.white.opacity(0.16) : Color(.tertiarySystemFill),
                            in: RoundedRectangle(cornerRadius: 12, style: .continuous)
                        )
                    }
                    .buttonStyle(.plain)
                    .disabled(replyTo.recalled)
                }

                Text(text)
                    .font(AppTheme.body)
                    .lineSpacing(3)
                    .foregroundStyle(isOutgoing ? .white : .primary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 11)
            .background {
                if isOutgoing {
                    bubbleShape.fill(AppTheme.prominentAccentFill)
                } else {
                    bubbleShape.fill(Color(.secondarySystemFill))
                }
            }
            .opacity(isPending ? 0.78 : 1)
            .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: isPending)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(bubbleAccessibilityLabel)
            .modifier(
                ReplyJumpAccessibilityAction(
                    replyTo: replyTo,
                    onTapReplyQuote: onTapReplyQuote
                )
            )

            if canReact {
                baseBubble
                    .contentShape(bubbleShape)
                    .contentShape(.contextMenuPreview, bubbleShape)
                    .onTapGesture(count: 2) {
                        onSelectReaction("❤️")
                    }
                    .onTapGesture {
                        onTapBubble()
                    }
                    .contextMenu {
                        Button(action: onToggleReactionBar) {
                            Label("Thả biểu cảm", systemImage: "face.smiling")
                        }
                        Button(action: onReply) {
                            Label("Trả lời", systemImage: "arrowshape.turn.up.left")
                        }
                        Button(action: onCopy) {
                            Label("Sao chép tin nhắn", systemImage: "doc.on.doc")
                        }
                        if canRecall {
                            Button(role: .destructive, action: onRecall) {
                                Label("Thu hồi tin nhắn", systemImage: "arrow.uturn.backward")
                            }
                        }
                    }
                    .accessibilityHint("Nhấn giữ để mở tùy chọn tin nhắn")
                    .accessibilityAction(named: Text("Trả lời tin nhắn")) {
                        onReply()
                    }
                    .accessibilityAction(named: Text("Sao chép tin nhắn")) {
                        onCopy()
                    }
                    .modifier(
                        RecallMessageAccessibilityAction(
                            canRecall: canRecall,
                            onRecall: onRecall
                        )
                    )
                    .accessibilityAction(named: Text("Thả cảm xúc Thích")) {
                        onSelectReaction("👍")
                    }
                    .accessibilityAction(named: Text("Thả cảm xúc Yêu thích")) {
                        onSelectReaction("❤️")
                    }
                    .accessibilityAction(named: Text("Thả cảm xúc Haha")) {
                        onSelectReaction("😂")
                    }
                    .accessibilityAction(named: Text("Thả cảm xúc Bất ngờ")) {
                        onSelectReaction("😮")
                    }
                    .accessibilityAction(named: Text("Thả cảm xúc Buồn")) {
                        onSelectReaction("😢")
                    }
                    .accessibilityAction(named: Text("Thả cảm xúc Cảm ơn")) {
                        onSelectReaction("🙏")
                    }
            } else {
                baseBubble
                    .contentShape(.contextMenuPreview, bubbleShape)
                    .contextMenu {
                        Button(action: onCopy) {
                            Label("Sao chép", systemImage: "doc.on.doc")
                        }
                    }
            }
        }
    }

    private var reactionSummaryRow: some View {
        HStack(spacing: 6) {
            ForEach(reactions, id: \.emoji) { reaction in
                Button {
                    guard canReact else { return }
                    onSelectReaction(reaction.emoji)
                } label: {
                    HStack(spacing: 4) {
                        Text(reaction.emoji)
                            .font(AppTheme.caption)
                        if reaction.count > 1 {
                            Text("\(reaction.count)")
                                .font(AppTheme.captionSemibold.monospacedDigit())
                                .foregroundStyle(reaction.reacted_by_me ? AppTheme.accentText : .secondary)
                                .contentTransition(reduceMotion ? .identity : .numericText())
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 4)
                    .background(
                        reaction.reacted_by_me ? AppTheme.accent.opacity(0.14) : Color(.secondarySystemFill),
                        in: Capsule()
                    )
                    .overlay {
                        Capsule()
                            .strokeBorder(
                                reaction.reacted_by_me ? AppTheme.accent.opacity(0.32) : AppTheme.cardStroke,
                                lineWidth: 1
                            )
                            .allowsHitTesting(false)
                    }
                    .frame(minWidth: AppLayout.minTouchTarget, minHeight: AppLayout.minTouchTarget)
                    .contentShape(Rectangle())
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.90))
                .disabled(!canReact)
                .transition(reduceMotion ? .identity : .scale(scale: 0.72).combined(with: .opacity))
                .accessibilityLabel(
                    "\(FriendReactionPalette.accessibilityLabel(for: reaction.emoji)), \(reaction.count)\(reaction.reacted_by_me ? ", bạn đã chọn" : "")"
                )
                .accessibilityHint(reaction.reacted_by_me ? "Chạm để bỏ cảm xúc" : "Chạm để thả cảm xúc")
            }
        }
        .padding(.top, 2)
        .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: reactions)
    }
}

private struct ReplyJumpAccessibilityAction: ViewModifier {
    let replyTo: FriendMessageReply?
    let onTapReplyQuote: (String) -> Void

    func body(content: Content) -> some View {
        if let replyTo, !replyTo.recalled {
            content.accessibilityAction(named: Text("Đi tới tin nhắn gốc")) {
                onTapReplyQuote(replyTo.messageID)
            }
        } else {
            content
        }
    }
}

private struct RecallMessageAccessibilityAction: ViewModifier {
    let canRecall: Bool
    let onRecall: () -> Void

    func body(content: Content) -> some View {
        if canRecall {
            content.accessibilityAction(named: Text("Thu hồi tin nhắn")) {
                onRecall()
            }
        } else {
            content
        }
    }
}

private struct FriendProfileSheet: View {
    let peerName: String
    let friendCode: String
    let isUnavailable: Bool
    let isUnfriending: Bool
    let onRefresh: () -> Void
    let onUnfriend: () async throws -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var copiedCode = false
    @State private var copyFeedbackPulse = 0
    @State private var copyResetTask: Task<Void, Never>?
    @State private var confirmsUnfriend = false
    @State private var unfriendError: String?

    var body: some View {
        NavigationStack {
            List {
                Section {
                    VStack(spacing: 10) {
                        FriendAvatarBadge(displayName: peerName, size: 80)

                        VStack(spacing: 4) {
                            Text(peerName)
                                .font(AppTheme.title2)
                                .foregroundStyle(.primary)
                                .multilineTextAlignment(.center)
                                .accessibilityAddTraits(.isHeader)

                            if friendCode.isEmpty {
                                Text("Bạn bè")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                                    .multilineTextAlignment(.center)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 8)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets(top: 4, leading: 16, bottom: 4, trailing: 16))
                }

                Section {
                    if !friendCode.isEmpty {
                        Button {
                            copyFriendCode()
                        } label: {
                            LabeledContent {
                                Text(copiedCode ? "Đã sao chép" : friendCode)
                                    .font(AppTheme.detailMedium.monospacedDigit())
                                    .foregroundStyle(copiedCode ? AppTheme.statusPositive : .secondary)
                            } label: {
                                Label("Mã kết bạn", systemImage: copiedCode ? "checkmark" : "doc.on.doc")
                            }
                        }
                    }

                    Button {
                        onRefresh()
                        dismiss()
                    } label: {
                        Label("Làm mới tin nhắn", systemImage: "arrow.clockwise")
                    }
                    .disabled(isUnfriending || isUnavailable)

                    Button(role: .destructive) {
                        unfriendError = nil
                        confirmsUnfriend = true
                    } label: {
                        Label(isUnfriending ? "Đang hủy kết bạn…" : "Hủy kết bạn", systemImage: "person.fill.xmark")
                    }
                    .disabled(isUnfriending || isUnavailable)

                    if let unfriendError {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: unfriendError,
                            embeddedInForm: true
                        )
                    }
                } footer: {
                    Text("Trò chuyện riêng tư, bảo vệ bằng mã 4 số.")
                }
            }
            .listStyle(.insetGrouped)
            .scrollContentBackground(.hidden)
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .navigationTitle("Thông tin bạn bè")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Xong") {
                        dismiss()
                    }
                    .disabled(isUnfriending)
                }
            }
            .confirmationDialog(
                "Hủy kết bạn với \(peerName)?",
                isPresented: $confirmsUnfriend,
                titleVisibility: .visible
            ) {
                Button("Hủy kết bạn", role: .destructive) {
                    Task {
                        do {
                            try await onUnfriend()
                        } catch {
                            unfriendError = error.localizedDescription
                        }
                    }
                }
                Button("Giữ lại", role: .cancel) {}
            } message: {
                Text("Hai bạn sẽ không thể tiếp tục nhắn tin cho nhau trừ khi kết bạn lại.")
            }
        }
        .presentationDragIndicator(.visible)
        .interactiveDismissDisabled(isUnfriending)
        .sensoryFeedback(.success, trigger: copyFeedbackPulse)
        .onDisappear {
            copyResetTask?.cancel()
            copyResetTask = nil
        }
    }

    private func copyFriendCode() {
        guard !friendCode.isEmpty else { return }
        PrivateClipboard.copy(friendCode)
        copyFeedbackPulse += 1
        AccessibilityNotification.Announcement("Đã sao chép mã kết bạn.").post()
        withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
            copiedCode = true
        }
        copyResetTask?.cancel()
        copyResetTask = Task {
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled else { return }
            withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                copiedCode = false
            }
        }
    }
}
