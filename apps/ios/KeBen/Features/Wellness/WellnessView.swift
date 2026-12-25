import Charts
import SwiftUI
import UIKit

private func who5ScoreColor(_ score: Int, suggestCounselor: Bool = false) -> Color {
    if suggestCounselor || score <= 12 {
        return AppTheme.laneOrange
    }
    if score <= 17 {
        return AppTheme.statusInfo
    }
    return AppTheme.laneGreen
}

struct WellnessView: View {
    var app: AppState
    var vault: EvidenceVaultStore
    var isTabVisible: Bool = true
    var onOpenCompanion: (WHO5ChatHandoff?) -> Void = { _ in }
    var onOpenReport: () -> Void = {}
    var onOpenSettings: () -> Void = {}

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.scenePhase) private var scenePhase
    @ScaledMetric(relativeTo: .title3) private var cardIconBadgeSize: CGFloat = 40
    @ScaledMetric(relativeTo: .body) private var checkinBadgeSize: CGFloat = 34

    @State private var isSubmittingCheckin = false
    @State private var lastCheckinResult: MoodCheckinResult?
    @State private var checkinResetToken = 0
    @State private var checkinError: String?

    @State private var activeSheet: ActiveWellnessSheet?
    @State private var isAuthenticatingHistory = false
    @State private var checkins: [MoodCheckin] = []
    @State private var assessments: [WHO5Assessment] = []
    @State private var moodBuckets: [MoodDayBucket] = []
    @State private var moodBucketsDayStart = Calendar.autoupdatingCurrent.startOfDay(for: Date())
    @State private var moodBucketsTimeZoneID = Calendar.autoupdatingCurrent.timeZone.identifier
    @State private var who5ChartPoints: [WHO5ChartPoint] = []
    @State private var isLoadingHistory = false
    @State private var hasLoadedHistory = false
    @State private var historyError: String?
    @State private var historyLoadGeneration = 0

    @State private var lastWHO5Result: WHO5Result?
    @State private var lastWHO5Analysis: WHO5AnalysisResult?
    @State private var pendingWHO5Action: PendingWHO5Action?
    @State private var mutationEpoch = 0
    @State private var calendarTimeVersion = 0

    private enum ActiveWellnessSheet: Identifiable, Equatable {
        case passcode
        case who5

        var id: String {
            switch self {
            case .passcode: "passcode"
            case .who5: "who5"
            }
        }
    }

    private enum PendingWHO5Action {
        case openCompanion(WHO5ChatHandoff?)
        case openReport
    }

    private struct WellnessSessionKey: Equatable {
        let userID: String?
        let role: String?
    }

    private struct WellnessHistoryLoadKey: Equatable {
        let userID: String?
        let role: String?
        let isUnlocked: Bool
        let isTabVisible: Bool
    }

    private var isStudentAccount: Bool {
        (app.session?.role ?? "student") == "student"
    }

    private var isHistoryUnlocked: Bool {
        app.isPasscodeUnlocked
    }

    private var hasSharedPasscode: Bool {
        (app.session?.hasPasscode ?? false) || vault.hasSharedPasscode
    }

    private var canUnlockHistoryWithBiometrics: Bool {
        vault.hasSharedPasscode && vault.canUseBiometrics
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    if !isStudentAccount {
                        nonStudentNotice(role: app.session?.role ?? "")
                    } else {
                        VStack(alignment: .leading, spacing: 14) {
                            WellnessCheckinCard(
                                isSubmitting: isSubmittingCheckin,
                                resetToken: checkinResetToken,
                                isVisible: isTabVisible,
                                onClearError: {
                                    if checkinError != nil {
                                        checkinError = nil
                                    }
                                },
                                onSubmitCheckin: { mood, tag, noteText in
                                    await submitCheckin(mood: mood, selectedTag: tag, note: noteText)
                                }
                            )

                            if let checkinError {
                                NoticeBanner(
                                    symbol: "exclamationmark.triangle.fill",
                                    tint: AppTheme.statusCritical,
                                    text: checkinError,
                                    onDismiss: {
                                        self.checkinError = nil
                                    }
                                )
                            }

                            if let result = lastCheckinResult {
                                checkinResultBanner(result)
                                    .transition(AppTheme.feedbackAppearance)
                            }
                        }
                        .animation(
                            reduceMotion ? nil : AppTheme.feedbackAnimation,
                            value: lastCheckinResult != nil
                        )

                        Divider()

                        VStack(alignment: .leading, spacing: 12) {
                            who5Card

                            if let who5Result = lastWHO5Result {
                                who5ResultBanner(who5Result)
                                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                            }
                        }
                        .animation(
                            AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion),
                            value: lastWHO5Result != nil
                        )

                        Divider()

                        if isHistoryUnlocked {
                            historySection
                        } else {
                            lockedHistoryCard
                        }
                    }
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
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .scrollDismissesKeyboard(.interactively)
            .scrollBounceBehavior(.always)
            .refreshable {
                guard isStudentAccount, isHistoryUnlocked else { return }
                await loadHistory()
            }
            .navigationTitle("Cảm xúc")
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

                if isStudentAccount && isHistoryUnlocked {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            lockHistory()
                        } label: {
                            Label("Khóa lịch sử", systemImage: "lock.fill")
                        }
                    }
                }
            }
            .onDisappear {
                AppTheme.dismissKeyboard()
            }
        }
        .task(id: WellnessSessionKey(userID: app.session?.userID, role: app.session?.role)) {
            activeSheet = nil
            isAuthenticatingHistory = false
            checkins = []
            assessments = []
            moodBuckets = []
            who5ChartPoints = []
            lastCheckinResult = nil
            lastWHO5Result = nil
            lastWHO5Analysis = nil
            checkinResetToken += 1
            checkinError = nil
            historyError = nil
            pendingWHO5Action = nil
            isLoadingHistory = false
            hasLoadedHistory = false
            mutationEpoch += 1
            historyLoadGeneration += 1
        }
        .task(id: WellnessHistoryLoadKey(
            userID: app.session?.userID,
            role: app.session?.role,
            isUnlocked: isHistoryUnlocked,
            isTabVisible: isTabVisible
        )) {
            if isHistoryUnlocked && isTabVisible && !hasLoadedHistory {
                await loadHistory()
            }
        }
        .onChange(of: isHistoryUnlocked) { _, unlocked in
            if !unlocked {
                clearHistoryState()
            }
        }
        .onChange(of: app.passcodeLockEpoch) { _, _ in
            if !isHistoryUnlocked {
                clearHistoryState()
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.significantTimeChangeNotification)) { _ in
            handleSignificantTimeOrTimeZoneChange()
        }
        .onReceive(NotificationCenter.default.publisher(for: .NSSystemTimeZoneDidChange)) { _ in
            handleSignificantTimeOrTimeZoneChange()
        }
        .onChange(of: checkins) { _, _ in
            rebuildMoodBuckets()
        }
        .onChange(of: assessments) { _, _ in
            rebuildWHO5ChartPoints()
        }
        .onChange(of: scenePhase) { _, newPhase in
            guard newPhase == .active else { return }
            let calendar = Calendar.autoupdatingCurrent
            let todayStart = calendar.startOfDay(for: Date())
            let currentTimeZoneID = calendar.timeZone.identifier
            if todayStart != moodBucketsDayStart || currentTimeZoneID != moodBucketsTimeZoneID {
                if currentTimeZoneID != moodBucketsTimeZoneID {
                    WellnessDates.clearCache()
                    calendarTimeVersion += 1
                    rebuildWHO5ChartPoints()
                }
                rebuildMoodBuckets()
            }
        }
        .sheet(item: $activeSheet, onDismiss: handleSheetDismiss) { sheet in
            switch sheet {
            case .passcode:
                PasscodeSheet(
                    app: app,
                    vault: vault,
                    mode: hasSharedPasscode ? .unlock : .setup,
                    reason: "Nhập mã 4 số để xem lịch sử.",
                    biometricReason: "Mở khóa Lịch sử cảm xúc và Nhìn lại 2 tuần."
                ) {
                    app.unlockPasscodeSession()
                }
            case .who5:
                WHO5ReflectionSheet(
                    app: app,
                    showsHistoricalComparison: isHistoryUnlocked,
                    onSubmitted: { result in
                        mutationEpoch += 1
                        lastWHO5Result = result
                        lastWHO5Analysis = nil
                        if isHistoryUnlocked {
                            assessments.insert(result.assessment, at: 0)
                        }
                    },
                    onAnalysisReady: { result, analysis in
                        if lastWHO5Result?.assessment.id == result.assessment.id || lastWHO5Result == nil {
                            lastWHO5Result = result
                            lastWHO5Analysis = analysis
                        }
                    },
                    onOpenCompanion: { handoff in
                        pendingWHO5Action = .openCompanion(handoff)
                        activeSheet = nil
                    },
                    onOpenReport: {
                        pendingWHO5Action = .openReport
                        activeSheet = nil
                    }
                )
            }
        }
    }

    private func handleSignificantTimeOrTimeZoneChange() {
        WellnessDates.clearCache()
        calendarTimeVersion += 1
        rebuildMoodBuckets()
        rebuildWHO5ChartPoints()
    }

    private func rebuildMoodBuckets() {
        let now = Date()
        let calendar = Calendar.autoupdatingCurrent
        moodBucketsDayStart = calendar.startOfDay(for: now)
        moodBucketsTimeZoneID = calendar.timeZone.identifier
        guard !checkins.isEmpty else {
            if !moodBuckets.isEmpty {
                moodBuckets = []
            }
            return
        }
        let next = MoodTrendCalendar.buildBuckets(
            from: checkins,
            days: 7,
            referenceDate: now,
            calendar: calendar
        )
        if moodBuckets != next {
            moodBuckets = next
        }
    }

    private func rebuildWHO5ChartPoints() {
        guard !assessments.isEmpty else {
            if !who5ChartPoints.isEmpty {
                who5ChartPoints = []
            }
            return
        }
        let next = WHO5HistoryChartSection.buildPoints(from: assessments)
        if who5ChartPoints != next {
            who5ChartPoints = next
        }
    }

    private func handleSheetDismiss() {
        guard let action = pendingWHO5Action else { return }
        pendingWHO5Action = nil
        switch action {
        case .openCompanion(let handoff):
            onOpenCompanion(handoff)
        case .openReport:
            onOpenReport()
        }
    }

    private func checkinResultBanner(_ result: MoodCheckinResult) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: AppTheme.moodSymbol(result.checkin.mood_level))
                    .foregroundStyle(AppTheme.moodColor(result.checkin.mood_level))
                    .accessibilityHidden(true)
                Text("Đã lưu: \(AppTheme.moodLabel(result.checkin.mood_level))")
                    .font(AppTheme.action)
                    .contentTransition(reduceMotion ? .identity : .opacity)
            }
            .animation(reduceMotion ? nil : AppTheme.feedbackAnimation, value: result.checkin.mood_level)

            if result.suggest_support {
                Text("Bạn muốn trò chuyện với ai?")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)

                if dynamicTypeSize.isAccessibilitySize {
                    VStack(spacing: 8) {
                        supportActionButtons
                    }
                } else {
                    HStack(spacing: 10) {
                        supportActionButtons
                    }
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            (result.suggest_support ? AppTheme.statusInfo : AppTheme.statusPositive).opacity(0.08),
            in: RoundedRectangle(cornerRadius: 14, style: .continuous)
        )
    }

    @ViewBuilder
    private var supportActionButtons: some View {
        Button {
            onOpenCompanion(nil)
        } label: {
            Label("Trò chuyện AI", systemImage: "bubble.left.and.text.bubble.right.fill")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(AppTheme.prominentAccentFill)

        Button(action: onOpenReport) {
            Label("Nhắn tư vấn viên", systemImage: "shield.lefthalf.filled")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
    }

    private func handleWHO5Activation() {
        AppTheme.dismissKeyboard()
        activeSheet = .who5
    }

    private var who5Card: some View {
        let _ = calendarTimeVersion
        let latest = isHistoryUnlocked ? assessments.first : nil
        let latestSuggestsCounselor = latest != nil
            && lastWHO5Result?.assessment.id == latest?.id
            && (lastWHO5Result?.suggest_counselor ?? false)
        let latestTint = latest.map {
            who5ScoreColor($0.total_score, suggestCounselor: latestSuggestsCounselor)
        } ?? AppTheme.statusInfo

        return Button {
            handleWHO5Activation()
        } label: {
            HStack(spacing: 14) {
                if let latest, !dynamicTypeSize.isAccessibilitySize {
                    WHO5RingGauge(
                        score: latest.total_score,
                        tint: latestTint,
                        size: 40,
                        lineWidth: 4,
                        compact: true
                    )
                } else {
                    Image(systemName: "heart.text.square.fill")
                        .font(.title3.weight(.semibold))
                        .symbolRenderingMode(.hierarchical)
                        .foregroundStyle(AppTheme.statusInfo)
                        .frame(width: cardIconBadgeSize, height: cardIconBadgeSize)
                        .background(
                            AppTheme.statusInfo.opacity(0.12),
                            in: RoundedRectangle(cornerRadius: 11, style: .continuous)
                        )
                        .accessibilityHidden(true)
                }

                VStack(alignment: .leading, spacing: 2) {
                    Text("Nhìn lại 2 tuần")
                        .font(AppTheme.action)
                        .foregroundStyle(.primary)
                    if let latest {
                        Text("\(latest.total_score)/25 · \(WellnessDates.shortDay(latest.created_at))")
                            .font(AppTheme.detail.monospacedDigit())
                            .foregroundStyle(latestTint)
                    } else {
                        Text("5 câu hỏi ngắn")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                    }
                }

                Spacer(minLength: 4)

                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
            }
            .padding(.vertical, 4)
            .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))
        .accessibilityHint("Thang đo chuẩn gồm 5 câu ngắn về 2 tuần qua")
    }

    private func who5ResultBanner(_ result: WHO5Result) -> some View {
        let resolvedAnalysis: WHO5AnalysisResult = if let cached = lastWHO5Analysis,
                                                      cached.assessment_id == result.assessment.id {
            cached
        } else {
            WHO5LocalFallbackBuilder.build(
                from: result,
                includeHistoricalComparison: isHistoryUnlocked
            )
        }
        let suggestCounselor = resolvedAnalysis.suggest_counselor || result.suggest_counselor
        let tint = who5ScoreColor(result.assessment.total_score, suggestCounselor: suggestCounselor)
        let handoff = WHO5ChatHandoff(
            assessmentId: result.assessment.id,
            openerMessage: WHO5LocalFallbackBuilder.normalizedOpener(
                from: resolvedAnalysis,
                totalScore: result.assessment.total_score
            )
        )

        return VStack(alignment: .leading, spacing: 10) {
            Text(resolvedAnalysis.headline)
                .font(AppTheme.action)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)

            Text(resolvedAnalysis.summary)
                .font(AppTheme.detail)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            VStack(spacing: 8) {
                who5BannerActionButtons(handoff: handoff, showCounselor: suggestCounselor)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(tint.opacity(0.08), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }

    @ViewBuilder
    private func who5BannerActionButtons(handoff: WHO5ChatHandoff, showCounselor: Bool) -> some View {
        Button {
            onOpenCompanion(handoff)
        } label: {
            Label("Trò chuyện với AI", systemImage: "bubble.left.and.text.bubble.right.fill")
                .font(AppTheme.detailSemibold)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(AppTheme.prominentAccentFill)

        if showCounselor {
            Button(action: onOpenReport) {
                Label("Nhắn chuyên viên tham vấn", systemImage: "shield.lefthalf.filled")
                    .font(AppTheme.detailSemibold)
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.bordered)
            .buttonBorderShape(.capsule)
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

            Text("Nhật ký cảm xúc và Nhìn lại 2 tuần dành cho học sinh.")
                .font(AppTheme.body)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var lockedHistoryCard: some View {
        Button {
            AppTheme.dismissKeyboard()
            Task { await requestUnlockHistory() }
        } label: {
            HStack(spacing: 14) {
                Group {
                    if isAuthenticatingHistory {
                        ProgressView()
                            .frame(width: cardIconBadgeSize, height: cardIconBadgeSize)
                    } else {
                        Image(systemName: canUnlockHistoryWithBiometrics ? vault.biometrySymbol : "lock.fill")
                            .font(.title3.weight(.semibold))
                            .foregroundStyle(AppTheme.accentText)
                            .frame(width: cardIconBadgeSize, height: cardIconBadgeSize)
                            .background(
                                AppTheme.accent.opacity(0.12),
                                in: RoundedRectangle(cornerRadius: 11, style: .continuous)
                            )
                    }
                }
                .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 2) {
                    Text("Lịch sử")
                        .font(AppTheme.action)
                        .foregroundStyle(.primary)

                    Text(lockedHistorySubtitle)
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }

                Spacer(minLength: 4)

                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
            }
            .padding(.vertical, 4)
            .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(CardPressButtonStyle(pressedScale: 0.985))
        .disabled(isAuthenticatingHistory)
        .accessibilityLabel("Lịch sử, đang khóa")
        .accessibilityHint(lockedHistorySubtitle)
    }

    private var lockedHistorySubtitle: String {
        if canUnlockHistoryWithBiometrics {
            return "Mở bằng \(vault.biometryLabel)"
        }
        if hasSharedPasscode {
            return "Nhập mã 4 số"
        }
        return "Tạo mã 4 số"
    }

    private func lockHistory() {
        app.lockPasscodeSession()
        clearHistoryState()
    }

    private func clearHistoryState() {
        activeSheet = nil
        pendingWHO5Action = nil
        checkins = []
        assessments = []
        moodBuckets = []
        who5ChartPoints = []
        lastCheckinResult = nil
        lastWHO5Result = nil
        lastWHO5Analysis = nil
        checkinResetToken += 1
        checkinError = nil
        historyError = nil
        isLoadingHistory = false
        hasLoadedHistory = false
        mutationEpoch += 1
        historyLoadGeneration += 1
    }

    private func requestUnlockHistory() async {
        guard !isAuthenticatingHistory else { return }
        if canUnlockHistoryWithBiometrics {
            let expectedUserID = app.session?.userID
            isAuthenticatingHistory = true
            let result = await vault.authenticateBiometrics(
                reason: "Mở khóa Lịch sử cảm xúc và Nhìn lại 2 tuần."
            )
            isAuthenticatingHistory = false
            guard !Task.isCancelled,
                  scenePhase != .background,
                  app.session?.userID == expectedUserID,
                  isStudentAccount else {
                return
            }
            switch result {
            case .unlocked:
                app.unlockPasscodeSession()
                return
            case .cancelled:
                return
            case .unavailable, .failed:
                break
            }
        }
        activeSheet = .passcode
    }

    private var historySection: some View {
        let _ = calendarTimeVersion
        return VStack(alignment: .leading, spacing: 16) {
            HStack {
                Text("Lịch sử")
                    .font(AppTheme.title3)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                if isLoadingHistory {
                    ProgressView()
                        .controlSize(.small)
                        .accessibilityHidden(true)
                }
            }

            if let historyError {
                VStack(alignment: .leading, spacing: 10) {
                    NoticeBanner(
                        symbol: "exclamationmark.triangle.fill",
                        tint: AppTheme.statusCritical,
                        text: historyError,
                        onDismiss: {
                            self.historyError = nil
                        }
                    )

                    Button {
                        Task { await loadHistory() }
                    } label: {
                        Label("Tải lại lịch sử", systemImage: "arrow.clockwise")
                            .font(AppTheme.detailSemibold)
                            .frame(minHeight: 44)
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.capsule)
                }
            } else if !isLoadingHistory && checkins.isEmpty && assessments.isEmpty {
                Text("Chưa có ghi chép nào.")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                    .padding(.vertical, 4)
            }

            if !checkins.isEmpty {
                MoodTrendStrip(buckets: moodBuckets)
                    .equatable()
            }

            if !checkins.isEmpty {
                let lastCheckinID = checkins.last?.id
                VStack(alignment: .leading, spacing: 4) {
                    Text("Ghi nhận cảm xúc")
                        .font(AppTheme.captionSemibold)
                        .foregroundStyle(.secondary)
                        .accessibilityAddTraits(.isHeader)

                    LazyVStack(spacing: 0) {
                        ForEach(checkins) { item in
                            MoodCheckinHistoryRow(
                                item: item,
                                formattedDate: WellnessDates.format(item.created_at),
                                isDark: colorScheme == .dark,
                                isAccessibilitySize: dynamicTypeSize.isAccessibilitySize,
                                badgeSize: checkinBadgeSize,
                                showsDivider: item.id != lastCheckinID
                            )
                            .equatable()
                        }
                    }
                }
                .padding(.top, 2)
            }

            if !who5ChartPoints.isEmpty {
                WHO5HistoryChartSection(
                    points: who5ChartPoints,
                    suggestedCounselorAssessmentID: lastWHO5Result?.suggest_counselor == true
                        ? lastWHO5Result?.assessment.id
                        : nil
                )
                .equatable()
            }
        }
        .padding(.top, 4)
    }

    private func submitCheckin(mood: Int, selectedTag: String?, note: String) async -> Bool {
        guard !isSubmittingCheckin, isStudentAccount else { return false }
        let expectedUserID = app.session?.userID
        isSubmittingCheckin = true
        checkinError = nil
        defer { isSubmittingCheckin = false }

        let cleanNote = note.trimmingCharacters(in: .whitespacesAndNewlines)
        let request = MoodCheckinRequest(
            mood_level: mood,
            context_tag: selectedTag,
            note: cleanNote.isEmpty ? nil : cleanNote
        )

        do {
            let result = try await app.authorized { auth in
                try await app.api.createMoodCheckin(request, for: auth)
            }
            guard !Task.isCancelled, app.session?.userID == expectedUserID, isStudentAccount else { return false }
            mutationEpoch += 1
            lastCheckinResult = result
            if isHistoryUnlocked {
                checkins.insert(result.checkin, at: 0)
            }
            AccessibilityNotification.Announcement(
                "Đã lưu: \(AppTheme.moodLabel(result.checkin.mood_level))"
            ).post()
            return true
        } catch is CancellationError {
            return false
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID, isStudentAccount else { return false }
            checkinError = error.localizedDescription
            return false
        }
    }

    private func loadHistory() async {
        guard isStudentAccount, isHistoryUnlocked else { return }
        let expectedUserID = app.session?.userID
        let epochAtStart = mutationEpoch
        historyLoadGeneration += 1
        let activeGeneration = historyLoadGeneration
        isLoadingHistory = true
        historyError = nil
        defer {
            if activeGeneration == historyLoadGeneration {
                isLoadingHistory = false
            }
        }

        do {
            let (loadedCheckins, loadedWHO5) = try await app.authorized { auth in
                async let checkinsFetch = app.api.listMoodCheckins(for: auth)
                async let who5Fetch = app.api.listWHO5(for: auth)
                return try await (checkinsFetch, who5Fetch)
            }
            guard !Task.isCancelled,
                  isHistoryUnlocked,
                  app.session?.userID == expectedUserID,
                  isStudentAccount,
                  activeGeneration == historyLoadGeneration else { return }
            let mergedCheckins: [MoodCheckin]
            let mergedWHO5: [WHO5Assessment]
            if epochAtStart == mutationEpoch {
                mergedCheckins = loadedCheckins
                mergedWHO5 = loadedWHO5
            } else {
                let loadedCheckinIDs = Set(loadedCheckins.map(\.id))
                let localNewCheckins = checkins.filter { !loadedCheckinIDs.contains($0.id) }
                mergedCheckins = localNewCheckins + loadedCheckins

                let loadedWHO5IDs = Set(loadedWHO5.map(\.id))
                let localNewWHO5 = assessments.filter { !loadedWHO5IDs.contains($0.id) }
                mergedWHO5 = localNewWHO5 + loadedWHO5
            }
            if checkins != mergedCheckins {
                checkins = mergedCheckins
            }
            if assessments != mergedWHO5 {
                assessments = mergedWHO5
            }
            hasLoadedHistory = true
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  isStudentAccount,
                  activeGeneration == historyLoadGeneration else { return }
            historyError = error.localizedDescription
        }
    }
}

enum MoodSpectrumScale {
    static let minLevel = 1
    static let maxLevel = 5
    static let defaultInitialLevel = 3

    static func progress(forLevel level: Int) -> CGFloat {
        let clamped = min(max(level, minLevel), maxLevel)
        return CGFloat(clamped - minLevel) / CGFloat(maxLevel - minLevel)
    }

    static func level(forProgress progress: CGFloat) -> Int {
        let clamped = min(max(progress, 0), 1)
        let stepped = minLevel + Int((clamped * CGFloat(maxLevel - minLevel)).rounded())
        return min(max(stepped, minLevel), maxLevel)
    }

    static func progress(forX x: CGFloat, width: CGFloat, inset: CGFloat, isRTL: Bool) -> CGFloat {
        let effectiveInset = min(max(0, inset), width * 0.5)
        let travelWidth = width - effectiveInset * 2
        guard travelWidth > 0 else { return 0.5 }
        let raw = min(max((x - effectiveInset) / travelWidth, 0), 1)
        return isRTL ? (1 - raw) : raw
    }

    static func centerX(forProgress progress: CGFloat, width: CGFloat, inset: CGFloat, isRTL: Bool) -> CGFloat {
        let effectiveInset = min(max(0, inset), width * 0.5)
        let travelWidth = max(0, width - effectiveInset * 2)
        let clamped = min(max(progress, 0), 1)
        let visualProgress = isRTL ? (1 - clamped) : clamped
        return effectiveInset + travelWidth * visualProgress
    }

    static func continuousLevel(forProgress progress: CGFloat) -> Double {
        let clamped = min(max(Double(progress), 0), 1)
        return Double(minLevel) + clamped * Double(maxLevel - minLevel)
    }

    static func adjustedLevel(from current: Int?, increment: Bool) -> Int {
        guard let current else { return defaultInitialLevel }
        return increment ? min(maxLevel, current + 1) : max(minLevel, current - 1)
    }
}

struct MoodWeatherRaindrop: Equatable, Sendable {
    let originX: Double
    let originY: Double
    let length: Double
    let opacity: Double
}

struct MoodWeatherMorphState: Equatable, Sendable {
    let level: Double
    let cloudCenterX: Double
    let cloudCenterY: Double
    let cloudScale: Double
    let cloudAlpha: Double
    let sunCenterX: Double
    let sunCenterY: Double
    let sunRadius: Double
    let sunAlpha: Double
    let sunRotationDegrees: Double
    let rayInnerRadius: Double
    let rayLength: Double
    let rayStrokeRatio: Double
    let sunCutoutFillAlpha: Double
    let sunCutoutStrokeAlpha: Double
    let boltAlpha: Double
    let boltCenterY: Double
    let boltScale: Double
    let drop0: MoodWeatherRaindrop
    let drop1: MoodWeatherRaindrop
    let drop2: MoodWeatherRaindrop

    var raindrops: [MoodWeatherRaindrop] {
        [drop0, drop1, drop2]
    }

    init(level rawLevel: Double) {
        let clamped = min(max(rawLevel, Double(MoodSpectrumScale.minLevel)), Double(MoodSpectrumScale.maxLevel))
        self.level = clamped

        let rainToCloud = Self.smoothstep(edge0: 2.0, edge1: 3.0, value: clamped)
        let cloudToPartly = Self.smoothstep(edge0: 3.0, edge1: 4.0, value: clamped)
        let partlyToSun = Self.smoothstep(edge0: 4.0, edge1: 4.78, value: clamped)
        let stormToRain = Self.smoothstep(edge0: 1.0, edge1: 2.0, value: clamped)

        self.cloudCenterX = 0.50 - 0.10 * cloudToPartly - 0.24 * partlyToSun
        self.cloudCenterY = 0.37 + 0.145 * rainToCloud + 0.095 * cloudToPartly + 0.09 * partlyToSun
        self.cloudScale = 0.96 + 0.08 * rainToCloud - 0.18 * cloudToPartly - 0.36 * partlyToSun
        let resolvedCloudAlpha = 1.0 - Self.smoothstep(edge0: 4.05, edge1: 4.72, value: clamped)
        self.cloudAlpha = resolvedCloudAlpha

        let sunEmerge = Self.smoothstep(edge0: 3.15, edge1: 4.0, value: clamped)
        let sunCenter = Self.smoothstep(edge0: 4.0, edge1: 5.0, value: clamped)
        self.sunCenterX = Self.lerp(Self.lerp(0.54, 0.625, sunEmerge), 0.50, sunCenter)
        self.sunCenterY = Self.lerp(Self.lerp(0.46, 0.355, sunEmerge), 0.50, sunCenter)
        let resolvedSunRadius = Self.lerp(Self.lerp(0.05, 0.142, sunEmerge), 0.205, sunCenter)
        self.sunRadius = resolvedSunRadius
        let resolvedSunAlpha = Self.smoothstep(edge0: 3.12, edge1: 3.60, value: clamped)
        self.sunAlpha = resolvedSunAlpha
        self.sunRotationDegrees = Self.lerp(-35.0, 0.0, sunEmerge) + 45.0 * sunCenter

        let rayGrow = Self.smoothstep(edge0: 3.30, edge1: 4.0, value: clamped)
        self.rayInnerRadius = resolvedSunRadius + Self.lerp(0.058, 0.088, sunCenter)
        self.rayLength = Self.lerp(0.0, 0.068, rayGrow) + 0.022 * sunCenter
        self.rayStrokeRatio = Self.lerp(0.058, 0.072, sunCenter)

        let hasOverlap = resolvedCloudAlpha > 0.005 && resolvedSunAlpha > 0.005
        self.sunCutoutFillAlpha = hasOverlap ? Self.smoothstep(edge0: 0.0, edge1: 0.45, value: resolvedCloudAlpha) : 0.0
        self.sunCutoutStrokeAlpha = hasOverlap ? resolvedCloudAlpha : 0.0

        let resolvedBoltAlpha = 1.0 - Self.smoothstep(edge0: 1.04, edge1: 1.48, value: clamped)
        self.boltAlpha = resolvedBoltAlpha
        self.boltCenterY = 0.745 - (1.0 - resolvedBoltAlpha) * 0.10
        self.boltScale = Self.lerp(0.60, 1.0, resolvedBoltAlpha)

        let centerDropAppear = Self.smoothstep(edge0: 1.42, edge1: 1.94, value: clamped)
        let rainFallShift = Self.smoothstep(edge0: 2.0, edge1: 2.8, value: clamped) * 0.12
        let rainShorten = Self.lerp(1.0, 0.45, Self.smoothstep(edge0: 2.1, edge1: 2.8, value: clamped))

        self.drop0 = Self.makeRaindrop(
            originX: Self.lerp(0.28, 0.31, stormToRain),
            originY: 0.655,
            baseLength: 0.155,
            presence: 1.0,
            stagger: 0.0,
            level: clamped,
            rainFallShift: rainFallShift,
            rainShorten: rainShorten
        )
        self.drop1 = Self.makeRaindrop(
            originX: 0.50,
            originY: 0.675,
            baseLength: 0.165,
            presence: centerDropAppear,
            stagger: 0.035,
            level: clamped,
            rainFallShift: rainFallShift,
            rainShorten: rainShorten
        )
        self.drop2 = Self.makeRaindrop(
            originX: Self.lerp(0.73, 0.69, stormToRain),
            originY: 0.655,
            baseLength: 0.155,
            presence: 1.0,
            stagger: 0.015,
            level: clamped,
            rainFallShift: rainFallShift,
            rainShorten: rainShorten
        )
    }

    private static func makeRaindrop(
        originX: Double,
        originY: Double,
        baseLength: Double,
        presence: Double,
        stagger: Double,
        level: Double,
        rainFallShift: Double,
        rainShorten: Double
    ) -> MoodWeatherRaindrop {
        let fadeOut = 1.0 - smoothstep(
            edge0: 2.05 + stagger * 2.0,
            edge1: 2.72 + stagger * 2.0,
            value: level
        )
        let dropOpacity = presence * fadeOut
        let lengthFactor = lerp(0.55, 1.0, presence) * rainShorten
        return MoodWeatherRaindrop(
            originX: originX,
            originY: originY + rainFallShift + stagger,
            length: baseLength * lengthFactor,
            opacity: dropOpacity
        )
    }

    static func smoothstep(edge0: Double, edge1: Double, value: Double) -> Double {
        let span = edge1 - edge0
        guard span > 0 else { return value >= edge1 ? 1.0 : 0.0 }
        let normalized = min(max((value - edge0) / span, 0.0), 1.0)
        return normalized * normalized * (3.0 - 2.0 * normalized)
    }

    static func lerp(_ start: Double, _ end: Double, _ fraction: Double) -> Double {
        start + (end - start) * fraction
    }
}

private enum MoodSpectrumColor {
    static let spectrumColors: [Color] = (MoodSpectrumScale.minLevel...MoodSpectrumScale.maxLevel)
        .map(AppTheme.moodColor)

    private static let lightStandardPalette = resolvePalette(isDark: false, isHighContrast: false)
    private static let lightHighContrastPalette = resolvePalette(isDark: false, isHighContrast: true)
    private static let darkStandardPalette = resolvePalette(isDark: true, isHighContrast: false)
    private static let darkHighContrastPalette = resolvePalette(isDark: true, isHighContrast: true)

    static func palette(for colorScheme: ColorScheme, contrast: ColorSchemeContrast) -> [Color.Resolved] {
        switch (colorScheme == .dark, contrast == .increased) {
        case (false, false): lightStandardPalette
        case (false, true): lightHighContrastPalette
        case (true, false): darkStandardPalette
        case (true, true): darkHighContrastPalette
        }
    }

    private static func resolvePalette(isDark: Bool, isHighContrast: Bool) -> [Color.Resolved] {
        let traits = UITraitCollection(mutations: { mutableTraits in
            mutableTraits.userInterfaceStyle = isDark ? .dark : .light
            mutableTraits.accessibilityContrast = isHighContrast ? .high : .normal
        })
        return spectrumColors.map { color in
            let resolvedUIColor = UIColor(color).resolvedColor(with: traits)
            var red: CGFloat = 0
            var green: CGFloat = 0
            var blue: CGFloat = 0
            var alpha: CGFloat = 1
            resolvedUIColor.getRed(&red, green: &green, blue: &blue, alpha: &alpha)
            return Color.Resolved(
                red: Float(red),
                green: Float(green),
                blue: Float(blue),
                opacity: Float(alpha)
            )
        }
    }

    static func interpolated(level: Double, palette: [Color.Resolved]) -> Color {
        guard !palette.isEmpty else { return .secondary }
        let minLevel = Double(MoodSpectrumScale.minLevel)
        let maxLevel = Double(MoodSpectrumScale.maxLevel)
        let clamped = min(max(level, minLevel), maxLevel)
        let scaled = clamped - minLevel
        let lowerIndex = min(max(Int(floor(scaled)), 0), palette.count - 1)
        let upperIndex = min(lowerIndex + 1, palette.count - 1)
        let fraction = Float(scaled - Double(lowerIndex))
        let start = palette[lowerIndex]
        let end = palette[upperIndex]
        let resolved = Color.Resolved(
            red: start.red + (end.red - start.red) * fraction,
            green: start.green + (end.green - start.green) * fraction,
            blue: start.blue + (end.blue - start.blue) * fraction,
            opacity: start.opacity + (end.opacity - start.opacity) * fraction
        )
        return Color(resolved)
    }
}

private struct MoodWeatherMorphGlyph: View, Animatable {
    var level: Double
    let palette: [Color.Resolved]
    let monochromeTint: Color?
    let isDark: Bool

    nonisolated var animatableData: Double {
        get { level }
        set { level = newValue }
    }

    var body: some View {
        Canvas { context, size in
            let side = min(size.width, size.height)
            guard side > 0 else { return }

            let originX = (size.width - side) * 0.5
            let originY = (size.height - side) * 0.5
            let state = MoodWeatherMorphState(level: level)
            let primaryColor = monochromeTint ?? MoodSpectrumColor.interpolated(level: state.level, palette: palette)
            let secondaryFactor: Double = monochromeTint != nil ? 0.88 : (isDark ? 0.74 : 0.68)
            let sunSecondaryFactor: Double = monochromeTint != nil ? 0.92 : 0.84
            let sunCenterPhase = MoodWeatherMorphState.smoothstep(edge0: 4.0, edge1: 5.0, value: state.level)
            let effectiveSunAlpha = state.sunAlpha * MoodWeatherMorphState.lerp(sunSecondaryFactor, 1.0, sunCenterPhase)
            let cloudPath = Self.cloudPath(
                centerX: originX + state.cloudCenterX * side,
                centerY: originY + state.cloudCenterY * side,
                scale: side * state.cloudScale
            )

            if effectiveSunAlpha > 0.005 {
                context.drawLayer { sunLayer in
                    let sunCenter = CGPoint(
                        x: originX + state.sunCenterX * side,
                        y: originY + state.sunCenterY * side
                    )
                    let sunRadius = state.sunRadius * side
                    let sunRect = CGRect(
                        x: sunCenter.x - sunRadius,
                        y: sunCenter.y - sunRadius,
                        width: sunRadius * 2,
                        height: sunRadius * 2
                    )
                    sunLayer.opacity = effectiveSunAlpha
                    sunLayer.fill(Path(ellipseIn: sunRect), with: .color(primaryColor))

                    if state.rayLength > 0.004 {
                        var raysPath = Path()
                        let innerRadius = state.rayInnerRadius * side
                        let outerRadius = (state.rayInnerRadius + state.rayLength) * side
                        for index in 0..<8 {
                            let angle = (Double(index) * 45.0 + state.sunRotationDegrees) * .pi / 180.0
                            let cosAngle = cos(angle)
                            let sinAngle = sin(angle)
                            raysPath.move(to: CGPoint(
                                x: sunCenter.x + cosAngle * innerRadius,
                                y: sunCenter.y + sinAngle * innerRadius
                            ))
                            raysPath.addLine(to: CGPoint(
                                x: sunCenter.x + cosAngle * outerRadius,
                                y: sunCenter.y + sinAngle * outerRadius
                            ))
                        }
                        sunLayer.stroke(
                            raysPath,
                            with: .color(primaryColor),
                            style: StrokeStyle(
                                lineWidth: side * state.rayStrokeRatio,
                                lineCap: .round
                            )
                        )
                    }

                    if state.sunCutoutFillAlpha > 0.005 {
                        sunLayer.blendMode = .destinationOut
                        sunLayer.opacity = state.sunCutoutFillAlpha
                        sunLayer.fill(cloudPath, with: .color(.black))
                        sunLayer.opacity = state.sunCutoutStrokeAlpha
                        sunLayer.stroke(
                            cloudPath,
                            with: .color(.black),
                            style: StrokeStyle(
                                lineWidth: side * 0.075,
                                lineJoin: .round
                            )
                        )
                    }
                }
            }

            let dropStroke = StrokeStyle(lineWidth: side * 0.068, lineCap: .round)
            Self.drawRaindrop(
                state.drop0,
                in: &context,
                originX: originX,
                originY: originY,
                side: side,
                primaryColor: primaryColor,
                secondaryFactor: secondaryFactor,
                strokeStyle: dropStroke
            )
            Self.drawRaindrop(
                state.drop1,
                in: &context,
                originX: originX,
                originY: originY,
                side: side,
                primaryColor: primaryColor,
                secondaryFactor: secondaryFactor,
                strokeStyle: dropStroke
            )
            Self.drawRaindrop(
                state.drop2,
                in: &context,
                originX: originX,
                originY: originY,
                side: side,
                primaryColor: primaryColor,
                secondaryFactor: secondaryFactor,
                strokeStyle: dropStroke
            )

            if state.boltAlpha > 0.005 {
                let boltPath = Self.lightningBoltPath(
                    centerX: originX + 0.50 * side,
                    centerY: originY + state.boltCenterY * side,
                    scale: side * state.boltScale
                )
                let boltColor = primaryColor.opacity(state.boltAlpha)
                context.fill(boltPath, with: .color(boltColor))
                context.stroke(
                    boltPath,
                    with: .color(boltColor),
                    style: StrokeStyle(lineWidth: side * 0.018, lineJoin: .round)
                )
            }

            if state.cloudAlpha > 0.005 {
                context.fill(cloudPath, with: .color(primaryColor.opacity(state.cloudAlpha)))
            }
        }
        .accessibilityHidden(true)
    }

    private static func drawRaindrop(
        _ drop: MoodWeatherRaindrop,
        in context: inout GraphicsContext,
        originX: Double,
        originY: Double,
        side: Double,
        primaryColor: Color,
        secondaryFactor: Double,
        strokeStyle: StrokeStyle
    ) {
        let effectiveAlpha = drop.opacity * secondaryFactor
        guard effectiveAlpha > 0.005 else { return }
        var dropPath = Path()
        let startPoint = CGPoint(
            x: originX + drop.originX * side,
            y: originY + drop.originY * side
        )
        let endPoint = CGPoint(
            x: originX + (drop.originX - drop.length * 0.36) * side,
            y: originY + (drop.originY + drop.length) * side
        )
        dropPath.move(to: startPoint)
        dropPath.addLine(to: endPoint)
        context.stroke(
            dropPath,
            with: .color(primaryColor.opacity(effectiveAlpha)),
            style: strokeStyle
        )
    }

    private static func cloudPath(centerX: Double, centerY: Double, scale: Double) -> Path {
        var path = Path()
        path.move(to: CGPoint(x: centerX - 0.22 * scale, y: centerY + 0.20 * scale))
        path.addArc(
            center: CGPoint(x: centerX - 0.22 * scale, y: centerY + 0.055 * scale),
            radius: 0.145 * scale,
            startAngle: .degrees(90),
            endAngle: .degrees(259.0468),
            clockwise: false
        )
        path.addArc(
            center: CGPoint(x: centerX - 0.035 * scale, y: centerY - 0.055 * scale),
            radius: 0.215 * scale,
            startAngle: .degrees(188.6562),
            endAngle: .degrees(346.6788),
            clockwise: false
        )
        path.addArc(
            center: CGPoint(x: centerX + 0.215 * scale, y: centerY + 0.045 * scale),
            radius: 0.155 * scale,
            startAngle: .degrees(254.7443),
            endAngle: .degrees(90),
            clockwise: false
        )
        path.closeSubpath()
        return path
    }

    private static func lightningBoltPath(centerX: Double, centerY: Double, scale: Double) -> Path {
        let vertices: [(Double, Double)] = [
            (0.016, -0.132),
            (-0.082, 0.014),
            (-0.008, 0.014),
            (-0.052, 0.152),
            (0.086, -0.022),
            (0.012, -0.022)
        ]
        var path = Path()
        for (index, vertex) in vertices.enumerated() {
            let point = CGPoint(x: centerX + vertex.0 * scale, y: centerY + vertex.1 * scale)
            if index == 0 {
                path.move(to: point)
            } else {
                path.addLine(to: point)
            }
        }
        path.closeSubpath()
        return path
    }
}

private struct MoodBackdropGradient: View, Animatable {
    var level: Double
    let palette: [Color.Resolved]
    let isDark: Bool

    nonisolated var animatableData: Double {
        get { level }
        set { level = newValue }
    }

    var body: some View {
        let tint = MoodSpectrumColor.interpolated(level: level, palette: palette)
        EllipticalGradient(
            stops: [
                .init(color: tint.opacity(isDark ? 0.16 : 0.11), location: 0.0),
                .init(color: tint.opacity(isDark ? 0.05 : 0.035), location: 0.55),
                .init(color: tint.opacity(0.0), location: 1.0)
            ],
            center: UnitPoint(x: 0.5, y: 0.42),
            startRadiusFraction: 0.0,
            endRadiusFraction: 0.42
        )
    }
}

private struct MoodSpectrumThumb: View, Animatable {
    var level: Double
    let palette: [Color.Resolved]
    let isDark: Bool
    let isHighContrast: Bool
    let isDragging: Bool

    nonisolated var animatableData: Double {
        get { level }
        set { level = newValue }
    }

    var body: some View {
        let activeTint = MoodSpectrumColor.interpolated(level: level, palette: palette)
        let iconColor: Color = isDark
            ? Color(red: 0.06, green: 0.07, blue: 0.10)
            : .white

        ZStack {
            Circle()
                .fill(activeTint)
                .overlay {
                    Circle()
                        .strokeBorder(
                            LinearGradient(
                                colors: [
                                    Color.white.opacity(isDark ? 0.42 : 0.58),
                                    Color.white.opacity(0.08)
                                ],
                                startPoint: .top,
                                endPoint: .bottom
                            ),
                            lineWidth: isHighContrast ? 2 : 1.25
                        )
                }
                .shadow(
                    color: activeTint.opacity(isDragging ? 0.38 : 0.24),
                    radius: isDragging ? 10 : 6,
                    x: 0,
                    y: isDragging ? 4 : 2
                )

            MoodWeatherMorphGlyph(
                level: level,
                palette: palette,
                monochromeTint: iconColor,
                isDark: isDark
            )
            .frame(width: 24, height: 24)
        }
    }
}

private struct MoodCheckinHistoryRow: View, Equatable {
    let item: MoodCheckin
    let formattedDate: String
    let isDark: Bool
    let isAccessibilitySize: Bool
    let badgeSize: CGFloat
    let showsDivider: Bool

    var body: some View {
        let moodTint = AppTheme.moodColor(item.mood_level)
        let hasNote = !(item.note?.isEmpty ?? true)

        VStack(spacing: 0) {
            HStack(alignment: hasNote ? .top : .center, spacing: 12) {
                Image(systemName: AppTheme.moodSymbol(item.mood_level))
                    .font(.callout.weight(.semibold))
                    .symbolRenderingMode(.hierarchical)
                    .foregroundStyle(moodTint)
                    .frame(width: badgeSize, height: badgeSize)
                    .background(
                        moodTint.opacity(isDark ? 0.18 : 0.11),
                        in: RoundedRectangle(cornerRadius: 10, style: .continuous)
                    )
                    .padding(.top, hasNote ? 1 : 0)
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 3) {
                    if isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                Text(AppTheme.moodLabel(item.mood_level))
                                    .font(AppTheme.bodyMedium)
                                if let tag = item.context_tag, !tag.isEmpty {
                                    Text("· \(tag)")
                                        .font(AppTheme.detail)
                                        .foregroundStyle(.secondary)
                                }
                            }
                            Text(formattedDate)
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    } else {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(AppTheme.moodLabel(item.mood_level))
                                .font(AppTheme.bodyMedium)
                            if let tag = item.context_tag, !tag.isEmpty {
                                Text("· \(tag)")
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                            }
                            Spacer(minLength: 4)
                            Text(formattedDate)
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    }

                    if let itemNote = item.note, !itemNote.isEmpty {
                        Text(itemNote)
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .padding(.vertical, 11)
            .accessibilityElement(children: .combine)

            if showsDivider {
                Divider().padding(.leading, badgeSize + 12)
            }
        }
    }
}

private struct MoodSpectrumStaticStopGlyph: View, Equatable {
    let level: Int
    let palette: [Color.Resolved]
    let isDark: Bool

    var body: some View {
        MoodWeatherMorphGlyph(
            level: Double(level),
            palette: palette,
            monochromeTint: nil,
            isDark: isDark
        )
        .frame(width: 22, height: 22)
    }
}

private struct MoodSpectrumStage: View {
    @Binding var selectedMood: Int?
    @Binding var draggingMood: Int?
    let isSubmitting: Bool
    let resetToken: Int
    let resolvedPalette: [Color.Resolved]
    let onClearError: () -> Void
    let onDismissNoteFocus: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.layoutDirection) private var layoutDirection

    @State private var dragProgress: CGFloat?
    @State private var moodTransitionDirection: CGFloat = 1

    private var displayedMood: Int? {
        draggingMood ?? selectedMood
    }

    private var isDragging: Bool {
        dragProgress != nil
    }

    private var thumbProgress: CGFloat? {
        if let dragProgress {
            return dragProgress
        }
        if let selectedMood {
            return MoodSpectrumScale.progress(forLevel: selectedMood)
        }
        return nil
    }

    private var activeMorphLevel: Double? {
        if let dragProgress {
            return MoodSpectrumScale.continuousLevel(forProgress: dragProgress)
        }
        if let selectedMood {
            return Double(selectedMood)
        }
        return nil
    }

    private var morphAnimation: Animation? {
        isDragging
            ? nil
            : AppTheme.motion(.spring(response: 0.38, dampingFraction: 0.82), reduceMotion: reduceMotion)
    }

    var body: some View {
        VStack(spacing: 16) {
            selectedMoodDisplay

            VStack(spacing: 8) {
                spectrumTrack
                endpointLabels
            }
        }
        .padding(.top, 12)
        .padding(.bottom, 8)
        .frame(maxWidth: .infinity)
        .background {
            stageBackground
                .padding(.horizontal, -AppLayout.pageHorizontal)
                .padding(.top, -20)
                .padding(.bottom, -16)
                .allowsHitTesting(false)
                .animation(morphAnimation, value: activeMorphLevel)
        }
        .overlay(alignment: .topTrailing) {
            if selectedMood != nil && !isDragging && !isSubmitting {
                Button {
                    onClearError()
                    withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                        selectedMood = nil
                        onDismissNoteFocus()
                    }
                } label: {
                    Image(systemName: "xmark")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .frame(width: 28, height: 28)
                        .background(AppTheme.pillTrackBackground, in: Circle())
                        .frame(width: AppLayout.minTouchTarget, height: AppLayout.minTouchTarget)
                        .contentShape(Circle())
                }
                .buttonStyle(CardPressButtonStyle(pressedScale: 0.92))
                .accessibilityLabel("Bỏ chọn cảm xúc")
                .transition(reduceMotion ? .identity : .opacity.combined(with: .scale(scale: 0.85)))
            }
        }
        .onChange(of: isSubmitting) { _, submitting in
            if submitting {
                dragProgress = nil
                draggingMood = nil
            }
        }
        .onChange(of: resetToken) { _, _ in
            dragProgress = nil
        }
    }

    @ViewBuilder
    private var stageBackground: some View {
        if let morphLevel = activeMorphLevel, contrast != .increased {
            MoodBackdropGradient(
                level: morphLevel,
                palette: resolvedPalette,
                isDark: colorScheme == .dark
            )
            .transition(.opacity)
        }
    }

    private var selectedMoodDisplay: some View {
        let titleTransition: AnyTransition = reduceMotion
            ? .identity
            : .asymmetric(
                insertion: .opacity
                    .combined(with: .offset(x: moodTransitionDirection * 10))
                    .combined(with: .scale(scale: 0.94)),
                removal: .opacity
                    .combined(with: .offset(x: -moodTransitionDirection * 10))
                    .combined(with: .scale(scale: 0.94))
            )

        return VStack(spacing: 10) {
            ZStack {
                if let morphLevel = activeMorphLevel {
                    MoodWeatherMorphGlyph(
                        level: morphLevel,
                        palette: resolvedPalette,
                        monochromeTint: nil,
                        isDark: colorScheme == .dark
                    )
                    .frame(width: 56, height: 56)
                    .scaleEffect(isDragging && !reduceMotion ? 1.08 : 1.0)
                    .transition(reduceMotion ? .identity : .opacity.combined(with: .scale(scale: 0.76)))
                } else {
                    HStack(spacing: 8) {
                        ForEach(MoodSpectrumScale.minLevel...MoodSpectrumScale.maxLevel, id: \.self) { level in
                            Circle()
                                .fill(AppTheme.moodColor(level))
                                .frame(width: 9, height: 9)
                        }
                    }
                    .transition(reduceMotion ? .identity : .opacity.combined(with: .scale(scale: 0.88)))
                }
            }
            .frame(maxWidth: .infinity)
            .frame(height: 56)
            .animation(morphAnimation, value: activeMorphLevel)
            .animation(
                AppTheme.motion(.spring(response: 0.24, dampingFraction: 0.82), reduceMotion: reduceMotion),
                value: isDragging
            )

            ZStack {
                Text(AppTheme.moodLabel(3))
                    .font(AppTheme.title2)
                    .hidden()

                if let level = displayedMood {
                    Text(AppTheme.moodLabel(level))
                        .font(AppTheme.title2)
                        .foregroundStyle(AppTheme.moodColor(level))
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                        .id("mood-title-\(level)")
                        .transition(titleTransition)
                } else {
                    Text("Chạm hoặc kéo để chọn")
                        .font(AppTheme.detailMedium)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                        .transition(.opacity)
                }
            }
            .animation(AppTheme.motion(.easeOut(duration: 0.22), reduceMotion: reduceMotion), value: displayedMood)
        }
        .frame(maxWidth: .infinity)
        .accessibilityHidden(true)
    }

    private var spectrumTrack: some View {
        let trackHeight: CGFloat = 52
        let thumbDiameter: CGFloat = 44
        let horizontalInset = (trackHeight - thumbDiameter) * 0.5 + thumbDiameter * 0.5
        let isRTL = layoutDirection == .rightToLeft
        let isHighContrast = contrast == .increased
        let trackShape = Capsule()

        return GeometryReader { proxy in
            let width = proxy.size.width

            ZStack {
                trackShape
                    .fill(AppTheme.pillTrackBackground)
                    .overlay {
                        if !isHighContrast {
                            trackShape
                                .fill(
                                    LinearGradient(
                                        colors: MoodSpectrumColor.spectrumColors.map {
                                            $0.opacity(colorScheme == .dark ? 0.22 : 0.14)
                                        },
                                        startPoint: .leading,
                                        endPoint: .trailing
                                    )
                                )
                        }
                    }
                    .overlay {
                        trackShape
                            .strokeBorder(
                                isHighContrast ? AppTheme.inputStroke : AppTheme.cardStroke,
                                lineWidth: isHighContrast ? 1.5 : 0.75
                            )
                    }

                ForEach(MoodSpectrumScale.minLevel...MoodSpectrumScale.maxLevel, id: \.self) { level in
                    let stopProgress = MoodSpectrumScale.progress(forLevel: level)
                    let stopX = MoodSpectrumScale.centerX(
                        forProgress: stopProgress,
                        width: width,
                        inset: horizontalInset,
                        isRTL: isRTL
                    )
                    let stopOpacity = stopIconOpacity(stopProgress: stopProgress)

                    MoodSpectrumStaticStopGlyph(
                        level: level,
                        palette: resolvedPalette,
                        isDark: colorScheme == .dark
                    )
                    .equatable()
                    .opacity(stopOpacity)
                    .position(x: stopX, y: trackHeight * 0.5)
                }

                if let morphLevel = activeMorphLevel, let activeProgress = thumbProgress {
                    let thumbX = MoodSpectrumScale.centerX(
                        forProgress: activeProgress,
                        width: width,
                        inset: horizontalInset,
                        isRTL: isRTL
                    )

                    MoodSpectrumThumb(
                        level: morphLevel,
                        palette: resolvedPalette,
                        isDark: colorScheme == .dark,
                        isHighContrast: isHighContrast,
                        isDragging: isDragging
                    )
                    .frame(width: thumbDiameter, height: thumbDiameter)
                    .scaleEffect(isDragging && !reduceMotion ? 1.10 : 1.0)
                    .position(x: thumbX, y: trackHeight * 0.5)
                    .transition(
                        reduceMotion
                            ? .identity
                            : .scale(
                                scale: 0.75,
                                anchor: UnitPoint(x: width > 0 ? thumbX / width : 0.5, y: 0.5)
                            )
                            .combined(with: .opacity)
                    )
                    .animation(morphAnimation, value: morphLevel)
                    .animation(morphAnimation, value: thumbX)
                    .animation(
                        AppTheme.motion(.spring(response: 0.20, dampingFraction: 0.80), reduceMotion: reduceMotion),
                        value: isDragging
                    )
                }
            }
            .overlay {
                MoodSpectrumGestureOverlay(
                    isEnabled: !isSubmitting,
                    isRTL: isRTL,
                    horizontalInset: horizontalInset,
                    onDragChanged: { progress, level in
                        onClearError()
                        updateTransitionDirection(to: level)
                        dragProgress = progress
                        if draggingMood != level {
                            draggingMood = level
                        }
                    },
                    onDragEnded: { level in
                        commitMood(level)
                    },
                    onDragCancelled: {
                        withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                            dragProgress = nil
                            draggingMood = nil
                        }
                    },
                    onTap: { level in
                        commitMood(level)
                    }
                )
            }
        }
        .frame(height: trackHeight)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Mức cảm xúc")
        .accessibilityValue(
            selectedMood.map { "\(AppTheme.moodLabel($0)), mức \($0) trên \(MoodSpectrumScale.maxLevel)" } ?? "Chưa chọn"
        )
        .accessibilityHint("Vuốt lên hoặc xuống để thay đổi mức cảm xúc từ Rất tệ đến Vui vẻ")
        .accessibilityAction(named: "Chọn mức Bình thường") {
            if selectedMood == nil && !isSubmitting {
                commitMood(MoodSpectrumScale.defaultInitialLevel)
            }
        }
        .accessibilityAdjustableAction { direction in
            guard !isSubmitting else { return }
            let nextLevel: Int
            switch direction {
            case .increment:
                nextLevel = MoodSpectrumScale.adjustedLevel(from: selectedMood, increment: true)
            case .decrement:
                nextLevel = MoodSpectrumScale.adjustedLevel(from: selectedMood, increment: false)
            @unknown default:
                return
            }
            commitMood(nextLevel)
        }
    }

    private var endpointLabels: some View {
        HStack(spacing: 8) {
            Text(AppTheme.moodLabel(MoodSpectrumScale.minLevel))
                .font(AppTheme.font(.caption, weight: displayedMood == MoodSpectrumScale.minLevel ? .semibold : .medium))
                .foregroundStyle(displayedMood == MoodSpectrumScale.minLevel ? AppTheme.moodColor(MoodSpectrumScale.minLevel) : .secondary)
                .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
                .minimumScaleFactor(0.85)

            Spacer(minLength: 8)

            Text(AppTheme.moodLabel(MoodSpectrumScale.maxLevel))
                .font(AppTheme.font(.caption, weight: displayedMood == MoodSpectrumScale.maxLevel ? .semibold : .medium))
                .foregroundStyle(displayedMood == MoodSpectrumScale.maxLevel ? AppTheme.moodColor(MoodSpectrumScale.maxLevel) : .secondary)
                .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
                .minimumScaleFactor(0.85)
                .multilineTextAlignment(.trailing)
        }
        .padding(.horizontal, 4)
        .animation(AppTheme.motion(.easeOut(duration: 0.18), reduceMotion: reduceMotion), value: displayedMood)
        .accessibilityHidden(true)
    }

    private func stopIconOpacity(stopProgress: CGFloat) -> Double {
        guard let activeProgress = thumbProgress else {
            return 0.88
        }
        let distance = abs(activeProgress - stopProgress)
        let clearance = min(1, max(0, (distance - 0.08) / 0.14))
        return 0.56 * Double(clearance)
    }

    private func updateTransitionDirection(to nextLevel: Int) {
        if let current = displayedMood, current != nextLevel {
            moodTransitionDirection = nextLevel > current ? 1 : -1
        }
    }

    private func commitMood(_ level: Int) {
        onClearError()
        updateTransitionDirection(to: level)
        withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
            dragProgress = nil
            draggingMood = nil
            selectedMood = level
        }
    }
}

private struct WellnessCheckinCard: View {
    let isSubmitting: Bool
    let resetToken: Int
    var isVisible: Bool = true
    let onClearError: () -> Void
    let onSubmitCheckin: (_ mood: Int, _ tag: String?, _ note: String) async -> Bool

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @FocusState private var noteFocused: Bool

    @State private var selectedMood: Int?
    @State private var draggingMood: Int?
    @State private var stageResetToken = 0
    @State private var selectedTag: String?
    @State private var note = ""

    private let contextTags: [(label: String, symbol: String)] = [
        ("Ở lớp", "book.closed.fill"),
        ("Trên mạng", "wifi"),
        ("Ở nhà", "house.fill"),
        ("Với bạn bè", "person.2.fill")
    ]

    private var contextColumns: [GridItem] {
        if dynamicTypeSize.isAccessibilitySize {
            return [GridItem(.flexible(), spacing: 8)]
        }
        return [
            GridItem(.flexible(), spacing: 8),
            GridItem(.flexible(), spacing: 8)
        ]
    }

    private var displayedMood: Int? {
        draggingMood ?? selectedMood
    }

    var body: some View {
        let resolvedPalette = MoodSpectrumColor.palette(for: colorScheme, contrast: contrast)

        VStack(alignment: .leading, spacing: 14) {
            headerRow

            MoodSpectrumStage(
                selectedMood: $selectedMood,
                draggingMood: $draggingMood,
                isSubmitting: isSubmitting,
                resetToken: resetToken + stageResetToken,
                resolvedPalette: resolvedPalette,
                onClearError: onClearError,
                onDismissNoteFocus: { noteFocused = false }
            )

            if selectedMood != nil {
                VStack(alignment: .leading, spacing: 14) {
                    Text("Bối cảnh")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(.secondary)
                    LazyVGrid(columns: contextColumns, spacing: 8) {
                        ForEach(contextTags, id: \.label) { tag in
                            let isSelected = selectedTag == tag.label
                            Button {
                                withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                    selectedTag = isSelected ? nil : tag.label
                                }
                                onClearError()
                            } label: {
                                Label(tag.label, systemImage: tag.symbol)
                                    .font(AppTheme.detailMedium)
                                    .symbolRenderingMode(.hierarchical)
                                    .frame(maxWidth: .infinity, minHeight: 44)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 6)
                                    .background(
                                        isSelected ? AppTheme.accent.opacity(0.14) : AppTheme.pillTrackBackground,
                                        in: Capsule()
                                    )
                                    .foregroundStyle(isSelected ? AppTheme.accentText : .primary)
                                    .contentShape(Capsule())
                            }
                            .buttonStyle(CardPressButtonStyle(pressedScale: 0.96))
                            .accessibilityAddTraits(isSelected ? .isSelected : [])
                        }
                    }

                    HStack {
                        Text("Ghi chú")
                        Spacer()
                        if note.unicodeScalars.count >= 350 {
                            Text("\(note.unicodeScalars.count)/500")
                                .monospacedDigit()
                        }
                    }
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(.secondary)

                    TextField("Ghi chú (tùy chọn)", text: $note, axis: .vertical)
                        .lineLimit(2...5)
                        .focused($noteFocused)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .appInputField(isFocused: noteFocused, cornerRadius: 14)
                        .onChange(of: note) { _, newValue in
                            onClearError()
                            let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 500)
                            if capped != newValue {
                                note = capped
                            }
                        }

                    Button {
                        noteFocused = false
                        guard let mood = selectedMood else { return }
                        let currentTag = selectedTag
                        let currentNote = note
                        Task {
                            if await onSubmitCheckin(mood, currentTag, currentNote) {
                                note = ""
                                selectedTag = nil
                                selectedMood = nil
                                draggingMood = nil
                                stageResetToken &+= 1
                            }
                        }
                    } label: {
                        HStack(spacing: 8) {
                            if isSubmitting {
                                ProgressView()
                                    .tint(.white)
                                    .accessibilityHidden(true)
                            }
                            Text(isSubmitting ? "Đang lưu…" : "Lưu cảm xúc")
                        }
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                        .appButtonContentPadding()
                    }
                    .appProminentCapsuleButton(
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                    .disabled(selectedMood == nil || isSubmitting)
                }
                .disabled(isSubmitting)
                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }
        }
        .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: selectedMood)
        .sensoryFeedback(.selection, trigger: displayedMood) { _, newValue in
            newValue != nil
        }
        .onChange(of: isSubmitting) { _, submitting in
            if submitting {
                draggingMood = nil
            }
        }
        .onChange(of: resetToken) { _, _ in
            noteFocused = false
            selectedMood = nil
            draggingMood = nil
            selectedTag = nil
            note = ""
        }
    }

    private var headerRow: some View {
        HStack(spacing: 10) {
            ReactionShield(
                reaction: .mood(displayedMood),
                size: dynamicTypeSize.isAccessibilitySize ? 44 : 50,
                isVisible: isVisible
            )
            Text("Hôm nay bạn thế nào?")
                .font(AppTheme.title3)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
        }
    }
}

private struct MoodSpectrumGestureOverlay: UIViewRepresentable {
    let isEnabled: Bool
    let isRTL: Bool
    let horizontalInset: CGFloat
    let onDragChanged: (_ progress: CGFloat, _ level: Int) -> Void
    let onDragEnded: (_ level: Int) -> Void
    let onDragCancelled: () -> Void
    let onTap: (_ level: Int) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(
            isRTL: isRTL,
            horizontalInset: horizontalInset,
            onDragChanged: onDragChanged,
            onDragEnded: onDragEnded,
            onDragCancelled: onDragCancelled,
            onTap: onTap
        )
    }

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        view.backgroundColor = .clear
        view.isAccessibilityElement = false
        view.accessibilityElementsHidden = true

        let panGesture = UIPanGestureRecognizer(
            target: context.coordinator,
            action: #selector(Coordinator.handlePan(_:))
        )
        panGesture.maximumNumberOfTouches = 1
        panGesture.delegate = context.coordinator
        panGesture.isEnabled = isEnabled

        let tapGesture = UITapGestureRecognizer(
            target: context.coordinator,
            action: #selector(Coordinator.handleTap(_:))
        )
        tapGesture.isEnabled = isEnabled

        view.addGestureRecognizer(panGesture)
        view.addGestureRecognizer(tapGesture)
        context.coordinator.panGesture = panGesture
        context.coordinator.tapGesture = tapGesture
        return view
    }

    func updateUIView(_ uiView: UIView, context: Context) {
        context.coordinator.isRTL = isRTL
        context.coordinator.horizontalInset = horizontalInset
        context.coordinator.onDragChanged = onDragChanged
        context.coordinator.onDragEnded = onDragEnded
        context.coordinator.onDragCancelled = onDragCancelled
        context.coordinator.onTap = onTap
        context.coordinator.panGesture?.isEnabled = isEnabled
        context.coordinator.tapGesture?.isEnabled = isEnabled
    }

    @MainActor
    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var isRTL: Bool
        var horizontalInset: CGFloat
        var onDragChanged: (_ progress: CGFloat, _ level: Int) -> Void
        var onDragEnded: (_ level: Int) -> Void
        var onDragCancelled: () -> Void
        var onTap: (_ level: Int) -> Void
        weak var panGesture: UIPanGestureRecognizer?
        weak var tapGesture: UITapGestureRecognizer?

        init(
            isRTL: Bool,
            horizontalInset: CGFloat,
            onDragChanged: @escaping (_ progress: CGFloat, _ level: Int) -> Void,
            onDragEnded: @escaping (_ level: Int) -> Void,
            onDragCancelled: @escaping () -> Void,
            onTap: @escaping (_ level: Int) -> Void
        ) {
            self.isRTL = isRTL
            self.horizontalInset = horizontalInset
            self.onDragChanged = onDragChanged
            self.onDragEnded = onDragEnded
            self.onDragCancelled = onDragCancelled
            self.onTap = onTap
        }

        func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
            guard let pan = gestureRecognizer as? UIPanGestureRecognizer,
                  let view = pan.view else {
                return true
            }
            let velocity = pan.velocity(in: view)
            if velocity == .zero {
                let translation = pan.translation(in: view)
                return abs(translation.x) >= abs(translation.y) * 0.75
            }
            return abs(velocity.x) >= abs(velocity.y) * 0.75
        }

        @objc func handlePan(_ recognizer: UIPanGestureRecognizer) {
            guard let view = recognizer.view, view.bounds.width > 0 else { return }
            let locationX = recognizer.location(in: view).x
            let progress = MoodSpectrumScale.progress(
                forX: locationX,
                width: view.bounds.width,
                inset: horizontalInset,
                isRTL: isRTL
            )
            let level = MoodSpectrumScale.level(forProgress: progress)

            switch recognizer.state {
            case .began, .changed:
                onDragChanged(progress, level)
            case .ended:
                onDragEnded(level)
            case .cancelled, .failed:
                onDragCancelled()
            default:
                break
            }
        }

        @objc func handleTap(_ recognizer: UITapGestureRecognizer) {
            guard recognizer.state == .ended,
                  let view = recognizer.view,
                  view.bounds.width > 0 else {
                return
            }
            let locationX = recognizer.location(in: view).x
            let progress = MoodSpectrumScale.progress(
                forX: locationX,
                width: view.bounds.width,
                inset: horizontalInset,
                isRTL: isRTL
            )
            let level = MoodSpectrumScale.level(forProgress: progress)
            onTap(level)
        }
    }
}

private struct WHO5ReflectionSheet: View {
    private enum Stage {
        case questions
        case analyzing(WHO5Result)
        case result(WHO5Result, WHO5AnalysisResult)
    }

    var app: AppState
    let showsHistoricalComparison: Bool
    let onSubmitted: (WHO5Result) -> Void
    let onAnalysisReady: (WHO5Result, WHO5AnalysisResult) -> Void
    let onOpenCompanion: (WHO5ChatHandoff) -> Void
    let onOpenReport: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dismiss) private var dismiss
    @AccessibilityFocusState(for: .voiceOver) private var questionFocused: Bool

    @State private var currentIndex = 0
    @State private var answers: [Int?] = Array(repeating: nil, count: 5)
    @State private var isSubmitting = false
    @State private var stage: Stage = .questions
    @State private var analyzingPhase: WHO5AnalyzingPhase = .collecting
    @State private var orbPulseTrigger = 0
    @State private var errorMessage: String?
    @State private var cooldownRemainingSeconds = 0
    @State private var cooldownTask: Task<Void, Never>?
    @State private var analysisTask: Task<Void, Never>?
    @State private var submitErrorPulse = 0
    @State private var showsDiscardConfirm = false

    private let questions: [String] = [
        "Tôi cảm thấy vui vẻ và phấn chấn",
        "Tôi cảm thấy bình tĩnh và thư giãn",
        "Tôi cảm thấy năng động và tràn đầy năng lượng",
        "Tôi thức dậy với cảm giác tươi tỉnh và khỏe khoắn",
        "Cuộc sống hằng ngày của tôi có nhiều điều thú vị"
    ]

    private let scoreOptions: [(score: Int, label: String)] = [
        (5, "Luôn luôn"),
        (4, "Hầu hết thời gian"),
        (3, "Hơn một nửa thời gian"),
        (2, "Ít hơn một nửa thời gian"),
        (1, "Thỉnh thoảng"),
        (0, "Không lúc nào")
    ]

    private var answeredCount: Int {
        answers.compactMap { $0 }.count
    }

    private var isComplete: Bool {
        answeredCount == questions.count
    }

    private var isLastQuestion: Bool {
        currentIndex == questions.count - 1
    }

    private var currentAnswer: Int? {
        answers[currentIndex]
    }

    private var isQuestionsStage: Bool {
        if case .questions = stage { return true }
        return false
    }

    private var isAnalyzingStage: Bool {
        if case .analyzing = stage { return true }
        return false
    }

    private var isResultStage: Bool {
        if case .result = stage { return true }
        return false
    }

    private var isCoolingDown: Bool {
        cooldownRemainingSeconds > 0
    }

    private var hasUnsavedAnswers: Bool {
        isQuestionsStage && answers.contains(where: { $0 != nil })
    }

    private var firstUnansweredIndex: Int? {
        answers.firstIndex(where: { $0 == nil })
    }

    private var navigationTitleText: String {
        isResultStage ? "Phân tích sơ bộ" : "Nhìn lại 2 tuần"
    }

    var body: some View {
        NavigationStack {
            GeometryReader { viewport in
                ScrollViewReader { scrollProxy in
                    ScrollView {
                        Group {
                            switch stage {
                            case .questions:
                                questionStage
                            case .analyzing:
                                WHO5AnalyzingStageView(
                                    phase: analyzingPhase,
                                    pulseTrigger: orbPulseTrigger,
                                    pulseStrength: 0.62
                                )
                                .frame(minHeight: max(0, viewport.size.height - 40), alignment: .center)
                                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                            case .result(let submittedResult, let resolvedAnalysis):
                                WHO5ResultStageView(
                                    result: submittedResult,
                                    analysis: resolvedAnalysis,
                                    showsHistoricalComparison: showsHistoricalComparison
                                )
                                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                            }
                        }
                        .id("who5-top")
                        .padding(.horizontal, AppLayout.pageHorizontal)
                        .padding(.vertical, 20)
                        .frame(maxWidth: AppLayout.sheetFormMaxWidth)
                        .frame(maxWidth: .infinity)
                    }
                    .onChange(of: currentIndex) { _, _ in
                        scrollProxy.scrollTo("who5-top", anchor: .top)
                    }
                    .onChange(of: isResultStage) { _, isResult in
                        if isResult {
                            scrollProxy.scrollTo("who5-top", anchor: .top)
                        }
                    }
                }
            }
            .safeAreaInset(edge: .bottom) {
                switch stage {
                case .questions:
                    bottomActionBar
                case .analyzing:
                    EmptyView()
                case .result(let submittedResult, let resolvedAnalysis):
                    WHO5ResultActionBar(
                        suggestCounselor: resolvedAnalysis.suggest_counselor || submittedResult.suggest_counselor,
                        onOpenCompanion: {
                            let opener = WHO5LocalFallbackBuilder.normalizedOpener(
                                from: resolvedAnalysis,
                                totalScore: submittedResult.assessment.total_score
                            )
                            onOpenCompanion(
                                WHO5ChatHandoff(
                                    assessmentId: submittedResult.assessment.id,
                                    openerMessage: opener
                                )
                            )
                        },
                        onOpenCounselor: onOpenReport,
                        onDone: { dismiss() }
                    )
                }
            }
            .background(
                (isResultStage ? AppTheme.surfaceBackground : AppTheme.canvasBackground)
                    .ignoresSafeArea()
            )
            .navigationTitle(navigationTitleText)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        if isAnalyzingStage {
                            analysisTask?.cancel()
                            analysisTask = nil
                            dismiss()
                        } else if hasUnsavedAnswers {
                            showsDiscardConfirm = true
                        } else {
                            dismiss()
                        }
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                    .disabled(isSubmitting)
                }
            }
        }
        .interactiveDismissDisabled(isSubmitting || hasUnsavedAnswers)
        .confirmationDialog(
            "Bỏ câu trả lời Nhìn lại 2 tuần?",
            isPresented: $showsDiscardConfirm,
            titleVisibility: .visible
        ) {
            Button("Bỏ câu trả lời", role: .destructive) {
                dismiss()
            }
            Button("Tiếp tục làm", role: .cancel) {}
        } message: {
            Text("Các câu bạn đã chọn chưa được lưu lại.")
        }
        .presentationDragIndicator(.visible)
        .sensoryFeedback(.selection, trigger: currentAnswer)
        .sensoryFeedback(.error, trigger: submitErrorPulse)
        .onDisappear {
            cooldownTask?.cancel()
            cooldownTask = nil
            analysisTask?.cancel()
            analysisTask = nil
        }
    }

    private var questionStage: some View {
        VStack(alignment: .leading, spacing: 20) {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 6) {
                    ForEach(questions.indices, id: \.self) { index in
                        let isReached = index <= currentIndex
                        let isAnswered = answers[index] != nil
                        let canJump = index <= currentIndex || isAnswered || (index > 0 && answers[index - 1] != nil)

                        let segmentColor: Color = if index == currentIndex {
                            AppTheme.accentText
                        } else if isAnswered {
                            AppTheme.statusPositive.opacity(0.65)
                        } else if isReached {
                            AppTheme.statusWarning.opacity(0.55)
                        } else {
                            AppTheme.pillTrackBackground
                        }

                        Button {
                            guard canJump, index != currentIndex else { return }
                            goToQuestion(index)
                        } label: {
                            Capsule()
                                .fill(segmentColor)
                                .frame(height: 5)
                                .frame(maxWidth: .infinity, minHeight: AppLayout.minTouchTarget)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(!canJump || isSubmitting)
                        .accessibilityLabel("Câu \(index + 1)\(isAnswered ? ", đã trả lời" : ", chưa trả lời")")
                        .accessibilityAddTraits(index == currentIndex ? .isSelected : [])
                    }
                }
                .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: currentIndex)

                HStack {
                    Text("Trong 2 tuần qua")
                        .font(AppTheme.caption)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 8)
                    Text("Câu \(currentIndex + 1)/\(questions.count)")
                        .font(AppTheme.captionSemibold.monospacedDigit())
                        .foregroundStyle(AppTheme.accentText)
                }
            }

            VStack(alignment: .leading, spacing: 18) {
                Text(questions[currentIndex])
                    .font(AppTheme.title2)
                    .foregroundStyle(.primary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityFocused($questionFocused)

                VStack(spacing: 0) {
                    let lastOptionScore = scoreOptions.last?.score
                    ForEach(scoreOptions, id: \.score) { option in
                        let isSelected = answers[currentIndex] == option.score

                        Button {
                            withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                answers[currentIndex] = option.score
                            }
                            errorMessage = nil
                        } label: {
                            HStack(spacing: 14) {
                                Text("\(option.score)")
                                    .font(AppTheme.detailSemibold.monospacedDigit())
                                    .foregroundStyle(isSelected ? .white : .secondary)
                                    .lineLimit(1)
                                    .minimumScaleFactor(0.75)
                                    .frame(minWidth: 28, minHeight: 28)
                                    .padding(.horizontal, 4)
                                    .background(
                                        isSelected ? AppTheme.prominentAccentFill : AppTheme.pillTrackBackground,
                                        in: Capsule()
                                    )

                                Text(option.label)
                                    .font(AppTheme.font(.body, weight: isSelected ? .semibold : .regular))
                                    .foregroundStyle(isSelected ? AppTheme.accentText : .primary)
                                    .fixedSize(horizontal: false, vertical: true)

                                Spacer(minLength: 8)

                                if isSelected {
                                    Image(systemName: "checkmark")
                                        .font(.body.weight(.semibold))
                                        .foregroundStyle(AppTheme.accentText)
                                        .accessibilityHidden(true)
                                }
                            }
                            .padding(.vertical, 14)
                            .frame(maxWidth: .infinity, minHeight: 54, alignment: .leading)
                            .background {
                                if isSelected {
                                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .fill(AppTheme.accent.opacity(0.08))
                                        .padding(.horizontal, -10)
                                }
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isSubmitting)
                        .accessibilityLabel("\(option.label), \(option.score) điểm")
                        .accessibilityAddTraits(isSelected ? .isSelected : [])

                        if option.score != lastOptionScore {
                            Divider().padding(.leading, 42)
                        }
                    }
                }
            }
            .id(currentIndex)
            .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))

            Text("Kết quả chỉ mang tính tham khảo, không thay thế chẩn đoán y tế.")
                .font(AppTheme.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var bottomActionBar: some View {
        VStack(spacing: 8) {
            if isCoolingDown {
                NoticeBanner(
                    symbol: "clock.badge.exclamationmark",
                    tint: AppTheme.statusWarning,
                    text: "Vui lòng đợi \(cooldownRemainingSeconds) giây trước khi đánh giá lại."
                )
            } else if let errorMessage {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusCritical,
                    text: errorMessage,
                    onDismiss: {
                        self.errorMessage = nil
                    }
                )
            }

            if isLastQuestion && !isComplete, let missingIndex = firstUnansweredIndex, missingIndex != currentIndex {
                HStack(spacing: 8) {
                    Label("Thiếu câu \(missingIndex + 1)", systemImage: "exclamationmark.circle")
                        .font(AppTheme.captionMedium)
                        .foregroundStyle(AppTheme.statusWarning)
                    Spacer(minLength: 8)
                    Button {
                        goToQuestion(missingIndex)
                    } label: {
                        Text("Đến câu \(missingIndex + 1)")
                            .font(AppTheme.captionSemibold)
                            .foregroundStyle(AppTheme.accentText)
                            .frame(minHeight: AppLayout.minTouchTarget)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isSubmitting)
                }
            }

            HStack(spacing: 10) {
                if currentIndex > 0 {
                    Button {
                        goToQuestion(currentIndex - 1)
                    } label: {
                        Image(systemName: "chevron.left")
                            .font(.body.weight(.semibold))
                            .frame(width: 50, height: 50)
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.circle)
                    .disabled(isSubmitting)
                    .accessibilityLabel("Câu trước")
                }

                Button {
                    if isLastQuestion {
                        Task { await submitWHO5() }
                    } else {
                        goToQuestion(currentIndex + 1)
                    }
                } label: {
                    HStack(spacing: 8) {
                        if isSubmitting {
                            ProgressView()
                                .tint(.white)
                                .accessibilityHidden(true)
                        }
                        Text(primaryButtonTitle)
                            .font(AppTheme.action)
                        if !isLastQuestion && !isSubmitting {
                            Image(systemName: "arrow.right")
                                .font(.subheadline.weight(.semibold))
                                .accessibilityHidden(true)
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                    .appButtonContentPadding()
                }
                .appProminentCapsuleButton(
                    reduceTransparency: reduceTransparency,
                    increasedContrast: contrast == .increased
                )
                .disabled(isSubmitting || (isLastQuestion ? (!isComplete || isCoolingDown) : currentAnswer == nil))
            }
        }
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.top, 12)
        .padding(.bottom, 14)
        .frame(maxWidth: AppLayout.sheetFormMaxWidth)
        .frame(maxWidth: .infinity)
        .background(.bar)
        .overlay(alignment: .top) { Divider() }
    }

    private var primaryButtonTitle: String {
        if isSubmitting {
            return "Đang lưu…"
        }
        if isLastQuestion {
            if isCoolingDown {
                return "Đợi \(cooldownRemainingSeconds)s…"
            }
            return "Phân tích kết quả"
        }
        return "Tiếp theo"
    }

    private func goToQuestion(_ target: Int) {
        let clamped = min(max(target, 0), questions.count - 1)
        guard clamped != currentIndex else { return }
        withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
            currentIndex = clamped
        }
        AccessibilityNotification.Announcement("Câu \(clamped + 1)/\(questions.count): \(questions[clamped])").post()
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(120))
            guard !Task.isCancelled, isQuestionsStage, currentIndex == clamped else { return }
            questionFocused = true
        }
    }

    private func startRateLimitCooldown(seconds: Int) {
        let clamped = max(1, seconds)
        cooldownTask?.cancel()
        cooldownRemainingSeconds = clamped
        errorMessage = nil
        let targetDate = Date().addingTimeInterval(TimeInterval(clamped))
        cooldownTask = Task { @MainActor in
            while !Task.isCancelled {
                let remaining = Int(ceil(targetDate.timeIntervalSinceNow))
                if remaining <= 0 {
                    cooldownRemainingSeconds = 0
                    cooldownTask = nil
                    return
                }
                if cooldownRemainingSeconds != remaining {
                    cooldownRemainingSeconds = remaining
                }
                try? await Task.sleep(for: .milliseconds(250))
            }
        }
    }

    private func submitWHO5() async {
        guard let q1 = answers[0],
              let q2 = answers[1],
              let q3 = answers[2],
              let q4 = answers[3],
              let q5 = answers[4],
              !isSubmitting,
              !isCoolingDown,
              (app.session?.role ?? "student") == "student" else {
            return
        }
        let expectedUserID = app.session?.userID
        isSubmitting = true
        errorMessage = nil
        defer { isSubmitting = false }

        do {
            let submittedResult = try await app.authorized { auth in
                try await app.api.createWHO5(
                    WHO5Request(q1: q1, q2: q2, q3: q3, q4: q4, q5: q5),
                    for: auth
                )
            }
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  (app.session?.role ?? "student") == "student" else {
                return
            }
            onSubmitted(submittedResult)
            analyzingPhase = .collecting
            withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                stage = .analyzing(submittedResult)
            }
            analysisTask?.cancel()
            analysisTask = Task { @MainActor in
                await runAnalysisPipeline(for: submittedResult, expectedUserID: expectedUserID)
            }
        } catch is CancellationError {
            return
        } catch let apiError as APIErr where apiError.isRateLimited {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  (app.session?.role ?? "student") == "student" else {
                return
            }
            let waitSeconds = max(1, apiError.retryAfterSeconds ?? 10)
            startRateLimitCooldown(seconds: waitSeconds)
            submitErrorPulse += 1
            AccessibilityNotification.Announcement(
                "Vui lòng đợi \(waitSeconds) giây trước khi đánh giá lại."
            ).post()
        } catch {
            guard !Task.isCancelled,
                  app.session?.userID == expectedUserID,
                  (app.session?.role ?? "student") == "student" else {
                return
            }
            let message = error.localizedDescription
            errorMessage = message
            submitErrorPulse += 1
            AccessibilityNotification.Announcement(message).post()
        }
    }

    private func runAnalysisPipeline(for submittedResult: WHO5Result, expectedUserID: String?) async {
        async let fetchedAnalysisTask: WHO5AnalysisResult = fetchOrBuildAnalysis(
            for: submittedResult,
            expectedUserID: expectedUserID
        )
        let clock = ContinuousClock()
        let startedAt = clock.now
        let phaseTask = Task { @MainActor in
            for (index, phase) in WHO5AnalyzingPhase.allCases.enumerated() {
                guard !Task.isCancelled else { return }
                analyzingPhase = phase
                if index > 0 {
                    orbPulseTrigger += 1
                }
                AccessibilityNotification.Announcement(phase.title).post()
                try? await Task.sleep(for: .milliseconds(phase.durationMilliseconds))
            }
        }
        defer { phaseTask.cancel() }
        let resolvedAnalysis = await fetchedAnalysisTask
        let elapsed = startedAt.duration(to: clock.now)
        let minDisplay = Duration.milliseconds(1800)
        if elapsed < minDisplay && !Task.isCancelled {
            try? await Task.sleep(for: minDisplay - elapsed)
        }

        guard !Task.isCancelled,
              app.session?.userID == expectedUserID,
              (app.session?.role ?? "student") == "student" else {
            return
        }

        onAnalysisReady(submittedResult, resolvedAnalysis)
        withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
            stage = .result(submittedResult, resolvedAnalysis)
        }
    }

    private func fetchOrBuildAnalysis(
        for submittedResult: WHO5Result,
        expectedUserID: String?
    ) async -> WHO5AnalysisResult {
        let fallback = WHO5LocalFallbackBuilder.build(
            from: submittedResult,
            includeHistoricalComparison: showsHistoricalComparison
        )
        guard app.session?.userID == expectedUserID,
              (app.session?.role ?? "student") == "student" else {
            return fallback
        }
        do {
            let remote = try await app.authorized { auth in
                try await app.api.analyzeWHO5(assessmentID: submittedResult.assessment.id, for: auth)
            }
            let cleanHeadline = remote.headline.trimmingCharacters(in: .whitespacesAndNewlines)
            let cleanSummary = remote.summary.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cleanHeadline.isEmpty, !cleanSummary.isEmpty else {
                return fallback
            }
            let resolvedOpener = WHO5LocalFallbackBuilder.normalizedOpener(
                from: remote,
                totalScore: submittedResult.assessment.total_score
            )
            return WHO5AnalysisResult(
                assessment_id: remote.assessment_id.isEmpty ? submittedResult.assessment.id : remote.assessment_id,
                source: remote.source,
                tone: remote.tone,
                headline: cleanHeadline,
                summary: cleanSummary,
                chat_opener: resolvedOpener,
                suggest_counselor: remote.suggest_counselor,
                previous_total_score: showsHistoricalComparison
                    ? (remote.previous_total_score ?? submittedResult.previous_total_score)
                    : nil,
                previous_created_at: showsHistoricalComparison
                    ? (remote.previous_created_at ?? submittedResult.previous_created_at)
                    : nil,
                score_delta: showsHistoricalComparison
                    ? (remote.score_delta ?? submittedResult.score_delta)
                    : nil
            )
        } catch {
            return fallback
        }
    }
}

private struct WHO5RingGauge: View {
    let score: Int
    let tint: Color
    let size: CGFloat
    let lineWidth: CGFloat
    let compact: Bool

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var animatedFraction: Double = 0

    private var targetFraction: Double {
        min(max(Double(score) / 25.0, 0), 1)
    }

    private var percentage: Int {
        min(max(score * 4, 0), 100)
    }

    var body: some View {
        ZStack {
            Circle()
                .stroke(tint.opacity(0.14), lineWidth: lineWidth)

            Circle()
                .trim(from: 0, to: reduceMotion ? targetFraction : animatedFraction)
                .stroke(
                    tint,
                    style: StrokeStyle(lineWidth: lineWidth, lineCap: .round)
                )
                .rotationEffect(.degrees(-90))

            if compact {
                Text("\(score)")
                    .font(AppTheme.captionBold.monospacedDigit())
                    .foregroundStyle(tint)
                    .lineLimit(1)
                    .minimumScaleFactor(0.9)
                    .dynamicTypeSize(...DynamicTypeSize.xxLarge)
                    .padding(.horizontal, 4)
            } else {
                VStack(spacing: 2) {
                    Text("\(score)")
                        .font(AppTheme.font(.title, weight: .bold).monospacedDigit())
                        .foregroundStyle(tint)
                        .lineLimit(1)
                        .minimumScaleFactor(0.85)
                    Text("\(percentage)% · /25")
                        .font(AppTheme.captionMedium.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .minimumScaleFactor(0.9)
                }
                .dynamicTypeSize(...DynamicTypeSize.xxLarge)
                .padding(.horizontal, 8)
            }
        }
        .frame(width: size, height: size)
        .onAppear {
            if reduceMotion || compact {
                animatedFraction = targetFraction
            } else {
                animatedFraction = 0
                withAnimation(.easeOut(duration: 0.5)) {
                    animatedFraction = targetFraction
                }
            }
        }
        .onChange(of: score) { _, _ in
            if reduceMotion {
                animatedFraction = targetFraction
            } else {
                withAnimation(.easeOut(duration: 0.35)) {
                    animatedFraction = targetFraction
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Điểm Nhìn lại 2 tuần: \(score) trên 25, tương đương \(percentage) phần trăm")
    }
}

private struct WHO5ChartPoint: Identifiable, Equatable {
    let id: String
    let index: Int
    let assessment: WHO5Assessment
    let score: Int
    let shortDate: String
    let fullDate: String
}

private struct WHO5PillarItem: Identifiable {
    let id: Int
    let shortLabel: String
    let score: Int
}

private struct WHO5HistoryChartSection: View, Equatable {
    let points: [WHO5ChartPoint]
    var suggestedCounselorAssessmentID: String? = nil

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @State private var selectedID: String?
    @State private var showsBreakdown = false

    nonisolated static func == (lhs: WHO5HistoryChartSection, rhs: WHO5HistoryChartSection) -> Bool {
        lhs.points == rhs.points
            && lhs.suggestedCounselorAssessmentID == rhs.suggestedCounselorAssessmentID
    }

    private var containerBackground: Color {
        colorScheme == .dark ? AppTheme.cardBackground : AppTheme.surfaceBackground
    }

    private var containerBorderWidth: CGFloat {
        contrast == .increased ? 1.5 : 1
    }

    @MainActor
    static func buildPoints(from assessments: [WHO5Assessment]) -> [WHO5ChartPoint] {
        let recent = Array(assessments.prefix(8).reversed())
        return recent.enumerated().map { index, item in
            let formatted = WellnessDates.formatPair(item.created_at)
            return WHO5ChartPoint(
                id: item.id,
                index: index,
                assessment: item,
                score: min(max(item.total_score, 0), 25),
                shortDate: formatted.shortDay.isEmpty ? "#\(index + 1)" : formatted.shortDay,
                fullDate: formatted.fullDate
            )
        }
    }

    private func activePoint(in points: [WHO5ChartPoint]) -> WHO5ChartPoint? {
        if let selectedID, let match = points.first(where: { $0.id == selectedID }) {
            return match
        }
        return points.last
    }

    private func suggestsCounselor(for point: WHO5ChartPoint) -> Bool {
        suggestedCounselorAssessmentID == point.id
    }

    private func zoneLabel(for score: Int, suggestCounselor: Bool = false) -> String {
        if suggestCounselor || score <= 12 {
            return "Cần chú ý"
        }
        if score <= 17 {
            return "Ổn định"
        }
        return "Tích cực"
    }

    private func pillars(for item: WHO5Assessment) -> [WHO5PillarItem] {
        [
            WHO5PillarItem(id: 1, shortLabel: "Vui vẻ", score: min(max(item.q1, 0), 5)),
            WHO5PillarItem(id: 2, shortLabel: "Bình tĩnh", score: min(max(item.q2, 0), 5)),
            WHO5PillarItem(id: 3, shortLabel: "Năng động", score: min(max(item.q3, 0), 5)),
            WHO5PillarItem(id: 4, shortLabel: "Tươi tỉnh", score: min(max(item.q4, 0), 5)),
            WHO5PillarItem(id: 5, shortLabel: "Hứng thú", score: min(max(item.q5, 0), 5))
        ]
    }

    private func accessibilityOverview(for points: [WHO5ChartPoint]) -> String {
        guard let latest = points.last else { return "Chưa có dữ liệu Nhìn lại 2 tuần" }
        let percent = latest.score * 4
        let label = zoneLabel(for: latest.score, suggestCounselor: suggestsCounselor(for: latest))
        return "Biểu đồ Nhìn lại 2 tuần gồm \(points.count) lần ghi nhận. Gần nhất ngày \(latest.fullDate) đạt \(latest.score) trên 25 điểm (\(percent) phần trăm, mức \(label)). Ngưỡng tham chiếu là 13 trên 25."
    }

    private func accessibilityPointValue(for point: WHO5ChartPoint, totalCount: Int) -> String {
        let percent = point.score * 4
        let label = zoneLabel(for: point.score, suggestCounselor: suggestsCounselor(for: point))
        return "Lần \(point.index + 1) trên \(totalCount), ngày \(point.fullDate): \(point.score) trên 25 điểm (\(percent) phần trăm), mức \(label)"
    }

    var body: some View {
        Group {
            if let active = activePoint(in: points) {
                let activeSuggestsCounselor = suggestsCounselor(for: active)
                let activeTint = who5ScoreColor(active.score, suggestCounselor: activeSuggestsCounselor)
                let activeZoneLabel = zoneLabel(for: active.score, suggestCounselor: activeSuggestsCounselor)

                VStack(alignment: .leading, spacing: 12) {
                    Group {
                        if dynamicTypeSize.isAccessibilitySize {
                            VStack(alignment: .leading, spacing: 6) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Nhìn lại 2 tuần")
                                        .font(AppTheme.detailSemibold)
                                        .foregroundStyle(.secondary)
                                    Text(active.shortDate)
                                        .font(AppTheme.caption.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                                HStack(alignment: .center, spacing: 10) {
                                    Text("\(active.score)/25")
                                        .font(AppTheme.title2.monospacedDigit())
                                        .foregroundStyle(.primary)
                                    zoneBadge(label: activeZoneLabel, tint: activeTint)
                                }
                            }
                        } else {
                            VStack(alignment: .leading, spacing: 6) {
                                HStack(alignment: .firstTextBaseline, spacing: 8) {
                                    Text("Nhìn lại 2 tuần")
                                        .font(AppTheme.detailSemibold)
                                        .foregroundStyle(.secondary)
                                    Spacer(minLength: 8)
                                    Text(active.shortDate)
                                        .font(AppTheme.caption.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                                HStack(alignment: .center, spacing: 10) {
                                    Text("\(active.score)/25")
                                        .font(AppTheme.title2.monospacedDigit())
                                        .foregroundStyle(.primary)
                                    zoneBadge(label: activeZoneLabel, tint: activeTint)
                                }
                            }
                        }
                    }
                    .accessibilityHidden(true)

                    Group {
                        if points.count >= 2 {
                            trendChart(points: points, active: active, activeTint: activeTint)
                        } else {
                            singleScoreBar(score: active.score, tint: activeTint)
                        }
                    }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(accessibilityOverview(for: points))
                    .accessibilityValue(accessibilityPointValue(for: active, totalCount: points.count))
                    .optionalAccessibilityAdjustable(isEnabled: points.count >= 2) { direction in
                        guard points.count >= 2 else { return }
                        let currentIndex = active.index
                        let nextIndex: Int
                        switch direction {
                        case .increment:
                            nextIndex = min(points.count - 1, currentIndex + 1)
                        case .decrement:
                            nextIndex = max(0, currentIndex - 1)
                        @unknown default:
                            nextIndex = currentIndex
                        }
                        selectedID = points[nextIndex].id
                    }

                    VStack(alignment: .leading, spacing: 0) {
                        Divider()

                        Button {
                            withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                                showsBreakdown.toggle()
                            }
                        } label: {
                            HStack(spacing: 8) {
                                Text(showsBreakdown ? "Ẩn chi tiết 5 mục" : "Chi tiết 5 mục")
                                    .font(AppTheme.detailMedium)
                                    .foregroundStyle(.secondary)
                                Spacer(minLength: 8)
                                Image(systemName: showsBreakdown ? "chevron.up" : "chevron.down")
                                    .font(.caption.weight(.semibold))
                                    .foregroundStyle(.secondary)
                                    .accessibilityHidden(true)
                            }
                            .frame(minHeight: AppLayout.minTouchTarget)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)

                        if showsBreakdown {
                            pillarList(for: active.assessment, tint: activeTint)
                                .padding(.top, 4)
                                .padding(.bottom, 4)
                                .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                        }
                    }
                }
                .padding(.horizontal, AppLayout.compactCardPadding)
                .padding(.top, AppLayout.compactCardPadding)
                .padding(.bottom, showsBreakdown ? 12 : 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    containerBackground,
                    in: RoundedRectangle(cornerRadius: AppLayout.cardCornerRadius, style: .continuous)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: AppLayout.cardCornerRadius, style: .continuous)
                        .strokeBorder(AppTheme.cardStroke, lineWidth: containerBorderWidth)
                )
            }
        }
        .onChange(of: points) { _, nextPoints in
            if let currentSelected = selectedID,
               !nextPoints.contains(where: { $0.id == currentSelected }) {
                selectedID = nil
            }
        }
        .onChange(of: points.last?.id) { _, _ in
            selectedID = nil
        }
    }

    private func singleScoreBar(score: Int, tint: Color) -> some View {
        let ratio = min(max(Double(score) / 25.0, 0), 1)
        let thresholdRatio = 13.0 / 25.0
        let markerColor = colorScheme == .dark ? Color.white.opacity(0.45) : Color.black.opacity(0.25)

        return VStack(alignment: .leading, spacing: 6) {
            Canvas { context, size in
                guard size.width > 0 else { return }
                let barHeight: CGFloat = 10
                let barY = (size.height - barHeight) * 0.5
                let trackRect = CGRect(x: 0, y: barY, width: size.width, height: barHeight)
                context.fill(
                    Path(roundedRect: trackRect, cornerRadius: barHeight * 0.5),
                    with: .color(AppTheme.pillTrackBackground)
                )

                let fillWidth = min(size.width, max(barHeight, size.width * ratio))
                let fillRect = CGRect(x: 0, y: barY, width: fillWidth, height: barHeight)
                context.fill(
                    Path(roundedRect: fillRect, cornerRadius: barHeight * 0.5),
                    with: .color(tint)
                )

                let markerRect = CGRect(x: size.width * thresholdRatio, y: 0, width: 1.5, height: size.height)
                context.fill(Path(markerRect), with: .color(markerColor))
            }
            .frame(height: 14)
            .accessibilityHidden(true)

            HStack {
                Text("0")
                Spacer()
                Text("Ngưỡng 13")
                Spacer()
                Text("25")
            }
            .font(AppTheme.caption2.monospacedDigit())
            .foregroundStyle(.secondary)
        }
    }

    private func zoneBadge(label: String, tint: Color) -> some View {
        let fillAlpha = colorScheme == .dark ? 0.18 : (contrast == .increased ? 0.09 : 0.11)
        return Text(label)
            .font(AppTheme.captionSemibold)
            .foregroundStyle(tint)
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .background(tint.opacity(fillAlpha), in: Capsule())
    }

    private func xAxisLabels(for points: [WHO5ChartPoint]) -> (start: String, end: String) {
        let firstDate = points.first?.shortDate ?? ""
        let lastDate = points.last?.shortDate ?? ""
        if firstDate == lastDate {
            return ("Lần 1", "Lần \(points.count)")
        }
        return (firstDate, lastDate)
    }

    private func trendChart(points: [WHO5ChartPoint], active: WHO5ChartPoint, activeTint: Color) -> some View {
        let lastIndex = max(1, points.count - 1)
        let axisLabels = xAxisLabels(for: points)

        return VStack(alignment: .leading, spacing: 6) {
            Chart {
                RuleMark(y: .value("Ngưỡng", 13))
                    .foregroundStyle(Color.secondary.opacity(0.32))
                    .lineStyle(StrokeStyle(lineWidth: 1, dash: [3, 4]))

                ForEach(points) { point in
                    AreaMark(
                        x: .value("Lần", point.index),
                        yStart: .value("Đáy", 0),
                        yEnd: .value("Điểm", point.score)
                    )
                    .interpolationMethod(.catmullRom)
                    .foregroundStyle(
                        LinearGradient(
                            colors: [activeTint.opacity(colorScheme == .dark ? 0.24 : 0.16), activeTint.opacity(0.0)],
                            startPoint: .top,
                            endPoint: .bottom
                        )
                    )

                    LineMark(
                        x: .value("Lần", point.index),
                        y: .value("Điểm", point.score)
                    )
                    .interpolationMethod(.catmullRom)
                    .lineStyle(StrokeStyle(lineWidth: 2.5, lineCap: .round, lineJoin: .round))
                    .foregroundStyle(activeTint)
                }

                ForEach(points) { point in
                    let isSelected = point.id == active.id
                    let pointTint = who5ScoreColor(point.score, suggestCounselor: suggestsCounselor(for: point))

                    PointMark(
                        x: .value("Lần", point.index),
                        y: .value("Điểm", point.score)
                    )
                    .symbolSize(isSelected ? 76 : 32)
                    .foregroundStyle(pointTint)

                    if isSelected {
                        PointMark(
                            x: .value("Lần", point.index),
                            y: .value("Điểm", point.score)
                        )
                        .symbolSize(18)
                        .foregroundStyle(containerBackground)
                    }
                }
            }
            .chartYScale(domain: 0...25)
            .chartXScale(domain: -0.2...(Double(lastIndex) + 0.2))
            .chartYAxis {
                AxisMarks(position: .trailing, values: [0, 13, 25]) { value in
                    AxisGridLine(stroke: StrokeStyle(lineWidth: 0.5))
                        .foregroundStyle(Color.secondary.opacity(0.14))
                    AxisValueLabel {
                        if let scoreValue = value.as(Int.self) {
                            Text("\(scoreValue)")
                                .font(AppTheme.caption.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            }
            .chartXAxis(.hidden)
            .chartOverlay { proxy in
                GeometryReader { geometry in
                    Rectangle()
                        .fill(Color.clear)
                        .contentShape(Rectangle())
                        .onTapGesture { location in
                            guard let plotFrame = proxy.plotFrame else { return }
                            let origin = geometry[plotFrame].origin
                            let relativeX = location.x - origin.x
                            guard let tappedValue: Double = proxy.value(atX: relativeX) else { return }
                            let nearest = points.min { abs(Double($0.index) - tappedValue) < abs(Double($1.index) - tappedValue) }
                            if let nearest {
                                withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                                    selectedID = nearest.id
                                }
                            }
                        }
                }
            }
            .frame(height: 132)

            HStack {
                Text(axisLabels.start)
                Spacer(minLength: 8)
                Text(axisLabels.end)
            }
            .font(AppTheme.caption.monospacedDigit())
            .foregroundStyle(.secondary)
            .padding(.trailing, 26)
            .accessibilityHidden(true)
        }
    }

    private func pillarList(for item: WHO5Assessment, tint: Color) -> some View {
        let items = pillars(for: item)

        return VStack(spacing: 10) {
            ForEach(items) { pillar in
                let ratio = Double(pillar.score) / 5.0
                let barTint = pillar.score <= 2 ? AppTheme.laneOrange : tint

                Group {
                    if dynamicTypeSize.isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 6) {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Text(pillar.shortLabel)
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                                Spacer(minLength: 8)
                                Text("\(pillar.score)/5")
                                    .font(AppTheme.detailSemibold.monospacedDigit())
                                    .foregroundStyle(.primary)
                            }
                            pillarBar(ratio: ratio, barTint: barTint)
                        }
                    } else {
                        HStack(spacing: 12) {
                            Text(pillar.shortLabel)
                                .font(AppTheme.caption)
                                .foregroundStyle(.secondary)
                                .frame(minWidth: 74, alignment: .leading)

                            pillarBar(ratio: ratio, barTint: barTint)

                            Text("\(pillar.score)/5")
                                .font(AppTheme.captionSemibold.monospacedDigit())
                                .foregroundStyle(.primary)
                                .frame(minWidth: 28, alignment: .trailing)
                        }
                    }
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("\(pillar.shortLabel): \(pillar.score) trên 5 điểm")
            }
        }
    }

    private func pillarBar(ratio: Double, barTint: Color) -> some View {
        Canvas { context, size in
            guard size.width > 0, size.height > 0 else { return }
            let cornerRadius = size.height * 0.5
            let trackRect = CGRect(origin: .zero, size: size)
            context.fill(
                Path(roundedRect: trackRect, cornerRadius: cornerRadius),
                with: .color(AppTheme.pillTrackBackground)
            )
            let fillWidth = min(size.width, max(size.height, size.width * ratio))
            let fillRect = CGRect(x: 0, y: 0, width: fillWidth, height: size.height)
            context.fill(
                Path(roundedRect: fillRect, cornerRadius: cornerRadius),
                with: .color(barTint)
            )
        }
        .frame(height: 6)
        .accessibilityHidden(true)
    }
}

struct MoodDayBucket: Identifiable, Equatable, Sendable {
    let id: String
    let date: Date
    let dayNumber: String
    let fullDayLabel: String
    let isToday: Bool
    let checkin: MoodCheckin?
}

enum MoodTrendCalendar {
    static func buildBuckets(
        from checkins: [MoodCheckin],
        days: Int = 14,
        referenceDate: Date = Date(),
        calendar: Calendar = .autoupdatingCurrent
    ) -> [MoodDayBucket] {
        guard days > 0 else { return [] }

        var latestByDayKey: [Int: (date: Date, checkin: MoodCheckin)] = [:]
        latestByDayKey.reserveCapacity(min(checkins.count, days))
        for item in checkins {
            guard let createdAt = CaseTextFormat.parseTimestamp(item.created_at) else { continue }
            let key = numericDayKey(for: createdAt, calendar: calendar)
            if let existing = latestByDayKey[key], existing.date >= createdAt {
                continue
            }
            latestByDayKey[key] = (createdAt, item)
        }

        let todayStart = calendar.startOfDay(for: referenceDate)
        return (0..<days).compactMap { offset in
            let daysAgo = (days - 1) - offset
            guard let day = calendar.date(byAdding: .day, value: -daysAgo, to: todayStart) else {
                return nil
            }
            let components = calendar.dateComponents([.year, .month, .day], from: day)
            let year = components.year ?? 0
            let month = components.month ?? 0
            let dayNumber = components.day ?? 0
            let key = year * 10000 + month * 100 + dayNumber
            return MoodDayBucket(
                id: formatDayID(year: year, month: month, day: dayNumber),
                date: day,
                dayNumber: "\(dayNumber)",
                fullDayLabel: formatShortDay(day: dayNumber, month: month),
                isToday: daysAgo == 0,
                checkin: latestByDayKey[key]?.checkin
            )
        }
    }

    private static func numericDayKey(for date: Date, calendar: Calendar) -> Int {
        let components = calendar.dateComponents([.year, .month, .day], from: date)
        return (components.year ?? 0) * 10000 + (components.month ?? 0) * 100 + (components.day ?? 0)
    }

    private static func formatDayID(year: Int, month: Int, day: Int) -> String {
        let yearText = year < 1000 ? String(format: "%04d", year) : "\(year)"
        let monthText = month < 10 ? "0\(month)" : "\(month)"
        let dayText = day < 10 ? "0\(day)" : "\(day)"
        return "\(yearText)-\(monthText)-\(dayText)"
    }

    private static func formatShortDay(day: Int, month: Int) -> String {
        let dayText = day < 10 ? "0\(day)" : "\(day)"
        let monthText = month < 10 ? "0\(month)" : "\(month)"
        return "\(dayText)/\(monthText)"
    }
}

private struct MoodTrendStrip: View, Equatable {
    let buckets: [MoodDayBucket]

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @State private var selectedBucketID: String?

    nonisolated static func == (lhs: MoodTrendStrip, rhs: MoodTrendStrip) -> Bool {
        lhs.buckets == rhs.buckets
    }

    private var containerBackground: Color {
        colorScheme == .dark ? AppTheme.cardBackground : AppTheme.surfaceBackground
    }

    private var containerBorderWidth: CGFloat {
        contrast == .increased ? 1.5 : 1
    }

    private let maxBarHeight: CGFloat = 68

    private func accessibilitySummary(for buckets: [MoodDayBucket]) -> String {
        let recorded = buckets.compactMap(\.checkin)
        guard !recorded.isEmpty else {
            return "Biểu đồ cảm xúc \(buckets.count) ngày qua, chưa có ngày nào được ghi nhận"
        }
        let average = Double(recorded.map(\.mood_level).reduce(0, +)) / Double(recorded.count)
        let latestText = recorded.last.map { ", gần nhất là \(AppTheme.moodLabel($0.mood_level))" } ?? ""
        return "Biểu đồ \(buckets.count) ngày qua, đã ghi nhận \(recorded.count) ngày, mức trung bình \(String(format: "%.1f", average)) trên 5\(latestText)"
    }

    private func accessibilitySelectedValue(
        selectedBucket: MoodDayBucket?,
        recordedBuckets: [MoodDayBucket]
    ) -> String {
        guard !recordedBuckets.isEmpty else {
            return "Chưa có dữ liệu"
        }
        if let selectedBucket, let checkin = selectedBucket.checkin {
            return "Ngày \(selectedBucket.fullDayLabel): \(AppTheme.moodLabel(checkin.mood_level)), mức \(checkin.mood_level) trên 5"
        }
        if let latest = recordedBuckets.last, let checkin = latest.checkin {
            return "Gần nhất ngày \(latest.fullDayLabel): \(AppTheme.moodLabel(checkin.mood_level)), mức \(checkin.mood_level) trên 5"
        }
        return ""
    }

    var body: some View {
        let activeBuckets = buckets
        let barWidth: CGFloat = 20
        let selectedBucket = selectedBucketID.flatMap { id in activeBuckets.first(where: { $0.id == id }) }
        let recordedBuckets = activeBuckets.filter { $0.checkin != nil }
        let recordedCount = recordedBuckets.count

        VStack(alignment: .leading, spacing: 14) {
            if dynamicTypeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 4) {
                    Text("7 ngày qua")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(.secondary)
                    moodHeaderDetail(selectedBucket: selectedBucket, recordedCount: recordedCount)
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text("7 ngày qua")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 4)
                    moodHeaderDetail(selectedBucket: selectedBucket, recordedCount: recordedCount)
                }
            }

            let barsContent = HStack(alignment: .bottom, spacing: 12) {
                ForEach(activeBuckets) { bucket in
                    let clamped = bucket.checkin.map { min(max($0.mood_level, 1), 5) }
                    let tint = clamped.map { AppTheme.moodColor($0) }
                    let barHeight = clamped.map { max(14, maxBarHeight * CGFloat($0) / 5.0) } ?? 0
                    let isSelected = bucket.id == selectedBucketID

                    Button {
                        guard bucket.checkin != nil else { return }
                        withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                            selectedBucketID = isSelected ? nil : bucket.id
                        }
                    } label: {
                        VStack(spacing: 6) {
                            ZStack(alignment: .bottom) {
                                Capsule()
                                    .fill(AppTheme.pillTrackBackground)
                                    .frame(width: barWidth, height: maxBarHeight)

                                if let tint, barHeight > 0 {
                                    Capsule()
                                        .fill(tint.opacity(isSelected || bucket.isToday ? 1.0 : 0.80))
                                        .frame(width: barWidth, height: barHeight)
                                }
                            }

                            Text(bucket.dayNumber)
                                .font(AppTheme.font(.caption, weight: (isSelected || bucket.isToday) ? .bold : .regular).monospacedDigit())
                                .foregroundStyle(isSelected || bucket.isToday ? AppTheme.accentText : .secondary)
                                .lineLimit(1)
                                .minimumScaleFactor(0.75)
                                .dynamicTypeSize(...DynamicTypeSize.accessibility1)
                        }
                        .frame(
                            minWidth: dynamicTypeSize.isAccessibilitySize ? AppLayout.minTouchTarget : nil,
                            maxWidth: dynamicTypeSize.isAccessibilitySize ? nil : .infinity,
                            minHeight: AppLayout.minTouchTarget
                        )
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(bucket.checkin == nil)
                }
            }
            .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: activeBuckets)

            if dynamicTypeSize.isAccessibilitySize {
                ScrollView(.horizontal, showsIndicators: false) {
                    barsContent
                        .padding(.horizontal, 2)
                }
            } else {
                barsContent
            }
        }
        .padding(AppLayout.compactCardPadding)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            containerBackground,
            in: RoundedRectangle(cornerRadius: AppLayout.cardCornerRadius, style: .continuous)
        )
        .overlay(
            RoundedRectangle(cornerRadius: AppLayout.cardCornerRadius, style: .continuous)
                .strokeBorder(AppTheme.cardStroke, lineWidth: containerBorderWidth)
        )
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibilitySummary(for: activeBuckets))
        .accessibilityValue(accessibilitySelectedValue(selectedBucket: selectedBucket, recordedBuckets: recordedBuckets))
        .optionalAccessibilityAdjustable(isEnabled: recordedBuckets.count >= 2) { direction in
            guard recordedBuckets.count >= 2 else { return }
            let currentIndex = selectedBucketID.flatMap { id in
                recordedBuckets.firstIndex(where: { $0.id == id })
            }
            let nextIndex: Int
            switch direction {
            case .increment:
                if let currentIndex {
                    nextIndex = min(recordedBuckets.count - 1, currentIndex + 1)
                } else {
                    nextIndex = recordedBuckets.count - 1
                }
            case .decrement:
                if let currentIndex {
                    nextIndex = max(0, currentIndex - 1)
                } else {
                    nextIndex = max(0, recordedBuckets.count - 2)
                }
            @unknown default:
                nextIndex = currentIndex ?? (recordedBuckets.count - 1)
            }
            selectedBucketID = recordedBuckets[nextIndex].id
        }
        .onChange(of: buckets) { _, nextBuckets in
            if let currentSelected = selectedBucketID,
               !nextBuckets.contains(where: { $0.id == currentSelected && $0.checkin != nil }) {
                selectedBucketID = nil
            }
        }
    }

    @ViewBuilder
    private func moodHeaderDetail(selectedBucket: MoodDayBucket?, recordedCount: Int) -> some View {
        if let selectedBucket, let checkin = selectedBucket.checkin {
            Text("\(selectedBucket.fullDayLabel) · \(AppTheme.moodLabel(checkin.mood_level))")
                .font(AppTheme.captionSemibold.monospacedDigit())
                .foregroundStyle(AppTheme.moodColor(checkin.mood_level))
        } else if recordedCount > 0 {
            Text("\(recordedCount)/7 ngày")
                .font(AppTheme.caption.monospacedDigit())
                .foregroundStyle(.secondary)
        }
    }
}

@MainActor
enum WellnessDates {
    static let maxCacheEntries = 256
    static let evictionBatchSize = 32
    private static var formattedCache: [String: (shortDay: String, fullDate: String)] = [:]
    private static var insertionOrder: [String] = []
    private static var cachedTimeZoneID = TimeZone.autoupdatingCurrent.identifier

    private static let display: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "vi_VN")
        formatter.timeZone = .autoupdatingCurrent
        formatter.dateFormat = "dd/MM · HH:mm"
        return formatter
    }()

    private static let dayOnly: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "vi_VN")
        formatter.timeZone = .autoupdatingCurrent
        formatter.dateFormat = "dd/MM"
        return formatter
    }()

    static var cachedEntryCount: Int {
        formattedCache.count
    }

    static func containsCachedKey(_ raw: String) -> Bool {
        formattedCache[raw] != nil
    }

    static func clearCache() {
        formattedCache.removeAll(keepingCapacity: true)
        insertionOrder.removeAll(keepingCapacity: true)
        cachedTimeZoneID = TimeZone.autoupdatingCurrent.identifier
    }

    static func formatPair(_ raw: String) -> (shortDay: String, fullDate: String) {
        let currentTimeZoneID = TimeZone.autoupdatingCurrent.identifier
        if currentTimeZoneID != cachedTimeZoneID {
            formattedCache.removeAll(keepingCapacity: true)
            insertionOrder.removeAll(keepingCapacity: true)
            cachedTimeZoneID = currentTimeZoneID
        }
        if let cached = formattedCache[raw] {
            return cached
        }
        let result: (shortDay: String, fullDate: String)
        if let date = CaseTextFormat.parseTimestamp(raw) {
            result = (dayOnly.string(from: date), display.string(from: date))
        } else {
            result = ("", raw)
        }
        if formattedCache.count >= maxCacheEntries {
            let countToEvict = min(evictionBatchSize, insertionOrder.count)
            if countToEvict > 0 {
                for evictedKey in insertionOrder.prefix(countToEvict) {
                    formattedCache.removeValue(forKey: evictedKey)
                }
                insertionOrder.removeFirst(countToEvict)
            } else {
                formattedCache.removeAll(keepingCapacity: true)
            }
        }
        formattedCache[raw] = result
        insertionOrder.append(raw)
        return result
    }

    static func format(_ raw: String) -> String {
        formatPair(raw).fullDate
    }

    static func shortDay(_ raw: String) -> String {
        formatPair(raw).shortDay
    }
}

private extension View {
    @ViewBuilder
    func optionalAccessibilityAdjustable(
        isEnabled: Bool,
        action: @escaping (AccessibilityAdjustmentDirection) -> Void
    ) -> some View {
        if isEnabled {
            self.accessibilityAdjustableAction(action)
        } else {
            self
        }
    }
}
