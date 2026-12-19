import SwiftUI

struct RunningShield: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    let size: CGFloat
    var isVisible: Bool = true

    private static let windStroke = StrokeStyle(lineWidth: 24, lineCap: .round)
    private static let bodyStroke = StrokeStyle(lineWidth: 34, lineCap: .round, lineJoin: .round)
    private static let limbStroke = StrokeStyle(lineWidth: 36, lineCap: .round, lineJoin: .round)
    private static let footStroke = StrokeStyle(lineWidth: 50, lineCap: .round)
    private static let canvasFillShading = GraphicsContext.Shading.color(AppTheme.canvasBackground)

    private static let unitShadowPath = Path(ellipseIn: CGRect(x: -1, y: 0, width: 2, height: 48))

    private static let windPath: Path = {
        var path = Path()
        path.move(to: CGPoint(x: 145, y: 224))
        path.addLine(to: CGPoint(x: 234, y: 224))
        path.move(to: CGPoint(x: 80, y: 286))
        path.addLine(to: CGPoint(x: 193, y: 286))
        return path
    }()

    private static let shellRect = CGRect(x: -400, y: -406, width: 800, height: 800)
    private static let shellOutlinePath = ShieldOutlineShape().path(in: shellRect)
    private static let shellFacePath: Path = {
        var path = shellOutlinePath
        path.addPath(ShieldEyesShape().path(in: shellRect.offsetBy(dx: 28, dy: -10)))
        path.addPath(ShieldSmileShape().path(in: shellRect.offsetBy(dx: 16, dy: -10)))
        return path
    }()

    private static let footPath: Path = {
        var path = Path()
        path.move(to: .zero)
        path.addQuadCurve(to: CGPoint(x: 58, y: 4), control: CGPoint(x: 22, y: -4))
        return path
    }()

    private static let farArmPath: Path = {
        var path = Path()
        path.move(to: .zero)
        path.addQuadCurve(to: CGPoint(x: 98, y: 103), control: CGPoint(x: 42, y: 86))
        path.addQuadCurve(to: CGPoint(x: 166, y: -11), control: CGPoint(x: 156, y: 70))
        return path
    }()

    private static let nearArmPath: Path = {
        var path = Path()
        path.move(to: CGPoint(x: 68, y: 0))
        path.addQuadCurve(to: CGPoint(x: -115, y: 103), control: CGPoint(x: -84, y: 32))
        path.addQuadCurve(to: CGPoint(x: -18, y: 169), control: CGPoint(x: -94, y: 155))
        return path
    }()

    private static let farHandPath = Path(ellipseIn: CGRect(x: 166 - 28, y: -11 - 28, width: 56, height: 56))
    private static let nearHandPath = Path(ellipseIn: CGRect(x: -18 - 28, y: 169 - 28, width: 56, height: 56))

    private static let hipAngles: [Double] = [-53, -26, -16, 12, 34, 17, 0, -48]
    private static let kneeAngles: [Double] = [25, 11, 37, 15, 52, 91, 108, 112]
    private static let ankleAngles: [Double] = [14, 12, -22, -3, -14, -30, -36, -20]

    var body: some View {
        let strokeColor = AppTheme.mark(scheme)
        let ink = GraphicsContext.Shading.color(strokeColor)
        let distantInk = GraphicsContext.Shading.color(strokeColor.opacity(0.64))

        let performanceMonitor = SystemPerformanceMonitor.shared
        let frameInterval: TimeInterval = performanceMonitor.isConstrained ? (1.0 / 24.0) : (1.0 / 30.0)

        TimelineView(.animation(minimumInterval: frameInterval, paused: !isVisible || reduceMotion || scenePhase != .active)) { frame in
            let phase = reduceMotion ? 0 : frame.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 0.64) / 0.64
            let bounce = (1 + cos(4 * .pi * phase)) / 2
            let swing = cos(2 * .pi * phase)

            Canvas { context, bounds in
                context.scaleBy(x: bounds.width / 1024, y: bounds.height / 1024)
                let radius = 200 - 56 * bounce
                var shadow = context
                shadow.opacity = 0.19 - 0.09 * bounce
                shadow.translateBy(x: 512, y: 901)
                shadow.scaleBy(x: radius, y: 1)
                shadow.fill(Self.unitShadowPath, with: ink)

                var wind = context
                wind.opacity = 0.32
                wind.translateBy(x: -42 * bounce, y: 0)
                wind.stroke(Self.windPath, with: ink, style: Self.windStroke)

                context.translateBy(x: 0, y: -48 * bounce)
                Self.drawDistantLimbs(
                    context,
                    distantInk,
                    legPhase: phase + 0.5,
                    armAngleDegrees: 17 - 35 * swing
                )
                Self.leg(context, ink, phase: phase, far: false)
                Self.arm(context, ink, angle: 1 + 23 * swing, far: false)

                var shell = context
                shell.translateBy(x: 512, y: 520)
                shell.rotate(by: .degrees(9 - 3 * bounce))
                shell.translateBy(x: 28, y: -134)
                shell.fill(Self.shellOutlinePath, with: Self.canvasFillShading)
                shell.stroke(Self.shellFacePath, with: ink, style: Self.bodyStroke)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    private static func drawDistantLimbs(
        _ context: GraphicsContext,
        _ distantInk: GraphicsContext.Shading,
        legPhase: Double,
        armAngleDegrees: Double
    ) {
        let frame = legPhase * 8
        let index = Int(frame) % 8
        let nextIndex = (index + 1) % 8
        let fraction = frame - floor(frame)
        func angleRadians(_ values: [Double]) -> CGFloat {
            CGFloat((values[index] + (values[nextIndex] - values[index]) * fraction) * .pi / 180.0)
        }

        let hipRadians = angleRadians(hipAngles)
        let kneeRadians = angleRadians(kneeAngles)
        let ankleRadians = angleRadians(ankleAngles)
        let ankleLocal = CGPoint(x: -168 * sin(kneeRadians), y: 168 + 168 * cos(kneeRadians))

        let legTransform = CGAffineTransform(translationX: 534, y: 575).rotated(by: hipRadians)
        var combinedLimbs = Path()
        combinedLimbs.move(to: CGPoint.zero.applying(legTransform))
        combinedLimbs.addLine(to: CGPoint(x: 0, y: 168).applying(legTransform))
        combinedLimbs.addLine(to: ankleLocal.applying(legTransform))

        let armTransform = CGAffineTransform(translationX: 724, y: 410)
            .rotated(by: CGFloat(armAngleDegrees * .pi / 180.0))
        combinedLimbs.addPath(farArmPath, transform: armTransform)

        context.stroke(combinedLimbs, with: distantInk, style: limbStroke)

        let footTransform = legTransform
            .translatedBy(x: ankleLocal.x, y: ankleLocal.y)
            .rotated(by: kneeRadians + ankleRadians)
        context.stroke(footPath.applying(footTransform), with: distantInk, style: footStroke)
        context.fill(farHandPath.applying(armTransform), with: distantInk)
    }

    private static func leg(_ context: GraphicsContext, _ ink: GraphicsContext.Shading, phase: Double, far: Bool) {
        let frame = phase * 8
        let index = Int(frame) % 8
        let nextIndex = (index + 1) % 8
        let fraction = frame - floor(frame)
        func angle(_ values: [Double]) -> Angle {
            .degrees(values[index] + (values[nextIndex] - values[index]) * fraction)
        }

        var limb = context
        limb.translateBy(x: far ? 534 : 481, y: 575)
        limb.rotate(by: angle(hipAngles))
        var path = Path()
        path.move(to: .zero)
        path.addLine(to: CGPoint(x: 0, y: 168))
        let knee = angle(kneeAngles).radians
        let ankle = CGPoint(x: -168 * sin(knee), y: 168 + 168 * cos(knee))
        path.addLine(to: ankle)
        limb.stroke(path, with: ink, style: limbStroke)
        limb.translateBy(x: ankle.x, y: ankle.y)
        limb.rotate(by: .radians(knee) + angle(ankleAngles))
        limb.stroke(footPath, with: ink, style: footStroke)
    }

    private static func arm(_ context: GraphicsContext, _ ink: GraphicsContext.Shading, angle: Double, far: Bool) {
        var arm = context
        arm.translateBy(x: far ? 724 : 301, y: far ? 410 : 393)
        arm.rotate(by: .degrees(angle))
        arm.stroke(far ? farArmPath : nearArmPath, with: ink, style: limbStroke)
        arm.fill(far ? farHandPath : nearHandPath, with: ink)
    }
}
