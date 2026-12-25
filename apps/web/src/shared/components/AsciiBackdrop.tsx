import { memo, useEffect, useLayoutEffect, useRef, type CSSProperties, type HTMLAttributes } from 'react';
import './AsciiBackdrop.css';

export type AsciiBackdropShape = 'horizon' | 'pinch' | 'rise' | 'eclipse';
export type AsciiBackdropClickEffect = 'wave' | 'burst' | 'none';

export interface AsciiBackdropProps extends HTMLAttributes<HTMLDivElement> {
    colors?: readonly string[];
    shape?: AsciiBackdropShape;
    characters?: string;
    cellSize?: number;
    density?: number;
    glyphOpacity?: number;
    gradientOpacity?: number;
    glow?: number;
    depthOfField?: number;
    flicker?: number;
    softness?: number;
    scale?: number;
    flow?: number;
    speed?: number;
    grain?: number;
    variation?: number;
    mouseInteraction?: boolean;
    scrambleRadius?: number;
    clickEffect?: AsciiBackdropClickEffect;
    intro?: boolean;
    lightMode?: boolean;
    fontFamily?: string;
    dpr?: number;
    maxFps?: number;
    idleTimeoutMs?: number;
    className?: string;
    style?: CSSProperties;
}

interface ResolvedSettings {
    colors: string[];
    shape: number;
    characters: string;
    cellSize: number;
    density: number;
    glyphOpacity: number;
    glow: number;
    depthOfField: number;
    flicker: number;
    softness: number;
    scale: number;
    flow: number;
    speed: number;
    gradientOpacity: number;
    grain: number;
    variation: number;
    mouseInteraction: boolean;
    scrambleRadius: number;
    clickEffect: number;
    intro: boolean;
    lightMode: boolean;
    fontFamily: string;
    dpr: number | undefined;
    maxFps: number | undefined;
    idleTimeoutMs: number;
}

interface ShaderProgramEntry {
    program: WebGLProgram;
    uniforms: Record<string, WebGLUniformLocation | null>;
}

interface RenderTarget {
    textures: WebGLTexture[];
    framebuffer: WebGLFramebuffer;
    width: number;
    height: number;
}

interface GlyphAtlas {
    texture: WebGLTexture;
    count: number;
    blankIndex: number;
}

interface PointerSample {
    coordX: number;
    coordY: number;
    age: number;
}

interface ParallelShaderCompileExtension {
    readonly COMPLETION_STATUS_KHR: number;
}

const MAX_COLORS = 8;
const MAX_CLICKS = 4;
const MAX_TRAIL = 12;
const CLICK_LIFE = 1.0;
const TRAIL_LIFE = 0.5;
const TRAIL_STEP = 0.022;
const TRAIL_STEP_SQ = TRAIL_STEP * TRAIL_STEP;
const TRAIL_MIN_INTERVAL_MS = 36;
const INTRO_SECONDS = 2.2;
const ATLAS_LAYER_SIZE = 64;
const ATLAS_CELL_WIDTH = 36;
const ATLAS_CELL_HEIGHT = 56;
const ATLAS_U_SPAN = ATLAS_CELL_WIDTH / ATLAS_LAYER_SIZE;
const ATLAS_V_SPAN = ATLAS_CELL_HEIGHT / ATLAS_LAYER_SIZE;
const ATLAS_U_OFFSET = 0.5 - 0.5 * ATLAS_U_SPAN;
const ATLAS_V_OFFSET = 0.5 + 0.5 * ATLAS_V_SPAN;
const MAX_CACHED_ATLASES = 4;
const MAX_COLOR_CACHE_SIZE = 64;
const FONT_SCALE = 0.68;
const DEFAULT_MAX_DPR = 1;
const MAX_CANVAS_PIXELS = 640_000;
const MAX_FIELD_DIMENSION = 128;
const IDLE_TARGET_FPS = 24;
const ACTIVE_TARGET_FPS = 120;
export const OFFSCREEN_SUSPEND_MS = 6000;
const DEFAULT_COLORS: readonly string[] = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'];
const DEFAULT_CHARACTERS = ' =+xX0S8#@';
const DEFAULT_FONT = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';
const SHAPES: Record<AsciiBackdropShape, number> = {
    horizon: 0,
    pinch: 1,
    rise: 2,
    eclipse: 3,
};
const CLICK_EFFECTS: Record<AsciiBackdropClickEffect, number> = {
    none: 0,
    wave: 1,
    burst: 2,
};

const VERTEX_SHADER = `#version 300 es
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

const FIELD_SHADER = `#version 300 es
precision mediump float;
precision mediump int;
uniform float uAspect;
uniform highp float uTime;
uniform int uShape;
uniform vec3 uRamp[8];
uniform int uCount;
uniform float uScale;
uniform float uSoftness;
uniform float uFlow;
uniform vec2 uSeed;
uniform vec4 uTrail[12];
uniform int uTrailCount;
uniform float uInvRadiusSq;
uniform vec4 uClicks[4];
uniform int uClickCount;
uniform int uClickEffect;
uniform float uIntro;
in highp vec2 vUv;
layout(location = 0) out vec4 outColor;
layout(location = 1) out vec4 outAux;
${COMMON_GLSL}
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
  float l = lab.x + 0.3963377774 * lab.y + 0.2158037573 * lab.z;
  float m = lab.x - 0.1055613458 * lab.y - 0.0638541728 * lab.z;
  float s = lab.x - 0.0894841775 * lab.y - 1.2914855480 * lab.z;
  l = l * l * l;
  m = m * m * m;
  s = s * s * s;
  return vec3(
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s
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

vec3 horizon(vec2 p, float time, out float order) {
  float span = 0.5 * max(uAspect, 1.0);
  float x = p.x / span;
  float arch = -0.17 - 0.2 * x * x + 0.02 * sin(time * 0.6);
  float soft = mix(0.05, 0.22, uSoftness);
  float edge = p.y - arch;
  float rim = 0.38 * smoothstep(-soft, 0.42, edge);
  vec2 sun = vec2(0.08 * sin(time * 0.31) * span, 0.58);
  float spread = length((p - sun) / vec2(0.95 * span, 0.75));
  float sky = mix(0.55, 1.0, smoothstep(0.2, 0.95, spread));
  order = clamp(edge * 1.3, 0.0, 1.0);
  return vec3(rim, sky, smoothstep(0.18, 0.62, edge));
}

vec3 pinch(vec2 p, float time, out float order) {
  float span = 0.5 * max(uAspect, 0.75);
  float x = p.x / span;
  float sway = 0.02 * sin(x * 1.7 + time * 0.55);
  float widthPulse = 1.0 + 0.06 * sin(time * 0.8);
  float width = (0.13 + 0.22 * x * x) * widthPulse * mix(0.85, 1.2, uSoftness);
  float y = abs(p.y - sway) / width;
  float t = exp(-pow(y, 2.2)) * (0.42 + 0.58 * exp(-x * x * 1.8));
  order = clamp(abs(p.y - sway) * 2.4 + abs(x) * 0.3, 0.0, 1.0);
  return vec3(t, t, 0.0);
}

vec3 rise(vec2 p, float time, out float order) {
  float wide = max(uAspect, 0.9);
  vec2 center = vec2(0.05 * sin(time * 0.45) * wide, -0.7);
  vec2 radius = vec2(0.82 * wide, 0.64 * (1.0 + 0.04 * sin(time * 0.8)));
  float d = length((p - center) / radius);
  float soft = mix(0.6, 1.15, uSoftness);
  float t = clamp(pow(clamp(1.0 - d, 0.0, 1.0), soft) * 1.35, 0.0, 1.0);
  order = clamp((d - 0.2) * 1.3, 0.0, 1.0);
  return vec3(t, t, 0.0);
}

vec3 eclipse(vec2 p, float time, out float order) {
  float fit = min(1.0, uAspect * 1.25);
  float r = 0.23 * fit * (1.0 + 0.015 * sin(time * 0.9));
  float angle = atan(p.y, p.x);
  float rays = noise(vec2(cos(angle), sin(angle)) * 2.2 + time * 0.08) * 0.8 + 0.6;
  float d = length(p) - r;
  float reach = mix(0.07, 0.15, uSoftness) * rays * fit;
  float t = smoothstep(-0.006, 0.006 + 0.02 * uSoftness, d) * exp(-max(d, 0.0) / reach);
  order = clamp(d * 2.0, 0.0, 1.0);
  return vec3(t, t, 0.0);
}

vec4 tone(float t) {
  float x = smoothstep(0.3, 1.0, t) * float(uCount - 1);
  int index = int(floor(x));
  return vec4(mix(uRamp[index], uRamp[min(index + 1, uCount - 1)], fract(x)), smoothstep(0.0, 0.38, t));
}

void main() {
  vec2 p = (vUv - 0.5) * vec2(uAspect, 1.0);
  float time = uTime;
  vec2 q = p / uScale;
  if (uFlow > 0.001) {
    vec2 warp = vec2(
      noise(q * 1.6 + uSeed + vec2(0.0, time * 0.3)),
      noise(q * 1.6 + uSeed.yx + vec2(4.3, -time * 0.24))
    ) - 0.5;
    q += warp * uFlow * (uShape == 3 ? 0.04 : 0.18);
  }
  float order = 0.0;
  vec3 shape;
  if (uShape == 0) shape = horizon(q, time, order);
  else if (uShape == 1) shape = pinch(q, time, order);
  else if (uShape == 2) shape = rise(q, time, order);
  else shape = eclipse(q, time, order);

  float reveal = uIntro >= 0.999 ? 1.0 : clamp((uIntro * 1.45 - order) / 0.45, 0.0, 1.0);
  reveal = reveal * reveal * (3.0 - 2.0 * reveal);

  float scramble = 0.0;
  if (uTrailCount > 0) {
    for (int i = 0; i < 12; i++) {
      if (i >= uTrailCount) break;
      vec4 point = uTrail[i];
      vec2 d = p - point.xy;
      float distSq = dot(d, d) * uInvRadiusSq;
      if (distSq < 6.0) {
        scramble = max(scramble, point.z * exp(-distSq));
      }
    }
  }
  if (uClickEffect > 0 && uClickCount > 0) {
    for (int i = 0; i < 4; i++) {
      if (i >= uClickCount) break;
      vec4 c = uClicks[i];
      float d = length(p - c.xy);
      if (uClickEffect == 1) {
        float ring = (d - c.z * 0.75) * 16.6666667;
        scramble = max(scramble, exp(-ring * ring) * c.w);
      } else if (uClickEffect == 2) {
        float size = 0.08 + 0.22 * (1.0 - exp(-c.z * 5.0));
        scramble = max(scramble, (1.0 - smoothstep(size * 0.6, size, d)) * c.w);
      }
    }
  }
  vec2 t = clamp(shape.xy * mix(0.7, 1.0, reveal), 0.0, 1.0);
  vec4 mixed;
  if (shape.z <= 0.001) {
    mixed = tone(t.x);
  } else if (shape.z >= 0.999) {
    mixed = tone(t.y);
  } else {
    mixed = mix(tone(t.x), tone(t.y), shape.z);
  }
  vec3 color = linearToSrgb(labToRgb(mixed.rgb));
  float alpha = mixed.a * reveal;
  float dither = (hash12(gl_FragCoord.xy) - 0.5) / 255.0;
  outColor = clamp(vec4(color * alpha + dither, alpha + dither), 0.0, 1.0);
  outAux = vec4(reveal, scramble, 0.0, 1.0);
}`;

const CELL_SHADER = `#version 300 es
precision mediump float;
uniform sampler2D uField;
uniform sampler2D uAux;
uniform highp vec2 uResInv;
uniform highp vec2 uCell;
uniform highp vec2 uOffset;
uniform float uCount;
uniform float uBlankIndex;
uniform float uDensity;
uniform float uOpacity;
uniform float uFlicker;
uniform float uDepth;
uniform highp float uGlyphTime;
uniform float uSeedValue;
uniform float uLight;
layout(location = 0) out vec4 outMeta;
layout(location = 1) out vec4 outGlyphColor;
${COMMON_GLSL}
void main() {
  outMeta = vec4(0.0);
  outGlyphColor = vec4(0.0);
  if (uOpacity <= 0.001 || uDensity <= 0.001) return;

  highp vec2 cell = floor(gl_FragCoord.xy);
  highp vec2 uv = clamp(((cell + 0.5) * uCell + uOffset) * uResInv, vec2(0.0), vec2(1.0));
  vec4 field = texture(uField, uv);
  if (field.a <= 0.004) return;

  vec3 visible = uLight > 0.5 ? field.rgb + (1.0 - field.a) : field.rgb;
  float luma = dot(visible, vec3(0.2126, 0.7152, 0.0722));
  float value = uLight > 0.5 ? clamp((1.0 - luma) * 1.5, 0.0, 1.0) : luma;
  if (value <= 0.03) return;

  float pick = hash12(cell + uSeedValue * 7.31);
  float level = hash12(cell * 1.73 + 4.1 + uSeedValue);
  float toneJitter = (level - 0.5) * 0.08;
  if (uFlicker > 0.001) {
    float tick = floor(uGlyphTime * 7.0 + level * 7.0);
    toneJitter += (hash12(cell * 2.31 + tick * 17.7) - 0.5) * uFlicker * 0.35;
  }
  float valueSqrt = sqrt(max(value, 0.0));
  float valuePow = valueSqrt * sqrt(valueSqrt);
  float tone = clamp(valuePow + toneJitter, 0.0, 1.0);
  if (pick > uDensity * mix(1.0, 0.3 + tone * 1.1, 0.55)) return;

  float isBinary = (uCount <= 2.5 && uBlankIndex < 0.0) ? 1.0 : 0.0;
  float index = isBinary > 0.5
    ? step(0.5, level * 0.8 + value * 0.2)
    : floor(tone * (uCount - 1.0) + 0.5);

  vec4 aux = texture(uAux, uv);
  float decode = aux.g;
  if (aux.r < 0.995) {
    decode = max(decode, aux.r * (1.0 - aux.r) * 3.0);
  }
  if (decode > 0.04) {
    float frame = floor(uGlyphTime * 10.0);
    if (hash12(cell * 3.7 + frame * 5.3) < decode * 0.55) {
      index = uBlankIndex >= 0.0
        ? 1.0 + floor(hash12(cell + frame * 1.37) * (uCount - 1.0))
        : floor(hash12(cell + frame * 1.37) * uCount);
    }
  }
  if (uBlankIndex >= 0.0 && abs(index - uBlankIndex) < 0.5) return;

  float focus = 0.0;
  if (uDepth > 0.001) {
    float blurPick = hash12(cell * 0.71 + 9.2 + uSeedValue);
    if (blurPick < uDepth) {
      focus = 0.35 + 0.65 * hash12(cell * 1.13 + 3.7 + uSeedValue);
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

const COMPOSITE_SHADER = `#version 300 es
precision mediump float;
precision mediump sampler2DArray;
uniform sampler2D uField;
uniform sampler2D uCellMeta;
uniform sampler2D uCellColor;
uniform sampler2DArray uAtlas;
uniform highp vec2 uCellInv;
uniform highp vec2 uOffset;
uniform highp ivec2 uGridMax;
uniform float uBaseLod;
uniform float uGlow;
uniform float uGradient;
uniform float uGrain;
uniform highp float uFrame;
uniform float uLight;
in highp vec2 vUv;
out vec4 outColor;
${COMMON_GLSL}
vec4 fetchGlyph(highp vec2 px) {
  highp vec2 coord = (px - uOffset) * uCellInv;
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
  if (uGrain > 0.001) {
    float grain = (hash12(gl_FragCoord.xy + uFrame * vec2(17.0, 59.0)) + hash12(gl_FragCoord.xy * 1.31 + uFrame * 7.0) - 1.0) * uGrain;
    float body = clamp(color.a, 0.0, 1.0);
    color.rgb += grain * (0.25 + body) * 0.5;
  }
  color.a = clamp(color.a, 0.0, 1.0);
  color.rgb = clamp(color.rgb, 0.0, color.a);
  outColor = color;
}`;

function clampValue(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value));
}

function toLinearChannel(channel: number): number {
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
}

function rgbToOklab([red, green, blue]: readonly [number, number, number]): [number, number, number] {
    const linearRed = toLinearChannel(red);
    const linearGreen = toLinearChannel(green);
    const linearBlue = toLinearChannel(blue);
    const longCone = Math.cbrt(0.4122214708 * linearRed + 0.5363325363 * linearGreen + 0.0514459929 * linearBlue);
    const mediumCone = Math.cbrt(0.2119034982 * linearRed + 0.6806995451 * linearGreen + 0.1073969566 * linearBlue);
    const shortCone = Math.cbrt(0.0883024619 * linearRed + 0.2817188376 * linearGreen + 0.6299787005 * linearBlue);
    return [
        0.2104542553 * longCone + 0.793617785 * mediumCone - 0.0040720468 * shortCone,
        1.9779984951 * longCone - 2.428592205 * mediumCone + 0.4505937099 * shortCone,
        0.0259040371 * longCone + 0.7827717662 * mediumCone - 0.808675766 * shortCone,
    ];
}

function parseHexColor(rawColor: string): [number, number, number] | null {
    const trimmed = rawColor.trim();
    if (!trimmed.startsWith('#')) {
        return null;
    }
    const hex = trimmed.slice(1);
    if (hex.length === 3 && /^[0-9a-fA-F]{3}$/.test(hex)) {
        return [
            parseInt(hex[0] + hex[0], 16) / 255,
            parseInt(hex[1] + hex[1], 16) / 255,
            parseInt(hex[2] + hex[2], 16) / 255,
        ];
    }
    if (hex.length === 6 && /^[0-9a-fA-F]{6}$/.test(hex)) {
        return [
            parseInt(hex.slice(0, 2), 16) / 255,
            parseInt(hex.slice(2, 4), 16) / 255,
            parseInt(hex.slice(4, 6), 16) / 255,
        ];
    }
    return null;
}

function createColorParser(): (rawColor: string) => [number, number, number] {
    const cache = new Map<string, [number, number, number]>();
    const storeColor = (key: string, rgb: [number, number, number]): [number, number, number] => {
        if (!cache.has(key) && cache.size >= MAX_COLOR_CACHE_SIZE) {
            const oldestKey = cache.keys().next().value;
            if (oldestKey !== undefined) {
                cache.delete(oldestKey);
            }
        }
        cache.set(key, rgb);
        return rgb;
    };
    return (rawColor: string) => {
        const key = String(rawColor);
        const cached = cache.get(key);
        if (cached) {
            return cached;
        }
        const parsedHex = parseHexColor(key);
        if (parsedHex) {
            return storeColor(key, parsedHex);
        }
        const scratch = document.createElement('canvas');
        scratch.width = 1;
        scratch.height = 1;
        const probe = scratch.getContext('2d', { willReadFrequently: true });
        let rgb: [number, number, number] = [0, 0, 0];
        if (probe) {
            probe.clearRect(0, 0, 1, 1);
            probe.fillStyle = '#000000';
            probe.fillStyle = key;
            probe.fillRect(0, 0, 1, 1);
            const [red, green, blue] = probe.getImageData(0, 0, 1, 1).data;
            rgb = [red / 255, green / 255, blue / 255];
        }
        scratch.width = 0;
        scratch.height = 0;
        return storeColor(key, rgb);
    };
}

function compileShader(gl: WebGL2RenderingContext, shaderType: number, source: string): WebGLShader | null {
    const shader = gl.createShader(shaderType);
    if (!shader) {
        return null;
    }
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    return shader;
}

function linkProgramWithVertexShader(
    gl: WebGL2RenderingContext,
    vertexShader: WebGLShader,
    fragmentSource: string,
): ShaderProgramEntry | null {
    const fragmentShader = compileShader(gl, gl.FRAGMENT_SHADER, fragmentSource);
    const program = gl.createProgram();
    if (!fragmentShader || !program) {
        if (fragmentShader) gl.deleteShader(fragmentShader);
        if (program) gl.deleteProgram(program);
        return null;
    }
    gl.attachShader(program, vertexShader);
    gl.attachShader(program, fragmentShader);
    gl.linkProgram(program);
    gl.deleteShader(fragmentShader);
    return { program, uniforms: {} };
}

function resolveUniforms(gl: WebGL2RenderingContext, entry: ShaderProgramEntry): boolean {
    if (!gl.getProgramParameter(entry.program, gl.LINK_STATUS)) {
        return false;
    }
    const uniformCount = gl.getProgramParameter(entry.program, gl.ACTIVE_UNIFORMS) as number;
    for (let index = 0; index < uniformCount; index += 1) {
        const uniformInfo = gl.getActiveUniform(entry.program, index);
        if (!uniformInfo) {
            continue;
        }
        const uniformName = uniformInfo.name.replace(/\[0\]$/, '');
        entry.uniforms[uniformName] = gl.getUniformLocation(entry.program, uniformName);
    }
    return true;
}

function createRenderTarget(
    gl: WebGL2RenderingContext,
    attachmentCount: number,
    filterMode: number,
): RenderTarget | null {
    const framebuffer = gl.createFramebuffer();
    if (!framebuffer) {
        return null;
    }
    const textures: WebGLTexture[] = [];
    for (let index = 0; index < attachmentCount; index += 1) {
        const texture = gl.createTexture();
        if (!texture) {
            textures.forEach((created) => gl.deleteTexture(created));
            gl.deleteFramebuffer(framebuffer);
            return null;
        }
        gl.bindTexture(gl.TEXTURE_2D, texture);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, filterMode);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filterMode);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
        textures.push(texture);
    }
    return { textures, framebuffer, width: 0, height: 0 };
}

function sizeRenderTarget(
    gl: WebGL2RenderingContext,
    target: RenderTarget,
    width: number,
    height: number,
    drawBuffers: number[],
): boolean {
    if (target.width === width && target.height === height) {
        return false;
    }
    target.width = width;
    target.height = height;
    gl.bindFramebuffer(gl.FRAMEBUFFER, target.framebuffer);
    target.textures.forEach((texture, index) => {
        gl.bindTexture(gl.TEXTURE_2D, texture);
        gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, width, height, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
        gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0 + index, gl.TEXTURE_2D, texture, 0);
    });
    gl.drawBuffers(drawBuffers);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    return true;
}

function destroyRenderTarget(gl: WebGL2RenderingContext, target: RenderTarget | null): void {
    if (!target) {
        return;
    }
    target.textures.forEach((texture) => gl.deleteTexture(texture));
    gl.deleteFramebuffer(target.framebuffer);
}

interface CachedGlyphAtlasBitmap {
    data: Uint8Array;
    count: number;
    blankIndex: number;
}

const glyphAtlasBitmapCache = new Map<string, CachedGlyphAtlasBitmap>();

function rasterizeGlyphAtlasBitmap(
    characters: string,
    fontFamily: string,
    forceRebuild = false,
): CachedGlyphAtlasBitmap {
    const cacheKey = `${fontFamily}|${characters}`;
    if (!forceRebuild) {
        const cached = glyphAtlasBitmapCache.get(cacheKey);
        if (cached) {
            glyphAtlasBitmapCache.delete(cacheKey);
            glyphAtlasBitmapCache.set(cacheKey, cached);
            return cached;
        }
    }
    const glyphs = [...new Set([...characters].filter((char) => char !== '\n' && char !== '\r'))];
    if (!glyphs.length) {
        glyphs.push(' ');
    }
    const scratchCanvas = document.createElement('canvas');
    scratchCanvas.width = ATLAS_LAYER_SIZE;
    scratchCanvas.height = ATLAS_LAYER_SIZE;
    const context = scratchCanvas.getContext('2d', { willReadFrequently: true });
    const font = `300 ${Math.round(ATLAS_CELL_HEIGHT * FONT_SCALE)}px ${fontFamily}`;
    const layerPixels = ATLAS_LAYER_SIZE * ATLAS_LAYER_SIZE;
    const atlasData = new Uint8Array(layerPixels * glyphs.length);

    if (context) {
        context.font = font;
        context.textAlign = 'center';
        context.textBaseline = 'middle';
        glyphs.forEach((glyph, index) => {
            context.fillStyle = '#000';
            context.fillRect(0, 0, ATLAS_LAYER_SIZE, ATLAS_LAYER_SIZE);
            context.fillStyle = '#fff';
            context.fillText(glyph, ATLAS_LAYER_SIZE / 2, ATLAS_LAYER_SIZE / 2 + 1);
            const pixels = context.getImageData(0, 0, ATLAS_LAYER_SIZE, ATLAS_LAYER_SIZE).data;
            const layerOffset = index * layerPixels;
            for (let pixelIndex = 0; pixelIndex < layerPixels; pixelIndex += 1) {
                atlasData[layerOffset + pixelIndex] = pixels[pixelIndex * 4];
            }
        });
    }
    scratchCanvas.width = 0;
    scratchCanvas.height = 0;

    const entry: CachedGlyphAtlasBitmap = {
        data: atlasData,
        count: glyphs.length,
        blankIndex: glyphs.indexOf(' '),
    };
    if (!glyphAtlasBitmapCache.has(cacheKey) && glyphAtlasBitmapCache.size >= MAX_CACHED_ATLASES) {
        const oldestKey = glyphAtlasBitmapCache.keys().next().value;
        if (oldestKey !== undefined) {
            glyphAtlasBitmapCache.delete(oldestKey);
        }
    }
    glyphAtlasBitmapCache.set(cacheKey, entry);
    return entry;
}

function buildGlyphAtlas(
    gl: WebGL2RenderingContext,
    characters: string,
    fontFamily: string,
    forceRebuild = false,
): GlyphAtlas | null {
    const texture = gl.createTexture();
    if (!texture) {
        return null;
    }
    const bitmap = rasterizeGlyphAtlasBitmap(characters, fontFamily, forceRebuild);

    gl.activeTexture(gl.TEXTURE4);
    gl.bindTexture(gl.TEXTURE_2D_ARRAY, texture);
    gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1);
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
    gl.texImage3D(
        gl.TEXTURE_2D_ARRAY,
        0,
        gl.R8,
        ATLAS_LAYER_SIZE,
        ATLAS_LAYER_SIZE,
        bitmap.count,
        0,
        gl.RED,
        gl.UNSIGNED_BYTE,
        bitmap.data,
    );
    gl.generateMipmap(gl.TEXTURE_2D_ARRAY);
    gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
    gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    return {
        texture,
        count: bitmap.count,
        blankIndex: bitmap.blankIndex,
    };
}

interface PointerSamplePool {
    items: PointerSample[];
    count: number;
    capacity: number;
}

function createPointerSamplePool(capacity: number): PointerSamplePool {
    const items: PointerSample[] = [];
    for (let index = 0; index < capacity; index += 1) {
        items.push({ coordX: 0, coordY: 0, age: 0 });
    }
    return { items, count: 0, capacity };
}

function pushPointerSampleFront(pool: PointerSamplePool, coordX: number, coordY: number): void {
    const nextCount = Math.min(pool.count + 1, pool.capacity);
    for (let index = nextCount - 1; index > 0; index -= 1) {
        const destination = pool.items[index];
        const source = pool.items[index - 1];
        destination.coordX = source.coordX;
        destination.coordY = source.coordY;
        destination.age = source.age;
    }
    const head = pool.items[0];
    head.coordX = coordX;
    head.coordY = coordY;
    head.age = 0;
    pool.count = nextCount;
}

function advancePointerSamples(
    pool: PointerSamplePool,
    buffer: Float32Array,
    deltaSeconds: number,
    lifetime: number,
    isClick: boolean,
): void {
    let activeCount = pool.count;
    if (activeCount === 0) {
        return;
    }
    const items = pool.items;
    for (let index = 0; index < activeCount; index += 1) {
        items[index].age += deltaSeconds;
    }
    while (activeCount > 0 && items[activeCount - 1].age > lifetime) {
        activeCount -= 1;
    }
    pool.count = activeCount;
    for (let index = 0; index < activeCount; index += 1) {
        const sample = items[index];
        const offset = index * 4;
        buffer[offset] = sample.coordX;
        buffer[offset + 1] = sample.coordY;
        if (isClick) {
            const progress = sample.age / lifetime;
            const envelope = Math.min(1, sample.age / 0.08) * (1 - progress) * (1 - progress);
            buffer[offset + 2] = sample.age;
            buffer[offset + 3] = envelope;
        } else {
            const remaining = 1 - sample.age / lifetime;
            buffer[offset + 2] = remaining * remaining;
            buffer[offset + 3] = 0;
        }
    }
}

function resolveGradientSettings(props: AsciiBackdropProps): ResolvedSettings {
    const rawColors = props.colors;
    const palette = (Array.isArray(rawColors) && rawColors.length ? rawColors : DEFAULT_COLORS).slice(0, MAX_COLORS);
    return {
        colors: palette.length > 1 ? [...palette] : [palette[0], palette[0]],
        shape: SHAPES[props.shape ?? 'horizon'] ?? 0,
        characters: props.characters || DEFAULT_CHARACTERS,
        cellSize: clampValue(props.cellSize ?? 18, 6, 64),
        density: clampValue(props.density ?? 0.8, 0, 1),
        glyphOpacity: clampValue(props.glyphOpacity ?? 0.85, 0, 1),
        glow: clampValue(props.glow ?? 0.2, 0, 2),
        depthOfField: clampValue(props.depthOfField ?? 0, 0, 1),
        flicker: clampValue(props.flicker ?? 0.2, 0, 1),
        softness: clampValue(props.softness ?? 0.5, 0, 1),
        scale: clampValue(props.scale ?? 1, 0.4, 2.5),
        flow: clampValue(props.flow ?? 0.5, 0, 2),
        speed: Math.max(0, props.speed ?? 1),
        gradientOpacity: clampValue(props.gradientOpacity ?? 0.9, 0, 1),
        grain: clampValue(props.grain ?? 0.08, 0, 0.4),
        variation: Math.max(0, props.variation ?? 0),
        mouseInteraction: props.mouseInteraction ?? true,
        scrambleRadius: clampValue(props.scrambleRadius ?? 0.1, 0.02, 0.4),
        clickEffect: CLICK_EFFECTS[props.clickEffect ?? 'wave'] ?? 1,
        intro: props.intro ?? true,
        lightMode: props.lightMode ?? false,
        fontFamily: props.fontFamily || DEFAULT_FONT,
        dpr: props.dpr,
        maxFps: props.maxFps,
        idleTimeoutMs: Math.max(0, props.idleTimeoutMs ?? 0),
    };
}

function serializeSettingsSignature(settings: ResolvedSettings): string {
    return [
        settings.colors.join(','),
        settings.shape,
        settings.characters,
        settings.cellSize,
        settings.density,
        settings.glyphOpacity,
        settings.glow,
        settings.depthOfField,
        settings.flicker,
        settings.softness,
        settings.scale,
        settings.flow,
        settings.speed,
        settings.gradientOpacity,
        settings.grain,
        settings.variation,
        settings.mouseInteraction ? 1 : 0,
        settings.scrambleRadius,
        settings.clickEffect,
        settings.intro ? 1 : 0,
        settings.lightMode ? 1 : 0,
        settings.fontFamily,
        settings.dpr ?? '',
        settings.maxFps ?? '',
        settings.idleTimeoutMs,
    ].join('|');
}

export const AsciiBackdrop = memo(function AsciiBackdrop({
    colors,
    shape,
    characters,
    cellSize,
    density,
    glyphOpacity,
    gradientOpacity,
    glow,
    depthOfField,
    flicker,
    softness,
    scale,
    flow,
    speed,
    grain,
    variation,
    mouseInteraction,
    scrambleRadius,
    clickEffect,
    intro,
    lightMode,
    fontFamily,
    dpr,
    maxFps,
    idleTimeoutMs,
    className = '',
    style,
    ...rest
}: AsciiBackdropProps) {
    const resolvedSettings = resolveGradientSettings({
        colors,
        shape,
        characters,
        cellSize,
        density,
        glyphOpacity,
        gradientOpacity,
        glow,
        depthOfField,
        flicker,
        softness,
        scale,
        flow,
        speed,
        grain,
        variation,
        mouseInteraction,
        scrambleRadius,
        clickEffect,
        intro,
        lightMode,
        fontFamily,
        dpr,
        maxFps,
        idleTimeoutMs,
    });

    const settingsSignature = serializeSettingsSignature(resolvedSettings);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const canvasRef = useRef<HTMLCanvasElement | null>(null);
    const syncAndDrawRef = useRef<(() => void) | null>(null);
    const lastSyncedSignatureRef = useRef<string>(settingsSignature);
    const mountGenerationRef = useRef(0);
    const settingsRef = useRef<ResolvedSettings>(resolvedSettings);
    settingsRef.current = resolvedSettings;

    useEffect(() => {
        const container = containerRef.current;
        const canvas = canvasRef.current;
        if (!container || !canvas) {
            return undefined;
        }
        const mountGeneration = mountGenerationRef.current + 1;
        mountGenerationRef.current = mountGeneration;
        delete container.dataset.fallback;
        if (typeof WebGL2RenderingContext === 'undefined') {
            container.dataset.fallback = 'true';
            return undefined;
        }
        const gl = canvas.getContext('webgl2', {
            alpha: true,
            premultipliedAlpha: true,
            antialias: false,
            depth: false,
            stencil: false,
            powerPreference: 'low-power',
        });
        if (!gl) {
            container.dataset.fallback = 'true';
            return undefined;
        }

        let parallel: ParallelShaderCompileExtension | null = null;
        let fieldProgram: ShaderProgramEntry | null = null;
        let cellProgram: ShaderProgramEntry | null = null;
        let compositeProgram: ShaderProgramEntry | null = null;
        let programs: ShaderProgramEntry[] = [];
        let vao: WebGLVertexArrayObject | null = null;
        let fieldTarget: RenderTarget | null = null;
        let cellTarget: RenderTarget | null = null;

        const drawBuffers = [gl.COLOR_ATTACHMENT0, gl.COLOR_ATTACHMENT1];
        const parseColor = createColorParser();
        const reducedMotionQuery =
            typeof window.matchMedia === 'function'
                ? window.matchMedia('(prefers-reduced-motion: reduce)')
                : null;
        let reducedMotion = reducedMotionQuery?.matches ?? false;
        const viewport = { width: 1, height: 1, ratio: 1 };
        const cachedRect = { left: 0, top: 0, width: 1, height: 1 };
        const rampBuffer = new Float32Array(MAX_COLORS * 3);
        const clickBuffer = new Float32Array(MAX_CLICKS * 4);
        const trailBuffer = new Float32Array(MAX_TRAIL * 4);
        const clicks = createPointerSamplePool(MAX_CLICKS);
        const trail = createPointerSamplePool(MAX_TRAIL);
        const pointer = { coordX: 0, coordY: 0, inside: false };

        let atlas: GlyphAtlas | null = null;
        let atlasKey = '';
        let paletteKey = '';
        let staticDirty = true;
        let lastUploadedTrailCount = -1;
        let lastUploadedClickCount = -1;
        let lastUploadedIntro = -1;
        let lastUploadedFrameSeed = -1;
        let lastDrawnElapsedTime = -1;
        let lastDrawnGlyphTime = -1;
        let lastDrawnIntro = -1;
        let lastDrawnFrameSeed = -1;
        let lastDrawnTrailCount = 0;
        let lastDrawnClickCount = 0;
        let elapsedTime = 0;
        let glyphTime = 0;
        let windowFocused = typeof document.hasFocus === 'function' ? document.hasFocus() : true;
        let introProgress = settingsRef.current.intro && !reducedMotion && windowFocused ? 0 : 1;
        let frameSeed = 0;
        let grainClock = 0;
        let animationFrameId = 0;
        let idleTimerId: number | null = null;
        let resizeFrameId = 0;
        let suspendTimerId: number | null = null;
        let suspendedResources = false;
        let hasSizedOnce = false;
        let rectDirty = true;
        let lastFrameTime = 0;
        let lastDrawAt = 0;
        let lastActivityAt = performance.now();
        let lastPointerSampleAt = 0;
        let lastDpr = settingsRef.current.dpr;
        let visible = true;
        let disposed = false;
        let shadersReady = false;
        let hasDrawnFirstFrame = false;

        const initWebGLResources = (): boolean => {
            const nextParallel = gl.getExtension('KHR_parallel_shader_compile') as ParallelShaderCompileExtension | null;
            const sharedVertexShader = compileShader(gl, gl.VERTEX_SHADER, VERTEX_SHADER);
            if (!sharedVertexShader) {
                return false;
            }
            const nextFieldProgram = linkProgramWithVertexShader(gl, sharedVertexShader, FIELD_SHADER);
            const nextCellProgram = linkProgramWithVertexShader(gl, sharedVertexShader, CELL_SHADER);
            const nextCompositeProgram = linkProgramWithVertexShader(gl, sharedVertexShader, COMPOSITE_SHADER);
            gl.deleteShader(sharedVertexShader);
            const nextPrograms = [nextFieldProgram, nextCellProgram, nextCompositeProgram].filter(
                (entry): entry is ShaderProgramEntry => entry !== null,
            );
            if (nextPrograms.length !== 3 || !nextFieldProgram || !nextCellProgram || !nextCompositeProgram) {
                nextPrograms.forEach((entry) => gl.deleteProgram(entry.program));
                return false;
            }
            if (!nextParallel && !nextPrograms.every((entry) => resolveUniforms(gl, entry))) {
                nextPrograms.forEach((entry) => gl.deleteProgram(entry.program));
                return false;
            }
            const nextVao = gl.createVertexArray();
            const nextFieldTarget = createRenderTarget(gl, 2, gl.LINEAR);
            const nextCellTarget = createRenderTarget(gl, 2, gl.NEAREST);
            if (!nextVao || !nextFieldTarget || !nextCellTarget) {
                if (nextVao) gl.deleteVertexArray(nextVao);
                destroyRenderTarget(gl, nextFieldTarget);
                destroyRenderTarget(gl, nextCellTarget);
                nextPrograms.forEach((entry) => gl.deleteProgram(entry.program));
                return false;
            }
            parallel = nextParallel;
            fieldProgram = nextFieldProgram;
            cellProgram = nextCellProgram;
            compositeProgram = nextCompositeProgram;
            programs = nextPrograms;
            vao = nextVao;
            fieldTarget = nextFieldTarget;
            cellTarget = nextCellTarget;
            atlas = null;
            atlasKey = '';
            paletteKey = '';
            staticDirty = true;
            lastUploadedTrailCount = -1;
            lastUploadedClickCount = -1;
            lastUploadedIntro = -1;
            lastUploadedFrameSeed = -1;
            hasSizedOnce = false;
            shadersReady = !nextParallel;
            return true;
        };

        if (!initWebGLResources()) {
            container.dataset.fallback = 'true';
            if (!gl.isContextLost()) {
                gl.getExtension('WEBGL_lose_context')?.loseContext();
            }
            return undefined;
        }

        const areProgramsLinked = (): boolean =>
            !parallel ||
            programs.every((entry) => Boolean(gl.getProgramParameter(entry.program, parallel!.COMPLETION_STATUS_KHR)));

        const syncAtlas = (): void => {
            const current = settingsRef.current;
            const key = `${current.fontFamily}|${current.characters}`;
            if (key === atlasKey && atlas) {
                return;
            }
            atlasKey = key;
            if (atlas) {
                gl.deleteTexture(atlas.texture);
            }
            atlas = buildGlyphAtlas(gl, current.characters, current.fontFamily);
            staticDirty = true;
            if (current.fontFamily === DEFAULT_FONT) {
                return;
            }
            const fontSpec = `300 64px ${current.fontFamily}`;
            let fontReady = false;
            try {
                fontReady = Boolean(document.fonts?.check?.(fontSpec, current.characters));
            } catch {
                fontReady = false;
            }
            if (fontReady) {
                return;
            }
            document.fonts?.load?.(fontSpec, current.characters).then(
                (loadedFaces) => {
                    if (
                        disposed ||
                        gl.isContextLost() ||
                        atlasKey !== key ||
                        (Array.isArray(loadedFaces) && loadedFaces.length === 0)
                    ) {
                        return;
                    }
                    if (atlas) {
                        gl.deleteTexture(atlas.texture);
                    }
                    atlas = buildGlyphAtlas(gl, current.characters, current.fontFamily, true);
                    staticDirty = true;
                    drawFrame();
                },
                () => {},
            );
        };

        const syncPalette = (): void => {
            const current = settingsRef.current;
            const key = current.colors.join(',');
            if (key === paletteKey) {
                return;
            }
            paletteKey = key;
            current.colors.forEach((hex, index) => rampBuffer.set(rgbToOklab(parseColor(hex)), index * 3));
            staticDirty = true;
        };

        const bindFixedTextureUnits = (): void => {
            if (!fieldTarget || !cellTarget || !atlas) {
                return;
            }
            gl.activeTexture(gl.TEXTURE0);
            gl.bindTexture(gl.TEXTURE_2D, fieldTarget.textures[0]);
            gl.activeTexture(gl.TEXTURE1);
            gl.bindTexture(gl.TEXTURE_2D, fieldTarget.textures[1]);
            gl.activeTexture(gl.TEXTURE2);
            gl.bindTexture(gl.TEXTURE_2D, cellTarget.textures[0]);
            gl.activeTexture(gl.TEXTURE3);
            gl.bindTexture(gl.TEXTURE_2D, cellTarget.textures[1]);
            gl.activeTexture(gl.TEXTURE4);
            gl.bindTexture(gl.TEXTURE_2D_ARRAY, atlas.texture);
        };

        let needsRedraw = false;

        const drawFrame = (): void => {
            if (
                !shadersReady ||
                disposed ||
                gl.isContextLost() ||
                !fieldProgram ||
                !cellProgram ||
                !compositeProgram ||
                !vao ||
                !fieldTarget ||
                !cellTarget
            ) {
                return;
            }
            needsRedraw = false;
            const current = settingsRef.current;
            if (staticDirty || !atlas) {
                syncAtlas();
                syncPalette();
            }
            if (!atlas) {
                return;
            }

            const cellHeight = current.cellSize * viewport.ratio;
            const cellWidth = cellHeight * (ATLAS_CELL_WIDTH / ATLAS_CELL_HEIGHT);
            const gridCols = Math.max(1, Math.ceil(canvas.width / cellWidth));
            const gridRows = Math.max(1, Math.ceil(canvas.height / cellHeight));
            const offsetX = (canvas.width - gridCols * cellWidth) / 2;
            const offsetY = (canvas.height - gridRows * cellHeight) / 2;
            if (sizeRenderTarget(gl, cellTarget, gridCols, gridRows, drawBuffers)) {
                staticDirty = true;
            }
            if (staticDirty) {
                bindFixedTextureUnits();
                gl.bindVertexArray(vao);
                gl.disable(gl.BLEND);
                lastUploadedTrailCount = -1;
                lastUploadedClickCount = -1;
                lastUploadedIntro = -1;
                lastUploadedFrameSeed = -1;
            }

            gl.bindFramebuffer(gl.FRAMEBUFFER, fieldTarget.framebuffer);
            gl.viewport(0, 0, fieldTarget.width, fieldTarget.height);
            gl.useProgram(fieldProgram.program);
            const fieldUniforms = fieldProgram.uniforms;
            if (staticDirty) {
                gl.uniform1f(fieldUniforms.uAspect, viewport.width / viewport.height);
                gl.uniform1i(fieldUniforms.uShape, current.shape);
                gl.uniform3fv(fieldUniforms.uRamp, rampBuffer);
                gl.uniform1i(fieldUniforms.uCount, current.colors.length);
                gl.uniform1f(fieldUniforms.uScale, current.scale);
                gl.uniform1f(fieldUniforms.uSoftness, current.softness);
                gl.uniform1f(fieldUniforms.uFlow, current.flow);
                gl.uniform2f(fieldUniforms.uSeed, current.variation * 3.17, current.variation * 1.91);
                gl.uniform1f(fieldUniforms.uInvRadiusSq, 1 / (current.scrambleRadius * current.scrambleRadius));
                gl.uniform1i(fieldUniforms.uClickEffect, current.clickEffect);
            }
            gl.uniform1f(fieldUniforms.uTime, elapsedTime);
            if (trail.count !== lastUploadedTrailCount) {
                gl.uniform1i(fieldUniforms.uTrailCount, trail.count);
                lastUploadedTrailCount = trail.count;
            }
            if (trail.count > 0) {
                gl.uniform4fv(fieldUniforms.uTrail, trailBuffer, 0, trail.count * 4);
            }
            if (clicks.count !== lastUploadedClickCount) {
                gl.uniform1i(fieldUniforms.uClickCount, clicks.count);
                lastUploadedClickCount = clicks.count;
            }
            if (clicks.count > 0) {
                gl.uniform4fv(fieldUniforms.uClicks, clickBuffer, 0, clicks.count * 4);
            }
            if (introProgress !== lastUploadedIntro) {
                gl.uniform1f(fieldUniforms.uIntro, introProgress);
                lastUploadedIntro = introProgress;
            }
            gl.drawArrays(gl.TRIANGLES, 0, 3);

            gl.bindFramebuffer(gl.FRAMEBUFFER, cellTarget.framebuffer);
            gl.viewport(0, 0, gridCols, gridRows);
            gl.useProgram(cellProgram.program);
            const cellUniforms = cellProgram.uniforms;
            if (staticDirty) {
                gl.uniform1i(cellUniforms.uField, 0);
                gl.uniform1i(cellUniforms.uAux, 1);
                gl.uniform2f(cellUniforms.uResInv, 1 / canvas.width, 1 / canvas.height);
                gl.uniform2f(cellUniforms.uCell, cellWidth, cellHeight);
                gl.uniform2f(cellUniforms.uOffset, offsetX, offsetY);
                gl.uniform1f(cellUniforms.uCount, atlas.count);
                gl.uniform1f(cellUniforms.uBlankIndex, atlas.blankIndex);
                gl.uniform1f(cellUniforms.uDensity, current.density);
                gl.uniform1f(cellUniforms.uOpacity, current.glyphOpacity);
                gl.uniform1f(cellUniforms.uFlicker, reducedMotion ? 0 : current.flicker);
                gl.uniform1f(cellUniforms.uDepth, current.depthOfField);
                gl.uniform1f(cellUniforms.uSeedValue, current.variation);
                gl.uniform1f(cellUniforms.uLight, current.lightMode ? 1 : 0);
            }
            if (staticDirty || current.flicker > 0.001 || introProgress < 1 || trail.count > 0 || clicks.count > 0) {
                gl.uniform1f(cellUniforms.uGlyphTime, glyphTime);
            }
            gl.drawArrays(gl.TRIANGLES, 0, 3);

            gl.bindFramebuffer(gl.FRAMEBUFFER, null);
            gl.viewport(0, 0, canvas.width, canvas.height);
            gl.useProgram(compositeProgram.program);
            const compositeUniforms = compositeProgram.uniforms;
            if (staticDirty) {
                gl.uniform1i(compositeUniforms.uField, 0);
                gl.uniform1i(compositeUniforms.uCellMeta, 2);
                gl.uniform1i(compositeUniforms.uCellColor, 3);
                gl.uniform1i(compositeUniforms.uAtlas, 4);
                gl.uniform2f(compositeUniforms.uCellInv, 1 / cellWidth, 1 / cellHeight);
                gl.uniform2f(compositeUniforms.uOffset, offsetX, offsetY);
                gl.uniform2i(compositeUniforms.uGridMax, gridCols - 1, gridRows - 1);
                gl.uniform1f(compositeUniforms.uBaseLod, Math.log2(ATLAS_CELL_HEIGHT / cellHeight));
                gl.uniform1f(compositeUniforms.uGlow, current.glow * 0.36);
                gl.uniform1f(compositeUniforms.uGradient, current.gradientOpacity);
                gl.uniform1f(compositeUniforms.uGrain, current.grain);
                gl.uniform1f(compositeUniforms.uLight, current.lightMode ? 1 : 0);
                staticDirty = false;
            }
            if (current.grain > 0.001 && frameSeed !== lastUploadedFrameSeed) {
                gl.uniform1f(compositeUniforms.uFrame, frameSeed);
                lastUploadedFrameSeed = frameSeed;
            }
            gl.drawArrays(gl.TRIANGLES, 0, 3);

            if (!hasDrawnFirstFrame) {
                hasDrawnFirstFrame = true;
                canvas.classList.add('ascii-backdrop-canvas--visible');
            }
            lastDrawnElapsedTime = elapsedTime;
            lastDrawnGlyphTime = glyphTime;
            lastDrawnIntro = introProgress;
            lastDrawnFrameSeed = frameSeed;
            lastDrawnTrailCount = trail.count;
            lastDrawnClickCount = clicks.count;

            if (typeof gl.invalidateFramebuffer === 'function') {
                gl.bindFramebuffer(gl.FRAMEBUFFER, fieldTarget.framebuffer);
                gl.invalidateFramebuffer(gl.FRAMEBUFFER, drawBuffers);
                gl.bindFramebuffer(gl.FRAMEBUFFER, cellTarget.framebuffer);
                gl.invalidateFramebuffer(gl.FRAMEBUFFER, drawBuffers);
                gl.bindFramebuffer(gl.FRAMEBUFFER, null);
            }
        };

        const clearSuspendTimer = (): void => {
            if (suspendTimerId !== null) {
                window.clearTimeout(suspendTimerId);
                suspendTimerId = null;
            }
        };

        const clearIdleTimer = (): void => {
            if (idleTimerId !== null) {
                window.clearTimeout(idleTimerId);
                idleTimerId = null;
            }
        };

        const cancelScheduledFrame = (): void => {
            clearIdleTimer();
            if (animationFrameId) {
                cancelAnimationFrame(animationFrameId);
                animationFrameId = 0;
            }
        };

        const releaseGpuObjects = (): void => {
            if (!gl.isContextLost()) {
                destroyRenderTarget(gl, fieldTarget);
                destroyRenderTarget(gl, cellTarget);
                if (atlas) {
                    gl.deleteTexture(atlas.texture);
                }
                if (vao) {
                    gl.deleteVertexArray(vao);
                }
                programs.forEach((entry) => gl.deleteProgram(entry.program));
            }
            fieldTarget = null;
            cellTarget = null;
            atlas = null;
            atlasKey = '';
            vao = null;
            programs = [];
            fieldProgram = null;
            cellProgram = null;
            compositeProgram = null;
            parallel = null;
            shadersReady = false;
            hasDrawnFirstFrame = false;
            canvas.classList.remove('ascii-backdrop-canvas--visible');
        };

        const isPaused = (): boolean =>
            disposed || suspendedResources || !visible || document.hidden || (!windowFocused && shadersReady);

        const shouldAnimate = (now: number): boolean => {
            if (!shadersReady) {
                return true;
            }
            const current = settingsRef.current;
            const hasInteraction = introProgress < 1 || clicks.count > 0 || trail.count > 0;
            if (hasInteraction) {
                return true;
            }
            const hasAmbientMotion =
                !reducedMotion &&
                (current.speed > 0.0001 || current.flicker > 0.0001 || current.grain > 0.001);
            if (!hasAmbientMotion) {
                return false;
            }
            const isIdleExpired =
                current.idleTimeoutMs > 0 && now - lastActivityAt >= current.idleTimeoutMs;
            return !isIdleExpired;
        };

        const scheduleNextFrame = (delayMs = 0): void => {
            if (isPaused() || animationFrameId || idleTimerId !== null) {
                return;
            }
            if (delayMs > 4) {
                idleTimerId = window.setTimeout(() => {
                    idleTimerId = null;
                    if (!isPaused() && !animationFrameId) {
                        animationFrameId = requestAnimationFrame(tick);
                    }
                }, delayMs);
                return;
            }
            animationFrameId = requestAnimationFrame(tick);
        };

        const tick = (now: number): void => {
            animationFrameId = 0;
            if (isPaused() || gl.isContextLost()) {
                return;
            }
            if (!shadersReady) {
                if (!areProgramsLinked()) {
                    scheduleNextFrame();
                    return;
                }
                if (!programs.every((entry) => resolveUniforms(gl, entry))) {
                    container.dataset.fallback = 'true';
                    dispose();
                    return;
                }
                shadersReady = true;
                staticDirty = true;
            }
            const current = settingsRef.current;
            const hasInteraction = introProgress < 1 || clicks.count > 0 || trail.count > 0;
            const targetFps = current.maxFps
                ? clampValue(current.maxFps, 1, 120)
                : hasInteraction
                    ? ACTIVE_TARGET_FPS
                    : IDLE_TARGET_FPS;
            const frameIntervalMs = 1000 / targetFps;
            if (lastDrawAt > 0 && targetFps < 120) {
                const remainingMs = frameIntervalMs - (now - lastDrawAt);
                if (remainingMs > 2.5) {
                    if (shouldAnimate(now)) {
                        scheduleNextFrame(
                            !hasInteraction && targetFps <= 30 ? Math.max(0, Math.round(remainingMs - 8)) : 0,
                        );
                    } else {
                        lastFrameTime = 0;
                        lastDrawAt = 0;
                    }
                    return;
                }
            }
            const deltaSeconds = lastFrameTime
                ? clampValue((now - lastFrameTime) / 1000, 0.001, 0.1)
                : 1 / Math.min(targetFps, 60);
            lastFrameTime = now;
            lastDrawAt = now;
            if (!reducedMotion) {
                elapsedTime += deltaSeconds * current.speed * 0.5;
                glyphTime += deltaSeconds * Math.max(current.speed, 0.15);
            }
            if (introProgress < 1) {
                introProgress = Math.min(1, introProgress + deltaSeconds / INTRO_SECONDS);
                if (introProgress >= 1) {
                    lastActivityAt = now;
                }
            }
            if (!reducedMotion && current.grain > 0.001) {
                grainClock += deltaSeconds;
                if (grainClock > 1 / 15) {
                    grainClock = 0;
                    frameSeed = (frameSeed + 1) % 97;
                }
            }
            advancePointerSamples(trail, trailBuffer, deltaSeconds, TRAIL_LIFE, false);
            advancePointerSamples(clicks, clickBuffer, deltaSeconds, CLICK_LIFE, true);
            const frameChanged =
                !hasDrawnFirstFrame ||
                staticDirty ||
                elapsedTime !== lastDrawnElapsedTime ||
                (glyphTime !== lastDrawnGlyphTime && (current.flicker > 0.001 || hasInteraction)) ||
                introProgress !== lastDrawnIntro ||
                trail.count > 0 ||
                lastDrawnTrailCount > 0 ||
                clicks.count > 0 ||
                lastDrawnClickCount > 0 ||
                (current.grain > 0.001 && frameSeed !== lastDrawnFrameSeed);
            if (frameChanged) {
                drawFrame();
            }

            if (!shouldAnimate(now) || !windowFocused) {
                lastFrameTime = 0;
                lastDrawAt = 0;
                if (typeof gl.flush === 'function') {
                    gl.flush();
                }
                return;
            }
            const nextDelayMs =
                !hasInteraction && targetFps <= 30 ? Math.max(0, Math.round(frameIntervalMs - 14)) : 0;
            scheduleNextFrame(nextDelayMs);
        };

        const wake = (immediate = false): void => {
            if (isPaused()) {
                return;
            }
            if (immediate) {
                clearIdleTimer();
                lastDrawAt = 0;
            }
            if (!animationFrameId && idleTimerId === null) {
                animationFrameId = requestAnimationFrame(tick);
            }
        };

        const syncContainerRect = (): void => {
            const rect = container.getBoundingClientRect();
            cachedRect.left = rect.left;
            cachedRect.top = rect.top;
            cachedRect.width = Math.max(1, rect.width);
            cachedRect.height = Math.max(1, rect.height);
            rectDirty = false;
        };

        const markRectDirty = (): void => {
            rectDirty = true;
        };

        const applyResize = (): boolean => {
            if (!fieldTarget || gl.isContextLost()) {
                return false;
            }
            const current = settingsRef.current;
            syncContainerRect();
            viewport.width = Math.max(1, container.clientWidth);
            viewport.height = Math.max(1, container.clientHeight);
            const baseRatio = current.dpr
                ? clampValue(current.dpr, 0.5, 2)
                : Math.min(window.devicePixelRatio || 1, DEFAULT_MAX_DPR);
            const pixelBudgetRatio = Math.sqrt(MAX_CANVAS_PIXELS / Math.max(1, viewport.width * viewport.height));
            viewport.ratio = Math.max(0.35, Math.min(baseRatio, pixelBudgetRatio));
            const nextWidth = Math.max(1, Math.round(viewport.width * viewport.ratio));
            const nextHeight = Math.max(1, Math.round(viewport.height * viewport.ratio));
            const sizeChanged = canvas.width !== nextWidth || canvas.height !== nextHeight;
            if (sizeChanged) {
                canvas.width = nextWidth;
                canvas.height = nextHeight;
            }
            const fieldScale = Math.min(0.25, MAX_FIELD_DIMENSION / Math.max(canvas.width, canvas.height, 1));
            const fieldResized = sizeRenderTarget(
                gl,
                fieldTarget,
                Math.max(1, Math.round(canvas.width * fieldScale)),
                Math.max(1, Math.round(canvas.height * fieldScale)),
                drawBuffers,
            );
            if (!sizeChanged && !fieldResized && hasSizedOnce) {
                return false;
            }
            hasSizedOnce = true;
            staticDirty = true;
            lastActivityAt = performance.now();
            if (isPaused()) {
                needsRedraw = true;
            } else {
                wake(true);
            }
            return true;
        };

        const scheduleResize = (): void => {
            if (disposed || resizeFrameId) {
                return;
            }
            resizeFrameId = requestAnimationFrame(() => {
                resizeFrameId = 0;
                if (!disposed) {
                    applyResize();
                }
            });
        };

        const locatePointer = (event: PointerEvent): void => {
            if (rectDirty) {
                syncContainerRect();
            }
            const normalizedX = (event.clientX - cachedRect.left) / cachedRect.width;
            const normalizedY = 1 - (event.clientY - cachedRect.top) / cachedRect.height;
            const aspect = cachedRect.width / cachedRect.height;
            pointer.inside = normalizedX >= 0 && normalizedX <= 1 && normalizedY >= 0 && normalizedY <= 1;
            pointer.coordX = (normalizedX - 0.5) * aspect;
            pointer.coordY = normalizedY - 0.5;
        };

        const handlePointerMove = (event: PointerEvent): void => {
            if (!settingsRef.current.mouseInteraction || reducedMotion || isPaused()) {
                return;
            }
            const now = performance.now();
            if (now - lastPointerSampleAt < TRAIL_MIN_INTERVAL_MS) {
                return;
            }
            locatePointer(event);
            if (!pointer.inside) {
                return;
            }
            const head = trail.count > 0 ? trail.items[0] : null;
            let distSq = Infinity;
            if (head) {
                const deltaX = pointer.coordX - head.coordX;
                const deltaY = pointer.coordY - head.coordY;
                distSq = deltaX * deltaX + deltaY * deltaY;
                if (distSq < TRAIL_STEP_SQ) {
                    return;
                }
            }
            lastPointerSampleAt = now;
            if (head && head.age < 0.1) {
                const distance = Math.sqrt(distSq);
                const steps = Math.min(2, Math.floor(distance / (TRAIL_STEP * 2)));
                if (steps > 0) {
                    const headX = head.coordX;
                    const headY = head.coordY;
                    const spanX = pointer.coordX - headX;
                    const spanY = pointer.coordY - headY;
                    for (let stepIndex = 1; stepIndex <= steps; stepIndex += 1) {
                        const ratio = stepIndex / (steps + 1);
                        pushPointerSampleFront(trail, headX + spanX * ratio, headY + spanY * ratio);
                    }
                }
            }
            pushPointerSampleFront(trail, pointer.coordX, pointer.coordY);
            lastActivityAt = now;
            wake(true);
        };

        const handlePointerDown = (event: PointerEvent): void => {
            if (!settingsRef.current.clickEffect || reducedMotion || isPaused()) {
                return;
            }
            locatePointer(event);
            if (!pointer.inside) {
                return;
            }
            pushPointerSampleFront(clicks, pointer.coordX, pointer.coordY);
            lastActivityAt = performance.now();
            wake(true);
        };

        let pointerMoveBound = false;
        let pointerDownBound = false;
        let scrollBound = false;
        const syncPointerListeners = (): void => {
            const interactiveNow = visible && !document.hidden && !suspendedResources && !reducedMotion;
            const wantMove = interactiveNow && settingsRef.current.mouseInteraction;
            const wantDown = interactiveNow && settingsRef.current.clickEffect > 0;
            const wantScroll = wantMove || wantDown;
            if (wantMove && !pointerMoveBound) {
                window.addEventListener('pointermove', handlePointerMove, { passive: true });
                pointerMoveBound = true;
            } else if (!wantMove && pointerMoveBound) {
                window.removeEventListener('pointermove', handlePointerMove);
                pointerMoveBound = false;
            }
            if (wantDown && !pointerDownBound) {
                window.addEventListener('pointerdown', handlePointerDown, { passive: true });
                pointerDownBound = true;
            } else if (!wantDown && pointerDownBound) {
                window.removeEventListener('pointerdown', handlePointerDown);
                pointerDownBound = false;
            }
            if (wantScroll && !scrollBound) {
                window.addEventListener('scroll', markRectDirty, { passive: true, capture: true });
                scrollBound = true;
            } else if (!wantScroll && scrollBound) {
                window.removeEventListener('scroll', markRectDirty, { capture: true });
                scrollBound = false;
            }
        };

        const suspendResources = (): void => {
            clearSuspendTimer();
            if (disposed || suspendedResources) {
                return;
            }
            suspendedResources = true;
            cancelScheduledFrame();
            trail.count = 0;
            clicks.count = 0;
            lastFrameTime = 0;
            lastDrawAt = 0;
            syncPointerListeners();
            container.dataset.fallback = 'true';
            releaseGpuObjects();
            canvas.width = 0;
            canvas.height = 0;
        };

        const scheduleSuspendWithGrace = (): void => {
            clearSuspendTimer();
            if (!suspendedResources && !disposed) {
                suspendTimerId = window.setTimeout(() => {
                    suspendTimerId = null;
                    if ((document.hidden || !visible) && !disposed) {
                        suspendResources();
                    }
                }, OFFSCREEN_SUSPEND_MS);
            }
        };

        const resumeResources = (): void => {
            clearSuspendTimer();
            if (disposed || document.hidden || !visible) {
                return;
            }
            suspendedResources = false;
            rectDirty = true;
            syncPointerListeners();
            if (!fieldProgram && !initWebGLResources()) {
                container.dataset.fallback = 'true';
                return;
            }
            delete container.dataset.fallback;
            introProgress = 1;
            lastFrameTime = 0;
            lastDrawAt = 0;
            lastActivityAt = performance.now();
            applyResize();
        };

        const handleVisibilityChange = (): void => {
            if (document.hidden) {
                cancelScheduledFrame();
                trail.count = 0;
                clicks.count = 0;
                lastFrameTime = 0;
                lastDrawAt = 0;
                syncPointerListeners();
                scheduleSuspendWithGrace();
                return;
            }
            clearSuspendTimer();
            syncPointerListeners();
            if (visible && (suspendedResources || !fieldProgram)) {
                resumeResources();
                return;
            }
            lastFrameTime = 0;
            lastDrawAt = 0;
            if (visible && (needsRedraw || shouldAnimate(performance.now()))) {
                wake(true);
            }
        };

        const handleWindowBlur = (): void => {
            windowFocused = false;
            if (!shadersReady) {
                introProgress = 1;
                return;
            }
            cancelScheduledFrame();
            lastFrameTime = 0;
            lastDrawAt = 0;
            if (introProgress < 1 && visible && !document.hidden) {
                introProgress = 1;
                drawFrame();
            }
        };

        const handleWindowFocus = (): void => {
            windowFocused = true;
            lastFrameTime = 0;
            lastDrawAt = 0;
            if (visible && !document.hidden && (needsRedraw || shouldAnimate(performance.now()))) {
                wake(true);
            }
        };

        const handleContextLost = (event: Event): void => {
            event.preventDefault();
            cancelScheduledFrame();
            if (resizeFrameId) {
                cancelAnimationFrame(resizeFrameId);
                resizeFrameId = 0;
            }
            hasDrawnFirstFrame = false;
            canvas.classList.remove('ascii-backdrop-canvas--visible');
            container.dataset.fallback = 'true';
        };

        const handleContextRestored = (): void => {
            if (disposed) {
                return;
            }
            if (!initWebGLResources()) {
                container.dataset.fallback = 'true';
                return;
            }
            delete container.dataset.fallback;
            introProgress = 1;
            lastFrameTime = 0;
            lastActivityAt = performance.now();
            applyResize();
        };

        const resizeObserver = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(scheduleResize) : null;
        resizeObserver?.observe(container);
        const intersectionObserver =
            typeof IntersectionObserver !== 'undefined'
                ? new IntersectionObserver((entries) => {
                    const nextVisible = entries.some((entry) => entry.isIntersecting);
                    if (nextVisible === visible) {
                        return;
                    }
                    visible = nextVisible;
                    if (!visible) {
                        cancelScheduledFrame();
                        trail.count = 0;
                        clicks.count = 0;
                        lastFrameTime = 0;
                        lastDrawAt = 0;
                        syncPointerListeners();
                        scheduleSuspendWithGrace();
                        return;
                    }
                    if (document.hidden) {
                        return;
                    }
                    clearSuspendTimer();
                    rectDirty = true;
                    syncPointerListeners();
                    if (suspendedResources || !fieldProgram) {
                        resumeResources();
                        return;
                    }
                    lastFrameTime = 0;
                    if (needsRedraw || shouldAnimate(performance.now())) {
                        wake(true);
                    }
                })
                : null;
        intersectionObserver?.observe(container);

        const handleReducedMotionChange = (event?: MediaQueryListEvent): void => {
            if (disposed) {
                return;
            }
            const nextReduced = event?.matches ?? reducedMotionQuery?.matches ?? false;
            if (nextReduced === reducedMotion) {
                return;
            }
            reducedMotion = nextReduced;
            staticDirty = true;
            syncPointerListeners();
            if (reducedMotion) {
                introProgress = 1;
                trail.count = 0;
                clicks.count = 0;
                cancelScheduledFrame();
                lastFrameTime = 0;
                lastDrawAt = 0;
                if (isPaused()) {
                    needsRedraw = true;
                } else {
                    drawFrame();
                }
                return;
            }
            lastActivityAt = performance.now();
            lastFrameTime = 0;
            lastDrawAt = 0;
            if (isPaused()) {
                needsRedraw = true;
            } else if (shouldAnimate(performance.now())) {
                wake(true);
            } else {
                drawFrame();
            }
        };

        syncPointerListeners();
        if (reducedMotionQuery && typeof reducedMotionQuery.addEventListener === 'function') {
            reducedMotionQuery.addEventListener('change', handleReducedMotionChange);
        }
        window.addEventListener('blur', handleWindowBlur);
        window.addEventListener('focus', handleWindowFocus);
        document.addEventListener('visibilitychange', handleVisibilityChange);
        canvas.addEventListener('webglcontextlost', handleContextLost);
        canvas.addEventListener('webglcontextrestored', handleContextRestored);
        applyResize();
        syncAndDrawRef.current = () => {
            syncPointerListeners();
            staticDirty = true;
            lastActivityAt = performance.now();
            if (settingsRef.current.dpr !== lastDpr) {
                lastDpr = settingsRef.current.dpr;
                if (applyResize()) {
                    return;
                }
            }
            if (isPaused()) {
                needsRedraw = true;
            } else {
                wake(true);
            }
        };

        const dispose = (): void => {
            if (disposed) {
                return;
            }
            disposed = true;
            clearSuspendTimer();
            cancelScheduledFrame();
            if (resizeFrameId) {
                cancelAnimationFrame(resizeFrameId);
                resizeFrameId = 0;
            }
            syncAndDrawRef.current = null;
            resizeObserver?.disconnect();
            intersectionObserver?.disconnect();
            if (reducedMotionQuery && typeof reducedMotionQuery.removeEventListener === 'function') {
                reducedMotionQuery.removeEventListener('change', handleReducedMotionChange);
            }
            if (pointerMoveBound) {
                window.removeEventListener('pointermove', handlePointerMove);
                pointerMoveBound = false;
            }
            if (pointerDownBound) {
                window.removeEventListener('pointerdown', handlePointerDown);
                pointerDownBound = false;
            }
            if (scrollBound) {
                window.removeEventListener('scroll', markRectDirty, { capture: true });
                scrollBound = false;
            }
            window.removeEventListener('blur', handleWindowBlur);
            window.removeEventListener('focus', handleWindowFocus);
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            canvas.removeEventListener('webglcontextlost', handleContextLost);
            canvas.removeEventListener('webglcontextrestored', handleContextRestored);
            const contextLost = gl.isContextLost();
            if (!contextLost) {
                destroyRenderTarget(gl, fieldTarget);
                destroyRenderTarget(gl, cellTarget);
                if (atlas) {
                    gl.deleteTexture(atlas.texture);
                }
                if (vao) {
                    gl.deleteVertexArray(vao);
                }
                programs.forEach((entry) => gl.deleteProgram(entry.program));
            }
            fieldTarget = null;
            cellTarget = null;
            atlas = null;
            vao = null;
            programs = [];
            if (!contextLost) {
                if (!canvas.isConnected) {
                    gl.getExtension('WEBGL_lose_context')?.loseContext();
                } else {
                    queueMicrotask(() => {
                        if (mountGenerationRef.current === mountGeneration && !gl.isContextLost()) {
                            gl.getExtension('WEBGL_lose_context')?.loseContext();
                        }
                    });
                }
            }
            canvas.width = 0;
            canvas.height = 0;
        };

        return dispose;
    }, []);

    useLayoutEffect(() => {
        if (lastSyncedSignatureRef.current === settingsSignature) {
            return;
        }
        lastSyncedSignatureRef.current = settingsSignature;
        syncAndDrawRef.current?.();
    }, [settingsSignature]);

    return (
        <div
            ref={containerRef}
            className={`ascii-backdrop-container${className ? ` ${className}` : ''}`}
            style={style}
            {...rest}
        >
            <canvas ref={canvasRef} className="ascii-backdrop-canvas" aria-hidden="true" />
        </div>
    );
});

export default AsciiBackdrop;
