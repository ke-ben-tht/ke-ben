import Metal
import Observation
import os
import QuartzCore
import SwiftUI
import UIKit

private struct BinaryHorizonFrame: Equatable {
    var time: Double = 0
    var intro: Double = 0
    var touchPoint: CGPoint = CGPoint(x: 0.5, y: 0.5)
    var touchStrength: Double = 0
}

private struct BinaryHorizonStyle {
    let isLight: Bool
    let gradientOpacity: Float
    let glyphOpacity: Float
    let density: Float
    let cellHeight: Float
    let depthOfField: Float
    let glow: Float

    init(scheme: ColorScheme, increasedContrast: Bool, width: CGFloat) {
        let light = scheme == .light
        self.isLight = light
        self.gradientOpacity = light
            ? (increasedContrast ? 0.20 : 0.34)
            : (increasedContrast ? 0.56 : 0.78)
        self.glyphOpacity = light
            ? (increasedContrast ? 0.26 : 0.46)
            : (increasedContrast ? 0.34 : 0.54)
        self.density = 0.68
        self.cellHeight = width < 500 ? 17.0 : 20.0
        self.depthOfField = 0.55
        self.glow = increasedContrast ? 0.15 : 0.35
    }
}

private struct BinaryHorizonUniformsBuffer {
    var viewportGeometry: SIMD4<Float>
    var skyGeometry: SIMD4<Float>
    var gridGeom: SIMD4<Float>
    var cellParams: SIMD4<Float>
    var animParams: SIMD4<Float>
    var renderStyle: SIMD4<Float>
    var effectStyle: SIMD4<Float>
    var canvasColor: SIMD4<Float>
    var viewportInfo: SIMD4<Float>
    var touchInfo: SIMD4<Float>

    let cols: Int
    let rows: Int
    let isLight: Bool

    init(
        size: CGSize,
        frame: BinaryHorizonFrame,
        scheme: ColorScheme,
        increasedContrast: Bool
    ) {
        let safeWidth = Float(max(size.width, 1))
        let safeHeight = Float(max(size.height, 1))
        let aspect = safeWidth / safeHeight
        let span = 0.5 * max(aspect, 0.54)
        let currentTime = Float(frame.time)
        let smoothAspect = Self.smoothstep(edge0: 0.6, edge1: 1.2, value: aspect)
        let skySpanX = (0.68 * aspect) * (1.0 - smoothAspect) + (0.95 * span) * smoothAspect
        let archWaveA = sin(currentTime * 0.6)
        let archWaveB = sin(currentTime * 0.31)
        let sunX = 0.08 * archWaveB * skySpanX
        let sunY: Float = 0.58

        let style = BinaryHorizonStyle(scheme: scheme, increasedContrast: increasedContrast, width: size.width)
        let cellHeight = style.cellHeight
        let cellWidth = cellHeight * 0.60
        let colsFloat = max(ceil(safeWidth / cellWidth), 1.0)
        let rowsFloat = max(ceil(safeHeight / cellHeight), 1.0)
        let gridOffsetX = (safeWidth - colsFloat * cellWidth) * 0.5
        let gridOffsetY = (safeHeight - rowsFloat * cellHeight) * 0.5

        let touchX = (Float(frame.touchPoint.x) - 0.5) * aspect
        let touchY = (1.0 - Float(frame.touchPoint.y)) - 0.5

        let canvasRgb: SIMD4<Float>
        if style.isLight {
            canvasRgb = increasedContrast
                ? SIMD4<Float>(0.949, 0.937, 0.918, 1.0)
                : SIMD4<Float>(0.969, 0.961, 0.949, 1.0)
        } else {
            canvasRgb = increasedContrast
                ? SIMD4<Float>(0.0, 0.0, 0.0, 1.0)
                : SIMD4<Float>(0.059, 0.067, 0.090, 1.0)
        }

        self.viewportGeometry = SIMD4<Float>(1.0 / safeWidth, 1.0 / safeHeight, aspect, 1.0 / span)
        self.skyGeometry = SIMD4<Float>(1.0 / max(skySpanX, 0.18), 1.0 / 0.72, sunX, sunY)
        self.gridGeom = SIMD4<Float>(gridOffsetX, gridOffsetY, 1.0 / cellWidth, 1.0 / cellHeight)
        self.cellParams = SIMD4<Float>(cellWidth, cellHeight, 0.75 / max(cellHeight, 1.0), floor(currentTime * 10.0))
        self.animParams = SIMD4<Float>(currentTime * 0.3, -currentTime * 0.24, -0.52 + 0.018 * archWaveA, Float(frame.intro))
        self.renderStyle = SIMD4<Float>(style.isLight ? 1.0 : 0.0, style.gradientOpacity, style.glyphOpacity, style.density)
        self.effectStyle = SIMD4<Float>(style.depthOfField, style.glow, Float(frame.touchStrength), 0.0)
        self.canvasColor = canvasRgb
        self.viewportInfo = SIMD4<Float>(safeWidth, safeHeight, colsFloat, rowsFloat)
        self.touchInfo = SIMD4<Float>(touchX, touchY, 0.0, 0.0)
        self.cols = Int(colsFloat)
        self.rows = Int(rowsFloat)
        self.isLight = style.isLight
    }

    private static func smoothstep(edge0: Float, edge1: Float, value: Float) -> Float {
        let clamped = min(max((value - edge0) / (edge1 - edge0), 0.0), 1.0)
        return clamped * clamped * (3.0 - 2.0 * clamped)
    }
}

private struct BinaryHorizonShaderUniforms {
    var viewportGeometry: SIMD4<Float>
    var skyGeometry: SIMD4<Float>
    var gridGeom: SIMD4<Float>
    var cellParams: SIMD4<Float>
    var animParams: SIMD4<Float>
    var renderStyle: SIMD4<Float>
    var effectStyle: SIMD4<Float>
    var canvasColor: SIMD4<Float>
    var viewportInfo: SIMD4<Float>
    var touchInfo: SIMD4<Float>

    init(from buffer: BinaryHorizonUniformsBuffer) {
        self.viewportGeometry = buffer.viewportGeometry
        self.skyGeometry = buffer.skyGeometry
        self.gridGeom = buffer.gridGeom
        self.cellParams = buffer.cellParams
        self.animParams = buffer.animParams
        self.renderStyle = buffer.renderStyle
        self.effectStyle = buffer.effectStyle
        self.canvasColor = buffer.canvasColor
        self.viewportInfo = buffer.viewportInfo
        self.touchInfo = buffer.touchInfo
    }
}

private enum BinaryHorizonRampLUTBuilder {
    private static let lutWidth = 64

    private static let lightRamp: [SIMD3<Float>] = [
        SIMD3<Float>(0.463146, -0.015378, -0.232683),
        SIMD3<Float>(0.979608, 0.000559, -0.009532),
        SIMD3<Float>(0.860185, -0.036043, -0.066841),
        SIMD3<Float>(0.753513, -0.084300, -0.110505)
    ]

    private static let darkRamp: [SIMD3<Float>] = [
        SIMD3<Float>(0.253141, -0.006603, -0.105369),
        SIMD3<Float>(0.403894, -0.016117, -0.179909),
        SIMD3<Float>(0.513065, -0.028124, -0.196267),
        SIMD3<Float>(0.753513, -0.084300, -0.110505)
    ]

    static func makeTexture(device: MTLDevice, isLight: Bool) -> MTLTexture? {
        let descriptor = MTLTextureDescriptor()
        descriptor.textureType = .type1D
        descriptor.pixelFormat = .rgba16Unorm
        descriptor.width = lutWidth
        descriptor.height = 1
        descriptor.depth = 1
        descriptor.mipmapLevelCount = 1
        descriptor.storageMode = .shared
        descriptor.usage = .shaderRead

        guard let texture = device.makeTexture(descriptor: descriptor) else { return nil }
        let ramp = isLight ? lightRamp : darkRamp
        var texels = [UInt16](repeating: 0, count: lutWidth * 4)

        for index in 0..<lutWidth {
            let param = Float(index) / Float(lutWidth - 1)
            let scaled = min(max(smoothstep(0.3, 1.0, param) * 3.0, 0.0), 2.999)
            let stopIndex = min(Int(floor(scaled)), 2)
            let fraction = min(max(scaled - Float(stopIndex), 0.0), 1.0)
            let lab = ramp[stopIndex] * (1.0 - fraction) + ramp[stopIndex + 1] * fraction
            let srgb = encodeSrgb(oklabToLinearRgb(lab))
            let alpha = smoothstep(0.0, 0.38, param)

            let base = index * 4
            texels[base] = toUnorm16(srgb.x)
            texels[base + 1] = toUnorm16(srgb.y)
            texels[base + 2] = toUnorm16(srgb.z)
            texels[base + 3] = toUnorm16(alpha)
        }

        texels.withUnsafeBytes { rawBuffer in
            guard let baseAddress = rawBuffer.baseAddress else { return }
            texture.replace(
                region: MTLRegionMake1D(0, lutWidth),
                mipmapLevel: 0,
                withBytes: baseAddress,
                bytesPerRow: 0
            )
        }
        return texture
    }

    private static func smoothstep(_ edge0: Float, _ edge1: Float, _ value: Float) -> Float {
        let clamped = min(max((value - edge0) / (edge1 - edge0), 0.0), 1.0)
        return clamped * clamped * (3.0 - 2.0 * clamped)
    }

    private static func oklabToLinearRgb(_ lab: SIMD3<Float>) -> SIMD3<Float> {
        var coneL = lab.x + 0.39633778 * lab.y + 0.21580376 * lab.z
        var coneM = lab.x - 0.10556135 * lab.y - 0.06385417 * lab.z
        var coneS = lab.x - 0.08948418 * lab.y - 1.29148555 * lab.z
        coneL = coneL * coneL * coneL
        coneM = coneM * coneM * coneM
        coneS = coneS * coneS * coneS
        return SIMD3<Float>(
            4.07674166 * coneL - 3.30771159 * coneM + 0.23096993 * coneS,
            -1.26843800 * coneL + 2.60975740 * coneM - 0.34131940 * coneS,
            -0.00419609 * coneL - 0.70341861 * coneM + 1.70761470 * coneS
        )
    }

    private static func encodeSrgbChannel(_ linear: Float) -> Float {
        let clamped = min(max(linear, 0.0), 1.0)
        if clamped <= 0.0031308 {
            return clamped * 12.92
        }
        return min(max(1.055 * pow(clamped, 1.0 / 2.4) - 0.055, 0.0), 1.0)
    }

    private static func encodeSrgb(_ linear: SIMD3<Float>) -> SIMD3<Float> {
        SIMD3<Float>(
            encodeSrgbChannel(linear.x),
            encodeSrgbChannel(linear.y),
            encodeSrgbChannel(linear.z)
        )
    }

    private static func toUnorm16(_ value: Float) -> UInt16 {
        let clamped = min(max(value, 0.0), 1.0)
        return UInt16((clamped * 65535.0).rounded())
    }
}

private struct UncheckedMetalValue<Value>: @unchecked Sendable {
    let value: Value
}

private enum BinaryHorizonPipelineSlot: Sendable {
    case field(UncheckedMetalValue<MTLRenderPipelineState?>)
    case fieldSteady(UncheckedMetalValue<MTLRenderPipelineState?>)
    case cellGrid(UncheckedMetalValue<MTLComputePipelineState?>)
    case composite(UncheckedMetalValue<MTLRenderPipelineState?>)
    case compositeSteady(UncheckedMetalValue<MTLRenderPipelineState?>)
    case parabolicBlur(UncheckedMetalValue<MTLRenderPipelineState?>)
    case parabolicPassthrough(UncheckedMetalValue<MTLRenderPipelineState?>)
    case parabolicDomeOnly(UncheckedMetalValue<MTLRenderPipelineState?>)
    case parabolicCircleOnly(UncheckedMetalValue<MTLRenderPipelineState?>)
    case parabolicMorph(UncheckedMetalValue<MTLRenderPipelineState?>)
}

@MainActor
@Observable
private final class BinaryHorizonMetalShared {
    static let shared = BinaryHorizonMetalShared()

    private struct CacheState {
        var started = false
        var resources: BinaryHorizonMetalResources?
    }

    @ObservationIgnored private let cacheLock = OSAllocatedUnfairLock(initialState: CacheState())
    private(set) var loadedResources: BinaryHorizonMetalResources?

    static var resources: BinaryHorizonMetalResources? {
        shared.resourcesOrTriggerLoad()
    }

    private func resourcesOrTriggerLoad() -> BinaryHorizonMetalResources? {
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
                let built = await BinaryHorizonMetalResources.buildAsync()
                lock.withLock { $0.resources = built }
                await MainActor.run {
                    BinaryHorizonMetalShared.shared.loadedResources = built
                }
            }
        }
        return nil
    }
}

private struct ParabolicBlurShaderUniforms {
    var stepOffsets: SIMD4<Float>
    var mipParams: SIMD4<Float>
}

private final class BinaryHorizonMetalResources: @unchecked Sendable {
    let device: MTLDevice
    let commandQueue: MTLCommandQueue
    let horizonFieldPipeline: MTLRenderPipelineState
    let horizonFieldSteadyPipeline: MTLRenderPipelineState
    let cellGridPipeline: MTLComputePipelineState
    let compositePipeline: MTLRenderPipelineState
    let compositeSteadyPipeline: MTLRenderPipelineState
    let parabolicBlurPipeline: MTLRenderPipelineState?
    let parabolicPassthroughPipeline: MTLRenderPipelineState?
    let parabolicDomeOnlyPipeline: MTLRenderPipelineState?
    let parabolicCircleOnlyPipeline: MTLRenderPipelineState?
    let parabolicMorphPipeline: MTLRenderPipelineState?
    let lightRampLUT: MTLTexture
    let darkRampLUT: MTLTexture

    var supportsParabolicDome: Bool {
        parabolicPassthroughPipeline != nil
            && parabolicDomeOnlyPipeline != nil
            && parabolicCircleOnlyPipeline != nil
            && parabolicMorphPipeline != nil
    }

    func parabolicDomePipeline(for mode: ParabolicDomePipelineMode) -> MTLRenderPipelineState? {
        switch mode {
        case .parabola:
            return parabolicDomeOnlyPipeline
        case .circle:
            return parabolicCircleOnlyPipeline
        case .morphing:
            return parabolicMorphPipeline
        }
    }

    private init(
        device: MTLDevice,
        commandQueue: MTLCommandQueue,
        horizonFieldPipeline: MTLRenderPipelineState,
        horizonFieldSteadyPipeline: MTLRenderPipelineState,
        cellGridPipeline: MTLComputePipelineState,
        compositePipeline: MTLRenderPipelineState,
        compositeSteadyPipeline: MTLRenderPipelineState,
        parabolicBlurPipeline: MTLRenderPipelineState?,
        parabolicPassthroughPipeline: MTLRenderPipelineState?,
        parabolicDomeOnlyPipeline: MTLRenderPipelineState?,
        parabolicCircleOnlyPipeline: MTLRenderPipelineState?,
        parabolicMorphPipeline: MTLRenderPipelineState?,
        lightRampLUT: MTLTexture,
        darkRampLUT: MTLTexture
    ) {
        self.device = device
        self.commandQueue = commandQueue
        self.horizonFieldPipeline = horizonFieldPipeline
        self.horizonFieldSteadyPipeline = horizonFieldSteadyPipeline
        self.cellGridPipeline = cellGridPipeline
        self.compositePipeline = compositePipeline
        self.compositeSteadyPipeline = compositeSteadyPipeline
        self.parabolicBlurPipeline = parabolicBlurPipeline
        self.parabolicPassthroughPipeline = parabolicPassthroughPipeline
        self.parabolicDomeOnlyPipeline = parabolicDomeOnlyPipeline
        self.parabolicCircleOnlyPipeline = parabolicCircleOnlyPipeline
        self.parabolicMorphPipeline = parabolicMorphPipeline
        self.lightRampLUT = lightRampLUT
        self.darkRampLUT = darkRampLUT
    }

    static func buildAsync() async -> BinaryHorizonMetalResources? {
        guard let device = MTLCreateSystemDefaultDevice(),
              let commandQueue = device.makeCommandQueue(),
              let library = device.makeDefaultLibrary(),
              let vertexFunc = library.makeFunction(name: "horizonFullscreenVertex"),
              let fieldFragFunc = library.makeFunction(name: "horizonFieldFragment"),
              let fieldSteadyFragFunc = library.makeFunction(name: "horizonFieldSteadyFragment"),
              let cellKernelFunc = library.makeFunction(name: "horizonCellGridKernel"),
              let compositeFragFunc = library.makeFunction(name: "horizonCompositeFragment"),
              let compositeSteadyFragFunc = library.makeFunction(name: "horizonCompositeSteadyFragment"),
              let lightLUT = BinaryHorizonRampLUTBuilder.makeTexture(device: device, isLight: true),
              let darkLUT = BinaryHorizonRampLUTBuilder.makeTexture(device: device, isLight: false)
        else {
            return nil
        }

        let deviceBox = UncheckedMetalValue(value: device)
        let libraryBox = UncheckedMetalValue(value: library)
        let vertexBox = UncheckedMetalValue(value: vertexFunc)
        let fieldFragBox = UncheckedMetalValue(value: fieldFragFunc)
        let fieldSteadyFragBox = UncheckedMetalValue(value: fieldSteadyFragFunc)
        let cellKernelBox = UncheckedMetalValue(value: cellKernelFunc)
        let compositeFragBox = UncheckedMetalValue(value: compositeFragFunc)
        let compositeSteadyFragBox = UncheckedMetalValue(value: compositeSteadyFragFunc)
        let parabolicDomeVertexBox = library.makeFunction(name: "parabolicDomeVertex").map(UncheckedMetalValue.init)
        let blurFragmentBox = library.makeFunction(name: "parabolicDomeBlurFragment").map(UncheckedMetalValue.init)
        let parabolicRectVertexBox = library.makeFunction(name: "parabolicRectVertex").map(UncheckedMetalValue.init)
        let passthroughFragmentBox = library.makeFunction(name: "parabolicPassthroughFragment").map(UncheckedMetalValue.init)

        var fieldPipeline: MTLRenderPipelineState?
        var fieldSteadyPipeline: MTLRenderPipelineState?
        var gridPipeline: MTLComputePipelineState?
        var builtCompositePipeline: MTLRenderPipelineState?
        var builtCompositeSteadyPipeline: MTLRenderPipelineState?
        var parabolicBlur: MTLRenderPipelineState?
        var parabolicPassthrough: MTLRenderPipelineState?
        var parabolicDomeOnly: MTLRenderPipelineState?
        var parabolicCircleOnly: MTLRenderPipelineState?
        var parabolicMorph: MTLRenderPipelineState?

        await withTaskGroup(of: BinaryHorizonPipelineSlot.self) { group in
            group.addTask(priority: .userInitiated) {
                let descriptor = MTLRenderPipelineDescriptor()
                descriptor.vertexFunction = vertexBox.value
                descriptor.fragmentFunction = fieldFragBox.value
                descriptor.colorAttachments[0].pixelFormat = .rgba8Unorm
                descriptor.colorAttachments[1].pixelFormat = .r8Unorm
                return .field(UncheckedMetalValue(value: try? deviceBox.value.makeRenderPipelineState(descriptor: descriptor)))
            }
            group.addTask(priority: .userInitiated) {
                let descriptor = MTLRenderPipelineDescriptor()
                descriptor.vertexFunction = vertexBox.value
                descriptor.fragmentFunction = fieldSteadyFragBox.value
                descriptor.colorAttachments[0].pixelFormat = .rgba8Unorm
                return .fieldSteady(UncheckedMetalValue(value: try? deviceBox.value.makeRenderPipelineState(descriptor: descriptor)))
            }
            group.addTask(priority: .userInitiated) {
                return .cellGrid(UncheckedMetalValue(value: try? deviceBox.value.makeComputePipelineState(function: cellKernelBox.value)))
            }
            group.addTask(priority: .userInitiated) {
                let descriptor = MTLRenderPipelineDescriptor()
                descriptor.vertexFunction = vertexBox.value
                descriptor.fragmentFunction = compositeFragBox.value
                descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm
                return .composite(UncheckedMetalValue(value: try? deviceBox.value.makeRenderPipelineState(descriptor: descriptor)))
            }
            group.addTask(priority: .userInitiated) {
                let descriptor = MTLRenderPipelineDescriptor()
                descriptor.vertexFunction = vertexBox.value
                descriptor.fragmentFunction = compositeSteadyFragBox.value
                descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm
                return .compositeSteady(UncheckedMetalValue(value: try? deviceBox.value.makeRenderPipelineState(descriptor: descriptor)))
            }
            if let parabolicDomeVertexBox, let blurFragmentBox {
                group.addTask(priority: .userInitiated) {
                    let descriptor = MTLRenderPipelineDescriptor()
                    descriptor.vertexFunction = parabolicDomeVertexBox.value
                    descriptor.fragmentFunction = blurFragmentBox.value
                    descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm
                    return .parabolicBlur(UncheckedMetalValue(value: try? deviceBox.value.makeRenderPipelineState(descriptor: descriptor)))
                }
            }
            if let parabolicRectVertexBox {
                if let passthroughFragmentBox {
                    group.addTask(priority: .userInitiated) {
                        let descriptor = MTLRenderPipelineDescriptor()
                        descriptor.vertexFunction = parabolicRectVertexBox.value
                        descriptor.fragmentFunction = passthroughFragmentBox.value
                        descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm
                        return .parabolicPassthrough(UncheckedMetalValue(value: try? deviceBox.value.makeRenderPipelineState(descriptor: descriptor)))
                    }
                }
                group.addTask(priority: .userInitiated) {
                    let built = Self.makeParabolicDomePipeline(
                        device: deviceBox.value,
                        library: libraryBox.value,
                        vertexFunction: parabolicRectVertexBox.value,
                        mode: .parabola
                    )
                    return .parabolicDomeOnly(UncheckedMetalValue(value: built))
                }
                group.addTask(priority: .userInitiated) {
                    let built = Self.makeParabolicDomePipeline(
                        device: deviceBox.value,
                        library: libraryBox.value,
                        vertexFunction: parabolicRectVertexBox.value,
                        mode: .circle
                    )
                    return .parabolicCircleOnly(UncheckedMetalValue(value: built))
                }
                group.addTask(priority: .userInitiated) {
                    let built = Self.makeParabolicDomePipeline(
                        device: deviceBox.value,
                        library: libraryBox.value,
                        vertexFunction: parabolicRectVertexBox.value,
                        mode: .morphing
                    )
                    return .parabolicMorph(UncheckedMetalValue(value: built))
                }
            }

            for await result in group {
                switch result {
                case .field(let box): fieldPipeline = box.value
                case .fieldSteady(let box): fieldSteadyPipeline = box.value
                case .cellGrid(let box): gridPipeline = box.value
                case .composite(let box): builtCompositePipeline = box.value
                case .compositeSteady(let box): builtCompositeSteadyPipeline = box.value
                case .parabolicBlur(let box): parabolicBlur = box.value
                case .parabolicPassthrough(let box): parabolicPassthrough = box.value
                case .parabolicDomeOnly(let box): parabolicDomeOnly = box.value
                case .parabolicCircleOnly(let box): parabolicCircleOnly = box.value
                case .parabolicMorph(let box): parabolicMorph = box.value
                }
            }
        }

        guard let fieldPipeline,
              let fieldSteadyPipeline,
              let gridPipeline,
              let builtCompositePipeline,
              let builtCompositeSteadyPipeline else {
            return nil
        }

        return BinaryHorizonMetalResources(
            device: device,
            commandQueue: commandQueue,
            horizonFieldPipeline: fieldPipeline,
            horizonFieldSteadyPipeline: fieldSteadyPipeline,
            cellGridPipeline: gridPipeline,
            compositePipeline: builtCompositePipeline,
            compositeSteadyPipeline: builtCompositeSteadyPipeline,
            parabolicBlurPipeline: parabolicBlur,
            parabolicPassthroughPipeline: parabolicPassthrough,
            parabolicDomeOnlyPipeline: parabolicDomeOnly,
            parabolicCircleOnlyPipeline: parabolicCircleOnly,
            parabolicMorphPipeline: parabolicMorph,
            lightRampLUT: lightLUT,
            darkRampLUT: darkLUT
        )
    }

    private static func makeParabolicDomePipeline(
        device: MTLDevice,
        library: MTLLibrary,
        vertexFunction: MTLFunction,
        mode: ParabolicDomePipelineMode
    ) -> MTLRenderPipelineState? {
        var modeRawValue = mode.rawValue
        let constantValues = MTLFunctionConstantValues()
        constantValues.setConstantValue(&modeRawValue, type: .int, index: 0)
        guard let fragmentFunction = try? library.makeFunction(
            name: "parabolicDomeFragment",
            constantValues: constantValues
        ) else {
            return nil
        }
        let descriptor = MTLRenderPipelineDescriptor()
        descriptor.vertexFunction = vertexFunction
        descriptor.fragmentFunction = fragmentFunction
        descriptor.colorAttachments[0].pixelFormat = .bgra8Unorm
        return try? device.makeRenderPipelineState(descriptor: descriptor)
    }
}

private struct HorizonBackdropCacheKey: Equatable {
    let frame: BinaryHorizonFrame
    let isDark: Bool
    let increasedContrast: Bool
    let drawableWidth: Int
    let drawableHeight: Int
    let scale: CGFloat
}

private struct PresentedFrameKey: Equatable {
    let backdropKey: HorizonBackdropCacheKey
    let useParabolicPass: Bool
    let domeUniforms: ParabolicDomeShaderUniforms?
}

private struct IntermediateTextureLayout: Equatable {
    let drawableWidth: Int
    let drawableHeight: Int
    let cols: Int
    let rows: Int
    let needsRevealTex: Bool
    let needsCompositeTex: Bool
    let needsBlurTex: Bool
}

@MainActor
private final class BinaryHorizonMetalRenderer {
    private let resources: BinaryHorizonMetalResources
    private weak var metalLayer: CAMetalLayer?
    private let fieldPassDescriptor: MTLRenderPassDescriptor
    private let fieldSteadyPassDescriptor: MTLRenderPassDescriptor
    private let compositePassDescriptor: MTLRenderPassDescriptor
    private let blurPassADescriptor: MTLRenderPassDescriptor
    private let blurPassBDescriptor: MTLRenderPassDescriptor
    private let domePassDescriptor: MTLRenderPassDescriptor
    private var horizonColorTex: MTLTexture?
    private var horizonRevealTex: MTLTexture?
    private var cellGridTex: MTLTexture?
    private var horizonCompositeTex: MTLTexture?
    private var horizonBlurTexA: MTLTexture?
    private var horizonBlurTexB: MTLTexture?
    private var cachedBackdropKey: HorizonBackdropCacheKey?
    private var cachedBlurValidRect: ParabolicPixelRect?
    private var cachedCompositeMipmapsValid = false
    private var lastPresentedKey: PresentedFrameKey?
    private var lastTextureLayout: IntermediateTextureLayout?
    private struct UncheckedCommandBufferBox: @unchecked Sendable {
        let buffer: MTLCommandBuffer
    }

    private final class InFlightCommandBufferTracker: @unchecked Sendable {
        private let lock = OSAllocatedUnfairLock<[ObjectIdentifier: UncheckedCommandBufferBox]>(initialState: [:])

        func track(_ commandBuffer: MTLCommandBuffer) -> ObjectIdentifier {
            let identifier = ObjectIdentifier(commandBuffer)
            let box = UncheckedCommandBufferBox(buffer: commandBuffer)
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

    private let inFlightSemaphore = DispatchSemaphore(value: 3)
    private let slotWaiterPending = OSAllocatedUnfairLock(initialState: false)
    private let inFlightCommandBuffers = InFlightCommandBufferTracker()
    private var isBackgrounded = false

    var scheme: ColorScheme = .light
    var increasedContrast = false
    var isCriticallyThrottled = false
    var domeInput = ParabolicDomeInput()
    var onFrameSlotAvailable: (() -> Void)?

    init(resources: BinaryHorizonMetalResources, layer: CAMetalLayer) {
        self.resources = resources
        self.metalLayer = layer

        let fieldPassDescriptor = MTLRenderPassDescriptor()
        fieldPassDescriptor.colorAttachments[0].loadAction = .dontCare
        fieldPassDescriptor.colorAttachments[0].storeAction = .store
        fieldPassDescriptor.colorAttachments[1].loadAction = .dontCare
        fieldPassDescriptor.colorAttachments[1].storeAction = .store
        self.fieldPassDescriptor = fieldPassDescriptor
        self.fieldSteadyPassDescriptor = Self.makeSingleAttachmentPassDescriptor()

        self.compositePassDescriptor = Self.makeSingleAttachmentPassDescriptor()
        self.blurPassADescriptor = Self.makeSingleAttachmentPassDescriptor()
        self.blurPassBDescriptor = Self.makeSingleAttachmentPassDescriptor()
        self.domePassDescriptor = Self.makeSingleAttachmentPassDescriptor()

        layer.device = resources.device
        layer.pixelFormat = .bgra8Unorm
        layer.framebufferOnly = true
        layer.presentsWithTransaction = false
        layer.maximumDrawableCount = 3
        layer.isOpaque = true
    }

    private static func makeSingleAttachmentPassDescriptor() -> MTLRenderPassDescriptor {
        let descriptor = MTLRenderPassDescriptor()
        descriptor.colorAttachments[0].loadAction = .dontCare
        descriptor.colorAttachments[0].storeAction = .store
        return descriptor
    }

    private static func clampedScissorRect(
        for rect: ParabolicPixelRect,
        width: Int,
        height: Int
    ) -> MTLScissorRect? {
        guard !rect.isEmpty, width > 0, height > 0 else { return nil }
        let minX = min(max(rect.minX, 0), width)
        let minY = min(max(rect.minY, 0), height)
        let maxX = min(max(rect.maxX, minX), width)
        let maxY = min(max(rect.maxY, minY), height)
        let scissorWidth = maxX - minX
        let scissorHeight = maxY - minY
        guard scissorWidth > 0, scissorHeight > 0 else { return nil }
        return MTLScissorRect(x: minX, y: minY, width: scissorWidth, height: scissorHeight)
    }

    func setBackgrounded(_ backgrounded: Bool) {
        isBackgrounded = backgrounded
    }

    func drainInFlightCommandBuffers() {
        inFlightCommandBuffers.waitUntilAllCompleted()
    }

    func invalidatePresentationCache() {
        lastPresentedKey = nil
    }

    func releaseTransientBackdropTextures() {
        horizonCompositeTex = nil
        horizonBlurTexA = nil
        horizonBlurTexB = nil
        cachedBackdropKey = nil
        cachedBlurValidRect = nil
        cachedCompositeMipmapsValid = false
        lastPresentedKey = nil
        lastTextureLayout = nil
    }

    func releaseAllIntermediateTextures() {
        horizonColorTex = nil
        horizonRevealTex = nil
        cellGridTex = nil
        releaseTransientBackdropTextures()
    }

    @discardableResult
    func render(frame: BinaryHorizonFrame) -> Bool {
        guard !isBackgrounded, UIApplication.shared.applicationState != .background else {
            return false
        }
        guard let metalLayer else { return false }
        let drawableWidth = Int(metalLayer.drawableSize.width)
        let drawableHeight = Int(metalLayer.drawableSize.height)
        guard drawableWidth > 0, drawableHeight > 0 else { return false }

        let scale = max(metalLayer.contentsScale, 1.0)
        let targetSize = CGSize(
            width: CGFloat(drawableWidth) / scale,
            height: CGFloat(drawableHeight) / scale
        )

        let wantsParabolicPass = domeInput.enabled && resources.supportsParabolicDome
        let domeUniforms: ParabolicDomeShaderUniforms? = wantsParabolicPass
            ? ParabolicDomeShaderUniforms(
                logicalSize: targetSize,
                drawableWidth: drawableWidth,
                drawableHeight: drawableHeight,
                scale: scale,
                scheme: scheme,
                increasedContrast: increasedContrast,
                input: domeInput
            )
            : nil
        let backdropKey = HorizonBackdropCacheKey(
            frame: frame,
            isDark: scheme == .dark,
            increasedContrast: increasedContrast,
            drawableWidth: drawableWidth,
            drawableHeight: drawableHeight,
            scale: scale
        )
        let needsRevealTex = frame.intro < 0.999
        let needsBlur = wantsParabolicPass && !isCriticallyThrottled && resources.parabolicBlurPipeline != nil
        if !needsBlur && (horizonBlurTexA != nil || horizonBlurTexB != nil) {
            horizonBlurTexA = nil
            horizonBlurTexB = nil
            cachedBlurValidRect = nil
            lastTextureLayout = nil
        }
        if !needsRevealTex && horizonRevealTex != nil {
            horizonRevealTex = nil
            lastTextureLayout = nil
        }
        let hasRequiredBlurTextures = !needsBlur || (horizonBlurTexA != nil && horizonBlurTexB != nil)
        let canReuseHorizonBackdrop = wantsParabolicPass
            && cachedBackdropKey == backdropKey
            && horizonCompositeTex != nil
            && hasRequiredBlurTextures
        let presentedKey = PresentedFrameKey(
            backdropKey: backdropKey,
            useParabolicPass: wantsParabolicPass,
            domeUniforms: domeUniforms
        )
        if presentedKey == lastPresentedKey && (!wantsParabolicPass || canReuseHorizonBackdrop) {
            return true
        }

        if inFlightSemaphore.wait(timeout: .now()) != .success {
            slotWaiterPending.withLock { $0 = true }
            if inFlightSemaphore.wait(timeout: .now()) != .success {
                return false
            }
            slotWaiterPending.withLock { $0 = false }
        }

        var uniformsBuffer: BinaryHorizonUniformsBuffer?
        if !canReuseHorizonBackdrop {
            let builtUniforms = BinaryHorizonUniformsBuffer(
                size: targetSize,
                frame: frame,
                scheme: scheme,
                increasedContrast: increasedContrast
            )
            ensureIntermediateTextures(
                drawableWidth: drawableWidth,
                drawableHeight: drawableHeight,
                cols: builtUniforms.cols,
                rows: builtUniforms.rows,
                needsRevealTex: needsRevealTex,
                needsCompositeTex: wantsParabolicPass,
                needsBlurTex: needsBlur
            )
            guard horizonColorTex != nil,
                  (!needsRevealTex || horizonRevealTex != nil),
                  cellGridTex != nil
            else {
                inFlightSemaphore.signal()
                return false
            }
            uniformsBuffer = builtUniforms
        }

        let useParabolicPass = wantsParabolicPass && horizonCompositeTex != nil && domeUniforms != nil

        guard let drawable = metalLayer.nextDrawable(),
              let commandBuffer = resources.commandQueue.makeCommandBuffer()
        else {
            inFlightSemaphore.signal()
            return false
        }

        let semaphore = inFlightSemaphore
        let waiterFlag = slotWaiterPending
        let bufferTracker = inFlightCommandBuffers
        let bufferID = bufferTracker.track(commandBuffer)
        commandBuffer.addCompletedHandler { [weak self] _ in
            bufferTracker.remove(bufferID)
            semaphore.signal()
            let shouldNotify = waiterFlag.withLock { pending -> Bool in
                let wasPending = pending
                pending = false
                return wasPending
            }
            guard shouldNotify, let renderer = self else { return }
            Task { @MainActor in
                renderer.onFrameSlotAvailable?()
            }
        }

        if !canReuseHorizonBackdrop,
           let uniformsBuffer,
           let horizonColorTex,
           let cellGridTex {
            var shaderUniforms = BinaryHorizonShaderUniforms(from: uniformsBuffer)
            let uniformsLength = MemoryLayout<BinaryHorizonShaderUniforms>.stride

            if needsRevealTex, let horizonRevealTex {
                fieldPassDescriptor.colorAttachments[0].texture = horizonColorTex
                fieldPassDescriptor.colorAttachments[1].texture = horizonRevealTex
                let fieldEncoder = commandBuffer.makeRenderCommandEncoder(descriptor: fieldPassDescriptor)
                fieldPassDescriptor.colorAttachments[0].texture = nil
                fieldPassDescriptor.colorAttachments[1].texture = nil
                if let fieldEncoder {
                    fieldEncoder.setRenderPipelineState(resources.horizonFieldPipeline)
                    fieldEncoder.setFragmentBytes(&shaderUniforms, length: uniformsLength, index: 0)
                    fieldEncoder.setFragmentTexture(
                        uniformsBuffer.isLight ? resources.lightRampLUT : resources.darkRampLUT,
                        index: 0
                    )
                    fieldEncoder.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
                    fieldEncoder.endEncoding()
                }
            } else {
                fieldSteadyPassDescriptor.colorAttachments[0].texture = horizonColorTex
                let fieldEncoder = commandBuffer.makeRenderCommandEncoder(descriptor: fieldSteadyPassDescriptor)
                fieldSteadyPassDescriptor.colorAttachments[0].texture = nil
                if let fieldEncoder {
                    fieldEncoder.setRenderPipelineState(resources.horizonFieldSteadyPipeline)
                    fieldEncoder.setFragmentBytes(&shaderUniforms, length: uniformsLength, index: 0)
                    fieldEncoder.setFragmentTexture(
                        uniformsBuffer.isLight ? resources.lightRampLUT : resources.darkRampLUT,
                        index: 0
                    )
                    fieldEncoder.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
                    fieldEncoder.endEncoding()
                }
            }

            if let computeEncoder = commandBuffer.makeComputeCommandEncoder() {
                computeEncoder.setComputePipelineState(resources.cellGridPipeline)
                computeEncoder.setBytes(&shaderUniforms, length: uniformsLength, index: 0)
                computeEncoder.setTexture(cellGridTex, index: 0)
                let threadsPerGroup = MTLSize(width: 8, height: 8, depth: 1)
                let threadgroups = MTLSize(
                    width: (uniformsBuffer.cols + 7) / 8,
                    height: (uniformsBuffer.rows + 7) / 8,
                    depth: 1
                )
                computeEncoder.dispatchThreadgroups(threadgroups, threadsPerThreadgroup: threadsPerGroup)
                computeEncoder.endEncoding()
            }

            compositePassDescriptor.colorAttachments[0].texture = useParabolicPass ? horizonCompositeTex : drawable.texture
            let compositeEncoder = commandBuffer.makeRenderCommandEncoder(descriptor: compositePassDescriptor)
            compositePassDescriptor.colorAttachments[0].texture = nil
            if let compositeEncoder {
                if needsRevealTex, let horizonRevealTex {
                    compositeEncoder.setRenderPipelineState(resources.compositePipeline)
                    compositeEncoder.setFragmentBytes(&shaderUniforms, length: uniformsLength, index: 0)
                    compositeEncoder.setFragmentTexture(horizonColorTex, index: 0)
                    compositeEncoder.setFragmentTexture(horizonRevealTex, index: 1)
                    compositeEncoder.setFragmentTexture(cellGridTex, index: 2)
                } else {
                    compositeEncoder.setRenderPipelineState(resources.compositeSteadyPipeline)
                    compositeEncoder.setFragmentBytes(&shaderUniforms, length: uniformsLength, index: 0)
                    compositeEncoder.setFragmentTexture(horizonColorTex, index: 0)
                    compositeEncoder.setFragmentTexture(cellGridTex, index: 1)
                }
                compositeEncoder.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
                compositeEncoder.endEncoding()
            }
            if useParabolicPass {
                cachedCompositeMipmapsValid = false
            }
        }

        if useParabolicPass,
           var activeDomeUniforms = domeUniforms,
           let horizonCompositeTex {
            let domeRect = activeDomeUniforms.conservativeDomeRect(
                drawableWidth: drawableWidth,
                drawableHeight: drawableHeight
            )
            var blurredBackdropTex: MTLTexture = horizonCompositeTex
            if !isCriticallyThrottled,
               let blurPipeline = resources.parabolicBlurPipeline,
               let blurTexA = horizonBlurTexA,
               let blurTexB = horizonBlurTexB {
                let blurRects = activeDomeUniforms.conservativeBlurRects(
                    domeRect: domeRect,
                    drawableWidth: drawableWidth,
                    drawableHeight: drawableHeight,
                    blurWidth: blurTexB.width,
                    blurHeight: blurTexB.height
                )
                if !canReuseHorizonBackdrop {
                    encodeBlurPasses(
                        commandBuffer: commandBuffer,
                        blurPipeline: blurPipeline,
                        compositeTex: horizonCompositeTex,
                        blurTexA: blurTexA,
                        blurTexB: blurTexB,
                        passARect: blurRects.passA,
                        passBRect: blurRects.passB
                    )
                    cachedBlurValidRect = blurRects.passB.isEmpty ? nil : blurRects.passB
                } else if !blurRects.passB.isEmpty
                    && !(cachedBlurValidRect?.contains(blurRects.passB) ?? false) {
                    let fullBlurRect = ParabolicPixelRect(
                        minX: 0,
                        minY: 0,
                        maxX: blurTexB.width,
                        maxY: blurTexB.height
                    )
                    encodeBlurPasses(
                        commandBuffer: commandBuffer,
                        blurPipeline: blurPipeline,
                        compositeTex: horizonCompositeTex,
                        blurTexA: blurTexA,
                        blurTexB: blurTexB,
                        passARect: fullBlurRect,
                        passBRect: fullBlurRect
                    )
                    cachedBlurValidRect = fullBlurRect
                }
                blurredBackdropTex = blurTexB
            } else {
                cachedBlurValidRect = nil
            }
            cachedBackdropKey = backdropKey

            let (stripUniformsValue, stripCount) = activeDomeUniforms.complementStripRects(
                domeRect: domeRect,
                drawableWidth: drawableWidth,
                drawableHeight: drawableHeight
            )
            domePassDescriptor.colorAttachments[0].texture = drawable.texture
            let domeEncoder = commandBuffer.makeRenderCommandEncoder(descriptor: domePassDescriptor)
            domePassDescriptor.colorAttachments[0].texture = nil
            if let domeEncoder {
                if stripCount > 0, let passthroughPipeline = resources.parabolicPassthroughPipeline {
                    var stripUniforms = stripUniformsValue
                    domeEncoder.setRenderPipelineState(passthroughPipeline)
                    domeEncoder.setVertexBytes(
                        &stripUniforms,
                        length: MemoryLayout<ParabolicRectsUniforms>.stride,
                        index: 0
                    )
                    domeEncoder.setFragmentTexture(horizonCompositeTex, index: 0)
                    domeEncoder.drawPrimitives(
                        type: .triangleStrip,
                        vertexStart: 0,
                        vertexCount: 4,
                        instanceCount: stripCount
                    )
                }

                if !domeRect.isEmpty,
                   let domePipeline = resources.parabolicDomePipeline(for: activeDomeUniforms.pipelineMode) {
                    var domeRectUniforms = activeDomeUniforms.singleRectUniforms(
                        rect: domeRect,
                        drawableWidth: drawableWidth,
                        drawableHeight: drawableHeight
                    )
                    domeEncoder.setRenderPipelineState(domePipeline)
                    domeEncoder.setVertexBytes(
                        &domeRectUniforms,
                        length: MemoryLayout<ParabolicRectsUniforms>.stride,
                        index: 0
                    )
                    domeEncoder.setFragmentBytes(
                        &activeDomeUniforms,
                        length: MemoryLayout<ParabolicDomeShaderUniforms>.stride,
                        index: 0
                    )
                    domeEncoder.setFragmentTexture(horizonCompositeTex, index: 0)
                    domeEncoder.setFragmentTexture(blurredBackdropTex, index: 1)
                    domeEncoder.drawPrimitives(
                        type: .triangleStrip,
                        vertexStart: 0,
                        vertexCount: 4
                    )
                }

                domeEncoder.endEncoding()
            }
        }

        lastPresentedKey = PresentedFrameKey(
            backdropKey: backdropKey,
            useParabolicPass: useParabolicPass,
            domeUniforms: useParabolicPass ? domeUniforms : nil
        )
        commandBuffer.present(drawable)
        commandBuffer.commit()
        return true
    }

    private func encodeBlurPasses(
        commandBuffer: MTLCommandBuffer,
        blurPipeline: MTLRenderPipelineState,
        compositeTex: MTLTexture,
        blurTexA: MTLTexture,
        blurTexB: MTLTexture,
        passARect: ParabolicPixelRect,
        passBRect: ParabolicPixelRect
    ) {
        if !cachedCompositeMipmapsValid && compositeTex.mipmapLevelCount > 1 {
            if let blitEncoder = commandBuffer.makeBlitCommandEncoder() {
                blitEncoder.generateMipmaps(for: compositeTex)
                blitEncoder.endEncoding()
                cachedCompositeMipmapsValid = true
            }
        }

        let sourceMipLevel = Float(max(0, compositeTex.mipmapLevelCount - 1))
        if let scissorA = Self.clampedScissorRect(
            for: passARect,
            width: blurTexA.width,
            height: blurTexA.height
        ) {
            let blurWidth = Float(max(blurTexA.width, 1))
            var horizontalUniforms = ParabolicBlurShaderUniforms(
                stepOffsets: SIMD4<Float>(
                    1.317495 / blurWidth,
                    0.0,
                    3.143600 / blurWidth,
                    0.0
                ),
                mipParams: SIMD4<Float>(sourceMipLevel, 0.0, 0.0, 0.0)
            )
            blurPassADescriptor.colorAttachments[0].texture = blurTexA
            let blurEncoderA = commandBuffer.makeRenderCommandEncoder(descriptor: blurPassADescriptor)
            blurPassADescriptor.colorAttachments[0].texture = nil
            if let blurEncoderA {
                blurEncoderA.setScissorRect(scissorA)
                blurEncoderA.setRenderPipelineState(blurPipeline)
                blurEncoderA.setFragmentBytes(
                    &horizontalUniforms,
                    length: MemoryLayout<ParabolicBlurShaderUniforms>.stride,
                    index: 0
                )
                blurEncoderA.setFragmentTexture(compositeTex, index: 0)
                blurEncoderA.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
                blurEncoderA.endEncoding()
            }
        }

        if let scissorB = Self.clampedScissorRect(
            for: passBRect,
            width: blurTexB.width,
            height: blurTexB.height
        ) {
            let blurHeight = Float(max(blurTexA.height, 1))
            var verticalUniforms = ParabolicBlurShaderUniforms(
                stepOffsets: SIMD4<Float>(
                    0.0,
                    1.317495 / blurHeight,
                    0.0,
                    3.143600 / blurHeight
                ),
                mipParams: .zero
            )
            blurPassBDescriptor.colorAttachments[0].texture = blurTexB
            let blurEncoderB = commandBuffer.makeRenderCommandEncoder(descriptor: blurPassBDescriptor)
            blurPassBDescriptor.colorAttachments[0].texture = nil
            if let blurEncoderB {
                blurEncoderB.setScissorRect(scissorB)
                blurEncoderB.setRenderPipelineState(blurPipeline)
                blurEncoderB.setFragmentBytes(
                    &verticalUniforms,
                    length: MemoryLayout<ParabolicBlurShaderUniforms>.stride,
                    index: 0
                )
                blurEncoderB.setFragmentTexture(blurTexA, index: 0)
                blurEncoderB.drawPrimitives(type: .triangle, vertexStart: 0, vertexCount: 3)
                blurEncoderB.endEncoding()
            }
        }
    }

    private func ensureIntermediateTextures(
        drawableWidth: Int,
        drawableHeight: Int,
        cols: Int,
        rows: Int,
        needsRevealTex: Bool,
        needsCompositeTex: Bool,
        needsBlurTex: Bool
    ) {
        let safeCols = max(1, cols)
        let safeRows = max(1, rows)
        let layout = IntermediateTextureLayout(
            drawableWidth: drawableWidth,
            drawableHeight: drawableHeight,
            cols: safeCols,
            rows: safeRows,
            needsRevealTex: needsRevealTex,
            needsCompositeTex: needsCompositeTex,
            needsBlurTex: needsBlurTex
        )
        if lastTextureLayout == layout {
            return
        }

        let lowResWidth = max(1, Int((Double(drawableWidth) * 0.3).rounded()))
        let lowResHeight = max(1, Int((Double(drawableHeight) * 0.3).rounded()))

        if horizonColorTex?.width != lowResWidth || horizonColorTex?.height != lowResHeight {
            let colorDescriptor = MTLTextureDescriptor.texture2DDescriptor(
                pixelFormat: .rgba8Unorm,
                width: lowResWidth,
                height: lowResHeight,
                mipmapped: false
            )
            colorDescriptor.storageMode = .private
            colorDescriptor.usage = [.renderTarget, .shaderRead]
            horizonColorTex = resources.device.makeTexture(descriptor: colorDescriptor)
        }

        if needsRevealTex {
            if horizonRevealTex?.width != lowResWidth || horizonRevealTex?.height != lowResHeight {
                let revealDescriptor = MTLTextureDescriptor.texture2DDescriptor(
                    pixelFormat: .r8Unorm,
                    width: lowResWidth,
                    height: lowResHeight,
                    mipmapped: false
                )
                revealDescriptor.storageMode = .private
                revealDescriptor.usage = [.renderTarget, .shaderRead]
                horizonRevealTex = resources.device.makeTexture(descriptor: revealDescriptor)
            }
        } else {
            horizonRevealTex = nil
        }

        if cellGridTex?.width != safeCols || cellGridTex?.height != safeRows {
            let gridDescriptor = MTLTextureDescriptor.texture2DDescriptor(
                pixelFormat: .rgba8Unorm,
                width: safeCols,
                height: safeRows,
                mipmapped: false
            )
            gridDescriptor.storageMode = .private
            gridDescriptor.usage = [.shaderWrite, .shaderRead]
            cellGridTex = resources.device.makeTexture(descriptor: gridDescriptor)
        }

        if needsCompositeTex {
            let targetWidth = max(1, drawableWidth)
            let targetHeight = max(1, drawableHeight)
            let maxPossibleMips = max(1, Int(floor(log2(Double(max(targetWidth, targetHeight))))) + 1)
            let targetMipLevels = min(3, maxPossibleMips)
            if horizonCompositeTex?.width != targetWidth
                || horizonCompositeTex?.height != targetHeight
                || horizonCompositeTex?.mipmapLevelCount != targetMipLevels {
                cachedBackdropKey = nil
                cachedBlurValidRect = nil
                cachedCompositeMipmapsValid = false
                let compositeDescriptor = MTLTextureDescriptor.texture2DDescriptor(
                    pixelFormat: .bgra8Unorm,
                    width: targetWidth,
                    height: targetHeight,
                    mipmapped: false
                )
                compositeDescriptor.mipmapLevelCount = targetMipLevels
                compositeDescriptor.storageMode = .private
                compositeDescriptor.usage = [.renderTarget, .shaderRead]
                horizonCompositeTex = resources.device.makeTexture(descriptor: compositeDescriptor)
            }
            if needsBlurTex {
                let blurWidth = max(1, (drawableWidth + 3) / 4)
                let blurHeight = max(1, (drawableHeight + 3) / 4)
                if horizonBlurTexA?.width != blurWidth
                    || horizonBlurTexA?.height != blurHeight
                    || horizonBlurTexB == nil {
                    cachedBackdropKey = nil
                    cachedBlurValidRect = nil
                    let blurDescriptor = MTLTextureDescriptor.texture2DDescriptor(
                        pixelFormat: .bgra8Unorm,
                        width: blurWidth,
                        height: blurHeight,
                        mipmapped: false
                    )
                    blurDescriptor.storageMode = .private
                    blurDescriptor.usage = [.renderTarget, .shaderRead]
                    horizonBlurTexA = resources.device.makeTexture(descriptor: blurDescriptor)
                    horizonBlurTexB = resources.device.makeTexture(descriptor: blurDescriptor)
                }
            } else {
                cachedBlurValidRect = nil
                horizonBlurTexA = nil
                horizonBlurTexB = nil
            }
        } else {
            cachedBackdropKey = nil
            cachedBlurValidRect = nil
            cachedCompositeMipmapsValid = false
            horizonCompositeTex = nil
            horizonBlurTexA = nil
            horizonBlurTexB = nil
        }

        let allAllocated = horizonColorTex != nil
            && (!needsRevealTex || horizonRevealTex != nil)
            && cellGridTex != nil
            && (!needsCompositeTex || horizonCompositeTex != nil)
            && (!needsBlurTex || (horizonBlurTexA != nil && horizonBlurTexB != nil))
        lastTextureLayout = allAllocated ? layout : nil
    }
}

@MainActor
private final class BinaryHorizonMetalHostView: UIView {
    override class var layerClass: AnyClass { CAMetalLayer.self }

    var metalLayer: CAMetalLayer {
        layer as! CAMetalLayer
    }

    var onBoundsReady: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        isOpaque = true
    }

    required init?(coder: NSCoder) {
        nil
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        updateDrawableGeometry()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        updateDrawableGeometry()
    }

    private func updateDrawableGeometry() {
        guard bounds.width > 1, bounds.height > 1 else { return }
        let scale = window?.screen.scale ?? max(traitCollection.displayScale, 1.0)
        var geometryChanged = false
        if metalLayer.contentsScale != scale {
            metalLayer.contentsScale = scale
            geometryChanged = true
        }
        let targetSize = CGSize(
            width: max(1, (bounds.width * scale).rounded()),
            height: max(1, (bounds.height * scale).rounded())
        )
        if metalLayer.drawableSize != targetSize {
            metalLayer.drawableSize = targetSize
            geometryChanged = true
        }
        if geometryChanged {
            onBoundsReady?()
        }
    }
}

@MainActor
private final class HorizonDisplayLinkProxy: NSObject {
    var onTick: ((CADisplayLink) -> Void)?

    @objc func handleFrame(_ link: CADisplayLink) {
        onTick?(link)
    }
}

@MainActor
final class BinaryHorizonDriver {
    fileprivate var frame = BinaryHorizonFrame()

    private weak var renderer: BinaryHorizonMetalRenderer?
    private var domeInput = ParabolicDomeInput()
    nonisolated(unsafe) private var displayLink: CADisplayLink?
    nonisolated(unsafe) private var runLoopObserver: CFRunLoopObserver?
    private var proxy: HorizonDisplayLinkProxy?
    private var lastTimestamp: TimeInterval = 0
    private var idleElapsed: TimeInterval = 0
    private var isActive = false
    private var isAppBackgroundOrResigning = false
    private var reduceMotion = false
    private var isHighRateMode = false
    private var isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
    private var thermalState = ProcessInfo.processInfo.thermalState
    private var needsRenderOnActive = false
    private var renderCoalescedPending = false
    private var wakeBlockScheduled = false
    private var pendingRetryScheduled = false
    private var pendingRetryCount = 0
    private var pendingTouchPoint: CGPoint?
    private var pendingTouchStrength: Double?
    nonisolated(unsafe) private var lifecycleObserverTokens: [NSObjectProtocol] = []

    private static let introDuration: TimeInterval = 1.7
    private static let idleCoastDuration: TimeInterval = 2.0
    private static let touchDecayDuration: TimeInterval = 0.7
    private static let activeFrameRateRange = CAFrameRateRange(minimum: 80, maximum: 120, preferred: 120)
    private static let constrainedActiveFrameRateRange = CAFrameRateRange(minimum: 30, maximum: 60, preferred: 60)
    private static let criticalActiveFrameRateRange = CAFrameRateRange(minimum: 20, maximum: 30, preferred: 30)
    private static let idleFrameRateRange = CAFrameRateRange(minimum: 15, maximum: 30, preferred: 30)
    private static let constrainedIdleFrameRateRange = CAFrameRateRange(minimum: 15, maximum: 20, preferred: 20)

    private struct UncheckedRunLoopCleanup: @unchecked Sendable {
        let link: CADisplayLink?
        let observer: CFRunLoopObserver?
    }

    init() {
        let center = NotificationCenter.default
        let willResignToken = center.addObserver(
            forName: UIApplication.willResignActiveNotification,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            if Thread.isMainThread {
                MainActor.assumeIsolated {
                    self?.handleAppWillResignActive()
                }
            } else {
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        self?.handleAppWillResignActive()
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
                    self?.handleAppDidEnterBackground()
                }
            } else {
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        self?.handleAppDidEnterBackground()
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
                    self?.handleAppDidBecomeActive()
                }
            } else {
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        self?.handleAppDidBecomeActive()
                    }
                }
            }
        }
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
        lifecycleObserverTokens = [
            willResignToken,
            didEnterBackgroundToken,
            didBecomeActiveToken,
            powerToken,
            thermalToken
        ]
    }

    deinit {
        let tokens = lifecycleObserverTokens
        for token in tokens {
            NotificationCenter.default.removeObserver(token)
        }
        let link = displayLink
        let observer = runLoopObserver
        guard link != nil || observer != nil else { return }
        if Thread.isMainThread {
            link?.invalidate()
            if let observer {
                CFRunLoopRemoveObserver(CFRunLoopGetMain(), observer, .commonModes)
                CFRunLoopObserverInvalidate(observer)
            }
        } else {
            let cleanup = UncheckedRunLoopCleanup(link: link, observer: observer)
            DispatchQueue.main.async {
                cleanup.link?.invalidate()
                if let observer = cleanup.observer {
                    CFRunLoopRemoveObserver(CFRunLoopGetMain(), observer, .commonModes)
                    CFRunLoopObserverInvalidate(observer)
                }
            }
        }
    }

    static var supportsMetalParabolicDome: Bool {
        BinaryHorizonMetalShared.resources?.supportsParabolicDome ?? false
    }

    private func effectiveFrameRateRange(highRate: Bool) -> CAFrameRateRange {
        if thermalState == .critical {
            return highRate ? Self.criticalActiveFrameRateRange : Self.constrainedIdleFrameRateRange
        }
        if isLowPowerModeEnabled || thermalState == .serious {
            return highRate ? Self.constrainedActiveFrameRateRange : Self.constrainedIdleFrameRateRange
        }
        return highRate ? Self.activeFrameRateRange : Self.idleFrameRateRange
    }

    private func refreshPowerAndThermalBudget() {
        let wasCriticallyThrottled = (thermalState == .critical)
        isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
        thermalState = ProcessInfo.processInfo.thermalState
        let isNowCriticallyThrottled = (thermalState == .critical)
        renderer?.isCriticallyThrottled = isNowCriticallyThrottled
        if let link = displayLink {
            link.preferredFrameRateRange = effectiveFrameRateRange(highRate: isHighRateMode)
        }
        if wasCriticallyThrottled != isNowCriticallyThrottled && domeInput.enabled {
            renderer?.invalidatePresentationCache()
            scheduleCoalescedRender(ensureWake: true)
        }
    }

    private func handleAppWillResignActive() {
        isAppBackgroundOrResigning = true
        needsRenderOnActive = true
        renderer?.setBackgrounded(true)
        renderCoalescedPending = false
        stopDisplayLink()
        removeRunLoopObserver()
    }

    private func handleAppDidEnterBackground() {
        isAppBackgroundOrResigning = true
        needsRenderOnActive = true
        renderer?.setBackgrounded(true)
        releaseResourcesForInactiveState(drainGPU: true)
    }

    private func handleAppDidBecomeActive() {
        isAppBackgroundOrResigning = false
        renderer?.setBackgrounded(false)
        refreshPowerAndThermalBudget()
        guard isActive else { return }
        if reduceMotion {
            setReduceMotion(true)
        } else if frame.intro < 1.0 || frame.touchStrength > 0.001 || pendingTouchStrength != nil {
            scheduleCoalescedRender(ensureWake: true)
            wake(highRate: true)
        } else if needsRenderOnActive {
            scheduleCoalescedRender(ensureWake: true)
        }
    }

    fileprivate func attach(renderer: BinaryHorizonMetalRenderer) {
        self.renderer = renderer
        renderer.domeInput = domeInput
        renderer.setBackgrounded(isAppBackgroundOrResigning || UIApplication.shared.applicationState == .background)
        renderer.isCriticallyThrottled = (thermalState == .critical)
        renderer.onFrameSlotAvailable = { [weak self] in
            self?.flushPendingRenderIfNeeded()
        }
        scheduleCoalescedRender(ensureWake: true)
    }

    fileprivate func detach(renderer: BinaryHorizonMetalRenderer) {
        guard self.renderer === renderer else { return }
        self.renderer = nil
        renderCoalescedPending = false
        pendingRetryCount = 0
        stopDisplayLink()
        removeRunLoopObserver()
    }

    func updateDome(_ next: ParabolicDomeInput) {
        if !next.enabled && !domeInput.enabled {
            return
        }
        guard !Self.isVisuallyEquivalentDomeInput(domeInput, next) else { return }
        let enabledChanged = next.enabled != domeInput.enabled
        domeInput = next
        renderer?.domeInput = next
        scheduleCoalescedRender(ensureWake: enabledChanged)
    }

    fileprivate func renderCurrentFrameIfPossible() {
        scheduleCoalescedRender(ensureWake: true)
    }

    fileprivate func handleDrawableGeometryChanged() {
        renderer?.invalidatePresentationCache()
        scheduleCoalescedRender(ensureWake: true)
    }

    private static func isVisuallyEquivalentDomeInput(
        _ current: ParabolicDomeInput,
        _ next: ParabolicDomeInput
    ) -> Bool {
        guard current.enabled == next.enabled else { return false }
        if !current.enabled {
            return true
        }
        if (next.progress == 0 && current.progress != 0)
            || (next.progress == 1 && current.progress != 1)
            || (next.ringsReveal == 0 && current.ringsReveal != 0)
            || (next.ringsReveal == 1 && current.ringsReveal != 1)
            || (next.offsetX == 0 && current.offsetX != 0)
            || (next.offsetY == 0 && current.offsetY != 0)
            || (next.apexBounce == 0 && current.apexBounce != 0)
            || (next.rippleOffset == 0 && current.rippleOffset != 0)
            || (next.waveCenterNorm == 0 && current.waveCenterNorm != 0) {
            return false
        }
        return abs(current.progress - next.progress) < 0.0001
            && abs(current.ringsReveal - next.ringsReveal) < 0.001
            && abs(current.innerGlowIntensity - next.innerGlowIntensity) < 0.001
            && abs(current.offsetX - next.offsetX) < 0.05
            && abs(current.offsetY - next.offsetY) < 0.05
            && abs(current.apexBounce - next.apexBounce) < 0.05
            && abs(current.rippleOffset - next.rippleOffset) < 0.05
            && abs(current.waveCenterNorm - next.waveCenterNorm) < 0.002
    }

    private func installRunLoopObserverIfNeeded() {
        guard runLoopObserver == nil else { return }
        let observer = CFRunLoopObserverCreateWithHandler(
            kCFAllocatorDefault,
            CFRunLoopActivity.beforeWaiting.rawValue,
            true,
            0
        ) { [weak self] _, _ in
            MainActor.assumeIsolated {
                self?.flushCoalescedRender()
            }
        }
        guard let observer else { return }
        CFRunLoopAddObserver(CFRunLoopGetMain(), observer, .commonModes)
        runLoopObserver = observer
    }

    private func removeRunLoopObserver() {
        guard let observer = runLoopObserver else { return }
        CFRunLoopRemoveObserver(CFRunLoopGetMain(), observer, .commonModes)
        CFRunLoopObserverInvalidate(observer)
        runLoopObserver = nil
    }

    private func releaseResourcesForInactiveState(drainGPU: Bool = false) {
        renderCoalescedPending = false
        pendingRetryCount = 0
        stopDisplayLink()
        removeRunLoopObserver()
        renderer?.invalidatePresentationCache()
        if drainGPU {
            renderer?.drainInFlightCommandBuffers()
            renderer?.releaseAllIntermediateTextures()
        } else {
            renderer?.releaseTransientBackdropTextures()
        }
    }

    private func scheduleCoalescedRender(ensureWake: Bool = false) {
        if isAppBackgroundOrResigning || UIApplication.shared.applicationState == .background {
            needsRenderOnActive = true
            releaseResourcesForInactiveState(drainGPU: UIApplication.shared.applicationState == .background)
            return
        }
        guard isActive, renderer != nil else {
            needsRenderOnActive = true
            return
        }
        installRunLoopObserverIfNeeded()
        renderCoalescedPending = true
        if ensureWake && !wakeBlockScheduled {
            wakeBlockScheduled = true
            DispatchQueue.main.async { [weak self] in
                self?.wakeBlockScheduled = false
            }
        }
    }

    private func flushCoalescedRender() {
        guard renderCoalescedPending else {
            if displayLink == nil {
                removeRunLoopObserver()
            }
            return
        }
        renderCoalescedPending = false
        renderOrDefer(frame)
        evaluateDisplayLinkStopIfNeeded()
        if displayLink == nil && !renderCoalescedPending {
            removeRunLoopObserver()
        }
    }

    private func evaluateDisplayLinkStopIfNeeded() {
        guard displayLink != nil else { return }
        let isActivelyAnimating = frame.intro < 1.0
            || frame.touchStrength > 0.001
            || pendingTouchStrength != nil
        if !isActivelyAnimating && idleElapsed >= Self.idleCoastDuration && !needsRenderOnActive {
            stopDisplayLink()
        }
    }

    private func flushPendingRenderIfNeeded() {
        guard isActive,
              needsRenderOnActive,
              !isAppBackgroundOrResigning,
              UIApplication.shared.applicationState != .background else {
            return
        }
        let runningDisplayLink = displayLink != nil && !(displayLink?.isPaused ?? true)
        guard !runningDisplayLink else {
            return
        }
        scheduleCoalescedRender(ensureWake: true)
    }

    private func renderOrDefer(_ targetFrame: BinaryHorizonFrame) {
        if isAppBackgroundOrResigning || UIApplication.shared.applicationState == .background {
            needsRenderOnActive = true
            releaseResourcesForInactiveState(drainGPU: UIApplication.shared.applicationState == .background)
            return
        }
        guard isActive, let renderer else {
            needsRenderOnActive = true
            return
        }
        if renderer.render(frame: targetFrame) {
            needsRenderOnActive = false
            pendingRetryCount = 0
        } else {
            needsRenderOnActive = true
            schedulePendingRenderRetryIfNeeded()
        }
    }

    private func schedulePendingRenderRetryIfNeeded() {
        let runningDisplayLink = displayLink != nil && !(displayLink?.isPaused ?? true)
        guard isActive,
              !runningDisplayLink,
              !pendingRetryScheduled,
              pendingRetryCount < 8,
              !isAppBackgroundOrResigning,
              UIApplication.shared.applicationState != .background else {
            return
        }
        pendingRetryScheduled = true
        pendingRetryCount += 1
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(16)) { [weak self] in
            guard let self else { return }
            self.pendingRetryScheduled = false
            self.flushPendingRenderIfNeeded()
        }
    }

    func setReduceMotion(_ reduced: Bool) {
        reduceMotion = reduced
        if reduced {
            pendingTouchPoint = nil
            pendingTouchStrength = nil
            stopDisplayLink()
            var settled = frame
            settled.intro = 1.0
            settled.touchStrength = 0
            if frame != settled {
                frame = settled
            }
            scheduleCoalescedRender(ensureWake: true)
        }
    }

    func setActive(_ active: Bool) {
        let stateChanged = isActive != active
        isActive = active
        if active {
            guard !isAppBackgroundOrResigning, UIApplication.shared.applicationState != .background else {
                needsRenderOnActive = true
                releaseResourcesForInactiveState(drainGPU: UIApplication.shared.applicationState == .background)
                return
            }
            if reduceMotion {
                if stateChanged || needsRenderOnActive {
                    setReduceMotion(true)
                }
            } else if frame.intro < 1.0 || frame.touchStrength > 0.001 || pendingTouchStrength != nil {
                if stateChanged || needsRenderOnActive {
                    scheduleCoalescedRender(ensureWake: true)
                }
                wake(highRate: true)
            } else if stateChanged || needsRenderOnActive {
                scheduleCoalescedRender(ensureWake: true)
            }
        } else {
            guard stateChanged else { return }
            pendingTouchPoint = nil
            pendingTouchStrength = nil
            releaseResourcesForInactiveState(drainGPU: true)
        }
    }

    func pulse(at normalizedPoint: CGPoint) {
        guard !reduceMotion else { return }
        pendingTouchPoint = CGPoint(
            x: min(max(normalizedPoint.x, 0), 1),
            y: min(max(normalizedPoint.y, 0), 1)
        )
        pendingTouchStrength = 1.0
        idleElapsed = 0
        wake(highRate: true)
    }

    private func wake(highRate: Bool) {
        guard isActive, !reduceMotion else { return }
        guard !isAppBackgroundOrResigning, UIApplication.shared.applicationState != .background else {
            needsRenderOnActive = true
            releaseResourcesForInactiveState(drainGPU: UIApplication.shared.applicationState == .background)
            return
        }
        if displayLink == nil {
            let linkProxy = HorizonDisplayLinkProxy()
            linkProxy.onTick = { [weak self] link in
                guard let self else {
                    link.invalidate()
                    return
                }
                self.step(timestamp: link.timestamp)
            }
            let createdLink = CADisplayLink(target: linkProxy, selector: #selector(HorizonDisplayLinkProxy.handleFrame(_:)))
            isHighRateMode = highRate
            createdLink.preferredFrameRateRange = effectiveFrameRateRange(highRate: highRate)
            createdLink.add(to: .main, forMode: .common)
            displayLink = createdLink
            proxy = linkProxy
            lastTimestamp = 0
        } else if let link = displayLink {
            if isHighRateMode != highRate {
                isHighRateMode = highRate
                link.preferredFrameRateRange = effectiveFrameRateRange(highRate: highRate)
            }
            if link.isPaused {
                lastTimestamp = 0
                link.isPaused = false
            }
        }
    }

    private func stopDisplayLink() {
        displayLink?.invalidate()
        displayLink = nil
        proxy?.onTick = nil
        proxy = nil
        lastTimestamp = 0
        isHighRateMode = false
        if !renderCoalescedPending {
            removeRunLoopObserver()
        }
    }

    private func advanceHorizonFrame(timestamp: TimeInterval) {
        let deltaSeconds: TimeInterval = lastTimestamp == 0
            ? (1.0 / 60.0)
            : min(0.08, max(0.001, timestamp - lastTimestamp))
        lastTimestamp = timestamp

        var next = frame
        next.time += deltaSeconds * 0.45

        if next.intro < 1.0 {
            next.intro = min(1.0, next.intro + deltaSeconds / Self.introDuration)
            idleElapsed = 0
        }

        if let queuedTouchPoint = pendingTouchPoint, let queuedTouchStrength = pendingTouchStrength {
            next.touchPoint = queuedTouchPoint
            next.touchStrength = queuedTouchStrength
            pendingTouchPoint = nil
            pendingTouchStrength = nil
            idleElapsed = 0
        } else if next.touchStrength > 0 {
            next.touchStrength = max(0, next.touchStrength - deltaSeconds / Self.touchDecayDuration)
            idleElapsed = 0
        }

        let isActivelyAnimating = next.intro < 1.0 || next.touchStrength > 0.001
        if !isActivelyAnimating {
            idleElapsed += deltaSeconds
        }

        if let link = displayLink, isHighRateMode != isActivelyAnimating {
            isHighRateMode = isActivelyAnimating
            link.preferredFrameRateRange = effectiveFrameRateRange(highRate: isActivelyAnimating)
        }

        frame = next
    }

    private func step(timestamp: TimeInterval) {
        guard isActive, !isAppBackgroundOrResigning, UIApplication.shared.applicationState != .background else {
            if isAppBackgroundOrResigning || UIApplication.shared.applicationState == .background {
                needsRenderOnActive = true
                releaseResourcesForInactiveState(drainGPU: UIApplication.shared.applicationState == .background)
            } else {
                stopDisplayLink()
            }
            return
        }
        advanceHorizonFrame(timestamp: timestamp)
        scheduleCoalescedRender()
    }
}

private struct BinaryHorizonMetalView: UIViewRepresentable {
    let resources: BinaryHorizonMetalResources
    let scheme: ColorScheme
    let increasedContrast: Bool
    let size: CGSize
    let driver: BinaryHorizonDriver

    final class Coordinator {
        var renderer: BinaryHorizonMetalRenderer?
        weak var driver: BinaryHorizonDriver?
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeUIView(context: Context) -> BinaryHorizonMetalHostView {
        let hostView = BinaryHorizonMetalHostView(frame: CGRect(origin: .zero, size: size))
        let renderer = BinaryHorizonMetalRenderer(resources: resources, layer: hostView.metalLayer)
        renderer.scheme = scheme
        renderer.increasedContrast = increasedContrast
        context.coordinator.renderer = renderer
        context.coordinator.driver = driver
        hostView.onBoundsReady = { [weak driver] in
            driver?.handleDrawableGeometryChanged()
        }
        driver.attach(renderer: renderer)
        return hostView
    }

    func updateUIView(_ uiView: BinaryHorizonMetalHostView, context: Context) {
        guard let renderer = context.coordinator.renderer else { return }
        context.coordinator.driver = driver
        let appearanceChanged = renderer.scheme != scheme
            || renderer.increasedContrast != increasedContrast
        renderer.scheme = scheme
        renderer.increasedContrast = increasedContrast
        if appearanceChanged {
            driver.renderCurrentFrameIfPossible()
        }
    }

    static func dismantleUIView(_ uiView: BinaryHorizonMetalHostView, coordinator: Coordinator) {
        uiView.onBoundsReady = nil
        if let renderer = coordinator.renderer {
            renderer.setBackgrounded(true)
            renderer.onFrameSlotAvailable = nil
            renderer.drainInFlightCommandBuffers()
            renderer.releaseAllIntermediateTextures()
            coordinator.driver?.detach(renderer: renderer)
        }
        coordinator.renderer = nil
        coordinator.driver = nil
    }
}

private struct BinaryHorizonFallbackLayer: View {
    let scheme: ColorScheme
    let increasedContrast: Bool

    var body: some View {
        ZStack {
            AppTheme.surfaceBackground
            LinearGradient(
                colors: scheme == .light
                    ? [
                        Color(red: 0.24, green: 0.56, blue: 0.88).opacity(increasedContrast ? 0.16 : 0.26),
                        Color(red: 0.62, green: 0.82, blue: 0.96).opacity(increasedContrast ? 0.12 : 0.20),
                        .clear
                    ]
                    : [
                        Color(red: 0.18, green: 0.48, blue: 0.84).opacity(increasedContrast ? 0.34 : 0.48),
                        Color(red: 0.08, green: 0.18, blue: 0.42).opacity(increasedContrast ? 0.24 : 0.36),
                        .clear
                    ],
                startPoint: .top,
                endPoint: .bottom
            )
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

struct BinaryHorizonBackground: View, Equatable {
    let scheme: ColorScheme
    let increasedContrast: Bool
    let size: CGSize
    let driver: BinaryHorizonDriver

    nonisolated static func == (lhs: BinaryHorizonBackground, rhs: BinaryHorizonBackground) -> Bool {
        lhs.scheme == rhs.scheme
            && lhs.increasedContrast == rhs.increasedContrast
            && lhs.size == rhs.size
            && lhs.driver === rhs.driver
    }

    var body: some View {
        Group {
            if let resources = BinaryHorizonMetalShared.resources {
                BinaryHorizonMetalView(
                    resources: resources,
                    scheme: scheme,
                    increasedContrast: increasedContrast,
                    size: size,
                    driver: driver
                )
            } else {
                BinaryHorizonFallbackLayer(
                    scheme: scheme,
                    increasedContrast: increasedContrast
                )
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
