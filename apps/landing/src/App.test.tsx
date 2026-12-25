import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '@testing-library/jest-dom/vitest';

const lenisMockState = vi.hoisted(() => {
    const instances: Array<{
        on: ReturnType<typeof vi.fn>;
        scrollTo: ReturnType<typeof vi.fn>;
        reset: ReturnType<typeof vi.fn>;
        destroy: ReturnType<typeof vi.fn>;
    }> = [];
    const constructorSpy = vi.fn().mockImplementation(function MockLenis() {
        const instance = {
            on: vi.fn(),
            scrollTo: vi.fn(),
            reset: vi.fn(),
            destroy: vi.fn(),
        };
        instances.push(instance);
        return instance;
    });
    return { instances, constructorSpy };
});

vi.mock('lenis', () => ({
    default: lenisMockState.constructorSpy,
}));

const matchMediaState = vi.hoisted(() => {
    const listeners = new Map<string, Set<(event: MediaQueryListEvent) => void>>();
    const state = {
        reducedMotion: true,
        finePointer: false,
        dispatchChange(querySubstring: string, matches: boolean) {
            for (const [query, callbacks] of listeners.entries()) {
                if (query.includes(querySubstring)) {
                    for (const callback of callbacks) {
                        callback({ matches, media: query } as MediaQueryListEvent);
                    }
                }
            }
        },
        resetListeners() {
            listeners.clear();
        },
    };
    if (typeof window !== 'undefined') {
        Object.defineProperty(window, 'matchMedia', {
            writable: true,
            value: vi.fn().mockImplementation((query: string) => {
                let queryListeners = listeners.get(query);
                if (!queryListeners) {
                    queryListeners = new Set();
                    listeners.set(query, queryListeners);
                }
                const matchesQuery = () => {
                    if (query.includes('prefers-reduced-motion')) {
                        return state.reducedMotion;
                    }
                    if (query.includes('pointer: fine')) {
                        return state.finePointer;
                    }
                    return false;
                };
                return {
                    get matches() {
                        return matchesQuery();
                    },
                    media: query,
                    onchange: null,
                    addListener: vi.fn(),
                    removeListener: vi.fn(),
                    addEventListener: vi.fn((event: string, listener: (event: MediaQueryListEvent) => void) => {
                        if (event === 'change') {
                            queryListeners!.add(listener);
                        }
                    }),
                    removeEventListener: vi.fn((event: string, listener: (event: MediaQueryListEvent) => void) => {
                        if (event === 'change') {
                            queryListeners!.delete(listener);
                        }
                    }),
                    dispatchEvent: vi.fn(),
                };
            }),
        });
        Object.defineProperty(window, 'scrollTo', {
            writable: true,
            value: vi.fn(),
        });
        class MockResizeObserver {
            observe() {}
            unobserve() {}
            disconnect() {}
        }
        Object.defineProperty(window, 'ResizeObserver', {
            writable: true,
            value: MockResizeObserver,
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'play', {
            configurable: true,
            writable: true,
            value: vi.fn().mockResolvedValue(undefined),
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'pause', {
            configurable: true,
            writable: true,
            value: vi.fn(),
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'load', {
            configurable: true,
            writable: true,
            value: vi.fn(),
        });
    }
    return state;
});

import { App } from './App';
import { AsciiBackdrop } from './components/AsciiBackdrop';
import { rasterizeGlyphAtlasBitmap } from './components/asciiBackdrop/colorAndAtlas';
import {
    advancePointerSamples,
    createPointerSamplePool,
    getPointerHeadX,
    pushPointerSampleFront,
} from './components/asciiBackdrop/pointerPool';
import { OFFSCREEN_SUSPEND_MS } from './components/asciiBackdrop/webglEngine';
import { FooterWordmark } from './components/FooterWordmark';
import { ShowcaseVideo } from './components/ShowcaseVideo';
import { ROUTE_TRANSITION_CHARGE_MS, ROUTE_TRANSITION_TOTAL_MS } from './hooks/useRouteTransition';
import { useSmoothScroll, type LenisModuleLoader } from './hooks/useSmoothScroll';

interface MockWebGLFixture {
    mockGl: Record<string, unknown>;
    drawArraysSpy: ReturnType<typeof vi.fn>;
    shaderSourceSpy: ReturnType<typeof vi.fn>;
    deleteProgramSpy: ReturnType<typeof vi.fn>;
    deleteFramebufferSpy: ReturnType<typeof vi.fn>;
    deleteVertexArraySpy: ReturnType<typeof vi.fn>;
    uniform1fSpy: ReturnType<typeof vi.fn>;
    setProgramsComplete: (value: boolean) => void;
    setContextLost: (value: boolean) => void;
}

function createMockWebGL2Fixture(): MockWebGLFixture {
    let programsComplete = false;
    let contextLost = false;
    const COMPLETION_STATUS_KHR = 0x91b1;
    const drawArraysSpy = vi.fn();
    const shaderSourceSpy = vi.fn();
    const deleteProgramSpy = vi.fn();
    const deleteFramebufferSpy = vi.fn();
    const deleteVertexArraySpy = vi.fn();
    const uniform1fSpy = vi.fn();

    const mockGl: Record<string, unknown> = {
        VERTEX_SHADER: 0x8b31,
        FRAGMENT_SHADER: 0x8b30,
        LINK_STATUS: 0x8b82,
        ACTIVE_UNIFORMS: 0x8b86,
        LINEAR: 0x2601,
        NEAREST: 0x2600,
        CLAMP_TO_EDGE: 0x812f,
        TEXTURE_2D: 0x0de1,
        TEXTURE_2D_ARRAY: 0x8c1a,
        TEXTURE_MIN_FILTER: 0x2801,
        TEXTURE_MAG_FILTER: 0x2800,
        TEXTURE_WRAP_S: 0x2802,
        TEXTURE_WRAP_T: 0x2803,
        LINEAR_MIPMAP_LINEAR: 0x2703,
        FRAMEBUFFER: 0x8d40,
        COLOR_ATTACHMENT0: 0x8ce0,
        COLOR_ATTACHMENT1: 0x8ce1,
        RGBA8: 0x8058,
        RGBA: 0x1908,
        R8: 0x8229,
        RED: 0x1903,
        UNSIGNED_BYTE: 0x1401,
        UNPACK_ALIGNMENT: 0x0cf5,
        UNPACK_PREMULTIPLY_ALPHA_WEBGL: 0x9241,
        TEXTURE0: 0x84c0,
        TEXTURE1: 0x84c1,
        TEXTURE2: 0x84c2,
        TEXTURE3: 0x84c3,
        TEXTURE4: 0x84c4,
        BLEND: 0x0be2,
        TRIANGLES: 0x0004,
        getExtension: vi.fn((name: string) => {
            if (name === 'KHR_parallel_shader_compile') {
                return { COMPLETION_STATUS_KHR };
            }
            if (name === 'WEBGL_lose_context') {
                return { loseContext: vi.fn(), restoreContext: vi.fn() };
            }
            return null;
        }),
        isContextLost: vi.fn(() => contextLost),
        createShader: vi.fn(() => ({})),
        shaderSource: shaderSourceSpy,
        compileShader: vi.fn(),
        deleteShader: vi.fn(),
        createProgram: vi.fn(() => ({})),
        attachShader: vi.fn(),
        linkProgram: vi.fn(),
        deleteProgram: deleteProgramSpy,
        getProgramParameter: vi.fn((_program: unknown, param: number) => {
            if (param === COMPLETION_STATUS_KHR) {
                return programsComplete;
            }
            if (param === 0x8b82) {
                return true;
            }
            if (param === 0x8b86) {
                return 1;
            }
            return 0;
        }),
        getActiveUniform: vi.fn(() => ({ name: 'uBaseLod' })),
        getUniformLocation: vi.fn((_program: unknown, name: string) => ({ name })),
        createVertexArray: vi.fn(() => ({})),
        deleteVertexArray: deleteVertexArraySpy,
        bindVertexArray: vi.fn(),
        createFramebuffer: vi.fn(() => ({})),
        deleteFramebuffer: deleteFramebufferSpy,
        bindFramebuffer: vi.fn(),
        createTexture: vi.fn(() => ({})),
        deleteTexture: vi.fn(),
        bindTexture: vi.fn(),
        activeTexture: vi.fn(),
        texParameteri: vi.fn(),
        texImage2D: vi.fn(),
        texImage3D: vi.fn(),
        generateMipmap: vi.fn(),
        pixelStorei: vi.fn(),
        framebufferTexture2D: vi.fn(),
        drawBuffers: vi.fn(),
        disable: vi.fn(),
        viewport: vi.fn(),
        useProgram: vi.fn(),
        uniform1f: uniform1fSpy,
        uniform1i: vi.fn(),
        uniform2f: vi.fn(),
        uniform2i: vi.fn(),
        uniform3fv: vi.fn(),
        uniform4fv: vi.fn(),
        drawArrays: drawArraysSpy,
        invalidateFramebuffer: vi.fn(),
        flush: vi.fn(),
    };

    return {
        mockGl,
        drawArraysSpy,
        shaderSourceSpy,
        deleteProgramSpy,
        deleteFramebufferSpy,
        deleteVertexArraySpy,
        uniform1fSpy,
        setProgramsComplete: (value: boolean) => {
            programsComplete = value;
        },
        setContextLost: (value: boolean) => {
            contextLost = value;
        },
    };
}

describe('Kề Bên Landing Page', () => {
    beforeEach(() => {
        matchMediaState.reducedMotion = true;
        matchMediaState.finePointer = false;
        matchMediaState.resetListeners();
        lenisMockState.constructorSpy.mockClear();
        lenisMockState.instances.length = 0;
        (window.scrollTo as ReturnType<typeof vi.fn>).mockClear();
        window.history.replaceState(null, '', '/');
        Object.defineProperty(document, 'hidden', { configurable: true, value: false });
        Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
        Object.defineProperty(HTMLMediaElement.prototype, 'play', {
            configurable: true,
            writable: true,
            value: vi.fn().mockResolvedValue(undefined),
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'load', {
            configurable: true,
            writable: true,
            value: vi.fn(),
        });
        const savedPreferences = new Map<string, string>();
        vi.stubGlobal('localStorage', {
            getItem: (key: string) => savedPreferences.get(key) ?? null,
            setItem: (key: string, value: string) => savedPreferences.set(key, value),
            removeItem: (key: string) => savedPreferences.delete(key),
            clear: () => savedPreferences.clear(),
        });
        document.documentElement.dataset.theme = 'light';
        document.documentElement.lang = 'vi';
    });

    afterEach(() => {
        cleanup();
        vi.unstubAllGlobals();
    });

    it('renders hero backdrop and top bar without nav links and syncs locale metadata including canonical, og:url, and og:image:alt', () => {
        const canonicalLink = document.createElement('link');
        canonicalLink.setAttribute('rel', 'canonical');
        canonicalLink.setAttribute('href', 'https://keben.vn/');
        const alternateViLink = document.createElement('link');
        alternateViLink.setAttribute('rel', 'alternate');
        alternateViLink.setAttribute('hreflang', 'vi');
        alternateViLink.setAttribute('href', 'https://keben.vn/');
        const alternateEnLink = document.createElement('link');
        alternateEnLink.setAttribute('rel', 'alternate');
        alternateEnLink.setAttribute('hreflang', 'en');
        alternateEnLink.setAttribute('href', 'https://keben.vn/?lang=en');
        const ogUrlMeta = document.createElement('meta');
        ogUrlMeta.setAttribute('property', 'og:url');
        ogUrlMeta.setAttribute('content', 'https://keben.vn/');
        const ogImageAltMeta = document.createElement('meta');
        ogImageAltMeta.setAttribute('property', 'og:image:alt');
        ogImageAltMeta.setAttribute('content', 'Kề Bên · Vòng tròn an toàn cho học sinh');
        const ogLocaleMeta = document.createElement('meta');
        ogLocaleMeta.setAttribute('property', 'og:locale');
        ogLocaleMeta.setAttribute('content', 'vi_VN');
        const ogAlternateMeta = document.createElement('meta');
        ogAlternateMeta.setAttribute('property', 'og:locale:alternate');
        ogAlternateMeta.setAttribute('content', 'en_US');
        document.head.append(
            canonicalLink,
            alternateViLink,
            alternateEnLink,
            ogUrlMeta,
            ogImageAltMeta,
            ogLocaleMeta,
            ogAlternateMeta,
        );

        try {
            const { container } = render(<App />);

            expect(container.querySelector('.hero-backdrop .ascii-backdrop-container')).toBeInTheDocument();
            expect(container.querySelector('header nav')).not.toBeInTheDocument();
            expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Không ai phải đối mặt một mình.');
            expect(document.documentElement.lang).toBe('vi');
            expect(canonicalLink.getAttribute('href')).toBe('https://keben.vn/');
            expect(ogUrlMeta.getAttribute('content')).toBe('https://keben.vn/');
            expect(ogImageAltMeta.getAttribute('content')).toBe('Kề Bên · Vòng tròn an toàn cho học sinh');
            expect(ogLocaleMeta.getAttribute('content')).toBe('vi_VN');
            expect(ogAlternateMeta.getAttribute('content')).toBe('en_US');

            fireEvent.click(screen.getByRole('button', { name: 'EN' }));

            expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('No student should face it alone.');
            expect(document.documentElement.lang).toBe('en');
            expect(document.title).toContain('Kề Bên');
            expect(canonicalLink.getAttribute('href')).toBe('https://keben.vn/?lang=en');
            expect(ogUrlMeta.getAttribute('content')).toBe('https://keben.vn/?lang=en');
            expect(ogImageAltMeta.getAttribute('content')).toBe('Kề Bên · Safe support for students');
            expect(ogLocaleMeta.getAttribute('content')).toBe('en_US');
            expect(ogAlternateMeta.getAttribute('content')).toBe('vi_VN');
            expect(window.localStorage.getItem('keben_landing_locale')).toBe('en');

            fireEvent.click(screen.getByRole('button', { name: 'VI' }));
            expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Không ai phải đối mặt một mình.');
            expect(document.documentElement.lang).toBe('vi');
            expect(canonicalLink.getAttribute('href')).toBe('https://keben.vn/');
            expect(ogUrlMeta.getAttribute('content')).toBe('https://keben.vn/');
            expect(ogImageAltMeta.getAttribute('content')).toBe('Kề Bên · Vòng tròn an toàn cho học sinh');
            expect(ogLocaleMeta.getAttribute('content')).toBe('vi_VN');
            expect(ogAlternateMeta.getAttribute('content')).toBe('en_US');
        } finally {
            canonicalLink.remove();
            alternateViLink.remove();
            alternateEnLink.remove();
            ogUrlMeta.remove();
            ogImageAltMeta.remove();
            ogLocaleMeta.remove();
            ogAlternateMeta.remove();
        }
    });

    it('renders lazy landing sections, showcase videos, interactive footer wordmark, and disabled download buttons', async () => {
        const { container } = render(<App />);

        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(await screen.findByRole('contentinfo')).toBeInTheDocument();

        const sources = Array.from(container.querySelectorAll('video')).map((node) =>
            node.getAttribute('data-media-src'),
        );
        expect(sources).toEqual([
            '/media/ios-intro.mp4',
            '/media/web-student.mp4',
            '/media/web-report.mp4',
            '/media/web-workflow.mp4',
        ]);

        expect(screen.getByRole('heading', { name: 'Sau khi gửi báo cáo' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Giới hạn nói rõ từ đầu' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Câu hỏi thường gặp' })).toBeInTheDocument();
        expect(screen.getByText('Làn Đỏ')).toBeInTheDocument();
        expect(screen.getByText('Làn Cam')).toBeInTheDocument();
        expect(screen.getByText('Làn Vàng')).toBeInTheDocument();
        expect(screen.getByText('Làn Xanh')).toBeInTheDocument();

        const iosButton = screen.getByRole('button', { name: /Tải cho\s*iOS/i });
        const androidButton = screen.getByRole('button', { name: /Tải cho\s*Android/i });
        const webButton = screen.getByRole('button', { name: /Mở trên\s*Web/i });
        expect(iosButton).toHaveAttribute('aria-disabled', 'true');
        expect(androidButton).toHaveAttribute('aria-disabled', 'true');
        expect(webButton).toHaveAttribute('aria-disabled', 'true');
        expect(screen.getAllByRole('tooltip')).toHaveLength(3);
        expect(screen.getAllByText('Ứng dụng vẫn đang trong quá trình hoàn thiện')).toHaveLength(3);

        const footnotesAside = screen.getByRole('complementary', { name: 'Ghi chú và thông tin bổ sung' });
        expect(footnotesAside).toBeInTheDocument();
        expect(footnotesAside.querySelectorAll('.footnotes-symbols .footnote-item')).toHaveLength(4);
        expect(footnotesAside.querySelectorAll('.footnotes-list .footnote-item')).toHaveLength(10);
        expect(footnotesAside).toHaveTextContent(/AES-GCM/);
        expect(footnotesAside).toHaveTextContent(/CC BY 4\.0/);

        fireEvent.click(screen.getByRole('button', { name: 'EN' }));
        expect(await screen.findByRole('heading', { name: 'Who sees what' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'What happens after a report' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Clear boundaries from the start' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Common questions' })).toBeInTheDocument();
        const englishFootnotes = await screen.findByRole('complementary', { name: 'Disclosures and technical notes' });
        expect(englishFootnotes).toBeInTheDocument();
        expect(englishFootnotes.querySelectorAll('.footnotes-list .footnote-item')).toHaveLength(10);
        expect(englishFootnotes).toHaveTextContent(/WebAuthn Passkeys/);
        fireEvent.click(screen.getByRole('button', { name: 'VI' }));
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();

        const wordmarkButton = screen.getByRole('button', { name: /Kề Bên — chuyển chế độ hiển thị nhị phân/ });
        expect(wordmarkButton).toHaveAttribute('aria-pressed', 'false');
        fireEvent.click(wordmarkButton);
        fireEvent.click(wordmarkButton);
        fireEvent.click(wordmarkButton);
        expect(container.querySelector('.footer-shield-banner')).not.toBeInTheDocument();
        expect(wordmarkButton).toHaveAttribute('aria-pressed', 'true');
        expect(container.querySelector('.footer-binary-caption--visible')).toBeInTheDocument();

        const facebookLink = screen.getByRole('link', { name: 'Facebook' });
        expect(facebookLink).toHaveAttribute('href', 'https://www.facebook.com/keben.dl/');
        expect(facebookLink).toHaveAttribute('rel', 'noopener noreferrer');
        expect(screen.getByRole('link', { name: 'keben.dl.2026@gmail.com' })).toHaveAttribute(
            'href',
            'mailto:keben.dl.2026@gmail.com',
        );
        expect(screen.getByRole('link', { name: '0866 044 623' })).toHaveAttribute('href', 'tel:+84866044623');
        expect(screen.getByRole('contentinfo')).toBeInTheDocument();
        expect(container.querySelector('main footer')).not.toBeInTheDocument();
        expect(container.querySelector('main aside')).not.toBeInTheDocument();

        const links = screen.queryAllByRole('link');
        for (const link of links) {
            const href = link.getAttribute('href') ?? '';
            expect(href).not.toMatch(/apps\.apple\.com|play\.google\.com|download/i);
        }
    });

    it('toggles light and dark themes cleanly without errors', () => {
        matchMediaState.reducedMotion = false;
        const { unmount } = render(<App />);

        const themeButton = screen.getByRole('button', { name: 'Chuyển sang giao diện tối' });
        fireEvent.click(themeButton);
        expect(document.documentElement.dataset.theme).toBe('dark');
        expect(screen.getByRole('button', { name: 'Chuyển sang giao diện sáng' })).toBeInTheDocument();

        unmount();
    });

    it('updates top bar backdrop progress smoothly across scroll range', () => {
        const animationFrameCallbacks: FrameRequestCallback[] = [];
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                animationFrameCallbacks.push(callback);
                return animationFrameCallbacks.length;
            }),
        );
        vi.stubGlobal('cancelAnimationFrame', vi.fn());

        const setScrollY = (value: number) => {
            Object.defineProperty(window, 'scrollY', { configurable: true, value });
            window.dispatchEvent(new Event('scroll'));
            while (animationFrameCallbacks.length > 0) {
                const nextCallback = animationFrameCallbacks.shift();
                nextCallback?.(performance.now());
            }
        };

        try {
            Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
            const { container } = render(<App />);
            const topbar = container.querySelector<HTMLElement>('.topbar');
            expect(topbar).not.toBeNull();
            expect(topbar!.style.getPropertyValue('--topbar-backdrop-progress')).toBe('0');
            expect(topbar).not.toHaveClass('topbar--scrolled');

            setScrollY(56);
            expect(topbar!.style.getPropertyValue('--topbar-backdrop-progress')).toBe('0');
            expect(topbar).not.toHaveClass('topbar--scrolled');

            setScrollY(156);
            expect(topbar!.style.getPropertyValue('--topbar-backdrop-progress')).toBe('0.5');
            expect(topbar).toHaveClass('topbar--scrolled');

            setScrollY(256);
            expect(topbar!.style.getPropertyValue('--topbar-backdrop-progress')).toBe('1');
            expect(topbar).toHaveClass('topbar--scrolled');

            setScrollY(0);
            expect(topbar!.style.getPropertyValue('--topbar-backdrop-progress')).toBe('0');
            expect(topbar).not.toHaveClass('topbar--scrolled');
        } finally {
            Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
        }
    });

    it('keeps at most one active video decoder and releases on hidden tab', async () => {
        matchMediaState.reducedMotion = false;
        type ObserverRecord = {
            callback: IntersectionObserverCallback;
            elements: Element[];
            options?: IntersectionObserverInit;
        };
        const observers: ObserverRecord[] = [];
        class ControlledIntersectionObserver {
            private record: ObserverRecord;
            constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
                this.record = { callback, elements: [], options };
                observers.push(this.record);
            }
            observe(element: Element) {
                this.record.elements.push(element);
            }
            unobserve(element: Element) {
                this.record.elements = this.record.elements.filter((item) => item !== element);
            }
            disconnect() {
                this.record.elements = [];
            }
        }
        vi.stubGlobal('IntersectionObserver', ControlledIntersectionObserver);

        const { container } = render(<App />);
        await screen.findByRole('heading', { name: 'Ai thấy gì' });

        const videos = Array.from(container.querySelectorAll('video'));
        expect(videos).toHaveLength(4);
        expect(videos.every((video) => !video.getAttribute('src') && !video.getAttribute('poster'))).toBe(true);

        const playObservers = observers.filter(
            (record) => record.options?.rootMargin === '0px' && Array.isArray(record.options?.threshold),
        );
        expect(playObservers).toHaveLength(4);

        const triggerPlay = (index: number, ratio: number) => {
            const target = videos[index];
            playObservers[index].callback(
                [{ target, isIntersecting: ratio > 0, intersectionRatio: ratio } as unknown as IntersectionObserverEntry],
                {} as IntersectionObserver,
            );
        };

        triggerPlay(0, 0.5);
        expect(videos[0].getAttribute('src')).toBe('/media/ios-intro.mp4');
        expect(videos[1].getAttribute('src')).toBeNull();

        triggerPlay(1, 0.8);
        expect(videos[0].getAttribute('src')).toBeNull();
        expect(videos[1].getAttribute('src')).toBe('/media/web-student.mp4');

        Object.defineProperty(document, 'hidden', { configurable: true, value: true });
        document.dispatchEvent(new Event('visibilitychange'));
        expect(videos.every((video) => video.getAttribute('src') === null)).toBe(true);
        Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    });

    it('plays each showcase video once without looping or replaying after completion', async () => {
        matchMediaState.reducedMotion = false;
        type ObserverRecord = {
            callback: IntersectionObserverCallback;
            options?: IntersectionObserverInit;
        };
        const observers: ObserverRecord[] = [];
        class ControlledIntersectionObserver {
            private record: ObserverRecord;
            constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
                this.record = { callback, options };
                observers.push(this.record);
            }
            observe() {}
            unobserve() {}
            disconnect() {}
        }
        vi.stubGlobal('IntersectionObserver', ControlledIntersectionObserver);

        const { container } = render(<App />);
        await screen.findByRole('heading', { name: 'Ai thấy gì' });

        const videos = Array.from(container.querySelectorAll('video'));
        expect(videos.every((video) => !video.loop)).toBe(true);

        const playObservers = observers.filter(
            (record) => record.options?.rootMargin === '0px' && Array.isArray(record.options?.threshold),
        );
        const triggerPlay = (index: number, ratio: number) => {
            playObservers[index].callback(
                [
                    {
                        target: videos[index],
                        isIntersecting: ratio > 0,
                        intersectionRatio: ratio,
                    } as unknown as IntersectionObserverEntry,
                ],
                {} as IntersectionObserver,
            );
        };

        triggerPlay(0, 0.75);
        expect(videos[0].getAttribute('src')).toBe('/media/ios-intro.mp4');

        fireEvent(videos[0], new Event('ended'));
        expect(videos[0].getAttribute('src')).toBe('/media/ios-intro.mp4');

        triggerPlay(1, 0.75);
        expect(videos[0].getAttribute('src')).toBeNull();
        expect(videos[1].getAttribute('src')).toBe('/media/web-student.mp4');

        triggerPlay(1, 0);
        triggerPlay(0, 0.75);
        expect(videos[0].getAttribute('src')).toBeNull();
    });

    it('completes shield intro and escalates immediately to done when scrolling or pressing Tab during revealing phase', () => {
        matchMediaState.reducedMotion = false;
        vi.useFakeTimers();
        const animateSpy = vi.fn().mockImplementation(() => ({
            cancel: vi.fn(),
            onfinish: null,
        }));
        Object.defineProperty(Element.prototype, 'animate', {
            configurable: true,
            writable: true,
            value: animateSpy,
        });

        try {
            const firstRender = render(
                <StrictMode>
                    <App />
                </StrictMode>,
            );
            const firstShell = firstRender.container.querySelector('.app-shell');
            expect(firstShell).toHaveAttribute('data-intro-phase', 'playing');

            act(() => {
                vi.advanceTimersByTime(2720);
            });
            expect(firstShell).toHaveAttribute('data-intro-phase', 'revealing');

            act(() => {
                vi.advanceTimersByTime(640);
            });
            expect(firstShell).toHaveAttribute('data-intro-phase', 'done');
            firstRender.unmount();

            const wheelSkipRender = render(<App />);
            const wheelShell = wheelSkipRender.container.querySelector('.app-shell');
            act(() => {
                vi.advanceTimersByTime(2700);
            });
            expect(wheelShell).toHaveAttribute('data-intro-phase', 'revealing');

            act(() => {
                window.dispatchEvent(new Event('wheel'));
            });
            expect(wheelShell).toHaveAttribute('data-intro-phase', 'done');
            wheelSkipRender.unmount();

            const tabSkipRender = render(<App />);
            const tabShell = tabSkipRender.container.querySelector('.app-shell');
            act(() => {
                vi.advanceTimersByTime(2700);
            });
            expect(tabShell).toHaveAttribute('data-intro-phase', 'revealing');
            fireEvent.keyDown(window, { key: 'Tab' });
            expect(tabShell).toHaveAttribute('data-intro-phase', 'done');
            tabSkipRender.unmount();
        } finally {
            vi.useRealTimers();
            delete (Element.prototype as unknown as Record<string, unknown>).animate;
        }
    });

    it('guarantees intro reveal on settle race, background tab, and Tab skip while inerting hidden controls', () => {
        matchMediaState.reducedMotion = false;
        vi.useFakeTimers();
        const createdAnimations: Array<{ cancel: ReturnType<typeof vi.fn>; onfinish: (() => void) | null }> = [];
        Object.defineProperty(Element.prototype, 'animate', {
            configurable: true,
            writable: true,
            value: vi.fn().mockImplementation(() => {
                const animation = { cancel: vi.fn(), onfinish: null as (() => void) | null };
                createdAnimations.push(animation);
                return animation;
            }),
        });

        try {
            const { container, unmount } = render(<App />);
            const shell = container.querySelector('.app-shell');
            expect(shell).toHaveAttribute('data-intro-phase', 'playing');
            expect(container.querySelector('header.topbar')).toHaveAttribute('inert');
            expect(container.querySelector('.hero-scroll-button')).toHaveAttribute('inert');
            expect(container.querySelector('.landing-content')).toHaveAttribute('inert');
            expect(container.querySelector('.landing-bottom')).toHaveAttribute('inert');

            const glideAnimation = createdAnimations.find((animation) => typeof animation.onfinish === 'function');
            expect(glideAnimation).toBeDefined();

            act(() => {
                glideAnimation!.onfinish!();
            });
            expect(shell).toHaveAttribute('data-intro-phase', 'revealing');
            expect(container.querySelector('header.topbar')).not.toHaveAttribute('inert');

            act(() => {
                vi.advanceTimersByTime(650);
            });
            expect(shell).toHaveAttribute('data-intro-phase', 'done');
            unmount();

            Object.defineProperty(document, 'hidden', { configurable: true, value: true });
            const hiddenMount = render(<App />);
            expect(hiddenMount.container.querySelector('.app-shell')).toHaveAttribute('data-intro-phase', 'done');
            hiddenMount.unmount();
            Object.defineProperty(document, 'hidden', { configurable: true, value: false });

            const tabMount = render(<App />);
            expect(tabMount.container.querySelector('.app-shell')).toHaveAttribute('data-intro-phase', 'playing');
            fireEvent.keyDown(window, { key: 'Tab' });
            expect(tabMount.container.querySelector('.app-shell')).toHaveAttribute('data-intro-phase', 'done');
            tabMount.unmount();
        } finally {
            vi.useRealTimers();
            delete (Element.prototype as unknown as Record<string, unknown>).animate;
        }
    });

    it('restores Hero content opacity when jumping back to top or enabling reduced motion after scrolling past Hero', () => {
        matchMediaState.reducedMotion = false;
        const animationFrameCallbacks: FrameRequestCallback[] = [];
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                animationFrameCallbacks.push(callback);
                return animationFrameCallbacks.length;
            }),
        );
        vi.stubGlobal('cancelAnimationFrame', vi.fn());

        const setScrollY = (value: number) => {
            Object.defineProperty(window, 'scrollY', { configurable: true, value });
            window.dispatchEvent(new Event('scroll'));
            while (animationFrameCallbacks.length > 0) {
                animationFrameCallbacks.shift()?.(performance.now());
            }
        };

        const { container } = render(<App />);
        const heroSection = container.querySelector<HTMLElement>('.hero-section')!;
        const heroContent = container.querySelector<HTMLElement>('.hero-content')!;
        const heroScrollButton = container.querySelector<HTMLElement>('.hero-scroll-button')!;
        const heroBackdrop = container.querySelector<HTMLElement>('.hero-backdrop')!;
        Object.defineProperty(heroSection, 'offsetHeight', { configurable: true, value: 800 });

        setScrollY(920);
        expect(heroContent.style.opacity).toBe('0');
        expect(heroScrollButton.style.opacity).toBe('0');
        expect(heroBackdrop.style.opacity).toBe('0.06');

        setScrollY(0);
        expect(heroContent.style.opacity).toBe('');
        expect(heroContent.style.transform).toBe('');
        expect(heroScrollButton.style.opacity).toBe('');
        expect(heroBackdrop.style.opacity).toBe('');

        setScrollY(920);
        expect(heroContent.style.opacity).toBe('0');

        matchMediaState.reducedMotion = true;
        act(() => {
            matchMediaState.dispatchChange('prefers-reduced-motion', true);
        });
        expect(heroContent.style.opacity).toBe('');
        expect(heroBackdrop.style.opacity).toBe('');
    });

    it('moves focus to showcase on skip link, toggles and dismisses disabled download tooltips, and syncs ?lang= URL param', async () => {
        window.history.replaceState(null, '', '/?lang=en');
        const { container } = render(<App />);
        expect(document.documentElement.lang).toBe('en');
        await screen.findByRole('heading', { name: 'Who sees what' });
        await screen.findByRole('contentinfo');

        const skipLink = screen.getByRole('link', { name: 'Skip to main content' });
        const showcase = container.querySelector<HTMLElement>('#showcase')!;
        fireEvent.click(skipLink);
        expect(document.activeElement).toBe(showcase);

        const iosButton = screen.getByRole('button', { name: /Download for\s*iOS/i });
        const iosItem = iosButton.closest('.download-item')!;
        fireEvent.click(iosButton);
        expect(iosItem).toHaveClass('download-item--tooltip-open');
        fireEvent.keyDown(iosButton, { key: 'Escape' });
        expect(iosItem).not.toHaveClass('download-item--tooltip-open');
        expect(iosItem).toHaveClass('download-item--tooltip-dismissed');

        expect(container.querySelector('.footer-shield-banner')).not.toBeInTheDocument();
        const wordmarkButton = screen.getByRole('button', { name: /Kề Bên — toggle binary display mode/ });
        fireEvent.click(wordmarkButton);
        expect(wordmarkButton).toHaveAttribute('aria-pressed', 'true');

        fireEvent.click(screen.getByRole('button', { name: 'VI' }));
        expect(window.location.search).toBe('');
        expect(window.localStorage.getItem('keben_landing_locale')).toBe('vi');
    });

    it('uses smooth scroll fallback on touch devices, defers Lenis until first desktop wheel, and honors initial #hash deep links', async () => {
        matchMediaState.reducedMotion = false;
        matchMediaState.finePointer = false;

        const scrollToSpy = window.scrollTo as ReturnType<typeof vi.fn>;
        const touchRender = render(<App />);
        await screen.findByRole('heading', { name: 'Ai thấy gì' });
        await screen.findByRole('contentinfo');

        fireEvent.click(screen.getByRole('button', { name: 'Cuộn xuống' }));
        expect(scrollToSpy).toHaveBeenCalledWith(expect.objectContaining({ behavior: 'smooth' }));
        scrollToSpy.mockClear();

        fireEvent.click(screen.getByRole('button', { name: 'Về đầu trang' }));
        expect(scrollToSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });
        expect(lenisMockState.constructorSpy).not.toHaveBeenCalled();
        touchRender.unmount();

        matchMediaState.finePointer = true;
        scrollToSpy.mockClear();
        const desktopRender = render(<App />);
        expect(lenisMockState.constructorSpy).not.toHaveBeenCalled();

        act(() => {
            window.dispatchEvent(new Event('wheel'));
        });
        await waitFor(() => {
            expect(lenisMockState.constructorSpy).toHaveBeenCalledTimes(1);
        });
        desktopRender.unmount();

        matchMediaState.finePointer = false;
        scrollToSpy.mockClear();
        window.history.replaceState(null, '', '/#faq');
        const hashRender = render(<App />);
        expect(hashRender.container.querySelector('.app-shell')).toHaveAttribute('data-intro-phase', 'done');
        expect(hashRender.container.querySelector('.landing-content')).not.toHaveAttribute('inert');

        await waitFor(() => {
            expect(scrollToSpy).toHaveBeenCalledWith(expect.objectContaining({ behavior: 'auto' }));
        });
        scrollToSpy.mockClear();

        window.history.replaceState(null, '', '/#lanes');
        act(() => {
            window.dispatchEvent(new HashChangeEvent('hashchange'));
        });
        expect(scrollToSpy).toHaveBeenCalledWith(expect.objectContaining({ behavior: 'smooth' }));
        hashRender.unmount();
    });

    it('recovers from rejected autoplay without leaking decoder, supports reduced-motion play, recovers from media error, and retains manual replay at low visibility', async () => {
        matchMediaState.reducedMotion = true;
        const loadSpy = HTMLMediaElement.prototype.load as ReturnType<typeof vi.fn>;

        const reducedRender = render(
            <ShowcaseVideo src="/media/ios-intro.mp4" poster="/media/ios-intro-poster.webp" alt="Mobile demo" />,
        );
        const reducedVideo = reducedRender.container.querySelector('video')!;
        const reducedPlayButton = screen.getByRole('button', { name: 'Phát video minh họa' });
        expect(reducedVideo.getAttribute('src')).toBeNull();
        fireEvent.click(reducedPlayButton);
        expect(reducedVideo.getAttribute('src')).toBe('/media/ios-intro.mp4');
        reducedRender.unmount();

        matchMediaState.reducedMotion = false;
        type ObserverRecord = {
            callback: IntersectionObserverCallback;
            options?: IntersectionObserverInit;
        };
        const observers: ObserverRecord[] = [];
        class ControlledIntersectionObserver {
            private record: ObserverRecord;
            constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
                this.record = { callback, options };
                observers.push(this.record);
            }
            observe() {}
            unobserve() {}
            disconnect() {}
        }
        vi.stubGlobal('IntersectionObserver', ControlledIntersectionObserver);

        const playMock = vi.fn().mockRejectedValueOnce(new Error('Autoplay blocked')).mockResolvedValue(undefined);
        Object.defineProperty(HTMLMediaElement.prototype, 'play', {
            configurable: true,
            writable: true,
            value: playMock,
        });

        const { container } = render(
            <ShowcaseVideo src="/media/ios-intro.mp4" poster="/media/ios-intro-poster.webp" alt="Mobile demo" />,
        );
        const video = container.querySelector('video')!;
        const posterObserver = observers.find((record) => record.options?.rootMargin === '220px 0px')!;
        const playObserver = observers.find(
            (record) => record.options?.rootMargin === '0px' && Array.isArray(record.options?.threshold),
        )!;

        act(() => {
            posterObserver.callback(
                [{ target: container.querySelector('.showcase-video-container')!, isIntersecting: true } as unknown as IntersectionObserverEntry],
                {} as IntersectionObserver,
            );
            playObserver.callback(
                [{ target: video, isIntersecting: true, intersectionRatio: 0.75 } as unknown as IntersectionObserverEntry],
                {} as IntersectionObserver,
            );
        });
        await act(async () => {
            await Promise.resolve();
        });

        expect(video.getAttribute('src')).toBeNull();
        const playButton = screen.getByRole('button', { name: 'Phát video minh họa' });
        expect(playButton).toBeInTheDocument();

        Object.defineProperty(document, 'hidden', { configurable: true, value: true });
        act(() => {
            document.dispatchEvent(new Event('visibilitychange'));
        });
        expect(container.querySelector('.showcase-video-poster')).toBeInTheDocument();
        Object.defineProperty(document, 'hidden', { configurable: true, value: false });

        await act(async () => {
            fireEvent.click(playButton);
            await Promise.resolve();
        });
        expect(video.getAttribute('src')).toBe('/media/ios-intro.mp4');

        loadSpy.mockClear();
        act(() => {
            fireEvent(video, new Event('error'));
        });
        expect(video.getAttribute('src')).toBeNull();
        const retryPlayButton = screen.getByRole('button', { name: 'Phát video minh họa' });
        await act(async () => {
            fireEvent.click(retryPlayButton);
            await Promise.resolve();
        });
        expect(video.getAttribute('src')).toBe('/media/ios-intro.mp4');
        expect(loadSpy).toHaveBeenCalled();

        act(() => {
            fireEvent(video, new Event('ended'));
        });
        const replayButton = screen.getByRole('button', { name: 'Xem lại video minh họa' });

        vi.useFakeTimers();
        try {
            await act(async () => {
                fireEvent.click(replayButton);
                await Promise.resolve();
            });
            act(() => {
                playObserver.callback(
                    [{ target: video, isIntersecting: true, intersectionRatio: 0.05 } as unknown as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
                vi.advanceTimersByTime(600);
            });
            expect(video.getAttribute('src')).toBe('/media/ios-intro.mp4');
        } finally {
            vi.useRealTimers();
        }
    });

    it('defers AsciiBackdrop WebGL2 when paused or offscreen, cleans up mid-compile reduced-motion toggle and dispose, and uses textureLod', () => {
        matchMediaState.reducedMotion = false;
        const animationFrameCallbacks: FrameRequestCallback[] = [];
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                animationFrameCallbacks.push(callback);
                return animationFrameCallbacks.length;
            }),
        );
        vi.stubGlobal('cancelAnimationFrame', vi.fn());
        vi.stubGlobal('WebGL2RenderingContext', function MockWebGL2() {});

        type ObserverCallback = IntersectionObserverCallback;
        const ioCallbacks: ObserverCallback[] = [];
        class ControlledIntersectionObserver {
            constructor(callback: IntersectionObserverCallback) {
                ioCallbacks.push(callback);
            }
            observe() {}
            unobserve() {}
            disconnect() {}
        }
        vi.stubGlobal('IntersectionObserver', ControlledIntersectionObserver);

        const fixture = createMockWebGL2Fixture();
        const mock2dContext = {
            font: '',
            textAlign: 'center',
            textBaseline: 'middle',
            fillStyle: '#000',
            fillRect: vi.fn(),
            fillText: vi.fn(),
            getImageData: vi.fn(() => ({ data: new Uint8ClampedArray(64 * 64 * 4) })),
        };
        const getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation((kind: string) => {
            if (kind === 'webgl2') {
                return fixture.mockGl as unknown as WebGL2RenderingContext;
            }
            if (kind === '2d') {
                return mock2dContext as unknown as CanvasRenderingContext2D;
            }
            return null;
        });

        try {
            Object.defineProperty(window, 'scrollY', { configurable: true, value: 1200 });
            const offscreenRender = render(<AsciiBackdrop paused={false} />);
            expect(getContextSpy).not.toHaveBeenCalled();

            act(() => {
                ioCallbacks[ioCallbacks.length - 1]?.(
                    [{ isIntersecting: true } as unknown as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
            });
            expect(getContextSpy).toHaveBeenCalledTimes(1);

            matchMediaState.reducedMotion = true;
            act(() => {
                matchMediaState.dispatchChange('prefers-reduced-motion', true);
            });
            expect(fixture.deleteProgramSpy).toHaveBeenCalledTimes(3);
            expect(fixture.deleteFramebufferSpy).toHaveBeenCalledTimes(2);
            expect(fixture.deleteVertexArraySpy).toHaveBeenCalledTimes(1);
            expect(offscreenRender.container.querySelector<HTMLElement>('.ascii-backdrop-container')!.dataset.fallback).toBe('true');
            offscreenRender.unmount();

            matchMediaState.reducedMotion = false;
            Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
            getContextSpy.mockClear();
            fixture.deleteProgramSpy.mockClear();
            fixture.deleteFramebufferSpy.mockClear();
            fixture.deleteVertexArraySpy.mockClear();
            fixture.shaderSourceSpy.mockClear();
            fixture.drawArraysSpy.mockClear();
            fixture.setProgramsComplete(false);
            animationFrameCallbacks.length = 0;

            const { container, rerender, unmount } = render(<AsciiBackdrop paused />);
            const wrapper = container.querySelector<HTMLElement>('.ascii-backdrop-container')!;
            const canvas = container.querySelector<HTMLCanvasElement>('canvas')!;
            expect(getContextSpy).not.toHaveBeenCalled();
            expect(wrapper.dataset.fallback).toBe('true');

            rerender(<AsciiBackdrop paused={false} />);
            expect(getContextSpy).toHaveBeenCalledTimes(1);
            expect(wrapper.dataset.fallback).toBe('true');

            const shaderSources = fixture.shaderSourceSpy.mock.calls.map((call) => String(call[1]));
            expect(shaderSources.some((source) => source.includes('textureLod('))).toBe(true);
            expect(shaderSources.some((source) => source.includes('textureGrad('))).toBe(false);
            expect(shaderSources.some((source) => source.includes('highp float time = uTime;'))).toBe(true);
            expect(shaderSources.some((source) => source.includes('highp float frame = floor(uGlyphTime * 10.0);'))).toBe(true);

            act(() => {
                animationFrameCallbacks.shift()?.(16);
            });
            expect(fixture.drawArraysSpy).not.toHaveBeenCalled();
            expect(wrapper.dataset.fallback).toBe('true');

            fixture.setProgramsComplete(true);
            act(() => {
                animationFrameCallbacks.shift()?.(60);
            });
            expect(fixture.drawArraysSpy).toHaveBeenCalled();
            expect(wrapper.dataset.fallback).toBeUndefined();
            expect(canvas).toHaveClass('ascii-backdrop-canvas--visible');

            fixture.setContextLost(true);
            const lostEvent = new Event('webglcontextlost', { cancelable: true });
            act(() => {
                canvas.dispatchEvent(lostEvent);
            });
            expect(lostEvent.defaultPrevented).toBe(true);
            expect(wrapper.dataset.fallback).toBe('true');

            fixture.setContextLost(false);
            fixture.setProgramsComplete(false);
            act(() => {
                canvas.dispatchEvent(new Event('webglcontextrestored'));
            });
            expect(wrapper.dataset.fallback).toBe('true');

            fixture.setProgramsComplete(true);
            act(() => {
                animationFrameCallbacks.shift()?.(120);
            });
            expect(wrapper.dataset.fallback).toBeUndefined();

            unmount();
            expect(fixture.deleteProgramSpy).toHaveBeenCalled();
            expect(fixture.deleteFramebufferSpy).toHaveBeenCalled();
            expect(fixture.deleteVertexArraySpy).toHaveBeenCalled();
        } finally {
            getContextSpy.mockRestore();
        }
    });

    it('completes FooterWordmark scroll reveal, clears inline transform, and preserves glyph fill spans through binary scramble', () => {
        matchMediaState.reducedMotion = false;
        let wordmarkObserverCallback: IntersectionObserverCallback | null = null;
        class ControlledIntersectionObserver {
            constructor(callback: IntersectionObserverCallback) {
                wordmarkObserverCallback = callback;
            }
            observe() {}
            unobserve() {}
            disconnect() {}
        }
        vi.stubGlobal('IntersectionObserver', ControlledIntersectionObserver);
        Object.defineProperty(window, 'innerHeight', { configurable: true, value: 900 });

        const animationFrameCallbacks: FrameRequestCallback[] = [];
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                animationFrameCallbacks.push(callback);
                return animationFrameCallbacks.length;
            }),
        );
        vi.stubGlobal('cancelAnimationFrame', vi.fn());
        const performanceNowSpy = vi.spyOn(performance, 'now').mockReturnValue(1000);

        try {
            const { container } = render(
                <FooterWordmark
                    ariaLabel="Kề Bên — chuyển chế độ hiển thị nhị phân"
                    binaryCaption="01001011 01000010 · Kề Bên"
                />,
            );
            const wordmarkWrap = container.querySelector<HTMLElement>('[data-footer-wordmark]')!;
            vi.spyOn(wordmarkWrap, 'getBoundingClientRect').mockReturnValue({
                top: 591,
                bottom: 878,
                left: 0,
                right: 1440,
                width: 1440,
                height: 287,
                x: 0,
                y: 591,
                toJSON: () => ({}),
            });

            act(() => {
                wordmarkObserverCallback?.(
                    [{ target: wordmarkWrap, isIntersecting: true } as unknown as IntersectionObserverEntry],
                    {} as IntersectionObserver,
                );
            });

            expect(wordmarkWrap.style.transform).toBe('');
            expect(wordmarkWrap.style.opacity).toBe('');

            const trigger = container.querySelector<HTMLButtonElement>('.footer-wordmark-trigger')!;
            fireEvent.click(trigger);

            act(() => {
                animationFrameCallbacks.shift()?.(1060);
            });
            const duringScramble = Array.from(container.querySelectorAll('.footer-glyph-fill')).map(
                (node) => node.textContent,
            );
            expect(duringScramble).toHaveLength(5);
            expect(duringScramble.some((text) => text === '0' || text === '1')).toBe(true);

            act(() => {
                animationFrameCallbacks.shift()?.(1500);
            });
            const afterScramble = Array.from(container.querySelectorAll('.footer-glyph-fill')).map(
                (node) => node.textContent,
            );
            expect(afterScramble).toEqual(['K', 'ề', 'B', 'ê', 'n']);
        } finally {
            performanceNowSpy.mockRestore();
            vi.unstubAllGlobals();
        }
    });

    it('keeps AsciiBackdrop shaders across quick tab switches, suspends after grace period, and never caches blank 2D atlases', () => {
        matchMediaState.reducedMotion = false;
        vi.useFakeTimers();
        const animationFrameCallbacks: FrameRequestCallback[] = [];
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                animationFrameCallbacks.push(callback);
                return animationFrameCallbacks.length;
            }),
        );
        vi.stubGlobal('cancelAnimationFrame', vi.fn());
        vi.stubGlobal('WebGL2RenderingContext', function MockWebGL2() {});

        const fixture = createMockWebGL2Fixture();
        fixture.setProgramsComplete(true);
        let allow2dContext = false;
        const mock2dContext = {
            font: '',
            textAlign: 'center',
            textBaseline: 'middle',
            fillStyle: '#000',
            fillRect: vi.fn(),
            fillText: vi.fn(),
            getImageData: vi.fn(() => ({ data: new Uint8ClampedArray(64 * 64 * 4).fill(200) })),
        };
        const getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation((kind: string) => {
            if (kind === 'webgl2') {
                return fixture.mockGl as unknown as WebGL2RenderingContext;
            }
            if (kind === '2d' && allow2dContext) {
                return mock2dContext as unknown as CanvasRenderingContext2D;
            }
            return null;
        });

        try {
            expect(rasterizeGlyphAtlasBitmap('ab')).toBeNull();
            allow2dContext = true;
            const recoveredAtlas = rasterizeGlyphAtlasBitmap('ab');
            expect(recoveredAtlas).not.toBeNull();
            expect(recoveredAtlas!.count).toBe(2);

            const { container, unmount } = render(<AsciiBackdrop paused={false} />);
            const wrapper = container.querySelector<HTMLElement>('.ascii-backdrop-container')!;
            act(() => {
                animationFrameCallbacks.shift()?.(16);
            });
            expect(wrapper.dataset.fallback).toBeUndefined();
            fixture.deleteProgramSpy.mockClear();

            Object.defineProperty(document, 'hidden', { configurable: true, value: true });
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
                vi.advanceTimersByTime(OFFSCREEN_SUSPEND_MS - 1000);
            });
            expect(fixture.deleteProgramSpy).not.toHaveBeenCalled();
            expect(wrapper.dataset.fallback).toBeUndefined();

            Object.defineProperty(document, 'hidden', { configurable: true, value: false });
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
                vi.advanceTimersByTime(OFFSCREEN_SUSPEND_MS);
            });
            expect(fixture.deleteProgramSpy).not.toHaveBeenCalled();

            Object.defineProperty(document, 'hidden', { configurable: true, value: true });
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
                vi.advanceTimersByTime(OFFSCREEN_SUSPEND_MS);
            });
            expect(fixture.deleteProgramSpy).toHaveBeenCalledTimes(3);
            expect(wrapper.dataset.fallback).toBe('true');

            Object.defineProperty(document, 'hidden', { configurable: true, value: false });
            unmount();
        } finally {
            vi.unstubAllGlobals();
            vi.useRealTimers();
            getContextSpy.mockRestore();
        }
    });

    it('ignores stale video.play() AbortError races, exposes WCAG 2.2.2 Pause/Play + busy controls, and distinct video labels', async () => {
        matchMediaState.reducedMotion = false;
        type ObserverRecord = {
            callback: IntersectionObserverCallback;
            options?: IntersectionObserverInit;
        };
        const observers: ObserverRecord[] = [];
        class ControlledIntersectionObserver {
            private record: ObserverRecord;
            constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
                this.record = { callback, options };
                observers.push(this.record);
            }
            observe() {}
            unobserve() {}
            disconnect() {}
        }
        vi.stubGlobal('IntersectionObserver', ControlledIntersectionObserver);

        let rejectFirstPlay!: (reason?: unknown) => void;
        let resolveSecondPlay!: () => void;
        const firstPlayPromise = new Promise<void>((_resolve, reject) => {
            rejectFirstPlay = reject;
        });
        const secondPlayPromise = new Promise<void>((resolve) => {
            resolveSecondPlay = resolve;
        });
        let playCallIndex = 0;
        const pauseSpy = vi.fn();
        Object.defineProperty(HTMLMediaElement.prototype, 'pause', {
            configurable: true,
            writable: true,
            value: pauseSpy,
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'play', {
            configurable: true,
            writable: true,
            value: vi.fn(() => {
                playCallIndex += 1;
                if (playCallIndex === 1) {
                    return firstPlayPromise;
                }
                if (playCallIndex === 2) {
                    return secondPlayPromise;
                }
                return Promise.resolve();
            }),
        });

        const { container, unmount } = render(
            <ShowcaseVideo
                src="/media/web-student.mp4"
                poster="/media/web-student-poster.webp"
                alt="Student mood demo"
                playLabel="Phát video minh họa: Cảm xúc"
                pauseLabel="Tạm dừng video minh họa: Cảm xúc"
                replayLabel="Xem lại video minh họa: Cảm xúc"
            />,
        );
        const video = container.querySelector('video')!;
        const playObserver = observers.find(
            (record) => record.options?.rootMargin === '0px' && Array.isArray(record.options?.threshold),
        )!;

        act(() => {
            playObserver.callback(
                [{ target: video, isIntersecting: true, intersectionRatio: 0.75 } as unknown as IntersectionObserverEntry],
                {} as IntersectionObserver,
            );
        });
        expect(video.getAttribute('src')).toBe('/media/web-student.mp4');

        Object.defineProperty(document, 'hidden', { configurable: true, value: true });
        act(() => {
            document.dispatchEvent(new Event('visibilitychange'));
        });
        expect(video.getAttribute('src')).toBeNull();

        Object.defineProperty(document, 'hidden', { configurable: true, value: false });
        act(() => {
            document.dispatchEvent(new Event('visibilitychange'));
        });
        expect(video.getAttribute('src')).toBe('/media/web-student.mp4');

        await act(async () => {
            rejectFirstPlay(new DOMException('The play() request was interrupted', 'AbortError'));
            await Promise.resolve();
        });
        expect(video.getAttribute('src')).toBe('/media/web-student.mp4');

        await act(async () => {
            resolveSecondPlay();
            await Promise.resolve();
        });

        const pauseButton = screen.getByRole('button', { name: 'Tạm dừng video minh họa: Cảm xúc' });
        expect(pauseButton).toBeInTheDocument();

        pauseSpy.mockClear();
        fireEvent.click(pauseButton);
        expect(pauseSpy).toHaveBeenCalledTimes(1);
        const resumeButton = screen.getByRole('button', { name: 'Phát video minh họa: Cảm xúc' });
        expect(resumeButton).toBeInTheDocument();

        act(() => {
            playObserver.callback(
                [{ target: video, isIntersecting: true, intersectionRatio: 0.9 } as unknown as IntersectionObserverEntry],
                {} as IntersectionObserver,
            );
        });
        expect(screen.getByRole('button', { name: 'Phát video minh họa: Cảm xúc' })).toBeInTheDocument();

        let resolveThirdPlay!: () => void;
        Object.defineProperty(HTMLMediaElement.prototype, 'play', {
            configurable: true,
            writable: true,
            value: vi.fn(() => new Promise<void>((resolve) => {
                resolveThirdPlay = resolve;
            })),
        });
        fireEvent.click(resumeButton);
        const busyButton = screen.getByRole('button', { name: 'Phát video minh họa: Cảm xúc' });
        expect(busyButton).toHaveAttribute('aria-busy', 'true');
        expect(busyButton).toBeDisabled();

        await act(async () => {
            resolveThirdPlay();
            await Promise.resolve();
        });
        expect(screen.getByRole('button', { name: 'Tạm dừng video minh họa: Cảm xúc' })).toBeInTheDocument();
        unmount();

        matchMediaState.reducedMotion = true;
        render(<App />);
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Phát video minh họa: Kín đáo trên điện thoại' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Phát video minh họa: Cảm xúc và AI đồng hành' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Phát video minh họa: Báo cáo ẩn danh' })).toBeInTheDocument();
    });

    it('handles malformed hash percent-encoding without throwing and retries/defers Lenis safely across momentum and transient fetch failures', async () => {
        matchMediaState.reducedMotion = true;
        window.history.replaceState(null, '', '/#%E0%A4%A');
        const malformedRender = render(<App />);
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(() => {
            window.dispatchEvent(new HashChangeEvent('hashchange'));
        }).not.toThrow();
        malformedRender.unmount();

        matchMediaState.reducedMotion = false;
        matchMediaState.finePointer = true;

        let loaderAttempts = 0;
        const retryLoader: LenisModuleLoader = vi.fn(async () => {
            loaderAttempts += 1;
            if (loaderAttempts <= 2) {
                throw new Error('transient network failure');
            }
            return { default: lenisMockState.constructorSpy as unknown as typeof import('lenis').default };
        });

        function SmoothScrollHarness({ loader }: { loader: LenisModuleLoader }) {
            useSmoothScroll(loader);
            return null;
        }

        const retryRender = render(<SmoothScrollHarness loader={retryLoader} />);
        act(() => {
            window.dispatchEvent(new Event('wheel'));
        });
        await waitFor(() => expect(loaderAttempts).toBe(1));
        expect(lenisMockState.constructorSpy).not.toHaveBeenCalled();

        act(() => {
            window.dispatchEvent(new Event('wheel'));
        });
        await waitFor(() => expect(loaderAttempts).toBe(2));
        expect(lenisMockState.constructorSpy).not.toHaveBeenCalled();

        act(() => {
            window.dispatchEvent(new Event('scroll'));
            window.dispatchEvent(new Event('wheel'));
        });
        await waitFor(() => expect(loaderAttempts).toBe(3));
        expect(lenisMockState.constructorSpy).not.toHaveBeenCalled();

        act(() => {
            window.dispatchEvent(new Event('scrollend'));
        });
        expect(lenisMockState.constructorSpy).toHaveBeenCalledTimes(1);
        retryRender.unmount();

        let permanentAttempts = 0;
        const alwaysFailLoader: LenisModuleLoader = vi.fn(async () => {
            permanentAttempts += 1;
            throw new Error('offline');
        });
        const capRender = render(<SmoothScrollHarness loader={alwaysFailLoader} />);
        for (let attempt = 1; attempt <= 5; attempt += 1) {
            act(() => {
                window.dispatchEvent(new Event('wheel'));
            });
            await act(async () => {
                await Promise.resolve();
            });
        }
        expect(permanentAttempts).toBe(3);
        capRender.unmount();
    });

    it('seeks workflow video to selected chapter timestamp and updates active step state', async () => {
        const { container } = render(<App />);

        expect(await screen.findByRole('heading', { name: 'Sau khi gửi báo cáo' })).toBeInTheDocument();

        const workflowVideo = container.querySelector<HTMLVideoElement>(
            '#workflow video[data-media-src="/media/web-workflow.mp4"]',
        );
        expect(workflowVideo).not.toBeNull();
        Object.defineProperty(workflowVideo!, 'duration', { configurable: true, value: 18 });

        const step1Button = screen.getByRole('button', { name: /Nhận mã vụ việc/i });
        const step3Button = screen.getByRole('button', { name: /Xác minh và phối hợp/i });
        expect(step1Button).toHaveAttribute('aria-current', 'step');
        expect(step3Button).not.toHaveAttribute('aria-current');

        fireEvent.click(step3Button);

        expect(step3Button).toHaveAttribute('aria-current', 'step');
        expect(step1Button).not.toHaveAttribute('aria-current');
        expect(workflowVideo!.getAttribute('src')).toBe('/media/web-workflow.mp4');

        fireEvent(workflowVideo!, new Event('loadedmetadata'));
        expect(workflowVideo!.currentTime).toBe(9);

        const faqButton = screen.getByRole('button', {
            name: 'Em chỉ chứng kiến bạn bị bắt nạt thì có báo được không?',
        });
        const faqPanel = document.getElementById(faqButton.getAttribute('aria-controls') ?? '');
        expect(faqButton).toHaveAttribute('aria-expanded', 'false');
        expect(faqPanel).toHaveAttribute('inert');

        fireEvent.click(faqButton);
        expect(faqButton).toHaveAttribute('aria-expanded', 'true');
        expect(faqPanel).not.toHaveAttribute('inert');

        fireEvent.click(faqButton);
        expect(faqButton).toHaveAttribute('aria-expanded', 'false');
        expect(faqPanel).toHaveAttribute('inert');
    });

    it('routes to separate Devlogs page with Lenis, interactive icon grid, locale switching, and releases home media', async () => {
        matchMediaState.reducedMotion = false;
        matchMediaState.finePointer = true;

        let nextFrameId = 1;
        const pendingFrames = new Map<number, FrameRequestCallback>();
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                const frameId = nextFrameId++;
                pendingFrames.set(frameId, callback);
                return frameId;
            }),
        );
        vi.stubGlobal(
            'cancelAnimationFrame',
            vi.fn((frameId: number) => {
                pendingFrames.delete(frameId);
            }),
        );
        const flushFrames = (timestamp: number) => {
            const batch = Array.from(pendingFrames.entries());
            pendingFrames.clear();
            for (const [, callback] of batch) {
                callback(timestamp);
            }
        };

        const { container } = render(<App />);
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(container.querySelectorAll('video')).toHaveLength(4);

        const devlogsLink = screen.getByRole('link', { name: 'Devlogs' });
        fireEvent.click(devlogsLink);
        act(() => {
            flushFrames(100);
            flushFrames(100 + ROUTE_TRANSITION_CHARGE_MS);
            flushFrames(100 + ROUTE_TRANSITION_TOTAL_MS + 16);
        });

        expect(
            await screen.findByRole('heading', { level: 1, name: 'Devlogs' }, { timeout: 4500 }),
        ).toBeInTheDocument();
        expect(window.location.pathname).toBe('/devlogs');
        expect(document.title).toBe('Devlogs · Kề Bên');
        expect(container.querySelectorAll('video')).toHaveLength(0);
        expect(container.querySelector('.hero-backdrop')).not.toBeInTheDocument();
        expect(container.querySelector('.devlogs-index')).not.toBeInTheDocument();
        expect(container.querySelector('.icon-canvas-card')).not.toBeInTheDocument();
        expect(container.querySelector('.icon-spec-panel')).not.toBeInTheDocument();
        expect(container.querySelector('.icon-variants-card')).not.toBeInTheDocument();
        expect(container.querySelector('.icon-scales-card')).not.toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Vì sao bọn mình làm Kề Bên' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Quy trình thiết kế icon ứng dụng' })).toBeInTheDocument();

        const gridTab = screen.getByRole('tab', { name: /Lưới & khung/i });
        const finalTab = screen.getByRole('tab', { name: /Hoàn thiện/i });
        expect(finalTab).toHaveAttribute('aria-selected', 'true');
        const gridToggle = screen.getByRole('button', { name: 'Hiện lưới' });
        expect(gridToggle).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(gridToggle);
        expect(gridToggle).toHaveAttribute('aria-pressed', 'false');

        fireEvent.click(gridTab);
        expect(gridTab).toHaveAttribute('aria-selected', 'true');

        act(() => {
            window.dispatchEvent(new Event('wheel'));
        });
        await waitFor(() => {
            expect(lenisMockState.constructorSpy).toHaveBeenCalledTimes(1);
        });

        fireEvent.click(screen.getByRole('button', { name: 'EN' }));
        expect(await screen.findByRole('heading', { name: 'Why we built Kề Bên' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Designing the app icon' })).toBeInTheDocument();

        fireEvent.click(screen.getByRole('link', { name: 'Back to home' }));
        act(() => {
            flushFrames(5000);
            flushFrames(5000 + ROUTE_TRANSITION_CHARGE_MS);
            flushFrames(5000 + ROUTE_TRANSITION_TOTAL_MS + 16);
        });
        expect(
            await screen.findByRole('heading', { name: 'Who sees what' }, { timeout: 4500 }),
        ).toBeInTheDocument();
        expect(window.location.pathname).toBe('/');
    }, 15000);

    it('plays full-screen tremor transition in both directions and bypasses it under reduced motion', async () => {
        matchMediaState.reducedMotion = false;
        let nextFrameId = 1;
        const pendingFrames = new Map<number, FrameRequestCallback>();
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                const frameId = nextFrameId++;
                pendingFrames.set(frameId, callback);
                return frameId;
            }),
        );
        vi.stubGlobal(
            'cancelAnimationFrame',
            vi.fn((frameId: number) => {
                pendingFrames.delete(frameId);
            }),
        );

        const flushAnimationFrames = (timestamp: number) => {
            const batch = Array.from(pendingFrames.entries());
            pendingFrames.clear();
            for (const [, callback] of batch) {
                callback(timestamp);
            }
        };

        const { container } = render(<App />);
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();

        const header = container.querySelector<HTMLElement>('header.topbar')!;
        const stage = container.querySelector<HTMLElement>('.app-route-stage')!;
        const overlay = container.querySelector<HTMLElement>('.route-switch-overlay')!;
        expect(container.querySelector('.route-switch-ring')).not.toBeInTheDocument();
        expect(ROUTE_TRANSITION_TOTAL_MS).toBe(3000);

        fireEvent.click(screen.getByRole('link', { name: 'Devlogs' }));
        expect(overlay).toHaveClass('route-switch-overlay--active');
        expect(window.location.pathname).toBe('/');

        act(() => {
            flushAnimationFrames(100);
            flushAnimationFrames(100 + 1850);
        });
        expect(header.style.transform).toContain('translate3d(');
        expect(stage.style.transform).toContain('translate3d(');
        expect(stage.style.transform).toContain('rotate(');
        expect(window.location.pathname).toBe('/');

        act(() => {
            flushAnimationFrames(100 + ROUTE_TRANSITION_CHARGE_MS);
        });
        expect(window.location.pathname).toBe('/devlogs');
        expect(await screen.findByRole('heading', { level: 1, name: 'Devlogs' })).toBeInTheDocument();

        act(() => {
            flushAnimationFrames(100 + ROUTE_TRANSITION_TOTAL_MS + 16);
        });
        expect(overlay).not.toHaveClass('route-switch-overlay--active');
        expect(header.style.transform).toBe('');
        expect(stage.style.transform).toBe('');

        fireEvent.click(screen.getByRole('link', { name: 'Kề Bên, về trang chủ' }));
        expect(overlay).toHaveClass('route-switch-overlay--active');
        expect(window.location.pathname).toBe('/devlogs');

        act(() => {
            flushAnimationFrames(5000);
            flushAnimationFrames(5000 + 1850);
        });
        expect(header.style.transform).toContain('translate3d(');
        expect(stage.style.transform).toContain('translate3d(');

        act(() => {
            flushAnimationFrames(5000 + ROUTE_TRANSITION_CHARGE_MS);
        });
        expect(window.location.pathname).toBe('/');
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();

        act(() => {
            flushAnimationFrames(5000 + ROUTE_TRANSITION_TOTAL_MS + 16);
        });
        expect(overlay).not.toHaveClass('route-switch-overlay--active');
        expect(header.style.transform).toBe('');
        expect(stage.style.transform).toBe('');

        matchMediaState.reducedMotion = true;
        fireEvent.click(screen.getByRole('link', { name: 'Devlogs' }));
        expect(window.location.pathname).toBe('/devlogs');
        expect(overlay).not.toHaveClass('route-switch-overlay--active');
        expect(header.style.transform).toBe('');
        expect(stage.style.transform).toBe('');
    });

    it('maintains newest-first O(1) ring order and lifetime eviction in PointerSamplePool', () => {
        const pool = createPointerSamplePool(3);
        const gpuBuffer = new Float32Array(12);

        pushPointerSampleFront(pool, 1, 10);
        pushPointerSampleFront(pool, 2, 20);
        pushPointerSampleFront(pool, 3, 30);
        pushPointerSampleFront(pool, 4, 40);

        expect(pool.count).toBe(3);
        expect(getPointerHeadX(pool)).toBe(4);

        advancePointerSamples(pool, gpuBuffer, 0.2, 0.5, false);
        expect(pool.count).toBe(3);
        expect([gpuBuffer[0], gpuBuffer[4], gpuBuffer[8]]).toEqual([4, 3, 2]);

        pushPointerSampleFront(pool, 5, 50);
        advancePointerSamples(pool, gpuBuffer, 0.4, 0.5, false);
        expect(pool.count).toBe(1);
        expect(gpuBuffer[0]).toBe(5);
    });
});
