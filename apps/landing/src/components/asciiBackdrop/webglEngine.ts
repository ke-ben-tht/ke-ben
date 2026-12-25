import { readPrefersReducedMotion, subscribeReducedMotion } from '../../hooks/usePrefersReducedMotion';
import { parseHexColor, rasterizeGlyphAtlasBitmap, rgbToOklab } from './colorAndAtlas';
import {
    advancePointerSamples,
    createPointerSamplePool,
    getPointerHeadAge,
    getPointerHeadX,
    getPointerHeadY,
    pushPointerSampleFront,
} from './pointerPool';
import {
    ATLAS_CELL_HEIGHT,
    ATLAS_CELL_WIDTH,
    ATLAS_LAYER_SIZE,
    CELL_SHADER,
    COMPOSITE_SHADER,
    FIELD_SHADER,
    VERTEX_SHADER,
} from './shaders';

export interface AsciiBackdropOptions {
    colors?: readonly string[];
    characters?: string;
    cellSize?: number;
    density?: number;
    glyphOpacity?: number;
    gradientOpacity?: number;
    glow?: number;
    glyphBlur?: number;
    speed?: number;
    mouseInteraction?: boolean;
    scrambleRadius?: number;
    clickWave?: boolean;
    lightMode?: boolean;
    dpr?: number;
    maxFps?: number;
    idleTimeoutMs?: number;
    paused?: boolean;
}

export interface ResolvedBackdropSettings {
    colors: string[];
    characters: string;
    cellSize: number;
    density: number;
    glyphOpacity: number;
    glow: number;
    glyphBlur: number;
    speed: number;
    gradientOpacity: number;
    mouseInteraction: boolean;
    scrambleRadius: number;
    clickWave: boolean;
    lightMode: boolean;
    dpr: number | undefined;
    maxFps: number | undefined;
    idleTimeoutMs: number;
    paused: boolean;
}

export interface AsciiBackdropEngineHandle {
    syncSettings: (nextSettings: ResolvedBackdropSettings) => void;
    dispose: () => void;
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
}

interface ParallelShaderCompileExtension {
    readonly COMPLETION_STATUS_KHR: number;
}

const MAX_COLORS = 8;
const MAX_CLICKS = 4;
const MAX_TRAIL = 12;
const CLICK_LIFETIME_SECONDS = 1.0;
const TRAIL_LIFETIME_SECONDS = 0.5;
const TRAIL_STEP = 0.022;
const TRAIL_STEP_SQUARED = TRAIL_STEP * TRAIL_STEP;
const TRAIL_MIN_INTERVAL_MS = 36;
export const OFFSCREEN_SUSPEND_MS = 6000;
const DEFAULT_MAX_DPR = 1;
const MAX_MOBILE_CANVAS_PIXELS = 480_000;
const MAX_DESKTOP_CANVAS_PIXELS = 1_100_000;
const DESKTOP_VIEWPORT_MIN_WIDTH = 1024;
const MIN_PHYSICAL_CELL_HEIGHT = 12;
const MAX_FIELD_DIMENSION = 128;
const IDLE_TARGET_FPS = 24;
const ACTIVE_TARGET_FPS = 60;
const DEFAULT_COLORS: readonly string[] = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'];
const DEFAULT_CHARACTERS = '01';

function clampValue(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value));
}

function isInitiallyVisible(element: HTMLElement): boolean {
    if (typeof window === 'undefined') {
        return false;
    }
    const viewportHeight = window.innerHeight || 1;
    const rect = element.getBoundingClientRect();
    if (rect.width === 0 && rect.height === 0) {
        return window.scrollY <= 12;
    }
    return rect.bottom > 0 && rect.top < viewportHeight;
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
        const info = gl.getActiveUniform(entry.program, index);
        if (!info) {
            continue;
        }
        const uniformName = info.name.replace(/\[0\]$/, '');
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

function buildGlyphAtlas(gl: WebGL2RenderingContext, characters: string): GlyphAtlas | null {
    const bitmap = rasterizeGlyphAtlasBitmap(characters);
    if (!bitmap) {
        return null;
    }
    const texture = gl.createTexture();
    if (!texture) {
        return null;
    }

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
    };
}

export function resolveBackdropSettings(options: AsciiBackdropOptions): ResolvedBackdropSettings {
    const rawColors = options.colors;
    const palette = (Array.isArray(rawColors) && rawColors.length ? rawColors : DEFAULT_COLORS).slice(0, MAX_COLORS);
    return {
        colors: palette.length > 1 ? [...palette] : [palette[0], palette[0]],
        characters: options.characters || DEFAULT_CHARACTERS,
        cellSize: clampValue(options.cellSize ?? 19, 6, 64),
        density: clampValue(options.density ?? 0.72, 0, 1),
        glyphOpacity: clampValue(options.glyphOpacity ?? 0.6, 0, 1),
        glow: clampValue(options.glow ?? 0.38, 0, 2),
        glyphBlur: clampValue(options.glyphBlur ?? 0.5, 0, 1),
        speed: Math.max(0, options.speed ?? 0.5),
        gradientOpacity: clampValue(options.gradientOpacity ?? 0.82, 0, 1),
        mouseInteraction: options.mouseInteraction ?? true,
        scrambleRadius: clampValue(options.scrambleRadius ?? 0.14, 0.02, 0.4),
        clickWave: options.clickWave ?? true,
        lightMode: options.lightMode ?? false,
        dpr: options.dpr,
        maxFps: options.maxFps,
        idleTimeoutMs: Math.max(0, options.idleTimeoutMs ?? 2600),
        paused: options.paused ?? false,
    };
}

export function serializeSettingsSignature(settings: ResolvedBackdropSettings): string {
    return [
        settings.colors.join(','),
        settings.characters,
        settings.cellSize,
        settings.density,
        settings.glyphOpacity,
        settings.glow,
        settings.glyphBlur,
        settings.speed,
        settings.gradientOpacity,
        settings.mouseInteraction ? 1 : 0,
        settings.scrambleRadius,
        settings.clickWave ? 1 : 0,
        settings.lightMode ? 1 : 0,
        settings.dpr ?? '',
        settings.maxFps ?? '',
        settings.idleTimeoutMs,
        settings.paused ? 1 : 0,
    ].join('|');
}

export function createAsciiBackdropEngine(
    container: HTMLDivElement,
    canvas: HTMLCanvasElement,
    initialSettings: ResolvedBackdropSettings,
    isCurrentMount: () => boolean,
): AsciiBackdropEngineHandle {
    let currentSettings = initialSettings;
    container.dataset.fallback = 'true';
    canvas.classList.remove('ascii-backdrop-canvas--visible');

    let gl: WebGL2RenderingContext | null = null;
    let loseContextExt: WEBGL_lose_context | null = null;
    let parallel: ParallelShaderCompileExtension | null = null;
    let fieldProgram: ShaderProgramEntry | null = null;
    let cellProgram: ShaderProgramEntry | null = null;
    let compositeProgram: ShaderProgramEntry | null = null;
    let programs: ShaderProgramEntry[] = [];
    let vao: WebGLVertexArrayObject | null = null;
    let fieldTarget: RenderTarget | null = null;
    let cellTarget: RenderTarget | null = null;
    let drawBuffers: number[] = [];
    let webglUnavailable = false;
    let atlasUnavailable = false;
    let contextLost = false;
    let contextListenersBound = false;

    let reducedMotion = readPrefersReducedMotion();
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
    let elapsedTime = 0;
    let glyphTime = 0;
    let windowFocused = typeof document.hasFocus === 'function' ? document.hasFocus() : true;
    let animationFrameId = 0;
    let idleTimerId: number | null = null;
    let resizeFrameId = 0;
    let suspendTimerId: number | null = null;
    let suspendedResources = false;
    let hasSizedOnce = false;
    let hasDrawnFirstFrame = false;
    let rectDirty = true;
    let lastFrameTime = 0;
    let lastDrawAt = 0;
    let lastActivityAt = performance.now();
    let lastPointerSampleAt = 0;
    let lastDpr = currentSettings.dpr;
    let wasPausedProp = currentSettings.paused;
    let visible = isInitiallyVisible(container);
    let disposed = false;
    let shadersReady = false;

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
        if (gl && !gl.isContextLost()) {
            destroyRenderTarget(gl, fieldTarget);
            destroyRenderTarget(gl, cellTarget);
            if (atlas) {
                gl.deleteTexture(atlas.texture);
            }
            if (vao) {
                gl.deleteVertexArray(vao);
            }
            programs.forEach((entry) => gl!.deleteProgram(entry.program));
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

    const initWebGLResources = (context: WebGL2RenderingContext): boolean => {
        const nextParallel = context.getExtension(
            'KHR_parallel_shader_compile',
        ) as ParallelShaderCompileExtension | null;
        const sharedVertexShader = compileShader(context, context.VERTEX_SHADER, VERTEX_SHADER);
        if (!sharedVertexShader) {
            return false;
        }
        const nextFieldProgram = linkProgramWithVertexShader(context, sharedVertexShader, FIELD_SHADER);
        const nextCellProgram = linkProgramWithVertexShader(context, sharedVertexShader, CELL_SHADER);
        const nextCompositeProgram = linkProgramWithVertexShader(context, sharedVertexShader, COMPOSITE_SHADER);
        context.deleteShader(sharedVertexShader);
        const nextPrograms = [nextFieldProgram, nextCellProgram, nextCompositeProgram].filter(
            (entry): entry is ShaderProgramEntry => entry !== null,
        );
        if (nextPrograms.length !== 3 || !nextFieldProgram || !nextCellProgram || !nextCompositeProgram) {
            nextPrograms.forEach((entry) => context.deleteProgram(entry.program));
            return false;
        }
        if (!nextParallel && !nextPrograms.every((entry) => resolveUniforms(context, entry))) {
            nextPrograms.forEach((entry) => context.deleteProgram(entry.program));
            return false;
        }
        const nextVao = context.createVertexArray();
        const nextFieldTarget = createRenderTarget(context, 2, context.LINEAR);
        const nextCellTarget = createRenderTarget(context, 2, context.NEAREST);
        if (!nextVao || !nextFieldTarget || !nextCellTarget) {
            if (nextVao) context.deleteVertexArray(nextVao);
            destroyRenderTarget(context, nextFieldTarget);
            destroyRenderTarget(context, nextCellTarget);
            nextPrograms.forEach((entry) => context.deleteProgram(entry.program));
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
        atlasUnavailable = false;
        staticDirty = true;
        lastUploadedTrailCount = -1;
        lastUploadedClickCount = -1;
        hasSizedOnce = false;
        hasDrawnFirstFrame = false;
        shadersReady = !nextParallel;
        return true;
    };

    const handleContextLost = (event: Event): void => {
        event.preventDefault();
        contextLost = true;
        cancelScheduledFrame();
        if (resizeFrameId) {
            cancelAnimationFrame(resizeFrameId);
            resizeFrameId = 0;
        }
        releaseGpuObjects();
        container.dataset.fallback = 'true';
    };

    const handleContextRestored = (): void => {
        contextLost = false;
        if (
            disposed ||
            !gl ||
            suspendedResources ||
            reducedMotion ||
            document.hidden ||
            currentSettings.paused ||
            !visible
        ) {
            container.dataset.fallback = 'true';
            return;
        }
        container.dataset.fallback = 'true';
        if (!initWebGLResources(gl)) {
            return;
        }
        lastFrameTime = 0;
        lastDrawAt = 0;
        lastActivityAt = performance.now();
        applyResize();
    };

    const ensureWebGLInitialized = (): boolean => {
        if (
            disposed ||
            webglUnavailable ||
            reducedMotion ||
            document.hidden ||
            currentSettings.paused ||
            !visible
        ) {
            return false;
        }
        if (gl && fieldProgram && !contextLost && !gl.isContextLost()) {
            return true;
        }
        if (!gl) {
            if (typeof WebGL2RenderingContext === 'undefined') {
                webglUnavailable = true;
                container.dataset.fallback = 'true';
                return false;
            }
            const acquiredContext = canvas.getContext('webgl2', {
                alpha: true,
                premultipliedAlpha: true,
                antialias: false,
                depth: false,
                stencil: false,
                powerPreference: 'low-power',
            });
            if (!acquiredContext) {
                webglUnavailable = true;
                container.dataset.fallback = 'true';
                return false;
            }
            gl = acquiredContext;
            loseContextExt = acquiredContext.getExtension('WEBGL_lose_context');
            drawBuffers = [acquiredContext.COLOR_ATTACHMENT0, acquiredContext.COLOR_ATTACHMENT1];
            if (!contextListenersBound) {
                canvas.addEventListener('webglcontextlost', handleContextLost);
                canvas.addEventListener('webglcontextrestored', handleContextRestored);
                contextListenersBound = true;
            }
        }
        if (contextLost || gl.isContextLost()) {
            return false;
        }
        if (!fieldProgram && !initWebGLResources(gl)) {
            webglUnavailable = true;
            container.dataset.fallback = 'true';
            return false;
        }
        suspendedResources = false;
        return true;
    };

    const areProgramsLinked = (): boolean => {
        if (!gl) {
            return false;
        }
        return (
            !parallel ||
            programs.every((entry) => Boolean(gl!.getProgramParameter(entry.program, parallel!.COMPLETION_STATUS_KHR)))
        );
    };

    const syncAtlas = (): boolean => {
        if (!gl) {
            return false;
        }
        const key = currentSettings.characters;
        if (key === atlasKey && atlas) {
            return true;
        }
        if (atlas) {
            gl.deleteTexture(atlas.texture);
            atlas = null;
            atlasKey = '';
        }
        const nextAtlas = buildGlyphAtlas(gl, currentSettings.characters);
        if (!nextAtlas) {
            atlasUnavailable = true;
            container.dataset.fallback = 'true';
            return false;
        }
        atlasUnavailable = false;
        atlas = nextAtlas;
        atlasKey = key;
        staticDirty = true;
        return true;
    };

    const syncPalette = (): void => {
        const key = currentSettings.colors.join(',');
        if (key === paletteKey) {
            return;
        }
        paletteKey = key;
        currentSettings.colors.forEach((hex, index) => rampBuffer.set(rgbToOklab(parseHexColor(hex)), index * 3));
        staticDirty = true;
    };

    const bindFixedTextureUnits = (): void => {
        if (!gl || !fieldTarget || !cellTarget || !atlas) {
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

    const drawFrame = (): void => {
        if (
            !gl ||
            !shadersReady ||
            disposed ||
            suspendedResources ||
            reducedMotion ||
            contextLost ||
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
        if (staticDirty || !atlas) {
            if (!syncAtlas()) {
                return;
            }
            syncPalette();
        }
        if (!atlas) {
            return;
        }

        const cellHeight = currentSettings.cellSize * viewport.ratio;
        const cellWidth = cellHeight * (ATLAS_CELL_WIDTH / ATLAS_CELL_HEIGHT);
        const gridColumns = Math.max(1, Math.ceil(canvas.width / cellWidth));
        const gridRows = Math.max(1, Math.ceil(canvas.height / cellHeight));
        const offsetX = (canvas.width - gridColumns * cellWidth) / 2;
        const offsetY = (canvas.height - gridRows * cellHeight) / 2;
        if (sizeRenderTarget(gl, cellTarget, gridColumns, gridRows, drawBuffers)) {
            staticDirty = true;
        }
        if (staticDirty) {
            bindFixedTextureUnits();
            gl.bindVertexArray(vao);
            gl.disable(gl.BLEND);
            lastUploadedTrailCount = -1;
            lastUploadedClickCount = -1;
        }

        gl.bindFramebuffer(gl.FRAMEBUFFER, fieldTarget.framebuffer);
        gl.viewport(0, 0, fieldTarget.width, fieldTarget.height);
        gl.useProgram(fieldProgram.program);
        const fieldUniforms = fieldProgram.uniforms;
        if (staticDirty) {
            gl.uniform1f(fieldUniforms.uAspect, viewport.width / viewport.height);
            gl.uniform3fv(fieldUniforms.uRamp, rampBuffer);
            gl.uniform1i(fieldUniforms.uCount, currentSettings.colors.length);
            gl.uniform1f(
                fieldUniforms.uInvRadiusSq,
                1 / (currentSettings.scrambleRadius * currentSettings.scrambleRadius),
            );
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
        gl.drawArrays(gl.TRIANGLES, 0, 3);

        gl.bindFramebuffer(gl.FRAMEBUFFER, cellTarget.framebuffer);
        gl.viewport(0, 0, gridColumns, gridRows);
        gl.useProgram(cellProgram.program);
        const cellUniforms = cellProgram.uniforms;
        if (staticDirty) {
            gl.uniform1i(cellUniforms.uField, 0);
            gl.uniform1i(cellUniforms.uEffectMask, 1);
            gl.uniform2f(cellUniforms.uInverseResolution, 1 / canvas.width, 1 / canvas.height);
            gl.uniform2f(cellUniforms.uCell, cellWidth, cellHeight);
            gl.uniform2f(cellUniforms.uOffset, offsetX, offsetY);
            gl.uniform1f(cellUniforms.uCount, atlas.count);
            gl.uniform1f(cellUniforms.uDensity, currentSettings.density);
            gl.uniform1f(cellUniforms.uOpacity, currentSettings.glyphOpacity);
            gl.uniform1f(cellUniforms.uGlyphBlur, currentSettings.glyphBlur);
            gl.uniform1f(cellUniforms.uLight, currentSettings.lightMode ? 1 : 0);
        }
        if (staticDirty || trail.count > 0 || clicks.count > 0) {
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
            gl.uniform2f(compositeUniforms.uInverseCellSize, 1 / cellWidth, 1 / cellHeight);
            gl.uniform2f(compositeUniforms.uOffset, offsetX, offsetY);
            gl.uniform2i(compositeUniforms.uGridMax, gridColumns - 1, gridRows - 1);
            gl.uniform1f(compositeUniforms.uBaseLod, Math.log2(ATLAS_CELL_HEIGHT / cellHeight));
            gl.uniform1f(compositeUniforms.uGlow, currentSettings.glow * 0.36);
            gl.uniform1f(compositeUniforms.uGradient, currentSettings.gradientOpacity);
            gl.uniform1f(compositeUniforms.uLight, currentSettings.lightMode ? 1 : 0);
            staticDirty = false;
        }
        gl.drawArrays(gl.TRIANGLES, 0, 3);

        if (!hasDrawnFirstFrame) {
            hasDrawnFirstFrame = true;
            canvas.classList.add('ascii-backdrop-canvas--visible');
            delete container.dataset.fallback;
        }

        if (typeof gl.invalidateFramebuffer === 'function') {
            gl.bindFramebuffer(gl.FRAMEBUFFER, fieldTarget.framebuffer);
            gl.invalidateFramebuffer(gl.FRAMEBUFFER, drawBuffers);
            gl.bindFramebuffer(gl.FRAMEBUFFER, cellTarget.framebuffer);
            gl.invalidateFramebuffer(gl.FRAMEBUFFER, drawBuffers);
            gl.bindFramebuffer(gl.FRAMEBUFFER, null);
        }
    };

    const isPaused = (): boolean =>
        disposed ||
        suspendedResources ||
        reducedMotion ||
        contextLost ||
        currentSettings.paused ||
        !visible ||
        document.hidden ||
        (!windowFocused && shadersReady && hasDrawnFirstFrame);

    const shouldAnimate = (now: number): boolean => {
        if (atlasUnavailable) {
            return false;
        }
        if (!shadersReady || !hasDrawnFirstFrame) {
            return true;
        }
        if (clicks.count > 0 || trail.count > 0) {
            return true;
        }
        if (reducedMotion || currentSettings.speed <= 0.0001) {
            return false;
        }
        return currentSettings.idleTimeoutMs === 0 || now - lastActivityAt < currentSettings.idleTimeoutMs;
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
        if (isPaused() || !gl || gl.isContextLost()) {
            return;
        }
        if (!shadersReady) {
            if (!areProgramsLinked()) {
                scheduleNextFrame();
                return;
            }
            if (!programs.every((entry) => resolveUniforms(gl!, entry))) {
                webglUnavailable = true;
                container.dataset.fallback = 'true';
                releaseGpuObjects();
                return;
            }
            shadersReady = true;
            staticDirty = true;
        }
        const hasInteraction = clicks.count > 0 || trail.count > 0;
        const targetFps = currentSettings.maxFps
            ? clampValue(currentSettings.maxFps, 1, 120)
            : hasInteraction
                ? ACTIVE_TARGET_FPS
                : IDLE_TARGET_FPS;
        const frameIntervalMs = 1000 / targetFps;
        if (lastDrawAt > 0 && targetFps < 120) {
            const remainingMs = frameIntervalMs - (now - lastDrawAt);
            if (remainingMs > 2.5) {
                if (shouldAnimate(now)) {
                    scheduleNextFrame(!hasInteraction && targetFps <= 30 ? Math.max(0, Math.round(remainingMs - 8)) : 0);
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
        elapsedTime += deltaSeconds * currentSettings.speed * 0.5;
        glyphTime += deltaSeconds * Math.max(currentSettings.speed, 0.15);
        advancePointerSamples(trail, trailBuffer, deltaSeconds, TRAIL_LIFETIME_SECONDS, false);
        advancePointerSamples(clicks, clickBuffer, deltaSeconds, CLICK_LIFETIME_SECONDS, true);
        drawFrame();

        if (!shouldAnimate(now) || !windowFocused) {
            lastFrameTime = 0;
            lastDrawAt = 0;
            gl.flush();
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
        if (!gl || !fieldTarget || suspendedResources || reducedMotion || contextLost || gl.isContextLost()) {
            return false;
        }
        syncContainerRect();
        viewport.width = Math.max(1, container.clientWidth);
        viewport.height = Math.max(1, container.clientHeight);
        const baseRatio = currentSettings.dpr
            ? clampValue(currentSettings.dpr, 0.5, 2)
            : Math.min(window.devicePixelRatio || 1, DEFAULT_MAX_DPR);
        const pixelBudget =
            viewport.width >= DESKTOP_VIEWPORT_MIN_WIDTH ? MAX_DESKTOP_CANVAS_PIXELS : MAX_MOBILE_CANVAS_PIXELS;
        const pixelBudgetRatio = Math.sqrt(pixelBudget / Math.max(1, viewport.width * viewport.height));
        const minCellRatio = Math.min(baseRatio, MIN_PHYSICAL_CELL_HEIGHT / currentSettings.cellSize);
        viewport.ratio = clampValue(Math.max(minCellRatio, Math.min(baseRatio, pixelBudgetRatio)), 0.35, baseRatio);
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
            if (!shadersReady && areProgramsLinked()) {
                if (!programs.every((entry) => resolveUniforms(gl!, entry))) {
                    webglUnavailable = true;
                    container.dataset.fallback = 'true';
                    releaseGpuObjects();
                    return false;
                }
                shadersReady = true;
            }
            if (shadersReady && !currentSettings.paused && !document.hidden) {
                drawFrame();
            }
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
            if (!disposed && ensureWebGLInitialized()) {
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
        if (!currentSettings.mouseInteraction || reducedMotion || isPaused()) {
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
        const hasHead = trail.count > 0;
        let headX = 0;
        let headY = 0;
        let headAge = 0;
        let distanceSquared = Infinity;
        if (hasHead) {
            headX = getPointerHeadX(trail);
            headY = getPointerHeadY(trail);
            headAge = getPointerHeadAge(trail);
            const deltaX = pointer.coordX - headX;
            const deltaY = pointer.coordY - headY;
            distanceSquared = deltaX * deltaX + deltaY * deltaY;
            if (distanceSquared < TRAIL_STEP_SQUARED) {
                return;
            }
        }
        lastPointerSampleAt = now;
        if (hasHead && headAge < 0.1) {
            const distance = Math.sqrt(distanceSquared);
            const steps = Math.min(2, Math.floor(distance / (TRAIL_STEP * 2)));
            if (steps > 0) {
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
        if (!currentSettings.clickWave || reducedMotion || isPaused()) {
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
        const interactiveNow =
            visible && !document.hidden && !suspendedResources && !currentSettings.paused && !reducedMotion;
        const shouldListenPointerMove = interactiveNow && currentSettings.mouseInteraction;
        const shouldListenPointerDown = interactiveNow && currentSettings.clickWave;
        const shouldListenScroll = shouldListenPointerMove || shouldListenPointerDown;
        if (shouldListenPointerMove && !pointerMoveBound) {
            window.addEventListener('pointermove', handlePointerMove, { passive: true });
            pointerMoveBound = true;
        } else if (!shouldListenPointerMove && pointerMoveBound) {
            window.removeEventListener('pointermove', handlePointerMove);
            pointerMoveBound = false;
        }
        if (shouldListenPointerDown && !pointerDownBound) {
            window.addEventListener('pointerdown', handlePointerDown, { passive: true });
            pointerDownBound = true;
        } else if (!shouldListenPointerDown && pointerDownBound) {
            window.removeEventListener('pointerdown', handlePointerDown);
            pointerDownBound = false;
        }
        if (shouldListenScroll && !scrollBound) {
            window.addEventListener('scroll', markRectDirty, { passive: true, capture: true });
            scrollBound = true;
        } else if (!shouldListenScroll && scrollBound) {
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
        if (gl && !suspendedResources && !disposed) {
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
        if (disposed || reducedMotion || document.hidden || currentSettings.paused || !visible) {
            return;
        }
        suspendedResources = false;
        atlasUnavailable = false;
        rectDirty = true;
        syncPointerListeners();
        if (!ensureWebGLInitialized()) {
            return;
        }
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
        if (visible && !reducedMotion && !currentSettings.paused) {
            clearSuspendTimer();
            atlasUnavailable = false;
            syncPointerListeners();
            if (suspendedResources || !gl || !fieldProgram) {
                resumeResources();
                return;
            }
            lastFrameTime = 0;
            lastDrawAt = 0;
            lastActivityAt = performance.now();
            wake(true);
        }
    };

    const handleWindowBlur = (): void => {
        windowFocused = false;
        if (shadersReady && hasDrawnFirstFrame) {
            cancelScheduledFrame();
            lastFrameTime = 0;
            lastDrawAt = 0;
        }
    };

    const handleWindowFocus = (): void => {
        windowFocused = true;
        lastFrameTime = 0;
        lastDrawAt = 0;
        if (
            visible &&
            !reducedMotion &&
            !document.hidden &&
            !suspendedResources &&
            !currentSettings.paused &&
            shouldAnimate(performance.now())
        ) {
            wake(true);
        }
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
                if (suspendedResources || !gl || !fieldProgram) {
                    resumeResources();
                    return;
                }
                lastFrameTime = 0;
                if (shouldAnimate(performance.now())) {
                    wake(true);
                }
            })
            : null;
    intersectionObserver?.observe(container);

    const handleReducedMotionChange = (nextReduced: boolean): void => {
        if (disposed || nextReduced === reducedMotion) {
            return;
        }
        reducedMotion = nextReduced;
        staticDirty = true;
        syncPointerListeners();
        if (reducedMotion) {
            clearSuspendTimer();
            trail.count = 0;
            clicks.count = 0;
            cancelScheduledFrame();
            if (resizeFrameId) {
                cancelAnimationFrame(resizeFrameId);
                resizeFrameId = 0;
            }
            lastFrameTime = 0;
            lastDrawAt = 0;
            container.dataset.fallback = 'true';
            releaseGpuObjects();
            canvas.width = 0;
            canvas.height = 0;
            return;
        }
        suspendedResources = false;
        atlasUnavailable = false;
        rectDirty = true;
        lastActivityAt = performance.now();
        lastFrameTime = 0;
        lastDrawAt = 0;
        if (ensureWebGLInitialized()) {
            applyResize();
        }
    };

    syncPointerListeners();
    const unsubscribeReducedMotion = subscribeReducedMotion(handleReducedMotionChange);
    window.addEventListener('blur', handleWindowBlur);
    window.addEventListener('focus', handleWindowFocus);
    document.addEventListener('visibilitychange', handleVisibilityChange);

    if (ensureWebGLInitialized()) {
        applyResize();
    }

    const syncSettings = (nextSettings: ResolvedBackdropSettings): void => {
        currentSettings = nextSettings;
        const pausedChanged = currentSettings.paused !== wasPausedProp;
        wasPausedProp = currentSettings.paused;
        syncPointerListeners();

        if (currentSettings.paused || reducedMotion) {
            cancelScheduledFrame();
            lastFrameTime = 0;
            lastDrawAt = 0;
            return;
        }

        staticDirty = true;
        atlasUnavailable = false;
        lastActivityAt = performance.now();

        if (pausedChanged || !gl || !fieldProgram || suspendedResources) {
            if (ensureWebGLInitialized()) {
                lastFrameTime = 0;
                lastDrawAt = 0;
                if (!applyResize()) {
                    wake(true);
                }
            }
            return;
        }

        if (currentSettings.dpr !== lastDpr) {
            lastDpr = currentSettings.dpr;
            if (applyResize()) {
                return;
            }
        }

        if (isPaused()) {
            drawFrame();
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
        resizeObserver?.disconnect();
        intersectionObserver?.disconnect();
        unsubscribeReducedMotion();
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
        if (contextListenersBound) {
            canvas.removeEventListener('webglcontextlost', handleContextLost);
            canvas.removeEventListener('webglcontextrestored', handleContextRestored);
            contextListenersBound = false;
        }
        const contextLostNow = gl ? gl.isContextLost() : true;
        releaseGpuObjects();
        if (gl && !contextLostNow) {
            const capturedGl = gl;
            const capturedLoseExt = loseContextExt;
            if (!canvas.isConnected) {
                capturedLoseExt?.loseContext();
            } else {
                queueMicrotask(() => {
                    if (isCurrentMount() && !capturedGl.isContextLost()) {
                        capturedLoseExt?.loseContext();
                    }
                });
            }
        }
        canvas.width = 0;
        canvas.height = 0;
    };

    return { syncSettings, dispose };
}
