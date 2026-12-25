import QuartzCore
import SwiftUI
import UIKit

private struct IntroRingAccentDot {
    let ringFactor: Double
    let angleRadians: Double
    let radiusPt: Double
    let delay: Double
    let phase: Double
}

private let introRingAccentDots: [IntroRingAccentDot] = [
    IntroRingAccentDot(ringFactor: 1.62, angleRadians: 208.0 * .pi / 180.0, radiusPt: 3.1, delay: 0.14, phase: 0.4),
    IntroRingAccentDot(ringFactor: 1.28, angleRadians: 236.0 * .pi / 180.0, radiusPt: 3.7, delay: 0.08, phase: 1.9),
    IntroRingAccentDot(ringFactor: 1.28, angleRadians: 304.0 * .pi / 180.0, radiusPt: 3.7, delay: 0.08, phase: 3.6),
    IntroRingAccentDot(ringFactor: 1.62, angleRadians: 332.0 * .pi / 180.0, radiusPt: 3.1, delay: 0.14, phase: 5.1)
]

private let ringRevealStart = 0.82

private func smoothStep(_ edge0: Double, _ edge1: Double, _ value: Double) -> Double {
    guard edge1 > edge0 else {
        return value >= edge1 ? 1.0 : 0.0
    }
    let ratio = min(max((value - edge0) / (edge1 - edge0), 0.0), 1.0)
    return ratio * ratio * (3.0 - 2.0 * ratio)
}

private func badgeCenterY(height: CGFloat, progress: Double) -> CGFloat {
    height * (1.03 - 0.72 * progress)
}

private func badgeRadius(span: CGFloat, progress: Double) -> CGFloat {
    span * (0.58 - 0.455 * smoothStep(0.20, 0.98, progress))
}

private func badgeTopY(height: CGFloat, span: CGFloat, progress: Double) -> CGFloat {
    badgeCenterY(height: height, progress: progress) - max(22, badgeRadius(span: span, progress: progress))
}

private func liftProgress(at edgeY: CGFloat, height: CGFloat, span: CGFloat) -> Double {
    if edgeY >= badgeTopY(height: height, span: span, progress: 0) { return 0 }
    if edgeY <= badgeTopY(height: height, span: span, progress: 1) { return 1 }

    var lower = 0.0
    var upper = 1.0
    for _ in 0..<12 {
        let middle = (lower + upper) * 0.5
        if badgeTopY(height: height, span: span, progress: middle) > edgeY {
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
        let frameTimestamp = link.targetTimestamp > 0 ? link.targetTimestamp : link.timestamp
        let nominalDeltaSeconds = link.targetTimestamp > link.timestamp
            ? (link.targetTimestamp - link.timestamp)
            : (1.0 / 120.0)
        onTick?(link, frameTimestamp, min(max(nominalDeltaSeconds, 1.0 / 240.0), 1.0 / 30.0))
    }
}

private struct IntroMotionFrame: Equatable {
    var progress = 0.0
    var ringsReveal = 0.0
    var innerGlowIntensity = 0.62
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
            ringsReveal: Float(ringsReveal),
            innerGlowIntensity: Float(innerGlowIntensity),
            offsetX: Float(offset.x),
            offsetY: Float(offset.y),
            apexBounce: Float(domeApexOffset),
            rippleOffset: Float(domeRippleOffset),
            waveCenterNorm: Float(domeWaveCenterNorm)
        )
    }
}

enum IntroMotionFrameRatePolicy {
    private static let activeFrameRateRange = CAFrameRateRange(minimum: 80, maximum: 120, preferred: 120)
    private static let gentleDriftFrameRateRange = CAFrameRateRange(minimum: 30, maximum: 60, preferred: 60)
    private static let constrainedActiveFrameRateRange = CAFrameRateRange(minimum: 30, maximum: 60, preferred: 60)
    private static let criticalActiveFrameRateRange = CAFrameRateRange(minimum: 24, maximum: 30, preferred: 30)
    private static let constrainedGentleDriftFrameRateRange = CAFrameRateRange(minimum: 24, maximum: 30, preferred: 30)

    static func preferredRange(
        gentleDrift: Bool,
        isLowPowerModeEnabled: Bool,
        thermalState: ProcessInfo.ThermalState
    ) -> CAFrameRateRange {
        if thermalState == .critical {
            return gentleDrift ? constrainedGentleDriftFrameRateRange : criticalActiveFrameRateRange
        }
        if isLowPowerModeEnabled || thermalState == .serious {
            return gentleDrift ? constrainedGentleDriftFrameRateRange : constrainedActiveFrameRateRange
        }
        return gentleDrift ? gentleDriftFrameRateRange : activeFrameRateRange
    }
}

@MainActor
@Observable
private final class IntroMotionController {
    private(set) var progress = 0.0
    private(set) var actionRevealProgress = 0.0
    private(set) var showsActions = false
    private(set) var ringsReveal = 0.0
    private(set) var innerGlowIntensity = 0.62
    private(set) var offset: CGPoint = .zero
    private(set) var driftTime = 0.0
    private(set) var emblemTapCount = 0
    private(set) var domeApexOffset: CGFloat = 0
    private(set) var domeRippleOffset: CGFloat = 0
    private(set) var domeWaveCenterNorm = 0.0
    @ObservationIgnored private var publishesFallbackDomeFields = true
    @ObservationIgnored private var currentFrame = IntroMotionFrame()
    @ObservationIgnored private var domeOscillator = ParabolicDampedOscillator()
    @ObservationIgnored var onFrameCommitted: ((IntroMotionFrame) -> Void)?
    @ObservationIgnored private var isSettled = true
    @ObservationIgnored private var isActive = false

    var snapshotFrame: IntroMotionFrame { currentFrame }

    @ObservationIgnored private var targetProgress: Double = 0
    @ObservationIgnored private var pointerTargetProgress: Double = 0
    @ObservationIgnored private var pointerTargetOffset: CGPoint = .zero
    @ObservationIgnored private var progressVelocity: Double = 0
    @ObservationIgnored private var badgeVelocity: CGPoint = .zero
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
    @ObservationIgnored private var isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
    @ObservationIgnored private var thermalState = ProcessInfo.processInfo.thermalState
    @ObservationIgnored nonisolated(unsafe) private var displayLink: CADisplayLink?
    @ObservationIgnored private var proxy: DisplayLinkProxy?
    @ObservationIgnored nonisolated(unsafe) private var systemObserverTokens: [NSObjectProtocol] = []

    private static let hintBounceProgressCutoff = 0.14

    init() {
        let center = NotificationCenter.default
        let powerToken = center.addObserver(
            forName: .NSProcessInfoPowerStateDidChange,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.refreshPowerAndThermalBudget()
            }
        }
        let thermalToken = center.addObserver(
            forName: ProcessInfo.thermalStateDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.refreshPowerAndThermalBudget()
            }
        }
        systemObserverTokens = [powerToken, thermalToken]
    }

    private struct AdvanceMotionState {
        var isSpringOrRevealMoving = false
        var driftMoving = false

        var isMoving: Bool { isSpringOrRevealMoving || driftMoving }
        var isOnlyGentleDrift: Bool { !isSpringOrRevealMoving && driftMoving }
    }

    private struct UncheckedDisplayLink: @unchecked Sendable {
        let link: CADisplayLink
    }

    deinit {
        let tokens = systemObserverTokens
        for token in tokens {
            NotificationCenter.default.removeObserver(token)
        }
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
        case badge
    }

    private func effectiveFrameRateRange(gentleDrift: Bool) -> CAFrameRateRange {
        IntroMotionFrameRatePolicy.preferredRange(
            gentleDrift: gentleDrift,
            isLowPowerModeEnabled: isLowPowerModeEnabled,
            thermalState: thermalState
        )
    }

    private func refreshPowerAndThermalBudget() {
        isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
        thermalState = ProcessInfo.processInfo.thermalState
        displayLink?.preferredFrameRateRange = effectiveFrameRateRange(gentleDrift: isGentleDriftRate)
    }

    private func updatePreferredFrameRate(gentleDrift: Bool) {
        guard isGentleDriftRate != gentleDrift else { return }
        isGentleDriftRate = gentleDrift
        displayLink?.preferredFrameRateRange = effectiveFrameRateRange(gentleDrift: gentleDrift)
    }

    private func startDisplayLinkIfNeeded() {
        guard displayLink == nil, isActive, !reduceMotion else {
            return
        }
        isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
        thermalState = ProcessInfo.processInfo.thermalState
        let target = DisplayLinkProxy()
        target.onTick = { [weak self] link, now, nominalDeltaSeconds in
            guard let self else {
                link.invalidate()
                return
            }
            self.step(now: now, nominalDeltaSeconds: nominalDeltaSeconds)
        }
        let link = CADisplayLink(target: target, selector: #selector(DisplayLinkProxy.handleFrame(_:)))
        isGentleDriftRate = false
        link.preferredFrameRateRange = effectiveFrameRateRange(gentleDrift: false)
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
            refreshPowerAndThermalBudget()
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

    private func syncOscillator(into frame: inout IntroMotionFrame) {
        frame.domeApexOffset = CGFloat(domeOscillator.apexOffsetPt)
        frame.domeRippleOffset = CGFloat(domeOscillator.rippleOffsetPt)
        frame.domeWaveCenterNorm = domeOscillator.waveCenterNorm
    }

    func setPublishesFallbackDomeFields(_ publishes: Bool) {
        guard publishesFallbackDomeFields != publishes else { return }
        publishesFallbackDomeFields = publishes
        if publishes {
            innerGlowIntensity = currentFrame.innerGlowIntensity
            domeApexOffset = currentFrame.domeApexOffset
            domeRippleOffset = currentFrame.domeRippleOffset
            domeWaveCenterNorm = currentFrame.domeWaveCenterNorm
        } else {
            let desiredApexOffset = currentFrame.progress < Self.hintBounceProgressCutoff
                ? currentFrame.domeApexOffset
                : 0
            if domeApexOffset != desiredApexOffset {
                domeApexOffset = desiredApexOffset
            }
            if domeRippleOffset != 0 {
                domeRippleOffset = 0
            }
            if domeWaveCenterNorm != 0 {
                domeWaveCenterNorm = 0
            }
        }
    }

    private func commitFrame(_ next: IntroMotionFrame) {
        guard next != currentFrame else { return }
        currentFrame = next
        if progress != next.progress {
            progress = next.progress
        }
        let nextActionRevealProgress = next.progress >= 0.84 ? next.progress : 0.0
        if actionRevealProgress != nextActionRevealProgress {
            actionRevealProgress = nextActionRevealProgress
        }
        let nextShows = next.showsActions
        if showsActions != nextShows {
            showsActions = nextShows
        }
        if ringsReveal != next.ringsReveal {
            ringsReveal = next.ringsReveal
        }
        if offset != next.offset {
            offset = next.offset
        }
        if driftTime != next.driftTime {
            driftTime = next.driftTime
        }
        if publishesFallbackDomeFields {
            if innerGlowIntensity != next.innerGlowIntensity {
                innerGlowIntensity = next.innerGlowIntensity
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
        } else {
            let desiredApexOffset = next.progress < Self.hintBounceProgressCutoff
                ? next.domeApexOffset
                : 0
            if domeApexOffset != desiredApexOffset {
                domeApexOffset = desiredApexOffset
            }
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
            let badgeCenter = CGPoint(
                x: size.width * 0.5 + offset.x,
                y: badgeCenterY(height: size.height, progress: progress) + offset.y
            )
            let currentBadgeRadius = badgeRadius(span: span, progress: progress)
            let distanceToBadge = hypot(startLocation.x - badgeCenter.x, startLocation.y - badgeCenter.y)
            dragMode = (progress >= 0.90 && distanceToBadge <= max(currentBadgeRadius + 44, 88)) ? .badge : .lift
            if !reduceMotion && progress < 0.72 {
                domeOscillator.triggerTouchWave(centerNorm: touchCenterNorm)
            }
            dragStartProgress = progress
            dragStartOffset = offset
            pointerTargetProgress = progress
            pointerTargetOffset = offset
            progressVelocity = 0
            badgeVelocity = .zero
            lastDragTime = CACurrentMediaTime()
        }

        let now = CACurrentMediaTime()
        let rawDeltaSeconds = now - lastDragTime
        let deltaSeconds = max(0.001, min(0.025, rawDeltaSeconds))
        lastDragTime = now

        if dragMode == .lift {
            let span = min(size.width, size.height * 0.56)
            let targetY = badgeTopY(height: size.height, span: span, progress: dragStartProgress) + translation.height
            let progress = liftProgress(at: targetY, height: size.height, span: span)
            if rawDeltaSeconds >= 0.004 {
                let rawVelocity = min(max((progress - pointerTargetProgress) / deltaSeconds, -5.0), 5.0)
                let velocityBlend = 1.0 - exp(-deltaSeconds / 0.032)
                progressVelocity += (rawVelocity - progressVelocity) * velocityBlend
            }
            pointerTargetProgress = progress

            if progress == 0 || progress == 1 {
                let overshoot = targetY - badgeTopY(height: size.height, span: span, progress: progress)
                pointerTargetOffset = CGPoint(x: 0, y: rubberBand(overshoot, limit: progress == 1 ? 30 : 22))
            } else {
                pointerTargetOffset = .zero
            }
        } else {
            let rawX = dragStartOffset.x + translation.width
            let rawY = dragStartOffset.y + translation.height
            let nextX = rubberBand(rawX, limit: 76)
            let nextY = rubberBand(rawY, limit: 76)
            if rawDeltaSeconds >= 0.004 {
                let speedX = min(max((nextX - pointerTargetOffset.x) / deltaSeconds, -900), 900)
                let speedY = min(max((nextY - pointerTargetOffset.y) / deltaSeconds, -900), 900)
                let velocityBlend = 1.0 - exp(-deltaSeconds / 0.032)
                badgeVelocity.x += (speedX - badgeVelocity.x) * velocityBlend
                badgeVelocity.y += (speedY - badgeVelocity.y) * velocityBlend
            }
            pointerTargetOffset = CGPoint(x: nextX, y: nextY)
        }

        if currentFrame.ringsReveal > 0.004 {
            idleDriftLeft = max(idleDriftLeft, 0.4)
        }
        guard !reduceMotion else { return }
        if dragMode == .lift && pointerTargetProgress < 0.72 {
            domeOscillator.nudgeDragWave(progressVelocity: progressVelocity, centerNorm: touchCenterNorm)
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
            } else if mode == .badge {
                emblemTapCount += 1
                if !reduceMotion {
                    badgeVelocity.y = -210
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
            let travel = max(
                120,
                badgeTopY(height: size.height, span: span, progress: 0)
                    - badgeTopY(height: size.height, span: span, progress: 1)
            )
            let nativeProgressVelocity = min(max(Double(-velocity.height / travel), -5.0), 5.0)
            progressVelocity = abs(nativeProgressVelocity) > abs(progressVelocity * decay)
                ? nativeProgressVelocity
                : progressVelocity * decay
            let predictedPullDistance = -predicted.height
            let shouldOpenActions: Bool
            if dragStartProgress >= 0.90 {
                shouldOpenActions = pointerTargetProgress >= 0.68 && predicted.height < 220
            } else {
                shouldOpenActions = pointerTargetProgress >= 0.36 || predictedPullDistance > 160
            }
            pointerTargetOffset = .zero
            if !reduceMotion {
                if shouldOpenActions {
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
            settle(to: shouldOpenActions ? 1.0 : 0.0)
        } else {
            let dampFactor: CGFloat = 0.42
            let nativeVelocityX = min(max(velocity.width * dampFactor, -900), 900)
            let nativeVelocityY = min(max(velocity.height * dampFactor, -900), 900)
            badgeVelocity.x = abs(nativeVelocityX) > abs(badgeVelocity.x * decay) ? nativeVelocityX : badgeVelocity.x * decay
            badgeVelocity.y = abs(nativeVelocityY) > abs(badgeVelocity.y * decay) ? nativeVelocityY : badgeVelocity.y * decay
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
            next.ringsReveal = target >= 0.9 ? 1.0 : 0.0
            next.innerGlowIntensity = targetInnerGlowIntensity(at: target)
            domeOscillator.reset()
            syncOscillator(into: &next)
            progressVelocity = 0
            badgeVelocity = .zero
            commitFrame(next)
            sleepController()
            return
        }
        wake()
    }

    private func step(now: TimeInterval, nominalDeltaSeconds: TimeInterval) {
        let elapsed: TimeInterval
        if lastTick == 0 {
            elapsed = nominalDeltaSeconds
        } else {
            elapsed = min(0.05, now - lastTick)
        }
        guard elapsed > 0 else { return }
        lastTick = now

        let steps = isGentleDriftRate ? 1 : max(1, Int(ceil(elapsed * 120 - 0.001)))
        let stepSeconds = elapsed / Double(steps)
        var next = currentFrame
        var motion = AdvanceMotionState()
        for _ in 0..<steps {
            let stepMotion = advance(&next, by: stepSeconds)
            motion.isSpringOrRevealMoving = motion.isSpringOrRevealMoving || stepMotion.isSpringOrRevealMoving
            motion.driftMoving = stepMotion.driftMoving
        }
        commitFrame(next)
        if !motion.isMoving {
            sleepController()
        } else {
            updatePreferredFrameRate(gentleDrift: motion.isOnlyGentleDrift)
        }
    }

    private func advance(_ next: inout IntroMotionFrame, by stepSeconds: TimeInterval) -> AdvanceMotionState {
        var motion = AdvanceMotionState()

        if isDragging {
            let followBlend = 1.0 - exp(-stepSeconds / 0.024)
            let progressGap = pointerTargetProgress - next.progress
            if abs(progressGap) > 0.0002 {
                next.progress += progressGap * followBlend
                motion.isSpringOrRevealMoving = true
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
                motion.isSpringOrRevealMoving = true
            } else {
                next.offset = pointerTargetOffset
            }
        } else {
            let progressDelta = next.progress - targetProgress
            if abs(progressDelta) > 0.0004 || abs(progressVelocity) > 0.004 {
                let stiffness = 180.0
                let damping = 24.2
                let acceleration = -stiffness * progressDelta - damping * progressVelocity
                progressVelocity += acceleration * stepSeconds
                let nextProgress = next.progress + progressVelocity * stepSeconds
                if nextProgress >= 1.0 {
                    let excessVelocity = progressVelocity
                    next.progress = 1.0
                    progressVelocity = 0
                    if excessVelocity > 0.10 {
                        badgeVelocity.y = max(-220, badgeVelocity.y - CGFloat(excessVelocity * 56))
                        motion.isSpringOrRevealMoving = true
                    }
                } else if nextProgress <= 0.0 {
                    let impactVelocity = progressVelocity
                    next.progress = 0.0
                    progressVelocity = 0
                    if impactVelocity < -0.08 {
                        let apexImpact = min(max(-impactVelocity * 72.0, 55.0), 220.0)
                        let rippleImpact = min(max(impactVelocity * 58.0, -150.0), -52.0)
                        domeOscillator.impulse(
                            apexVelocityDeltaPt: apexImpact,
                            rippleVelocityDeltaPt: rippleImpact,
                            centerNorm: domeOscillator.waveCenterNorm
                        )
                        motion.isSpringOrRevealMoving = true
                    }
                } else {
                    next.progress = nextProgress
                    motion.isSpringOrRevealMoving = true
                }
            } else {
                next.progress = targetProgress
                progressVelocity = 0
            }

            if abs(next.offset.x) > 0.12
                || abs(badgeVelocity.x) > 1.0
                || abs(next.offset.y) > 0.12
                || abs(badgeVelocity.y) > 1.0 {
                let stiffness = 215.0
                let damping = 22.0
                let accelerationX = -stiffness * Double(next.offset.x) - damping * Double(badgeVelocity.x)
                let accelerationY = -stiffness * Double(next.offset.y) - damping * Double(badgeVelocity.y)
                badgeVelocity.x += accelerationX * stepSeconds
                badgeVelocity.y += accelerationY * stepSeconds
                next.offset = CGPoint(
                    x: next.offset.x + badgeVelocity.x * stepSeconds,
                    y: next.offset.y + badgeVelocity.y * stepSeconds
                )
                motion.isSpringOrRevealMoving = true
            } else {
                next.offset = .zero
                badgeVelocity = .zero
            }
        }

        if !isDragging && next.progress >= 0.90 && targetProgress >= 0.90 {
            domeOscillator.reset()
        } else if domeOscillator.step(deltaSeconds: stepSeconds) {
            motion.isSpringOrRevealMoving = true
        }
        syncOscillator(into: &next)

        let appearance = advanceAppearance(&next, by: stepSeconds)
        motion.isSpringOrRevealMoving = motion.isSpringOrRevealMoving || appearance.isSpringOrRevealMoving
        motion.driftMoving = appearance.driftMoving
        return motion
    }

    private func advanceAppearance(_ next: inout IntroMotionFrame, by stepSeconds: TimeInterval) -> AdvanceMotionState {
        var motion = AdvanceMotionState()
        if next.progress >= 0.84 {
            if next.ringsReveal < 1.0 {
                let gap = 1.0 - next.ringsReveal
                next.ringsReveal = min(1.0, next.ringsReveal + max(stepSeconds * 1.4, gap * (1.0 - exp(-stepSeconds / 0.18))))
                if gap < 0.004 {
                    next.ringsReveal = 1.0
                } else {
                    motion.isSpringOrRevealMoving = true
                }
                idleDriftLeft = max(idleDriftLeft, 0.4)
            }
        } else if next.ringsReveal > 0.0 {
            next.ringsReveal = max(0.0, next.ringsReveal - stepSeconds / 0.36)
            motion.isSpringOrRevealMoving = true
        }

        if !isDragging, next.ringsReveal > 0.01, idleDriftLeft > 0 {
            next.driftTime += stepSeconds
            idleDriftLeft = max(0.0, idleDriftLeft - stepSeconds)
            motion.driftMoving = true
        }

        let desiredGlowIntensity = targetInnerGlowIntensity(at: next.progress)
        let glowBlend = 1.0 - exp(-stepSeconds / 0.05)
        next.innerGlowIntensity += (desiredGlowIntensity - next.innerGlowIntensity) * glowBlend
        if abs(desiredGlowIntensity - next.innerGlowIntensity) > 0.004 {
            motion.isSpringOrRevealMoving = true
        } else {
            next.innerGlowIntensity = desiredGlowIntensity
        }

        return motion
    }

    private func targetInnerGlowIntensity(at progress: Double) -> Double {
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

    private func sleepController() {
        isSettled = true
        stopDisplayLink()
    }
}

struct IntroView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.verticalSizeClass) private var verticalSizeClass
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.scenePhase) private var scenePhase

    let onLogin: () -> Void
    var onRegister: (() -> Void)? = nil

    @State private var motionController = IntroMotionController()
    @State private var horizon = BinaryHorizonDriver()
    @State private var isVisible = false
    @State private var hasTriggeredEntranceWave = false

    private var usesMetalParabolicDome: Bool {
        !reduceTransparency && BinaryHorizonDriver.supportsMetalParabolicDome
    }

    private func bindMetalDomeCallback() {
        let enabled = usesMetalParabolicDome
        motionController.setPublishesFallbackDomeFields(!enabled)
        let targetHorizon = horizon
        guard enabled else {
            motionController.onFrameCommitted = nil
            targetHorizon.updateDome(ParabolicDomeInput(enabled: false))
            return
        }
        motionController.onFrameCommitted = { frame in
            targetHorizon.updateDome(frame.parabolicDomeInput(enabled: true))
        }
        targetHorizon.updateDome(motionController.snapshotFrame.parabolicDomeInput(enabled: true))
    }

    var body: some View {
        GeometryReader { safeGeometry in
            let safeInsets = safeGeometry.safeAreaInsets
            let size = CGSize(
                width: safeGeometry.size.width + safeInsets.leading + safeInsets.trailing,
                height: safeGeometry.size.height + safeInsets.top + safeInsets.bottom
            )

            ZStack(alignment: .center) {
                BinaryHorizonBackground(
                    scheme: scheme,
                    increasedContrast: contrast == .increased,
                    size: size,
                    driver: horizon
                )
                .equatable()

                IntroStageContent(
                    motionController: motionController,
                    horizon: horizon,
                    scheme: scheme,
                    increasedContrast: contrast == .increased,
                    reduceMotion: reduceMotion,
                    usesMetalParabolicDome: usesMetalParabolicDome,
                    usesOpaqueFallback: reduceTransparency,
                    compactHeight: verticalSizeClass == .compact,
                    size: size,
                    safeInsets: safeInsets,
                    isVisible: isVisible,
                    isSceneActive: scenePhase == .active
                )
            }
            .frame(width: size.width, height: size.height)
            .overlay {
                IntroActionOverlay(
                    motionController: motionController,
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
                x: safeGeometry.size.width * 0.5 + (safeInsets.trailing - safeInsets.leading) * 0.5,
                y: safeGeometry.size.height * 0.5 + (safeInsets.bottom - safeInsets.top) * 0.5
            )
        }
        .onAppear {
            isVisible = true
            bindMetalDomeCallback()
            motionController.setReduceMotion(reduceMotion)
            motionController.setActive(scenePhase == .active)
            horizon.setReduceMotion(reduceMotion)
            horizon.setActive(scenePhase == .active)
            if scenePhase == .active && !reduceMotion && !hasTriggeredEntranceWave && motionController.progress < 0.05 {
                hasTriggeredEntranceWave = true
                motionController.triggerDomeEntranceWave()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            let active = isVisible && phase == .active
            motionController.setActive(active)
            horizon.setActive(active)
            if active {
                bindMetalDomeCallback()
                if !reduceMotion && !hasTriggeredEntranceWave && motionController.progress < 0.05 {
                    hasTriggeredEntranceWave = true
                    motionController.triggerDomeEntranceWave()
                }
            }
        }
        .onChange(of: reduceMotion) { _, next in
            motionController.setReduceMotion(next)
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
        .onChange(of: usesMetalParabolicDome) { _, _ in
            if isVisible {
                bindMetalDomeCallback()
            }
        }
        .onDisappear {
            isVisible = false
            motionController.onFrameCommitted = nil
            motionController.setActive(false)
            horizon.setActive(false)
        }
    }
}

private struct IntroStageContent: View {
    let motionController: IntroMotionController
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
    let isSceneActive: Bool

    @GestureState private var dragging = false
    @State private var lastHorizonPulseTime: CFTimeInterval = 0

    var body: some View {
        let progress = motionController.progress
        let showsActions = motionController.showsActions
        let offset = motionController.offset
        let span = min(size.width, size.height * 0.56)
        let badgeCurrentCenterY = badgeCenterY(height: size.height, progress: progress)
        let expandedBadgeCenterY = badgeCenterY(height: size.height, progress: 1.0)
        let radius = badgeRadius(span: span, progress: progress)
        let badgeDiameter = max(radius * 2.0, 44)
        let expandedBadgeDiameter = max(span * 0.25, 92)
        let badgeScale = badgeDiameter / expandedBadgeDiameter
        let ringsProgressFactor = smoothStep(ringRevealStart, 0.96, progress)
        let markAlpha = smoothStep(0.74, 0.96, progress)
        let markScale = markAlpha > 0.005 ? (0.76 + 0.24 * markAlpha) * badgeScale : 1.0
        let expandedBadgeRadius = max(22, badgeRadius(span: span, progress: 1.0))
        let ringsExtent = max(expandedBadgeRadius * 2.45, span * 0.34)
        let badgeOffsetY = badgeCurrentCenterY - size.height * 0.5 + offset.y
        let expandedBadgeOffsetY = expandedBadgeCenterY - size.height * 0.5
        let restingDomeHeight = max(size.height - badgeTopY(height: size.height, span: span, progress: 0), 96)
        let hintAlpha = 1.0 - smoothStep(0.0, 0.14, progress)
        let handlePaddingBottom = max(
            safeInsets.bottom + (compactHeight ? 14 : 20),
            restingDomeHeight * 0.40 - 24
        )
        let excludedBadgeOffset = usesMetalParabolicDome
            ? CGPoint(x: offset.x, y: (badgeCurrentCenterY - expandedBadgeCenterY) + offset.y)
            : .zero
        let excludedBadgeRadius: CGFloat = usesMetalParabolicDome ? (max(22, radius) + 1) : 0

        ZStack(alignment: .center) {
            IntroShieldRingsOverlay(
                motionController: motionController,
                scheme: scheme,
                span: span,
                ringsProgressFactor: ringsProgressFactor,
                ringsExtent: ringsExtent,
                expandedBadgeOffsetY: expandedBadgeOffsetY,
                excludedBadgeCenterOffset: excludedBadgeOffset,
                excludedBadgeRadius: excludedBadgeRadius
            )

            IntroTitlesLayer(
                scheme: scheme,
                size: size,
                safeInsets: safeInsets,
                span: span,
                compactHeight: compactHeight,
                introFade: usesMetalParabolicDome
                    ? smoothStep(0.22, 0.44, progress)
                    : smoothStep(0.34, 0.56, progress)
            )
            .equatable()
            .allowsHitTesting(false)

            if !usesMetalParabolicDome {
                IntroParabolicDomeFallbackOverlay(
                    motionController: motionController,
                    scheme: scheme,
                    increasedContrast: increasedContrast,
                    opaqueSurface: usesOpaqueFallback,
                    progress: progress,
                    offset: offset,
                    size: size
                )
            }

            IntroShieldMarkLayer(
                strokeColor: AppTheme.mark(scheme),
                size: expandedBadgeDiameter * 0.56,
                scale: markScale,
                alpha: markAlpha,
                animated: showsActions && isVisible,
                restartTrigger: motionController.emblemTapCount
            )
            .equatable()
            .offset(x: offset.x, y: badgeOffsetY)
            .allowsHitTesting(false)
            .accessibilityHidden(true)

            if hintAlpha > 0.01 {
                ParabolicHintHandleOverlay(
                    motionController: motionController,
                    increasedContrast: increasedContrast,
                    reduceMotion: reduceMotion,
                    isAnimationActive: isVisible && isSceneActive,
                    progress: progress,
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
                            motionController.dragChanged(
                                startLocation: gesture.startLocation,
                                translation: gesture.translation,
                                in: size
                            )
                        }
                        .onEnded { gesture in
                            lastHorizonPulseTime = 0
                            motionController.dragEnded(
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
        .sensoryFeedback(.impact(weight: .light), trigger: motionController.emblemTapCount)
        .onChange(of: dragging) { _, active in
            if !active {
                lastHorizonPulseTime = 0
                motionController.cancelDrag()
            }
        }
    }
}

private struct IntroShieldRingsOverlay: View {
    let motionController: IntroMotionController
    let scheme: ColorScheme
    let span: CGFloat
    let ringsProgressFactor: Double
    let ringsExtent: CGFloat
    let expandedBadgeOffsetY: CGFloat
    let excludedBadgeCenterOffset: CGPoint
    let excludedBadgeRadius: CGFloat

    var body: some View {
        let ringsRevealAmount = motionController.ringsReveal * ringsProgressFactor
        let showsRings = ringsRevealAmount > 0.002

        IntroShieldRingsLayer(
            scheme: scheme,
            span: span,
            amount: showsRings ? ringsRevealAmount : 0,
            driftTime: showsRings ? motionController.driftTime : 0,
            excludedBadgeCenterOffset: excludedBadgeCenterOffset,
            excludedBadgeRadius: excludedBadgeRadius
        )
        .equatable()
        .frame(width: ringsExtent * 2, height: ringsExtent * 2)
        .offset(y: expandedBadgeOffsetY)
        .opacity(showsRings ? 1 : 0)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

private struct IntroParabolicDomeFallbackOverlay: View {
    let motionController: IntroMotionController
    let scheme: ColorScheme
    let increasedContrast: Bool
    let opaqueSurface: Bool
    let progress: Double
    let offset: CGPoint
    let size: CGSize

    var body: some View {
        ParabolicDomeFallbackLayer(
            scheme: scheme,
            increasedContrast: increasedContrast,
            opaqueSurface: opaqueSurface,
            input: ParabolicDomeInput(
                enabled: true,
                progress: Float(progress),
                innerGlowIntensity: Float(motionController.innerGlowIntensity),
                offsetX: Float(offset.x),
                offsetY: Float(offset.y),
                apexBounce: Float(motionController.domeApexOffset),
                rippleOffset: Float(motionController.domeRippleOffset),
                waveCenterNorm: Float(motionController.domeWaveCenterNorm)
            )
        )
        .equatable()
        .frame(width: size.width, height: size.height)
    }
}

private struct IntroActionOverlay: View {
    let motionController: IntroMotionController
    let scheme: ColorScheme
    let increasedContrast: Bool
    let compactHeight: Bool
    let stageSize: CGSize
    let safeInsets: EdgeInsets
    let onLogin: () -> Void
    let onRegister: (() -> Void)?

    var body: some View {
        let progress = motionController.actionRevealProgress
        let span = min(stageSize.width, stageSize.height * 0.56)
        let expandedBadgeBottom = badgeCenterY(height: stageSize.height, progress: 1.0)
            + max(22, badgeRadius(span: span, progress: 1.0))

        IntroActionControls(
            scheme: scheme,
            increasedContrast: increasedContrast,
            compactHeight: compactHeight,
            actionsTopInset: max(safeInsets.top + 12, expandedBadgeBottom + 12),
            safeLeadingInset: safeInsets.leading,
            safeTrailingInset: safeInsets.trailing,
            safeBottomInset: safeInsets.bottom,
            titleAlpha: smoothStep(0.86, 0.96, progress),
            actionAlpha: smoothStep(0.84, 1.0, progress),
            interactive: motionController.showsActions,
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
        let primaryTextColor = isDark ? Color(white: 0.96) : Color(red: 0.09, green: 0.09, blue: 0.11)
        let wordmarkY = compactHeight
            ? max(safeInsets.top + 40, badgeTopY(height: size.height, span: span, progress: 0) * 0.50)
            : size.height * 0.44

        ZStack(alignment: .top) {
            Text("Kề Bên")
                .font(AppTheme.font(size: 52, weight: .semibold, relativeTo: .largeTitle))
                .tracking(-0.8)
                .lineLimit(1)
                .minimumScaleFactor(0.65)
                .foregroundStyle(primaryTextColor)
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

private struct IntroShieldRingsLayer: View, Equatable {
    let scheme: ColorScheme
    let span: CGFloat
    let amount: Double
    let driftTime: Double
    let excludedBadgeCenterOffset: CGPoint
    let excludedBadgeRadius: CGFloat

    var body: some View {
        let isDark = scheme == .dark
        let baseRadius = max(22, badgeRadius(span: span, progress: 1.0))

        return Canvas(rendersAsynchronously: true) { context, size in
            guard amount > 0.001 else { return }
            let center = CGPoint(x: size.width * 0.5, y: size.height * 0.5)
            var drawContext = context
            if excludedBadgeRadius > 0 {
                let badgeRect = CGRect(
                    x: center.x + excludedBadgeCenterOffset.x - excludedBadgeRadius,
                    y: center.y + excludedBadgeCenterOffset.y - excludedBadgeRadius,
                    width: excludedBadgeRadius * 2.0,
                    height: excludedBadgeRadius * 2.0
                )
                drawContext.clip(to: Path(ellipseIn: badgeRect), options: .inverse)
            }

            let ringAccentBlue = isDark
                ? Color(red: 0.28, green: 0.70, blue: 1.0)
                : Color(red: 0.08, green: 0.42, blue: 0.90)
            let ringHighlightBlue = isDark
                ? Color(red: 0.88, green: 0.96, blue: 1.0)
                : Color(red: 0.20, green: 0.58, blue: 0.96)

            let backdropGlowRadius = baseRadius * (1.88 + 0.05 * sin(driftTime * 0.8))
            let backdropGlowRect = CGRect(
                x: center.x - backdropGlowRadius,
                y: center.y - backdropGlowRadius,
                width: backdropGlowRadius * 2.0,
                height: backdropGlowRadius * 2.0
            )
            drawContext.fill(
                Path(ellipseIn: backdropGlowRect),
                with: .radialGradient(
                    Gradient(stops: [
                        .init(color: ringAccentBlue.opacity((isDark ? 0.16 : 0.10) * amount), location: 0.42),
                        .init(color: ringAccentBlue.opacity((isDark ? 0.06 : 0.035) * amount), location: 0.74),
                        .init(color: .clear, location: 1.0)
                    ]),
                    center: center,
                    startRadius: 0,
                    endRadius: backdropGlowRadius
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
                drawContext.stroke(
                    ring1Path,
                    with: .linearGradient(
                        Gradient(stops: [
                            .init(color: ringHighlightBlue.opacity((isDark ? 0.42 : 0.44) * ease1), location: 0.0),
                            .init(color: ringAccentBlue.opacity((isDark ? 0.24 : 0.26) * ease1), location: 0.58),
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
                var topArcPath = Path()
                topArcPath.addArc(
                    center: center,
                    radius: ring2Radius,
                    startAngle: .degrees(222),
                    endAngle: .degrees(318),
                    clockwise: false
                )
                drawContext.stroke(
                    topArcPath,
                    with: .linearGradient(
                        Gradient(stops: [
                            .init(color: .clear, location: 0.0),
                            .init(color: ringHighlightBlue.opacity((isDark ? 0.52 : 0.50) * ease2), location: 0.5),
                            .init(color: .clear, location: 1.0)
                        ]),
                        startPoint: CGPoint(x: center.x - ring2Radius * 0.78, y: center.y - ring2Radius),
                        endPoint: CGPoint(x: center.x + ring2Radius * 0.78, y: center.y - ring2Radius)
                    ),
                    style: StrokeStyle(lineWidth: 1.5, lineCap: .round)
                )

                var leftArcPath = Path()
                leftArcPath.addArc(
                    center: center,
                    radius: ring2Radius,
                    startAngle: .degrees(152),
                    endAngle: .degrees(208),
                    clockwise: false
                )
                var rightArcPath = Path()
                rightArcPath.addArc(
                    center: center,
                    radius: ring2Radius,
                    startAngle: .degrees(332),
                    endAngle: .degrees(388),
                    clockwise: false
                )
                let sideArcShading = GraphicsContext.Shading.linearGradient(
                    Gradient(stops: [
                        .init(color: ringAccentBlue.opacity((isDark ? 0.30 : 0.28) * ease2), location: 0.0),
                        .init(color: .clear, location: 1.0)
                    ]),
                    startPoint: CGPoint(x: center.x, y: center.y - ring2Radius * 0.52),
                    endPoint: CGPoint(x: center.x, y: center.y + ring2Radius * 0.52)
                )
                drawContext.stroke(leftArcPath, with: sideArcShading, style: StrokeStyle(lineWidth: 1.05, lineCap: .round))
                drawContext.stroke(rightArcPath, with: sideArcShading, style: StrokeStyle(lineWidth: 1.05, lineCap: .round))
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
                drawContext.stroke(
                    outerPath,
                    with: .linearGradient(
                        Gradient(stops: [
                            .init(color: ringAccentBlue.opacity((isDark ? 0.20 : 0.18) * ease3), location: 0.0),
                            .init(color: ringAccentBlue.opacity((isDark ? 0.10 : 0.09) * ease3), location: 0.60),
                            .init(color: .clear, location: 1.0)
                        ]),
                        startPoint: CGPoint(x: center.x, y: center.y - ring3Radius),
                        endPoint: CGPoint(x: center.x, y: center.y + ring3Radius * 0.22)
                    ),
                    style: StrokeStyle(lineWidth: 0.85, lineCap: .round)
                )
            }

            for dot in introRingAccentDots {
                let dotEase = smoothStep(dot.delay, 0.50 + dot.delay, amount)
                if dotEase <= 0.005 {
                    continue
                }
                let ringScale = dot.ringFactor < 1.45 ? ring1Radius : ring2Radius
                let driftAngle = dot.angleRadians + 0.038 * sin(driftTime * 0.9 + dot.phase)
                let dotCenter = CGPoint(
                    x: center.x + cos(driftAngle) * ringScale,
                    y: center.y + sin(driftAngle) * ringScale
                )
                let coreRadius = CGFloat(dot.radiusPt * (0.55 + 0.45 * dotEase))
                let glowRadius = coreRadius * 3.1
                let glowRect = CGRect(
                    x: dotCenter.x - glowRadius,
                    y: dotCenter.y - glowRadius,
                    width: glowRadius * 2.0,
                    height: glowRadius * 2.0
                )
                drawContext.fill(
                    Path(ellipseIn: glowRect),
                    with: .radialGradient(
                        Gradient(stops: [
                            .init(color: ringAccentBlue.opacity((isDark ? 0.44 : 0.30) * dotEase), location: 0.0),
                            .init(color: .clear, location: 1.0)
                        ]),
                        center: dotCenter,
                        startRadius: 0,
                        endRadius: glowRadius
                    )
                )

                let coreRect = CGRect(
                    x: dotCenter.x - coreRadius,
                    y: dotCenter.y - coreRadius,
                    width: coreRadius * 2.0,
                    height: coreRadius * 2.0
                )
                let coreColor = isDark
                    ? Color(red: 0.90, green: 0.97, blue: 1.0).opacity(0.92 * dotEase)
                    : Color.white.opacity(0.96 * dotEase)
                drawContext.fill(Path(ellipseIn: coreRect), with: .color(coreColor))
                drawContext.stroke(
                    Path(ellipseIn: coreRect),
                    with: .color(ringAccentBlue.opacity((isDark ? 0.55 : 0.72) * dotEase)),
                    style: StrokeStyle(lineWidth: 0.9)
                )
            }
        }
    }
}

private struct IntroShieldMarkLayer: View, Equatable {
    let strokeColor: Color
    let size: CGFloat
    let scale: CGFloat
    let alpha: Double
    let animated: Bool
    let restartTrigger: Int

    nonisolated static func == (lhs: IntroShieldMarkLayer, rhs: IntroShieldMarkLayer) -> Bool {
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
    let motionController: IntroMotionController
    let increasedContrast: Bool
    let reduceMotion: Bool
    let isAnimationActive: Bool
    let progress: Double
    let hintAlpha: Double
    let handlePaddingBottom: CGFloat
    let size: CGSize

    var body: some View {
        let hintOffsetY = motionController.offset.y + motionController.domeApexOffset * 0.45 - CGFloat(progress) * 36

        VStack(spacing: 0) {
            Spacer(minLength: 0)
            Button {
                motionController.triggerDomeLiftWave()
                motionController.settle(to: 1.0)
            } label: {
                ParabolicHintHandle(
                    increasedContrast: increasedContrast,
                    reduceMotion: reduceMotion,
                    active: isAnimationActive && hintAlpha > 0.5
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
    @Environment(\.scenePhase) private var scenePhase

    let increasedContrast: Bool
    let reduceMotion: Bool
    let active: Bool

    @State private var floating = false

    private var shouldFloat: Bool {
        !reduceMotion && active && scenePhase == .active
    }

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
                .offset(y: (shouldFloat && floating) ? -2.5 : 0)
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
        .onChange(of: scenePhase) { _, _ in
            syncFloating()
        }
        .onDisappear {
            withAnimation(.linear(duration: 0.01)) {
                floating = false
            }
        }
    }

    private func syncFloating() {
        if shouldFloat {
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
    let actionsTopInset: CGFloat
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
            && lhs.actionsTopInset == rhs.actionsTopInset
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
        let primaryTextColor = isDark ? Color(white: 0.96) : Color(red: 0.09, green: 0.09, blue: 0.11)
        let secondaryTextColor = isDark ? Color.white.opacity(0.76) : Color.black.opacity(0.62)
        let actionHintColor: Color = if isDark {
            Color.white.opacity(increasedContrast ? 1.0 : 0.90)
        } else {
            increasedContrast
                ? Color(red: 0.02, green: 0.10, blue: 0.32)
                : Color(red: 0.04, green: 0.18, blue: 0.50)
        }
        let needsScrollableActions = compactHeight || dynamicTypeSize.isAccessibilitySize

        ZStack(alignment: .bottom) {
            if needsScrollableActions {
                ScrollView(showsIndicators: false) {
                    actionsStack(
                        primaryTextColor: primaryTextColor,
                        secondaryTextColor: secondaryTextColor,
                        actionHintColor: actionHintColor,
                        flexibleSpacers: false
                    )
                    .frame(maxWidth: .infinity)
                    .padding(.top, 8)
                    .padding(.bottom, safeBottomInset + (compactHeight ? 12 : 18))
                }
                .scrollBounceBehavior(.basedOnSize)
                .padding(.top, actionsTopInset)
                .padding(.leading, safeLeadingInset)
                .padding(.trailing, safeTrailingInset)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .allowsHitTesting(interactive)
            } else {
                actionsStack(
                    primaryTextColor: primaryTextColor,
                    secondaryTextColor: secondaryTextColor,
                    actionHintColor: actionHintColor,
                    flexibleSpacers: true
                )
                .padding(.top, actionsTopInset)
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
    private func actionsStack(
        primaryTextColor: Color,
        secondaryTextColor: Color,
        actionHintColor: Color,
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
                    .foregroundStyle(primaryTextColor)
                    .padding(.horizontal, 28)
                    .accessibilityAddTraits(.isHeader)

                Text("An toàn và kín đáo để lên tiếng")
                    .font(AppTheme.detail)
                    .multilineTextAlignment(.center)
                    .lineLimit(4)
                    .minimumScaleFactor(0.8)
                    .foregroundStyle(secondaryTextColor)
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
                            .foregroundStyle(actionHintColor)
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
    var mouthOpenness: CGFloat = 0.0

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

    static func speakingMouth(curve: CGFloat, openness: CGFloat) -> Path {
        let clamped = min(max(openness, 0.0), 1.0)
        let halfWidth = 104.0 + 14.0 * (1.0 - clamped * 0.35)
        let leftX = 512.0 - halfWidth
        let rightX = 512.0 + halfWidth
        let baseY: CGFloat = 646.0
        let edgeY = baseY - 26.0 * curve
        let upperControlY = baseY + 34.0 * curve - 28.0 * clamped
        let lowerControlY = baseY + 54.0 * curve + 74.0 * clamped
        var path = Path()
        path.move(to: CGPoint(x: leftX, y: edgeY))
        path.addQuadCurve(to: CGPoint(x: rightX, y: edgeY), control: CGPoint(x: 512.0, y: upperControlY))
        path.addQuadCurve(to: CGPoint(x: leftX, y: edgeY), control: CGPoint(x: 512.0, y: lowerControlY))
        path.closeSubpath()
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
    var mouthOpenness: CGFloat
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
        self.mouthOpenness = pose.mouthOpenness
        self.bodyOffsetX = pose.bodyOffset.width
        self.bodyOffsetY = pose.bodyOffset.height
        self.bodyTiltDegrees = pose.bodyTiltDegrees
    }

    nonisolated var animatableData: AnimatablePair<
        AnimatablePair<AnimatablePair<CGFloat, CGFloat>, AnimatablePair<CGFloat, CGFloat>>,
        AnimatablePair<
            AnimatablePair<AnimatablePair<CGFloat, CGFloat>, AnimatablePair<CGFloat, CGFloat>>,
            AnimatablePair<AnimatablePair<AnimatablePair<CGFloat, CGFloat>, Double>, AnimatablePair<CGFloat, CGFloat>>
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
                        AnimatablePair(AnimatablePair(smileCurve, mouthOpenness), bodyTiltDegrees),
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
            smileCurve = newValue.second.second.first.first.first
            mouthOpenness = newValue.second.second.first.first.second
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
            let openMouthProgress = min(max((mouthOpenness - 0.05) / 0.07, 0.0), 1.0)
            if openMouthProgress < 0.999 {
                var lineMouthContext = bodyContext
                lineMouthContext.opacity = 1.0 - openMouthProgress
                lineMouthContext.stroke(
                    ShieldVectorUnitPaths.smile(curve: smileCurve).applying(smileTransform),
                    with: .color(strokeColor),
                    style: strokeStyle
                )
            }
            if openMouthProgress > 0.001 {
                let openMouthPath = ShieldVectorUnitPaths.speakingMouth(
                    curve: smileCurve,
                    openness: mouthOpenness
                ).applying(smileTransform)
                let openStrokeStyle = StrokeStyle(
                    lineWidth: max(minimumLineWidth, line * 0.90),
                    lineCap: .round,
                    lineJoin: .round
                )
                var openMouthContext = bodyContext
                openMouthContext.opacity = openMouthProgress
                openMouthContext.fill(openMouthPath, with: .color(strokeColor.opacity(0.14)))
                openMouthContext.stroke(openMouthPath, with: .color(strokeColor), style: openStrokeStyle)
            }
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
        let side = min(rect.width, rect.height)
        let originX = rect.midX - side * 0.5
        let originY = rect.midY - side * 0.5
        func scaledPoint(_ unitX: CGFloat, _ unitY: CGFloat) -> CGPoint {
            CGPoint(x: originX + (unitX / 1024.0) * side, y: originY + (unitY / 1024.0) * side)
        }

        var path = Path()
        path.move(to: scaledPoint(512, 188))
        path.addQuadCurve(to: scaledPoint(650, 286), control: scaledPoint(581, 293))
        path.addQuadCurve(to: scaledPoint(799, 234), control: scaledPoint(730, 293))
        path.addCurve(to: scaledPoint(776, 496), control1: scaledPoint(799, 339), control2: scaledPoint(793, 417))
        path.addCurve(to: scaledPoint(512, 850), control1: scaledPoint(742, 653), control2: scaledPoint(615, 771))
        path.addCurve(to: scaledPoint(248, 496), control1: scaledPoint(409, 771), control2: scaledPoint(282, 653))
        path.addCurve(to: scaledPoint(225, 234), control1: scaledPoint(231, 417), control2: scaledPoint(225, 339))
        path.addQuadCurve(to: scaledPoint(374, 286), control: scaledPoint(294, 293))
        path.addQuadCurve(to: scaledPoint(512, 188), control: scaledPoint(443, 293))
        path.closeSubpath()
        return path
    }
}

struct ShieldEyesShape: Shape {
    func path(in rect: CGRect) -> Path {
        let side = min(rect.width, rect.height)
        let originX = rect.midX - side * 0.5
        let originY = rect.midY - side * 0.5
        func scaledPoint(_ unitX: CGFloat, _ unitY: CGFloat) -> CGPoint {
            CGPoint(x: originX + (unitX / 1024.0) * side, y: originY + (unitY / 1024.0) * side)
        }

        var path = Path()
        let zeroRect = CGRect(
            x: originX + (369.0 / 1024.0) * side,
            y: originY + (398.0 / 1024.0) * side,
            width: (86.0 / 1024.0) * side,
            height: (136.0 / 1024.0) * side
        )
        path.addRoundedRect(in: zeroRect, cornerSize: CGSize(width: zeroRect.width * 0.5, height: zeroRect.width * 0.5))

        path.move(to: scaledPoint(567, 431))
        path.addLine(to: scaledPoint(608, 398))
        path.addLine(to: scaledPoint(608, 534))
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
        let side = min(rect.width, rect.height)
        let originX = rect.midX - side * 0.5
        let originY = rect.midY - side * 0.5
        func scaledPoint(_ unitX: CGFloat, _ unitY: CGFloat) -> CGPoint {
            CGPoint(x: originX + (unitX / 1024.0) * side, y: originY + (unitY / 1024.0) * side)
        }

        var path = Path()
        let edge = 644 - 35 * curve
        path.move(to: scaledPoint(394, edge))
        path.addQuadCurve(to: scaledPoint(630, edge), control: scaledPoint(512, 644 + 83 * curve))
        return path
    }
}
