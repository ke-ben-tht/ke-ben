import Foundation
import SwiftUI

enum ParabolicDomePipelineMode: Int32, Equatable, Sendable {
    case parabola = 0
    case circle = 1
    case morphing = 2
}

struct ParabolicPixelRect: Equatable, Sendable {
    var minX: Int
    var minY: Int
    var maxX: Int
    var maxY: Int

    var isEmpty: Bool {
        maxX <= minX || maxY <= minY
    }

    func contains(_ other: ParabolicPixelRect) -> Bool {
        if other.isEmpty {
            return true
        }
        return !isEmpty
            && minX <= other.minX
            && minY <= other.minY
            && maxX >= other.maxX
            && maxY >= other.maxY
    }
}

struct ParabolicRectsUniforms: Equatable, Sendable {
    var invViewport: SIMD4<Float>
    var rect0: SIMD4<Float>
    var rect1: SIMD4<Float>
    var rect2: SIMD4<Float>
    var rect3: SIMD4<Float>
}

struct ParabolicDomeInput: Equatable, Sendable {
    var enabled: Bool = false
    var progress: Float = 0
    var innerGlowIntensity: Float = 0.62
    var offsetX: Float = 0
    var offsetY: Float = 0
    var apexBounce: Float = 0
    var rippleOffset: Float = 0
    var waveCenterNorm: Float = 0
}

struct ParabolicDampedOscillator: Equatable, Sendable {
    static let apexOmega: Double = 10.8
    static let apexDampingRatio: Double = 0.21
    static let apexStiffness: Double = apexOmega * apexOmega
    static let apexDamping: Double = 2.0 * apexDampingRatio * apexOmega
    static let apexMaxOffsetPt: Double = 22.0
    static let apexMaxVelocityPt: Double = 260.0

    static let rippleOmega: Double = 15.6
    static let rippleDampingRatio: Double = 0.18
    static let rippleStiffness: Double = rippleOmega * rippleOmega
    static let rippleDamping: Double = 2.0 * rippleDampingRatio * rippleOmega
    static let rippleMaxOffsetPt: Double = 12.0
    static let rippleMaxVelocityPt: Double = 180.0

    static let offsetDeadbandPt: Double = 0.04
    static let velocityDeadbandPt: Double = 0.35
    static let waveCenterMaxNorm: Double = 0.85
    static let waveCenterRelaxRate: Double = 0.85
    static let maxStepElapsedSeconds: Double = 0.05
    static let maxSubStepSeconds: Double = 1.0 / 120.0

    private(set) var apexOffsetPt: Double = 0.0
    private(set) var apexVelocityPt: Double = 0.0
    private(set) var rippleOffsetPt: Double = 0.0
    private(set) var rippleVelocityPt: Double = 0.0
    private(set) var waveCenterNorm: Double = 0.0

    var isOscillating: Bool {
        abs(apexOffsetPt) >= Self.offsetDeadbandPt
            || abs(apexVelocityPt) >= Self.velocityDeadbandPt
            || abs(rippleOffsetPt) >= Self.offsetDeadbandPt
            || abs(rippleVelocityPt) >= Self.velocityDeadbandPt
    }

    mutating func impulse(
        apexVelocityDeltaPt: Double,
        rippleVelocityDeltaPt: Double,
        centerNorm: Double? = nil
    ) {
        apexVelocityPt = min(
            max(apexVelocityPt + apexVelocityDeltaPt, -Self.apexMaxVelocityPt),
            Self.apexMaxVelocityPt
        )
        rippleVelocityPt = min(
            max(rippleVelocityPt + rippleVelocityDeltaPt, -Self.rippleMaxVelocityPt),
            Self.rippleMaxVelocityPt
        )
        if let centerNorm {
            let clamped = min(max(centerNorm, -Self.waveCenterMaxNorm), Self.waveCenterMaxNorm)
            waveCenterNorm += (clamped - waveCenterNorm) * 0.65
        }
    }

    mutating func triggerEntranceWave() {
        apexOffsetPt = 4.0
        apexVelocityPt = -125.0
        rippleOffsetPt = 0.0
        rippleVelocityPt = 92.0
        waveCenterNorm = 0.0
    }

    mutating func triggerTouchWave(centerNorm: Double) {
        let clamped = min(max(centerNorm, -Self.waveCenterMaxNorm), Self.waveCenterMaxNorm)
        if !isOscillating {
            waveCenterNorm = clamped
        }
        impulse(
            apexVelocityDeltaPt: 62.0,
            rippleVelocityDeltaPt: -88.0,
            centerNorm: clamped
        )
    }

    mutating func nudgeDragWave(progressVelocity: Double, centerNorm: Double) {
        let clamped = min(max(centerNorm, -Self.waveCenterMaxNorm), Self.waveCenterMaxNorm)
        waveCenterNorm += (clamped - waveCenterNorm) * 0.25
        let rippleNudge = min(max(-progressVelocity * 18.0, -48.0), 48.0)
        rippleVelocityPt = min(
            max(rippleVelocityPt + rippleNudge * 0.22, -Self.rippleMaxVelocityPt),
            Self.rippleMaxVelocityPt
        )
    }

    mutating func reset() {
        apexOffsetPt = 0.0
        apexVelocityPt = 0.0
        rippleOffsetPt = 0.0
        rippleVelocityPt = 0.0
        waveCenterNorm = 0.0
    }

    @discardableResult
    mutating func step(deltaSeconds: Double) -> Bool {
        let clampedTotal = min(Self.maxStepElapsedSeconds, deltaSeconds)
        guard clampedTotal > 0 else {
            return isOscillating
        }
        guard isOscillating else {
            reset()
            return false
        }
        let subSteps = max(1, Int(ceil(clampedTotal / Self.maxSubStepSeconds - 0.001)))
        let stepSeconds = clampedTotal / Double(subSteps)
        let waveCenterRelaxFactor = abs(waveCenterNorm) > 0.002 ? exp(-stepSeconds * Self.waveCenterRelaxRate) : 0.0
        var active = false

        for _ in 0..<subSteps {
            let apexActive = abs(apexOffsetPt) >= Self.offsetDeadbandPt
                || abs(apexVelocityPt) >= Self.velocityDeadbandPt
            if apexActive {
                let apexAcceleration = -Self.apexStiffness * apexOffsetPt - Self.apexDamping * apexVelocityPt
                apexVelocityPt = min(
                    max(apexVelocityPt + apexAcceleration * stepSeconds, -Self.apexMaxVelocityPt),
                    Self.apexMaxVelocityPt
                )
                apexOffsetPt = min(
                    max(apexOffsetPt + apexVelocityPt * stepSeconds, -Self.apexMaxOffsetPt),
                    Self.apexMaxOffsetPt
                )
                active = true
            } else {
                apexOffsetPt = 0.0
                apexVelocityPt = 0.0
            }

            let rippleActive = abs(rippleOffsetPt) >= Self.offsetDeadbandPt
                || abs(rippleVelocityPt) >= Self.velocityDeadbandPt
            if rippleActive {
                let rippleAcceleration = -Self.rippleStiffness * rippleOffsetPt - Self.rippleDamping * rippleVelocityPt
                rippleVelocityPt = min(
                    max(rippleVelocityPt + rippleAcceleration * stepSeconds, -Self.rippleMaxVelocityPt),
                    Self.rippleMaxVelocityPt
                )
                rippleOffsetPt = min(
                    max(rippleOffsetPt + rippleVelocityPt * stepSeconds, -Self.rippleMaxOffsetPt),
                    Self.rippleMaxOffsetPt
                )
                active = true
            } else {
                rippleOffsetPt = 0.0
                rippleVelocityPt = 0.0
            }

            if abs(waveCenterNorm) > 0.002 {
                waveCenterNorm *= waveCenterRelaxFactor
            } else {
                waveCenterNorm = 0.0
            }
        }

        if !isOscillating {
            reset()
            return false
        }
        return active
    }
}

struct ParabolicDomeMetrics: Equatable, Sendable {
    let parabolaCenterXPx: Float
    let parabolaApexYPx: Float
    let parabolaHalfWidthPx: Float
    let parabolaDomeHeightPx: Float
    let circleCenterXPx: Float
    let circleCenterYPx: Float
    let circleRadiusPx: Float
    let morph: Float
    let tintWeight: Float
    let bottomPlaneYPx: Float
    let bottomRoundRadiusPx: Float
    let bevelPx: Float
    let thicknessPx: Float
    let aberrationPx: Float
    let aberrationBoost: Float
    let glowOpacity: Float
    let glowLift: Float
    let apexBouncePx: Float
    let ripplePx: Float
    let waveCenterNorm: Float
    let waveAttenuation: Float
}

struct ParabolicDomeShaderUniforms: Equatable, Sendable {
    var viewportAndMorph: SIMD4<Float>
    var parabolaGeometry: SIMD4<Float>
    var solverGeometry: SIMD4<Float>
    var earlyOutGeometry: SIMD4<Float>
    var circleGeometry: SIMD4<Float>
    var bottomGeometry: SIMD4<Float>
    var shadowParams1: SIMD4<Float>
    var shadowParams2: SIMD4<Float>
    var shadowTintAndCutoffSquared: SIMD4<Float>
    var waveParams: SIMD4<Float>
    var lensParams: SIMD4<Float>
    var opticsParams1: SIMD4<Float>
    var opticsParams2: SIMD4<Float>
    var clearFaceConst: SIMD4<Float>
    var clearFaceCoefficients: SIMD4<Float>
    var glowParams: SIMD4<Float>
    var glowColor: SIMD4<Float>
    var tintTopScaleAndWeight: SIMD4<Float>
    var tintDeltaScaleAndInverseRimInset: SIMD4<Float>
    var domeTopHighlightAndGain: SIMD4<Float>
    var domeMidTintAndBandGain: SIMD4<Float>
    var domeDeepTintDeltaAndGain: SIMD4<Float>
    var rimParams1: SIMD4<Float>
    var rimParams2: SIMD4<Float>

    init(
        logicalSize: CGSize,
        drawableWidth: Int,
        drawableHeight: Int,
        scale: CGFloat,
        scheme: ColorScheme,
        increasedContrast: Bool,
        input: ParabolicDomeInput
    ) {
        let safeWidth = Float(max(logicalSize.width, 1.0))
        let safeHeight = Float(max(logicalSize.height, 1.0))
        let safeScale = Float(max(scale, 1.0))
        let span = min(safeWidth, safeHeight * 0.56)
        let metrics = computeParabolicDomeMetrics(
            viewportWidthPt: safeWidth,
            viewportHeightPt: safeHeight,
            spanPt: span,
            scalePx: safeScale,
            input: input,
            isHighContrast: increasedContrast
        )
        let isDark = scheme == .dark
        let invViewportX = 1.0 / Float(max(drawableWidth, 1))
        let invViewportY = 1.0 / Float(max(drawableHeight, 1))
        let morph = metrics.morph
        let isParabolaOnly = morph <= 0.001
        let isCircleOnly = morph >= 0.999
        let invOneMinusMorph: Float = isCircleOnly ? 0.0 : (isParabolaOnly ? 1.0 : 1.0 / max(1.0 - morph, 1e-4))

        let halfWidth = max(metrics.parabolaHalfWidthPx, 1.0)
        let invHalfWidth = 1.0 / halfWidth
        let domeHeight = max(metrics.parabolaDomeHeightPx, 1.0)
        let invDomeHeight = 1.0 / domeHeight
        let normalizedCurvature = domeHeight * invHalfWidth
        let inverseCurvature = 1.0 / max(normalizedCurvature, 0.0001)
        let inverseCurvatureThird = inverseCurvature * 0.33333334
        let inverseCurvatureSquaredSixth = inverseCurvature * inverseCurvature * 0.16666667
        let cubicConstantScale = 0.25 * inverseCurvature * inverseCurvature
        let curvaturePx = domeHeight * invHalfWidth * invHalfWidth
        let fourTimesCurvaturePxSquared = 4.0 * curvaturePx * curvaturePx

        let shadowRadius = (11.0 + 10.0 * morph) * safeScale
        let shadowOffsetY = (-1.5 + 9.5 * morph) * safeScale
        let shadowCutoff = shadowRadius * 1.88 + abs(shadowOffsetY)
        let shadowCutoffSquared = shadowCutoff * shadowCutoff
        let inverseAntiAliasWidth = 1.0 / max(1.0, safeScale * 0.48)
        let invShadowRadius = 1.0 / max(shadowRadius, 1.0)
        let inverseContactOcclusionLog2Scale = Float(1.44269504) / (2.2 * safeScale)
        let dropOpacity: Float
        if isDark {
            dropOpacity = 0.26 + 0.08 * morph
        } else if increasedContrast {
            dropOpacity = 0.16 + 0.06 * morph
        } else {
            dropOpacity = 0.11 + 0.05 * morph
        }
        let contactOpacity: Float = isDark ? 0.18 : (increasedContrast ? 0.14 : 0.08)
        let contactOcclusionCutoffPx = 2.2 * safeScale * log(max(contactOpacity, 1e-4) * 5000.0)
        let shadowTint = isDark ? SIMD3<Float>(0.0, 0.01, 0.04) : SIMD3<Float>(0.02, 0.10, 0.24)

        var effectiveApexPx: Float = 0.0
        var effectiveRipplePx: Float = 0.0
        var waveCenterNorm: Float = 0.0
        var waveMaxAbsShift: Float = 0.0
        if !isCircleOnly && metrics.waveAttenuation > 0.001 && (abs(metrics.apexBouncePx) + abs(metrics.ripplePx)) > 0.01 {
            let scaledApex = metrics.apexBouncePx * metrics.waveAttenuation
            let scaledRipple = metrics.ripplePx * metrics.waveAttenuation
            let candidateApex = abs(scaledApex) > 0.001 ? scaledApex : 0.0
            let candidateRipple = abs(scaledRipple) > 0.001 ? scaledRipple : 0.0
            let candidateMaxShift = abs(candidateApex) + abs(candidateRipple)
            if candidateMaxShift > 0.01 {
                effectiveApexPx = candidateApex
                effectiveRipplePx = candidateRipple
                waveCenterNorm = candidateRipple != 0.0 ? metrics.waveCenterNorm : 0.0
                waveMaxAbsShift = candidateMaxShift
            }
        }
        let apexMinYPx = metrics.parabolaApexYPx - waveMaxAbsShift

        let innerHeightPx = max(metrics.bevelPx, 4.0)
        let invInnerHeightPx = 1.0 / innerHeightPx
        let innerAmountPx = max(metrics.thicknessPx, 1.0)
        let aberrationBoost = min(max(metrics.aberrationBoost, 0.0), 1.0)
        let rawAberrationPx = max(metrics.aberrationPx, 0.0)
        let aberrationHeightPx = max(innerHeightPx * (0.85 + 0.40 * aberrationBoost), 16.0 * safeScale)
        let aberrationPx: Float
        let aberrationChromaScale: Float
        let inverseAberrationHeightPx: Float
        let aberrationCutoffPx: Float
        if rawAberrationPx > 0.05 {
            aberrationPx = rawAberrationPx
            aberrationChromaScale = aberrationBoost > 0.01 ? 0.36 * aberrationBoost : 0.0
            inverseAberrationHeightPx = 1.0 / aberrationHeightPx
            aberrationCutoffPx = aberrationHeightPx * 0.8274457
        } else {
            aberrationPx = 0.0
            aberrationChromaScale = 0.0
            inverseAberrationHeightPx = 0.0
            aberrationCutoffPx = 0.0
        }

        let sharpHeightPx = (increasedContrast ? 2.4 : 1.9) * safeScale
        let diffuseBandPx = max(min(innerHeightPx * 0.42, 11.0 * safeScale), 1.0)
        let rimMaxHeightPx = max(sharpHeightPx, diffuseBandPx)
        let outwardCutoffPx = max(max(innerHeightPx, aberrationCutoffPx), rimMaxHeightPx)
        let deepInteriorRadiusNorm = max(max(1.65 * innerHeightPx, aberrationCutoffPx), 8.0 * safeScale) * invHalfWidth

        let circleLensScale: Float = isParabolaOnly ? 0.0 : (-0.07 * morph)
        let parabolaLensOffsetX: Float = isCircleOnly ? 0.0 : (-16.0 * safeScale * (1.0 - morph))
        let parabolaLensOffsetY: Float = isCircleOnly ? 0.0 : (18.0 * safeScale * (1.0 - morph))
        let baseBlurScale = 0.04 + 0.03 * morph
        let invBaseBlurSpan = 1.0 / (innerHeightPx * 1.20)
        let wideFillMix = 0.03 + 0.03 * morph

        let surfaceTintOffset: SIMD3<Float>
        let darkLumaCompression: Float
        let chromaLinearCoeff: Float
        let chromaQuadraticCoeff: Float
        let lumaBiasCoeff: Float
        if isDark {
            darkLumaCompression = 0.22 + 0.12 * morph
            let darkTintStrength = 0.04 + ((increasedContrast ? 0.14 : 0.08) - 0.04) * morph
            let remainingBackdropWeight = 1.0 - darkTintStrength
            surfaceTintOffset = SIMD3<Float>(repeating: remainingBackdropWeight * 0.055)
                + SIMD3<Float>(0.10, 0.22, 0.38) * darkTintStrength
            chromaLinearCoeff = remainingBackdropWeight * 1.716
            chromaQuadraticCoeff = -remainingBackdropWeight * 0.396
            lumaBiasCoeff = remainingBackdropWeight * 1.045
        } else {
            darkLumaCompression = 0.0
            let lumaFloor = 0.04 + 0.06 * morph
            let lightTintStrength = 0.04 + ((increasedContrast ? 0.18 : 0.10) - 0.04) * morph
            let remainingBackdropWeight = 1.0 - lightTintStrength
            surfaceTintOffset = SIMD3<Float>(repeating: remainingBackdropWeight * lumaFloor + lightTintStrength)
            chromaLinearCoeff = remainingBackdropWeight * 1.28
            chromaQuadraticCoeff = 0.0
            lumaBiasCoeff = remainingBackdropWeight * (-0.24 - lumaFloor)
        }

        var glowCenterY: Float = 0.0
        var invGlowRadius: Float = 0.0
        var glowStrength: Float = 0.0
        if !isParabolaOnly && metrics.glowOpacity > 0.001 && morph > 0.12 {
            let glowMorph = parabolicSmoothStep(0.12, 0.55, morph)
            let candidateStrength = metrics.glowOpacity * glowMorph * 0.34
            if candidateStrength > 0.0001 {
                glowCenterY = metrics.circleCenterYPx + (-0.14 + 0.14 * metrics.glowLift) * (metrics.circleRadiusPx * 2.0)
                invGlowRadius = 1.0 / max(metrics.circleRadiusPx * 1.04, 1.0)
                glowStrength = candidateStrength
            }
        }

        let tintTopScaleAndWeight: SIMD4<Float>
        let tintDeltaScaleAndInverseRimInset: SIMD4<Float>
        let domeTopHighlightAndGain: SIMD4<Float>
        let domeMidTintAndBandGain: SIMD4<Float>
        let domeDeepTintDeltaAndGain: SIMD4<Float>
        if !isCircleOnly && metrics.tintWeight > 0.001 {
            let tintWeight = metrics.tintWeight
            let invRimInsetPx = 1.0 / (8.0 * safeScale)
            let topTransmit = isDark ? SIMD3<Float>(0.90, 0.96, 1.0) : SIMD3<Float>(0.92, 0.97, 1.0)
            let deepTransmit = isDark ? SIMD3<Float>(0.18, 0.46, 0.90) : SIMD3<Float>(0.22, 0.50, 0.92)
            let topTransmissionScale = SIMD3<Float>(repeating: 1.0 - tintWeight) + topTransmit * tintWeight
            let transmissionDeltaScale = (deepTransmit - topTransmit) * tintWeight
            let topHighlightRgb = isDark ? SIMD3<Float>(0.94, 0.975, 1.0) : SIMD3<Float>(1.0, 1.0, 1.0)
            let midTintBlueRgb = isDark ? SIMD3<Float>(0.055, 0.375, 0.920) : SIMD3<Float>(0.065, 0.415, 0.945)
            let deepTintBlueRgb = isDark ? SIMD3<Float>(0.014, 0.145, 0.560) : SIMD3<Float>(0.018, 0.185, 0.640)
            let tintBlueDeltaRgb = deepTintBlueRgb - midTintBlueRgb
            let topHighlightGain = (isDark ? 0.24 : 0.34) * tintWeight
            let midBandHighlightGain = (isDark ? 0.26 : 0.32) * tintWeight
            let blueTintGain = (increasedContrast ? 0.94 : 0.90) * tintWeight
            tintTopScaleAndWeight = SIMD4<Float>(
                topTransmissionScale.x,
                topTransmissionScale.y,
                topTransmissionScale.z,
                tintWeight
            )
            tintDeltaScaleAndInverseRimInset = SIMD4<Float>(
                transmissionDeltaScale.x,
                transmissionDeltaScale.y,
                transmissionDeltaScale.z,
                invRimInsetPx
            )
            domeTopHighlightAndGain = SIMD4<Float>(
                topHighlightRgb.x,
                topHighlightRgb.y,
                topHighlightRgb.z,
                topHighlightGain
            )
            domeMidTintAndBandGain = SIMD4<Float>(
                midTintBlueRgb.x,
                midTintBlueRgb.y,
                midTintBlueRgb.z,
                midBandHighlightGain
            )
            domeDeepTintDeltaAndGain = SIMD4<Float>(
                tintBlueDeltaRgb.x,
                tintBlueDeltaRgb.y,
                tintBlueDeltaRgb.z,
                blueTintGain
            )
        } else {
            tintTopScaleAndWeight = .zero
            tintDeltaScaleAndInverseRimInset = .zero
            domeTopHighlightAndGain = .zero
            domeMidTintAndBandGain = .zero
            domeDeepTintDeltaAndGain = .zero
        }

        let sharpRimWeight: Float = increasedContrast ? 0.90 : 0.78
        let keyFillGain: Float = isDark ? 0.48 : 0.34
        let sharpHighlightGain = 0.72 * keyFillGain
        let diffuseHighlightGain = 0.48 * keyFillGain

        let maxCircleRadius = metrics.circleRadiusPx + shadowCutoff
        let maxCircleRadiusSquared = maxCircleRadius * maxCircleRadius
        let safeBottomBlendRadius = max(metrics.bottomRoundRadiusPx, 0.001)
        let halfInverseBottomBlendRadius = 0.5 / safeBottomBlendRadius

        self.viewportAndMorph = SIMD4<Float>(invViewportX, invViewportY, morph, invOneMinusMorph)
        if isCircleOnly {
            self.parabolaGeometry = .zero
            self.solverGeometry = .zero
            self.earlyOutGeometry = .zero
            self.bottomGeometry = .zero
            self.waveParams = .zero
        } else {
            self.parabolaGeometry = SIMD4<Float>(
                metrics.parabolaCenterXPx,
                metrics.parabolaApexYPx,
                halfWidth,
                invHalfWidth
            )
            self.solverGeometry = SIMD4<Float>(
                normalizedCurvature,
                inverseCurvatureThird,
                inverseCurvatureSquaredSixth,
                cubicConstantScale
            )
            self.earlyOutGeometry = SIMD4<Float>(
                apexMinYPx,
                curvaturePx,
                fourTimesCurvaturePxSquared,
                deepInteriorRadiusNorm
            )
            self.bottomGeometry = isParabolaOnly
                ? SIMD4<Float>(0.0, 0.0, 0.0, invDomeHeight)
                : SIMD4<Float>(
                    metrics.bottomPlaneYPx,
                    safeBottomBlendRadius,
                    halfInverseBottomBlendRadius,
                    invDomeHeight
                )
            self.waveParams = SIMD4<Float>(effectiveApexPx, effectiveRipplePx, waveCenterNorm, waveMaxAbsShift)
        }
        self.circleGeometry = isParabolaOnly
            ? .zero
            : SIMD4<Float>(
                metrics.circleCenterXPx,
                metrics.circleCenterYPx,
                metrics.circleRadiusPx,
                maxCircleRadiusSquared
            )
        self.shadowParams1 = SIMD4<Float>(shadowCutoff, inverseAntiAliasWidth, shadowOffsetY, invShadowRadius)
        self.shadowParams2 = SIMD4<Float>(
            inverseContactOcclusionLog2Scale,
            dropOpacity,
            contactOpacity,
            contactOcclusionCutoffPx
        )
        self.shadowTintAndCutoffSquared = SIMD4<Float>(shadowTint.x, shadowTint.y, shadowTint.z, shadowCutoffSquared)
        self.lensParams = SIMD4<Float>(circleLensScale, parabolaLensOffsetX, parabolaLensOffsetY, baseBlurScale)
        self.opticsParams1 = SIMD4<Float>(innerHeightPx, invInnerHeightPx, innerAmountPx, outwardCutoffPx)
        self.opticsParams2 = SIMD4<Float>(
            aberrationPx,
            aberrationChromaScale,
            inverseAberrationHeightPx,
            aberrationCutoffPx
        )
        self.clearFaceConst = SIMD4<Float>(
            surfaceTintOffset.x,
            surfaceTintOffset.y,
            surfaceTintOffset.z,
            wideFillMix
        )
        self.clearFaceCoefficients = SIMD4<Float>(
            darkLumaCompression,
            chromaLinearCoeff,
            chromaQuadraticCoeff,
            lumaBiasCoeff
        )
        self.glowParams = SIMD4<Float>(glowCenterY, invGlowRadius, glowStrength, invBaseBlurSpan)
        self.glowColor = SIMD4<Float>(0.18, 0.68, 1.0, 1.0)
        self.tintTopScaleAndWeight = tintTopScaleAndWeight
        self.tintDeltaScaleAndInverseRimInset = tintDeltaScaleAndInverseRimInset
        self.domeTopHighlightAndGain = domeTopHighlightAndGain
        self.domeMidTintAndBandGain = domeMidTintAndBandGain
        self.domeDeepTintDeltaAndGain = domeDeepTintDeltaAndGain
        self.rimParams1 = SIMD4<Float>(1.0 / sharpHeightPx, 1.0 / diffuseBandPx, rimMaxHeightPx, sharpRimWeight)
        self.rimParams2 = SIMD4<Float>(sharpHighlightGain, diffuseHighlightGain, keyFillGain, 0.0)
    }

    var pipelineMode: ParabolicDomePipelineMode {
        let morph = viewportAndMorph.z
        if morph <= 0.001 {
            return .parabola
        }
        if morph >= 0.999 {
            return .circle
        }
        return .morphing
    }

    private static func safeClampedPixelInt(_ value: Float, lower: Int, upper: Int, pad: Int) -> Int {
        guard value.isFinite else {
            if value.isNaN {
                return lower
            }
            return value.sign == .minus ? lower : upper
        }
        let guardMargin = Float(abs(pad) + 2)
        let clampedFloat = min(max(value, Float(lower) - guardMargin), Float(upper) + guardMargin)
        let rounded = pad < 0 ? Int(floor(clampedFloat)) + pad : Int(ceil(clampedFloat)) + pad
        return max(lower, min(upper, rounded))
    }

    func conservativeDomeRect(drawableWidth: Int, drawableHeight: Int) -> ParabolicPixelRect {
        guard drawableWidth > 0, drawableHeight > 0 else {
            return ParabolicPixelRect(minX: 0, minY: 0, maxX: 0, maxY: 0)
        }
        let heightFloat = Float(drawableHeight)
        let cutoff = shadowParams1.x

        var rawMinX: Float
        var rawMinY: Float
        var rawMaxX: Float
        var rawMaxY: Float

        switch pipelineMode {
        case .circle:
            let radiusWithShadow = circleGeometry.z + cutoff
            rawMinX = circleGeometry.x - radiusWithShadow
            rawMaxX = circleGeometry.x + radiusWithShadow
            rawMinY = circleGeometry.y - radiusWithShadow
            rawMaxY = circleGeometry.y + radiusWithShadow

        case .parabola:
            let parabolaTopY = earlyOutGeometry.x - cutoff
            if parabolaTopY > heightFloat {
                return ParabolicPixelRect(minX: 0, minY: 0, maxX: 0, maxY: 0)
            }
            let safeCurvaturePx = max(earlyOutGeometry.y, 1e-6)
            let verticalSpan = max(0.0, heightFloat - parabolaTopY)
            let halfSpanX = sqrt(verticalSpan / safeCurvaturePx) + cutoff
            rawMinX = parabolaGeometry.x - halfSpanX
            rawMaxX = parabolaGeometry.x + halfSpanX
            rawMinY = parabolaTopY
            rawMaxY = heightFloat

        case .morphing:
            let radiusWithShadow = circleGeometry.z + cutoff
            rawMinX = circleGeometry.x - radiusWithShadow
            rawMaxX = circleGeometry.x + radiusWithShadow
            rawMinY = circleGeometry.y - radiusWithShadow
            rawMaxY = circleGeometry.y + radiusWithShadow

            let parabolaTopY = earlyOutGeometry.x - cutoff
            let parabolaBottomY = bottomGeometry.x + cutoff
            if parabolaBottomY >= 0.0 && parabolaTopY <= heightFloat && parabolaTopY <= parabolaBottomY {
                let parabolaMaxVisibleY = min(heightFloat, parabolaBottomY)
                let safeCurvaturePx = max(earlyOutGeometry.y, 1e-6)
                let verticalSpan = max(0.0, parabolaMaxVisibleY - parabolaTopY)
                let halfSpanX = sqrt(verticalSpan / safeCurvaturePx) + cutoff
                rawMinX = min(rawMinX, parabolaGeometry.x - halfSpanX)
                rawMaxX = max(rawMaxX, parabolaGeometry.x + halfSpanX)
                rawMinY = min(rawMinY, parabolaTopY)
                rawMaxY = max(rawMaxY, parabolaBottomY)
            }
        }

        var minX = Self.safeClampedPixelInt(rawMinX, lower: 0, upper: drawableWidth, pad: -2)
        var minY = Self.safeClampedPixelInt(rawMinY, lower: 0, upper: drawableHeight, pad: -2)
        var maxX = Self.safeClampedPixelInt(rawMaxX, lower: 0, upper: drawableWidth, pad: 2)
        var maxY = Self.safeClampedPixelInt(rawMaxY, lower: 0, upper: drawableHeight, pad: 2)

        if maxX <= minX || maxY <= minY {
            return ParabolicPixelRect(minX: 0, minY: 0, maxX: 0, maxY: 0)
        }

        minX = minX & ~1
        minY = minY & ~1
        maxX = min(drawableWidth, (maxX + 1) & ~1)
        maxY = min(drawableHeight, (maxY + 1) & ~1)

        if minX < 4 {
            minX = 0
        }
        if minY < 4 {
            minY = 0
        }
        if drawableWidth - maxX < 4 {
            maxX = drawableWidth
        }
        if drawableHeight - maxY < 4 {
            maxY = drawableHeight
        }

        return ParabolicPixelRect(minX: minX, minY: minY, maxX: maxX, maxY: maxY)
    }

    func complementStripRects(
        domeRect: ParabolicPixelRect,
        drawableWidth: Int,
        drawableHeight: Int
    ) -> (uniforms: ParabolicRectsUniforms, count: Int) {
        let invViewport = SIMD4<Float>(
            1.0 / Float(max(drawableWidth, 1)),
            1.0 / Float(max(drawableHeight, 1)),
            0.0,
            0.0
        )
        guard drawableWidth > 0, drawableHeight > 0 else {
            return (
                ParabolicRectsUniforms(
                    invViewport: invViewport,
                    rect0: .zero,
                    rect1: .zero,
                    rect2: .zero,
                    rect3: .zero
                ),
                0
            )
        }
        if domeRect.isEmpty {
            let fullRect = SIMD4<Float>(0.0, 0.0, Float(drawableWidth), Float(drawableHeight))
            return (
                ParabolicRectsUniforms(
                    invViewport: invViewport,
                    rect0: fullRect,
                    rect1: .zero,
                    rect2: .zero,
                    rect3: .zero
                ),
                1
            )
        }

        let clampedMinX = max(0, min(drawableWidth, domeRect.minX))
        let clampedMinY = max(0, min(drawableHeight, domeRect.minY))
        let clampedMaxX = max(0, min(drawableWidth, domeRect.maxX))
        let clampedMaxY = max(0, min(drawableHeight, domeRect.maxY))

        var rects = (SIMD4<Float>.zero, SIMD4<Float>.zero, SIMD4<Float>.zero, SIMD4<Float>.zero)
        var count = 0

        func appendStrip(_ rect: SIMD4<Float>) {
            switch count {
            case 0: rects.0 = rect
            case 1: rects.1 = rect
            case 2: rects.2 = rect
            case 3: rects.3 = rect
            default: break
            }
            count += 1
        }

        if clampedMinY > 0 {
            appendStrip(SIMD4<Float>(0.0, 0.0, Float(drawableWidth), Float(clampedMinY)))
        }
        if clampedMaxY < drawableHeight {
            appendStrip(SIMD4<Float>(0.0, Float(clampedMaxY), Float(drawableWidth), Float(drawableHeight)))
        }
        if clampedMinX > 0 && clampedMaxY > clampedMinY {
            appendStrip(SIMD4<Float>(0.0, Float(clampedMinY), Float(clampedMinX), Float(clampedMaxY)))
        }
        if clampedMaxX < drawableWidth && clampedMaxY > clampedMinY {
            appendStrip(SIMD4<Float>(Float(clampedMaxX), Float(clampedMinY), Float(drawableWidth), Float(clampedMaxY)))
        }

        return (
            ParabolicRectsUniforms(
                invViewport: invViewport,
                rect0: rects.0,
                rect1: rects.1,
                rect2: rects.2,
                rect3: rects.3
            ),
            count
        )
    }

    func singleRectUniforms(
        rect: ParabolicPixelRect,
        drawableWidth: Int,
        drawableHeight: Int
    ) -> ParabolicRectsUniforms {
        let invViewport = SIMD4<Float>(
            1.0 / Float(max(drawableWidth, 1)),
            1.0 / Float(max(drawableHeight, 1)),
            0.0,
            0.0
        )
        let rectVector = SIMD4<Float>(
            Float(rect.minX),
            Float(rect.minY),
            Float(rect.maxX),
            Float(rect.maxY)
        )
        return ParabolicRectsUniforms(
            invViewport: invViewport,
            rect0: rectVector,
            rect1: .zero,
            rect2: .zero,
            rect3: .zero
        )
    }

    func conservativeBlurRects(
        domeRect: ParabolicPixelRect,
        drawableWidth: Int,
        drawableHeight: Int,
        blurWidth: Int,
        blurHeight: Int
    ) -> (passA: ParabolicPixelRect, passB: ParabolicPixelRect) {
        let emptyRect = ParabolicPixelRect(minX: 0, minY: 0, maxX: 0, maxY: 0)
        guard !domeRect.isEmpty,
            drawableWidth > 0,
            drawableHeight > 0,
            blurWidth > 0,
            blurHeight > 0
        else {
            return (emptyRect, emptyRect)
        }

        let aberrationMargin = opticsParams2.x > 0.05 ? 0.75 * opticsParams2.x : 0.0
        let absCircleLensScale = abs(lensParams.x)
        let circleReachX: Float
        let circleReachY: Float
        if absCircleLensScale > 0.0 {
            let maxDeltaX = max(
                abs(Float(domeRect.minX) - circleGeometry.x),
                abs(Float(domeRect.maxX) - circleGeometry.x)
            )
            let maxDeltaY = max(
                abs(Float(domeRect.minY) - circleGeometry.y),
                abs(Float(domeRect.maxY) - circleGeometry.y)
            )
            circleReachX = absCircleLensScale * maxDeltaX
            circleReachY = absCircleLensScale * maxDeltaY
        } else {
            circleReachX = 0.0
            circleReachY = 0.0
        }

        let sampleReachXPx = opticsParams1.z + aberrationMargin + abs(lensParams.y) + circleReachX
        let sampleReachYPx = opticsParams1.z + aberrationMargin + abs(lensParams.z) + circleReachY

        let scaleX = Float(blurWidth) / Float(drawableWidth)
        let scaleY = Float(blurHeight) / Float(drawableHeight)

        let passBMinX = Self.safeClampedPixelInt((Float(domeRect.minX) - sampleReachXPx) * scaleX, lower: 0, upper: blurWidth, pad: -1)
        let passBMinY = Self.safeClampedPixelInt((Float(domeRect.minY) - sampleReachYPx) * scaleY, lower: 0, upper: blurHeight, pad: -1)
        let passBMaxX = Self.safeClampedPixelInt((Float(domeRect.maxX) + sampleReachXPx) * scaleX, lower: 0, upper: blurWidth, pad: 1)
        let passBMaxY = Self.safeClampedPixelInt((Float(domeRect.maxY) + sampleReachYPx) * scaleY, lower: 0, upper: blurHeight, pad: 1)
        let passB = ParabolicPixelRect(
            minX: passBMinX,
            minY: passBMinY,
            maxX: passBMaxX,
            maxY: passBMaxY
        )

        if passB.isEmpty {
            return (emptyRect, emptyRect)
        }

        let passAVerticalPadding = 4
        let passA = ParabolicPixelRect(
            minX: passB.minX,
            minY: max(0, passB.minY - passAVerticalPadding),
            maxX: passB.maxX,
            maxY: min(blurHeight, passB.maxY + passAVerticalPadding)
        )
        return (passA, passB)
    }
}

private let parabolicMorphStartProgress: Float = 0.04
private let parabolicMorphEndProgress: Float = 0.84
private let parabolicTintFadeStartProgress: Float = 0.04
private let parabolicTintFadeEndProgress: Float = 0.64
private let parabolicBevelMinPt: Float = 8.0
private let parabolicBevelMaxPt: Float = 50.0
private let parabolicRefractionMinPt: Float = 12.0
private let parabolicRefractionMaxPt: Float = 82.0
private let parabolicBaseAberrationMinPt: Float = 4.0
private let parabolicBaseAberrationMaxPt: Float = 7.0
private let parabolicPullAberrationMinPt: Float = 16.0
private let parabolicPullAberrationMaxPt: Float = 23.0
private let parabolicMinDomeHeightPt: Float = 96.0
private let parabolicHalfWidthHeightFactor: Float = 2.35
private let parabolicHalfWidthViewportRatio: Float = 0.495
private let parabolicHalfWidthMinViewportRatio: Float = 0.44
private let parabolicBottomExtendPt: Float = 140.0
private let parabolicCapillaryWaveFrequency: Float = 6.5973446
private let parabolicCapillaryWaveEnvelope: Float = 1.45
private let parabolicApexArchAttenuation: Float = 0.22
private let parabolicFallbackWaveSegments: Int = 36

private func parabolicSmoothStep(_ edge0: Float, _ edge1: Float, _ value: Float) -> Float {
    guard edge1 > edge0 else {
        return value >= edge1 ? 1.0 : 0.0
    }
    let ratio = min(max((value - edge0) / (edge1 - edge0), 0.0), 1.0)
    return ratio * ratio * (3.0 - 2.0 * ratio)
}

private func parabolicSmootherStep(_ edge0: Float, _ edge1: Float, _ value: Float) -> Float {
    guard edge1 > edge0 else {
        return value >= edge1 ? 1.0 : 0.0
    }
    let ratio = min(max((value - edge0) / (edge1 - edge0), 0.0), 1.0)
    return ratio * ratio * ratio * (ratio * (ratio * 6.0 - 15.0) + 10.0)
}

private func parabolicCircleCenterY(_ heightPt: Float, _ progress: Float) -> Float {
    heightPt * (1.03 - 0.72 * progress)
}

private func parabolicCircleRadius(_ spanPt: Float, _ progress: Float) -> Float {
    let ratio = min(max((progress - 0.20) / (0.98 - 0.20), 0.0), 1.0)
    let smooth = ratio * ratio * (3.0 - 2.0 * ratio)
    return spanPt * (0.58 - 0.455 * smooth)
}

private func parabolicCircleTopY(_ heightPt: Float, _ spanPt: Float, _ progress: Float) -> Float {
    parabolicCircleCenterY(heightPt, progress) - max(22.0, parabolicCircleRadius(spanPt, progress))
}

func evaluateParabolicWaveShiftPx(
    normalizedX: Float,
    apexBouncePx: Float,
    ripplePx: Float,
    waveCenterNorm: Float,
    waveAttenuation: Float
) -> Float {
    if waveAttenuation <= 0.001 || (abs(apexBouncePx) + abs(ripplePx)) <= 0.01 {
        return 0.0
    }
    let clampedNormalizedX = min(max(normalizedX, -1.25), 1.25)
    let capillary: Float
    if abs(ripplePx) > 0.001 {
        let deltaNormalizedX = clampedNormalizedX - waveCenterNorm
        let envelope = exp(-parabolicCapillaryWaveEnvelope * deltaNormalizedX * deltaNormalizedX)
        capillary = ripplePx * cos(parabolicCapillaryWaveFrequency * deltaNormalizedX) * envelope
    } else {
        capillary = 0.0
    }
    let crest = apexBouncePx * max(0.0, 1.0 - parabolicApexArchAttenuation * clampedNormalizedX * clampedNormalizedX)
    return (crest + capillary) * waveAttenuation
}

func computeParabolicDomeMetrics(
    viewportWidthPt: Float,
    viewportHeightPt: Float,
    spanPt: Float,
    scalePx: Float,
    input: ParabolicDomeInput,
    isHighContrast: Bool
) -> ParabolicDomeMetrics {
    let progress = min(max(input.progress, 0.0), 1.0)
    let morph = parabolicSmootherStep(parabolicMorphStartProgress, parabolicMorphEndProgress, progress)
    let tintWeight = 1.0 - parabolicSmootherStep(parabolicTintFadeStartProgress, parabolicTintFadeEndProgress, progress)

    let safeScale = max(scalePx, 1.0)
    let widthPx = max(viewportWidthPt * safeScale, 1.0)
    let heightPx = max(viewportHeightPt * safeScale, 1.0)
    let offsetXPx = input.offsetX * safeScale
    let offsetYPx = input.offsetY * safeScale

    let restingApexPt = parabolicCircleTopY(viewportHeightPt, spanPt, 0.0)
    let currentCenterYPt = parabolicCircleCenterY(viewportHeightPt, progress)
    let currentRadiusPt = max(parabolicCircleRadius(spanPt, progress), 22.0)
    let currentApexPt = currentCenterYPt - currentRadiusPt
    let parabolaApexYPx = currentApexPt * safeScale + offsetYPx

    let baseDomeHeightPt = max(viewportHeightPt - restingApexPt, parabolicMinDomeHeightPt)
    let parabolaDomeHeightPx = baseDomeHeightPt * safeScale

    let idealHalfWidthPt = min(
        viewportWidthPt * parabolicHalfWidthViewportRatio,
        max(
            baseDomeHeightPt * parabolicHalfWidthHeightFactor,
            viewportWidthPt * parabolicHalfWidthMinViewportRatio
        )
    )
    let parabolaHalfWidthPx = max(idealHalfWidthPt * safeScale, 1.0)
    let parabolaCenterXPx = widthPx * 0.5 + offsetXPx * 0.35

    let circleCenterXPx = widthPx * 0.5 + offsetXPx
    let circleCenterYPx = currentCenterYPt * safeScale + offsetYPx
    let circleRadiusPx = currentRadiusPt * safeScale

    let closedBottomYPx = circleCenterYPx + circleRadiusPx
    let openBottomYPx = max(heightPx + parabolicBottomExtendPt * safeScale, closedBottomYPx)
    let bottomPlaneYPx = openBottomYPx + (closedBottomYPx - openBottomYPx) * morph
    let bottomRoundRadiusPx = (24.0 + 36.0 * morph) * safeScale

    let domeSizePx = min(parabolaHalfWidthPx * 2.0, parabolaDomeHeightPx)
    let circleSizePx = min(circleRadiusPx * 2.0, domeSizePx)
    let effectiveSizePx = domeSizePx + (circleSizePx - domeSizePx) * morph

    let bevelRatio: Float = 0.21 - 0.02 * morph
    let bevelPx = min(
        max(effectiveSizePx * bevelRatio, parabolicBevelMinPt * safeScale),
        parabolicBevelMaxPt * safeScale
    )

    let refractionRatio: Float = 0.35 - 0.08 * morph
    let thicknessPx = min(
        max(effectiveSizePx * refractionRatio, parabolicRefractionMinPt * safeScale),
        parabolicRefractionMaxPt * safeScale
    )

    let pullLiftBell = parabolicSmootherStep(0.02, 0.16, progress)
        * (1.0 - parabolicSmootherStep(0.58, 0.88, progress))
    let motionFade = 1.0 - parabolicSmootherStep(0.70, 0.90, progress)
    let pullMotionEnergy = min(
        max(
            (abs(input.offsetY) * 0.030 + abs(input.apexBounce) * 0.042 + abs(input.rippleOffset) * 0.052)
                * motionFade,
            0.0
        ),
        1.0
    )
    let aberrationBoost = max(pullLiftBell, pullMotionEnergy)
    let domeRestWeight = 1.0 - parabolicSmootherStep(0.60, 0.88, progress)
    let domeBaseAberrationPx = min(
        max(effectiveSizePx * 0.030, parabolicBaseAberrationMinPt * safeScale),
        parabolicBaseAberrationMaxPt * safeScale
    ) * domeRestWeight
    let pullMaxAberrationPx = min(
        max(effectiveSizePx * 0.105, parabolicPullAberrationMinPt * safeScale),
        parabolicPullAberrationMaxPt * safeScale
    ) * aberrationBoost
    let aberrationPx = max(domeBaseAberrationPx, pullMaxAberrationPx)

    let glowOpacity = min(
        max(isHighContrast ? input.innerGlowIntensity * 0.35 : input.innerGlowIntensity, 0.0),
        1.0
    )
    let glowLift = parabolicSmootherStep(0.0, 0.42, progress)
    let waveAttenuation = min(max(1.0 - morph, 0.0), 1.0)

    return ParabolicDomeMetrics(
        parabolaCenterXPx: parabolaCenterXPx,
        parabolaApexYPx: parabolaApexYPx,
        parabolaHalfWidthPx: parabolaHalfWidthPx,
        parabolaDomeHeightPx: parabolaDomeHeightPx,
        circleCenterXPx: circleCenterXPx,
        circleCenterYPx: circleCenterYPx,
        circleRadiusPx: circleRadiusPx,
        morph: morph,
        tintWeight: tintWeight,
        bottomPlaneYPx: bottomPlaneYPx,
        bottomRoundRadiusPx: bottomRoundRadiusPx,
        bevelPx: bevelPx,
        thicknessPx: thicknessPx,
        aberrationPx: aberrationPx,
        aberrationBoost: aberrationBoost,
        glowOpacity: glowOpacity,
        glowLift: glowLift,
        apexBouncePx: input.apexBounce * safeScale,
        ripplePx: input.rippleOffset * safeScale,
        waveCenterNorm: input.waveCenterNorm,
        waveAttenuation: waveAttenuation
    )
}

struct ParabolicUpArrowShape: Shape {
    func path(in rect: CGRect) -> Path {
        let centerX = rect.midX
        let topY = rect.minY + 1.8
        let bottomY = rect.maxY - 1.3
        let headSize = rect.width * 0.28
        var path = Path()
        path.move(to: CGPoint(x: centerX, y: bottomY))
        path.addLine(to: CGPoint(x: centerX, y: topY))
        path.move(to: CGPoint(x: centerX - headSize, y: topY + headSize))
        path.addLine(to: CGPoint(x: centerX, y: topY))
        path.addLine(to: CGPoint(x: centerX + headSize, y: topY + headSize))
        return path
    }
}

struct ParabolicDomeFallbackLayer: View, Equatable {
    private static let domeGradientOpaque = Gradient(stops: [
        .init(color: Color(red: 0.94, green: 0.98, blue: 1.0).opacity(0.62), location: 0.00),
        .init(color: Color(red: 0.78, green: 0.90, blue: 1.0).opacity(0.72), location: 0.24),
        .init(color: Color(red: 0.07, green: 0.39, blue: 0.90).opacity(0.90), location: 0.56),
        .init(color: Color(red: 0.02, green: 0.16, blue: 0.56).opacity(0.96), location: 1.00)
    ])
    private static let domeGradientHighContrast = Gradient(stops: [
        .init(color: Color(red: 0.94, green: 0.98, blue: 1.0).opacity(0.56), location: 0.00),
        .init(color: Color(red: 0.78, green: 0.90, blue: 1.0).opacity(0.54), location: 0.24),
        .init(color: Color(red: 0.07, green: 0.39, blue: 0.90).opacity(0.82), location: 0.56),
        .init(color: Color(red: 0.02, green: 0.16, blue: 0.56).opacity(0.96), location: 1.00)
    ])
    private static let domeGradientStandard = Gradient(stops: [
        .init(color: Color(red: 0.94, green: 0.98, blue: 1.0).opacity(0.44), location: 0.00),
        .init(color: Color(red: 0.78, green: 0.90, blue: 1.0).opacity(0.54), location: 0.24),
        .init(color: Color(red: 0.07, green: 0.39, blue: 0.90).opacity(0.82), location: 0.56),
        .init(color: Color(red: 0.02, green: 0.16, blue: 0.56).opacity(0.96), location: 1.00)
    ])
    private static let rimGlowGradientDark = Gradient(stops: [
        .init(color: Color(red: 0.86, green: 0.96, blue: 1.0).opacity(0.44), location: 0.0),
        .init(color: .clear, location: 1.0)
    ])
    private static let rimGlowGradientLight = Gradient(stops: [
        .init(color: Color(red: 0.86, green: 0.96, blue: 1.0).opacity(0.52), location: 0.0),
        .init(color: .clear, location: 1.0)
    ])
    private static let rimHighlightGradientHighContrast = Gradient(stops: [
        .init(color: Color(red: 0.92, green: 0.98, blue: 1.0).opacity(0.92), location: 0.0),
        .init(color: Color(red: 0.76, green: 0.92, blue: 1.0).opacity(0.32), location: 0.55),
        .init(color: .clear, location: 1.0)
    ])
    private static let rimHighlightGradientStandard = Gradient(stops: [
        .init(color: Color(red: 0.92, green: 0.98, blue: 1.0).opacity(0.78), location: 0.0),
        .init(color: Color(red: 0.76, green: 0.92, blue: 1.0).opacity(0.32), location: 0.55),
        .init(color: .clear, location: 1.0)
    ])
    private static let circleShadowGradientDark = Gradient(stops: [
        .init(color: AppTheme.accent.opacity(0.24), location: 0.42),
        .init(color: AppTheme.accent.opacity(0.09), location: 0.70),
        .init(color: .clear, location: 1.0)
    ])
    private static let circleShadowGradientLight = Gradient(stops: [
        .init(color: AppTheme.accent.opacity(0.12), location: 0.42),
        .init(color: AppTheme.accent.opacity(0.045), location: 0.70),
        .init(color: .clear, location: 1.0)
    ])
    private static let circleOpaqueShading = GraphicsContext.Shading.color(AppTheme.cardBackground)
    private static let circleFillGradientDark = Gradient(colors: [
        Color(red: 0.10, green: 0.13, blue: 0.20).opacity(0.66),
        Color(red: 0.06, green: 0.08, blue: 0.14).opacity(0.54)
    ])
    private static let circleFillGradientLight = Gradient(colors: [
        Color.white.opacity(0.78),
        Color(red: 0.92, green: 0.95, blue: 1.0).opacity(0.56)
    ])
    private static let circleGlowGradient = Gradient(stops: [
        .init(color: Color(red: 0.18, green: 0.68, blue: 1.0).opacity(0.28), location: 0.0),
        .init(color: Color(red: 0.18, green: 0.68, blue: 1.0).opacity(0.42), location: 0.72),
        .init(color: .clear, location: 1.0)
    ])
    private static let circleRimGradientDark = Gradient(stops: [
        .init(color: Color.white.opacity(0.78), location: 0.00),
        .init(color: Color.white.opacity(0.06), location: 0.46),
        .init(color: Color.white.opacity(0.06), location: 0.54),
        .init(color: Color.white.opacity(0.76), location: 1.00)
    ])
    private static let circleRimGradientLight = Gradient(stops: [
        .init(color: Color.white.opacity(0.92), location: 0.00),
        .init(color: Color.white.opacity(0.06), location: 0.46),
        .init(color: Color.white.opacity(0.06), location: 0.54),
        .init(color: Color.white.opacity(0.90), location: 1.00)
    ])
    private static let rimGlowStrokeStyle = StrokeStyle(lineWidth: 10.0, lineCap: .round)
    private static let rimHighlightStrokeStyleHighContrast = StrokeStyle(lineWidth: 3.2, lineCap: .round)
    private static let rimHighlightStrokeStyleStandard = StrokeStyle(lineWidth: 2.6, lineCap: .round)
    private static let circleRimStrokeStyleHighContrast = StrokeStyle(lineWidth: 2.0)
    private static let circleRimStrokeStyleStandard = StrokeStyle(lineWidth: 1.5)

    let scheme: ColorScheme
    let increasedContrast: Bool
    let opaqueSurface: Bool
    let input: ParabolicDomeInput

    var body: some View {
        let isDark = scheme == .dark
        Canvas { context, size in
            guard size.width > 1, size.height > 1 else { return }
            let widthPt = Float(size.width)
            let heightPt = Float(size.height)
            let spanPt = min(widthPt, heightPt * 0.56)
            let metrics = computeParabolicDomeMetrics(
                viewportWidthPt: widthPt,
                viewportHeightPt: heightPt,
                spanPt: spanPt,
                scalePx: 1.0,
                input: input,
                isHighContrast: increasedContrast
            )

            let domeAlpha = Double(min(max(1.0 - parabolicSmootherStep(0.28, 0.78, metrics.morph), 0.0), 1.0))
            if domeAlpha > 0.005 {
                let centerApexShift = evaluateParabolicWaveShiftPx(
                    normalizedX: 0.0,
                    apexBouncePx: metrics.apexBouncePx,
                    ripplePx: metrics.ripplePx,
                    waveCenterNorm: metrics.waveCenterNorm,
                    waveAttenuation: metrics.waveAttenuation
                )
                let apexTopY = CGFloat(metrics.parabolaApexYPx + centerApexShift)
                let bottomY = CGFloat(metrics.parabolaApexYPx + metrics.parabolaDomeHeightPx)
                let centerX = CGFloat(metrics.parabolaCenterXPx)
                let halfWidth = max(metrics.parabolaHalfWidthPx, 1.0)
                let leftNormalizedX = min(-1.0, (-2.0 - metrics.parabolaCenterXPx) / halfWidth)
                let rightNormalizedX = max(1.0, (widthPt + 2.0 - metrics.parabolaCenterXPx) / halfWidth)
                let maxAbsNormalizedX = max(abs(leftNormalizedX), abs(rightNormalizedX))
                let hasRipple = abs(metrics.ripplePx) > 0.15 && metrics.waveAttenuation > 0.001
                let hasActiveCrest = abs(metrics.apexBouncePx) > 0.01 && metrics.waveAttenuation > 0.001

                var rimPath = Path()
                var fillPath: Path
                if hasRipple || (maxAbsNormalizedX > 1.25 && hasActiveCrest) {
                    let parabolaCenterX = metrics.parabolaCenterXPx
                    let parabolaApexY = metrics.parabolaApexYPx
                    let domeHeight = metrics.parabolaDomeHeightPx
                    let waveCenterNorm = metrics.waveCenterNorm
                    let effectiveApexPx = metrics.apexBouncePx * metrics.waveAttenuation
                    let effectiveRipplePx = hasRipple ? metrics.ripplePx * metrics.waveAttenuation : 0.0
                    let leftX = CGFloat(parabolaCenterX + leftNormalizedX * halfWidth)
                    let rightX = CGFloat(parabolaCenterX + rightNormalizedX * halfWidth)
                    let leftShift = evaluateParabolicWaveShiftPx(
                        normalizedX: leftNormalizedX,
                        apexBouncePx: metrics.apexBouncePx,
                        ripplePx: hasRipple ? metrics.ripplePx : 0.0,
                        waveCenterNorm: waveCenterNorm,
                        waveAttenuation: metrics.waveAttenuation
                    )
                    let rightShift = evaluateParabolicWaveShiftPx(
                        normalizedX: rightNormalizedX,
                        apexBouncePx: metrics.apexBouncePx,
                        ripplePx: hasRipple ? metrics.ripplePx : 0.0,
                        waveCenterNorm: waveCenterNorm,
                        waveAttenuation: metrics.waveAttenuation
                    )
                    let leftStartY = CGFloat(parabolaApexY + domeHeight * leftNormalizedX * leftNormalizedX + leftShift)
                    let rightEndY = CGFloat(parabolaApexY + domeHeight * rightNormalizedX * rightNormalizedX + rightShift)
                    let extendedBottomY = max(size.height + 24.0, max(leftStartY, rightEndY) + 24.0)
                    let normalizedSpan = rightNormalizedX - leftNormalizedX
                    let invSegments = 1.0 / Float(parabolicFallbackWaveSegments)

                    rimPath.move(to: CGPoint(x: leftX, y: leftStartY))
                    for step in 1..<parabolicFallbackWaveSegments {
                        let normalizedX = leftNormalizedX + normalizedSpan * (Float(step) * invSegments)
                        let clampedNormalizedX = min(max(normalizedX, -1.25), 1.25)
                        var shift = effectiveApexPx
                            * max(0.0, 1.0 - parabolicApexArchAttenuation * clampedNormalizedX * clampedNormalizedX)
                        if hasRipple {
                            let deltaNormalizedX = clampedNormalizedX - waveCenterNorm
                            let envelope = exp(-parabolicCapillaryWaveEnvelope * deltaNormalizedX * deltaNormalizedX)
                            shift += effectiveRipplePx * cos(parabolicCapillaryWaveFrequency * deltaNormalizedX) * envelope
                        }
                        let pointX = CGFloat(parabolaCenterX + normalizedX * halfWidth)
                        let pointY = CGFloat(parabolaApexY + domeHeight * normalizedX * normalizedX + shift)
                        rimPath.addLine(to: CGPoint(x: pointX, y: pointY))
                    }
                    rimPath.addLine(to: CGPoint(x: rightX, y: rightEndY))

                    fillPath = rimPath
                    fillPath.addLine(to: CGPoint(x: rightX, y: extendedBottomY))
                    fillPath.addLine(to: CGPoint(x: leftX, y: extendedBottomY))
                    fillPath.closeSubpath()
                } else {
                    let leftX = CGFloat(metrics.parabolaCenterXPx - maxAbsNormalizedX * halfWidth)
                    let rightX = CGFloat(metrics.parabolaCenterXPx + maxAbsNormalizedX * halfWidth)
                    let archAttenuation = max(
                        0.0,
                        1.0 - parabolicApexArchAttenuation * maxAbsNormalizedX * maxAbsNormalizedX
                    )
                    let edgeY = CGFloat(
                        metrics.parabolaApexYPx
                            + metrics.parabolaDomeHeightPx * maxAbsNormalizedX * maxAbsNormalizedX
                            + metrics.apexBouncePx * archAttenuation * metrics.waveAttenuation
                    )
                    let bezierApexY = CGFloat(metrics.parabolaApexYPx + metrics.apexBouncePx * metrics.waveAttenuation)
                    let controlY = 2.0 * bezierApexY - edgeY
                    let extendedBottomY = max(size.height + 24.0, edgeY + 24.0)

                    rimPath.move(to: CGPoint(x: leftX, y: edgeY))
                    rimPath.addQuadCurve(
                        to: CGPoint(x: rightX, y: edgeY),
                        control: CGPoint(x: centerX, y: controlY)
                    )

                    fillPath = rimPath
                    fillPath.addLine(to: CGPoint(x: rightX, y: extendedBottomY))
                    fillPath.addLine(to: CGPoint(x: leftX, y: extendedBottomY))
                    fillPath.closeSubpath()
                }

                let domeGradient = opaqueSurface
                    ? Self.domeGradientOpaque
                    : (increasedContrast ? Self.domeGradientHighContrast : Self.domeGradientStandard)
                let gradientEndY = max(bottomY, apexTopY + 1.0)
                var domeContext = context
                domeContext.opacity = domeAlpha
                domeContext.fill(
                    fillPath,
                    with: .linearGradient(
                        domeGradient,
                        startPoint: CGPoint(x: centerX, y: apexTopY),
                        endPoint: CGPoint(x: centerX, y: gradientEndY)
                    )
                )

                var clipped = domeContext
                clipped.clip(to: fillPath)
                clipped.stroke(
                    rimPath,
                    with: .linearGradient(
                        isDark ? Self.rimGlowGradientDark : Self.rimGlowGradientLight,
                        startPoint: CGPoint(x: centerX, y: apexTopY),
                        endPoint: CGPoint(x: centerX, y: apexTopY + 24.0)
                    ),
                    style: Self.rimGlowStrokeStyle
                )
                clipped.stroke(
                    rimPath,
                    with: .linearGradient(
                        increasedContrast ? Self.rimHighlightGradientHighContrast : Self.rimHighlightGradientStandard,
                        startPoint: CGPoint(x: centerX, y: apexTopY),
                        endPoint: CGPoint(x: centerX, y: gradientEndY)
                    ),
                    style: increasedContrast
                        ? Self.rimHighlightStrokeStyleHighContrast
                        : Self.rimHighlightStrokeStyleStandard
                )
            }

            let circleAlpha = Double(parabolicSmootherStep(0.16, 0.66, metrics.morph))
            if circleAlpha > 0.005 {
                let center = CGPoint(x: CGFloat(metrics.circleCenterXPx), y: CGFloat(metrics.circleCenterYPx))
                let radius = CGFloat(metrics.circleRadiusPx)
                let shadowRadius = radius * 1.46
                let shadowCenter = CGPoint(x: center.x, y: center.y + 8.0)
                let shadowRect = CGRect(
                    x: shadowCenter.x - shadowRadius,
                    y: shadowCenter.y - shadowRadius,
                    width: shadowRadius * 2.0,
                    height: shadowRadius * 2.0
                )
                var circleContext = context
                circleContext.opacity = circleAlpha
                circleContext.fill(
                    Path(ellipseIn: shadowRect),
                    with: .radialGradient(
                        isDark ? Self.circleShadowGradientDark : Self.circleShadowGradientLight,
                        center: shadowCenter,
                        startRadius: 0,
                        endRadius: shadowRadius
                    )
                )

                let circleRect = CGRect(
                    x: center.x - radius,
                    y: center.y - radius,
                    width: radius * 2.0,
                    height: radius * 2.0
                )
                let circlePath = Path(ellipseIn: circleRect)
                if opaqueSurface {
                    circleContext.fill(circlePath, with: Self.circleOpaqueShading)
                } else {
                    circleContext.fill(
                        circlePath,
                        with: .linearGradient(
                            isDark ? Self.circleFillGradientDark : Self.circleFillGradientLight,
                            startPoint: CGPoint(x: circleRect.minX, y: circleRect.minY),
                            endPoint: CGPoint(x: circleRect.maxX, y: circleRect.maxY)
                        )
                    )
                }

                if metrics.glowOpacity > 0.001 {
                    let glowCenter = CGPoint(
                        x: center.x,
                        y: center.y + CGFloat((-0.14 + 0.14 * metrics.glowLift) * (Float(radius) * 2.0))
                    )
                    var glowContext = circleContext
                    glowContext.opacity = circleAlpha * Double(metrics.glowOpacity)
                    glowContext.fill(
                        circlePath,
                        with: .radialGradient(
                            Self.circleGlowGradient,
                            center: glowCenter,
                            startRadius: 0,
                            endRadius: radius * 1.02
                        )
                    )
                }

                circleContext.stroke(
                    circlePath,
                    with: .linearGradient(
                        isDark ? Self.circleRimGradientDark : Self.circleRimGradientLight,
                        startPoint: CGPoint(x: center.x, y: circleRect.minY),
                        endPoint: CGPoint(x: center.x, y: circleRect.maxY)
                    ),
                    style: increasedContrast
                        ? Self.circleRimStrokeStyleHighContrast
                        : Self.circleRimStrokeStyleStandard
                )
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
