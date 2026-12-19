import { memo, useEffect, useRef, type CSSProperties } from 'react';
import './StrandsOrb.css';

const ROLE_COUNT = 7;

const VERTEX_SOURCE = `#version 300 es
in vec2 position;
void main() {
    gl_Position = vec4(position, 0.0, 1.0);
}
`;

const FRAGMENT_SOURCE = `#version 300 es
precision highp float;

uniform vec2 uResolution;
uniform vec4 uParams0;
uniform vec4 uParams1;
uniform vec4 uParams2;
uniform vec4 uParams3;
uniform vec4 uParams4;
uniform vec4 uParams5;
uniform vec3 uPalette[12];

out vec4 fragColor;

float sstep(float a, float b, float x) {
    float t = clamp((x - a) / (b - a), 0.0, 1.0);
    return t * t * (3.0 - 2.0 * t);
}

float fastErf(float x) {
    float a = abs(x);
    float t = 1.0 + a * (0.278393 + a * (0.230389 + a * (0.000972 + a * 0.078108)));
    float t2 = t * t;
    float y = 1.0 - 1.0 / (t2 * t2);
    return x < 0.0 ? -y : y;
}

float fastTanh(float z) {
    float c = clamp(z, -3.2, 3.2);
    float z2 = c * c;
    return c * (27.0 + z2) / (27.0 + 9.0 * z2);
}

float softp(float z) {
    if (z > 0.25) return z;
    if (z < -0.25) return 0.0;
    return 0.03 * log(1.0 + exp(z * 33.333333));
}

vec3 grad4(vec3 c0, vec3 c1, vec3 c2, vec3 c3, float p1, float p2, float f) {
    vec3 c = mix(c0, c1, sstep(0.0, p1, f));
    c = mix(c, c2, sstep(p1, p2, f));
    return mix(c, c3, sstep(p2, 1.0, f));
}

float sheetFillOnly(float tt, float H, float sg, float isLight) {
    float invSg = 1.0 / sg;
    float fill = 0.5 * (fastErf(tt * invSg) - fastErf((tt - H) * invSg)) / H;
    float ewH = 0.04 * H;
    float se = sqrt(sg * sg + 0.25 * ewH * ewH);
    float de = (tt - H + 0.5 * ewH) / se;
    float eg = exp(-de * de) / (se * 1.7724539);
    return 0.6 * fill * (1.0 - 0.55 * isLight) + (0.056704 * eg) * (1.0 + 1.3 * isLight);
}

vec2 sheetWeights(float tt, float H, float sig, float sigB, float hasRidges, float isLight) {
    float invH = 1.0 / H;
    float ewH = 0.04 * H;
    float invSig = 1.0 / sig;
    float fill0 = 0.5 * (fastErf(tt * invSig) - fastErf((tt - H) * invSig)) * invH;
    float se0 = sqrt(sig * sig + 0.25 * ewH * ewH);
    float de0 = (tt - H + 0.5 * ewH) / se0;
    float eg0 = exp(-de0 * de0) / (se0 * 1.7724539);
    float rid0 = 0.0;
    if (hasRidges > 0.5) {
        float rgw = sqrt(sig * sig + 0.0025 * H * H);
        float invRgw = 1.0 / rgw;
        float d1 = (tt - 0.45 * H) * invRgw;
        float d2 = (tt - 0.241 * H) * invRgw;
        rid0 = 0.0225676 * (exp(-d1 * d1) + 0.7 * exp(-d2 * d2)) * invRgw;
    }
    float lightScale = 1.0 + 1.3 * isLight;
    float fillScale = 0.6 * (1.0 - 0.55 * isLight);
    float res0 = fillScale * fill0 + (0.056704 * eg0 + rid0) * lightScale;

    float invSigB = 1.0 / sigB;
    float fill1 = 0.5 * (fastErf(tt * invSigB) - fastErf((tt - H) * invSigB)) * invH;
    float se1 = sqrt(sigB * sigB + 0.25 * ewH * ewH);
    float de1 = (tt - H + 0.5 * ewH) / se1;
    float eg1 = exp(-de1 * de1) / (se1 * 1.7724539);
    float res1 = fillScale * fill1 + (0.056704 * eg1) * lightScale;

    return vec2(res0, res1);
}

vec3 lightInk(vec3 L, float halo, vec3 body, vec3 warmWhite) {
    float lum = dot(L, vec3(0.2126, 0.7152, 0.0722));
    float cov = 1.0 - exp(-lum * 2.6);
    float maxCh = max(max(L.r, max(L.g, L.b)), 1e-4);
    vec3 hue = L / maxCh;
    float minHue = clamp(min(hue.r, min(hue.g, hue.b)), 0.0, 1.0);
    float white = minHue * sqrt(minHue);
    vec3 ink = hue * hue * 0.88;
    float coreAmt = white * smoothstep(0.05, 2.2, lum) * 0.92;
    vec3 cream = mix(mix(warmWhite, vec3(1.0), 0.3), vec3(1.0, 0.985, 0.95), smoothstep(1.2, 3.5, lum));
    vec3 c = mix(body, vec3(0.66, 0.69, 0.76), halo * 0.32);
    c = mix(c, ink, cov * (1.0 - white));
    return mix(c, cream, clamp(coreAmt, 0.0, 1.0));
}

void main() {
    float radiusEff = uParams0.x;
    float px = uParams0.y;
    float appear = uParams0.z;
    float opacity = uParams0.w;
    float isLight = uParams4.w;

    float minDim = min(uResolution.x, uResolution.y);
    vec2 pc = ((gl_FragCoord.xy - 0.5 * uResolution) / minDim) / radiusEff;
    float rho2 = dot(pc, pc);
    float outerLimit = 1.0 + 2.0 * px;

    if (rho2 > outerLimit * outerLimit) {
        if (isLight < 0.5) {
            fragColor = vec4(0.0);
            return;
        }
        float rhoOut = sqrt(rho2);
        float shD = (rhoOut - 0.985) * 14.285714;
        float sh = 0.07 * exp(-shD * shD) * smoothstep(-0.6, 0.4, -pc.y) * appear * opacity;
        fragColor = vec4(0.0, 0.0, 0.0, sh);
        return;
    }

    float rho = sqrt(rho2);
    float r = min(rho, 0.9995);
    float r2 = r * r;
    float bend = r2 * r2 * r;

    float refractK = uParams5.y;
    float sc = (1.0 - 0.278 * refractK * (1.0 - bend)) * (1.0 - 0.632 * refractK * bend) * uParams5.z;
    vec2 u = pc * sc;
    float fp = 0.5 * px * sc;

    float x = u.x;
    float uy = u.y;
    float ya = ((uParams2.w * x + uParams2.z) * x + uParams2.y) * x + uParams2.x;

    float bxD = (x - uParams1.w) * 1.4537;
    float bump = exp(-bxD * bxD);
    float hW = 0.02 + softp(-0.14 + uParams3.x * bump);

    float cphi = cos(1.5707963 + uParams5.w * (x + 0.0664) - uParams1.z);
    float envD = (x - 0.0634) * 1.45497;
    float envC = (0.0886 + 0.3 * exp(-envD * envD)) * uParams3.y;
    float hC = -envC * fastTanh(cphi * 1.666667);

    float thD = cphi * 2.0;
    float th = 0.051 * exp(-thD * thD);
    float sigBase = 0.005 + 0.05 * bend;
    float fp2th2 = fp * fp + th * th;
    float sig = sqrt(sigBase * sigBase + fp2th2);
    float sigB = sqrt(0.00746496 + fp2th2);

    float ax = abs(x + 0.0421) * 2.361275;
    float mend = exp(-ax * ax * (0.88 + 0.14 * ax));

    vec3 warmWhite = uPalette[3];
    float Hw = max(abs(hW), 1e-4);
    float ttW = uy - ya;
    vec2 wW = sheetWeights(ttW, Hw, sig, sigB, 1.0, isLight);
    float fW = clamp(ttW / Hw, 0.0, 1.0);
    vec3 cW = grad4(warmWhite, uPalette[2], uPalette[1], uPalette[7], 0.2351, 0.5643, fW);
    cW = mix(cW, uPalette[0], sstep(0.75, 1.0, fW) * sstep(0.196, 0.3376, hW));
    vec3 colW = mix(cW, uPalette[9], sstep(0.3, 1.2, sig / Hw));
    vec3 colWb = mix(cW, uPalette[9], sstep(0.3, 1.2, sigB / Hw));

    float Hc = max(abs(hC), 1e-4);
    float signC = hC >= 0.0 ? 1.0 : -1.0;
    float ttC = ttW * signC;
    vec2 wC = sheetWeights(ttC, Hc, sig, sigB, 0.0, isLight);
    float fC = clamp(ttC / Hc, 0.0, 1.0);
    vec3 cC = grad4(uPalette[8], uPalette[4], uPalette[5], uPalette[6], 0.15, 0.7931, fC);
    vec3 colC = mix(cC, uPalette[10], sstep(0.3, 1.2, sig / Hc));
    vec3 colCb = mix(cC, uPalette[10], sstep(0.3, 1.2, sigB / Hc));

    float wWmend = 0.2101 * mend;
    float wCmend = 0.28 * mend;
    vec3 L = colW * (wW.x * wWmend) + colC * (wC.x * wCmend);
    vec3 Lb = colWb * (wW.y * wWmend) + colCb * (wC.y * wCmend);

    if (bend > 0.12) {
        float dispShift = 0.023 * bend * uy;
        float rW = sheetFillOnly(ttW - dispShift, Hw, sig, isLight);
        float bW = sheetFillOnly(ttW + dispShift, Hw, sig, isLight);
        float rC = sheetFillOnly(ttC - dispShift * signC, Hc, sig, isLight);
        float bC = sheetFillOnly(ttC + dispShift * signC, Hc, sig, isLight);
        L.r = colW.r * (rW * wWmend) + colC.r * (rC * wCmend);
        L.b = colW.b * (bW * wWmend) + colC.b * (bC * wCmend);
    }

    float wh = sqrt(0.0256 + envC * envC * cphi * cphi);
    float dg = ttW / wh;
    vec3 G = vec3(1.0, 0.97, 0.92) * (exp(-dg * dg) * 0.03402 / wh * mend);

    float bxx = (x - uParams3.z) * 5.40833;
    float byy = (uy - uParams3.w) * uParams4.x;
    G += uPalette[11] * (exp(-bxx * bxx - byy * byy) * uParams4.y);

    float hb = (ttW - 0.3 * hW) / (0.07 + 0.45 * hW + 0.3 * envC);
    float halo = exp(-hb * hb) * mend * appear;

    float introClip = sstep(uParams5.x, uParams5.x - 0.5, abs(x));
    vec3 totalL = (L + 0.1728 * Lb + 1.16 * G) * uParams4.z * introClip;

    vec2 d = pc / max(rho, 1e-6);
    float k1 = max(0.0, d.x * 0.94 - d.y * 0.34);
    float k2 = max(0.0, -d.x * 0.5 + d.y * 0.87);
    k1 *= k1;
    k2 *= k2;
    float key = 0.4 * (k1 * k1 * k1) + 0.2 * (k2 * k2 * k2);

    float ringD = (r - 0.985) * 90.9091;
    float ring = exp(-ringD * ringD);

    float h1 = max(0.0, -d.x * 0.6 + d.y * 0.8);
    float h2 = max(0.0, d.x * 0.8 - d.y * 0.6);
    float hzk = 0.25 + 0.7 * (h1 * h1) + (h2 * h2);
    float hazeD = (1.0 - r) * 11.1111;
    float haze = exp(-hazeD * hazeD) * hzk * 0.143;

    vec3 orb;
    if (isLight > 0.5) {
        float lz = dot(d * r, vec2(-0.55, 0.83));
        vec3 body = mix(vec3(0.885, 0.893, 0.915), vec3(0.972, 0.975, 0.983), 0.5 + 0.5 * lz);
        float fres = smoothstep(0.8, 1.0, r);
        body = mix(body, vec3(0.82, 0.83, 0.86), fres * fres * 0.5);
        orb = lightInk(totalL, halo, body, warmWhite);
        float spD = (r - 0.955) * 33.3333;
        float spDot = max(0.0, dot(d, vec2(-0.55, 0.83)));
        float spec = exp(-spD * spD) * (spDot * spDot * spDot);
        orb = mix(orb, vec3(1.0), clamp(spec * 0.935 + haze * 0.6, 0.0, 1.0));
        float edgeD = (1.0 - r) / (0.01 + 1.2 * px);
        orb *= 1.0 - 0.12 * exp(-edgeD * edgeD);
    } else {
        vec3 col = 1.0 - exp(-totalL);
        orb = vec3(0.04) + col * (1.0 + 0.11 * bend) + ring * key * uParams1.y + haze * vec3(1.0, 1.02, 1.04);
        orb = clamp(orb, 0.0, 1.0);
        float gray = dot(orb, vec3(0.2126, 0.7152, 0.0722));
        orb = clamp(mix(vec3(gray), orb, 1.53), 0.0, 1.0);
    }

    float inside = clamp((1.0 - rho) / px + 0.5, 0.0, 1.0) * appear;
    vec3 rgb = orb * inside;
    float alpha = max(inside * mix(0.92, 1.0, isLight), max(max(rgb.r, rgb.g), rgb.b));
    fragColor = vec4(rgb, alpha) * opacity;
}
`;

export const KEBEN_ORB_PALETTE_DARK: readonly string[] = [
    '#8b6cff',
    '#e29a6c',
    '#ffca85',
    '#fff3de',
    '#8ceeff',
    '#2563eb',
    '#142c80',
];

export const KEBEN_ORB_PALETTE_LIGHT: readonly string[] = [
    '#6d4aff',
    '#d97736',
    '#e8a24a',
    '#fff6e8',
    '#22b8cf',
    '#1d4ed8',
    '#172554',
];

type RgbTuple = [number, number, number];

function hexToRgb(hex: string): RgbTuple {
    let clean = hex.replace('#', '').trim();
    if (clean.length === 3) {
        clean = clean.replace(/(.)/g, '$1$1');
    }
    const parsed = Number.parseInt(clean.slice(0, 6), 16);
    if (!Number.isFinite(parsed)) {
        return [1, 1, 1];
    }
    return [((parsed >> 16) & 255) / 255, ((parsed >> 8) & 255) / 255, (parsed & 255) / 255];
}

function clamp(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value));
}

function smoothstepCpu(edge0: number, edge1: number, value: number): number {
    const t = clamp((value - edge0) / (edge1 - edge0), 0, 1);
    return t * t * (3 - 2 * t);
}

function mixRgb(first: RgbTuple, second: RgbTuple, factor: number): RgbTuple {
    return [
        first[0] + (second[0] - first[0]) * factor,
        first[1] + (second[1] - first[1]) * factor,
        first[2] + (second[2] - first[2]) * factor,
    ];
}

function grad4Cpu(
    c0: RgbTuple,
    c1: RgbTuple,
    c2: RgbTuple,
    c3: RgbTuple,
    p1: number,
    p2: number,
    fraction: number,
): RgbTuple {
    let color = mixRgb(c0, c1, smoothstepCpu(0, p1, fraction));
    color = mixRgb(color, c2, smoothstepCpu(p1, p2, fraction));
    return mixRgb(color, c3, smoothstepCpu(p2, 1, fraction));
}

function precomputePalette(colors: readonly string[], targetBuffer: Float32Array): void {
    const rgb = (colors.length > 0 ? colors : KEBEN_ORB_PALETTE_DARK)
        .slice(0, ROLE_COUNT)
        .map(hexToRgb);
    const roles: RgbTuple[] = new Array(ROLE_COUNT);
    for (let index = 0; index < ROLE_COUNT; index += 1) {
        const position = rgb.length > 1 ? (index / (ROLE_COUNT - 1)) * (rgb.length - 1) : 0;
        const lower = Math.floor(position);
        const upper = Math.min(lower + 1, rgb.length - 1);
        roles[index] = mixRgb(rgb[lower], rgb[upper], position - lower);
        targetBuffer.set(roles[index], index * 3);
    }

    const orangeEdge: RgbTuple = [roles[1][0], roles[1][1] * 0.85, roles[1][2] * 0.77];
    const coolCore = mixRgb(roles[3], [1, 1, 0.7], 0.6);
    const samples = [0.1, 0.35, 0.6, 0.9];
    const warmMean: RgbTuple = [0, 0, 0];
    const coolMean: RgbTuple = [0, 0, 0];
    for (const sample of samples) {
        const warm = grad4Cpu(roles[3], roles[2], roles[1], orangeEdge, 0.2351, 0.5643, sample);
        const cool = grad4Cpu(coolCore, roles[4], roles[5], roles[6], 0.15, 0.7931, sample);
        for (let channel = 0; channel < 3; channel += 1) {
            warmMean[channel] += warm[channel] * 0.25;
            coolMean[channel] += cool[channel] * 0.25;
        }
    }
    const mintMix = mixRgb(roles[4], roles[3], 0.35);
    const mint: RgbTuple = [
        clamp(mintMix[0] * 0.92, 0, 1),
        clamp(mintMix[1] * 1.05, 0, 1),
        clamp(mintMix[2] * 0.95, 0, 1),
    ];

    targetBuffer.set(orangeEdge, 7 * 3);
    targetBuffer.set(coolCore, 8 * 3);
    targetBuffer.set(warmMean, 9 * 3);
    targetBuffer.set(coolMean, 10 * 3);
    targetBuffer.set(mint, 11 * 3);
}

function compileShader(gl: WebGL2RenderingContext, type: number, source: string): WebGLShader | null {
    const shader = gl.createShader(type);
    if (!shader) return null;
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
        gl.deleteShader(shader);
        return null;
    }
    return shader;
}

function createProgram(gl: WebGL2RenderingContext): WebGLProgram | null {
    const vert = compileShader(gl, gl.VERTEX_SHADER, VERTEX_SOURCE);
    const frag = compileShader(gl, gl.FRAGMENT_SHADER, FRAGMENT_SOURCE);
    if (!vert || !frag) {
        if (vert) gl.deleteShader(vert);
        if (frag) gl.deleteShader(frag);
        return null;
    }
    const program = gl.createProgram();
    if (!program) {
        gl.deleteShader(vert);
        gl.deleteShader(frag);
        return null;
    }
    gl.attachShader(program, vert);
    gl.attachShader(program, frag);
    gl.bindAttribLocation(program, 0, 'position');
    gl.linkProgram(program);
    gl.deleteShader(vert);
    gl.deleteShader(frag);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
        gl.deleteProgram(program);
        return null;
    }
    return program;
}

function detectLightTheme(): boolean {
    if (typeof document === 'undefined') return false;
    const explicit = document.documentElement.dataset.theme;
    if (explicit === 'light') return true;
    if (explicit === 'dark') return false;
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        return !window.matchMedia('(prefers-color-scheme: dark)').matches;
    }
    return true;
}

export interface StrandsOrbProps {
    size?: number;
    energy?: number;
    speed?: number;
    flowSpeed?: number;
    waviness?: number;
    spread?: number;
    pulseNonce?: number;
    className?: string;
    style?: CSSProperties;
}

export const StrandsOrb = memo(function StrandsOrb({
    size = 196,
    energy = 0.56,
    speed = 0.95,
    flowSpeed = 1.2,
    waviness = 1.0,
    spread = 0.96,
    pulseNonce = 0,
    className = '',
    style,
}: StrandsOrbProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const configRef = useRef({
        energy,
        speed,
        flowSpeed,
        waviness,
        spread,
        lightMode: detectLightTheme(),
    });
    const pulseFnRef = useRef<((strength?: number) => void) | null>(null);
    const wakeFnRef = useRef<(() => void) | null>(null);
    const lastPulseNonceRef = useRef(pulseNonce);

    configRef.current.energy = energy;
    configRef.current.speed = speed;
    configRef.current.flowSpeed = flowSpeed;
    configRef.current.waviness = waviness;
    configRef.current.spread = spread;

    useEffect(() => {
        wakeFnRef.current?.();
    }, [energy, speed, flowSpeed, waviness, spread]);

    useEffect(() => {
        if (pulseNonce !== lastPulseNonceRef.current) {
            lastPulseNonceRef.current = pulseNonce;
            pulseFnRef.current?.(0.62);
        }
    }, [pulseNonce]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const syncTheme = () => {
            configRef.current.lightMode = detectLightTheme();
            wakeFnRef.current?.();
        };
        syncTheme();

        const themeObserver =
            typeof MutationObserver !== 'undefined'
                ? new MutationObserver(syncTheme)
                : null;
        themeObserver?.observe(document.documentElement, {
            attributes: true,
            attributeFilter: ['data-theme'],
        });

        const colorSchemeQuery =
            typeof window.matchMedia === 'function'
                ? window.matchMedia('(prefers-color-scheme: dark)')
                : null;
        colorSchemeQuery?.addEventListener?.('change', syncTheme);

        const canvas = document.createElement('canvas');
        canvas.className = 'strands-orb-canvas';
        canvas.setAttribute('aria-hidden', 'true');
        let gl: WebGL2RenderingContext | null = null;
        if (typeof WebGL2RenderingContext !== 'undefined') {
            try {
                gl = canvas.getContext('webgl2', {
                    alpha: true,
                    premultipliedAlpha: true,
                    antialias: false,
                    depth: false,
                    stencil: false,
                    powerPreference: 'low-power',
                });
            } catch {
                gl = null;
            }
        }

        if (!gl) {
            container.classList.add('strands-orb--fallback');
            return () => {
                themeObserver?.disconnect();
                colorSchemeQuery?.removeEventListener?.('change', syncTheme);
                container.classList.remove('strands-orb--fallback');
            };
        }

        container.appendChild(canvas);

        let program: WebGLProgram | null = null;
        let buffer: WebGLBuffer | null = null;
        let locations: Record<string, WebGLUniformLocation | null> = {};
        const uniformNames = [
            'uResolution',
            'uParams0',
            'uParams1',
            'uParams2',
            'uParams3',
            'uParams4',
            'uParams5',
            'uPalette',
        ] as const;

        const setup = (): boolean => {
            if (!gl) return false;
            const nextProgram = createProgram(gl);
            if (!nextProgram) return false;
            program = nextProgram;
            buffer = gl.createBuffer();
            gl.bindBuffer(gl.ARRAY_BUFFER, buffer);
            gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
            gl.enableVertexAttribArray(0);
            gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
            gl.useProgram(nextProgram);
            locations = Object.fromEntries(
                uniformNames.map((name) => [name, gl!.getUniformLocation(nextProgram, name)]),
            );
            gl.disable(gl.BLEND);
            gl.clearColor(0, 0, 0, 0);
            return true;
        };

        if (!setup()) {
            canvas.remove();
            container.classList.add('strands-orb--fallback');
            return () => {
                themeObserver?.disconnect();
                colorSchemeQuery?.removeEventListener?.('change', syncTheme);
                container.classList.remove('strands-orb--fallback');
            };
        }

        const reducedMotionQuery =
            typeof window.matchMedia === 'function'
                ? window.matchMedia('(prefers-reduced-motion: reduce)')
                : null;
        const paletteFlat = new Float32Array(12 * 3);

        const state = {
            clock: 0,
            flowPhase: 0,
            flowSpeed: configRef.current.flowSpeed,
            pace: 0,
            activity: configRef.current.energy,
            speed: configRef.current.speed,
            waviness: configRef.current.waviness,
            spread: configRef.current.spread,
            burst: 0,
            leanX: 0,
            leanY: 0,
            pulse: 0,
            pulseVelocity: 0,
            introStart: -1,
            intro: 0,
            lost: false,
            rafId: 0,
            lastFrameMs: 0,
            width: 0,
            height: 0,
            paletteKey: '',
            paletteDirty: true,
        };

        const resize = () => {
            const dpr = Math.min(window.devicePixelRatio || 1, 1.75);
            const width = Math.max(1, Math.round((container.clientWidth || size) * dpr));
            const height = Math.max(1, Math.round((container.clientHeight || size) * dpr));
            if (width !== state.width || height !== state.height) {
                state.width = width;
                state.height = height;
                canvas.width = width;
                canvas.height = height;
            }
        };

        const syncPalette = () => {
            if (!gl) return;
            const list = configRef.current.lightMode ? KEBEN_ORB_PALETTE_LIGHT : KEBEN_ORB_PALETTE_DARK;
            const key = configRef.current.lightMode ? 'light' : 'dark';
            if (key !== state.paletteKey) {
                state.paletteKey = key;
                precomputePalette(list, paletteFlat);
                state.paletteDirty = true;
            }
            if (state.paletteDirty) {
                gl.uniform3fv(locations.uPalette, paletteFlat);
                state.paletteDirty = false;
            }
        };

        const draw = () => {
            if (!gl || state.lost || !program) return;
            syncPalette();
            gl.viewport(0, 0, state.width, state.height);
            gl.uniform2f(locations.uResolution, state.width, state.height);

            const isLight = configRef.current.lightMode;
            const level = clamp(state.activity, 0, 1);
            const appear = smoothstepCpu(0, 0.35, state.intro);
            const radiusEff = 0.42 * 1.04 * (0.94 + 0.06 * state.intro) * (1 + 0.03 * state.pulse);
            const minDim = Math.min(state.width, state.height) || 1;
            const px = 1 / (minDim * radiusEff);

            const clock = state.clock;
            const sway = 0.78 + 0.42 * state.pace;
            const motionX = (0.24 * Math.sin(0.56 * clock) + 0.1 * Math.sin(1.18 * clock + 1.1)) * sway;
            const motionY = 1 + (0.07 * Math.sin(0.74 * clock) + 0.035 * Math.sin(1.4 * clock + 0.4)) * sway;
            const motionZ = 0.16 * Math.sin(0.58 * clock + 1.6) * sway;

            const amp =
                level < 0.65
                    ? 0.25 + 0.75 * smoothstepCpu(0, 0.65, level)
                    : 1 + 0.12 * ((level - 0.65) / 0.35);
            const grow = clamp((amp - 0.25) / 0.75, 0, 1.25);
            const rimGain = 1.1 * (1 + 0.4 * level);
            const bx = 0.0437 + motionZ + state.leanX * 0.08;

            const axisC0 = -0.2318 + state.leanY * 0.06;
            const axisC1 = -0.2394 + state.leanX * 0.1;
            const axisC2 = 0.2815;
            const axisC3 = 0.3368;

            const mintNx = 0.08 + 0.32 * Math.sin(state.flowPhase * 0.55);
            const mintAxisNy = ((axisC3 * mintNx + axisC2) * mintNx + axisC1) * mintNx + axisC0 + 0.0333;
            const mintScaleYInv = 1 / (0.0544 * (0.7 + 0.3 * Math.min(amp, 1)));
            const mintGain = 1.4 * 1.08 * smoothstepCpu(0, 0.6, amp);
            const lightGain = 2.4 * 1.04 * smoothstepCpu(0, 0.3, state.intro);

            const refractK = 1.08;
            const invRefractDenom = 1 / (1 - 0.278 * refractK);

            gl.uniform4f(locations.uParams0, radiusEff, px, appear, 1);
            gl.uniform4f(locations.uParams1, grow, rimGain, state.flowPhase * 0.92 - motionX, bx);
            gl.uniform4f(locations.uParams2, axisC0, axisC1, axisC2, axisC3);
            gl.uniform4f(locations.uParams3, 0.5324 * grow * motionY, state.spread * grow, mintNx, mintAxisNy);
            gl.uniform4f(locations.uParams4, mintScaleYInv, mintGain, lightGain, isLight ? 1 : 0);
            gl.uniform4f(locations.uParams5, state.intro * 1.6, refractK, invRefractDenom, state.waviness);

            gl.clear(gl.COLOR_BUFFER_BIT);
            gl.drawArrays(gl.TRIANGLES, 0, 3);
        };

        const isReduced = (): boolean => Boolean(reducedMotionQuery?.matches);

        const frame = (now: number) => {
            state.rafId = 0;
            const dt = state.lastFrameMs ? clamp((now - state.lastFrameMs) / 1000, 0, 0.05) : 0.016;
            state.lastFrameMs = now;
            const reduced = isReduced();

            if (state.introStart < 0) state.introStart = now;
            if (!reduced) {
                const progress = clamp((now - state.introStart) / 1100, 0, 1);
                state.intro = 1 - Math.pow(1 - progress, 3);
            } else {
                state.intro = 1;
            }

            const smoothFactor = 1 - Math.exp(-dt / 0.45);
            state.speed += (configRef.current.speed - state.speed) * smoothFactor;
            state.flowSpeed += (configRef.current.flowSpeed - state.flowSpeed) * smoothFactor;
            state.waviness += (configRef.current.waviness - state.waviness) * smoothFactor;
            state.spread += (configRef.current.spread - state.spread) * smoothFactor;

            state.pulseVelocity += (-170 * state.pulse - 14 * state.pulseVelocity) * dt;
            state.pulse += state.pulseVelocity * dt;
            state.burst *= Math.exp(-dt / 0.45);

            const targetActivity = Math.min(1.15, clamp(configRef.current.energy, 0, 1) + state.burst);
            state.activity +=
                (targetActivity - state.activity) *
                (1 - Math.exp(-dt / (targetActivity > state.activity ? 0.18 : 0.4)));
            state.pace += (Math.min(1, state.activity) - state.pace) * (1 - Math.exp(-dt / 0.7));

            if (!reduced) {
                state.clock += dt * state.speed * (0.65 + 1.45 * state.pace);
                state.flowPhase += dt * state.flowSpeed;
                state.leanX = Math.sin(state.flowPhase * 0.36) * 0.36;
                state.leanY = Math.cos(state.flowPhase * 0.48) * 0.28;
            } else {
                state.clock = 0.8;
                state.flowPhase = 0.6;
                state.leanX = 0;
                state.leanY = 0;
            }

            draw();

            const settled =
                reduced &&
                Math.abs(state.activity - targetActivity) < 1e-3 &&
                Math.abs(state.pulse) < 1e-3 &&
                state.burst < 1e-3;
            if (!document.hidden && !state.lost && !settled) {
                state.rafId = window.requestAnimationFrame(frame);
            }
        };

        const wake = () => {
            if (!state.rafId && !state.lost) {
                state.lastFrameMs = 0;
                state.rafId = window.requestAnimationFrame(frame);
            }
        };

        const triggerPulse = (strength = 0.6) => {
            if (isReduced()) return;
            state.pulseVelocity += 3.6 * strength;
            state.burst = Math.min(1.12, state.burst + 0.45 * strength);
            wake();
        };

        wakeFnRef.current = wake;
        pulseFnRef.current = triggerPulse;

        const onContextLost = (event: Event) => {
            event.preventDefault();
            state.lost = true;
            if (state.rafId) window.cancelAnimationFrame(state.rafId);
            state.rafId = 0;
        };

        const onContextRestored = () => {
            state.lost = false;
            state.paletteDirty = true;
            if (setup()) wake();
        };

        const onVisibilityChange = () => {
            if (!document.hidden) wake();
        };

        canvas.addEventListener('webglcontextlost', onContextLost);
        canvas.addEventListener('webglcontextrestored', onContextRestored);
        document.addEventListener('visibilitychange', onVisibilityChange);

        const resizeObserver =
            typeof ResizeObserver !== 'undefined'
                ? new ResizeObserver(() => {
                      resize();
                      draw();
                  })
                : null;
        resizeObserver?.observe(container);
        resize();
        wake();

        return () => {
            wakeFnRef.current = null;
            pulseFnRef.current = null;
            if (state.rafId) window.cancelAnimationFrame(state.rafId);
            themeObserver?.disconnect();
            colorSchemeQuery?.removeEventListener?.('change', syncTheme);
            canvas.removeEventListener('webglcontextlost', onContextLost);
            canvas.removeEventListener('webglcontextrestored', onContextRestored);
            document.removeEventListener('visibilitychange', onVisibilityChange);
            resizeObserver?.disconnect();
            if (program) gl.deleteProgram(program);
            if (buffer) gl.deleteBuffer(buffer);
            gl.getExtension('WEBGL_lose_context')?.loseContext();
            canvas.remove();
        };
    }, [size]);

    return (
        <div
            ref={containerRef}
            className={`strands-orb ${className}`.trim()}
            style={{ width: size, height: size, ...style }}
            aria-hidden="true"
        />
    );
});
