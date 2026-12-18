import QuartzCore
import SwiftUI
import UIKit

private struct ShieldHaloNode {
    let ringFactor: Double
    let angleRadians: Double
    let radiusPt: Double
    let delay: Double
    let phase: Double
}

private let shieldHaloNodes: [ShieldHaloNode] = [
    ShieldHaloNode(ringFactor: 1.62, angleRadians: 208.0 * .pi / 180.0, radiusPt: 3.1, delay: 0.14, phase: 0.4),
    ShieldHaloNode(ringFactor: 1.28, angleRadians: 236.0 * .pi / 180.0, radiusPt: 3.7, delay: 0.08, phase: 1.9),
    ShieldHaloNode(ringFactor: 1.28, angleRadians: 304.0 * .pi / 180.0, radiusPt: 3.7, delay: 0.08, phase: 3.6),
    ShieldHaloNode(ringFactor: 1.62, angleRadians: 332.0 * .pi / 180.0, radiusPt: 3.1, delay: 0.14, phase: 5.1)
]

private let haloRevealStart = 0.82

private func smoothStep(_ edge0: Double, _ edge1: Double, _ value: Double) -> Double {
    guard edge1 > edge0 else {
        return value >= edge1 ? 1.0 : 0.0
    }
    let ratio = min(max((value - edge0) / (edge1 - edge0), 0.0), 1.0)
    return ratio * ratio * (3.0 - 2.0 * ratio)
}

private func orbBaseY(height: CGFloat, progress: Double) -> CGFloat {
    height * (1.03 - 0.72 * progress)
}

private func orbRadiusFor(span: CGFloat, progress: Double) -> CGFloat {
    span * (0.58 - 0.455 * smoothStep(0.20, 0.98, progress))
}

private func orbTopY(height: CGFloat, span: CGFloat, progress: Double) -> CGFloat {
    orbBaseY(height: height, progress: progress) - max(22, orbRadiusFor(span: span, progress: progress))
}

private func liftProgress(at edgeY: CGFloat, height: CGFloat, span: CGFloat) -> Double {
    if edgeY >= orbTopY(height: height, span: span, progress: 0) { return 0 }
    if edgeY <= orbTopY(height: height, span: span, progress: 1) { return 1 }

    var lower = 0.0
    var upper = 1.0
    for _ in 0..<12 {
        let middle = (lower + upper) * 0.5
        if orbTopY(height: height, span: span, progress: middle) > edgeY {
            lower = middle
        } else {
            upper = middle
        }
    }
    return (lower + upper) * 0.5
}

private func rubberBand(_ delta: CGFloat, limit: CGFloat) -> CGFloat {
    guard limit > 0 else {
        return 0
    }
    let absDelta = abs(delta)
    let clamped = (absDelta * limit) / (absDelta + limit * 1.15)
    return delta < 0 ? -clamped : clamped
}

@MainActor
private final class DisplayLinkProxy: NSObject {
    var onTick: ((CADisplayLink, TimeInterval, TimeInterval) -> Void)?

    @objc func handleFrame(_ link: CADisplayLink) {
        let ts = link.targetTimestamp > 0 ? link.targetTimestamp : link.timestamp
        let nominal = link.targetTimestamp > link.timestamp
            ? (link.targetTimestamp - link.timestamp)
            : (1.0 / 120.0)
        onTick?(link, ts, min(max(nominal, 1.0 / 240.0), 1.0 / 30.0))
    }
}

private struct OrbFrame: Equatable {
    var progress = 0.0
    var bloom = 0.0
    var charge = 0.62
    var offset: CGPoint = .zero
    var driftTime = 0.0
    var domeApexOffset: CGFloat = 0
    var domeRippleOffset: CGFloat = 0
    var domeWaveCenterNorm = 0.0

    var showsActions: Bool { progress >= 0.90 }

    func parabolicDomeInput(enabled: Bool) -> ParabolicDomeInput {
        ParabolicDomeInput(
            enabled: enabled,
            progress: Float(progress),
            charge: Float(charge),
            offsetX: Float(offset.x),
            offsetY: Float(offset.y),
            apexBounce: Float(domeApexOffset),
            rippleOffset: Float(domeRippleOffset),
            waveCenterNorm: Float(domeWaveCenterNorm)
        )
    }
}

@MainActor
@Observable
private final class OrbEngine {
    private(set) var progress = 0.0
    private(set) var showsActions = false
    private(set) var bloom = 0.0
    private(set) var charge = 0.62
    private(set) var offset: CGPoint = .zero
    private(set) var driftTime = 0.0
    private(set) var orbTapCount = 0
    private(set) var domeApexOffset: CGFloat = 0
    private(set) var domeRippleOffset: CGFloat = 0
    private(set) var domeWaveCenterNorm = 0.0
    @ObservationIgnored private var currentFrame = OrbFrame()
    @ObservationIgnored private var domeOscillator = ParabolicDampedOscillator()
    @ObservationIgnored var onFrameCommitted: ((OrbFrame) -> Void)?
    @ObservationIgnored private var isSettled = true
    @ObservationIgnored private var isActive = false

    var snapshotFrame: OrbFrame { currentFrame }

    @ObservationIgnored private var targetProgress: Double = 0
    @ObservationIgnored private var pointerTargetProgress: Double = 0
    @ObservationIgnored private var pointerTargetOffset: CGPoint = .zero
    @ObservationIgnored private var progressVel: Double = 0
    @ObservationIgnored private var orbVel: CGPoint = .zero
    @ObservationIgnored private var idleDriftLeft: Double = 0
    @ObservationIgnored private var isDragging = false
    @ObservationIgnored private var dragMode: DragMode = .lift
    @ObservationIgnored private var dragOrigin: Double = 0
    @ObservationIgnored private var dragStartProgress: Double = 0
    @ObservationIgnored private var dragStartOffset: CGPoint = .zero
    @ObservationIgnored private var lastDragTime: TimeInterval = 0
    @ObservationIgnored private var lastTick: TimeInterval = 0
    @ObservationIgnored private var reduceMotion = false
    @ObservationIgnored private var isGentleDriftRate = false
    @ObservationIgnored nonisolated(unsafe) private var displayLink: CADisplayLink?
    @ObservationIgnored private var proxy: DisplayLinkProxy?

    private static let activeFrameRateRange = CAFrameRateRange(minimum: 80, maximum: 120, preferred: 120)
    private static let gentleDriftFrameRateRange = CAFrameRateRange(minimum: 30, maximum: 60, preferred: 60)

    private struct AdvanceMotionState {
        var springOrBloomMoving = false
        var driftMoving = false

        var isMoving: Bool { springOrBloomMoving || driftMoving }
        var isOnlyGentleDrift: Bool { !springOrBloomMoving && driftMoving }
    }

    private struct UncheckedDisplayLink: @unchecked Sendable {
        let link: CADisplayLink
    }

    deinit {
        guard let link = displayLink else { return }
        if Thread.isMainThread {
            link.invalidate()
        } else {
            let boxed = UncheckedDisplayLink(link: link)
            DispatchQueue.main.async {
                boxed.link.invalidate()
            }
        }
    }

    private enum DragMode {
        case lift
        case orb
    }

    private func updatePreferredFrameRate(gentleDrift: Bool) {
        guard isGentleDriftRate != gentleDrift else { return }
        isGentleDriftRate = gentleDrift
        displayLink?.preferredFrameRateRange = gentleDrift
            ? Self.gentleDriftFrameRateRange
            : Self.activeFrameRateRange
    }

    private func startDisplayLinkIfNeeded() {
        guard displayLink == nil, isActive, !reduceMotion else {
            return
        }
        let target = DisplayLinkProxy()
        target.onTick = { [weak self] link, now, nominalDt in
            guard let self else {
                link.invalidate()
                return
            }
            self.step(now: now, nominalDt: nominalDt)
        }
        let link = CADisplayLink(target: target, selector: #selector(DisplayLinkProxy.handleFrame(_:)))
        isGentleDriftRate = false
        link.preferredFrameRateRange = Self.activeFrameRateRange
        link.add(to: .main, forMode: .common)
        displayLink = link
        proxy = target
    }

    private func stopDisplayLink() {
        displayLink?.invalidate()
        displayLink = nil
        proxy?.onTick = nil
        proxy = nil
        isGentleDriftRate = false
        lastTick = 0
    }

    func setActive(_ active: Bool) {
        isActive = active
        if active {
            if !isSettled {
                wake()
            }
        } else {
            cancelDrag()
            stopDisplayLink()
        }
    }

    func setReduceMotion(_ flag: Bool) {
        reduceMotion = flag
        if flag {
            isDragging = false
            domeOscillator.reset()
            settle(to: targetProgress)
            stopDisplayLink()
        }
    }

    func triggerDomeEntranceWave() {
        if reduceMotion {
            domeOscillator.reset()
            var settled = currentFrame
            syncOscillator(into: &settled)
            commitFrame(settled)
            return
        }
        domeOscillator.triggerEntranceWave()
        var next = currentFrame
        syncOscillator(into: &next)
        commitFrame(next)
        wake()
    }

    func triggerDomeLiftWave() {
        guard !reduceMotion else { return }
        domeOscillator.impulse(
            apexVelocityDeltaPt: -78.0,
            rippleVelocityDeltaPt: 76.0,
            centerNorm: 0.0
        )
        var next = currentFrame
        syncOscillator(into: &next)
        commitFrame(next)
        wake()
    }

    private func syncOscillator(into frame: inout OrbFrame) {
        frame.domeApexOffset = CGFloat(domeOscillator.apexOffsetPt)
        frame.domeRippleOffset = CGFloat(domeOscillator.rippleOffsetPt)
        frame.domeWaveCenterNorm = domeOscillator.waveCenterNorm
    }

    private func commitFrame(_ next: OrbFrame) {
        guard next != currentFrame else { return }
        currentFrame = next
        if progress != next.progress {
            progress = next.progress
        }
        let nextShows = next.showsActions
        if showsActions != nextShows {
            showsActions = nextShows
        }
        if bloom != next.bloom {
            bloom = next.bloom
        }
        if charge != next.charge {
            charge = next.charge
        }
        if offset != next.offset {
            offset = next.offset
        }
        if driftTime != next.driftTime {
            driftTime = next.driftTime
        }
        if domeApexOffset != next.domeApexOffset {
            domeApexOffset = next.domeApexOffset
        }
        if domeRippleOffset != next.domeRippleOffset {
            domeRippleOffset = next.domeRippleOffset
        }
        if domeWaveCenterNorm != next.domeWaveCenterNorm {
            domeWaveCenterNorm = next.domeWaveCenterNorm
        }
        onFrameCommitted?(next)
    }

    func dragChanged(startLocation: CGPoint, translation: CGSize, in size: CGSize) {
        guard isActive else {
            return
        }
        let currentPointerX = startLocation.x + translation.width
        let touchCenterNorm = min(
            max(Double((currentPointerX - size.width * 0.5) / max(size.width * 0.48, 1.0)), -ParabolicDampedOscillator.waveCenterMaxNorm),
            ParabolicDampedOscillator.waveCenterMaxNorm
        )
        if !isDragging {
            isDragging = true
            dragOrigin = targetProgress
            let span = min(size.width, size.height * 0.56)
            let progress = currentFrame.progress
            let offset = currentFrame.offset
            let orbCenter = CGPoint(
                x: size.width * 0.5 + offset.x,
                y: orbBaseY(height: size.height, progress: progress) + offset.y
            )
            let orbRadius = orbRadiusFor(span: span, progress: progress)
            let distToOrb = hypot(startLocation.x - orbCenter.x, startLocation.y - orbCenter.y)
            dragMode = (progress >= 0.90 && distToOrb <= max(orbRadius + 44, 88)) ? .orb : .lift
            if !reduceMotion && progress < 0.72 {
                domeOscillator.triggerTouchWave(centerNorm: touchCenterNorm)
            }
            dragStartProgress = progress
            dragStartOffset = offset
            pointerTargetProgress = progress
            pointerTargetOffset = offset
            progressVel = 0
            orbVel = .zero
            lastDragTime = CACurrentMediaTime()
        }

        let now = CACurrentMediaTime()
        let rawDt = now - lastDragTime
        let dt = max(0.001, min(0.025, rawDt))
        lastDragTime = now

        if dragMode == .lift {
            let span = min(size.width, size.height * 0.56)
            let targetY = orbTopY(height: size.height, span: span, progress: dragStartProgress) + translation.height
            let progress = liftProgress(at: targetY, height: size.height, span: span)
            if rawDt >= 0.004 {
                let rawVel = min(max((progress - pointerTargetProgress) / dt, -5.0), 5.0)
                let velBlend = 1.0 - exp(-dt / 0.032)
                progressVel += (rawVel - progressVel) * velBlend
            }
            pointerTargetProgress = progress

            if progress == 0 || progress == 1 {
                let overshoot = targetY - orbTopY(height: size.height, span: span, progress: progress)
                pointerTargetOffset = CGPoint(x: 0, y: rubberBand(overshoot, limit: progress == 1 ? 30 : 22))
            } else {
                pointerTargetOffset = .zero
            }
        } else {
            let rawX = dragStartOffset.x + translation.width
            let rawY = dragStartOffset.y + translation.height
            let nextX = rubberBand(rawX, limit: 76)
            let nextY = rubberBand(rawY, limit: 76)
            if rawDt >= 0.004 {
                let speedX = min(max((nextX - pointerTargetOffset.x) / dt, -900), 900)
                let speedY = min(max((nextY - pointerTargetOffset.y) / dt, -900), 900)
                let velBlend = 1.0 - exp(-dt / 0.032)
                orbVel.x += (speedX - orbVel.x) * velBlend
                orbVel.y += (speedY - orbVel.y) * velBlend
            }
            pointerTargetOffset = CGPoint(x: nextX, y: nextY)
        }

        if currentFrame.bloom > 0.004 {
            idleDriftLeft = max(idleDriftLeft, 0.4)
        }
        guard !reduceMotion else { return }
        if dragMode == .lift && pointerTargetProgress < 0.72 {
            domeOscillator.nudgeDragWave(progressVelocity: progressVel, centerNorm: touchCenterNorm)
        }
        wake()
    }

    func dragEnded(translation: CGSize, predicted: CGSize, velocity: CGSize, in size: CGSize) {
        guard isDragging else {
            return
        }
        let mode = dragMode
        isDragging = false
        let moved = hypot(translation.width, translation.height) > 8

        if !moved {
            if !currentFrame.showsActions {
                if !reduceMotion {
                    domeOscillator.impulse(
                        apexVelocityDeltaPt: -78.0,
                        rippleVelocityDeltaPt: 76.0,
                        centerNorm: domeOscillator.waveCenterNorm
                    )
                }
                settle(to: 1.0)
            } else if mode == .orb {
                orbTapCount += 1
                if !reduceMotion {
                    orbVel.y = -210
                    idleDriftLeft = max(idleDriftLeft, 0.65)
                    wake()
                }
            } else {
                wake()
            }
            return
        }

        let now = CACurrentMediaTime()
        let decay = exp(-max(0, now - lastDragTime) / 0.045)

        if mode == .lift {
            let span = min(size.width, size.height * 0.56)
            let travel = max(120, orbTopY(height: size.height, span: span, progress: 0) - orbTopY(height: size.height, span: span, progress: 1))
            let nativeProgressVel = min(max(Double(-velocity.height / travel), -5.0), 5.0)
            progressVel = abs(nativeProgressVel) > abs(progressVel * decay)
                ? nativeProgressVel
                : progressVel * decay
            let pullPred = -predicted.height
            let goHub: Bool
            if dragStartProgress >= 0.90 {
                goHub = pointerTargetProgress >= 0.68 && predicted.height < 220
            } else {
                goHub = pointerTargetProgress >= 0.36 || pullPred > 160
            }
            pointerTargetOffset = .zero
            if !reduceMotion {
                if goHub {
                    domeOscillator.impulse(
                        apexVelocityDeltaPt: -62.0,
                        rippleVelocityDeltaPt: 60.0,
                        centerNorm: domeOscillator.waveCenterNorm
                    )
                } else if pointerTargetProgress <= 0.02 {
                    if translation.height > 0 {
                        let reboundSpeed = min(max(80.0 + Double(translation.height) * 0.65, 80.0), 175.0)
                        domeOscillator.impulse(
                            apexVelocityDeltaPt: -reboundSpeed,
                            rippleVelocityDeltaPt: 96.0,
                            centerNorm: domeOscillator.waveCenterNorm
                        )
                    } else {
                        domeOscillator.impulse(
                            apexVelocityDeltaPt: 58.0,
                            rippleVelocityDeltaPt: -72.0,
                            centerNorm: domeOscillator.waveCenterNorm
                        )
                    }
                }
            }
            settle(to: goHub ? 1.0 : 0.0)
        } else {
            let dampFactor: CGFloat = 0.42
            let nativeVelX = min(max(velocity.width * dampFactor, -900), 900)
            let nativeVelY = min(max(velocity.height * dampFactor, -900), 900)
            orbVel.x = abs(nativeVelX) > abs(orbVel.x * decay) ? nativeVelX : orbVel.x * decay
            orbVel.y = abs(nativeVelY) > abs(orbVel.y * decay) ? nativeVelY : orbVel.y * decay
            if translation.height > 150 && predicted.height > 260 {
                pointerTargetOffset = .zero
                settle(to: 0.0)
            } else {
                pointerTargetOffset = .zero
                wake()
            }
        }
    }

    func cancelDrag() {
        guard isDragging else {
            return
        }
        isDragging = false
        settle(to: dragOrigin)
    }

    func settle(to target: Double) {
        targetProgress = target
        pointerTargetProgress = target
        pointerTargetOffset = .zero
        if reduceMotion {
            var next = currentFrame
            next.progress = target
            next.offset = .zero
            next.bloom = target >= 0.9 ? 1.0 : 0.0
            next.charge = targetCharge(at: target)
            domeOscillator.reset()
            syncOscillator(into: &next)
            progressVel = 0
            orbVel = .zero
            commitFrame(next)
            sleepEngine()
            return
        }
        wake()
    }

    private func step(now: TimeInterval, nominalDt: TimeInterval) {
        let elapsed: TimeInterval
        if lastTick == 0 {
            elapsed = nominalDt
        } else {
            elapsed = min(0.05, now - lastTick)
        }
        guard elapsed > 0 else { return }
        lastTick = now

        let steps = isGentleDriftRate ? 1 : max(1, Int(ceil(elapsed * 120 - 0.001)))
        let dt = elapsed / Double(steps)
        var next = currentFrame
        var motion = AdvanceMotionState()
        for _ in 0..<steps {
            let stepMotion = advance(&next, by: dt)
            motion.springOrBloomMoving = motion.springOrBloomMoving || stepMotion.springOrBloomMoving
            motion.driftMoving = stepMotion.driftMoving
        }
        commitFrame(next)
        if !motion.isMoving {
            sleepEngine()
        } else {
            updatePreferredFrameRate(gentleDrift: motion.isOnlyGentleDrift)
        }
    }

    private func advance(_ next: inout OrbFrame, by dt: TimeInterval) -> AdvanceMotionState {
        var motion = AdvanceMotionState()

        if isDragging {
            let followBlend = 1.0 - exp(-dt / 0.024)
            let progGap = pointerTargetProgress - next.progress
            if abs(progGap) > 0.0002 {
                next.progress += progGap * followBlend
                motion.springOrBloomMoving = true
            } else {
                next.progress = pointerTargetProgress
            }

            let offsetGapX = pointerTargetOffset.x - next.offset.x
            let offsetGapY = pointerTargetOffset.y - next.offset.y
            if abs(offsetGapX) > 0.08 || abs(offsetGapY) > 0.08 {
                next.offset = CGPoint(
                    x: next.offset.x + offsetGapX * CGFloat(followBlend),
                    y: next.offset.y + offsetGapY * CGFloat(followBlend)
                )
                motion.springOrBloomMoving = true
            } else {
                next.offset = pointerTargetOffset
            }
        } else {
            let progDiff = next.progress - targetProgress
            if abs(progDiff) > 0.0004 || abs(progressVel) > 0.004 {
                let stiff = 180.0
                let damp = 24.2
                let accel = -stiff * progDiff - damp * progressVel
                progressVel += accel * dt
                let nextProg = next.progress + progressVel * dt
                if nextProg >= 1.0 {
                    let excessVel = progressVel
                    next.progress = 1.0
                    progressVel = 0
                    if excessVel > 0.10 {
                        orbVel.y = max(-220, orbVel.y - CGFloat(excessVel * 56))
                        motion.springOrBloomMoving = true
                    }
                } else if nextProg <= 0.0 {
                    let impactVel = progressVel
                    next.progress = 0.0
                    progressVel = 0
                    if impactVel < -0.08 {
                        let apexImpact = min(max(-impactVel * 72.0, 55.0), 220.0)
                        let rippleImpact = min(max(impactVel * 58.0, -150.0), -52.0)
                        domeOscillator.impulse(
                            apexVelocityDeltaPt: apexImpact,
                            rippleVelocityDeltaPt: rippleImpact,
                            centerNorm: domeOscillator.waveCenterNorm
                        )
                        motion.springOrBloomMoving = true
                    }
                } else {
                    next.progress = nextProg
                    motion.springOrBloomMoving = true
                }
            } else {
                next.progress = targetProgress
                progressVel = 0
            }

            if abs(next.offset.x) > 0.12 || abs(orbVel.x) > 1.0 || abs(next.offset.y) > 0.12 || abs(orbVel.y) > 1.0 {
                let stiff = 215.0
                let damp = 22.0
                let accX = -stiff * Double(next.offset.x) - damp * Double(orbVel.x)
                let accY = -stiff * Double(next.offset.y) - damp * Double(orbVel.y)
                orbVel.x += accX * dt
                orbVel.y += accY * dt
                next.offset = CGPoint(x: next.offset.x + orbVel.x * dt, y: next.offset.y + orbVel.y * dt)
                motion.springOrBloomMoving = true
            } else {
                next.offset = .zero
                orbVel = .zero
            }
        }

        if !isDragging && next.progress >= 0.90 && targetProgress >= 0.90 {
            domeOscillator.reset()
        } else if domeOscillator.step(deltaSeconds: dt) {
            motion.springOrBloomMoving = true
        }
        syncOscillator(into: &next)

        let appearance = advanceAppearance(&next, by: dt)
        motion.springOrBloomMoving = motion.springOrBloomMoving || appearance.springOrBloomMoving
        motion.driftMoving = appearance.driftMoving
        return motion
    }

    private func advanceAppearance(_ next: inout OrbFrame, by dt: TimeInterval) -> AdvanceMotionState {
        var motion = AdvanceMotionState()
        if next.progress >= 0.84 {
            if next.bloom < 1.0 {
                let gap = 1.0 - next.bloom
                next.bloom = min(1.0, next.bloom + max(dt * 1.4, gap * (1.0 - exp(-dt / 0.18))))
                if gap < 0.004 {
                    next.bloom = 1.0
                } else {
                    motion.springOrBloomMoving = true
                }
                idleDriftLeft = max(idleDriftLeft, 0.4)
            }
        } else if next.bloom > 0.0 {
            next.bloom = max(0.0, next.bloom - dt / 0.36)
            motion.springOrBloomMoving = true
        }

        if !isDragging, next.bloom > 0.01, idleDriftLeft > 0 {
            next.driftTime += dt
            idleDriftLeft = max(0.0, idleDriftLeft - dt)
            motion.driftMoving = true
        }

        let desiredCharge = targetCharge(at: next.progress)
        let chargeBlend = 1.0 - exp(-dt / 0.05)
        next.charge += (desiredCharge - next.charge) * chargeBlend
        if abs(desiredCharge - next.charge) > 0.004 {
            motion.springOrBloomMoving = true
        } else {
            next.charge = desiredCharge
        }

        return motion
    }

    private func targetCharge(at progress: Double) -> Double {
        let liftFade = 1.0 - smoothStep(0.62, 0.94, progress)
        let activeLevel = (isDragging || progress > 0.005) ? 0.90 : 0.62
        let dragGlow = isDragging ? 0.16 * smoothStep(0.86, 0.96, progress) : 0.0
        return max(activeLevel * liftFade, dragGlow)
    }

    private func wake() {
        guard !reduceMotion else {
            return
        }
        isSettled = false
        startDisplayLinkIfNeeded()
        updatePreferredFrameRate(gentleDrift: false)
        if let link = displayLink, link.isPaused {
            lastTick = 0
            link.isPaused = false
        }
    }

    private func sleepEngine() {
        isSettled = true
        stopDisplayLink()
    }
}

struct LiquidGlassIntroView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.verticalSizeClass) private var verticalSizeClass
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.scenePhase) private var scenePhase

    let onLogin: () -> Void
    var onRegister: (() -> Void)? = nil

    @State private var engine = OrbEngine()
    @State private var horizon = BinaryHorizonDriver()
    @State private var isVisible = false
    @State private var hasTriggeredEntranceWave = false

    private var usesMetalParabolicDome: Bool {
        !reduceTransparency && BinaryHorizonDriver.supportsMetalParabolicDome
    }

    private func bindMetalDomeCallback() {
        let enabled = usesMetalParabolicDome
        let targetHorizon = horizon
        guard enabled else {
            engine.onFrameCommitted = nil
            targetHorizon.updateDome(ParabolicDomeInput(enabled: false))
            return
        }
        engine.onFrameCommitted = { frame in
            targetHorizon.updateDome(frame.parabolicDomeInput(enabled: true))
        }
        targetHorizon.updateDome(engine.snapshotFrame.parabolicDomeInput(enabled: true))
    }

    var body: some View {
        GeometryReader { safeGeo in
            let safeInsets = safeGeo.safeAreaInsets
            let size = CGSize(
                width: safeGeo.size.width + safeInsets.leading + safeInsets.trailing,
                height: safeGeo.size.height + safeInsets.top + safeInsets.bottom
            )

            ZStack(alignment: .center) {
                BinaryHorizonBackground(
                    scheme: scheme,
                    increasedContrast: contrast == .increased,
                    size: size,
                    driver: horizon
                )
                .equatable()

                OrbIntroStageContent(
                    engine: engine,
                    horizon: horizon,
                    scheme: scheme,
                    increasedContrast: contrast == .increased,
                    reduceMotion: reduceMotion,
                    usesMetalParabolicDome: usesMetalParabolicDome,
                    usesOpaqueFallback: reduceTransparency,
                    compactHeight: verticalSizeClass == .compact,
                    size: size,
                    safeInsets: safeInsets,
                    isVisible: isVisible
                )
            }
            .frame(width: size.width, height: size.height)
            .overlay {
                OrbIntroActionOverlay(
                    engine: engine,
                    scheme: scheme,
                    increasedContrast: contrast == .increased,
                    compactHeight: verticalSizeClass == .compact,
                    stageSize: size,
                    safeInsets: safeInsets,
                    onLogin: onLogin,
                    onRegister: onRegister
                )
            }
            .position(
                x: safeGeo.size.width * 0.5 + (safeInsets.trailing - safeInsets.leading) * 0.5,
                y: safeGeo.size.height * 0.5 + (safeInsets.bottom - safeInsets.top) * 0.5
            )
        }
        .onAppear {
            isVisible = true
            bindMetalDomeCallback()
            engine.setReduceMotion(reduceMotion)
            engine.setActive(scenePhase == .active)
            horizon.setReduceMotion(reduceMotion)
            horizon.setActive(scenePhase == .active)
            if scenePhase == .active && !reduceMotion && !hasTriggeredEntranceWave && engine.progress < 0.05 {
                hasTriggeredEntranceWave = true
                engine.triggerDomeEntranceWave()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            let active = isVisible && phase == .active
            engine.setActive(active)
            horizon.setActive(active)
            if active {
                bindMetalDomeCallback()
                if !reduceMotion && !hasTriggeredEntranceWave && engine.progress < 0.05 {
                    hasTriggeredEntranceWave = true
                    engine.triggerDomeEntranceWave()
                }
            }
        }
        .onChange(of: reduceMotion) { _, next in
            engine.setReduceMotion(next)
            horizon.setReduceMotion(next)
            if isVisible {
                bindMetalDomeCallback()
            }
        }
        .onChange(of: reduceTransparency) { _, _ in
            if isVisible {
                bindMetalDomeCallback()
            }
        }
        .onDisappear {
            isVisible = false
            engine.onFrameCommitted = nil
            engine.setActive(false)
            horizon.setActive(false)
        }
    }
}

private struct OrbIntroStageContent: View {
    let engine: OrbEngine
    let horizon: BinaryHorizonDriver
    let scheme: ColorScheme
    let increasedContrast: Bool
    let reduceMotion: Bool
    let usesMetalParabolicDome: Bool
    let usesOpaqueFallback: Bool
    let compactHeight: Bool
    let size: CGSize
    let safeInsets: EdgeInsets
    let isVisible: Bool

    @GestureState private var dragging = false
    @State private var lastHorizonPulseTime: CFTimeInterval = 0

    var body: some View {
        let prog = engine.progress
        let showsActions = engine.showsActions
        let bloom = engine.bloom
        let offset = engine.offset
        let driftTime = engine.driftTime
        let span = min(size.width, size.height * 0.56)
        let baseCY = orbBaseY(height: size.height, progress: prog)
        let stage2BaseY = orbBaseY(height: size.height, progress: 1.0)
        let radius = orbRadiusFor(span: span, progress: prog)
        let dia = max(radius * 2.0, 44)
        let stage2Dia = max(span * 0.25, 92)
        let orbScale = dia / stage2Dia
        let haloAmount = bloom * smoothStep(haloRevealStart, 0.96, prog)
        let markAlpha = smoothStep(0.74, 0.96, prog)
        let markScale = markAlpha > 0.005 ? (0.76 + 0.24 * markAlpha) * orbScale : 1.0
        let stage2Radius = max(22, orbRadiusFor(span: span, progress: 1.0))
        let haloExtent = max(stage2Radius * 2.45, span * 0.34)
        let orbDeltaY = baseCY - size.height * 0.5 + offset.y
        let stage2DeltaY = stage2BaseY - size.height * 0.5
        let stage1DomeHeight = max(size.height - orbTopY(height: size.height, span: span, progress: 0), 96)
        let hintAlpha = 1.0 - smoothStep(0.0, 0.14, prog)
        let handlePaddingBottom = max(
            safeInsets.bottom + (compactHeight ? 14 : 20),
            stage1DomeHeight * 0.40 - 24
        )
        let excludeOrbOffset = usesMetalParabolicDome
            ? CGPoint(x: offset.x, y: (baseCY - stage2BaseY) + offset.y)
            : .zero
        let excludeOrbRadius: CGFloat = usesMetalParabolicDome ? (max(22, radius) + 1) : 0

        ZStack(alignment: .center) {
            ProtectiveShieldHalo(
                scheme: scheme,
                span: span,
                amount: haloAmount > 0.002 ? haloAmount : 0,
                driftTime: haloAmount > 0.002 ? driftTime : 0,
                excludeOrbCenterOffset: excludeOrbOffset,
                excludeOrbRadius: excludeOrbRadius
            )
            .equatable()
            .frame(width: haloExtent * 2, height: haloExtent * 2)
            .offset(y: stage2DeltaY)
            .opacity(haloAmount > 0.002 ? 1 : 0)
            .allowsHitTesting(false)
            .accessibilityHidden(true)

            IntroTitlesLayer(
                scheme: scheme,
                size: size,
                safeInsets: safeInsets,
                span: span,
                compactHeight: compactHeight,
                introFade: usesMetalParabolicDome
                    ? smoothStep(0.22, 0.44, prog)
                    : smoothStep(0.34, 0.56, prog)
            )
            .equatable()
            .allowsHitTesting(false)

            if !usesMetalParabolicDome {
                ParabolicLiquidGlassFallbackLayer(
                    scheme: scheme,
                    increasedContrast: increasedContrast,
                    opaqueSurface: usesOpaqueFallback,
                    input: ParabolicDomeInput(
                        enabled: true,
                        progress: Float(prog),
                        charge: Float(engine.charge),
                        offsetX: Float(offset.x),
                        offsetY: Float(offset.y),
                        apexBounce: Float(engine.domeApexOffset),
                        rippleOffset: Float(engine.domeRippleOffset),
                        waveCenterNorm: Float(engine.domeWaveCenterNorm)
                    )
                )
                .equatable()
                .frame(width: size.width, height: size.height)
            }

            Stage2MarkLayer(
                strokeColor: AppTheme.mark(scheme),
                size: stage2Dia * 0.56,
                scale: markScale,
                alpha: markAlpha,
                animated: showsActions && isVisible,
                restartTrigger: engine.orbTapCount
            )
            .equatable()
            .offset(x: offset.x, y: orbDeltaY)
            .allowsHitTesting(false)
            .accessibilityHidden(true)

            if hintAlpha > 0.01 {
                ParabolicHintHandleOverlay(
                    engine: engine,
                    increasedContrast: increasedContrast,
                    reduceMotion: reduceMotion,
                    progress: prog,
                    hintAlpha: hintAlpha,
                    handlePaddingBottom: handlePaddingBottom,
                    size: size
                )
            }

            Color.clear
                .contentShape(Rectangle())
                .gesture(
                    DragGesture(minimumDistance: 0)
                        .updating($dragging) { _, state, _ in state = true }
                        .onChanged { gesture in
                            if size.width > 0, size.height > 0 {
                                let now = CACurrentMediaTime()
                                if now - lastHorizonPulseTime >= 0.08 {
                                    lastHorizonPulseTime = now
                                    horizon.pulse(at: CGPoint(
                                        x: gesture.location.x / size.width,
                                        y: gesture.location.y / size.height
                                    ))
                                }
                            }
                            engine.dragChanged(
                                startLocation: gesture.startLocation,
                                translation: gesture.translation,
                                in: size
                            )
                        }
                        .onEnded { gesture in
                            lastHorizonPulseTime = 0
                            engine.dragEnded(
                                translation: gesture.translation,
                                predicted: gesture.predictedEndTranslation,
                                velocity: gesture.velocity,
                                in: size
                            )
                        }
                )
                .accessibilityHidden(true)
        }
        .sensoryFeedback(.impact(weight: .medium), trigger: showsActions) { _, shown in shown }
        .sensoryFeedback(.impact(weight: .light), trigger: engine.orbTapCount)
        .onChange(of: dragging) { _, active in
            if !active {
                lastHorizonPulseTime = 0
                engine.cancelDrag()
            }
        }
    }
}

private struct OrbIntroActionOverlay: View {
    let engine: OrbEngine
    let scheme: ColorScheme
    let increasedContrast: Bool
    let compactHeight: Bool
    let stageSize: CGSize
    let safeInsets: EdgeInsets
    let onLogin: () -> Void
    let onRegister: (() -> Void)?

    var body: some View {
        let prog = engine.progress
        let span = min(stageSize.width, stageSize.height * 0.56)
        let stage2OrbBottom = orbBaseY(height: stageSize.height, progress: 1.0)
            + max(22, orbRadiusFor(span: span, progress: 1.0))

        IntroActionControls(
            scheme: scheme,
            increasedContrast: increasedContrast,
            compactHeight: compactHeight,
            stage2TopInset: max(safeInsets.top + 12, stage2OrbBottom + 12),
            safeLeadingInset: safeInsets.leading,
            safeTrailingInset: safeInsets.trailing,
            safeBottomInset: safeInsets.bottom,
            titleAlpha: smoothStep(0.86, 0.96, prog),
            actionAlpha: smoothStep(0.84, 1.0, prog),
            interactive: engine.showsActions,
            showsRegisterShortcut: onRegister != nil,
            onLogin: onLogin,
            onRegister: onRegister
        )
        .equatable()
    }
}

private struct IntroTitlesLayer: View, Equatable {
    let scheme: ColorScheme
    let size: CGSize
    let safeInsets: EdgeInsets
    let span: CGFloat
    let compactHeight: Bool
    let introFade: Double

    var body: some View {
        let introAlpha = 1.0 - introFade
        let isDark = scheme == .dark
        let inkMain = isDark ? Color(white: 0.96) : Color(red: 0.09, green: 0.09, blue: 0.11)
        let wordmarkY = compactHeight
            ? max(safeInsets.top + 40, orbTopY(height: size.height, span: span, progress: 0) * 0.50)
            : size.height * 0.44

        ZStack(alignment: .top) {
            Text("Kề Bên")
                .font(AppTheme.font(size: 52, weight: .semibold, relativeTo: .largeTitle))
                .tracking(-0.8)
                .lineLimit(1)
                .minimumScaleFactor(0.65)
                .foregroundStyle(inkMain)
                .padding(.horizontal, 28)
                .opacity(introAlpha)
                .offset(y: -10 * introFade)
                .accessibilityHidden(introAlpha < 0.5)
                .accessibilityAddTraits(.isHeader)
                .position(x: size.width * 0.5, y: wordmarkY)
        }
        .frame(width: size.width, height: size.height)
    }
}

private struct ProtectiveShieldHalo: View, Equatable {
    let scheme: ColorScheme
    let span: CGFloat
    let amount: Double
    let driftTime: Double
    let excludeOrbCenterOffset: CGPoint
    let excludeOrbRadius: CGFloat

    var body: some View {
        let isDark = scheme == .dark
        let baseRadius = max(22, orbRadiusFor(span: span, progress: 1.0))

        return Canvas(rendersAsynchronously: true) { ctx, size in
            guard amount > 0.001 else { return }
            let center = CGPoint(x: size.width * 0.5, y: size.height * 0.5)
            var drawCtx = ctx
            if excludeOrbRadius > 0 {
                let orbRect = CGRect(
                    x: center.x + excludeOrbCenterOffset.x - excludeOrbRadius,
                    y: center.y + excludeOrbCenterOffset.y - excludeOrbRadius,
                    width: excludeOrbRadius * 2.0,
                    height: excludeOrbRadius * 2.0
                )
                drawCtx.clip(to: Path(ellipseIn: orbRect), options: .inverse)
            }

            let sapphire = isDark
                ? Color(red: 0.28, green: 0.70, blue: 1.0)
                : Color(red: 0.08, green: 0.42, blue: 0.90)
            let iceWhite = isDark
                ? Color(red: 0.88, green: 0.96, blue: 1.0)
                : Color(red: 0.20, green: 0.58, blue: 0.96)

            let auraRadius = baseRadius * (1.88 + 0.05 * sin(driftTime * 0.8))
            let auraRect = CGRect(
                x: center.x - auraRadius,
                y: center.y - auraRadius,
                width: auraRadius * 2.0,
                height: auraRadius * 2.0
            )
            drawCtx.fill(
                Path(ellipseIn: auraRect),
                with: .radialGradient(
                    Gradient(stops: [
                        .init(color: sapphire.opacity((isDark ? 0.16 : 0.10) * amount), location: 0.42),
                        .init(color: sapphire.opacity((isDark ? 0.06 : 0.035) * amount), location: 0.74),
                        .init(color: .clear, location: 1.0)
                    ]),
                    center: center,
                    startRadius: 0,
                    endRadius: auraRadius
                )
            )

            let ease1 = smoothStep(0.0, 0.46, amount)
            let ring1Radius = baseRadius * (1.28 + 0.03 * sin(driftTime * 0.95)) * (0.86 + 0.14 * ease1)
            if ease1 > 0.005 {
                var ring1Path = Path()
                ring1Path.addArc(
                    center: center,
                    radius: ring1Radius,
                    startAngle: .degrees(160),
                    endAngle: .degrees(380),
                    clockwise: false
                )
                drawCtx.stroke(
                    ring1Path,
                    with: .linearGradient(
                        Gradient(stops: [
                            .init(color: iceWhite.opacity((isDark ? 0.42 : 0.44) * ease1), location: 0.0),
                            .init(color: sapphire.opacity((isDark ? 0.24 : 0.26) * ease1), location: 0.58),
                            .init(color: .clear, location: 1.0)
                        ]),
                        startPoint: CGPoint(x: center.x, y: center.y - ring1Radius),
                        endPoint: CGPoint(x: center.x, y: center.y + ring1Radius * 0.42)
                    ),
                    style: StrokeStyle(lineWidth: 1.2, lineCap: .round)
                )
            }

            let ease2 = smoothStep(0.10, 0.60, amount)
            let ring2Radius = baseRadius * (1.62 + 0.04 * sin(driftTime * 0.85 + 1.1)) * (0.84 + 0.16 * ease2)
            if ease2 > 0.005 {
                var crestPath = Path()
                crestPath.addArc(
                    center: center,
                    radius: ring2Radius,
                    startAngle: .degrees(222),
                    endAngle: .degrees(318),
                    clockwise: false
                )
                drawCtx.stroke(
                    crestPath,
                    with: .linearGradient(
                        Gradient(stops: [
                            .init(color: .clear, location: 0.0),
                            .init(color: iceWhite.opacity((isDark ? 0.52 : 0.50) * ease2), location: 0.5),
                            .init(color: .clear, location: 1.0)
                        ]),
                        startPoint: CGPoint(x: center.x - ring2Radius * 0.78, y: center.y - ring2Radius),
                        endPoint: CGPoint(x: center.x + ring2Radius * 0.78, y: center.y - ring2Radius)
                    ),
                    style: StrokeStyle(lineWidth: 1.5, lineCap: .round)
                )

                var leftWingPath = Path()
                leftWingPath.addArc(
                    center: center,
                    radius: ring2Radius,
                    startAngle: .degrees(152),
                    endAngle: .degrees(208),
                    clockwise: false
                )
                var rightWingPath = Path()
                rightWingPath.addArc(
                    center: center,
                    radius: ring2Radius,
                    startAngle: .degrees(332),
                    endAngle: .degrees(388),
                    clockwise: false
                )
                let wingShading = GraphicsContext.Shading.linearGradient(
                    Gradient(stops: [
                        .init(color: sapphire.opacity((isDark ? 0.30 : 0.28) * ease2), location: 0.0),
                        .init(color: .clear, location: 1.0)
                    ]),
                    startPoint: CGPoint(x: center.x, y: center.y - ring2Radius * 0.52),
                    endPoint: CGPoint(x: center.x, y: center.y + ring2Radius * 0.52)
                )
                drawCtx.stroke(leftWingPath, with: wingShading, style: StrokeStyle(lineWidth: 1.05, lineCap: .round))
                drawCtx.stroke(rightWingPath, with: wingShading, style: StrokeStyle(lineWidth: 1.05, lineCap: .round))
            }

            let ease3 = smoothStep(0.22, 0.76, amount)
            let ring3Radius = baseRadius * (1.98 + 0.05 * sin(driftTime * 0.72 + 2.3)) * (0.84 + 0.16 * ease3)
            if ease3 > 0.005 {
                var outerPath = Path()
                outerPath.addArc(
                    center: center,
                    radius: ring3Radius,
                    startAngle: .degrees(172),
                    endAngle: .degrees(368),
                    clockwise: false
                )
                drawCtx.stroke(
                    outerPath,
                    with: .linearGradient(
                        Gradient(stops: [
                            .init(color: sapphire.opacity((isDark ? 0.20 : 0.18) * ease3), location: 0.0),
                            .init(color: sapphire.opacity((isDark ? 0.10 : 0.09) * ease3), location: 0.60),
                            .init(color: .clear, location: 1.0)
                        ]),
                        startPoint: CGPoint(x: center.x, y: center.y - ring3Radius),
                        endPoint: CGPoint(x: center.x, y: center.y + ring3Radius * 0.22)
                    ),
                    style: StrokeStyle(lineWidth: 0.85, lineCap: .round)
                )
            }

            for node in shieldHaloNodes {
                let nodeEase = smoothStep(node.delay, 0.50 + node.delay, amount)
                if nodeEase <= 0.005 {
                    continue
                }
                let ringScale = node.ringFactor < 1.45 ? ring1Radius : ring2Radius
                let driftAngle = node.angleRadians + 0.038 * sin(driftTime * 0.9 + node.phase)
                let pearlCenter = CGPoint(
                    x: center.x + cos(driftAngle) * ringScale,
                    y: center.y + sin(driftAngle) * ringScale
                )
                let coreRadius = CGFloat(node.radiusPt * (0.55 + 0.45 * nodeEase))
                let glowRadius = coreRadius * 3.1
                let glowRect = CGRect(
                    x: pearlCenter.x - glowRadius,
                    y: pearlCenter.y - glowRadius,
                    width: glowRadius * 2.0,
                    height: glowRadius * 2.0
                )
                drawCtx.fill(
                    Path(ellipseIn: glowRect),
                    with: .radialGradient(
                        Gradient(stops: [
                            .init(color: sapphire.opacity((isDark ? 0.44 : 0.30) * nodeEase), location: 0.0),
                            .init(color: .clear, location: 1.0)
                        ]),
                        center: pearlCenter,
                        startRadius: 0,
                        endRadius: glowRadius
                    )
                )

                let coreRect = CGRect(
                    x: pearlCenter.x - coreRadius,
                    y: pearlCenter.y - coreRadius,
                    width: coreRadius * 2.0,
                    height: coreRadius * 2.0
                )
                let coreColor = isDark
                    ? Color(red: 0.90, green: 0.97, blue: 1.0).opacity(0.92 * nodeEase)
                    : Color.white.opacity(0.96 * nodeEase)
                drawCtx.fill(Path(ellipseIn: coreRect), with: .color(coreColor))
                drawCtx.stroke(
                    Path(ellipseIn: coreRect),
                    with: .color(sapphire.opacity((isDark ? 0.55 : 0.72) * nodeEase)),
                    style: StrokeStyle(lineWidth: 0.9)
                )
            }
        }
    }
}

private struct Stage2MarkLayer: View, Equatable {
    let strokeColor: Color
    let size: CGFloat
    let scale: CGFloat
    let alpha: Double
    let animated: Bool
    let restartTrigger: Int

    nonisolated static func == (lhs: Stage2MarkLayer, rhs: Stage2MarkLayer) -> Bool {
        lhs.strokeColor == rhs.strokeColor
            && lhs.size == rhs.size
            && lhs.scale == rhs.scale
            && lhs.alpha == rhs.alpha
            && lhs.animated == rhs.animated
            && lhs.restartTrigger == rhs.restartTrigger
    }

    var body: some View {
        KeBenVectorMark(strokeColor: strokeColor, animated: animated, restartTrigger: restartTrigger)
            .frame(width: size, height: size)
            .scaleEffect(scale)
            .opacity(alpha)
    }
}

private struct ParabolicHintHandleOverlay: View {
    let engine: OrbEngine
    let increasedContrast: Bool
    let reduceMotion: Bool
    let progress: Double
    let hintAlpha: Double
    let handlePaddingBottom: CGFloat
    let size: CGSize

    var body: some View {
        let hintOffsetY = engine.offset.y + engine.domeApexOffset * 0.45 - CGFloat(progress) * 36

        VStack(spacing: 0) {
            Spacer(minLength: 0)
            Button {
                engine.triggerDomeLiftWave()
                engine.settle(to: 1.0)
            } label: {
                ParabolicHintHandle(
                    increasedContrast: increasedContrast,
                    reduceMotion: reduceMotion,
                    active: hintAlpha > 0.5
                )
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Tiếp tục")
            .accessibilityHidden(hintAlpha <= 0.5)
            .opacity(hintAlpha)
            .offset(y: hintOffsetY)
            .padding(.bottom, handlePaddingBottom)
        }
        .frame(width: size.width, height: size.height)
    }
}

private struct ParabolicHintHandle: View {
    let increasedContrast: Bool
    let reduceMotion: Bool
    let active: Bool

    @State private var floating = false

    var body: some View {
        let handleColor = Color.white.opacity(increasedContrast ? 0.94 : 0.78)
        let arrowColor = Color.white.opacity(increasedContrast ? 1.0 : 0.90)

        VStack(spacing: 8) {
            Capsule()
                .fill(handleColor)
                .frame(width: 28, height: 3.5)
                .accessibilityHidden(true)

            ParabolicUpArrowShape()
                .stroke(
                    arrowColor,
                    style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round)
                )
                .frame(width: 16, height: 16)
                .offset(y: (!reduceMotion && active && floating) ? -2.5 : 0)
                .accessibilityHidden(true)
        }
        .padding(.horizontal, 24)
        .padding(.vertical, 10)
        .frame(minWidth: 88, minHeight: 56)
        .contentShape(Rectangle())
        .onAppear {
            syncFloating()
        }
        .onChange(of: reduceMotion) { _, _ in
            syncFloating()
        }
        .onChange(of: active) { _, _ in
            syncFloating()
        }
    }

    private func syncFloating() {
        if !reduceMotion && active {
            withAnimation(.easeInOut(duration: 1.2).repeatForever(autoreverses: true)) {
                floating = true
            }
        } else {
            withAnimation(.linear(duration: 0.01)) {
                floating = false
            }
        }
    }
}

private struct IntroActionControls: View, Equatable {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @AccessibilityFocusState private var isLoginFocused: Bool
    @State private var focusTask: Task<Void, Never>?

    let scheme: ColorScheme
    let increasedContrast: Bool
    let compactHeight: Bool
    let stage2TopInset: CGFloat
    let safeLeadingInset: CGFloat
    let safeTrailingInset: CGFloat
    let safeBottomInset: CGFloat
    let titleAlpha: Double
    let actionAlpha: Double
    let interactive: Bool
    let showsRegisterShortcut: Bool
    let onLogin: () -> Void
    let onRegister: (() -> Void)?

    nonisolated static func == (lhs: IntroActionControls, rhs: IntroActionControls) -> Bool {
        lhs.scheme == rhs.scheme
            && lhs.increasedContrast == rhs.increasedContrast
            && lhs.compactHeight == rhs.compactHeight
            && lhs.stage2TopInset == rhs.stage2TopInset
            && lhs.safeLeadingInset == rhs.safeLeadingInset
            && lhs.safeTrailingInset == rhs.safeTrailingInset
            && lhs.safeBottomInset == rhs.safeBottomInset
            && lhs.titleAlpha == rhs.titleAlpha
            && lhs.actionAlpha == rhs.actionAlpha
            && lhs.interactive == rhs.interactive
            && lhs.showsRegisterShortcut == rhs.showsRegisterShortcut
    }

    var body: some View {
        let isDark = scheme == .dark
        let inkMain = isDark ? Color(white: 0.96) : Color(red: 0.09, green: 0.09, blue: 0.11)
        let inkSub = isDark ? Color.white.opacity(0.76) : Color.black.opacity(0.62)
        let hintInk: Color = if isDark {
            Color.white.opacity(increasedContrast ? 1.0 : 0.90)
        } else {
            increasedContrast
                ? Color(red: 0.02, green: 0.10, blue: 0.32)
                : Color(red: 0.04, green: 0.18, blue: 0.50)
        }
        let needsScrollableStage2 = compactHeight || dynamicTypeSize.isAccessibilitySize

        ZStack(alignment: .bottom) {
            if needsScrollableStage2 {
                ScrollView(showsIndicators: false) {
                    stage2Stack(inkMain: inkMain, inkSub: inkSub, hintInk: hintInk, flexibleSpacers: false)
                        .frame(maxWidth: .infinity)
                        .padding(.top, 8)
                        .padding(.bottom, safeBottomInset + (compactHeight ? 12 : 18))
                }
                .scrollBounceBehavior(.basedOnSize)
                .padding(.top, stage2TopInset)
                .padding(.leading, safeLeadingInset)
                .padding(.trailing, safeTrailingInset)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .allowsHitTesting(interactive)
            } else {
                stage2Stack(inkMain: inkMain, inkSub: inkSub, hintInk: hintInk, flexibleSpacers: true)
                    .padding(.top, stage2TopInset)
                    .padding(.leading, safeLeadingInset)
                    .padding(.trailing, safeTrailingInset)
                    .padding(.bottom, safeBottomInset + 18)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                    .allowsHitTesting(interactive)
            }
        }
        .onChange(of: interactive) { wasInteractive, isInteractive in
            focusTask?.cancel()
            focusTask = nil
            if !wasInteractive && isInteractive {
                AccessibilityNotification.ScreenChanged(nil).post()
                focusTask = Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(120))
                    guard !Task.isCancelled else { return }
                    isLoginFocused = true
                    focusTask = nil
                }
            }
        }
        .onDisappear {
            focusTask?.cancel()
            focusTask = nil
        }
    }

    @ViewBuilder
    private func stage2Stack(
        inkMain: Color,
        inkSub: Color,
        hintInk: Color,
        flexibleSpacers: Bool
    ) -> some View {
        VStack(spacing: compactHeight ? 14 : 20) {
            if flexibleSpacers {
                Spacer(minLength: 4)
            }

            VStack(spacing: 8) {
                Text("Kề Bên")
                    .font(AppTheme.title)
                    .multilineTextAlignment(.center)
                    .lineLimit(3)
                    .minimumScaleFactor(0.65)
                    .foregroundStyle(inkMain)
                    .padding(.horizontal, 28)
                    .accessibilityAddTraits(.isHeader)

                Text("An toàn và kín đáo để lên tiếng")
                    .font(AppTheme.detail)
                    .multilineTextAlignment(.center)
                    .lineLimit(4)
                    .minimumScaleFactor(0.8)
                    .foregroundStyle(inkSub)
                    .padding(.horizontal, 32)
            }
            .opacity(titleAlpha)
            .offset(y: 10 * (1.0 - titleAlpha))
            .accessibilityHidden(titleAlpha < 0.5)

            if flexibleSpacers {
                Spacer(minLength: 12)
                Spacer(minLength: 12)
            }

            VStack(spacing: 12) {
                loginButton

                if let onRegister {
                    Button(action: onRegister) {
                        Text("Đăng ký bằng mã mời")
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(hintInk)
                            .multilineTextAlignment(.center)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityHidden(!interactive)
                }
            }
            .frame(maxWidth: 380)
            .padding(.horizontal, 24)
            .opacity(actionAlpha)
            .offset(y: (1.0 - actionAlpha) * 18)
        }
    }

    private var loginButton: some View {
        Button(action: onLogin) { loginLabel }
            .appProminentCapsuleButton(
                tint: AppTheme.prominentAccentFill,
                reduceTransparency: reduceTransparency,
                increasedContrast: increasedContrast
            )
            .accessibilityFocused($isLoginFocused)
            .accessibilityHidden(!interactive)
    }

    private var loginLabel: some View {
        Text("Đăng nhập")
            .font(AppTheme.action)
            .multilineTextAlignment(.center)
            .padding(.vertical, 12)
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
    }
}

struct ShieldPasswordWatchState: Equatable, Sendable {
    var isFocused: Bool = false
    var characterCount: Int = 0
    var revealed: Bool = false
}

struct ShieldAnimationTimings: Equatable, Sendable {
    var stopTypingDelay: Duration = .milliseconds(520)
    var focusIdleDelay: Duration = .milliseconds(850)
    var wanderAwayDelay: Duration = .milliseconds(2000)
    var unfocusGraceDelay: Duration = .milliseconds(70)
    var hoverSettleDelay: Duration = .milliseconds(220)
    var tapSettleDelay: Duration = .milliseconds(760)
    var hoverDodgeCooldown: TimeInterval = 0.42
    var blinkLeadDelay: Duration = .milliseconds(160)
    var blinkCloseDuration: Duration = .milliseconds(95)
    var blinkOpenDuration: Duration = .milliseconds(110)
    var blinkPauseDuration: Duration = .milliseconds(85)
    var bobReleaseDelay: Duration = .milliseconds(90)

    static let standard = ShieldAnimationTimings()
}

struct ShieldFacePose: Equatable, Sendable {
    var eyeOffset: CGSize = .zero
    var eyeScaleX: CGFloat = 1.0
    var eyeScaleY: CGFloat = 1.0
    var smileOffset: CGSize = .zero
    var smileScaleX: CGFloat = 1.0
    var smileScaleY: CGFloat = 1.0
    var smileCurve: CGFloat = 1
    var bodyTiltDegrees: Double = 0.0
    var bodyOffset: CGSize = .zero

    static let neutral = ShieldFacePose()
    static let maxTrackedCharacters = 22

    static func peek(characterCount: Int, bobbed: Bool = false) -> ShieldFacePose {
        let clamped = min(max(characterCount, 0), maxTrackedCharacters)
        let ratio = Double(clamped) / Double(maxTrackedCharacters)
        let eyeX = (-54.0 + ratio * 112.0) / 1024.0
        let eyeY = 36.0 / 1024.0
        let tilt = (ratio - 0.5) * 6.0
        return ShieldFacePose(
            eyeOffset: CGSize(width: eyeX, height: eyeY),
            eyeScaleX: 1.0,
            eyeScaleY: 1.0,
            smileOffset: CGSize(width: eyeX * 0.34, height: 14.0 / 1024.0),
            smileScaleX: 1.0,
            smileScaleY: 1.0,
            bodyTiltDegrees: tilt,
            bodyOffset: CGSize(width: eyeX * 0.10, height: bobbed ? (8.0 / 1024.0) : 0.0)
        )
    }

    static func dodge(side: Int, variantIndex: Int) -> ShieldFacePose {
        let poses = side < 0 ? leftDodgePoses : rightDodgePoses
        let normalizedIndex = abs(variantIndex) % poses.count
        return poses[normalizedIndex]
    }

    static func shyRevealed(characterCount: Int) -> ShieldFacePose {
        let side: Double = peek(characterCount: characterCount).eyeOffset.width >= 0 ? -1.0 : 1.0
        return ShieldFacePose(
            eyeOffset: CGSize(width: (side * 50.0) / 1024.0, height: -24.0 / 1024.0),
            eyeScaleX: 1.04,
            eyeScaleY: 0.12,
            smileOffset: CGSize(width: (side * 16.0) / 1024.0, height: -8.0 / 1024.0),
            smileScaleX: 0.66,
            smileScaleY: 0.86,
            bodyTiltDegrees: side * 6.0,
            bodyOffset: CGSize(width: (side * 8.0) / 1024.0, height: -6.0 / 1024.0)
        )
    }

    static func glance(eyeX: Double, eyeY: Double, tilt: Double) -> ShieldFacePose {
        ShieldFacePose(
            eyeOffset: CGSize(width: eyeX / 1024.0, height: eyeY / 1024.0),
            eyeScaleX: 1.0,
            eyeScaleY: 1.0,
            smileOffset: CGSize(width: (eyeX * 0.34) / 1024.0, height: (eyeY * 0.30) / 1024.0),
            smileScaleX: 1.0,
            smileScaleY: 1.0,
            bodyTiltDegrees: tilt,
            bodyOffset: .zero
        )
    }

    func withEyesClosed(_ closed: Bool) -> ShieldFacePose {
        var updated = self
        updated.eyeScaleX = closed ? 1.04 : 1.0
        updated.eyeScaleY = closed ? 0.12 : 1.0
        return updated
    }

    private static func makeDodge(
        eyeX: Double,
        eyeY: Double,
        tilt: Double,
        liftY: Double,
        smileScaleX: CGFloat,
        smileScaleY: CGFloat,
        smileY: Double
    ) -> ShieldFacePose {
        ShieldFacePose(
            eyeOffset: CGSize(width: eyeX / 1024.0, height: eyeY / 1024.0),
            eyeScaleX: 1.0,
            eyeScaleY: 1.0,
            smileOffset: CGSize(width: (eyeX * 0.26) / 1024.0, height: smileY / 1024.0),
            smileScaleX: smileScaleX,
            smileScaleY: smileScaleY,
            bodyTiltDegrees: tilt,
            bodyOffset: CGSize(width: (eyeX * 0.12) / 1024.0, height: liftY / 1024.0)
        )
    }

    private static let leftDodgePoses: [ShieldFacePose] = [
        makeDodge(eyeX: -54, eyeY: -42, tilt: -5.4, liftY: -10, smileScaleX: 0.44, smileScaleY: 0.72, smileY: -14),
        makeDodge(eyeX: -56, eyeY: -14, tilt: -4.2, liftY: -6, smileScaleX: 0.62, smileScaleY: 0.84, smileY: -6),
        makeDodge(eyeX: -48, eyeY: -46, tilt: -6.0, liftY: -12, smileScaleX: 0.40, smileScaleY: 0.70, smileY: -16)
    ]

    private static let rightDodgePoses: [ShieldFacePose] = [
        makeDodge(eyeX: 56, eyeY: -42, tilt: 5.4, liftY: -10, smileScaleX: 0.44, smileScaleY: 0.72, smileY: -14),
        makeDodge(eyeX: 58, eyeY: -14, tilt: 4.2, liftY: -6, smileScaleX: 0.62, smileScaleY: 0.84, smileY: -6),
        makeDodge(eyeX: 50, eyeY: -46, tilt: 6.0, liftY: -12, smileScaleX: 0.40, smileScaleY: 0.70, smileY: -16)
    ]
}

@MainActor
@Observable
final class ShieldWatchDriver {
    private(set) var pose: ShieldFacePose = .neutral
    private(set) var isPeeking: Bool = false
    private(set) var isLookingAway: Bool = false

    @ObservationIgnored private let timings: ShieldAnimationTimings
    @ObservationIgnored private let nowProvider: () -> TimeInterval
    @ObservationIgnored private var motionEnabled = false
    @ObservationIgnored private var idleEnabled = false
    @ObservationIgnored private var watchState = ShieldPasswordWatchState()
    @ObservationIgnored private var effectiveFocused = false
    @ObservationIgnored private var previousLength = 0
    @ObservationIgnored private var previousRevealed = false
    @ObservationIgnored private var awaySide = 1
    @ObservationIgnored private var dodgeCount = 0
    @ObservationIgnored private var isHovering = false
    @ObservationIgnored private var hoverDirection = 1
    @ObservationIgnored private var lastDodgeAt: TimeInterval = 0
    private static let maxIdleCycles = 3

    @ObservationIgnored private var idleStepIndex = 0
    @ObservationIgnored private var completedIdleCycles = 0
    @ObservationIgnored private var activeIdleTaskID: UUID?
    @ObservationIgnored private var idleTask: Task<Void, Never>?
    @ObservationIgnored private var pauseTask: Task<Void, Never>?
    @ObservationIgnored private var wanderTask: Task<Void, Never>?
    @ObservationIgnored private var unfocusTask: Task<Void, Never>?
    @ObservationIgnored private var sequenceTask: Task<Void, Never>?
    @ObservationIgnored private var settleTask: Task<Void, Never>?

    init(
        timings: ShieldAnimationTimings = .standard,
        nowProvider: @escaping () -> TimeInterval = { CACurrentMediaTime() }
    ) {
        self.timings = timings
        self.nowProvider = nowProvider
    }

    func configure(motionEnabled: Bool, idleEnabled: Bool) {
        self.motionEnabled = motionEnabled
        self.idleEnabled = idleEnabled
        guard motionEnabled else {
            cancelAllTasks()
            isHovering = false
            isPeeking = false
            isLookingAway = false
            pose = .neutral
            return
        }
        if effectiveFocused || watchState.revealed {
            applyFocusedState(justFocused: false, forceRefresh: true)
        } else if !isHovering {
            startIdleIfNeeded()
        }
    }

    func stop() {
        cancelAllTasks()
        completedIdleCycles = 0
        effectiveFocused = false
        isHovering = false
        isPeeking = false
        isLookingAway = false
        pose = .neutral
    }

    func updateWatch(_ next: ShieldPasswordWatchState) {
        let stateChanged = next != watchState
        watchState = next
        if next.isFocused || stateChanged {
            completedIdleCycles = 0
        }
        guard motionEnabled else {
            effectiveFocused = next.isFocused
            previousLength = next.characterCount
            previousRevealed = next.revealed
            isPeeking = false
            isLookingAway = false
            pose = .neutral
            return
        }

        if next.revealed {
            unfocusTask?.cancel()
            unfocusTask = nil
            cancelIdleAndSettle()
            effectiveFocused = next.isFocused
            let alreadyRevealed = previousRevealed
            previousLength = next.characterCount
            previousRevealed = true
            isPeeking = false
            isLookingAway = true
            if alreadyRevealed {
                return
            }
            cancelWatchTimers()
            let shy = ShieldFacePose.shyRevealed(characterCount: next.characterCount)
            withAnimation(.spring(response: 0.24, dampingFraction: 0.78)) {
                pose = shy
            }
            return
        }

        if !next.isFocused {
            if effectiveFocused {
                scheduleUnfocusCommit()
            } else if previousRevealed {
                previousLength = next.characterCount
                previousRevealed = false
                cancelWatchTimers()
                isPeeking = false
                isLookingAway = false
                if !isHovering {
                    withAnimation(.spring(response: 0.34, dampingFraction: 0.88)) {
                        pose = .neutral
                    }
                    startIdleIfNeeded()
                }
            } else {
                previousLength = next.characterCount
                previousRevealed = next.revealed
            }
            return
        }

        unfocusTask?.cancel()
        unfocusTask = nil
        cancelIdleAndSettle()

        let justFocused = !effectiveFocused
        effectiveFocused = true
        applyFocusedState(justFocused: justFocused, forceRefresh: false)
    }

    func hoverMoved(offsetX: CGFloat) {
        guard motionEnabled else {
            return
        }
        completedIdleCycles = 0
        let now = nowProvider()
        let away = offsetX >= 0 ? -1 : 1

        if effectiveFocused || watchState.revealed {
            guard !watchState.revealed else {
                return
            }
            if !isHovering {
                isHovering = true
                hoverDirection = away
                lastDodgeAt = now
                triggerLookAway(forcedSide: away)
                return
            }
            if isPeeking && (now - lastDodgeAt) >= timings.hoverDodgeCooldown {
                hoverDirection = away
                lastDodgeAt = now
                triggerLookAway(forcedSide: away)
                return
            }
            let chasingCurrentGaze = Double(offsetX) * Double(hoverDirection) > 10.0
            if chasingCurrentGaze && (now - lastDodgeAt) >= timings.hoverDodgeCooldown {
                let flipped = hoverDirection == 1 ? -1 : 1
                hoverDirection = flipped
                lastDodgeAt = now
                triggerLookAway(forcedSide: flipped)
            }
            return
        }

        if !isHovering {
            isHovering = true
            cancelIdleAndSettle()
            runIdleDodge(side: away, now: now, autoSettle: false)
            return
        }

        let chasingCurrentGaze = Double(offsetX) * Double(hoverDirection) > 10.0
        if chasingCurrentGaze && (now - lastDodgeAt) >= timings.hoverDodgeCooldown {
            let flipped = hoverDirection == 1 ? -1 : 1
            runIdleDodge(side: flipped, now: now, autoSettle: false)
        }
    }

    func hoverEnded() {
        guard isHovering else {
            return
        }
        isHovering = false
        guard motionEnabled, !effectiveFocused, !watchState.revealed else {
            return
        }
        scheduleSettleToNeutral(after: timings.hoverSettleDelay)
    }

    func poked(offsetX: CGFloat) {
        guard motionEnabled else {
            return
        }
        completedIdleCycles = 0
        let now = nowProvider()
        let preferredSide = offsetX >= 0 ? -1 : 1

        if effectiveFocused || watchState.revealed {
            guard !watchState.revealed else {
                return
            }
            let side = (isLookingAway && awaySide == preferredSide) ? -preferredSide : preferredSide
            hoverDirection = side
            lastDodgeAt = now
            triggerLookAway(forcedSide: side)
            return
        }

        cancelIdleAndSettle()
        let side = (isLookingAway && hoverDirection == preferredSide) ? -preferredSide : preferredSide
        runIdleDodge(side: side, now: now, autoSettle: true)
    }

    func triggerLookAway(forcedSide: Int? = nil) {
        guard motionEnabled, effectiveFocused, !watchState.revealed else {
            return
        }
        cancelWatchTimers()

        let wasAlreadyAway = isLookingAway
        isLookingAway = true
        isPeeking = false
        dodgeCount += 1

        let nextSide: Int
        if let forcedSide {
            nextSide = forcedSide < 0 ? -1 : 1
        } else if wasAlreadyAway {
            nextSide = awaySide == 1 ? -1 : 1
        } else {
            nextSide = ShieldFacePose.peek(characterCount: watchState.characterCount).eyeOffset.width >= 0 ? -1 : 1
        }
        awaySide = nextSide
        hoverDirection = nextSide
        lastDodgeAt = nowProvider()

        let targetPose = ShieldFacePose.dodge(side: nextSide, variantIndex: dodgeCount)
        withAnimation(.spring(response: 0.24, dampingFraction: 0.72)) {
            pose = targetPose
        }

        sequenceTask = Task { @MainActor [weak self] in
            guard let self else { return }
            guard await self.sleepOrCancel(self.timings.blinkLeadDelay) else { return }
            guard await self.performBlink(on: targetPose) else { return }
            if !wasAlreadyAway {
                guard await self.sleepOrCancel(self.timings.blinkPauseDuration) else { return }
                guard await self.performBlink(on: targetPose) else { return }
            }
            self.scheduleWanderAway()
        }
    }

    private func applyFocusedState(justFocused: Bool, forceRefresh: Bool) {
        if watchState.revealed {
            cancelWatchTimers()
            isPeeking = false
            isLookingAway = true
            previousLength = watchState.characterCount
            previousRevealed = true
            let shy = ShieldFacePose.shyRevealed(characterCount: watchState.characterCount)
            withAnimation(.spring(response: 0.24, dampingFraction: 0.78)) {
                pose = shy
            }
            return
        }

        let lengthChanged = watchState.characterCount != previousLength
        let justHidden = previousRevealed && !watchState.revealed
        previousLength = watchState.characterCount
        previousRevealed = false

        if isLookingAway && !lengthChanged && !justFocused && !justHidden && !forceRefresh {
            return
        }

        cancelWatchTimers()
        isLookingAway = false
        isPeeking = true

        if lengthChanged {
            let bobPose = ShieldFacePose.peek(characterCount: watchState.characterCount, bobbed: true)
            withAnimation(.spring(response: 0.16, dampingFraction: 0.82)) {
                pose = bobPose
            }
            sequenceTask = Task { @MainActor [weak self] in
                guard let self else { return }
                guard await self.sleepOrCancel(self.timings.bobReleaseDelay) else { return }
                guard self.effectiveFocused, self.isPeeking, !self.watchState.revealed else { return }
                let settledPeek = ShieldFacePose.peek(characterCount: self.watchState.characterCount, bobbed: false)
                withAnimation(.spring(response: 0.24, dampingFraction: 0.68)) {
                    self.pose = settledPeek
                }
            }
        } else {
            let peekPose = ShieldFacePose.peek(characterCount: watchState.characterCount, bobbed: false)
            withAnimation(.spring(response: 0.22, dampingFraction: 0.84)) {
                pose = peekPose
            }
        }

        let delay = lengthChanged ? timings.stopTypingDelay : timings.focusIdleDelay
        pauseTask = Task { @MainActor [weak self] in
            guard let self else { return }
            guard await self.sleepOrCancel(delay) else { return }
            if self.effectiveFocused && !self.watchState.revealed {
                self.triggerLookAway()
            }
        }
    }

    private func scheduleUnfocusCommit() {
        guard unfocusTask == nil else {
            return
        }
        unfocusTask = Task { @MainActor [weak self] in
            guard let self else { return }
            guard await self.sleepOrCancel(self.timings.unfocusGraceDelay) else { return }
            guard !self.watchState.isFocused, self.effectiveFocused else { return }

            let wasLookingAway = self.isLookingAway
            let hadTyped = self.previousLength > 0
            let wasRevealed = self.previousRevealed
            let lastCount = self.previousLength

            self.effectiveFocused = false
            self.previousLength = self.watchState.characterCount
            self.previousRevealed = self.watchState.revealed
            self.cancelWatchTimers()
            self.isPeeking = false
            self.isLookingAway = false

            if !wasLookingAway && hadTyped && !wasRevealed {
                self.dodgeCount += 1
                let away: Int = ShieldFacePose.peek(characterCount: lastCount).eyeOffset.width >= 0 ? -1 : 1
                let dodgePose = ShieldFacePose.dodge(side: away, variantIndex: self.dodgeCount)
                withAnimation(.spring(response: 0.24, dampingFraction: 0.72)) {
                    self.pose = dodgePose
                }
                self.sequenceTask = Task { @MainActor [weak self] in
                    guard let self else { return }
                    guard await self.sleepOrCancel(.milliseconds(140)) else { return }
                    guard await self.performBlink(on: dodgePose) else { return }
                    guard await self.sleepOrCancel(.milliseconds(140)) else { return }
                    guard !self.effectiveFocused, !self.isHovering else { return }
                    withAnimation(.spring(response: 0.34, dampingFraction: 0.86)) {
                        self.pose = .neutral
                    }
                    self.startIdleIfNeeded()
                }
            } else if !self.isHovering {
                withAnimation(.spring(response: 0.34, dampingFraction: 0.88)) {
                    self.pose = .neutral
                }
                self.startIdleIfNeeded()
            }
        }
    }

    private func scheduleWanderAway() {
        wanderTask?.cancel()
        wanderTask = Task { @MainActor [weak self] in
            guard let self else { return }
            guard await self.sleepOrCancel(self.timings.wanderAwayDelay) else { return }
            if self.effectiveFocused && !self.watchState.revealed && self.isLookingAway {
                self.triggerLookAway()
            }
        }
    }

    private func runIdleDodge(side: Int, now: TimeInterval, autoSettle: Bool) {
        sequenceTask?.cancel()
        settleTask?.cancel()
        hoverDirection = side
        lastDodgeAt = now
        dodgeCount += 1
        isLookingAway = true
        isPeeking = false

        let dodgePose = ShieldFacePose.dodge(side: side, variantIndex: dodgeCount)
        withAnimation(.spring(response: 0.24, dampingFraction: 0.72)) {
            pose = dodgePose
        }
        sequenceTask = Task { @MainActor [weak self] in
            guard let self else { return }
            guard await self.sleepOrCancel(.milliseconds(140)) else { return }
            guard await self.performBlink(on: dodgePose) else { return }
            if autoSettle {
                self.scheduleSettleToNeutral(after: self.timings.tapSettleDelay)
            }
        }
    }

    private func scheduleSettleToNeutral(after delay: Duration) {
        settleTask?.cancel()
        settleTask = Task { @MainActor [weak self] in
            guard let self else { return }
            guard await self.sleepOrCancel(delay) else { return }
            guard !self.isHovering, !self.effectiveFocused, self.motionEnabled else { return }
            self.isLookingAway = false
            withAnimation(.spring(response: 0.34, dampingFraction: 0.86)) {
                self.pose = .neutral
            }
            guard await self.sleepOrCancel(.milliseconds(240)) else { return }
            guard !self.isHovering, !self.effectiveFocused, self.motionEnabled else { return }
            guard await self.performBlink(on: .neutral) else { return }
            self.startIdleIfNeeded()
        }
    }

    private func startIdleIfNeeded() {
        guard motionEnabled,
              idleEnabled,
              !effectiveFocused,
              !isHovering,
              idleTask == nil,
              completedIdleCycles < Self.maxIdleCycles else {
            return
        }
        let taskID = UUID()
        activeIdleTaskID = taskID
        idleTask = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.activeIdleTaskID == taskID {
                    self.idleTask = nil
                }
            }
            let delays: [Duration] = [.milliseconds(2400), .milliseconds(3200), .milliseconds(3400)]
            while !Task.isCancelled && self.completedIdleCycles < Self.maxIdleCycles {
                let delay = delays[self.idleStepIndex % delays.count]
                guard await self.sleepOrCancel(delay) else { return }
                guard !self.effectiveFocused, !self.isHovering, self.motionEnabled else { return }

                let step = self.idleStepIndex % 3
                self.idleStepIndex += 1
                self.completedIdleCycles += 1

                if step == 0 {
                    guard await self.performIdleGlance(leftFirst: true) else { return }
                } else if step == 1 {
                    guard await self.performIdleGlance(leftFirst: false) else { return }
                } else {
                    guard await self.performBlink(on: .neutral) else { return }
                }
            }
        }
    }

    private func performIdleGlance(leftFirst: Bool) async -> Bool {
        let first = ShieldFacePose.glance(
            eyeX: leftFirst ? -52 : 52,
            eyeY: leftFirst ? -10 : 8,
            tilt: leftFirst ? -2.0 : 2.0
        )
        let second = ShieldFacePose.glance(
            eyeX: leftFirst ? 54 : -48,
            eyeY: leftFirst ? -10 : -16,
            tilt: leftFirst ? 2.2 : -1.8
        )

        withAnimation(.spring(response: 0.34, dampingFraction: 0.78)) {
            pose = first
        }
        guard await sleepOrCancel(.milliseconds(700)) else { return false }

        withAnimation(.spring(response: 0.36, dampingFraction: 0.78)) {
            pose = second
        }
        guard await sleepOrCancel(.milliseconds(760)) else { return false }

        withAnimation(.spring(response: 0.30, dampingFraction: 0.86)) {
            pose = .neutral
        }
        guard await sleepOrCancel(.milliseconds(420)) else { return false }

        return await performBlink(on: .neutral)
    }

    private func performBlink(on basePose: ShieldFacePose) async -> Bool {
        withAnimation(.easeIn(duration: 0.08)) {
            pose = basePose.withEyesClosed(true)
        }
        guard await sleepOrCancel(timings.blinkCloseDuration) else {
            return false
        }
        withAnimation(.easeOut(duration: 0.11)) {
            pose = basePose.withEyesClosed(false)
        }
        return await sleepOrCancel(timings.blinkOpenDuration)
    }

    private func cancelWatchTimers() {
        pauseTask?.cancel()
        pauseTask = nil
        wanderTask?.cancel()
        wanderTask = nil
        sequenceTask?.cancel()
        sequenceTask = nil
    }

    private func cancelIdleAndSettle() {
        activeIdleTaskID = nil
        idleTask?.cancel()
        idleTask = nil
        settleTask?.cancel()
        settleTask = nil
    }

    private func cancelAllTasks() {
        cancelWatchTimers()
        cancelIdleAndSettle()
        unfocusTask?.cancel()
        unfocusTask = nil
    }

    private func sleepOrCancel(_ duration: Duration) async -> Bool {
        try? await Task.sleep(for: duration)
        return !Task.isCancelled
    }
}

struct KeBenVectorMark: View {
    let strokeColor: Color
    var animated: Bool = false
    var externalPose: ShieldFacePose? = nil
    var strokeScale: CGFloat = 0.044
    var minimumLineWidth: CGFloat = 1.8
    var restartTrigger: Int = 0

    var body: some View {
        if !animated && externalPose == nil {
            StaticKeBenVectorMark(
                strokeColor: strokeColor,
                strokeScale: strokeScale,
                minimumLineWidth: minimumLineWidth
            )
        } else {
            AnimatedKeBenVectorMark(
                strokeColor: strokeColor,
                animated: animated,
                externalPose: externalPose,
                strokeScale: strokeScale,
                minimumLineWidth: minimumLineWidth,
                restartTrigger: restartTrigger
            )
        }
    }
}

private enum ShieldVectorUnitPaths {
    static let outline: Path = {
        var path = Path()
        path.move(to: CGPoint(x: 512, y: 188))
        path.addQuadCurve(to: CGPoint(x: 650, y: 286), control: CGPoint(x: 581, y: 293))
        path.addQuadCurve(to: CGPoint(x: 799, y: 234), control: CGPoint(x: 730, y: 293))
        path.addCurve(to: CGPoint(x: 776, y: 496), control1: CGPoint(x: 799, y: 339), control2: CGPoint(x: 793, y: 417))
        path.addCurve(to: CGPoint(x: 512, y: 850), control1: CGPoint(x: 742, y: 653), control2: CGPoint(x: 615, y: 771))
        path.addCurve(to: CGPoint(x: 248, y: 496), control1: CGPoint(x: 409, y: 771), control2: CGPoint(x: 282, y: 653))
        path.addCurve(to: CGPoint(x: 225, y: 234), control1: CGPoint(x: 231, y: 417), control2: CGPoint(x: 225, y: 339))
        path.addQuadCurve(to: CGPoint(x: 374, y: 286), control: CGPoint(x: 294, y: 293))
        path.addQuadCurve(to: CGPoint(x: 512, y: 188), control: CGPoint(x: 443, y: 293))
        path.closeSubpath()
        return path
    }()

    static let openEyes: Path = {
        var path = Path()
        let zeroRect = CGRect(x: 369, y: 398, width: 86, height: 136)
        path.addRoundedRect(in: zeroRect, cornerSize: CGSize(width: 43, height: 43))
        path.move(to: CGPoint(x: 567, y: 431))
        path.addLine(to: CGPoint(x: 608, y: 398))
        path.addLine(to: CGPoint(x: 608, y: 534))
        return path
    }()

    static let closedEyes: Path = {
        var path = Path()
        path.move(to: CGPoint(x: 368, y: 462))
        path.addQuadCurve(to: CGPoint(x: 456, y: 462), control: CGPoint(x: 412, y: 498))
        path.move(to: CGPoint(x: 568, y: 462))
        path.addQuadCurve(to: CGPoint(x: 656, y: 462), control: CGPoint(x: 612, y: 498))
        return path
    }()

    static let staticCombined: Path = {
        var combined = outline
        combined.addPath(openEyes)
        combined.addPath(smile(curve: 1))
        return combined
    }()

    static func smile(curve: CGFloat) -> Path {
        var path = Path()
        let edge = 644 - 35 * curve
        path.move(to: CGPoint(x: 394, y: edge))
        path.addQuadCurve(to: CGPoint(x: 630, y: edge), control: CGPoint(x: 512, y: 644 + 83 * curve))
        return path
    }
}

private struct StaticKeBenVectorMark: View {
    let strokeColor: Color
    let strokeScale: CGFloat
    let minimumLineWidth: CGFloat

    var body: some View {
        Canvas { context, size in
            let side = min(size.width, size.height)
            let unitScale = side / 1024.0
            let originX = (size.width - side) * 0.5
            let originY = (size.height - side) * 0.5
            let line = max(minimumLineWidth, side * strokeScale)
            let outline = StrokeStyle(lineWidth: line, lineCap: .round, lineJoin: .round)
            let transform = CGAffineTransform(translationX: originX, y: originY)
                .scaledBy(x: unitScale, y: unitScale)
            context.stroke(
                ShieldVectorUnitPaths.staticCombined.applying(transform),
                with: .color(strokeColor),
                style: outline
            )
        }
    }
}

private struct AnimatedShieldMarkCanvas: View, Animatable {
    let strokeColor: Color
    let strokeScale: CGFloat
    let minimumLineWidth: CGFloat
    var eyeOffsetX: CGFloat
    var eyeOffsetY: CGFloat
    var eyeScaleX: CGFloat
    var eyeScaleY: CGFloat
    var smileOffsetX: CGFloat
    var smileOffsetY: CGFloat
    var smileScaleX: CGFloat
    var smileScaleY: CGFloat
    var smileCurve: CGFloat
    var bodyOffsetX: CGFloat
    var bodyOffsetY: CGFloat
    var bodyTiltDegrees: Double

    init(
        strokeColor: Color,
        strokeScale: CGFloat,
        minimumLineWidth: CGFloat,
        pose: ShieldFacePose
    ) {
        self.strokeColor = strokeColor
        self.strokeScale = strokeScale
        self.minimumLineWidth = minimumLineWidth
        self.eyeOffsetX = pose.eyeOffset.width
        self.eyeOffsetY = pose.eyeOffset.height
        self.eyeScaleX = pose.eyeScaleX
        self.eyeScaleY = pose.eyeScaleY
        self.smileOffsetX = pose.smileOffset.width
        self.smileOffsetY = pose.smileOffset.height
        self.smileScaleX = pose.smileScaleX
        self.smileScaleY = pose.smileScaleY
        self.smileCurve = pose.smileCurve
        self.bodyOffsetX = pose.bodyOffset.width
        self.bodyOffsetY = pose.bodyOffset.height
        self.bodyTiltDegrees = pose.bodyTiltDegrees
    }

    nonisolated var animatableData: AnimatablePair<
        AnimatablePair<AnimatablePair<CGFloat, CGFloat>, AnimatablePair<CGFloat, CGFloat>>,
        AnimatablePair<
            AnimatablePair<AnimatablePair<CGFloat, CGFloat>, AnimatablePair<CGFloat, CGFloat>>,
            AnimatablePair<AnimatablePair<CGFloat, Double>, AnimatablePair<CGFloat, CGFloat>>
        >
    > {
        get {
            AnimatablePair(
                AnimatablePair(
                    AnimatablePair(eyeOffsetX, eyeOffsetY),
                    AnimatablePair(eyeScaleX, eyeScaleY)
                ),
                AnimatablePair(
                    AnimatablePair(
                        AnimatablePair(smileOffsetX, smileOffsetY),
                        AnimatablePair(smileScaleX, smileScaleY)
                    ),
                    AnimatablePair(
                        AnimatablePair(smileCurve, bodyTiltDegrees),
                        AnimatablePair(bodyOffsetX, bodyOffsetY)
                    )
                )
            )
        }
        set {
            eyeOffsetX = newValue.first.first.first
            eyeOffsetY = newValue.first.first.second
            eyeScaleX = newValue.first.second.first
            eyeScaleY = newValue.first.second.second
            smileOffsetX = newValue.second.first.first.first
            smileOffsetY = newValue.second.first.first.second
            smileScaleX = newValue.second.first.second.first
            smileScaleY = newValue.second.first.second.second
            smileCurve = newValue.second.second.first.first
            bodyTiltDegrees = newValue.second.second.first.second
            bodyOffsetX = newValue.second.second.second.first
            bodyOffsetY = newValue.second.second.second.second
        }
    }

    var body: some View {
        Canvas { context, size in
            let side = min(size.width, size.height)
            guard side > 0 else { return }
            let unitScale = side / 1024.0
            let originX = (size.width - side) * 0.5
            let originY = (size.height - side) * 0.5
            let line = max(minimumLineWidth, side * strokeScale)
            let strokeStyle = StrokeStyle(lineWidth: line, lineCap: .round, lineJoin: .round)

            var bodyContext = context
            bodyContext.translateBy(x: bodyOffsetX * side, y: bodyOffsetY * side)
            let pivotX = originX + 0.5 * side
            let pivotY = originY + 0.508 * side
            bodyContext.translateBy(x: pivotX, y: pivotY)
            bodyContext.rotate(by: .degrees(bodyTiltDegrees))
            bodyContext.translateBy(x: -pivotX, y: -pivotY)

            let baseTransform = CGAffineTransform(translationX: originX, y: originY)
                .scaledBy(x: unitScale, y: unitScale)
            bodyContext.stroke(
                ShieldVectorUnitPaths.outline.applying(baseTransform),
                with: .color(strokeColor),
                style: strokeStyle
            )

            let closedProgress = min(max((1.0 - eyeScaleY) / 0.88, 0.0), 1.0)
            let openOpacity = max(0.0, 1.0 - closedProgress * 1.55)
            let openScaleY = max(0.36, eyeScaleY)
            let closedOpacity = min(1.0, max(0.0, (closedProgress - 0.30) / 0.55))
            let closedScaleX = 0.94 + 0.06 * closedProgress
            let closedScaleY = 0.55 + 0.45 * closedProgress
            let eyeAnchorX: CGFloat = 512.0
            let eyeAnchorY: CGFloat = 464.896

            if openOpacity > 0.001 {
                let openTransform = Self.unitToCanvasTransform(
                    originX: originX,
                    originY: originY,
                    unitScale: unitScale,
                    anchorUnitX: eyeAnchorX,
                    anchorUnitY: eyeAnchorY,
                    scaleX: eyeScaleX,
                    scaleY: openScaleY,
                    offsetX: eyeOffsetX * side,
                    offsetY: eyeOffsetY * side
                )
                var openContext = bodyContext
                openContext.opacity = openOpacity
                openContext.stroke(
                    ShieldVectorUnitPaths.openEyes.applying(openTransform),
                    with: .color(strokeColor),
                    style: strokeStyle
                )
            }

            if closedOpacity > 0.001 {
                let closedTransform = Self.unitToCanvasTransform(
                    originX: originX,
                    originY: originY,
                    unitScale: unitScale,
                    anchorUnitX: eyeAnchorX,
                    anchorUnitY: eyeAnchorY,
                    scaleX: closedScaleX,
                    scaleY: closedScaleY,
                    offsetX: eyeOffsetX * side,
                    offsetY: eyeOffsetY * side
                )
                var closedContext = bodyContext
                closedContext.opacity = closedOpacity
                closedContext.stroke(
                    ShieldVectorUnitPaths.closedEyes.applying(closedTransform),
                    with: .color(strokeColor),
                    style: strokeStyle
                )
            }

            let smileTransform = Self.unitToCanvasTransform(
                originX: originX,
                originY: originY,
                unitScale: unitScale,
                anchorUnitX: 512.0,
                anchorUnitY: 652.288,
                scaleX: smileScaleX,
                scaleY: smileScaleY,
                offsetX: smileOffsetX * side,
                offsetY: smileOffsetY * side
            )
            bodyContext.stroke(
                ShieldVectorUnitPaths.smile(curve: smileCurve).applying(smileTransform),
                with: .color(strokeColor),
                style: strokeStyle
            )
        }
    }

    private static func unitToCanvasTransform(
        originX: CGFloat,
        originY: CGFloat,
        unitScale: CGFloat,
        anchorUnitX: CGFloat,
        anchorUnitY: CGFloat,
        scaleX: CGFloat,
        scaleY: CGFloat,
        offsetX: CGFloat,
        offsetY: CGFloat
    ) -> CGAffineTransform {
        let destX = originX + anchorUnitX * unitScale + offsetX
        let destY = originY + anchorUnitY * unitScale + offsetY
        return CGAffineTransform(translationX: destX, y: destY)
            .scaledBy(x: scaleX * unitScale, y: scaleY * unitScale)
            .translatedBy(x: -anchorUnitX, y: -anchorUnitY)
    }
}

private struct AnimatedKeBenVectorMark: View {
    private struct IdleAnimationKey: Equatable {
        let active: Bool
        let trigger: Int
    }

    let strokeColor: Color
    let animated: Bool
    let externalPose: ShieldFacePose?
    let strokeScale: CGFloat
    let minimumLineWidth: CGFloat
    let restartTrigger: Int

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @State private var idlePose: ShieldFacePose = .neutral

    private var shouldAnimateIdle: Bool {
        externalPose == nil && animated && !reduceMotion && scenePhase == .active
    }

    private var activePose: ShieldFacePose {
        externalPose ?? idlePose
    }

    var body: some View {
        AnimatedShieldMarkCanvas(
            strokeColor: strokeColor,
            strokeScale: strokeScale,
            minimumLineWidth: minimumLineWidth,
            pose: activePose
        )
        .task(id: IdleAnimationKey(active: shouldAnimateIdle, trigger: restartTrigger)) {
            idlePose = .neutral
            guard shouldAnimateIdle else {
                return
            }
            for _ in 0..<3 {
                guard !Task.isCancelled else { return }
                guard await sleepOrCancel(.seconds(1.2)) else { return }
                look(to: .glance(eyeX: -57, eyeY: -10, tilt: -2.0), response: 0.34)
                guard await sleepOrCancel(.milliseconds(850)) else { return }
                look(to: .glance(eyeX: 59, eyeY: -10, tilt: 2.2), response: 0.38)
                guard await sleepOrCancel(.milliseconds(950)) else { return }
                look(to: .neutral, response: 0.32)
                guard await sleepOrCancel(.milliseconds(500)) else { return }
                guard await performBlink() else { return }

                guard await sleepOrCancel(.seconds(1.8)) else { return }
                look(to: .glance(eyeX: 57, eyeY: 8, tilt: 2.0), response: 0.34)
                guard await sleepOrCancel(.milliseconds(750)) else { return }
                look(to: .glance(eyeX: -53, eyeY: -18, tilt: -1.8), response: 0.38)
                guard await sleepOrCancel(.milliseconds(850)) else { return }
                look(to: .neutral, response: 0.32)
                guard await sleepOrCancel(.milliseconds(400)) else { return }
                guard await performBlink() else { return }

                guard await sleepOrCancel(.seconds(2.2)) else { return }
                guard await performBlink() else { return }
            }
        }
    }

    private func look(to target: ShieldFacePose, response: Double) {
        withAnimation(.spring(response: response, dampingFraction: 0.78)) {
            idlePose = target
        }
    }

    private func performBlink() async -> Bool {
        withAnimation(.easeIn(duration: 0.09)) {
            idlePose = idlePose.withEyesClosed(true)
        }
        guard await sleepOrCancel(.milliseconds(110)) else {
            return false
        }
        withAnimation(.easeOut(duration: 0.12)) {
            idlePose = idlePose.withEyesClosed(false)
        }
        return true
    }

    private func sleepOrCancel(_ duration: Duration) async -> Bool {
        try? await Task.sleep(for: duration)
        return !Task.isCancelled
    }
}

struct ShieldOutlineShape: Shape {
    func path(in rect: CGRect) -> Path {
        let s = min(rect.width, rect.height)
        let ox = rect.midX - s * 0.5
        let oy = rect.midY - s * 0.5
        func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
            CGPoint(x: ox + (x / 1024.0) * s, y: oy + (y / 1024.0) * s)
        }

        var path = Path()
        path.move(to: pt(512, 188))
        path.addQuadCurve(to: pt(650, 286), control: pt(581, 293))
        path.addQuadCurve(to: pt(799, 234), control: pt(730, 293))
        path.addCurve(to: pt(776, 496), control1: pt(799, 339), control2: pt(793, 417))
        path.addCurve(to: pt(512, 850), control1: pt(742, 653), control2: pt(615, 771))
        path.addCurve(to: pt(248, 496), control1: pt(409, 771), control2: pt(282, 653))
        path.addCurve(to: pt(225, 234), control1: pt(231, 417), control2: pt(225, 339))
        path.addQuadCurve(to: pt(374, 286), control: pt(294, 293))
        path.addQuadCurve(to: pt(512, 188), control: pt(443, 293))
        path.closeSubpath()
        return path
    }
}

struct ShieldEyesShape: Shape {
    func path(in rect: CGRect) -> Path {
        let s = min(rect.width, rect.height)
        let ox = rect.midX - s * 0.5
        let oy = rect.midY - s * 0.5
        func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
            CGPoint(x: ox + (x / 1024.0) * s, y: oy + (y / 1024.0) * s)
        }

        var path = Path()
        let zeroRect = CGRect(
            x: ox + (369.0 / 1024.0) * s,
            y: oy + (398.0 / 1024.0) * s,
            width: (86.0 / 1024.0) * s,
            height: (136.0 / 1024.0) * s
        )
        path.addRoundedRect(in: zeroRect, cornerSize: CGSize(width: zeroRect.width * 0.5, height: zeroRect.width * 0.5))

        path.move(to: pt(567, 431))
        path.addLine(to: pt(608, 398))
        path.addLine(to: pt(608, 534))
        return path
    }
}

struct ShieldSmileShape: Shape {
    var curve: CGFloat = 1

    var animatableData: CGFloat {
        get { curve }
        set { curve = newValue }
    }

    func path(in rect: CGRect) -> Path {
        let s = min(rect.width, rect.height)
        let ox = rect.midX - s * 0.5
        let oy = rect.midY - s * 0.5
        func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
            CGPoint(x: ox + (x / 1024.0) * s, y: oy + (y / 1024.0) * s)
        }

        var path = Path()
        let edge = 644 - 35 * curve
        path.move(to: pt(394, edge))
        path.addQuadCurve(to: pt(630, edge), control: pt(512, 644 + 83 * curve))
        return path
    }
}
