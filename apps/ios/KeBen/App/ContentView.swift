import os
import QuartzCore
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
    case passcodeForProfile(biometricNotice: String?)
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
    let isRealtimeHealthy: Bool
}

private struct FriendRealtimeConnectionKey: Equatable {
    let userID: String?
    let token: String?
    let serverHost: String?
    let shouldRun: Bool
}

private final class BackgroundTaskBox: @unchecked Sendable {
    private struct State {
        var taskID: UIBackgroundTaskIdentifier = .invalid
        var didExpire = false
    }

    private let lock = OSAllocatedUnfairLock(initialState: State())

    func store(_ taskID: UIBackgroundTaskIdentifier) -> Bool {
        lock.withLock { state in
            if state.didExpire {
                return false
            }
            state.taskID = taskID
            return true
        }
    }

    func claimForEnd(expired: Bool = false) -> UIBackgroundTaskIdentifier {
        lock.withLock { state in
            if expired {
                state.didExpire = true
            }
            let captured = state.taskID
            state.taskID = .invalid
            return captured
        }
    }
}

struct ContentView: View {
    @Environment(\.legibilityWeight) private var legibilityWeight
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage("keben.appearance") private var appearance = AppAppearance.system
    @State private var app: AppState
    @State private var vault: EvidenceVaultStore
    private static let backgroundAutoLockGraceSeconds: TimeInterval = 20
    private static let isScreenCaptureShieldEnabled = false

    @State private var selectedTab: StudentTab = .home
    @State private var activeSheet: ActiveStudentSheet?
    @State private var pendingSheet: ActiveStudentSheet?
    @State private var pendingTabAfterSheetDismiss: StudentTab?
    @State private var pendingCrossTabCase: CaseItem?
    @State private var pendingOpenCaseID: String?
    @State private var pendingOpenCaseIDAfterSheetDismiss: String?
    @State private var pendingFriendDestination: FriendDestination?
    @State private var pendingWHO5Handoff: WHO5ChatHandoff?
    @State private var pendingFriendSearchCode: String?
    @State private var backgroundedAtUptime: TimeInterval?
    @State private var needsSessionRestoreOnActive = false
    @State private var backgroundLockTask: Task<Void, Never>?
    @State private var backgroundLockTaskBox: BackgroundTaskBox?
    @State private var isScreenCaptured = ContentView.isScreenCaptureShieldEnabled
        && ContentView.isAnyConnectedSceneCaptured()
    @ScaledMetric(relativeTo: .largeTitle) private var privacyShieldIconSize: CGFloat = 42

    init() {
        let initialApp = AppState()
        _app = State(initialValue: initialApp)
        _vault = State(initialValue: EvidenceVaultStore(userScope: initialApp.session?.userID, deferInitialProbe: true))
    }

    var body: some View {
        lifecycleObservedContent
            .task(id: messageNotificationPollKey) {
                await runMessageNotificationPolling()
            }
            .task(id: friendRealtimeConnectionKey) {
                await runFriendRealtimeIfEligible()
            }
            .task(id: caseRealtimeConnectionKey) {
                await runCaseRealtimeIfEligible()
            }
            .task {
                await runInitialSessionBootstrap()
            }
    }

    private var rootContent: some View {
        Group {
            if app.session != nil {
                studentTabView
                    .sheet(item: $activeSheet, onDismiss: consumePendingSheet) { sheet in
                        activeSheetContent(for: sheet)
                    }
                    .background(AppTheme.canvasBackground.ignoresSafeArea())
            } else {
                AuthView(app: app)
            }
        }
        .background(privacyShieldBackground)
        .onChange(of: isScreenCaptured) { _, captured in
            if Self.isScreenCaptureShieldEnabled && captured {
                vault.lock()
                app.lockPasscodeSession(manual: false)
            }
        }
        .onChange(of: app.lastTrustedServerDate) { _, serverDate in
            if let serverDate {
                vault.reconcileTrustedServerDate(serverDate)
            }
        }
        .environment(\.font, AppTheme.font(.body, legibilityWeight: legibilityWeight))
        .environment(\.locale, Locale(identifier: "vi_VN"))
        .preferredColorScheme(appearance.colorScheme)
        .tint(AppTheme.accent)
    }

    private var lifecycleObservedContent: some View {
        rootContent
            .onChange(of: scenePhase) { _, newPhase in
                handleScenePhaseChange(newPhase)
            }
            .onOpenURL { url in
                handleIncomingURL(url)
            }
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataDidBecomeAvailableNotification)) { _ in
                handleProtectedDataDidBecomeAvailable()
            }
            .onChange(of: legibilityWeight) { _, newWeight in
                AppTheme.configureTypography(legibilityWeight: newWeight)
            }
            .onChange(of: app.session?.userID) { oldUserID, newUserID in
                handleSessionUserChange(oldUserID: oldUserID, newUserID: newUserID)
            }
            .onChange(of: app.authoritativeProfileSyncNonce) { _, _ in
                reconcileServerPasscodeState()
            }
            .onChange(of: app.isPasscodeUnlocked) { _, unlocked in
                handlePasscodeUnlockChange(unlocked)
            }
            .onChange(of: app.notifications.pendingRoute) { _, _ in
                consumePendingNotificationRoute()
            }
            .onChange(of: app.passcodeLockEpoch) { _, _ in
                if !app.isPasscodeUnlocked && app.lastLockWasManual {
                    pendingWHO5Handoff = nil
                }
            }
            .onAppear {
                app.notifications.preloadSoundIfActiveAndEnabled()
                consumePendingNotificationRoute()
            }
    }

    @ViewBuilder
    private func activeSheetContent(for sheet: ActiveStudentSheet) -> some View {
        switch sheet {
        case .settings:
            SettingsSheet(
                app: app,
                vault: vault,
                appearance: $appearance,
                onOpenProfile: { biometricNotice in
                    presentProfileSheet(biometricNotice: biometricNotice)
                }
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
        case .passcodeForProfile(let biometricNotice):
            PasscodeSheet(
                app: app,
                vault: vault,
                mode: hasSharedPasscode ? .unlock : .setup,
                reason: hasSharedPasscode
                    ? "Nhập mã 4 số để mở hồ sơ của bạn."
                    : "Tạo mã 4 số để bảo vệ hồ sơ của bạn.",
                biometricReason: "Mở khóa Hồ sơ của bạn.",
                initialErrorMessage: biometricNotice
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
                    pendingWHO5Handoff = nil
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

    private var privacyShieldBackground: some View {
        let captureProtected = Self.isScreenCaptureShieldEnabled && isScreenCaptured
        return PrivacyShieldWindowPresenter(
            isEnabled: true,
            shouldShieldOnInactive: app.session != nil,
            isPresented: (scenePhase != .active && app.session != nil) || captureProtected,
            isScreenCaptureShieldEnabled: Self.isScreenCaptureShieldEnabled,
            isScreenCaptureProtected: captureProtected,
            appearance: appearance,
            onScreenCaptureChange: { captured in
                guard Self.isScreenCaptureShieldEnabled else {
                    if isScreenCaptured {
                        isScreenCaptured = false
                    }
                    return
                }
                if isScreenCaptured != captured {
                    isScreenCaptured = captured
                }
                if captured {
                    vault.lock()
                    app.lockPasscodeSession(manual: false)
                }
            }
        ) {
            privacyShield
        }
    }

    private var isAllRealtimeHealthyForPolling: Bool {
        let friendsHealthy = app.isPasscodeUnlocked
            && app.friendRealtime.isConnected
            && !app.notifications.requiresFriendsReconcile
        let casesHealthy = app.isCaseRealtimeConnected
            && !app.notifications.requiresCasesReconcile
        return friendsHealthy && casesHealthy
    }

    private var messageNotificationPollKey: MessageNotificationPollKey {
        MessageNotificationPollKey(
            userID: app.session?.userID,
            role: app.session?.role,
            isActive: scenePhase == .active,
            isEnabled: app.notifications.isEnabled,
            isRealtimeHealthy: isAllRealtimeHealthyForPolling
        )
    }

    private var friendRealtimeConnectionKey: FriendRealtimeConnectionKey {
        let shouldRun = scenePhase != .background
            && app.session?.role == "student"
            && app.isPasscodeUnlocked
        return FriendRealtimeConnectionKey(
            userID: app.session?.userID,
            token: app.session?.token,
            serverHost: app.session?.serverHost,
            shouldRun: shouldRun
        )
    }

    private var caseRealtimeConnectionKey: FriendRealtimeConnectionKey {
        let canTrackCases = app.isPasscodeUnlocked || app.notifications.isInAppTrackingEnabled
        let shouldRun = scenePhase != .background
            && app.session?.role == "student"
            && canTrackCases
        return FriendRealtimeConnectionKey(
            userID: app.session?.userID,
            token: app.session?.token,
            serverHost: app.session?.serverHost,
            shouldRun: shouldRun
        )
    }

    private func handleScenePhaseChange(_ newPhase: ScenePhase) {
        if newPhase == .background {
            let enteredAtUptime = EvidenceVaultStore.defaultMonotonicUptime()
            backgroundedAtUptime = enteredAtUptime
            backgroundLockTask?.cancel()
            endBackgroundLockTaskIfNeeded()
            let taskBox = BackgroundTaskBox()
            backgroundLockTaskBox = taskBox
            let startedTaskID = UIApplication.shared.beginBackgroundTask(withName: "VaultAutoLock") {
                let expiredID = taskBox.claimForEnd(expired: true)
                let expireLock: @MainActor () -> Void = {
                    vault.lock()
                    app.lockPasscodeSession(manual: false)
                    needsSessionRestoreOnActive = true
                    backgroundLockTask?.cancel()
                    backgroundLockTask = nil
                    backgroundedAtUptime = nil
                    if backgroundLockTaskBox === taskBox {
                        backgroundLockTaskBox = nil
                    }
                    if expiredID != .invalid {
                        UIApplication.shared.endBackgroundTask(expiredID)
                    }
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
            if !taskBox.store(startedTaskID) {
                if startedTaskID != .invalid {
                    UIApplication.shared.endBackgroundTask(startedTaskID)
                }
                if backgroundLockTaskBox === taskBox {
                    backgroundLockTaskBox = nil
                }
            }
            backgroundLockTask = Task {
                defer {
                    if backgroundLockTaskBox === taskBox {
                        backgroundLockTask = nil
                    }
                    endBackgroundLockTask(in: taskBox)
                }
                try? await Task.sleep(for: .seconds(Self.backgroundAutoLockGraceSeconds))
                guard !Task.isCancelled, scenePhase == .background else { return }
                vault.lock()
                app.lockPasscodeSession(manual: false)
                needsSessionRestoreOnActive = true
                backgroundedAtUptime = nil
                async let notificationPurge: Void = app.notifications.removeDeliveredQuickReplyNotifications()
                async let tempCleanup: Void = vault.waitForPendingCleanup()
                _ = await (notificationPurge, tempCleanup)
            }
            app.notifications.setActiveThread(nil)
            app.notifications.requestFriendsReconcile()
            app.notifications.requestCasesReconcile()
            app.notifications.flushPendingSnapshot(synchronous: false)
            app.notifications.scheduleBackgroundRefreshIfNeeded(for: app.session)
        } else if newPhase == .inactive {
            if let enteredAtUptime = backgroundedAtUptime,
               EvidenceVaultStore.defaultMonotonicUptime() - enteredAtUptime >= Self.backgroundAutoLockGraceSeconds {
                backgroundLockTask?.cancel()
                backgroundLockTask = nil
                backgroundedAtUptime = nil
                vault.lock()
                app.lockPasscodeSession(manual: false)
                needsSessionRestoreOnActive = true
                endBackgroundLockTaskIfNeeded()
            }
        } else if newPhase == .active {
            backgroundLockTask?.cancel()
            backgroundLockTask = nil
            endBackgroundLockTaskIfNeeded()
            if let enteredAtUptime = backgroundedAtUptime {
                backgroundedAtUptime = nil
                if EvidenceVaultStore.defaultMonotonicUptime() - enteredAtUptime >= Self.backgroundAutoLockGraceSeconds {
                    vault.lock()
                    app.lockPasscodeSession(manual: false)
                    needsSessionRestoreOnActive = true
                }
            }
            if Self.isScreenCaptureShieldEnabled {
                isScreenCaptured = Self.isAnyConnectedSceneCaptured()
                if isScreenCaptured {
                    vault.lock()
                    app.lockPasscodeSession(manual: false)
                }
            } else if isScreenCaptured {
                isScreenCaptured = false
            }
            let shouldRestoreSession = needsSessionRestoreOnActive
            needsSessionRestoreOnActive = false
            let restoredPendingSession = app.reloadPendingKeychainSessionIfNeeded()
            app.notifications.preloadSoundIfActiveAndEnabled()
            Task {
                async let vaultWork: Void = {
                    await vault.hydrateInitialStateIfNeeded()
                    await vault.refreshBiometryStateAsync()
                }()
                async let sessionWork: Void = {
                    if restoredPendingSession || shouldRestoreSession {
                        await app.restoreSession()
                    }
                }()
                async let notificationAuthWork: Void = app.notifications.refreshAuthorizationState(for: app.session?.userID)
                _ = await (vaultWork, sessionWork, notificationAuthWork)
                if (restoredPendingSession || shouldRestoreSession),
                   let serverDate = app.lastTrustedServerDate {
                    vault.reconcileTrustedServerDate(serverDate)
                }
            }
            if !restoredPendingSession {
                consumePendingNotificationRoute()
                consumePendingFriendSearchCodeIfReady(routeIfLocked: false)
            }
        }
    }

    private func handleProtectedDataDidBecomeAvailable() {
        let isProtectedDataAvailable = UIApplication.shared.isProtectedDataAvailable
        SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: isProtectedDataAvailable
        )
        EvidenceVaultStore.purgeOrphanedTemporaryArtifactsOnLaunchIfNeeded(
            isProtectedDataAvailable: isProtectedDataAvailable
        )
        app.notifications.migrateLegacySnapshotsIfAvailable(
            isProtectedDataAvailable: isProtectedDataAvailable
        )
        let restoredSession = app.reloadPendingKeychainSessionIfNeeded()
        Task {
            await vault.hydrateInitialStateIfNeeded()
            if restoredSession {
                await app.restoreSession()
                if let serverDate = app.lastTrustedServerDate {
                    vault.reconcileTrustedServerDate(serverDate)
                }
                await app.notifications.refreshAuthorizationState(for: app.session?.userID)
            }
            reconcileServerPasscodeState()
        }
    }

    private func handleSessionUserChange(oldUserID: String?, newUserID: String?) {
        if oldUserID != newUserID {
            backgroundLockTask?.cancel()
            backgroundLockTask = nil
            backgroundedAtUptime = nil
            needsSessionRestoreOnActive = false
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
            pendingWHO5Handoff = nil
            pendingTabAfterSheetDismiss = nil
        }
        if newUserID == nil {
            activeSheet?.cancelPreflightIfAny()
            pendingSheet?.cancelPreflightIfAny()
            activeSheet = nil
            pendingSheet = nil
            pendingWHO5Handoff = nil
            selectedTab = .home
        } else {
            reconcileServerPasscodeState()
            consumePendingNotificationRoute()
            consumePendingFriendSearchCodeIfReady(routeIfLocked: true)
        }
    }

    private func handlePasscodeUnlockChange(_ unlocked: Bool) {
        if unlocked {
            consumePendingFriendSearchCodeIfReady(routeIfLocked: false)
        } else if requiresPasscodeForFriends {
            if app.lastLockWasManual {
                pendingWHO5Handoff = nil
            }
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

    private func runMessageNotificationPolling() async {
        guard scenePhase == .active,
              app.notifications.isEnabled,
              app.session?.role == "student",
              app.session?.userID != nil else {
            return
        }
        var consecutiveErrors = 0
        if !isAllRealtimeHealthyForPolling {
            let initialSuccess = await app.syncMessageNotifications(force: false)
            consecutiveErrors = initialSuccess ? 0 : 1
        }
        while !Task.isCancelled {
            let healthy = isAllRealtimeHealthyForPolling
            let baseSeconds: Double
            if healthy {
                baseSeconds = 300.0
            } else {
                baseSeconds = consecutiveErrors == 0 ? 30.0 : min(180.0, 30.0 * Double(1 << min(consecutiveErrors, 3)))
            }
            let jitteredSeconds = baseSeconds * Double.random(in: 0.85...1.15)
            try? await Task.sleep(for: .seconds(jitteredSeconds))
            guard !Task.isCancelled,
                  scenePhase == .active,
                  app.notifications.isEnabled,
                  app.session?.role == "student",
                  app.session?.userID != nil else {
                break
            }
            let succeeded = await app.syncMessageNotifications(force: healthy && isAllRealtimeHealthyForPolling)
            consecutiveErrors = succeeded ? 0 : min(consecutiveErrors + 1, 4)
        }
    }

    private func runFriendRealtimeIfEligible() async {
        guard scenePhase != .background,
              let auth = app.session,
              auth.role == "student",
              app.isPasscodeUnlocked else {
            return
        }
        await app.runFriendRealtime(for: auth)
    }

    private func runCaseRealtimeIfEligible() async {
        guard scenePhase != .background,
              let auth = app.session,
              auth.role == "student",
              app.isPasscodeUnlocked || app.notifications.isInAppTrackingEnabled else {
            return
        }
        await app.runCaseRealtime(for: auth)
    }

    private func runInitialSessionBootstrap() async {
        async let vaultHydrate: Void = vault.hydrateInitialStateIfNeeded()
        async let sessionRestore: Void = app.restoreSession()
        _ = await (vaultHydrate, sessionRestore)
        if let serverDate = app.lastTrustedServerDate {
            vault.reconcileTrustedServerDate(serverDate)
        }
        reconcileServerPasscodeState()
    }

    private var privacyShield: some View {
        ZStack {
            AppTheme.canvasBackground
                .ignoresSafeArea()
            VStack(spacing: 14) {
                Image(systemName: "lock.shield.fill")
                    .font(.system(size: privacyShieldIconSize, weight: .semibold))
                    .foregroundStyle(AppTheme.accentText)
                    .accessibilityHidden(true)
                Text("Kề Bên")
                    .font(AppTheme.font(.title2, weight: .semibold))
                    .foregroundStyle(.primary)
                if Self.isScreenCaptureShieldEnabled && isScreenCaptured {
                    Text("Nội dung tạm ẩn khi đang ghi hoặc chia sẻ màn hình.")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
            }
            .padding(.horizontal, 24)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(
            Self.isScreenCaptureShieldEnabled && isScreenCaptured
                ? "Màn hình bảo vệ riêng tư Kề Bên. Nội dung tạm ẩn khi đang ghi hoặc chia sẻ màn hình."
                : "Màn hình bảo vệ riêng tư Kề Bên"
        )
    }

    private static func isAnyConnectedSceneCaptured() -> Bool {
        for connectedScene in UIApplication.shared.connectedScenes {
            if let windowScene = connectedScene as? UIWindowScene,
               windowScene.traitCollection.sceneCaptureState == .active {
                return true
            }
        }
        return false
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
                onOpenCompanion: { handoff in
                    pendingWHO5Handoff = handoff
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
                pendingWHO5Handoff: $pendingWHO5Handoff,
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
        guard let box = backgroundLockTaskBox else { return }
        backgroundLockTaskBox = nil
        let taskID = box.claimForEnd()
        if taskID != .invalid {
            UIApplication.shared.endBackgroundTask(taskID)
        }
    }

    private func endBackgroundLockTask(in box: BackgroundTaskBox) {
        if backgroundLockTaskBox === box {
            backgroundLockTaskBox = nil
        }
        let taskID = box.claimForEnd()
        if taskID != .invalid {
            UIApplication.shared.endBackgroundTask(taskID)
        }
    }

    private var requiresPasscodeForFriends: Bool {
        !app.isPasscodeUnlocked
    }

    private var hasSharedPasscode: Bool {
        (app.session?.hasPasscode ?? false) || vault.hasSharedPasscode
    }

    private func presentProfileSheet(biometricNotice: String? = nil) {
        guard app.session?.role == "student" else { return }
        guard app.isPasscodeUnlocked else {
            presentSheet(.passcodeForProfile(biometricNotice: biometricNotice))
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
            pendingWHO5Handoff = nil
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
    @Binding var pendingWHO5Handoff: WHO5ChatHandoff?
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
            pendingWHO5Handoff: $pendingWHO5Handoff,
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
    var onSceneCaptureStateChange: ((Bool) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        registerForTraitChanges([UITraitSceneCaptureState.self]) { (self: WindowObserverView, _) in
            self.onSceneCaptureStateChange?(self.traitCollection.sceneCaptureState == .active)
        }
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        onWindowChange?(window)
        onSceneCaptureStateChange?(traitCollection.sceneCaptureState == .active)
    }
}

@MainActor
private struct PrivacyShieldWindowPresenter<ShieldContent: View>: UIViewRepresentable {
    let isEnabled: Bool
    let shouldShieldOnInactive: Bool
    let isPresented: Bool
    let isScreenCaptureShieldEnabled: Bool
    let isScreenCaptureProtected: Bool
    let appearance: AppAppearance
    let onScreenCaptureChange: (Bool) -> Void
    @ViewBuilder let shieldContent: () -> ShieldContent

    @MainActor
    final class Coordinator {
        private var shieldWindow: UIWindow?
        private weak var observedWindow: UIWindow?
        private var latestIsEnabled = false
        private var latestShouldShieldOnInactive = false
        private var latestIsPresented = false
        private var latestIsScreenCaptureShieldEnabled = false
        private var latestIsScreenCaptureProtected = false
        private var isLifecycleInactive = false
        private var isScreenCaptured = false
        private var latestAppearance: AppAppearance = .system
        private var latestContentBuilder: (() -> ShieldContent)?
        private var latestOnScreenCaptureChange: ((Bool) -> Void)?
        private var lastAppliedAppearance: AppAppearance?
        private var lastAppliedCaptureState = false
        private var lastAppliedSceneID: ObjectIdentifier?
        private var lastAppliedWindowID: ObjectIdentifier?
        private struct WeakWindow {
            weak var value: UIWindow?
        }

        private var hiddenUnderlyingWindows: [ObjectIdentifier: WeakWindow] = [:]
        nonisolated(unsafe) private var lifecycleObserverTokens: [NSObjectProtocol] = []

        deinit {
            let tokens = lifecycleObserverTokens
            for token in tokens {
                NotificationCenter.default.removeObserver(token)
            }
        }

        private func installLifecycleObserversIfNeeded() {
            guard lifecycleObserverTokens.isEmpty else { return }
            let center = NotificationCenter.default

            let willResignToken = center.addObserver(
                forName: UIApplication.willResignActiveNotification,
                object: nil,
                queue: nil
            ) { [weak self] _ in
                if Thread.isMainThread {
                    MainActor.assumeIsolated {
                        self?.handleLifecycleDeactivated()
                    }
                } else {
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            self?.handleLifecycleDeactivated()
                        }
                    }
                }
            }

            let didEnterBackgroundToken = center.addObserver(
                forName: UIApplication.didEnterBackgroundNotification,
                object: nil,
                queue: nil
            ) { [weak self] _ in
                if Thread.isMainThread {
                    MainActor.assumeIsolated {
                        self?.handleLifecycleDeactivated()
                    }
                } else {
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            self?.handleLifecycleDeactivated()
                        }
                    }
                }
            }

            let sceneWillDeactivateToken = center.addObserver(
                forName: UIScene.willDeactivateNotification,
                object: nil,
                queue: nil
            ) { [weak self] notification in
                if Thread.isMainThread {
                    let senderID = (notification.object as? AnyObject).map { ObjectIdentifier($0) }
                    MainActor.assumeIsolated {
                        self?.handleSceneDeactivated(sceneID: senderID)
                    }
                } else {
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            self?.handleLifecycleDeactivated()
                        }
                    }
                }
            }

            let didBecomeActiveToken = center.addObserver(
                forName: UIApplication.didBecomeActiveNotification,
                object: nil,
                queue: nil
            ) { [weak self] _ in
                if Thread.isMainThread {
                    MainActor.assumeIsolated {
                        self?.handleLifecycleActivated()
                    }
                } else {
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            self?.handleLifecycleActivated()
                        }
                    }
                }
            }

            let sceneDidActivateToken = center.addObserver(
                forName: UIScene.didActivateNotification,
                object: nil,
                queue: nil
            ) { [weak self] notification in
                if Thread.isMainThread {
                    let senderID = (notification.object as? AnyObject).map { ObjectIdentifier($0) }
                    MainActor.assumeIsolated {
                        self?.handleSceneActivated(sceneID: senderID)
                    }
                } else {
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            self?.handleLifecycleActivated()
                        }
                    }
                }
            }

            lifecycleObserverTokens = [
                willResignToken,
                didEnterBackgroundToken,
                sceneWillDeactivateToken,
                didBecomeActiveToken,
                sceneDidActivateToken
            ]
        }

        private func currentScreenCapturedState() -> Bool {
            if let window = observedWindow {
                return window.traitCollection.sceneCaptureState == .active
            }
            for connectedScene in UIApplication.shared.connectedScenes {
                if let windowScene = connectedScene as? UIWindowScene,
                   windowScene.traitCollection.sceneCaptureState == .active {
                    return true
                }
            }
            return false
        }

        private func shouldPresentShield() -> Bool {
            let inactiveProtection = latestShouldShieldOnInactive && isLifecycleInactive
            let captureProtection = latestIsScreenCaptureShieldEnabled && (isScreenCaptured || latestIsScreenCaptureProtected)
            return latestIsEnabled && (latestIsPresented || inactiveProtection || captureProtection)
        }

        private func restoreUnderlyingWindowAccessibility() {
            guard !hiddenUnderlyingWindows.isEmpty else { return }
            for entry in hiddenUnderlyingWindows.values {
                entry.value?.accessibilityElementsHidden = false
            }
            hiddenUnderlyingWindows.removeAll()
        }

        private func hideShieldWindow() {
            let wasVisible = shieldWindow.map { !$0.isHidden } ?? false
            shieldWindow?.isUserInteractionEnabled = false
            shieldWindow?.isHidden = true
            restoreUnderlyingWindowAccessibility()
            if wasVisible {
                UIAccessibility.post(notification: .screenChanged, argument: nil)
            }
        }

        private func applyCurrentShieldVisibility() {
            guard latestIsEnabled, let scene = observedWindow?.windowScene else {
                hideShieldWindow()
                return
            }
            if shouldPresentShield() {
                showShieldSynchronously(in: scene)
            } else {
                hideShieldWindow()
            }
        }

        private func handleSceneDeactivated(sceneID: ObjectIdentifier?) {
            if let currentScene = observedWindow?.windowScene,
               let sceneID,
               ObjectIdentifier(currentScene) != sceneID {
                return
            }
            handleLifecycleDeactivated()
        }

        private func handleSceneActivated(sceneID: ObjectIdentifier?) {
            if let currentScene = observedWindow?.windowScene,
               let sceneID,
               ObjectIdentifier(currentScene) != sceneID {
                return
            }
            handleLifecycleActivated()
        }

        private func handleLifecycleDeactivated() {
            isLifecycleInactive = true
            applyCurrentShieldVisibility()
        }

        private func handleLifecycleActivated() {
            isLifecycleInactive = false
            let captured = latestIsScreenCaptureShieldEnabled ? currentScreenCapturedState() : false
            isScreenCaptured = captured
            if latestIsScreenCaptureShieldEnabled {
                latestOnScreenCaptureChange?(captured)
            }
            applyCurrentShieldVisibility()
        }

        func handleSceneCaptureTraitChanged(isCaptured: Bool) {
            guard latestIsScreenCaptureShieldEnabled else {
                if isScreenCaptured {
                    isScreenCaptured = false
                    applyCurrentShieldVisibility()
                }
                return
            }
            isScreenCaptured = isCaptured
            latestOnScreenCaptureChange?(isCaptured)
            if let scene = observedWindow?.windowScene, shouldPresentShield() {
                _ = ensurePrewarmedShieldWindow(in: scene, contentNeedsRefresh: true)
            }
            applyCurrentShieldVisibility()
        }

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

        private func destroyShieldWindow() {
            let wasVisible = shieldWindow.map { !$0.isHidden } ?? false
            shieldWindow?.isHidden = true
            shieldWindow?.rootViewController = nil
            shieldWindow?.windowScene = nil
            shieldWindow = nil
            restoreUnderlyingWindowAccessibility()
            if wasVisible {
                UIAccessibility.post(notification: .screenChanged, argument: nil)
            }
        }

        @discardableResult
        private func ensurePrewarmedShieldWindow(
            in scene: UIWindowScene,
            contentNeedsRefresh: Bool
        ) -> UIWindow? {
            if let existingWindow = shieldWindow, existingWindow.windowScene === scene {
                if contentNeedsRefresh {
                    existingWindow.overrideUserInterfaceStyle = latestAppearance.userInterfaceStyle
                    existingWindow.backgroundColor = AppTheme.canvasUIColor
                    existingWindow.accessibilityViewIsModal = true
                    if let host = existingWindow.rootViewController as? UIHostingController<AnyView>,
                       let contentBuilder = latestContentBuilder {
                        let styledContent = contentBuilder().preferredColorScheme(latestAppearance.colorScheme)
                        host.view.backgroundColor = AppTheme.canvasUIColor
                        host.rootView = AnyView(styledContent)
                    }
                }
                return existingWindow
            }
            if shieldWindow != nil {
                destroyShieldWindow()
            }
            guard let contentBuilder = latestContentBuilder else { return nil }
            let styledContent = contentBuilder().preferredColorScheme(latestAppearance.colorScheme)
            let createdWindow = UIWindow(windowScene: scene)
            createdWindow.windowLevel = .alert + 1
            createdWindow.backgroundColor = AppTheme.canvasUIColor
            createdWindow.isOpaque = true
            createdWindow.accessibilityViewIsModal = true
            createdWindow.overrideUserInterfaceStyle = latestAppearance.userInterfaceStyle
            createdWindow.isUserInteractionEnabled = false
            let host = UIHostingController(rootView: AnyView(styledContent))
            host.view.backgroundColor = AppTheme.canvasUIColor
            host.view.isOpaque = true
            createdWindow.rootViewController = host
            createdWindow.frame = scene.coordinateSpace.bounds
            createdWindow.isHidden = true
            createdWindow.layoutIfNeeded()
            shieldWindow = createdWindow
            return createdWindow
        }

        private func showShieldSynchronously(in scene: UIWindowScene) {
            guard let window = ensurePrewarmedShieldWindow(in: scene, contentNeedsRefresh: false) else {
                return
            }
            let wasHidden = window.isHidden
            let isCaptureActive = latestIsScreenCaptureShieldEnabled && (isScreenCaptured || latestIsScreenCaptureProtected)
            if isCaptureActive || wasHidden {
                for sceneWindow in scene.windows where sceneWindow !== window {
                    sceneWindow.endEditing(true)
                }
                UIApplication.shared.sendAction(
                    #selector(UIResponder.resignFirstResponder),
                    to: nil,
                    from: nil,
                    for: nil
                )
            }
            for sceneWindow in scene.windows where sceneWindow !== window {
                if !sceneWindow.accessibilityElementsHidden {
                    sceneWindow.accessibilityElementsHidden = true
                }
                hiddenUnderlyingWindows[ObjectIdentifier(sceneWindow)] = WeakWindow(value: sceneWindow)
            }
            window.frame = scene.coordinateSpace.bounds
            window.overrideUserInterfaceStyle = latestAppearance.userInterfaceStyle
            window.backgroundColor = AppTheme.canvasUIColor
            window.accessibilityViewIsModal = true
            window.isUserInteractionEnabled = isCaptureActive
            if let host = window.rootViewController {
                host.view.backgroundColor = AppTheme.canvasUIColor
            }
            window.isHidden = false
            window.layoutIfNeeded()
            window.rootViewController?.view.layoutIfNeeded()
            CATransaction.flush()
            if wasHidden {
                UIAccessibility.post(notification: .screenChanged, argument: window)
            }
        }

        func update(
            window: UIWindow?,
            isEnabled: Bool,
            shouldShieldOnInactive: Bool,
            isPresented: Bool,
            isScreenCaptureShieldEnabled: Bool,
            isScreenCaptureProtected: Bool,
            appearance: AppAppearance,
            onScreenCaptureChange: @escaping (Bool) -> Void,
            contentBuilder: @escaping () -> ShieldContent
        ) {
            installLifecycleObserversIfNeeded()
            let effectiveCaptureProtected = isScreenCaptureShieldEnabled && isScreenCaptureProtected
            let appearanceChanged = latestAppearance != appearance
            let captureStateChanged = lastAppliedCaptureState != effectiveCaptureProtected
            observedWindow = window
            latestIsEnabled = isEnabled
            latestShouldShieldOnInactive = shouldShieldOnInactive
            latestIsPresented = isPresented
            latestIsScreenCaptureShieldEnabled = isScreenCaptureShieldEnabled
            latestIsScreenCaptureProtected = effectiveCaptureProtected
            latestAppearance = appearance
            latestOnScreenCaptureChange = onScreenCaptureChange
            latestContentBuilder = contentBuilder
            lastAppliedCaptureState = effectiveCaptureProtected
            isScreenCaptured = isScreenCaptureShieldEnabled ? currentScreenCapturedState() : false
            let scene = window?.windowScene
            applyAppearanceIfNeeded(to: scene, fallbackWindow: window)

            if !isEnabled {
                isLifecycleInactive = false
                isScreenCaptured = false
                destroyShieldWindow()
                return
            }

            guard let scene else { return }
            if !isPresented && scene.activationState == .foregroundActive && UIApplication.shared.applicationState == .active {
                isLifecycleInactive = false
            }

            _ = ensurePrewarmedShieldWindow(
                in: scene,
                contentNeedsRefresh: appearanceChanged || captureStateChanged
            )
            if shouldPresentShield() {
                showShieldSynchronously(in: scene)
            } else {
                hideShieldWindow()
            }
        }

        func refreshForWindow(_ window: UIWindow?) {
            observedWindow = window
            guard let builder = latestContentBuilder,
                  let captureCallback = latestOnScreenCaptureChange else {
                applyAppearanceIfNeeded(to: window?.windowScene, fallbackWindow: window)
                return
            }
            update(
                window: window,
                isEnabled: latestIsEnabled,
                shouldShieldOnInactive: latestShouldShieldOnInactive,
                isPresented: latestIsPresented,
                isScreenCaptureShieldEnabled: latestIsScreenCaptureShieldEnabled,
                isScreenCaptureProtected: latestIsScreenCaptureProtected,
                appearance: latestAppearance,
                onScreenCaptureChange: captureCallback,
                contentBuilder: builder
            )
        }

        func tearDown() {
            let tokens = lifecycleObserverTokens
            lifecycleObserverTokens.removeAll()
            for token in tokens {
                NotificationCenter.default.removeObserver(token)
            }
            isLifecycleInactive = false
            isScreenCaptured = false
            latestIsScreenCaptureShieldEnabled = false
            lastAppliedCaptureState = false
            observedWindow = nil
            destroyShieldWindow()
            latestContentBuilder = nil
            latestOnScreenCaptureChange = nil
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
        view.onSceneCaptureStateChange = { captured in
            coordinator.handleSceneCaptureTraitChanged(isCaptured: captured)
        }
        return view
    }

    func updateUIView(_ uiView: WindowObserverView, context: Context) {
        let coordinator = context.coordinator
        uiView.onWindowChange = { window in
            coordinator.refreshForWindow(window)
        }
        uiView.onSceneCaptureStateChange = { captured in
            coordinator.handleSceneCaptureTraitChanged(isCaptured: captured)
        }
        coordinator.update(
            window: uiView.window,
            isEnabled: isEnabled,
            shouldShieldOnInactive: shouldShieldOnInactive,
            isPresented: isPresented,
            isScreenCaptureShieldEnabled: isScreenCaptureShieldEnabled,
            isScreenCaptureProtected: isScreenCaptureProtected,
            appearance: appearance,
            onScreenCaptureChange: onScreenCaptureChange,
            contentBuilder: shieldContent
        )
    }

    static func dismantleUIView(_ uiView: WindowObserverView, coordinator: Coordinator) {
        uiView.onWindowChange = nil
        uiView.onSceneCaptureStateChange = nil
        coordinator.tearDown()
    }
}
