export const ATLAS_LAYER_SIZE = 64;
export const ATLAS_CELL_WIDTH = 36;
export const ATLAS_CELL_HEIGHT = 56;
export const ATLAS_U_SPAN = ATLAS_CELL_WIDTH / ATLAS_LAYER_SIZE;
export const ATLAS_V_SPAN = ATLAS_CELL_HEIGHT / ATLAS_LAYER_SIZE;
export const ATLAS_U_OFFSET = 0.5 - 0.5 * ATLAS_U_SPAN;
export const ATLAS_V_OFFSET = 0.5 + 0.5 * ATLAS_V_SPAN;

export const VERTEX_SHADER = `#version 300 es
out vec2 vUv;
void main() {
    vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
    vUv = p;
    gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;

const COMMON_GLSL = `
highp float hash12(highp vec2 p) {
    highp vec3 q = fract(vec3(p.xyx) * 0.1031);
    q += dot(q, q.yzx + 33.33);
    return fract((q.x + q.y) * q.z);
}
`;

export const FIELD_SHADER = `#version 300 es
precision mediump float;
precision mediump int;
uniform float uAspect;
uniform highp float uTime;
uniform vec3 uRamp[8];
uniform int uCount;
uniform vec4 uTrail[12];
uniform int uTrailCount;
uniform float uInvRadiusSq;
uniform vec4 uClicks[4];
uniform int uClickCount;
in highp vec2 vUv;
layout(location = 0) out vec4 outColor;
layout(location = 1) out vec4 outEffectMask;
highp vec2 hash22(highp vec2 p) {
    highp vec3 q = fract(vec3(p.xyx) * vec3(0.1031, 0.103, 0.0973));
    q += dot(q, q.yzx + 33.33);
    return fract((q.xx + q.yz) * q.zy) * 2.0 - 1.0;
}

float noise(highp vec2 p) {
    highp vec2 i = floor(p);
    highp vec2 f = fract(p);
    vec2 u = f * f * f * (f * (f * 6.0 - 15.0) + 10.0);
    float a = dot(hash22(i), f);
    float b = dot(hash22(i + vec2(1.0, 0.0)), f - vec2(1.0, 0.0));
    float c = dot(hash22(i + vec2(0.0, 1.0)), f - vec2(0.0, 1.0));
    float d = dot(hash22(i + vec2(1.0, 1.0)), f - vec2(1.0, 1.0));
    return 0.5 + 0.5 * mix(mix(a, b, u.x), mix(c, d, u.x), u.y);
}

vec3 labToRgb(vec3 lab) {
    float longCone = lab.x + 0.3963377774 * lab.y + 0.2158037573 * lab.z;
    float mediumCone = lab.x - 0.1055613458 * lab.y - 0.0638541728 * lab.z;
    float shortCone = lab.x - 0.0894841775 * lab.y - 1.2914855480 * lab.z;
    longCone = longCone * longCone * longCone;
    mediumCone = mediumCone * mediumCone * mediumCone;
    shortCone = shortCone * shortCone * shortCone;
    return vec3(
        4.0767416621 * longCone - 3.3077115913 * mediumCone + 0.2309699292 * shortCone,
        -1.2684380046 * longCone + 2.6097574011 * mediumCone - 0.3413193965 * shortCone,
        -0.0041960863 * longCone - 0.7034186147 * mediumCone + 1.7076147010 * shortCone
    );
}

vec3 linearToSrgb(vec3 c) {
    c = clamp(c, 0.0, 1.0);
    vec3 s1 = sqrt(c);
    vec3 s2 = sqrt(s1);
    vec3 s3 = sqrt(s2);
    vec3 curved = clamp(
        0.662002687 * s1 + 0.684122060 * s2 - 0.323583601 * s3 - 0.022541147 * c,
        0.0,
        1.0
    );
    return mix(c * 12.92, curved, step(0.0031308, c));
}

vec3 horizon(vec2 p, highp float time) {
    float span = 0.5 * max(uAspect, 1.0);
    float x = p.x / span;
    float arch = -0.17 - 0.2 * x * x + 0.02 * sin(time * 0.6);
    float edge = p.y - arch;
    float rim = 0.38 * smoothstep(-0.135, 0.42, edge);
    vec2 sun = vec2(0.08 * sin(time * 0.31) * span, 0.58);
    float spread = length((p - sun) / vec2(0.95 * span, 0.75));
    float sky = mix(0.55, 1.0, smoothstep(0.2, 0.95, spread));
    return vec3(rim, sky, smoothstep(0.18, 0.62, edge));
}

vec4 tone(float t) {
    float x = smoothstep(0.3, 1.0, t) * float(uCount - 1);
    int index = int(floor(x));
    return vec4(mix(uRamp[index], uRamp[min(index + 1, uCount - 1)], fract(x)), smoothstep(0.0, 0.38, t));
}

void main() {
    highp vec2 p = (vUv - 0.5) * vec2(uAspect, 1.0);
    highp float time = uTime;
    vec2 warp = vec2(
        noise(p * 1.6 + vec2(0.0, time * 0.3)),
        noise(p * 1.6 + vec2(4.3, -time * 0.24))
    ) - 0.5;
    vec3 shape = horizon(p + warp * 0.09, time);

    float scramble = 0.0;
    if (uTrailCount > 0) {
        for (int i = 0; i < 12; i++) {
            if (i >= uTrailCount) break;
            vec4 point = uTrail[i];
            vec2 d = p - point.xy;
            float distanceSquared = dot(d, d) * uInvRadiusSq;
            if (distanceSquared < 6.0) {
                scramble = max(scramble, point.z * exp(-distanceSquared));
            }
        }
    }
    if (uClickCount > 0) {
        for (int i = 0; i < 4; i++) {
            if (i >= uClickCount) break;
            vec4 click = uClicks[i];
            float dist = length(p - click.xy);
            float ring = (dist - click.z * 0.75) * 16.6666667;
            scramble = max(scramble, exp(-ring * ring) * click.w);
        }
    }

    vec2 t = clamp(shape.xy, 0.0, 1.0);
    vec4 mixed;
    if (shape.z <= 0.001) {
        mixed = tone(t.x);
    } else if (shape.z >= 0.999) {
        mixed = tone(t.y);
    } else {
        mixed = mix(tone(t.x), tone(t.y), shape.z);
    }
    vec3 color = linearToSrgb(labToRgb(mixed.rgb));
    float alpha = mixed.a;
    outColor = clamp(vec4(color * alpha, alpha), 0.0, 1.0);
    outEffectMask = vec4(scramble, 0.0, 0.0, 1.0);
}`;

export const CELL_SHADER = `#version 300 es
precision mediump float;
uniform sampler2D uField;
uniform sampler2D uEffectMask;
uniform highp vec2 uInverseResolution;
uniform highp vec2 uCell;
uniform highp vec2 uOffset;
uniform float uCount;
uniform float uDensity;
uniform float uOpacity;
uniform float uGlyphBlur;
uniform highp float uGlyphTime;
uniform float uLight;
layout(location = 0) out vec4 outMeta;
layout(location = 1) out vec4 outGlyphColor;
${COMMON_GLSL}
void main() {
    outMeta = vec4(0.0);
    outGlyphColor = vec4(0.0);
    if (uOpacity <= 0.001 || uDensity <= 0.001) return;

    highp vec2 cell = floor(gl_FragCoord.xy);
    highp vec2 uv = clamp(((cell + 0.5) * uCell + uOffset) * uInverseResolution, vec2(0.0), vec2(1.0));
    vec4 field = texture(uField, uv);
    if (field.a <= 0.004) return;

    vec3 visible = uLight > 0.5 ? field.rgb + (1.0 - field.a) : field.rgb;
    float luma = dot(visible, vec3(0.2126, 0.7152, 0.0722));
    float value = uLight > 0.5 ? clamp((1.0 - luma) * 1.5, 0.0, 1.0) : luma;
    if (value <= 0.03) return;

    float pick = hash12(cell);
    float level = hash12(cell * 1.73 + 4.1);
    float toneJitter = (level - 0.5) * 0.08;
    float valueSqrt = sqrt(max(value, 0.0));
    float valuePow = valueSqrt * sqrt(valueSqrt);
    float tone = clamp(valuePow + toneJitter, 0.0, 1.0);
    if (pick > uDensity * mix(1.0, 0.3 + tone * 1.1, 0.55)) return;

    float index = uCount <= 2.5
        ? step(0.5, level * 0.8 + value * 0.2)
        : floor(tone * (uCount - 1.0) + 0.5);

    float decode = texture(uEffectMask, uv).r;
    if (decode > 0.04) {
        highp float frame = floor(uGlyphTime * 10.0);
        if (hash12(cell * 3.7 + frame * 5.3) < decode * 0.55) {
            index = floor(hash12(cell + frame * 1.37) * uCount);
        }
    }

    float focus = 0.0;
    if (uGlyphBlur > 0.001) {
        float blurPick = hash12(cell * 0.71 + 9.2);
        if (blurPick < uGlyphBlur) {
            focus = 0.35 + 0.65 * hash12(cell * 1.13 + 3.7);
        }
    }
    float cutoff = smoothstep(0.03, 0.1, value);
    float cellAlpha = uOpacity * cutoff * mix(1.0, 0.35 + 0.65 * level, 0.55) * (1.0 - focus * 0.32);
    outMeta = vec4(index / 255.0, cellAlpha, focus, 0.0);
    if (uLight < 0.5) {
        vec3 light = field.rgb * 0.62 + vec3(0.05) * field.a;
        outGlyphColor = vec4(light * cellAlpha, 0.62 * field.a * cellAlpha);
        return;
    }
    vec3 ink = visible * 0.8;
    outGlyphColor = vec4(ink * cellAlpha, cellAlpha);
}`;

export const COMPOSITE_SHADER = `#version 300 es
precision mediump float;
precision mediump sampler2DArray;
uniform sampler2D uField;
uniform sampler2D uCellMeta;
uniform sampler2D uCellColor;
uniform sampler2DArray uAtlas;
uniform highp vec2 uInverseCellSize;
uniform highp vec2 uOffset;
uniform highp ivec2 uGridMax;
uniform float uBaseLod;
uniform float uGlow;
uniform float uGradient;
uniform float uLight;
in highp vec2 vUv;
out vec4 outColor;
${COMMON_GLSL}
vec4 fetchGlyph(highp vec2 px) {
    highp vec2 coord = (px - uOffset) * uInverseCellSize;
    highp vec2 cell = floor(coord);
    highp ivec2 cellCoord = clamp(ivec2(cell), ivec2(0), uGridMax);
    vec4 meta = texelFetch(uCellMeta, cellCoord, 0);
    if (meta.y <= 0.002) return vec4(0.0);
    float index = floor(meta.x * 255.0 + 0.5);
    vec2 local = coord - cell;
    vec2 layerUv = local * vec2(${ATLAS_U_SPAN.toFixed(6)}, ${(-ATLAS_V_SPAN).toFixed(6)}) + vec2(${ATLAS_U_OFFSET.toFixed(6)}, ${ATLAS_V_OFFSET.toFixed(6)});
    float focus = meta.z;
    float core = textureLod(uAtlas, vec3(layerUv, index), uBaseLod + focus * 2.15).r;
    if (core <= 0.00001) return vec4(0.0);
    vec2 edge = min(local, 1.0 - local);
    if (focus > 0.01) {
        vec2 focusFade = smoothstep(vec2(0.0), vec2(0.14, 0.10), edge);
        core *= mix(1.0, focusFade.x * focusFade.y, focus);
    }
    float glowContribution = 0.0;
    if (uGlow > 0.00036) {
        vec2 glowFade = smoothstep(vec2(0.0), vec2(0.16, 0.12), edge);
        float softCore = sqrt(clamp(core, 0.0, 1.0));
        glowContribution = softCore * (0.45 + 0.55 * core) * uGlow * glowFade.x * glowFade.y;
    }
    float coverage = clamp(core + glowContribution, 0.0, 1.0);
    if (coverage <= 0.002) return vec4(0.0);
    return texelFetch(uCellColor, cellCoord, 0) * coverage;
}

void main() {
    vec4 base = texture(uField, vUv) * uGradient;
    vec4 glyph = fetchGlyph(gl_FragCoord.xy);
    vec4 color = uLight < 0.5 ? base + glyph : glyph + base * (1.0 - glyph.a);
    float dither = (hash12(gl_FragCoord.xy) - 0.5) / 255.0;
    color.a = clamp(color.a + dither, 0.0, 1.0);
    color.rgb = clamp(color.rgb + dither, 0.0, color.a);
    outColor = color;
}`;
