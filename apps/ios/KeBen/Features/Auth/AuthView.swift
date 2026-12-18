import SwiftUI
import UIKit

private enum AuthEntryMode {
    case login
    case register
}

struct AuthView: View {
    var app: AppState
    @State private var showsAuth: Bool
    @State private var initialMode: AuthEntryMode = .login

    init(app: AppState) {
        self.app = app
        _showsAuth = State(initialValue: app.errorMessage != nil)
    }

    var body: some View {
        NavigationStack {
            LiquidGlassIntroView(
                onLogin: {
                    initialMode = .login
                    showsAuth = true
                },
                onRegister: {
                    initialMode = .register
                    showsAuth = true
                }
            )
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(isPresented: $showsAuth) {
                AuthCredentialsView(app: app, initialMode: initialMode)
            }
        }
        .onChange(of: showsAuth) { wasShowing, isShowing in
            if wasShowing && !isShowing && app.errorMessage != nil {
                app.errorMessage = nil
            }
        }
        .onChange(of: app.errorMessage) { _, newValue in
            if newValue != nil {
                initialMode = .login
                showsAuth = true
            }
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }
}

private struct AuthCredentialsView: View {
    var app: AppState

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var mode: AuthEntryMode

    init(app: AppState, initialMode: AuthEntryMode = .login) {
        self.app = app
        _mode = State(initialValue: initialMode)
    }

    var body: some View {
        Group {
            switch mode {
            case .login:
                LoginForm(app: app) {
                    switchMode(to: .register)
                }
                .transition(formTransition)
            case .register:
                RegisterForm(app: app) {
                    switchMode(to: .login)
                }
                .transition(formTransition)
            }
        }
        .navigationTitle(mode == .login ? "Đăng nhập" : "Tạo tài khoản")
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(app.signingIn)
        .toolbar(.visible, for: .navigationBar)
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private var formTransition: AnyTransition {
        reduceMotion ? .identity : .opacity.combined(with: .offset(y: 10))
    }

    private func switchMode(to next: AuthEntryMode) {
        guard !app.signingIn else { return }
        if app.errorMessage != nil {
            app.errorMessage = nil
        }
        withAnimation(reduceMotion ? nil : .snappy(duration: 0.28)) {
            mode = next
        }
    }
}

private struct LoginForm: View {
    private enum Field: Hashable {
        case username, password, visiblePassword
    }

    var app: AppState
    var onSwitchToRegister: () -> Void

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.colorSchemeContrast) private var contrast
    @FocusState private var focused: Field?

    @State private var username = ""
    @State private var password = ""
    @State private var showsPassword = false
    @State private var showsForgotPasswordAlert = false
    @State private var errorPulse = 0

    private var cleanUsername: String { AuthValidation.cleanUsername(username) }
    private var passwordFocus: Field { showsPassword ? .visiblePassword : .password }
    private var shieldPasswordWatch: ShieldPasswordWatchState {
        ShieldPasswordWatchState(
            isFocused: focused == .password || focused == .visiblePassword,
            characterCount: password.count,
            revealed: showsPassword
        )
    }

    var body: some View {
        GeometryReader { viewport in
            ScrollView {
                VStack(spacing: 22) {
                    AuthHeader(
                        title: "Kề Bên",
                        subtitle: "An toàn và kín đáo",
                        isNetworkError: app.isNetworkError,
                        passwordWatch: shieldPasswordWatch
                    )

                    VStack(spacing: 0) {
                        AuthFieldRow(symbol: "at", hasTrailingButton: false) {
                            TextField("Tài khoản hoặc biệt danh", text: $username)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                                .textContentType(.username)
                                .submitLabel(.next)
                                .focused($focused, equals: .username)
                                .onSubmit { focused = passwordFocus }
                        }

                        Divider().padding(.leading, dynamicTypeSize.isAccessibilitySize ? 14 : 48)

                        AuthFieldRow(symbol: "lock", hasTrailingButton: !password.isEmpty) {
                            AuthPasswordField(
                                title: "Mật khẩu",
                                toggleAccessibilitySubject: "mật khẩu",
                                text: $password,
                                showsPassword: $showsPassword,
                                contentType: .password,
                                submitLabel: .go,
                                focused: $focused,
                                hiddenField: .password,
                                visibleField: .visiblePassword,
                                onSubmit: submit
                            )
                        }
                    }
                    .font(AppTheme.body)
                    .background(AppTheme.inputBackground, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 16, style: .continuous)
                            .strokeBorder(
                                app.errorMessage != nil
                                    ? AppTheme.statusCritical.opacity(0.65)
                                    : (focused != nil
                                        ? AppTheme.accentText.opacity(0.55)
                                        : (contrast == .increased ? Color.primary.opacity(0.45) : AppTheme.cardStroke.opacity(0.65))),
                                lineWidth: (app.errorMessage != nil || focused != nil) ? 1.5 : (contrast == .increased ? 1 : 0.5)
                            )
                            .allowsHitTesting(false)
                    }
                    .disabled(app.signingIn)

                    if let error = app.errorMessage {
                        AuthErrorBanner(message: error)
                    }

                    AuthPrimaryButton(
                        idleTitle: "Đăng nhập",
                        busyTitle: "Đang đăng nhập…",
                        isBusy: app.signingIn,
                        action: submit
                    )
                    .disabled(app.signingIn)

                    Button {
                        focused = nil
                        showsForgotPasswordAlert = true
                    } label: {
                        Text("Quên mật khẩu?")
                            .font(AppTheme.detailMedium)
                            .foregroundStyle(AppTheme.accentText)
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(app.signingIn)

                    AuthModeSwitchRow(
                        prompt: "Chưa có tài khoản?",
                        actionTitle: "Đăng ký",
                        disabled: app.signingIn
                    ) {
                        focused = nil
                        showsPassword = false
                        onSwitchToRegister()
                    }
                }
                .padding(.horizontal, 24)
                .padding(.vertical, 24)
                .frame(maxWidth: 460)
                .frame(maxWidth: .infinity, minHeight: viewport.size.height, alignment: .center)
                .contentShape(Rectangle())
                .onTapGesture {
                    if focused != nil {
                        focused = nil
                        AppTheme.dismissKeyboard()
                    }
                }
            }
            .scrollDismissesKeyboard(.interactively)
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
        .sensoryFeedback(.error, trigger: errorPulse)
        .alert("Quên mật khẩu?", isPresented: $showsForgotPasswordAlert) {
            Button("Đã hiểu", role: .cancel) {}
        } message: {
            Text("Liên hệ quản trị viên hoặc tư vấn viên trường để cấp lại mật khẩu.")
        }
        .onChange(of: username) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
        }
        .onChange(of: password) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
            if password.isEmpty, showsPassword {
                let wasFocused = focused == .visiblePassword
                showsPassword = false
                if wasFocused {
                    Task { @MainActor in
                        focused = .password
                    }
                }
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active {
                focused = nil
                showsPassword = false
            }
        }
    }

    private func submit() {
        guard !app.signingIn else { return }
        let normalizedUsername = cleanUsername
        if normalizedUsername.isEmpty {
            reject("Nhập tên đăng nhập để tiếp tục.", focus: .username)
            return
        }
        if !AuthValidation.isValidUsername(normalizedUsername) {
            reject("Tên đăng nhập dài 3–32 ký tự, gồm chữ không dấu, số hoặc . _ -", focus: .username)
            return
        }
        if password.isEmpty {
            reject("Nhập mật khẩu để tiếp tục.", focus: passwordFocus)
            return
        }
        if password.utf8.count > 72 {
            reject("Mật khẩu tối đa 72 byte UTF-8.", focus: passwordFocus)
            return
        }

        focused = nil
        showsPassword = false
        let submittedPassword = password
        Task {
            await app.login(username: normalizedUsername, password: submittedPassword)
            if let error = app.errorMessage {
                errorPulse += 1
                AccessibilityNotification.Announcement(error).post()
            }
        }
    }

    private func reject(_ message: String, focus: Field) {
        app.errorMessage = message
        errorPulse += 1
        focused = focus
        AccessibilityNotification.Announcement(message).post()
    }
}

private struct RegisterForm: View {
    private enum Field: Hashable {
        case inviteCode
        case username
        case name
        case password
        case visiblePassword
        case confirmPassword
        case visibleConfirmPassword
    }

    var app: AppState
    var onSwitchToLogin: () -> Void

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.colorSchemeContrast) private var contrast
    @FocusState private var focused: Field?

    @State private var inviteCode = ""
    @State private var username = ""
    @State private var name = ""
    @State private var password = ""
    @State private var confirmPassword = ""
    @State private var showsPassword = false
    @State private var showsConfirmPassword = false
    @State private var errorPulse = 0

    private var cleanInviteCode: String { inviteCode.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var cleanUsername: String { AuthValidation.cleanUsername(username) }
    private var cleanName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var passwordFocus: Field { showsPassword ? .visiblePassword : .password }
    private var confirmFocus: Field { showsConfirmPassword ? .visibleConfirmPassword : .confirmPassword }
    private var showsLiveMismatch: Bool {
        app.errorMessage == nil && !confirmPassword.isEmpty && confirmPassword != password
    }
    private var shieldPasswordWatch: ShieldPasswordWatchState {
        let anyRevealed = showsPassword || showsConfirmPassword
        if focused == .password || focused == .visiblePassword {
            return ShieldPasswordWatchState(
                isFocused: true,
                characterCount: password.count,
                revealed: anyRevealed
            )
        }
        if focused == .confirmPassword || focused == .visibleConfirmPassword {
            return ShieldPasswordWatchState(
                isFocused: true,
                characterCount: confirmPassword.count,
                revealed: anyRevealed
            )
        }
        if anyRevealed {
            return ShieldPasswordWatchState(
                isFocused: false,
                characterCount: showsConfirmPassword ? confirmPassword.count : password.count,
                revealed: true
            )
        }
        return ShieldPasswordWatchState()
    }

    var body: some View {
        ScrollView {
            VStack(spacing: 20) {
                AuthHeader(
                    title: "Tạo tài khoản",
                    subtitle: "Nhập mã mời từ trường",
                    isNetworkError: app.isNetworkError,
                    passwordWatch: shieldPasswordWatch
                )

                VStack(spacing: 0) {
                    AuthFieldRow(symbol: "ticket", hasTrailingButton: false) {
                        TextField("Mã mời", text: $inviteCode)
                            .textInputAutocapitalization(.characters)
                            .autocorrectionDisabled()
                            .submitLabel(.next)
                            .focused($focused, equals: .inviteCode)
                            .onSubmit { focused = .username }
                            .accessibilityHint("Nhập mã mời của trường, không phân biệt chữ hoa hay thường")
                    }

                    fieldDivider

                    AuthFieldRow(symbol: "at", hasTrailingButton: false) {
                        TextField("Tài khoản hoặc biệt danh", text: $username)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .textContentType(.username)
                            .submitLabel(.next)
                            .focused($focused, equals: .username)
                            .onSubmit { focused = .name }
                            .accessibilityHint("3 đến 32 ký tự chữ không dấu, số hoặc dấu chấm, gạch dưới, gạch ngang")
                    }

                    fieldDivider

                    AuthFieldRow(symbol: "person", hasTrailingButton: false) {
                        TextField("Tên hiển thị (tùy chọn)", text: $name)
                            .textInputAutocapitalization(.words)
                            .textContentType(.name)
                            .submitLabel(.next)
                            .focused($focused, equals: .name)
                            .onSubmit { focused = passwordFocus }
                    }

                    fieldDivider

                    AuthFieldRow(symbol: "lock", hasTrailingButton: !password.isEmpty) {
                        AuthPasswordField(
                            title: "Mật khẩu (từ 6 ký tự)",
                            toggleAccessibilitySubject: "mật khẩu",
                            text: $password,
                            showsPassword: $showsPassword,
                            contentType: .newPassword,
                            submitLabel: .next,
                            focused: $focused,
                            hiddenField: .password,
                            visibleField: .visiblePassword,
                            onSubmit: { focused = confirmFocus }
                        )
                    }

                    fieldDivider

                    let confirmMatches = !confirmPassword.isEmpty && confirmPassword == password && password.count >= 6 && password.utf8.count <= 72
                    AuthFieldRow(
                        symbol: confirmMatches ? "checkmark.circle.fill" : (showsLiveMismatch ? "exclamationmark.triangle.fill" : "checkmark.shield"),
                        symbolTint: confirmMatches ? AppTheme.statusPositive : (showsLiveMismatch ? AppTheme.statusWarning : .secondary),
                        hasTrailingButton: !confirmPassword.isEmpty
                    ) {
                        AuthPasswordField(
                            title: "Nhập lại mật khẩu",
                            toggleAccessibilitySubject: "mật khẩu xác nhận",
                            text: $confirmPassword,
                            showsPassword: $showsConfirmPassword,
                            contentType: .newPassword,
                            submitLabel: .go,
                            focused: $focused,
                            hiddenField: .confirmPassword,
                            visibleField: .visibleConfirmPassword,
                            onSubmit: submit
                        )
                    }
                }
                .font(AppTheme.body)
                .background(AppTheme.inputBackground, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 16, style: .continuous)
                        .strokeBorder(
                            app.errorMessage != nil
                                ? AppTheme.statusCritical.opacity(0.65)
                                : (showsLiveMismatch
                                    ? AppTheme.statusWarning.opacity(0.65)
                                    : (focused != nil
                                        ? AppTheme.accentText.opacity(0.55)
                                        : (contrast == .increased ? Color.primary.opacity(0.45) : AppTheme.cardStroke.opacity(0.65)))),
                            lineWidth: (app.errorMessage != nil || showsLiveMismatch || focused != nil) ? 1.5 : (contrast == .increased ? 1 : 0.5)
                        )
                        .allowsHitTesting(false)
                }
                .disabled(app.signingIn)

                if let error = app.errorMessage {
                    AuthErrorBanner(message: error)
                } else if showsLiveMismatch {
                    Label("Mật khẩu xác nhận chưa khớp.", systemImage: "info.circle")
                        .font(AppTheme.detail)
                        .foregroundStyle(AppTheme.statusWarning)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    Label("Nhà trường chỉ thấy mã ẩn danh khi bạn báo cáo.", systemImage: "checkmark.shield")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }

                AuthPrimaryButton(
                    idleTitle: "Tạo tài khoản",
                    busyTitle: "Đang tạo…",
                    isBusy: app.signingIn,
                    action: submit
                )
                .disabled(app.signingIn)

                AuthModeSwitchRow(
                    prompt: "Đã có tài khoản?",
                    actionTitle: "Đăng nhập",
                    disabled: app.signingIn
                ) {
                    focused = nil
                    showsPassword = false
                    showsConfirmPassword = false
                    onSwitchToLogin()
                }
            }
            .padding(.horizontal, 24)
            .padding(.vertical, 24)
            .frame(maxWidth: 460)
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
            .onTapGesture {
                if focused != nil {
                    focused = nil
                    AppTheme.dismissKeyboard()
                }
            }
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
        .scrollDismissesKeyboard(.interactively)
        .sensoryFeedback(.error, trigger: errorPulse)
        .onChange(of: inviteCode) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
        }
        .onChange(of: username) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
        }
        .onChange(of: name) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
        }
        .onChange(of: password) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
            if password.isEmpty, showsPassword {
                let wasFocused = focused == .visiblePassword
                showsPassword = false
                if wasFocused {
                    Task { @MainActor in
                        focused = .password
                    }
                }
            }
        }
        .onChange(of: confirmPassword) {
            if app.errorMessage != nil {
                app.errorMessage = nil
            }
            if confirmPassword.isEmpty, showsConfirmPassword {
                let wasFocused = focused == .visibleConfirmPassword
                showsConfirmPassword = false
                if wasFocused {
                    Task { @MainActor in
                        focused = .confirmPassword
                    }
                }
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active {
                focused = nil
                showsPassword = false
                showsConfirmPassword = false
            }
        }
    }

    private var fieldDivider: some View {
        Divider().padding(.leading, dynamicTypeSize.isAccessibilitySize ? 14 : 48)
    }

    private func submit() {
        guard !app.signingIn else { return }
        let code = cleanInviteCode
        if code.isEmpty {
            reject("Nhập mã mời của trường.", focus: .inviteCode)
            return
        }
        let normalizedUsername = cleanUsername
        if normalizedUsername.isEmpty {
            reject("Nhập tên đăng nhập để tiếp tục.", focus: .username)
            return
        }
        if !AuthValidation.isValidUsername(normalizedUsername) {
            reject("Tên đăng nhập dài 3–32 ký tự, gồm chữ không dấu, số hoặc . _ -", focus: .username)
            return
        }
        if cleanName.unicodeScalars.count > 120 {
            reject("Tên hiển thị tối đa 120 ký tự.", focus: .name)
            return
        }
        if password.count < 6 {
            reject("Mật khẩu cần tối thiểu 6 ký tự.", focus: passwordFocus)
            return
        }
        if password.utf8.count > 72 {
            reject("Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8.", focus: passwordFocus)
            return
        }
        if confirmPassword != password {
            reject("Mật khẩu xác nhận chưa khớp.", focus: confirmFocus)
            return
        }

        focused = nil
        showsPassword = false
        showsConfirmPassword = false
        let submittedPassword = password
        let submittedName = cleanName
        Task {
            await app.registerStudent(
                inviteCode: code,
                username: normalizedUsername,
                password: submittedPassword,
                name: submittedName
            )
            if let error = app.errorMessage {
                errorPulse += 1
                AccessibilityNotification.Announcement(error).post()
            }
        }
    }

    private func reject(_ message: String, focus: Field) {
        app.errorMessage = message
        errorPulse += 1
        focused = focus
        AccessibilityNotification.Announcement(message).post()
    }
}

private enum AuthValidation {
    static func cleanUsername(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.hasPrefix("@")
            ? String(trimmed.dropFirst()).trimmingCharacters(in: .whitespacesAndNewlines)
            : trimmed
    }

    static func isValidUsername(_ username: String) -> Bool {
        username.range(of: "^[a-zA-Z0-9._-]{3,32}$", options: .regularExpression) != nil
    }
}

private struct AuthHeader: View {
    let title: String
    let subtitle: String
    let isNetworkError: Bool
    var passwordWatch = ShieldPasswordWatchState()

    var body: some View {
        VStack(spacing: 4) {
            if isNetworkError {
                ShieldPose(.umbrella, size: 76)
            } else {
                AuthBadge(passwordWatch: passwordWatch)
            }
            VStack(spacing: 4) {
                Text(title)
                    .font(AppTheme.font(.title2, weight: .semibold))
                    .foregroundStyle(.primary)
                Text(subtitle)
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
        }
    }
}

private struct AuthModeSwitchRow: View {
    let prompt: String
    let actionTitle: String
    let disabled: Bool
    let action: () -> Void

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    var body: some View {
        let promptText = Text(prompt)
            .foregroundStyle(.secondary)
        let actionButton = Button(action: action) {
            Text(actionTitle)
                .font(AppTheme.detailSemibold)
                .frame(minHeight: 44)
        }
        .buttonStyle(.plain)
        .foregroundStyle(AppTheme.accentText)
        .disabled(disabled)

        Group {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(spacing: 4) {
                    promptText
                    actionButton
                }
            } else {
                HStack(spacing: 6) {
                    promptText
                    actionButton
                }
            }
        }
        .font(AppTheme.detail)
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
    }
}

private struct AuthBadge: View {
    var passwordWatch = ShieldPasswordWatchState()

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.scenePhase) private var scenePhase
    @State private var shield = ShieldWatchDriver()

    private var motionAllowed: Bool {
        !reduceMotion && scenePhase == .active
    }

    var body: some View {
        let mark = KeBenVectorMark(
            strokeColor: AppTheme.mark(scheme),
            externalPose: shield.pose
        )
        .frame(width: 44, height: 44)

        ZStack {
            badgeSurface(mark: mark)
        }
        .frame(width: 112, height: 76)
        .contentShape(Rectangle())
        .onContinuousHover(coordinateSpace: .local) { phase in
            switch phase {
            case .active(let location):
                shield.hoverMoved(offsetX: location.x - 56)
            case .ended:
                shield.hoverEnded()
            }
        }
        .onTapGesture(coordinateSpace: .local) { location in
            shield.poked(offsetX: location.x - 56)
        }
        .accessibilityHidden(true)
        .onAppear {
            shield.configure(motionEnabled: motionAllowed, idleEnabled: true)
            shield.updateWatch(passwordWatch)
        }
        .onChange(of: passwordWatch) { _, next in
            shield.updateWatch(next)
        }
        .onChange(of: motionAllowed) { _, allowed in
            shield.configure(motionEnabled: allowed, idleEnabled: true)
        }
        .onDisappear {
            shield.stop()
        }
    }

    private func badgeSurface<Mark: View>(mark: Mark) -> some View {
        mark
            .frame(width: 64, height: 64)
            .background(AppTheme.pillTrackBackground, in: .circle)
            .overlay {
                if contrast == .increased {
                    Circle()
                        .strokeBorder(AppTheme.cardStroke, lineWidth: 1.5)
                        .allowsHitTesting(false)
                }
            }
    }
}

private struct AuthErrorBanner: View {
    let message: String

    var body: some View {
        NoticeBanner(
            symbol: "exclamationmark.circle.fill",
            tint: AppTheme.statusCritical,
            text: message
        )
    }
}

private struct AuthPrimaryButton: View {
    let idleTitle: String
    let busyTitle: String
    let isBusy: Bool
    let action: () -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast

    var body: some View {
        Button(action: action) { label }
            .appProminentCapsuleButton(
                reduceTransparency: reduceTransparency,
                increasedContrast: contrast == .increased
            )
    }

    private var label: some View {
        HStack(spacing: 8) {
            if isBusy {
                ProgressView()
                    .tint(.white)
                    .accessibilityHidden(true)
            }
            Text(isBusy ? busyTitle : idleTitle)
                .font(AppTheme.action)
                .multilineTextAlignment(.center)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
    }
}

private struct AuthFieldRow<Content: View>: View {
    let symbol: String
    var symbolTint: Color = .secondary
    let hasTrailingButton: Bool
    @ViewBuilder var content: () -> Content

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    var body: some View {
        HStack(spacing: 12) {
            if !dynamicTypeSize.isAccessibilitySize {
                Image(systemName: symbol)
                    .font(.body)
                    .symbolRenderingMode(.hierarchical)
                    .foregroundStyle(symbolTint)
                    .frame(width: 22)
                    .accessibilityHidden(true)
            }
            content()
        }
        .padding(.leading, 16)
        .padding(.trailing, hasTrailingButton ? 8 : 16)
        .padding(.vertical, 6)
        .frame(minHeight: 52)
    }
}

private struct AuthPasswordField<Field: Hashable>: View {
    let title: String
    let toggleAccessibilitySubject: String
    @Binding var text: String
    @Binding var showsPassword: Bool
    let contentType: UITextContentType?
    let submitLabel: SubmitLabel
    var focused: FocusState<Field?>.Binding
    let hiddenField: Field
    let visibleField: Field
    let onSubmit: () -> Void

    private var activeField: Field { showsPassword ? visibleField : hiddenField }

    var body: some View {
        Group {
            if showsPassword {
                TextField(title, text: $text)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .focused(focused, equals: visibleField)
            } else {
                SecureField(title, text: $text)
                    .focused(focused, equals: hiddenField)
            }
        }
        .textContentType(contentType)
        .submitLabel(submitLabel)
        .onSubmit(onSubmit)

        if !text.isEmpty {
            Button {
                let editingPassword = focused.wrappedValue == activeField
                showsPassword.toggle()
                if editingPassword {
                    let target = showsPassword ? visibleField : hiddenField
                    Task { @MainActor in
                        focused.wrappedValue = target
                    }
                }
            } label: {
                Image(systemName: showsPassword ? "eye.slash" : "eye")
                    .font(.body)
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .accessibilityLabel(showsPassword ? "Ẩn \(toggleAccessibilitySubject)" : "Hiện \(toggleAccessibilitySubject)")
        }
    }
}
