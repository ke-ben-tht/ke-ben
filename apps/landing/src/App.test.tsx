import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import '@testing-library/jest-dom/vitest';

const matchMediaState = vi.hoisted(() => {
    const state = { reducedMotion: true };
    if (typeof window !== 'undefined') {
        Object.defineProperty(window, 'matchMedia', {
            writable: true,
            value: vi.fn().mockImplementation((query: string) => ({
                matches: query.includes('prefers-reduced-motion') ? state.reducedMotion : false,
                media: query,
                onchange: null,
                addListener: vi.fn(),
                removeListener: vi.fn(),
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                dispatchEvent: vi.fn(),
            })),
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
            value: vi.fn().mockResolvedValue(undefined),
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'pause', {
            configurable: true,
            value: vi.fn(),
        });
        Object.defineProperty(HTMLMediaElement.prototype, 'load', {
            configurable: true,
            value: vi.fn(),
        });
    }
    return state;
});

import { App } from './App';

describe('Kề Bên Landing Page', () => {
    beforeEach(() => {
        matchMediaState.reducedMotion = true;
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

    it('renders Scene 1 binary backdrop, minimalist topbar, and switches between VI and EN', () => {
        const { container } = render(<App />);

        expect(container.querySelector('.hero-binary-backdrop .gradient-ascii-container')).toBeInTheDocument();
        expect(container.querySelector('header nav')).not.toBeInTheDocument();
        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Không ai phải đối mặt một mình.');
        expect(document.documentElement.lang).toBe('vi');

        fireEvent.click(screen.getByRole('button', { name: 'EN' }));

        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('No student should face it alone.');
        expect(document.documentElement.lang).toBe('en');
        expect(document.title).toContain('Kề Bên');
        expect(window.localStorage.getItem('keben_landing_locale')).toBe('en');

        fireEvent.click(screen.getByRole('button', { name: 'VI' }));
        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Không ai phải đối mặt một mình.');
        expect(document.documentElement.lang).toBe('vi');
    });

    it('renders high-FPS student media loops, interactive footer easter eggs, and zero download links', () => {
        const { container } = render(<App />);

        const sources = Array.from(container.querySelectorAll('video')).map((node) =>
            node.getAttribute('data-media-src'),
        );
        expect(sources).toEqual([
            '/media/ios-intro.mp4',
            '/media/web-student.mp4',
            '/media/web-report.mp4',
        ]);

        expect(screen.getByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Sau khi gửi báo cáo' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Giới hạn nói rõ từ đầu' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Câu hỏi thường gặp' })).toBeInTheDocument();
        expect(screen.getByText('Làn Đỏ')).toBeInTheDocument();
        expect(screen.getByText('Làn Cam')).toBeInTheDocument();
        expect(screen.getByText('Làn Vàng')).toBeInTheDocument();
        expect(screen.getByText('Làn Xanh')).toBeInTheDocument();

        const iosBtn = screen.getByRole('button', { name: /Tải cho\s*iOS/i });
        const androidBtn = screen.getByRole('button', { name: /Tải cho\s*Android/i });
        const webBtn = screen.getByRole('button', { name: /Mở trên\s*Web/i });
        expect(iosBtn).toHaveAttribute('aria-disabled', 'true');
        expect(androidBtn).toHaveAttribute('aria-disabled', 'true');
        expect(webBtn).toHaveAttribute('aria-disabled', 'true');
        expect(screen.getAllByRole('tooltip')).toHaveLength(3);
        expect(screen.getAllByText('Ứng dụng vẫn đang trong quá trình hoàn thiện')).toHaveLength(3);

        const footnotesAside = screen.getByRole('complementary', { name: 'Ghi chú và thông tin bổ sung' });
        expect(footnotesAside).toBeInTheDocument();
        expect(footnotesAside.querySelectorAll('.footnotes-symbols .footnote-item')).toHaveLength(4);
        expect(footnotesAside.querySelectorAll('.footnotes-list .footnote-item')).toHaveLength(10);
        expect(footnotesAside).toHaveTextContent(/AES-GCM/);
        expect(footnotesAside).toHaveTextContent(/CC BY 4\.0/);

        fireEvent.click(screen.getByRole('button', { name: 'EN' }));
        expect(screen.getByRole('heading', { name: 'Who sees what' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'What happens after a report' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Clear boundaries from the start' })).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Common questions' })).toBeInTheDocument();
        const englishFootnotes = screen.getByRole('complementary', { name: 'Disclosures and technical notes' });
        expect(englishFootnotes).toBeInTheDocument();
        expect(englishFootnotes.querySelectorAll('.footnotes-list .footnote-item')).toHaveLength(10);
        expect(englishFootnotes).toHaveTextContent(/WebAuthn Passkeys/);
        fireEvent.click(screen.getByRole('button', { name: 'VI' }));

        const wordmarkBtn = screen.getByRole('button', { name: 'Kề Bên' });
        expect(wordmarkBtn).toHaveAttribute('aria-pressed', 'false');
        fireEvent.click(wordmarkBtn);
        fireEvent.click(wordmarkBtn);
        fireEvent.click(wordmarkBtn);
        expect(container.querySelector('.footer-peek--visible')).toBeInTheDocument();
        fireEvent.click(wordmarkBtn);
        fireEvent.click(wordmarkBtn);
        expect(wordmarkBtn).toHaveAttribute('aria-pressed', 'true');
        expect(container.querySelector('.footer-binary-echo--visible')).toBeInTheDocument();

        const facebookLink = screen.getByRole('link', { name: 'Facebook' });
        expect(facebookLink).toHaveAttribute('href', 'https://www.facebook.com/keben.dl/');
        expect(facebookLink).toHaveAttribute('rel', 'noopener noreferrer');
        expect(screen.getByRole('link', { name: 'keben.dl.2026@gmail.com' })).toHaveAttribute(
            'href',
            'mailto:keben.dl.2026@gmail.com',
        );
        expect(screen.getByRole('link', { name: '0866044623' })).toHaveAttribute('href', 'tel:0866044623');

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

    it('materializes topbar frost progressively across scroll instead of snapping at 48px', () => {
        const rafCallbacks: FrameRequestCallback[] = [];
        vi.stubGlobal(
            'requestAnimationFrame',
            vi.fn((callback: FrameRequestCallback) => {
                rafCallbacks.push(callback);
                return rafCallbacks.length;
            }),
        );
        vi.stubGlobal('cancelAnimationFrame', vi.fn());

        const setScrollY = (value: number) => {
            Object.defineProperty(window, 'scrollY', { configurable: true, value });
            window.dispatchEvent(new Event('scroll'));
            while (rafCallbacks.length > 0) {
                const next = rafCallbacks.shift();
                next?.(performance.now());
            }
        };

        try {
            Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
            const { container } = render(<App />);
            const topbar = container.querySelector<HTMLElement>('.topbar');
            expect(topbar).not.toBeNull();
            expect(topbar!.style.getPropertyValue('--topbar-frost')).toBe('0');
            expect(topbar).not.toHaveClass('topbar--scrolled');

            setScrollY(56);
            expect(topbar!.style.getPropertyValue('--topbar-frost')).toBe('0');
            expect(topbar).not.toHaveClass('topbar--scrolled');

            setScrollY(156);
            expect(topbar!.style.getPropertyValue('--topbar-frost')).toBe('0.5');
            expect(topbar).toHaveClass('topbar--scrolled');

            setScrollY(256);
            expect(topbar!.style.getPropertyValue('--topbar-frost')).toBe('1');
            expect(topbar).toHaveClass('topbar--scrolled');

            setScrollY(0);
            expect(topbar!.style.getPropertyValue('--topbar-frost')).toBe('0');
            expect(topbar).not.toHaveClass('topbar--scrolled');
        } finally {
            Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
        }
    });

    it('keeps at most one active video decoder and releases on hidden tab', () => {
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
        const videos = Array.from(container.querySelectorAll('video'));
        expect(videos.every((video) => !video.getAttribute('src') && !video.getAttribute('poster'))).toBe(true);

        const playObservers = observers.filter(
            (record) => record.options?.rootMargin === '0px' && Array.isArray(record.options?.threshold),
        );
        expect(playObservers).toHaveLength(3);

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

    it('plays each showcase video once without looping or replaying after completion', () => {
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

    it('completes shield intro and reveals page cleanly under React StrictMode', () => {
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
            const { container } = render(
                <StrictMode>
                    <App />
                </StrictMode>,
            );
            const shell = container.querySelector('.app-shell');
            expect(shell).toHaveAttribute('data-intro-phase', 'playing');

            act(() => {
                vi.advanceTimersByTime(2500);
            });
            expect(shell).toHaveAttribute('data-intro-phase', 'revealing');

            act(() => {
                vi.advanceTimersByTime(800);
            });
            expect(shell).toHaveAttribute('data-intro-phase', 'done');
        } finally {
            vi.useRealTimers();
            delete (Element.prototype as unknown as Record<string, unknown>).animate;
        }
    });
});
