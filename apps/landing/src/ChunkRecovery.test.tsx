import { createElement, lazy, Suspense, useState, type ComponentType } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '@testing-library/jest-dom/vitest';

const chunkControl = vi.hoisted(() => ({
    failAscii: false,
    failSections: false,
    failFooter: false,
    failSectionsEn: false,
    failFootnotesEn: false,
}));

vi.mock('./components/AsciiBackdrop', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./components/AsciiBackdrop')>();
    const ActualAscii = actual.AsciiBackdrop as unknown as ComponentType<Record<string, unknown>>;
    return {
        AsciiBackdrop: (props: Record<string, unknown>) => {
            if (chunkControl.failAscii) {
                throw new Error('AsciiBackdrop chunk failed');
            }
            return createElement(ActualAscii, props);
        },
    };
});

vi.mock('./components/LandingSections', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./components/LandingSections')>();
    const ActualSections = actual.default as unknown as ComponentType<Record<string, unknown>>;
    return {
        default: (props: Record<string, unknown>) => {
            if (chunkControl.failSections) {
                throw new Error('LandingSections chunk failed');
            }
            return createElement(ActualSections, props);
        },
        LandingSections: actual.LandingSections,
    };
});

vi.mock('./components/LandingFooter', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./components/LandingFooter')>();
    const ActualFooter = actual.default as unknown as ComponentType<Record<string, unknown>>;
    return {
        default: (props: Record<string, unknown>) => {
            if (chunkControl.failFooter) {
                throw new Error('LandingFooter chunk failed');
            }
            return createElement(ActualFooter, props);
        },
        LandingFooter: actual.LandingFooter,
    };
});

vi.mock('./i18n/sections.en', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./i18n/sections.en')>();
    return {
        get default() {
            if (chunkControl.failSectionsEn) {
                throw new Error('sections.en chunk failed');
            }
            return actual.default;
        },
    };
});

vi.mock('./i18n/footnotes.en', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./i18n/footnotes.en')>();
    return {
        get default() {
            if (chunkControl.failFootnotesEn) {
                throw new Error('footnotes.en chunk failed');
            }
            return actual.default;
        },
    };
});

import { App } from './App';
import { ChunkErrorBoundary, ChunkLoadFallback } from './components/ChunkErrorBoundary';
import { resetLocaleLoaderCaches } from './i18n/loaders';

describe('Lazy Chunk Error Boundaries & Locale Bundle Recovery', () => {
    let consoleErrorSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        chunkControl.failAscii = false;
        chunkControl.failSections = false;
        chunkControl.failFooter = false;
        chunkControl.failSectionsEn = false;
        chunkControl.failFootnotesEn = false;
        resetLocaleLoaderCaches();
        window.history.replaceState(null, '', '/');
        Object.defineProperty(document, 'hidden', { configurable: true, value: false });
        Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
        Object.defineProperty(window, 'scrollTo', { writable: true, value: vi.fn() });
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
        Object.defineProperty(window, 'matchMedia', {
            writable: true,
            value: vi.fn().mockImplementation((query: string) => ({
                matches: query.includes('prefers-reduced-motion'),
                media: query,
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
            })),
        });
        const savedPreferences = new Map<string, string>();
        vi.stubGlobal('localStorage', {
            getItem: (key: string) => savedPreferences.get(key) ?? null,
            setItem: (key: string, value: string) => savedPreferences.set(key, value),
            removeItem: (key: string) => savedPreferences.delete(key),
            clear: () => savedPreferences.clear(),
        });
        consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    });

    afterEach(() => {
        cleanup();
        consoleErrorSpy.mockRestore();
        vi.unstubAllGlobals();
    });

    it('catches rejected React.lazy dynamic import promises and retries cleanly', async () => {
        let shouldReject = true;
        const loadComponent = () =>
            shouldReject
                ? Promise.reject(new Error('404 stale chunk'))
                : Promise.resolve({ default: () => <div>Recovered chunk content</div> });

        function Harness() {
            const [LazyTarget, setLazyTarget] = useState(() => lazy(loadComponent));
            return (
                <ChunkErrorBoundary
                    onRetry={() => setLazyTarget(() => lazy(loadComponent))}
                    fallback={(retry) => (
                        <ChunkLoadFallback
                            message="Chunk unavailable"
                            retryLabel="Retry"
                            hotlineLabel="Hotline 111"
                            onRetry={retry}
                        />
                    )}
                >
                    <Suspense fallback={<div>Loading...</div>}>
                        <LazyTarget />
                    </Suspense>
                </ChunkErrorBoundary>
            );
        }

        render(<Harness />);
        expect(await screen.findByRole('alert')).toHaveTextContent('Chunk unavailable');
        expect(screen.getByRole('link', { name: 'Hotline 111' })).toHaveAttribute('href', 'tel:111');

        shouldReject = false;
        fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
        expect(await screen.findByText('Recovered chunk content')).toBeInTheDocument();
    });

    it('keeps Hero intact when AsciiBackdrop chunk fails', async () => {
        Object.defineProperty(window, 'matchMedia', {
            writable: true,
            value: vi.fn().mockImplementation((query: string) => ({
                matches: false,
                media: query,
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
            })),
        });
        Object.defineProperty(window, 'scrollY', { configurable: true, value: 24 });
        chunkControl.failAscii = true;

        const { container } = render(<App />);
        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Không ai phải đối mặt một mình.');
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(container.querySelector('.hero-backdrop .ascii-backdrop-container[data-fallback="true"]')).toBeInTheDocument();
    });

    it('recovers from LandingSections and LandingFooter chunk failures with localized retry and Hotline 111 link', async () => {
        chunkControl.failSections = true;
        chunkControl.failFooter = true;

        render(<App />);
        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Không ai phải đối mặt một mình.');

        await waitFor(() => {
            expect(screen.getAllByRole('alert')).toHaveLength(2);
        });
        const hotlineLinks = screen.getAllByRole('link', { name: /Tổng đài 111/i });
        expect(hotlineLinks.every((link) => link.getAttribute('href') === 'tel:111')).toBe(true);

        chunkControl.failSections = false;
        chunkControl.failFooter = false;

        const retryButtons = screen.getAllByRole('button', { name: 'Thử lại' });
        fireEvent.click(retryButtons[0]);
        fireEvent.click(retryButtons[1]);

        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(await screen.findByRole('contentinfo')).toBeInTheDocument();
    });

    it('handles locale chunk rejections cleanly without mixed-language UI and recovers on retry', async () => {
        render(<App />);
        expect(await screen.findByRole('heading', { name: 'Ai thấy gì' })).toBeInTheDocument();
        expect(await screen.findByRole('contentinfo')).toBeInTheDocument();

        chunkControl.failSectionsEn = true;
        chunkControl.failFootnotesEn = true;

        fireEvent.click(screen.getByRole('button', { name: 'EN' }));

        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('No student should face it alone.');
        await waitFor(() => {
            expect(screen.getAllByRole('alert')).toHaveLength(2);
        });
        expect(screen.queryByRole('heading', { name: 'Ai thấy gì' })).not.toBeInTheDocument();
        expect(screen.getAllByRole('link', { name: /Hotline 111/i })[0]).toHaveAttribute('href', 'tel:111');

        chunkControl.failSectionsEn = false;
        chunkControl.failFootnotesEn = false;

        const retryButtons = screen.getAllByRole('button', { name: 'Try again' });
        fireEvent.click(retryButtons[0]);
        fireEvent.click(retryButtons[1]);

        expect(await screen.findByRole('heading', { name: 'Who sees what' })).toBeInTheDocument();
        expect(await screen.findByRole('complementary', { name: 'Disclosures and technical notes' })).toBeInTheDocument();
    });
});
