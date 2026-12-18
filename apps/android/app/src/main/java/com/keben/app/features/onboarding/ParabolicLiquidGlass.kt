package com.keben.app.features.onboarding

import android.graphics.LinearGradient as AndroidLinearGradient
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
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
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
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sqrt

private const val parabolicMorphStartProgress = 0.04f
private const val parabolicMorphEndProgress = 0.84f
private const val parabolicOceanFadeStartProgress = 0.04f
private const val parabolicOceanFadeEndProgress = 0.64f
private const val parabolicBevelMinDp = 8f
private const val parabolicBevelMaxDp = 50f
private const val parabolicRefractionMinDp = 12f
private const val parabolicRefractionMaxDp = 82f
private const val parabolicBaseAberrMinDp = 4f
private const val parabolicBaseAberrMaxDp = 7f
private const val parabolicPullAberrMinDp = 16f
private const val parabolicPullAberrMaxDp = 23f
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
private const val uniformSlotWaveGeom = 6
private const val uniformSlotCircleGeom = 7
private const val uniformSlotMorphGeom = 8
private const val uniformSlotShadowGeom = 9
private const val uniformSlotLensGeom = 10
private const val uniformSlotOpticsGeom = 11
private const val uniformSlotAberrGeom = 12
private const val uniformSlotRimGeom = 13
private const val uniformSlotGlowGeom = 14
private const val uniformSlotThemeShadowAndContact = 15
private const val uniformSlotThemeWhiteAndKeyFill = 16
private const val uniformSlotThemeMidBlueAndSheen = 17
private const val uniformSlotThemeDeltaBlue = 18
private const val uniformSlotGlowTint = 19
private const val uniformSlotBlendStyle = 20
private const val uniformSlotClearFaceCoeff = 21
private const val uniformSlotClearFaceBias = 22
private const val uniformSlotOceanCrestStyle = 23
private const val uniformSlotOceanDeltaStyle = 24

private val parabolicLiquidGlassAgslSource = """
    uniform shader backdrop;
    uniform float4 viewportMetrics;
    uniform float4 densityMetrics;
    uniform float4 domeBounds;
    uniform float4 parabolaOrigin;
    uniform float4 parabolaSolver;
    uniform float4 parabolaGate;
    uniform float4 waveGeom;
    uniform float4 circleGeom;
    uniform float4 morphGeom;
    uniform float4 shadowGeom;
    uniform float4 lensGeom;
    uniform float4 opticsGeom;
    uniform float4 aberrGeom;
    uniform float4 rimGeom;
    uniform float4 glowGeom;
    uniform half4 themeShadowAndContact;
    uniform half4 themeWhiteAndKeyFill;
    uniform half4 themeMidBlueAndSheen;
    uniform half4 themeDeltaBlue;
    uniform half4 glowTint;
    uniform half4 blendStyle;
    uniform half4 clearFaceCoeff;
    uniform half4 clearFaceBias;
    uniform half4 oceanCrestStyle;
    uniform half4 oceanDeltaStyle;

    half saturateHalf(half value) {
        return clamp(value, half(0.0), half(1.0));
    }

    half smoothCubicHalf(half value) {
        return value * value * (half(3.0) - half(2.0) * value);
    }

    half appleShadowProfile(float normalizedDistance) {
        half clampedDist = half(clamp(normalizedDistance, -2.0, 2.0));
        half distSq = clampedDist * clampedDist;
        half poly = ((half(0.002954483) * distSq - half(0.034454346)) * distSq + half(0.16821289)) * distSq - half(0.56054688);
        return saturateHalf(poly * clampedDist + half(0.5));
    }

    float solveParabolaRoot(float yNorm, float qTerm) {
        float pTerm = yNorm * parabolaSolver.y - parabolaSolver.z;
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

    float sdNormalizedParabolaFromRoot(float xAbs, float yNorm, float parabolaRoot) {
        float kNorm = parabolaSolver.x;
        float2 curveDelta = float2(xAbs - parabolaRoot, yNorm - kNorm * parabolaRoot * parabolaRoot);
        float dist = length(curveDelta);
        return yNorm > kNorm * xAbs * xAbs ? -dist : dist;
    }

    float2 clampSampleCoord(float2 coord) {
        return clamp(coord, float2(0.5), viewportMetrics.xy);
    }

    half3 sampleAppleBlur(half3 centerRgb, float2 baseCoord, bool useReduced) {
        float2 clampedBase = clampSampleCoord(baseCoord);
        float inner = lensGeom.w;
        float outer = opticsGeom.w;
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

    half3 sampleAppleSpectralAberration(float2 centerPx, float2 stepPx) {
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

    half3 applyAppleClearFace(half3 rgb) {
        half luma = dot(rgb, half3(0.2126, 0.7152, 0.0722));
        if (clearFaceCoeff.w > half(0.5)) {
            half compress = half(1.0) - luma * clearFaceCoeff.x;
            half chromaScale = clearFaceCoeff.z * compress * (half(1.30) - half(0.30) * compress);
            return clamp(
                clearFaceBias.rgb + half3(clearFaceCoeff.y * compress * luma) + (rgb - half3(luma)) * chromaScale,
                half3(0.0),
                half3(1.0)
            );
        }
        return clamp(
            rgb * clearFaceCoeff.x + half3(luma * clearFaceCoeff.y + clearFaceCoeff.z),
            half3(0.0),
            half3(1.0)
        );
    }

    half4 main(float2 fragCoord) {
        if (fragCoord.y < domeBounds.y || fragCoord.y > domeBounds.w ||
            fragCoord.x < domeBounds.x || fragCoord.x > domeBounds.z) {
            return backdrop.eval(fragCoord);
        }

        float morph = morphGeom.x;
        float shadowCutoff = shadowGeom.x;
        float sd = 0.0;
        float2 circleDelta = float2(0.0);
        float circleDist = 0.0;
        float sdCircle = 0.0;
        float sdBottom = 0.0;
        float smaxWeight = 1.0;
        float uNorm = 0.0;
        float pNormY = 0.0;
        float xAbs = 0.0;
        float qTerm = 0.0;
        float paraRoot = 0.0;
        float waveShiftPx = 0.0;
        float uClamped = 0.0;
        float waveDistU = 0.0;
        float waveEnvelope = 0.0;
        float waveCosPhase = 0.0;
        float wavePhase = 0.0;
        bool hasRipple = false;
        bool waveActive = waveGeom.w > 0.5;

        if (morph >= 0.999) {
            circleDelta = fragCoord - circleGeom.xy;
            float distSq = dot(circleDelta, circleDelta);
            if (distSq > circleGeom.w) {
                return backdrop.eval(fragCoord);
            }
            circleDist = sqrt(distSq);
            sd = circleDist - circleGeom.z;
        } else {
            float deltaX = fragCoord.x - parabolaOrigin.x;
            float apexLowerBound = parabolaGate.x - fragCoord.y;

            if (morph <= 0.001) {
                if (apexLowerBound > shadowCutoff) {
                    return backdrop.eval(fragCoord);
                }
                float deltaXSq = deltaX * deltaX;
                float tangentVal = parabolaGate.y * deltaXSq + apexLowerBound;
                if (tangentVal > 0.0 && tangentVal * tangentVal > shadowGeom.y * (1.0 + parabolaGate.z * deltaXSq)) {
                    return backdrop.eval(fragCoord);
                }
            } else {
                circleDelta = fragCoord - circleGeom.xy;
                circleDist = length(circleDelta);
                sdCircle = circleDist - circleGeom.z;
                float paraThreshold = (shadowCutoff - morph * sdCircle) * morphGeom.y;
                sdBottom = fragCoord.y - morphGeom.z;
                if (max(apexLowerBound, sdBottom) > paraThreshold) {
                    return backdrop.eval(fragCoord);
                }
                float deltaXSq = deltaX * deltaX;
                float tangentVal = parabolaGate.y * deltaXSq + apexLowerBound;
                if (tangentVal > 0.0) {
                    if (paraThreshold <= 0.0 ||
                        tangentVal * tangentVal > paraThreshold * paraThreshold * (1.0 + parabolaGate.z * deltaXSq)) {
                        return backdrop.eval(fragCoord);
                    }
                }
            }

            uNorm = deltaX * parabolaOrigin.w;
            if (waveActive) {
                uClamped = clamp(uNorm, -1.25, 1.25);
                float crest = waveGeom.x * (1.0 - 0.22 * uClamped * uClamped);
                if (abs(waveGeom.y) > 0.001) {
                    hasRipple = true;
                    waveDistU = uClamped - waveGeom.z;
                    waveEnvelope = exp(-1.45 * waveDistU * waveDistU);
                    wavePhase = 6.5973446 * waveDistU;
                    waveCosPhase = cos(wavePhase);
                    waveShiftPx = crest + waveGeom.y * waveCosPhase * waveEnvelope;
                } else {
                    waveShiftPx = crest;
                }
            }

            pNormY = (fragCoord.y - parabolaOrigin.y - waveShiftPx) * parabolaOrigin.w;
            xAbs = abs(uNorm);
            qTerm = xAbs * parabolaSolver.w;
            paraRoot = solveParabolaRoot(pNormY, qTerm);
            float sdPara = sdNormalizedParabolaFromRoot(xAbs, pNormY, paraRoot) * parabolaOrigin.z;

            if (morph <= 0.001) {
                sd = sdPara;
            } else {
                float invSafeBottomK = 1.0 / morphGeom.w;
                smaxWeight = clamp(0.5 - 0.5 * (sdBottom - sdPara) * invSafeBottomK, 0.0, 1.0);
                float closedPara = mix(sdBottom, sdPara, smaxWeight) + morphGeom.w * smaxWeight * (1.0 - smaxWeight);
                sd = mix(closedPara, sdCircle, morph);
            }
        }

        half4 rawBackdrop = backdrop.eval(fragCoord);
        if (sd > shadowCutoff) {
            return rawBackdrop;
        }

        float coverage = clamp(0.5 - sd * viewportMetrics.z, 0.0, 1.0);

        half3 backdropRgb = rawBackdrop.rgb;
        if (coverage < 1.0) {
            float shiftedSd;
            if (morph >= 0.999) {
                shiftedSd = length(float2(circleDelta.x, circleDelta.y - shadowGeom.w)) - circleGeom.z;
            } else {
                float shiftedPNormY = pNormY - shadowGeom.w * parabolaOrigin.w;
                float shiftedRoot = solveParabolaRoot(shiftedPNormY, qTerm);
                float shiftedPara = sdNormalizedParabolaFromRoot(xAbs, shiftedPNormY, shiftedRoot) * parabolaOrigin.z;
                if (morph <= 0.001) {
                    shiftedSd = shiftedPara;
                } else {
                    float shiftedBottom = sdBottom - shadowGeom.w;
                    float invSafeBottomK = 1.0 / morphGeom.w;
                    float shiftedWeight = clamp(0.5 - 0.5 * (shiftedBottom - shiftedPara) * invSafeBottomK, 0.0, 1.0);
                    float shiftedClosed = mix(shiftedBottom, shiftedPara, shiftedWeight)
                        + morphGeom.w * shiftedWeight * (1.0 - shiftedWeight);
                    float shiftedCircle = length(float2(circleDelta.x, circleDelta.y - shadowGeom.w)) - circleGeom.z;
                    shiftedSd = mix(shiftedClosed, shiftedCircle, morph);
                }
            }
            half dropProfile = appleShadowProfile(shiftedSd * shadowGeom.z);
            half contactAo = sd < densityMetrics.y
                ? half(exp2(max(sd, 0.0) * densityMetrics.z))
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

        float inward = max(-sd, 0.0);
        float2 outward2D = float2(0.0, -1.0);
        if (inward < aberrGeom.w) {
            if (morph >= 0.999) {
                outward2D = circleDist > 1e-6 ? (circleDelta / circleDist) : float2(0.0, -1.0);
            } else {
                float slope = 2.0 * parabolaSolver.x * sign(uNorm) * paraRoot;
                float2 gradNorm = float2(slope, -1.0) * inversesqrt(1.0 + slope * slope);
                float waveSlope = 0.0;
                if (waveActive && abs(uNorm) < 1.25) {
                    float dWaveDu = -0.44 * waveGeom.x * uClamped;
                    if (hasRipple) {
                        dWaveDu -= waveGeom.y * waveEnvelope * (6.5973446 * sin(wavePhase) + 2.9 * waveDistU * waveCosPhase);
                    }
                    waveSlope = dWaveDu * parabolaOrigin.w;
                }
                float2 gradPara = float2(gradNorm.x - gradNorm.y * waveSlope, gradNorm.y);
                float2 grad;
                if (morph <= 0.001) {
                    grad = gradPara;
                } else {
                    float2 gradClosed = mix(float2(0.0, 1.0), gradPara, smaxWeight);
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
            innerCoord += circleDelta * lensGeom.x;
        } else {
            float localApexY = parabolaOrigin.y + waveShiftPx;
            verticalT = clamp((fragCoord.y - localApexY) * parabolaGate.w, 0.0, 1.0);
            innerCoord += float2(
                clamp(uNorm, -1.0, 1.0) * lensGeom.y,
                (1.0 - verticalT) * lensGeom.z
            );
            if (morph > 0.001) {
                innerCoord += circleDelta * lensGeom.x;
            }
        }

        if (inward < opticsGeom.x) {
            float dispRatio = inward * opticsGeom.y;
            float innerDisp = opticsGeom.z - opticsGeom.z * sqrt(max(0.0, (2.0 - dispRatio) * dispRatio));
            innerCoord -= outward2D * innerDisp;
        }

        float aberrProfile = 0.0;
        if (aberrGeom.x > 0.05 && inward < aberrGeom.z) {
            float aberrRatio = inward * aberrGeom.y;
            aberrProfile = 1.0 - sqrt(max(0.0, (2.0 - aberrRatio) * aberrRatio));
        }

        half3 innerRgb;
        if (aberrProfile > 0.015) {
            innerRgb = sampleAppleSpectralAberration(innerCoord, outward2D * (aberrGeom.x * aberrProfile));
            if (blendStyle.w > half(0.0)) {
                half aberrLuma = dot(innerRgb, half3(0.2126, 0.7152, 0.0722));
                half chromaDelta = blendStyle.w * half(aberrProfile);
                innerRgb = clamp(
                    innerRgb + (innerRgb - half3(aberrLuma)) * chromaDelta,
                    half3(0.0),
                    half3(1.0)
                );
            }
        } else {
            innerRgb = backdrop.eval(clampSampleCoord(innerCoord)).rgb;
        }

        half blurMixRatio = half(clamp(inward * opticsGeom.y * 0.83333333 - 0.375, 0.0, 1.0));
        half baseBlurMix = smoothCubicHalf(blurMixRatio) * blendStyle.y;
        half wideMix = blendStyle.z;

        bool oceanActive = clearFaceBias.w > half(0.0);
        half3 oceanTransmitMul = half3(1.0);
        half whiteLusterAlpha = half(0.0);
        half blueAlpha = half(0.0);
        half deepRamp = half(0.0);
        bool useReducedBlur = false;

        if (oceanActive) {
            half rimInsetMask = smoothCubicHalf(half(clamp(inward * densityMetrics.x, 0.0, 1.0)));
            half blueRamp = smoothCubicHalf(half(clamp(verticalT * 1.72413793 - 0.41379310, 0.0, 1.0))) * rimInsetMask;
            deepRamp = smoothCubicHalf(half(clamp(verticalT * 2.0 - 0.96, 0.0, 1.0)));
            half transmitRatio = smoothCubicHalf(half(clamp(verticalT * 1.66666667 - 0.30, 0.0, 1.0)));
            oceanTransmitMul = oceanCrestStyle.rgb + oceanDeltaStyle.rgb * transmitRatio;

            half crestLuster = half(1.0) - smoothCubicHalf(half(clamp(verticalT * 2.08333333, 0.0, 1.0)));
            half whiteRise = smoothCubicHalf(half(clamp(verticalT * 3.125 - 0.0625, 0.0, 1.0)));
            half whiteFall = half(1.0) - smoothCubicHalf(half(clamp(verticalT * 2.5 - 0.8, 0.0, 1.0)));
            whiteLusterAlpha = crestLuster * oceanCrestStyle.w + (whiteRise * whiteFall) * oceanDeltaStyle.w;
            blueAlpha = blueRamp * clearFaceBias.w;

            float attenuationBlue = float((half(1.0) - blueAlpha) * (half(1.0) - whiteLusterAlpha) * oceanTransmitMul.b);
            float effectiveWideWeight = attenuationBlue * float((half(1.0) - wideMix) * baseBlurMix + wideMix);
            useReducedBlur = inward >= viewportMetrics.w && effectiveWideWeight <= 0.00663;
        }

        half3 wideFill = sampleAppleBlur(rawBackdrop.rgb, fragCoord, useReducedBlur);
        innerRgb = mix(innerRgb, wideFill, baseBlurMix);

        half3 glassBodyRgb = applyAppleClearFace(innerRgb);
        glassBodyRgb = mix(glassBodyRgb, applyAppleClearFace(wideFill), wideMix);

        if (oceanActive) {
            half3 refractedCrystal = glassBodyRgb * oceanTransmitMul;
            half3 crystalToWhite = mix(refractedCrystal, themeWhiteAndKeyFill.rgb, whiteLusterAlpha);
            half3 siriBlue = themeMidBlueAndSheen.rgb + themeDeltaBlue.rgb * deepRamp;
            glassBodyRgb = mix(crystalToWhite, siriBlue, blueAlpha);
        }

        if (glowGeom.w > 0.0) {
            float2 glowDelta = (fragCoord - glowGeom.xy) * glowGeom.z;
            float glowDistSq = dot(glowDelta, glowDelta);
            if (glowDistSq < 1.0) {
                half glowRatio = half(clamp((sqrt(glowDistSq) - 0.15) * 1.17647059, 0.0, 1.0));
                half glowAlpha = (half(1.0) - smoothCubicHalf(glowRatio)) * half(glowGeom.w);
                glassBodyRgb = mix(glassBodyRgb, glowTint.rgb, glowAlpha);
            }
        }

        float absOutY = abs(outward2D.y);
        if (inward < rimGeom.w && absOutY > 0.17364818) {
            float sharpEdge = 0.0;
            if (inward < densityMetrics.w) {
                float sharpRatio = inward * rimGeom.x;
                float sharpFade = 1.0 - sharpRatio * sharpRatio * (3.0 - 2.0 * sharpRatio);
                sharpFade *= sharpFade;
                float sharpRaw = sharpFade * min((absOutY - 0.17364818) * 1.21014063, 1.0);
                sharpEdge = sharpRaw / (1.65 - 0.65 * sharpRaw);
            }
            float diffuseEdge = 0.0;
            if (inward < rimGeom.y && absOutY > 0.5591929) {
                float diffRatio = 1.0 - inward * rimGeom.z;
                float diffFade = diffRatio * diffRatio * diffRatio;
                float diffRaw = diffFade * min((absOutY - 0.5591929) * 2.26856600, 1.0);
                diffuseEdge = diffRaw / (2.8 - 1.8 * diffRaw);
            }
            half highlightFactor = saturateHalf(half(sharpEdge * 0.72 + diffuseEdge * 0.48)) * themeWhiteAndKeyFill.w;
            glassBodyRgb = clamp(
                glassBodyRgb * (half3(1.0) + highlightFactor * (half3(3.0) - half(2.0) * glassBodyRgb)),
                half3(0.0),
                half3(1.0)
            );
            half edgeSheen = min(
                half(sharpEdge) * themeMidBlueAndSheen.w + half(diffuseEdge) * half(0.22),
                half(0.92)
            );
            glassBodyRgb = mix(glassBodyRgb, half3(0.95, 0.985, 1.0), edgeSheen);
        }

        half3 composedRgb = mix(backdropRgb, glassBodyRgb * rawBackdrop.a, half(coverage));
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
    val oceanWeight: Float,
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
    var oceanWeight: Float = 0f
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
        oceanWeight = oceanWeight,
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
    uNorm: Float,
    apexBouncePx: Float,
    ripplePx: Float,
    waveCenterNorm: Float,
    waveAttenuation: Float,
): Float {
    if (waveAttenuation <= 0.001f || (abs(apexBouncePx) + abs(ripplePx)) <= 0.01f) {
        return 0f
    }
    val uClamped = uNorm.coerceIn(-1.25f, 1.25f)
    val crest = apexBouncePx * max(0f, 1f - parabolicApexArchAttenuation * uClamped * uClamped)
    val capillary = if (abs(ripplePx) > 0.001f) {
        val distU = uClamped - waveCenterNorm
        val envelope = exp(-parabolicCapillaryWaveEnvelope * distU * distU)
        ripplePx * cos(parabolicCapillaryWaveFrequency * distU) * envelope
    } else {
        0f
    }
    return (crest + capillary) * waveAttenuation
}

private fun evaluateEffectiveParabolicWaveShiftPx(
    uNorm: Float,
    effApexPx: Float,
    effRipplePx: Float,
    waveCenterNorm: Float,
    hasNonZeroRipple: Boolean,
): Float {
    val uClamped = uNorm.coerceIn(-1.25f, 1.25f)
    var shift = effApexPx * (1f - parabolicApexArchAttenuation * uClamped * uClamped)
    if (hasNonZeroRipple) {
        val distU = uClamped - waveCenterNorm
        shift += effRipplePx * cos(parabolicCapillaryWaveFrequency * distU) *
            exp(-parabolicCapillaryWaveEnvelope * distU * distU)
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
    frame: OrbFrame,
    isHighContrast: Boolean,
    target: MutableParabolicDomeMetrics,
) {
    val progress = frame.progress.coerceIn(0f, 1f)
    val morph = parabolicSmootherStep(parabolicMorphStartProgress, parabolicMorphEndProgress, progress)
    val oceanWeight = 1f - parabolicSmootherStep(parabolicOceanFadeStartProgress, parabolicOceanFadeEndProgress, progress)

    val safeDensity = max(densityPx, 0.5f)
    val widthPx = max(viewportWidthDp * safeDensity, 1f)
    val heightPx = max(viewportHeightDp * safeDensity, 1f)
    val offsetXPx = frame.offsetXDp * safeDensity
    val offsetYPx = frame.offsetYDp * safeDensity

    val stage1ApexDp = orbTopYDp(viewportHeightDp, spanDp, 0f)
    val currentBaseYDp = orbBaseYDp(viewportHeightDp, progress)
    val currentRadiusDp = max(orbRadiusDp(spanDp, progress), 22f)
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
    val stage1BaseAberrPx = min(
        max(effectiveSizePx * 0.030f, parabolicBaseAberrMinDp * safeDensity),
        parabolicBaseAberrMaxDp * safeDensity,
    ) * stage1RestWeight
    val pullMaxAberrPx = min(
        max(effectiveSizePx * 0.105f, parabolicPullAberrMinDp * safeDensity),
        parabolicPullAberrMaxDp * safeDensity,
    ) * aberrationBoost
    val aberrationPx = max(stage1BaseAberrPx, pullMaxAberrPx)

    val glowOpacity = (if (isHighContrast) frame.charge * 0.35f else frame.charge).coerceIn(0f, 1f)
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
    target.oceanWeight = oceanWeight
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
    frame: OrbFrame,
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
private object ParabolicLiquidGlassShaderCache {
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
            val compiled = RuntimeShader(parabolicLiquidGlassAgslSource)
            hasVerifiedCompilation = true
            if (spareShader == null) {
                spareShader = compiled
            }
            true
        } catch (_: RuntimeException) {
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
            val compiled = RuntimeShader(parabolicLiquidGlassAgslSource)
            hasVerifiedCompilation = true
            compiled
        } catch (_: RuntimeException) {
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
private class ParabolicLiquidGlassEffectCache(
    val runtimeShader: RuntimeShader,
) {
    private val scratchMetrics = MutableParabolicDomeMetrics()
    private val uniformCache = FloatArray(parabolicUniformSlotCount * 4)
    private var boundUniformMask: Int = 0
    private var cachedEffect: RenderEffect? = null
    private var hasCachedInputs: Boolean = false

    private var lastLayerWidthPx: Float = 0f
    private var lastLayerHeightPx: Float = 0f
    private var lastViewportWidthDp: Float = 0f
    private var lastViewportHeightDp: Float = 0f
    private var lastSpanDp: Float = 0f
    private var lastDensityPx: Float = 0f
    private var lastIsDark: Boolean = false
    private var lastIsHighContrast: Boolean = false
    private var lastGlowColorBits: Long = 0L
    private var lastFrameProgress: Float = 0f
    private var lastFrameCharge: Float = 0f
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
        frame: OrbFrame,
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
            lastFrameCharge == frame.charge &&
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
        val oceanWeight = scratchMetrics.oceanWeight
        val isPureCircle = morph >= 0.999f
        val isPureParabola = morph <= 0.001f

        val clampMaxX = max(layerWidthPx - 0.5f, 0.5f)
        val clampMaxY = max(layerHeightPx - 0.5f, 0.5f)
        val invAaWidth = 1f / max(1f, safeDensity * 0.48f)
        val eightDensity = 8f * safeDensity
        val invEightDensity = 1f / eightDensity
        val contactAoMaxSd = 14f * safeDensity
        val contactAoExp2Scale = parabolicContactAoExp2Constant / safeDensity
        val sharpHeightPx = (if (isHighContrast) 2.4f else 1.9f) * safeDensity
        val invSharpHeightPx = 1f / sharpHeightPx

        val shadowRadius = max((11f + 10f * morph) * safeDensity, 1f)
        val shadowOffsetY = (-1.5f + 9.5f * morph) * safeDensity
        val shadowCutoff = shadowRadius * 1.88f + abs(shadowOffsetY)
        val shadowCutoffSq = shadowCutoff * shadowCutoff
        val invShadowRadius = 1f / shadowRadius

        val halfWidth = max(scratchMetrics.parabolaHalfWidthPx, 1f)
        val invHalfWidth = 1f / halfWidth
        val domeHeight = max(scratchMetrics.parabolaDomeHeightPx, 1f)
        val invDomeHeight = 1f / domeHeight
        val kNorm = domeHeight * invHalfWidth
        val inverseK = 1f / max(kNorm, 0.0001f)
        val ikThird = inverseK * 0.33333334f
        val sixthIkSq = inverseK * inverseK * 0.16666667f
        val qScale = 0.25f * inverseK * inverseK
        val kPx = domeHeight * invHalfWidth * invHalfWidth
        val fourKPxSq = 4f * kPx * kPx

        val waveActive = !isPureCircle &&
            scratchMetrics.waveAttenuation > 0.001f &&
            (abs(scratchMetrics.apexBouncePx) + abs(scratchMetrics.ripplePx)) > 0.01f
        val effApexPx = if (waveActive) scratchMetrics.apexBouncePx * scratchMetrics.waveAttenuation else 0f
        val effRipplePx = if (waveActive) scratchMetrics.ripplePx * scratchMetrics.waveAttenuation else 0f
        val effWaveCenterNorm = if (waveActive && abs(effRipplePx) > 0.001f) scratchMetrics.waveCenterNorm else 0f
        val waveShiftMinPx = if (waveActive) {
            (if (effApexPx >= 0f) effApexPx * 0.65625f else effApexPx) - abs(effRipplePx)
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
            val spanX = sqrt(depthAtBottom / max(kPx, 1e-12f)) + shadowCutoff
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
            val tangentX = max(sqrt(depthAtMaxY / max(kPx, 1e-12f)), halfWidth * 0.25f)
            val tangentSlope = 2f * kPx * tangentX
            val tangentNormalX = tangentSlope / sqrt(1f + tangentSlope * tangentSlope)
            val paraWeightX = oneMinusMorph * tangentNormalX
            val combinedWeightX = paraWeightX + morph
            val minX = (
                paraWeightX * (scratchMetrics.parabolaCenterXPx - tangentX) +
                    morph * (scratchMetrics.circleCenterXPx - scratchMetrics.circleRadiusPx) -
                    shadowCutoff
                ) / combinedWeightX
            val maxX = (
                paraWeightX * (scratchMetrics.parabolaCenterXPx + tangentX) +
                    morph * (scratchMetrics.circleCenterXPx + scratchMetrics.circleRadiusPx) +
                    shadowCutoff
                ) / combinedWeightX
            boundsMinX = minX - 2f
            boundsMinY = minY - 2f
            boundsMaxX = maxX + 2f
            boundsMaxY = maxY + 2f
        }

        val innerHeightPx = max(scratchMetrics.bevelPx, 4f)
        val invInnerHeightPx = 1f / innerHeightPx
        val innerAmountPx = max(scratchMetrics.thicknessPx, 1f)

        val blurStepPx = (1.6f + 0.6f * morph) * safeDensity
        val blurInnerPx = blurStepPx * 1.960085f
        val blurOuterPx = blurStepPx * 3.920676f

        val circleLensFactor = if (isPureParabola) 0f else -0.07f * morph
        val paraLensXScale = if (isPureCircle) 0f else -16f * safeDensity * (1f - morph)
        val paraLensYScale = if (isPureCircle) 0f else 18f * safeDensity * (1f - morph)

        val rawAberrationPx = max(scratchMetrics.aberrationPx, 0f)
        val clampedAberrationBoost = scratchMetrics.aberrationBoost.coerceIn(0f, 1f)
        val aberrationActive = rawAberrationPx > 0.05f
        val effectiveAberrationPx = if (aberrationActive) rawAberrationPx else 0f
        val aberrHeightPx = max(innerHeightPx * (0.85f + 0.40f * clampedAberrationBoost), 16f * safeDensity)
        val invAberrHeightPx = if (aberrationActive) 1f / aberrHeightPx else 0f
        val aberrCutoffPx = if (aberrationActive) aberrHeightPx * 0.82744566f else 0f
        val aberrChromaScale = if (aberrationActive && clampedAberrationBoost > 0.01f) {
            0.36f * clampedAberrationBoost
        } else {
            0f
        }

        val diffHeightPx = max(min(innerHeightPx * 0.42f, 11f * safeDensity), 1f)
        val invDiffHeightPx = 1f / diffHeightPx
        val rimMaxHeightPx = max(sharpHeightPx, diffHeightPx)
        val outwardCutoffPx = max(innerHeightPx, max(aberrCutoffPx, rimMaxHeightPx))

        val glowActive = scratchMetrics.glowOpacity > 0.001f && morph > 0.12f
        val glowCenterXPx = if (glowActive) scratchMetrics.circleCenterXPx else 0f
        val glowCenterYPx = if (glowActive) {
            scratchMetrics.circleCenterYPx + (-0.14f + 0.14f * scratchMetrics.glowLift) * (scratchMetrics.circleRadiusPx * 2f)
        } else {
            0f
        }
        val invGlowRadius = if (glowActive) 1f / max(scratchMetrics.circleRadiusPx * 1.04f, 1f) else 0f
        val glowScale = if (glowActive) {
            scratchMetrics.glowOpacity * orbSmoothStep(0.12f, 0.55f, morph) * 0.34f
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

        val clearCoeff0: Float
        val clearCoeff1: Float
        val clearCoeff2: Float
        val clearDarkFlag: Float
        val clearBiasR: Float
        val clearBiasG: Float
        val clearBiasB: Float
        if (isDark) {
            val maxLumaComp = 0.22f + 0.12f * morph
            val veil = 0.04f + ((if (isHighContrast) 0.14f else 0.08f) - 0.04f) * morph
            val oneMinusVeil = 1f - veil
            clearCoeff0 = maxLumaComp
            clearCoeff1 = oneMinusVeil * 1.045f
            clearCoeff2 = oneMinusVeil * 1.32f
            clearDarkFlag = 1f
            clearBiasR = oneMinusVeil * 0.055f + veil * 0.10f
            clearBiasG = oneMinusVeil * 0.055f + veil * 0.22f
            clearBiasB = oneMinusVeil * 0.055f + veil * 0.38f
        } else {
            val lumaFloor = 0.04f + 0.06f * morph
            val whiteVeil = 0.04f + ((if (isHighContrast) 0.18f else 0.10f) - 0.04f) * morph
            val oneMinusVeil = 1f - whiteVeil
            clearCoeff0 = oneMinusVeil * 1.28f
            clearCoeff1 = oneMinusVeil * (-0.24f - lumaFloor)
            clearCoeff2 = oneMinusVeil * lumaFloor + whiteVeil
            clearDarkFlag = 0f
            clearBiasR = 0f
            clearBiasG = 0f
            clearBiasB = 0f
        }

        val oceanActive = !isPureCircle && oceanWeight > 0.001f
        val oceanBlueOpacityWeight = if (oceanActive) {
            (if (isHighContrast) 0.94f else 0.90f) * oceanWeight
        } else {
            0f
        }
        val oceanCrestMulR: Float
        val oceanCrestMulG: Float
        val oceanCrestMulB: Float
        val oceanCrestLusterWeight: Float
        val oceanDeltaMulR: Float
        val oceanDeltaMulG: Float
        val oceanDeltaMulB: Float
        val oceanBandLusterWeight: Float
        if (oceanActive) {
            val crestR = if (isDark) 0.90f else 0.92f
            val crestG = if (isDark) 0.96f else 0.97f
            val crestB = 1f
            val deepR = if (isDark) 0.18f else 0.22f
            val deepG = if (isDark) 0.46f else 0.50f
            val deepB = if (isDark) 0.90f else 0.92f
            oceanCrestMulR = 1f + oceanWeight * (crestR - 1f)
            oceanCrestMulG = 1f + oceanWeight * (crestG - 1f)
            oceanCrestMulB = 1f + oceanWeight * (crestB - 1f)
            oceanDeltaMulR = oceanWeight * (deepR - crestR)
            oceanDeltaMulG = oceanWeight * (deepG - crestG)
            oceanDeltaMulB = oceanWeight * (deepB - crestB)
            oceanCrestLusterWeight = (if (isDark) 0.24f else 0.34f) * oceanWeight
            oceanBandLusterWeight = (if (isDark) 0.26f else 0.32f) * oceanWeight
        } else {
            oceanCrestMulR = 0f
            oceanCrestMulG = 0f
            oceanCrestMulB = 0f
            oceanCrestLusterWeight = 0f
            oceanDeltaMulR = 0f
            oceanDeltaMulG = 0f
            oceanDeltaMulB = 0f
            oceanBandLusterWeight = 0f
        }

        var anyUniformDirty = false
        if (setUniformIfChanged(uniformSlotViewportMetrics, "viewportMetrics", clampMaxX, clampMaxY, invAaWidth, eightDensity)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotDensityMetrics, "densityMetrics", invEightDensity, contactAoMaxSd, contactAoExp2Scale, sharpHeightPx)) {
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
                if (isPureCircle) 0f else invHalfWidth,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotParabolaSolver,
                "parabolaSolver",
                if (isPureCircle) 0f else kNorm,
                if (isPureCircle) 0f else ikThird,
                if (isPureCircle) 0f else sixthIkSq,
                if (isPureCircle) 0f else qScale,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotParabolaGate,
                "parabolaGate",
                if (isPureCircle) 0f else yApexMinPx,
                if (isPureCircle) 0f else kPx,
                if (isPureCircle) 0f else fourKPxSq,
                if (isPureCircle) 0f else invDomeHeight,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(
                uniformSlotWaveGeom,
                "waveGeom",
                effApexPx,
                effRipplePx,
                effWaveCenterNorm,
                if (waveActive) 1f else 0f,
            )
        ) {
            anyUniformDirty = true
        }
        val maxCircleRadius = scratchMetrics.circleRadiusPx + shadowCutoff
        if (setUniformIfChanged(
                uniformSlotCircleGeom,
                "circleGeom",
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
                uniformSlotMorphGeom,
                "morphGeom",
                morph,
                if (isMidMorph) 1f / (1f - morph) else 0f,
                if (isMidMorph) scratchMetrics.bottomPlaneYPx else 0f,
                if (isMidMorph) max(scratchMetrics.bottomRoundRadiusPx, 0.001f) else 1f,
            )
        ) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotShadowGeom, "shadowGeom", shadowCutoff, shadowCutoffSq, invShadowRadius, shadowOffsetY)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotLensGeom, "lensGeom", circleLensFactor, paraLensXScale, paraLensYScale, blurInnerPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotOpticsGeom, "opticsGeom", innerHeightPx, invInnerHeightPx, innerAmountPx, blurOuterPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotAberrGeom, "aberrGeom", effectiveAberrationPx, invAberrHeightPx, aberrCutoffPx, outwardCutoffPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotRimGeom, "rimGeom", invSharpHeightPx, diffHeightPx, invDiffHeightPx, rimMaxHeightPx)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotGlowGeom, "glowGeom", glowCenterXPx, glowCenterYPx, invGlowRadius, glowScale)) {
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
                uniformSlotThemeMidBlueAndSheen,
                "themeMidBlueAndSheen",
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
        if (setUniformIfChanged(uniformSlotBlendStyle, "blendStyle", dropOpacity, baseBlurMaxWeight, wideMix, aberrChromaScale)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotClearFaceCoeff, "clearFaceCoeff", clearCoeff0, clearCoeff1, clearCoeff2, clearDarkFlag)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotClearFaceBias, "clearFaceBias", clearBiasR, clearBiasG, clearBiasB, oceanBlueOpacityWeight)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotOceanCrestStyle, "oceanCrestStyle", oceanCrestMulR, oceanCrestMulG, oceanCrestMulB, oceanCrestLusterWeight)) {
            anyUniformDirty = true
        }
        if (setUniformIfChanged(uniformSlotOceanDeltaStyle, "oceanDeltaStyle", oceanDeltaMulR, oceanDeltaMulG, oceanDeltaMulB, oceanBandLusterWeight)) {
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
        lastFrameCharge = frame.charge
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
internal fun rememberCanUseParabolicLiquidGlassShader(): Boolean {
    if (LocalInspectionMode.current || Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
        return false
    }
    val hostView = LocalView.current
    if (hostView.isAttachedToWindow && !hostView.isHardwareAccelerated) {
        return false
    }
    return remember {
        canCompileParabolicLiquidGlassShaderApi33()
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private fun canCompileParabolicLiquidGlassShaderApi33(): Boolean {
    return ParabolicLiquidGlassShaderCache.canCompile()
}

@Composable
internal fun Modifier.parabolicLiquidGlassBackdropEffect(
    enabled: Boolean,
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    isDark: Boolean,
    isHighContrast: Boolean,
    glowColor: Color,
    orbFrameState: State<OrbFrame>,
    onEffectUnavailable: () -> Unit = {},
): Modifier {
    if (!enabled || Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
        return this
    }
    return applyParabolicLiquidGlassEffectApi33(
        viewportWidthDp = viewportWidthDp,
        viewportHeightDp = viewportHeightDp,
        spanDp = spanDp,
        densityPx = densityPx,
        isDark = isDark,
        isHighContrast = isHighContrast,
        glowColor = glowColor,
        orbFrameState = orbFrameState,
        onEffectUnavailable = onEffectUnavailable,
    )
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
@Composable
private fun Modifier.applyParabolicLiquidGlassEffectApi33(
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    isDark: Boolean,
    isHighContrast: Boolean,
    glowColor: Color,
    orbFrameState: State<OrbFrame>,
    onEffectUnavailable: () -> Unit,
): Modifier {
    val hostView = LocalView.current
    val currentOnEffectUnavailable = rememberUpdatedState(onEffectUnavailable)
    val effectCache = remember {
        ParabolicLiquidGlassShaderCache.checkoutShader()?.let { shader ->
            ParabolicLiquidGlassEffectCache(shader)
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
            ParabolicLiquidGlassShaderCache.returnShader(effectCache.runtimeShader)
        }
    }

    return this.graphicsLayer {
        if (size.width <= 1f || size.height <= 1f) {
            renderEffect = null
            return@graphicsLayer
        }
        val frame = orbFrameState.value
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
        } catch (_: RuntimeException) {
            null
        }
        if (bound == null) {
            ParabolicLiquidGlassShaderCache.markDegraded()
            if (!effectCache.hasReportedFailure) {
                effectCache.hasReportedFailure = true
                hostView.post { currentOnEffectUnavailable.value() }
            }
        }
        renderEffect = bound
    }
}

@Composable
internal fun ParabolicLiquidGlassFallbackLayer(
    viewportWidthDp: Float,
    viewportHeightDp: Float,
    spanDp: Float,
    densityPx: Float,
    isDark: Boolean,
    isHighContrast: Boolean,
    accentColor: Color,
    glowColor: Color,
    orbFrameState: State<OrbFrame>,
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
                var lastCharge = 0f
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
                val innerSheenStroke = Stroke(
                    width = 10f * densityPx,
                    cap = StrokeCap.Round,
                )
                val innerCrystalRimStroke = Stroke(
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

                val domeCrystalRimColors = intArrayOf(
                    Color(0xFFEBF9FF).copy(alpha = if (isHighContrast) 0.92f else 0.78f).toArgb(),
                    Color(0xFFC2EBFF).copy(alpha = 0.32f).toArgb(),
                    Color.Transparent.toArgb(),
                )
                val domeCrystalRimStops = floatArrayOf(0.00f, 0.55f, 1.00f)

                val orbOuterRimColors = intArrayOf(
                    Color.White.copy(alpha = if (isDark) 0.78f else 0.92f).toArgb(),
                    Color.White.copy(alpha = 0.06f).toArgb(),
                    Color.White.copy(alpha = 0.06f).toArgb(),
                    Color.White.copy(alpha = if (isDark) 0.76f else 0.90f).toArgb(),
                )
                val orbOuterRimStops = floatArrayOf(0.00f, 0.46f, 0.54f, 1.00f)

                val domeInnerSheenBrush = Brush.verticalGradient(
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
                val orbShadowBrush = Brush.radialGradient(
                    0.42f to shadowTintColor.copy(alpha = shadowInnerAlpha),
                    0.70f to shadowTintColor.copy(alpha = shadowInnerAlpha * 0.38f),
                    1.0f to Color.Transparent,
                    center = Offset.Zero,
                    radius = parabolicCanonicalUnitRadius,
                )

                val orbBodyBrush = Brush.linearGradient(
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

                val orbGlowLocalRadius = parabolicCanonicalUnitRadius * 1.02f
                val orbGlowBrush = Brush.radialGradient(
                    0f to glowColor.copy(alpha = 0.28f),
                    0.72f to glowColor.copy(alpha = 0.42f),
                    1f to Color.Transparent,
                    center = Offset.Zero,
                    radius = orbGlowLocalRadius,
                )

                var cachedDomeGradientSpanY = -1f
                var cachedDomeFillBrush: ShaderBrush? = null
                var cachedDomeCrystalRimBrush: ShaderBrush? = null

                var cachedOrbRimRadiusPx = -1f
                var cachedOrbOuterRimBrush: ShaderBrush? = null

                var hasCachedDomePath = false
                var cachedDomeCenterX = 0f
                var cachedDomeHalfWidth = 0f
                var cachedDomeHeight = 0f
                var cachedDomeEffApexPx = 0f
                var cachedDomeEffRipplePx = 0f
                var cachedDomeWaveCenterNorm = 0f
                var cachedDomeCenterApexShift = 0f
                var cachedDomeMaxEdgeLocalY = 0f
                var cachedDomeBottomLocalY = 0f

                onDrawBehind {
                    if (size.width <= 1f || size.height <= 1f) {
                        return@onDrawBehind
                    }
                    val frame = orbFrameState.value
                    if (!hasComputedMetrics ||
                        lastProgress != frame.progress ||
                        lastCharge != frame.charge ||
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
                        lastCharge = frame.charge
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
                        val effApexPx = if (waveActive) {
                            scratchMetrics.apexBouncePx * scratchMetrics.waveAttenuation
                        } else {
                            0f
                        }
                        val effRipplePx = if (waveActive) {
                            scratchMetrics.ripplePx * scratchMetrics.waveAttenuation
                        } else {
                            0f
                        }
                        val hasNonZeroRipple = abs(effRipplePx) > 0.001f
                        val effWaveCenterNorm = if (hasNonZeroRipple) scratchMetrics.waveCenterNorm else 0f
                        val centerApexShift = if (waveActive) {
                            evaluateEffectiveParabolicWaveShiftPx(
                                uNorm = 0f,
                                effApexPx = effApexPx,
                                effRipplePx = effRipplePx,
                                waveCenterNorm = effWaveCenterNorm,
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
                            cachedDomeEffApexPx != effApexPx ||
                            cachedDomeEffRipplePx != effRipplePx ||
                            cachedDomeWaveCenterNorm != effWaveCenterNorm ||
                            cachedDomeCenterApexShift != centerApexShift ||
                            cachedDomeBottomLocalY < max(minRequiredBottomLocalY, cachedDomeMaxEdgeLocalY + 24f * densityPx)

                        if (needsPathRebuild) {
                            val bleedPx = 2f * densityPx
                            val uLeft = min(-1f, (-bleedPx - centerX) / halfWidth)
                            val uRight = max(1f, (size.width + bleedPx - centerX) / halfWidth)
                            val maxAbsU = max(abs(uLeft), abs(uRight))
                            val hasRipple = abs(scratchMetrics.ripplePx) > 0.15f * densityPx &&
                                scratchMetrics.waveAttenuation > 0.001f

                            parabolaFillPath.rewind()
                            parabolaRimPath.rewind()
                            val maxEdgeLocalY: Float
                            val buildBottomLocalY: Float
                            if (hasRipple || (maxAbsU > 1.25f && waveActive)) {
                                val leftX = centerX + uLeft * halfWidth
                                val rightX = centerX + uRight * halfWidth
                                val leftEdgeShift = if (waveActive) {
                                    evaluateEffectiveParabolicWaveShiftPx(
                                        uNorm = uLeft,
                                        effApexPx = effApexPx,
                                        effRipplePx = effRipplePx,
                                        waveCenterNorm = effWaveCenterNorm,
                                        hasNonZeroRipple = hasNonZeroRipple,
                                    )
                                } else {
                                    0f
                                }
                                val rightEdgeShift = if (waveActive) {
                                    evaluateEffectiveParabolicWaveShiftPx(
                                        uNorm = uRight,
                                        effApexPx = effApexPx,
                                        effRipplePx = effRipplePx,
                                        waveCenterNorm = effWaveCenterNorm,
                                        hasNonZeroRipple = hasNonZeroRipple,
                                    )
                                } else {
                                    0f
                                }
                                val leftStartLocalY = domeHeight * uLeft * uLeft + leftEdgeShift - centerApexShift
                                val rightEndLocalY = domeHeight * uRight * uRight + rightEdgeShift - centerApexShift
                                maxEdgeLocalY = max(leftStartLocalY, rightEndLocalY)
                                val neededBottomLocalY = max(minRequiredBottomLocalY, maxEdgeLocalY + 24f * densityPx)
                                buildBottomLocalY = max(neededBottomLocalY, size.height + 160f * densityPx)

                                parabolaFillPath.moveTo(leftX, buildBottomLocalY)
                                parabolaFillPath.lineTo(leftX, leftStartLocalY)
                                parabolaRimPath.moveTo(leftX, leftStartLocalY)

                                val invSegments = 1f / parabolicFallbackWaveSegments.toFloat()
                                val uStep = (uRight - uLeft) * invSegments
                                val xStep = uStep * halfWidth
                                var sampleU = uLeft
                                var sampleX = leftX
                                for (step in 1 until parabolicFallbackWaveSegments) {
                                    sampleU += uStep
                                    sampleX += xStep
                                    val shift = if (waveActive) {
                                        val uClamped = sampleU.coerceIn(-1.25f, 1.25f)
                                        var waveOffset = effApexPx * (1f - parabolicApexArchAttenuation * uClamped * uClamped)
                                        if (hasNonZeroRipple) {
                                            val distU = uClamped - effWaveCenterNorm
                                            waveOffset += effRipplePx *
                                                cos(parabolicCapillaryWaveFrequency * distU) *
                                                exp(-parabolicCapillaryWaveEnvelope * distU * distU)
                                        }
                                        waveOffset
                                    } else {
                                        0f
                                    }
                                    val sampleLocalY = domeHeight * sampleU * sampleU + shift - centerApexShift
                                    parabolaFillPath.lineTo(sampleX, sampleLocalY)
                                    parabolaRimPath.lineTo(sampleX, sampleLocalY)
                                }
                                parabolaFillPath.lineTo(rightX, rightEndLocalY)
                                parabolaRimPath.lineTo(rightX, rightEndLocalY)
                                parabolaFillPath.lineTo(rightX, buildBottomLocalY)
                                parabolaFillPath.close()
                            } else {
                                val leftX = centerX - maxAbsU * halfWidth
                                val rightX = centerX + maxAbsU * halfWidth
                                val archAtten = max(0f, 1f - parabolicApexArchAttenuation * maxAbsU * maxAbsU)
                                val edgeLocalY = domeHeight * maxAbsU * maxAbsU + effApexPx * archAtten - centerApexShift
                                val bezierApexLocalY = effApexPx - centerApexShift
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
                            cachedDomeEffApexPx = effApexPx
                            cachedDomeEffRipplePx = effRipplePx
                            cachedDomeWaveCenterNorm = effWaveCenterNorm
                            cachedDomeCenterApexShift = centerApexShift
                            cachedDomeMaxEdgeLocalY = maxEdgeLocalY
                            cachedDomeBottomLocalY = buildBottomLocalY
                            hasCachedDomePath = true
                        }

                        val existingDomeFillBrush = cachedDomeFillBrush
                        val existingDomeCrystalRimBrush = cachedDomeCrystalRimBrush
                        val domeFillBrush: ShaderBrush
                        val domeCrystalRimBrush: ShaderBrush
                        if (existingDomeFillBrush == null ||
                            existingDomeCrystalRimBrush == null ||
                            cachedDomeGradientSpanY != domeGradientSpanY
                        ) {
                            domeFillBrush = ShaderBrush(
                                AndroidLinearGradient(
                                    0f,
                                    0f,
                                    0f,
                                    domeGradientSpanY,
                                    domeFillColors,
                                    domeFillStops,
                                    AndroidShader.TileMode.CLAMP,
                                ),
                            )
                            domeCrystalRimBrush = ShaderBrush(
                                AndroidLinearGradient(
                                    0f,
                                    0f,
                                    0f,
                                    domeGradientSpanY,
                                    domeCrystalRimColors,
                                    domeCrystalRimStops,
                                    AndroidShader.TileMode.CLAMP,
                                ),
                            )
                            cachedDomeFillBrush = domeFillBrush
                            cachedDomeCrystalRimBrush = domeCrystalRimBrush
                            cachedDomeGradientSpanY = domeGradientSpanY
                        } else {
                            domeFillBrush = existingDomeFillBrush
                            domeCrystalRimBrush = existingDomeCrystalRimBrush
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
                                    brush = domeInnerSheenBrush,
                                    alpha = domeAlpha,
                                    style = innerSheenStroke,
                                )
                                drawPath(
                                    path = parabolaRimPath,
                                    brush = domeCrystalRimBrush,
                                    alpha = domeAlpha,
                                    style = innerCrystalRimStroke,
                                )
                            }
                        }
                    }

                    val orbAlpha = parabolicSmootherStep(0.16f, 0.66f, scratchMetrics.morph)
                    if (orbAlpha > 0.005f) {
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
                                    brush = orbShadowBrush,
                                    radius = parabolicCanonicalUnitRadius,
                                    center = Offset.Zero,
                                    alpha = orbAlpha,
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
                                    brush = orbBodyBrush,
                                    radius = parabolicCanonicalUnitRadius,
                                    center = Offset.Zero,
                                    alpha = orbAlpha,
                                )

                                val effectiveGlowAlpha = scratchMetrics.glowOpacity * orbAlpha
                                if (effectiveGlowAlpha > 0.004f) {
                                    val glowOffsetLocalY = (-0.14f + 0.14f * scratchMetrics.glowLift) *
                                        (parabolicCanonicalUnitRadius * 2f)
                                    clipPath(unitCircleClipPath) {
                                        translate(left = 0f, top = glowOffsetLocalY) {
                                            drawCircle(
                                                brush = orbGlowBrush,
                                                radius = orbGlowLocalRadius,
                                                center = Offset.Zero,
                                                alpha = effectiveGlowAlpha,
                                            )
                                        }
                                    }
                                }
                            }

                            if (cachedOrbOuterRimBrush == null || cachedOrbRimRadiusPx != radius) {
                                cachedOrbOuterRimBrush = ShaderBrush(
                                    AndroidLinearGradient(
                                        0f,
                                        -radius,
                                        0f,
                                        radius,
                                        orbOuterRimColors,
                                        orbOuterRimStops,
                                        AndroidShader.TileMode.CLAMP,
                                    ),
                                )
                                cachedOrbRimRadiusPx = radius
                            }
                            drawCircle(
                                brush = cachedOrbOuterRimBrush,
                                radius = radius - outerRimStroke.width * 0.5f,
                                center = Offset.Zero,
                                alpha = orbAlpha,
                                style = outerRimStroke,
                            )
                        }
                    }
                }
            },
    )
}
