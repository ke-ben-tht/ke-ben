import SwiftUI
import UIKit

private struct ProfileAvatarPreset: Identifiable {
    let id: String
    let label: String

    var imageName: String? {
        id.isEmpty ? nil : "ProfileAvatar-\(id)"
    }

    static let options = [
        Self(id: "", label: "Mặc định"),
        Self(id: "cat", label: "Mèo"),
        Self(id: "fox", label: "Cáo"),
        Self(id: "panda", label: "Gấu trúc"),
        Self(id: "sprout", label: "Mầm cây"),
        Self(id: "moon", label: "Mặt trăng"),
        Self(id: "rainbow", label: "Cầu vồng")
    ]

    static func resolve(_ id: String?) -> Self {
        options.first { $0.id == id } ?? options[0]
    }
}

struct ProfileSheet: View {
    var app: AppState
    var onOpenFriendSearch: (_ initialQuery: String) -> Void = { _ in }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @ScaledMetric(relativeTo: .title3) private var qrActionIconWidth: CGFloat = 26
    @ScaledMetric(relativeTo: .body) private var desktopNoticeIconWidth: CGFloat = 24

    @State private var showsQRCode = false
    @State private var showsQRScanner = false
    @State private var pendingScannedCode: String?
    @State private var savedScreenBrightness: CGFloat?
    @State private var boostedScreen: UIScreen?
    @State private var qrImage: UIImage?
    @State private var qrImageCode = ""
    @State private var qrRenderFailed = false
    @State private var qrRetryNonce = 0
    @State private var copiedCode = false
    @State private var copyFeedbackPulse = 0
    @State private var copyResetTask: Task<Void, Never>?
    @State private var isRefreshingCode = false
    @State private var refreshCodeError: String?
    @State private var refreshCodeTask: Task<Void, Never>?
    @State private var avatarDraft: String?
    @State private var isSavingAvatar = false
    @State private var avatarSaveFailed = false

    private struct QRRenderKey: Equatable {
        let showsQRCode: Bool
        let friendCode: String?
        let retryNonce: Int
    }

    private var cleanFriendCode: String? {
        guard let raw = app.session?.friendCode?.trimmingCharacters(in: .whitespacesAndNewlines),
              !raw.isEmpty else {
            return nil
        }
        return raw.uppercased()
    }

    private var isStudentAccount: Bool {
        app.session?.role == "student"
    }

    private var shouldBoostBrightness: Bool {
        showsQRCode && cleanFriendCode != nil && scenePhase == .active && !showsQRScanner
    }

    private var activeScreen: UIScreen? {
        let windowScenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        let foregroundScene = windowScenes.first { $0.activationState == .foregroundActive }
            ?? windowScenes.first { $0.activationState == .foregroundInactive }
            ?? windowScenes.first
        return foregroundScene?.screen
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 18) {
                    if let session = app.session {
                        identityHeader(session)
                        if let avatarDraft {
                            avatarPicker(session, draft: avatarDraft)
                        }

                        if isStudentAccount {
                            friendCodeCard
                            Divider()
                            qrCodeSection
                            Divider()
                            if DeviceCapabilities.supportsQRScanning {
                                scanFriendButton
                            } else {
                                desktopQRNotice
                            }
                        }
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 24)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Hồ sơ")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Xong") {
                        dismiss()
                    }
                }
            }
        }
        .presentationDragIndicator(.visible)
        .sensoryFeedback(.success, trigger: copyFeedbackPulse)
        .fullScreenCover(isPresented: $showsQRScanner, onDismiss: {
            if let scannedCode = pendingScannedCode {
                pendingScannedCode = nil
                onOpenFriendSearch(scannedCode)
            }
        }) {
            QRScannerView { scannedCode in
                pendingScannedCode = scannedCode
            }
        }
        .task(id: app.session?.userID) {
            refreshCodeError = nil
            if isStudentAccount && cleanFriendCode == nil {
                await refreshFriendCode()
            }
        }
        .task(id: QRRenderKey(showsQRCode: showsQRCode, friendCode: cleanFriendCode, retryNonce: qrRetryNonce)) {
            await syncQRImageIfNeeded()
        }
        .onChange(of: shouldBoostBrightness) { _, shouldBoost in
            applyScreenBrightness(boost: shouldBoost)
        }
        .onAppear {
            if shouldBoostBrightness {
                applyScreenBrightness(boost: true)
            }
        }
        .onDisappear {
            restoreScreenBrightness()
            copyResetTask?.cancel()
            copyResetTask = nil
            refreshCodeTask?.cancel()
            refreshCodeTask = nil
        }
    }

    private func identityHeader(_ session: AuthSession) -> some View {
        let avatar = ProfileAvatarPreset.resolve(avatarDraft ?? session.prefs.avatar_id)
        return VStack(spacing: 10) {
            FriendAvatarBadge(displayName: session.displayName, size: 74, avatarImage: avatar.imageName)

            VStack(spacing: 3) {
                Text(session.displayName)
                    .font(AppTheme.title2)
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)

                Text("@\(session.username)")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
            }
            Button(avatarDraft == nil ? "Đổi ảnh đại diện" : "Hủy đổi ảnh") {
                avatarSaveFailed = false
                avatarDraft = avatarDraft == nil ? ProfileAvatarPreset.resolve(session.prefs.avatar_id).id : nil
            }
            .font(AppTheme.detailSemibold)
            .foregroundStyle(AppTheme.accentText)
            .frame(minHeight: AppLayout.minTouchTarget)
            .disabled(isSavingAvatar)
        }
        .frame(maxWidth: .infinity)
        .padding(.top, 4)
        .padding(.bottom, 4)
    }

    private func avatarPicker(_ session: AuthSession, draft: String) -> some View {
        VStack(spacing: 12) {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 82), spacing: 8)], spacing: 8) {
                ForEach(ProfileAvatarPreset.options) { option in
                    let selected = option.id == draft
                    Button {
                        avatarDraft = option.id
                        avatarSaveFailed = false
                    } label: {
                        VStack(spacing: 6) {
                            FriendAvatarBadge(displayName: session.displayName, size: 42, avatarImage: option.imageName)
                                .overlay(alignment: .bottomTrailing) {
                                    if selected {
                                        Image(systemName: "checkmark.circle.fill")
                                            .font(.subheadline)
                                            .foregroundStyle(AppTheme.accentText)
                                            .accessibilityHidden(true)
                                    }
                                }
                            Text(option.label)
                                .font(AppTheme.detail)
                                .multilineTextAlignment(.center)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        .frame(maxWidth: .infinity, minHeight: 78)
                        .padding(.vertical, 4)
                        .background(AppTheme.accentText.opacity(selected ? 0.12 : 0.04), in: RoundedRectangle(cornerRadius: 12))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
            .disabled(isSavingAvatar)

            Button(isSavingAvatar ? "Đang lưu…" : "Lưu ảnh đại diện") {
                saveAvatar(draft, session: session)
            }
            .font(AppTheme.detailSemibold)
            .buttonStyle(.borderedProminent)
            .disabled(isSavingAvatar || draft == ProfileAvatarPreset.resolve(session.prefs.avatar_id).id)

            if avatarSaveFailed {
                Text("Không lưu được ảnh đại diện. Thử lại nhé.")
                    .font(AppTheme.detail)
                    .foregroundStyle(.red)
            }
        }
    }

    private func saveAvatar(_ id: String, session: AuthSession) {
        guard !isSavingAvatar else { return }
        isSavingAvatar = true
        avatarSaveFailed = false
        Task {
            defer { isSavingAvatar = false }
            do {
                let updated = try await app.updatePreferences(UserPreferences(avatar_id: id))
                guard app.session?.token == session.token, updated.id == session.userID else { return }
                guard (updated.prefs?.avatar_id ?? "") == id else {
                    avatarSaveFailed = true
                    return
                }
                avatarDraft = nil
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, app.session?.token == session.token else { return }
                avatarSaveFailed = true
            }
        }
    }

    private var friendCodeCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Mã kết bạn")
                .font(AppTheme.detailSemibold)
                .foregroundStyle(.secondary)
                .accessibilityAddTraits(.isHeader)

            if let friendCode = cleanFriendCode {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .center, spacing: 12) {
                        friendCodeText(friendCode)
                        Spacer(minLength: 8)
                        copyFriendCodeButton(friendCode)
                    }

                    VStack(alignment: .leading, spacing: 10) {
                        friendCodeText(friendCode)
                        copyFriendCodeButton(friendCode)
                    }
                }
            } else if isRefreshingCode {
                HStack(spacing: 10) {
                    ProgressView()
                        .accessibilityHidden(true)
                    Text("Đang tải…")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                }
                .padding(.vertical, 4)
            } else {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 12) {
                        Text("Chưa có mã")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                        Spacer(minLength: 8)
                        reloadFriendCodeButton
                    }

                    VStack(alignment: .leading, spacing: 10) {
                        Text("Chưa có mã")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                        reloadFriendCodeButton
                    }
                }
            }

            if cleanFriendCode == nil, let refreshCodeError {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusWarning,
                    text: refreshCodeError,
                    onDismiss: {
                        self.refreshCodeError = nil
                    }
                )
            }

            Text("Chia sẻ mã để bạn bè tìm bạn.")
                .font(AppTheme.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var reloadFriendCodeButton: some View {
        Button {
            startRefreshFriendCode()
        } label: {
            Text("Tải lại")
                .font(AppTheme.detailSemibold)
                .frame(minHeight: 44)
                .padding(.horizontal, 12)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
    }

    private func friendCodeText(_ friendCode: String) -> some View {
        var spelled = AttributedString("Mã kết bạn \(friendCode)")
        if let codeRange = spelled.range(of: friendCode) {
            spelled[codeRange].accessibilitySpeechSpellsOutCharacters = true
        }
        return Text(friendCode)
            .font(AppTheme.font(.title3, weight: .bold).monospacedDigit())
            .tracking(0.8)
            .foregroundStyle(.primary)
            .accessibilityLabel(Text(spelled))
    }

    private func copyFriendCodeButton(_ friendCode: String) -> some View {
        Button {
            copyFriendCode(friendCode)
        } label: {
            Label(
                copiedCode ? "Đã sao chép" : "Sao chép",
                systemImage: copiedCode ? "checkmark" : "doc.on.doc"
            )
            .font(AppTheme.detailSemibold)
            .foregroundStyle(copiedCode ? AppTheme.statusPositive : AppTheme.accentText)
            .padding(.horizontal, 16)
            .padding(.vertical, 4)
            .frame(minHeight: 44)
            .background(
                (copiedCode ? AppTheme.statusPositive : AppTheme.accentText).opacity(0.12),
                in: Capsule()
            )
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.96))
        .accessibilityLabel(copiedCode ? "Đã sao chép mã kết bạn" : "Sao chép mã kết bạn")
    }

    private var qrCodeSection: some View {
        VStack(spacing: 0) {
            Button {
                withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                    showsQRCode.toggle()
                }
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: "qrcode")
                        .font(.title3.weight(.medium))
                        .foregroundStyle(AppTheme.accentText)
                        .frame(minWidth: qrActionIconWidth)
                        .accessibilityHidden(true)

                    Text(showsQRCode ? "Ẩn mã QR" : "Hiện mã QR")
                        .font(AppTheme.bodySemibold)
                        .foregroundStyle(.primary)

                    Spacer(minLength: 8)

                    Image(systemName: showsQRCode ? "chevron.up" : "chevron.down")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .accessibilityHidden(true)
                }
                .padding(.vertical, 4)
                .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))
            .disabled(cleanFriendCode == nil)
            .accessibilityLabel(showsQRCode ? "Ẩn mã QR kết bạn" : "Hiện mã QR kết bạn")

            if showsQRCode, let friendCode = cleanFriendCode {
                VStack(spacing: 10) {
                    VStack(spacing: 10) {
                        if let qrImage {
                            Image(uiImage: qrImage)
                                .interpolation(.none)
                                .resizable()
                                .scaledToFit()
                                .frame(width: 204, height: 204)
                                .accessibilityLabel("Mã QR kết bạn cho mã \(friendCode)")
                        } else if qrRenderFailed {
                            VStack(spacing: 10) {
                                Image(systemName: "exclamationmark.triangle.fill")
                                    .font(.title2)
                                    .foregroundStyle(AppTheme.statusWarning)
                                    .accessibilityHidden(true)

                                Text("Không tạo được mã QR.")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(Color.black.opacity(0.75))
                                    .multilineTextAlignment(.center)

                                Button {
                                    qrRetryNonce += 1
                                } label: {
                                    Text("Thử lại")
                                        .font(AppTheme.detailSemibold)
                                        .frame(minHeight: 44)
                                        .padding(.horizontal, 12)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                                .tint(AppTheme.accentText)
                            }
                            .frame(minWidth: 204, maxWidth: 240, minHeight: 204)
                        } else {
                            ProgressView()
                                .frame(width: 204, height: 204)
                                .accessibilityLabel("Đang tạo mã QR")
                        }

                        if !qrRenderFailed {
                            Text("Quét bằng Kề Bên")
                                .font(AppTheme.caption)
                                .foregroundStyle(Color.black.opacity(0.62))
                        }
                    }
                    .environment(\.colorScheme, .light)
                    .padding(20)
                    .background(
                        Color.white,
                        in: RoundedRectangle(cornerRadius: 14, style: .continuous)
                    )
                    .overlay {
                        RoundedRectangle(cornerRadius: 14, style: .continuous)
                            .strokeBorder(Color.black.opacity(0.08), lineWidth: 1)
                            .allowsHitTesting(false)
                    }
                }
                .padding(.top, 14)
                .frame(maxWidth: .infinity)
                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }
        }
    }

    private var desktopQRNotice: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "laptopcomputer")
                .font(.body.weight(.medium))
                .foregroundStyle(.secondary)
                .frame(minWidth: desktopNoticeIconWidth)
                .accessibilityHidden(true)

            Text("Máy tính chỉ hiện mã để bạn quét bằng điện thoại.")
                .font(AppTheme.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var scanFriendButton: some View {
        Button {
            showsQRScanner = true
        } label: {
            Label("Quét mã QR", systemImage: "qrcode.viewfinder")
                .font(AppTheme.action)
                .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                .appButtonContentPadding()
        }
        .appProminentCapsuleButton(
            tint: AppTheme.prominentAccentFill,
            reduceTransparency: reduceTransparency,
            increasedContrast: contrast == .increased
        )
        .accessibilityHint("Mở camera quét mã QR kết bạn ngay")
    }

    private func syncQRImageIfNeeded() async {
        guard let friendCode = cleanFriendCode else {
            qrImage = nil
            qrImageCode = ""
            qrRenderFailed = false
            return
        }
        guard showsQRCode else {
            if qrImageCode != friendCode {
                qrImage = nil
                qrImageCode = ""
            }
            qrRenderFailed = false
            return
        }
        guard qrImage == nil || qrImageCode != friendCode else {
            qrRenderFailed = false
            return
        }
        qrRenderFailed = false
        let payload = FriendCodeParser.encodeQRPayload(friendCode)
        let renderTask = Task.detached(priority: .userInitiated) {
            QRCodeImageRenderer.generate(from: payload, scale: 12)
        }
        let rendered = await withTaskCancellationHandler {
            await renderTask.value
        } onCancel: {
            renderTask.cancel()
        }
        guard !Task.isCancelled, showsQRCode, cleanFriendCode == friendCode else { return }
        if let rendered {
            qrImage = rendered
            qrImageCode = friendCode
            qrRenderFailed = false
        } else {
            qrImage = nil
            qrImageCode = ""
            qrRenderFailed = true
        }
    }

    private func applyScreenBrightness(boost: Bool) {
        if boost {
            guard let screen = activeScreen else { return }
            if savedScreenBrightness == nil {
                savedScreenBrightness = screen.brightness
            }
            boostedScreen = screen
            let targetBrightness = max(screen.brightness, 0.85)
            if screen.brightness < targetBrightness {
                screen.brightness = targetBrightness
            }
        } else {
            restoreScreenBrightness()
        }
    }

    private func restoreScreenBrightness() {
        guard let originalBrightness = savedScreenBrightness else { return }
        if let screen = boostedScreen ?? activeScreen {
            screen.brightness = originalBrightness
        }
        savedScreenBrightness = nil
        boostedScreen = nil
    }

    private func copyFriendCode(_ friendCode: String) {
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

    private func startRefreshFriendCode() {
        guard !isRefreshingCode else { return }
        refreshCodeTask?.cancel()
        refreshCodeTask = Task {
            await refreshFriendCode()
            refreshCodeTask = nil
        }
    }

    private func refreshFriendCode() async {
        guard !isRefreshingCode else { return }
        isRefreshingCode = true
        refreshCodeError = nil
        defer { isRefreshingCode = false }
        await app.restoreSession()
        guard !Task.isCancelled else { return }
        if isStudentAccount && cleanFriendCode == nil {
            refreshCodeError = "Không tải được mã. Kiểm tra mạng và thử lại."
        }
    }
}
