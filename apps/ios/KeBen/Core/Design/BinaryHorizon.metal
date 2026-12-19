#include <metal_stdlib>
using namespace metal;

struct HorizonUniforms {
    float4 viewportGeometry;
    float4 skyGeometry;
    float4 gridGeom;
    float4 cellParams;
    float4 animParams;
    float4 renderStyle;
    float4 effectStyle;
    float4 canvasColor;
    float4 viewportInfo;
    float4 touchInfo;
};

struct FullscreenVertexOut {
    float4 position [[position]];
    float2 texCoord;
};

struct HorizonFieldOut {
    half4 color [[color(0)]];
    half4 reveal [[color(1)]];
};

constant half lightRampLuma[4] = {
    0.262866h,
    0.972863h,
    0.815581h,
    0.646996h
};

constant half darkRampLuma[4] = {
    0.108682h,
    0.228582h,
    0.342802h,
    0.646996h
};

struct CellFieldSample {
    half value;
    half alpha;
    half reveal;
};

constexpr sampler linearClampSampler(
    coord::normalized,
    address::clamp_to_edge,
    filter::linear
);

static inline float hash12(float2 point) {
    float3 seed = fract(float3(point.x, point.y, point.x) * 0.1031);
    seed += dot(seed, seed.yzx + 33.33);
    return fract((seed.x + seed.y) * seed.z);
}

static inline half2 hash22(float2 point) {
    float3 seed = fract(float3(point.x, point.y, point.x) * float3(0.1031, 0.103, 0.0973));
    seed += dot(seed, seed.yzx + 33.33);
    return half2(fract((seed.xx + seed.yz) * seed.zy) * 2.0 - 1.0);
}

static inline half valueNoise(float2 point) {
    float2 cell = floor(point);
    half2 fracPart = half2(point - cell);
    half2 smooth = fracPart * fracPart * fracPart * (fracPart * (fracPart * 6.0h - 15.0h) + 10.0h);
    half corner00 = dot(hash22(cell), fracPart);
    half corner10 = dot(hash22(cell + float2(1.0, 0.0)), fracPart - half2(1.0h, 0.0h));
    half corner01 = dot(hash22(cell + float2(0.0, 1.0)), fracPart - half2(0.0h, 1.0h));
    half corner11 = dot(hash22(cell + float2(1.0, 1.0)), fracPart - half2(1.0h, 1.0h));
    return 0.5h + 0.5h * mix(mix(corner00, corner10, smooth.x), mix(corner01, corner11, smooth.x), smooth.y);
}

static inline half lengthSquared(half2 vector) {
    return dot(vector, vector);
}

static inline half fastApproxSqrtSpread(half spreadSq) {
    half guess = 0.18h + 0.82h * spreadSq;
    return 0.5h * (guess + spreadSq / guess);
}

static inline half2 sampleRampLuma(half param, bool isLight) {
    half scaled = clamp(smoothstep(0.3h, 1.0h, param) * 3.0h, 0.0h, 2.999h);
    int stopIndex = min(int(floor(scaled)), 2);
    half fracPart = clamp(scaled - half(stopIndex), 0.0h, 1.0h);
    half luma = isLight
        ? mix(lightRampLuma[stopIndex], lightRampLuma[stopIndex + 1], fracPart)
        : mix(darkRampLuma[stopIndex], darkRampLuma[stopIndex + 1], fracPart);
    return half2(luma, smoothstep(0.0h, 0.38h, param));
}

static inline half2 sampleMixedRampLuma(half2 rampParams, half blendSky, bool isLight) {
    if (blendSky <= 0.0001h) {
        return sampleRampLuma(rampParams.x, isLight);
    }
    if (blendSky >= 0.9999h) {
        return sampleRampLuma(rampParams.y, isLight);
    }
    return mix(sampleRampLuma(rampParams.x, isLight), sampleRampLuma(rampParams.y, isLight), blendSky);
}

static inline CellFieldSample evaluateCellField(
    float2 cellUv,
    float aspect,
    half invSpan,
    half2 invSkyScale,
    half2 sun,
    half archBase,
    half intro,
    bool isLight
) {
    half2 centered = half2((cellUv - 0.5) * float2(aspect, 1.0));
    half normalizedX = centered.x * invSpan;
    half arch = archBase - 0.20h * normalizedX * normalizedX;
    half edge = centered.y - arch;
    if (edge <= -0.135h) {
        CellFieldSample emptySample;
        emptySample.value = 0.0h;
        emptySample.alpha = 0.0h;
        emptySample.reveal = 0.0h;
        return emptySample;
    }

    half rim = 0.38h * smoothstep(-0.135h, 0.42h, edge);
    half spreadSq = lengthSquared((centered - sun) * invSkyScale);
    half sky;
    if (spreadSq <= 0.04h) {
        sky = 0.55h;
    } else if (spreadSq >= 0.9025h) {
        sky = 1.0h;
    } else {
        sky = mix(0.55h, 1.0h, smoothstep(0.2h, 0.95h, fastApproxSqrtSpread(spreadSq)));
    }
    half blendSky = smoothstep(0.18h, 0.62h, edge);
    half order = clamp(edge * 1.3h, 0.0h, 1.0h);

    half reveal = intro >= 0.999h ? 1.0h : clamp((intro * 1.45h - order) * 2.222222h, 0.0h, 1.0h);
    reveal = reveal * reveal * (3.0h - 2.0h * reveal);

    half2 rampParams = clamp(half2(rim, sky) * mix(0.7h, 1.0h, reveal), 0.0h, 1.0h);
    half2 mixedLuma = sampleMixedRampLuma(rampParams, blendSky, isLight);
    half cellAlpha = clamp(mixedLuma.y * reveal, 0.0h, 1.0h);
    half visibleLuma = isLight ? (mixedLuma.x * cellAlpha + (1.0h - cellAlpha)) : (mixedLuma.x * cellAlpha);

    CellFieldSample result;
    result.value = isLight ? clamp((1.0h - visibleLuma) * 1.5h, 0.0h, 1.0h) : visibleLuma;
    result.alpha = cellAlpha;
    result.reveal = reveal;
    return result;
}

static inline half digitZeroSignedDistance(half2 glyphCoord) {
    half2 boxDelta = abs(glyphCoord) - half2(0.056h, 0.132h);
    half outer = length(max(boxDelta, 0.0h)) + min(max(boxDelta.x, boxDelta.y), 0.0h) - 0.100h;
    return abs(outer) - 0.024h;
}

static inline half digitOneSignedDistance(half2 glyphCoord) {
    half2 stemDelta = half2(glyphCoord.x - 0.015h, max(abs(glyphCoord.y) - 0.238h, 0.0h));
    half stemSq = lengthSquared(stemDelta);
    half2 footDelta = half2(max(abs(glyphCoord.x - 0.011h) - 0.095h, 0.0h), glyphCoord.y - 0.238h);
    half footSq = lengthSquared(footDelta);
    half2 toBeak = glyphCoord - half2(0.015h, -0.238h);
    half2 beakSeg = half2(-0.107h, 0.103h);
    half beakProj = clamp(dot(toBeak, beakSeg) * 45.335026h, 0.0h, 1.0h);
    half beakSq = lengthSquared(toBeak - beakSeg * beakProj);
    return sqrt(min(stemSq, min(beakSq, footSq))) - 0.024h;
}

static inline half evaluateDigitCoverage(
    half2 local,
    bool isOne,
    half antiAlias,
    half focus,
    half glow
) {
    half2 glyphPos = half2(local.x * 0.60h, local.y);
    half dist = isOne ? digitOneSignedDistance(glyphPos) : digitZeroSignedDistance(glyphPos);
    half edgeFade = 0.0h;
    if (focus > 0.0h || glow > 0.001h) {
        half2 absLocal = abs(local);
        edgeFade = smoothstep(0.50h, 0.34h, absLocal.x) * smoothstep(0.50h, 0.38h, absLocal.y);
    }

    half core;
    if (focus <= 0.0h) {
        core = 1.0h - smoothstep(-antiAlias, antiAlias, dist);
    } else if (focus >= 0.45h) {
        if (edgeFade > 0.0h) {
            half sigma = mix(0.032h, 0.108h, focus);
            half centerDist = max(dist + 0.024h, 0.0h);
            half normDist = centerDist / sigma;
            half gaussianBlur = exp2(-0.7213475h * normDist * normDist);
            core = gaussianBlur * mix(1.0h, 0.72h, focus) * edgeFade;
        } else {
            core = 0.0h;
        }
    } else {
        half sharpCore = 1.0h - smoothstep(-antiAlias, antiAlias, dist);
        half softDigit = 0.0h;
        if (edgeFade > 0.0h) {
            half sigma = mix(0.032h, 0.108h, focus);
            half centerDist = max(dist + 0.024h, 0.0h);
            half normDist = centerDist / sigma;
            half gaussianBlur = exp2(-0.7213475h * normDist * normDist);
            softDigit = gaussianBlur * mix(1.0h, 0.72h, focus) * edgeFade;
        }
        half focusWeight = smoothstep(0.0h, 0.45h, focus);
        core = mix(sharpCore, softDigit, focusWeight);
    }

    half outerGlow = 0.0h;
    if (glow > 0.001h && edgeFade > 0.0h) {
        half glowDecay = mix(21.640426h, 12.262908h, focus);
        outerGlow = exp2(-max(dist, 0.0h) * glowDecay) * edgeFade * glow * 0.38h;
    }
    return clamp(core + outerGlow, 0.0h, 1.0h);
}

vertex FullscreenVertexOut horizonFullscreenVertex(uint vertexId [[vertex_id]]) {
    float2 positions[3] = {
        float2(-1.0, -1.0),
        float2(3.0, -1.0),
        float2(-1.0, 3.0)
    };
    float2 texCoords[3] = {
        float2(0.0, 1.0),
        float2(2.0, 1.0),
        float2(0.0, -1.0)
    };
    FullscreenVertexOut output;
    output.position = float4(positions[vertexId], 0.0, 1.0);
    output.texCoord = texCoords[vertexId];
    return output;
}

static inline HorizonFieldOut evaluateHorizonField(
    FullscreenVertexOut input,
    constant HorizonUniforms& uniforms,
    texture1d<half, access::sample> rampLut,
    bool isSteadyState
) {
    float2 uv = float2(input.texCoord.x, 1.0 - input.texCoord.y);
    float aspect = uniforms.viewportGeometry.z;
    half invSpan = half(uniforms.viewportGeometry.w);
    half2 invSkyScale = half2(uniforms.skyGeometry.xy);
    half2 sun = half2(uniforms.skyGeometry.zw);
    float2 warpOffsetY = uniforms.animParams.xy;
    half archBase = half(uniforms.animParams.z);
    half intro = half(uniforms.animParams.w);

    float2 centered = (uv - 0.5) * float2(aspect, 1.0);
    half2 warp = half2(
        valueNoise(centered * 1.6 + float2(0.0, warpOffsetY.x)),
        valueNoise(centered * 1.6 + float2(4.3, warpOffsetY.y))
    ) - 0.5h;
    half2 warped = half2(centered) + warp * 0.09h;

    half normalizedX = warped.x * invSpan;
    half arch = archBase - 0.20h * normalizedX * normalizedX;
    half edge = warped.y - arch;
    if (edge <= -0.135h) {
        HorizonFieldOut emptyOutput;
        emptyOutput.color = half4(0.0h);
        emptyOutput.reveal = half4(0.0h);
        return emptyOutput;
    }

    half rim = 0.38h * smoothstep(-0.135h, 0.42h, edge);
    half spreadSq = lengthSquared((warped - sun) * invSkyScale);
    half sky;
    if (spreadSq <= 0.04h) {
        sky = 0.55h;
    } else if (spreadSq >= 0.9025h) {
        sky = 1.0h;
    } else {
        sky = mix(0.55h, 1.0h, smoothstep(0.2h, 0.95h, fastApproxSqrtSpread(spreadSq)));
    }
    half blendSky = smoothstep(0.18h, 0.62h, edge);

    half reveal;
    if (isSteadyState) {
        reveal = 1.0h;
    } else {
        half order = clamp(edge * 1.3h, 0.0h, 1.0h);
        reveal = intro >= 0.999h ? 1.0h : clamp((intro * 1.45h - order) * 2.222222h, 0.0h, 1.0h);
        reveal = reveal * reveal * (3.0h - 2.0h * reveal);
    }

    half2 rampParams = isSteadyState
        ? clamp(half2(rim, sky), 0.0h, 1.0h)
        : clamp(half2(rim, sky) * mix(0.7h, 1.0h, reveal), 0.0h, 1.0h);
    half4 mixed;
    if (blendSky <= 0.0001h) {
        mixed = rampLut.sample(linearClampSampler, float(rampParams.x));
    } else if (blendSky >= 0.9999h) {
        mixed = rampLut.sample(linearClampSampler, float(rampParams.y));
    } else {
        half4 rimSample = rampLut.sample(linearClampSampler, float(rampParams.x));
        half4 skySample = rampLut.sample(linearClampSampler, float(rampParams.y));
        mixed = mix(rimSample, skySample, blendSky);
    }

    half fieldAlpha = mixed.a * reveal;
    HorizonFieldOut output;
    output.color = clamp(half4(mixed.rgb * fieldAlpha, fieldAlpha), 0.0h, 1.0h);
    output.reveal = half4(reveal, 0.0h, 0.0h, 1.0h);
    return output;
}

fragment HorizonFieldOut horizonFieldFragment(
    FullscreenVertexOut input [[stage_in]],
    constant HorizonUniforms& uniforms [[buffer(0)]],
    texture1d<half, access::sample> rampLut [[texture(0)]]
) {
    return evaluateHorizonField(input, uniforms, rampLut, false);
}

fragment half4 horizonFieldSteadyFragment(
    FullscreenVertexOut input [[stage_in]],
    constant HorizonUniforms& uniforms [[buffer(0)]],
    texture1d<half, access::sample> rampLut [[texture(0)]]
) {
    return evaluateHorizonField(input, uniforms, rampLut, true).color;
}

kernel void horizonCellGridKernel(
    uint2 gid [[thread_position_in_grid]],
    constant HorizonUniforms& uniforms [[buffer(0)]],
    texture2d<half, access::write> cellGrid [[texture(0)]]
) {
    uint cols = uint(uniforms.viewportInfo.z);
    uint rows = uint(uniforms.viewportInfo.w);
    if (gid.x >= cols || gid.y >= rows) {
        return;
    }

    half glyphOpacity = half(uniforms.renderStyle.z);
    half density = half(uniforms.renderStyle.w);
    if (glyphOpacity <= 0.001h || density <= 0.001h) {
        cellGrid.write(half4(0.0h), gid);
        return;
    }

    float2 cell = float2(gid);
    half pick = half(hash12(cell));
    if (pick > density * 1.15h) {
        cellGrid.write(half4(0.0h), gid);
        return;
    }

    float2 invSafeSize = uniforms.viewportGeometry.xy;
    float aspect = uniforms.viewportGeometry.z;
    half invSpan = half(uniforms.viewportGeometry.w);
    half2 invSkyScale = half2(uniforms.skyGeometry.xy);
    half2 sun = half2(uniforms.skyGeometry.zw);
    float2 gridOffset = uniforms.gridGeom.xy;
    float2 cellSize = uniforms.cellParams.xy;
    float decodeFrame = uniforms.cellParams.w;
    half archBase = half(uniforms.animParams.z);
    half intro = half(uniforms.animParams.w);
    bool isLight = uniforms.renderStyle.x > 0.5;
    half depthOfField = half(uniforms.effectStyle.x);
    half touchStrength = half(uniforms.effectStyle.z);
    half2 touchPos = half2(uniforms.touchInfo.xy);

    float2 cellCenterPos = (cell + 0.5) * cellSize + gridOffset;
    float2 cellUv = clamp(
        float2(cellCenterPos.x * invSafeSize.x, 1.0 - cellCenterPos.y * invSafeSize.y),
        float2(0.0),
        float2(1.0)
    );

    CellFieldSample cellSample = evaluateCellField(
        cellUv,
        aspect,
        invSpan,
        invSkyScale,
        sun,
        archBase,
        intro,
        isLight
    );
    if (cellSample.alpha <= 0.004h) {
        cellGrid.write(half4(0.0h), gid);
        return;
    }

    half cellValue = cellSample.value;
    if (cellValue <= 0.03h) {
        cellGrid.write(half4(0.0h), gid);
        return;
    }

    half level = half(hash12(cell * 1.73 + 4.1));
    half cellSqrt = sqrt(max(cellValue, 0.0h));
    half cellPow = cellSqrt * sqrt(cellSqrt);
    half tone = clamp(cellPow + (level - 0.5h) * 0.08h, 0.0h, 1.0h);
    if (pick > density * mix(1.0h, 0.3h + tone * 1.1h, 0.55h)) {
        cellGrid.write(half4(0.0h), gid);
        return;
    }

    bool isOne = (level * 0.8h + cellValue * 0.2h) >= 0.5h;
    half decode = cellSample.reveal < 0.995h
        ? cellSample.reveal * (1.0h - cellSample.reveal) * 3.0h
        : 0.0h;
    if (touchStrength > 0.01h) {
        half2 cellPoint = half2((cellUv - 0.5) * float2(aspect, 1.0));
        half2 delta = cellPoint - touchPos;
        half distSq = dot(delta, delta);
        if (distSq < 0.15h) {
            decode = max(decode, touchStrength * exp2(-distSq * 86.561702h));
        }
    }
    if (decode > 0.04h) {
        if (half(hash12(cell * 3.7 + decodeFrame * 5.3)) < decode * 0.55h) {
            isOne = hash12(cell + decodeFrame * 1.37) >= 0.5;
        }
    }

    half focus = 0.0h;
    if (depthOfField > 0.001h) {
        half blurPick = half(hash12(cell * 0.71 + 9.2));
        if (blurPick < depthOfField) {
            focus = 0.35h + 0.65h * half(hash12(cell * 1.13 + 3.7));
        }
    }

    half cutoff = smoothstep(0.03h, 0.1h, cellValue);
    half cellAlpha = clamp(
        glyphOpacity * cutoff * mix(1.0h, 0.35h + 0.65h * level, 0.55h) * (1.0h - focus * 0.32h),
        0.0h,
        1.0h
    );
    half digitFlag = isOne ? 1.0h : 0.0h;
    cellGrid.write(half4(digitFlag, clamp(focus, 0.0h, 1.0h), cellAlpha, 1.0h), gid);
}

static inline half4 evaluateHorizonComposite(
    FullscreenVertexOut input,
    constant HorizonUniforms& uniforms,
    half4 pixelColor,
    half reveal,
    texture2d<half, access::read> cellGridTex
) {
    half3 canvasRgb = half3(uniforms.canvasColor.rgb);
    bool isLight = uniforms.renderStyle.x > 0.5;
    half gradientOpacity = half(uniforms.renderStyle.y);
    half antiAlias = half(uniforms.cellParams.z);
    half glow = half(uniforms.effectStyle.y);

    half dither = half((hash12(input.position.xy) - 0.5) * 0.0039215686);
    half4 base = clamp(pixelColor + dither, 0.0h, 1.0h) * gradientOpacity;

    half4 glyph = half4(0.0h);
    float2 logicalPos = input.texCoord * uniforms.viewportInfo.xy;
    float2 coord = (logicalPos - uniforms.gridGeom.xy) * uniforms.gridGeom.zw;
    int2 cellIndex = int2(floor(coord));
    int cols = int(uniforms.viewportInfo.z);
    int rows = int(uniforms.viewportInfo.w);

    if (cellIndex.x >= 0 && cellIndex.y >= 0 && cellIndex.x < cols && cellIndex.y < rows) {
        half4 cellData = cellGridTex.read(uint2(cellIndex));
        half cellAlpha = cellData.b;
        if (cellAlpha > 0.001h) {
            half2 local = half2(coord - float2(cellIndex) - 0.5);
            half coverage = evaluateDigitCoverage(local, cellData.r > 0.5h, antiAlias, cellData.g, glow);
            if (coverage > 0.002h) {
                half alpha = cellAlpha * coverage;
                if (!isLight) {
                    half3 lightRgb = pixelColor.rgb * 0.62h + half3(0.05h) * pixelColor.a;
                    glyph = half4(lightRgb * alpha, 0.62h * pixelColor.a * alpha);
                } else {
                    half3 visibleRgb = pixelColor.rgb + (1.0h - pixelColor.a);
                    half3 inkRgb = visibleRgb * 0.8h;
                    glyph = half4(inkRgb * alpha, alpha);
                }
            }
        }
    }

    half4 layerColor = isLight ? glyph + base * (1.0h - glyph.a) : base + glyph;
    layerColor.a = clamp(layerColor.a, 0.0h, 1.0h);
    layerColor.rgb = clamp(layerColor.rgb, 0.0h, layerColor.a);

    half3 composed = layerColor.rgb + canvasRgb * (1.0h - layerColor.a);

    if (reveal > 0.001h) {
        float2 uv = float2(input.texCoord.x, 1.0 - input.texCoord.y);
        half2 scrimDelta = (half2(uv) - half2(0.5h, 0.53h)) * half2(1.785714h, 2.941176h);
        half scrimDistSq = dot(scrimDelta, scrimDelta);
        if (scrimDistSq < 4.5h) {
            half scrimWeight = exp2(-scrimDistSq * 2.236177h);
            half3 scrimColor = isLight ? canvasRgb : half3(0.035h, 0.051h, 0.094h);
            half scrimStrength = isLight ? 0.42h : 0.48h;
            composed = mix(composed, scrimColor, scrimWeight * scrimStrength * reveal);
        }
    }

    return half4(clamp(composed, 0.0h, 1.0h), 1.0h);
}

fragment half4 horizonCompositeFragment(
    FullscreenVertexOut input [[stage_in]],
    constant HorizonUniforms& uniforms [[buffer(0)]],
    texture2d<half, access::sample> horizonColorTex [[texture(0)]],
    texture2d<half, access::sample> horizonRevealTex [[texture(1)]],
    texture2d<half, access::read> cellGridTex [[texture(2)]]
) {
    half4 pixelColor = horizonColorTex.sample(linearClampSampler, input.texCoord);
    if (pixelColor.a <= 0.004h) {
        return half4(half3(uniforms.canvasColor.rgb), 1.0h);
    }
    half reveal = uniforms.animParams.w >= 0.999
        ? 1.0h
        : horizonRevealTex.sample(linearClampSampler, input.texCoord).r;
    return evaluateHorizonComposite(input, uniforms, pixelColor, reveal, cellGridTex);
}

fragment half4 horizonCompositeSteadyFragment(
    FullscreenVertexOut input [[stage_in]],
    constant HorizonUniforms& uniforms [[buffer(0)]],
    texture2d<half, access::sample> horizonColorTex [[texture(0)]],
    texture2d<half, access::read> cellGridTex [[texture(1)]]
) {
    half4 pixelColor = horizonColorTex.sample(linearClampSampler, input.texCoord);
    if (pixelColor.a <= 0.004h) {
        return half4(half3(uniforms.canvasColor.rgb), 1.0h);
    }
    return evaluateHorizonComposite(input, uniforms, pixelColor, 1.0h, cellGridTex);
}
