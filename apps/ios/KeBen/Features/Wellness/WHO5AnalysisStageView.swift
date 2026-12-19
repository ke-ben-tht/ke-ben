import SwiftUI

enum WHO5AnalyzingPhase: Int, CaseIterable, Equatable, Sendable {
    case collecting = 0
    case processing = 1
    case analyzing = 2

    var title: String {
        switch self {
        case .collecting: "Đang thu thập thông tin…"
        case .processing: "Đang xử lý thông tin…"
        case .analyzing: "Đang phân tích…"
        }
    }

    var detail: String {
        switch self {
        case .collecting: "Ghi nhận 5 khía cạnh tinh thần trong hai tuần qua"
        case .processing: "Đối chiếu cảm xúc, giấc ngủ và mức năng lượng"
        case .analyzing: "Hoàn thiện nhận xét sơ bộ ngắn gọn cho bạn"
        }
    }

    var durationMilliseconds: Int {
        switch self {
        case .collecting: 3300
        case .processing: 3400
        case .analyzing: 3300
        }
    }

    var orbParameters: StrandsOrbParameters {
        switch self {
        case .collecting:
            return StrandsOrbParameters(
                energy: 0.48,
                speed: 0.85,
                flowSpeed: 1.05,
                waviness: 0.90,
                spread: 0.86
            )
        case .processing:
            return StrandsOrbParameters(
                energy: 0.74,
                speed: 1.15,
                flowSpeed: 1.50,
                waviness: 1.12,
                spread: 1.02
            )
        case .analyzing:
            return StrandsOrbParameters(
                energy: 0.90,
                speed: 1.38,
                flowSpeed: 1.90,
                waviness: 1.24,
                spread: 1.12
            )
        }
    }
}

enum WHO5LocalFallbackBuilder {
    private static let domainNames: [String] = [
        "tinh thần vui vẻ và thoải mái",
        "cảm giác bình tĩnh và thư giãn",
        "sự năng động và mức năng lượng",
        "cảm giác sảng khoái sau giấc ngủ",
        "sự hứng thú trong ngày"
    ]

    static let defaultOpener = "Mình vừa hoàn thành phần Nhìn lại 2 tuần và muốn trò chuyện thêm một chút."

    static func normalizedOpener(from analysis: WHO5AnalysisResult, totalScore: Int) -> String {
        let trimmed = analysis.chat_opener.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty {
            return trimmed
        }
        return "Mình vừa làm xong phần Nhìn lại 2 tuần được \(totalScore)/25 và muốn trò chuyện thêm một chút."
    }

    static func build(from result: WHO5Result) -> WHO5AnalysisResult {
        let assessment = result.assessment
        let scores = [assessment.q1, assessment.q2, assessment.q3, assessment.q4, assessment.q5]
        var minIndex = 0
        var maxIndex = 0
        for index in 1..<scores.count {
            if scores[index] < scores[minIndex] {
                minIndex = index
            }
            if scores[index] > scores[maxIndex] {
                maxIndex = index
            }
        }
        let lowestDomain = domainNames[minIndex]
        let highestDomain = domainNames[maxIndex]

        let totalScore = min(max(assessment.total_score, 0), 25)
        let tone: WHO5AnalysisTone = if result.suggest_counselor {
            .supportive
        } else if totalScore >= 18 {
            .positive
        } else {
            .balanced
        }

        let delta = result.score_delta ?? result.previous_total_score.map { totalScore - $0 }
        let deteriorated = result.deteriorated == true

        let headline: String
        let summary: String
        let chatOpener: String

        switch tone {
        case .positive:
            if let delta, delta >= 4 {
                headline = "Nhịp tinh thần cải thiện và duy trì tích cực"
                summary = "Mức điểm \(totalScore)/25 tăng \(delta) điểm so với lần trước, ghi nhận sự khởi sắc rõ rệt ở \(highestDomain). Tiếp tục duy trì nhịp sinh hoạt ổn định hiện tại sẽ giúp bạn giữ vững nguồn năng lượng tích cực này."
                chatOpener = "Hai tuần gần đây mình thấy tinh thần khởi sắc hơn trước khá rõ, mình muốn kể thêm một chút."
            } else {
                headline = "Trạng thái tinh thần và năng lượng duy trì ổn định"
                summary = "Tổng điểm \(totalScore)/25 cho thấy bạn đang duy trì sự cân bằng tốt trong hai tuần qua, nổi bật ở \(highestDomain). Những thói quen lành mạnh hiện tại đang tạo nền tảng vững vàng cho nhịp học tập và nghỉ ngơi của bạn."
                chatOpener = "Hai tuần nay tâm trạng mình khá ổn, mình muốn chia sẻ thêm vài điều giúp mình giữ nhịp này."
            }
        case .balanced:
            if let delta, delta >= 4 {
                headline = "Mức độ thoải mái và năng lượng đang dần phục hồi"
                summary = "Kết quả \(totalScore)/25 tăng \(delta) điểm so với lần trước, cho thấy trạng thái tinh thần đã nhẹ nhàng hơn dù \(lowestDomain) vẫn cần thêm chú ý. Duy trì nhịp nghỉ ngơi điều độ sẽ giúp quá trình phục hồi này bền vững hơn."
                chatOpener = "Dạo này mình thấy tinh thần đỡ hơn trước rồi, nhưng vẫn muốn trò chuyện thêm một chút cho nhẹ đầu."
            } else {
                headline = "Nhịp tinh thần ở mức cân bằng và cần thêm hồi phục"
                summary = "Tổng điểm \(totalScore)/25 phản ánh trạng thái tương đối ổn định trong hai tuần qua, song \(lowestDomain) đang thấp hơn các khía cạnh còn lại. Dành thêm khoảng lặng để nghỉ ngơi và điều chỉnh nhịp học tập sẽ giúp bạn thấy dễ chịu hơn."
                chatOpener = "Hai tuần nay mình nhìn chung tạm ổn nhưng vẫn có vài lúc thấy hơi đuối, mình muốn tâm sự một chút."
            }
        case .supportive:
            if deteriorated, let delta, delta < 0 {
                headline = "Mức năng lượng giảm đáng kể so với lần ghi nhận trước"
                summary = "Tổng điểm \(totalScore)/25 giảm \(-delta) điểm so với lần trước, tập trung rõ nhất ở \(lowestDomain). Bạn có thể chia sẻ thêm cùng trợ lý AI hoặc trao đổi với chuyên viên tham vấn của trường khi cảm thấy sẵn sàng."
                chatOpener = "Gần đây tinh thần mình tụt xuống khá nhanh so với trước, mình muốn gỡ rối một vài áp lực đang gặp."
            } else {
                headline = "Mức năng lượng hai tuần qua đang ở ngưỡng cần quan tâm"
                summary = "Kết quả \(totalScore)/25 cho thấy cảm giác thoải mái đang suy giảm, đáng chú ý nhất là ở \(lowestDomain). Khi thấy phù hợp, bạn có thể trò chuyện thêm với trợ lý AI hoặc liên hệ chuyên viên tham vấn của trường để được lắng nghe."
                chatOpener = "Hai tuần nay mình thấy hơi đuối sức với nhiều chuyện, mình muốn nói chuyện thêm cho nhẹ lòng."
            }
        }

        return WHO5AnalysisResult(
            assessment_id: assessment.id,
            source: "fallback",
            tone: tone.rawValue,
            headline: headline,
            summary: summary,
            chat_opener: chatOpener,
            suggest_counselor: result.suggest_counselor,
            previous_total_score: result.previous_total_score,
            previous_created_at: result.previous_created_at,
            score_delta: delta
        )
    }
}

struct WHO5AnalyzingStageView: View {
    let phase: WHO5AnalyzingPhase
    let pulseTrigger: Int
    let pulseStrength: Double

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    private var orbDimension: CGFloat {
        dynamicTypeSize.isAccessibilitySize ? 176 : 200
    }

    private var auraColors: [Color] {
        if colorScheme == .dark {
            return [
                Color(red: 0.22, green: 0.74, blue: 0.97).opacity(0.24),
                Color(red: 0.545, green: 0.424, blue: 1.0).opacity(0.14),
                .clear
            ]
        }
        return [
            Color(red: 0.059, green: 0.420, blue: 0.961).opacity(0.16),
            Color(red: 0.427, green: 0.290, blue: 1.0).opacity(0.09),
            .clear
        ]
    }

    var body: some View {
        VStack(spacing: 22) {
            ZStack {
                Circle()
                    .fill(
                        RadialGradient(
                            colors: auraColors,
                            center: .center,
                            startRadius: 8,
                            endRadius: orbDimension * 0.68
                        )
                    )
                    .frame(width: orbDimension + 52, height: orbDimension + 52)
                    .blur(radius: 14)
                    .accessibilityHidden(true)

                StrandsOrbView(
                    parameters: phase.orbParameters,
                    pulseTrigger: pulseTrigger,
                    pulseStrength: pulseStrength,
                    enableIntro: true
                )
                .frame(width: orbDimension, height: orbDimension)
            }
            .frame(width: orbDimension + 20, height: orbDimension + 20)

            VStack(spacing: 6) {
                Text(phase.title)
                    .font(AppTheme.title3)
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
                    .id("phase-title-\(phase.rawValue)")
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))

                Text(phase.detail)
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
                    .id("phase-detail-\(phase.rawValue)")
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }
            .frame(maxWidth: 320)
            .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: phase)
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(phase.title) \(phase.detail)")

            HStack(spacing: 7) {
                ForEach(WHO5AnalyzingPhase.allCases, id: \.rawValue) { step in
                    let isActive = step == phase
                    let isDone = step.rawValue < phase.rawValue
                    Capsule()
                        .fill(
                            isActive
                                ? AppTheme.accent
                                : (isDone ? AppTheme.accent.opacity(0.45) : AppTheme.pillTrackBackground)
                        )
                        .frame(width: isActive ? 24 : 6, height: 6)
                }
            }
            .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: phase)
            .accessibilityHidden(true)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 12)
    }
}

struct WHO5ResultStageView: View {
    let result: WHO5Result
    let analysis: WHO5AnalysisResult

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    @State private var isSpeaking = false
    @State private var showsBreakdown = false
    @State private var revealSkipNonce = 0
    @AccessibilityFocusState(for: .voiceOver) private var headlineFocused: Bool

    private var tone: WHO5AnalysisTone {
        analysis.resolvedTone
    }

    private var toneColor: Color {
        switch tone {
        case .positive: AppTheme.laneGreen
        case .balanced: AppTheme.statusInfo
        case .supportive: AppTheme.laneOrange
        }
    }

    private var clampedScore: Int {
        min(max(result.assessment.total_score, 0), 25)
    }

    private var percentage: Int {
        clampedScore * 4
    }

    private var resolvedDelta: Int? {
        if let delta = analysis.score_delta ?? result.score_delta {
            return delta
        }
        if let previousScore = analysis.previous_total_score ?? result.previous_total_score {
            return clampedScore - previousScore
        }
        return nil
    }

    private var deltaPillText: String? {
        guard let delta = resolvedDelta else { return nil }
        if delta > 0 {
            return "+\(delta) so với lần trước"
        }
        if delta < 0 {
            return "\(delta) so với lần trước"
        }
        return "Bằng lần trước"
    }

    private var domainItems: [(id: Int, label: String, score: Int)] {
        let item = result.assessment
        return [
            (1, "Vui vẻ & phấn chấn", min(max(item.q1, 0), 5)),
            (2, "Bình tĩnh & thư giãn", min(max(item.q2, 0), 5)),
            (3, "Năng động & năng lượng", min(max(item.q3, 0), 5)),
            (4, "Thức dậy tươi tỉnh", min(max(item.q4, 0), 5)),
            (5, "Điều thú vị hằng ngày", min(max(item.q5, 0), 5))
        ]
    }

    private var shieldSize: CGFloat {
        dynamicTypeSize.isAccessibilitySize ? 54 : 62
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            headerRow
            speechCard
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onAppear {
            if !reduceMotion && SystemPerformanceMonitor.shared.thermalState != .critical {
                isSpeaking = true
            } else {
                isSpeaking = false
            }
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(160))
                guard !Task.isCancelled else { return }
                headlineFocused = true
            }
        }
        .onChange(of: reduceMotion) { _, reduced in
            if reduced {
                isSpeaking = false
                revealSkipNonce += 1
            }
        }
    }

    @ViewBuilder
    private var headerRow: some View {
        if dynamicTypeSize.isAccessibilitySize {
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .center, spacing: 12) {
                    speakingShieldBadge
                    WHO5CompactScoreRing(
                        score: clampedScore,
                        tint: toneColor,
                        size: 42,
                        lineWidth: 4
                    )
                    scoreSummaryText
                }
                breakdownToggleButton
            }
            .padding(.bottom, 4)
        } else {
            HStack(alignment: .center, spacing: 12) {
                speakingShieldBadge

                HStack(alignment: .center, spacing: 10) {
                    WHO5CompactScoreRing(
                        score: clampedScore,
                        tint: toneColor,
                        size: 42,
                        lineWidth: 4
                    )
                    scoreSummaryText
                }

                Spacer(minLength: 4)

                breakdownToggleButton
            }
        }
    }

    private var speakingShieldBadge: some View {
        ZStack {
            Circle()
                .fill(
                    RadialGradient(
                        colors: [
                            toneColor.opacity(isSpeaking ? 0.24 : 0.13),
                            .clear
                        ],
                        center: .center,
                        startRadius: 4,
                        endRadius: shieldSize * 0.62
                    )
                )
                .frame(width: shieldSize + 10, height: shieldSize + 10)
                .scaleEffect(isSpeaking && !reduceMotion ? 1.08 : 1.0)
                .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: isSpeaking)

            ReactionShield(
                reaction: .speak(tone: tone, isSpeaking: isSpeaking),
                size: shieldSize
            )
        }
        .frame(width: shieldSize, height: shieldSize)
        .accessibilityHidden(true)
    }

    private var scoreSummaryText: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("\(clampedScore)/25 điểm · \(percentage)%")
                .font(AppTheme.detailSemibold.monospacedDigit())
                .foregroundStyle(.primary)
                .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
                .minimumScaleFactor(0.88)

            if let deltaPillText {
                Text(deltaPillText)
                    .font(AppTheme.captionMedium.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 2)
                    .background(AppTheme.pillTrackBackground, in: Capsule())
                    .lineLimit(dynamicTypeSize.isAccessibilitySize ? 2 : 1)
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var breakdownToggleButton: some View {
        Button {
            withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                showsBreakdown.toggle()
            }
        } label: {
            HStack(spacing: 4) {
                Text("5 câu")
                    .font(AppTheme.captionSemibold)
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))
                    .rotationEffect(.degrees(showsBreakdown ? 180 : 0))
                    .accessibilityHidden(true)
            }
            .foregroundStyle(.secondary)
            .padding(.horizontal, 11)
            .padding(.vertical, 7)
            .background(AppTheme.cardBackground, in: Capsule())
            .overlay {
                Capsule()
                    .strokeBorder(AppTheme.cardStroke, lineWidth: contrast == .increased ? 1.4 : 1)
            }
            .frame(minHeight: AppLayout.minTouchTarget)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(showsBreakdown ? "Ẩn chi tiết 5 câu" : "Xem chi tiết 5 câu")
        .accessibilityValue(showsBreakdown ? "Đang mở" : "Đang đóng")
    }

    private var speechCard: some View {
        let bubbleShape = WHO5SpeechBubbleShape(
            cornerRadius: 18,
            tailOffsetX: shieldSize * 0.5,
            tailWidth: 14,
            tailHeight: 7
        )

        return VStack(alignment: .leading, spacing: 12) {
            if showsBreakdown {
                breakdownSection
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
            }

            Text(analysis.headline)
                .font(AppTheme.font(.headline, weight: .semibold))
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
                .accessibilityFocused($headlineFocused)

            WHO5ProgressiveSummaryText(
                fullText: analysis.summary,
                skipNonce: revealSkipNonce,
                isSpeaking: $isSpeaking
            )
            .font(AppTheme.font(.subheadline, weight: .regular))
            .lineSpacing(3.5)
            .foregroundStyle(.primary.opacity(0.88))
            .fixedSize(horizontal: false, vertical: true)
            .contentShape(Rectangle())
            .onTapGesture {
                if isSpeaking {
                    revealSkipNonce += 1
                    isSpeaking = false
                }
            }

            Divider()

            Text("Kết quả chỉ mang tính tham khảo, không thay thế chẩn đoán y tế.")
                .font(AppTheme.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.top, 23)
        .padding(.horizontal, 16)
        .padding(.bottom, 16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            bubbleShape
                .fill(AppTheme.cardBackground)
                .shadow(
                    color: colorScheme == .dark ? .clear : .black.opacity(0.055),
                    radius: 10,
                    y: 4
                )
        }
        .overlay {
            bubbleShape
                .stroke(AppTheme.cardStroke, lineWidth: contrast == .increased ? 1.5 : 1)
                .allowsHitTesting(false)
        }
    }

    private var breakdownSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(domainItems, id: \.id) { item in
                let barColor = breakdownBarColor(for: item.score)
                if dynamicTypeSize.isAccessibilitySize {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(item.label)
                                .font(AppTheme.captionMedium)
                                .foregroundStyle(.secondary)
                            Spacer(minLength: 6)
                            Text("\(item.score)/5")
                                .font(AppTheme.captionSemibold.monospacedDigit())
                                .foregroundStyle(.primary)
                        }
                        breakdownBar(score: item.score, color: barColor)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("\(item.label): \(item.score) trên 5")
                } else {
                    HStack(spacing: 10) {
                        Text(item.label)
                            .font(AppTheme.captionMedium)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                        Spacer(minLength: 6)
                        breakdownBar(score: item.score, color: barColor)
                            .frame(width: 72)
                        Text("\(item.score)/5")
                            .font(AppTheme.captionSemibold.monospacedDigit())
                            .foregroundStyle(.primary)
                            .frame(width: 28, alignment: .trailing)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("\(item.label): \(item.score) trên 5")
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            AppTheme.surfaceBackground,
            in: RoundedRectangle(cornerRadius: 12, style: .continuous)
        )
        .overlay {
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(AppTheme.cardStroke, lineWidth: 0.75)
                .allowsHitTesting(false)
        }
    }

    private func breakdownBar(score: Int, color: Color) -> some View {
        let fraction = CGFloat(min(max(score, 0), 5)) / 5.0
        return GeometryReader { proxy in
            ZStack(alignment: .leading) {
                Capsule()
                    .fill(AppTheme.pillTrackBackground)
                Capsule()
                    .fill(color)
                    .frame(width: max(fraction > 0 ? 6 : 0, proxy.size.width * fraction))
            }
        }
        .frame(height: 6)
        .accessibilityHidden(true)
    }

    private func breakdownBarColor(for score: Int) -> Color {
        if score <= 1 {
            return AppTheme.laneOrange
        }
        if score >= 4 {
            return AppTheme.laneGreen
        }
        return AppTheme.statusInfo
    }
}

struct WHO5ResultActionBar: View {
    let suggestCounselor: Bool
    let onOpenCompanion: () -> Void
    let onOpenCounselor: () -> Void
    let onDone: () -> Void

    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast

    var body: some View {
        VStack(spacing: 8) {
            Button(action: onOpenCompanion) {
                Label("Trò chuyện với AI", systemImage: "bubble.left.and.text.bubble.right.fill")
                    .font(AppTheme.action)
                    .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                    .appButtonContentPadding()
            }
            .appProminentCapsuleButton(
                tint: AppTheme.prominentAccentFill,
                reduceTransparency: reduceTransparency,
                increasedContrast: contrast == .increased
            )

            if suggestCounselor {
                Button(action: onOpenCounselor) {
                    Label("Nhắn chuyên viên tham vấn", systemImage: "shield.lefthalf.filled")
                        .font(AppTheme.detailSemibold)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                        .appButtonContentPadding()
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)

                Button(action: onDone) {
                    Text("Hoàn tất")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.minTouchTarget)
                }
                .buttonStyle(.plain)
            } else {
                Button(action: onDone) {
                    Text("Hoàn tất")
                        .font(AppTheme.detailSemibold)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                        .appButtonContentPadding()
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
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
}

private struct WHO5CompactScoreRing: View {
    let score: Int
    let tint: Color
    let size: CGFloat
    let lineWidth: CGFloat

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
                .stroke(tint.opacity(0.16), lineWidth: lineWidth)

            Circle()
                .trim(from: 0, to: reduceMotion ? targetFraction : animatedFraction)
                .stroke(
                    tint,
                    style: StrokeStyle(lineWidth: lineWidth, lineCap: .round)
                )
                .rotationEffect(.degrees(-90))

            Text("\(score)")
                .font(AppTheme.detailBold.monospacedDigit())
                .foregroundStyle(tint)
                .lineLimit(1)
                .minimumScaleFactor(0.8)
                .dynamicTypeSize(...DynamicTypeSize.xxLarge)
        }
        .frame(width: size, height: size)
        .onAppear {
            if reduceMotion {
                animatedFraction = targetFraction
            } else {
                animatedFraction = 0
                withAnimation(.easeOut(duration: 0.58)) {
                    animatedFraction = targetFraction
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Điểm Nhìn lại 2 tuần: \(score) trên 25, tương đương \(percentage) phần trăm")
    }
}

private struct WHO5SpeechBubbleShape: Shape {
    let cornerRadius: CGFloat
    let tailOffsetX: CGFloat
    let tailWidth: CGFloat
    let tailHeight: CGFloat

    func path(in rect: CGRect) -> Path {
        let top = rect.minY + tailHeight
        let bottom = rect.maxY
        let left = rect.minX
        let right = rect.maxX
        let radius = min(cornerRadius, min((right - left) * 0.5, (bottom - top) * 0.5))

        let minTailX = left + radius + tailWidth * 0.5 + 4
        let maxTailX = right - radius - tailWidth * 0.5 - 4
        let clampedTailX = min(max(left + tailOffsetX, minTailX), max(minTailX, maxTailX))
        let tailLeft = clampedTailX - tailWidth * 0.5
        let tailRight = clampedTailX + tailWidth * 0.5

        var path = Path()
        path.move(to: CGPoint(x: left + radius, y: top))
        path.addLine(to: CGPoint(x: tailLeft, y: top))
        path.addQuadCurve(
            to: CGPoint(x: clampedTailX, y: rect.minY + 1.2),
            control: CGPoint(x: clampedTailX - 2.2, y: top)
        )
        path.addQuadCurve(
            to: CGPoint(x: tailRight, y: top),
            control: CGPoint(x: clampedTailX + 2.2, y: top)
        )
        path.addLine(to: CGPoint(x: right - radius, y: top))
        path.addArc(
            center: CGPoint(x: right - radius, y: top + radius),
            radius: radius,
            startAngle: .degrees(-90),
            endAngle: .degrees(0),
            clockwise: false
        )
        path.addLine(to: CGPoint(x: right, y: bottom - radius))
        path.addArc(
            center: CGPoint(x: right - radius, y: bottom - radius),
            radius: radius,
            startAngle: .degrees(0),
            endAngle: .degrees(90),
            clockwise: false
        )
        path.addLine(to: CGPoint(x: left + radius, y: bottom))
        path.addArc(
            center: CGPoint(x: left + radius, y: bottom - radius),
            radius: radius,
            startAngle: .degrees(90),
            endAngle: .degrees(180),
            clockwise: false
        )
        path.addLine(to: CGPoint(x: left, y: top + radius))
        path.addArc(
            center: CGPoint(x: left + radius, y: top + radius),
            radius: radius,
            startAngle: .degrees(180),
            endAngle: .degrees(270),
            clockwise: false
        )
        path.closeSubpath()
        return path
    }
}

@MainActor
private final class WHO5WordRevealCache {
    private(set) var cachedText = ""
    private(set) var baseAttributed = AttributedString()
    private(set) var tokenEndIndices: [AttributedString.Index] = []
    private var lastTokenIndex = -1
    private var lastRendered = AttributedString()

    func prepare(for text: String) {
        guard cachedText != text || tokenEndIndices.isEmpty else { return }
        let base = AttributedString(text)
        var boundaries: [AttributedString.Index] = []
        var index = text.startIndex
        var inWhitespace = false
        while index < text.endIndex {
            let next = text.index(after: index)
            let isSpace = text[index].isWhitespace
            if isSpace && !inWhitespace,
               let attributedIndex = AttributedString.Index(next, within: base) {
                boundaries.append(attributedIndex)
            }
            inWhitespace = isSpace
            index = next
        }
        if boundaries.last != base.endIndex {
            boundaries.append(base.endIndex)
        }
        cachedText = text
        baseAttributed = base
        tokenEndIndices = boundaries
        lastTokenIndex = -1
        lastRendered = base
    }

    func attributed(forTokenIndex tokenIndex: Int) -> AttributedString {
        guard !tokenEndIndices.isEmpty else { return baseAttributed }
        let clamped = min(max(0, tokenIndex), tokenEndIndices.count - 1)
        if clamped == lastTokenIndex {
            return lastRendered
        }
        let hiddenStart = tokenEndIndices[clamped]
        let rendered: AttributedString
        if hiddenStart < baseAttributed.endIndex {
            var copy = baseAttributed
            copy[hiddenStart..<copy.endIndex].foregroundColor = .clear
            rendered = copy
        } else {
            rendered = baseAttributed
        }
        lastTokenIndex = clamped
        lastRendered = rendered
        return rendered
    }
}

private struct WHO5ProgressiveSummaryText: View {
    let fullText: String
    let skipNonce: Int
    @Binding var isSpeaking: Bool

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @State private var revealStartDate: Date?
    @State private var cache: WHO5WordRevealCache
    @State private var didComplete = false

    init(fullText: String, skipNonce: Int, isSpeaking: Binding<Bool>) {
        self.fullText = fullText
        self.skipNonce = skipNonce
        self._isSpeaking = isSpeaking
        let built = WHO5WordRevealCache()
        built.prepare(for: fullText)
        _cache = State(initialValue: built)
    }

    private var targetDuration: TimeInterval {
        let count = max(1, cache.tokenEndIndices.count)
        return min(3.8, max(1.8, Double(count) * 0.068))
    }

    private var isCriticallyThrottled: Bool {
        SystemPerformanceMonitor.shared.thermalState == .critical
    }

    private var showFullImmediately: Bool {
        didComplete || reduceMotion || isCriticallyThrottled || cache.tokenEndIndices.count <= 1
    }

    private var revealInterval: TimeInterval {
        SystemPerformanceMonitor.shared.isConstrained ? (1.0 / 15.0) : (1.0 / 30.0)
    }

    var body: some View {
        Group {
            if showFullImmediately {
                Text(fullText)
            } else {
                TimelineView(.animation(minimumInterval: revealInterval, paused: scenePhase != .active)) { context in
                    Text(renderedText(at: context.date))
                }
            }
        }
        .accessibilityLabel(fullText)
        .task(id: fullText) {
            cache.prepare(for: fullText)
            if reduceMotion || isCriticallyThrottled || cache.tokenEndIndices.count <= 1 {
                finishReveal()
                return
            }
            didComplete = false
            isSpeaking = true
            revealStartDate = Date()
            let sleepMs = Int((targetDuration * 1000).rounded(.up)) + 40
            try? await Task.sleep(for: .milliseconds(sleepMs))
            guard !Task.isCancelled else { return }
            finishReveal()
        }
        .onChange(of: skipNonce) { _, _ in
            finishReveal()
        }
        .onChange(of: reduceMotion) { _, reduced in
            if reduced {
                finishReveal()
            }
        }
        .onChange(of: SystemPerformanceMonitor.shared.thermalState) { _, state in
            if state == .critical {
                finishReveal()
            }
        }
    }

    private func finishReveal() {
        didComplete = true
        if isSpeaking {
            isSpeaking = false
        }
    }

    private func renderedText(at date: Date) -> AttributedString {
        guard !didComplete, !cache.tokenEndIndices.isEmpty else {
            return cache.baseAttributed
        }
        guard let start = revealStartDate else {
            return cache.attributed(forTokenIndex: 0)
        }
        let elapsed = max(0, date.timeIntervalSince(start))
        let progress = min(1.0, elapsed / targetDuration)
        if progress >= 1.0 {
            return cache.baseAttributed
        }
        let count = cache.tokenEndIndices.count
        let tokenIndex = min(count - 1, max(0, Int((progress * Double(count)).rounded(.down))))
        return cache.attributed(forTokenIndex: tokenIndex)
    }
}
