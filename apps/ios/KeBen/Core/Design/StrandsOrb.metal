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

static inline half sstepHalf(half edge0, half edge1, half value) {
    half ratio = saturate((value - edge0) / (edge1 - edge0));
    return ratio * ratio * (3.0h - 2.0h * ratio);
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

static inline half3 grad4(
    half3 color0,
    half3 color1,
    half3 color2,
    half3 color3,
    half stop1,
    half stop2,
    half factor
) {
    half3 blended = mix(color0, color1, sstepHalf(0.0h, stop1, factor));
    blended = mix(blended, color2, sstepHalf(stop1, stop2, factor));
    return mix(blended, color3, sstepHalf(stop2, 1.0h, factor));
}

static inline float sheetFillOnly(float offset, float height, float sigma, float isLight) {
    float invSigma = 1.0f / sigma;
    float fill = 0.5f * (fastErf(offset * invSigma) - fastErf((offset - height) * invSigma)) / height;
    float edgeWidth = 0.04f * height;
    float edgeSigma = sqrt(sigma * sigma + 0.25f * edgeWidth * edgeWidth);
    float edgeDist = (offset - height + 0.5f * edgeWidth) / edgeSigma;
    float edgeGlow = exp(-edgeDist * edgeDist) / (edgeSigma * 1.7724539f);
    return 0.6f * fill * (1.0f - 0.55f * isLight) + (0.056704f * edgeGlow) * (1.0f + 1.3f * isLight);
}

static inline float2 sheetWeights(
    float offset,
    float height,
    float sigma,
    float sigmaBlur,
    bool hasRidges,
    float isLight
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
    float lightScale = 1.0f + 1.3f * isLight;
    float fillScale = 0.6f * (1.0f - 0.55f * isLight);
    float sharpWeight = fillScale * fillSharp + (0.056704f * edgeGlowSharp + ridgeWeight) * lightScale;

    float invSigmaBlur = 1.0f / sigmaBlur;
    float fillBlur = 0.5f * (fastErf(offset * invSigmaBlur) - fastErf((offset - height) * invSigmaBlur)) * invHeight;
    float edgeSigmaBlur = sqrt(sigmaBlur * sigmaBlur + 0.25f * edgeWidth * edgeWidth);
    float edgeDistBlur = (offset - height + 0.5f * edgeWidth) / edgeSigmaBlur;
    float edgeGlowBlur = exp(-edgeDistBlur * edgeDistBlur) / (edgeSigmaBlur * 1.7724539f);
    float blurWeight = fillScale * fillBlur + (0.056704f * edgeGlowBlur) * lightScale;

    return float2(sharpWeight, blurWeight);
}

static inline half3 lightInk(half3 totalLight, half halo, half3 body, half3 warmWhite) {
    half luminance = dot(totalLight, half3(0.2126h, 0.7152h, 0.0722h));
    half coverage = 1.0h - exp(-luminance * 2.6h);
    half maxChannel = max(max(totalLight.r, max(totalLight.g, totalLight.b)), 1e-4h);
    half3 hue = totalLight / maxChannel;
    half minHue = saturate(min(hue.r, min(hue.g, hue.b)));
    half whiteness = minHue * sqrt(minHue);
    half3 ink = hue * hue * 0.88h;
    half coreAmount = whiteness * smoothstep(0.05h, 2.2h, luminance) * 0.92h;
    half3 cream = mix(
        mix(warmWhite, half3(1.0h), 0.3h),
        half3(1.0h, 0.985h, 0.95h),
        smoothstep(1.2h, 3.5h, luminance)
    );
    half3 surface = mix(body, half3(0.66h, 0.69h, 0.76h), halo * 0.32h);
    surface = mix(surface, ink, coverage * (1.0h - whiteness));
    return mix(surface, cream, saturate(coreAmount));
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
    float isLight = uniforms.params4.w;

    float2 resolution = uniforms.resolution.xy;
    float minDimension = min(resolution.x, resolution.y);
    float2 fragCoord = float2(input.position.x, resolution.y - input.position.y);
    float2 orbCoord = ((fragCoord - 0.5f * resolution) / minDimension) / radiusEff;
    float rhoSquared = dot(orbCoord, orbCoord);
    float outerLimit = 1.0f + 2.0f * pixelStep;

    if (rhoSquared > outerLimit * outerLimit) {
        if (isLight < 0.5f) {
            return half4(0.0h);
        }
        float rhoOut = sqrt(rhoSquared);
        float shadowDist = (rhoOut - 0.985f) * 14.285714f;
        float shadowAlpha = 0.07f * exp(-shadowDist * shadowDist)
            * smoothstep(-0.6f, 0.4f, -orbCoord.y)
            * appear
            * opacity;
        return half4(0.0h, 0.0h, 0.0h, half(shadowAlpha));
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

    half3 warmWhite = half3(uniforms.palette[3].xyz);
    float warmHeight = max(fabs(warmHeightSigned), 1e-4f);
    float warmOffset = coordY - axisY;
    float2 warmWeights = sheetWeights(warmOffset, warmHeight, sigma, sigmaBlur, true, isLight);
    half warmFraction = half(saturate(warmOffset / warmHeight));
    half3 warmGrad = grad4(
        warmWhite,
        half3(uniforms.palette[2].xyz),
        half3(uniforms.palette[1].xyz),
        half3(uniforms.palette[7].xyz),
        0.2351h,
        0.5643h,
        warmFraction
    );
    warmGrad = mix(
        warmGrad,
        half3(uniforms.palette[0].xyz),
        sstepHalf(0.75h, 1.0h, warmFraction) * half(sstep(0.196f, 0.3376f, warmHeightSigned))
    );
    half3 warmMean = half3(uniforms.palette[9].xyz);
    half3 warmColor = mix(warmGrad, warmMean, half(sstep(0.3f, 1.2f, sigma / warmHeight)));
    half3 warmColorBlur = mix(warmGrad, warmMean, half(sstep(0.3f, 1.2f, sigmaBlur / warmHeight)));

    float coolHeight = max(fabs(coolHeightSigned), 1e-4f);
    float coolSign = coolHeightSigned >= 0.0f ? 1.0f : -1.0f;
    float coolOffset = warmOffset * coolSign;
    float2 coolWeights = sheetWeights(coolOffset, coolHeight, sigma, sigmaBlur, false, isLight);
    half coolFraction = half(saturate(coolOffset / coolHeight));
    half3 coolGrad = grad4(
        half3(uniforms.palette[8].xyz),
        half3(uniforms.palette[4].xyz),
        half3(uniforms.palette[5].xyz),
        half3(uniforms.palette[6].xyz),
        0.15h,
        0.7931h,
        coolFraction
    );
    half3 coolMean = half3(uniforms.palette[10].xyz);
    half3 coolColor = mix(coolGrad, coolMean, half(sstep(0.3f, 1.2f, sigma / coolHeight)));
    half3 coolColorBlur = mix(coolGrad, coolMean, half(sstep(0.3f, 1.2f, sigmaBlur / coolHeight)));

    float warmMaskScale = 0.2101f * endMask;
    float coolMaskScale = 0.28f * endMask;
    half3 sharpLight = warmColor * half(warmWeights.x * warmMaskScale)
        + coolColor * half(coolWeights.x * coolMaskScale);
    half3 blurLight = warmColorBlur * half(warmWeights.y * warmMaskScale)
        + coolColorBlur * half(coolWeights.y * coolMaskScale);

    if (bend > 0.12f) {
        float dispShift = 0.023f * bend * coordY;
        float redWarm = sheetFillOnly(warmOffset - dispShift, warmHeight, sigma, isLight);
        float blueWarm = sheetFillOnly(warmOffset + dispShift, warmHeight, sigma, isLight);
        float redCool = sheetFillOnly(coolOffset - dispShift * coolSign, coolHeight, sigma, isLight);
        float blueCool = sheetFillOnly(coolOffset + dispShift * coolSign, coolHeight, sigma, isLight);
        sharpLight.r = warmColor.r * half(redWarm * warmMaskScale) + coolColor.r * half(redCool * coolMaskScale);
        sharpLight.b = warmColor.b * half(blueWarm * warmMaskScale) + coolColor.b * half(blueCool * coolMaskScale);
    }

    float glowWidth = sqrt(0.0256f + coolEnvelope * coolEnvelope * cosPhase * cosPhase);
    float glowDist = warmOffset / glowWidth;
    half3 glowLight = half3(1.0h, 0.97h, 0.92h) * half(exp(-glowDist * glowDist) * 0.03402f / glowWidth * endMask);

    float mintX = (coordX - uniforms.params3.z) * 5.40833f;
    float mintY = (coordY - uniforms.params3.w) * uniforms.params4.x;
    glowLight += half3(uniforms.palette[11].xyz) * half(exp(-mintX * mintX - mintY * mintY) * uniforms.params4.y);

    float haloDist = (warmOffset - 0.3f * warmHeightSigned) / (0.07f + 0.45f * warmHeightSigned + 0.3f * coolEnvelope);
    float halo = exp(-haloDist * haloDist) * endMask * appear;

    float introClip = sstep(uniforms.params5.x, uniforms.params5.x - 0.5f, fabs(coordX));
    half3 totalLight = (sharpLight + 0.1728h * blurLight + 1.16h * glowLight) * half(uniforms.params4.z * introClip);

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

    half3 orbColor;
    if (isLight > 0.5f) {
        float lightDot = dot(radialDir * radius, float2(-0.55f, 0.83f));
        half3 body = mix(
            half3(0.885h, 0.893h, 0.915h),
            half3(0.972h, 0.975h, 0.983h),
            half(0.5f + 0.5f * lightDot)
        );
        half fresnel = half(smoothstep(0.8f, 1.0f, radius));
        body = mix(body, half3(0.82h, 0.83h, 0.86h), fresnel * fresnel * 0.5h);
        orbColor = lightInk(totalLight, half(halo), body, warmWhite);
        float specDist = (radius - 0.955f) * 33.3333f;
        float specDot = max(0.0f, dot(radialDir, float2(-0.55f, 0.83f)));
        float specular = exp(-specDist * specDist) * (specDot * specDot * specDot);
        orbColor = mix(orbColor, half3(1.0h), half(saturate(specular * 0.935f + haze * 0.6f)));
        float edgeDist = (1.0f - radius) / (0.01f + 1.2f * pixelStep);
        orbColor *= half(1.0f - 0.12f * exp(-edgeDist * edgeDist));
    } else {
        half3 toneMapped = 1.0h - exp(-totalLight);
        orbColor = half3(0.04h)
            + toneMapped * half(1.0f + 0.11f * bend)
            + half(ring * rimKey * uniforms.params1.y)
            + half(haze) * half3(1.0h, 1.02h, 1.04h);
        orbColor = saturate(orbColor);
        half gray = dot(orbColor, half3(0.2126h, 0.7152h, 0.0722h));
        orbColor = saturate(mix(half3(gray), orbColor, 1.53h));
    }

    half inside = half(saturate((1.0f - rho) / pixelStep + 0.5f) * appear);
    half3 rgb = orbColor * inside;
    half alpha = max(inside * mix(0.92h, 1.0h, half(isLight)), max(max(rgb.r, rgb.g), rgb.b));
    return half4(rgb, alpha) * half(opacity);
}
