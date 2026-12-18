import SwiftUI
import UIKit

private enum StudentTab: Hashable {
    case home
    case vault
    case wellness
    case friends
}

private enum ActiveStudentSheet: Identifiable {
    case settings
    case profile
    case passcodeForProfile
    case friendSearch(initialQuery: String, autoOpenScanner: Bool, preflight: FriendLookupPreflight?)
    case report(CrossTabReportDraft)

    var id: String {
        switch self {
        case .settings: "settings"
        case .profile: "profile"
        case .passcodeForProfile: "passcodeForProfile"
        case .friendSearch(let query, let autoOpen, _): "friendSearch-\(query)-\(autoOpen)"
        case .report(let draft): "report-\(draft.id.uuidString)"
        }
    }

    @MainActor
    func cancelPreflightIfAny() {
        if case .friendSearch(_, _, let preflight) = self {
            preflight?.cancel()
        }
    }
}

private struct CrossTabReportDraft: Identifiable {
    let id = UUID()
    let initialCategory: CaseCategory?
    let initialIsWitness: Bool
    let initialImminentDanger: Bool
    let initialDescription: String
    var initialVaultItem: VaultItem? = nil
}

private struct MessageNotificationPollKey: Equatable {
    let userID: String?
    let role: String?
    let isActive: Bool
    let isEnabled: Bool
}

private struct FriendRealtimeConnectionKey: Equatable {
    let userID: String?
    let token: String?
    let serverHost: String?
    let shouldRun: Bool
}

private final class BackgroundTaskBox: @unchecked Sendable {
    var taskID: UIBackgroundTaskIdentifier = .invalid
}

struct ContentView: View {
    @Environment(\.legibilityWeight) private var legibilityWeight
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage("keben.appearance") private var appearance = AppAppearance.system
    @State private var app: AppState
    @State private var vault: EvidenceVaultStore
    private static let backgroundAutoLockGraceSeconds: TimeInterval = 20

    @State private var selectedTab: StudentTab = .home
    @State private var activeSheet: ActiveStudentSheet?
    @State private var pendingSheet: ActiveStudentSheet?
    @State private var pendingTabAfterSheetDismiss: StudentTab?
    @State private var pendingCrossTabCase: CaseItem?
    @State private var pendingOpenCaseID: String?
    @State private var pendingOpenCaseIDAfterSheetDismiss: String?
    @State private var pendingFriendDestination: FriendDestination?
    @State private var pendingFriendSearchCode: String?
    @State private var backgroundedAt: Date?
    @State private var backgroundLockTask: Task<Void, Never>?
    @State private var backgroundLockTaskID: UIBackgroundTaskIdentifier = .invalid

    init() {
        let initialApp = AppState()
        _app = State(initialValue: initialApp)
        _vault = State(initialValue: EvidenceVaultStore(userScope: initialApp.session?.userID, deferInitialProbe: true))
    }

    var body: some View {
        Group {
            if app.session != nil {
                studentTabView
                    .sheet(item: $activeSheet, onDismiss: consumePendingSheet) { sheet in
                        switch sheet {
                        case .settings:
                            SettingsSheet(
                                app: app,
                                vault: vault,
                                appearance: $appearance,
                                onOpenProfile: { presentProfileSheet() }
                            )
                            .preferredColorScheme(appearance.colorScheme)
                        case .profile:
                            ProfileSheet(
                                app: app,
                                onOpenFriendSearch: { initialQuery in
                                    presentFriendSearchSheet(initialQuery: initialQuery, autoOpenScanner: false)
                                }
                            )
                            .preferredColorScheme(appearance.colorScheme)
                        case .passcodeForProfile:
                            PasscodeSheet(
                                app: app,
                                vault: vault,
                                mode: hasSharedPasscode ? .unlock : .setup,
                                reason: "Nhập mã 4 số để mở hồ sơ của bạn.",
                                biometricReason: "Mở khóa Hồ sơ của bạn."
                            ) {
                                app.unlockPasscodeSession()
                                pendingSheet = .profile
                            }
                            .preferredColorScheme(appearance.colorScheme)
                        case .friendSearch(let initialQuery, let autoOpenScanner, let preflight):
                            FriendSearchSheet(
                                app: app,
                                initialQuery: initialQuery,
                                autoOpenScanner: autoOpenScanner,
                                preflightLookup: preflight,
                                onFriendsChanged: { app.bumpFriendsRefresh() },
                                onOpenFriendChat: { friendshipID in
                                    pendingFriendDestination = .friend(friendshipID)
                                    pendingTabAfterSheetDismiss = .friends
                                    activeSheet = nil
                                }
                            )
                            .preferredColorScheme(appearance.colorScheme)
                        case .report(let draft):
                            ReportFlowView(
                                app: app,
                                vault: vault,
                                initialCategory: draft.initialCategory,
                                initialIsWitness: draft.initialIsWitness,
                                initialImminentDanger: draft.initialImminentDanger,
                                initialDescription: draft.initialDescription,
                                initialVaultItem: draft.initialVaultItem,
                                onCaseCreated: { created in
                                    pendingCrossTabCase = created
                                    selectedTab = .home
                                },
                                onOpenCase: { created in
                                    pendingCrossTabCase = created
                                    pendingOpenCaseIDAfterSheetDismiss = created.id
                                    pendingTabAfterSheetDismiss = .home
                                    activeSheet = nil
                                }
                            )
                            .preferredColorScheme(appearance.colorScheme)
                        }
                    }
                    .background(AppTheme.canvasBackground.ignoresSafeArea())
            } else {
                AuthView(app: app)
            }
        }
        .background(
            PrivacyShieldWindowPresenter(
                isPresented: scenePhase != .active && app.session != nil,
                appearance: appearance
            ) {
                privacyShield
            }
        )
        .environment(\.font, AppTheme.font(.body, legibilityWeight: legibilityWeight))
        .environment(\.locale, Locale(identifier: "vi_VN"))
        .preferredColorScheme(appearance.colorScheme)
        .tint(AppTheme.accent)
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase == .background {
                let enteredAt = Date()
                backgroundedAt = enteredAt
                backgroundLockTask?.cancel()
                endBackgroundLockTaskIfNeeded()
                let taskBox = BackgroundTaskBox()
                let startedTaskID = UIApplication.shared.beginBackgroundTask(withName: "VaultAutoLock") {
                    let expireLock: @MainActor () -> Void = {
                        vault.lock()
                        app.lockPasscodeSession(manual: false)
                        backgroundLockTask?.cancel()
                        backgroundLockTask = nil
                        backgroundedAt = nil
                        endBackgroundLockTask(matching: taskBox.taskID)
                    }
                    if Thread.isMainThread {
                        MainActor.assumeIsolated {
                            expireLock()
                        }
                    } else {
                        DispatchQueue.main.async {
                            MainActor.assumeIsolated {
                                expireLock()
                            }
                        }
                    }
                }
                taskBox.taskID = startedTaskID
                backgroundLockTaskID = startedTaskID
                backgroundLockTask = Task {
                    defer {
                        endBackgroundLockTask(matching: taskBox.taskID)
                    }
                    try? await Task.sleep(for: .seconds(Self.backgroundAutoLockGraceSeconds))
                    guard !Task.isCancelled, scenePhase == .background else { return }
                    vault.lock()
                    app.lockPasscodeSession(manual: false)
                    backgroundedAt = nil
                    backgroundLockTask = nil
                }
                app.notifications.setActiveThread(nil)
                app.notifications.requestFriendsReconcile()
                app.notifications.flushPendingSnapshot(synchronous: false)
                app.notifications.scheduleBackgroundRefreshIfNeeded(for: app.session)
            } else if newPhase == .inactive {
                if let enteredAt = backgroundedAt,
                   Date().timeIntervalSince(enteredAt) >= Self.backgroundAutoLockGraceSeconds {
                    backgroundLockTask?.cancel()
                    backgroundLockTask = nil
                    backgroundedAt = nil
                    vault.lock()
                    app.lockPasscodeSession(manual: false)
                    endBackgroundLockTaskIfNeeded()
                }
            } else if newPhase == .active {
                backgroundLockTask?.cancel()
                backgroundLockTask = nil
                endBackgroundLockTaskIfNeeded()
                var didAutoLockInBackground = false
                if let enteredAt = backgroundedAt {
                    backgroundedAt = nil
                    if Date().timeIntervalSince(enteredAt) >= Self.backgroundAutoLockGraceSeconds {
                        vault.lock()
                        app.lockPasscodeSession(manual: false)
                        didAutoLockInBackground = true
                    }
                }
                let restoredPendingSession = app.reloadPendingKeychainSessionIfNeeded()
                Task {
                    await vault.refreshBiometryStateAsync()
                    if restoredPendingSession || didAutoLockInBackground {
                        await app.restoreSession()
                    }
                    await app.notifications.refreshAuthorizationState(for: app.session?.userID)
                }
                if !restoredPendingSession {
                    consumePendingNotificationRoute()
                    consumePendingFriendSearchCodeIfReady(routeIfLocked: false)
                }
            }
        }
        .onOpenURL { url in
            handleIncomingURL(url)
        }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataDidBecomeAvailableNotification)) { _ in
            let isProtectedDataAvailable = UIApplication.shared.isProtectedDataAvailable
            SharedStore.clearKeychainOnFreshInstallIfNeeded(
                isProtectedDataAvailable: isProtectedDataAvailable
            )
            app.notifications.migrateLegacySnapshotsIfAvailable(
                isProtectedDataAvailable: isProtectedDataAvailable
            )
            if app.reloadPendingKeychainSessionIfNeeded() {
                Task {
                    await app.restoreSession()
                    await app.notifications.refreshAuthorizationState(for: app.session?.userID)
                }
            }
        }
        .onChange(of: legibilityWeight) { _, newWeight in
            AppTheme.configureTypography(legibilityWeight: newWeight)
        }
        .onChange(of: app.session?.userID) { oldUserID, newUserID in
            if oldUserID != newUserID {
                backgroundLockTask?.cancel()
                backgroundLockTask = nil
                backgroundedAt = nil
                endBackgroundLockTaskIfNeeded()
                activeSheet?.cancelPreflightIfAny()
                pendingSheet?.cancelPreflightIfAny()
                if oldUserID != nil {
                    AppState.clearDailyReminder()
                    pendingFriendSearchCode = nil
                }
                vault.lock()
                vault.purgeAllTemporaryArtifacts()
                let nextVault = EvidenceVaultStore(userScope: newUserID, deferInitialProbe: true)
                vault = nextVault
                Task {
                    await nextVault.hydrateInitialStateIfNeeded()
                }
                pendingCrossTabCase = nil
                pendingOpenCaseID = nil
                pendingOpenCaseIDAfterSheetDismiss = nil
                pendingFriendDestination = nil
                pendingTabAfterSheetDismiss = nil
            }
            if newUserID == nil {
                activeSheet?.cancelPreflightIfAny()
                pendingSheet?.cancelPreflightIfAny()
                activeSheet = nil
                pendingSheet = nil
                selectedTab = .home
            } else {
                reconcileServerPasscodeState()
                consumePendingNotificationRoute()
                consumePendingFriendSearchCodeIfReady(routeIfLocked: true)
            }
        }
        .onChange(of: app.authoritativeProfileSyncNonce) { _, _ in
            reconcileServerPasscodeState()
        }
        .onChange(of: app.isPasscodeUnlocked) { _, unlocked in
            if unlocked {
                consumePendingFriendSearchCodeIfReady(routeIfLocked: false)
            } else if requiresPasscodeForFriends {
                if case .friendSearch = activeSheet {
                    activeSheet?.cancelPreflightIfAny()
                    activeSheet = nil
                }
                if case .friendSearch = pendingSheet {
                    pendingSheet?.cancelPreflightIfAny()
                    pendingSheet = nil
                }
                if case .profile = activeSheet {
                    activeSheet = nil
                }
                if case .profile = pendingSheet {
                    pendingSheet = nil
                }
            }
        }
        .onChange(of: app.notifications.pendingRoute) { _, _ in
            consumePendingNotificationRoute()
        }
        .onAppear {
            consumePendingNotificationRoute()
        }
        .task(id: MessageNotificationPollKey(
            userID: app.session?.userID,
            role: app.session?.role,
            isActive: scenePhase == .active,
            isEnabled: app.notifications.isEnabled
        )) {
            guard scenePhase == .active,
                  app.notifications.isEnabled,
                  app.session?.role == "student",
                  app.session?.userID != nil else {
                return
            }
            var consecutiveErrors = 0
            let initialSuccess = await app.syncMessageNotifications(force: false)
            consecutiveErrors = initialSuccess ? 0 : 1
            while !Task.isCancelled {
                let baseSeconds = consecutiveErrors == 0 ? 30.0 : min(180.0, 30.0 * Double(1 << min(consecutiveErrors, 3)))
                let jitteredSeconds = baseSeconds * Double.random(in: 0.85...1.15)
                try? await Task.sleep(for: .seconds(jitteredSeconds))
                guard !Task.isCancelled,
                      scenePhase == .active,
                      app.notifications.isEnabled,
                      app.session?.role == "student",
                      app.session?.userID != nil else {
                    break
                }
                let succeeded = await app.syncMessageNotifications(force: false)
                consecutiveErrors = succeeded ? 0 : min(consecutiveErrors + 1, 4)
            }
        }
        .task(id: FriendRealtimeConnectionKey(
            userID: app.session?.userID,
            token: app.session?.token,
            serverHost: app.session?.serverHost,
            shouldRun: scenePhase != .background
                && app.session?.role == "student"
                && (app.isPasscodeUnlocked || app.notifications.isInAppTrackingEnabled)
        )) {
            guard scenePhase != .background,
                  let auth = app.session,
                  auth.role == "student",
                  app.isPasscodeUnlocked || app.notifications.isInAppTrackingEnabled else {
                return
            }
            await app.runFriendRealtime(for: auth)
        }
        .task(id: FriendRealtimeConnectionKey(
            userID: app.session?.userID,
            token: app.session?.token,
            serverHost: app.session?.serverHost,
            shouldRun: scenePhase != .background
                && app.session?.role == "student"
                && (app.isPasscodeUnlocked || app.notifications.isInAppTrackingEnabled)
        )) {
            guard scenePhase != .background,
                  let auth = app.session,
                  auth.role == "student",
                  app.isPasscodeUnlocked || app.notifications.isInAppTrackingEnabled else {
                return
            }
            await app.runCaseRealtime(for: auth)
        }
        .task {
            await vault.hydrateInitialStateIfNeeded()
            await app.restoreSession()
            reconcileServerPasscodeState()
        }
    }

    private var privacyShield: some View {
        ZStack {
            AppTheme.canvasBackground
                .ignoresSafeArea()
            VStack(spacing: 14) {
                Image(systemName: "lock.shield.fill")
                    .font(.system(size: 42, weight: .semibold))
                    .foregroundStyle(AppTheme.accentText)
                Text("Kề Bên")
                    .font(AppTheme.font(.title2, weight: .semibold))
                    .foregroundStyle(.primary)
            }
            .padding(.horizontal, 24)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Màn hình bảo vệ riêng tư Kề Bên")
    }

    @ViewBuilder
    private var studentTabView: some View {
        let base = TabView(selection: $selectedTab) {
            HomeTabBadgeHost(
                app: app,
                vault: vault,
                isTabVisible: selectedTab == .home,
                pendingCrossTabCase: $pendingCrossTabCase,
                pendingOpenCaseID: $pendingOpenCaseID,
                onOpenSettings: { presentSheet(.settings) }
            )
            .tabItem {
                Label("Lên tiếng", systemImage: "shield.fill")
            }
            .tag(StudentTab.home)

            EvidenceVaultView(
                app: app,
                vault: vault,
                isTabVisible: selectedTab == .vault,
                onTriggerSensitiveRedReport: { metadataNote, sha256Hash in
                    let summary = [
                        metadataNote.isEmpty ? nil : metadataNote,
                        sha256Hash.isEmpty ? nil : "SHA-256: \(sha256Hash)"
                    ]
                    .compactMap { $0 }
                    .joined(separator: "\n")
                    presentSheet(.report(CrossTabReportDraft(
                        initialCategory: .sensitiveMedia,
                        initialIsWitness: false,
                        initialImminentDanger: true,
                        initialDescription: summary
                    )))
                },
                onCreateReportWithVaultItem: { vaultItem in
                    presentSheet(.report(CrossTabReportDraft(
                        initialCategory: nil,
                        initialIsWitness: false,
                        initialImminentDanger: false,
                        initialDescription: vaultItem?.occurredNote ?? "",
                        initialVaultItem: vaultItem
                    )))
                },
                onOpenSettings: { presentSheet(.settings) }
            )
            .tabItem {
                Label("Két", systemImage: "lock.doc.fill")
            }
            .tag(StudentTab.vault)

            WellnessView(
                app: app,
                vault: vault,
                isTabVisible: selectedTab == .wellness,
                onOpenCompanion: {
                    pendingFriendDestination = .companion
                    selectedTab = .friends
                },
                onOpenReport: {
                    presentSheet(.report(CrossTabReportDraft(
                        initialCategory: nil,
                        initialIsWitness: false,
                        initialImminentDanger: false,
                        initialDescription: ""
                    )))
                },
                onOpenSettings: { presentSheet(.settings) }
            )
            .tabItem {
                Label("Cảm xúc", systemImage: "heart.text.square.fill")
            }
            .tag(StudentTab.wellness)

            FriendsTabBadgeHost(
                app: app,
                vault: vault,
                isTabVisible: selectedTab == .friends,
                pendingOpenDestination: $pendingFriendDestination,
                onOpenSettings: { presentSheet(.settings) },
                onOpenProfile: { presentProfileSheet() },
                onTriggerRedReport: {
                    presentSheet(.report(CrossTabReportDraft(
                        initialCategory: nil,
                        initialIsWitness: false,
                        initialImminentDanger: true,
                        initialDescription: ""
                    )))
                },
                onOpenReport: { prefilledDraft in
                    presentSheet(.report(CrossTabReportDraft(
                        initialCategory: nil,
                        initialIsWitness: false,
                        initialImminentDanger: false,
                        initialDescription: prefilledDraft
                    )))
                },
                onOpenCases: { selectedTab = .home }
            )
            .tabItem {
                Label("Bạn bè", systemImage: "person.2.fill")
            }
            .tag(StudentTab.friends)
        }

        if #available(iOS 18, *) {
            base
                .tabViewStyle(.sidebarAdaptable)
                .overlay(alignment: .top) {
                    InAppBannerHost(
                        notifications: app.notifications,
                        reduceMotion: reduceMotion,
                        onRouteActivated: {
                            consumePendingNotificationRoute()
                        }
                    )
                }
        } else {
            base
                .overlay(alignment: .top) {
                    InAppBannerHost(
                        notifications: app.notifications,
                        reduceMotion: reduceMotion,
                        onRouteActivated: {
                            consumePendingNotificationRoute()
                        }
                    )
                }
        }
    }

    private func endBackgroundLockTaskIfNeeded() {
        guard backgroundLockTaskID != .invalid else { return }
        let taskID = backgroundLockTaskID
        backgroundLockTaskID = .invalid
        UIApplication.shared.endBackgroundTask(taskID)
    }

    private func endBackgroundLockTask(matching taskID: UIBackgroundTaskIdentifier) {
        guard taskID != .invalid, backgroundLockTaskID == taskID else { return }
        backgroundLockTaskID = .invalid
        UIApplication.shared.endBackgroundTask(taskID)
    }

    private var requiresPasscodeForFriends: Bool {
        !app.isPasscodeUnlocked
    }

    private var hasSharedPasscode: Bool {
        (app.session?.hasPasscode ?? false) || vault.hasSharedPasscode
    }

    private func presentProfileSheet() {
        guard app.session?.role == "student" else { return }
        guard app.isPasscodeUnlocked else {
            presentSheet(.passcodeForProfile)
            return
        }
        presentSheet(.profile)
    }

    private func reconcileServerPasscodeState() {
        guard let auth = app.session,
              app.hasAuthoritativeProfileForCurrentSession,
              !auth.hasPasscode,
              vault.matchesUserScope(auth.userID) else {
            return
        }
        vault.clearSharedPasscode()
    }

    private func routeToFriendsForPasscodeUnlock() {
        pendingSheet?.cancelPreflightIfAny()
        pendingSheet = nil
        if activeSheet != nil {
            pendingTabAfterSheetDismiss = .friends
            activeSheet = nil
        } else {
            selectedTab = .friends
        }
    }

    private func presentFriendSearchSheet(initialQuery: String, autoOpenScanner: Bool) {
        guard app.session?.role == "student" else { return }
        if requiresPasscodeForFriends {
            let parsed = FriendCodeParser.parseQRPayload(initialQuery)
                ?? FriendCodeParser.parse(initialQuery)
            let trimmed = initialQuery.trimmingCharacters(in: .whitespacesAndNewlines)
            if let code = parsed ?? (trimmed.isEmpty ? nil : trimmed) {
                pendingFriendSearchCode = code
            }
            routeToFriendsForPasscodeUnlock()
            return
        }
        let preflight: FriendLookupPreflight?
        if let userID = app.session?.userID,
           let parsedCode = FriendCodeParser.parse(initialQuery) {
            preflight = FriendLookupPreflight(code: parsedCode, userID: userID, app: app)
        } else {
            preflight = nil
        }
        presentSheet(.friendSearch(initialQuery: initialQuery, autoOpenScanner: autoOpenScanner, preflight: preflight))
    }

    private func presentSheet(_ sheet: ActiveStudentSheet) {
        if activeSheet == nil {
            activeSheet = sheet
        } else {
            pendingSheet?.cancelPreflightIfAny()
            pendingSheet = sheet
            activeSheet = nil
        }
    }

    private func consumePendingSheet() {
        if let nextTab = pendingTabAfterSheetDismiss {
            pendingTabAfterSheetDismiss = nil
            selectedTab = nextTab
        }
        if let deferredCaseID = pendingOpenCaseIDAfterSheetDismiss {
            pendingOpenCaseIDAfterSheetDismiss = nil
            pendingOpenCaseID = deferredCaseID
        }
        guard let nextSheet = pendingSheet else { return }
        pendingSheet = nil
        if case .profile = nextSheet, !app.isPasscodeUnlocked {
            return
        }
        if case .friendSearch = nextSheet, requiresPasscodeForFriends {
            nextSheet.cancelPreflightIfAny()
            return
        }
        activeSheet = nextSheet
    }

    private func handleIncomingURL(_ url: URL) {
        guard url.scheme?.lowercased() == "keben" else { return }
        var rawCandidate = url.absoluteString
        if let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
           components.host?.lowercased() == "friend" {
            let pathCode = components.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
            if !pathCode.isEmpty {
                rawCandidate = "\(FriendCodeParser.qrSchemePrefix)\(pathCode)"
            }
        }
        guard let code = FriendCodeParser.parseQRPayload(rawCandidate) ?? FriendCodeParser.parse(rawCandidate) else {
            return
        }
        if app.session?.role == "student" {
            if requiresPasscodeForFriends {
                pendingFriendSearchCode = code
                routeToFriendsForPasscodeUnlock()
            } else {
                presentFriendSearchSheet(initialQuery: code, autoOpenScanner: false)
            }
        } else if app.session == nil {
            pendingFriendSearchCode = code
        }
    }

    private func consumePendingFriendSearchCodeIfReady(routeIfLocked: Bool = false) {
        guard let code = pendingFriendSearchCode, app.session?.role == "student" else { return }
        if requiresPasscodeForFriends {
            if routeIfLocked {
                routeToFriendsForPasscodeUnlock()
            }
            return
        }
        pendingFriendSearchCode = nil
        presentFriendSearchSheet(initialQuery: code, autoOpenScanner: false)
    }

    private func consumePendingNotificationRoute() {
        guard let auth = app.session,
              auth.role == "student",
              let thread = app.notifications.consumePendingRoute(matching: auth.userID) else {
            return
        }
        let targetTab: StudentTab
        let caseIDToOpen: String?
        switch thread {
        case .caseThread(let caseID):
            caseIDToOpen = caseID
            targetTab = .home
        case .friend(let friendshipID):
            caseIDToOpen = nil
            pendingFriendDestination = .friend(friendshipID)
            targetTab = .friends
        }
        if activeSheet != nil {
            pendingSheet?.cancelPreflightIfAny()
            pendingSheet = nil
            pendingTabAfterSheetDismiss = targetTab
            if let caseIDToOpen {
                pendingOpenCaseIDAfterSheetDismiss = caseIDToOpen
            }
            activeSheet = nil
        } else {
            if let caseIDToOpen {
                pendingOpenCaseID = caseIDToOpen
            }
            selectedTab = targetTab
        }
    }
}

@MainActor
private struct InAppBannerHost: View {
    let notifications: MessageNotificationCenter
    let reduceMotion: Bool
    let onRouteActivated: () -> Void

    var body: some View {
        ZStack(alignment: .top) {
            if let banner = notifications.activeBanner {
                InAppNotificationBannerView(
                    banner: banner,
                    onTap: {
                        notifications.activateBanner(banner)
                        onRouteActivated()
                    },
                    onDismiss: {
                        if reduceMotion {
                            notifications.dismissBanner()
                        } else {
                            withAnimation(AppTheme.gentleSpring) {
                                notifications.dismissBanner()
                            }
                        }
                    }
                )
                .id(banner.id)
                .transition(reduceMotion ? .opacity : .move(edge: .top).combined(with: .opacity))
                .zIndex(50)
            }
        }
        .animation(reduceMotion ? nil : AppTheme.gentleSpring, value: notifications.activeBanner?.id)
    }
}

private struct HomeTabBadgeHost: View {
    var app: AppState
    var vault: EvidenceVaultStore
    var isTabVisible: Bool
    @Binding var pendingCrossTabCase: CaseItem?
    @Binding var pendingOpenCaseID: String?
    var onOpenSettings: () -> Void

    var body: some View {
        HomeReportView(
            app: app,
            vault: vault,
            isTabVisible: isTabVisible,
            pendingCrossTabCase: $pendingCrossTabCase,
            pendingOpenCaseID: $pendingOpenCaseID,
            onOpenSettings: onOpenSettings
        )
        .badge(app.isPasscodeUnlocked ? app.notifications.unreadCaseCount : 0)
    }
}

private struct FriendsTabBadgeHost: View {
    var app: AppState
    var vault: EvidenceVaultStore
    var isTabVisible: Bool
    @Binding var pendingOpenDestination: FriendDestination?
    var onOpenSettings: () -> Void
    var onOpenProfile: () -> Void
    var onTriggerRedReport: () -> Void
    var onOpenReport: (String) -> Void
    var onOpenCases: () -> Void

    var body: some View {
        FriendsView(
            app: app,
            vault: vault,
            isTabVisible: isTabVisible,
            pendingOpenDestination: $pendingOpenDestination,
            onOpenSettings: onOpenSettings,
            onOpenProfile: onOpenProfile,
            onTriggerRedReport: onTriggerRedReport,
            onOpenReport: onOpenReport,
            onOpenCases: onOpenCases
        )
        .badge(app.isPasscodeUnlocked ? app.notifications.unreadFriendCount : 0)
    }
}

@MainActor
private final class WindowObserverView: UIView {
    var onWindowChange: ((UIWindow?) -> Void)?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        onWindowChange?(window)
    }
}

@MainActor
private struct PrivacyShieldWindowPresenter<ShieldContent: View>: UIViewRepresentable {
    let isPresented: Bool
    let appearance: AppAppearance
    @ViewBuilder let shieldContent: () -> ShieldContent

    final class Coordinator {
        var shieldWindow: UIWindow?
        var latestIsPresented = false
        var latestAppearance: AppAppearance = .system
        var latestContentBuilder: (() -> ShieldContent)?
        var lastAppliedAppearance: AppAppearance?
        var lastAppliedSceneID: ObjectIdentifier?
        var lastAppliedWindowID: ObjectIdentifier?

        @MainActor
        func applyAppearanceIfNeeded(to scene: UIWindowScene?, fallbackWindow: UIWindow?) {
            let sceneID = scene.map { ObjectIdentifier($0) }
            let windowID = fallbackWindow.map { ObjectIdentifier($0) }
            if lastAppliedAppearance == latestAppearance,
               lastAppliedSceneID == sceneID,
               (sceneID != nil || lastAppliedWindowID == windowID) {
                return
            }
            lastAppliedAppearance = latestAppearance
            lastAppliedSceneID = sceneID
            lastAppliedWindowID = windowID
            let style = latestAppearance.userInterfaceStyle
            if let scene {
                for window in scene.windows where window.overrideUserInterfaceStyle != style {
                    window.overrideUserInterfaceStyle = style
                }
            } else if let fallbackWindow, fallbackWindow.overrideUserInterfaceStyle != style {
                fallbackWindow.overrideUserInterfaceStyle = style
            }
        }

        @MainActor
        func update(
            window: UIWindow?,
            isPresented: Bool,
            appearance: AppAppearance,
            contentBuilder: @escaping () -> ShieldContent
        ) {
            let appearanceChanged = latestAppearance != appearance
            latestIsPresented = isPresented
            latestAppearance = appearance
            latestContentBuilder = contentBuilder
            let scene = window?.windowScene
            applyAppearanceIfNeeded(to: scene, fallbackWindow: window)

            if !isPresented {
                if shieldWindow != nil {
                    shieldWindow?.isHidden = true
                    shieldWindow?.rootViewController = nil
                    shieldWindow?.windowScene = nil
                    shieldWindow = nil
                }
                return
            }
            guard let scene else { return }
            if let existingWindow = shieldWindow {
                if appearanceChanged {
                    existingWindow.overrideUserInterfaceStyle = appearance.userInterfaceStyle
                    if let host = existingWindow.rootViewController as? UIHostingController<AnyView> {
                        let styledContent = contentBuilder().preferredColorScheme(appearance.colorScheme)
                        host.rootView = AnyView(styledContent)
                    }
                }
                existingWindow.isHidden = false
                return
            }
            let styledContent = contentBuilder().preferredColorScheme(appearance.colorScheme)
            let createdWindow = UIWindow(windowScene: scene)
            createdWindow.windowLevel = .alert + 1
            createdWindow.backgroundColor = .clear
            createdWindow.overrideUserInterfaceStyle = appearance.userInterfaceStyle
            let host = UIHostingController(rootView: AnyView(styledContent))
            host.view.backgroundColor = .clear
            createdWindow.rootViewController = host
            createdWindow.isHidden = false
            shieldWindow = createdWindow
        }

        @MainActor
        func refreshForWindow(_ window: UIWindow?) {
            guard let builder = latestContentBuilder else {
                applyAppearanceIfNeeded(to: window?.windowScene, fallbackWindow: window)
                return
            }
            update(
                window: window,
                isPresented: latestIsPresented,
                appearance: latestAppearance,
                contentBuilder: builder
            )
        }

        @MainActor
        func tearDown() {
            shieldWindow?.isHidden = true
            shieldWindow?.rootViewController = nil
            shieldWindow?.windowScene = nil
            shieldWindow = nil
            latestContentBuilder = nil
            lastAppliedAppearance = nil
            lastAppliedSceneID = nil
            lastAppliedWindowID = nil
        }
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeUIView(context: Context) -> WindowObserverView {
        let view = WindowObserverView(frame: .zero)
        view.isHidden = true
        view.isUserInteractionEnabled = false
        let coordinator = context.coordinator
        view.onWindowChange = { window in
            coordinator.refreshForWindow(window)
        }
        return view
    }

    func updateUIView(_ uiView: WindowObserverView, context: Context) {
        let coordinator = context.coordinator
        uiView.onWindowChange = { window in
            coordinator.refreshForWindow(window)
        }
        coordinator.update(
            window: uiView.window,
            isPresented: isPresented,
            appearance: appearance,
            contentBuilder: shieldContent
        )
    }

    static func dismantleUIView(_ uiView: WindowObserverView, coordinator: Coordinator) {
        uiView.onWindowChange = nil
        coordinator.tearDown()
    }
}
