#include <metal_stdlib>
using namespace metal;

constant int parabolicDomeMode [[function_constant(0)]];
constant bool parabolicDomeModeDefined = is_function_constant_defined(parabolicDomeMode);

struct ParabolicDomeVertexOut {
    float4 position [[position]];
    float2 texCoord;
};

struct ParabolicRectVertexOut {
    float4 position [[position]];
};

struct ParabolicRectsUniforms {
    float4 invViewport;
    float4 rects[4];
};

static_assert(sizeof(ParabolicRectsUniforms) == 80, "ParabolicRectsUniforms size mismatch");
static_assert(alignof(ParabolicRectsUniforms) == 16, "ParabolicRectsUniforms alignment mismatch");

struct ParabolicDomeUniforms {
    float4 viewportAndMorph;
    float4 parabolaGeometry;
    float4 solverGeometry;
    float4 earlyOutGeometry;
    float4 circleGeometry;
    float4 bottomGeometry;
    float4 shadowParams1;
    float4 shadowParams2;
    float4 shadowTintAndCutoffSquared;
    float4 waveParams;
    float4 lensParams;
    float4 opticsParams1;
    float4 opticsParams2;
    float4 clearFaceConst;
    float4 clearFaceCoefficients;
    float4 glowParams;
    float4 glowColor;
    float4 tintTopScaleAndWeight;
    float4 tintDeltaScaleAndInverseRimInset;
    float4 domeTopHighlightAndGain;
    float4 domeMidTintAndBandGain;
    float4 domeDeepTintDeltaAndGain;
    float4 rimParams1;
    float4 rimParams2;
};

static_assert(sizeof(ParabolicDomeUniforms) == 384, "ParabolicDomeUniforms size mismatch");
static_assert(alignof(ParabolicDomeUniforms) == 16, "ParabolicDomeUniforms alignment mismatch");

struct ParabolicWaveSample {
    float shiftPx;
    float derivativeX;
};

struct ParabolicClosestPoint {
    float normalizedSignedDistance;
    float normalizedClosestX;
};

constexpr sampler parabolicLinearClampSampler(
    coord::normalized,
    address::clamp_to_edge,
    filter::linear
);

constexpr sampler parabolicBlurClampSampler(
    coord::normalized,
    address::clamp_to_edge,
    filter::linear,
    mip_filter::linear
);

struct ParabolicBlurUniforms {
    float4 stepOffsets;
    float4 mipParams;
};

static_assert(sizeof(ParabolicBlurUniforms) == 32, "ParabolicBlurUniforms size mismatch");
static_assert(alignof(ParabolicBlurUniforms) == 16, "ParabolicBlurUniforms alignment mismatch");

constant half3 rec709LumaWeights = half3(0.2126h, 0.7152h, 0.0722h);

static inline half parabolicCubicStep(half rampRatio) {
    return rampRatio * rampRatio * fma(-2.0h, rampRatio, 3.0h);
}

static inline ParabolicWaveSample evaluateParabolicWave(float normalizedX, float4 waveParams) {
    ParabolicWaveSample sample;
    sample.shiftPx = 0.0f;
    sample.derivativeX = 0.0f;
    if (waveParams.w <= 0.01f) {
        return sample;
    }
    float clampedNormalizedX = clamp(normalizedX, -1.25f, 1.25f);
    bool withinClamp = fabs(normalizedX) < 1.25f;
    float crest = waveParams.x * max(0.0f, fma(-0.22f * clampedNormalizedX, clampedNormalizedX, 1.0f));
    float crestDerivative = withinClamp ? (-0.44f * waveParams.x * clampedNormalizedX) : 0.0f;
    float capillary = 0.0f;
    float capillaryDerivative = 0.0f;
    if (fabs(waveParams.y) > 0.001f) {
        float deltaNormalizedX = clampedNormalizedX - waveParams.z;
        float envelope = exp2(-2.0919078f * deltaNormalizedX * deltaNormalizedX);
        float cosAngle;
        float sinAngle = sincos(6.5973446f * deltaNormalizedX, cosAngle);
        float rippleEnvelope = waveParams.y * envelope;
        capillary = rippleEnvelope * cosAngle;
        if (withinClamp) {
            capillaryDerivative = -rippleEnvelope * fma(2.9f * deltaNormalizedX, cosAngle, 6.5973446f * sinAngle);
        }
    }
    sample.shiftPx = crest + capillary;
    sample.derivativeX = crestDerivative + capillaryDerivative;
    return sample;
}

static inline ParabolicClosestPoint solveNormalizedParabola(
    float absNormalizedX,
    float normalizedY,
    float4 solverGeometry
) {
    float normalizedCurvature = solverGeometry.x;
    float depressedCubicP = fma(normalizedY, solverGeometry.y, -solverGeometry.z);
    float depressedCubicQ = absNormalizedX * solverGeometry.w;
    float discriminant = fma(depressedCubicQ, depressedCubicQ, -depressedCubicP * depressedCubicP * depressedCubicP);
    float normalizedClosestX;
    if (discriminant > 0.0f) {
        float cardanoSum = depressedCubicQ + sqrt(discriminant);
        float cubeRootTerm = cardanoSum > 1e-24f ? powr(cardanoSum, 0.33333334f) : 0.0f;
        normalizedClosestX = cubeRootTerm > 0.0f ? max(cubeRootTerm + depressedCubicP / cubeRootTerm, 0.0f) : 0.0f;
    } else {
        float sqrtP = sqrt(max(depressedCubicP, 0.0f));
        float denominator = depressedCubicP * sqrtP;
        float cosRatio = denominator > 1e-12f ? min(depressedCubicQ / denominator, 1.0f) : 1.0f;
        float polynomial = fma(cosRatio, 0.0038946f, -0.0179329f);
        polynomial = fma(polynomial, cosRatio, 0.0437993f);
        polynomial = fma(polynomial, cosRatio, -0.0950500f);
        polynomial = fma(polynomial, cosRatio, 0.3332377f);
        polynomial = fma(polynomial, cosRatio, 1.7320521f);
        normalizedClosestX = polynomial * sqrtP;
    }
    float2 delta = float2(
        absNormalizedX - normalizedClosestX,
        normalizedY - normalizedCurvature * normalizedClosestX * normalizedClosestX
    );
    float distance = length(delta);
    ParabolicClosestPoint result;
    result.normalizedSignedDistance = normalizedY > normalizedCurvature * absNormalizedX * absNormalizedX
        ? -distance
        : distance;
    result.normalizedClosestX = normalizedClosestX;
    return result;
}

static inline half domeShadowFalloff(float normalizedDistance) {
    half clampedDistance = half(clamp(normalizedDistance, -2.0f, 2.0f));
    half clampedDistanceSquared = clampedDistance * clampedDistance;
    half polynomial = fma(0.002954483h, clampedDistanceSquared, -0.034454346h);
    polynomial = fma(polynomial, clampedDistanceSquared, 0.16821289h);
    polynomial = fma(polynomial, clampedDistanceSquared, -0.56054688h);
    return saturate(fma(polynomial, clampedDistance, 0.5h));
}

static inline half3 applyDomeShadow(
    half3 backdropRgb,
    float signedDistance,
    float shiftedSignedDistance,
    constant ParabolicDomeUniforms& uniforms
) {
    half dropProfile = domeShadowFalloff(shiftedSignedDistance * uniforms.shadowParams1.w);
    half contactOcclusion = signedDistance < uniforms.shadowParams2.w
        ? exp2(half(-max(signedDistance, 0.0f) * uniforms.shadowParams2.x))
        : 0.0h;
    half totalShadow = min(
        fma(dropProfile, half(uniforms.shadowParams2.y), contactOcclusion * half(uniforms.shadowParams2.z)),
        0.45h
    );
    return mix(backdropRgb, half3(uniforms.shadowTintAndCutoffSquared.xyz), totalShadow);
}

static inline float evaluateEdgeRefractionOffset(float inward, float4 opticsParams1) {
    if (inward >= opticsParams1.x) {
        return 0.0f;
    }
    float refractionRatio = inward * opticsParams1.y;
    float arc = sqrt(saturate(fma(-refractionRatio, refractionRatio, 2.0f * refractionRatio)));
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

static inline half3 sampleChromaticAberration(
    texture2d<half, access::sample> sharpTex,
    texture2d<half, access::sample> blurTex,
    float2 centerUv,
    float2 stepUv,
    half blurMix
) {
    float2 stepHalf = stepUv * 0.5f;

    half3 tapPos2 = sharpTex.sample(parabolicLinearClampSampler, centerUv + stepUv).rgb;
    half3 tapPos1 = sharpTex.sample(parabolicLinearClampSampler, centerUv + stepHalf).rgb;
    half3 tapZero = sharpTex.sample(parabolicLinearClampSampler, centerUv).rgb;
    half3 tapNeg1 = sharpTex.sample(parabolicLinearClampSampler, centerUv - stepHalf).rgb;
    half3 tapNeg2 = sharpTex.sample(parabolicLinearClampSampler, centerUv - stepUv).rgb;

    half redChannel = fma(tapPos2.r, 0.55h, fma(tapPos1.r, 0.40h, tapZero.r * 0.05h));
    half greenChannel = fma(
        tapPos2.g + tapNeg2.g,
        0.025h,
        fma(tapPos1.g + tapNeg1.g, 0.225h, tapZero.g * 0.50h)
    );
    half blueChannel = fma(tapNeg2.b, 0.55h, fma(tapNeg1.b, 0.40h, tapZero.b * 0.05h));

    half3 sharpRgb = half3(redChannel, greenChannel, blueChannel);
    if (blurMix <= 0.005h) {
        return sharpRgb;
    }

    float2 stepThreeQuarter = stepUv * 0.75f;
    half3 blurPos = blurTex.sample(parabolicLinearClampSampler, centerUv + stepThreeQuarter).rgb;
    half3 blurNeg = blurTex.sample(parabolicLinearClampSampler, centerUv - stepThreeQuarter).rgb;
    half3 blurRgb = half3(
        blurPos.r,
        (blurPos.g + blurNeg.g) * 0.5h,
        blurNeg.b
    );
    return mix(sharpRgb, blurRgb, blurMix);
}

static inline half3 applyClearSurfaceTone(
    half3 colorRgb,
    constant ParabolicDomeUniforms& uniforms
) {
    half luma = dot(colorRgb, rec709LumaWeights);
    half darkLumaCompression = half(uniforms.clearFaceCoefficients.x);
    half chromaLinearCoeff = half(uniforms.clearFaceCoefficients.y);
    half chromaQuadraticCoeff = half(uniforms.clearFaceCoefficients.z);
    half lumaBiasCoeff = half(uniforms.clearFaceCoefficients.w);
    half3 surfaceTintOffset = half3(uniforms.clearFaceConst.xyz);
    if (darkLumaCompression > 0.0h) {
        half lumaCompress = fma(-luma, darkLumaCompression, 1.0h);
        half chromaScale = lumaCompress * fma(chromaQuadraticCoeff, lumaCompress, chromaLinearCoeff);
        half lumaBias = fma(lumaBiasCoeff, lumaCompress, -chromaScale) * luma;
        return saturate(fma(colorRgb, chromaScale, surfaceTintOffset + lumaBias));
    }
    return saturate(fma(colorRgb, chromaLinearCoeff, fma(lumaBiasCoeff, luma, surfaceTintOffset.x)));
}

static inline half3 applyDomeTint(
    half3 surfaceRgb,
    float verticalT,
    half rimInsetMask,
    constant ParabolicDomeUniforms& uniforms
) {
    half blueRamp = parabolicCubicStep(half(saturate(fma(verticalT, 1.7241379f, -0.4137931f)))) * rimInsetMask;
    half deepRamp = parabolicCubicStep(half(saturate(fma(verticalT, 2.0f, -0.96f))));
    half transmitRamp = parabolicCubicStep(half(saturate(fma(verticalT, 1.6666666f, -0.3f))));

    half3 transmissionScale = fma(
        half3(uniforms.tintDeltaScaleAndInverseRimInset.xyz),
        half3(transmitRamp),
        half3(uniforms.tintTopScaleAndWeight.xyz)
    );
    half3 transmittedRgb = surfaceRgb * transmissionScale;

    half topHighlightWeight = 1.0h - parabolicCubicStep(half(saturate(verticalT * 2.0833333f)));
    half bandRise = parabolicCubicStep(half(saturate(fma(verticalT, 3.125f, -0.0625f))));
    half bandFall = 1.0h - parabolicCubicStep(half(saturate(fma(verticalT, 2.5f, -0.8f))));
    half whiteTransitionBand = bandRise * bandFall;
    half topHighlightOpacity = min(
        fma(
            topHighlightWeight,
            half(uniforms.domeTopHighlightAndGain.w),
            whiteTransitionBand * half(uniforms.domeMidTintAndBandGain.w)
        ),
        0.46h
    );
    half3 highlightedRgb = mix(
        transmittedRgb,
        half3(uniforms.domeTopHighlightAndGain.xyz),
        topHighlightOpacity
    );

    half3 domeAccentBlue = fma(
        half3(uniforms.domeDeepTintDeltaAndGain.xyz),
        half3(deepRamp),
        half3(uniforms.domeMidTintAndBandGain.xyz)
    );
    return mix(highlightedRgb, domeAccentBlue, blueRamp * half(uniforms.domeDeepTintDeltaAndGain.w));
}

static inline half3 applyInnerGlow(
    half3 surfaceRgb,
    float2 fragCoord,
    constant ParabolicDomeUniforms& uniforms
) {
    float2 normalizedGlowDelta = (fragCoord - float2(uniforms.circleGeometry.x, uniforms.glowParams.x))
        * uniforms.glowParams.y;
    float glowDistanceSquared = dot(normalizedGlowDelta, normalizedGlowDelta);
    if (glowDistanceSquared < 1.0f) {
        float glowDistance = sqrt(glowDistanceSquared);
        half glowRamp = 1.0h - parabolicCubicStep(half(saturate(fma(glowDistance, 1.1764706f, -0.1764706f))));
        half glowAlpha = min(glowRamp * half(uniforms.glowParams.z), 0.42h);
        surfaceRgb = mix(surfaceRgb, half3(uniforms.glowColor.rgb), glowAlpha);
    }
    return surfaceRgb;
}

static inline half3 applySpecularRim(
    half3 surfaceRgb,
    float inward,
    float absOutY,
    constant ParabolicDomeUniforms& uniforms
) {
    float sharpRatio = saturate(inward * uniforms.rimParams1.x);
    float sharpFade = 1.0f - sharpRatio * sharpRatio * fma(-2.0f, sharpRatio, 3.0f);
    sharpFade *= sharpFade;
    float sharpRaw = sharpFade * saturate(fma(absOutY, 1.2101383f, -0.2101383f));
    float sharpEdge = sharpRaw / fma(-0.65f, sharpRaw, 1.65f);

    float diffuseRatio = 1.0f - saturate(inward * uniforms.rimParams1.y);
    float diffuseFade = diffuseRatio * diffuseRatio * diffuseRatio;
    float diffuseRaw = diffuseFade * saturate(fma(absOutY, 2.2685660f, -1.2685660f));
    float diffuseEdge = diffuseRaw / fma(-1.8f, diffuseRaw, 2.8f);

    half highlightFactor = min(
        fma(half(sharpEdge), half(uniforms.rimParams2.x), half(diffuseEdge) * half(uniforms.rimParams2.y)),
        half(uniforms.rimParams2.z)
    );
    surfaceRgb = saturate(
        surfaceRgb * fma(half3(highlightFactor), fma(-2.0h, surfaceRgb, half3(3.0h)), half3(1.0h))
    );
    half rimHighlightMix = min(
        fma(half(sharpEdge), half(uniforms.rimParams1.w), half(diffuseEdge) * 0.22h),
        0.92h
    );
    return mix(surfaceRgb, half3(0.95h, 0.985h, 1.0h), rimHighlightMix);
}

static inline half3 sampleRefractedInnerRgb(
    texture2d<half, access::sample> backdropTex,
    texture2d<half, access::sample> blurredBackdropTex,
    float2 innerCoord,
    float2 outward2D,
    float inward,
    half baseBlurMix,
    float2 invViewport,
    constant ParabolicDomeUniforms& uniforms
) {
    float2 innerUv = innerCoord * invViewport;
    if (inward < uniforms.opticsParams2.w) {
        float aberrationRatio = inward * uniforms.opticsParams2.z;
        float aberrationProfile = 1.0f - sqrt(saturate(fma(-aberrationRatio, aberrationRatio, 2.0f * aberrationRatio)));
        float2 aberrationStepUv = outward2D * (uniforms.opticsParams2.x * aberrationProfile) * invViewport;
        half3 innerRgb = sampleChromaticAberration(
            backdropTex,
            blurredBackdropTex,
            innerUv,
            aberrationStepUv,
            baseBlurMix
        );
        if (uniforms.opticsParams2.y > 0.0f) {
            half aberrationLuma = dot(innerRgb, rec709LumaWeights);
            half chromaGain = fma(half(uniforms.opticsParams2.y), half(aberrationProfile), 1.0h);
            innerRgb = saturate(fma(innerRgb - half3(aberrationLuma), half3(chromaGain), half3(aberrationLuma)));
        }
        return innerRgb;
    }
    return sampleBlendedBackdropUv(backdropTex, blurredBackdropTex, innerUv, baseBlurMix);
}

vertex ParabolicDomeVertexOut parabolicDomeVertex(uint vertexId [[vertex_id]]) {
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
    ParabolicDomeVertexOut output;
    output.position = float4(positions[vertexId], 0.0f, 1.0f);
    output.texCoord = texCoords[vertexId];
    return output;
}

vertex ParabolicRectVertexOut parabolicRectVertex(
    uint vertexId [[vertex_id]],
    uint instanceId [[instance_id]],
    constant ParabolicRectsUniforms& rectUniforms [[buffer(0)]]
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

fragment half4 parabolicDomeBlurFragment(
    ParabolicDomeVertexOut input [[stage_in]],
    constant ParabolicBlurUniforms& blurUniforms [[buffer(0)]],
    texture2d<half, access::sample> sourceTex [[texture(0)]]
) {
    float2 uv = input.texCoord;
    float2 innerStep = blurUniforms.stepOffsets.xy;
    float2 outerStep = blurUniforms.stepOffsets.zw;
    float mipLevel = blurUniforms.mipParams.x;
    half3 center = sourceTex.sample(parabolicBlurClampSampler, uv, level(mipLevel)).rgb;
    half3 inner = sourceTex.sample(parabolicBlurClampSampler, uv - innerStep, level(mipLevel)).rgb
        + sourceTex.sample(parabolicBlurClampSampler, uv + innerStep, level(mipLevel)).rgb;
    half3 outer = sourceTex.sample(parabolicBlurClampSampler, uv - outerStep, level(mipLevel)).rgb
        + sourceTex.sample(parabolicBlurClampSampler, uv + outerStep, level(mipLevel)).rgb;
    half3 blurredRgb = fma(outer, 0.033569h, fma(inner, 0.323730h, center * 0.285400h));
    return half4(blurredRgb, 1.0h);
}

fragment half4 parabolicDomeFragment(
    ParabolicRectVertexOut input [[stage_in]],
    constant ParabolicDomeUniforms& uniforms [[buffer(0)]],
    texture2d<half, access::sample> backdropTex [[texture(0)]],
    texture2d<half, access::sample> blurredBackdropTex [[texture(1)]]
) {
    float2 fragCoord = input.position.xy;
    uint2 pixelCoord = uint2(fragCoord);
    float2 invViewport = uniforms.viewportAndMorph.xy;
    float shadowCutoff = uniforms.shadowParams1.x;
    int activeDomeMode = parabolicDomeModeDefined
        ? parabolicDomeMode
        : (uniforms.viewportAndMorph.z >= 0.999f ? 1 : (uniforms.viewportAndMorph.z <= 0.001f ? 0 : 2));

    if (activeDomeMode == 1) {
        float2 circleDelta = fragCoord - uniforms.circleGeometry.xy;
        float circleDistanceSquared = dot(circleDelta, circleDelta);
        if (circleDistanceSquared > uniforms.circleGeometry.w) {
            return backdropTex.read(pixelCoord);
        }
        float circleDistance = sqrt(circleDistanceSquared);
        float signedDistance = circleDistance - uniforms.circleGeometry.z;
        half coverage = half(saturate(fma(-signedDistance, uniforms.shadowParams1.y, 0.5f)));
        half3 backdropRgb = half3(0.0h);
        if (coverage < 1.0h) {
            backdropRgb = backdropTex.read(pixelCoord).rgb;
            float shiftedSignedDistance = length(float2(circleDelta.x, circleDelta.y - uniforms.shadowParams1.z))
                - uniforms.circleGeometry.z;
            backdropRgb = applyDomeShadow(backdropRgb, signedDistance, shiftedSignedDistance, uniforms);
            if (coverage <= 0.001h) {
                return half4(saturate(backdropRgb), 1.0h);
            }
        }

        float inward = max(-signedDistance, 0.0f);
        float2 outward2D = float2(0.0f, -1.0f);
        if (inward < uniforms.opticsParams1.w && circleDistance > 1e-4f) {
            outward2D = circleDelta / circleDistance;
        }
        float refractionOffset = evaluateEdgeRefractionOffset(inward, uniforms.opticsParams1);
        float2 innerCoord = fragCoord - outward2D * refractionOffset + circleDelta * uniforms.lensParams.x;
        half baseBlurMix = parabolicCubicStep(half(saturate(fma(inward, uniforms.glowParams.w, -0.375f))))
            * half(uniforms.lensParams.w);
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
        half3 blendedSurfaceRgb = mix(innerRgb, wideFill, half(uniforms.clearFaceConst.w));
        half3 surfaceRgb = applyClearSurfaceTone(blendedSurfaceRgb, uniforms);
        if (uniforms.glowParams.z > 0.0001f) {
            surfaceRgb = applyInnerGlow(surfaceRgb, fragCoord, uniforms);
        }
        float absOutY = fabs(outward2D.y);
        if (inward < uniforms.rimParams1.z && absOutY > 0.17364818f) {
            surfaceRgb = applySpecularRim(surfaceRgb, inward, absOutY, uniforms);
        }
        half3 composedRgb = coverage < 1.0h ? mix(backdropRgb, surfaceRgb, coverage) : surfaceRgb;
        return half4(saturate(composedRgb), 1.0h);
    }

    if (activeDomeMode == 0) {
        float deltaX = fragCoord.x - uniforms.parabolaGeometry.x;
        float apexLowerBound = uniforms.earlyOutGeometry.x - fragCoord.y;
        if (apexLowerBound > shadowCutoff) {
            return backdropTex.read(pixelCoord);
        }
        float tangentGap = fma(uniforms.earlyOutGeometry.y * deltaX, deltaX, apexLowerBound);
        if (tangentGap > 0.0f
            && tangentGap * tangentGap > uniforms.shadowTintAndCutoffSquared.w
                * fma(uniforms.earlyOutGeometry.z * deltaX, deltaX, 1.0f)) {
            return backdropTex.read(pixelCoord);
        }

        float normalizedX = deltaX * uniforms.parabolaGeometry.w;
        float absNormalizedX = fabs(normalizedX);
        ParabolicWaveSample waveSample = evaluateParabolicWave(normalizedX, uniforms.waveParams);
        float localApexY = uniforms.parabolaGeometry.y + waveSample.shiftPx;
        float normalizedY = (fragCoord.y - localApexY) * uniforms.parabolaGeometry.w;

        float shiftedX = absNormalizedX + uniforms.earlyOutGeometry.w;
        if (normalizedY >= fma(uniforms.solverGeometry.x * shiftedX, shiftedX, uniforms.earlyOutGeometry.w)) {
            float verticalT = saturate((fragCoord.y - localApexY) * uniforms.bottomGeometry.w);
            float2 parabolaLensOffset = float2(
                clamp(normalizedX, -1.0f, 1.0f) * uniforms.lensParams.y,
                (1.0f - verticalT) * uniforms.lensParams.z
            );
            half3 innerRgb = sampleBlendedBackdropUv(
                backdropTex,
                blurredBackdropTex,
                (fragCoord + parabolaLensOffset) * invViewport,
                half(uniforms.lensParams.w)
            );
            half3 wideFill = blurredBackdropTex.sample(parabolicLinearClampSampler, fragCoord * invViewport).rgb;
            half3 blendedSurfaceRgb = mix(innerRgb, wideFill, half(uniforms.clearFaceConst.w));
            half3 surfaceRgb = applyClearSurfaceTone(blendedSurfaceRgb, uniforms);
            if (uniforms.tintTopScaleAndWeight.w > 0.001f) {
                surfaceRgb = applyDomeTint(surfaceRgb, verticalT, 1.0h, uniforms);
            }
            return half4(saturate(surfaceRgb), 1.0h);
        }

        ParabolicClosestPoint closest = solveNormalizedParabola(absNormalizedX, normalizedY, uniforms.solverGeometry);
        float signedDistance = closest.normalizedSignedDistance * uniforms.parabolaGeometry.z;
        if (signedDistance > shadowCutoff) {
            return backdropTex.read(pixelCoord);
        }

        half coverage = half(saturate(fma(-signedDistance, uniforms.shadowParams1.y, 0.5f)));
        half3 backdropRgb = half3(0.0h);
        if (coverage < 1.0h) {
            backdropRgb = backdropTex.read(pixelCoord).rgb;
            float shiftedNormalizedY = (fragCoord.y - uniforms.shadowParams1.z - localApexY)
                * uniforms.parabolaGeometry.w;
            float shiftedSignedDistance = solveNormalizedParabola(
                absNormalizedX,
                shiftedNormalizedY,
                uniforms.solverGeometry
            ).normalizedSignedDistance * uniforms.parabolaGeometry.z;
            backdropRgb = applyDomeShadow(backdropRgb, signedDistance, shiftedSignedDistance, uniforms);
            if (coverage <= 0.001h) {
                return half4(saturate(backdropRgb), 1.0h);
            }
        }

        float inward = max(-signedDistance, 0.0f);
        float2 outward2D = float2(0.0f, -1.0f);
        if (inward < uniforms.opticsParams1.w) {
            float slope = 2.0f * uniforms.solverGeometry.x * sign(normalizedX) * closest.normalizedClosestX;
            float2 parabolaGradient = float2(slope, -1.0f) * rsqrt(fma(slope, slope, 1.0f));
            float2 waveAdjustedGradient = float2(
                parabolaGradient.x - parabolaGradient.y * (waveSample.derivativeX * uniforms.parabolaGeometry.w),
                parabolaGradient.y
            );
            float gradientLengthSquared = dot(waveAdjustedGradient, waveAdjustedGradient);
            outward2D = gradientLengthSquared > 1e-8f
                ? waveAdjustedGradient * rsqrt(gradientLengthSquared)
                : float2(0.0f, -1.0f);
        }

        float verticalT = saturate((fragCoord.y - localApexY) * uniforms.bottomGeometry.w);
        float refractionOffset = evaluateEdgeRefractionOffset(inward, uniforms.opticsParams1);
        float2 parabolaLensOffset = float2(
            clamp(normalizedX, -1.0f, 1.0f) * uniforms.lensParams.y,
            (1.0f - verticalT) * uniforms.lensParams.z
        );
        float2 innerCoord = fragCoord - outward2D * refractionOffset + parabolaLensOffset;
        half baseBlurMix = parabolicCubicStep(half(saturate(fma(inward, uniforms.glowParams.w, -0.375f))))
            * half(uniforms.lensParams.w);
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
        half3 blendedSurfaceRgb = mix(innerRgb, wideFill, half(uniforms.clearFaceConst.w));
        half3 surfaceRgb = applyClearSurfaceTone(blendedSurfaceRgb, uniforms);
        if (uniforms.tintTopScaleAndWeight.w > 0.001f) {
            half rimInsetMask = parabolicCubicStep(half(saturate(inward * uniforms.tintDeltaScaleAndInverseRimInset.w)));
            surfaceRgb = applyDomeTint(surfaceRgb, verticalT, rimInsetMask, uniforms);
        }
        float absOutY = fabs(outward2D.y);
        if (inward < uniforms.rimParams1.z && absOutY > 0.17364818f) {
            surfaceRgb = applySpecularRim(surfaceRgb, inward, absOutY, uniforms);
        }
        half3 composedRgb = coverage < 1.0h ? mix(backdropRgb, surfaceRgb, coverage) : surfaceRgb;
        return half4(saturate(composedRgb), 1.0h);
    }

    float2 circleDelta = fragCoord - uniforms.circleGeometry.xy;
    float circleDistance = length(circleDelta);
    float circleSignedDistance = circleDistance - uniforms.circleGeometry.z;
    float morph = uniforms.viewportAndMorph.z;
    float parabolaCutoff = (shadowCutoff - morph * circleSignedDistance) * uniforms.viewportAndMorph.w;
    float deltaX = fragCoord.x - uniforms.parabolaGeometry.x;
    float apexLowerBound = uniforms.earlyOutGeometry.x - fragCoord.y;
    float bottomDistance = fragCoord.y - uniforms.bottomGeometry.x;
    if (max(apexLowerBound, bottomDistance) > parabolaCutoff) {
        return backdropTex.read(pixelCoord);
    }
    float tangentGap = fma(uniforms.earlyOutGeometry.y * deltaX, deltaX, apexLowerBound);
    float clampedParabolaCutoff = max(parabolaCutoff, 0.0f);
    if (tangentGap > 0.0f
        && tangentGap * tangentGap > clampedParabolaCutoff * clampedParabolaCutoff
            * fma(uniforms.earlyOutGeometry.z * deltaX, deltaX, 1.0f)) {
        return backdropTex.read(pixelCoord);
    }

    float normalizedX = deltaX * uniforms.parabolaGeometry.w;
    float absNormalizedX = fabs(normalizedX);
    ParabolicWaveSample waveSample = evaluateParabolicWave(normalizedX, uniforms.waveParams);
    float localApexY = uniforms.parabolaGeometry.y + waveSample.shiftPx;
    float normalizedY = (fragCoord.y - localApexY) * uniforms.parabolaGeometry.w;
    ParabolicClosestPoint closest = solveNormalizedParabola(absNormalizedX, normalizedY, uniforms.solverGeometry);
    float parabolaDistance = closest.normalizedSignedDistance * uniforms.parabolaGeometry.z;
    float smoothMaxWeight = saturate(0.5f - (bottomDistance - parabolaDistance) * uniforms.bottomGeometry.z);
    float closedParabolaDistance = mix(bottomDistance, parabolaDistance, smoothMaxWeight)
        + uniforms.bottomGeometry.y * smoothMaxWeight * (1.0f - smoothMaxWeight);
    float signedDistance = mix(closedParabolaDistance, circleSignedDistance, morph);
    if (signedDistance > shadowCutoff) {
        return backdropTex.read(pixelCoord);
    }

    half coverage = half(saturate(fma(-signedDistance, uniforms.shadowParams1.y, 0.5f)));
    half3 backdropRgb = half3(0.0h);
    if (coverage < 1.0h) {
        backdropRgb = backdropTex.read(pixelCoord).rgb;
        float shiftedNormalizedY = (fragCoord.y - uniforms.shadowParams1.z - localApexY)
            * uniforms.parabolaGeometry.w;
        float shiftedParabolaDistance = solveNormalizedParabola(
            absNormalizedX,
            shiftedNormalizedY,
            uniforms.solverGeometry
        ).normalizedSignedDistance * uniforms.parabolaGeometry.z;
        float shiftedBottomDistance = bottomDistance - uniforms.shadowParams1.z;
        float shiftedSmoothMaxWeight = saturate(
            0.5f - (shiftedBottomDistance - shiftedParabolaDistance) * uniforms.bottomGeometry.z
        );
        float shiftedClosedParabolaDistance = mix(
            shiftedBottomDistance,
            shiftedParabolaDistance,
            shiftedSmoothMaxWeight
        ) + uniforms.bottomGeometry.y * shiftedSmoothMaxWeight * (1.0f - shiftedSmoothMaxWeight);
        float shiftedCircleDistance = length(float2(circleDelta.x, circleDelta.y - uniforms.shadowParams1.z))
            - uniforms.circleGeometry.z;
        float shiftedSignedDistance = mix(shiftedClosedParabolaDistance, shiftedCircleDistance, morph);
        backdropRgb = applyDomeShadow(backdropRgb, signedDistance, shiftedSignedDistance, uniforms);
        if (coverage <= 0.001h) {
            return half4(saturate(backdropRgb), 1.0h);
        }
    }

    float inward = max(-signedDistance, 0.0f);
    float2 outward2D = float2(0.0f, -1.0f);
    if (inward < uniforms.opticsParams1.w) {
        float slope = 2.0f * uniforms.solverGeometry.x * sign(normalizedX) * closest.normalizedClosestX;
        float2 parabolaGradient = float2(slope, -1.0f) * rsqrt(fma(slope, slope, 1.0f));
        float2 waveAdjustedGradient = float2(
            parabolaGradient.x - parabolaGradient.y * (waveSample.derivativeX * uniforms.parabolaGeometry.w),
            parabolaGradient.y
        );
        float2 closedGradient = mix(float2(0.0f, 1.0f), waveAdjustedGradient, smoothMaxWeight);
        float2 circleGradient = circleDistance > 1e-4f ? circleDelta / circleDistance : float2(0.0f, -1.0f);
        float2 morphedGradient = mix(closedGradient, circleGradient, morph);
        float gradientLengthSquared = dot(morphedGradient, morphedGradient);
        outward2D = gradientLengthSquared > 1e-8f
            ? morphedGradient * rsqrt(gradientLengthSquared)
            : float2(0.0f, -1.0f);
    }

    float verticalT = saturate((fragCoord.y - localApexY) * uniforms.bottomGeometry.w);
    float refractionOffset = evaluateEdgeRefractionOffset(inward, uniforms.opticsParams1);
    float2 circleLensOffset = circleDelta * uniforms.lensParams.x;
    float2 parabolaLensOffset = float2(
        clamp(normalizedX, -1.0f, 1.0f) * uniforms.lensParams.y,
        (1.0f - verticalT) * uniforms.lensParams.z
    );
    float2 innerCoord = fragCoord - outward2D * refractionOffset + circleLensOffset + parabolaLensOffset;
    half baseBlurMix = parabolicCubicStep(half(saturate(fma(inward, uniforms.glowParams.w, -0.375f))))
        * half(uniforms.lensParams.w);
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
    half3 blendedSurfaceRgb = mix(innerRgb, wideFill, half(uniforms.clearFaceConst.w));
    half3 surfaceRgb = applyClearSurfaceTone(blendedSurfaceRgb, uniforms);
    if (uniforms.tintTopScaleAndWeight.w > 0.001f) {
        half rimInsetMask = parabolicCubicStep(half(saturate(inward * uniforms.tintDeltaScaleAndInverseRimInset.w)));
        surfaceRgb = applyDomeTint(surfaceRgb, verticalT, rimInsetMask, uniforms);
    }
    if (uniforms.glowParams.z > 0.0001f) {
        surfaceRgb = applyInnerGlow(surfaceRgb, fragCoord, uniforms);
    }
    float absOutY = fabs(outward2D.y);
    if (inward < uniforms.rimParams1.z && absOutY > 0.17364818f) {
        surfaceRgb = applySpecularRim(surfaceRgb, inward, absOutY, uniforms);
    }
    half3 composedRgb = coverage < 1.0h ? mix(backdropRgb, surfaceRgb, coverage) : surfaceRgb;
    return half4(saturate(composedRgb), 1.0h);
}
