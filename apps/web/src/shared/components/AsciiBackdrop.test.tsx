import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AsciiBackdrop, OFFSCREEN_SUSPEND_MS } from './AsciiBackdrop';

interface MockWebGL2Tracker {
    context: WebGL2RenderingContext;
    vertexShaderCreates: number;
    fragmentShaderCreates: number;
    attachedVertexShaders: unknown[];
    fragmentSources: string[];
    drawArraysCount: number;
    uniform1iCalls: Array<{ name: string; value: number }>;
    setParallelComplete: (complete: boolean) => void;
    loseContextMock: ReturnType<typeof vi.fn>;
}

function createMockWebGL2Context(options: { parallelCompile?: boolean } = {}): MockWebGL2Tracker {
    const VERTEX_SHADER = 0x8b31;
    const FRAGMENT_SHADER = 0x8b30;
    const LINK_STATUS = 0x8b82;
    const ACTIVE_UNIFORMS = 0x8b86;
    const COMPLETION_STATUS_KHR = 0x91b1;

    let parallelComplete = !options.parallelCompile;
    let nextId = 1;
    const shaderTypes = new Map<object, number>();
    const uniformNamesByLocation = new Map<object, string>();
    const uniformList = [
        'uAspect',
        'uTime',
        'uShape',
        'uRamp[0]',
        'uCount',
        'uScale',
        'uSoftness',
        'uFlow',
        'uSeed',
        'uTrail[0]',
        'uTrailCount',
        'uInvRadiusSq',
        'uClicks[0]',
        'uClickCount',
        'uClickEffect',
        'uIntro',
        'uField',
        'uAux',
        'uResInv',
        'uCell',
        'uOffset',
        'uBlankIndex',
        'uDensity',
        'uOpacity',
        'uFlicker',
        'uDepth',
        'uGlyphTime',
        'uSeedValue',
        'uLight',
        'uCellMeta',
        'uCellColor',
        'uAtlas',
        'uCellInv',
        'uGridMax',
        'uBaseLod',
        'uGlow',
        'uGradient',
        'uGrain',
        'uFrame',
    ];

    const loseContextMock = vi.fn();
    const tracker: MockWebGL2Tracker = {
        context: null as unknown as WebGL2RenderingContext,
        vertexShaderCreates: 0,
        fragmentShaderCreates: 0,
        attachedVertexShaders: [],
        fragmentSources: [],
        drawArraysCount: 0,
        uniform1iCalls: [],
        setParallelComplete: (complete: boolean) => {
            parallelComplete = complete;
        },
        loseContextMock,
    };

    const gl = {
        VERTEX_SHADER,
        FRAGMENT_SHADER,
        LINK_STATUS,
        ACTIVE_UNIFORMS,
        COLOR_ATTACHMENT0: 0x8ce0,
        COLOR_ATTACHMENT1: 0x8ce1,
        LINEAR: 0x2601,
        NEAREST: 0x2600,
        LINEAR_MIPMAP_LINEAR: 0x2703,
        CLAMP_TO_EDGE: 0x812f,
        TEXTURE_2D: 0x0de1,
        TEXTURE_2D_ARRAY: 0x8c1a,
        TEXTURE_MIN_FILTER: 0x2801,
        TEXTURE_MAG_FILTER: 0x2800,
        TEXTURE_WRAP_S: 0x2802,
        TEXTURE_WRAP_T: 0x2803,
        TEXTURE0: 0x84c0,
        TEXTURE1: 0x84c1,
        TEXTURE2: 0x84c2,
        TEXTURE3: 0x84c3,
        TEXTURE4: 0x84c4,
        FRAMEBUFFER: 0x8d40,
        RGBA8: 0x8058,
        RGBA: 0x1908,
        R8: 0x8229,
        RED: 0x1903,
        UNSIGNED_BYTE: 0x1401,
        UNPACK_ALIGNMENT: 0x0cf5,
        UNPACK_PREMULTIPLY_ALPHA_WEBGL: 0x9241,
        BLEND: 0x0be2,
        TRIANGLES: 0x0004,
        getExtension: vi.fn((name: string) => {
            if (name === 'KHR_parallel_shader_compile' && options.parallelCompile) {
                return { COMPLETION_STATUS_KHR };
            }
            if (name === 'WEBGL_lose_context') {
                return { loseContext: loseContextMock };
            }
            return null;
        }),
        createShader: vi.fn((type: number) => {
            const shader = { id: nextId++ };
            shaderTypes.set(shader, type);
            if (type === VERTEX_SHADER) {
                tracker.vertexShaderCreates += 1;
            } else if (type === FRAGMENT_SHADER) {
                tracker.fragmentShaderCreates += 1;
            }
            return shader;
        }),
        shaderSource: vi.fn((shader: object, source: string) => {
            if (shaderTypes.get(shader) === FRAGMENT_SHADER) {
                tracker.fragmentSources.push(source);
            }
        }),
        compileShader: vi.fn(),
        deleteShader: vi.fn(),
        createProgram: vi.fn(() => ({ id: nextId++ })),
        attachShader: vi.fn((_program: object, shader: object) => {
            if (shaderTypes.get(shader) === VERTEX_SHADER) {
                tracker.attachedVertexShaders.push(shader);
            }
        }),
        linkProgram: vi.fn(),
        deleteProgram: vi.fn(),
        getProgramParameter: vi.fn((_program: object, pname: number) => {
            if (pname === COMPLETION_STATUS_KHR) {
                return parallelComplete;
            }
            if (pname === LINK_STATUS) {
                return true;
            }
            if (pname === ACTIVE_UNIFORMS) {
                return uniformList.length;
            }
            return 0;
        }),
        getActiveUniform: vi.fn((_program: object, index: number) => ({
            name: uniformList[index],
        })),
        getUniformLocation: vi.fn((_program: object, name: string) => {
            const location = { name };
            uniformNamesByLocation.set(location, name);
            return location;
        }),
        createVertexArray: vi.fn(() => ({ id: nextId++ })),
        bindVertexArray: vi.fn(),
        deleteVertexArray: vi.fn(),
        createFramebuffer: vi.fn(() => ({ id: nextId++ })),
        bindFramebuffer: vi.fn(),
        framebufferTexture2D: vi.fn(),
        drawBuffers: vi.fn(),
        deleteFramebuffer: vi.fn(),
        invalidateFramebuffer: vi.fn(),
        createTexture: vi.fn(() => ({ id: nextId++ })),
        activeTexture: vi.fn(),
        bindTexture: vi.fn(),
        texParameteri: vi.fn(),
        texImage2D: vi.fn(),
        texImage3D: vi.fn(),
        generateMipmap: vi.fn(),
        pixelStorei: vi.fn(),
        deleteTexture: vi.fn(),
        disable: vi.fn(),
        viewport: vi.fn(),
        useProgram: vi.fn(),
        uniform1f: vi.fn(),
        uniform1i: vi.fn((location: object | null, value: number) => {
            if (location) {
                const name = uniformNamesByLocation.get(location) ?? '';
                tracker.uniform1iCalls.push({ name, value });
            }
        }),
        uniform2f: vi.fn(),
        uniform2i: vi.fn(),
        uniform3fv: vi.fn(),
        uniform4fv: vi.fn(),
        drawArrays: vi.fn(() => {
            tracker.drawArraysCount += 1;
        }),
        flush: vi.fn(),
        isContextLost: vi.fn(() => false),
    } as unknown as WebGL2RenderingContext;

    tracker.context = gl;
    return tracker;
}

describe('AsciiBackdrop', () => {
    const originalWebGL2 = globalThis.WebGL2RenderingContext;
    const originalResizeObserver = globalThis.ResizeObserver;
    const originalIntersectionObserver = globalThis.IntersectionObserver;
    const originalGetContext = HTMLCanvasElement.prototype.getContext;
    const originalHasFocus = document.hasFocus;

    let rafQueue: Array<{ id: number; callback: FrameRequestCallback }>;
    let nextRafId: number;
    let rafSpy: ReturnType<typeof vi.spyOn>;
    let cancelRafSpy: ReturnType<typeof vi.spyOn>;
    let intersectionCallback: IntersectionObserverCallback | null;
    let scratchCanvases: HTMLCanvasElement[];
    let context2DCalls: number;
    let mockGl: MockWebGL2Tracker;
    let nowMs: number;
    let perfNowSpy: ReturnType<typeof vi.spyOn>;

    const flushNextFrame = (advanceMs = 50) => {
        nowMs += advanceMs;
        const entry = rafQueue.shift();
        if (entry) {
            entry.callback(nowMs);
        }
    };

    beforeEach(() => {
        rafQueue = [];
        nextRafId = 1;
        intersectionCallback = null;
        scratchCanvases = [];
        context2DCalls = 0;
        nowMs = 1000;
        mockGl = createMockWebGL2Context();

        perfNowSpy = vi.spyOn(performance, 'now').mockImplementation(() => nowMs);
        rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
            const id = nextRafId++;
            rafQueue.push({ id, callback });
            return id;
        });
        cancelRafSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation((id) => {
            rafQueue = rafQueue.filter((item) => item.id !== id);
        });

        globalThis.WebGL2RenderingContext = function WebGL2RenderingContext() {} as unknown as typeof WebGL2RenderingContext;
        globalThis.ResizeObserver = class {
            observe() {}
            unobserve() {}
            disconnect() {}
        } as unknown as typeof ResizeObserver;
        globalThis.IntersectionObserver = class {
            constructor(callback: IntersectionObserverCallback) {
                intersectionCallback = callback;
            }
            observe() {}
            unobserve() {}
            disconnect() {}
        } as unknown as typeof IntersectionObserver;

        document.hasFocus = () => true;

        HTMLCanvasElement.prototype.getContext = function (
            this: HTMLCanvasElement,
            contextId: string,
        ) {
            if (contextId === 'webgl2') {
                return mockGl.context;
            }
            if (contextId === '2d') {
                context2DCalls += 1;
                scratchCanvases.push(this);
                return {
                    font: '',
                    textAlign: 'center',
                    textBaseline: 'middle',
                    fillStyle: '#000',
                    clearRect: vi.fn(),
                    fillRect: vi.fn(),
                    fillText: vi.fn(),
                    getImageData: vi.fn((_sourceX: number, _sourceY: number, width: number, height: number) => ({
                        data: new Uint8ClampedArray(width * height * 4),
                    })),
                } as unknown as CanvasRenderingContext2D;
            }
            return null;
        } as unknown as typeof HTMLCanvasElement.prototype.getContext;
    });

    afterEach(() => {
        cleanup();
        rafSpy.mockRestore();
        cancelRafSpy.mockRestore();
        perfNowSpy.mockRestore();
        globalThis.WebGL2RenderingContext = originalWebGL2;
        globalThis.ResizeObserver = originalResizeObserver;
        globalThis.IntersectionObserver = originalIntersectionObserver;
        HTMLCanvasElement.prototype.getContext = originalGetContext;
        document.hasFocus = originalHasFocus;
        document.body.innerHTML = '';
    });

    it('shares one compiled VERTEX_SHADER across all 3 programs and includes COMPOSITE_SHADER core early-out', () => {
        const { unmount } = render(<AsciiBackdrop characters="A1" />);

        expect(mockGl.vertexShaderCreates).toBe(1);
        expect(mockGl.fragmentShaderCreates).toBe(3);
        expect(mockGl.attachedVertexShaders).toHaveLength(3);
        expect(mockGl.attachedVertexShaders[0]).toBe(mockGl.attachedVertexShaders[1]);
        expect(mockGl.attachedVertexShaders[1]).toBe(mockGl.attachedVertexShaders[2]);
        expect(mockGl.fragmentSources[2]).toContain('if (core <= 0.00001) return vec4(0.0);');
        expect(mockGl.fragmentSources[2]).toContain('textureLod(uAtlas,');
        expect(mockGl.fragmentSources[2]).not.toContain('textureGrad');

        unmount();
    });

    it('suspends GPU resources after OFFSCREEN_SUSPEND_MS offscreen and recreates them on return', () => {
        vi.useFakeTimers();
        try {
            const { container, unmount } = render(<AsciiBackdrop characters="S1" intro={false} />);
            act(() => flushNextFrame(16));
            expect(mockGl.drawArraysCount).toBe(3);

            act(() => {
                intersectionCallback?.(
                    [{ isIntersecting: false } as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
            });
            act(() => {
                vi.advanceTimersByTime(OFFSCREEN_SUSPEND_MS + 50);
            });
            expect(
                container.querySelector('.ascii-backdrop-container')?.getAttribute('data-fallback'),
            ).toBe('true');
            expect((mockGl.context.deleteProgram as ReturnType<typeof vi.fn>).mock.calls.length).toBeGreaterThanOrEqual(3);

            mockGl.drawArraysCount = 0;
            act(() => {
                intersectionCallback?.(
                    [{ isIntersecting: true } as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
            });
            act(() => flushNextFrame(16));
            expect(mockGl.drawArraysCount).toBe(3);

            unmount();
        } finally {
            vi.useRealTimers();
        }
    });

    it('renders the initial unfocused frame once KHR_parallel_shader_compile finishes and then pauses', () => {
        mockGl = createMockWebGL2Context({ parallelCompile: true });
        document.hasFocus = () => false;

        const { unmount } = render(<AsciiBackdrop characters="B2" intro />);

        expect(rafQueue).toHaveLength(1);
        expect(mockGl.drawArraysCount).toBe(0);

        act(() => flushNextFrame(16));
        expect(mockGl.drawArraysCount).toBe(0);
        expect(rafQueue).toHaveLength(1);

        mockGl.setParallelComplete(true);
        act(() => flushNextFrame(16));

        expect(mockGl.drawArraysCount).toBe(3);
        expect(rafQueue).toHaveLength(0);

        unmount();
    });

    it('defers rect measurement on scroll until pointer events and gates pointer listeners on visibility', () => {
        const rectSpy = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({
            left: 0,
            top: 0,
            width: 400,
            height: 200,
            right: 400,
            bottom: 200,
            x: 0,
            y: 0,
            toJSON: () => ({}),
        });
        const addListenerSpy = vi.spyOn(window, 'addEventListener');
        const removeListenerSpy = vi.spyOn(window, 'removeEventListener');

        try {
            const { unmount } = render(<AsciiBackdrop characters="C3" />);

            rectSpy.mockClear();
            const queuedBeforeScroll = rafQueue.length;
            for (let index = 0; index < 5; index += 1) {
                window.dispatchEvent(new Event('scroll'));
            }
            expect(rectSpy).not.toHaveBeenCalled();
            expect(rafQueue.length).toBe(queuedBeforeScroll);

            nowMs += 100;
            window.dispatchEvent(new MouseEvent('pointermove', { clientX: 100, clientY: 80 }));
            expect(rectSpy).toHaveBeenCalledTimes(1);

            nowMs += 100;
            window.dispatchEvent(new MouseEvent('pointermove', { clientX: 220, clientY: 90 }));
            expect(rectSpy).toHaveBeenCalledTimes(1);

            removeListenerSpy.mockClear();
            addListenerSpy.mockClear();

            act(() => {
                intersectionCallback?.(
                    [{ isIntersecting: false } as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
            });
            const removedEvents = removeListenerSpy.mock.calls.map((call) => call[0]);
            expect(removedEvents).toContain('pointermove');
            expect(removedEvents).toContain('pointerdown');
            expect(removedEvents).toContain('scroll');

            act(() => {
                intersectionCallback?.(
                    [{ isIntersecting: true } as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
            });
            const addedEvents = addListenerSpy.mock.calls.map((call) => call[0]);
            expect(addedEvents).toContain('pointermove');
            expect(addedEvents).toContain('pointerdown');
            expect(addedEvents).toContain('scroll');

            unmount();
        } finally {
            rectSpy.mockRestore();
            addListenerSpy.mockRestore();
            removeListenerSpy.mockRestore();
        }
    });

    it('caps pre-allocated pointer trail and click pools and expires samples cleanly', () => {
        const rectSpy = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({
            left: 0,
            top: 0,
            width: 400,
            height: 200,
            right: 400,
            bottom: 200,
            x: 0,
            y: 0,
            toJSON: () => ({}),
        });

        try {
            const { unmount } = render(<AsciiBackdrop characters="D4" intro={false} />);
            act(() => flushNextFrame(16));

            for (let step = 0; step < 20; step += 1) {
                nowMs += 50;
                window.dispatchEvent(
                    new MouseEvent('pointermove', {
                        clientX: 10 + step * 18,
                        clientY: 100,
                    }),
                );
            }
            for (let clickIndex = 0; clickIndex < 8; clickIndex += 1) {
                window.dispatchEvent(
                    new MouseEvent('pointerdown', {
                        clientX: 40 + clickIndex * 30,
                        clientY: 100,
                    }),
                );
            }

            mockGl.uniform1iCalls.length = 0;
            act(() => flushNextFrame(16));

            const trailUpload = mockGl.uniform1iCalls.find((call) => call.name === 'uTrailCount');
            const clickUpload = mockGl.uniform1iCalls.find((call) => call.name === 'uClickCount');
            expect(trailUpload?.value).toBe(12);
            expect(clickUpload?.value).toBe(4);

            for (let frame = 0; frame < 15; frame += 1) {
                act(() => flushNextFrame(100));
            }

            const lastTrailUpload = [...mockGl.uniform1iCalls]
                .reverse()
                .find((call) => call.name === 'uTrailCount');
            const lastClickUpload = [...mockGl.uniform1iCalls]
                .reverse()
                .find((call) => call.name === 'uClickCount');
            expect(lastTrailUpload?.value).toBe(0);
            expect(lastClickUpload?.value).toBe(0);

            unmount();
        } finally {
            rectSpy.mockRestore();
        }
    });

    it('caches glyph atlas bitmaps, zeros scratch canvases, and caps createColorParser cache size', () => {
        const firstRender = render(
            <AsciiBackdrop characters="XYZ9" colors={['rgb(10, 20, 30)', '#ffffff']} intro={false} />,
        );
        act(() => flushNextFrame(16));

        const initial2DCalls = context2DCalls;
        expect(initial2DCalls).toBe(2);
        for (const scratch of scratchCanvases) {
            expect(scratch.width).toBe(0);
            expect(scratch.height).toBe(0);
        }

        const secondRender = render(
            <AsciiBackdrop characters="XYZ9" colors={['#112233', '#ffffff']} intro={false} />,
        );
        act(() => flushNextFrame(16));
        expect(context2DCalls).toBe(initial2DCalls);
        secondRender.unmount();

        const callsBeforeColorSweep = context2DCalls;
        for (let index = 0; index < 70; index += 1) {
            firstRender.rerender(
                <AsciiBackdrop
                    characters="XYZ9"
                    colors={[`rgb(${index}, 10, 20)`, '#ffffff']}
                    intro={false}
                />,
            );
            act(() => flushNextFrame(50));
        }
        const callsAfterSweep = context2DCalls;
        expect(callsAfterSweep).toBe(callsBeforeColorSweep + 70);

        firstRender.rerender(
            <AsciiBackdrop characters="XYZ9" colors={['rgb(0, 10, 20)', '#ffffff']} intro={false} />,
        );
        act(() => flushNextFrame(50));
        expect(context2DCalls).toBe(callsAfterSweep + 1);

        for (const scratch of scratchCanvases) {
            expect(scratch.width).toBe(0);
            expect(scratch.height).toBe(0);
        }

        firstRender.unmount();
    });

    it('defers WebGL2 draws while hidden and flushes a single redraw on visibility return', () => {
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        try {
            const view = render(<AsciiBackdrop characters="H1" lightMode={false} intro={false} />);
            act(() => flushNextFrame(16));
            expect(mockGl.drawArraysCount).toBe(3);

            isHidden = true;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            mockGl.drawArraysCount = 0;

            view.rerender(<AsciiBackdrop characters="H1" lightMode={true} intro={false} />);
            expect(mockGl.drawArraysCount).toBe(0);

            isHidden = false;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            act(() => flushNextFrame(50));
            expect(mockGl.drawArraysCount).toBe(3);

            view.unmount();
        } finally {
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('removes the parabolic CSS fallback gradient tokens and .intro-backdrop background-image', () => {
        const tokensCss = readFileSync(resolve(process.cwd(), 'src/styles/tokens.css'), 'utf8');
        const baseCss = readFileSync(resolve(process.cwd(), 'src/styles/base.css'), 'utf8');

        expect(tokensCss).not.toContain('--backdrop-base');
        expect(tokensCss).not.toContain('--backdrop-glow');
        expect(tokensCss).not.toContain('--backdrop-aurora');
        expect(baseCss).not.toContain('--backdrop-');
        expect(baseCss).not.toMatch(/\.intro-backdrop\s*\{[^}]*background-image\s*:/);
    });
});
