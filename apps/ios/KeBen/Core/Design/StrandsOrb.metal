#include <metal_stdlib>
using namespace metal;

struct StrandsOrbVertexOut {
    float4 position [[position]];
};

struct StrandsOrbUniforms {
    float4 resolution;
    float4 params0;
    float4 params1;
    float4 params2;
    float4 params3;
    float4 params4;
    float4 params5;
    float4 palette[12];
};

static_assert(sizeof(StrandsOrbUniforms) == 304, "StrandsOrbUniforms size mismatch");
static_assert(alignof(StrandsOrbUniforms) == 16, "StrandsOrbUniforms alignment mismatch");

static inline float sstep(float edge0, float edge1, float value) {
    float ratio = saturate((value - edge0) / (edge1 - edge0));
    return ratio * ratio * (3.0f - 2.0f * ratio);
}

static inline float fastErf(float value) {
    float magnitude = fabs(value);
    float term = 1.0f + magnitude * (0.278393f + magnitude * (0.230389f + magnitude * (0.000972f + magnitude * 0.078108f)));
    float termSquared = term * term;
    float approx = 1.0f - 1.0f / (termSquared * termSquared);
    return value < 0.0f ? -approx : approx;
}

static inline float fastTanh(float value) {
    float clamped = clamp(value, -3.2f, 3.2f);
    float squared = clamped * clamped;
    return clamped * (27.0f + squared) / (27.0f + 9.0f * squared);
}

static inline float softp(float value) {
    if (value > 0.25f) {
        return value;
    }
    if (value < -0.25f) {
        return 0.0f;
    }
    return 0.03f * log(1.0f + exp(value * 33.333333f));
}

static inline float3 grad4(
    float3 color0,
    float3 color1,
    float3 color2,
    float3 color3,
    float stop1,
    float stop2,
    float factor
) {
    float3 blended = mix(color0, color1, sstep(0.0f, stop1, factor));
    blended = mix(blended, color2, sstep(stop1, stop2, factor));
    return mix(blended, color3, sstep(stop2, 1.0f, factor));
}

static inline float2 sheetFillPair(float offset, float shift, float height, float sigma, float invSigma) {
    float invHeight = 1.0f / height;
    float edgeWidth = 0.04f * height;
    float edgeSigma = sqrt(sigma * sigma + 0.25f * edgeWidth * edgeWidth);
    float invEdgeSigma = 1.0f / edgeSigma;
    float edgeGain = 0.056704f * 0.56418958f * invEdgeSigma;
    float edgeCenter = height - 0.5f * edgeWidth;

    float red = offset - shift;
    float redFill = 0.5f * (fastErf(red * invSigma) - fastErf((red - height) * invSigma)) * invHeight;
    float redEdge = (red - edgeCenter) * invEdgeSigma;
    float blue = offset + shift;
    float blueFill = 0.5f * (fastErf(blue * invSigma) - fastErf((blue - height) * invSigma)) * invHeight;
    float blueEdge = (blue - edgeCenter) * invEdgeSigma;

    return float2(
        0.6f * redFill + edgeGain * exp(-redEdge * redEdge),
        0.6f * blueFill + edgeGain * exp(-blueEdge * blueEdge)
    );
}

static inline float2 sheetWeights(
    float offset,
    float height,
    float sigma,
    float sigmaBlur,
    bool hasRidges
) {
    float invHeight = 1.0f / height;
    float edgeWidth = 0.04f * height;
    float invSigma = 1.0f / sigma;
    float fillSharp = 0.5f * (fastErf(offset * invSigma) - fastErf((offset - height) * invSigma)) * invHeight;
    float edgeSigmaSharp = sqrt(sigma * sigma + 0.25f * edgeWidth * edgeWidth);
    float edgeDistSharp = (offset - height + 0.5f * edgeWidth) / edgeSigmaSharp;
    float edgeGlowSharp = exp(-edgeDistSharp * edgeDistSharp) / (edgeSigmaSharp * 1.7724539f);
    float ridgeWeight = 0.0f;
    if (hasRidges) {
        float ridgeWidth = sqrt(sigma * sigma + 0.0025f * height * height);
        float invRidgeWidth = 1.0f / ridgeWidth;
        float ridgeDist1 = (offset - 0.45f * height) * invRidgeWidth;
        float ridgeDist2 = (offset - 0.241f * height) * invRidgeWidth;
        ridgeWeight = 0.0225676f * (exp(-ridgeDist1 * ridgeDist1) + 0.7f * exp(-ridgeDist2 * ridgeDist2)) * invRidgeWidth;
    }
    float sharpWeight = 0.6f * fillSharp + 0.056704f * edgeGlowSharp + ridgeWeight;

    float invSigmaBlur = 1.0f / sigmaBlur;
    float fillBlur = 0.5f * (fastErf(offset * invSigmaBlur) - fastErf((offset - height) * invSigmaBlur)) * invHeight;
    float edgeSigmaBlur = sqrt(sigmaBlur * sigmaBlur + 0.25f * edgeWidth * edgeWidth);
    float edgeDistBlur = (offset - height + 0.5f * edgeWidth) / edgeSigmaBlur;
    float edgeGlowBlur = exp(-edgeDistBlur * edgeDistBlur) / (edgeSigmaBlur * 1.7724539f);
    float blurWeight = 0.6f * fillBlur + 0.056704f * edgeGlowBlur;

    return float2(sharpWeight, blurWeight);
}

vertex StrandsOrbVertexOut strandsOrbVertex(uint vertexId [[vertex_id]]) {
    float2 positions[3] = {
        float2(-1.0f, -1.0f),
        float2(3.0f, -1.0f),
        float2(-1.0f, 3.0f)
    };
    StrandsOrbVertexOut output;
    output.position = float4(positions[vertexId], 0.0f, 1.0f);
    return output;
}

fragment half4 strandsOrbFragment(
    StrandsOrbVertexOut input [[stage_in]],
    constant StrandsOrbUniforms& uniforms [[buffer(0)]]
) {
    float radiusEff = uniforms.params0.x;
    float pixelStep = uniforms.params0.y;
    float appear = uniforms.params0.z;
    float opacity = uniforms.params0.w;

    float2 resolution = uniforms.resolution.xy;
    float minDimension = min(resolution.x, resolution.y);
    float2 fragCoord = float2(input.position.x, resolution.y - input.position.y);
    float2 orbCoord = ((fragCoord - 0.5f * resolution) / minDimension) / radiusEff;
    float rhoSquared = dot(orbCoord, orbCoord);
    float outerLimit = 1.0f + 2.0f * pixelStep;

    if (rhoSquared > outerLimit * outerLimit) {
        return half4(0.0h);
    }

    float rho = sqrt(rhoSquared);
    float radius = min(rho, 0.9995f);
    float radiusSquared = radius * radius;
    float bend = radiusSquared * radiusSquared * radius;

    float refractK = uniforms.params5.y;
    float scaleFactor = (1.0f - 0.278f * refractK * (1.0f - bend))
        * (1.0f - 0.632f * refractK * bend)
        * uniforms.params5.z;
    float2 refracted = orbCoord * scaleFactor;
    float filterPixel = 0.5f * pixelStep * scaleFactor;

    float coordX = refracted.x;
    float coordY = refracted.y;
    float axisY = ((uniforms.params2.w * coordX + uniforms.params2.z) * coordX + uniforms.params2.y) * coordX
        + uniforms.params2.x;

    float bumpDelta = (coordX - uniforms.params1.w) * 1.4537f;
    float bump = exp(-bumpDelta * bumpDelta);
    float warmHeightSigned = 0.02f + softp(-0.14f + uniforms.params3.x * bump);

    float cosPhase = cos(1.5707963f + uniforms.params5.w * (coordX + 0.0664f) - uniforms.params1.z);
    float envDelta = (coordX - 0.0634f) * 1.45497f;
    float coolEnvelope = (0.0886f + 0.3f * exp(-envDelta * envDelta)) * uniforms.params3.y;
    float coolHeightSigned = -coolEnvelope * fastTanh(cosPhase * 1.666667f);

    float thinDelta = cosPhase * 2.0f;
    float thinSigma = 0.051f * exp(-thinDelta * thinDelta);
    float baseSigma = 0.005f + 0.05f * bend;
    float filterAndThinSquared = filterPixel * filterPixel + thinSigma * thinSigma;
    float sigma = sqrt(baseSigma * baseSigma + filterAndThinSquared);
    float sigmaBlur = sqrt(0.00746496f + filterAndThinSquared);

    float absMaskX = fabs(coordX + 0.0421f) * 2.361275f;
    float endMask = exp(-absMaskX * absMaskX * (0.88f + 0.14f * absMaskX));

    float3 warmWhite = uniforms.palette[3].xyz;
    float warmHeight = max(fabs(warmHeightSigned), 1e-4f);
    float warmOffset = coordY - axisY;
    float2 warmWeights = sheetWeights(warmOffset, warmHeight, sigma, sigmaBlur, true);
    float warmFraction = saturate(warmOffset / warmHeight);
    float3 warmGrad = grad4(
        warmWhite,
        uniforms.palette[2].xyz,
        uniforms.palette[1].xyz,
        uniforms.palette[7].xyz,
        0.2351f,
        0.5643f,
        warmFraction
    );
    warmGrad = mix(
        warmGrad,
        uniforms.palette[0].xyz,
        sstep(0.75f, 1.0f, warmFraction) * sstep(0.196f, 0.3376f, warmHeightSigned)
    );
    float3 warmMean = uniforms.palette[9].xyz;
    float3 warmColor = mix(warmGrad, warmMean, sstep(0.3f, 1.2f, sigma / warmHeight));
    float3 warmColorBlur = mix(warmGrad, warmMean, sstep(0.3f, 1.2f, sigmaBlur / warmHeight));

    float coolHeight = max(fabs(coolHeightSigned), 1e-4f);
    float coolSign = coolHeightSigned >= 0.0f ? 1.0f : -1.0f;
    float coolOffset = warmOffset * coolSign;
    float2 coolWeights = sheetWeights(coolOffset, coolHeight, sigma, sigmaBlur, false);
    float coolFraction = saturate(coolOffset / coolHeight);
    float3 coolGrad = grad4(
        uniforms.palette[8].xyz,
        uniforms.palette[4].xyz,
        uniforms.palette[5].xyz,
        uniforms.palette[6].xyz,
        0.15f,
        0.7931f,
        coolFraction
    );
    float3 coolMean = uniforms.palette[10].xyz;
    float3 coolColor = mix(coolGrad, coolMean, sstep(0.3f, 1.2f, sigma / coolHeight));
    float3 coolColorBlur = mix(coolGrad, coolMean, sstep(0.3f, 1.2f, sigmaBlur / coolHeight));

    float warmMaskScale = 0.2101f * endMask;
    float coolMaskScale = 0.28f * endMask;
    float3 sharpLight = warmColor * (warmWeights.x * warmMaskScale)
        + coolColor * (coolWeights.x * coolMaskScale);
    float3 blurLight = warmColorBlur * (warmWeights.y * warmMaskScale)
        + coolColorBlur * (coolWeights.y * coolMaskScale);

    if (bend > 0.12f) {
        float dispShift = 0.023f * bend * coordY;
        float invSigma = 1.0f / sigma;
        float2 warmPair = sheetFillPair(warmOffset, dispShift, warmHeight, sigma, invSigma);
        float2 coolPair = sheetFillPair(coolOffset, dispShift * coolSign, coolHeight, sigma, invSigma);
        sharpLight.r = warmColor.r * (warmPair.x * warmMaskScale) + coolColor.r * (coolPair.x * coolMaskScale);
        sharpLight.b = warmColor.b * (warmPair.y * warmMaskScale) + coolColor.b * (coolPair.y * coolMaskScale);
    }

    float glowWidth = sqrt(0.0256f + coolEnvelope * coolEnvelope * cosPhase * cosPhase);
    float glowDist = warmOffset / glowWidth;
    float3 glowLight = float3(1.0f, 0.97f, 0.92f) * (exp(-glowDist * glowDist) * 0.03402f / glowWidth * endMask);

    float mintX = (coordX - uniforms.params3.z) * 5.40833f;
    float mintY = (coordY - uniforms.params3.w) * uniforms.params4.x;
    glowLight += uniforms.palette[11].xyz * (exp(-mintX * mintX - mintY * mintY) * uniforms.params4.y);

    float introClip = sstep(uniforms.params5.x, uniforms.params5.x - 0.5f, fabs(coordX));
    float3 totalLight = (sharpLight + 0.1728f * blurLight + 1.16f * glowLight) * (uniforms.params4.z * introClip);

    float2 radialDir = orbCoord / max(rho, 1e-6f);
    float keyTerm1 = max(0.0f, radialDir.x * 0.94f - radialDir.y * 0.34f);
    float keyTerm2 = max(0.0f, -radialDir.x * 0.5f + radialDir.y * 0.87f);
    keyTerm1 *= keyTerm1;
    keyTerm2 *= keyTerm2;
    float rimKey = 0.4f * (keyTerm1 * keyTerm1 * keyTerm1) + 0.2f * (keyTerm2 * keyTerm2 * keyTerm2);

    float ringDist = (radius - 0.985f) * 90.9091f;
    float ring = exp(-ringDist * ringDist);

    float hazeTerm1 = max(0.0f, -radialDir.x * 0.6f + radialDir.y * 0.8f);
    float hazeTerm2 = max(0.0f, radialDir.x * 0.8f - radialDir.y * 0.6f);
    float hazeKey = 0.25f + 0.7f * (hazeTerm1 * hazeTerm1) + (hazeTerm2 * hazeTerm2);
    float hazeDist = (1.0f - radius) * 11.1111f;
    float haze = exp(-hazeDist * hazeDist) * hazeKey * 0.143f;

    float3 toneMapped = 1.0f - exp(-totalLight);
    float3 orbColor = toneMapped * (1.0f + 0.11f * bend)
        + (ring * rimKey * uniforms.params1.y)
        + haze * float3(1.0f, 1.02f, 1.04f);
    orbColor = saturate(orbColor);
    float gray = dot(orbColor, float3(0.2126f, 0.7152f, 0.0722f));
    orbColor = saturate(mix(float3(gray), orbColor, 1.53f));
    orbColor *= 1.0f - smoothstep(0.42f, 0.8f, orbCoord.y);
    float bottomFade = smoothstep(0.08f, 0.98f, -orbCoord.y);
    float bodyShade = mix(0.04f, 0.46f, bottomFade);
    orbColor = mix(float3(bodyShade), float3(1.0f), orbColor);

    float inside = saturate((1.0f - rho) / pixelStep + 0.5f);
    float alpha = mix(1.0f, 0.52f, bottomFade) * inside * appear * saturate(opacity);
    return half4(half3(orbColor * alpha), half(alpha));
}
