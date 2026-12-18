import SwiftUI

struct ShieldPose: View {
    enum Pose: String, Sendable {
        case hug = "Hug"
        case rest = "Rest"
        case wave = "Wave"
        case privacy = "Privacy"
        case umbrella = "Umbrella"
        case listen = "Listen"

        var baseAssetName: String {
            switch self {
            case .hug: "ShieldHug"
            case .rest: "ShieldRest"
            case .wave: "ShieldWave"
            case .privacy: "ShieldPrivacy"
            case .umbrella: "ShieldUmbrella"
            case .listen: "ShieldListen"
            }
        }

        var detailAssetName: String {
            switch self {
            case .hug: "ShieldHugDetail"
            case .rest: "ShieldRestDetail"
            case .wave: "ShieldWaveDetail"
            case .privacy: "ShieldPrivacyDetail"
            case .umbrella: "ShieldUmbrellaDetail"
            case .listen: "ShieldListenDetail"
            }
        }

        var duration: Double {
            switch self {
            case .hug: 1.2
            case .rest: 3.2
            case .wave: 1.56
            case .privacy: 0.36
            case .umbrella: 2.46
            case .listen: 1.6
            }
        }
    }

    let pose: Pose
    let size: CGFloat
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @State private var started = false

    init(_ pose: Pose, size: CGFloat = 84) {
        self.pose = pose
        self.size = size
    }

    private var detailColor: Color {
        switch pose {
        case .hug: AppTheme.laneRed
        case .umbrella: AppTheme.accent
        default: AppTheme.mark(scheme)
        }
    }

    private var isStatic: Bool {
        reduceMotion || scenePhase != .active
    }

    var body: some View {
        let markColor = AppTheme.mark(scheme)
        let currentPose = pose
        let currentSize = size
        let detailAssetName = pose.detailAssetName
        let activeDetailColor = detailColor
        let baseImage = Image(pose.baseAssetName)
            .resizable()
            .foregroundStyle(markColor)
        let detailImage = Image(detailAssetName)
            .resizable()
            .foregroundStyle(activeDetailColor)

        Group {
            if isStatic {
                ZStack {
                    baseImage
                    detailImage
                    if currentPose == .hug {
                        Image("ShieldHugArms")
                            .resizable()
                            .foregroundStyle(markColor)
                    }
                }
            } else if currentPose == .listen {
                baseImage
                    .keyframeAnimator(initialValue: 1.0, trigger: started) { baseContent, progress in
                        let cycle = progress * 2 * Double.pi
                        let blink = min(1, max(0, (0.07 - abs(progress - 0.46)) / 0.06))
                        ZStack {
                            baseContent
                            Image(detailAssetName)
                                .resizable()
                                .foregroundStyle(activeDetailColor)
                                .scaleEffect(x: 1, y: 1 - 0.82 * blink, anchor: UnitPoint(x: 0.5, y: 0.46))
                        }
                        .rotationEffect(.degrees(-3.5 * (1 - cos(cycle))))
                    } keyframes: { _ in
                        MoveKeyframe(0)
                        LinearKeyframe(1, duration: currentPose.duration)
                    }
                    .onAppear { started = true }
            } else {
                ZStack {
                    baseImage
                    detailImage
                        .keyframeAnimator(initialValue: 1.0, trigger: started) { content, progress in
                            let cycle = progress * 2 * Double.pi
                            switch currentPose {
                            case .hug:
                                let pulse = (1 - cos(cycle * 2)) / 2
                                content.scaleEffect(1 + 0.06 * pulse, anchor: UnitPoint(x: 0.5, y: 0.71))
                            case .rest:
                                let shear = -0.19 * sin(cycle * 2)
                                content.transformEffect(
                                    CGAffineTransform(a: 1, b: 0, c: shear, d: 1, tx: -currentSize * 0.6 * shear, ty: 0)
                                )
                            case .wave:
                                content.rotationEffect(
                                    .degrees(10 * sin(cycle * 3)),
                                    anchor: UnitPoint(x: 99 / 120, y: 53 / 120)
                                )
                            case .privacy:
                                let remaining = 1 - progress
                                content.scaleEffect(
                                    x: 1,
                                    y: 1 - 0.16 * remaining * remaining * remaining,
                                    anchor: UnitPoint(x: 0.5, y: 0.625)
                                )
                            case .umbrella:
                                let rain = (progress * 3).truncatingRemainder(dividingBy: 1)
                                content
                                    .opacity(progress == 1 ? 1 : min(1, 2 * sin(rain * .pi)))
                                    .offset(y: progress == 1 ? 0 : currentSize * 0.24 * (rain - 0.5))
                            case .listen:
                                content
                            }
                        } keyframes: { _ in
                            MoveKeyframe(0)
                            LinearKeyframe(1, duration: currentPose.duration)
                        }
                        .onAppear { started = true }
                    if currentPose == .hug {
                        Image("ShieldHugArms")
                            .resizable()
                            .foregroundStyle(markColor)
                    }
                }
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
        .allowsHitTesting(false)
    }
}

enum ShieldReaction: Equatable, Sendable {
    case nod
    case breathe
    case mood(Int?)

    var pose: ShieldFacePose {
        switch self {
        case .nod:
            return .neutral
        case .breathe, .mood(nil):
            return ShieldFacePose(smileScaleX: 0.88, smileCurve: 0.28)
        case .mood(let level?):
            return ShieldFacePose(
                smileScaleX: 0.8 + CGFloat(level) * 0.05,
                smileCurve: CGFloat(level - 3) / 2,
                bodyTiltDegrees: level <= 2 ? -5 : 0
            )
        }
    }
}

struct ReactionShield: View {
    let reaction: ShieldReaction
    var size: CGFloat = 80

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @State private var started = false

    var body: some View {
        let color = AppTheme.mark(scheme)
        let target = reaction.pose
        Group {
            if reduceMotion || scenePhase != .active {
                KeBenVectorMark(strokeColor: color, externalPose: target, strokeScale: 0.039)
            } else {
                switch reaction {
                case .nod:
                    Color.clear
                        .keyframeAnimator(initialValue: 1.0, trigger: started) { _, progress in
                            let sinWave = sin(progress * 2 * .pi)
                            let dip = sinWave * sinWave * (1 - 0.3 * progress)
                            let closed = min(1, progress * 12, (1 - progress) * 7)
                            let pose = ShieldFacePose(
                                eyeScaleY: 1 - 0.88 * closed,
                                bodyTiltDegrees: 3 * dip,
                                bodyOffset: CGSize(width: 0, height: 0.022 * dip)
                            )
                            KeBenVectorMark(strokeColor: color, externalPose: pose, strokeScale: 0.039)
                        } keyframes: { _ in
                            MoveKeyframe(0)
                            LinearKeyframe(1, duration: 1.06)
                        }
                        .onAppear { started = true }
                case .breathe:
                    KeBenVectorMark(strokeColor: color, externalPose: target, strokeScale: 0.039)
                        .keyframeAnimator(initialValue: 0.0, repeating: true) { content, phase in
                            content.scaleEffect(1.02 - 0.02 * cos(phase * 2 * .pi))
                        } keyframes: { _ in
                            MoveKeyframe(0)
                            LinearKeyframe(1, duration: 4)
                        }
                case .mood(let level):
                    let resting = ShieldReaction.mood(nil).pose
                    Color.clear
                        .keyframeAnimator(initialValue: resting, trigger: level) { _, pose in
                            KeBenVectorMark(strokeColor: color, externalPose: pose, strokeScale: 0.039)
                        } keyframes: { _ in
                            KeyframeTrack(\.smileCurve) {
                                CubicKeyframe(target.smileCurve, duration: 0.36, endVelocity: 0)
                                LinearKeyframe(target.smileCurve, duration: 0.8)
                                CubicKeyframe(resting.smileCurve, duration: 0.36, endVelocity: 0)
                            }
                            KeyframeTrack(\.smileScaleX) {
                                CubicKeyframe(target.smileScaleX, duration: 0.36, endVelocity: 0)
                                LinearKeyframe(target.smileScaleX, duration: 0.8)
                                CubicKeyframe(resting.smileScaleX, duration: 0.36, endVelocity: 0)
                            }
                            KeyframeTrack(\.bodyTiltDegrees) {
                                CubicKeyframe(target.bodyTiltDegrees, duration: 0.36, endVelocity: 0)
                                LinearKeyframe(target.bodyTiltDegrees, duration: 0.8)
                                CubicKeyframe(0, duration: 0.36, endVelocity: 0)
                            }
                            KeyframeTrack(\.bodyOffset.height) {
                                CubicKeyframe(0, duration: 0.36, endVelocity: 0)
                                CubicKeyframe(level == 5 ? -8.0 / 1024 : 0, duration: 0.22, endVelocity: 0)
                                CubicKeyframe(0, duration: 0.34, endVelocity: 0)
                            }
                        }
                }
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
        .allowsHitTesting(false)
    }
}
