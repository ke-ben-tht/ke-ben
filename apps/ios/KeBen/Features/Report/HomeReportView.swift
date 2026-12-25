import SwiftUI
import UIKit

struct HomeReportView: View {
    var app: AppState
    var vault: EvidenceVaultStore
    var isTabVisible: Bool
    @Binding var pendingCrossTabCase: CaseItem?
    @Binding var pendingOpenCaseID: String?
    var onOpenSettings: () -> Void = {}

    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @ScaledMetric(relativeTo: .body) private var lockedCasesIconWidth: CGFloat = 22
    @State private var navigationPath: [String] = []
    @State private var reportDraft: ReportLaunchDraft?
    @State private var showsCasesPasscodeSheet = false
    @State private var caseAfterUnlock: String?
    @State private var caseAfterReportDismissal: String?
    @State private var cases: [CaseItem] = []
    @State private var openCases: [CaseItem] = []
    @State private var closedCases: [CaseItem] = []
    @State private var caseRelativeTimes: [String: String] = [:]
    @State private var isLoadingCases = false
    @State private var casesError: (message: String, network: Bool)?
    @State private var hasLoadedOnce = false
    @State private var mutationEpoch = 0
    @State private var loadGeneration = 0
    @State private var loadedSessionUserID: String?
    @State private var haptics = UrgentHaptics()
    @State private var showsDialFallbackAlert = false
    @State private var statusToast: StatusToast?
    @State private var caseChatDrafts: [String: String] = [:]
    @State private var resumeCaseAfterUnlock: String?
    @State private var selectCaseChatNonce = 0
    @State private var needsRealtimeCasesRefresh = false
    @State private var realtimeRefreshTask: Task<Void, Never>?

    init(
        app: AppState,
        vault: EvidenceVaultStore = EvidenceVaultStore(),
        isTabVisible: Bool = true,
        pendingCrossTabCase: Binding<CaseItem?> = .constant(nil),
        pendingOpenCaseID: Binding<String?> = .constant(nil),
        onOpenSettings: @escaping () -> Void = {}
    ) {
        self.app = app
        self.vault = vault
        self.isTabVisible = isTabVisible
        _pendingCrossTabCase = pendingCrossTabCase
        _pendingOpenCaseID = pendingOpenCaseID
        self.onOpenSettings = onOpenSettings
    }

    private var isStudentAccount: Bool {
        (app.session?.role ?? "student") == "student"
    }

    private var canViewCases: Bool {
        app.session?.role == "student" && app.isPasscodeUnlocked
    }

    private var hasSharedPasscode: Bool {
        (app.session?.hasPasscode ?? false) || vault.hasSharedPasscode
    }

    private var quickReportLabel: String {
        app.session?.prefs.effectiveQuickReportLabel ?? "Nói ra ngay"
    }

    private var silentVibrateEnabled: Bool {
        app.session?.prefs.isSilentVibrateEnabled ?? false
    }

    private func applyCases(_ nextCases: [CaseItem], recordInAppCache: Bool = false) {
        cases = nextCases
        var open: [CaseItem] = []
        var closed: [CaseItem] = []
        open.reserveCapacity(nextCases.count)
        let now = Date()
        var formattedTimes: [String: String] = [:]
        formattedTimes.reserveCapacity(nextCases.count)
        for item in nextCases {
            if item.status == .closed {
                closed.append(item)
            } else {
                open.append(item)
            }
            formattedTimes[item.id] = Self.formattedRelativeTime(for: item, now: now)
        }
        openCases = open
        closedCases = closed
        caseRelativeTimes = formattedTimes
        if recordInAppCache {
            app.recordFetchedCases(nextCases)
        }
    }

    private func refreshCaseRelativeTimes() {
        guard !cases.isEmpty else { return }
        let now = Date()
        var formattedTimes: [String: String] = [:]
        formattedTimes.reserveCapacity(cases.count)
        for item in cases {
            formattedTimes[item.id] = Self.formattedRelativeTime(for: item, now: now)
        }
        if caseRelativeTimes != formattedTimes {
            caseRelativeTimes = formattedTimes
        }
    }

    private static func formattedRelativeTime(for item: CaseItem, now: Date) -> String {
        let source = item.updated_at.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? item.created_at
            : item.updated_at
        return CaseTextFormat.relativeTimestamp(source, relativeTo: now)
    }

    private struct HomePollKey: Equatable {
        let userID: String?
        let isActive: Bool
        var isRealtimeConnected: Bool = false
    }

    var body: some View {
        NavigationStack(path: $navigationPath) {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    if let session = app.session, session.role != "student" {
                        nonStudentNotice(role: session.role)
                    } else {
                        ReportActionSection(
                            quickReportLabel: quickReportLabel,
                            silentMode: silentVibrateEnabled,
                            isReportSheetPresented: reportDraft != nil,
                            haptics: haptics,
                            onTriggerUrgent: {
                                guard reportDraft == nil else { return }
                                reportDraft = ReportLaunchDraft(
                                    initialCategory: nil,
                                    initialIsWitness: false,
                                    initialImminentDanger: true,
                                    initialDescription: ""
                                )
                            },
                            onOpenStandardReport: {
                                guard reportDraft == nil else { return }
                                reportDraft = ReportLaunchDraft(
                                    initialCategory: nil,
                                    initialIsWitness: false,
                                    initialImminentDanger: false,
                                    initialDescription: ""
                                )
                            }
                        )

                        Divider()

                        if canViewCases {
                            myCasesSection
                        } else {
                            lockedCasesSection
                        }
                    }
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.top, AppLayout.pageTop)
                .padding(.bottom, AppLayout.pageBottom)
                .frame(maxWidth: AppLayout.readingMaxWidth)
                .frame(maxWidth: .infinity)
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle("Lên tiếng")
            .navigationBarTitleDisplayMode(.large)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(action: onOpenSettings) {
                        Label("Cài đặt", systemImage: "gearshape")
                    }
                }

                if isStudentAccount {
                    ToolbarItem(placement: .topBarTrailing) {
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
                        .accessibilityLabel("Gọi Tổng đài 111 miễn phí 24/7")
                    }
                }
            }
            .navigationDestination(for: String.self) { caseID in
                if canViewCases {
                    CaseDetailView(
                        app: app,
                        vault: vault,
                        caseID: caseID,
                        initialDraft: caseChatDrafts[caseID] ?? "",
                        selectChatNonce: selectCaseChatNonce,
                        isTabVisible: isTabVisible,
                        onDraftChanged: { targetCaseID, updatedDraft in
                            guard app.session != nil,
                                  !(app.lastLockWasManual && !canViewCases) else {
                                return
                            }
                            if updatedDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                caseChatDrafts.removeValue(forKey: targetCaseID)
                            } else {
                                caseChatDrafts[targetCaseID] = updatedDraft
                            }
                        },
                        onCaseUpdated: { updated in
                            upsertCase(updated)
                        },
                        onCaseDeleted: { deletedID in
                            caseChatDrafts.removeValue(forKey: deletedID)
                            removeCase(id: deletedID)
                        }
                    )
                    .id(caseID)
                }
            }
            .refreshable {
                await loadCases(showSpinner: false, maxAge: 0)
            }
            .task(id: HomePollKey(userID: app.session?.userID, isActive: canViewCases)) {
                let currentUserID = app.session?.userID
                let shouldResetNavigation = currentUserID == nil
                    || (loadedSessionUserID != nil && loadedSessionUserID != currentUserID)
                loadedSessionUserID = currentUserID
                if shouldResetNavigation {
                    applyCases([])
                    navigationPath = []
                    reportDraft = nil
                    showsCasesPasscodeSheet = false
                    caseAfterUnlock = nil
                    caseAfterReportDismissal = nil
                    resumeCaseAfterUnlock = nil
                    caseChatDrafts.removeAll()
                }
                casesError = nil
                isLoadingCases = false
                hasLoadedOnce = false
                mutationEpoch += 1
                loadGeneration += 1
                guard canViewCases else {
                    return
                }
                await loadCases(showSpinner: true, maxAge: 8)
            }
            .task(id: HomePollKey(
                userID: app.session?.userID,
                isActive: scenePhase == .active && isTabVisible && canViewCases && navigationPath.isEmpty && reportDraft == nil,
                isRealtimeConnected: app.isCaseRealtimeConnected
            )) {
                guard scenePhase == .active,
                      isTabVisible,
                      canViewCases,
                      navigationPath.isEmpty,
                      reportDraft == nil,
                      !app.isCaseRealtimeConnected else {
                    return
                }
                var consecutiveErrors = 0
                while !Task.isCancelled {
                    let baseSeconds = consecutiveErrors == 0 ? 24.0 : min(120.0, 24.0 * Double(1 << min(consecutiveErrors, 3)))
                    let jitteredSeconds = baseSeconds * Double.random(in: 0.85...1.15)
                    try? await Task.sleep(for: .seconds(jitteredSeconds))
                    guard !Task.isCancelled,
                          scenePhase == .active,
                          isTabVisible,
                          canViewCases,
                          navigationPath.isEmpty,
                          reportDraft == nil,
                          !app.isCaseRealtimeConnected else {
                        break
                    }
                    if isLoadingCases { continue }
                    let succeeded = await loadCases(showSpinner: false, isBackgroundPoll: true, maxAge: 10)
                    consecutiveErrors = succeeded ? 0 : min(consecutiveErrors + 1, 4)
                }
            }
            .onAppear {
                consumePendingCrossTabUpdates()
                refreshCaseRelativeTimes()
                drainPendingRealtimeCasesRefreshIfPossible()
            }
            .onDisappear {
                realtimeRefreshTask?.cancel()
                realtimeRefreshTask = nil
            }
            .onChange(of: scenePhase) { _, phase in
                if phase == .active {
                    refreshCaseRelativeTimes()
                    drainPendingRealtimeCasesRefreshIfPossible()
                }
            }
            .onChange(of: isTabVisible) { _, visible in
                if visible {
                    drainPendingRealtimeCasesRefreshIfPossible()
                }
            }
            .onChange(of: app.notifications.caseListEventSequence) { _, _ in
                guard canViewCases else { return }
                guard scenePhase == .active,
                      isTabVisible,
                      navigationPath.isEmpty,
                      reportDraft == nil else {
                    needsRealtimeCasesRefresh = true
                    return
                }
                scheduleRealtimeCasesRefresh()
            }
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.significantTimeChangeNotification)) { _ in
                refreshCaseRelativeTimes()
            }
            .onChange(of: pendingCrossTabCase) { _, _ in
                consumePendingCrossTabUpdates()
            }
            .onChange(of: pendingOpenCaseID) { _, _ in
                consumePendingCrossTabUpdates()
            }
            .onChange(of: canViewCases) { _, unlocked in
                if unlocked {
                    if caseAfterUnlock == nil, let resumedCaseID = resumeCaseAfterUnlock {
                        resumeCaseAfterUnlock = nil
                        openCase(resumedCaseID)
                    } else {
                        resumeCaseAfterUnlock = nil
                    }
                } else {
                    if !app.lastLockWasManual && app.session != nil {
                        if let activeCaseID = navigationPath.last {
                            resumeCaseAfterUnlock = activeCaseID
                        }
                    } else {
                        resumeCaseAfterUnlock = nil
                        caseChatDrafts.removeAll()
                    }
                    realtimeRefreshTask?.cancel()
                    realtimeRefreshTask = nil
                    needsRealtimeCasesRefresh = false
                    navigationPath = []
                    applyCases([])
                }
            }
            .onChange(of: navigationPath) { _, newPath in
                if newPath.isEmpty {
                    if needsRealtimeCasesRefresh {
                        drainPendingRealtimeCasesRefreshIfPossible()
                    } else if hasLoadedOnce,
                              isStudentAccount,
                              (app.cachedCasesAge() ?? .infinity) >= 24 {
                        Task { await loadCases(showSpinner: false, isBackgroundPoll: true, maxAge: 10) }
                    }
                }
            }
            .statusToast($statusToast)
            .hotlineFallbackAlert(isPresented: $showsDialFallbackAlert)
            .sheet(item: $reportDraft, onDismiss: openCaseAfterReportDismissal) { draft in
                ReportFlowView(
                    app: app,
                    vault: vault,
                    initialCategory: draft.initialCategory,
                    initialIsWitness: draft.initialIsWitness,
                    initialImminentDanger: draft.initialImminentDanger,
                    initialDescription: draft.initialDescription,
                    initialVaultItem: draft.initialVaultItem,
                    onCaseCreated: { created in
                        upsertCase(created)
                    },
                    onOpenCase: { created in
                        upsertCase(created)
                        caseAfterReportDismissal = created.id
                        reportDraft = nil
                    }
                )
            }
            .sheet(isPresented: $showsCasesPasscodeSheet, onDismiss: finishCasesPasscodeSheet) {
                PasscodeSheet(
                    app: app,
                    vault: vault,
                    mode: hasSharedPasscode ? .unlock : .setup,
                    reason: "Nhập mã 4 số để xem hồ sơ.",
                    biometricReason: "Mở khóa hồ sơ báo cáo."
                ) {
                    app.unlockPasscodeSession()
                }
            }
        }
    }

    private func nonStudentNotice(role: String) -> some View {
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

            Text("Xử lý hồ sơ trên cổng Web.")
                .font(AppTheme.body)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var lockedCasesSection: some View {
        Button {
            showsCasesPasscodeSheet = true
        } label: {
            HStack(spacing: 12) {
                Image(systemName: "lock.fill")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(AppTheme.accentText)
                    .frame(minWidth: lockedCasesIconWidth)
                    .accessibilityHidden(true)

                Text("Hồ sơ")
                    .font(AppTheme.title3)
                    .foregroundStyle(.primary)

                Spacer(minLength: 8)

                Text(hasSharedPasscode ? "Mở khóa" : "Đặt mã")
                    .font(AppTheme.detailMedium)
                    .foregroundStyle(.secondary)

                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
            }
            .frame(maxWidth: .infinity, minHeight: 50)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(hasSharedPasscode ? "Mở khóa hồ sơ" : "Đặt mã khóa hồ sơ")
    }

    private var myCasesSection: some View {
        let open = openCases
        let closed = closedCases

        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text("Hồ sơ")
                    .font(AppTheme.title3)
                    .accessibilityAddTraits(.isHeader)

                Spacer(minLength: 0)

                if isLoadingCases && !cases.isEmpty {
                    ProgressView()
                        .controlSize(.small)
                        .accessibilityHidden(true)
                } else if !open.isEmpty {
                    Text("\(open.count) đang mở")
                        .font(AppTheme.captionSemibold.monospacedDigit())
                        .foregroundStyle(.secondary)
                }

                Button {
                    app.lockPasscodeSession()
                } label: {
                    Label("Khóa hồ sơ", systemImage: "lock")
                        .labelStyle(.iconOnly)
                        .foregroundStyle(.secondary)
                        .frame(width: 44, height: 44, alignment: .trailing)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }

            if isLoadingCases && cases.isEmpty {
                HStack(spacing: 10) {
                    RunningShield(size: 64, isVisible: isTabVisible)
                    Text("Đang tải…")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .center)
                .padding(.vertical, 24)
            } else if let casesError {
                if cases.isEmpty {
                    VStack(spacing: 12) {
                        if casesError.network {
                            ShieldPose(.umbrella, size: 72)
                        }
                        Label(casesError.message, systemImage: "exclamationmark.triangle")
                            .font(AppTheme.detail)
                            .foregroundStyle(AppTheme.statusWarning)
                            .fixedSize(horizontal: false, vertical: true)
                        Button {
                            Task { await loadCases(showSpinner: true) }
                        } label: {
                            Label("Thử lại", systemImage: "arrow.clockwise")
                                .font(AppTheme.detailSemibold)
                                .padding(.horizontal, 6)
                                .frame(minHeight: AppLayout.minTouchTarget)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                    }
                    .frame(maxWidth: 320)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.vertical, 24)
                } else {
                    VStack(alignment: .leading, spacing: 10) {
                        NoticeBanner(
                            symbol: "exclamationmark.triangle.fill",
                            tint: AppTheme.statusWarning,
                            text: casesError.message
                        )
                        Button {
                            Task { await loadCases(showSpinner: true) }
                        } label: {
                            Label("Thử lại", systemImage: "arrow.clockwise")
                                .font(AppTheme.detailSemibold)
                                .padding(.horizontal, 6)
                                .frame(minHeight: AppLayout.minTouchTarget)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                    }
                    .padding(.vertical, 4)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }

            if hasLoadedOnce && !isLoadingCases && cases.isEmpty && casesError == nil {
                VStack(spacing: 6) {
                    ShieldPose(.rest, size: 72)
                    Text("Chưa có hồ sơ")
                        .font(AppTheme.detailMedium)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .center)
                .padding(.vertical, 24)
            } else if !cases.isEmpty {
                VStack(alignment: .leading, spacing: 14) {
                    if !open.isEmpty {
                        groupedCaseList(open)
                    }

                    if !closed.isEmpty {
                        VStack(alignment: .leading, spacing: 6) {
                            if !open.isEmpty {
                                Text("Đã đóng")
                                    .font(AppTheme.captionSemibold)
                                    .foregroundStyle(.secondary)
                            }
                            groupedCaseList(closed, dimmed: true)
                        }
                    }
                }
            }
        }
    }

    private func groupedCaseList(_ items: [CaseItem], dimmed: Bool = false) -> some View {
        let lastItemID = items.last?.id
        return LazyVStack(spacing: 0) {
            ForEach(items) { item in
                NavigationLink(value: item.id) {
                    CaseSummaryRow(
                        item: item,
                        isClosedSection: dimmed,
                        relativeTime: caseRelativeTimes[item.id] ?? "",
                        notifications: app.notifications
                    )
                    .equatable()
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))

                if item.id != lastItemID {
                    Divider()
                        .padding(.leading, 18)
                }
            }
        }
    }

    private func scheduleRealtimeCasesRefresh() {
        if isLoadingCases {
            needsRealtimeCasesRefresh = true
            return
        }
        needsRealtimeCasesRefresh = false
        realtimeRefreshTask?.cancel()
        realtimeRefreshTask = Task {
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled,
                  scenePhase == .active,
                  isTabVisible,
                  canViewCases,
                  navigationPath.isEmpty,
                  reportDraft == nil else {
                if !Task.isCancelled && canViewCases {
                    needsRealtimeCasesRefresh = true
                }
                return
            }
            _ = await loadCases(showSpinner: false, isBackgroundPoll: true, maxAge: 0)
            realtimeRefreshTask = nil
            if needsRealtimeCasesRefresh {
                drainPendingRealtimeCasesRefreshIfPossible()
            }
        }
    }

    private func drainPendingRealtimeCasesRefreshIfPossible() {
        guard needsRealtimeCasesRefresh,
              scenePhase == .active,
              isTabVisible,
              canViewCases,
              navigationPath.isEmpty,
              reportDraft == nil,
              !isLoadingCases else {
            return
        }
        scheduleRealtimeCasesRefresh()
    }

    @discardableResult
    private func loadCases(
        showSpinner: Bool,
        isBackgroundPoll: Bool = false,
        maxAge: TimeInterval = 0
    ) async -> Bool {
        guard canViewCases else { return false }
        let expectedUserID = app.session?.userID
        let epochAtStart = mutationEpoch
        let generation: Int
        if !isBackgroundPoll {
            loadGeneration += 1
            generation = loadGeneration
            if showSpinner {
                isLoadingCases = true
            }
            casesError = nil
        } else {
            generation = loadGeneration
        }
        defer {
            if !isBackgroundPoll && loadGeneration == generation {
                isLoadingCases = false
                if needsRealtimeCasesRefresh {
                    drainPendingRealtimeCasesRefreshIfPossible()
                }
            }
        }

        do {
            let loaded = try await app.fetchCasesCoalesced(maxAge: maxAge)
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  canViewCases,
                  epochAtStart == mutationEpoch,
                  loadGeneration == generation else { return true }
            if cases != loaded {
                applyCases(loaded)
            }
            casesError = nil
            hasLoadedOnce = true
            return true
        } catch is CancellationError {
            return true
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  canViewCases,
                  epochAtStart == mutationEpoch,
                  loadGeneration == generation else { return true }
            hasLoadedOnce = true
            if !isBackgroundPoll || cases.isEmpty {
                casesError = (error.localizedDescription, APIErr.isNetworkFailure(error))
            }
            return false
        }
    }

    private func upsertCase(_ item: CaseItem) {
        mutationEpoch += 1
        let canRecordCache = canViewCases && hasLoadedOnce && casesError == nil
        var updated = cases
        if let index = updated.firstIndex(where: { $0.id == item.id }) {
            updated[index] = item
        } else {
            updated.insert(item, at: 0)
        }
        applyCases(updated, recordInAppCache: canRecordCache)
        if !canRecordCache {
            app.invalidateCasesCache()
        }
    }

    private func removeCase(id: String) {
        mutationEpoch += 1
        let canRecordCache = canViewCases && hasLoadedOnce && casesError == nil
        var updated = cases
        updated.removeAll { $0.id == id }
        applyCases(updated, recordInAppCache: canRecordCache)
        if !canRecordCache {
            app.invalidateCasesCache()
        }
        navigationPath.removeAll { $0 == id }
    }

    private func consumePendingCrossTabUpdates() {
        guard isStudentAccount else {
            pendingCrossTabCase = nil
            pendingOpenCaseID = nil
            return
        }
        if let pendingCase = pendingCrossTabCase {
            upsertCase(pendingCase)
            pendingCrossTabCase = nil
        }
        if let openCaseID = pendingOpenCaseID {
            pendingOpenCaseID = nil
            if reportDraft != nil {
                caseAfterReportDismissal = openCaseID
                reportDraft = nil
            } else {
                openCase(openCaseID)
            }
        }
    }

    private func openCaseAfterReportDismissal() {
        if let caseID = caseAfterReportDismissal {
            caseAfterReportDismissal = nil
            openCase(caseID)
        }
    }

    private func finishCasesPasscodeSheet() {
        let caseID = caseAfterUnlock
        caseAfterUnlock = nil
        if let caseID, canViewCases {
            openCase(caseID)
        } else if let pending = app.pendingReportConfirmation, pending.caseID == caseID {
            app.pendingReportConfirmation = nil
            statusToast = StatusToast(
                message: pending.savedOnly ? "Đã lưu hồ sơ" : "Đã có người nhận được",
                tone: .positive,
                reaction: .breathe
            )
        }
    }

    private func openCase(_ caseID: String) {
        if canViewCases {
            if navigationPath.last != caseID {
                navigationPath = [caseID]
            } else {
                selectCaseChatNonce += 1
            }
        } else {
            resumeCaseAfterUnlock = nil
            caseAfterUnlock = caseID
            showsCasesPasscodeSheet = true
        }
    }
}

private struct ReportLaunchDraft: Identifiable {
    let id = UUID()
    let initialCategory: CaseCategory?
    let initialIsWitness: Bool
    let initialImminentDanger: Bool
    let initialDescription: String
    var initialVaultItem: VaultItem? = nil
}

enum HoldButtonPhase: Equatable, Sendable {
    case idle
    case holding
    case done
}

struct HoldButtonMotion: Equatable, Sendable {
    static let releaseDuration: TimeInterval = 0.2
    static let pulseDuration: TimeInterval = 0.6

    var phase: HoldButtonPhase = .idle
    var fromProgress: Double = 0
    var toProgress: Double = 0
    var transitionStart: Date = .distantPast
    var transitionDuration: TimeInterval = 0
    var usesEaseOut = false
    var pulseStart: Date?

    func progress(at date: Date) -> Double {
        guard transitionDuration > 0 else {
            return min(max(toProgress, 0), 1)
        }
        let elapsed = date.timeIntervalSince(transitionStart)
        let fraction = min(max(elapsed / transitionDuration, 0), 1)
        let eased = usesEaseOut ? (1 - pow(1 - fraction, 3)) : fraction
        return min(max(fromProgress + (toProgress - fromProgress) * eased, 0), 1)
    }

    func pulseFraction(at date: Date) -> Double? {
        guard let pulseStart else { return nil }
        let elapsed = date.timeIntervalSince(pulseStart)
        guard elapsed >= 0, elapsed < Self.pulseDuration else { return nil }
        let fraction = min(max(elapsed / Self.pulseDuration, 0), 1)
        return 1 - pow(1 - fraction, 3)
    }

    mutating func startHold(at date: Date, holdDuration: TimeInterval) {
        let current = progress(at: date)
        phase = .holding
        fromProgress = current
        toProgress = 1
        transitionStart = date
        transitionDuration = holdDuration
        usesEaseOut = false
        pulseStart = nil
    }

    mutating func startRelease(at date: Date) {
        let current = progress(at: date)
        phase = .idle
        fromProgress = current
        toProgress = 0
        transitionStart = date
        transitionDuration = current > 0 ? Self.releaseDuration : 0
        usesEaseOut = true
    }

    mutating func complete(at date: Date) {
        phase = .done
        fromProgress = 1
        toProgress = 1
        transitionStart = date
        transitionDuration = 0
        usesEaseOut = false
        pulseStart = date
    }

    mutating func reset(at date: Date) {
        let current = progress(at: date)
        phase = .idle
        fromProgress = current
        toProgress = 0
        transitionStart = date
        transitionDuration = current > 0 ? Self.releaseDuration : 0
        usesEaseOut = true
        pulseStart = nil
    }

    mutating func cancelImmediately() {
        phase = .idle
        fromProgress = 0
        toProgress = 0
        transitionStart = .distantPast
        transitionDuration = 0
        usesEaseOut = false
        pulseStart = nil
    }
}

private enum HoldFillWavePathBuilder {
    static func wavePath(
        in rect: CGRect,
        progress: Double,
        waveAmplitude: CGFloat,
        waveCycles: Double
    ) -> Path {
        guard progress > 0.0001, rect.width > 0, rect.height > 0 else {
            return Path()
        }
        if progress >= 0.9999 || waveAmplitude <= 0 {
            return Path(CGRect(x: 0, y: 0, width: rect.width * progress, height: rect.height))
        }

        let width = rect.width
        let height = rect.height
        let halfAmplitude = waveAmplitude * 0.5
        let leadingX = -waveAmplitude + CGFloat(progress) * (width + waveAmplitude * 2)
        let phaseOffset = CGFloat(progress * waveCycles) * .pi * 2
        let periodsAcrossHeight: CGFloat = 1.5
        let stepCount = max(24, Int(height / 2.5))

        var path = Path()
        path.move(to: CGPoint(x: 0, y: 0))

        for step in 0...stepCount {
            let normalizedY = CGFloat(step) / CGFloat(stepCount)
            let yPosition = normalizedY * height
            let angle = normalizedY * periodsAcrossHeight * .pi * 2 + phaseOffset
            let xPosition = min(max(leadingX + sin(angle) * halfAmplitude, 0), width)
            path.addLine(to: CGPoint(x: xPosition, y: yPosition))
        }

        path.addLine(to: CGPoint(x: 0, y: height))
        path.closeSubpath()
        return path
    }
}

private struct ReportActionSection: View {
    let quickReportLabel: String
    let silentMode: Bool
    let isReportSheetPresented: Bool
    let haptics: UrgentHaptics
    let onTriggerUrgent: () -> Void
    let onOpenStandardReport: () -> Void

    private let holdDuration: TimeInterval = 2.5
    private let resetAfter: TimeInterval = 1.2

    @Environment(\.colorScheme) private var scheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.scenePhase) private var scenePhase
    @State private var motion = HoldButtonMotion()
    @State private var holdStartDate: Date?
    @State private var isTimelineActive = false
    @State private var earlyReleaseHint = false
    @State private var settleTask: Task<Void, Never>?
    @State private var resetTask: Task<Void, Never>?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 10) {
                primaryReportButton
                urgentHoldButton

                if earlyReleaseHint {
                    Group {
                        if dynamicTypeSize.isAccessibilitySize {
                            VStack(alignment: .leading, spacing: 8) {
                                earlyReleaseHintText
                                earlyReleaseImmediateButton
                            }
                        } else {
                            HStack(spacing: 10) {
                                earlyReleaseHintText
                                Spacer(minLength: 0)
                                earlyReleaseImmediateButton
                            }
                        }
                    }
                    .padding(.top, 2)
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                }
            }
            .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: earlyReleaseHint)
        }
        .onDisappear(perform: cancelHold)
        .onChange(of: scenePhase) { _, phase in
            if phase != .active {
                cancelHold()
            }
        }
    }

    private var primaryReportButton: some View {
        Button(action: onOpenStandardReport) {
            HStack(spacing: 10) {
                Image(systemName: "shield.lefthalf.filled")
                    .font(.body.weight(.semibold))
                    .frame(minWidth: 22)
                    .accessibilityHidden(true)

                Text(quickReportLabel)
                    .font(AppTheme.action)
                    .fixedSize(horizontal: false, vertical: true)

                Spacer(minLength: 8)

                Image(systemName: "arrow.right")
                    .font(.subheadline.weight(.semibold))
                    .opacity(0.9)
                    .accessibilityHidden(true)
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 4)
            .frame(maxWidth: .infinity, minHeight: 44)
        }
        .appProminentCapsuleButton(
            tint: AppTheme.prominentAccentFill,
            reduceTransparency: reduceTransparency,
            increasedContrast: contrast == .increased
        )
        .accessibilityLabel(quickReportLabel)
        .accessibilityHint("Chạm để mở luồng báo cáo ẩn danh trong 3 chạm")
    }

    private var urgentHoldButton: some View {
        let buttonShape = RoundedRectangle(
            cornerRadius: dynamicTypeSize.isAccessibilitySize ? 24 : 999,
            style: .continuous
        )
        let isHolding = motion.phase == .holding
        let isDone = motion.phase == .done
        let usesStackedLayout = dynamicTypeSize.isAccessibilitySize

        let isConstrained = SystemPerformanceMonitor.shared.isConstrained
        let minimumInterval: TimeInterval = reduceMotion
            ? 0.1
            : (isConstrained ? (1.0 / 30.0) : (1.0 / 60.0))
        let isPaused = !isTimelineActive || isReportSheetPresented || scenePhase != .active

        return TimelineView(
            .animation(
                minimumInterval: minimumInterval,
                paused: isPaused
            )
        ) { context in
            let progress = motion.progress(at: context.date)
            let pulse = reduceMotion ? nil : motion.pulseFraction(at: context.date)
            let glowMaxOpacity = scheme == .dark ? 0.55 : 0.40
            let glowOpacity = isDone ? glowMaxOpacity : progress * glowMaxOpacity

            holdLabelContent(foregroundColor: AppTheme.laneRed, subtitleOpacity: 0.82)
                .padding(.horizontal, 20)
                .padding(.vertical, 14)
                .frame(maxWidth: .infinity, minHeight: 58)
                .opacity(0)
                .overlay {
                    Canvas { canvasContext, size in
                        let bounds = CGRect(origin: .zero, size: size)
                        canvasContext.fill(Path(bounds), with: .color(AppTheme.urgentSurfaceBackground))
                        drawHoldLabel(
                            in: canvasContext,
                            size: size,
                            isHolding: isHolding,
                            isDone: isDone,
                            usesStackedLayout: usesStackedLayout,
                            foregroundColor: AppTheme.laneRed,
                            subtitleOpacity: 0.82
                        )

                        if progress > 0.0001 {
                            let wavePath = HoldFillWavePathBuilder.wavePath(
                                in: bounds,
                                progress: progress,
                                waveAmplitude: reduceMotion ? 0 : 6,
                                waveCycles: holdDuration / 1.1
                            )
                            var clipped = canvasContext
                            clipped.clip(to: wavePath)
                            clipped.fill(Path(bounds), with: .color(AppTheme.prominentRedFill))
                            drawHoldLabel(
                                in: clipped,
                                size: size,
                                isHolding: isHolding,
                                isDone: isDone,
                                usesStackedLayout: usesStackedLayout,
                                foregroundColor: .white,
                                subtitleOpacity: 0.94
                            )
                        }
                    }
                    .allowsHitTesting(false)
                }
                .clipShape(buttonShape)
                .overlay {
                    buttonShape
                        .strokeBorder(
                            borderColor(isActive: isHolding || isDone),
                            lineWidth: (isHolding || isDone) ? 1.25 : 1
                        )
                        .allowsHitTesting(false)
                }
                .background {
                    ZStack {
                        buttonShape
                            .fill(
                                EllipticalGradient(
                                    stops: [
                                        .init(color: AppTheme.prominentRedFill.opacity(0.65), location: 0.0),
                                        .init(color: AppTheme.prominentRedFill.opacity(0.28), location: 0.55),
                                        .init(color: .clear, location: 1.0)
                                    ],
                                    center: .center,
                                    startRadiusFraction: 0.0,
                                    endRadiusFraction: 0.65
                                )
                            )
                            .padding(.horizontal, -14)
                            .padding(.vertical, -12)
                            .offset(y: 6)
                            .opacity(glowOpacity)

                        if let pulse {
                            buttonShape
                                .fill(AppTheme.prominentRedFill.opacity(0.42 * (1 - pulse)))
                                .padding(-12 * pulse)
                        }
                    }
                    .allowsHitTesting(false)
                }
                .scaleEffect((isHolding && !reduceMotion) ? 0.985 : 1.0)
                .animation(
                    reduceMotion ? nil : .timingCurve(0.23, 1.0, 0.32, 1.0, duration: 0.16),
                    value: isHolding
                )
        }
        .contentShape(buttonShape)
        .onLongPressGesture(
            minimumDuration: holdDuration,
            maximumDistance: 28,
            perform: completeHoldTrigger,
            onPressingChanged: handlePressingChanged
        )
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Báo khẩn cấp")
        .accessibilityValue(accessibilityHoldValue)
        .accessibilityHint("Giữ 2,5 giây để mở báo cáo khẩn cấp, hoặc kích hoạt để mở ngay")
        .accessibilityAddTraits(.isButton)
        .accessibilityAction(.default, triggerUrgentAccessibly)
    }

    private func drawHoldLabel(
        in context: GraphicsContext,
        size: CGSize,
        isHolding: Bool,
        isDone: Bool,
        usesStackedLayout: Bool,
        foregroundColor: Color,
        subtitleOpacity: Double
    ) {
        let horizontalInset: CGFloat = 20
        let contentWidth = max(1, size.width - horizontalInset * 2)

        if isDone {
            let iconText = Text(Image(systemName: "checkmark"))
                .font(.body.weight(.bold))
                .foregroundStyle(foregroundColor)
            let labelText = Text("Đang mở…")
                .font(AppTheme.action)
                .foregroundStyle(foregroundColor)
            let resolvedIcon = context.resolve(iconText)
            let resolvedLabel = context.resolve(labelText)
            let iconSize = resolvedIcon.measure(in: CGSize(width: contentWidth, height: size.height))
            let labelMaxWidth = max(1, contentWidth - iconSize.width - 10)
            let labelSize = resolvedLabel.measure(in: CGSize(width: labelMaxWidth, height: size.height))
            let totalWidth = iconSize.width + 10 + labelSize.width
            let startX = max(horizontalInset, (size.width - totalWidth) * 0.5)
            context.draw(
                resolvedIcon,
                in: CGRect(
                    x: startX,
                    y: (size.height - iconSize.height) * 0.5,
                    width: iconSize.width,
                    height: iconSize.height
                )
            )
            context.draw(
                resolvedLabel,
                in: CGRect(
                    x: startX + iconSize.width + 10,
                    y: (size.height - labelSize.height) * 0.5,
                    width: labelSize.width,
                    height: labelSize.height
                )
            )
            return
        }

        let iconText = Text(Image(systemName: "exclamationmark.octagon.fill"))
            .font(.body.weight(.semibold))
            .foregroundStyle(foregroundColor)
        let titleText = Text(isHolding ? "Tiếp tục giữ…" : "Báo khẩn cấp")
            .font(AppTheme.action)
            .foregroundStyle(foregroundColor)
        let subtitleText = Text("Giữ 2,5s")
            .font(AppTheme.captionSemibold.monospacedDigit())
            .foregroundStyle(foregroundColor.opacity(max(subtitleOpacity, 0.94)))

        let resolvedIcon = context.resolve(iconText)
        let resolvedTitle = context.resolve(titleText)
        let resolvedSubtitle = context.resolve(subtitleText)

        let iconSize = resolvedIcon.measure(in: CGSize(width: contentWidth, height: size.height))
        let iconSlotWidth = max(22, iconSize.width)
        context.draw(
            resolvedIcon,
            in: CGRect(
                x: horizontalInset + (iconSlotWidth - iconSize.width) * 0.5,
                y: (size.height - iconSize.height) * 0.5,
                width: iconSize.width,
                height: iconSize.height
            )
        )

        let textStartX = horizontalInset + iconSlotWidth + 10
        if usesStackedLayout {
            let textWidth = max(1, size.width - horizontalInset - textStartX)
            let titleSize = resolvedTitle.measure(in: CGSize(width: textWidth, height: size.height))
            let subtitleSize = resolvedSubtitle.measure(in: CGSize(width: textWidth, height: size.height))
            let totalHeight = titleSize.height + 2 + subtitleSize.height
            let topY = (size.height - totalHeight) * 0.5
            context.draw(
                resolvedTitle,
                in: CGRect(x: textStartX, y: topY, width: textWidth, height: titleSize.height)
            )
            context.draw(
                resolvedSubtitle,
                in: CGRect(
                    x: textStartX,
                    y: topY + titleSize.height + 2,
                    width: textWidth,
                    height: subtitleSize.height
                )
            )
        } else {
            let subtitleSize = resolvedSubtitle.measure(in: CGSize(width: contentWidth, height: size.height))
            let subtitleX = max(textStartX, size.width - horizontalInset - subtitleSize.width)
            let titleWidth = max(1, subtitleX - textStartX - 8)
            let titleSize = resolvedTitle.measure(in: CGSize(width: titleWidth, height: size.height))
            context.draw(
                resolvedTitle,
                in: CGRect(
                    x: textStartX,
                    y: (size.height - titleSize.height) * 0.5,
                    width: titleWidth,
                    height: titleSize.height
                )
            )
            context.draw(
                resolvedSubtitle,
                in: CGRect(
                    x: subtitleX,
                    y: (size.height - subtitleSize.height) * 0.5,
                    width: subtitleSize.width,
                    height: subtitleSize.height
                )
            )
        }
    }

    private func holdLabelContent(foregroundColor: Color, subtitleOpacity: Double) -> some View {
        let isDone = motion.phase == .done
        let usesStackedLayout = dynamicTypeSize.isAccessibilitySize

        return ZStack {
            Group {
                if usesStackedLayout {
                    HStack(alignment: .center, spacing: 10) {
                        Image(systemName: "exclamationmark.octagon.fill")
                            .font(.body.weight(.semibold))
                            .symbolRenderingMode(.hierarchical)
                            .frame(minWidth: 22)
                            .accessibilityHidden(true)

                        VStack(alignment: .leading, spacing: 2) {
                            Text(motion.phase == .holding ? "Tiếp tục giữ…" : "Báo khẩn cấp")
                                .font(AppTheme.action)
                                .fixedSize(horizontal: false, vertical: true)

                            Text("Giữ 2,5s")
                                .font(AppTheme.captionSemibold.monospacedDigit())
                                .opacity(max(subtitleOpacity, 0.94))
                                .accessibilityHidden(true)
                        }

                        Spacer(minLength: 0)
                    }
                } else {
                    HStack(spacing: 10) {
                        Image(systemName: "exclamationmark.octagon.fill")
                            .font(.body.weight(.semibold))
                            .symbolRenderingMode(.hierarchical)
                            .frame(minWidth: 22)
                            .accessibilityHidden(true)

                        Text(motion.phase == .holding ? "Tiếp tục giữ…" : "Báo khẩn cấp")
                            .font(AppTheme.action)
                            .fixedSize(horizontal: false, vertical: true)

                        Spacer(minLength: 8)

                        Text("Giữ 2,5s")
                            .font(AppTheme.captionSemibold.monospacedDigit())
                            .opacity(max(subtitleOpacity, 0.94))
                            .accessibilityHidden(true)
                    }
                }
            }
            .opacity(isDone ? 0 : 1)

            HStack(spacing: 10) {
                Image(systemName: "checkmark")
                    .font(.body.weight(.bold))
                    .accessibilityHidden(true)
                Text("Đang mở…")
                    .font(AppTheme.action)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .opacity(isDone ? 1 : 0)
        }
        .foregroundStyle(foregroundColor)
        .animation(AppTheme.motion(.easeInOut(duration: 0.2), reduceMotion: reduceMotion), value: isDone)
    }

    private var earlyReleaseHintText: some View {
        Text("Giữ đủ 2,5 giây.")
            .font(AppTheme.detail.monospacedDigit())
            .foregroundStyle(AppTheme.statusWarning)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var earlyReleaseImmediateButton: some View {
        Button(action: triggerUrgentAccessibly) {
            Label("Mở ngay", systemImage: "bolt.fill")
                .font(AppTheme.detailSemibold)
                .foregroundStyle(AppTheme.laneRed)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .frame(minHeight: 44)
                .background(AppTheme.laneRed.opacity(0.12), in: Capsule())
                .overlay {
                    if contrast == .increased {
                        Capsule()
                            .strokeBorder(AppTheme.laneRed.opacity(0.65))
                            .allowsHitTesting(false)
                    }
                }
                .contentShape(Rectangle())
        }
        .buttonStyle(CardPressButtonStyle())
        .accessibilityLabel("Mở báo khẩn cấp ngay")
        .accessibilityHint("Mở thẳng luồng báo cáo nguy hiểm tức thời không cần giữ")
    }

    private var accessibilityHoldValue: String {
        switch motion.phase {
        case .idle: "Giữ 2,5 giây khi cần giúp ngay"
        case .holding: "Đang giữ"
        case .done: "Đang mở báo khẩn cấp"
        }
    }

    private func borderColor(isActive: Bool) -> Color {
        if isActive {
            return scheme == .dark ? AppTheme.laneRed : AppTheme.prominentRedFill
        }
        let idleOpacity: Double = contrast == .increased ? 0.65 : (scheme == .dark ? 0.36 : 0.28)
        return AppTheme.laneRed.opacity(idleOpacity)
    }

    private func handlePressingChanged(_ pressing: Bool) {
        let now = Date()
        if pressing {
            guard motion.phase == .idle else { return }
            settleTask?.cancel()
            resetTask?.cancel()
            earlyReleaseHint = false
            holdStartDate = now
            motion.startHold(at: now, holdDuration: holdDuration)
            isTimelineActive = true
            haptics.prepare(silentMode: silentMode)
        } else if motion.phase == .holding {
            let elapsed = holdStartDate.map { now.timeIntervalSince($0) } ?? 0
            holdStartDate = nil
            motion.startRelease(at: now)
            haptics.stop()
            scheduleTimelineSettle(after: HoldButtonMotion.releaseDuration + 0.05)
            if elapsed >= 0.18 && elapsed < holdDuration - 0.05 {
                earlyReleaseHint = true
            }
        }
    }

    private func completeHoldTrigger() {
        let now = Date()
        settleTask?.cancel()
        resetTask?.cancel()
        holdStartDate = nil
        earlyReleaseHint = false
        motion.complete(at: now)
        isTimelineActive = true
        scheduleTimelineSettle(after: HoldButtonMotion.pulseDuration + 0.05)
        haptics.playThreePulseConfirmation(silentMode: silentMode)
        onTriggerUrgent()

        resetTask = Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(Int(resetAfter * 1000)))
            guard !Task.isCancelled else { return }
            if isReportSheetPresented {
                motion.cancelImmediately()
                isTimelineActive = false
            } else {
                motion.reset(at: Date())
                isTimelineActive = true
                scheduleTimelineSettle(after: HoldButtonMotion.releaseDuration + 0.05)
            }
        }
    }

    private func triggerUrgentAccessibly() {
        cancelHold()
        earlyReleaseHint = false
        haptics.playThreePulseConfirmation(silentMode: silentMode)
        onTriggerUrgent()
    }

    private func cancelHold() {
        settleTask?.cancel()
        settleTask = nil
        resetTask?.cancel()
        resetTask = nil
        holdStartDate = nil
        earlyReleaseHint = false
        motion.cancelImmediately()
        isTimelineActive = false
        haptics.stop()
    }

    private func scheduleTimelineSettle(after seconds: TimeInterval) {
        settleTask?.cancel()
        settleTask = Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(Int(seconds * 1000)))
            guard !Task.isCancelled else { return }
            if motion.phase != .holding {
                isTimelineActive = false
            }
        }
    }
}

private struct CaseRowUnreadDot: View {
    let caseID: String
    let notifications: MessageNotificationCenter
    var topPadding: CGFloat = 0

    var body: some View {
        if notifications.isCaseUnread(caseID) {
            Circle()
                .fill(AppTheme.accent)
                .frame(width: 8, height: 8)
                .padding(.top, topPadding)
                .accessibilityLabel("Có phản hồi mới")
        }
    }
}

private struct CaseRowCompactTrail: View {
    let caseID: String
    let relativeTime: String
    let notifications: MessageNotificationCenter

    var body: some View {
        let isUnread = notifications.isCaseUnread(caseID)
        HStack(spacing: 8) {
            if isUnread {
                Circle()
                    .fill(AppTheme.accent)
                    .frame(width: 8, height: 8)
                    .accessibilityLabel("Có phản hồi mới")
            }

            if !relativeTime.isEmpty {
                Text(relativeTime)
                    .font(isUnread ? AppTheme.captionBold.monospacedDigit() : AppTheme.caption.monospacedDigit())
                    .foregroundStyle(isUnread ? AppTheme.accentText : .secondary)
                    .accessibilityLabel("Cập nhật \(relativeTime)")
            }
        }
    }
}

private struct CaseSummaryRow: View, Equatable {
    let item: CaseItem
    var isClosedSection: Bool = false
    let relativeTime: String
    let notifications: MessageNotificationCenter

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    nonisolated static func == (lhs: CaseSummaryRow, rhs: CaseSummaryRow) -> Bool {
        lhs.item == rhs.item
            && lhs.isClosedSection == rhs.isClosedSection
            && lhs.relativeTime == rhs.relativeTime
            && lhs.notifications === rhs.notifications
    }

    private var staticAccessibilitySummary: String {
        var parts = [
            "Hồ sơ \(item.case_code)",
            item.category.label,
            item.lane.label,
            item.status.label
        ]
        if item.is_witness { parts.append("Báo hộ bạn") }
        if item.escalated_to_school { parts.append("Phối hợp trường") }
        return parts.joined(separator: ", ")
    }

    var body: some View {
        HStack(alignment: .center, spacing: 14) {
            Capsule()
                .fill(isClosedSection ? item.lane.color.opacity(0.65) : item.lane.color)
                .frame(width: 4)
                .padding(.vertical, 3)
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 5) {
                if dynamicTypeSize >= .xLarge {
                    HStack(alignment: .top, spacing: 8) {
                        Text(item.category.label)
                            .font(AppTheme.bodySemibold)
                            .foregroundStyle(isClosedSection ? .secondary : .primary)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityLabel(staticAccessibilitySummary)

                        Spacer(minLength: 4)

                        CaseRowUnreadDot(
                            caseID: item.id,
                            notifications: notifications,
                            topPadding: 6
                        )
                    }

                    Text(item.status.label)
                        .font(AppTheme.captionMedium)
                        .foregroundStyle(item.status.color)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityHidden(true)

                    Text(item.lane.label)
                        .font(AppTheme.captionSemibold)
                        .foregroundStyle(item.lane.color)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityHidden(true)

                    Text(item.case_code)
                        .font(AppTheme.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityHidden(true)

                    if !relativeTime.isEmpty {
                        Text(relativeTime)
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityLabel("Cập nhật \(relativeTime)")
                    }
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(item.category.label)
                            .font(AppTheme.bodySemibold)
                            .foregroundStyle(isClosedSection ? .secondary : .primary)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityLabel(staticAccessibilitySummary)

                        Spacer(minLength: 4)

                        CaseRowCompactTrail(
                            caseID: item.id,
                            relativeTime: relativeTime,
                            notifications: notifications
                        )
                    }

                    HStack(spacing: 6) {
                        Text(item.status.label)
                            .font(AppTheme.captionMedium)
                            .foregroundStyle(item.status.color)

                        Text("·")
                            .font(AppTheme.caption)
                            .foregroundStyle(.secondary)

                        Text(item.lane.label)
                            .font(AppTheme.captionSemibold)
                            .foregroundStyle(item.lane.color)

                        Spacer(minLength: 4)

                        Text(item.case_code)
                            .font(AppTheme.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                    }
                    .accessibilityHidden(true)
                }
            }

            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
        }
        .padding(.vertical, 13)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

struct CaseStatusProgressStrip: View {
    let status: CaseStatus

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var completedSteps: Int {
        status.progressStep
    }

    var body: some View {
        HStack(spacing: 4) {
            ForEach(1...4, id: \.self) { step in
                Capsule()
                    .fill(step <= completedSteps ? status.color : AppTheme.pillTrackBackground)
                    .frame(height: 5)
            }
        }
        .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: status)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Tiến độ xử lý: bước \(completedSteps) trên 4, \(status.label)")
    }
}

struct CaseStatusStepper: View {
    let status: CaseStatus

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    private let stages: [(step: Int, title: String, symbol: String)] = [
        (1, "Gửi", "tray.and.arrow.down.fill"),
        (2, "Tiếp nhận", "person.crop.circle.badge.checkmark"),
        (3, "Xử lý", "hourglass"),
        (4, "Đóng", "checkmark.seal.fill")
    ]

    var body: some View {
        let current = status.progressStep

        if dynamicTypeSize.isAccessibilitySize {
            VStack(alignment: .leading, spacing: 8) {
                CaseStatusProgressStrip(status: status)
                Label(
                    "Bước \(current)/4 · \(status.label)",
                    systemImage: status.symbolName
                )
                .font(AppTheme.detailSemibold)
                .foregroundStyle(status.color)
            }
        } else {
            HStack(alignment: .top, spacing: 0) {
                ForEach(stages, id: \.step) { stage in
                    let isDone = stage.step < current
                    let isCurrent = stage.step == current
                    let isActive = stage.step <= current

                    VStack(spacing: 6) {
                        ZStack {
                            Circle()
                                .fill(isActive ? status.color.opacity(isCurrent ? 0.2 : 0.14) : AppTheme.pillTrackBackground)
                                .frame(width: 36, height: 36)

                            if isCurrent {
                                Circle()
                                    .strokeBorder(status.color, lineWidth: 1.5)
                                    .frame(width: 36, height: 36)
                            }

                            Image(systemName: isDone ? "checkmark" : stage.symbol)
                                .font(.caption.weight(.bold))
                                .symbolRenderingMode(.hierarchical)
                                .foregroundStyle(isActive ? status.color : .secondary)
                        }

                        Text(stage.title)
                            .font(AppTheme.font(.caption, weight: isCurrent ? .semibold : .regular))
                            .foregroundStyle(isActive ? .primary : .secondary)
                            .multilineTextAlignment(.center)
                            .lineLimit(2)
                            .minimumScaleFactor(0.92)
                    }
                    .frame(maxWidth: .infinity)

                    if stage.step < stages.count {
                        Capsule()
                            .fill(stage.step < current ? status.color : AppTheme.pillTrackBackground)
                            .frame(height: 3)
                            .frame(maxWidth: 28)
                            .padding(.top, 16.5)
                    }
                }
            }
            .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: status)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Tiến độ xử lý: bước \(current) trên 4, \(status.label)")
        }
    }
}

struct CaseBadgePill: View {
    let label: String
    let symbolName: String
    let color: Color

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Label(label, systemImage: symbolName)
            .font(AppTheme.captionSemibold)
            .symbolRenderingMode(.hierarchical)
            .foregroundStyle(color)
            .contentTransition(reduceMotion ? .identity : .opacity)
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .background(color.opacity(0.12), in: Capsule())
            .animation(reduceMotion ? nil : AppTheme.feedbackAnimation, value: label)
    }
}

private final class CaseTimestampCache: @unchecked Sendable {
    static let shared = CaseTimestampCache()

    private let lock = NSLock()
    private var parsedDates: [String: Date] = [:]
    private var parsedOrder: [String] = []
    private var invalidTimestamps: Set<String> = []
    private var invalidOrder: [String] = []
    private var shortStrings: [String: String] = [:]
    private var shortStringOrder: [String] = []
    private var timeZoneGeneration: UInt64 = 0
    private var timeZoneObserver: NSObjectProtocol?
    private let maxEntries = 1024
    private let evictionBatchSize = 128

    private init() {
        timeZoneObserver = NotificationCenter.default.addObserver(
            forName: .NSSystemTimeZoneDidChange,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            self?.clearFormattedStrings()
        }
    }

    deinit {
        if let timeZoneObserver {
            NotificationCenter.default.removeObserver(timeZoneObserver)
        }
    }

    private func clearFormattedStrings() {
        lock.lock()
        shortStrings.removeAll(keepingCapacity: true)
        shortStringOrder.removeAll(keepingCapacity: true)
        timeZoneGeneration &+= 1
        lock.unlock()
    }

    func parsedDate(for key: String, parser: (String) -> Date?) -> Date? {
        lock.lock()
        if let hit = parsedDates[key] {
            lock.unlock()
            return hit
        }
        if invalidTimestamps.contains(key) {
            lock.unlock()
            return nil
        }
        lock.unlock()

        let parsed = parser(key)

        lock.lock()
        if let parsed {
            if parsedDates[key] == nil {
                if parsedDates.count >= maxEntries {
                    let countToEvict = min(evictionBatchSize, parsedOrder.count)
                    for evictedKey in parsedOrder.prefix(countToEvict) {
                        parsedDates.removeValue(forKey: evictedKey)
                    }
                    parsedOrder.removeFirst(countToEvict)
                }
                parsedOrder.append(key)
            }
            parsedDates[key] = parsed
        } else {
            if !invalidTimestamps.contains(key) {
                if invalidTimestamps.count >= maxEntries {
                    let countToEvict = min(evictionBatchSize, invalidOrder.count)
                    for evictedKey in invalidOrder.prefix(countToEvict) {
                        invalidTimestamps.remove(evictedKey)
                    }
                    invalidOrder.removeFirst(countToEvict)
                }
                invalidOrder.append(key)
                invalidTimestamps.insert(key)
            }
        }
        lock.unlock()
        return parsed
    }

    func shortString(for key: String, formatter: () -> String) -> String {
        lock.lock()
        let generationAtStart = timeZoneGeneration
        if let hit = shortStrings[key] {
            lock.unlock()
            return hit
        }
        lock.unlock()

        let formatted = formatter()

        lock.lock()
        if timeZoneGeneration == generationAtStart {
            if shortStrings[key] == nil {
                if shortStrings.count >= maxEntries {
                    let countToEvict = min(evictionBatchSize, shortStringOrder.count)
                    for evictedKey in shortStringOrder.prefix(countToEvict) {
                        shortStrings.removeValue(forKey: evictedKey)
                    }
                    shortStringOrder.removeFirst(countToEvict)
                }
                shortStringOrder.append(key)
            }
            shortStrings[key] = formatted
        }
        lock.unlock()
        return formatted
    }
}

enum CaseTextFormat {
    private static let isoFractional = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
    private static let isoPlain = Date.ISO8601FormatStyle(includingFractionalSeconds: false)
    private static let shortStyle = Date.FormatStyle(date: .abbreviated, time: .shortened)
        .locale(Locale(identifier: "vi_VN"))

    static func parseTimestamp(_ raw: String) -> Date? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        return CaseTimestampCache.shared.parsedDate(for: trimmed) { candidate in
            if candidate.contains(".") {
                if let fractional = try? isoFractional.parse(candidate) {
                    return fractional
                }
                return try? isoPlain.parse(candidate)
            }
            if let plain = try? isoPlain.parse(candidate) {
                return plain
            }
            return try? isoFractional.parse(candidate)
        }
    }

    static func shortTimestamp(_ raw: String) -> String {
        CaseTimestampCache.shared.shortString(for: raw) {
            guard let date = parseTimestamp(raw) else { return raw }
            return shortStyle.format(date)
        }
    }

    static func shortTimestamp(from date: Date) -> String {
        shortStyle.format(date)
    }

    static func relativeTimestamp(_ raw: String, relativeTo referenceDate: Date = Date()) -> String {
        guard let date = parseTimestamp(raw) else { return "" }
        let delta = referenceDate.timeIntervalSince(date)
        if delta < 0 {
            return shortStyle.format(date)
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
        return shortStyle.format(date)
    }

    static func roleDisplayName(_ role: String) -> String {
        switch role {
        case "student": "Học sinh"
        case "counselor": "Tư vấn viên"
        case "school_staff": "Đầu mối nhà trường"
        case "admin": "Quản trị viên"
        default: role
        }
    }
}
