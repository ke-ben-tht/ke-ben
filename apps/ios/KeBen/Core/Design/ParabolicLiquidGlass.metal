#include <metal_stdlib>
using namespace metal;

constant int parabolicGlassMode [[function_constant(0)]];
constant bool parabolicGlassModeDefined = is_function_constant_defined(parabolicGlassMode);

struct ParabolicGlassVertexOut {
    float4 position [[position]];
    float2 texCoord;
};

struct ParabolicRectVertexOut {
    float4 position [[position]];
};

struct ParabolicRectsUniform {
    float4 invViewport;
    float4 rects[4];
};

static_assert(sizeof(ParabolicRectsUniform) == 80, "ParabolicRectsUniform size mismatch");
static_assert(alignof(ParabolicRectsUniform) == 16, "ParabolicRectsUniform alignment mismatch");

struct ParabolicGlassUniforms {
    float4 viewportAndMorph;
    float4 parabolaGeom;
    float4 solverGeom;
    float4 earlyOutGeom;
    float4 circleGeom;
    float4 bottomGeom;
    float4 shadowParams1;
    float4 shadowParams2;
    float4 shadowTintAndCutoffSq;
    float4 waveParams;
    float4 lensParams;
    float4 opticsParams1;
    float4 opticsParams2;
    float4 clearFaceConst;
    float4 clearFaceCoeff;
    float4 glowParams;
    float4 glowColor;
    float4 oceanCrestMulAndWeight;
    float4 oceanDeltaMulAndInvRimInset;
    float4 oceanSiriWhiteAndCrestLuster;
    float4 oceanMidBlueAndBandLuster;
    float4 oceanDeltaBlueAndBlueGain;
    float4 rimParams1;
    float4 rimParams2;
};

static_assert(sizeof(ParabolicGlassUniforms) == 384, "ParabolicGlassUniforms size mismatch");
static_assert(alignof(ParabolicGlassUniforms) == 16, "ParabolicGlassUniforms alignment mismatch");

struct ParabolicWaveSample {
    float shiftPx;
    float derivativeDu;
};

struct ParabolicClosestPoint {
    float signedDistNorm;
    float closestXNorm;
};

constexpr sampler parabolicLinearClampSampler(
    coord::normalized,
    address::clamp_to_edge,
    filter::linear
);

constant half3 kRec709LumaH = half3(0.2126h, 0.7152h, 0.0722h);

static inline half parabolicCubicStep(half rampRatio) {
    return rampRatio * rampRatio * fma(-2.0h, rampRatio, 3.0h);
}

static inline ParabolicWaveSample evaluateParabolicWave(float uNorm, float4 waveParams) {
    ParabolicWaveSample sample;
    sample.shiftPx = 0.0f;
    sample.derivativeDu = 0.0f;
    if (waveParams.w <= 0.01f) {
        return sample;
    }
    float uClamped = clamp(uNorm, -1.25f, 1.25f);
    bool withinClamp = fabs(uNorm) < 1.25f;
    float crest = waveParams.x * max(0.0f, fma(-0.22f * uClamped, uClamped, 1.0f));
    float dCrestDu = withinClamp ? (-0.44f * waveParams.x * uClamped) : 0.0f;
    float capillary = 0.0f;
    float dCapillaryDu = 0.0f;
    if (fabs(waveParams.y) > 0.001f) {
        float distU = uClamped - waveParams.z;
        float envelope = exp2(-2.0919078f * distU * distU);
        float cosAngle;
        float sinAngle = sincos(6.5973446f * distU, cosAngle);
        float rippleEnvelope = waveParams.y * envelope;
        capillary = rippleEnvelope * cosAngle;
        if (withinClamp) {
            dCapillaryDu = -rippleEnvelope * fma(2.9f * distU, cosAngle, 6.5973446f * sinAngle);
        }
    }
    sample.shiftPx = crest + capillary;
    sample.derivativeDu = dCrestDu + dCapillaryDu;
    return sample;
}

static inline ParabolicClosestPoint solveNormalizedParabola(float xAbs, float yNorm, float4 solverGeom) {
    float kNorm = solverGeom.x;
    float pTerm = fma(yNorm, solverGeom.y, -solverGeom.z);
    float qTerm = xAbs * solverGeom.w;
    float discriminant = fma(qTerm, qTerm, -pTerm * pTerm * pTerm);
    float closestXNorm;
    if (discriminant > 0.0f) {
        float cardanoSum = qTerm + sqrt(discriminant);
        float cbrtTerm = cardanoSum > 1e-24f ? powr(cardanoSum, 0.33333334f) : 0.0f;
        closestXNorm = cbrtTerm > 0.0f ? max(cbrtTerm + pTerm / cbrtTerm, 0.0f) : 0.0f;
    } else {
        float sqrtP = sqrt(max(pTerm, 0.0f));
        float denom = pTerm * sqrtP;
        float cosRatio = denom > 1e-12f ? min(qTerm / denom, 1.0f) : 1.0f;
        float poly = fma(cosRatio, 0.0038946f, -0.0179329f);
        poly = fma(poly, cosRatio, 0.0437993f);
        poly = fma(poly, cosRatio, -0.0950500f);
        poly = fma(poly, cosRatio, 0.3332377f);
        poly = fma(poly, cosRatio, 1.7320521f);
        closestXNorm = poly * sqrtP;
    }
    float2 delta = float2(xAbs - closestXNorm, yNorm - kNorm * closestXNorm * closestXNorm);
    float dist = length(delta);
    ParabolicClosestPoint result;
    result.signedDistNorm = yNorm > kNorm * xAbs * xAbs ? -dist : dist;
    result.closestXNorm = closestXNorm;
    return result;
}

static inline half appleShadowProfile(float normalizedDistance) {
    half shadowNorm = half(clamp(normalizedDistance, -2.0f, 2.0f));
    half shadowNormSq = shadowNorm * shadowNorm;
    half poly = fma(0.002954483h, shadowNormSq, -0.034454346h);
    poly = fma(poly, shadowNormSq, 0.16821289h);
    poly = fma(poly, shadowNormSq, -0.56054688h);
    return saturate(fma(poly, shadowNorm, 0.5h));
}

static inline half3 applyGlassShadow(
    half3 backdropRgb,
    float sd,
    float shiftedSd,
    constant ParabolicGlassUniforms& uniforms
) {
    half dropProfile = appleShadowProfile(shiftedSd * uniforms.shadowParams1.w);
    half contactAo = sd < uniforms.shadowParams2.w
        ? exp2(half(-max(sd, 0.0f) * uniforms.shadowParams2.x))
        : 0.0h;
    half totalShadow = min(
        fma(dropProfile, half(uniforms.shadowParams2.y), contactAo * half(uniforms.shadowParams2.z)),
        0.45h
    );
    return mix(backdropRgb, half3(uniforms.shadowTintAndCutoffSq.xyz), totalShadow);
}

static inline float evaluateAppleDisplacement(float inward, float4 opticsParams1) {
    if (inward >= opticsParams1.x) {
        return 0.0f;
    }
    float dispRatio = inward * opticsParams1.y;
    float arc = sqrt(saturate(fma(-dispRatio, dispRatio, 2.0f * dispRatio)));
    return opticsParams1.z * (1.0f - arc);
}

static inline half3 sampleBlendedBackdropUv(
    texture2d<half, access::sample> sharpTex,
    texture2d<half, access::sample> blurTex,
    float2 sampleUv,
    half blurMix
) {
    half3 sharpRgb = sharpTex.sample(parabolicLinearClampSampler, sampleUv).rgb;
    if (blurMix <= 0.005h) {
        return sharpRgb;
    }
    half3 blurredRgb = blurTex.sample(parabolicLinearClampSampler, sampleUv).rgb;
    return mix(sharpRgb, blurredRgb, blurMix);
}

static inline half3 sampleAppleSpectralAberrationUv(
    texture2d<half, access::sample> sharpTex,
    texture2d<half, access::sample> blurTex,
    float2 centerUv,
    float2 stepUv,
    half blurMix
) {
    float2 stepQuarter = stepUv * 0.25f;
    float2 stepHalf = stepUv * 0.5f;
    float2 stepThreeQuarter = stepUv * 0.75f;

    half3 tapPos4 = sharpTex.sample(parabolicLinearClampSampler, centerUv + stepUv).rgb;
    half3 tapPos3 = sharpTex.sample(parabolicLinearClampSampler, centerUv + stepThreeQuarter).rgb;
    half3 tapPos2 = sharpTex.sample(parabolicLinearClampSampler, centerUv + stepHalf).rgb;
    half3 tapPos1 = sharpTex.sample(parabolicLinearClampSampler, centerUv + stepQuarter).rgb;
    half3 tapZero = sharpTex.sample(parabolicLinearClampSampler, centerUv).rgb;
    half3 tapNeg1 = sharpTex.sample(parabolicLinearClampSampler, centerUv - stepQuarter).rgb;
    half3 tapNeg2 = sharpTex.sample(parabolicLinearClampSampler, centerUv - stepHalf).rgb;
    half3 tapNeg3 = sharpTex.sample(parabolicLinearClampSampler, centerUv - stepThreeQuarter).rgb;
    half3 tapNeg4 = sharpTex.sample(parabolicLinearClampSampler, centerUv - stepUv).rgb;

    half redChannel = tapPos4.r * 0.4h;
    redChannel = fma(tapPos3.r, 0.3h, redChannel);
    redChannel = fma(tapPos2.r, 0.2h, redChannel);
    redChannel = fma(tapPos1.r, 0.1h, redChannel);

    half greenChannel = tapZero.g * 0.25h;
    greenChannel = fma(tapPos1.g + tapNeg1.g, 0.1875h, greenChannel);
    greenChannel = fma(tapPos2.g + tapNeg2.g, 0.125h, greenChannel);
    greenChannel = fma(tapPos3.g + tapNeg3.g, 0.0625h, greenChannel);

    half blueChannel = tapNeg4.b * 0.4h;
    blueChannel = fma(tapNeg3.b, 0.3h, blueChannel);
    blueChannel = fma(tapNeg2.b, 0.2h, blueChannel);
    blueChannel = fma(tapNeg1.b, 0.1h, blueChannel);

    half3 sharpRgb = half3(redChannel, greenChannel, blueChannel);
    if (blurMix <= 0.005h) {
        return sharpRgb;
    }

    half3 blurPos = blurTex.sample(parabolicLinearClampSampler, centerUv + stepThreeQuarter).rgb;
    half3 blurZero = blurTex.sample(parabolicLinearClampSampler, centerUv).rgb;
    half3 blurNeg = blurTex.sample(parabolicLinearClampSampler, centerUv - stepThreeQuarter).rgb;
    half3 blurRgb = half3(
        blurPos.r,
        fma(blurPos.g + blurNeg.g, 0.138916h, blurZero.g * 0.722168h),
        blurNeg.b
    );
    return mix(sharpRgb, blurRgb, blurMix);
}

static inline half3 applyAppleClearFace(
    half3 colorRgb,
    constant ParabolicGlassUniforms& uniforms
) {
    half luma = dot(colorRgb, kRec709LumaH);
    half darkMaxLumaComp = half(uniforms.clearFaceCoeff.x);
    half clearK1 = half(uniforms.clearFaceCoeff.y);
    half clearK2 = half(uniforms.clearFaceCoeff.z);
    half clearA1 = half(uniforms.clearFaceCoeff.w);
    half3 clearConst = half3(uniforms.clearFaceConst.xyz);
    if (darkMaxLumaComp > 0.0h) {
        half lumaCompress = fma(-luma, darkMaxLumaComp, 1.0h);
        half chromaScale = lumaCompress * fma(clearK2, lumaCompress, clearK1);
        half lumaBias = fma(clearA1, lumaCompress, -chromaScale) * luma;
        return saturate(fma(colorRgb, chromaScale, clearConst + lumaBias));
    }
    return saturate(fma(colorRgb, clearK1, fma(clearA1, luma, clearConst.x)));
}

static inline half3 applyOceanTint(
    half3 glassBodyRgb,
    float verticalT,
    half rimInsetMask,
    constant ParabolicGlassUniforms& uniforms
) {
    half blueRamp = parabolicCubicStep(half(saturate(fma(verticalT, 1.7241379f, -0.4137931f)))) * rimInsetMask;
    half deepRamp = parabolicCubicStep(half(saturate(fma(verticalT, 2.0f, -0.96f))));
    half transmitRamp = parabolicCubicStep(half(saturate(fma(verticalT, 1.6666666f, -0.3f))));

    half3 transmitMul = fma(
        half3(uniforms.oceanDeltaMulAndInvRimInset.xyz),
        half3(transmitRamp),
        half3(uniforms.oceanCrestMulAndWeight.xyz)
    );
    half3 refractedCrystal = glassBodyRgb * transmitMul;

    half crestLuster = 1.0h - parabolicCubicStep(half(saturate(verticalT * 2.0833333f)));
    half bandRise = parabolicCubicStep(half(saturate(fma(verticalT, 3.125f, -0.0625f))));
    half bandFall = 1.0h - parabolicCubicStep(half(saturate(fma(verticalT, 2.5f, -0.8f))));
    half whiteTransitionBand = bandRise * bandFall;
    half whiteLusterAlpha = min(
        fma(
            crestLuster,
            half(uniforms.oceanSiriWhiteAndCrestLuster.w),
            whiteTransitionBand * half(uniforms.oceanMidBlueAndBandLuster.w)
        ),
        0.46h
    );
    half3 crystalToWhite = mix(refractedCrystal, half3(uniforms.oceanSiriWhiteAndCrestLuster.xyz), whiteLusterAlpha);

    half3 siriBlue = fma(
        half3(uniforms.oceanDeltaBlueAndBlueGain.xyz),
        half3(deepRamp),
        half3(uniforms.oceanMidBlueAndBandLuster.xyz)
    );
    return mix(crystalToWhite, siriBlue, blueRamp * half(uniforms.oceanDeltaBlueAndBlueGain.w));
}

static inline half3 applyChargeGlow(
    half3 glassBodyRgb,
    float2 fragCoord,
    constant ParabolicGlassUniforms& uniforms
) {
    float2 glowDeltaNorm = (fragCoord - float2(uniforms.circleGeom.x, uniforms.glowParams.x)) * uniforms.glowParams.y;
    float glowDistSq = dot(glowDeltaNorm, glowDeltaNorm);
    if (glowDistSq < 1.0f) {
        float glowDist = sqrt(glowDistSq);
        half glowRamp = 1.0h - parabolicCubicStep(half(saturate(fma(glowDist, 1.1764706f, -0.1764706f))));
        half glowAlpha = min(glowRamp * half(uniforms.glowParams.z), 0.42h);
        glassBodyRgb = mix(glassBodyRgb, half3(uniforms.glowColor.rgb), glowAlpha);
    }
    return glassBodyRgb;
}

static inline half3 applySpecularRim(
    half3 glassBodyRgb,
    float inward,
    float absOutY,
    constant ParabolicGlassUniforms& uniforms
) {
    float sharpRatio = saturate(inward * uniforms.rimParams1.x);
    float sharpFade = 1.0f - sharpRatio * sharpRatio * fma(-2.0f, sharpRatio, 3.0f);
    sharpFade *= sharpFade;
    float sharpRaw = sharpFade * saturate(fma(absOutY, 1.2101383f, -0.2101383f));
    float sharpEdge = sharpRaw / fma(-0.65f, sharpRaw, 1.65f);

    float diffRatio = 1.0f - saturate(inward * uniforms.rimParams1.y);
    float diffFade = diffRatio * diffRatio * diffRatio;
    float diffRaw = diffFade * saturate(fma(absOutY, 2.2685660f, -1.2685660f));
    float diffuseEdge = diffRaw / fma(-1.8f, diffRaw, 2.8f);

    half highlightFactor = min(
        fma(half(sharpEdge), half(uniforms.rimParams2.x), half(diffuseEdge) * half(uniforms.rimParams2.y)),
        half(uniforms.rimParams2.z)
    );
    glassBodyRgb = saturate(
        glassBodyRgb * fma(half3(highlightFactor), fma(-2.0h, glassBodyRgb, half3(3.0h)), half3(1.0h))
    );
    half edgeSheen = min(
        fma(half(sharpEdge), half(uniforms.rimParams1.w), half(diffuseEdge) * 0.22h),
        0.92h
    );
    return mix(glassBodyRgb, half3(0.95h, 0.985h, 1.0h), edgeSheen);
}

static inline half3 sampleRefractedInnerRgb(
    texture2d<half, access::sample> backdropTex,
    texture2d<half, access::sample> blurredBackdropTex,
    float2 innerCoord,
    float2 outward2D,
    float inward,
    half baseBlurMix,
    float2 invViewport,
    constant ParabolicGlassUniforms& uniforms
) {
    float2 innerUv = innerCoord * invViewport;
    if (inward < uniforms.opticsParams2.w) {
        float aberrRatio = inward * uniforms.opticsParams2.z;
        float aberrProfile = 1.0f - sqrt(saturate(fma(-aberrRatio, aberrRatio, 2.0f * aberrRatio)));
        float2 aberrStepUv = outward2D * (uniforms.opticsParams2.x * aberrProfile) * invViewport;
        half3 innerRgb = sampleAppleSpectralAberrationUv(
            backdropTex,
            blurredBackdropTex,
            innerUv,
            aberrStepUv,
            baseBlurMix
        );
        if (uniforms.opticsParams2.y > 0.0f) {
            half aberrLuma = dot(innerRgb, kRec709LumaH);
            half chromaGain = fma(half(uniforms.opticsParams2.y), half(aberrProfile), 1.0h);
            innerRgb = saturate(fma(innerRgb - half3(aberrLuma), half3(chromaGain), half3(aberrLuma)));
        }
        return innerRgb;
    }
    return sampleBlendedBackdropUv(backdropTex, blurredBackdropTex, innerUv, baseBlurMix);
}

vertex ParabolicGlassVertexOut parabolicGlassVertex(uint vertexId [[vertex_id]]) {
    float2 positions[3] = {
        float2(-1.0f, -1.0f),
        float2(3.0f, -1.0f),
        float2(-1.0f, 3.0f)
    };
    float2 texCoords[3] = {
        float2(0.0f, 1.0f),
        float2(2.0f, 1.0f),
        float2(0.0f, -1.0f)
    };
    ParabolicGlassVertexOut output;
    output.position = float4(positions[vertexId], 0.0f, 1.0f);
    output.texCoord = texCoords[vertexId];
    return output;
}

vertex ParabolicRectVertexOut parabolicRectVertex(
    uint vertexId [[vertex_id]],
    uint instanceId [[instance_id]],
    constant ParabolicRectsUniform& rectUniforms [[buffer(0)]]
) {
    float4 rect = rectUniforms.rects[instanceId];
    float2 pixelPos = float2(
        (vertexId & 1u) != 0u ? rect.z : rect.x,
        (vertexId & 2u) != 0u ? rect.w : rect.y
    );
    float2 invViewport = rectUniforms.invViewport.xy;
    ParabolicRectVertexOut output;
    output.position = float4(
        fma(pixelPos.x, 2.0f * invViewport.x, -1.0f),
        fma(-pixelPos.y, 2.0f * invViewport.y, 1.0f),
        0.0f,
        1.0f
    );
    return output;
}

fragment half4 parabolicPassthroughFragment(
    ParabolicRectVertexOut input [[stage_in]],
    texture2d<half, access::read> backdropTex [[texture(0)]]
) {
    return backdropTex.read(uint2(input.position.xy));
}

fragment half4 parabolicAppleBlurFragment(
    ParabolicGlassVertexOut input [[stage_in]],
    constant float4& stepOffsets [[buffer(0)]],
    texture2d<half, access::sample> sourceTex [[texture(0)]]
) {
    float2 uv = input.texCoord;
    float2 innerStep = stepOffsets.xy;
    float2 outerStep = stepOffsets.zw;
    half3 center = sourceTex.sample(parabolicLinearClampSampler, uv).rgb;
    half3 axial = sourceTex.sample(parabolicLinearClampSampler, uv + float2(0.0f, -innerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(-innerStep.x, 0.0f)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(0.0f, innerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(innerStep.x, 0.0f)).rgb;
    half3 diagonal = sourceTex.sample(parabolicLinearClampSampler, uv + float2(-innerStep.x, innerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(-innerStep.x, -innerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(innerStep.x, -innerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(innerStep.x, innerStep.y)).rgb;
    half3 farTaps = sourceTex.sample(parabolicLinearClampSampler, uv + float2(0.0f, -outerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(-outerStep.x, 0.0f)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(0.0f, outerStep.y)).rgb
        + sourceTex.sample(parabolicLinearClampSampler, uv + float2(outerStep.x, 0.0f)).rgb;
    half3 accum = center * 0.105497h;
    accum = fma(axial, 0.090186h, accum);
    accum = fma(diagonal, 0.077098h, accum);
    accum = fma(farTaps, 0.056341h, accum);
    return half4(accum, 1.0h);
}

fragment half4 parabolicLiquidGlassFragment(
    ParabolicRectVertexOut input [[stage_in]],
    constant ParabolicGlassUniforms& uniforms [[buffer(0)]],
    texture2d<half, access::sample> backdropTex [[texture(0)]],
    texture2d<half, access::sample> blurredBackdropTex [[texture(1)]]
) {
    float2 fragCoord = input.position.xy;
    uint2 pixelCoord = uint2(fragCoord);
    float2 invViewport = uniforms.viewportAndMorph.xy;
    float shadowCutoff = uniforms.shadowParams1.x;
    int activeGlassMode = parabolicGlassModeDefined
        ? parabolicGlassMode
        : (uniforms.viewportAndMorph.z >= 0.999f ? 1 : (uniforms.viewportAndMorph.z <= 0.001f ? 0 : 2));

    if (activeGlassMode == 1) {
        float2 circleDelta = fragCoord - uniforms.circleGeom.xy;
        float circleDistSq = dot(circleDelta, circleDelta);
        if (circleDistSq > uniforms.circleGeom.w) {
            return backdropTex.read(pixelCoord);
        }
        float circleDist = sqrt(circleDistSq);
        float sd = circleDist - uniforms.circleGeom.z;
        half coverage = half(saturate(fma(-sd, uniforms.shadowParams1.y, 0.5f)));
        half3 backdropRgb = half3(0.0h);
        if (coverage < 1.0h) {
            backdropRgb = backdropTex.read(pixelCoord).rgb;
            float shiftedSd = length(float2(circleDelta.x, circleDelta.y - uniforms.shadowParams1.z)) - uniforms.circleGeom.z;
            backdropRgb = applyGlassShadow(backdropRgb, sd, shiftedSd, uniforms);
            if (coverage <= 0.001h) {
                return half4(saturate(backdropRgb), 1.0h);
            }
        }

        float inward = max(-sd, 0.0f);
        float2 outward2D = float2(0.0f, -1.0f);
        if (inward < uniforms.opticsParams1.w && circleDist > 1e-4f) {
            outward2D = circleDelta / circleDist;
        }
        float innerDisp = evaluateAppleDisplacement(inward, uniforms.opticsParams1);
        float2 innerCoord = fragCoord - outward2D * innerDisp + circleDelta * uniforms.lensParams.x;
        half baseBlurMix = parabolicCubicStep(half(saturate(fma(inward, uniforms.glowParams.w, -0.375f)))) * half(uniforms.lensParams.w);
        half3 innerRgb = sampleRefractedInnerRgb(
            backdropTex,
            blurredBackdropTex,
            innerCoord,
            outward2D,
            inward,
            baseBlurMix,
            invViewport,
            uniforms
        );
        half3 wideFill = blurredBackdropTex.sample(parabolicLinearClampSampler, fragCoord * invViewport).rgb;
        half3 glassBodyRgb = mix(
            applyAppleClearFace(innerRgb, uniforms),
            applyAppleClearFace(wideFill, uniforms),
            half(uniforms.clearFaceConst.w)
        );
        if (uniforms.glowParams.z > 0.0001f) {
            glassBodyRgb = applyChargeGlow(glassBodyRgb, fragCoord, uniforms);
        }
        float absOutY = fabs(outward2D.y);
        if (inward < uniforms.rimParams1.z && absOutY > 0.17364818f) {
            glassBodyRgb = applySpecularRim(glassBodyRgb, inward, absOutY, uniforms);
        }
        half3 composedRgb = coverage < 1.0h ? mix(backdropRgb, glassBodyRgb, coverage) : glassBodyRgb;
        return half4(saturate(composedRgb), 1.0h);
    }

    if (activeGlassMode == 0) {
        float deltaX = fragCoord.x - uniforms.parabolaGeom.x;
        float apexLowerBound = uniforms.earlyOutGeom.x - fragCoord.y;
        if (apexLowerBound > shadowCutoff) {
            return backdropTex.read(pixelCoord);
        }
        float tangentGap = fma(uniforms.earlyOutGeom.y * deltaX, deltaX, apexLowerBound);
        if (tangentGap > 0.0f && tangentGap * tangentGap > uniforms.shadowTintAndCutoffSq.w * fma(uniforms.earlyOutGeom.z * deltaX, deltaX, 1.0f)) {
            return backdropTex.read(pixelCoord);
        }

        float uNorm = deltaX * uniforms.parabolaGeom.w;
        float xAbs = fabs(uNorm);
        ParabolicWaveSample waveSample = evaluateParabolicWave(uNorm, uniforms.waveParams);
        float localApexY = uniforms.parabolaGeom.y + waveSample.shiftPx;
        float yNorm = (fragCoord.y - localApexY) * uniforms.parabolaGeom.w;

        float shiftedX = xAbs + uniforms.earlyOutGeom.w;
        if (yNorm >= fma(uniforms.solverGeom.x * shiftedX, shiftedX, uniforms.earlyOutGeom.w)) {
            float verticalT = saturate((fragCoord.y - localApexY) * uniforms.bottomGeom.w);
            float2 paraLensMag = float2(
                clamp(uNorm, -1.0f, 1.0f) * uniforms.lensParams.y,
                (1.0f - verticalT) * uniforms.lensParams.z
            );
            half3 innerRgb = sampleBlendedBackdropUv(
                backdropTex,
                blurredBackdropTex,
                (fragCoord + paraLensMag) * invViewport,
                half(uniforms.lensParams.w)
            );
            half3 wideFill = blurredBackdropTex.sample(parabolicLinearClampSampler, fragCoord * invViewport).rgb;
            half3 glassBodyRgb = mix(
                applyAppleClearFace(innerRgb, uniforms),
                applyAppleClearFace(wideFill, uniforms),
                half(uniforms.clearFaceConst.w)
            );
            if (uniforms.oceanCrestMulAndWeight.w > 0.001f) {
                glassBodyRgb = applyOceanTint(glassBodyRgb, verticalT, 1.0h, uniforms);
            }
            return half4(saturate(glassBodyRgb), 1.0h);
        }

        ParabolicClosestPoint closest = solveNormalizedParabola(xAbs, yNorm, uniforms.solverGeom);
        float sd = closest.signedDistNorm * uniforms.parabolaGeom.z;
        if (sd > shadowCutoff) {
            return backdropTex.read(pixelCoord);
        }

        half coverage = half(saturate(fma(-sd, uniforms.shadowParams1.y, 0.5f)));
        half3 backdropRgb = half3(0.0h);
        if (coverage < 1.0h) {
            backdropRgb = backdropTex.read(pixelCoord).rgb;
            float shiftedYNorm = (fragCoord.y - uniforms.shadowParams1.z - localApexY) * uniforms.parabolaGeom.w;
            float shiftedSd = solveNormalizedParabola(xAbs, shiftedYNorm, uniforms.solverGeom).signedDistNorm * uniforms.parabolaGeom.z;
            backdropRgb = applyGlassShadow(backdropRgb, sd, shiftedSd, uniforms);
            if (coverage <= 0.001h) {
                return half4(saturate(backdropRgb), 1.0h);
            }
        }

        float inward = max(-sd, 0.0f);
        float2 outward2D = float2(0.0f, -1.0f);
        if (inward < uniforms.opticsParams1.w) {
            float slope = 2.0f * uniforms.solverGeom.x * sign(uNorm) * closest.closestXNorm;
            float2 gradNorm = float2(slope, -1.0f) * rsqrt(fma(slope, slope, 1.0f));
            float2 gradPara = float2(
                gradNorm.x - gradNorm.y * (waveSample.derivativeDu * uniforms.parabolaGeom.w),
                gradNorm.y
            );
            float gradLenSq = dot(gradPara, gradPara);
            outward2D = gradLenSq > 1e-8f ? gradPara * rsqrt(gradLenSq) : float2(0.0f, -1.0f);
        }

        float verticalT = saturate((fragCoord.y - localApexY) * uniforms.bottomGeom.w);
        float innerDisp = evaluateAppleDisplacement(inward, uniforms.opticsParams1);
        float2 paraLensMag = float2(
            clamp(uNorm, -1.0f, 1.0f) * uniforms.lensParams.y,
            (1.0f - verticalT) * uniforms.lensParams.z
        );
        float2 innerCoord = fragCoord - outward2D * innerDisp + paraLensMag;
        half baseBlurMix = parabolicCubicStep(half(saturate(fma(inward, uniforms.glowParams.w, -0.375f)))) * half(uniforms.lensParams.w);
        half3 innerRgb = sampleRefractedInnerRgb(
            backdropTex,
            blurredBackdropTex,
            innerCoord,
            outward2D,
            inward,
            baseBlurMix,
            invViewport,
            uniforms
        );
        half3 wideFill = blurredBackdropTex.sample(parabolicLinearClampSampler, fragCoord * invViewport).rgb;
        half3 glassBodyRgb = mix(
            applyAppleClearFace(innerRgb, uniforms),
            applyAppleClearFace(wideFill, uniforms),
            half(uniforms.clearFaceConst.w)
        );
        if (uniforms.oceanCrestMulAndWeight.w > 0.001f) {
            half rimInsetMask = parabolicCubicStep(half(saturate(inward * uniforms.oceanDeltaMulAndInvRimInset.w)));
            glassBodyRgb = applyOceanTint(glassBodyRgb, verticalT, rimInsetMask, uniforms);
        }
        float absOutY = fabs(outward2D.y);
        if (inward < uniforms.rimParams1.z && absOutY > 0.17364818f) {
            glassBodyRgb = applySpecularRim(glassBodyRgb, inward, absOutY, uniforms);
        }
        half3 composedRgb = coverage < 1.0h ? mix(backdropRgb, glassBodyRgb, coverage) : glassBodyRgb;
        return half4(saturate(composedRgb), 1.0h);
    }

    float2 circleDelta = fragCoord - uniforms.circleGeom.xy;
    float circleDist = length(circleDelta);
    float sdCircle = circleDist - uniforms.circleGeom.z;
    float morph = uniforms.viewportAndMorph.z;
    float paraThreshold = (shadowCutoff - morph * sdCircle) * uniforms.viewportAndMorph.w;
    float deltaX = fragCoord.x - uniforms.parabolaGeom.x;
    float apexLowerBound = uniforms.earlyOutGeom.x - fragCoord.y;
    float sdBottom = fragCoord.y - uniforms.bottomGeom.x;
    if (max(apexLowerBound, sdBottom) > paraThreshold) {
        return backdropTex.read(pixelCoord);
    }
    float tangentGap = fma(uniforms.earlyOutGeom.y * deltaX, deltaX, apexLowerBound);
    float clampedParaThreshold = max(paraThreshold, 0.0f);
    if (tangentGap > 0.0f && tangentGap * tangentGap > clampedParaThreshold * clampedParaThreshold * fma(uniforms.earlyOutGeom.z * deltaX, deltaX, 1.0f)) {
        return backdropTex.read(pixelCoord);
    }

    float uNorm = deltaX * uniforms.parabolaGeom.w;
    float xAbs = fabs(uNorm);
    ParabolicWaveSample waveSample = evaluateParabolicWave(uNorm, uniforms.waveParams);
    float localApexY = uniforms.parabolaGeom.y + waveSample.shiftPx;
    float yNorm = (fragCoord.y - localApexY) * uniforms.parabolaGeom.w;
    ParabolicClosestPoint closest = solveNormalizedParabola(xAbs, yNorm, uniforms.solverGeom);
    float sdPara = closest.signedDistNorm * uniforms.parabolaGeom.z;
    float smaxWeight = saturate(0.5f - (sdBottom - sdPara) * uniforms.bottomGeom.z);
    float closedPara = mix(sdBottom, sdPara, smaxWeight) + uniforms.bottomGeom.y * smaxWeight * (1.0f - smaxWeight);
    float sd = mix(closedPara, sdCircle, morph);
    if (sd > shadowCutoff) {
        return backdropTex.read(pixelCoord);
    }

    half coverage = half(saturate(fma(-sd, uniforms.shadowParams1.y, 0.5f)));
    half3 backdropRgb = half3(0.0h);
    if (coverage < 1.0h) {
        backdropRgb = backdropTex.read(pixelCoord).rgb;
        float shiftedYNorm = (fragCoord.y - uniforms.shadowParams1.z - localApexY) * uniforms.parabolaGeom.w;
        float shiftedSdPara = solveNormalizedParabola(xAbs, shiftedYNorm, uniforms.solverGeom).signedDistNorm * uniforms.parabolaGeom.z;
        float shiftedSdBottom = sdBottom - uniforms.shadowParams1.z;
        float shiftedSmaxWeight = saturate(0.5f - (shiftedSdBottom - shiftedSdPara) * uniforms.bottomGeom.z);
        float shiftedClosedPara = mix(shiftedSdBottom, shiftedSdPara, shiftedSmaxWeight)
            + uniforms.bottomGeom.y * shiftedSmaxWeight * (1.0f - shiftedSmaxWeight);
        float shiftedSdCircle = length(float2(circleDelta.x, circleDelta.y - uniforms.shadowParams1.z)) - uniforms.circleGeom.z;
        float shiftedSd = mix(shiftedClosedPara, shiftedSdCircle, morph);
        backdropRgb = applyGlassShadow(backdropRgb, sd, shiftedSd, uniforms);
        if (coverage <= 0.001h) {
            return half4(saturate(backdropRgb), 1.0h);
        }
    }

    float inward = max(-sd, 0.0f);
    float2 outward2D = float2(0.0f, -1.0f);
    if (inward < uniforms.opticsParams1.w) {
        float slope = 2.0f * uniforms.solverGeom.x * sign(uNorm) * closest.closestXNorm;
        float2 gradNorm = float2(slope, -1.0f) * rsqrt(fma(slope, slope, 1.0f));
        float2 gradPara = float2(
            gradNorm.x - gradNorm.y * (waveSample.derivativeDu * uniforms.parabolaGeom.w),
            gradNorm.y
        );
        float2 gradClosed = mix(float2(0.0f, 1.0f), gradPara, smaxWeight);
        float2 gradCircle = circleDist > 1e-4f ? circleDelta / circleDist : float2(0.0f, -1.0f);
        float2 gradMorph = mix(gradClosed, gradCircle, morph);
        float gradLenSq = dot(gradMorph, gradMorph);
        outward2D = gradLenSq > 1e-8f ? gradMorph * rsqrt(gradLenSq) : float2(0.0f, -1.0f);
    }

    float verticalT = saturate((fragCoord.y - localApexY) * uniforms.bottomGeom.w);
    float innerDisp = evaluateAppleDisplacement(inward, uniforms.opticsParams1);
    float2 circleLensMag = circleDelta * uniforms.lensParams.x;
    float2 paraLensMag = float2(
        clamp(uNorm, -1.0f, 1.0f) * uniforms.lensParams.y,
        (1.0f - verticalT) * uniforms.lensParams.z
    );
    float2 innerCoord = fragCoord - outward2D * innerDisp + circleLensMag + paraLensMag;
    half baseBlurMix = parabolicCubicStep(half(saturate(fma(inward, uniforms.glowParams.w, -0.375f)))) * half(uniforms.lensParams.w);
    half3 innerRgb = sampleRefractedInnerRgb(
        backdropTex,
        blurredBackdropTex,
        innerCoord,
        outward2D,
        inward,
        baseBlurMix,
        invViewport,
        uniforms
    );
    half3 wideFill = blurredBackdropTex.sample(parabolicLinearClampSampler, fragCoord * invViewport).rgb;
    half3 glassBodyRgb = mix(
        applyAppleClearFace(innerRgb, uniforms),
        applyAppleClearFace(wideFill, uniforms),
        half(uniforms.clearFaceConst.w)
    );
    if (uniforms.oceanCrestMulAndWeight.w > 0.001f) {
        half rimInsetMask = parabolicCubicStep(half(saturate(inward * uniforms.oceanDeltaMulAndInvRimInset.w)));
        glassBodyRgb = applyOceanTint(glassBodyRgb, verticalT, rimInsetMask, uniforms);
    }
    if (uniforms.glowParams.z > 0.0001f) {
        glassBodyRgb = applyChargeGlow(glassBodyRgb, fragCoord, uniforms);
    }
    float absOutY = fabs(outward2D.y);
    if (inward < uniforms.rimParams1.z && absOutY > 0.17364818f) {
        glassBodyRgb = applySpecularRim(glassBodyRgb, inward, absOutY, uniforms);
    }
    half3 composedRgb = coverage < 1.0h ? mix(backdropRgb, glassBodyRgb, coverage) : glassBodyRgb;
    return half4(saturate(composedRgb), 1.0h);
}
