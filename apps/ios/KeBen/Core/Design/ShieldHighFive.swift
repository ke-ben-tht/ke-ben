import SwiftUI

struct ShieldHighFive: View {
    var size: CGFloat = 200
    var isVisible: Bool = true

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @State private var start = Date()
    @State private var finished = false

    private static let duration = 2.4
    private static let contact = 23.0

    var body: some View {
        let impact = start.addingTimeInterval(Self.duration * Self.contact / 100)
        let burst = impact.addingTimeInterval(0.09)
        let ink = GraphicsContext.Shading.color(AppTheme.mark(scheme))
        let performanceMonitor = SystemPerformanceMonitor.shared
        let frameInterval: TimeInterval = performanceMonitor.isConstrained ? (1.0 / 30.0) : (1.0 / 60.0)
        TimelineView(.animation(minimumInterval: frameInterval, paused: !isVisible || reduceMotion || finished || scenePhase != .active)) { tick in
            let elapsed = tick.date.timeIntervalSince(start)
            let pose = HighFivePose(
                phase: reduceMotion ? 25 : elapsed / Self.duration * 100,
                ink: ink
            )
            Canvas { context, bounds in
                context.scaleBy(x: bounds.width / 640, y: bounds.height / 440)
                pose.drawShieldFigure(context, right: false)
                pose.drawShieldFigure(context, right: true)
                pose.drawRays(context, progress: reduceMotion ? 0.35 : tick.date.timeIntervalSince(impact) / 0.18)
            }
        }
        .frame(width: size, height: size * 440 / 640)
        .anchorPreference(key: HighFiveImpact.self, value: .bounds) { bounds in
            !isVisible || reduceMotion || finished ? nil : HighFiveImpact(bounds: bounds, date: burst)
        }
        .task {
            let remaining = burst.addingTimeInterval(HighFiveImpact.flight).timeIntervalSinceNow
            if remaining > 0 {
                try? await Task.sleep(for: .seconds(remaining))
            }
            if !Task.isCancelled { finished = true }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

private struct HighFiveImpact: PreferenceKey {
    static let flight = 1.8
    let bounds: Anchor<CGRect>
    let date: Date

    static var defaultValue: Self? { nil }

    static func reduce(value: inout Self?, nextValue: () -> Self?) {
        if let next = nextValue(), next.date > (value?.date ?? .distantPast) {
            value = next
        }
    }
}

extension View {
    func shieldConfetti() -> some View {
        overlayPreferenceValue(HighFiveImpact.self) { impact in
            if let impact {
                GeometryReader { proxy in
                    let rect = proxy[impact.bounds]
                    HighFiveConfetti(
                        point: CGPoint(x: rect.midX, y: rect.minY + rect.height * 125 / 440),
                        impact: impact.date
                    )
                    .id(impact.date)
                }
                .ignoresSafeArea()
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
        }
    }
}

private struct HighFiveConfetti: View {
    let point: CGPoint
    let impact: Date
    var isVisible: Bool = true
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @State private var origin: CGPoint?
    @State private var hasImpacted = false
    @State private var hasFinished = false

    private struct Paper {
        let target = Double.random(in: 0...1)
        let lift = Double.random(in: -0.1...1.02)
        let drop = Double.random(in: 0.32...1.02)
        let spin = Double.random(in: 4.7...14.1)
        let tilt = Double.random(in: 0...6.28)
    }

    private static let paper = (0..<72).map { _ in Paper() }
    private static let colorShadings: [GraphicsContext.Shading] = [
        .color(Color(red: 0.14, green: 0.55, blue: 1)),
        .color(Color(red: 1, green: 0.27, blue: 0.31)),
        .color(Color(red: 0.59, green: 0.35, blue: 1)),
        .color(Color(red: 1, green: 0.74, blue: 0.04))
    ]
    private static let shortPaperPath = Path(roundedRect: CGRect(x: -3.5, y: -4.0, width: 7, height: 8.0), cornerRadius: 1)
    private static let longPaperPath = Path(roundedRect: CGRect(x: -3.5, y: -6.5, width: 7, height: 13.0), cornerRadius: 1)

    var body: some View {
        let performanceMonitor = SystemPerformanceMonitor.shared
        let frameInterval: TimeInterval = performanceMonitor.isConstrained ? (1.0 / 30.0) : (1.0 / 60.0)
        Group {
            if isVisible && !reduceMotion && hasImpacted && !hasFinished {
                TimelineView(.animation(minimumInterval: frameInterval, paused: !isVisible || reduceMotion || scenePhase != .active)) { tick in
                    let flightProgress = tick.date.timeIntervalSince(impact) / HighFiveImpact.flight
                    if (0..<1).contains(flightProgress) {
                        Canvas { context, size in
                            let start = origin ?? point
                            let count = size.width <= 520 ? 48 : 72
                            let rise = min(1, flightProgress / 0.21)
                            let fall = max(0, (flightProgress - 0.21) / 0.79)
                            let fade = max(0, (flightProgress - 0.25) / 0.75)
                            let scale = min(1, 0.25 + flightProgress * 10)
                            let remainingProgress = 1 - flightProgress
                            let horizontalEase = 1 - remainingProgress * remainingProgress
                            context.opacity = min(1, flightProgress / 0.04) * (1 - fade * fade * (3 - 2 * fade))
                            for pieceIndex in 0..<count {
                                let piece = Self.paper[pieceIndex]
                                let target = ((Double(pieceIndex) + piece.target) / Double(count) * 1.08 - 0.04) * size.width
                                let pieceX = start.x + (target - start.x) * horizontalEase
                                let height = start.y * piece.lift
                                let pieceY = start.y - height * rise * (2 - rise)
                                    + (height + size.height * piece.drop) * fall * fall
                                let angle = piece.tilt + (pieceIndex.isMultiple(of: 2) ? 1 : -1) * piece.spin * flightProgress
                                var paper = context
                                paper.translateBy(x: pieceX, y: pieceY)
                                paper.rotate(by: .radians(angle))
                                paper.scaleBy(x: scale * max(0.1, abs(cos(angle * 1.5))), y: scale)
                                let path = pieceIndex.isMultiple(of: 3) ? Self.shortPaperPath : Self.longPaperPath
                                paper.fill(path, with: Self.colorShadings[pieceIndex % 4])
                            }
                        }
                    }
                }
            } else {
                Color.clear
            }
        }
        .task(id: impact) {
            hasFinished = false
            let delay = impact.timeIntervalSinceNow
            if delay > 0 {
                try? await Task.sleep(for: .seconds(delay))
            }
            guard !Task.isCancelled else { return }
            origin = point
            hasImpacted = true
            let flightRemaining = impact.addingTimeInterval(HighFiveImpact.flight).timeIntervalSinceNow
            if flightRemaining > 0 {
                try? await Task.sleep(for: .seconds(flightRemaining))
            }
            guard !Task.isCancelled else { return }
            hasFinished = true
        }
    }
}

private struct HighFivePose {
    let phase: Double
    let ink: GraphicsContext.Shading
    private static let stroke = StrokeStyle(lineWidth: 12, lineCap: .round, lineJoin: .round)
    private static let outlineStroke = StrokeStyle(lineWidth: 40, lineJoin: .round)
    private static let smileStroke = StrokeStyle(lineWidth: 36, lineCap: .round)
    private static let lidStroke = StrokeStyle(lineWidth: 40, lineCap: .round)
    private static let rayStroke = StrokeStyle(lineWidth: 10, lineCap: .round)
    private static let cardShading = GraphicsContext.Shading.color(AppTheme.cardBackground)

    private static let shieldShadowPath = Path(ellipseIn: CGRect(x: -72, y: 110, width: 144, height: 20))
    private static let shieldOutlinePath = ShieldOutlineShape().path(in: CGRect(x: 0, y: 0, width: 1024, height: 1024))
    private static let shieldSmilePath = ShieldSmileShape().path(in: CGRect(x: 51, y: 36, width: 921.6, height: 921.6))
    private static let shieldLegPath: Path = {
        var path = Path()
        path.move(to: .zero)
        path.addQuadCurve(to: CGPoint(x: 6, y: 53), control: CGPoint(x: 5, y: 23))
        path.addQuadCurve(to: CGPoint(x: 24, y: 54), control: CGPoint(x: 14, y: 52))
        return path
    }()
    private static let shieldBackArmPath: Path = {
        var path = Path()
        path.move(to: .zero)
        path.addCurve(to: CGPoint(x: -40, y: 62), control1: CGPoint(x: -34, y: 7), control2: CGPoint(x: -47, y: 30))
        return path
    }()
    private static let eyePupilPath = Path(roundedRect: CGRect(x: -36, y: -57, width: 72, height: 114), cornerRadius: 36)
    private static let eyeLidPath: Path = {
        var path = Path()
        path.move(to: CGPoint(x: -49, y: 19))
        path.addQuadCurve(to: CGPoint(x: 49, y: 19), control: CGPoint(x: 0, y: -57))
        return path
    }()
    private static let raysPath: Path = {
        var path = Path()
        path.move(to: CGPoint(x: 0, y: -40))
        path.addLine(to: CGPoint(x: 0, y: -71))
        path.move(to: CGPoint(x: -27, y: -32))
        path.addLine(to: CGPoint(x: -46, y: -54))
        path.move(to: CGPoint(x: 27, y: -32))
        path.addLine(to: CGPoint(x: 46, y: -54))
        return path
    }()

    private static let hopFrames: [(Double, Double)] = [(14, 0), (23, 1), (28, 1), (41, 0)]
    private static let shiftFrames: [(Double, Double)] = [(0, 0), (7, -15), (14, -15), (23, 14), (28, 14), (41, 0)]
    private static let squatFrames: [(Double, Double)] = [(7, 0), (14, 1), (23, 0), (41, 0), (45, 1), (51, -0.25), (58, 0)]
    private static let legBackFrames: [(Double, Double)] = [(14, 0), (26, 58), (41, 0)]
    private static let legFrontFrames: [(Double, Double)] = [(16, 0), (28, -18), (41, 0)]
    private static let bodyTiltFrames: [(Double, Double)] = [(0, 2), (14, -8), (23, 9), (28, 9), (45, -3), (52, 4), (58, 2)]
    private static let backArmSwingFrames: [(Double, Double)] = [(0, 0), (14, -12), (26, 56), (46, -8), (58, 0)]
    private static let frontArmLiftFrames: [(Double, Double)] = [(0, 0), (8, 0.55), (14, 0.85), (18, 1), (35, 1), (43, 0.76), (51, 0.21), (57, 0)]
    private static let frontArmReachFrames: [(Double, Double)] = [(18, 0), (23, 1), (28, 1), (35, 0)]
    private static let frontArmArcFrames: [(Double, Double)] = [(0, 0), (8, 1), (14, 0), (35, 0), (43, 0.55), (51, 0.7), (57, -0.15), (62, 0)]
    private static let eyeOpenFrames: [(Double, Double)] = [(17, 1), (20.5, 0.22), (21.5, 0.14), (62, 0.14), (63, 0.22), (67, 1.04), (70, 1)]
    private static let eyeClosedFrames: [(Double, Double)] = [(20.5, 0), (21.5, 1), (62, 1), (63, 0)]
    private static let eyeCurveFrames: [(Double, Double)] = [(20.5, 0), (24, 1), (59, 1), (63, 0)]

    private func value(_ frames: [(Double, Double)]) -> Double {
        var previous = frames[0]
        for next in frames.dropFirst() {
            if phase < next.0 {
                let segmentProgress = max(0, (phase - previous.0) / (next.0 - previous.0))
                return previous.1 + (next.1 - previous.1) * segmentProgress * segmentProgress * (3 - 2 * segmentProgress)
            }
            previous = next
        }
        return previous.1
    }

    func drawShieldFigure(_ context: GraphicsContext, right: Bool) {
        var body = context
        body.translateBy(x: right ? 480 : 160, y: 281)
        if right { body.scaleBy(x: -1, y: 1) }
        let hop = value(Self.hopFrames)
        var shadow = body
        shadow.opacity = 0.16 - 0.07 * hop
        shadow.scaleBy(x: 1 - 0.32 * hop, y: 1)
        shadow.fill(Self.shieldShadowPath, with: ink)

        let shift = value(Self.shiftFrames)
        let squat = value(Self.squatFrames)
        body.translateBy(x: shift, y: 114 - 56 * hop)
        body.scaleBy(x: 1 + 0.04 * squat, y: 1 - 0.11 * squat)
        body.translateBy(x: 0, y: -114)
        drawLeg(body, side: -1, angle: value(Self.legBackFrames))
        drawLeg(body, side: 1, angle: value(Self.legFrontFrames))
        drawArms(body)
        body.rotate(by: .degrees(value(Self.bodyTiltFrames)))
        body.scaleBy(x: 0.28, y: 0.28)
        body.translateBy(x: -512, y: -520)
        body.fill(Self.shieldOutlinePath, with: Self.cardShading)
        body.stroke(Self.shieldOutlinePath, with: ink, style: Self.outlineStroke)
        body.translateBy(x: 15, y: 0)
        drawEyes(body)
        body.stroke(Self.shieldSmilePath, with: ink, style: Self.smileStroke)
    }

    private func drawLeg(_ context: GraphicsContext, side: CGFloat, angle: Double) {
        var leg = context
        leg.translateBy(x: side * 20, y: 60)
        leg.rotate(by: .degrees(angle))
        leg.scaleBy(x: side, y: 1)
        leg.stroke(Self.shieldLegPath, with: ink, style: Self.stroke)
    }

    private func drawArms(_ context: GraphicsContext) {
        var back = context
        back.translateBy(x: -64, y: -9)
        back.rotate(by: .degrees(value(Self.backArmSwingFrames)))
        back.stroke(Self.shieldBackArmPath, with: ink, style: Self.stroke)

        var front = context
        front.translateBy(x: 64, y: -9)
        let lift = value(Self.frontArmLiftFrames)
        let reach = value(Self.frontArmReachFrames)
        let arc = value(Self.frontArmArcFrames)
        var arm = Path()
        arm.move(to: .zero)
        arm.addCurve(
            to: CGPoint(x: 40 + 14 * lift + 25 * arc + 23 * reach, y: 62 - 137 * lift - 16 * reach),
            control1: CGPoint(x: 34 + 4 * lift + 10 * reach, y: 7 - 3 * lift - 10 * reach),
            control2: CGPoint(x: 47 + 16 * lift + 6 * arc + 13 * reach, y: 30 - 54 * lift - 16 * reach)
        )
        front.stroke(arm, with: ink, style: Self.stroke)
    }

    private func drawEyes(_ context: GraphicsContext) {
        let open = value(Self.eyeOpenFrames)
        let closed = value(Self.eyeClosedFrames)
        let curve = value(Self.eyeCurveFrames)
        for eyeX in [416.0, 608.0] {
            var eye = context
            eye.translateBy(x: eyeX, y: 459)
            if closed < 1 {
                var pupil = eye
                pupil.opacity = 1 - closed
                pupil.scaleBy(x: 1, y: open)
                pupil.fill(Self.eyePupilPath, with: ink)
            }
            if closed > 0 {
                eye.opacity = closed
                eye.scaleBy(x: 0.6 + 0.4 * curve, y: 0.2 + 0.8 * curve)
                eye.stroke(Self.eyeLidPath, with: ink, style: Self.lidStroke)
            }
        }
    }

    func drawRays(_ context: GraphicsContext, progress: Double) {
        guard (0...1).contains(progress) else { return }
        var rays = context
        rays.translateBy(x: 320, y: 125)
        let scale = 0.75 + 0.55 * progress * (2 - progress)
        rays.scaleBy(x: scale, y: scale)
        rays.opacity = min(1, (1 - progress) / 0.65)
        rays.stroke(Self.raysPath, with: ink, style: Self.rayStroke)
    }
}
