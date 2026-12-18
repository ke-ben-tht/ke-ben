import Foundation
import SwiftUI

enum ParabolicGlassPipelineMode: Int32, Equatable, Sendable {
    case stage1Parabola = 0
    case stage2Circle = 1
    case morphFull = 2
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
    var charge: Float = 0.62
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
    static let subStepMaxDt: Double = 1.0 / 120.0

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
        let subSteps = max(1, Int(ceil(clampedTotal / Self.subStepMaxDt - 0.001)))
        let dt = clampedTotal / Double(subSteps)
        let waveCenterRelaxFactor = abs(waveCenterNorm) > 0.002 ? exp(-dt * Self.waveCenterRelaxRate) : 0.0
        var active = false

        for _ in 0..<subSteps {
            let apexActive = abs(apexOffsetPt) >= Self.offsetDeadbandPt
                || abs(apexVelocityPt) >= Self.velocityDeadbandPt
            if apexActive {
                let apexAccel = -Self.apexStiffness * apexOffsetPt - Self.apexDamping * apexVelocityPt
                apexVelocityPt = min(
                    max(apexVelocityPt + apexAccel * dt, -Self.apexMaxVelocityPt),
                    Self.apexMaxVelocityPt
                )
                apexOffsetPt = min(
                    max(apexOffsetPt + apexVelocityPt * dt, -Self.apexMaxOffsetPt),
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
                let rippleAccel = -Self.rippleStiffness * rippleOffsetPt - Self.rippleDamping * rippleVelocityPt
                rippleVelocityPt = min(
                    max(rippleVelocityPt + rippleAccel * dt, -Self.rippleMaxVelocityPt),
                    Self.rippleMaxVelocityPt
                )
                rippleOffsetPt = min(
                    max(rippleOffsetPt + rippleVelocityPt * dt, -Self.rippleMaxOffsetPt),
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
    let oceanWeight: Float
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

struct ParabolicLiquidGlassShaderUniforms: Equatable, Sendable {
    var viewportAndMorph: SIMD4<Float>
    var parabolaGeom: SIMD4<Float>
    var solverGeom: SIMD4<Float>
    var earlyOutGeom: SIMD4<Float>
    var circleGeom: SIMD4<Float>
    var bottomGeom: SIMD4<Float>
    var shadowParams1: SIMD4<Float>
    var shadowParams2: SIMD4<Float>
    var shadowTintAndCutoffSq: SIMD4<Float>
    var waveParams: SIMD4<Float>
    var lensParams: SIMD4<Float>
    var opticsParams1: SIMD4<Float>
    var opticsParams2: SIMD4<Float>
    var clearFaceConst: SIMD4<Float>
    var clearFaceCoeff: SIMD4<Float>
    var glowParams: SIMD4<Float>
    var glowColor: SIMD4<Float>
    var oceanCrestMulAndWeight: SIMD4<Float>
    var oceanDeltaMulAndInvRimInset: SIMD4<Float>
    var oceanSiriWhiteAndCrestLuster: SIMD4<Float>
    var oceanMidBlueAndBandLuster: SIMD4<Float>
    var oceanDeltaBlueAndBlueGain: SIMD4<Float>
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
        let safeW = Float(max(logicalSize.width, 1.0))
        let safeH = Float(max(logicalSize.height, 1.0))
        let safeScale = Float(max(scale, 1.0))
        let span = min(safeW, safeH * 0.56)
        let metrics = computeParabolicDomeMetrics(
            viewportWidthPt: safeW,
            viewportHeightPt: safeH,
            spanPt: span,
            scalePx: safeScale,
            input: input,
            isHighContrast: increasedContrast
        )
        let isDark = scheme == .dark
        let invViewportX = 1.0 / Float(max(drawableWidth, 1))
        let invViewportY = 1.0 / Float(max(drawableHeight, 1))
        let morph = metrics.morph
        let isStage1 = morph <= 0.001
        let isStage2 = morph >= 0.999
        let invOneMinusMorph: Float = isStage2 ? 0.0 : (isStage1 ? 1.0 : 1.0 / max(1.0 - morph, 1e-4))

        let halfWidth = max(metrics.parabolaHalfWidthPx, 1.0)
        let invHalfWidth = 1.0 / halfWidth
        let domeHeight = max(metrics.parabolaDomeHeightPx, 1.0)
        let invDomeHeight = 1.0 / domeHeight
        let kNorm = domeHeight * invHalfWidth
        let invKNorm = 1.0 / max(kNorm, 0.0001)
        let ikThird = invKNorm * 0.33333334
        let sixthIkSq = invKNorm * invKNorm * 0.16666667
        let qScale = 0.25 * invKNorm * invKNorm
        let kPx = domeHeight * invHalfWidth * invHalfWidth
        let fourKPxSq = 4.0 * kPx * kPx

        let shadowRadius = (11.0 + 10.0 * morph) * safeScale
        let shadowOffsetY = (-1.5 + 9.5 * morph) * safeScale
        let shadowCutoff = shadowRadius * 1.88 + abs(shadowOffsetY)
        let shadowCutoffSq = shadowCutoff * shadowCutoff
        let invAaWidth = 1.0 / max(1.0, safeScale * 0.48)
        let invShadowRadius = 1.0 / max(shadowRadius, 1.0)
        let invContactAoLog2Scale = Float(1.44269504) / (2.2 * safeScale)
        let dropOpacity: Float
        if isDark {
            dropOpacity = 0.26 + 0.08 * morph
        } else if increasedContrast {
            dropOpacity = 0.16 + 0.06 * morph
        } else {
            dropOpacity = 0.11 + 0.05 * morph
        }
        let contactOpacity: Float = isDark ? 0.18 : (increasedContrast ? 0.14 : 0.08)
        let contactAoCutoffPx = 2.2 * safeScale * log(max(contactOpacity, 1e-4) * 5000.0)
        let shadowTint = isDark ? SIMD3<Float>(0.0, 0.01, 0.04) : SIMD3<Float>(0.02, 0.10, 0.24)

        var effectiveApexPx: Float = 0.0
        var effectiveRipplePx: Float = 0.0
        var waveCenterNorm: Float = 0.0
        var waveMaxAbsShift: Float = 0.0
        if !isStage2 && metrics.waveAttenuation > 0.001 && (abs(metrics.apexBouncePx) + abs(metrics.ripplePx)) > 0.01 {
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
        let yApexMinPx = metrics.parabolaApexYPx - waveMaxAbsShift

        let innerHeightPx = max(metrics.bevelPx, 4.0)
        let invInnerHeightPx = 1.0 / innerHeightPx
        let innerAmountPx = max(metrics.thicknessPx, 1.0)
        let aberrationBoost = min(max(metrics.aberrationBoost, 0.0), 1.0)
        let rawAberrationPx = max(metrics.aberrationPx, 0.0)
        let aberrHeightPx = max(innerHeightPx * (0.85 + 0.40 * aberrationBoost), 16.0 * safeScale)
        let aberrationPx: Float
        let aberrChromaScale: Float
        let invAberrHeightPx: Float
        let aberrCutoffPx: Float
        if rawAberrationPx > 0.05 {
            aberrationPx = rawAberrationPx
            aberrChromaScale = aberrationBoost > 0.01 ? 0.36 * aberrationBoost : 0.0
            invAberrHeightPx = 1.0 / aberrHeightPx
            aberrCutoffPx = aberrHeightPx * 0.8274457
        } else {
            aberrationPx = 0.0
            aberrChromaScale = 0.0
            invAberrHeightPx = 0.0
            aberrCutoffPx = 0.0
        }

        let sharpHeightPx = (increasedContrast ? 2.4 : 1.9) * safeScale
        let diffHeightPx = max(min(innerHeightPx * 0.42, 11.0 * safeScale), 1.0)
        let rimMaxHeightPx = max(sharpHeightPx, diffHeightPx)
        let outwardCutoffPx = max(max(innerHeightPx, aberrCutoffPx), rimMaxHeightPx)
        let deepInteriorRNorm = max(max(1.65 * innerHeightPx, aberrCutoffPx), 8.0 * safeScale) * invHalfWidth

        let circleLensScale: Float = isStage1 ? 0.0 : (-0.07 * morph)
        let paraLensMagX: Float = isStage2 ? 0.0 : (-16.0 * safeScale * (1.0 - morph))
        let paraLensMagY: Float = isStage2 ? 0.0 : (18.0 * safeScale * (1.0 - morph))
        let baseBlurScale = 0.04 + 0.03 * morph
        let invBaseBlurSpan = 1.0 / (innerHeightPx * 1.20)
        let wideFillMix = 0.03 + 0.03 * morph

        let clearConstVec: SIMD3<Float>
        let darkMaxLumaComp: Float
        let clearK1: Float
        let clearK2: Float
        let clearA1: Float
        if isDark {
            darkMaxLumaComp = 0.22 + 0.12 * morph
            let darkVeil = 0.04 + ((increasedContrast ? 0.14 : 0.08) - 0.04) * morph
            let oneMinusVeil = 1.0 - darkVeil
            clearConstVec = SIMD3<Float>(repeating: oneMinusVeil * 0.055)
                + SIMD3<Float>(0.10, 0.22, 0.38) * darkVeil
            clearK1 = oneMinusVeil * 1.716
            clearK2 = -oneMinusVeil * 0.396
            clearA1 = oneMinusVeil * 1.045
        } else {
            darkMaxLumaComp = 0.0
            let lumaFloor = 0.04 + 0.06 * morph
            let whiteVeil = 0.04 + ((increasedContrast ? 0.18 : 0.10) - 0.04) * morph
            let oneMinusVeil = 1.0 - whiteVeil
            clearConstVec = SIMD3<Float>(repeating: oneMinusVeil * lumaFloor + whiteVeil)
            clearK1 = oneMinusVeil * 1.28
            clearK2 = 0.0
            clearA1 = oneMinusVeil * (-0.24 - lumaFloor)
        }

        var glowCenterY: Float = 0.0
        var invGlowRadius: Float = 0.0
        var glowStrength: Float = 0.0
        if !isStage1 && metrics.glowOpacity > 0.001 && morph > 0.12 {
            let glowMorph = parabolicSmoothStep(0.12, 0.55, morph)
            let candidateStrength = metrics.glowOpacity * glowMorph * 0.34
            if candidateStrength > 0.0001 {
                glowCenterY = metrics.circleCenterYPx + (-0.14 + 0.14 * metrics.glowLift) * (metrics.circleRadiusPx * 2.0)
                invGlowRadius = 1.0 / max(metrics.circleRadiusPx * 1.04, 1.0)
                glowStrength = candidateStrength
            }
        }

        let oceanCrestMulAndWeight: SIMD4<Float>
        let oceanDeltaMulAndInvRimInset: SIMD4<Float>
        let oceanSiriWhiteAndCrestLuster: SIMD4<Float>
        let oceanMidBlueAndBandLuster: SIMD4<Float>
        let oceanDeltaBlueAndBlueGain: SIMD4<Float>
        if !isStage2 && metrics.oceanWeight > 0.001 {
            let oceanWeight = metrics.oceanWeight
            let invRimInsetPx = 1.0 / (8.0 * safeScale)
            let crestTransmit = isDark ? SIMD3<Float>(0.90, 0.96, 1.0) : SIMD3<Float>(0.92, 0.97, 1.0)
            let deepTransmit = isDark ? SIMD3<Float>(0.18, 0.46, 0.90) : SIMD3<Float>(0.22, 0.50, 0.92)
            let oceanCrestMul = SIMD3<Float>(repeating: 1.0 - oceanWeight) + crestTransmit * oceanWeight
            let oceanDeltaMul = (deepTransmit - crestTransmit) * oceanWeight
            let siriWhite = isDark ? SIMD3<Float>(0.94, 0.975, 1.0) : SIMD3<Float>(1.0, 1.0, 1.0)
            let midSiriBlue = isDark ? SIMD3<Float>(0.055, 0.375, 0.920) : SIMD3<Float>(0.065, 0.415, 0.945)
            let deepSiriBlue = isDark ? SIMD3<Float>(0.014, 0.145, 0.560) : SIMD3<Float>(0.018, 0.185, 0.640)
            let deltaSiriBlue = deepSiriBlue - midSiriBlue
            let oceanCrestLusterGain = (isDark ? 0.24 : 0.34) * oceanWeight
            let oceanBandLusterGain = (isDark ? 0.26 : 0.32) * oceanWeight
            let oceanBlueGain = (increasedContrast ? 0.94 : 0.90) * oceanWeight
            oceanCrestMulAndWeight = SIMD4<Float>(oceanCrestMul.x, oceanCrestMul.y, oceanCrestMul.z, oceanWeight)
            oceanDeltaMulAndInvRimInset = SIMD4<Float>(oceanDeltaMul.x, oceanDeltaMul.y, oceanDeltaMul.z, invRimInsetPx)
            oceanSiriWhiteAndCrestLuster = SIMD4<Float>(siriWhite.x, siriWhite.y, siriWhite.z, oceanCrestLusterGain)
            oceanMidBlueAndBandLuster = SIMD4<Float>(midSiriBlue.x, midSiriBlue.y, midSiriBlue.z, oceanBandLusterGain)
            oceanDeltaBlueAndBlueGain = SIMD4<Float>(deltaSiriBlue.x, deltaSiriBlue.y, deltaSiriBlue.z, oceanBlueGain)
        } else {
            oceanCrestMulAndWeight = .zero
            oceanDeltaMulAndInvRimInset = .zero
            oceanSiriWhiteAndCrestLuster = .zero
            oceanMidBlueAndBandLuster = .zero
            oceanDeltaBlueAndBlueGain = .zero
        }

        let sharpSheenWeight: Float = increasedContrast ? 0.90 : 0.78
        let keyFillGain: Float = isDark ? 0.48 : 0.34
        let sharpHighlightGain = 0.72 * keyFillGain
        let diffHighlightGain = 0.48 * keyFillGain

        let maxCircleRadius = metrics.circleRadiusPx + shadowCutoff
        let maxCircleRadiusSq = maxCircleRadius * maxCircleRadius
        let safeBottomK = max(metrics.bottomRoundRadiusPx, 0.001)
        let halfInvBottomK = 0.5 / safeBottomK

        self.viewportAndMorph = SIMD4<Float>(invViewportX, invViewportY, morph, invOneMinusMorph)
        if isStage2 {
            self.parabolaGeom = .zero
            self.solverGeom = .zero
            self.earlyOutGeom = .zero
            self.bottomGeom = .zero
            self.waveParams = .zero
        } else {
            self.parabolaGeom = SIMD4<Float>(
                metrics.parabolaCenterXPx,
                metrics.parabolaApexYPx,
                halfWidth,
                invHalfWidth
            )
            self.solverGeom = SIMD4<Float>(kNorm, ikThird, sixthIkSq, qScale)
            self.earlyOutGeom = SIMD4<Float>(yApexMinPx, kPx, fourKPxSq, deepInteriorRNorm)
            self.bottomGeom = isStage1
                ? SIMD4<Float>(0.0, 0.0, 0.0, invDomeHeight)
                : SIMD4<Float>(metrics.bottomPlaneYPx, safeBottomK, halfInvBottomK, invDomeHeight)
            self.waveParams = SIMD4<Float>(effectiveApexPx, effectiveRipplePx, waveCenterNorm, waveMaxAbsShift)
        }
        self.circleGeom = isStage1
            ? .zero
            : SIMD4<Float>(
                metrics.circleCenterXPx,
                metrics.circleCenterYPx,
                metrics.circleRadiusPx,
                maxCircleRadiusSq
            )
        self.shadowParams1 = SIMD4<Float>(shadowCutoff, invAaWidth, shadowOffsetY, invShadowRadius)
        self.shadowParams2 = SIMD4<Float>(invContactAoLog2Scale, dropOpacity, contactOpacity, contactAoCutoffPx)
        self.shadowTintAndCutoffSq = SIMD4<Float>(shadowTint.x, shadowTint.y, shadowTint.z, shadowCutoffSq)
        self.lensParams = SIMD4<Float>(circleLensScale, paraLensMagX, paraLensMagY, baseBlurScale)
        self.opticsParams1 = SIMD4<Float>(innerHeightPx, invInnerHeightPx, innerAmountPx, outwardCutoffPx)
        self.opticsParams2 = SIMD4<Float>(aberrationPx, aberrChromaScale, invAberrHeightPx, aberrCutoffPx)
        self.clearFaceConst = SIMD4<Float>(clearConstVec.x, clearConstVec.y, clearConstVec.z, wideFillMix)
        self.clearFaceCoeff = SIMD4<Float>(darkMaxLumaComp, clearK1, clearK2, clearA1)
        self.glowParams = SIMD4<Float>(glowCenterY, invGlowRadius, glowStrength, invBaseBlurSpan)
        self.glowColor = SIMD4<Float>(0.18, 0.68, 1.0, 1.0)
        self.oceanCrestMulAndWeight = oceanCrestMulAndWeight
        self.oceanDeltaMulAndInvRimInset = oceanDeltaMulAndInvRimInset
        self.oceanSiriWhiteAndCrestLuster = oceanSiriWhiteAndCrestLuster
        self.oceanMidBlueAndBandLuster = oceanMidBlueAndBandLuster
        self.oceanDeltaBlueAndBlueGain = oceanDeltaBlueAndBlueGain
        self.rimParams1 = SIMD4<Float>(1.0 / sharpHeightPx, 1.0 / diffHeightPx, rimMaxHeightPx, sharpSheenWeight)
        self.rimParams2 = SIMD4<Float>(sharpHighlightGain, diffHighlightGain, keyFillGain, 0.0)
    }

    var pipelineMode: ParabolicGlassPipelineMode {
        let morph = viewportAndMorph.z
        if morph <= 0.001 {
            return .stage1Parabola
        }
        if morph >= 0.999 {
            return .stage2Circle
        }
        return .morphFull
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
        case .stage2Circle:
            let radiusWithShadow = circleGeom.z + cutoff
            rawMinX = circleGeom.x - radiusWithShadow
            rawMaxX = circleGeom.x + radiusWithShadow
            rawMinY = circleGeom.y - radiusWithShadow
            rawMaxY = circleGeom.y + radiusWithShadow

        case .stage1Parabola:
            let paraTopY = earlyOutGeom.x - cutoff
            if paraTopY > heightFloat {
                return ParabolicPixelRect(minX: 0, minY: 0, maxX: 0, maxY: 0)
            }
            let safeKPx = max(earlyOutGeom.y, 1e-6)
            let verticalSpan = max(0.0, heightFloat - paraTopY)
            let halfSpanX = sqrt(verticalSpan / safeKPx) + cutoff
            rawMinX = parabolaGeom.x - halfSpanX
            rawMaxX = parabolaGeom.x + halfSpanX
            rawMinY = paraTopY
            rawMaxY = heightFloat

        case .morphFull:
            let radiusWithShadow = circleGeom.z + cutoff
            rawMinX = circleGeom.x - radiusWithShadow
            rawMaxX = circleGeom.x + radiusWithShadow
            rawMinY = circleGeom.y - radiusWithShadow
            rawMaxY = circleGeom.y + radiusWithShadow

            let paraTopY = earlyOutGeom.x - cutoff
            let paraBottomY = bottomGeom.x + cutoff
            if paraBottomY >= 0.0 && paraTopY <= heightFloat && paraTopY <= paraBottomY {
                let paraMaxVisibleY = min(heightFloat, paraBottomY)
                let safeKPx = max(earlyOutGeom.y, 1e-6)
                let verticalSpan = max(0.0, paraMaxVisibleY - paraTopY)
                let halfSpanX = sqrt(verticalSpan / safeKPx) + cutoff
                rawMinX = min(rawMinX, parabolaGeom.x - halfSpanX)
                rawMaxX = max(rawMaxX, parabolaGeom.x + halfSpanX)
                rawMinY = min(rawMinY, paraTopY)
                rawMaxY = max(rawMaxY, paraBottomY)
            }
        }

        var minX = max(0, min(drawableWidth, Int(floor(rawMinX)) - 2))
        var minY = max(0, min(drawableHeight, Int(floor(rawMinY)) - 2))
        var maxX = max(0, min(drawableWidth, Int(ceil(rawMaxX)) + 2))
        var maxY = max(0, min(drawableHeight, Int(ceil(rawMaxY)) + 2))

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

        let aberrMargin = opticsParams2.x > 0.05 ? 0.75 * opticsParams2.x : 0.0
        let absCircleLensScale = abs(lensParams.x)
        let circleReachX: Float
        let circleReachY: Float
        if absCircleLensScale > 0.0 {
            let maxDeltaX = max(
                abs(Float(domeRect.minX) - circleGeom.x),
                abs(Float(domeRect.maxX) - circleGeom.x)
            )
            let maxDeltaY = max(
                abs(Float(domeRect.minY) - circleGeom.y),
                abs(Float(domeRect.maxY) - circleGeom.y)
            )
            circleReachX = absCircleLensScale * maxDeltaX
            circleReachY = absCircleLensScale * maxDeltaY
        } else {
            circleReachX = 0.0
            circleReachY = 0.0
        }

        let sampleReachXPx = opticsParams1.z + aberrMargin + abs(lensParams.y) + circleReachX
        let sampleReachYPx = opticsParams1.z + aberrMargin + abs(lensParams.z) + circleReachY

        let scaleX = Float(blurWidth) / Float(drawableWidth)
        let scaleY = Float(blurHeight) / Float(drawableHeight)

        let passBMinX = max(0, min(blurWidth, Int(floor((Float(domeRect.minX) - sampleReachXPx) * scaleX)) - 1))
        let passBMinY = max(0, min(blurHeight, Int(floor((Float(domeRect.minY) - sampleReachYPx) * scaleY)) - 1))
        let passBMaxX = max(0, min(blurWidth, Int(ceil((Float(domeRect.maxX) + sampleReachXPx) * scaleX)) + 1))
        let passBMaxY = max(0, min(blurHeight, Int(ceil((Float(domeRect.maxY) + sampleReachYPx) * scaleY)) + 1))
        let passB = ParabolicPixelRect(
            minX: passBMinX,
            minY: passBMinY,
            maxX: passBMaxX,
            maxY: passBMaxY
        )

        if passB.isEmpty {
            return (emptyRect, emptyRect)
        }

        let passAPadding = 4
        let passA = ParabolicPixelRect(
            minX: max(0, passB.minX - passAPadding),
            minY: max(0, passB.minY - passAPadding),
            maxX: min(blurWidth, passB.maxX + passAPadding),
            maxY: min(blurHeight, passB.maxY + passAPadding)
        )
        return (passA, passB)
    }
}

private let parabolicMorphStartProgress: Float = 0.04
private let parabolicMorphEndProgress: Float = 0.84
private let parabolicOceanFadeStartProgress: Float = 0.04
private let parabolicOceanFadeEndProgress: Float = 0.64
private let parabolicBevelMinPt: Float = 8.0
private let parabolicBevelMaxPt: Float = 50.0
private let parabolicRefractionMinPt: Float = 12.0
private let parabolicRefractionMaxPt: Float = 82.0
private let parabolicBaseAberrMinPt: Float = 4.0
private let parabolicBaseAberrMaxPt: Float = 7.0
private let parabolicPullAberrMinPt: Float = 16.0
private let parabolicPullAberrMaxPt: Float = 23.0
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

private func parabolicOrbBaseY(_ heightPt: Float, _ progress: Float) -> Float {
    heightPt * (1.03 - 0.72 * progress)
}

private func parabolicOrbRadius(_ spanPt: Float, _ progress: Float) -> Float {
    let ratio = min(max((progress - 0.20) / (0.98 - 0.20), 0.0), 1.0)
    let smooth = ratio * ratio * (3.0 - 2.0 * ratio)
    return spanPt * (0.58 - 0.455 * smooth)
}

private func parabolicOrbTopY(_ heightPt: Float, _ spanPt: Float, _ progress: Float) -> Float {
    parabolicOrbBaseY(heightPt, progress) - max(22.0, parabolicOrbRadius(spanPt, progress))
}

func evaluateParabolicWaveShiftPx(
    uNorm: Float,
    apexBouncePx: Float,
    ripplePx: Float,
    waveCenterNorm: Float,
    waveAttenuation: Float
) -> Float {
    if waveAttenuation <= 0.001 || (abs(apexBouncePx) + abs(ripplePx)) <= 0.01 {
        return 0.0
    }
    let uClamped = min(max(uNorm, -1.25), 1.25)
    let capillary: Float
    if abs(ripplePx) > 0.001 {
        let distU = uClamped - waveCenterNorm
        let envelope = exp(-parabolicCapillaryWaveEnvelope * distU * distU)
        capillary = ripplePx * cos(parabolicCapillaryWaveFrequency * distU) * envelope
    } else {
        capillary = 0.0
    }
    let crest = apexBouncePx * max(0.0, 1.0 - parabolicApexArchAttenuation * uClamped * uClamped)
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
    let oceanWeight = 1.0 - parabolicSmootherStep(parabolicOceanFadeStartProgress, parabolicOceanFadeEndProgress, progress)

    let safeScale = max(scalePx, 1.0)
    let widthPx = max(viewportWidthPt * safeScale, 1.0)
    let heightPx = max(viewportHeightPt * safeScale, 1.0)
    let offsetXPx = input.offsetX * safeScale
    let offsetYPx = input.offsetY * safeScale

    let stage1ApexPt = parabolicOrbTopY(viewportHeightPt, spanPt, 0.0)
    let currentBaseYPt = parabolicOrbBaseY(viewportHeightPt, progress)
    let currentRadiusPt = max(parabolicOrbRadius(spanPt, progress), 22.0)
    let currentApexPt = currentBaseYPt - currentRadiusPt
    let parabolaApexYPx = currentApexPt * safeScale + offsetYPx

    let baseDomeHeightPt = max(viewportHeightPt - stage1ApexPt, parabolicMinDomeHeightPt)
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
    let circleCenterYPx = currentBaseYPt * safeScale + offsetYPx
    let circleRadiusPx = currentRadiusPt * safeScale

    let closedBottomYPx = circleCenterYPx + circleRadiusPx
    let openBottomYPx = max(heightPx + parabolicBottomExtendPt * safeScale, closedBottomYPx)
    let bottomPlaneYPx = openBottomYPx + (closedBottomYPx - openBottomYPx) * morph
    let bottomRoundRadiusPx = (24.0 + 36.0 * morph) * safeScale

    let stage1SizePx = min(parabolaHalfWidthPx * 2.0, parabolaDomeHeightPx)
    let stage2SizePx = min(circleRadiusPx * 2.0, stage1SizePx)
    let effectiveSizePx = stage1SizePx + (stage2SizePx - stage1SizePx) * morph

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
    let stage1RestWeight = 1.0 - parabolicSmootherStep(0.60, 0.88, progress)
    let stage1BaseAberrPx = min(
        max(effectiveSizePx * 0.030, parabolicBaseAberrMinPt * safeScale),
        parabolicBaseAberrMaxPt * safeScale
    ) * stage1RestWeight
    let pullMaxAberrPx = min(
        max(effectiveSizePx * 0.105, parabolicPullAberrMinPt * safeScale),
        parabolicPullAberrMaxPt * safeScale
    ) * aberrationBoost
    let aberrationPx = max(stage1BaseAberrPx, pullMaxAberrPx)

    let glowOpacity = min(max(isHighContrast ? input.charge * 0.35 : input.charge, 0.0), 1.0)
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
        oceanWeight: oceanWeight,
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

struct ParabolicLiquidGlassFallbackLayer: View, Equatable {
    private static let oceanGradientOpaque = Gradient(stops: [
        .init(color: Color(red: 0.94, green: 0.98, blue: 1.0).opacity(0.62), location: 0.00),
        .init(color: Color(red: 0.78, green: 0.90, blue: 1.0).opacity(0.72), location: 0.24),
        .init(color: Color(red: 0.07, green: 0.39, blue: 0.90).opacity(0.90), location: 0.56),
        .init(color: Color(red: 0.02, green: 0.16, blue: 0.56).opacity(0.96), location: 1.00)
    ])
    private static let oceanGradientHighContrast = Gradient(stops: [
        .init(color: Color(red: 0.94, green: 0.98, blue: 1.0).opacity(0.56), location: 0.00),
        .init(color: Color(red: 0.78, green: 0.90, blue: 1.0).opacity(0.54), location: 0.24),
        .init(color: Color(red: 0.07, green: 0.39, blue: 0.90).opacity(0.82), location: 0.56),
        .init(color: Color(red: 0.02, green: 0.16, blue: 0.56).opacity(0.96), location: 1.00)
    ])
    private static let oceanGradientStandard = Gradient(stops: [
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
    private static let orbShadowGradientDark = Gradient(stops: [
        .init(color: AppTheme.accent.opacity(0.24), location: 0.42),
        .init(color: AppTheme.accent.opacity(0.09), location: 0.70),
        .init(color: .clear, location: 1.0)
    ])
    private static let orbShadowGradientLight = Gradient(stops: [
        .init(color: AppTheme.accent.opacity(0.12), location: 0.42),
        .init(color: AppTheme.accent.opacity(0.045), location: 0.70),
        .init(color: .clear, location: 1.0)
    ])
    private static let orbOpaqueShading = GraphicsContext.Shading.color(AppTheme.cardBackground)
    private static let orbFillGradientDark = Gradient(colors: [
        Color(red: 0.10, green: 0.13, blue: 0.20).opacity(0.66),
        Color(red: 0.06, green: 0.08, blue: 0.14).opacity(0.54)
    ])
    private static let orbFillGradientLight = Gradient(colors: [
        Color.white.opacity(0.78),
        Color(red: 0.92, green: 0.95, blue: 1.0).opacity(0.56)
    ])
    private static let orbGlowGradient = Gradient(stops: [
        .init(color: Color(red: 0.18, green: 0.68, blue: 1.0).opacity(0.28), location: 0.0),
        .init(color: Color(red: 0.18, green: 0.68, blue: 1.0).opacity(0.42), location: 0.72),
        .init(color: .clear, location: 1.0)
    ])
    private static let orbRimGradientDark = Gradient(stops: [
        .init(color: Color.white.opacity(0.78), location: 0.00),
        .init(color: Color.white.opacity(0.06), location: 0.46),
        .init(color: Color.white.opacity(0.06), location: 0.54),
        .init(color: Color.white.opacity(0.76), location: 1.00)
    ])
    private static let orbRimGradientLight = Gradient(stops: [
        .init(color: Color.white.opacity(0.92), location: 0.00),
        .init(color: Color.white.opacity(0.06), location: 0.46),
        .init(color: Color.white.opacity(0.06), location: 0.54),
        .init(color: Color.white.opacity(0.90), location: 1.00)
    ])
    private static let rimGlowStrokeStyle = StrokeStyle(lineWidth: 10.0, lineCap: .round)
    private static let rimHighlightStrokeStyleHighContrast = StrokeStyle(lineWidth: 3.2, lineCap: .round)
    private static let rimHighlightStrokeStyleStandard = StrokeStyle(lineWidth: 2.6, lineCap: .round)
    private static let orbRimStrokeStyleHighContrast = StrokeStyle(lineWidth: 2.0)
    private static let orbRimStrokeStyleStandard = StrokeStyle(lineWidth: 1.5)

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
                    uNorm: 0.0,
                    apexBouncePx: metrics.apexBouncePx,
                    ripplePx: metrics.ripplePx,
                    waveCenterNorm: metrics.waveCenterNorm,
                    waveAttenuation: metrics.waveAttenuation
                )
                let apexTopY = CGFloat(metrics.parabolaApexYPx + centerApexShift)
                let bottomY = CGFloat(metrics.parabolaApexYPx + metrics.parabolaDomeHeightPx)
                let centerX = CGFloat(metrics.parabolaCenterXPx)
                let halfWidth = max(metrics.parabolaHalfWidthPx, 1.0)
                let uLeft = min(-1.0, (-2.0 - metrics.parabolaCenterXPx) / halfWidth)
                let uRight = max(1.0, (widthPt + 2.0 - metrics.parabolaCenterXPx) / halfWidth)
                let maxAbsU = max(abs(uLeft), abs(uRight))
                let hasRipple = abs(metrics.ripplePx) > 0.15 && metrics.waveAttenuation > 0.001
                let hasActiveCrest = abs(metrics.apexBouncePx) > 0.01 && metrics.waveAttenuation > 0.001

                var rimPath = Path()
                var fillPath: Path
                if hasRipple || (maxAbsU > 1.25 && hasActiveCrest) {
                    let parabolaCenterX = metrics.parabolaCenterXPx
                    let parabolaApexY = metrics.parabolaApexYPx
                    let domeHeight = metrics.parabolaDomeHeightPx
                    let waveCenterNorm = metrics.waveCenterNorm
                    let effectiveApexPx = metrics.apexBouncePx * metrics.waveAttenuation
                    let effectiveRipplePx = hasRipple ? metrics.ripplePx * metrics.waveAttenuation : 0.0
                    let leftX = CGFloat(parabolaCenterX + uLeft * halfWidth)
                    let rightX = CGFloat(parabolaCenterX + uRight * halfWidth)
                    let leftShift = evaluateParabolicWaveShiftPx(
                        uNorm: uLeft,
                        apexBouncePx: metrics.apexBouncePx,
                        ripplePx: hasRipple ? metrics.ripplePx : 0.0,
                        waveCenterNorm: waveCenterNorm,
                        waveAttenuation: metrics.waveAttenuation
                    )
                    let rightShift = evaluateParabolicWaveShiftPx(
                        uNorm: uRight,
                        apexBouncePx: metrics.apexBouncePx,
                        ripplePx: hasRipple ? metrics.ripplePx : 0.0,
                        waveCenterNorm: waveCenterNorm,
                        waveAttenuation: metrics.waveAttenuation
                    )
                    let leftStartY = CGFloat(parabolaApexY + domeHeight * uLeft * uLeft + leftShift)
                    let rightEndY = CGFloat(parabolaApexY + domeHeight * uRight * uRight + rightShift)
                    let extendedBottomY = max(size.height + 24.0, max(leftStartY, rightEndY) + 24.0)
                    let uSpan = uRight - uLeft
                    let invSegments = 1.0 / Float(parabolicFallbackWaveSegments)

                    rimPath.move(to: CGPoint(x: leftX, y: leftStartY))
                    for step in 1..<parabolicFallbackWaveSegments {
                        let uNorm = uLeft + uSpan * (Float(step) * invSegments)
                        let uClamped = min(max(uNorm, -1.25), 1.25)
                        var shift = effectiveApexPx * max(0.0, 1.0 - parabolicApexArchAttenuation * uClamped * uClamped)
                        if hasRipple {
                            let distU = uClamped - waveCenterNorm
                            let envelope = exp(-parabolicCapillaryWaveEnvelope * distU * distU)
                            shift += effectiveRipplePx * cos(parabolicCapillaryWaveFrequency * distU) * envelope
                        }
                        let pointX = CGFloat(parabolaCenterX + uNorm * halfWidth)
                        let pointY = CGFloat(parabolaApexY + domeHeight * uNorm * uNorm + shift)
                        rimPath.addLine(to: CGPoint(x: pointX, y: pointY))
                    }
                    rimPath.addLine(to: CGPoint(x: rightX, y: rightEndY))

                    fillPath = rimPath
                    fillPath.addLine(to: CGPoint(x: rightX, y: extendedBottomY))
                    fillPath.addLine(to: CGPoint(x: leftX, y: extendedBottomY))
                    fillPath.closeSubpath()
                } else {
                    let leftX = CGFloat(metrics.parabolaCenterXPx - maxAbsU * halfWidth)
                    let rightX = CGFloat(metrics.parabolaCenterXPx + maxAbsU * halfWidth)
                    let archAtten = max(0.0, 1.0 - parabolicApexArchAttenuation * maxAbsU * maxAbsU)
                    let edgeY = CGFloat(
                        metrics.parabolaApexYPx
                            + metrics.parabolaDomeHeightPx * maxAbsU * maxAbsU
                            + metrics.apexBouncePx * archAtten * metrics.waveAttenuation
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

                let oceanGradient = opaqueSurface
                    ? Self.oceanGradientOpaque
                    : (increasedContrast ? Self.oceanGradientHighContrast : Self.oceanGradientStandard)
                let gradientEndY = max(bottomY, apexTopY + 1.0)
                var domeContext = context
                domeContext.opacity = domeAlpha
                domeContext.fill(
                    fillPath,
                    with: .linearGradient(
                        oceanGradient,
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

            let orbAlpha = Double(parabolicSmootherStep(0.16, 0.66, metrics.morph))
            if orbAlpha > 0.005 {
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
                var orbContext = context
                orbContext.opacity = orbAlpha
                orbContext.fill(
                    Path(ellipseIn: shadowRect),
                    with: .radialGradient(
                        isDark ? Self.orbShadowGradientDark : Self.orbShadowGradientLight,
                        center: shadowCenter,
                        startRadius: 0,
                        endRadius: shadowRadius
                    )
                )

                let orbRect = CGRect(
                    x: center.x - radius,
                    y: center.y - radius,
                    width: radius * 2.0,
                    height: radius * 2.0
                )
                let orbPath = Path(ellipseIn: orbRect)
                if opaqueSurface {
                    orbContext.fill(orbPath, with: Self.orbOpaqueShading)
                } else {
                    orbContext.fill(
                        orbPath,
                        with: .linearGradient(
                            isDark ? Self.orbFillGradientDark : Self.orbFillGradientLight,
                            startPoint: CGPoint(x: orbRect.minX, y: orbRect.minY),
                            endPoint: CGPoint(x: orbRect.maxX, y: orbRect.maxY)
                        )
                    )
                }

                if metrics.glowOpacity > 0.001 {
                    let glowCenter = CGPoint(
                        x: center.x,
                        y: center.y + CGFloat((-0.14 + 0.14 * metrics.glowLift) * (Float(radius) * 2.0))
                    )
                    var glowContext = orbContext
                    glowContext.opacity = orbAlpha * Double(metrics.glowOpacity)
                    glowContext.fill(
                        orbPath,
                        with: .radialGradient(
                            Self.orbGlowGradient,
                            center: glowCenter,
                            startRadius: 0,
                            endRadius: radius * 1.02
                        )
                    )
                }

                orbContext.stroke(
                    orbPath,
                    with: .linearGradient(
                        isDark ? Self.orbRimGradientDark : Self.orbRimGradientLight,
                        startPoint: CGPoint(x: center.x, y: orbRect.minY),
                        endPoint: CGPoint(x: center.x, y: orbRect.maxY)
                    ),
                    style: increasedContrast
                        ? Self.orbRimStrokeStyleHighContrast
                        : Self.orbRimStrokeStyleStandard
                )
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
