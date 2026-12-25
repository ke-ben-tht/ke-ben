import Metal
import Observation
import os
import QuartzCore
import SwiftUI
import UIKit

struct StrandsOrbParameters: Equatable, Sendable {
    var energy: Double = 0.56
    var speed: Double = 0.95
    var flowSpeed: Double = 1.2
    var waviness: Double = 1.0
    var spread: Double = 0.96
    var amplitude: Double = 1.0
    var glow: Double = 1.08
    var intensity: Double = 1.04
    var opacity: Double = 1.0
    var refraction: Double = 1.08
    var glassSize: Double = 1.04
    var rim: Double = 1.1
}

private typealias StrandsOrbPaletteTuple = (
    SIMD4<Float>, SIMD4<Float>, SIMD4<Float>, SIMD4<Float>,
    SIMD4<Float>, SIMD4<Float>, SIMD4<Float>, SIMD4<Float>,
    SIMD4<Float>, SIMD4<Float>, SIMD4<Float>, SIMD4<Float>
)

private struct StrandsOrbShaderUniforms {
    var resolution: SIMD4<Float>
    var params0: SIMD4<Float>
    var params1: SIMD4<Float>
    var params2: SIMD4<Float>
    var params3: SIMD4<Float>
    var params4: SIMD4<Float>
    var params5: SIMD4<Float>
    var palette: StrandsOrbPaletteTuple
}

private enum StrandsOrbPalettePrecomputer {
    static let palette: StrandsOrbPaletteTuple = precompute(hexValues: [
        0x8b6cff,
        0xe29a6c,
        0xffca85,
        0xfff3de,
        0x8ceeff,
        0x2563eb,
        0x142c80
    ])

    private static func rgbFromHex(_ value: UInt32) -> SIMD3<Float> {
        SIMD3<Float>(
            Float((value >> 16) & 0xFF) / 255.0,
            Float((value >> 8) & 0xFF) / 255.0,
            Float(value & 0xFF) / 255.0
        )
    }

    private static func clampFloat(_ value: Float, min lower: Float, max upper: Float) -> Float {
        Swift.min(upper, Swift.max(lower, value))
    }

    private static func smoothStep(_ edge0: Float, _ edge1: Float, _ value: Float) -> Float {
        let ratio = clampFloat((value - edge0) / (edge1 - edge0), min: 0.0, max: 1.0)
        return ratio * ratio * (3.0 - 2.0 * ratio)
    }

    private static func mix3(_ first: SIMD3<Float>, _ second: SIMD3<Float>, _ factor: Float) -> SIMD3<Float> {
        first + (second - first) * factor
    }

    private static func grad4(
        _ color0: SIMD3<Float>,
        _ color1: SIMD3<Float>,
        _ color2: SIMD3<Float>,
        _ color3: SIMD3<Float>,
        _ stop1: Float,
        _ stop2: Float,
        _ factor: Float
    ) -> SIMD3<Float> {
        var color = mix3(color0, color1, smoothStep(0.0, stop1, factor))
        color = mix3(color, color2, smoothStep(stop1, stop2, factor))
        return mix3(color, color3, smoothStep(stop2, 1.0, factor))
    }

    private static func precompute(hexValues: [UInt32]) -> StrandsOrbPaletteTuple {
        let roles = hexValues.map(rgbFromHex)
        let orangeEdge = SIMD3<Float>(roles[1].x, roles[1].y * 0.85, roles[1].z * 0.77)
        let coolCore = mix3(roles[3], SIMD3<Float>(1.0, 1.0, 0.7), 0.6)
        let samples: [Float] = [0.1, 0.35, 0.6, 0.9]
        var warmMean = SIMD3<Float>(repeating: 0.0)
        var coolMean = SIMD3<Float>(repeating: 0.0)
        for sample in samples {
            warmMean += grad4(roles[3], roles[2], roles[1], orangeEdge, 0.2351, 0.5643, sample) * 0.25
            coolMean += grad4(coolCore, roles[4], roles[5], roles[6], 0.15, 0.7931, sample) * 0.25
        }
        let mintBlend = mix3(roles[4], roles[3], 0.35)
        let mint = SIMD3<Float>(
            clampFloat(mintBlend.x * 0.92, min: 0.0, max: 1.0),
            clampFloat(mintBlend.y * 1.05, min: 0.0, max: 1.0),
            clampFloat(mintBlend.z * 0.95, min: 0.0, max: 1.0)
        )
        return (
            SIMD4<Float>(roles[0], 0.0),
            SIMD4<Float>(roles[1], 0.0),
            SIMD4<Float>(roles[2], 0.0),
            SIMD4<Float>(roles[3], 0.0),
            SIMD4<Float>(roles[4], 0.0),
            SIMD4<Float>(roles[5], 0.0),
            SIMD4<Float>(roles[6], 0.0),
            SIMD4<Float>(orangeEdge, 0.0),
            SIMD4<Float>(coolCore, 0.0),
            SIMD4<Float>(warmMean, 0.0),
            SIMD4<Float>(coolMean, 0.0),
            SIMD4<Float>(mint, 0.0)
        )
    }
}

@MainActor
@Observable
private final class StrandsOrbMetalShared {
    static let shared = StrandsOrbMetalShared()

    private struct CacheState {
        var started = false
        var resources: StrandsOrbMetalResources?
    }

    @ObservationIgnored private let cacheLock = OSAllocatedUnfairLock(initialState: CacheState())
    private(set) var loadedResources: StrandsOrbMetalResources?

    static var resources: StrandsOrbMetalResources? {
        shared.resourcesOrTriggerLoad()
    }

    private func resourcesOrTriggerLoad() -> StrandsOrbMetalResources? {
        if let loadedResources {
            return loadedResources
        }
        let shouldStart = cacheLock.withLock { state -> Bool in
            if state.started {
                return false
            }
            state.started = true
            return true
        }
        if shouldStart {
            let lock = cacheLock
            Task.detached(priority: .userInitiated) {
                let built = StrandsOrbMetalResources.build()
                lock.withLock { $0.resources = built }
                await MainActor.run {
                    StrandsOrbMetalShared.shared.loadedResources = built
                }
            }
        }
        return nil
    }
}

private final class StrandsOrbMetalResources: @unchecked Sendable {
    let device: MTLDevice
    let commandQueue: MTLCommandQueue
    let pipelineState: MTLRenderPipelineState

    private init(
        device: MTLDevice,
        commandQueue: MTLCommandQueue,
        pipelineState: MTLRenderPipelineState
    ) {
        self.device = device
        self.commandQueue = commandQueue
        self.pipelineState = pipelineState
    }

    static func build() -> StrandsOrbMetalResources? {
        guard let device = MTLCreateSystemDefaultDevice(),
              let commandQueue = device.makeCommandQueue(),
              let library = device.makeDefaultLibrary(),
              let vertexFunc = library.makeFunction(name: "strandsOrbVertex"),
              let fragmentFunc = library.makeFunction(name: "strandsOrbFragment") else {
            return nil
        }

        let descriptor = MTLRenderPipelineDescriptor()
        descriptor.vertexFunction = vertexFunc
        descriptor.fragmentFunction = fragmentFunc
        descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm

        guard let pipelineState = try? device.makeRenderPipelineState(descriptor: descriptor) else {
            return nil
        }

        return StrandsOrbMetalResources(
            device: device,
            commandQueue: commandQueue,
            pipelineState: pipelineState
        )
    }
}

@MainActor
private final class StrandsOrbDisplayLinkProxy: NSObject {
    var onTick: ((CADisplayLink) -> Void)?

    @objc func handleFrame(_ link: CADisplayLink) {
        onTick?(link)
    }
}

@MainActor
private final class StrandsOrbMetalHostView: UIView {
    override class var layerClass: AnyClass { CAMetalLayer.self }

    var metalLayer: CAMetalLayer {
        layer as! CAMetalLayer
    }

    var onBoundsReady: (() -> Void)?
    var onWindowAttachmentChanged: ((Bool) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        isOpaque = false
        backgroundColor = .clear
    }

    required init?(coder: NSCoder) {
        nil
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        let attached = window != nil
        onWindowAttachmentChanged?(attached)
        if attached {
            updateDrawableGeometry()
        }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        updateDrawableGeometry()
    }

    func updateDrawableGeometry() {
        guard bounds.width > 1, bounds.height > 1 else { return }
        let rawScale = window?.screen.scale ?? max(traitCollection.displayScale, 1.0)
        let cappedScale = min(max(rawScale, 1.0), 1.75)
        var changed = false
        if metalLayer.contentsScale != cappedScale {
            metalLayer.contentsScale = cappedScale
            changed = true
        }
        let targetSize = CGSize(
            width: max(1, (bounds.width * cappedScale).rounded()),
            height: max(1, (bounds.height * cappedScale).rounded())
        )
        if metalLayer.drawableSize != targetSize {
            metalLayer.drawableSize = targetSize
            changed = true
        }
        if changed {
            onBoundsReady?()
        }
    }
}

@MainActor
private final class StrandsOrbMetalRenderer {
    private struct CommandBufferBox: @unchecked Sendable {
        let buffer: MTLCommandBuffer
    }

    private final class CommandBufferTracker: @unchecked Sendable {
        private let lock = OSAllocatedUnfairLock<[ObjectIdentifier: CommandBufferBox]>(initialState: [:])

        func track(_ commandBuffer: MTLCommandBuffer) -> ObjectIdentifier {
            let identifier = ObjectIdentifier(commandBuffer)
            let box = CommandBufferBox(buffer: commandBuffer)
            lock.withLock { $0[identifier] = box }
            return identifier
        }

        func remove(_ identifier: ObjectIdentifier) {
            lock.withLock { _ = $0.removeValue(forKey: identifier) }
        }

        func waitUntilAllCompleted() {
            let pending = lock.withLock { Array($0.values) }
            for box in pending {
                box.buffer.waitUntilCompleted()
            }
        }
    }

    private let resources: StrandsOrbMetalResources
    private weak var metalLayer: CAMetalLayer?
    private let passDescriptor: MTLRenderPassDescriptor
    private let inFlightSemaphore = DispatchSemaphore(value: 3)
    private let commandBufferTracker = CommandBufferTracker()

    var isBackgrounded = false

    init(resources: StrandsOrbMetalResources, layer: CAMetalLayer) {
        self.resources = resources
        self.metalLayer = layer

        let descriptor = MTLRenderPassDescriptor()
        descriptor.colorAttachments[0].loadAction = .dontCare
        descriptor.colorAttachments[0].storeAction = .store
        self.passDescriptor = descriptor

        layer.device = resources.device
        layer.pixelFormat = .bgra8Unorm
        layer.colorspace = CGColorSpace(name: CGColorSpace.sRGB)
        layer.framebufferOnly = true
        layer.presentsWithTransaction = false
        layer.maximumDrawableCount = 3
        layer.isOpaque = false
        layer.backgroundColor = UIColor.clear.cgColor
    }

    func drainInFlightCommandBuffers() {
        commandBufferTracker.waitUntilAllCompleted()
    }

    @discardableResult
    func render(uniforms: StrandsOrbShaderUniforms) -> Bool {
        guard !isBackgrounded,
              UIApplication.shared.applicationState != .background,
              let metalLayer else {
            return false
        }
        let width = Int(metalLayer.drawableSize.width)
        let height = Int(metalLayer.drawableSize.height)
        guard width > 0, height > 0 else { return false }

        if inFlightSemaphore.wait(timeout: .now()) != .success {
            return false
        }

        guard let drawable = metalLayer.nextDrawable(),
              let commandBuffer = resources.commandQueue.makeCommandBuffer() else {
            inFlightSemaphore.signal()
            return false
        }

        let semaphore = inFlightSemaphore
        let tracker = commandBufferTracker
        let bufferID = tracker.track(commandBuffer)
        commandBuffer.addCompletedHandler { _ in
            tracker.remove(bufferID)
            semaphore.signal()
        }

        var localUniforms = uniforms
        localUniforms.resolution = SIMD4<Float>(Float(width), Float(height), 0.0, 0.0)
        let minDim = max(1.0, Float(min(width, height)))
        let radiusEff = max(0.01, localUniforms.params0.x)
        localUniforms.params0.y = 1.0 / (minDim * radiusEff)

        passDescriptor.colorAttachments[0].texture = drawable.texture
        let encoder = commandBuffer.makeRenderCommandEncoder(descriptor: passDescriptor)
        passDescriptor.colorAttachments[0].texture = nil

        if let encoder {
            encoder.setRenderPipelineState(resources.pipelineState)
            encoder.setFragmentBytes(
                &localUniforms,
                length: MemoryLayout<StrandsOrbShaderUniforms>.stride,
                index: 0
            )
            encoder.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
            encoder.endEncoding()
        }

        commandBuffer.present(drawable)
        commandBuffer.commit()
        return true
    }
}

@MainActor
private final class StrandsOrbDriver {
    private var renderer: StrandsOrbMetalRenderer?
    nonisolated(unsafe) private var displayLink: CADisplayLink?
    private var proxy: StrandsOrbDisplayLinkProxy?
    nonisolated(unsafe) private var observerTokens: [NSObjectProtocol] = []

    private var targetParameters = StrandsOrbParameters()
    private var reduceMotion = false
    private var enableIntro = true
    private var isSceneActive = true
    private var isAttachedToWindow = false
    private var isAppBackgroundOrResigning = false

    private var canRender: Bool {
        isSceneActive && isAttachedToWindow && !isAppBackgroundOrResigning
    }

    private var clock: Double = 0
    private var flowPhase: Double = 0
    private var flowSpeed: Double = 1.2
    private var pace: Double = 0
    private var activity: Double = 0.56
    private var speed: Double = 0.95
    private var waviness: Double = 1.0
    private var spread: Double = 0.96
    private var burst: Double = 0
    private var leanX: Double = 0
    private var leanY: Double = 0
    private var pulseValue: Double = 0
    private var pulseVelocity: Double = 0
    private var introStartTimestamp: TimeInterval = -1
    private var intro: Double = 0
    private var lastTimestamp: TimeInterval = 0
    private var lastPulseTrigger = 0
    private var hasConfigured = false

    init() {
        let center = NotificationCenter.default
        let willResign = center.addObserver(
            forName: UIApplication.willResignActiveNotification,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            if Thread.isMainThread {
                MainActor.assumeIsolated {
                    self?.handleAppInactive(drainGPU: false)
                }
            } else {
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        self?.handleAppInactive(drainGPU: false)
                    }
                }
            }
        }
        let didEnterBackground = center.addObserver(
            forName: UIApplication.didEnterBackgroundNotification,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            if Thread.isMainThread {
                MainActor.assumeIsolated {
                    self?.handleAppInactive(drainGPU: true)
                }
            } else {
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        self?.handleAppInactive(drainGPU: true)
                    }
                }
            }
        }
        let didBecomeActive = center.addObserver(
            forName: UIApplication.didBecomeActiveNotification,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            if Thread.isMainThread {
                MainActor.assumeIsolated {
                    self?.handleAppActive()
                }
            } else {
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        self?.handleAppActive()
                    }
                }
            }
        }
        let powerChanged = center.addObserver(
            forName: .NSProcessInfoPowerStateDidChange,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.updateFrameRatePreference()
            }
        }
        let thermalChanged = center.addObserver(
            forName: ProcessInfo.thermalStateDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.updateFrameRatePreference()
            }
        }
        observerTokens = [willResign, didEnterBackground, didBecomeActive, powerChanged, thermalChanged]
    }

    deinit {
        displayLink?.invalidate()
        for token in observerTokens {
            NotificationCenter.default.removeObserver(token)
        }
    }

    func attach(renderer: StrandsOrbMetalRenderer) {
        self.renderer = renderer
        renderer.isBackgrounded = !canRender
        guard canRender else {
            stopDisplayLink()
            return
        }
        if reduceMotion {
            applyStaticState()
            renderOnce()
        } else {
            startDisplayLink()
            renderOnce()
        }
    }

    func setWindowAttached(_ attached: Bool) {
        guard isAttachedToWindow != attached else { return }
        isAttachedToWindow = attached
        renderer?.isBackgrounded = !canRender
        if !canRender {
            stopDisplayLink()
            return
        }
        if reduceMotion {
            applyStaticState()
            renderOnce()
        } else {
            startDisplayLink()
            renderOnce()
        }
    }

    func detach() {
        stopDisplayLink()
        if let renderer {
            renderer.isBackgrounded = true
            renderer.drainInFlightCommandBuffers()
        }
        renderer = nil
    }

    func configure(
        parameters: StrandsOrbParameters,
        reduceMotion: Bool,
        isSceneActive: Bool,
        enableIntro: Bool,
        pulseTrigger: Int,
        pulseStrength: Double
    ) {
        let parametersChanged = targetParameters != parameters
        let motionChanged = self.reduceMotion != reduceMotion
        let activeChanged = self.isSceneActive != isSceneActive
        let firstSetup = !hasConfigured
        hasConfigured = true

        if firstSetup {
            lastPulseTrigger = pulseTrigger
            self.activity = parameters.energy
            self.speed = parameters.speed
            self.flowSpeed = parameters.flowSpeed
            self.waviness = parameters.waviness
            self.spread = parameters.spread
            self.intro = (enableIntro && !reduceMotion) ? 0.0 : 1.0
        }

        self.targetParameters = parameters
        self.reduceMotion = reduceMotion
        self.enableIntro = enableIntro
        self.isSceneActive = isSceneActive

        if pulseTrigger != lastPulseTrigger {
            lastPulseTrigger = pulseTrigger
            if !reduceMotion && canRender {
                triggerPulse(strength: pulseStrength)
            }
        }

        renderer?.isBackgrounded = !canRender

        if !canRender {
            stopDisplayLink()
            return
        }

        if reduceMotion {
            stopDisplayLink()
            applyStaticState()
            if motionChanged || parametersChanged || activeChanged || firstSetup {
                renderOnce()
            }
            return
        }

        startDisplayLink()
        if motionChanged || activeChanged {
            renderOnce()
        }
    }

    func handleDrawableGeometryChanged() {
        guard canRender else { return }
        if reduceMotion {
            applyStaticState()
            renderOnce()
        } else {
            renderOnce()
        }
    }

    private func triggerPulse(strength: Double) {
        pulseVelocity += 3.6 * strength
        burst = min(1.12, burst + 0.45 * strength)
    }

    private func handleAppInactive(drainGPU: Bool) {
        isAppBackgroundOrResigning = true
        stopDisplayLink()
        renderer?.isBackgrounded = true
        if drainGPU {
            renderer?.drainInFlightCommandBuffers()
        }
    }

    private func handleAppActive() {
        isAppBackgroundOrResigning = false
        renderer?.isBackgrounded = !canRender
        guard canRender else { return }
        if reduceMotion {
            applyStaticState()
            renderOnce()
        } else {
            startDisplayLink()
            renderOnce()
        }
    }

    private func applyStaticState() {
        intro = 1.0
        clock = 0.8
        flowPhase = 0.6
        leanX = 0.0
        leanY = 0.0
        pulseValue = 0.0
        pulseVelocity = 0.0
        burst = 0.0
        activity = clampDouble(targetParameters.energy, min: 0.0, max: 1.0)
        pace = activity
        speed = targetParameters.speed
        flowSpeed = targetParameters.flowSpeed
        waviness = targetParameters.waviness
        spread = targetParameters.spread
    }

    private func effectiveFrameRateRange() -> CAFrameRateRange {
        if SystemPerformanceMonitor.shared.isConstrained {
            return CAFrameRateRange(minimum: 20, maximum: 30, preferred: 30)
        }
        return CAFrameRateRange(minimum: 30, maximum: 60, preferred: 60)
    }

    private func updateFrameRatePreference() {
        displayLink?.preferredFrameRateRange = effectiveFrameRateRange()
    }

    private func startDisplayLink() {
        guard !reduceMotion, canRender else { return }
        if let existing = displayLink {
            if existing.isPaused {
                lastTimestamp = 0
                existing.isPaused = false
            }
            return
        }
        let linkProxy = StrandsOrbDisplayLinkProxy()
        linkProxy.onTick = { [weak self] link in
            guard let self else {
                link.invalidate()
                return
            }
            self.step(timestamp: link.timestamp)
        }
        let link = CADisplayLink(target: linkProxy, selector: #selector(StrandsOrbDisplayLinkProxy.handleFrame(_:)))
        link.preferredFrameRateRange = effectiveFrameRateRange()
        link.add(to: .main, forMode: .common)
        displayLink = link
        proxy = linkProxy
        lastTimestamp = 0
    }

    private func stopDisplayLink() {
        displayLink?.invalidate()
        displayLink = nil
        proxy?.onTick = nil
        proxy = nil
        lastTimestamp = 0
    }

    private func step(timestamp: TimeInterval) {
        guard canRender, !reduceMotion else {
            stopDisplayLink()
            return
        }
        let dt = lastTimestamp > 0
            ? clampDouble(timestamp - lastTimestamp, min: 0.001, max: 0.05)
            : 0.016
        lastTimestamp = timestamp

        if introStartTimestamp < 0 {
            introStartTimestamp = timestamp
        }
        if enableIntro && intro < 1 {
            let introProgress = clampDouble((timestamp - introStartTimestamp) / 1.1, min: 0.0, max: 1.0)
            let inverse = 1.0 - introProgress
            intro = 1.0 - inverse * inverse * inverse
        } else {
            intro = 1.0
        }

        let smoothFactor = 1.0 - exp(-dt / 0.45)
        speed += (targetParameters.speed - speed) * smoothFactor
        flowSpeed += (targetParameters.flowSpeed - flowSpeed) * smoothFactor
        waviness += (targetParameters.waviness - waviness) * smoothFactor
        spread += (targetParameters.spread - spread) * smoothFactor

        pulseVelocity += (-170.0 * pulseValue - 14.0 * pulseVelocity) * dt
        pulseValue += pulseVelocity * dt
        burst *= exp(-dt / 0.45)

        let targetActivity = min(1.15, clampDouble(targetParameters.energy, min: 0.0, max: 1.0) + burst)
        let activityTau = targetActivity > activity ? 0.18 : 0.4
        activity += (targetActivity - activity) * (1.0 - exp(-dt / activityTau))
        pace += (min(1.0, activity) - pace) * (1.0 - exp(-dt / 0.7))

        clock += dt * speed * (0.65 + 1.45 * pace)
        flowPhase += dt * flowSpeed
        leanX = sin(flowPhase * 0.36) * 0.36
        leanY = cos(flowPhase * 0.48) * 0.28

        renderOnce()
    }

    private func renderOnce() {
        guard let renderer else { return }
        _ = renderer.render(uniforms: buildUniforms())
    }

    private func buildUniforms() -> StrandsOrbShaderUniforms {
        let level = clampDouble(activity, min: 0.0, max: 1.0)
        let appear = smoothStepDouble(0.0, 0.35, intro)
        let radiusEff = 0.42 * targetParameters.glassSize * (0.94 + 0.06 * intro) * (1.0 + 0.03 * pulseValue)

        let sway = 0.78 + 0.42 * pace
        let motionX = (0.24 * sin(0.56 * clock) + 0.1 * sin(1.18 * clock + 1.1)) * sway
        let motionY = 1.0 + (0.07 * sin(0.74 * clock) + 0.035 * sin(1.4 * clock + 0.4)) * sway
        let motionZ = 0.16 * sin(0.58 * clock + 1.6) * sway

        let amp: Double = level < 0.65
            ? (0.25 + 0.75 * smoothStepDouble(0.0, 0.65, level))
            : (1.0 + 0.12 * ((level - 0.65) / 0.35))
        let grow = clampDouble((amp - 0.25) / 0.75, min: 0.0, max: 1.25)
        let rimGain = targetParameters.rim * (1.0 + 0.4 * level)
        let bumpCenterX = 0.0437 + motionZ + leanX * 0.08

        let axisC0 = -0.2318 + leanY * 0.06
        let axisC1 = -0.2394 + leanX * 0.1
        let axisC2 = 0.2815 * targetParameters.amplitude
        let axisC3 = 0.3368 * targetParameters.amplitude

        let mintNx = 0.08 + 0.32 * sin(flowPhase * 0.55)
        let mintAxisNy = ((axisC3 * mintNx + axisC2) * mintNx + axisC1) * mintNx + axisC0 + 0.0333
        let mintScaleYInv = 1.0 / (0.0544 * (0.7 + 0.3 * min(amp, 1.0)))
        let mintGain = 1.4 * targetParameters.glow * smoothStepDouble(0.0, 0.6, amp)
        let lightGain = 2.4 * targetParameters.intensity * smoothStepDouble(0.0, 0.3, intro)

        let refractK = clampDouble(targetParameters.refraction, min: 0.0, max: 1.8)
        let invRefractDenom = 1.0 / (1.0 - 0.278 * refractK)

        return StrandsOrbShaderUniforms(
            resolution: SIMD4<Float>(1.0, 1.0, 0.0, 0.0),
            params0: SIMD4<Float>(
                Float(radiusEff),
                Float(1.0 / max(1.0, radiusEff)),
                Float(appear),
                Float(targetParameters.opacity)
            ),
            params1: SIMD4<Float>(
                Float(grow),
                Float(rimGain),
                Float(flowPhase * 0.92 - motionX),
                Float(bumpCenterX)
            ),
            params2: SIMD4<Float>(
                Float(axisC0),
                Float(axisC1),
                Float(axisC2),
                Float(axisC3)
            ),
            params3: SIMD4<Float>(
                Float(0.5324 * targetParameters.amplitude * grow * motionY),
                Float(spread * grow),
                Float(mintNx),
                Float(mintAxisNy)
            ),
            params4: SIMD4<Float>(
                Float(mintScaleYInv),
                Float(mintGain),
                Float(lightGain),
                0.0
            ),
            params5: SIMD4<Float>(
                Float(intro * 1.6),
                Float(refractK),
                Float(invRefractDenom),
                Float(waviness)
            ),
            palette: StrandsOrbPalettePrecomputer.palette
        )
    }

    private func clampDouble(_ value: Double, min lower: Double, max upper: Double) -> Double {
        Swift.min(upper, Swift.max(lower, value))
    }

    private func smoothStepDouble(_ edge0: Double, _ edge1: Double, _ value: Double) -> Double {
        let ratio = clampDouble((value - edge0) / (edge1 - edge0), min: 0.0, max: 1.0)
        return ratio * ratio * (3.0 - 2.0 * ratio)
    }
}

private struct StrandsOrbMetalRepresentable: UIViewRepresentable {
    let resources: StrandsOrbMetalResources
    let parameters: StrandsOrbParameters
    let reduceMotion: Bool
    let isSceneActive: Bool
    let enableIntro: Bool
    let pulseTrigger: Int
    let pulseStrength: Double

    @MainActor
    final class Coordinator {
        let driver = StrandsOrbDriver()
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeUIView(context: Context) -> StrandsOrbMetalHostView {
        let hostView = StrandsOrbMetalHostView(frame: .zero)
        let renderer = StrandsOrbMetalRenderer(resources: resources, layer: hostView.metalLayer)
        let driver = context.coordinator.driver
        hostView.onBoundsReady = { [weak driver] in
            driver?.handleDrawableGeometryChanged()
        }
        hostView.onWindowAttachmentChanged = { [weak driver] attached in
            driver?.setWindowAttached(attached)
        }
        driver.setWindowAttached(hostView.window != nil)
        driver.configure(
            parameters: parameters,
            reduceMotion: reduceMotion,
            isSceneActive: isSceneActive,
            enableIntro: enableIntro,
            pulseTrigger: pulseTrigger,
            pulseStrength: pulseStrength
        )
        driver.attach(renderer: renderer)
        return hostView
    }

    func updateUIView(_ uiView: StrandsOrbMetalHostView, context: Context) {
        uiView.updateDrawableGeometry()
        context.coordinator.driver.setWindowAttached(uiView.window != nil)
        context.coordinator.driver.configure(
            parameters: parameters,
            reduceMotion: reduceMotion,
            isSceneActive: isSceneActive,
            enableIntro: enableIntro,
            pulseTrigger: pulseTrigger,
            pulseStrength: pulseStrength
        )
    }

    static func dismantleUIView(_ uiView: StrandsOrbMetalHostView, coordinator: Coordinator) {
        uiView.onBoundsReady = nil
        uiView.onWindowAttachmentChanged = nil
        coordinator.driver.detach()
    }
}

private struct StrandsOrbFallbackView: View {
    let reduceMotion: Bool
    let isSceneActive: Bool

    @State private var breathe = false

    var body: some View {
        ZStack {
            LinearGradient(
                stops: [
                    .init(color: Color(white: 0.04), location: 0.54),
                    .init(color: Color(white: 0.106), location: 0.6525),
                    .init(color: Color(white: 0.25), location: 0.765),
                    .init(color: Color(white: 0.394), location: 0.8775),
                    .init(color: Color(white: 0.46), location: 0.99)
                ],
                startPoint: .top,
                endPoint: .bottom
            )
            EllipticalGradient(
                colors: [Color(red: 0.55, green: 0.93, blue: 1), Color(red: 0.15, green: 0.39, blue: 0.92), .clear],
                center: .center,
                endRadiusFraction: 0.5
            )
            .scaleEffect(x: 0.78, y: 0.42)
            .offset(y: 22)
            EllipticalGradient(
                colors: [Color(red: 1, green: 0.79, blue: 0.52), Color(red: 0.55, green: 0.42, blue: 1).opacity(0.65), .clear],
                center: .center,
                endRadiusFraction: 0.5
            )
            .scaleEffect(x: 0.88, y: 0.36)
            .offset(y: 8)
            EllipticalGradient(
                colors: [Color(red: 1, green: 0.95, blue: 0.87), .clear],
                center: .center,
                endRadiusFraction: 0.5
            )
            .scaleEffect(x: 0.84, y: 0.1)
            .offset(y: 18)
        }
        .clipShape(Circle())
        .mask {
            LinearGradient(
                stops: [
                    .init(color: .black, location: 0.54),
                    .init(color: .black.opacity(0.925), location: 0.6525),
                    .init(color: .black.opacity(0.76), location: 0.765),
                    .init(color: .black.opacity(0.595), location: 0.8775),
                    .init(color: .black.opacity(0.52), location: 0.99)
                ],
                startPoint: .top,
                endPoint: .bottom
            )
        }
        .scaleEffect(0.8736)
        .scaleEffect(breathe ? 1.015 : 0.985)
        .onChange(of: isSceneActive && !reduceMotion, initial: true) { _, animate in
            if animate {
                withAnimation(.easeInOut(duration: 1.7).repeatForever(autoreverses: true)) {
                    breathe = true
                }
            } else {
                breathe = false
            }
        }
    }
}

struct StrandsOrbView: View {
    var parameters: StrandsOrbParameters = StrandsOrbParameters()
    var pulseTrigger: Int = 0
    var pulseStrength: Double = 0.62
    var enableIntro: Bool = true
    var isVisible: Bool = true

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        let isActive = scenePhase == .active && isVisible

        Group {
            if let resources = StrandsOrbMetalShared.resources {
                StrandsOrbMetalRepresentable(
                    resources: resources,
                    parameters: parameters,
                    reduceMotion: reduceMotion,
                    isSceneActive: isActive,
                    enableIntro: enableIntro,
                    pulseTrigger: pulseTrigger,
                    pulseStrength: pulseStrength
                )
            } else {
                StrandsOrbFallbackView(
                    reduceMotion: reduceMotion,
                    isSceneActive: isActive
                )
                .opacity(parameters.opacity)
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
