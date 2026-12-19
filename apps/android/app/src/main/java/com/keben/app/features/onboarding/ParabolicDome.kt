package com.keben.app.features.onboarding

import android.graphics.LinearGradient as AndroidLinearGradient
import android.graphics.Matrix as AndroidMatrix
import android.graphics.RenderEffect as AndroidRenderEffect
import android.graphics.RuntimeShader
import android.graphics.Shader as AndroidShader
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.RenderEffect
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.keben.app.core.design.BinaryHorizonSlowFrameTracker
import kotlin.coroutines.coroutineContext
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sqrt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.isActive

private const val parabolicMorphStartProgress = 0.04f
private const val parabolicMorphEndProgress = 0.84f
private const val parabolicTintFadeStartProgress = 0.04f
private const val parabolicTintFadeEndProgress = 0.64f
private const val parabolicBevelMinDp = 8f
private const val parabolicBevelMaxDp = 50f
private const val parabolicRefractionMinDp = 12f
private const val parabolicRefractionMaxDp = 82f
private const val parabolicBaseAberrationMinDp = 4f
private const val parabolicBaseAberrationMaxDp = 7f
private const val parabolicPullAberrationMinDp = 16f
private const val parabolicPullAberrationMaxDp = 23f
private const val parabolicMinDomeHeightDp = 96f
private const val parabolicHalfWidthHeightFactor = 2.35f
private const val parabolicHalfWidthViewportRatio = 0.495f
private const val parabolicHalfWidthMinViewportRatio = 0.44f
private const val parabolicBottomExtendDp = 140f
private const val parabolicCapillaryWaveFrequency = 6.5973446f
private const val parabolicCapillaryWaveEnvelope = 1.45f
private const val parabolicApexArchAttenuation = 0.22f
private const val parabolicFallbackWaveSegments = 36
private const val parabolicCanonicalUnitRadius = 100f
private const val parabolicContactAoExp2Constant = -0.65577049f
private const val parabolicUniformSlotCount = 25

private const val uniformSlotViewportMetrics = 0
private const val uniformSlotDensityMetrics = 1
private const val uniformSlotDomeBounds = 2
private const val uniformSlotParabolaOrigin = 3
private const val uniformSlotParabolaSolver = 4
private const val uniformSlotParabolaGate = 5
private const val uniformSlotWaveParams = 6
private const val uniformSlotCircleParams = 7
private const val uniformSlotMorphParams = 8
private const val uniformSlotShadowParams = 9
private const val uniformSlotLensParams = 10
private const val uniformSlotOpticsParams = 11
private const val uniformSlotAberrationParams = 12
private const val uniformSlotRimParams = 13
private const val uniformSlotGlowParams = 14
private const val uniformSlotThemeShadowAndContact = 15
private const val uniformSlotThemeWhiteAndKeyFill = 16
private const val uniformSlotThemeMidBlueAndHighlight = 17
private const val uniformSlotThemeDeltaBlue = 18
private const val uniformSlotGlowTint = 19
private const val uniformSlotBlendStyle = 20
private const val uniformSlotSurfaceToneCoefficients = 21
private const val uniformSlotSurfaceToneBias = 22
private const val uniformSlotTintTopStyle = 23
private const val uniformSlotTintDeltaStyle = 24

private val parabolicDomeAgslSource = """
    uniform shader backdrop;
    uniform float4 viewportMetrics;
    uniform float4 densityMetrics;
    uniform float4 domeBounds;
    uniform float4 parabolaOrigin;
    uniform float4 parabolaSolver;
    uniform float4 parabolaGate;
    uniform float4 waveParams;
    uniform float4 circleParams;
    uniform float4 morphParams;
    uniform float4 shadowParams;
    uniform float4 lensParams;
    uniform float4 opticsParams;
    uniform float4 aberrationParams;
    uniform float4 rimParams;
    uniform float4 glowParams;
    uniform half4 themeShadowAndContact;
    uniform half4 themeWhiteAndKeyFill;
    uniform half4 themeMidBlueAndHighlight;
    uniform half4 themeDeltaBlue;
    uniform half4 glowTint;
    uniform half4 blendStyle;
    uniform half4 surfaceToneCoefficients;
    uniform half4 surfaceToneBias;
    uniform half4 tintTopStyle;
    uniform half4 tintDeltaStyle;

    half saturateHalf(half value) {
        return clamp(value, half(0.0), half(1.0));
    }

    half smoothCubicHalf(half value) {
        return value * value * (half(3.0) - half(2.0) * value);
    }

    half domeShadowFalloff(float normalizedDistance) {
        half clampedDist = half(clamp(normalizedDistance, -2.0, 2.0));
        half distSq = clampedDist * clampedDist;
        half poly = ((half(0.002954483) * distSq - half(0.034454346)) * distSq + half(0.16821289)) * distSq - half(0.56054688);
        return saturateHalf(poly * clampedDist + half(0.5));
    }

    float solveParabolaRoot(float normalizedY, float qTerm) {
        float pTerm = normalizedY * parabolaSolver.y - parabolaSolver.z;
        float discriminant = qTerm * qTerm - pTerm * pTerm * pTerm;
        if (discriminant > 0.0) {
            float cubeArg = qTerm + sqrt(discriminant);
            float cubeRoot = cubeArg > 1e-24 ? exp2(log2(cubeArg) * 0.33333334) : 0.0;
            return cubeRoot > 0.0 ? max(cubeRoot + pTerm / cubeRoot, 0.0) : 0.0;
        }
        float sqrtP = sqrt(max(pTerm, 0.0));
        float denom = pTerm * sqrtP;
        float chebArg = denom > 1e-12 ? min(qTerm / denom, 1.0) : 1.0;
        float chebPoly = ((((0.0038946 * chebArg - 0.0179329) * chebArg + 0.0437993) * chebArg - 0.0950500) * chebArg + 0.3332377) * chebArg + 1.7320521;
        return chebPoly * sqrtP;
    }

    float signedDistanceNormalizedParabolaFromRoot(float xAbs, float normalizedY, float parabolaRoot) {
        float normalizedCurvature = parabolaSolver.x;
        float2 curveDelta = float2(xAbs - parabolaRoot, normalizedY - normalizedCurvature * parabolaRoot * parabolaRoot);
        float dist = length(curveDelta);
        return normalizedY > normalizedCurvature * xAbs * xAbs ? -dist : dist;
    }

    float2 clampSampleCoord(float2 coord) {
        return clamp(coord, float2(0.5), viewportMetrics.xy);
    }

    half3 sampleBackdropBlur(half3 centerRgb, float2 baseCoord, bool useReduced) {
        float2 clampedBase = clampSampleCoord(baseCoord);
        float inner = lensParams.w;
        float outer = opticsParams.w;
        float4 xOff = clamp(
            baseCoord.xxxx + float4(-inner, inner, -outer, outer),
            float4(0.5),
            viewportMetrics.xxxx
        );
        float4 yOff = clamp(
            baseCoord.yyyy + float4(-inner, inner, -outer, outer),
            float4(0.5),
            viewportMetrics.yyyy
        );
        half3 axial = backdrop.eval(float2(clampedBase.x, yOff.x)).rgb
            + backdrop.eval(float2(xOff.x, clampedBase.y)).rgb
            + backdrop.eval(float2(clampedBase.x, yOff.y)).rgb
            + backdrop.eval(float2(xOff.y, clampedBase.y)).rgb;
        half3 diagonal = backdrop.eval(float2(xOff.x, yOff.y)).rgb
            + backdrop.eval(float2(xOff.x, yOff.x)).rgb
            + backdrop.eval(float2(xOff.y, yOff.x)).rgb
            + backdrop.eval(float2(xOff.y, yOff.y)).rgb;
        if (useReduced) {
            return centerRgb * half(0.136190) + axial * half(0.116424) + diagonal * half(0.099528);
        }
        half3 farTaps = backdrop.eval(float2(clampedBase.x, yOff.z)).rgb
            + backdrop.eval(float2(xOff.z, clampedBase.y)).rgb
            + backdrop.eval(float2(clampedBase.x, yOff.w)).rgb
            + backdrop.eval(float2(xOff.w, clampedBase.y)).rgb;
        return centerRgb * half(0.105497) + axial * half(0.090186) + diagonal * half(0.077098) + farTaps * half(0.056341);
    }

    half3 sampleChromaticAberration(float2 centerPx, float2 stepPx) {
        float2 stepQuarter = stepPx * 0.25;
        float2 stepHalf = stepPx * 0.5;
        float2 stepThreeQuarters = stepPx * 0.75;

        half posFullR = backdrop.eval(clampSampleCoord(centerPx + stepPx)).r;
        half2 posThreeQuarters = backdrop.eval(clampSampleCoord(centerPx + stepThreeQuarters)).rg;
        half2 posHalf = backdrop.eval(clampSampleCoord(centerPx + stepHalf)).rg;
        half2 posQuarter = backdrop.eval(clampSampleCoord(centerPx + stepQuarter)).rg;
        half centerG = backdrop.eval(clampSampleCoord(centerPx)).g;
        half2 negQuarter = backdrop.eval(clampSampleCoord(centerPx - stepQuarter)).gb;
        half2 negHalf = backdrop.eval(clampSampleCoord(centerPx - stepHalf)).gb;
        half2 negThreeQuarters = backdrop.eval(clampSampleCoord(centerPx - stepThreeQuarters)).gb;
        half negFullB = backdrop.eval(clampSampleCoord(centerPx - stepPx)).b;

        half redChannel = posFullR * half(0.4)
            + posThreeQuarters.x * half(0.3)
            + posHalf.x * half(0.2)
            + posQuarter.x * half(0.1);
        half greenChannel = centerG * half(0.25)
            + (posQuarter.y + negQuarter.x) * half(0.1875)
            + (posHalf.y + negHalf.x) * half(0.125)
            + (posThreeQuarters.y + negThreeQuarters.x) * half(0.0625);
        half blueChannel = negQuarter.y * half(0.1)
            + negHalf.y * half(0.2)
            + negThreeQuarters.y * half(0.3)
            + negFullB * half(0.4);
        return half3(redChannel, greenChannel, blueChannel);
    }

    half3 applyClearSurfaceTone(half3 rgb) {
        half luma = dot(rgb, half3(0.2126, 0.7152, 0.0722));
        if (surfaceToneCoefficients.w > half(0.5)) {
            half compress = half(1.0) - luma * surfaceToneCoefficients.x;
            half chromaScale = surfaceToneCoefficients.z * compress * (half(1.30) - half(0.30) * compress);
            return clamp(
                surfaceToneBias.rgb + half3(surfaceToneCoefficients.y * compress * luma) + (rgb - half3(luma)) * chromaScale,
                half3(0.0),
                half3(1.0)
            );
        }
        return clamp(
            rgb * surfaceToneCoefficients.x + half3(luma * surfaceToneCoefficients.y + surfaceToneCoefficients.z),
            half3(0.0),
            half3(1.0)
        );
    }

    half4 main(float2 fragCoord) {
        if (fragCoord.y < domeBounds.y || fragCoord.y > domeBounds.w ||
            fragCoord.x < domeBounds.x || fragCoord.x > domeBounds.z) {
            return backdrop.eval(fragCoord);
        }

        float morph = morphParams.x;
        float shadowCutoff = shadowParams.x;
        float signedDistance = 0.0;
        float2 circleDelta = float2(0.0);
        float circleDist = 0.0;
        float signedDistanceCircle = 0.0;
        float signedDistanceBottom = 0.0;
        float smaxWeight = 1.0;
        float normalizedX = 0.0;
        float parabolaNormalizedY = 0.0;
        float xAbs = 0.0;
        float qTerm = 0.0;
        float parabolaRoot = 0.0;
        float waveShiftPx = 0.0;
        float clampedNormalizedX = 0.0;
        float waveDistanceNormalized = 0.0;
        float waveEnvelope = 0.0;
        float waveCosPhase = 0.0;
        float wavePhase = 0.0;
        bool hasRipple = false;
        bool waveActive = waveParams.w > 0.5;

        if (morph >= 0.999) {
            circleDelta = fragCoord - circleParams.xy;
            float distSq = dot(circleDelta, circleDelta);
            if (distSq > circleParams.w) {
                return backdrop.eval(fragCoord);
            }
            circleDist = sqrt(distSq);
            signedDistance = circleDist - circleParams.z;
        } else {
            float deltaX = fragCoord.x - parabolaOrigin.x;
            float apexLowerBound = parabolaGate.x - fragCoord.y;

            if (morph <= 0.001) {
                if (apexLowerBound > shadowCutoff) {
                    return backdrop.eval(fragCoord);
                }
                float deltaXSq = deltaX * deltaX;
                float tangentVal = parabolaGate.y * deltaXSq + apexLowerBound;
                if (tangentVal > 0.0 && tangentVal * tangentVal > shadowParams.y * (1.0 + parabolaGate.z * deltaXSq)) {
                    return backdrop.eval(fragCoord);
                }
            } else {
                circleDelta = fragCoord - circleParams.xy;
                circleDist = length(circleDelta);
                signedDistanceCircle = circleDist - circleParams.z;
                float parabolaThreshold = (shadowCutoff - morph * signedDistanceCircle) * morphParams.y;
                signedDistanceBottom = fragCoord.y - morphParams.z;
                if (max(apexLowerBound, signedDistanceBottom) > parabolaThreshold) {
                    return backdrop.eval(fragCoord);
                }
                float deltaXSq = deltaX * deltaX;
                float tangentVal = parabolaGate.y * deltaXSq + apexLowerBound;
                if (tangentVal > 0.0) {
                    if (parabolaThreshold <= 0.0 ||
                        tangentVal * tangentVal > parabolaThreshold * parabolaThreshold * (1.0 + parabolaGate.z * deltaXSq)) {
                        return backdrop.eval(fragCoord);
                    }
                }
            }

            normalizedX = deltaX * parabolaOrigin.w;
            if (waveActive) {
                clampedNormalizedX = clamp(normalizedX, -1.25, 1.25);
                float crest = waveParams.x * (1.0 - 0.22 * clampedNormalizedX * clampedNormalizedX);
                if (abs(waveParams.y) > 0.001) {
                    hasRipple = true;
                    waveDistanceNormalized = clampedNormalizedX - waveParams.z;
                    waveEnvelope = exp(-1.45 * waveDistanceNormalized * waveDistanceNormalized);
                    wavePhase = 6.5973446 * waveDistanceNormalized;
                    waveCosPhase = cos(wavePhase);
                    waveShiftPx = crest + waveParams.y * waveCosPhase * waveEnvelope;
                } else {
                    waveShiftPx = crest;
                }
            }

            parabolaNormalizedY = (fragCoord.y - parabolaOrigin.y - waveShiftPx) * parabolaOrigin.w;
            xAbs = abs(normalizedX);
            qTerm = xAbs * parabolaSolver.w;
            parabolaRoot = solveParabolaRoot(parabolaNormalizedY, qTerm);
            float signedDistanceParabola = signedDistanceNormalizedParabolaFromRoot(xAbs, parabolaNormalizedY, parabolaRoot) * parabolaOrigin.z;

            if (morph <= 0.001) {
                signedDistance = signedDistanceParabola;
            } else {
                float inverseBottomRoundRadius = 1.0 / morphParams.w;
                smaxWeight = clamp(0.5 - 0.5 * (signedDistanceBottom - signedDistanceParabola) * inverseBottomRoundRadius, 0.0, 1.0);
                float closedParabola = mix(signedDistanceBottom, signedDistanceParabola, smaxWeight) + morphParams.w * smaxWeight * (1.0 - smaxWeight);
                signedDistance = mix(closedParabola, signedDistanceCircle, morph);
            }
        }

        half4 rawBackdrop = backdrop.eval(fragCoord);
        if (signedDistance > shadowCutoff) {
            return rawBackdrop;
        }

        float coverage = clamp(0.5 - signedDistance * viewportMetrics.z, 0.0, 1.0);

        half3 backdropRgb = rawBackdrop.rgb;
        if (coverage < 1.0) {
            float shiftedSignedDistance;
            if (morph >= 0.999) {
                shiftedSignedDistance = length(float2(circleDelta.x, circleDelta.y - shadowParams.w)) - circleParams.z;
            } else {
                float shiftedParabolaNormalizedY = parabolaNormalizedY - shadowParams.w * parabolaOrigin.w;
                float shiftedRoot = solveParabolaRoot(shiftedParabolaNormalizedY, qTerm);
                float shiftedParabola = signedDistanceNormalizedParabolaFromRoot(xAbs, shiftedParabolaNormalizedY, shiftedRoot) * parabolaOrigin.z;
                if (morph <= 0.001) {
                    shiftedSignedDistance = shiftedParabola;
                } else {
                    float shiftedBottom = signedDistanceBottom - shadowParams.w;
                    float inverseBottomRoundRadius = 1.0 / morphParams.w;
                    float shiftedWeight = clamp(0.5 - 0.5 * (shiftedBottom - shiftedParabola) * inverseBottomRoundRadius, 0.0, 1.0);
                    float shiftedClosed = mix(shiftedBottom, shiftedParabola, shiftedWeight)
                        + morphParams.w * shiftedWeight * (1.0 - shiftedWeight);
                    float shiftedCircle = length(float2(circleDelta.x, circleDelta.y - shadowParams.w)) - circleParams.z;
                    shiftedSignedDistance = mix(shiftedClosed, shiftedCircle, morph);
                }
            }
            half dropProfile = domeShadowFalloff(shiftedSignedDistance * shadowParams.z);
            half contactAo = signedDistance < densityMetrics.y
                ? half(exp2(max(signedDistance, 0.0) * densityMetrics.z))
                : half(0.0);
            half totalShadow = clamp(
                dropProfile * blendStyle.x + contactAo * themeShadowAndContact.w,
                half(0.0),
                half(0.45)
            );
            backdropRgb = mix(backdropRgb, themeShadowAndContact.rgb * rawBackdrop.a, totalShadow);
        }

        if (coverage <= 0.001) {
            return half4(clamp(backdropRgb, half3(0.0), half3(rawBackdrop.a)), rawBackdrop.a);
        }

        float inward = max(-signedDistance, 0.0);
        float2 outward2D = float2(0.0, -1.0);
        if (inward < aberrationParams.w) {
            if (morph >= 0.999) {
                outward2D = circleDist > 1e-6 ? (circleDelta / circleDist) : float2(0.0, -1.0);
            } else {
                float slope = 2.0 * parabolaSolver.x * sign(normalizedX) * parabolaRoot;
                float2 gradNorm = float2(slope, -1.0) * inversesqrt(1.0 + slope * slope);
                float waveSlope = 0.0;
                if (waveActive && abs(normalizedX) < 1.25) {
                    float waveDerivativeX = -0.44 * waveParams.x * clampedNormalizedX;
                    if (hasRipple) {
                        waveDerivativeX -= waveParams.y * waveEnvelope * (6.5973446 * sin(wavePhase) + 2.9 * waveDistanceNormalized * waveCosPhase);
                    }
                    waveSlope = waveDerivativeX * parabolaOrigin.w;
                }
                float2 parabolaGradient = float2(gradNorm.x - gradNorm.y * waveSlope, gradNorm.y);
                float2 grad;
                if (morph <= 0.001) {
                    grad = parabolaGradient;
                } else {
                    float2 gradClosed = mix(float2(0.0, 1.0), parabolaGradient, smaxWeight);
                    float2 gradCircle = circleDist > 1e-6 ? (circleDelta / circleDist) : float2(0.0, -1.0);
                    grad = mix(gradClosed, gradCircle, morph);
                }
                float gradLenSq = dot(grad, grad);
                outward2D = gradLenSq > 1e-8 ? grad * inversesqrt(gradLenSq) : float2(0.0, -1.0);
            }
        }

        float verticalT = 0.0;
        float2 innerCoord = fragCoord;
        if (morph >= 0.999) {
            innerCoord += circleDelta * lensParams.x;
        } else {
            float localApexY = parabolaOrigin.y + waveShiftPx;
            verticalT = clamp((fragCoord.y - localApexY) * parabolaGate.w, 0.0, 1.0);
            innerCoord += float2(
                clamp(normalizedX, -1.0, 1.0) * lensParams.y,
                (1.0 - verticalT) * lensParams.z
            );
            if (morph > 0.001) {
                innerCoord += circleDelta * lensParams.x;
            }
        }

        if (inward < opticsParams.x) {
            float dispRatio = inward * opticsParams.y;
            float innerDisp = opticsParams.z - opticsParams.z * sqrt(max(0.0, (2.0 - dispRatio) * dispRatio));
            innerCoord -= outward2D * innerDisp;
        }

        float aberrationProfile = 0.0;
        if (aberrationParams.x > 0.05 && inward < aberrationParams.z) {
            float aberrationRatio = inward * aberrationParams.y;
            aberrationProfile = 1.0 - sqrt(max(0.0, (2.0 - aberrationRatio) * aberrationRatio));
        }

        half3 innerRgb;
        if (aberrationProfile > 0.015) {
            innerRgb = sampleChromaticAberration(innerCoord, outward2D * (aberrationParams.x * aberrationProfile));
            if (blendStyle.w > half(0.0)) {
                half aberrationLuma = dot(innerRgb, half3(0.2126, 0.7152, 0.0722));
                half chromaDelta = blendStyle.w * half(aberrationProfile);
                innerRgb = clamp(
                    innerRgb + (innerRgb - half3(aberrationLuma)) * chromaDelta,
                    half3(0.0),
                    half3(1.0)
                );
            }
        } else {
            innerRgb = backdrop.eval(clampSampleCoord(innerCoord)).rgb;
        }

        half blurMixRatio = half(clamp(inward * opticsParams.y * 0.83333333 - 0.375, 0.0, 1.0));
        half baseBlurMix = smoothCubicHalf(blurMixRatio) * blendStyle.y;
        half wideMix = blendStyle.z;

        bool tintActive = surfaceToneBias.w > half(0.0);
        half3 tintTransmissionScale = half3(1.0);
        half topHighlightOpacity = half(0.0);
        half blueAlpha = half(0.0);
        half deepRamp = half(0.0);
        bool useReducedBlur = false;

        if (tintActive) {
            half rimInsetMask = smoothCubicHalf(half(clamp(inward * densityMetrics.x, 0.0, 1.0)));
            half blueRamp = smoothCubicHalf(half(clamp(verticalT * 1.72413793 - 0.41379310, 0.0, 1.0))) * rimInsetMask;
            deepRamp = smoothCubicHalf(half(clamp(verticalT * 2.0 - 0.96, 0.0, 1.0)));
            half transmitRatio = smoothCubicHalf(half(clamp(verticalT * 1.66666667 - 0.30, 0.0, 1.0)));
            tintTransmissionScale = tintTopStyle.rgb + tintDeltaStyle.rgb * transmitRatio;

            half topHighlightWeight = half(1.0) - smoothCubicHalf(half(clamp(verticalT * 2.08333333, 0.0, 1.0)));
            half whiteRise = smoothCubicHalf(half(clamp(verticalT * 3.125 - 0.0625, 0.0, 1.0)));
            half whiteFall = half(1.0) - smoothCubicHalf(half(clamp(verticalT * 2.5 - 0.8, 0.0, 1.0)));
            topHighlightOpacity = topHighlightWeight * tintTopStyle.w + (whiteRise * whiteFall) * tintDeltaStyle.w;
            blueAlpha = blueRamp * surfaceToneBias.w;

            float attenuationBlue = float((half(1.0) - blueAlpha) * (half(1.0) - topHighlightOpacity) * tintTransmissionScale.b);
            float effectiveWideWeight = attenuationBlue * float((half(1.0) - wideMix) * baseBlurMix + wideMix);
            useReducedBlur = inward >= viewportMetrics.w && effectiveWideWeight <= 0.00663;
        }

        half3 wideFill = sampleBackdropBlur(rawBackdrop.rgb, fragCoord, useReducedBlur);
        innerRgb = mix(innerRgb, wideFill, baseBlurMix);

        half3 surfaceRgb = applyClearSurfaceTone(innerRgb);
        surfaceRgb = mix(surfaceRgb, applyClearSurfaceTone(wideFill), wideMix);

        if (tintActive) {
            half3 transmittedRgb = surfaceRgb * tintTransmissionScale;
            half3 highlightedRgb = mix(transmittedRgb, themeWhiteAndKeyFill.rgb, topHighlightOpacity);
            half3 domeAccentBlue = themeMidBlueAndHighlight.rgb + themeDeltaBlue.rgb * deepRamp;
            surfaceRgb = mix(highlightedRgb, domeAccentBlue, blueAlpha);
        }

        if (glowParams.w > 0.0) {
            float2 glowDelta = (fragCoord - glowParams.xy) * glowParams.z;
            float glowDistSq = dot(glowDelta, glowDelta);
            if (glowDistSq < 1.0) {
                half glowRatio = half(clamp((sqrt(glowDistSq) - 0.15) * 1.17647059, 0.0, 1.0));
                half glowAlpha = (half(1.0) - smoothCubicHalf(glowRatio)) * half(glowParams.w);
                surfaceRgb = mix(surfaceRgb, glowTint.rgb, glowAlpha);
            }
        }

        float absOutY = abs(outward2D.y);
        if (inward < rimParams.w && absOutY > 0.17364818) {
            float sharpEdge = 0.0;
            if (inward < densityMetrics.w) {
                float sharpRatio = inward * rimParams.x;
                float sharpFade = 1.0 - sharpRatio * sharpRatio * (3.0 - 2.0 * sharpRatio);
                sharpFade *= sharpFade;
                float sharpRaw = sharpFade * min((absOutY - 0.17364818) * 1.21014063, 1.0);
                sharpEdge = sharpRaw / (1.65 - 0.65 * sharpRaw);
            }
            float diffuseEdge = 0.0;
            if (inward < rimParams.y && absOutY > 0.5591929) {
                float diffuseRatio = 1.0 - inward * rimParams.z;
                float diffuseFade = diffuseRatio * diffuseRatio * diffuseRatio;
                float diffuseRaw = diffuseFade * min((absOutY - 0.5591929) * 2.26856600, 1.0);
                diffuseEdge = diffuseRaw / (2.8 - 1.8 * diffuseRaw);
            }
            half highlightFactor = saturateHalf(half(sharpEdge * 0.72 + diffuseEdge * 0.48)) * themeWhiteAndKeyFill.w;
            surfaceRgb = clamp(
                surfaceRgb * (half3(1.0) + highlightFactor * (half3(3.0) - half(2.0) * surfaceRgb)),
                half3(0.0),
                half3(1.0)
            );
            half rimHighlightMix = min(
                half(sharpEdge) * themeMidBlueAndHighlight.w + half(diffuseEdge) * half(0.22),
                half(0.92)
            );
            surfaceRgb = mix(surfaceRgb, half3(0.95, 0.985, 1.0), rimHighlightMix);
        }

        half3 composedRgb = mix(backdropRgb, surfaceRgb * rawBackdrop.a, half(coverage));
        return half4(clamp(composedRgb, half3(0.0), half3(rawBackdrop.a)), rawBackdrop.a);
    }
""".trimIndent()

internal data class ParabolicDomeMetrics(
    val parabolaCenterXPx: Float,
    val parabolaApexYPx: Float,
    val parabolaHalfWidthPx: Float,
    val parabolaDomeHeightPx: Float,
    val circleCenterXPx: Float,
    val circleCenterYPx: Float,
    val circleRadiusPx: Float,
    val morph: Float,
    val tintWeight: Float,
    val bottomPlaneYPx: Float,
    val bottomRoundRadiusPx: Float,
    val bevelPx: Float,
    val thicknessPx: Float,
    val aberrationPx: Float,
    val aberrationBoost: Float,
    val glowOpacity: Float,
    val glowLift: Float,
    val apexBouncePx: Float,
    val ripplePx: Float,
    val waveCenterNorm: Float,
    val waveAttenuation: Float,
)

private class MutableParabolicDomeMetrics {
    var parabolaCenterXPx: Float = 0f
    var parabolaApexYPx: Float = 0f
    var parabolaHalfWidthPx: Float = 0f
    var parabolaDomeHeightPx: Float = 0f
    var circleCenterXPx: Float = 0f
    var circleCenterYPx: Float = 0f
    var circleRadiusPx: Float = 0f
    var morph: Float = 0f
    var tintWeight: Float = 0f
    var bottomPlaneYPx: Float = 0f
    var bottomRoundRadiusPx: Float = 0f
    var bevelPx: Float = 0f
    var thicknessPx: Float = 0f
    var aberrationPx: Float = 0f
    var aberrationBoost: Float = 0f
    var glowOpacity: Float = 0f
    var glowLift: Float = 0f
    var apexBouncePx: Float = 0f
    var ripplePx: Float = 0f
    var waveCenterNorm: Float = 0f
    var waveAttenuation: Float = 0f

    fun toImmutable(): ParabolicDomeMetrics = ParabolicDomeMetrics(
        parabolaCenterXPx = parabolaCenterXPx,
        parabolaApexYPx = parabolaApexYPx,
        parabolaHalfWidthPx = parabolaHalfWidthPx,
        parabolaDomeHeightPx = parabolaDomeHeightPx,
        circleCenterXPx = circleCenterXPx,
        circleCenterYPx = circleCenterYPx,
        circleRadiusPx = circleRadiusPx,
        morph = morph,
        tintWeight = tintWeight,
        bottomPlaneYPx = bottomPlaneYPx,
        bottomRoundRadiusPx = bottomRoundRadiusPx,
        bevelPx = bevelPx,
        thicknessPx = thicknessPx,
        aberrationPx = aberrationPx,
        aberrationBoost = aberrationBoost,
        glowOpacity = glowOpacity,
        glowLift = glowLift,
        apexBouncePx = apexBouncePx,
        ripplePx = ripplePx,
        waveCenterNorm = waveCenterNorm,
        waveAttenuation = waveAttenuation,
    )
}

internal fun evaluateParabolicWaveShiftPx(
    normalizedX: Float,
    apexBouncePx: Float,
    ripplePx: Float,
    waveCenterNorm: Float,
    waveAttenuation: Float,
): Float {
    if (waveAttenuation <= 0.001f || (abs(apexBouncePx) + abs(ripplePx)) <= 0.01f) {
        return 0f
    }
    val clampedNormalizedX = normalizedX.coerceIn(-1.25f, 1.25f)
    val crest = apexBouncePx * max(0f, 1f - parabolicApexArchAttenuation * clampedNormalizedX * clampedNormalizedX)
    val capillary = if (abs(ripplePx) > 0.001f) {
        val waveDistance = clampedNormalizedX - waveCenterNorm
        val envelope = exp(-parabolicCapillaryWaveEnvelope * waveDistance * waveDistance)
        ripplePx * cos(parabolicCapillaryWaveFrequency * waveDistance) * envelope
    } else {
        0f
    }
    return (crest + capillary) * waveAttenuation
}

private fun evaluateEffectiveParabolicWaveShiftPx(
    normalizedX: Float,
    effectiveApexPx: Float,
    effectiveRipplePx: Float,
    effectiveWaveCenterNormalized: Float,
    hasNonZeroRipple: Boolean,
): Float {
    val clampedNormalizedX = normalizedX.coerceIn(-1.25f, 1.25f)
    var shift = effectiveApexPx * (1f - parabolicApexArchAttenuation * clampedNormalizedX * clampedNormalizedX)
    if (hasNonZeroRipple) {
        val waveDistance = clampedNormalizedX - effectiveWaveCenterNormalized
        shift += effectiveRipplePx * cos(parabolicCapillaryWaveFrequency * waveDistance) *
            exp(-parabolicCapillaryWaveEnvelope * waveDistance * waveDistance)
    }
    return shift
}

private fun parabolicSmootherStep(edge0: Float, edge1: Float, value: Float): Float {
    if (edge1 <= edge0) {
        return if (value >= edge1) 1f else 0f
    }
    val ratio = ((value - edge0) / (edge1 - edge0)).coerceIn(0f, 1f)
    return ratio * ratio * ratio * (ratio * (ratio * 6f - 15f) + 10f)
}

private fun computeParabolicDomeMetricsInto(
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    frame: IntroMotionFrame,
    isHighContrast: Boolean,
    target: MutableParabolicDomeMetrics,
) {
    val progress = frame.progress.coerceIn(0f, 1f)
    val morph = parabolicSmootherStep(parabolicMorphStartProgress, parabolicMorphEndProgress, progress)
    val tintWeight = 1f - parabolicSmootherStep(parabolicTintFadeStartProgress, parabolicTintFadeEndProgress, progress)

    val safeDensity = max(densityPx, 0.5f)
    val widthPx = max(viewportWidthDp * safeDensity, 1f)
    val heightPx = max(viewportHeightDp * safeDensity, 1f)
    val offsetXPx = frame.offsetXDp * safeDensity
    val offsetYPx = frame.offsetYDp * safeDensity

    val stage1ApexDp = introEmblemTopYDp(viewportHeightDp, spanDp, 0f)
    val currentBaseYDp = introEmblemCenterYDp(viewportHeightDp, progress)
    val currentRadiusDp = max(introEmblemRadiusDp(spanDp, progress), 22f)
    val currentApexDp = currentBaseYDp - currentRadiusDp
    val parabolaApexYPx = currentApexDp * safeDensity + offsetYPx

    val baseDomeHeightDp = max(viewportHeightDp - stage1ApexDp, parabolicMinDomeHeightDp)
    val parabolaDomeHeightPx = baseDomeHeightDp * safeDensity

    val idealHalfWidthDp = min(
        viewportWidthDp * parabolicHalfWidthViewportRatio,
        max(
            baseDomeHeightDp * parabolicHalfWidthHeightFactor,
            viewportWidthDp * parabolicHalfWidthMinViewportRatio,
        ),
    )
    val parabolaHalfWidthPx = max(idealHalfWidthDp * safeDensity, 1f)
    val parabolaCenterXPx = widthPx * 0.5f + offsetXPx * 0.35f

    val circleCenterXPx = widthPx * 0.5f + offsetXPx
    val circleCenterYPx = currentBaseYDp * safeDensity + offsetYPx
    val circleRadiusPx = currentRadiusDp * safeDensity

    val closedBottomYPx = circleCenterYPx + circleRadiusPx
    val openBottomYPx = max(heightPx + parabolicBottomExtendDp * safeDensity, closedBottomYPx)
    val bottomPlaneYPx = openBottomYPx + (closedBottomYPx - openBottomYPx) * morph
    val bottomRoundRadiusPx = (24f + 36f * morph) * safeDensity

    val stage1SizePx = min(parabolaHalfWidthPx * 2f, parabolaDomeHeightPx)
    val stage2SizePx = min(circleRadiusPx * 2f, stage1SizePx)
    val effectiveSizePx = stage1SizePx + (stage2SizePx - stage1SizePx) * morph

    val bevelRatio = 0.21f - 0.02f * morph
    val bevelPx = min(
        max(effectiveSizePx * bevelRatio, parabolicBevelMinDp * safeDensity),
        parabolicBevelMaxDp * safeDensity,
    )

    val refractionRatio = 0.35f - 0.08f * morph
    val thicknessPx = min(
        max(effectiveSizePx * refractionRatio, parabolicRefractionMinDp * safeDensity),
        parabolicRefractionMaxDp * safeDensity,
    )

    val pullLiftBell = parabolicSmootherStep(0.02f, 0.16f, progress) *
        (1f - parabolicSmootherStep(0.58f, 0.88f, progress))
    val motionFade = 1f - parabolicSmootherStep(0.70f, 0.90f, progress)
    val pullMotionEnergy = (
        (abs(frame.offsetYDp) * 0.030f + abs(frame.domeApexOffsetDp) * 0.042f + abs(frame.domeRippleOffsetDp) * 0.052f) *
            motionFade
        ).coerceIn(0f, 1f)
    val aberrationBoost = max(pullLiftBell, pullMotionEnergy)
    val stage1RestWeight = 1f - parabolicSmootherStep(0.60f, 0.88f, progress)
    val stage1BaseAberrationPx = min(
        max(effectiveSizePx * 0.030f, parabolicBaseAberrationMinDp * safeDensity),
        parabolicBaseAberrationMaxDp * safeDensity,
    ) * stage1RestWeight
    val pullMaxAberrationPx = min(
        max(effectiveSizePx * 0.105f, parabolicPullAberrationMinDp * safeDensity),
        parabolicPullAberrationMaxDp * safeDensity,
    ) * aberrationBoost
    val aberrationPx = max(stage1BaseAberrationPx, pullMaxAberrationPx)

    val glowOpacity = (
        if (isHighContrast) frame.innerGlowIntensity * 0.35f else frame.innerGlowIntensity
        ).coerceIn(0f, 1f)
    val glowLift = parabolicSmootherStep(0f, 0.42f, progress)
    val waveAttenuation = (1f - morph).coerceIn(0f, 1f)

    target.parabolaCenterXPx = parabolaCenterXPx
    target.parabolaApexYPx = parabolaApexYPx
    target.parabolaHalfWidthPx = parabolaHalfWidthPx
    target.parabolaDomeHeightPx = parabolaDomeHeightPx
    target.circleCenterXPx = circleCenterXPx
    target.circleCenterYPx = circleCenterYPx
    target.circleRadiusPx = circleRadiusPx
    target.morph = morph
    target.tintWeight = tintWeight
    target.bottomPlaneYPx = bottomPlaneYPx
    target.bottomRoundRadiusPx = bottomRoundRadiusPx
    target.bevelPx = bevelPx
    target.thicknessPx = thicknessPx
    target.aberrationPx = aberrationPx
    target.aberrationBoost = aberrationBoost
    target.glowOpacity = glowOpacity
    target.glowLift = glowLift
    target.apexBouncePx = frame.domeApexOffsetDp * safeDensity
    target.ripplePx = frame.domeRippleOffsetDp * safeDensity
    target.waveCenterNorm = frame.domeWaveCenterNorm
    target.waveAttenuation = waveAttenuation
}

internal fun computeParabolicDomeMetrics(
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    frame: IntroMotionFrame,
    isHighContrast: Boolean,
): ParabolicDomeMetrics {
    val metrics = MutableParabolicDomeMetrics()
    computeParabolicDomeMetricsInto(
        viewportWidthDp = viewportWidthDp,
        viewportHeightDp = viewportHeightDp,
        spanDp = spanDp,
        densityPx = densityPx,
        frame = frame,
        isHighContrast = isHighContrast,
        target = metrics,
    )
    return metrics.toImmutable()
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private object ParabolicDomeShaderCache {
    private val cacheLock = Any()
    private var spareShader: RuntimeShader? = null
    private var hasVerifiedCompilation: Boolean = false
    private var compilationFailed: Boolean = false
    private var degradedToFallback: Boolean = false

    fun canCompile(): Boolean = synchronized(cacheLock) {
        if (compilationFailed || degradedToFallback) {
            return false
        }
        if (hasVerifiedCompilation) {
            return true
        }
        try {
            val compiled = RuntimeShader(parabolicDomeAgslSource)
            hasVerifiedCompilation = true
            if (spareShader == null) {
                spareShader = compiled
            }
            true
        } catch (error: Throwable) {
            if (error is CancellationException) {
                throw error
            }
            compilationFailed = true
            false
        }
    }

    fun checkoutShader(): RuntimeShader? = synchronized(cacheLock) {
        if (compilationFailed || degradedToFallback) {
            return null
        }
        val pooled = spareShader
        if (pooled != null) {
            spareShader = null
            return pooled
        }
        try {
            val compiled = RuntimeShader(parabolicDomeAgslSource)
            hasVerifiedCompilation = true
            compiled
        } catch (error: Throwable) {
            if (error is CancellationException) {
                throw error
            }
            compilationFailed = true
            null
        }
    }

    fun returnShader(shader: RuntimeShader) {
        synchronized(cacheLock) {
            if (!compilationFailed && !degradedToFallback && spareShader == null) {
                spareShader = shader
            }
        }
    }

    fun markDegraded() {
        synchronized(cacheLock) {
            degradedToFallback = true
            spareShader = null
        }
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private class ParabolicDomeEffectCache(
    val runtimeShader: RuntimeShader,
) {
    private val scratchMetrics = MutableParabolicDomeMetrics()
    private val uniformCache = FloatArray(parabolicUniformSlotCount * 4)
    private var boundUniformMask: Int = 0
    private var cachedEffect: RenderEffect? = null
    private var hasCachedInputs: Boolean = false

    private var lastLayerWidthPx: Float = 0f
    @Volatile
    var renderedFrameSequence: Long = 0L
        private set

    fun recordRenderedFrame() {
        renderedFrameSequence += 1L
    }
    private var lastLayerHeightPx: Float = 0f
    private var lastViewportWidthDp: Float = 0f
    private var lastViewportHeightDp: Float = 0f
    private var lastSpanDp: Float = 0f
    private var lastDensityPx: Float = 0f
    private var lastIsDark: Boolean = false
    private var lastIsHighContrast: Boolean = false
    private var lastGlowColorBits: Long = 0L
    private var lastFrameProgress: Float = 0f
    private var lastFrameInnerGlowIntensity: Float = 0f
    private var lastFrameOffsetXDp: Float = 0f
    private var lastFrameOffsetYDp: Float = 0f
    private var lastFrameDomeApexOffsetDp: Float = 0f
    private var lastFrameDomeRippleOffsetDp: Float = 0f
    private var lastFrameDomeWaveCenterNorm: Float = 0f

    var hasReportedFailure: Boolean = false

    fun clear() {
        cachedEffect = null
        hasCachedInputs = false
        boundUniformMask = 0
    }

    fun obtainRenderEffect(
        layerWidthPx: Float,
        layerHeightPx: Float,
        viewportWidthDp: Float,
        viewportHeightDp: Float,
        spanDp: Float,
        densityPx: Float,
        isDark: Boolean,
        isHighContrast: Boolean,
        glowColor: Color,
        frame: IntroMotionFrame,
    ): RenderEffect {
        val glowColorBits = glowColor.value.toLong()
        val existingEffect = cachedEffect
        if (existingEffect != null &&
            hasCachedInputs &&
            lastLayerWidthPx == layerWidthPx &&
            lastLayerHeightPx == layerHeightPx &&
            lastViewportWidthDp == viewportWidthDp &&
            lastViewportHeightDp == viewportHeightDp &&
            lastSpanDp == spanDp &&
            lastDensityPx == densityPx &&
            lastIsDark == isDark &&
            lastIsHighContrast == isHighContrast &&
            lastGlowColorBits == glowColorBits &&
            lastFrameProgress == frame.progress &&
            lastFrameInnerGlowIntensity == frame.innerGlowIntensity &&
            lastFrameOffsetXDp == frame.offsetXDp &&
            lastFrameOffsetYDp == frame.offsetYDp &&
            lastFrameDomeApexOffsetDp == frame.domeApexOffsetDp &&
            lastFrameDomeRippleOffsetDp == frame.domeRippleOffsetDp &&
            lastFrameDomeWaveCenterNorm == frame.domeWaveCenterNorm
        ) {
            return existingEffect
        }

        computeParabolicDomeMetricsInto(
            viewportWidthDp = viewportWidthDp,
            viewportHeightDp = viewportHeightDp,
            spanDp = spanDp,
            densityPx = densityPx,
            frame = frame,
            isHighContrast = isHighContrast,
            target = scratchMetrics,
        )

        val safeDensity = max(densityPx, 0.5f)
        val morph = scratchMetrics.morph
        val tintWeight = scratchMetrics.tintWeight
        val isPureCircle = morph >= 0.999f
        val isPureParabola = morph <= 0.001f

        val clampMaxX = max(layerWidthPx - 0.5f, 0.5f)
        val clampMaxY = max(layerHeightPx - 0.5f, 0.5f)
        val inverseAntiAliasWidth = 1f / max(1f, safeDensity * 0.48f)
        val eightDensity = 8f * safeDensity
        val inverseEightDensity = 1f / eightDensity
        val contactAoMaxSignedDistance = 14f * safeDensity
        val contactAoExp2Scale = parabolicContactAoExp2Constant / safeDensity
        val sharpHeightPx = (if (isHighContrast) 2.4f else 1.9f) * safeDensity
        val inverseSharpHeightPx = 1f / sharpHeightPx

        val shadowRadius = max((11f + 10f * morph) * safeDensity, 1f)
        val shadowOffsetY = (-1.5f + 9.5f * morph) * safeDensity
        val shadowCutoff = shadowRadius * 1.88f + abs(shadowOffsetY)
        val shadowCutoffSq = shadowCutoff * shadowCutoff
        val inverseShadowRadius = 1f / shadowRadius

        val halfWidth = max(scratchMetrics.parabolaHalfWidthPx, 1f)
        val inverseHalfWidth = 1f / halfWidth
        val domeHeight = max(scratchMetrics.parabolaDomeHeightPx, 1f)
        val inverseDomeHeight = 1f / domeHeight
        val normalizedCurvature = domeHeight * inverseHalfWidth
        val inverseCurvature = 1f / max(normalizedCurvature, 0.0001f)
        val inverseCurvatureThird = inverseCurvature * 0.33333334f
        val inverseCurvatureSquaredSixth = inverseCurvature * inverseCurvature * 0.16666667f
        val qScale = 0.25f * inverseCurvature * inverseCurvature
        val curvaturePx = domeHeight * inverseHalfWidth * inverseHalfWidth
        val fourTimesCurvaturePxSquared = 4f * curvaturePx * curvaturePx

        val waveActive = !isPureCircle &&
            scratchMetrics.waveAttenuation > 0.001f &&
            (abs(scratchMetrics.apexBouncePx) + abs(scratchMetrics.ripplePx)) > 0.01f
        val effectiveApexPx = if (waveActive) scratchMetrics.apexBouncePx * scratchMetrics.waveAttenuation else 0f
        val effectiveRipplePx = if (waveActive) scratchMetrics.ripplePx * scratchMetrics.waveAttenuation else 0f
        val effectiveWaveCenterNormalized = if (waveActive && abs(effectiveRipplePx) > 0.001f) scratchMetrics.waveCenterNorm else 0f
        val waveShiftMinPx = if (waveActive) {
            (if (effectiveApexPx >= 0f) effectiveApexPx * 0.65625f else effectiveApexPx) - abs(effectiveRipplePx)
        } else {
            0f
        }
        val yApexMinPx = scratchMetrics.parabolaApexYPx + waveShiftMinPx

        val boundsMinX: Float
        val boundsMinY: Float
        val boundsMaxX: Float
        val boundsMaxY: Float
        if (isPureCircle) {
            val maxCircleBound = scratchMetrics.circleRadiusPx + shadowCutoff
            boundsMinX = scratchMetrics.circleCenterXPx - maxCircleBound - 2f
            boundsMinY = scratchMetrics.circleCenterYPx - maxCircleBound - 2f
            boundsMaxX = scratchMetrics.circleCenterXPx + maxCircleBound + 2f
            boundsMaxY = scratchMetrics.circleCenterYPx + maxCircleBound + 2f
        } else if (isPureParabola) {
            val depthAtBottom = max(layerHeightPx + shadowCutoff - yApexMinPx, 0f)
            val spanX = sqrt(depthAtBottom / max(curvaturePx, 1e-12f)) + shadowCutoff
            boundsMinX = scratchMetrics.parabolaCenterXPx - spanX - 2f
            boundsMinY = yApexMinPx - shadowCutoff - 2f
            boundsMaxX = scratchMetrics.parabolaCenterXPx + spanX + 2f
            boundsMaxY = layerHeightPx + 2f
        } else {
            val oneMinusMorph = 1f - morph
            val circleTopY = scratchMetrics.circleCenterYPx - scratchMetrics.circleRadiusPx
            val circleBottomY = scratchMetrics.circleCenterYPx + scratchMetrics.circleRadiusPx
            val minY = oneMinusMorph * yApexMinPx + morph * circleTopY - shadowCutoff
            val maxY = oneMinusMorph * scratchMetrics.bottomPlaneYPx + morph * circleBottomY + shadowCutoff
            val depthAtMaxY = max(maxY - yApexMinPx, 0f)
            val tangentX = max(sqrt(depthAtMaxY / max(curvaturePx, 1e-12f)), halfWidth * 0.25f)
            val tangentSlope = 2f * curvaturePx * tangentX
            val tangentNormalX = tangentSlope / sqrt(1f + tangentSlope * tangentSlope)
            val parabolaWeightX = oneMinusMorph * tangentNormalX
            val combinedWeightX = parabolaWeightX + morph
            val minX = (
                parabolaWeightX * (scratchMetrics.parabolaCenterXPx - tangentX) +
                    morph * (scratchMetrics.circleCenterXPx - scratchMetrics.circleRadiusPx) -
                    shadowCutoff
                ) / combinedWeightX
            val maxX = (
                parabolaWeightX * (scratchMetrics.parabolaCenterXPx + tangentX) +
                    morph * (scratchMetrics.circleCenterXPx + scratchMetrics.circleRadiusPx) +
                    shadowCutoff
                ) / combinedWeightX
            boundsMinX = minX - 2f
            boundsMinY = minY - 2f
            boundsMaxX = maxX + 2f
            boundsMaxY = maxY + 2f
        }

        val innerHeightPx = max(scratchMetrics.bevelPx, 4f)
        val inverseInnerHeightPx = 1f / innerHeightPx
        val innerAmountPx = max(scratchMetrics.thicknessPx, 1f)

        val blurStepPx = (1.6f + 0.6f * morph) * safeDensity
        val blurInnerPx = blurStepPx * 1.960085f
        val blurOuterPx = blurStepPx * 3.920676f

        val circleLensFactor = if (isPureParabola) 0f else -0.07f * morph
        val parabolaLensXScale = if (isPureCircle) 0f else -16f * safeDensity * (1f - morph)
        val parabolaLensYScale = if (isPureCircle) 0f else 18f * safeDensity * (1f - morph)

        val rawAberrationPx = max(scratchMetrics.aberrationPx, 0f)
        val clampedAberrationBoost = scratchMetrics.aberrationBoost.coerceIn(0f, 1f)
        val aberrationActive = rawAberrationPx > 0.05f
        val effectiveAberrationPx = if (aberrationActive) rawAberrationPx else 0f
        val aberrationHeightPx = max(innerHeightPx * (0.85f + 0.40f * clampedAberrationBoost), 16f * safeDensity)
        val inverseAberrationHeightPx = if (aberrationActive) 1f / aberrationHeightPx else 0f
        val aberrationCutoffPx = if (aberrationActive) aberrationHeightPx * 0.82744566f else 0f
        val aberrationChromaScale = if (aberrationActive && clampedAberrationBoost > 0.01f) {
            0.36f * clampedAberrationBoost
        } else {
            0f
        }

        val diffuseHeightPx = max(min(innerHeightPx * 0.42f, 11f * safeDensity), 1f)
        val inverseDiffuseHeightPx = 1f / diffuseHeightPx
        val rimMaxHeightPx = max(sharpHeightPx, diffuseHeightPx)
        val outwardCutoffPx = max(innerHeightPx, max(aberrationCutoffPx, rimMaxHeightPx))

        val glowActive = scratchMetrics.glowOpacity > 0.001f && morph > 0.12f
        val glowCenterXPx = if (glowActive) scratchMetrics.circleCenterXPx else 0f
        val glowCenterYPx = if (glowActive) {
            scratchMetrics.circleCenterYPx + (-0.14f + 0.14f * scratchMetrics.glowLift) * (scratchMetrics.circleRadiusPx * 2f)
        } else {
            0f
        }
        val inverseGlowRadius = if (glowActive) 1f / max(scratchMetrics.circleRadiusPx * 1.04f, 1f) else 0f
        val glowScale = if (glowActive) {
            scratchMetrics.glowOpacity * introSmoothStep(0.12f, 0.55f, morph) * 0.34f
        } else {
            0f
        }

        val dropOpacity = if (isDark) {
            0.26f + 0.08f * morph
        } else if (isHighContrast) {
            0.16f + 0.06f * morph
        } else {
            0.11f + 0.05f * morph
        }
        val contactOpacity = if (isDark) {
            0.18f
        } else if (isHighContrast) {
            0.14f
        } else {
            0.08f
        }
        val baseBlurMaxWeight = 0.04f + 0.03f * morph
        val wideMix = 0.03f + 0.03f * morph

        val toneCoefficient0: Float
        val toneCoefficient1: Float
        val toneCoefficient2: Float
        val toneDarkModeFlag: Float
        val toneBiasRed: Float
        val toneBiasGreen: Float
        val toneBiasBlue: Float
        if (isDark) {
            val maxLumaComp = 0.22f + 0.12f * morph
            val tintStrength = 0.04f + ((if (isHighContrast) 0.14f else 0.08f) - 0.04f) * morph
            val remainingBackdropWeight = 1f - tintStrength
            toneCoefficient0 = maxLumaComp
            toneCoefficient1 = remainingBackdropWeight * 1.045f
            toneCoefficient2 = remainingBackdropWeight * 1.32f
            toneDarkModeFlag = 1f
            toneBiasRed = remainingBackdropWeight * 0.055f + tintStrength * 0.10f
            toneBiasGreen = remainingBackdropWeight * 0.055f + tintStrength * 0.22f
            toneBiasBlue = remainingBackdropWeight * 0.055f + tintStrength * 0.38f
        } else {
            val lumaFloor = 0.04f + 0.06f * morph
            val lightTintStrength = 0.04f + ((if (isHighContrast) 0.18f else 0.10f) - 0.04f) * morph
            val remainingBackdropWeight = 1f - lightTintStrength
            toneCoefficient0 = remainingBackdropWeight * 1.28f
            toneCoefficient1 = remainingBackdropWeight * (-0.24f - lumaFloor)
            toneCoefficient2 = remainingBackdropWeight * lumaFloor + lightTintStrength
            toneDarkModeFlag = 0f
            toneBiasRed = 0f
            toneBiasGreen = 0f
            toneBiasBlue = 0f
        }

        val tintActive = !isPureCircle && tintWeight > 0.001f
        val tintBlueOpacityWeight = if (tintActive) {
            (if (isHighContrast) 0.94f else 0.90f) * tintWeight
        } else {
            0f
        }
        val tintTopScaleRed: Float
        val tintTopScaleGreen: Float
        val tintTopScaleBlue: Float
        val tintTopHighlightWeight: Float
        val tintDeltaScaleRed: Float
        val tintDeltaScaleGreen: Float
        val tintDeltaScaleBlue: Float
        val tintBandHighlightWeight: Float
        if (tintActive) {
            val topRed = if (isDark) 0.90f else 0.92f
            val topGreen = if (isDark) 0.96f else 0.97f
            val topBlue = 1f
            val deepRed = if (isDark) 0.18f else 0.22f
            val deepGreen = if (isDark) 0.46f else 0.50f
            val deepBlue = if (isDark) 0.90f else 0.92f
            tintTopScaleRed = 1f + tintWeight * (topRed - 1f)
            tintTopScaleGreen = 1f + tintWeight * (topGreen - 1f)
            tintTopScaleBlue = 1f + tintWeight * (topBlue - 1f)
            tintDeltaScaleRed = tintWeight * (deepRed - topRed)
            tintDeltaScaleGreen = tintWeight * (deepGreen - topGreen)
            tintDeltaScaleBlue = tintWeight * (deepBlue - topBlue)
            tintTopHighlightWeight = (if (isDark) 0.24f else 0.34f) * tintWeight
            tintBandHighlightWeight = (if (isDark) 0.26f else 0.32f) * tintWeight
        } else {
            tintTopScaleRed = 0f
            tintTopScaleGreen = 0f
            tintTopScaleBlue = 0f
            tintTopHighlightWeight = 0f
            tintDeltaScaleRed = 0f
            tintDeltaScaleGreen = 0f
            tintDeltaScaleBlue = 0f
            tintBandHighlightWeight = 0f
        }

        var anyUniformDirty = false
        if (setUniformIfChanged(uniformSlotViewportMetrics, "viewportMetrics", clampMaxX, clampMaxY, inverseAntiAliasWidth, eightDensity)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotDensityMetrics, "densityMetrics", inverseEightDensity, contactAoMaxSignedDistance, contactAoExp2Scale, sharpHeightPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotDomeBounds, "domeBounds", boundsMinX, boundsMinY, boundsMaxX, boundsMaxY)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotParabolaOrigin,
                "parabolaOrigin",
                if (isPureCircle) 0f else scratchMetrics.parabolaCenterXPx,
                if (isPureCircle) 0f else scratchMetrics.parabolaApexYPx,
                if (isPureCircle) 0f else halfWidth,
                if (isPureCircle) 0f else inverseHalfWidth,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotParabolaSolver,
                "parabolaSolver",
                if (isPureCircle) 0f else normalizedCurvature,
                if (isPureCircle) 0f else inverseCurvatureThird,
                if (isPureCircle) 0f else inverseCurvatureSquaredSixth,
                if (isPureCircle) 0f else qScale,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotParabolaGate,
                "parabolaGate",
                if (isPureCircle) 0f else yApexMinPx,
                if (isPureCircle) 0f else curvaturePx,
                if (isPureCircle) 0f else fourTimesCurvaturePxSquared,
                if (isPureCircle) 0f else inverseDomeHeight,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotWaveParams,
                "waveParams",
                effectiveApexPx,
                effectiveRipplePx,
                effectiveWaveCenterNormalized,
                if (waveActive) 1f else 0f,
            )
        ) {
            anyUniformDirty = true
        }
        val maxCircleRadius = scratchMetrics.circleRadiusPx + shadowCutoff
        if (setUniformIfChanged(
                uniformSlotCircleParams,
                "circleParams",
                if (isPureParabola) 0f else scratchMetrics.circleCenterXPx,
                if (isPureParabola) 0f else scratchMetrics.circleCenterYPx,
                if (isPureParabola) 0f else scratchMetrics.circleRadiusPx,
                if (isPureCircle) maxCircleRadius * maxCircleRadius else 0f,
            )
        ) {
            anyUniformDirty = true
        }
        val isMidMorph = !isPureCircle && !isPureParabola
        if (setUniformIfChanged(
                uniformSlotMorphParams,
                "morphParams",
                morph,
                if (isMidMorph) 1f / (1f - morph) else 0f,
                if (isMidMorph) scratchMetrics.bottomPlaneYPx else 0f,
                if (isMidMorph) max(scratchMetrics.bottomRoundRadiusPx, 0.001f) else 1f,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotShadowParams, "shadowParams", shadowCutoff, shadowCutoffSq, inverseShadowRadius, shadowOffsetY)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotLensParams, "lensParams", circleLensFactor, parabolaLensXScale, parabolaLensYScale, blurInnerPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotOpticsParams, "opticsParams", innerHeightPx, inverseInnerHeightPx, innerAmountPx, blurOuterPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotAberrationParams, "aberrationParams", effectiveAberrationPx, inverseAberrationHeightPx, aberrationCutoffPx, outwardCutoffPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotRimParams, "rimParams", inverseSharpHeightPx, diffuseHeightPx, inverseDiffuseHeightPx, rimMaxHeightPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotGlowParams, "glowParams", glowCenterXPx, glowCenterYPx, inverseGlowRadius, glowScale)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotThemeShadowAndContact,
                "themeShadowAndContact",
                if (isDark) 0f else 0.02f,
                if (isDark) 0.01f else 0.10f,
                if (isDark) 0.04f else 0.24f,
                contactOpacity,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotThemeWhiteAndKeyFill,
                "themeWhiteAndKeyFill",
                if (isDark) 0.94f else 1f,
                if (isDark) 0.975f else 1f,
                1f,
                if (isDark) 0.48f else 0.34f,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotThemeMidBlueAndHighlight,
                "themeMidBlueAndHighlight",
                if (isDark) 0.055f else 0.065f,
                if (isDark) 0.375f else 0.415f,
                if (isDark) 0.920f else 0.945f,
                if (isHighContrast) 0.90f else 0.78f,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotThemeDeltaBlue,
                "themeDeltaBlue",
                if (isDark) -0.041f else -0.047f,
                -0.230f,
                if (isDark) -0.360f else -0.305f,
                0f,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotGlowTint, "glowTint", glowColor.red, glowColor.green, glowColor.blue, 1f)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotBlendStyle, "blendStyle", dropOpacity, baseBlurMaxWeight, wideMix, aberrationChromaScale)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotSurfaceToneCoefficients, "surfaceToneCoefficients", toneCoefficient0, toneCoefficient1, toneCoefficient2, toneDarkModeFlag)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotSurfaceToneBias, "surfaceToneBias", toneBiasRed, toneBiasGreen, toneBiasBlue, tintBlueOpacityWeight)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotTintTopStyle, "tintTopStyle", tintTopScaleRed, tintTopScaleGreen, tintTopScaleBlue, tintTopHighlightWeight)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotTintDeltaStyle, "tintDeltaStyle", tintDeltaScaleRed, tintDeltaScaleGreen, tintDeltaScaleBlue, tintBandHighlightWeight)) {
            anyUniformDirty = true
        }

        val resolvedEffect = if (!anyUniformDirty && existingEffect != null) {
            existingEffect
        } else {
            AndroidRenderEffect.createRuntimeShaderEffect(runtimeShader, "backdrop")
                .asComposeRenderEffect()
        }

        cachedEffect = resolvedEffect
        lastLayerWidthPx = layerWidthPx
        lastLayerHeightPx = layerHeightPx
        lastViewportWidthDp = viewportWidthDp
        lastViewportHeightDp = viewportHeightDp
        lastSpanDp = spanDp
        lastDensityPx = densityPx
        lastIsDark = isDark
        lastIsHighContrast = isHighContrast
        lastGlowColorBits = glowColorBits
        lastFrameProgress = frame.progress
        lastFrameInnerGlowIntensity = frame.innerGlowIntensity
        lastFrameOffsetXDp = frame.offsetXDp
        lastFrameOffsetYDp = frame.offsetYDp
        lastFrameDomeApexOffsetDp = frame.domeApexOffsetDp
        lastFrameDomeRippleOffsetDp = frame.domeRippleOffsetDp
        lastFrameDomeWaveCenterNorm = frame.domeWaveCenterNorm
        hasCachedInputs = true

        return resolvedEffect
    }

    private fun setUniformIfChanged(
        slotIndex: Int,
        uniformName: String,
        value0: Float,
        value1: Float,
        value2: Float,
        value3: Float,
    ): Boolean {
        val baseIndex = slotIndex shl 2
        val slotBit = 1 shl slotIndex
        if ((boundUniformMask and slotBit) != 0 &&
            uniformCache[baseIndex] == value0 &&
            uniformCache[baseIndex + 1] == value1 &&
            uniformCache[baseIndex + 2] == value2 &&
            uniformCache[baseIndex + 3] == value3
        ) {
            return false
        }
        runtimeShader.setFloatUniform(uniformName, value0, value1, value2, value3)
        uniformCache[baseIndex] = value0
        uniformCache[baseIndex + 1] = value1
        uniformCache[baseIndex + 2] = value2
        uniformCache[baseIndex + 3] = value3
        boundUniformMask = boundUniformMask or slotBit
        return true
    }
}

@Composable
internal fun rememberCanUseParabolicDomeShader(): Boolean {
    if (LocalInspectionMode.current || Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
        return false
    }
    val hostView = LocalView.current
    if (hostView.isAttachedToWindow && !hostView.isHardwareAccelerated) {
        return false
    }
    return remember {
        canCompileParabolicDomeShaderApi33()
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private fun canCompileParabolicDomeShaderApi33(): Boolean {
    return ParabolicDomeShaderCache.canCompile()
}

@Composable
internal fun Modifier.parabolicDomeBackdropEffect(
    enabled: Boolean,
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    isDark: Boolean,
    isHighContrast: Boolean,
    glowColor: Color,
    motionFrameState: State<IntroMotionFrame>,
    onEffectUnavailable: () -> Unit = {},
): Modifier {
    if (!enabled || Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
        return this
    }
    return applyParabolicDomeEffectApi33(
        viewportWidthDp = viewportWidthDp,
        viewportHeightDp = viewportHeightDp,
        spanDp = spanDp,
        densityPx = densityPx,
        isDark = isDark,
        isHighContrast = isHighContrast,
        glowColor = glowColor,
        motionFrameState = motionFrameState,
        onEffectUnavailable = onEffectUnavailable,
    )
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
@Composable
private fun Modifier.applyParabolicDomeEffectApi33(
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    isDark: Boolean,
    isHighContrast: Boolean,
    glowColor: Color,
    motionFrameState: State<IntroMotionFrame>,
    onEffectUnavailable: () -> Unit,
): Modifier {
    val hostView = LocalView.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val lifecycleState by lifecycleOwner.lifecycle.currentStateAsState()
    val isLifecycleResumed = lifecycleState.isAtLeast(Lifecycle.State.RESUMED)
    val currentOnEffectUnavailable = rememberUpdatedState(onEffectUnavailable)
    val effectCache = remember {
        ParabolicDomeShaderCache.checkoutShader()?.let { shader ->
            ParabolicDomeEffectCache(shader)
        }
    }
    if (effectCache == null) {
        LaunchedEffect(Unit) {
            currentOnEffectUnavailable.value()
        }
        return this
    }
    DisposableEffect(effectCache) {
        onDispose {
            effectCache.clear()
            ParabolicDomeShaderCache.returnShader(effectCache.runtimeShader)
        }
    }

    LaunchedEffect(effectCache, motionFrameState, isLifecycleResumed) {
        if (!isLifecycleResumed) {
            return@LaunchedEffect
        }
        val slowFrameTracker = BinaryHorizonSlowFrameTracker(
            warmupFrames = BinaryHorizonSlowFrameTracker.defaultWarmupFrames,
        )
        while (coroutineContext.isActive && !effectCache.hasReportedFailure) {
            snapshotFlow { motionFrameState.value }.drop(1).first()
            var previousVsyncNanos = 0L
            var observedSequence = effectCache.renderedFrameSequence
            var consecutiveIdleFrames = 0
            slowFrameTracker.reset()
            while (coroutineContext.isActive && !effectCache.hasReportedFailure && consecutiveIdleFrames < 3) {
                val frameNanos = withFrameNanos { it }
                val currentSequence = effectCache.renderedFrameSequence
                val renderedNewFrame = currentSequence != observedSequence
                observedSequence = currentSequence
                if (renderedNewFrame) {
                    consecutiveIdleFrames = 0
                    if (previousVsyncNanos != 0L) {
                        val frameDurationNanos = frameNanos - previousVsyncNanos
                        if (
                            slowFrameTracker.recordFrame(
                                frameDurationNanos = frameDurationNanos,
                                isActivelyAnimating = true,
                            )
                        ) {
                            ParabolicDomeShaderCache.markDegraded()
                            if (!effectCache.hasReportedFailure) {
                                effectCache.hasReportedFailure = true
                                currentOnEffectUnavailable.value()
                            }
                            break
                        }
                    }
                    previousVsyncNanos = frameNanos
                } else {
                    consecutiveIdleFrames += 1
                    previousVsyncNanos = 0L
                    slowFrameTracker.reset()
                }
            }
        }
    }

    return this.graphicsLayer {
        if (size.width <= 1f || size.height <= 1f) {
            renderEffect = null
            return@graphicsLayer
        }
        val frame = motionFrameState.value
        val bound = try {
            effectCache.obtainRenderEffect(
                layerWidthPx = size.width,
                layerHeightPx = size.height,
                viewportWidthDp = viewportWidthDp,
                viewportHeightDp = viewportHeightDp,
                spanDp = spanDp,
                densityPx = densityPx,
                isDark = isDark,
                isHighContrast = isHighContrast,
                glowColor = glowColor,
                frame = frame,
            )
        } catch (error: Throwable) {
            if (error is CancellationException) {
                throw error
            }
            null
        }
        if (bound == null) {
            ParabolicDomeShaderCache.markDegraded()
            if (!effectCache.hasReportedFailure) {
                effectCache.hasReportedFailure = true
                hostView.post { currentOnEffectUnavailable.value() }
            }
        } else {
            effectCache.recordRenderedFrame()
        }
        renderEffect = bound
    }
}

@Composable
internal fun ParabolicDomeFallbackLayer(
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    isDark: Boolean,
    isHighContrast: Boolean,
    accentColor: Color,
    glowColor: Color,
    motionFrameState: State<IntroMotionFrame>,
    modifier: Modifier = Modifier,
) {
    Spacer(
        modifier = modifier
            .fillMaxSize()
            .semantics { hideFromAccessibility() }
            .drawWithCache {
                val scratchMetrics = MutableParabolicDomeMetrics()
                var hasComputedMetrics = false
                var lastProgress = 0f
                var lastInnerGlowIntensity = 0f
                var lastOffsetXDp = 0f
                var lastOffsetYDp = 0f
                var lastDomeApexOffsetDp = 0f
                var lastDomeRippleOffsetDp = 0f
                var lastDomeWaveCenterNorm = 0f

                val parabolaFillPath = Path()
                val parabolaRimPath = Path()
                val unitCircleClipPath = Path().apply {
                    addOval(
                        Rect(
                            left = -parabolicCanonicalUnitRadius,
                            top = -parabolicCanonicalUnitRadius,
                            right = parabolicCanonicalUnitRadius,
                            bottom = parabolicCanonicalUnitRadius,
                        ),
                    )
                }

                val outerRimStroke = Stroke(
                    width = (if (isHighContrast) 1.8f else 1.35f) * densityPx,
                    cap = StrokeCap.Round,
                )
                val innerTopHighlightStroke = Stroke(
                    width = 10f * densityPx,
                    cap = StrokeCap.Round,
                )
                val innerHighlightRimStroke = Stroke(
                    width = (if (isHighContrast) 3.2f else 2.6f) * densityPx,
                    cap = StrokeCap.Round,
                )

                val domeFillColors = intArrayOf(
                    Color(0xFFF0FAFF).copy(alpha = if (isHighContrast) 0.56f else 0.44f).toArgb(),
                    Color(0xFFC7E6FF).copy(alpha = 0.54f).toArgb(),
                    Color(0xFF1263E6).copy(alpha = 0.82f).toArgb(),
                    (if (isDark) Color(0xFF05298F) else Color(0xFF0732A3)).copy(alpha = 0.96f).toArgb(),
                )
                val domeFillStops = floatArrayOf(0.00f, 0.24f, 0.56f, 1.00f)

                val domeHighlightRimColors = intArrayOf(
                    Color(0xFFEBF9FF).copy(alpha = if (isHighContrast) 0.92f else 0.78f).toArgb(),
                    Color(0xFFC2EBFF).copy(alpha = 0.32f).toArgb(),
                    Color.Transparent.toArgb(),
                )
                val domeHighlightRimStops = floatArrayOf(0.00f, 0.55f, 1.00f)

                val emblemOuterRimColors = intArrayOf(
                    Color.White.copy(alpha = if (isDark) 0.78f else 0.92f).toArgb(),
                    Color.White.copy(alpha = 0.06f).toArgb(),
                    Color.White.copy(alpha = 0.06f).toArgb(),
                    Color.White.copy(alpha = if (isDark) 0.76f else 0.90f).toArgb(),
                )
                val emblemOuterRimStops = floatArrayOf(0.00f, 0.46f, 0.54f, 1.00f)

                val domeTopHighlightBrush = Brush.verticalGradient(
                    0f to Color(0xFFDCF5FF).copy(alpha = if (isDark) 0.44f else 0.52f),
                    1f to Color.Transparent,
                    startY = 0f,
                    endY = 24f * densityPx,
                )

                val shadowTintColor = if (isHighContrast) Color.Black else accentColor
                val shadowInnerAlpha = if (isHighContrast) {
                    if (isDark) 0.28f else 0.10f
                } else {
                    if (isDark) 0.24f else 0.12f
                }
                val emblemShadowBrush = Brush.radialGradient(
                    0.42f to shadowTintColor.copy(alpha = shadowInnerAlpha),
                    0.70f to shadowTintColor.copy(alpha = shadowInnerAlpha * 0.38f),
                    1.0f to Color.Transparent,
                    center = Offset.Zero,
                    radius = parabolicCanonicalUnitRadius,
                )

                val emblemBodyBrush = Brush.linearGradient(
                    colors = if (isDark) {
                        listOf(
                            Color(0xFF1A2233).copy(alpha = 0.64f),
                            Color(0xFF0F1524).copy(alpha = 0.50f),
                        )
                    } else {
                        listOf(
                            Color.White.copy(alpha = 0.76f),
                            Color(0xFFEAF3FF).copy(alpha = 0.54f),
                        )
                    },
                    start = Offset(-parabolicCanonicalUnitRadius, -parabolicCanonicalUnitRadius),
                    end = Offset(parabolicCanonicalUnitRadius, parabolicCanonicalUnitRadius),
                )

                val emblemGlowLocalRadius = parabolicCanonicalUnitRadius * 1.02f
                val emblemGlowBrush = Brush.radialGradient(
                    0f to glowColor.copy(alpha = 0.28f),
                    0.72f to glowColor.copy(alpha = 0.42f),
                    1f to Color.Transparent,
                    center = Offset.Zero,
                    radius = emblemGlowLocalRadius,
                )

                val shaderMatrix = AndroidMatrix()
                val domeFillShader = AndroidLinearGradient(
                    0f,
                    0f,
                    0f,
                    1f,
                    domeFillColors,
                    domeFillStops,
                    AndroidShader.TileMode.CLAMP,
                )
                val domeFillBrush = ShaderBrush(domeFillShader)
                val domeHighlightRimShader = AndroidLinearGradient(
                    0f,
                    0f,
                    0f,
                    1f,
                    domeHighlightRimColors,
                    domeHighlightRimStops,
                    AndroidShader.TileMode.CLAMP,
                )
                val domeHighlightRimBrush = ShaderBrush(domeHighlightRimShader)
                val emblemOuterRimShader = AndroidLinearGradient(
                    0f,
                    -1f,
                    0f,
                    1f,
                    emblemOuterRimColors,
                    emblemOuterRimStops,
                    AndroidShader.TileMode.CLAMP,
                )
                val emblemOuterRimBrush = ShaderBrush(emblemOuterRimShader)

                var cachedDomeGradientSpanY = -1f
                var cachedEmblemRimRadiusPx = -1f

                var hasCachedDomePath = false
                var cachedDomeCenterX = 0f
                var cachedDomeHalfWidth = 0f
                var cachedDomeHeight = 0f
                var cachedDomeEffectiveApexPx = 0f
                var cachedDomeEffectiveRipplePx = 0f
                var cachedDomeWaveCenterNormalized = 0f
                var cachedDomeCenterApexShift = 0f
                var cachedDomeMaxEdgeLocalY = 0f
                var cachedDomeBottomLocalY = 0f

                onDrawBehind {
                    if (size.width <= 1f || size.height <= 1f) {
                        return@onDrawBehind
                    }
                    val frame = motionFrameState.value
                    if (!hasComputedMetrics ||
                        lastProgress != frame.progress ||
                        lastInnerGlowIntensity != frame.innerGlowIntensity ||
                        lastOffsetXDp != frame.offsetXDp ||
                        lastOffsetYDp != frame.offsetYDp ||
                        lastDomeApexOffsetDp != frame.domeApexOffsetDp ||
                        lastDomeRippleOffsetDp != frame.domeRippleOffsetDp ||
                        lastDomeWaveCenterNorm != frame.domeWaveCenterNorm
                    ) {
                        computeParabolicDomeMetricsInto(
                            viewportWidthDp = viewportWidthDp,
                            viewportHeightDp = viewportHeightDp,
                            spanDp = spanDp,
                            densityPx = densityPx,
                            frame = frame,
                            isHighContrast = isHighContrast,
                            target = scratchMetrics,
                        )
                        lastProgress = frame.progress
                        lastInnerGlowIntensity = frame.innerGlowIntensity
                        lastOffsetXDp = frame.offsetXDp
                        lastOffsetYDp = frame.offsetYDp
                        lastDomeApexOffsetDp = frame.domeApexOffsetDp
                        lastDomeRippleOffsetDp = frame.domeRippleOffsetDp
                        lastDomeWaveCenterNorm = frame.domeWaveCenterNorm
                        hasComputedMetrics = true
                    }

                    val domeAlpha = (1f - parabolicSmootherStep(0.28f, 0.78f, scratchMetrics.morph)).coerceIn(0f, 1f)
                    if (domeAlpha > 0.005f) {
                        val waveActive = scratchMetrics.waveAttenuation > 0.001f &&
                            (abs(scratchMetrics.apexBouncePx) + abs(scratchMetrics.ripplePx)) > 0.01f
                        val effectiveApexPx = if (waveActive) {
                            scratchMetrics.apexBouncePx * scratchMetrics.waveAttenuation
                        } else {
                            0f
                        }
                        val effectiveRipplePx = if (waveActive) {
                            scratchMetrics.ripplePx * scratchMetrics.waveAttenuation
                        } else {
                            0f
                        }
                        val hasNonZeroRipple = abs(effectiveRipplePx) > 0.001f
                        val effectiveWaveCenterNormalized = if (hasNonZeroRipple) scratchMetrics.waveCenterNorm else 0f
                        val centerApexShift = if (waveActive) {
                            evaluateEffectiveParabolicWaveShiftPx(
                                normalizedX = 0f,
                                effectiveApexPx = effectiveApexPx,
                                effectiveRipplePx = effectiveRipplePx,
                                effectiveWaveCenterNormalized = effectiveWaveCenterNormalized,
                                hasNonZeroRipple = hasNonZeroRipple,
                            )
                        } else {
                            0f
                        }
                        val apexTopY = scratchMetrics.parabolaApexYPx + centerApexShift
                        val domeHeight = scratchMetrics.parabolaDomeHeightPx
                        val domeGradientSpanY = max(domeHeight - centerApexShift, 1f)
                        val centerX = scratchMetrics.parabolaCenterXPx
                        val halfWidth = max(scratchMetrics.parabolaHalfWidthPx, 1f)
                        val minRequiredBottomLocalY = size.height + 24f * densityPx - apexTopY

                        val needsPathRebuild = !hasCachedDomePath ||
                            cachedDomeCenterX != centerX ||
                            cachedDomeHalfWidth != halfWidth ||
                            cachedDomeHeight != domeHeight ||
                            cachedDomeEffectiveApexPx != effectiveApexPx ||
                            cachedDomeEffectiveRipplePx != effectiveRipplePx ||
                            cachedDomeWaveCenterNormalized != effectiveWaveCenterNormalized ||
                            cachedDomeCenterApexShift != centerApexShift ||
                            cachedDomeBottomLocalY < max(minRequiredBottomLocalY, cachedDomeMaxEdgeLocalY + 24f * densityPx)

                        if (needsPathRebuild) {
                            val bleedPx = 2f * densityPx
                            val leftNormalizedX = min(-1f, (-bleedPx - centerX) / halfWidth)
                            val rightNormalizedX = max(1f, (size.width + bleedPx - centerX) / halfWidth)
                            val maxAbsNormalizedX = max(abs(leftNormalizedX), abs(rightNormalizedX))
                            val hasRipple = abs(scratchMetrics.ripplePx) > 0.15f * densityPx &&
                                scratchMetrics.waveAttenuation > 0.001f

                            parabolaFillPath.rewind()
                            parabolaRimPath.rewind()
                            val maxEdgeLocalY: Float
                            val buildBottomLocalY: Float
                            if (hasRipple || (maxAbsNormalizedX > 1.25f && waveActive)) {
                                val leftX = centerX + leftNormalizedX * halfWidth
                                val rightX = centerX + rightNormalizedX * halfWidth
                                val leftEdgeShift = if (waveActive) {
                                    evaluateEffectiveParabolicWaveShiftPx(
                                        normalizedX = leftNormalizedX,
                                        effectiveApexPx = effectiveApexPx,
                                        effectiveRipplePx = effectiveRipplePx,
                                        effectiveWaveCenterNormalized = effectiveWaveCenterNormalized,
                                        hasNonZeroRipple = hasNonZeroRipple,
                                    )
                                } else {
                                    0f
                                }
                                val rightEdgeShift = if (waveActive) {
                                    evaluateEffectiveParabolicWaveShiftPx(
                                        normalizedX = rightNormalizedX,
                                        effectiveApexPx = effectiveApexPx,
                                        effectiveRipplePx = effectiveRipplePx,
                                        effectiveWaveCenterNormalized = effectiveWaveCenterNormalized,
                                        hasNonZeroRipple = hasNonZeroRipple,
                                    )
                                } else {
                                    0f
                                }
                                val leftStartLocalY = domeHeight * leftNormalizedX * leftNormalizedX + leftEdgeShift - centerApexShift
                                val rightEndLocalY = domeHeight * rightNormalizedX * rightNormalizedX + rightEdgeShift - centerApexShift
                                maxEdgeLocalY = max(leftStartLocalY, rightEndLocalY)
                                val neededBottomLocalY = max(minRequiredBottomLocalY, maxEdgeLocalY + 24f * densityPx)
                                buildBottomLocalY = max(neededBottomLocalY, size.height + 160f * densityPx)

                                parabolaFillPath.moveTo(leftX, buildBottomLocalY)
                                parabolaFillPath.lineTo(leftX, leftStartLocalY)
                                parabolaRimPath.moveTo(leftX, leftStartLocalY)

                                val inverseSegments = 1f / parabolicFallbackWaveSegments.toFloat()
                                val normalizedStepX = (rightNormalizedX - leftNormalizedX) * inverseSegments
                                val stepPxX = normalizedStepX * halfWidth
                                var sampleNormalizedX = leftNormalizedX
                                var sampleX = leftX
                                for (step in 1 until parabolicFallbackWaveSegments) {
                                    sampleNormalizedX += normalizedStepX
                                    sampleX += stepPxX
                                    val shift = if (waveActive) {
                                        val clampedNormalizedX = sampleNormalizedX.coerceIn(-1.25f, 1.25f)
                                        var waveOffset = effectiveApexPx * (1f - parabolicApexArchAttenuation * clampedNormalizedX * clampedNormalizedX)
                                        if (hasNonZeroRipple) {
                                            val waveDistance = clampedNormalizedX - effectiveWaveCenterNormalized
                                            waveOffset += effectiveRipplePx *
                                                cos(parabolicCapillaryWaveFrequency * waveDistance) *
                                                exp(-parabolicCapillaryWaveEnvelope * waveDistance * waveDistance)
                                        }
                                        waveOffset
                                    } else {
                                        0f
                                    }
                                    val sampleLocalY = domeHeight * sampleNormalizedX * sampleNormalizedX + shift - centerApexShift
                                    parabolaFillPath.lineTo(sampleX, sampleLocalY)
                                    parabolaRimPath.lineTo(sampleX, sampleLocalY)
                                }
                                parabolaFillPath.lineTo(rightX, rightEndLocalY)
                                parabolaRimPath.lineTo(rightX, rightEndLocalY)
                                parabolaFillPath.lineTo(rightX, buildBottomLocalY)
                                parabolaFillPath.close()
                            } else {
                                val leftX = centerX - maxAbsNormalizedX * halfWidth
                                val rightX = centerX + maxAbsNormalizedX * halfWidth
                                val archAttenuation = max(0f, 1f - parabolicApexArchAttenuation * maxAbsNormalizedX * maxAbsNormalizedX)
                                val edgeLocalY = domeHeight * maxAbsNormalizedX * maxAbsNormalizedX + effectiveApexPx * archAttenuation - centerApexShift
                                val bezierApexLocalY = effectiveApexPx - centerApexShift
                                val controlLocalY = 2f * bezierApexLocalY - edgeLocalY
                                maxEdgeLocalY = edgeLocalY
                                val neededBottomLocalY = max(minRequiredBottomLocalY, edgeLocalY + 24f * densityPx)
                                buildBottomLocalY = max(neededBottomLocalY, size.height + 160f * densityPx)

                                parabolaFillPath.moveTo(leftX, buildBottomLocalY)
                                parabolaFillPath.lineTo(leftX, edgeLocalY)
                                parabolaFillPath.quadraticTo(
                                    centerX,
                                    controlLocalY,
                                    rightX,
                                    edgeLocalY,
                                )
                                parabolaFillPath.lineTo(rightX, buildBottomLocalY)
                                parabolaFillPath.close()

                                parabolaRimPath.moveTo(leftX, edgeLocalY)
                                parabolaRimPath.quadraticTo(
                                    centerX,
                                    controlLocalY,
                                    rightX,
                                    edgeLocalY,
                                )
                            }

                            cachedDomeCenterX = centerX
                            cachedDomeHalfWidth = halfWidth
                            cachedDomeHeight = domeHeight
                            cachedDomeEffectiveApexPx = effectiveApexPx
                            cachedDomeEffectiveRipplePx = effectiveRipplePx
                            cachedDomeWaveCenterNormalized = effectiveWaveCenterNormalized
                            cachedDomeCenterApexShift = centerApexShift
                            cachedDomeMaxEdgeLocalY = maxEdgeLocalY
                            cachedDomeBottomLocalY = buildBottomLocalY
                            hasCachedDomePath = true
                        }

                        if (cachedDomeGradientSpanY != domeGradientSpanY) {
                            shaderMatrix.setScale(1f, domeGradientSpanY)
                            domeFillShader.setLocalMatrix(shaderMatrix)
                            domeHighlightRimShader.setLocalMatrix(shaderMatrix)
                            cachedDomeGradientSpanY = domeGradientSpanY
                        }

                        translate(left = 0f, top = apexTopY) {
                            drawPath(
                                path = parabolaFillPath,
                                brush = domeFillBrush,
                                alpha = domeAlpha,
                            )

                            clipPath(parabolaFillPath) {
                                drawPath(
                                    path = parabolaRimPath,
                                    brush = domeTopHighlightBrush,
                                    alpha = domeAlpha,
                                    style = innerTopHighlightStroke,
                                )
                                drawPath(
                                    path = parabolaRimPath,
                                    brush = domeHighlightRimBrush,
                                    alpha = domeAlpha,
                                    style = innerHighlightRimStroke,
                                )
                            }
                        }
                    }

                    val emblemAlpha = parabolicSmootherStep(0.16f, 0.66f, scratchMetrics.morph)
                    if (emblemAlpha > 0.005f) {
                        val centerX = scratchMetrics.circleCenterXPx
                        val centerY = scratchMetrics.circleCenterYPx
                        val radius = max(scratchMetrics.circleRadiusPx, 1f)
                        val shadowScale = (radius * 1.46f) / parabolicCanonicalUnitRadius
                        val bodyScale = radius / parabolicCanonicalUnitRadius

                        translate(left = centerX, top = centerY + 8f * densityPx) {
                            scale(
                                scaleX = shadowScale,
                                scaleY = shadowScale,
                                pivot = Offset.Zero,
                            ) {
                                drawCircle(
                                    brush = emblemShadowBrush,
                                    radius = parabolicCanonicalUnitRadius,
                                    center = Offset.Zero,
                                    alpha = emblemAlpha,
                                )
                            }
                        }

                        translate(left = centerX, top = centerY) {
                            scale(
                                scaleX = bodyScale,
                                scaleY = bodyScale,
                                pivot = Offset.Zero,
                            ) {
                                drawCircle(
                                    brush = emblemBodyBrush,
                                    radius = parabolicCanonicalUnitRadius,
                                    center = Offset.Zero,
                                    alpha = emblemAlpha,
                                )

                                val effectiveGlowAlpha = scratchMetrics.glowOpacity * emblemAlpha
                                if (effectiveGlowAlpha > 0.004f) {
                                    val glowOffsetLocalY = (-0.14f + 0.14f * scratchMetrics.glowLift) *
                                        (parabolicCanonicalUnitRadius * 2f)
                                    clipPath(unitCircleClipPath) {
                                        translate(left = 0f, top = glowOffsetLocalY) {
                                            drawCircle(
                                                brush = emblemGlowBrush,
                                                radius = emblemGlowLocalRadius,
                                                center = Offset.Zero,
                                                alpha = effectiveGlowAlpha,
                                            )
                                        }
                                    }
                                }
                            }

                            if (cachedEmblemRimRadiusPx != radius) {
                                shaderMatrix.setScale(1f, radius)
                                emblemOuterRimShader.setLocalMatrix(shaderMatrix)
                                cachedEmblemRimRadiusPx = radius
                            }
                            drawCircle(
                                brush = emblemOuterRimBrush,
                                radius = radius - outerRimStroke.width * 0.5f,
                                center = Offset.Zero,
                                alpha = emblemAlpha,
                                style = outerRimStroke,
                            )
                        }
                    }
                }
            },
    )
}
