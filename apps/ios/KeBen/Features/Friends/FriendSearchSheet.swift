import SwiftUI

struct FriendAvatarBadge: View {
    let displayName: String
    var size: CGFloat = 44
    var tint: Color = AppTheme.accentText
    var avatarImage: String? = nil

    private var initialLetter: String? {
        let trimmed = displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let firstCharacter = trimmed.first else { return nil }
        return String(firstCharacter).uppercased()
    }

    var body: some View {
        ZStack {
            Circle()
                .fill(tint.opacity(0.14))
                .overlay {
                    Circle()
                        .strokeBorder(tint.opacity(0.18), lineWidth: 1)
                        .allowsHitTesting(false)
                }

            if let avatarImage {
                Image(avatarImage)
                    .resizable()
                    .scaledToFit()
                    .frame(width: size * 0.68, height: size * 0.68)
            } else if let initialLetter {
                Text(initialLetter)
                    .font(AppTheme.font(size: max(14, size * 0.42), weight: .bold))
                    .foregroundStyle(tint)
                    .lineLimit(1)
                    .minimumScaleFactor(0.65)
                    .padding(4)
            } else {
                Image(systemName: "person.fill")
                    .resizable()
                    .scaledToFit()
                    .frame(width: max(14, size * 0.44), height: max(14, size * 0.44))
                    .foregroundStyle(tint)
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.large)
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

struct FriendLookupResultCard: View {
    let result: FriendLookupResult
    let isBusy: Bool
    let newFriendshipID: String?
    var showsCard: Bool = false
    var onDismiss: (() -> Void)? = nil
    let onSendRequest: () -> Void
    let onAcceptRequest: () -> Void
    let onDeleteFriendship: () -> Void
    let onOpenChat: (_ friendshipID: String) -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    var body: some View {
        if showsCard {
            resultContent
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .appCard(cornerRadius: 18)
        } else {
            resultContent
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var resultContent: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 12) {
                FriendAvatarBadge(displayName: result.display_name, size: 48)

                VStack(alignment: .leading, spacing: 2) {
                    Text(result.display_name)
                        .font(AppTheme.action)
                        .foregroundStyle(.primary)
                        .lineLimit(2)

                    Text(result.friend_code)
                        .font(AppTheme.captionSemibold.monospacedDigit())
                        .foregroundStyle(.secondary)
                }

                Spacer(minLength: 8)

                if let onDismiss {
                    Button(action: onDismiss) {
                        Image(systemName: "xmark.circle.fill")
                            .font(.body)
                            .foregroundStyle(.secondary)
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Ẩn kết quả tìm kiếm")
                }
            }

            Divider()

            relationActionContent
        }
    }

    @ViewBuilder
    private var relationActionContent: some View {
        switch result.relation {
        case "none":
            Button(action: onSendRequest) {
                HStack(spacing: 8) {
                    if isBusy {
                        ProgressView()
                            .tint(.white)
                            .accessibilityHidden(true)
                    } else {
                        Image(systemName: "person.badge.plus")
                            .accessibilityHidden(true)
                    }
                    Text(isBusy ? "Đang gửi…" : "Kết bạn")
                        .font(AppTheme.action)
                }
                .frame(maxWidth: .infinity, minHeight: 46)
            }
            .appProminentCapsuleButton(
                tint: AppTheme.prominentAccentFill,
                reduceTransparency: reduceTransparency,
                increasedContrast: contrast == .increased
            )
            .disabled(isBusy)

        case "incoming_pending":
            VStack(alignment: .leading, spacing: 10) {
                Text("Đã gửi lời mời cho bạn.")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)

                if dynamicTypeSize.isAccessibilitySize {
                    VStack(spacing: 8) {
                        acceptIncomingButton
                        declineIncomingButton
                    }
                } else {
                    HStack(spacing: 10) {
                        acceptIncomingButton
                        declineIncomingButton
                    }
                }
            }

        case "outgoing_pending":
            if dynamicTypeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 10) {
                    Label("Đã gửi lời mời", systemImage: "clock.fill")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(AppTheme.statusWarning)
                    cancelOutgoingButton
                }
            } else {
                HStack(spacing: 10) {
                    Label("Đã gửi lời mời", systemImage: "clock.fill")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(AppTheme.statusWarning)
                    Spacer(minLength: 8)
                    cancelOutgoingButton
                }
            }

        case "friends":
            VStack(alignment: .leading, spacing: 10) {
                if let newFriendshipID, newFriendshipID == result.friendship_id {
                    ShieldHighFive()
                        .id(newFriendshipID)
                        .frame(maxWidth: .infinity)
                }

                Label("Đã là bạn bè", systemImage: "checkmark.circle.fill")
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(AppTheme.statusPositive)

                if let friendshipID = result.friendship_id, !friendshipID.isEmpty {
                    Button {
                        onOpenChat(friendshipID)
                    } label: {
                        Label("Mở chat", systemImage: "bubble.left.and.bubble.right.fill")
                            .font(AppTheme.action)
                            .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                    }
                    .appProminentCapsuleButton(
                        tint: AppTheme.prominentAccentFill,
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                    .disabled(isBusy)
                }
            }

        case "self":
            Label("Đây là mã của bạn.", systemImage: "person.crop.circle")
                .font(AppTheme.detail)
                .foregroundStyle(.secondary)

        default:
            Text("Không rõ trạng thái kết bạn.")
                .font(AppTheme.detail)
                .foregroundStyle(.secondary)
        }
    }

    private var acceptIncomingButton: some View {
        Button(action: onAcceptRequest) {
            HStack(spacing: 6) {
                if isBusy {
                    ProgressView()
                        .tint(.white)
                        .accessibilityHidden(true)
                } else {
                    Image(systemName: "checkmark")
                        .accessibilityHidden(true)
                }
                Text("Chấp nhận")
                    .font(AppTheme.detailSemibold)
            }
            .frame(maxWidth: .infinity, minHeight: 44)
        }
        .appProminentCapsuleButton(
            tint: AppTheme.prominentAccentFill,
            reduceTransparency: reduceTransparency,
            increasedContrast: contrast == .increased
        )
        .disabled(isBusy)
    }

    private var declineIncomingButton: some View {
        Button(role: .destructive, action: onDeleteFriendship) {
            Text("Từ chối")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
        .disabled(isBusy)
    }

    private var cancelOutgoingButton: some View {
        Button(role: .destructive, action: onDeleteFriendship) {
            HStack(spacing: 6) {
                if isBusy {
                    ProgressView()
                        .accessibilityHidden(true)
                }
                Text("Hủy lời mời")
                    .font(AppTheme.detailSemibold)
            }
            .frame(minHeight: 44)
            .padding(.horizontal, 6)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
        .disabled(isBusy)
    }
}

@MainActor
final class FriendLookupPreflight {
    let code: String
    let userID: String
    let task: Task<FriendLookupResult, Error>

    init(code: String, userID: String, app: AppState) {
        self.code = code
        self.userID = userID
        self.task = Task(priority: .userInitiated) {
            try await app.authorized { auth in
                try await app.api.lookupFriend(code: code, for: auth)
            }
        }
    }

    func cancel() {
        task.cancel()
    }
}

struct FriendSearchSheet: View {
    var app: AppState
    var initialQuery: String = ""
    var autoOpenScanner: Bool = false
    var preflightLookup: FriendLookupPreflight? = nil
    var onFriendsChanged: () -> Void = {}
    var onOpenFriendChat: (_ friendshipID: String) -> Void = { _ in }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @ScaledMetric(relativeTo: .title3) private var leadingActionIconWidth: CGFloat = 24
    @FocusState private var isQueryFocused: Bool

    @State private var query: String
    @State private var lookupResult: FriendLookupResult?
    @State private var newFriendshipID: String?
    @State private var isLookingUp = false
    @State private var isMutating = false
    @State private var errorMessage: String?
    @State private var feedbackMessage: String?
    @State private var showsQRScanner = false
    @State private var didAutoOpenScanner = false
    @State private var didRunInitialLookup = false
    @State private var pendingScannedCode: String?
    @State private var pendingDeleteTarget: FriendLookupResult?
    @State private var lookupTask: Task<Void, Never>?
    @State private var mutationTask: Task<Void, Never>?
    @State private var lookupGeneration = 0
    @State private var mutationGeneration = 0

    init(
        app: AppState,
        initialQuery: String = "",
        autoOpenScanner: Bool = false,
        preflightLookup: FriendLookupPreflight? = nil,
        onFriendsChanged: @escaping () -> Void = {},
        onOpenFriendChat: @escaping (_ friendshipID: String) -> Void = { _ in }
    ) {
        self.app = app
        self.initialQuery = initialQuery
        self.autoOpenScanner = autoOpenScanner
        self.preflightLookup = preflightLookup
        self.onFriendsChanged = onFriendsChanged
        self.onOpenFriendChat = onOpenFriendChat
        _query = State(initialValue: initialQuery)
    }

    private var canLookup: Bool {
        !isLookingUp
            && !isMutating
            && !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    searchBarSection
                    Divider()
                    if DeviceCapabilities.supportsQRScanning {
                        scanQRButton
                    } else {
                        desktopQRNotice
                    }

                    if isLookingUp {
                        HStack(spacing: 10) {
                            ProgressView()
                                .accessibilityHidden(true)
                            Text("Đang tìm mã kết bạn…")
                                .font(AppTheme.detail)
                                .foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, alignment: .center)
                        .padding(.vertical, 16)
                    }

                    if let errorMessage {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: errorMessage,
                            onDismiss: {
                                self.errorMessage = nil
                            }
                        )
                        .transition(AppTheme.feedbackAppearance)
                    }

                    if let feedbackMessage {
                        NoticeBanner(
                            symbol: "checkmark.circle.fill",
                            tint: AppTheme.statusPositive,
                            text: feedbackMessage,
                            onDismiss: {
                                self.feedbackMessage = nil
                            }
                        )
                        .transition(AppTheme.feedbackAppearance)
                    }

                    if let lookupResult {
                        Divider()
                        FriendLookupResultCard(
                            result: lookupResult,
                            isBusy: isMutating,
                            newFriendshipID: newFriendshipID,
                            showsCard: false,
                            onSendRequest: {
                                startMutation { currentMutationGeneration in
                                    await sendRequest(to: lookupResult, currentMutationGeneration: currentMutationGeneration)
                                }
                            },
                            onAcceptRequest: {
                                startMutation { currentMutationGeneration in
                                    await acceptRequest(for: lookupResult, currentMutationGeneration: currentMutationGeneration)
                                }
                            },
                            onDeleteFriendship: {
                                pendingDeleteTarget = lookupResult
                            },
                            onOpenChat: { friendshipID in
                                onOpenFriendChat(friendshipID)
                            }
                        )
                        .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 20)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
                .contentShape(Rectangle())
                .onTapGesture {
                    if isQueryFocused {
                        isQueryFocused = false
                        AppTheme.dismissKeyboard()
                    }
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .shieldConfetti()
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Tìm bạn")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                }
            }
            .animation(
                AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion),
                value: lookupResult
            )
            .animation(
                AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion),
                value: errorMessage
            )
        }
        .presentationDragIndicator(.visible)
        .fullScreenCover(
            isPresented: $showsQRScanner,
            onDismiss: {
                if let scannedCode = pendingScannedCode {
                    pendingScannedCode = nil
                    didRunInitialLookup = true
                    query = scannedCode
                    startLookup(rawInput: scannedCode)
                }
            }
        ) {
            QRScannerView { scannedCode in
                didRunInitialLookup = true
                pendingScannedCode = scannedCode
                query = scannedCode
            }
        }
        .confirmationDialog(
            pendingDeleteTarget?.relation == "incoming_pending"
                ? "Từ chối lời mời của \(pendingDeleteTarget?.display_name ?? "")?"
                : "Hủy lời mời đã gửi cho \(pendingDeleteTarget?.display_name ?? "")?",
            isPresented: Binding(
                get: { pendingDeleteTarget != nil },
                set: { if !$0 { pendingDeleteTarget = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let target = pendingDeleteTarget {
                Button(
                    target.relation == "incoming_pending" ? "Từ chối lời mời" : "Hủy lời mời",
                    role: .destructive
                ) {
                    pendingDeleteTarget = nil
                    startMutation { currentMutationGeneration in
                        await deleteFriendship(for: target, currentMutationGeneration: currentMutationGeneration)
                    }
                }
            }
            Button("Giữ lại", role: .cancel) {
                pendingDeleteTarget = nil
            }
        } message: {
            Text(
                pendingDeleteTarget?.relation == "incoming_pending"
                    ? "Bạn sẽ cần mã kết bạn của người này nếu muốn kết bạn lại sau."
                    : "Người nhận sẽ không còn thấy lời mời này và bạn sẽ cần mã kết bạn để gửi lại."
            )
        }
        .task {
            let trimmed = initialQuery.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty {
                guard !didRunInitialLookup else { return }
                didRunInitialLookup = true
                lookupGeneration += 1
                await performLookup(
                    rawInput: trimmed,
                    generation: lookupGeneration,
                    preflight: preflightLookup
                )
            } else if autoOpenScanner && !didAutoOpenScanner && DeviceCapabilities.supportsQRScanning {
                didAutoOpenScanner = true
                showsQRScanner = true
            }
        }
        .onDisappear {
            preflightLookup?.cancel()
            lookupTask?.cancel()
            lookupTask = nil
            lookupGeneration += 1
            isLookingUp = false
            mutationTask?.cancel()
            mutationTask = nil
            mutationGeneration += 1
            isMutating = false
        }
    }

    private var searchBarSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(spacing: 10) {
                    searchInputRow(showsInlineSearchButton: false)
                    searchSubmitButton(fullWidth: true)
                }
            } else {
                searchInputRow(showsInlineSearchButton: true)
            }
        }
    }

    private func searchInputRow(showsInlineSearchButton: Bool) -> some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass")
                .font(.subheadline.weight(.medium))
                .foregroundStyle(isQueryFocused ? AppTheme.accentText : .secondary)
                .accessibilityHidden(true)

            TextField("Nhập mã kết bạn", text: $query)
                .font(AppTheme.body)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled(true)
                .submitLabel(.search)
                .focused($isQueryFocused)
                .padding(.vertical, 4)
                .onChange(of: query) { _, _ in
                    errorMessage = nil
                }
                .onSubmit {
                    guard canLookup else { return }
                    startLookup(rawInput: query)
                }
                .accessibilityLabel("Nhập mã kết bạn")

            if !query.isEmpty {
                Button {
                    lookupTask?.cancel()
                    lookupTask = nil
                    lookupGeneration += 1
                    isLookingUp = false
                    mutationTask?.cancel()
                    mutationTask = nil
                    mutationGeneration += 1
                    isMutating = false
                    query = ""
                    lookupResult = nil
                    errorMessage = nil
                    feedbackMessage = nil
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.body)
                        .foregroundStyle(.secondary)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Xóa mã đang nhập")
            }

            if showsInlineSearchButton {
                searchSubmitButton(fullWidth: false)
            }
        }
        .padding(.leading, 16)
        .padding(.trailing, showsInlineSearchButton || !query.isEmpty ? 8 : 16)
        .padding(.vertical, 3)
        .frame(minHeight: 50)
        .appInputField(isFocused: isQueryFocused, cornerRadius: 25)
    }

    private func searchSubmitButton(fullWidth: Bool) -> some View {
        Button {
            isQueryFocused = false
            AppTheme.dismissKeyboard()
            startLookup(rawInput: query)
        } label: {
            Text("Tìm")
                .font(AppTheme.detailSemibold)
                .foregroundStyle(canLookup ? .white : .secondary)
                .padding(.horizontal, 16)
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: fullWidth ? AppLayout.secondaryButtonMinHeight : 38)
                .background(
                    canLookup ? AppTheme.prominentAccentFill : AppTheme.pillTrackBackground,
                    in: Capsule()
                )
                .frame(minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.96))
        .disabled(!canLookup)
    }

    private var desktopQRNotice: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: "laptopcomputer")
                .font(.title3.weight(.semibold))
                .foregroundStyle(.secondary)
                .frame(minWidth: leadingActionIconWidth)
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 2) {
                Text("Máy tính không quét được QR")
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(.primary)
                Text("Chỉ hiển thị mã QR cá nhân để quét từ điện thoại.")
                    .font(AppTheme.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private var scanQRButton: some View {
        Button {
            isQueryFocused = false
            AppTheme.dismissKeyboard()
            showsQRScanner = true
        } label: {
            HStack(alignment: .center, spacing: 12) {
                Image(systemName: "qrcode.viewfinder")
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(AppTheme.accentText)
                    .frame(minWidth: leadingActionIconWidth)
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 2) {
                    Text("Quét mã QR")
                        .font(AppTheme.bodySemibold)
                        .foregroundStyle(.primary)
                    Text("Camera hoặc ảnh từ thư viện")
                        .font(AppTheme.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }

                Spacer(minLength: 8)

                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
            }
            .padding(.vertical, 4)
            .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))
    }

    private func startMutation(_ operation: @escaping @MainActor (Int) async -> Void) {
        guard !isMutating else { return }
        mutationTask?.cancel()
        mutationGeneration += 1
        let currentMutationGeneration = mutationGeneration
        isMutating = true
        mutationTask = Task {
            defer {
                if mutationGeneration == currentMutationGeneration {
                    isMutating = false
                    mutationTask = nil
                }
            }
            await operation(currentMutationGeneration)
        }
    }

    private func startLookup(rawInput: String) {
        didRunInitialLookup = true
        lookupTask?.cancel()
        lookupGeneration += 1
        let activeGeneration = lookupGeneration
        lookupTask = Task(priority: .userInitiated) {
            await performLookup(rawInput: rawInput, generation: activeGeneration)
        }
    }

    private func performLookup(
        rawInput: String,
        generation: Int,
        preflight: FriendLookupPreflight? = nil
    ) async {
        guard !Task.isCancelled, generation == lookupGeneration else { return }
        newFriendshipID = nil
        feedbackMessage = nil
        errorMessage = nil
        let expectedUserID = app.session?.userID

        guard let parsedCode = FriendCodeParser.parse(rawInput) else {
            isLookingUp = false
            lookupResult = nil
            errorMessage = "Mã kết bạn chưa đúng định dạng. Hãy kiểm tra lại."
            return
        }

        query = parsedCode
        isLookingUp = true
        defer {
            if generation == lookupGeneration {
                isLookingUp = false
            }
        }

        do {
            let result: FriendLookupResult
            if let preflight,
               preflight.code == parsedCode,
               preflight.userID == expectedUserID {
                let preflightTask = preflight.task
                result = try await withTaskCancellationHandler {
                    try await preflightTask.value
                } onCancel: {
                    preflightTask.cancel()
                }
            } else {
                result = try await app.authorized { auth in
                    try await app.api.lookupFriend(code: parsedCode, for: auth)
                }
            }
            guard !Task.isCancelled,
                  generation == lookupGeneration,
                  app.session?.userID == expectedUserID else { return }
            lookupResult = result
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  generation == lookupGeneration,
                  app.session?.userID == expectedUserID else { return }
            lookupResult = nil
            errorMessage = error.localizedDescription
        }
    }

    private func isFriendshipStateConflict(_ error: Error) -> Bool {
        guard case let APIErr.server(409, message) = error else { return false }
        let normalized = message.lowercased()
        return normalized.contains("already friends")
            || normalized.contains("friendship already accepted")
            || normalized.contains("friend request already pending")
    }

    private func reconcileFriendshipConflict(
        for target: FriendLookupResult,
        fallbackError: Error,
        expectedUserID: String,
        generation: Int
    ) async {
        onFriendsChanged()
        do {
            let refreshed = try await app.authorized { auth in
                try await app.api.lookupFriend(code: target.friend_code, for: auth)
            }
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupResult = refreshed
            errorMessage = nil
            switch refreshed.relation {
            case "friends":
                feedbackMessage = "Hai bạn đã là bạn bè rồi."
            case "outgoing_pending":
                feedbackMessage = "Lời mời kết bạn đang chờ phản hồi."
            case "incoming_pending":
                feedbackMessage = "Người này đã gửi lời mời kết bạn cho bạn."
            default:
                feedbackMessage = nil
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            errorMessage = fallbackError.localizedDescription
        }
    }

    private func sendRequest(to target: FriendLookupResult, currentMutationGeneration: Int) async {
        guard !Task.isCancelled,
              mutationGeneration == currentMutationGeneration,
              let expectedUserID = app.session?.userID else { return }
        let generation = lookupGeneration
        errorMessage = nil
        feedbackMessage = nil

        do {
            let entry = try await app.authorized { auth in
                try await app.api.sendFriendRequest(friendCode: target.friend_code, for: auth)
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            onFriendsChanged()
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
            feedbackMessage = entry.status == "accepted"
                ? "Hai bạn đã trở thành bạn bè!"
                : "Đã gửi lời mời kết bạn."
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            if isFriendshipStateConflict(error) {
                await reconcileFriendshipConflict(
                    for: target,
                    fallbackError: error,
                    expectedUserID: expectedUserID,
                    generation: generation
                )
                return
            }
            errorMessage = error.localizedDescription
        }
    }

    private func acceptRequest(for target: FriendLookupResult, currentMutationGeneration: Int) async {
        guard !Task.isCancelled,
              mutationGeneration == currentMutationGeneration,
              let friendshipID = target.friendship_id,
              let expectedUserID = app.session?.userID else { return }
        let generation = lookupGeneration
        errorMessage = nil
        feedbackMessage = nil

        do {
            let entry = try await app.authorized { auth in
                try await app.api.acceptFriendRequest(friendshipID: friendshipID, for: auth)
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            onFriendsChanged()
            guard generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupResult = FriendLookupResult(
                friend_code: target.friend_code,
                display_name: target.display_name,
                relation: "friends",
                friendship_id: entry.friendship_id
            )
            newFriendshipID = entry.friendship_id
            feedbackMessage = "Đã chấp nhận lời mời kết bạn."
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            if isFriendshipStateConflict(error) {
                await reconcileFriendshipConflict(
                    for: target,
                    fallbackError: error,
                    expectedUserID: expectedUserID,
                    generation: generation
                )
                return
            }
            errorMessage = error.localizedDescription
        }
    }

    private func deleteFriendship(for target: FriendLookupResult, currentMutationGeneration: Int) async {
        guard !Task.isCancelled,
              mutationGeneration == currentMutationGeneration,
              let friendshipID = target.friendship_id,
              let expectedUserID = app.session?.userID else { return }
        let generation = lookupGeneration
        errorMessage = nil
        feedbackMessage = nil

        do {
            try await app.authorized { auth in
                try await app.api.deleteFriendship(friendshipID: friendshipID, for: auth)
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            onFriendsChanged()
            guard generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            lookupResult = FriendLookupResult(
                friend_code: target.friend_code,
                display_name: target.display_name,
                relation: "none",
                friendship_id: nil
            )
            feedbackMessage = target.relation == "incoming_pending"
                ? "Đã từ chối lời mời kết bạn."
                : "Đã hủy lời mời kết bạn."
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  generation == lookupGeneration,
                  lookupResult?.friend_code == target.friend_code else { return }
            errorMessage = error.localizedDescription
        }
    }
}
