import SwiftUI
import UIKit
@preconcurrency import UserNotifications

struct CompanionNicknameEditor: View {
    let app: AppState
    let showsCancel: Bool

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dismiss) private var dismiss
    @FocusState private var isFieldFocused: Bool
    @State private var nickname: String
    @State private var isSaving = false
    @State private var errorMessage: String?
    @State private var isViewVisible = true
    @State private var showsDiscardConfirm = false

    init(app: AppState, showsCancel: Bool = false) {
        self.app = app
        self.showsCancel = showsCancel
        _nickname = State(initialValue: app.session?.prefs.ai_nickname ?? "")
    }

    private var defaultName: String {
        UserPreferences().effectiveAINickname
    }

    private var cleanedNickname: String {
        nickname.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var previewName: String {
        cleanedNickname.isEmpty ? defaultName : cleanedNickname
    }

    private var characterCount: Int {
        cleanedNickname.unicodeScalars.count
    }

    private var isTooLong: Bool {
        characterCount > 40
    }

    private var hasUnsavedChanges: Bool {
        guard let preferences = app.session?.prefs else { return false }
        return cleanedNickname != (preferences.ai_nickname ?? "")
    }

    private var canSave: Bool {
        !isSaving && !isTooLong && hasUnsavedChanges
    }

    var body: some View {
        ScrollView {
            VStack(spacing: 22) {
                VStack(spacing: 10) {
                    CompanionAvatar(
                        size: 72,
                        showsOnlineDot: true,
                        dotBorderColor: AppTheme.canvasBackground
                    )

                    VStack(spacing: 3) {
                        Text(previewName)
                            .font(AppTheme.title2)
                            .foregroundStyle(.primary)
                            .multilineTextAlignment(.center)
                            .lineLimit(2)
                            .contentTransition(reduceMotion ? .identity : .opacity)
                            .animation(reduceMotion ? nil : AppTheme.feedbackAnimation, value: previewName)

                        Text("AI đồng hành")
                            .font(AppTheme.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.top, 8)

                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 10) {
                        Image(systemName: "pencil")
                            .font(.subheadline.weight(.medium))
                            .foregroundStyle(isFieldFocused ? AppTheme.accentText : .secondary)
                            .accessibilityHidden(true)

                        TextField(defaultName, text: $nickname)
                            .font(AppTheme.body)
                            .textContentType(.nickname)
                            .textInputAutocapitalization(.words)
                            .submitLabel(.done)
                            .focused($isFieldFocused)
                            .onChange(of: nickname) { _, _ in errorMessage = nil }
                            .onSubmit {
                                Task { await save() }
                            }
                            .accessibilityLabel("Tên trong chat")
                            .disabled(isSaving)

                        if !nickname.isEmpty && !isSaving {
                            Button {
                                nickname = ""
                            } label: {
                                Image(systemName: "xmark.circle.fill")
                                    .font(.body)
                                    .foregroundStyle(.secondary)
                                    .frame(width: 44, height: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Xóa tên đang nhập")
                        }
                    }
                    .padding(.leading, 14)
                    .padding(.trailing, nickname.isEmpty ? 14 : 6)
                    .padding(.vertical, 4)
                    .frame(minHeight: 50)
                    .background(AppTheme.inputBackground, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 14, style: .continuous)
                            .strokeBorder(
                                isTooLong
                                    ? AppTheme.statusCritical
                                    : (isFieldFocused
                                        ? AppTheme.accentText
                                        : (contrast == .increased ? Color.primary.opacity(0.45) : AppTheme.cardStroke.opacity(0.7))),
                                lineWidth: (isTooLong || isFieldFocused) ? 1.5 : (contrast == .increased ? 1 : 0.5)
                            )
                            .allowsHitTesting(false)
                    }

                    HStack {
                        Text(isTooLong ? "Tối đa 40 ký tự." : "Để trống để dùng mặc định.")
                            .font(AppTheme.caption)
                            .foregroundStyle(isTooLong ? AppTheme.statusCritical : .secondary)

                        Spacer(minLength: 8)

                        Text("\(characterCount)/40")
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(isTooLong ? AppTheme.statusCritical : .secondary)
                    }
                    .padding(.horizontal, 4)
                }

                if let errorMessage {
                    NoticeBanner(
                        symbol: "exclamationmark.circle.fill",
                        tint: AppTheme.statusCritical,
                        text: errorMessage
                    )
                }

                VStack(spacing: 10) {
                    Button {
                        Task { await save() }
                    } label: {
                        HStack(spacing: 8) {
                            if isSaving {
                                ProgressView()
                                    .tint(.white)
                                    .accessibilityHidden(true)
                            }
                            Text(isSaving ? "Đang lưu…" : "Lưu tên")
                                .font(AppTheme.action)
                        }
                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                        .appButtonContentPadding()
                    }
                    .appProminentCapsuleButton(
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                    .disabled(!canSave)

                    if !cleanedNickname.isEmpty {
                        Button("Đặt lại mặc định") {
                            nickname = ""
                        }
                        .font(AppTheme.detailMedium)
                        .foregroundStyle(.secondary)
                        .frame(minHeight: 44)
                        .disabled(isSaving)
                    }
                }
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 20)
            .frame(maxWidth: AppLayout.sheetFormMaxWidth)
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
            .onTapGesture {
                if isFieldFocused {
                    isFieldFocused = false
                    AppTheme.dismissKeyboard()
                }
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .background(AppTheme.canvasBackground.ignoresSafeArea())
        .navigationTitle("Đổi tên trong chat")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if showsCancel {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        if hasUnsavedChanges {
                            showsDiscardConfirm = true
                        } else {
                            dismiss()
                        }
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                    .disabled(isSaving)
                }
            } else if hasUnsavedChanges {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        showsDiscardConfirm = true
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "chevron.backward")
                                .font(.body.weight(.semibold))
                            Text("Quay lại")
                        }
                    }
                    .disabled(isSaving)
                }
            }
        }
        .navigationBarBackButtonHidden(isSaving || (!showsCancel && hasUnsavedChanges))
        .interactiveDismissDisabled(isSaving || hasUnsavedChanges)
        .confirmationDialog(
            "Bỏ thay đổi tên?",
            isPresented: $showsDiscardConfirm,
            titleVisibility: .visible
        ) {
            Button("Bỏ thay đổi", role: .destructive) {
                dismiss()
            }
            Button("Tiếp tục chỉnh sửa", role: .cancel) {}
        } message: {
            Text("Tên bạn vừa nhập chưa được lưu lại.")
        }
        .onAppear {
            isViewVisible = true
        }
        .onDisappear {
            isViewVisible = false
        }
    }

    private func save() async {
        guard canSave,
              let expectedUserID = app.session?.userID else { return }
        isFieldFocused = false
        isSaving = true
        errorMessage = nil
        defer { isSaving = false }

        let patch = UserPreferences(ai_nickname: cleanedNickname)
        do {
            try await app.updatePreferences(patch)
            guard isViewVisible, !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard isViewVisible, !Task.isCancelled else { return }
            errorMessage = error.localizedDescription
        }
    }
}

private struct QuickReportLabelEditor: View {
    let app: AppState

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dismiss) private var dismiss
    @FocusState private var isFieldFocused: Bool
    @State private var quickLabel: String
    @State private var isSaving = false
    @State private var errorMessage: String?
    @State private var isViewVisible = true
    @State private var showsDiscardConfirm = false

    init(app: AppState) {
        self.app = app
        _quickLabel = State(initialValue: app.session?.prefs.quick_report_label ?? "")
    }

    private var defaultLabel: String {
        UserPreferences().effectiveQuickReportLabel
    }

    private var cleanedLabel: String {
        quickLabel.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var previewLabel: String {
        cleanedLabel.isEmpty ? defaultLabel : cleanedLabel
    }

    private var characterCount: Int {
        cleanedLabel.unicodeScalars.count
    }

    private var isTooLong: Bool {
        characterCount > 40
    }

    private var hasUnsavedChanges: Bool {
        guard let preferences = app.session?.prefs else { return false }
        return cleanedLabel != (preferences.quick_report_label ?? "")
    }

    private var canSave: Bool {
        !isSaving && !isTooLong && hasUnsavedChanges
    }

    var body: some View {
        ScrollView {
            VStack(spacing: 22) {
                VStack(spacing: 10) {
                    Image(systemName: "shield.lefthalf.filled")
                        .font(.largeTitle.weight(.medium))
                        .foregroundStyle(AppTheme.accentText)
                        .accessibilityHidden(true)

                    VStack(spacing: 3) {
                        Text(previewLabel)
                            .font(AppTheme.title3)
                            .foregroundStyle(.primary)
                            .multilineTextAlignment(.center)
                            .lineLimit(2)
                            .contentTransition(reduceMotion ? .identity : .opacity)
                            .animation(reduceMotion ? nil : AppTheme.feedbackAnimation, value: previewLabel)

                        Text("Nút báo nhanh")
                            .font(AppTheme.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.top, 8)

                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 10) {
                        Image(systemName: "pencil")
                            .font(.subheadline.weight(.medium))
                            .foregroundStyle(isFieldFocused ? AppTheme.accentText : .secondary)
                            .accessibilityHidden(true)

                        TextField(defaultLabel, text: $quickLabel)
                            .font(AppTheme.body)
                            .textInputAutocapitalization(.sentences)
                            .submitLabel(.done)
                            .focused($isFieldFocused)
                            .onChange(of: quickLabel) { _, _ in
                                errorMessage = nil
                            }
                            .onSubmit {
                                Task { await save() }
                            }
                            .accessibilityLabel("Tên nút báo nhanh")
                            .disabled(isSaving)

                        if !quickLabel.isEmpty && !isSaving {
                            Button {
                                quickLabel = ""
                            } label: {
                                Image(systemName: "xmark.circle.fill")
                                    .font(.body)
                                    .foregroundStyle(.secondary)
                                    .frame(width: 44, height: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Xóa tên đang nhập")
                        }
                    }
                    .padding(.leading, 14)
                    .padding(.trailing, quickLabel.isEmpty ? 14 : 6)
                    .padding(.vertical, 4)
                    .frame(minHeight: 50)
                    .background(AppTheme.inputBackground, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 14, style: .continuous)
                            .strokeBorder(
                                isTooLong
                                    ? AppTheme.statusCritical
                                    : (isFieldFocused
                                        ? AppTheme.accentText
                                        : (contrast == .increased ? Color.primary.opacity(0.45) : AppTheme.cardStroke.opacity(0.7))),
                                lineWidth: (isTooLong || isFieldFocused) ? 1.5 : (contrast == .increased ? 1 : 0.5)
                            )
                            .allowsHitTesting(false)
                    }

                    HStack {
                        Text(isTooLong ? "Tối đa 40 ký tự." : "Để trống để dùng mặc định.")
                            .font(AppTheme.caption)
                            .foregroundStyle(isTooLong ? AppTheme.statusCritical : .secondary)

                        Spacer(minLength: 8)

                        Text("\(characterCount)/40")
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(isTooLong ? AppTheme.statusCritical : .secondary)
                    }
                    .padding(.horizontal, 4)
                }

                if let errorMessage {
                    NoticeBanner(
                        symbol: "exclamationmark.circle.fill",
                        tint: AppTheme.statusCritical,
                        text: errorMessage
                    )
                }

                VStack(spacing: 10) {
                    Button {
                        Task { await save() }
                    } label: {
                        HStack(spacing: 8) {
                            if isSaving {
                                ProgressView()
                                    .tint(.white)
                                    .accessibilityHidden(true)
                            }
                            Text(isSaving ? "Đang lưu…" : "Lưu tên")
                                .font(AppTheme.action)
                        }
                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                        .appButtonContentPadding()
                    }
                    .appProminentCapsuleButton(
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                    .disabled(!canSave)

                    if !cleanedLabel.isEmpty {
                        Button("Đặt lại mặc định") {
                            quickLabel = ""
                        }
                        .font(AppTheme.detailMedium)
                        .foregroundStyle(.secondary)
                        .frame(minHeight: 44)
                        .disabled(isSaving)
                    }
                }
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 20)
            .frame(maxWidth: AppLayout.sheetFormMaxWidth)
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
            .onTapGesture {
                if isFieldFocused {
                    isFieldFocused = false
                    AppTheme.dismissKeyboard()
                }
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .background(AppTheme.canvasBackground.ignoresSafeArea())
        .navigationTitle("Nút báo nhanh")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if hasUnsavedChanges {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        showsDiscardConfirm = true
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "chevron.backward")
                                .font(.body.weight(.semibold))
                            Text("Quay lại")
                        }
                    }
                    .disabled(isSaving)
                }
            }
        }
        .navigationBarBackButtonHidden(isSaving || hasUnsavedChanges)
        .interactiveDismissDisabled(isSaving || hasUnsavedChanges)
        .confirmationDialog(
            "Bỏ thay đổi tên nút?",
            isPresented: $showsDiscardConfirm,
            titleVisibility: .visible
        ) {
            Button("Bỏ thay đổi", role: .destructive) {
                dismiss()
            }
            Button("Tiếp tục chỉnh sửa", role: .cancel) {}
        } message: {
            Text("Tên nút bạn vừa nhập chưa được lưu lại.")
        }
        .onAppear {
            isViewVisible = true
        }
        .onDisappear {
            isViewVisible = false
        }
    }

    private func save() async {
        guard canSave,
              let expectedUserID = app.session?.userID else { return }
        isFieldFocused = false
        isSaving = true
        errorMessage = nil
        defer { isSaving = false }

        let patch = UserPreferences(quick_report_label: cleanedLabel)
        do {
            try await app.updatePreferences(patch)
            guard isViewVisible, !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            dismiss()
        } catch is CancellationError {
            return
        } catch {
            guard isViewVisible, !Task.isCancelled else { return }
            errorMessage = error.localizedDescription
        }
    }
}

struct SettingsSheet: View {
    var app: AppState
    var vault: EvidenceVaultStore
    @Binding var appearance: AppAppearance
    var onOpenProfile: (String?) -> Void = { _ in }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    @State private var silentVibrate = false
    @State private var isSavingSilentVibrate = false
    @State private var notificationSoundEnabled = true
    @State private var isSavingNotificationSound = false
    @State private var discreetNotifications = false
    @State private var isSavingDiscreetNotifications = false
    @State private var prefsError: String?
    @State private var notificationPrefsError: String?

    @State private var reminderEnabled = false
    @State private var reminderTime = SettingsSheet.defaultReminderTime()
    @State private var reminderStatusMessage: String?
    @State private var reminderPermissionDenied = false
    @State private var reminderTask: Task<Void, Never>?

    @State private var isUpdatingMessageNotifications = false
    @State private var messageNotificationStatusMessage: String?
    @State private var messageNotificationTask: Task<Void, Never>?

    @State private var showsSignOutConfirm = false
    @State private var isAuthenticatingProfile = false
    @State private var profileAuthTask: Task<Void, Never>?

    private static let reminderIdentifier = "keben.daily.reminder"

    private var isStudentAccount: Bool {
        app.session?.role == "student"
    }

    private var silentVibrateBinding: Binding<Bool> {
        Binding(
            get: { silentVibrate },
            set: { newValue in
                guard newValue != silentVibrate, !isSavingSilentVibrate else { return }
                let previous = silentVibrate
                silentVibrate = newValue
                Task {
                    await saveBooleanPreference(
                        rollback: { silentVibrate = previous },
                        setSaving: { isSavingSilentVibrate = $0 },
                        setError: { prefsError = $0 },
                        mutate: { $0.silent_vibrate = newValue }
                    )
                }
            }
        )
    }

    private var notificationSoundBinding: Binding<Bool> {
        Binding(
            get: { notificationSoundEnabled },
            set: { newValue in
                guard newValue != notificationSoundEnabled, !isSavingNotificationSound else { return }
                let previous = notificationSoundEnabled
                notificationSoundEnabled = newValue
                Task {
                    let saved = await saveBooleanPreference(
                        rollback: { notificationSoundEnabled = previous },
                        setSaving: { isSavingNotificationSound = $0 },
                        setError: { notificationPrefsError = $0 },
                        mutate: { $0.notification_sound_off = !newValue }
                    )
                    if saved && reminderEnabled {
                        scheduleReminderUpdate {
                            await handleReminderTimeChange(reminderTime)
                        }
                    }
                }
            }
        )
    }

    private var discreetNotificationsBinding: Binding<Bool> {
        Binding(
            get: { discreetNotifications },
            set: { newValue in
                guard newValue != discreetNotifications, !isSavingDiscreetNotifications else { return }
                let previous = discreetNotifications
                discreetNotifications = newValue
                Task {
                    await saveBooleanPreference(
                        rollback: { discreetNotifications = previous },
                        setSaving: { isSavingDiscreetNotifications = $0 },
                        setError: { notificationPrefsError = $0 },
                        mutate: { $0.discreet_notifications = newValue }
                    )
                }
            }
        )
    }

    var body: some View {
        NavigationStack {
            Form {
                appearanceSection
                if isStudentAccount {
                    preferencesSection
                    notificationsSection
                    vaultSecuritySection
                }
                accountSection
                signOutSection
            }
            .scrollContentBackground(.hidden)
            .scrollDismissesKeyboard(.interactively)
            .background(AppTheme.surfaceBackground.ignoresSafeArea())
            .navigationTitle("Cài đặt")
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
        .task {
            guard isStudentAccount else { return }
            let prefs = app.session?.prefs
            silentVibrate = prefs?.isSilentVibrateEnabled ?? false
            notificationSoundEnabled = prefs?.isNotificationSoundEnabled ?? true
            discreetNotifications = prefs?.isDiscreetNotificationsEnabled ?? false
            await app.notifications.refreshAuthorizationState(for: app.session?.userID)
            await syncReminderFromPendingNotifications()
        }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase != .active {
                return
            }
            guard isStudentAccount else { return }
            Task {
                await app.notifications.refreshAuthorizationState(for: app.session?.userID)
                if !app.notifications.isPermissionDenied {
                    messageNotificationStatusMessage = nil
                }
                await syncReminderFromPendingNotifications()
            }
        }
        .onDisappear {
            reminderTask?.cancel()
            reminderTask = nil
            messageNotificationTask?.cancel()
            messageNotificationTask = nil
            profileAuthTask?.cancel()
            profileAuthTask = nil
            isAuthenticatingProfile = false
        }
        .confirmationDialog(
            "Đăng xuất khỏi Kề Bên?",
            isPresented: $showsSignOutConfirm,
            titleVisibility: .visible
        ) {
            Button("Đăng xuất", role: .destructive) {
                vault.lock()
                app.signOut()
                dismiss()
            }
            Button("Hủy", role: .cancel) {}
        } message: {
            Text("Két trên máy vẫn được giữ và khóa lại.")
        }
    }

    private var appearanceSection: some View {
        Section("Giao diện") {
            Picker("Giao diện", selection: $appearance) {
                ForEach(AppAppearance.allCases, id: \.self) { option in
                    Text(option.shortTitle)
                        .accessibilityLabel(option.accessibilityName)
                        .tag(option)
                }
            }
            .pickerStyle(.segmented)
        }
    }

    private var preferencesSection: some View {
        Section("Tùy chọn") {
            NavigationLink {
                QuickReportLabelEditor(app: app)
            } label: {
                LabeledContent(
                    "Nút báo nhanh",
                    value: app.session?.prefs.effectiveQuickReportLabel ?? UserPreferences().effectiveQuickReportLabel
                )
            }

            Toggle("Tắt rung khẩn cấp", isOn: silentVibrateBinding)
                .disabled(isSavingSilentVibrate)

            if let prefsError {
                Text(prefsError)
                    .font(AppTheme.detail)
                    .foregroundStyle(AppTheme.statusCritical)
            }
        }
    }

    private var notificationsSection: some View {
        let permissionDenied = reminderPermissionDenied || app.notifications.isPermissionDenied
        let statusMessage = messageNotificationStatusMessage ?? reminderStatusMessage

        return Section {
            Toggle("Thông báo tin nhắn", isOn: messageNotificationsBinding)
                .disabled(isUpdatingMessageNotifications)

            Toggle("Âm thanh", isOn: notificationSoundBinding)
                .disabled(isSavingNotificationSound)

            Toggle("Ẩn nội dung thông báo", isOn: discreetNotificationsBinding)
                .disabled(isSavingDiscreetNotifications)

            if notificationSoundEnabled {
                Button("Nghe thử âm") {
                    NotificationSoundPlayer.shared.play(.inAppNotify, force: true)
                }
            }

            Toggle("Nhắc mỗi ngày", isOn: reminderEnabledBinding)

            if reminderEnabled {
                DatePicker(
                    "Giờ nhắc",
                    selection: reminderTimeBinding,
                    displayedComponents: .hourAndMinute
                )
            }

            if let notificationPrefsError {
                Text(notificationPrefsError)
                    .font(AppTheme.detail)
                    .foregroundStyle(AppTheme.statusCritical)
            }

            if let statusMessage {
                Text(statusMessage)
                    .font(AppTheme.detail)
                    .foregroundStyle(permissionDenied ? AppTheme.statusWarning : .secondary)
            } else if permissionDenied {
                Text("Quyền thông báo đang tắt. Bật lại trong Cài đặt iOS.")
                    .font(AppTheme.detail)
                    .foregroundStyle(AppTheme.statusWarning)
            }

            if permissionDenied {
                Button("Mở Cài đặt iOS") {
                    if let url = URL(string: UIApplication.openSettingsURLString) {
                        openURL(url)
                    }
                }
            }
        } header: {
            Text("Thông báo")
        } footer: {
            Text("Ẩn tên và nội dung tin nhắn trên màn hình khóa. Phản hồi hỗ trợ luôn được giữ kín.")
        }
    }

    private var hasSharedPasscode: Bool {
        (app.session?.hasPasscode ?? false) || vault.hasSharedPasscode
    }

    private var vaultSecuritySection: some View {
        Section {
            NavigationLink {
                PasscodeSheet(
                    app: app,
                    vault: vault,
                    mode: hasSharedPasscode ? .change : .setup,
                    isEmbeddedInNavigationStack: true
                )
            } label: {
                LabeledContent(
                    "Mã khóa 4 số",
                    value: hasSharedPasscode ? "Đã bật" : "Chưa đặt"
                )
            }

            NavigationLink {
                VaultPINSettingsView(vault: vault)
            } label: {
                LabeledContent(
                    "Mã PIN Két",
                    value: vault.hasPIN ? "Đã bật" : "Chưa đặt"
                )
            }

            if vault.isUnlocked {
                Button("Khóa Két ngay") {
                    vault.lock()
                }
            }
        } header: {
            Text("Bảo mật")
        } footer: {
            Text("Mã 4 số dùng cho Hồ sơ, Lịch sử và Bạn bè. Két dùng sinh trắc học hoặc PIN riêng.")
        }
    }

    private var messageNotificationsBinding: Binding<Bool> {
        Binding(
            get: { app.notifications.isEnabled },
            set: { newValue in
                guard newValue != app.notifications.isEnabled, !isUpdatingMessageNotifications else { return }
                messageNotificationTask?.cancel()
                messageNotificationTask = Task {
                    await handleMessageNotificationsToggle(newValue)
                }
            }
        )
    }

    private var reminderEnabledBinding: Binding<Bool> {
        Binding(
            get: { reminderEnabled },
            set: { newValue in
                guard newValue != reminderEnabled else { return }
                reminderEnabled = newValue
                scheduleReminderUpdate {
                    await handleReminderToggle(newValue)
                }
            }
        )
    }

    private var reminderTimeBinding: Binding<Date> {
        Binding(
            get: { reminderTime },
            set: { newDate in
                guard newDate != reminderTime else { return }
                reminderTime = newDate
                scheduleReminderUpdate {
                    await handleReminderTimeChange(newDate)
                }
            }
        )
    }

    private func scheduleReminderUpdate(_ operation: @escaping @MainActor () async -> Void) {
        let previousTask = reminderTask
        previousTask?.cancel()
        reminderTask = Task {
            _ = await previousTask?.value
            guard !Task.isCancelled else { return }
            await operation()
        }
    }

    private var accountSection: some View {
        Section("Tài khoản") {
            if let auth = app.session {
                if isStudentAccount {
                    Button {
                        handleOpenProfile()
                    } label: {
                        HStack(spacing: 8) {
                            if dynamicTypeSize.isAccessibilitySize {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Tên")
                                        .font(AppTheme.detail)
                                        .foregroundStyle(.secondary)
                                    Text(auth.displayName)
                                        .font(AppTheme.body)
                                        .foregroundStyle(.primary)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                                Spacer(minLength: 8)
                            } else {
                                Text("Tên")
                                    .font(AppTheme.body)
                                    .foregroundStyle(.primary)
                                Spacer(minLength: 8)
                                Text(auth.displayName)
                                    .font(AppTheme.body)
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                            }
                            if isAuthenticatingProfile {
                                ProgressView()
                                    .controlSize(.small)
                                    .accessibilityHidden(true)
                            } else if !app.isPasscodeUnlocked {
                                Image(systemName: "lock.fill")
                                    .font(.caption.weight(.semibold))
                                    .foregroundStyle(.secondary)
                                    .accessibilityHidden(true)
                            }
                            Image(systemName: "chevron.right")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(.tertiary)
                                .accessibilityHidden(true)
                        }
                        .frame(minHeight: AppLayout.minTouchTarget)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isAuthenticatingProfile)
                    .accessibilityLabel(
                        app.isPasscodeUnlocked
                            ? "Tên: \(auth.displayName). Mở hồ sơ của bạn"
                            : "Tên: \(auth.displayName). Đang khóa, mở khóa để xem hồ sơ của bạn"
                    )
                } else {
                    LabeledContent("Tên", value: auth.displayName)
                }

                if !isStudentAccount {
                    LabeledContent("Vai trò", value: CaseTextFormat.roleDisplayName(auth.role))
                }
            }
        }
    }

    private func handleOpenProfile() {
        guard !isAuthenticatingProfile else { return }
        if app.isPasscodeUnlocked {
            onOpenProfile(nil)
            return
        }
        if hasSharedPasscode && vault.canUseBiometrics {
            let expectedUserID = app.session?.userID
            isAuthenticatingProfile = true
            profileAuthTask?.cancel()
            profileAuthTask = Task {
                let result = await vault.authenticateBiometrics(
                    reason: "Mở khóa Hồ sơ của bạn."
                )
                isAuthenticatingProfile = false
                guard !Task.isCancelled,
                      scenePhase != .background,
                      app.session?.userID == expectedUserID,
                      isStudentAccount else {
                    return
                }
                switch result {
                case .unlocked:
                    app.unlockPasscodeSession()
                    onOpenProfile(nil)
                case .cancelled:
                    return
                case .unavailable(let message), .failed(let message):
                    AccessibilityNotification.Announcement(message).post()
                    onOpenProfile(message)
                }
            }
            return
        }
        onOpenProfile(nil)
    }

    private var signOutSection: some View {
        Section {
            Button("Đăng xuất", role: .destructive) {
                showsSignOutConfirm = true
            }
        }
    }

    @discardableResult
    private func saveBooleanPreference(
        rollback: @MainActor () -> Void,
        setSaving: @MainActor (Bool) -> Void,
        setError: @MainActor (String?) -> Void,
        mutate: (inout UserPreferences) -> Void
    ) async -> Bool {
        let expectedUserID = app.session?.userID
        setSaving(true)
        setError(nil)
        defer { setSaving(false) }

        var updatedPrefs = UserPreferences()
        mutate(&updatedPrefs)

        do {
            _ = try await app.updatePreferences(updatedPrefs)
            return app.session?.userID == expectedUserID
        } catch {
            guard app.session?.userID == expectedUserID else { return false }
            rollback()
            let message = error.localizedDescription
            setError(message)
            AccessibilityNotification.Announcement(message).post()
            return false
        }
    }

    private func handleMessageNotificationsToggle(_ enabled: Bool) async {
        isUpdatingMessageNotifications = true
        messageNotificationStatusMessage = nil
        reminderStatusMessage = nil
        defer { isUpdatingMessageNotifications = false }

        let result = await app.notifications.setUserEnabled(
            enabled,
            for: app.session,
            api: app.api
        )
        guard !Task.isCancelled else { return }
        switch result {
        case .enabled:
            messageNotificationStatusMessage = "Đã bật thông báo tin nhắn."
        case .disabled:
            messageNotificationStatusMessage = "Đã tắt thông báo tin nhắn."
        case .permissionDenied:
            messageNotificationStatusMessage = "Quyền thông báo đang tắt. Bạn có thể bật lại trong Cài đặt iOS."
        }
    }

    private func syncReminderFromPendingNotifications() async {
        let state = await Self.readScheduledReminderState(identifier: Self.reminderIdentifier)
        let authorized = await Self.isNotificationAuthorized()
        guard !Task.isCancelled else { return }
        if state.enabled && !authorized {
            await Self.cancelReminder(identifier: Self.reminderIdentifier)
            guard !Task.isCancelled else { return }
            reminderEnabled = false
            reminderPermissionDenied = true
            reminderStatusMessage = "Quyền thông báo đang tắt. Bạn có thể bật lại trong Cài đặt iOS."
            return
        }
        reminderEnabled = state.enabled
        if authorized && reminderPermissionDenied {
            reminderPermissionDenied = false
            reminderStatusMessage = nil
        }
        if let hour = state.hour, let minute = state.minute,
           let date = Calendar.current.date(bySettingHour: hour, minute: minute, second: 0, of: Date()) {
            reminderTime = date
            if state.enabled && authorized && state.hasSound != notificationSoundEnabled {
                _ = await Self.scheduleDiscreetReminder(
                    identifier: Self.reminderIdentifier,
                    hour: hour,
                    minute: minute,
                    soundEnabled: notificationSoundEnabled
                )
            }
        }
    }

    private func handleReminderToggle(_ enabled: Bool) async {
        messageNotificationStatusMessage = nil
        reminderStatusMessage = nil
        reminderPermissionDenied = false

        if !enabled {
            await Self.cancelReminder(identifier: Self.reminderIdentifier)
            guard !Task.isCancelled else { return }
            reminderStatusMessage = "Đã tắt nhắc nhở hằng ngày."
            return
        }

        let granted = await Self.requestNotificationAuthorization()
        guard !Task.isCancelled else { return }
        guard granted else {
            reminderEnabled = false
            reminderPermissionDenied = true
            reminderStatusMessage = "Quyền thông báo đang tắt. Bạn có thể bật lại trong Cài đặt iOS."
            return
        }
        guard reminderEnabled else { return }

        await scheduleDailyReminder(at: reminderTime)
    }

    private func handleReminderTimeChange(_ newDate: Date) async {
        guard reminderEnabled, !Task.isCancelled else { return }
        messageNotificationStatusMessage = nil
        let authorized = await Self.isNotificationAuthorized()
        guard !Task.isCancelled else { return }
        guard authorized else {
            await Self.cancelReminder(identifier: Self.reminderIdentifier)
            guard !Task.isCancelled else { return }
            reminderEnabled = false
            reminderPermissionDenied = true
            reminderStatusMessage = "Quyền thông báo đang tắt. Bạn có thể bật lại trong Cài đặt iOS."
            return
        }
        reminderPermissionDenied = false
        await scheduleDailyReminder(at: newDate)
    }

    private func scheduleDailyReminder(at date: Date) async {
        guard !Task.isCancelled else { return }
        let components = Calendar.current.dateComponents([.hour, .minute], from: date)
        let hour = components.hour ?? 20
        let minute = components.minute ?? 0

        let scheduled = await Self.scheduleDiscreetReminder(
            identifier: Self.reminderIdentifier,
            hour: hour,
            minute: minute,
            soundEnabled: notificationSoundEnabled
        )
        guard !Task.isCancelled else { return }
        if !reminderEnabled {
            await Self.cancelReminder(identifier: Self.reminderIdentifier)
            return
        }
        if scheduled {
            reminderStatusMessage = String(format: "Đã đặt nhắc lúc %02d:%02d mỗi ngày.", hour, minute)
        } else {
            reminderEnabled = false
            reminderStatusMessage = "Không thể đặt lịch nhắc nhở lúc này."
        }
    }

    private static func defaultReminderTime() -> Date {
        Calendar.current.date(bySettingHour: 20, minute: 0, second: 0, of: Date()) ?? Date()
    }

    nonisolated private static func readScheduledReminderState(
        identifier: String
    ) async -> (enabled: Bool, hour: Int?, minute: Int?, hasSound: Bool) {
        let center = UNUserNotificationCenter.current()
        let requests = await center.pendingNotificationRequests()
        guard let existing = requests.first(where: { $0.identifier == identifier }),
              let trigger = existing.trigger as? UNCalendarNotificationTrigger else {
            return (false, nil, nil, false)
        }
        return (true, trigger.dateComponents.hour, trigger.dateComponents.minute, existing.content.sound != nil)
    }

    nonisolated private static func isNotificationAuthorized() async -> Bool {
        await MessageNotificationCenter.isAuthorized()
    }

    nonisolated private static func requestNotificationAuthorization() async -> Bool {
        await MessageNotificationCenter.requestAuthorization()
    }

    nonisolated private static func cancelReminder(identifier: String) async {
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [identifier])
    }

    nonisolated private static func scheduleDiscreetReminder(
        identifier: String,
        hour: Int,
        minute: Int,
        soundEnabled: Bool
    ) async -> Bool {
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [identifier])

        let content = UNMutableNotificationContent()
        content.title = "Một phút cho riêng mình"
        content.body = "Dành một nhịp thở nhẹ cho hôm nay."
        content.sound = soundEnabled ? .default : nil

        var dateComponents = DateComponents()
        dateComponents.hour = hour
        dateComponents.minute = minute

        let trigger = UNCalendarNotificationTrigger(dateMatching: dateComponents, repeats: true)
        let request = UNNotificationRequest(identifier: identifier, content: content, trigger: trigger)

        do {
            try await center.add(request)
            return true
        } catch {
            return false
        }
    }
}

enum VaultPINSceneTransitionAction: Equatable {
    case clearAndCancel
    case dismissKeyboard
    case refreshLockout
    case preserveBiometricFlow

    static func action(
        for newPhase: ScenePhase,
        isAuthenticatingVault: Bool
    ) -> VaultPINSceneTransitionAction {
        switch newPhase {
        case .background:
            return .clearAndCancel
        case .inactive:
            return isAuthenticatingVault ? .preserveBiometricFlow : .dismissKeyboard
        case .active:
            return .refreshLockout
        @unknown default:
            return .clearAndCancel
        }
    }
}

private struct VaultPINSettingsView: View {
    private enum PINField: Hashable {
        case currentPIN
        case newPIN
        case confirmPIN
    }

    var vault: EvidenceVaultStore

    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var focusedField: PINField?

    @State private var currentPIN = ""
    @State private var newPIN = ""
    @State private var confirmPIN = ""
    @State private var pinMessage: String?
    @State private var pinError: String?
    @State private var isAuthenticatingVault = false
    @State private var isSavingPIN = false
    @State private var isVerifyingRemoval = false
    @State private var isRemovingPIN = false
    @State private var pinErrorPulse = 0
    @State private var pinSuccessPulse = 0
    @State private var pinLockoutNotice: RateLimitCooldownNotice?
    @State private var pinLockoutTask: Task<Void, Never>?
    @State private var showsRemovePINConfirm = false
    @State private var verifiedRemovalToken: VerifiedPINRemovalToken?
    @State private var biometricAuthTask: Task<Void, Never>?
    @State private var savePINTask: Task<Void, Never>?
    @State private var verifyRemovalTask: Task<Void, Never>?
    @State private var removePINTask: Task<Void, Never>?

    private var isMutatingPIN: Bool {
        isSavingPIN || isVerifyingRemoval || isRemovingPIN
    }

    private var requiresBiometricUnlockToSetPIN: Bool {
        !vault.hasPIN && vault.canUseBiometrics && !vault.isUnlocked
    }

    private var isBlockedByExistingProtectedVault: Bool {
        !vault.hasPIN && !vault.canUseBiometrics && !vault.isUnlocked && vault.hasExistingVaultData
    }

    var body: some View {
        Form {
            Section {
                if isBlockedByExistingProtectedVault {
                    NoticeBanner(
                        symbol: "lock.shield.fill",
                        tint: AppTheme.statusWarning,
                        text: "Két có dữ liệu đang khóa. Bật lại sinh trắc học trong Cài đặt thiết bị để mở.",
                        embeddedInForm: true
                    )

                    Button("Mở Cài đặt") {
                        if let url = URL(string: UIApplication.openSettingsURLString) {
                            openURL(url)
                        }
                    }
                } else if requiresBiometricUnlockToSetPIN {
                    Text("Xác thực \(vault.biometryLabel) trước khi đặt mã PIN.")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                    Button {
                        startAuthenticateVaultForPINSetup()
                    } label: {
                        HStack(spacing: 8) {
                            if isAuthenticatingVault {
                                ProgressView()
                                    .accessibilityHidden(true)
                            } else {
                                Image(systemName: vault.biometrySymbol)
                                    .accessibilityHidden(true)
                            }
                            Text("Mở khóa bằng \(vault.biometryLabel)")
                        }
                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    }
                    .disabled(isAuthenticatingVault)
                } else {
                    if vault.hasPIN {
                        SecureField("Mã PIN hiện tại", text: $currentPIN)
                            .keyboardType(.numberPad)
                            .textContentType(.password)
                            .focused($focusedField, equals: .currentPIN)
                            .disabled(isAuthenticatingVault || isMutatingPIN || pinLockoutNotice != nil)
                            .onChange(of: currentPIN) { _, newValue in
                                let digitsOnly = Self.digitsOnly(newValue)
                                if digitsOnly != newValue {
                                    currentPIN = digitsOnly
                                }
                                if pinError != nil { pinError = nil }
                                if verifiedRemovalToken != nil {
                                    verifiedRemovalToken = nil
                                    vault.invalidatePendingPINRemoval()
                                }
                            }
                    }

                    SecureField("Mã PIN mới (4–12 số)", text: $newPIN)
                        .keyboardType(.numberPad)
                        .textContentType(.newPassword)
                        .focused($focusedField, equals: .newPIN)
                        .disabled(isAuthenticatingVault || isMutatingPIN || pinLockoutNotice != nil)
                        .onChange(of: newPIN) { _, newValue in
                            let digitsOnly = Self.digitsOnly(newValue)
                            if digitsOnly != newValue {
                                newPIN = digitsOnly
                            }
                            if pinError != nil { pinError = nil }
                        }

                    SecureField("Nhập lại mã PIN", text: $confirmPIN)
                        .keyboardType(.numberPad)
                        .textContentType(.newPassword)
                        .focused($focusedField, equals: .confirmPIN)
                        .disabled(isAuthenticatingVault || isMutatingPIN || pinLockoutNotice != nil)
                        .onChange(of: confirmPIN) { _, newValue in
                            let digitsOnly = Self.digitsOnly(newValue)
                            if digitsOnly != newValue {
                                confirmPIN = digitsOnly
                            }
                            if pinError != nil { pinError = nil }
                        }

                    Button(isSavingPIN ? "Đang lưu…" : (vault.hasPIN ? "Cập nhật PIN" : "Đặt mã PIN")) {
                        focusedField = nil
                        startSaveVaultPIN()
                    }
                    .disabled(
                        isAuthenticatingVault
                            || isMutatingPIN
                            || pinLockoutNotice != nil
                            || (vault.hasPIN && currentPIN.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                            || newPIN.count < 4
                            || confirmPIN != newPIN
                    )

                    if !newPIN.isEmpty && newPIN.count < 4 {
                        Text("Cần ít nhất 4 số (\(newPIN.count)/12).")
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                    } else if !confirmPIN.isEmpty && confirmPIN != newPIN {
                        Label("Mã PIN chưa khớp.", systemImage: "info.circle")
                            .font(AppTheme.caption)
                            .foregroundStyle(AppTheme.statusWarning)
                    }
                }

                if let pinLockoutNotice {
                    RateLimitCountdownBanner(
                        notice: pinLockoutNotice,
                        retryAccessibilityVerb: "thử lại"
                    )
                }

                if let pinMessage {
                    Label(pinMessage, systemImage: "checkmark.circle.fill")
                        .font(AppTheme.detail)
                        .foregroundStyle(AppTheme.statusPositive)
                }

                if pinLockoutNotice == nil, let pinError {
                    Label(pinError, systemImage: "exclamationmark.triangle.fill")
                        .font(AppTheme.detail)
                        .foregroundStyle(AppTheme.statusCritical)
                }
            } footer: {
                Text("Mã PIN gồm 4–12 số, chỉ lưu trên máy này.")
            }

            if vault.hasPIN {
                Section {
                    if vault.canUseBiometrics {
                        Button(
                            isVerifyingRemoval ? "Đang kiểm tra…" : (isRemovingPIN ? "Đang xóa…" : "Xóa mã PIN"),
                            role: .destructive
                        ) {
                            focusedField = nil
                            let candidate = currentPIN
                            guard !isMutatingPIN, pinLockoutNotice == nil else { return }
                            verifyRemovalTask?.cancel()
                            isVerifyingRemoval = true
                            verifyRemovalTask = Task {
                                defer {
                                    isVerifyingRemoval = false
                                    verifyRemovalTask = nil
                                }
                                do {
                                    let token = try await vault.verifyPINForRemovalAsync(candidate)
                                    guard !Task.isCancelled else {
                                        vault.invalidatePendingPINRemoval()
                                        return
                                    }
                                    verifiedRemovalToken = token
                                    pinError = nil
                                    cancelPINLockoutCountdown()
                                    showsRemovePINConfirm = true
                                } catch is CancellationError {
                                    verifiedRemovalToken = nil
                                } catch VaultError.pinLockedOut(let retryAfterSeconds) {
                                    guard !Task.isCancelled else { return }
                                    verifiedRemovalToken = nil
                                    startPINLockoutCountdown(seconds: retryAfterSeconds)
                                    pinMessage = nil
                                    pinErrorPulse += 1
                                    AccessibilityNotification.Announcement(
                                        VaultError.pinLockedOut(retryAfterSeconds: retryAfterSeconds).localizedDescription
                                    ).post()
                                } catch VaultError.invalidCurrentPIN {
                                    guard !Task.isCancelled else { return }
                                    verifiedRemovalToken = nil
                                    let message = "Nhập đúng mã PIN hiện tại trước khi xóa."
                                    pinError = message
                                    pinMessage = nil
                                    pinErrorPulse += 1
                                    AccessibilityNotification.Announcement(message).post()
                                } catch {
                                    guard !Task.isCancelled else { return }
                                    verifiedRemovalToken = nil
                                    let message = error.localizedDescription
                                    pinError = message
                                    pinMessage = nil
                                    pinErrorPulse += 1
                                    AccessibilityNotification.Announcement(message).post()
                                }
                            }
                        }
                        .disabled(
                            isMutatingPIN
                                || pinLockoutNotice != nil
                                || currentPIN.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                        )
                    } else {
                        Text("Máy chưa bật sinh trắc học nên cần giữ mã PIN.")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                } footer: {
                    if vault.canUseBiometrics {
                        Text("Nhập PIN hiện tại phía trên để xóa. Két sẽ mở bằng \(vault.biometryLabel).")
                    }
                }
            }
        }
        .scrollContentBackground(.hidden)
        .scrollDismissesKeyboard(.interactively)
        .background(AppTheme.surfaceBackground.ignoresSafeArea())
        .navigationTitle(vault.hasPIN ? "Mã PIN Két" : "Đặt mã PIN Két")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button("Xong") {
                    focusedField = nil
                    AppTheme.dismissKeyboard()
                }
            }
        }
        .onAppear {
            syncPINLockoutCountdown()
        }
        .onChange(of: scenePhase) { _, newPhase in
            switch VaultPINSceneTransitionAction.action(
                for: newPhase,
                isAuthenticatingVault: isAuthenticatingVault
            ) {
            case .clearAndCancel:
                cancelActiveTasks()
                clearSensitiveInputs()
            case .dismissKeyboard:
                focusedField = nil
            case .refreshLockout:
                syncPINLockoutCountdown()
            case .preserveBiometricFlow:
                break
            }
        }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                cancelActiveTasks()
                clearSensitiveInputs()
            }
        }
        .navigationBarBackButtonHidden(isMutatingPIN)
        .interactiveDismissDisabled(isMutatingPIN)
        .sensoryFeedback(.error, trigger: pinErrorPulse)
        .sensoryFeedback(.success, trigger: pinSuccessPulse)
        .confirmationDialog(
            "Xóa mã PIN Két?",
            isPresented: $showsRemovePINConfirm,
            titleVisibility: .visible
        ) {
            Button("Xóa mã PIN", role: .destructive) {
                startRemoveVaultPIN()
            }
            Button("Hủy", role: .cancel) {
                verifiedRemovalToken = nil
                vault.invalidatePendingPINRemoval()
            }
        } message: {
            Text("Két sẽ chuyển sang mở khóa bằng \(vault.biometryLabel).")
        }
        .onDisappear {
            cancelPINLockoutCountdown()
            cancelActiveTasks()
            if verifiedRemovalToken != nil {
                verifiedRemovalToken = nil
                vault.invalidatePendingPINRemoval()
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
        pinError = nil
        pinLockoutTask?.cancel()
        pinLockoutTask = Task {
            let wait = max(0.2, merged.expiresAt.timeIntervalSinceNow + 0.05)
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled else { return }
            _ = vault.pinLockoutRemainingSeconds
            pinLockoutNotice = nil
            pinLockoutTask = nil
        }
    }

    private func cancelPINLockoutCountdown() {
        pinLockoutTask?.cancel()
        pinLockoutTask = nil
        pinLockoutNotice = nil
    }

    private static func digitsOnly(_ raw: String) -> String {
        String(raw.unicodeScalars.filter { $0.value >= 48 && $0.value <= 57 }.prefix(12))
    }

    private func cancelActiveTasks() {
        biometricAuthTask?.cancel()
        savePINTask?.cancel()
        verifyRemovalTask?.cancel()
        removePINTask?.cancel()
    }

    private func clearSensitiveInputs() {
        currentPIN = ""
        newPIN = ""
        confirmPIN = ""
        focusedField = nil
        showsRemovePINConfirm = false
        verifiedRemovalToken = nil
        vault.invalidatePendingPINRemoval()
    }

    private func startAuthenticateVaultForPINSetup() {
        guard !isAuthenticatingVault, biometricAuthTask == nil else { return }
        isAuthenticatingVault = true
        biometricAuthTask = Task {
            defer {
                isAuthenticatingVault = false
                biometricAuthTask = nil
            }
            await authenticateVaultForPINSetup()
        }
    }

    private func startSaveVaultPIN() {
        guard !isAuthenticatingVault,
              !isMutatingPIN,
              savePINTask == nil,
              !isBlockedByExistingProtectedVault,
              pinLockoutNotice == nil else {
            return
        }
        savePINTask = Task {
            defer { savePINTask = nil }
            await saveVaultPIN()
        }
    }

    private func startRemoveVaultPIN() {
        guard !isMutatingPIN, removePINTask == nil else { return }
        removePINTask = Task {
            defer { removePINTask = nil }
            await removeVaultPIN()
        }
    }

    private func authenticateVaultForPINSetup() async {
        pinMessage = nil
        pinError = nil

        let result = await vault.unlockWithBiometrics(
            reason: "Xác thực sinh trắc học để đặt mã PIN cho Két bằng chứng."
        )
        guard !Task.isCancelled else { return }
        switch result {
        case .unlocked:
            pinMessage = "Đã mở khóa Két. Bạn có thể đặt mã PIN mới."
        case .cancelled:
            pinError = "Đã hủy xác thực \(vault.biometryLabel)."
        case .unavailable(let message), .failed(let message):
            pinError = message
        }
    }

    private func saveVaultPIN() async {
        guard !isMutatingPIN, !isBlockedByExistingProtectedVault, pinLockoutNotice == nil else { return }
        pinMessage = nil
        pinError = nil
        let cleanPIN = newPIN.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanConfirm = confirmPIN.trimmingCharacters(in: .whitespacesAndNewlines)

        guard cleanPIN.count >= 4,
              cleanPIN.count <= 12,
              cleanPIN.unicodeScalars.allSatisfy({ $0.value >= 48 && $0.value <= 57 }) else {
            let message = "Mã PIN cần từ 4 đến 12 chữ số."
            pinError = message
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            return
        }
        guard cleanPIN == cleanConfirm else {
            let message = "Hai lần nhập mã PIN chưa khớp."
            pinError = message
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            return
        }

        if requiresBiometricUnlockToSetPIN {
            isAuthenticatingVault = true
            let result = await vault.unlockWithBiometrics(
                reason: "Xác thực sinh trắc học để đặt mã PIN cho Két bằng chứng."
            )
            isAuthenticatingVault = false
            guard !Task.isCancelled else { return }
            switch result {
            case .unlocked:
                break
            case .cancelled:
                let message = "Cần xác thực \(vault.biometryLabel) trước khi đặt mã PIN Két."
                pinError = message
                pinErrorPulse += 1
                AccessibilityNotification.Announcement(message).post()
                return
            case .unavailable(let message), .failed(let message):
                pinError = message
                pinErrorPulse += 1
                AccessibilityNotification.Announcement(message).post()
                return
            }
            guard vault.isUnlocked else {
                let message = "Không thể mở khóa Két bằng sinh trắc học."
                pinError = message
                pinErrorPulse += 1
                AccessibilityNotification.Announcement(message).post()
                return
            }
        }

        isSavingPIN = true
        defer { isSavingPIN = false }
        let existingPIN = vault.hasPIN ? currentPIN : nil
        do {
            try await vault.configurePINFromSettingsAsync(
                currentPIN: existingPIN,
                newPIN: cleanPIN
            )
            guard !Task.isCancelled else { return }
            clearSensitiveInputs()
            cancelPINLockoutCountdown()
            let message = "Đã lưu mã PIN cho Két bằng chứng."
            pinMessage = message
            pinSuccessPulse += 1
            AccessibilityNotification.Announcement(message).post()
        } catch is CancellationError {
            return
        } catch VaultError.pinLockedOut(let retryAfterSeconds) {
            guard !Task.isCancelled else { return }
            startPINLockoutCountdown(seconds: retryAfterSeconds)
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(
                VaultError.pinLockedOut(retryAfterSeconds: retryAfterSeconds).localizedDescription
            ).post()
        } catch {
            guard !Task.isCancelled else { return }
            let message = error.localizedDescription
            pinError = message
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func removeVaultPIN() async {
        guard !isMutatingPIN else { return }
        pinMessage = nil
        pinError = nil
        guard vault.canUseBiometrics else {
            let message = "Thiết bị chưa bật sinh trắc học nên không thể xóa mã PIN Két."
            pinError = message
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
            return
        }
        isRemovingPIN = true
        defer { isRemovingPIN = false }
        let pendingToken = verifiedRemovalToken
        verifiedRemovalToken = nil
        do {
            if let pendingToken {
                guard !Task.isCancelled else {
                    vault.invalidatePendingPINRemoval()
                    return
                }
                try vault.completePINRemoval(using: pendingToken)
            } else {
                try await vault.removePINAsync(verifying: currentPIN)
            }
            guard !Task.isCancelled else { return }
            clearSensitiveInputs()
            cancelPINLockoutCountdown()
            let message = "Đã xóa mã PIN Két."
            pinMessage = message
            pinSuccessPulse += 1
            AccessibilityNotification.Announcement(message).post()
        } catch is CancellationError {
            return
        } catch VaultError.pinLockedOut(let retryAfterSeconds) {
            guard !Task.isCancelled else { return }
            startPINLockoutCountdown(seconds: retryAfterSeconds)
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(
                VaultError.pinLockedOut(retryAfterSeconds: retryAfterSeconds).localizedDescription
            ).post()
        } catch {
            guard !Task.isCancelled else { return }
            let message = error.localizedDescription
            pinError = message
            pinErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }
}

enum PasscodeSheetMode: Sendable {
    case unlock
    case setup
    case change
}

struct PasscodeSheet: View {
    private enum Step {
        case unlock
        case current
        case create
        case confirm
    }

    var app: AppState
    var vault: EvidenceVaultStore
    let mode: PasscodeSheetMode
    var reason: String = "Nhập mã 4 số để tiếp tục."
    var biometricReason: String = "Mở khóa thông tin riêng tư trên thiết bị."
    var isEmbeddedInNavigationStack: Bool = false
    var onUnlocked: () -> Void = {}

    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorSchemeContrast) private var contrast
    @FocusState private var isKeypadFocused: Bool

    @State private var step: Step
    @State private var digits = ""
    @State private var currentPasscode = ""
    @State private var draftPasscode = ""
    @State private var isSubmitting = false
    @State private var isAuthenticatingBiometrics = false
    @State private var activeAuthTask: Task<Void, Never>?
    @State private var authGeneration = 0
    @State private var isViewActive = true
    @State private var errorMessage: String?
    @State private var showsForgotPasscodeAlert = false
    @State private var shakeTrigger = 0
    @State private var tapFeedbackTrigger = 0
    @State private var errorFeedbackTrigger = 0
    @State private var successFeedbackTrigger = 0

    private static let passcodeLength = 4
    private static let keypadRows: [[String]] = [
        ["1", "2", "3"],
        ["4", "5", "6"],
        ["7", "8", "9"]
    ]

    init(
        app: AppState,
        vault: EvidenceVaultStore,
        mode: PasscodeSheetMode,
        reason: String = "Nhập mã 4 số để tiếp tục.",
        biometricReason: String = "Mở khóa thông tin riêng tư trên thiết bị.",
        initialErrorMessage: String? = nil,
        isEmbeddedInNavigationStack: Bool = false,
        onUnlocked: @escaping () -> Void = {}
    ) {
        self.app = app
        self.vault = vault
        self.mode = mode
        self.reason = reason
        self.biometricReason = biometricReason
        self.isEmbeddedInNavigationStack = isEmbeddedInNavigationStack
        self.onUnlocked = onUnlocked
        _errorMessage = State(initialValue: initialErrorMessage)
        switch mode {
        case .unlock:
            _step = State(initialValue: .unlock)
        case .setup:
            _step = State(initialValue: .create)
        case .change:
            _step = State(initialValue: .current)
        }
    }

    private var initialStep: Step {
        switch mode {
        case .unlock: .unlock
        case .setup: .create
        case .change: .current
        }
    }

    private var headerTitle: String {
        switch step {
        case .unlock:
            return "Nhập mã khóa"
        case .current:
            return "Mã khóa hiện tại"
        case .create:
            return "Tạo mã 4 số"
        case .confirm:
            return "Nhập lại mã khóa"
        }
    }

    private var headerSubtitle: String {
        switch step {
        case .unlock:
            return reason
        case .current:
            return "Nhập mã 4 số đang dùng."
        case .create:
            return "Dùng cho Hồ sơ, Lịch sử và Bạn bè."
        case .confirm:
            return "Xác nhận mã vừa nhập."
        }
    }

    private var stepIndicatorText: String? {
        switch mode {
        case .unlock:
            return nil
        case .setup:
            switch step {
            case .create: return "Bước 1/2"
            case .confirm: return "Bước 2/2"
            default: return nil
            }
        case .change:
            switch step {
            case .current: return "Bước 1/3"
            case .create: return "Bước 2/3"
            case .confirm: return "Bước 3/3"
            default: return nil
            }
        }
    }

    var body: some View {
        Group {
            if isEmbeddedInNavigationStack {
                passcodeContent
                    .navigationBarBackButtonHidden(isSubmitting || isAuthenticatingBiometrics)
            } else {
                NavigationStack {
                    passcodeContent
                        .toolbar {
                            ToolbarItem(placement: .cancellationAction) {
                                Button {
                                    dismiss()
                                } label: {
                                    Label("Hủy", systemImage: "xmark")
                                }
                                .disabled(isSubmitting || isAuthenticatingBiometrics)
                            }
                        }
                }
                .presentationDragIndicator(.visible)
            }
        }
        .interactiveDismissDisabled(isSubmitting || isAuthenticatingBiometrics)
        .sensoryFeedback(.impact(weight: .light), trigger: tapFeedbackTrigger)
        .sensoryFeedback(.error, trigger: errorFeedbackTrigger)
        .sensoryFeedback(.success, trigger: successFeedbackTrigger)
        .onAppear {
            isViewActive = true
            isKeypadFocused = true
        }
        .onDisappear {
            isViewActive = false
            isKeypadFocused = false
            cancelActiveAuthTask()
        }
        .alert("Quên mã khóa?", isPresented: $showsForgotPasscodeAlert) {
            Button("Đã hiểu", role: .cancel) {}
        } message: {
            Text(
                (step == .unlock && vault.canUseBiometrics)
                    ? "Bạn có thể dùng \(vault.biometryLabel) để mở khóa ngay, hoặc liên hệ tư vấn viên trường để đặt lại mã."
                    : "Liên hệ tư vấn viên hoặc quản trị viên trường để được hỗ trợ đặt lại mã."
            )
        }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase == .background {
                cancelActiveAuthTask()
                digits = ""
                currentPasscode = ""
                draftPasscode = ""
                errorMessage = nil
                step = initialStep
            }
        }
    }

    private var passcodeContent: some View {
        GeometryReader { geo in
            ScrollView {
                VStack(spacing: 22) {
                    Spacer(minLength: 4)

                    VStack(spacing: 8) {
                        ShieldPose(.privacy, size: 64)

                        if let stepIndicatorText {
                            Text(stepIndicatorText)
                                .font(AppTheme.captionSemibold.monospacedDigit())
                                .foregroundStyle(AppTheme.accentText)
                                .padding(.horizontal, 10)
                                .padding(.vertical, 3)
                                .background(AppTheme.accent.opacity(0.12), in: Capsule())
                        }

                        Text(headerTitle)
                            .font(AppTheme.title3)
                            .multilineTextAlignment(.center)
                            .accessibilityAddTraits(.isHeader)

                        Text(headerSubtitle)
                            .font(AppTheme.detail)
                            .lineSpacing(3)
                            .foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: 300)
                    }

                    HStack(spacing: 20) {
                        ForEach(0..<Self.passcodeLength, id: \.self) { index in
                            let filled = index < digits.count
                            Circle()
                                .fill(filled ? AppTheme.accent : Color.clear)
                                .overlay(
                                    Circle()
                                        .strokeBorder(
                                            filled ? AppTheme.accent : Color.secondary.opacity(0.45),
                                            lineWidth: 2
                                        )
                                )
                                .frame(width: 16, height: 16)
                                .scaleEffect(filled && !reduceMotion ? 1.1 : 1.0)
                                .animation(
                                    AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion),
                                    value: filled
                                )
                        }
                    }
                    .modifier(HorizontalShakeEffect(amount: reduceMotion ? 0 : 10, animatableData: CGFloat(shakeTrigger)))
                    .padding(.vertical, 6)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel("Đã nhập \(digits.count) trên \(Self.passcodeLength) chữ số")

                    Group {
                        if isSubmitting || isAuthenticatingBiometrics {
                            HStack(spacing: 8) {
                                ProgressView()
                                    .accessibilityHidden(true)
                                Text("Đang kiểm tra…")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                            }
                        } else if let errorMessage {
                            Text(errorMessage)
                                .font(AppTheme.detailMedium)
                                .foregroundStyle(AppTheme.statusCritical)
                                .multilineTextAlignment(.center)
                        } else {
                            Text(" ")
                                .font(AppTheme.detail)
                                .accessibilityHidden(true)
                        }
                    }
                    .frame(minHeight: 24)
                    .padding(.horizontal, 20)

                    VStack(spacing: 16) {
                        ForEach(Self.keypadRows, id: \.self) { row in
                            HStack(spacing: 22) {
                                ForEach(row, id: \.self) { digit in
                                    keypadDigitButton(digit)
                                }
                            }
                        }

                        HStack(spacing: 22) {
                            if step == .unlock && vault.canUseBiometrics {
                                Button {
                                    startBiometrics()
                                } label: {
                                    Image(systemName: vault.biometrySymbol)
                                        .font(.title2.weight(.medium))
                                        .foregroundStyle(AppTheme.accentText)
                                        .frame(width: 72, height: 72)
                                        .contentShape(Circle())
                                }
                                .buttonStyle(CardPressButtonStyle(pressedScale: 0.92))
                                .disabled(isSubmitting || isAuthenticatingBiometrics)
                                .accessibilityLabel("Mở khóa bằng \(vault.biometryLabel)")
                            } else {
                                Color.clear
                                    .frame(width: 72, height: 72)
                                    .accessibilityHidden(true)
                            }

                            keypadDigitButton("0")

                            Button {
                                deleteLastDigit()
                            } label: {
                                Image(systemName: "delete.left")
                                    .font(.title3.weight(.medium))
                                    .foregroundStyle(.secondary)
                                    .frame(width: 72, height: 72)
                                    .contentShape(Circle())
                            }
                            .buttonStyle(CardPressButtonStyle(pressedScale: 0.92))
                            .disabled(isSubmitting || isAuthenticatingBiometrics || digits.isEmpty)
                            .accessibilityLabel("Xóa chữ số vừa nhập")
                        }
                    }

                    if step == .confirm {
                        Button {
                            digits = ""
                            draftPasscode = ""
                            errorMessage = nil
                            step = .create
                            AccessibilityNotification.Announcement("\(headerTitle). \(headerSubtitle)").post()
                        } label: {
                            Label("Quay lại", systemImage: "chevron.left")
                                .font(AppTheme.detailMedium)
                                .foregroundStyle(AppTheme.accentText)
                                .frame(minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isSubmitting || isAuthenticatingBiometrics)
                    } else if step == .unlock || step == .current {
                        Button {
                            showsForgotPasscodeAlert = true
                        } label: {
                            Text("Quên mã khóa?")
                                .font(AppTheme.detailMedium)
                                .foregroundStyle(AppTheme.accentText)
                                .frame(minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isSubmitting || isAuthenticatingBiometrics)
                    }

                    Spacer(minLength: 8)
                }
                .padding(.horizontal, 24)
                .padding(.vertical, 20)
                .frame(maxWidth: .infinity, minHeight: geo.size.height)
            }
        }
        .focusable()
        .focusEffectDisabled()
        .focused($isKeypadFocused)
        .onKeyPress(characters: CharacterSet(charactersIn: "0123456789")) { press in
            if let character = press.characters.first, character.isASCII, character.isNumber {
                appendDigit(String(character))
                return .handled
            }
            return .ignored
        }
        .onKeyPress(.delete) {
            deleteLastDigit()
            return .handled
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
        .navigationTitle("Mã khóa")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func keypadDigitButton(_ digit: String) -> some View {
        Button {
            appendDigit(digit)
        } label: {
            Text(digit)
                .font(AppTheme.font(.title, weight: .medium).monospacedDigit())
                .lineLimit(1)
                .minimumScaleFactor(0.7)
                .dynamicTypeSize(...DynamicTypeSize.accessibility1)
                .foregroundStyle(.primary)
                .frame(width: 72, height: 72)
                .background(AppTheme.pillTrackBackground, in: Circle())
                .overlay {
                    if contrast == .increased {
                        Circle()
                            .strokeBorder(AppTheme.cardStroke, lineWidth: 1)
                    }
                }
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.94))
        .disabled(isSubmitting || isAuthenticatingBiometrics)
        .accessibilityLabel(digit)
    }

    private func appendDigit(_ digit: String) {
        guard !isSubmitting, !isAuthenticatingBiometrics, digits.count < Self.passcodeLength else { return }
        tapFeedbackTrigger += 1
        errorMessage = nil
        digits.append(digit)
        if digits.count == Self.passcodeLength {
            let completed = digits
            if step == .create {
                draftPasscode = completed
                digits = ""
                errorMessage = nil
                step = .confirm
                AccessibilityNotification.Announcement("\(headerTitle). \(headerSubtitle)").post()
                return
            }
            if step == .confirm && completed != draftPasscode {
                draftPasscode = ""
                step = .create
                triggerError("Hai lần nhập không khớp. Tạo lại mã 4 chữ số.")
                return
            }
            isSubmitting = true
            startCodeVerification(completed)
        }
    }

    private func cancelActiveAuthTask() {
        authGeneration += 1
        activeAuthTask?.cancel()
        activeAuthTask = nil
        isSubmitting = false
        isAuthenticatingBiometrics = false
    }

    private func startBiometrics() {
        guard !isAuthenticatingBiometrics, !isSubmitting, activeAuthTask == nil else { return }
        activeAuthTask?.cancel()
        authGeneration += 1
        let generation = authGeneration
        activeAuthTask = Task {
            await triggerBiometrics(generation: generation)
            if authGeneration == generation {
                activeAuthTask = nil
            }
        }
    }

    private func startCodeVerification(_ code: String) {
        activeAuthTask?.cancel()
        authGeneration += 1
        let generation = authGeneration
        activeAuthTask = Task {
            await handleCompletedCode(code, generation: generation)
            if authGeneration == generation {
                activeAuthTask = nil
            }
        }
    }

    private func deleteLastDigit() {
        guard !isSubmitting, !isAuthenticatingBiometrics, !digits.isEmpty else { return }
        tapFeedbackTrigger += 1
        errorMessage = nil
        digits.removeLast()
    }

    private func triggerError(_ message: String) {
        errorFeedbackTrigger += 1
        errorMessage = message
        digits = ""
        AccessibilityNotification.Announcement(message).post()
        guard !reduceMotion else { return }
        withAnimation(.linear(duration: 0.38)) {
            shakeTrigger += 1
        }
    }

    private func triggerBiometrics(generation: Int) async {
        guard !isAuthenticatingBiometrics,
              !isSubmitting,
              let expectedUserID = app.session?.userID else { return }
        isAuthenticatingBiometrics = true
        errorMessage = nil
        defer {
            if authGeneration == generation {
                isAuthenticatingBiometrics = false
            }
        }

        let result = await vault.authenticateBiometrics(reason: biometricReason)
        guard !Task.isCancelled,
              authGeneration == generation,
              isViewActive,
              scenePhase != .background,
              app.session?.userID == expectedUserID else {
            return
        }
        switch result {
        case .unlocked:
            successFeedbackTrigger += 1
            onUnlocked()
            dismiss()
        case .cancelled:
            break
        case .unavailable(let message), .failed(let message):
            errorMessage = message
            errorFeedbackTrigger += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func verifyAgainstSharedSources(_ code: String) async -> (matched: Bool, needsSetup: Bool, error: String?) {
        let serverHasPasscode = app.session?.hasPasscode ?? false
        if serverHasPasscode {
            do {
                let valid = try await app.verifyPasscode(code)
                if valid {
                    if vault.hasSharedPasscode {
                        Task { [vault] in
                            try? await vault.syncSharedPasscodeIfNeededAsync(code)
                        }
                    } else {
                        try? await vault.syncSharedPasscodeIfNeededAsync(code)
                    }
                    return (true, false, nil)
                }
                return (false, false, nil)
            } catch let apiError as APIErr {
                if case .server(404, _) = apiError {
                    if vault.hasSharedPasscode {
                        vault.clearSharedPasscode()
                    }
                    if let userID = app.session?.userID {
                        app.clearPasscodeFlagAfterServerReset(for: userID)
                    }
                    return (false, true, nil)
                }
                let canFallbackLocally: Bool
                if apiError.isNetworkError {
                    canFallbackLocally = true
                } else if case .server(let status, _) = apiError, status >= 500 {
                    canFallbackLocally = true
                } else {
                    canFallbackLocally = false
                }
                if canFallbackLocally, vault.hasSharedPasscode {
                    if await vault.verifySharedPasscodeAsync(code) {
                        return (true, false, nil)
                    }
                    let remaining = vault.sharedPasscodeLockoutRemainingSeconds
                    if remaining > 0 {
                        return (false, false, VaultError.pinLockedOut(retryAfterSeconds: remaining).localizedDescription)
                    }
                }
                return (false, false, apiError.localizedDescription)
            } catch let error where APIErr.isNetworkFailure(error) {
                if vault.hasSharedPasscode {
                    if await vault.verifySharedPasscodeAsync(code) {
                        return (true, false, nil)
                    }
                    let remaining = vault.sharedPasscodeLockoutRemainingSeconds
                    if remaining > 0 {
                        return (false, false, VaultError.pinLockedOut(retryAfterSeconds: remaining).localizedDescription)
                    }
                }
                return (false, false, "Không thể kết nối tới máy chủ để kiểm tra mã khóa.")
            } catch {
                return (false, false, "Không kiểm tra được mã khóa. Thử lại.")
            }
        }

        if vault.hasSharedPasscode {
            let matched = await vault.verifySharedPasscodeAsync(code)
            if matched {
                _ = try? await app.setPasscode(currentPasscode: nil, newPasscode: code)
                return (true, false, nil)
            }
            let remaining = vault.sharedPasscodeLockoutRemainingSeconds
            if remaining > 0 {
                return (false, false, VaultError.pinLockedOut(retryAfterSeconds: remaining).localizedDescription)
            }
            return (false, false, nil)
        }

        return (false, true, nil)
    }

    private func handleCompletedCode(_ code: String, generation: Int) async {
        guard let expectedUserID = app.session?.userID else {
            if authGeneration == generation {
                isSubmitting = false
            }
            return
        }
        defer {
            if authGeneration == generation {
                isSubmitting = false
            }
        }

        switch step {
        case .current:
            let result = await verifyAgainstSharedSources(code)
            guard !Task.isCancelled,
                  authGeneration == generation,
                  isViewActive,
                  scenePhase != .background,
                  app.session?.userID == expectedUserID else {
                return
            }
            if result.matched {
                currentPasscode = code
                digits = ""
                errorMessage = nil
                step = .create
                AccessibilityNotification.Announcement("\(headerTitle). \(headerSubtitle)").post()
            } else if result.needsSetup {
                currentPasscode = ""
                draftPasscode = ""
                step = .create
                triggerError("Chưa có mã khóa. Hãy tạo mã 4 chữ số.")
            } else {
                triggerError(result.error ?? "Mã khóa hiện tại không đúng.")
            }

        case .create:
            draftPasscode = code
            digits = ""
            errorMessage = nil
            step = .confirm
            AccessibilityNotification.Announcement("\(headerTitle). \(headerSubtitle)").post()

        case .confirm:
            guard code == draftPasscode else {
                draftPasscode = ""
                step = .create
                triggerError("Hai lần nhập không khớp. Tạo lại mã 4 chữ số.")
                return
            }
            do {
                let submittedCurrent = currentPasscode.isEmpty ? nil : currentPasscode
                _ = try await app.setPasscode(
                    currentPasscode: submittedCurrent,
                    newPasscode: code
                )
                try? await vault.syncSharedPasscodeAsync(code)
                guard !Task.isCancelled,
                      authGeneration == generation,
                      isViewActive,
                      scenePhase != .background,
                      app.session?.userID == expectedUserID else {
                    return
                }
                successFeedbackTrigger += 1
                onUnlocked()
                dismiss()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled,
                      authGeneration == generation,
                      isViewActive,
                      scenePhase != .background,
                      app.session?.userID == expectedUserID else {
                    return
                }
                if !currentPasscode.isEmpty, Self.isInvalidCurrentPasscodeError(error) {
                    vault.clearSharedPasscode()
                    currentPasscode = ""
                    draftPasscode = ""
                    step = .current
                }
                triggerError(error.localizedDescription)
            }

        case .unlock:
            let result = await verifyAgainstSharedSources(code)
            guard !Task.isCancelled,
                  authGeneration == generation,
                  isViewActive,
                  scenePhase != .background,
                  app.session?.userID == expectedUserID else {
                return
            }
            if result.matched {
                successFeedbackTrigger += 1
                onUnlocked()
                dismiss()
            } else if result.needsSetup {
                currentPasscode = ""
                draftPasscode = ""
                step = .create
                triggerError("Chưa có mã khóa. Hãy tạo mã 4 chữ số.")
            } else {
                triggerError(result.error ?? "Mã khóa không đúng. Thử lại.")
            }
        }
    }

    private static func isInvalidCurrentPasscodeError(_ error: Error) -> Bool {
        guard case APIErr.server(let status, let message) = error,
              status == 400 || status == 401 || status == 403 || status == 422 else {
            return false
        }
        let normalized = message.lowercased()
        return normalized.contains("invalid current passcode")
            || normalized.contains("current passcode")
            || normalized.contains("current_passcode")
            || normalized.contains("mã khóa hiện tại")
    }
}
