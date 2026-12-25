import AVKit
import ImageIO
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

private let vaultCommonPlatforms = ["Zalo", "Facebook", "TikTok", "Instagram", "Tin nhắn", "Ngoài đời"]

private enum VaultPlatformSelection: Hashable {
    case none
    case preset(String)
    case custom

    static func from(platform: String) -> (selection: VaultPlatformSelection, customText: String) {
        let trimmed = platform.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return (.none, "") }
        if vaultCommonPlatforms.contains(trimmed) {
            return (.preset(trimmed), "")
        }
        return (.custom, trimmed)
    }
}

private enum ActiveVaultSheet: Identifiable {
    case add
    case detail(VaultItem)
    case editMetadata(VaultItem)
    case sendToCase(VaultItem)
    case sendPDFPack([VaultItem])

    var id: String {
        switch self {
        case .add:
            return "add"
        case .detail(let item):
            return "detail-\(item.id.uuidString)"
        case .editMetadata(let item):
            return "edit-\(item.id.uuidString)"
        case .sendToCase(let item):
            return "send-\(item.id.uuidString)"
        case .sendPDFPack:
            return "send-pdf-pack"
        }
    }
}

private enum PendingVaultTransition {
    case editMetadata(VaultItem)
    case sendToCase(VaultItem)
    case createNewCaseWithItem(VaultItem?)
    case deleteItem(VaultItem)
    case sensitiveRedReport(metadataNote: String, sha256Hash: String)
}

private struct ExportedVaultPDFFile: Identifiable {
    let id = UUID()
    let url: URL
}

private func removeTemporaryExportedPDF(_ url: URL) {
    EvidenceVaultStore.unregisterActiveTemporaryArtifact(url)
    Task.detached(priority: .utility) {
        try? FileManager.default.removeItem(at: url)
    }
}

private struct VaultActivityShareSheet: UIViewControllerRepresentable {
    let fileURL: URL

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: [fileURL], applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}

private enum VaultPINValidation {
    static let maxLength = 12

    static func digitsOnly(_ raw: String, maxLength: Int = maxLength) -> String {
        String(raw.unicodeScalars.filter { $0.value >= 48 && $0.value <= 57 }.prefix(maxLength))
    }
}

struct EvidenceVaultView: View {
    var app: AppState
    var vault: EvidenceVaultStore
    var isTabVisible: Bool = true
    var onTriggerSensitiveRedReport: (_ metadataNote: String, _ sha256Hash: String) -> Void = { _, _ in }
    var onCreateReportWithVaultItem: (_ item: VaultItem?) -> Void = { _ in }
    var onOpenSettings: () -> Void = {}

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var isPINFocused: Bool

    @State private var pinInput = ""
    @State private var unlockError: String?
    @State private var isUnlockingBiometrics = false
    @State private var isUnlockingPIN = false
    @State private var pinLockoutNotice: RateLimitCooldownNotice?
    @State private var pinLockoutTask: Task<Void, Never>?
    @State private var unlockErrorPulse = 0
    @State private var unlockSuccessPulse = 0
    @State private var showsForgotPINAlert = false
    @State private var showsMasterKeyResetConfirm = false
    @State private var isResettingMissingKeyVault = false

    @State private var revealedItemIDs: Set<UUID> = []
    @State private var searchQuery = ""
    @State private var searchDebounceTask: Task<Void, Never>?
    @State private var cachedFilteredItems: [VaultItem] = []
    @State private var isSelecting = false
    @State private var selectedItemIDs: Set<UUID> = []
    @State private var activeSheet: ActiveVaultSheet?
    @State private var pendingTransition: PendingVaultTransition?
    @State private var itemPendingDelete: VaultItem?
    @State private var actionFeedback: String?
    @State private var actionError: String?
    @State private var preservedSensitiveReport: (metadataNote: String, sha256Hash: String)?
    @State private var pendingExportPDFItems: [VaultItem]?
    @State private var isExportingPDF = false
    @State private var exportedPDFFile: ExportedVaultPDFFile?
    @State private var presentedExportedPDFURL: URL?
    @State private var exportPDFTask: Task<Void, Never>?

    private func recomputeFilteredItems() {
        guard vault.isUnlocked else {
            if !cachedFilteredItems.isEmpty {
                cachedFilteredItems = []
            }
            return
        }
        let query = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else {
            cachedFilteredItems = vault.items
            return
        }
        cachedFilteredItems = vault.items.filter { item in
            item.platform.localizedStandardContains(query)
                || item.who.localizedStandardContains(query)
                || item.occurredNote.localizedStandardContains(query)
                || item.filename.localizedStandardContains(query)
                || item.sha256Hash.localizedStandardContains(query)
        }
    }

    var body: some View {
        let displayedItems = vault.isUnlocked ? cachedFilteredItems : []
        let allFilteredSelected = isSelecting
            && !displayedItems.isEmpty
            && displayedItems.allSatisfy { selectedItemIDs.contains($0.id) }

        NavigationStack {
            Group {
                if vault.isUnlocked {
                    unlockedContent(displayedItems: displayedItems)
                        .transition(.opacity)
                } else {
                    lockedContent
                        .transition(.opacity)
                }
            }
            .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: vault.isUnlocked)
            .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: isSelecting)
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Két")
            .navigationBarTitleDisplayMode(.large)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    if vault.isUnlocked && isSelecting {
                        Button(allFilteredSelected ? "Bỏ chọn" : "Chọn hết") {
                            if allFilteredSelected {
                                for item in displayedItems {
                                    selectedItemIDs.remove(item.id)
                                }
                            } else {
                                for item in displayedItems {
                                    selectedItemIDs.insert(item.id)
                                }
                            }
                        }
                        .disabled(displayedItems.isEmpty)
                    } else {
                        Button(action: onOpenSettings) {
                            Label("Cài đặt", systemImage: "gearshape")
                        }
                    }
                }

                if vault.isUnlocked {
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        if isSelecting {
                            Button("Xong") {
                                isSelecting = false
                                selectedItemIDs.removeAll()
                            }
                        } else {
                            if vault.items.count > 1 {
                                Button {
                                    isSelecting = true
                                    selectedItemIDs.removeAll()
                                } label: {
                                    Label("Chọn nhiều mục", systemImage: "checkmark.circle")
                                }
                            }

                            Button {
                                lockVaultAndClearTransientState()
                            } label: {
                                Label("Khóa Két ngay", systemImage: "lock.fill")
                            }

                            Button {
                                activeSheet = .add
                            } label: {
                                Label("Thêm bằng chứng", systemImage: "plus")
                            }
                        }
                    }
                }
            }
        }
        .onAppear {
            recomputeFilteredItems()
            if !vault.isUnlocked {
                syncPINLockoutCountdown()
            }
        }
        .onChange(of: vault.items) { _, _ in
            searchDebounceTask?.cancel()
            searchDebounceTask = nil
            recomputeFilteredItems()
        }
        .onChange(of: searchQuery) { _, newValue in
            searchDebounceTask?.cancel()
            let trimmed = newValue.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty {
                searchDebounceTask = nil
                recomputeFilteredItems()
                return
            }
            searchDebounceTask = Task {
                try? await Task.sleep(for: .milliseconds(150))
                guard !Task.isCancelled else { return }
                recomputeFilteredItems()
            }
        }
        .onChange(of: isTabVisible) { _, visible in
            if !visible {
                isPINFocused = false
                revealedItemIDs.removeAll()
            }
        }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase != .active {
                isPINFocused = false
                revealedItemIDs.removeAll()
            } else if !vault.isUnlocked {
                syncPINLockoutCountdown()
            }
        }
        .onChange(of: app.session?.userID) { oldUserID, newUserID in
            if oldUserID != newUserID {
                preservedSensitiveReport = nil
                cancelPINLockoutCountdown()
            }
        }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            recomputeFilteredItems()
            if !unlocked {
                clearTransientStateOnLock()
                syncPINLockoutCountdown()
            } else {
                cancelPINLockoutCountdown()
            }
        }
        .onDisappear {
            searchDebounceTask?.cancel()
            searchDebounceTask = nil
            cancelPINLockoutCountdown()
            exportPDFTask?.cancel()
            exportPDFTask = nil
            isExportingPDF = false
        }
        .sheet(item: $activeSheet, onDismiss: handleSheetDismiss) { sheet in
            switch sheet {
            case .add:
                AddEvidenceSheet(
                    vault: vault,
                    onSensitiveBlocked: { metadataNote, sha256Hash in
                        preservedSensitiveReport = (metadataNote: metadataNote, sha256Hash: sha256Hash)
                    },
                    onTriggerSensitiveRedReport: { metadataNote, sha256Hash in
                        preservedSensitiveReport = nil
                        pendingTransition = .sensitiveRedReport(
                            metadataNote: metadataNote,
                            sha256Hash: sha256Hash
                        )
                        activeSheet = nil
                    },
                    onSaved: {
                        actionFeedback = "Đã mã hóa và lưu bằng chứng vào Két."
                        actionError = nil
                    }
                )
            case .detail(let item):
                VaultItemDetailSheet(
                    item: item,
                    vault: vault,
                    isTabVisible: isTabVisible,
                    isRevealed: revealedItemIDs.contains(item.id),
                    onToggleReveal: { toggleReveal(for: item.id) },
                    onEditMetadata: { latestItem in
                        pendingTransition = .editMetadata(latestItem)
                        activeSheet = nil
                    },
                    onSendToCase: { latestItem in
                        pendingTransition = .sendToCase(latestItem)
                        activeSheet = nil
                    },
                    onRequestDelete: { latestItem in
                        pendingTransition = .deleteItem(latestItem)
                        activeSheet = nil
                    }
                )
            case .editMetadata(let item):
                EditVaultItemMetadataSheet(
                    item: item,
                    vault: vault,
                    onSaved: {
                        actionFeedback = "Đã cập nhật ghi chú bằng chứng."
                        actionError = nil
                    }
                )
            case .sendToCase(let item):
                SendVaultItemToCaseSheet(
                    app: app,
                    vault: vault,
                    item: item,
                    onCreateNewCaseWithItem: { chosenItem in
                        pendingTransition = .createNewCaseWithItem(chosenItem)
                        activeSheet = nil
                    },
                    onAttached: { caseCode in
                        actionFeedback = "Đã gửi bằng chứng vào hồ sơ \(caseCode)."
                        actionError = nil
                    }
                )
            case .sendPDFPack(let items):
                SendVaultEvidenceToCaseSheet(
                    app: app,
                    vault: vault,
                    items: items,
                    onCreateNewReport: {
                        pendingTransition = .createNewCaseWithItem(items.count == 1 ? items.first : nil)
                        activeSheet = nil
                    },
                    onAttached: { caseCode in
                        isSelecting = false
                        selectedItemIDs.removeAll()
                        actionFeedback = "Đã gửi gói bằng chứng PDF vào hồ sơ \(caseCode)."
                        actionError = nil
                    }
                )
            }
        }
        .confirmationDialog(
            "Xóa bằng chứng khỏi Két?",
            isPresented: Binding(
                get: { itemPendingDelete != nil },
                set: { if !$0 { itemPendingDelete = nil } }
            ),
            titleVisibility: .visible
        ) {
            Button("Xóa vĩnh viễn", role: .destructive) {
                if let target = itemPendingDelete {
                    delete(target)
                }
                itemPendingDelete = nil
            }
            Button("Hủy", role: .cancel) {
                itemPendingDelete = nil
            }
        } message: {
            Text("Tệp đã mã hóa trên thiết bị sẽ bị xóa hoàn toàn và không thể khôi phục.")
        }
        .confirmationDialog(
            "Xuất tệp PDF không mã hóa?",
            isPresented: Binding(
                get: { pendingExportPDFItems != nil },
                set: { if !$0 { pendingExportPDFItems = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let exportItems = pendingExportPDFItems {
                Button("Tiếp tục xuất PDF") {
                    pendingExportPDFItems = nil
                    startExportPDF(items: exportItems)
                }
            }
            Button("Hủy", role: .cancel) {
                pendingExportPDFItems = nil
            }
        } message: {
            Text("Tệp PDF xuất ra không còn được mã hóa bằng Két và có thể xem được khi chia sẻ sang ứng dụng khác.")
        }
        .sheet(item: $exportedPDFFile, onDismiss: {
            if let dismissedURL = presentedExportedPDFURL,
               exportedPDFFile?.url != dismissedURL {
                presentedExportedPDFURL = nil
                removeTemporaryExportedPDF(dismissedURL)
            }
        }) { exported in
            VaultActivityShareSheet(fileURL: exported.url)
        }
        .sensoryFeedback(.error, trigger: unlockErrorPulse)
        .sensoryFeedback(.success, trigger: unlockSuccessPulse)
        .alert("Quên mã PIN Két?", isPresented: $showsForgotPINAlert) {
            if !vault.canUseBiometrics {
                Button("Mở Cài đặt") {
                    if let url = URL(string: UIApplication.openSettingsURLString) {
                        openURL(url)
                    }
                }
            }
            Button("Đã hiểu", role: .cancel) {}
        } message: {
            Text(
                vault.canUseBiometrics
                    ? "Bạn có thể mở Két bằng \(vault.biometryLabel), sau đó vào Cài đặt → Bảo mật để đổi hoặc xóa mã PIN."
                    : "Mã PIN Két chỉ được lưu mã hóa trên thiết bị này nên không thể khôi phục từ xa. Nếu thiết bị có sinh trắc học, hãy bật lại trong Cài đặt máy để mở Két."
            )
        }
        .confirmationDialog(
            "Xóa dữ liệu Két không thể giải mã?",
            isPresented: $showsMasterKeyResetConfirm,
            titleVisibility: .visible
        ) {
            Button("Xóa dữ liệu cũ và khởi tạo lại Két", role: .destructive) {
                Task { await resetVaultAfterMissingMasterKey() }
            }
            Button("Hủy", role: .cancel) {}
        } message: {
            Text("Khóa giải mã cũ trên thiết bị không còn nên các tệp mã hóa cũ không thể mở lại. Khởi tạo lại sẽ xóa toàn bộ tệp lỗi để bạn có thể tiếp tục dùng Két.")
        }
    }

    private var lockedContent: some View {
        GeometryReader { viewport in
            ScrollView {
                VStack(spacing: 20) {
                    ShieldPose(.privacy, size: 84)

                    VStack(spacing: 6) {
                        Text("Két đang khóa")
                            .font(AppTheme.title)
                            .multilineTextAlignment(.center)
                            .accessibilityAddTraits(.isHeader)

                        Text("Mã hóa trên thiết bị này.")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                    }

                    if preservedSensitiveReport != nil {
                        NoticeBanner(
                            symbol: "exclamationmark.shield.fill",
                            tint: AppTheme.laneRed,
                            text: "Còn phiên khẩn cấp chưa xong. Mở Két để tiếp tục."
                        )
                    }

                    VStack(spacing: 12) {
                        if vault.canUseBiometrics {
                            Button {
                                Task { await unlockWithBiometrics() }
                            } label: {
                                HStack(spacing: 8) {
                                    if isUnlockingBiometrics {
                                        ProgressView()
                                            .tint(.white)
                                            .accessibilityHidden(true)
                                    } else {
                                        Image(systemName: vault.biometrySymbol)
                                            .accessibilityHidden(true)
                                    }
                                    Text("Mở bằng \(vault.biometryLabel)")
                                }
                                .font(AppTheme.action)
                                .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                                .appButtonContentPadding()
                            }
                            .appProminentCapsuleButton(
                                reduceTransparency: reduceTransparency,
                                increasedContrast: contrast == .increased
                            )
                            .disabled(isUnlockingBiometrics || isUnlockingPIN)
                        }

                        if vault.hasPIN {
                            VStack(spacing: 12) {
                                SecureField("Mã PIN Két", text: $pinInput)
                                    .keyboardType(.numberPad)
                                    .autocorrectionDisabled()
                                    .textInputAutocapitalization(.never)
                                    .focused($isPINFocused)
                                    .disabled(isUnlockingPIN || isUnlockingBiometrics || pinLockoutNotice != nil)
                                    .padding(.horizontal, 14)
                                    .padding(.vertical, 12)
                                    .appInputField(isFocused: isPINFocused, cornerRadius: 14)
                                    .onChange(of: pinInput) { _, newValue in
                                        let cleaned = VaultPINValidation.digitsOnly(newValue)
                                        if cleaned != newValue {
                                            pinInput = cleaned
                                            return
                                        }
                                        if !cleaned.isEmpty {
                                            unlockError = nil
                                        }
                                    }
                                    .onSubmit {
                                        Task { await unlockWithPIN() }
                                    }
                                    .toolbar {
                                        ToolbarItemGroup(placement: .keyboard) {
                                            Button("Xong") {
                                                isPINFocused = false
                                                AppTheme.dismissKeyboard()
                                            }
                                            Spacer()
                                            Button("Mở khóa") {
                                                Task { await unlockWithPIN() }
                                            }
                                            .font(AppTheme.bodySemibold)
                                            .disabled(
                                                isUnlockingPIN
                                                    || isUnlockingBiometrics
                                                    || pinLockoutNotice != nil
                                                    || pinInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                            )
                                        }
                                    }

                                Button {
                                    Task { await unlockWithPIN() }
                                } label: {
                                    HStack(spacing: 8) {
                                        if isUnlockingPIN {
                                            ProgressView()
                                                .accessibilityHidden(true)
                                        }
                                        Text(isUnlockingPIN ? "Đang kiểm tra…" : "Mở bằng mã PIN")
                                    }
                                    .font(AppTheme.action)
                                    .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                    .appButtonContentPadding()
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                                .disabled(
                                    isUnlockingPIN
                                        || isUnlockingBiometrics
                                        || pinLockoutNotice != nil
                                        || pinInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                )

                                Button {
                                    showsForgotPINAlert = true
                                } label: {
                                    Text("Quên mã PIN?")
                                        .font(AppTheme.detailMedium)
                                        .foregroundStyle(.secondary)
                                        .frame(minHeight: AppLayout.minTouchTarget)
                                }
                                .buttonStyle(.plain)
                            }
                            .modifier(HorizontalShakeEffect(amount: reduceMotion ? 0 : 10, animatableData: CGFloat(unlockErrorPulse)))
                        }

                        if !vault.hasPIN && !vault.canUseBiometrics {
                            if vault.hasExistingVaultData {
                                VStack(spacing: 10) {
                                    NoticeBanner(
                                        symbol: "lock.shield.fill",
                                        tint: AppTheme.statusWarning,
                                        text: "Bật lại sinh trắc học trong Cài đặt máy để mở Két."
                                    )
                                    Button {
                                        if let url = URL(string: UIApplication.openSettingsURLString) {
                                            openURL(url)
                                        }
                                    } label: {
                                        Label("Mở Cài đặt", systemImage: "gear")
                                            .font(AppTheme.action)
                                            .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                    }
                                    .buttonStyle(.bordered)
                                    .buttonBorderShape(.capsule)
                                }
                            } else {
                                VaultPINSetupForm(vault: vault, unlockError: $unlockError)
                            }
                        }
                    }

                    if let pinLockoutNotice {
                        RateLimitCountdownBanner(
                            notice: pinLockoutNotice,
                            retryAccessibilityVerb: "thử lại"
                        )
                    } else if let unlockError {
                        VStack(spacing: 10) {
                            NoticeBanner(
                                symbol: "exclamationmark.triangle.fill",
                                tint: AppTheme.statusCritical,
                                text: unlockError
                            )
                            if vault.isMasterKeyMissingRecoveryAvailable {
                                Button(role: .destructive) {
                                    showsMasterKeyResetConfirm = true
                                } label: {
                                    HStack(spacing: 8) {
                                        if isResettingMissingKeyVault {
                                            ProgressView()
                                                .accessibilityHidden(true)
                                        }
                                        Text(isResettingMissingKeyVault ? "Đang khởi tạo lại…" : "Xóa dữ liệu lỗi & khởi tạo lại Két")
                                    }
                                    .font(AppTheme.action)
                                    .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                    .appButtonContentPadding()
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                                .disabled(isResettingMissingKeyVault || isUnlockingPIN || isUnlockingBiometrics)
                            }
                        }
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 24)
                .frame(maxWidth: 460)
                .frame(maxWidth: .infinity, minHeight: viewport.size.height, alignment: .center)
            }
            .scrollDismissesKeyboard(.interactively)
        }
    }

    private var galleryColumns: [GridItem] {
        if dynamicTypeSize.isAccessibilitySize {
            return [GridItem(.flexible(), spacing: 14)]
        }
        let count = horizontalSizeClass == .regular ? 3 : 2
        return Array(repeating: GridItem(.flexible(), spacing: 14), count: count)
    }

    private func unlockedContent(displayedItems: [VaultItem]) -> some View {
        let targets = isSelecting
            ? displayedItems.filter { selectedItemIDs.contains($0.id) }
            : displayedItems

        return ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                VStack(alignment: .leading, spacing: 14) {
                    if let preserved = preservedSensitiveReport {
                        VStack(alignment: .leading, spacing: 10) {
                            NoticeBanner(
                                symbol: "exclamationmark.shield.fill",
                                tint: AppTheme.laneRed,
                                text: "Đã giữ mã đối chiếu để bạn mở báo cáo khẩn cấp."
                            )

                            Text("SHA-256: \(CaseEvidenceSupport.shortSHA256(preserved.sha256Hash))")
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(.secondary)
                                .contextMenu {
                                    Button {
                                        PrivateClipboard.copy(preserved.sha256Hash)
                                    } label: {
                                        Label("Sao chép mã SHA-256", systemImage: "doc.on.doc")
                                    }
                                }
                                .accessibilityLabel("Mã SHA-256: \(preserved.sha256Hash)")

                            if dynamicTypeSize.isAccessibilitySize {
                                VStack(spacing: 8) {
                                    Button {
                                        let pending = preserved
                                        preservedSensitiveReport = nil
                                        onTriggerSensitiveRedReport(pending.metadataNote, pending.sha256Hash)
                                    } label: {
                                        Label("Mở báo cáo khẩn cấp", systemImage: "exclamationmark.shield.fill")
                                            .font(AppTheme.detailSemibold)
                                            .frame(maxWidth: .infinity, minHeight: 44)
                                    }
                                    .buttonStyle(.borderedProminent)
                                    .buttonBorderShape(.capsule)
                                    .tint(AppTheme.prominentRedFill)

                                    Button {
                                        preservedSensitiveReport = nil
                                    } label: {
                                        Text("Bỏ qua")
                                            .font(AppTheme.detailMedium)
                                            .frame(maxWidth: .infinity, minHeight: 44)
                                    }
                                    .buttonStyle(.bordered)
                                    .buttonBorderShape(.capsule)
                                }
                            } else {
                                HStack(spacing: 10) {
                                    Button {
                                        let pending = preserved
                                        preservedSensitiveReport = nil
                                        onTriggerSensitiveRedReport(pending.metadataNote, pending.sha256Hash)
                                    } label: {
                                        Label("Mở báo cáo khẩn cấp", systemImage: "exclamationmark.shield.fill")
                                            .font(AppTheme.detailSemibold)
                                            .frame(maxWidth: .infinity, minHeight: 44)
                                    }
                                    .buttonStyle(.borderedProminent)
                                    .buttonBorderShape(.capsule)
                                    .tint(AppTheme.prominentRedFill)

                                    Button {
                                        preservedSensitiveReport = nil
                                    } label: {
                                        Text("Bỏ qua")
                                            .font(AppTheme.detailMedium)
                                            .frame(minHeight: AppLayout.minTouchTarget)
                                    }
                                    .buttonStyle(.bordered)
                                    .buttonBorderShape(.capsule)
                                }
                            }
                        }
                    }

                    if !vault.items.isEmpty {
                        VaultActionStrip(
                            items: targets,
                            isSelectionMode: isSelecting,
                            isExportingPDF: isExportingPDF,
                            onRequestExportPDF: {
                                guard !targets.isEmpty, !isExportingPDF else { return }
                                pendingExportPDFItems = targets
                            },
                            onSendPDFPack: {
                                guard !targets.isEmpty else { return }
                                activeSheet = .sendPDFPack(targets)
                            }
                        )
                    }

                    if let actionFeedback {
                        NoticeBanner(
                            symbol: "checkmark.circle.fill",
                            tint: AppTheme.statusPositive,
                            text: actionFeedback,
                            onDismiss: {
                                self.actionFeedback = nil
                            }
                        )
                        .contentTransition(reduceMotion ? .identity : .opacity)
                        .transition(AppTheme.feedbackAppearance)
                    }
                }
                .animation(reduceMotion ? nil : AppTheme.feedbackAnimation, value: actionFeedback)

                if let actionError {
                    NoticeBanner(
                        symbol: "exclamationmark.triangle.fill",
                        tint: AppTheme.statusCritical,
                        text: actionError,
                        onDismiss: {
                            self.actionError = nil
                        }
                    )
                }

                if vault.items.isEmpty {
                    VaultEmptyCard(onAdd: { activeSheet = .add })
                } else if displayedItems.isEmpty {
                    ContentUnavailableView {
                        Label("Không tìm thấy bằng chứng", systemImage: "magnifyingglass")
                    } description: {
                        Text("Không có mục nào khớp với “\(searchQuery.trimmingCharacters(in: .whitespacesAndNewlines))”.")
                    }
                    .padding(.vertical, 32)
                } else {
                    LazyVGrid(columns: galleryColumns, spacing: 14) {
                        ForEach(displayedItems) { item in
                            VaultItemCard(
                                item: item,
                                vault: vault,
                                isRevealed: revealedItemIDs.contains(item.id),
                                isSelecting: isSelecting,
                                isSelected: selectedItemIDs.contains(item.id),
                                onToggleSelect: { toggleSelection(for: item.id) },
                                onToggleReveal: { toggleReveal(for: item.id) },
                                onOpenDetail: { activeSheet = .detail(item) },
                                onEditMetadata: { activeSheet = .editMetadata(item) },
                                onSendToCase: { activeSheet = .sendToCase(item) },
                                onRequestDelete: { itemPendingDelete = item }
                            )
                            .equatable()
                        }
                    }
                }
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.top, AppLayout.pageTop)
            .padding(.bottom, AppLayout.pageBottom)
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity)
        }
        .searchable(
            text: $searchQuery,
            placement: .navigationBarDrawer(displayMode: .automatic),
            prompt: "Tìm nền tảng, ghi chú…"
        )
    }

    private func handleSheetDismiss() {
        guard let pending = pendingTransition else { return }
        pendingTransition = nil
        switch pending {
        case .sensitiveRedReport(let metadataNote, let sha256Hash):
            onTriggerSensitiveRedReport(metadataNote, sha256Hash)
        case .createNewCaseWithItem(let item):
            onCreateReportWithVaultItem(item)
        case .editMetadata(let item):
            guard vault.isUnlocked else { return }
            activeSheet = .editMetadata(item)
        case .sendToCase(let item):
            guard vault.isUnlocked else { return }
            activeSheet = .sendToCase(item)
        case .deleteItem(let item):
            guard vault.isUnlocked else { return }
            itemPendingDelete = item
        }
    }

    private func clearTransientStateOnLock() {
        isPINFocused = false
        isUnlockingPIN = false
        revealedItemIDs.removeAll()
        searchDebounceTask?.cancel()
        searchDebounceTask = nil
        searchQuery = ""
        isSelecting = false
        selectedItemIDs.removeAll()
        pinInput = ""
        unlockError = nil
        actionFeedback = nil
        actionError = nil
        pendingTransition = nil
        activeSheet = nil
        itemPendingDelete = nil
        pendingExportPDFItems = nil
        exportPDFTask?.cancel()
        exportPDFTask = nil
        isExportingPDF = false
        if let activeURL = presentedExportedPDFURL {
            presentedExportedPDFURL = nil
            removeTemporaryExportedPDF(activeURL)
        }
        exportedPDFFile = nil
    }

    private func lockVaultAndClearTransientState() {
        preservedSensitiveReport = nil
        clearTransientStateOnLock()
        vault.lock()
    }

    private func startExportPDF(items: [VaultItem]) {
        guard !isExportingPDF, !items.isEmpty, vault.isUnlocked else { return }
        exportPDFTask?.cancel()
        isExportingPDF = true
        actionError = nil
        exportPDFTask = Task {
            defer {
                isExportingPDF = false
                exportPDFTask = nil
            }
            do {
                let url = try await vault.exportPackagePDFAsync(items: items)
                guard !Task.isCancelled, vault.isUnlocked else {
                    removeTemporaryExportedPDF(url)
                    return
                }
                if let staleURL = presentedExportedPDFURL, staleURL != url {
                    removeTemporaryExportedPDF(staleURL)
                }
                presentedExportedPDFURL = url
                exportedPDFFile = ExportedVaultPDFFile(url: url)
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, vault.isUnlocked else { return }
                actionError = error.localizedDescription
            }
        }
    }

    private func syncPINLockoutCountdown() {
        let remaining = vault.pinLockoutRemainingSeconds
        if remaining > 0 {
            startPINLockoutCountdown(seconds: remaining)
        } else {
            cancelPINLockoutCountdown()
        }
    }

    private func startPINLockoutCountdown(seconds: Int) {
        let safeSeconds = max(1, seconds)
        let now = Date()
        let incoming = RateLimitCooldownNotice(
            summary: "Nhập sai PIN quá nhiều lần",
            startedAt: now,
            expiresAt: now.addingTimeInterval(TimeInterval(safeSeconds))
        )
        let merged = incoming.merged(with: pinLockoutNotice)
        pinLockoutNotice = merged
        unlockError = nil
        pinLockoutTask?.cancel()
        pinLockoutTask = Task {
            let wait = max(0.2, merged.expiresAt.timeIntervalSinceNow + 0.05)
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled else { return }
            pinLockoutNotice = nil
            pinLockoutTask = nil
        }
    }

    private func cancelPINLockoutCountdown() {
        pinLockoutTask?.cancel()
        pinLockoutTask = nil
        pinLockoutNotice = nil
    }

    private func resetVaultAfterMissingMasterKey() async {
        guard !isResettingMissingKeyVault, vault.isMasterKeyMissingRecoveryAvailable else { return }
        isResettingMissingKeyVault = true
        defer { isResettingMissingKeyVault = false }
        do {
            try await vault.resetOrphanedVaultAfterMissingMasterKeyAsync()
            pinInput = ""
            unlockError = nil
            unlockSuccessPulse += 1
        } catch is CancellationError {
            return
        } catch {
            let message = error.localizedDescription
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func unlockWithBiometrics() async {
        guard !isUnlockingBiometrics else { return }
        isUnlockingBiometrics = true
        unlockError = nil
        defer { isUnlockingBiometrics = false }

        let result = await vault.unlockWithBiometrics()
        switch result {
        case .unlocked:
            pinInput = ""
            unlockError = nil
            cancelPINLockoutCountdown()
            unlockSuccessPulse += 1
        case .cancelled:
            break
        case .unavailable(let message), .failed(let message):
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func unlockWithPIN() async {
        guard !isUnlockingPIN, !isUnlockingBiometrics else { return }
        let remainingBefore = vault.pinLockoutRemainingSeconds
        if remainingBefore > 0 {
            let message = VaultError.pinLockedOut(retryAfterSeconds: remainingBefore).localizedDescription
            startPINLockoutCountdown(seconds: remainingBefore)
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            return
        }
        let candidate = pinInput
        guard !candidate.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        isUnlockingPIN = true
        unlockError = nil
        pinInput = ""
        defer { isUnlockingPIN = false }

        switch await vault.unlockWithPINResultAsync(candidate) {
        case .unlocked:
            isPINFocused = false
            unlockError = nil
            cancelPINLockoutCountdown()
            unlockSuccessPulse += 1
        case .cancelled:
            break
        case .lockedOut(let remaining):
            isPINFocused = false
            let message = VaultError.pinLockedOut(retryAfterSeconds: remaining).localizedDescription
            startPINLockoutCountdown(seconds: remaining)
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        case .invalidPIN:
            let remainingAttempts = vault.remainingPINAttemptsBeforeLockout
            let message = (1...2).contains(remainingAttempts)
                ? "Mã PIN không đúng. Còn \(remainingAttempts) lần thử trước khi tạm khóa."
                : "Mã PIN không đúng. Vui lòng thử lại."
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            Task { @MainActor in
                isPINFocused = true
            }
        case .failed(let message):
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            if vault.pinLockoutRemainingSeconds == 0 {
                Task { @MainActor in
                    isPINFocused = true
                }
            }
        }
    }

    private func toggleSelection(for id: UUID) {
        if selectedItemIDs.contains(id) {
            selectedItemIDs.remove(id)
        } else {
            selectedItemIDs.insert(id)
        }
    }

    private func toggleReveal(for id: UUID) {
        if revealedItemIDs.contains(id) {
            revealedItemIDs.remove(id)
        } else {
            revealedItemIDs.insert(id)
        }
    }

    private func delete(_ item: VaultItem) {
        Task {
            do {
                try await vault.deleteItemAsync(item)
                revealedItemIDs.remove(item.id)
                selectedItemIDs.remove(item.id)
                if vault.items.count <= 1 {
                    isSelecting = false
                    selectedItemIDs.removeAll()
                }
                actionFeedback = "Đã xóa bằng chứng khỏi Két."
                actionError = nil
            } catch {
                actionError = error.localizedDescription
            }
        }
    }
}

private struct VaultPINSetupForm: View {
    private enum SetupField: Hashable {
        case pin
        case confirm
    }

    var vault: EvidenceVaultStore
    @Binding var unlockError: String?

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @FocusState private var focusedField: SetupField?
    @State private var newPIN = ""
    @State private var confirmPIN = ""
    @State private var isCreatingPIN = false

    private var cleanPIN: String { newPIN.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var cleanConfirm: String { confirmPIN.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Tạo mã PIN (4–12 số) để khóa Két.")
                .font(AppTheme.detail)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)

            SecureField("Nhập mã PIN", text: $newPIN)
                .keyboardType(.numberPad)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .focused($focusedField, equals: .pin)
                .disabled(isCreatingPIN)
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .appInputField(isFocused: focusedField == .pin, cornerRadius: 14)
                .onChange(of: newPIN) { _, newValue in
                    let digitsOnly = VaultPINValidation.digitsOnly(newValue)
                    if digitsOnly != newValue {
                        newPIN = digitsOnly
                    }
                    unlockError = nil
                }

            Text("\(cleanPIN.count)/\(VaultPINValidation.maxLength) chữ số")
                .font(AppTheme.caption.monospacedDigit())
                .foregroundStyle(cleanPIN.count >= 4 ? AppTheme.statusPositive : .secondary)

            SecureField("Nhập lại mã PIN", text: $confirmPIN)
                .keyboardType(.numberPad)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .focused($focusedField, equals: .confirm)
                .disabled(isCreatingPIN)
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .appInputField(isFocused: focusedField == .confirm, cornerRadius: 14)
                .onChange(of: confirmPIN) { _, newValue in
                    let digitsOnly = VaultPINValidation.digitsOnly(newValue)
                    if digitsOnly != newValue {
                        confirmPIN = digitsOnly
                    }
                    unlockError = nil
                }

            if !cleanConfirm.isEmpty && cleanConfirm != cleanPIN {
                Text("Hai lần nhập mã PIN chưa khớp.")
                    .font(AppTheme.caption)
                    .foregroundStyle(AppTheme.statusCritical)
            }

            Button {
                Task { await createPINAndUnlock() }
            } label: {
                HStack(spacing: 8) {
                    if isCreatingPIN {
                        ProgressView()
                            .tint(.white)
                            .accessibilityHidden(true)
                    }
                    Text(isCreatingPIN ? "Đang tạo…" : "Tạo PIN & mở khóa")
                }
                .font(AppTheme.action)
                .frame(maxWidth: .infinity, minHeight: 50)
            }
            .appProminentCapsuleButton(
                reduceTransparency: reduceTransparency,
                increasedContrast: contrast == .increased
            )
            .disabled(isCreatingPIN || cleanPIN.count < 4 || cleanConfirm != cleanPIN)
        }
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button("Xong") {
                    focusedField = nil
                    AppTheme.dismissKeyboard()
                }
            }
        }
    }

    private func createPINAndUnlock() async {
        guard !isCreatingPIN else { return }
        focusedField = nil
        let targetPIN = cleanPIN
        let targetConfirm = cleanConfirm
        guard targetPIN.count >= 4, targetPIN.count <= 12 else {
            unlockError = VaultError.invalidPINFormat.localizedDescription
            return
        }
        guard targetPIN == targetConfirm else {
            unlockError = "Hai lần nhập mã PIN chưa khớp."
            return
        }
        isCreatingPIN = true
        unlockError = nil
        defer { isCreatingPIN = false }
        do {
            try await vault.setupPINAndUnlockAsync(targetPIN)
            newPIN = ""
            confirmPIN = ""
            unlockError = nil
        } catch {
            unlockError = error.localizedDescription
        }
    }
}

private struct VaultActionStrip: View {
    let items: [VaultItem]
    let isSelectionMode: Bool
    let isExportingPDF: Bool
    let onRequestExportPDF: () -> Void
    let onSendPDFPack: () -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    private var sendTitle: String {
        if isSelectionMode && items.isEmpty {
            return "Chọn mục"
        }
        return "Gửi PDF (\(items.count))"
    }

    var body: some View {
        if dynamicTypeSize.isAccessibilitySize {
            VStack(spacing: 10) {
                sendPackButton

                Button(action: onRequestExportPDF) {
                    HStack(spacing: 8) {
                        if isExportingPDF {
                            ProgressView()
                                .accessibilityHidden(true)
                        } else {
                            Image(systemName: "square.and.arrow.up")
                                .accessibilityHidden(true)
                        }
                        Text(isExportingPDF ? "Đang tạo…" : "Xuất PDF")
                            .font(AppTheme.detailSemibold)
                    }
                    .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .disabled(items.isEmpty || isExportingPDF)
                .accessibilityLabel("Xuất gói PDF gồm \(items.count) mục")
            }
        } else {
            HStack(spacing: 10) {
                sendPackButton

                Button(action: onRequestExportPDF) {
                    Group {
                        if isExportingPDF {
                            ProgressView()
                                .accessibilityHidden(true)
                        } else {
                            Image(systemName: "square.and.arrow.up")
                                .font(.body.weight(.semibold))
                        }
                    }
                    .frame(width: 48, height: 48)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.circle)
                .disabled(items.isEmpty || isExportingPDF)
                .accessibilityLabel(isExportingPDF ? "Đang xuất gói PDF" : "Xuất gói PDF gồm \(items.count) mục")
            }
        }
    }

    private var sendPackButton: some View {
        Button(action: onSendPDFPack) {
            Label(sendTitle, systemImage: "paperplane.fill")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 48)
        }
        .appProminentCapsuleButton(
            reduceTransparency: reduceTransparency,
            increasedContrast: contrast == .increased
        )
        .disabled(items.isEmpty || isExportingPDF)
    }
}

private struct VaultEmptyCard: View {
    let onAdd: () -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast

    var body: some View {
        ContentUnavailableView {
            Label("Chưa có bằng chứng", systemImage: "photo.stack")
        } description: {
            Text("Lưu ảnh hoặc video mã hóa riêng trên máy.")
        } actions: {
            Button(action: onAdd) {
                Label("Thêm bằng chứng", systemImage: "photo.badge.plus")
                    .font(AppTheme.detailSemibold)
                    .frame(minHeight: 44)
            }
            .appProminentCapsuleButton(
                reduceTransparency: reduceTransparency,
                increasedContrast: contrast == .increased
            )
        }
        .padding(.vertical, 32)
        .frame(maxWidth: .infinity)
    }
}

private struct VaultItemCard: View, Equatable {
    let item: VaultItem
    var vault: EvidenceVaultStore
    let isRevealed: Bool
    let isSelecting: Bool
    let isSelected: Bool
    let onToggleSelect: () -> Void
    let onToggleReveal: () -> Void
    let onOpenDetail: () -> Void
    let onEditMetadata: () -> Void
    let onSendToCase: () -> Void
    let onRequestDelete: () -> Void

    @State private var thumbnailImage: UIImage?
    @State private var blurredThumbnailImage: UIImage?
    @State private var loadFailed = false

    nonisolated static func == (lhs: VaultItemCard, rhs: VaultItemCard) -> Bool {
        lhs.item == rhs.item
            && lhs.isRevealed == rhs.isRevealed
            && lhs.isSelecting == rhs.isSelecting
            && lhs.isSelected == rhs.isSelected
            && lhs.vault === rhs.vault
    }

    private var displayTitle: String {
        item.platform.isEmpty ? item.filename : item.platform
    }

    private var primaryAction: () -> Void {
        isSelecting ? onToggleSelect : onOpenDetail
    }

    private var hasPreview: Bool {
        blurredThumbnailImage != nil || thumbnailImage != nil
    }

    private func cardAccessibilityLabel(formattedDate: String) -> String {
        let kindLabel = item.isVideo ? "Video" : "Ảnh"
        if isSelecting {
            return "\(kindLabel) \(displayTitle), \(formattedDate), \(isSelected ? "đang chọn" : "chưa chọn")"
        }
        let visibility = isRevealed ? "đang hiển thị" : "nội dung đang được làm mờ"
        return "\(kindLabel) \(displayTitle), \(formattedDate), \(visibility)"
    }

    private var selectionBadge: some View {
        ZStack {
            Circle()
                .fill(isSelected ? AppTheme.prominentAccentFill : Color.black.opacity(0.48))
                .frame(width: 28, height: 28)
                .overlay {
                    Circle()
                        .strokeBorder(Color.white, lineWidth: 1.75)
                        .allowsHitTesting(false)
                }

            if isSelected {
                Image(systemName: "checkmark")
                    .font(.caption.weight(.bold))
                    .foregroundStyle(.white)
            }
        }
    }

    var body: some View {
        let thumbnailShape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        let previewImage = (isRevealed && !isSelecting ? thumbnailImage : nil) ?? blurredThumbnailImage
        let formattedDate = VaultFormatters.displayDate(item.createdAt)

        ZStack(alignment: .topTrailing) {
            Button(action: primaryAction) {
                VStack(alignment: .leading, spacing: 8) {
                    ZStack {
                        if let previewImage {
                            ProtectedEvidenceImage(
                                image: previewImage,
                                isRevealed: isRevealed && !isSelecting,
                                blurredImage: blurredThumbnailImage,
                                blurRadius: 24,
                                blurredHeight: 164,
                                fillWhenRevealed: true
                            )
                        } else {
                            Rectangle()
                                .fill(AppTheme.pillTrackBackground)
                                .frame(maxWidth: .infinity)
                                .frame(height: 164)
                                .overlay {
                                    Image(systemName: loadFailed ? "exclamationmark.triangle" : (item.isVideo ? "video.fill" : "photo"))
                                        .font(.title3)
                                        .foregroundStyle(.secondary)
                                        .accessibilityHidden(true)
                                }
                        }

                        if isSelecting && hasPreview {
                            Image(systemName: "eye.slash.fill")
                                .font(.body.weight(.semibold))
                                .foregroundStyle(.white)
                                .frame(width: 38, height: 38)
                                .background(Color.black.opacity(0.54), in: Circle())
                                .accessibilityHidden(true)
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .frame(height: 164)
                    .clipped()
                    .overlay(alignment: .topLeading) {
                        if item.isVideo {
                            Image(systemName: "video.fill")
                                .font(.caption2.weight(.semibold))
                                .foregroundStyle(.white)
                                .padding(7)
                                .background(Color.black.opacity(0.55), in: Circle())
                                .padding(8)
                                .accessibilityHidden(true)
                        }
                    }
                    .overlay(alignment: .topTrailing) {
                        if isSelecting {
                            selectionBadge
                                .padding(8)
                                .accessibilityHidden(true)
                        }
                    }
                    .clipShape(thumbnailShape)
                    .overlay {
                        if isSelecting && isSelected {
                            thumbnailShape
                                .strokeBorder(AppTheme.prominentAccentFill, lineWidth: 2.5)
                                .allowsHitTesting(false)
                        }
                    }

                    VStack(alignment: .leading, spacing: 4) {
                        Text(displayTitle)
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.primary)
                            .lineLimit(2)

                        Text(formattedDate)
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                    .padding(.horizontal, 4)
                    .padding(.vertical, 2)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))
            .accessibilityLabel(cardAccessibilityLabel(formattedDate: formattedDate))
            .accessibilityHint(isSelecting ? "Nhấn để bật hoặc tắt chọn" : "Nhấn để xem chi tiết bằng chứng")
            .accessibilityAddTraits(isSelecting && isSelected ? .isSelected : [])

            if !isSelecting && hasPreview {
                Button(action: onToggleReveal) {
                    Image(systemName: isRevealed ? "eye.slash.fill" : "eye.fill")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.white)
                        .frame(width: 34, height: 34)
                        .background(Color.black.opacity(0.55), in: Circle())
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(4)
                .accessibilityLabel(
                    isRevealed
                        ? "Làm mờ lại \(displayTitle)"
                        : "Hiện tạm thời \(displayTitle)"
                )
            }
        }
        .contextMenu {
            Button(action: onOpenDetail) {
                Label("Xem chi tiết", systemImage: "doc.text.magnifyingglass")
            }
            if hasPreview {
                Button(action: onToggleReveal) {
                    Label(
                        isRevealed ? "Làm mờ lại" : "Hiện tạm thời",
                        systemImage: isRevealed ? "eye.slash" : "eye"
                    )
                }
            }
            Button(action: onEditMetadata) {
                Label("Sửa ghi chú", systemImage: "pencil")
            }
            Button(action: onSendToCase) {
                Label("Gửi vào hồ sơ", systemImage: "paperplane")
            }
            Divider()
            Button(role: .destructive, action: onRequestDelete) {
                Label("Xóa khỏi Két", systemImage: "trash")
            }
        }
        .task(id: item.id) {
            loadFailed = false
            let cachedBlur = vault.cachedBlurredThumbnail(for: item.id, maxDimension: 420)
            let cachedClear = (isRevealed && !isSelecting)
                ? vault.cachedThumbnail(for: item.id, maxDimension: 420)
                : nil
            thumbnailImage = cachedClear
            if let cachedBlur {
                blurredThumbnailImage = cachedBlur
                return
            }
            blurredThumbnailImage = nil
            do {
                let blurred = try await vault.blurredThumbnailImageAsync(for: item, maxDimension: 420)
                guard !Task.isCancelled else { return }
                if let blurred {
                    blurredThumbnailImage = blurred
                    if isRevealed && !isSelecting && thumbnailImage == nil {
                        thumbnailImage = vault.cachedThumbnail(for: item.id, maxDimension: 420)
                    }
                } else if !item.isVideo && thumbnailImage == nil {
                    loadFailed = true
                }
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled else { return }
                if thumbnailImage == nil {
                    loadFailed = true
                }
            }
        }
        .task(id: "\(item.id.uuidString)-\(isRevealed)-\(isSelecting)") {
            guard isRevealed, !isSelecting else {
                thumbnailImage = nil
                return
            }
            guard thumbnailImage == nil else { return }
            if let cached = vault.cachedThumbnail(for: item.id, maxDimension: 420) {
                thumbnailImage = cached
                return
            }
            if let loaded = try? await vault.thumbnailImageAsync(for: item, maxDimension: 420),
               !Task.isCancelled,
               isRevealed,
               !isSelecting {
                thumbnailImage = loaded
            }
        }
        .onChange(of: isRevealed) { _, revealed in
            if !revealed {
                thumbnailImage = nil
            }
        }
        .onChange(of: isSelecting) { _, selecting in
            if selecting {
                thumbnailImage = nil
            }
        }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                thumbnailImage = nil
                blurredThumbnailImage = nil
                loadFailed = false
            }
        }
    }
}

private struct AddEvidenceSheet: View {
    var vault: EvidenceVaultStore
    var onSensitiveBlocked: (_ metadataNote: String, _ sha256Hash: String) -> Void = { _, _ in }
    var onTriggerSensitiveRedReport: (_ metadataNote: String, _ sha256Hash: String) -> Void
    var onSaved: () -> Void

    private enum AddField: Hashable {
        case who
        case customPlatform
        case occurredNote
    }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var focusedField: AddField?
    @AccessibilityFocusState(for: .voiceOver) private var blockedTitleFocused: Bool

    @State private var selectedPhotoItem: PhotosPickerItem?
    @State private var pickedImageData: Data?
    @State private var pickedTempVideoURL: URL?
    @State private var pickedPreviewImage: UIImage?
    @State private var pickedBlurredPreviewImage: UIImage?
    @State private var pickedSHA256Hash: String?
    @State private var pickedByteCount = 0
    @State private var pickedExceedsServerLimit = false
    @State private var pickedMimeType = "image/jpeg"
    @State private var pickedFilename = ""
    @State private var isLoadingPhoto = false
    @State private var isSaving = false

    @State private var who = ""
    @State private var platformSelection = VaultPlatformSelection.none
    @State private var customPlatform = ""
    @State private var occurredNote = ""
    @State private var isSensitiveUnder18 = false
    @State private var revealDraftPreview = false

    @State private var blockedSensitiveResult: (sha256: String, note: String, isVideo: Bool)?
    @State private var errorMessage: String?
    @State private var showsHotlineFallback = false
    @State private var confirmsDiscard = false

    private var pickedIsVideo: Bool {
        pickedMimeType.lowercased().hasPrefix("video/")
    }

    private var platform: String {
        switch platformSelection {
        case .none: ""
        case .preset(let name): name
        case .custom: customPlatform
        }
    }

    private var hasStagedMedia: Bool {
        isSensitiveUnder18 ? (pickedSHA256Hash != nil) : (pickedImageData != nil || pickedTempVideoURL != nil)
    }

    private var hasUnsavedDraft: Bool {
        guard blockedSensitiveResult == nil else { return false }
        return hasStagedMedia
            || !who.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || platformSelection != .none
            || !customPlatform.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || !occurredNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        NavigationStack {
            Form {
                if let blocked = blockedSensitiveResult {
                    sensitiveBlockedSection(
                        sha256Hash: blocked.sha256,
                        metadataNote: blocked.note,
                        isVideo: blocked.isVideo
                    )
                } else {
                    photoSection
                    metadataSection
                }
            }
            .scrollContentBackground(.hidden)
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .scrollDismissesKeyboard(.interactively)
            .navigationTitle("Thêm bằng chứng")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        if hasUnsavedDraft {
                            confirmsDiscard = true
                        } else {
                            wipeTemporaryMedia()
                            dismiss()
                        }
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                    .disabled(isSaving)
                }
                if blockedSensitiveResult == nil {
                    ToolbarItem(placement: .confirmationAction) {
                        Button {
                            Task { await submit() }
                        } label: {
                            if isSaving {
                                ProgressView()
                                    .accessibilityHidden(true)
                            } else {
                                Text(isSensitiveUnder18 ? "Tiếp tục" : "Lưu")
                            }
                        }
                        .tint(isSensitiveUnder18 ? AppTheme.laneRed : AppTheme.accentText)
                        .disabled(!hasStagedMedia || isLoadingPhoto || isSaving)
                        .accessibilityLabel(
                            isSensitiveUnder18 ? "Tiếp tục đến hỗ trợ khẩn cấp" : "Lưu vào Két"
                        )
                    }
                }
            }
            .tint(AppTheme.accentText)
        }
        .interactiveDismissDisabled(isSaving || isLoadingPhoto || hasUnsavedDraft)
        .confirmationDialog(
            "Bỏ bằng chứng chưa lưu?",
            isPresented: $confirmsDiscard,
            titleVisibility: .visible
        ) {
            Button("Bỏ bằng chứng", role: .destructive) {
                wipeTemporaryMedia()
                dismiss()
            }
            Button("Tiếp tục chỉnh sửa", role: .cancel) {}
        } message: {
            Text("Ảnh, video hoặc ghi chú bạn vừa nhập sẽ không được lưu vào Két.")
        }
        .task(id: selectedPhotoItem) {
            await loadPickedPhoto(selectedPhotoItem)
        }
        .onChange(of: isSensitiveUnder18) { _, newValue in
            if newValue {
                wipeRawBytesKeepingMetadata()
            } else if pickedImageData == nil, pickedTempVideoURL == nil, pickedSHA256Hash != nil {
                clearPhotoDraft()
                selectedPhotoItem = nil
                errorMessage = "Tệp cũ không còn dữ liệu gốc. Hãy chọn lại nếu muốn lưu vào Két."
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .background {
                if isSaving {
                    pickedImageData = nil
                    pickedPreviewImage = nil
                    pickedBlurredPreviewImage = nil
                    revealDraftPreview = false
                } else {
                    wipeTemporaryMedia()
                }
            } else if phase != .active {
                revealDraftPreview = false
                focusedField = nil
            }
        }
        .onDisappear {
            wipeTemporaryMedia()
        }
        .hotlineFallbackAlert(isPresented: $showsHotlineFallback)
        .presentationDragIndicator(.visible)
    }

    private var photoSection: some View {
        let pickerTitle = hasStagedMedia ? "Đổi tệp" : "Chọn ảnh hoặc video"
        return Section {
            Toggle(isOn: $isSensitiveUnder18) {
                Text("Ảnh/video nhạy cảm dưới 18 tuổi")
                    .fixedSize(horizontal: false, vertical: true)
            }
            .tint(AppTheme.laneRed)
            .disabled(isSaving || isLoadingPhoto)

            if isSensitiveUnder18 {
                Text("Không lưu tệp gốc, chỉ giữ ghi chú và mã SHA-256.")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
            }

            PhotosPicker(
                selection: $selectedPhotoItem,
                matching: .any(of: [.images, .videos]),
                photoLibrary: .shared()
            ) {
                Label(pickerTitle, systemImage: "photo.on.rectangle.angled")
            }
            .disabled(isLoadingPhoto || isSaving)

            if isLoadingPhoto {
                ProgressView("Đang kiểm tra tệp…")
            } else if !isSensitiveUnder18, let pickedPreviewImage {
                photoPreview(pickedPreviewImage)
            }

            if let sha = pickedSHA256Hash {
                VStack(alignment: .leading, spacing: 4) {
                    let kindLabel = pickedMimeType.lowercased().hasPrefix("video/") ? "Video" : "Ảnh"
                    Text("\(kindLabel) · \(CaseEvidenceSupport.formattedByteCount(pickedByteCount))")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                    Text("SHA-256: \(CaseEvidenceSupport.shortSHA256(sha))")
                        .font(AppTheme.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .contextMenu {
                            Button {
                                PrivateClipboard.copy(sha)
                            } label: {
                                Label("Sao chép mã SHA-256", systemImage: "doc.on.doc")
                            }
                        }
                        .accessibilityLabel("Mã SHA-256: \(sha)")
                }
            }

            if pickedExceedsServerLimit && !isSensitiveUnder18 {
                NoticeBanner(
                    symbol: "info.circle.fill",
                    tint: AppTheme.statusWarning,
                    text: "Trên 5 MB. Khi gửi vào hồ sơ chỉ gửi ghi chú và mã xác thực.",
                    embeddedInForm: true
                )
            }

            if let errorMessage {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusCritical,
                    text: errorMessage,
                    embeddedInForm: true
                )
            }
        }
    }

    private func photoPreview(_ image: UIImage) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            ZStack {
                ProtectedEvidenceImage(
                    image: image,
                    isRevealed: revealDraftPreview,
                    blurredImage: pickedBlurredPreviewImage,
                    blurRadius: 24,
                    blurredHeight: 160,
                    maxRevealedHeight: 160,
                    cornerRadius: 12
                )

                if !revealDraftPreview {
                    Image(systemName: "eye.slash.fill")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(.white)
                        .frame(width: 40, height: 40)
                        .background(Color.black.opacity(0.58), in: Circle())
                        .overlay {
                            Circle()
                                .strokeBorder(Color.white.opacity(0.22), lineWidth: 1)
                                .allowsHitTesting(false)
                        }
                        .accessibilityHidden(true)
                }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(
                pickedIsVideo
                    ? (revealDraftPreview ? "Video đã chọn" : "Video đã chọn, đang làm mờ")
                    : (revealDraftPreview ? "Ảnh đã chọn" : "Ảnh đã chọn, đang làm mờ")
            )

            Button {
                revealDraftPreview.toggle()
            } label: {
                Label(
                    revealDraftPreview ? "Làm mờ lại" : "Hiện tạm thời",
                    systemImage: revealDraftPreview ? "eye.slash" : "eye"
                )
                .font(AppTheme.detailMedium)
                .frame(minHeight: 44)
            }
            .buttonStyle(.borderless)
        }
    }

    private var metadataSection: some View {
        Section {
            DisclosureGroup("Ghi chú (tùy chọn)") {
                TextField("Người liên quan", text: $who)
                    .focused($focusedField, equals: .who)
                    .disabled(isSaving)
                    .onChange(of: who) { _, newValue in
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(
                            newValue,
                            maxCount: EvidenceVaultStore.maxWhoScalars
                        )
                        if capped != newValue {
                            who = capped
                        }
                    }

                Picker("Nền tảng", selection: $platformSelection) {
                    Text("Chưa chọn").tag(VaultPlatformSelection.none)
                    ForEach(vaultCommonPlatforms, id: \.self) { option in
                        Text(option).tag(VaultPlatformSelection.preset(option))
                    }
                    Text("Khác").tag(VaultPlatformSelection.custom)
                }
                .pickerStyle(.menu)
                .disabled(isSaving)

                if platformSelection == .custom {
                    TextField("Nền tảng khác", text: $customPlatform)
                        .focused($focusedField, equals: .customPlatform)
                        .disabled(isSaving)
                        .onChange(of: customPlatform) { _, newValue in
                            let capped = EvidenceVaultStore.cappedUnicodeScalars(
                                newValue,
                                maxCount: EvidenceVaultStore.maxPlatformScalars
                            )
                            if capped != newValue {
                                customPlatform = capped
                            }
                        }
                }

                TextField("Diễn biến & thời điểm", text: $occurredNote, axis: .vertical)
                    .lineLimit(2...5)
                    .focused($focusedField, equals: .occurredNote)
                    .disabled(isSaving)
                    .onChange(of: occurredNote) { _, newValue in
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(
                            newValue,
                            maxCount: EvidenceVaultStore.maxOccurredNoteScalars
                        )
                        if capped != newValue {
                            occurredNote = capped
                        }
                    }

                let remaining = EvidenceVaultStore.maxOccurredNoteScalars - occurredNote.unicodeScalars.count
                if remaining <= 50 {
                    Text("Còn \(max(0, remaining)) ký tự")
                        .font(AppTheme.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder
    private func sensitiveBlockedSection(sha256Hash: String, metadataNote: String, isVideo: Bool) -> some View {
        Section {
            Text(isVideo ? "Video không được lưu vào Két" : "Ảnh không được lưu vào Két")
                .font(AppTheme.action)
                .accessibilityAddTraits(.isHeader)
                .accessibilityFocused($blockedTitleFocused)
                .onAppear { blockedTitleFocused = true }

            Text(
                isVideo
                    ? "Đừng chuyển tiếp video này. Mã đối chiếu sẽ đi cùng báo cáo."
                    : "Đừng chuyển tiếp ảnh này. Mã đối chiếu sẽ đi cùng báo cáo."
            )
            .foregroundStyle(.secondary)

            Text(CaseEvidenceSupport.shortSHA256(sha256Hash))
                .font(AppTheme.caption.monospacedDigit())
                .contextMenu {
                    Button {
                        PrivateClipboard.copy(sha256Hash)
                    } label: {
                        Label("Sao chép mã SHA-256", systemImage: "doc.on.doc")
                    }
                }
                .accessibilityLabel("Mã đối chiếu SHA-256: \(sha256Hash)")
        }

        Section {
            Button {
                if let url = URL(string: "tel://111") {
                    openURL(url) { accepted in
                        if !accepted {
                            showsHotlineFallback = true
                        }
                    }
                } else {
                    showsHotlineFallback = true
                }
            } label: {
                Label("Gọi 111", systemImage: "phone.fill")
            }
            .tint(AppTheme.laneRed)
            .accessibilityLabel("Gọi Tổng đài 111 miễn phí 24/7")

            Button {
                onTriggerSensitiveRedReport(metadataNote, sha256Hash)
            } label: {
                Label("Báo khẩn cấp", systemImage: "exclamationmark.shield.fill")
            }
        }
    }

    private func loadPickedPhoto(_ item: PhotosPickerItem?) async {
        guard let item, !Task.isCancelled, scenePhase != .background else { return }
        clearPhotoDraft()
        isLoadingPhoto = true
        errorMessage = nil
        defer {
            if selectedPhotoItem == item {
                isLoadingPhoto = false
            }
        }

        let isMovieOnly = item.supportedContentTypes.contains(where: {
            $0.conforms(to: .movie) || $0.conforms(to: .video)
        }) && !item.supportedContentTypes.contains(where: { $0.conforms(to: .image) })

        do {
            if isMovieOnly {
                if isSensitiveUnder18 {
                    guard let digest = try await item.loadTransferable(type: PickedMovieDigestTransfer.self),
                          digest.byteCount > 0 else {
                        guard !Task.isCancelled, scenePhase != .background else { return }
                        if selectedPhotoItem == item {
                            selectedPhotoItem = nil
                        }
                        errorMessage = "Không thể đọc tệp video đã chọn."
                        return
                    }
                    guard !Task.isCancelled, selectedPhotoItem == item, scenePhase != .background else { return }
                    guard isSensitiveUnder18 else {
                        clearPhotoDraft()
                        selectedPhotoItem = nil
                        return
                    }
                    let mime = CaseEvidenceSupport.videoMimeType(forExtension: digest.pathExtension)
                    let ext = digest.pathExtension.isEmpty ? "mp4" : digest.pathExtension
                    pickedImageData = nil
                    pickedPreviewImage = nil
                    pickedBlurredPreviewImage = nil
                    pickedSHA256Hash = digest.sha256Hex
                    pickedByteCount = digest.byteCount
                    pickedMimeType = mime
                    pickedFilename = "bang-chung.\(ext)"
                    pickedExceedsServerLimit = false
                    return
                }

                guard let transferred = try await item.loadTransferable(type: PickedMovieTransfer.self) else {
                    guard !Task.isCancelled, scenePhase != .background else { return }
                    if selectedPhotoItem == item {
                        selectedPhotoItem = nil
                    }
                    errorMessage = "Không thể đọc tệp video đã chọn."
                    return
                }
                let tempURL = transferred.fileURL
                let sha256Hex = transferred.sha256Hex
                let byteCount = transferred.byteCount

                guard !Task.isCancelled, selectedPhotoItem == item, scenePhase != .background else { return }
                guard byteCount > 0 else {
                    if selectedPhotoItem == item {
                        selectedPhotoItem = nil
                    }
                    errorMessage = "Không thể đọc tệp video đã chọn."
                    return
                }

                let mime = CaseEvidenceSupport.videoMimeType(forExtension: tempURL.pathExtension)
                let ext = tempURL.pathExtension.isEmpty ? "mp4" : tempURL.pathExtension
                let filename = "bang-chung.\(ext)"

                if isSensitiveUnder18 {
                    pickedImageData = nil
                    pickedPreviewImage = nil
                    pickedBlurredPreviewImage = nil
                    pickedSHA256Hash = sha256Hex
                    pickedByteCount = byteCount
                    pickedMimeType = mime
                    pickedFilename = filename
                    pickedExceedsServerLimit = false
                    return
                }

                guard byteCount <= VaultImageSupport.maxLocalVaultBytes else {
                    throw VaultImageSupport.ValidationError.fileTooLarge
                }

                let preview = await EvidenceVaultStore.videoThumbnail(
                    fromFileAt: tempURL,
                    maxDimension: EvidenceVaultStore.persistedVideoPosterDimension
                )
                guard !Task.isCancelled, selectedPhotoItem == item, scenePhase != .background else { return }
                if isSensitiveUnder18 {
                    pickedImageData = nil
                    pickedPreviewImage = nil
                    pickedBlurredPreviewImage = nil
                    pickedSHA256Hash = sha256Hex
                    pickedByteCount = byteCount
                    pickedMimeType = mime
                    pickedFilename = filename
                    pickedExceedsServerLimit = false
                    return
                }
                let blurredPreview: UIImage? = if let preview {
                    await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                        EvidenceVaultStore.makeBlurredImage(from: preview)
                    }
                } else {
                    nil
                }
                guard !Task.isCancelled, selectedPhotoItem == item, scenePhase != .background else { return }

                if isSensitiveUnder18 {
                    pickedImageData = nil
                    pickedPreviewImage = nil
                    pickedBlurredPreviewImage = nil
                } else {
                    pickedImageData = nil
                    pickedTempVideoURL = transferred.takeFileOwnership()
                    pickedPreviewImage = preview
                    pickedBlurredPreviewImage = blurredPreview
                }
                pickedSHA256Hash = sha256Hex
                pickedByteCount = byteCount
                pickedMimeType = mime
                pickedFilename = filename
                pickedExceedsServerLimit = byteCount > VaultImageSupport.maxServerUploadBytes
                return
            }

            guard let transferred = try await item.loadTransferable(type: PickedImageFileTransfer.self),
                  transferred.byteCount > 0 else {
                guard !Task.isCancelled, scenePhase != .background else { return }
                if selectedPhotoItem == item {
                    selectedPhotoItem = nil
                }
                errorMessage = "Không thể đọc tệp ảnh đã chọn."
                return
            }
            guard !Task.isCancelled, scenePhase != .background else { return }

            let suggestedMime = item.supportedContentTypes.first?.preferredMIMEType
            let sensitiveNow = isSensitiveUnder18
            let prepared = try await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                try VaultImageSupport.preparePickedPhoto(
                    fromFileAt: transferred.fileURL,
                    sha256Hex: transferred.sha256Hex,
                    byteCount: transferred.byteCount,
                    suggestedMimeType: suggestedMime,
                    generatePreview: !sensitiveNow,
                    enforceLocalLimit: !sensitiveNow
                )
            }

            guard !Task.isCancelled, selectedPhotoItem == item, scenePhase != .background else { return }
            if sensitiveNow && !isSensitiveUnder18 {
                clearPhotoDraft()
                selectedPhotoItem = nil
                return
            }
            pickedSHA256Hash = prepared.sha256Hex
            pickedByteCount = prepared.byteCount
            pickedMimeType = prepared.mimeType
            pickedFilename = prepared.filename
            pickedExceedsServerLimit = prepared.exceedsServerLimit
            if isSensitiveUnder18 {
                pickedImageData = nil
                pickedPreviewImage = nil
                pickedBlurredPreviewImage = nil
            } else if prepared.usesOriginalFile {
                pickedImageData = nil
                pickedTempVideoURL = transferred.takeFileOwnership()
                pickedPreviewImage = prepared.previewImage
                pickedBlurredPreviewImage = prepared.blurredPreviewImage
            } else {
                pickedImageData = prepared.data
                pickedPreviewImage = prepared.previewImage
                pickedBlurredPreviewImage = prepared.blurredPreviewImage
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, scenePhase != .background else { return }
            if selectedPhotoItem == item {
                selectedPhotoItem = nil
            }
            if error is VaultImageSupport.ValidationError || error is VaultError {
                errorMessage = error.localizedDescription
            } else {
                errorMessage = "Không thể đọc tệp từ thư viện. Nếu tệp lưu trên iCloud, hãy kiểm tra mạng rồi thử lại."
            }
        }
    }

    private func submit() async {
        guard !isSaving, !isLoadingPhoto else { return }
        focusedField = nil
        isSaving = true
        errorMessage = nil
        defer { isSaving = false }

        do {
            let result: AddEvidenceResult
            if let tempVideoURL = pickedTempVideoURL {
                result = try await vault.addEvidenceFromFileAsync(
                    fileURL: tempVideoURL,
                    filename: pickedFilename,
                    mimeType: pickedMimeType,
                    who: who,
                    platform: platform,
                    occurredNote: occurredNote,
                    isSensitiveUnder18: isSensitiveUnder18,
                    precomputedSHA256: pickedSHA256Hash,
                    precomputedThumbnail: pickedIsVideo ? pickedPreviewImage : nil
                )
            } else if let data = pickedImageData {
                result = try await vault.addEvidenceAsync(
                    imageData: data,
                    filename: pickedFilename,
                    mimeType: pickedMimeType,
                    who: who,
                    platform: platform,
                    occurredNote: occurredNote,
                    isSensitiveUnder18: isSensitiveUnder18,
                    precomputedSHA256: pickedSHA256Hash,
                    precomputedThumbnail: pickedIsVideo ? pickedPreviewImage : nil
                )
            } else if isSensitiveUnder18, let sha = pickedSHA256Hash {
                result = try vault.recordSensitiveUnder18Metadata(
                    sha256Hash: sha,
                    who: who,
                    platform: platform,
                    occurredNote: occurredNote
                )
            } else {
                return
            }

            let wasVideo = pickedIsVideo
            wipeTemporaryMedia()
            switch result {
            case .saved:
                onSaved()
                dismiss()
            case .blockedSensitiveUnder18(let sha256Hash, let metadataNote):
                onSensitiveBlocked(metadataNote, sha256Hash)
                blockedSensitiveResult = (sha256: sha256Hash, note: metadataNote, isVideo: wasVideo)
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func wipeTemporaryMedia() {
        selectedPhotoItem = nil
        isLoadingPhoto = false
        clearPhotoDraft()
    }

    private func wipeRawBytesKeepingMetadata() {
        pickedImageData = nil
        pickedPreviewImage = nil
        pickedBlurredPreviewImage = nil
        revealDraftPreview = false
        if let tempURL = pickedTempVideoURL {
            pickedTempVideoURL = nil
            removeTemporaryExportedPDF(tempURL)
        }
    }

    private func clearPhotoDraft() {
        wipeRawBytesKeepingMetadata()
        pickedSHA256Hash = nil
        pickedByteCount = 0
        pickedExceedsServerLimit = false
    }
}

private struct VaultItemDetailSheet: View {
    let item: VaultItem
    var vault: EvidenceVaultStore
    var isTabVisible: Bool = true
    let isRevealed: Bool
    let onToggleReveal: () -> Void
    let onEditMetadata: (VaultItem) -> Void
    let onSendToCase: (VaultItem) -> Void
    let onRequestDelete: (VaultItem) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.scenePhase) private var scenePhase

    @State private var fullImage: UIImage?
    @State private var blurredPreviewImage: UIImage?
    @State private var loadFailed = false
    @State private var copiedHash = false
    @State private var copyFeedbackPulse = 0
    @State private var copyResetTask: Task<Void, Never>?
    @State private var videoPlayer: AVPlayer?
    @State private var isVideoMuted = true
    @State private var tempVideoURL: URL?
    @State private var isPreparingVideo = false
    @State private var videoPrepTask: Task<Void, Never>?
    @State private var videoPrepGeneration = 0
    @State private var isDismissed = false
    @State private var videoError: String?
    @State private var statusToast: StatusToast?
    @State private var confirmsPDFExport = false
    @State private var isExportingPDF = false
    @State private var exportPDFError: String?
    @State private var exportedPDFFile: ExportedVaultPDFFile?
    @State private var presentedExportedPDFURL: URL?
    @State private var exportPDFTask: Task<Void, Never>?

    private var currentItem: VaultItem {
        vault.item(withID: item.id) ?? item
    }

    private var canToggleReveal: Bool {
        currentItem.isVideo || fullImage != nil
    }

    var body: some View {
        let activeItem = currentItem

        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    let isPlayingVideo = activeItem.isVideo && isRevealed && videoPlayer != nil
                    let hasDisplayedMedia = isPlayingVideo || fullImage != nil || blurredPreviewImage != nil
                    let mediaOverlayBackdrop = reduceTransparency ? Color.black : Color.black.opacity(0.62)

                    VStack(alignment: .leading, spacing: 10) {
                        ZStack(alignment: .topTrailing) {
                            ZStack {
                                if isPlayingVideo, let videoPlayer {
                                    VideoPlayer(player: videoPlayer)
                                        .frame(height: 260)
                                        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                                } else if let displayImage = (isRevealed ? fullImage : nil) ?? blurredPreviewImage {
                                    ProtectedEvidenceImage(
                                        image: displayImage,
                                        isRevealed: isRevealed && fullImage != nil,
                                        blurredImage: blurredPreviewImage,
                                        blurRadius: 26,
                                        blurredHeight: 240,
                                        maxRevealedHeight: 340,
                                        cornerRadius: 16
                                    )
                                    .accessibilityHidden(true)
                                } else if activeItem.isVideo {
                                    RoundedRectangle(cornerRadius: 16, style: .continuous)
                                        .fill(AppTheme.pillTrackBackground)
                                        .frame(height: 220)
                                        .overlay {
                                            VStack(spacing: 8) {
                                                Image(systemName: loadFailed ? "exclamationmark.triangle" : "video.fill")
                                                    .font(.title2)
                                                    .foregroundStyle(.secondary)
                                                    .accessibilityHidden(true)
                                                Text(loadFailed ? "Không thể giải mã video bằng chứng này" : VaultFormatters.friendlyMediaTypeLabel(for: activeItem.mimeType))
                                                    .font(AppTheme.detail)
                                                    .foregroundStyle(.secondary)
                                                    .multilineTextAlignment(.center)
                                                    .padding(.horizontal, 16)
                                            }
                                        }
                                } else if loadFailed {
                                    RoundedRectangle(cornerRadius: 16, style: .continuous)
                                        .fill(AppTheme.pillTrackBackground)
                                        .frame(height: 220)
                                        .overlay {
                                            VStack(spacing: 8) {
                                                Image(systemName: "exclamationmark.triangle")
                                                    .font(.title2)
                                                    .foregroundStyle(.secondary)
                                                    .accessibilityHidden(true)
                                                Text("Không thể giải mã hoặc hiển thị ảnh bằng chứng này")
                                                    .font(AppTheme.detail)
                                                    .foregroundStyle(.secondary)
                                                    .multilineTextAlignment(.center)
                                                    .padding(.horizontal, 16)
                                            }
                                        }
                                } else {
                                    RoundedRectangle(cornerRadius: 16, style: .continuous)
                                        .fill(AppTheme.pillTrackBackground)
                                        .frame(height: 220)
                                        .overlay {
                                            ProgressView("Đang tải bằng chứng…")
                                        }
                                }

                                if activeItem.isVideo && isRevealed && videoPlayer == nil {
                                    Button {
                                        guard !isPreparingVideo, !isDismissed else { return }
                                        videoPrepTask?.cancel()
                                        videoPrepTask = Task { await startVideoPlayback(for: activeItem) }
                                    } label: {
                                        HStack(spacing: 8) {
                                            if isPreparingVideo {
                                                ProgressView()
                                                    .tint(.white)
                                                    .accessibilityHidden(true)
                                            } else {
                                                Image(systemName: "play.fill")
                                                    .accessibilityHidden(true)
                                            }
                                            Text(isPreparingVideo ? "Đang giải mã…" : "Phát video")
                                                .font(AppTheme.detailSemibold)
                                        }
                                        .foregroundStyle(.white)
                                        .padding(.horizontal, 16)
                                        .frame(minHeight: AppLayout.minTouchTarget)
                                        .background(mediaOverlayBackdrop, in: Capsule())
                                        .contentShape(Capsule())
                                    }
                                    .buttonStyle(.plain)
                                    .disabled(isPreparingVideo)
                                    .accessibilityLabel("Phát video bằng chứng")
                                }
                            }
                            .accessibilityElement(children: (hasDisplayedMedia && !(activeItem.isVideo && isRevealed)) ? .ignore : .contain)
                            .accessibilityLabel(
                                hasDisplayedMedia
                                    ? (isRevealed
                                        ? (activeItem.isVideo ? "Video bằng chứng chi tiết, đang hiển thị" : "Ảnh bằng chứng chi tiết, đang hiển thị")
                                        : (activeItem.isVideo ? "Video bằng chứng chi tiết, đang được làm mờ" : "Ảnh bằng chứng chi tiết, đang được làm mờ để bảo vệ bạn"))
                                    : ""
                            )

                            if canToggleReveal && !isPlayingVideo {
                                Button(action: onToggleReveal) {
                                    Image(systemName: isRevealed ? "eye.slash.fill" : "eye.fill")
                                        .font(.callout.weight(.semibold))
                                        .foregroundStyle(.white)
                                        .frame(width: AppLayout.minTouchTarget, height: AppLayout.minTouchTarget)
                                        .background(mediaOverlayBackdrop, in: Circle())
                                }
                                .buttonStyle(.plain)
                                .padding(10)
                                .accessibilityLabel(isRevealed ? "Làm mờ lại" : "Hiện tạm thời")
                            }
                        }
                        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))

                        if isPlayingVideo, let videoPlayer {
                            let controlLayout = dynamicTypeSize.isAccessibilitySize
                                ? AnyLayout(VStackLayout(spacing: 8))
                                : AnyLayout(HStackLayout(spacing: 10))
                            controlLayout {
                                Button {
                                    isVideoMuted.toggle()
                                    videoPlayer.isMuted = isVideoMuted
                                } label: {
                                    Label(
                                        isVideoMuted ? "Bật âm thanh" : "Tắt âm thanh",
                                        systemImage: isVideoMuted ? "speaker.slash.fill" : "speaker.wave.2.fill"
                                    )
                                    .font(AppTheme.detailSemibold)
                                    .frame(maxWidth: .infinity, minHeight: AppLayout.minTouchTarget)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)

                                Button(action: onToggleReveal) {
                                    Label("Làm mờ lại", systemImage: "eye.slash.fill")
                                        .font(AppTheme.detailSemibold)
                                        .frame(maxWidth: .infinity, minHeight: AppLayout.minTouchTarget)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                            }
                        }
                    }

                    if let videoError {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusWarning,
                            text: videoError
                        )
                    }

                    if let exportPDFError {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: exportPDFError,
                            onDismiss: {
                                self.exportPDFError = nil
                            }
                        )
                    }

                    VStack(alignment: .leading, spacing: 12) {
                        detailRow("Lưu lúc", VaultFormatters.displayDate(activeItem.createdAt))
                        detailRow("Định dạng", VaultFormatters.friendlyMediaTypeLabel(for: activeItem.mimeType))
                        detailRow("Tệp", activeItem.filename)
                        if !activeItem.who.isEmpty { detailRow("Liên quan", activeItem.who) }
                        if !activeItem.platform.isEmpty { detailRow("Nền tảng", activeItem.platform) }
                        if !activeItem.occurredNote.isEmpty {
                            Divider()
                            VStack(alignment: .leading, spacing: 4) {
                                Text("Ghi chú")
                                    .font(AppTheme.captionSemibold)
                                    .foregroundStyle(.secondary)
                                Text(activeItem.occurredNote)
                                    .font(AppTheme.body)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }

                        Divider()

                        HStack(alignment: .center, spacing: 8) {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("SHA-256")
                                    .font(AppTheme.captionSemibold)
                                    .foregroundStyle(.secondary)
                                Text(CaseEvidenceSupport.shortSHA256(activeItem.sha256Hash))
                                    .font(AppTheme.caption.monospacedDigit())
                                    .foregroundStyle(.primary)
                                    .accessibilityLabel("Mã SHA-256: \(activeItem.sha256Hash)")
                            }
                            Spacer(minLength: 4)
                            Button {
                                PrivateClipboard.copy(activeItem.sha256Hash)
                                copiedHash = true
                                copyFeedbackPulse += 1
                                statusToast = StatusToast(message: "Đã sao chép SHA-256")
                                copyResetTask?.cancel()
                                copyResetTask = Task {
                                    try? await Task.sleep(for: .seconds(2))
                                    guard !Task.isCancelled else { return }
                                    copiedHash = false
                                    copyResetTask = nil
                                }
                            } label: {
                                Image(systemName: copiedHash ? "checkmark" : "doc.on.doc")
                                    .font(.callout.weight(.semibold))
                                    .foregroundStyle(copiedHash ? AppTheme.statusPositive : AppTheme.accentText)
                                    .frame(width: 44, height: 44, alignment: .trailing)
                                    .contentShape(Rectangle())
                                    .contentTransition(reduceMotion ? .identity : .opacity)
                                    .animation(reduceMotion ? nil : AppTheme.feedbackAnimation, value: copiedHash)
                            }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(copiedHash ? "Đã sao chép mã SHA-256" : "Sao chép mã SHA-256")
                        }
                    }
                    .padding(.top, 4)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 20)
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .safeAreaInset(edge: .bottom) {
                Group {
                    if dynamicTypeSize.isAccessibilitySize {
                        VStack(spacing: 10) {
                            Button {
                                onSendToCase(activeItem)
                            } label: {
                                Label("Gửi vào hồ sơ", systemImage: "paperplane.fill")
                                    .font(AppTheme.action)
                                    .frame(maxWidth: .infinity, minHeight: 50)
                            }
                            .appProminentCapsuleButton(
                                reduceTransparency: reduceTransparency,
                                increasedContrast: contrast == .increased
                            )
                            .disabled(isExportingPDF)

                            Button {
                                confirmsPDFExport = true
                            } label: {
                                HStack(spacing: 8) {
                                    if isExportingPDF {
                                        ProgressView()
                                            .accessibilityHidden(true)
                                    } else {
                                        Image(systemName: "square.and.arrow.up")
                                            .accessibilityHidden(true)
                                    }
                                    Text(isExportingPDF ? "Đang tạo PDF…" : "Xuất PDF")
                                        .font(AppTheme.detailSemibold)
                                }
                                .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                .appButtonContentPadding()
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .disabled(isExportingPDF)
                            .accessibilityLabel("Xuất PDF mục này")

                            Button(role: .destructive) {
                                onRequestDelete(activeItem)
                            } label: {
                                Label("Xóa", systemImage: "trash")
                                    .font(AppTheme.detailSemibold)
                                    .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                    .appButtonContentPadding()
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .disabled(isExportingPDF)
                            .accessibilityLabel("Xóa khỏi Két")
                        }
                    } else {
                        HStack(spacing: 10) {
                            Button {
                                confirmsPDFExport = true
                            } label: {
                                Group {
                                    if isExportingPDF {
                                        ProgressView()
                                            .accessibilityHidden(true)
                                    } else {
                                        Image(systemName: "square.and.arrow.up")
                                            .font(.body.weight(.semibold))
                                    }
                                }
                                .frame(width: 50, height: 50)
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.circle)
                            .disabled(isExportingPDF)
                            .accessibilityLabel(isExportingPDF ? "Đang xuất PDF" : "Xuất PDF mục này")

                            Button {
                                onSendToCase(activeItem)
                            } label: {
                                Label("Gửi vào hồ sơ", systemImage: "paperplane.fill")
                                    .font(AppTheme.action)
                                    .frame(maxWidth: .infinity, minHeight: 50)
                            }
                            .appProminentCapsuleButton(
                                reduceTransparency: reduceTransparency,
                                increasedContrast: contrast == .increased
                            )
                            .disabled(isExportingPDF)

                            Button(role: .destructive) {
                                onRequestDelete(activeItem)
                            } label: {
                                Image(systemName: "trash")
                                    .font(.body.weight(.semibold))
                                    .frame(width: 50, height: 50)
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.circle)
                            .disabled(isExportingPDF)
                            .accessibilityLabel("Xóa khỏi Két")
                        }
                    }
                }
                .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, 12)
                .padding(.bottom, 14)
                .background(.bar)
                .overlay(alignment: .top) { Divider() }
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .statusToast($statusToast)
            .navigationTitle("Chi tiết")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        onEditMetadata(activeItem)
                    } label: {
                        Label("Sửa ghi chú", systemImage: "pencil")
                    }
                }
            }
        }
        .presentationDragIndicator(.visible)
        .sensoryFeedback(.success, trigger: copyFeedbackPulse)
        .confirmationDialog(
            "Xuất tệp PDF không mã hóa?",
            isPresented: $confirmsPDFExport,
            titleVisibility: .visible
        ) {
            Button("Tiếp tục xuất PDF") {
                startExportPDF(for: activeItem)
            }
            Button("Hủy", role: .cancel) {}
        } message: {
            Text("Tệp PDF xuất ra không còn được mã hóa bằng Két và có thể xem được khi chia sẻ sang ứng dụng khác.")
        }
        .sheet(item: $exportedPDFFile, onDismiss: {
            if let dismissedURL = presentedExportedPDFURL,
               exportedPDFFile?.url != dismissedURL {
                presentedExportedPDFURL = nil
                removeTemporaryExportedPDF(dismissedURL)
            }
        }) { exported in
            VaultActivityShareSheet(fileURL: exported.url)
        }
        .task(id: item.id) {
            loadFailed = false
            let previewDimension = item.isVideo ? EvidenceVaultStore.persistedVideoPosterDimension : 1200
            let cachedBlur = vault.cachedBlurredThumbnail(for: item.id, maxDimension: 420)
            let cachedClear = isRevealed ? vault.cachedThumbnail(for: item.id, maxDimension: previewDimension) : nil
            fullImage = cachedClear
            if let cachedBlur {
                blurredPreviewImage = cachedBlur
                return
            }
            blurredPreviewImage = nil
            if isRevealed && cachedClear == nil {
                return
            }
            do {
                let blurred = try await vault.blurredThumbnailImageAsync(for: item, maxDimension: 420)
                guard !Task.isCancelled else { return }
                if let blurred {
                    blurredPreviewImage = blurred
                } else if !item.isVideo && fullImage == nil {
                    loadFailed = true
                }
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled else { return }
                if fullImage == nil {
                    loadFailed = true
                }
            }
        }
        .task(id: "\(item.id.uuidString)-\(isRevealed)") {
            guard isRevealed, fullImage == nil else { return }
            let previewDimension = item.isVideo ? EvidenceVaultStore.persistedVideoPosterDimension : 1200
            if let cached = vault.cachedThumbnail(for: item.id, maxDimension: previewDimension) {
                fullImage = cached
                return
            }
            do {
                let preview = try await vault.thumbnailImageAsync(for: item, maxDimension: previewDimension)
                guard !Task.isCancelled else { return }
                if let preview {
                    fullImage = preview
                    if blurredPreviewImage == nil {
                        blurredPreviewImage = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                            EvidenceVaultStore.makeBlurredImage(from: preview)
                        }
                    }
                } else if !item.isVideo && blurredPreviewImage == nil {
                    loadFailed = true
                }
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled else { return }
                if blurredPreviewImage == nil {
                    loadFailed = true
                }
            }
        }
        .onChange(of: isRevealed) { _, revealed in
            if !revealed {
                stopAndCleanVideo()
                fullImage = nil
            }
        }
        .onChange(of: isTabVisible) { _, visible in
            if !visible {
                stopAndCleanVideo()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active {
                stopAndCleanVideo()
            }
        }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                stopAndCleanVideo()
                fullImage = nil
                blurredPreviewImage = nil
                exportPDFTask?.cancel()
                exportPDFTask = nil
                isExportingPDF = false
                if let activeURL = presentedExportedPDFURL {
                    presentedExportedPDFURL = nil
                    removeTemporaryExportedPDF(activeURL)
                }
                exportedPDFFile = nil
            }
        }
        .onAppear {
            isDismissed = false
        }
        .onDisappear {
            isDismissed = true
            copyResetTask?.cancel()
            copyResetTask = nil
            exportPDFTask?.cancel()
            exportPDFTask = nil
            isExportingPDF = false
            if let activeURL = presentedExportedPDFURL {
                presentedExportedPDFURL = nil
                removeTemporaryExportedPDF(activeURL)
            }
            exportedPDFFile = nil
            stopAndCleanVideo()
            fullImage = nil
            blurredPreviewImage = nil
            loadFailed = false
        }
    }

    private func startExportPDF(for activeItem: VaultItem) {
        guard !isExportingPDF, vault.isUnlocked else { return }
        exportPDFTask?.cancel()
        isExportingPDF = true
        exportPDFError = nil
        exportPDFTask = Task {
            defer {
                isExportingPDF = false
                exportPDFTask = nil
            }
            do {
                let url = try await vault.exportPackagePDFAsync(items: [activeItem])
                guard !Task.isCancelled, !isDismissed, vault.isUnlocked else {
                    removeTemporaryExportedPDF(url)
                    return
                }
                if let staleURL = presentedExportedPDFURL, staleURL != url {
                    removeTemporaryExportedPDF(staleURL)
                }
                presentedExportedPDFURL = url
                exportedPDFFile = ExportedVaultPDFFile(url: url)
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, !isDismissed, vault.isUnlocked else { return }
                exportPDFError = error.localizedDescription
            }
        }
    }

    private func startVideoPlayback(for activeItem: VaultItem) async {
        guard !isPreparingVideo, !isDismissed, activeItem.isVideo, isRevealed, isTabVisible else { return }
        videoPrepGeneration += 1
        let generation = videoPrepGeneration
        isPreparingVideo = true
        videoError = nil
        defer {
            if videoPrepGeneration == generation {
                isPreparingVideo = false
                videoPrepTask = nil
            }
        }

        do {
            let url = try await vault.temporaryVideoPlaybackURLAsync(for: activeItem)
            guard !isDismissed,
                  !Task.isCancelled,
                  videoPrepGeneration == generation,
                  isRevealed,
                  isTabVisible,
                  vault.isUnlocked,
                  scenePhase == .active else {
                removeTemporaryExportedPDF(url)
                return
            }
            stopAndCleanVideo(cancelPrepTask: false)
            tempVideoURL = url
            let player = AVPlayer(url: url)
            player.allowsExternalPlayback = false
            player.isMuted = true
            isVideoMuted = true
            videoPlayer = player
            player.play()
        } catch is CancellationError {
            return
        } catch {
            guard !isDismissed, !Task.isCancelled, videoPrepGeneration == generation else { return }
            videoError = error.localizedDescription
        }
    }

    private func stopAndCleanVideo(cancelPrepTask: Bool = true) {
        if cancelPrepTask {
            videoPrepGeneration += 1
            videoPrepTask?.cancel()
            videoPrepTask = nil
            isPreparingVideo = false
        }
        videoPlayer?.pause()
        videoPlayer?.replaceCurrentItem(with: nil)
        videoPlayer = nil
        isVideoMuted = true
        if let tempVideoURL {
            self.tempVideoURL = nil
            removeTemporaryExportedPDF(tempVideoURL)
        }
        videoError = nil
    }

    private func detailRow(_ label: String, _ value: String) -> some View {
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
    }
}

private struct EditVaultItemMetadataSheet: View {
    let item: VaultItem
    var vault: EvidenceVaultStore
    let onSaved: () -> Void

    private enum EditField: Hashable {
        case who
        case customPlatform
        case occurredNote
    }

    @Environment(\.dismiss) private var dismiss
    @FocusState private var focusedField: EditField?

    @State private var who: String
    @State private var platformSelection: VaultPlatformSelection
    @State private var customPlatform: String
    @State private var occurredNote: String
    @State private var errorMessage: String?
    @State private var isSaving = false
    @State private var confirmsDiscard = false

    init(item: VaultItem, vault: EvidenceVaultStore, onSaved: @escaping () -> Void) {
        self.item = item
        self.vault = vault
        self.onSaved = onSaved
        _who = State(initialValue: item.who)
        let parsed = VaultPlatformSelection.from(platform: item.platform)
        _platformSelection = State(initialValue: parsed.selection)
        _customPlatform = State(initialValue: parsed.customText)
        _occurredNote = State(initialValue: item.occurredNote)
    }

    private var effectivePlatform: String {
        switch platformSelection {
        case .none: ""
        case .preset(let name): name
        case .custom: customPlatform
        }
    }

    private var hasChanges: Bool {
        who.trimmingCharacters(in: .whitespacesAndNewlines) != item.who
            || effectivePlatform.trimmingCharacters(in: .whitespacesAndNewlines) != item.platform
            || occurredNote.trimmingCharacters(in: .whitespacesAndNewlines) != item.occurredNote
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Người liên quan", text: $who)
                        .focused($focusedField, equals: .who)
                        .onChange(of: who) { _, newValue in
                            errorMessage = nil
                            let capped = EvidenceVaultStore.cappedUnicodeScalars(
                                newValue,
                                maxCount: EvidenceVaultStore.maxWhoScalars
                            )
                            if capped != newValue { who = capped }
                        }

                    Picker("Nền tảng", selection: $platformSelection) {
                        Text("Chưa chọn").tag(VaultPlatformSelection.none)
                        ForEach(vaultCommonPlatforms, id: \.self) { option in
                            Text(option).tag(VaultPlatformSelection.preset(option))
                        }
                        Text("Khác").tag(VaultPlatformSelection.custom)
                    }
                    .pickerStyle(.menu)

                    if platformSelection == .custom {
                        TextField("Nền tảng khác", text: $customPlatform)
                            .focused($focusedField, equals: .customPlatform)
                            .onChange(of: customPlatform) { _, newValue in
                                errorMessage = nil
                                let capped = EvidenceVaultStore.cappedUnicodeScalars(
                                    newValue,
                                    maxCount: EvidenceVaultStore.maxPlatformScalars
                                )
                                if capped != newValue { customPlatform = capped }
                            }
                    }

                    TextField("Diễn biến & thời điểm", text: $occurredNote, axis: .vertical)
                        .lineLimit(2...5)
                        .focused($focusedField, equals: .occurredNote)
                        .onChange(of: occurredNote) { _, newValue in
                            errorMessage = nil
                            let capped = EvidenceVaultStore.cappedUnicodeScalars(
                                newValue,
                                maxCount: EvidenceVaultStore.maxOccurredNoteScalars
                            )
                            if capped != newValue { occurredNote = capped }
                        }

                    let remaining = EvidenceVaultStore.maxOccurredNoteScalars - occurredNote.unicodeScalars.count
                    if remaining <= 50 {
                        Text("Còn \(max(0, remaining)) ký tự")
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                    }
                } header: {
                    Text("Bối cảnh")
                } footer: {
                    Text("Tệp gốc và mã SHA-256 giữ nguyên.")
                }
                .disabled(isSaving)

                if let errorMessage {
                    Section {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: errorMessage,
                            embeddedInForm: true
                        )
                    }
                }
            }
            .scrollContentBackground(.hidden)
            .scrollDismissesKeyboard(.interactively)
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .navigationTitle("Sửa ghi chú")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        if hasChanges {
                            confirmsDiscard = true
                        } else {
                            dismiss()
                        }
                    } label: {
                        Label("Hủy", systemImage: "xmark")
                    }
                    .disabled(isSaving)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Lưu") {
                        Task { await saveChanges() }
                    }
                    .disabled(!hasChanges || isSaving)
                }
            }
        }
        .interactiveDismissDisabled(isSaving || hasChanges)
        .confirmationDialog(
            "Bỏ thay đổi ghi chú?",
            isPresented: $confirmsDiscard,
            titleVisibility: .visible
        ) {
            Button("Bỏ thay đổi", role: .destructive) {
                dismiss()
            }
            Button("Tiếp tục chỉnh sửa", role: .cancel) {}
        } message: {
            Text("Những chỉnh sửa ghi chú chưa lưu sẽ bị hủy.")
        }
        .presentationDragIndicator(.visible)
    }

    private func saveChanges() async {
        guard !isSaving else { return }
        focusedField = nil
        isSaving = true
        defer { isSaving = false }
        do {
            try await vault.updateItemMetadataAsync(
                id: item.id,
                who: who,
                platform: effectivePlatform,
                occurredNote: occurredNote
            )
            onSaved()
            dismiss()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

private struct VaultCaseTargetRow: View {
    let caseItem: CaseItem
    let sensitiveNote: String
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: caseItem.lane.symbolName)
                .foregroundStyle(caseItem.lane.color)
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 4) {
                if dynamicTypeSize.isAccessibilitySize {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(caseItem.case_code)
                            .font(AppTheme.action)
                        Label(caseItem.status.label, systemImage: caseItem.status.symbolName)
                            .font(AppTheme.detail)
                            .foregroundStyle(caseItem.status.color)
                    }
                } else {
                    HStack {
                        Text(caseItem.case_code)
                            .font(AppTheme.action)
                        Spacer()
                        Label(caseItem.status.label, systemImage: caseItem.status.symbolName)
                            .font(AppTheme.detail)
                            .foregroundStyle(caseItem.status.color)
                    }
                }
                Text(caseItem.category.label)
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                if caseItem.category == .sensitiveMedia {
                    Text(sensitiveNote)
                        .font(AppTheme.caption)
                        .foregroundStyle(AppTheme.laneRed)
                }
            }
        }
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .padding(.vertical, 4)
        .contentShape(Rectangle())
    }
}

private enum MetadataOnlyCandidate: Equatable {
    case sensitiveMedia(CaseItem)
    case oversized(CaseItem)
}

private struct SendVaultItemToCaseSheet: View {
    var app: AppState
    var vault: EvidenceVaultStore
    let item: VaultItem
    let onCreateNewCaseWithItem: (VaultItem) -> Void
    let onAttached: (String) -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.dismiss) private var dismiss

    @State private var cases: [CaseItem] = []
    @State private var isLoading = true
    @State private var isUploading = false
    @State private var uploadTask: Task<Void, Never>?
    @State private var errorMessage: String?
    @State private var metadataOnlyCandidate: MetadataOnlyCandidate?

    private var openCases: [CaseItem] {
        cases.filter { $0.status != .closed }
    }

    private var closedCount: Int {
        cases.count - openCases.count
    }

    var body: some View {
        NavigationStack {
            Group {
                if isLoading {
                    ProgressView("Đang tải danh sách hồ sơ…")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if openCases.isEmpty {
                    ScrollView {
                        VStack(spacing: 14) {
                            if let errorMessage {
                                NoticeBanner(
                                    symbol: "exclamationmark.triangle.fill",
                                    tint: AppTheme.statusCritical,
                                    text: errorMessage
                                )
                                Button {
                                    Task { await loadCases() }
                                } label: {
                                    Label("Thử lại", systemImage: "arrow.clockwise")
                                        .font(AppTheme.action)
                                        .frame(minHeight: 44)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                            } else {
                                Image(systemName: "tray")
                                    .font(.largeTitle)
                                    .foregroundStyle(.secondary)
                                    .accessibilityHidden(true)
                                Text(closedCount > 0 ? "Chưa có hồ sơ đang mở" : "Chưa có hồ sơ")
                                    .font(AppTheme.action)
                                Text("Tạo báo cáo mới kèm bằng chứng này.")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                                    .multilineTextAlignment(.center)
                                Button {
                                    onCreateNewCaseWithItem(item)
                                } label: {
                                    Label("Tạo báo cáo mới", systemImage: "plus.circle.fill")
                                        .font(AppTheme.action)
                                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                                        .appButtonContentPadding()
                                }
                                .buttonStyle(.borderedProminent)
                                .buttonBorderShape(.capsule)
                                .tint(AppTheme.prominentAccentFill)
                                .padding(.top, 4)
                            }
                        }
                        .padding(.horizontal, AppLayout.pageHorizontal)
                        .padding(.vertical, 24)
                        .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                        .frame(maxWidth: .infinity)
                    }
                } else {
                    VStack(spacing: 0) {
                        if errorMessage != nil || metadataOnlyCandidate != nil {
                            VStack(alignment: .leading, spacing: 10) {
                                if let errorMessage {
                                    NoticeBanner(
                                        symbol: "exclamationmark.triangle.fill",
                                        tint: AppTheme.statusCritical,
                                        text: errorMessage
                                    )
                                }

                                if let candidate = metadataOnlyCandidate {
                                    metadataOnlyWarningCard(for: candidate)
                                }
                            }
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .background(AppTheme.surfaceBackground)
                        }

                        List {
                            Section {
                                Button {
                                    onCreateNewCaseWithItem(item)
                                } label: {
                                    Label("Tạo báo cáo mới", systemImage: "plus.circle.fill")
                                        .font(AppTheme.detailSemibold)
                                        .foregroundStyle(AppTheme.accentText)
                                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                }
                                .disabled(isUploading)
                            }

                            Section {
                                ForEach(openCases) { caseItem in
                                    Button {
                                        uploadTask?.cancel()
                                        uploadTask = Task { await attach(to: caseItem) }
                                    } label: {
                                        VaultCaseTargetRow(
                                            caseItem: caseItem,
                                            sensitiveNote: "Chỉ nhận mô tả & mã xác thực"
                                        )
                                    }
                                    .disabled(isUploading)
                                }
                            } header: {
                                Text("Hồ sơ đang mở")
                            } footer: {
                                if closedCount > 0 {
                                    Text("\(closedCount) hồ sơ đã đóng không nhận thêm tệp.")
                                }
                            }
                        }
                        .scrollContentBackground(.hidden)
                        .accessibilityHidden(isUploading)
                    }
                    .overlay {
                        if isUploading {
                            ZStack {
                                Color.black.opacity(reduceTransparency ? 0.45 : 0.2).ignoresSafeArea()
                                ProgressView("Đang gửi…")
                                    .padding(20)
                                    .background(
                                        reduceTransparency ? AnyShapeStyle(AppTheme.cardBackground) : AnyShapeStyle(.regularMaterial),
                                        in: RoundedRectangle(cornerRadius: 16, style: .continuous)
                                    )
                            }
                            .accessibilityElement(children: .combine)
                            .accessibilityAddTraits(.isModal)
                        }
                    }
                }
            }
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .navigationTitle("Gửi vào hồ sơ")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                    .disabled(isUploading)
                }
            }
        }
        .interactiveDismissDisabled(isUploading)
        .presentationDragIndicator(.visible)
        .task { await loadCases() }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                uploadTask?.cancel()
                uploadTask = nil
            }
        }
        .onDisappear {
            uploadTask?.cancel()
            uploadTask = nil
        }
    }

    @ViewBuilder
    private func metadataOnlyWarningCard(for candidate: MetadataOnlyCandidate) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            switch candidate {
            case .sensitiveMedia(let caseItem):
                NoticeBanner(
                    symbol: "hand.raised.fill",
                    tint: AppTheme.laneRed,
                    text: "Hồ sơ \(caseItem.case_code) chỉ nhận mô tả và mã đối chiếu vì liên quan đến nội dung nhạy cảm."
                )
                Button {
                    uploadTask?.cancel()
                    uploadTask = Task { await uploadMetadataOnly(to: caseItem) }
                } label: {
                    Text("Gửi mô tả và mã đối chiếu")
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(AppTheme.prominentRedFill)
                .disabled(isUploading)
            case .oversized(let caseItem):
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusWarning,
                    text: "\(item.isVideo ? "Video" : "Ảnh") trên 5 MB. Hồ sơ \(caseItem.case_code) chỉ nhận ghi chú và mã đối chiếu."
                )
                Button {
                    uploadTask?.cancel()
                    uploadTask = Task { await uploadMetadataOnly(to: caseItem) }
                } label: {
                    Text("Gửi ghi chú và mã đối chiếu")
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(AppTheme.prominentAccentFill)
                .disabled(isUploading)
            }
        }
    }

    private func loadCases() async {
        isLoading = true
        errorMessage = nil
        defer { isLoading = false }
        do {
            cases = try await app.fetchCasesCoalesced(maxAge: 10)
        } catch is CancellationError {
            return
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func attach(to caseItem: CaseItem) async {
        guard !isUploading, vault.isUnlocked, let expectedUserID = app.session?.userID else { return }
        errorMessage = nil
        metadataOnlyCandidate = nil

        if caseItem.category == .sensitiveMedia {
            metadataOnlyCandidate = .sensitiveMedia(caseItem)
            return
        }

        isUploading = true
        defer {
            isUploading = false
            uploadTask = nil
        }

        do {
            let note = EvidenceVaultStore.cappedUnicodeScalars(
                item.combinedMetadataNote,
                maxCount: EvidenceVaultStore.maxMetadataNoteScalars
            )
            var uploadMime = item.mimeType.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            var uploadFilename = item.filename
            var uploadSHA256 = item.sha256Hash

            if item.isVideo {
                let estimatedBytes = try await vault.estimatedPlaintextByteCountAsync(for: item)
                guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
                if estimatedBytes > VaultImageSupport.maxLocalVaultBytes {
                    metadataOnlyCandidate = .oversized(caseItem)
                    return
                }
                let uploadFileURL = try await vault.temporaryUploadFileURLAsync(for: item)
                defer { removeTemporaryExportedPDF(uploadFileURL) }
                guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
                let actualBytes = (try? uploadFileURL.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? estimatedBytes
                if actualBytes > VaultImageSupport.maxLocalVaultBytes {
                    metadataOnlyCandidate = .oversized(caseItem)
                    return
                }
                let sanitized = try await CaseEvidenceSupport.sanitizeVideoForUpload(from: uploadFileURL)
                defer { sanitized.cleanup() }
                guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
                if sanitized.byteCount > VaultImageSupport.maxServerUploadBytes {
                    metadataOnlyCandidate = .oversized(caseItem)
                    return
                }
                uploadMime = sanitized.mimeType
                uploadFilename = sanitized.filename
                uploadSHA256 = sanitized.sha256Hex
                _ = try await app.authorized { auth in
                    try await app.api.uploadCaseAttachmentMultipart(
                        caseID: caseItem.id,
                        fileURL: sanitized.fileURL,
                        filename: uploadFilename,
                        mimeType: uploadMime,
                        metadataNote: note,
                        sha256Hash: uploadSHA256,
                        sensitiveUnder18: false,
                        for: auth
                    )
                }
                guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
                app.invalidateCasesCache()
                onAttached(caseItem.case_code)
                dismiss()
                return
            }

            let preparedImage: PickedCaseEvidence? = try await {
                let decryptedData = try await vault.decryptedImageDataAsync(for: item)
                guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else {
                    throw CancellationError()
                }
                return await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                    CaseEvidenceSupport.prepareVaultImageForUpload(
                        data: decryptedData,
                        mimeType: item.mimeType,
                        filename: item.filename,
                        sha256Hash: item.sha256Hash
                    )
                }
            }()
            guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
            guard let preparedImage,
                  let uploadData = preparedImage.uploadData,
                  !uploadData.isEmpty,
                  uploadData.count <= VaultImageSupport.maxServerUploadBytes else {
                metadataOnlyCandidate = .oversized(caseItem)
                return
            }
            uploadMime = preparedImage.mimeType
            uploadFilename = preparedImage.filename
            uploadSHA256 = preparedImage.sha256Hash
            _ = try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMultipart(
                    caseID: caseItem.id,
                    fileData: uploadData,
                    filename: uploadFilename,
                    mimeType: uploadMime,
                    metadataNote: note,
                    sha256Hash: uploadSHA256,
                    sensitiveUnder18: false,
                    for: auth
                )
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            onAttached(caseItem.case_code)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            errorMessage = error.localizedDescription
        }
    }

    private func uploadMetadataOnly(to caseItem: CaseItem) async {
        guard !isUploading, vault.isUnlocked, let expectedUserID = app.session?.userID else { return }
        isUploading = true
        errorMessage = nil
        defer {
            isUploading = false
            uploadTask = nil
        }

        let isSensitive = caseItem.category == .sensitiveMedia
        let rawNote = item.combinedMetadataNote.isEmpty ? item.filename : item.combinedMetadataNote
        let boundedNote: String
        if isSensitive {
            let noteText = rawNote.isEmpty
                ? "[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi — không tải tệp gốc lên máy chủ]"
                : "[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi] \(rawNote)"
            boundedNote = EvidenceVaultStore.cappedUnicodeScalars(
                noteText,
                maxCount: EvidenceVaultStore.maxMetadataNoteScalars
            )
        } else {
            boundedNote = EvidenceVaultStore.cappedUnicodeScalars(
                rawNote,
                maxCount: EvidenceVaultStore.maxMetadataNoteScalars
            )
        }

        let safeMime = VaultImageSupport.sanitizedMetadataMimeType(item.mimeType)

        do {
            guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
            _ = try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMetadata(
                    caseID: caseItem.id,
                    mimeType: safeMime,
                    metadataNote: boundedNote,
                    sha256Hash: item.sha256Hash,
                    sensitiveUnder18: isSensitive,
                    for: auth
                )
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            onAttached(caseItem.case_code)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            errorMessage = error.localizedDescription
        }
    }
}

private enum VaultImageSupport {
    static let maxServerUploadBytes = 5 * 1024 * 1024
    static let maxLocalVaultBytes = 25 * 1024 * 1024

    nonisolated static let allowedImageMimeTypes: Set<String> = [
        "image/jpeg", "image/png", "image/webp", "image/gif", "image/heic", "image/heif"
    ]

    nonisolated static let allowedBackendAttachmentMimeTypes: Set<String> = [
        "image/jpeg", "image/png", "image/webp", "image/gif", "image/heic", "image/heif",
        "video/mp4", "video/quicktime", "video/webm", "video/x-m4v",
        "audio/mpeg", "audio/mp4", "audio/wav", "audio/webm",
        "application/pdf", "application/octet-stream", "text/plain"
    ]

    struct PreparedPhoto: Sendable {
        let data: Data?
        let usesOriginalFile: Bool
        let sha256Hex: String
        let byteCount: Int
        let mimeType: String
        let filename: String
        let previewImage: UIImage?
        let blurredPreviewImage: UIImage?
        let exceedsServerLimit: Bool
    }

    enum ValidationError: LocalizedError {
        case invalidImage
        case fileTooLarge

        var errorDescription: String? {
            switch self {
            case .invalidImage:
                return "Tệp đã chọn không phải là ảnh hợp lệ."
            case .fileTooLarge:
                return "Tệp quá lớn để xử lý an toàn trên thiết bị (tối đa 25 MB)."
            }
        }
    }

    nonisolated static func sanitizedMetadataMimeType(_ raw: String) -> String {
        let base = raw.split(separator: ";", maxSplits: 1).first.map(String.init) ?? raw
        let normalized = base.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return allowedBackendAttachmentMimeTypes.contains(normalized) ? normalized : "application/octet-stream"
    }

    nonisolated static func preparePickedPhoto(
        fromFileAt fileURL: URL,
        sha256Hex: String,
        byteCount: Int,
        suggestedMimeType: String?,
        generatePreview: Bool,
        enforceLocalLimit: Bool = true
    ) throws -> PreparedPhoto {
        if enforceLocalLimit, byteCount > maxLocalVaultBytes {
            throw ValidationError.fileTooLarge
        }
        guard let source = CGImageSourceCreateWithURL(fileURL as CFURL, nil),
              CGImageSourceGetCount(source) > 0 else {
            throw ValidationError.invalidImage
        }

        let detectedMime: String
        if let uti = CGImageSourceGetType(source) as String?,
           let utType = UTType(uti),
           let preferred = utType.preferredMIMEType,
           !preferred.isEmpty {
            detectedMime = preferred.lowercased()
        } else if let suggestedMimeType, !suggestedMimeType.isEmpty {
            detectedMime = suggestedMimeType.lowercased()
        } else {
            detectedMime = "image/jpeg"
        }

        let isAllowedImage = allowedImageMimeTypes.contains(detectedMime)
        if !generatePreview {
            let finalMime = isAllowedImage ? detectedMime : "application/octet-stream"
            return PreparedPhoto(
                data: nil,
                usesOriginalFile: false,
                sha256Hex: sha256Hex,
                byteCount: byteCount,
                mimeType: finalMime,
                filename: defaultFilename(for: finalMime),
                previewImage: nil,
                blurredPreviewImage: nil,
                exceedsServerLimit: false
            )
        }

        let previews: (UIImage?, UIImage?) = autoreleasepool {
            let previewImage = CaseEvidenceSupport.previewImage(from: source)
            let blurredPreviewImage = previewImage.flatMap { EvidenceVaultStore.makeBlurredImage(from: $0) }
            return (previewImage, blurredPreviewImage)
        }

        if isAllowedImage {
            return PreparedPhoto(
                data: nil,
                usesOriginalFile: true,
                sha256Hex: sha256Hex,
                byteCount: byteCount,
                mimeType: detectedMime,
                filename: defaultFilename(for: detectedMime),
                previewImage: previews.0,
                blurredPreviewImage: previews.1,
                exceedsServerLimit: byteCount > maxServerUploadBytes
            )
        }

        guard let transcoded = transcodeToJPEGData(from: source, maxBytes: maxLocalVaultBytes) else {
            throw ValidationError.invalidImage
        }
        if enforceLocalLimit, transcoded.count > maxLocalVaultBytes {
            throw ValidationError.fileTooLarge
        }
        let digest = EvidenceVaultStore.sha256Hex(for: transcoded)
        return PreparedPhoto(
            data: transcoded,
            usesOriginalFile: false,
            sha256Hex: digest,
            byteCount: transcoded.count,
            mimeType: "image/jpeg",
            filename: defaultFilename(for: "image/jpeg"),
            previewImage: previews.0,
            blurredPreviewImage: previews.1,
            exceedsServerLimit: transcoded.count > maxServerUploadBytes
        )
    }

    nonisolated static func preparePickedPhoto(
        data: Data,
        suggestedMimeType: String?,
        generatePreview: Bool,
        enforceLocalLimit: Bool = true
    ) throws -> PreparedPhoto {
        if enforceLocalLimit, data.count > maxLocalVaultBytes {
            throw ValidationError.fileTooLarge
        }
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              CGImageSourceGetCount(source) > 0 else {
            throw ValidationError.invalidImage
        }

        let detectedMime: String
        if let uti = CGImageSourceGetType(source) as String?,
           let utType = UTType(uti),
           let preferred = utType.preferredMIMEType,
           !preferred.isEmpty {
            detectedMime = preferred.lowercased()
        } else if let suggestedMimeType, !suggestedMimeType.isEmpty {
            detectedMime = suggestedMimeType.lowercased()
        } else {
            detectedMime = "image/jpeg"
        }

        let isAllowedImage = allowedImageMimeTypes.contains(detectedMime)
        if !generatePreview {
            let finalMime = isAllowedImage ? detectedMime : "application/octet-stream"
            let digest = EvidenceVaultStore.sha256Hex(for: data)
            return PreparedPhoto(
                data: nil,
                usesOriginalFile: false,
                sha256Hex: digest,
                byteCount: data.count,
                mimeType: finalMime,
                filename: defaultFilename(for: finalMime),
                previewImage: nil,
                blurredPreviewImage: nil,
                exceedsServerLimit: false
            )
        }

        let previewImage = CaseEvidenceSupport.previewImage(from: source)
        let blurredPreviewImage = previewImage.flatMap { EvidenceVaultStore.makeBlurredImage(from: $0) }
        let finalData: Data
        let finalMime: String
        if isAllowedImage {
            finalData = data
            finalMime = detectedMime
        } else {
            guard let transcoded = transcodeToJPEGData(from: source, maxBytes: maxLocalVaultBytes) else {
                throw ValidationError.invalidImage
            }
            if enforceLocalLimit, transcoded.count > maxLocalVaultBytes {
                throw ValidationError.fileTooLarge
            }
            finalData = transcoded
            finalMime = "image/jpeg"
        }

        let digest = EvidenceVaultStore.sha256Hex(for: finalData)
        return PreparedPhoto(
            data: finalData,
            usesOriginalFile: false,
            sha256Hex: digest,
            byteCount: finalData.count,
            mimeType: finalMime,
            filename: defaultFilename(for: finalMime),
            previewImage: previewImage,
            blurredPreviewImage: blurredPreviewImage,
            exceedsServerLimit: finalData.count > maxServerUploadBytes
        )
    }

    nonisolated static func transcodeToJPEGData(from data: Data, maxBytes: Int) -> Data? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              CGImageSourceGetCount(source) > 0 else {
            return nil
        }
        return transcodeToJPEGData(from: source, maxBytes: maxBytes)
    }

    nonisolated private static func transcodeToJPEGData(from source: CGImageSource, maxBytes: Int) -> Data? {
        let dimensions = [4096, 2560, 2048, 1600, 1280]
        let qualities: [CGFloat] = [0.88, 0.78, 0.66]
        for maxDimension in dimensions {
            if let result: Data = autoreleasepool(invoking: {
                guard let image = CaseEvidenceSupport.previewImage(from: source, maxDimension: maxDimension) else {
                    return nil
                }
                for quality in qualities {
                    if let jpegData: Data = autoreleasepool(invoking: {
                        guard let encoded = image.jpegData(compressionQuality: quality),
                              !encoded.isEmpty,
                              encoded.count <= maxBytes else {
                            return nil
                        }
                        return encoded
                    }) {
                        return jpegData
                    }
                }
                return nil
            }) {
                return result
            }
        }
        return nil
    }

    nonisolated private static func defaultFilename(for mimeType: String) -> String {
        let ext: String
        switch mimeType.lowercased() {
        case "image/png": ext = "png"
        case "image/heic", "image/heif": ext = "heic"
        case "image/gif": ext = "gif"
        case "image/webp": ext = "webp"
        case "application/octet-stream": ext = "bin"
        default: ext = "jpg"
        }
        return "bang-chung.\(ext)"
    }
}

private enum VaultFormatters {
    private static let displayStyle = Date.FormatStyle()
        .day(.twoDigits)
        .month(.twoDigits)
        .year(.defaultDigits)
        .hour(.twoDigits(amPM: .omitted))
        .minute(.twoDigits)
        .locale(Locale(identifier: "vi_VN"))

    static func displayDate(_ date: Date) -> String {
        date.formatted(displayStyle)
    }

    static func friendlyMediaTypeLabel(for mimeType: String) -> String {
        let base = mimeType
            .split(separator: ";", maxSplits: 1)
            .first
            .map(String.init)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased() ?? ""
        switch base {
        case "video/quicktime":
            return "Video MOV"
        case "video/mp4":
            return "Video MP4"
        case "video/webm":
            return "Video WebM"
        case "video/x-m4v":
            return "Video M4V"
        case "image/jpeg", "image/jpg":
            return "Ảnh JPEG"
        case "image/png":
            return "Ảnh PNG"
        case "image/heic", "image/heif":
            return "Ảnh HEIC"
        case "image/webp":
            return "Ảnh WebP"
        case "image/gif":
            return "Ảnh GIF"
        case "application/pdf":
            return "Tài liệu PDF"
        default:
            if base.hasPrefix("video/") {
                return "Tệp video"
            }
            if base.hasPrefix("image/") {
                return "Tệp ảnh"
            }
            return "Tệp đính kèm"
        }
    }
}

struct VaultEvidencePickerSheet: View {
    var vault: EvidenceVaultStore
    let onSelect: (VaultItem) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var isPINFocused: Bool

    @State private var pinInput = ""
    @State private var unlockError: String?
    @State private var isUnlockingBiometrics = false
    @State private var isUnlockingPIN = false
    @State private var pinLockoutNotice: RateLimitCooldownNotice?
    @State private var pinLockoutTask: Task<Void, Never>?
    @State private var unlockErrorPulse = 0
    @State private var unlockSuccessPulse = 0
    @State private var showsForgotPINAlert = false
    @State private var showsMasterKeyResetConfirm = false
    @State private var isResettingMissingKeyVault = false

    var body: some View {
        NavigationStack {
            Group {
                if !vault.isUnlocked {
                    lockedPickerView
                } else if vault.items.isEmpty {
                    ContentUnavailableView {
                        Label("Két đang trống", systemImage: "photo.stack")
                    } description: {
                        Text("Lưu ảnh hoặc video vào Két trước, hoặc chọn từ thư viện.")
                    }
                } else {
                    List(vault.items) { item in
                        Button {
                            onSelect(item)
                            dismiss()
                        } label: {
                            VaultPickerRow(item: item, vault: vault)
                        }
                        .buttonStyle(.plain)
                    }
                    .listStyle(.insetGrouped)
                    .scrollContentBackground(.hidden)
                }
            }
            .background((vault.isUnlocked && !vault.items.isEmpty ? AppTheme.surfaceBackground : AppTheme.canvasBackground).ignoresSafeArea())
            .navigationTitle("Chọn từ Két")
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
            .onAppear {
                if !vault.isUnlocked {
                    syncPINLockoutCountdown()
                }
            }
            .onChange(of: scenePhase) { _, newPhase in
                if newPhase != .active {
                    pinInput = ""
                    isPINFocused = false
                } else if !vault.isUnlocked {
                    syncPINLockoutCountdown()
                }
            }
            .onChange(of: vault.isUnlocked) { _, unlocked in
                if !unlocked {
                    pinInput = ""
                    isPINFocused = false
                    syncPINLockoutCountdown()
                } else {
                    cancelPINLockoutCountdown()
                }
            }
            .onDisappear {
                cancelPINLockoutCountdown()
            }
        }
        .presentationDragIndicator(.visible)
        .sensoryFeedback(.error, trigger: unlockErrorPulse)
        .sensoryFeedback(.success, trigger: unlockSuccessPulse)
        .alert("Quên mã PIN Két?", isPresented: $showsForgotPINAlert) {
            if !vault.canUseBiometrics {
                Button("Mở Cài đặt") {
                    if let url = URL(string: UIApplication.openSettingsURLString) {
                        openURL(url)
                    }
                }
            }
            Button("Đã hiểu", role: .cancel) {}
        } message: {
            Text(
                vault.canUseBiometrics
                    ? "Bạn có thể mở Két bằng \(vault.biometryLabel), sau đó vào Cài đặt → Bảo mật để đổi hoặc xóa mã PIN."
                    : "Mã PIN Két chỉ được lưu mã hóa trên thiết bị này nên không thể khôi phục từ xa. Nếu thiết bị có sinh trắc học, hãy bật lại trong Cài đặt máy để mở Két."
            )
        }
        .confirmationDialog(
            "Xóa dữ liệu Két không thể giải mã?",
            isPresented: $showsMasterKeyResetConfirm,
            titleVisibility: .visible
        ) {
            Button("Xóa dữ liệu cũ và khởi tạo lại Két", role: .destructive) {
                Task { await resetVaultAfterMissingMasterKey() }
            }
            Button("Hủy", role: .cancel) {}
        } message: {
            Text("Khóa giải mã cũ trên thiết bị không còn nên các tệp mã hóa cũ không thể mở lại. Khởi tạo lại sẽ xóa toàn bộ tệp lỗi để bạn có thể tiếp tục dùng Két.")
        }
    }

    private var lockedPickerView: some View {
        ScrollView {
            VStack(spacing: 16) {
                ShieldPose(.privacy, size: 64)
                    .padding(.top, 16)

                Text("Mở khóa Két")
                    .font(AppTheme.action)
                    .multilineTextAlignment(.center)

                if vault.canUseBiometrics {
                    Button {
                        Task { await unlockWithBiometrics() }
                    } label: {
                        HStack(spacing: 8) {
                            if isUnlockingBiometrics {
                                ProgressView()
                                    .tint(.white)
                                    .accessibilityHidden(true)
                            } else {
                                Image(systemName: vault.biometrySymbol)
                                    .accessibilityHidden(true)
                            }
                            Text("Mở bằng \(vault.biometryLabel)")
                        }
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: 48)
                    }
                    .buttonStyle(.borderedProminent)
                    .buttonBorderShape(.capsule)
                    .tint(AppTheme.prominentAccentFill)
                    .disabled(isUnlockingBiometrics || isUnlockingPIN)
                }

                if vault.hasPIN {
                    VStack(spacing: 12) {
                        SecureField("Mã PIN Két", text: $pinInput)
                            .keyboardType(.numberPad)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                            .focused($isPINFocused)
                            .disabled(isUnlockingPIN || isUnlockingBiometrics || pinLockoutNotice != nil)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)
                            .appInputField(isFocused: isPINFocused, cornerRadius: 14)
                            .onChange(of: pinInput) { _, newValue in
                                let cleaned = VaultPINValidation.digitsOnly(newValue)
                                if cleaned != newValue {
                                    pinInput = cleaned
                                    return
                                }
                                if !cleaned.isEmpty {
                                    unlockError = nil
                                }
                            }
                            .onSubmit {
                                Task { await unlockWithPIN() }
                            }
                            .toolbar {
                                ToolbarItemGroup(placement: .keyboard) {
                                    Button("Xong") {
                                        isPINFocused = false
                                        AppTheme.dismissKeyboard()
                                    }
                                    Spacer()
                                    Button("Mở khóa") {
                                        Task { await unlockWithPIN() }
                                    }
                                    .font(AppTheme.bodySemibold)
                                    .disabled(
                                        isUnlockingPIN
                                            || isUnlockingBiometrics
                                            || pinLockoutNotice != nil
                                            || pinInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                    )
                                }
                            }

                        Button {
                            Task { await unlockWithPIN() }
                        } label: {
                            HStack(spacing: 8) {
                                if isUnlockingPIN {
                                    ProgressView()
                                        .accessibilityHidden(true)
                                }
                                Text(isUnlockingPIN ? "Đang kiểm tra…" : "Mở bằng mã PIN")
                            }
                            .font(AppTheme.action)
                            .frame(maxWidth: .infinity, minHeight: 46)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .disabled(
                            isUnlockingPIN
                                || isUnlockingBiometrics
                                || pinLockoutNotice != nil
                                || pinInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                        )

                        Button {
                            showsForgotPINAlert = true
                        } label: {
                            Text("Quên mã PIN?")
                                .font(AppTheme.detailMedium)
                                .foregroundStyle(.secondary)
                                .frame(minHeight: AppLayout.minTouchTarget)
                        }
                        .buttonStyle(.plain)
                    }
                    .modifier(HorizontalShakeEffect(amount: reduceMotion ? 0 : 10, animatableData: CGFloat(unlockErrorPulse)))
                }

                if !vault.hasPIN && !vault.canUseBiometrics {
                    if vault.hasExistingVaultData {
                        VStack(spacing: 10) {
                            NoticeBanner(
                                symbol: "lock.shield.fill",
                                tint: AppTheme.statusWarning,
                                text: "Bật lại sinh trắc học trong Cài đặt máy để mở Két."
                            )
                            Button {
                                if let url = URL(string: UIApplication.openSettingsURLString) {
                                    openURL(url)
                                }
                            } label: {
                                Label("Mở Cài đặt", systemImage: "gear")
                                    .font(AppTheme.action)
                                    .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                        }
                    } else {
                        VaultPINSetupForm(vault: vault, unlockError: $unlockError)
                    }
                }

                if let pinLockoutNotice {
                    RateLimitCountdownBanner(
                        notice: pinLockoutNotice,
                        retryAccessibilityVerb: "thử lại"
                    )
                } else if let unlockError {
                    VStack(spacing: 10) {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusCritical,
                            text: unlockError
                        )
                        if vault.isMasterKeyMissingRecoveryAvailable {
                            Button(role: .destructive) {
                                showsMasterKeyResetConfirm = true
                            } label: {
                                HStack(spacing: 8) {
                                    if isResettingMissingKeyVault {
                                        ProgressView()
                                            .accessibilityHidden(true)
                                    }
                                    Text(isResettingMissingKeyVault ? "Đang khởi tạo lại…" : "Xóa dữ liệu lỗi & khởi tạo lại Két")
                                }
                                .font(AppTheme.action)
                                .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                .appButtonContentPadding()
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .disabled(isResettingMissingKeyVault || isUnlockingPIN || isUnlockingBiometrics)
                        }
                    }
                }
            }
            .padding(20)
            .frame(maxWidth: 460)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
    }

    private func syncPINLockoutCountdown() {
        let remaining = vault.pinLockoutRemainingSeconds
        if remaining > 0 {
            startPINLockoutCountdown(seconds: remaining)
        } else {
            cancelPINLockoutCountdown()
        }
    }

    private func startPINLockoutCountdown(seconds: Int) {
        let safeSeconds = max(1, seconds)
        let now = Date()
        let incoming = RateLimitCooldownNotice(
            summary: "Nhập sai PIN quá nhiều lần",
            startedAt: now,
            expiresAt: now.addingTimeInterval(TimeInterval(safeSeconds))
        )
        let merged = incoming.merged(with: pinLockoutNotice)
        pinLockoutNotice = merged
        unlockError = nil
        pinLockoutTask?.cancel()
        pinLockoutTask = Task {
            let wait = max(0.2, merged.expiresAt.timeIntervalSinceNow + 0.05)
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled else { return }
            pinLockoutNotice = nil
            pinLockoutTask = nil
        }
    }

    private func cancelPINLockoutCountdown() {
        pinLockoutTask?.cancel()
        pinLockoutTask = nil
        pinLockoutNotice = nil
    }

    private func resetVaultAfterMissingMasterKey() async {
        guard !isResettingMissingKeyVault, vault.isMasterKeyMissingRecoveryAvailable else { return }
        isResettingMissingKeyVault = true
        defer { isResettingMissingKeyVault = false }
        do {
            try await vault.resetOrphanedVaultAfterMissingMasterKeyAsync()
            pinInput = ""
            unlockError = nil
            unlockSuccessPulse += 1
        } catch is CancellationError {
            return
        } catch {
            let message = error.localizedDescription
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func unlockWithBiometrics() async {
        guard !isUnlockingBiometrics else { return }
        isUnlockingBiometrics = true
        unlockError = nil
        defer { isUnlockingBiometrics = false }

        let result = await vault.unlockWithBiometrics()
        switch result {
        case .unlocked:
            pinInput = ""
            unlockError = nil
            cancelPINLockoutCountdown()
            unlockSuccessPulse += 1
        case .cancelled:
            break
        case .unavailable(let message), .failed(let message):
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func unlockWithPIN() async {
        guard !isUnlockingPIN, !isUnlockingBiometrics else { return }
        let remainingBefore = vault.pinLockoutRemainingSeconds
        if remainingBefore > 0 {
            let message = VaultError.pinLockedOut(retryAfterSeconds: remainingBefore).localizedDescription
            startPINLockoutCountdown(seconds: remainingBefore)
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            return
        }
        let candidate = pinInput
        guard !candidate.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        isUnlockingPIN = true
        unlockError = nil
        pinInput = ""
        defer { isUnlockingPIN = false }

        switch await vault.unlockWithPINResultAsync(candidate) {
        case .unlocked:
            isPINFocused = false
            unlockError = nil
            cancelPINLockoutCountdown()
            unlockSuccessPulse += 1
        case .cancelled:
            break
        case .lockedOut(let remainingAfter):
            isPINFocused = false
            let message = VaultError.pinLockedOut(retryAfterSeconds: remainingAfter).localizedDescription
            startPINLockoutCountdown(seconds: remainingAfter)
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        case .invalidPIN:
            let remainingAttempts = vault.remainingPINAttemptsBeforeLockout
            let message = (1...2).contains(remainingAttempts)
                ? "Mã PIN không đúng. Còn \(remainingAttempts) lần thử trước khi tạm khóa."
                : "Mã PIN không đúng. Vui lòng thử lại."
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            Task { @MainActor in
                isPINFocused = true
            }
        case .failed(let message):
            unlockError = message
            unlockErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            if vault.pinLockoutRemainingSeconds == 0 {
                Task { @MainActor in
                    isPINFocused = true
                }
            }
        }
    }
}

private struct SendVaultEvidenceToCaseSheet: View {
    var app: AppState
    var vault: EvidenceVaultStore
    let items: [VaultItem]
    let onCreateNewReport: () -> Void
    let onAttached: (String) -> Void

    private enum PackMetadataCandidate: Equatable {
        case sensitiveMedia(CaseItem)
        case oversized(CaseItem, byteCount: Int, sha256: String)
    }

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.dismiss) private var dismiss

    @State private var cases: [CaseItem] = []
    @State private var isLoading = true
    @State private var isUploading = false
    @State private var packUploadTask: Task<Void, Never>?
    @State private var errorMessage: String?
    @State private var metadataCandidate: PackMetadataCandidate?

    private var openCases: [CaseItem] {
        cases.filter { $0.status != .closed }
    }

    private var closedCount: Int {
        cases.count - openCases.count
    }

    var body: some View {
        NavigationStack {
            Group {
                if isLoading {
                    ProgressView("Đang tải danh sách hồ sơ…")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if openCases.isEmpty {
                    ScrollView {
                        VStack(spacing: 14) {
                            if let errorMessage {
                                NoticeBanner(
                                    symbol: "exclamationmark.triangle.fill",
                                    tint: AppTheme.statusCritical,
                                    text: errorMessage
                                )
                                Button {
                                    Task { await loadCases() }
                                } label: {
                                    Label("Thử lại", systemImage: "arrow.clockwise")
                                        .font(AppTheme.action)
                                        .frame(minHeight: 44)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                            } else {
                                Image(systemName: "doc.richtext")
                                    .font(.largeTitle)
                                    .foregroundStyle(.secondary)
                                    .accessibilityHidden(true)
                                Text(closedCount > 0 ? "Chưa có hồ sơ đang mở" : "Chưa có hồ sơ")
                                    .font(AppTheme.action)
                                Text("Tạo báo cáo mới rồi gửi gói PDF (\(items.count) mục).")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                                    .multilineTextAlignment(.center)
                                Button {
                                    onCreateNewReport()
                                } label: {
                                    Label("Tạo báo cáo mới", systemImage: "plus.circle.fill")
                                        .font(AppTheme.action)
                                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                                        .appButtonContentPadding()
                                }
                                .buttonStyle(.borderedProminent)
                                .buttonBorderShape(.capsule)
                                .tint(AppTheme.prominentAccentFill)
                                .padding(.top, 4)
                            }
                        }
                        .padding(.horizontal, AppLayout.pageHorizontal)
                        .padding(.vertical, 24)
                        .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                        .frame(maxWidth: .infinity)
                    }
                } else {
                    VStack(spacing: 0) {
                        if errorMessage != nil || metadataCandidate != nil {
                            VStack(alignment: .leading, spacing: 10) {
                                if let errorMessage {
                                    NoticeBanner(
                                        symbol: "exclamationmark.triangle.fill",
                                        tint: AppTheme.statusCritical,
                                        text: errorMessage
                                    )
                                }

                                if let candidate = metadataCandidate {
                                    metadataWarningCard(for: candidate)
                                }
                            }
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .background(AppTheme.surfaceBackground)
                        }

                        List {
                            Section {
                                ForEach(openCases) { caseItem in
                                    Button {
                                        packUploadTask?.cancel()
                                        packUploadTask = Task {
                                            await sendPack(to: caseItem)
                                        }
                                    } label: {
                                        VaultCaseTargetRow(
                                            caseItem: caseItem,
                                            sensitiveNote: "Chỉ nhận mô tả & mã xác thực"
                                        )
                                    }
                                    .disabled(isUploading)
                                }
                            } header: {
                                Text("Hồ sơ đang mở (\(items.count) mục)")
                            } footer: {
                                if closedCount > 0 {
                                    Text("\(closedCount) hồ sơ đã đóng không nhận thêm tệp.")
                                }
                            }
                        }
                        .scrollContentBackground(.hidden)
                        .accessibilityHidden(isUploading)
                    }
                    .overlay {
                        if isUploading {
                            ZStack {
                                Color.black.opacity(reduceTransparency ? 0.45 : 0.2).ignoresSafeArea()
                                ProgressView("Đang gửi gói PDF…")
                                    .padding(20)
                                    .background(
                                        reduceTransparency ? AnyShapeStyle(AppTheme.cardBackground) : AnyShapeStyle(.regularMaterial),
                                        in: RoundedRectangle(cornerRadius: 16, style: .continuous)
                                    )
                            }
                            .accessibilityElement(children: .combine)
                            .accessibilityAddTraits(.isModal)
                        }
                    }
                }
            }
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .navigationTitle("Gửi gói PDF")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                    .disabled(isUploading)
                }
            }
        }
        .interactiveDismissDisabled(isUploading)
        .presentationDragIndicator(.visible)
        .task { await loadCases() }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                packUploadTask?.cancel()
                packUploadTask = nil
            }
        }
        .onDisappear {
            packUploadTask?.cancel()
            packUploadTask = nil
        }
    }

    @ViewBuilder
    private func metadataWarningCard(for candidate: PackMetadataCandidate) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            switch candidate {
            case .sensitiveMedia(let caseItem):
                NoticeBanner(
                    symbol: "hand.raised.fill",
                    tint: AppTheme.laneRed,
                    text: "Hồ sơ \(caseItem.case_code) thuộc danh mục nhạy cảm nên không tải tệp PDF; chỉ gửi mô tả tóm tắt và mã băm SHA-256."
                )
                Button {
                    packUploadTask?.cancel()
                    packUploadTask = Task { await uploadSensitiveMetadataOnly(to: caseItem) }
                } label: {
                    Text("Gửi mô tả & mã SHA-256")
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(AppTheme.prominentRedFill)
                .disabled(isUploading)

            case .oversized(let caseItem, let byteCount, let sha256):
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusWarning,
                    text: "Gói PDF (\(CaseEvidenceSupport.formattedByteCount(byteCount))) vượt giới hạn 5 MB. Gửi ghi chú tóm tắt và mã SHA-256 cho hồ sơ \(caseItem.case_code)."
                )
                Button {
                    packUploadTask?.cancel()
                    packUploadTask = Task { await uploadOversizedMetadataOnly(to: caseItem, sha256: sha256) }
                } label: {
                    Text("Gửi ghi chú & mã SHA-256")
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(AppTheme.prominentAccentFill)
                .disabled(isUploading)
            }
        }
    }

    private func loadCases() async {
        isLoading = true
        errorMessage = nil
        defer { isLoading = false }
        do {
            cases = try await app.fetchCasesCoalesced(maxAge: 10)
        } catch is CancellationError {
            return
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func sendPack(to caseItem: CaseItem) async {
        guard !isUploading, vault.isUnlocked, let expectedUserID = app.session?.userID else { return }
        errorMessage = nil
        metadataCandidate = nil

        if caseItem.category == .sensitiveMedia {
            metadataCandidate = .sensitiveMedia(caseItem)
            return
        }

        isUploading = true
        defer {
            isUploading = false
            packUploadTask = nil
        }

        do {
            let compiled = try await vault.exportPackagePDFFileForUploadAsync(items: items)
            defer { removeTemporaryExportedPDF(compiled.fileURL) }
            guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }

            if compiled.byteCount > VaultImageSupport.maxServerUploadBytes {
                metadataCandidate = .oversized(caseItem, byteCount: compiled.byteCount, sha256: compiled.sha256)
                return
            }

            let summary = buildNonSensitiveSummaryNote()
            _ = try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMultipart(
                    caseID: caseItem.id,
                    fileURL: compiled.fileURL,
                    filename: compiled.filename,
                    mimeType: "application/pdf",
                    metadataNote: summary,
                    sha256Hash: compiled.sha256,
                    sensitiveUnder18: false,
                    for: auth
                )
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            onAttached(caseItem.case_code)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            errorMessage = error.localizedDescription
        }
    }

    private func uploadSensitiveMetadataOnly(to caseItem: CaseItem) async {
        guard !isUploading, vault.isUnlocked, let expectedUserID = app.session?.userID else { return }
        isUploading = true
        errorMessage = nil
        defer {
            isUploading = false
            packUploadTask = nil
        }

        let anchorHash = items.first?.sha256Hash ?? ""
        let prefixHeader = "[Cảnh báo: hồ sơ nhạy cảm dưới 18 tuổi — không tải gói PDF lên máy chủ] Gồm \(items.count) mục: "
        let note = buildBoundedItemHashSummary(prefix: prefixHeader)

        do {
            guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
            _ = try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMetadata(
                    caseID: caseItem.id,
                    mimeType: "application/pdf",
                    metadataNote: note,
                    sha256Hash: anchorHash,
                    sensitiveUnder18: true,
                    for: auth
                )
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            onAttached(caseItem.case_code)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            errorMessage = error.localizedDescription
        }
    }

    private func uploadOversizedMetadataOnly(to caseItem: CaseItem, sha256: String) async {
        guard !isUploading, vault.isUnlocked, let expectedUserID = app.session?.userID else { return }
        isUploading = true
        errorMessage = nil
        defer {
            isUploading = false
            packUploadTask = nil
        }

        let prefixHeader = "[Gói PDF \(items.count) mục vượt 5 MB — chỉ gửi mã SHA-256] "
        let note = buildBoundedItemHashSummary(prefix: prefixHeader)

        do {
            guard !Task.isCancelled, vault.isUnlocked, app.session?.userID == expectedUserID else { return }
            _ = try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMetadata(
                    caseID: caseItem.id,
                    mimeType: "application/pdf",
                    metadataNote: note,
                    sha256Hash: sha256,
                    sensitiveUnder18: false,
                    for: auth
                )
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            app.invalidateCasesCache()
            onAttached(caseItem.case_code)
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            errorMessage = error.localizedDescription
        }
    }

    private func buildNonSensitiveSummaryNote() -> String {
        buildBoundedItemHashSummary(prefix: "Gói PDF bằng chứng (\(items.count) mục): ")
    }

    private func buildBoundedItemHashSummary(prefix: String) -> String {
        let maxScalars = EvidenceVaultStore.maxMetadataNoteScalars
        let truncationReserve = 48
        var entries: [String] = []
        var usedScalars = prefix.unicodeScalars.count
        for (index, item) in items.enumerated() {
            let entry = "\(item.filename) [\(item.sha256Hash.prefix(12))]"
            let separatorCost = index == 0 ? 0 : 2
            let needsReserve = index + 1 < items.count ? truncationReserve : 0
            if usedScalars + separatorCost + entry.unicodeScalars.count + needsReserve > maxScalars {
                break
            }
            entries.append(entry)
            usedScalars += separatorCost + entry.unicodeScalars.count
        }
        var composed = prefix + entries.joined(separator: "; ")
        let omittedCount = items.count - entries.count
        if omittedCount > 0 {
            composed += " (còn \(omittedCount) mục chưa liệt kê; nên tách nhỏ gói)"
        }
        return EvidenceVaultStore.cappedUnicodeScalars(composed, maxCount: maxScalars)
    }
}

private struct VaultPickerRow: View {
    let item: VaultItem
    var vault: EvidenceVaultStore

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @State private var blurredThumbnail: UIImage?

    private var primaryTitle: String {
        item.platform.isEmpty ? item.filename : item.platform
    }

    private var accessibilitySummary: String {
        let mediaKind = item.isVideo ? "Video" : "Ảnh"
        var parts = ["\(mediaKind) bằng chứng", primaryTitle, VaultFormatters.displayDate(item.createdAt)]
        let trimmedNote = item.occurredNote.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedNote.isEmpty {
            parts.append(trimmedNote)
        }
        return parts.joined(separator: ", ")
    }

    var body: some View {
        HStack(spacing: 12) {
            ZStack {
                if let blurredThumbnail {
                    ProtectedEvidenceImage(
                        image: blurredThumbnail,
                        isRevealed: false,
                        blurredImage: blurredThumbnail,
                        blurRadius: 16,
                        blurredHeight: 56,
                        cornerRadius: 10,
                        fillWhenRevealed: true
                    )
                } else {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .fill(AppTheme.pillTrackBackground)
                        .frame(width: 56, height: 56)
                        .overlay {
                            if item.isVideo {
                                Image(systemName: "video.fill")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                    .accessibilityHidden(true)
                            }
                        }
                }
                Image(systemName: "eye.slash.fill")
                    .font(.caption)
                    .foregroundStyle(.white)
                    .padding(5)
                    .background(Color.black.opacity(0.45), in: Circle())
                    .accessibilityHidden(true)
            }
            .frame(width: 56, height: 56)
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))

            VStack(alignment: .leading, spacing: 3) {
                Text(primaryTitle)
                    .font(AppTheme.bodySemibold)
                    .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
                Text(VaultFormatters.displayDate(item.createdAt))
                    .font(AppTheme.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                if !item.occurredNote.isEmpty {
                    Text(item.occurredNote)
                        .font(AppTheme.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
                }
            }
            Spacer(minLength: 0)
            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibilitySummary)
        .task(id: item.id) {
            if let cached = vault.cachedBlurredThumbnail(for: item.id, maxDimension: 160) {
                blurredThumbnail = cached
                return
            }
            let image = try? await vault.blurredThumbnailImageAsync(for: item, maxDimension: 160)
            if !Task.isCancelled {
                blurredThumbnail = image
            }
        }
    }
}
