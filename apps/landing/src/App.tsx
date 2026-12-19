import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { ChunkErrorBoundary, ChunkLoadFallback } from './components/ChunkErrorBoundary';
import { HeroSection } from './components/HeroSection';
import { TopBar } from './components/TopBar';
import { readPrefersReducedMotion } from './hooks/usePrefersReducedMotion';
import { subscribeScroll, useSmoothScroll } from './hooks/useSmoothScroll';
import { useTheme } from './hooks/useTheme';
import {
    markPreloadErrorObserved,
    prefetchFooterCopy,
    prefetchLocaleBundles,
    prefetchSectionMessages,
    tryReloadAfterPreloadError,
} from './i18n/loaders';
import { useLocale } from './i18n/useLocale';

const INTRO_REVEAL_DURATION_MS = 600;

const loadLandingSections = () => import('./components/LandingSections');
const loadLandingFooter = () => import('./components/LandingFooter');

export type IntroPhase = 'playing' | 'revealing' | 'done';

interface PendingHashNavigation {
    hash: string;
    immediate: boolean;
    focusTarget: boolean;
}

function hasDeepLinkHash(): boolean {
    if (typeof window === 'undefined') {
        return false;
    }
    const hash = window.location.hash;
    return hash.length > 1 && hash !== '#top';
}

function readInitialIntroPhase(): IntroPhase {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return 'done';
    }
    if (typeof document !== 'undefined' && document.hidden) {
        return 'done';
    }
    if (window.scrollY > 12 || hasDeepLinkHash()) {
        return 'done';
    }
    return readPrefersReducedMotion() ? 'done' : 'playing';
}

function decodeHashElementId(rawHash: string): string | null {
    if (!rawHash || rawHash.length <= 1) {
        return null;
    }
    try {
        return decodeURIComponent(rawHash.slice(1));
    } catch {
        return null;
    }
}

export function App() {
    const { locale, messages, setLocale } = useLocale();
    const { isDark, toggleTheme } = useTheme();
    const { scrollToTarget } = useSmoothScroll();
    const [isScrolled, setIsScrolled] = useState(false);
    const [introPhase, setIntroPhase] = useState<IntroPhase>(readInitialIntroPhase);
    const [SectionsComponent, setSectionsComponent] = useState(() => {
        prefetchSectionMessages(locale);
        return lazy(loadLandingSections);
    });
    const [FooterComponent, setFooterComponent] = useState(() => {
        prefetchFooterCopy(locale);
        return lazy(loadLandingFooter);
    });
    const pendingNavigationRef = useRef<PendingHashNavigation | null>(
        hasDeepLinkHash()
            ? { hash: window.location.hash, immediate: true, focusTarget: false }
            : null,
    );

    useEffect(() => {
        prefetchLocaleBundles(locale);
    }, [locale]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const handlePreloadError = () => {
            markPreloadErrorObserved();
        };
        window.addEventListener('vite:preloadError', handlePreloadError);
        return () => window.removeEventListener('vite:preloadError', handlePreloadError);
    }, []);

    const handleRetrySectionsChunk = useCallback(() => {
        if (tryReloadAfterPreloadError()) {
            return;
        }
        prefetchSectionMessages(locale);
        setSectionsComponent(() => lazy(loadLandingSections));
    }, [locale]);

    const handleRetryFooterChunk = useCallback(() => {
        if (tryReloadAfterPreloadError()) {
            return;
        }
        prefetchFooterCopy(locale);
        setFooterComponent(() => lazy(loadLandingFooter));
    }, [locale]);

    useEffect(() => {
        if (introPhase !== 'revealing') {
            return;
        }
        const timerId = window.setTimeout(() => {
            setIntroPhase('done');
        }, INTRO_REVEAL_DURATION_MS);
        return () => window.clearTimeout(timerId);
    }, [introPhase]);

    const handleIntroReveal = useCallback((immediate = false) => {
        setIntroPhase((previousPhase) => {
            if (previousPhase === 'done') {
                return previousPhase;
            }
            return immediate ? 'done' : 'revealing';
        });
    }, []);

    const focusResolvedTarget = useCallback((target: HTMLElement) => {
        if (target.closest('[inert]')) {
            window.requestAnimationFrame(() => {
                target.focus({ preventScroll: true });
            });
            return;
        }
        target.focus({ preventScroll: true });
    }, []);

    const flushPendingNavigation = useCallback(() => {
        const pending = pendingNavigationRef.current;
        if (!pending) {
            return;
        }
        if (pending.hash === '#top') {
            pendingNavigationRef.current = null;
            scrollToTarget(0, { immediate: pending.immediate });
            return;
        }
        const elementId = decodeHashElementId(pending.hash);
        if (!elementId) {
            pendingNavigationRef.current = null;
            return;
        }
        const targetElement = document.getElementById(elementId);
        if (!targetElement) {
            return;
        }
        pendingNavigationRef.current = null;
        scrollToTarget(`#${elementId}`, { immediate: pending.immediate });
        if (pending.focusTarget) {
            focusResolvedTarget(targetElement);
        }
    }, [focusResolvedTarget, scrollToTarget]);

    useEffect(() => {
        flushPendingNavigation();
        const handleHashChange = () => {
            const nextHash = window.location.hash;
            if (!nextHash) {
                return;
            }
            if (nextHash !== '#top') {
                setIntroPhase('done');
            }
            pendingNavigationRef.current = {
                hash: nextHash,
                immediate: false,
                focusTarget: false,
            };
            flushPendingNavigation();
        };
        window.addEventListener('hashchange', handleHashChange);
        return () => window.removeEventListener('hashchange', handleHashChange);
    }, [flushPendingNavigation]);

    useEffect(() => {
        const updateScrolled = (scrollY: number) => {
            if (scrollY > 1) {
                setIntroPhase((previousPhase) => (previousPhase === 'done' ? previousPhase : 'done'));
            }
            const hasScrolled = scrollY > 48;
            setIsScrolled((previousScrolled) => (previousScrolled === hasScrolled ? previousScrolled : hasScrolled));
        };
        updateScrolled(window.scrollY);
        return subscribeScroll(updateScrolled);
    }, []);

    const handleExplore = useCallback(() => {
        if (document.getElementById('showcase')) {
            scrollToTarget('#showcase');
            return;
        }
        pendingNavigationRef.current = {
            hash: '#showcase',
            immediate: false,
            focusTarget: false,
        };
    }, [scrollToTarget]);

    const handleBackToTop = useCallback(() => {
        pendingNavigationRef.current = null;
        scrollToTarget(0);
    }, [scrollToTarget]);

    const isIntroPlaying = introPhase === 'playing';

    return (
        <div className="app-shell" data-intro-phase={introPhase}>
            <a
                href="#showcase"
                className="skip-link"
                onClick={(event) => {
                    event.preventDefault();
                    if (introPhase !== 'done') {
                        handleIntroReveal(true);
                    }
                    const target = document.getElementById('showcase');
                    if (target) {
                        scrollToTarget('#showcase');
                        focusResolvedTarget(target);
                        return;
                    }
                    pendingNavigationRef.current = {
                        hash: '#showcase',
                        immediate: false,
                        focusTarget: true,
                    };
                }}
            >
                {messages.nav.skipToMain}
            </a>

            <TopBar
                locale={locale}
                messages={messages.nav}
                isDark={isDark}
                isIntroPlaying={isIntroPlaying}
                onLocaleChange={setLocale}
                onToggleTheme={toggleTheme}
                onBackToTop={handleBackToTop}
            />

            <main>
                <HeroSection
                    messages={messages.hero}
                    isDark={isDark}
                    isScrolled={isScrolled}
                    introPhase={introPhase}
                    onIntroReveal={handleIntroReveal}
                    onExplore={handleExplore}
                />

                <div className="landing-content" inert={isIntroPlaying || undefined}>
                    <ChunkErrorBoundary
                        onRetry={handleRetrySectionsChunk}
                        fallback={(retry) => (
                            <ChunkLoadFallback
                                message={messages.recovery.sectionsMessage}
                                retryLabel={messages.recovery.retryLabel}
                                hotlineLabel={messages.recovery.hotlineLabel}
                                onRetry={retry}
                            />
                        )}
                    >
                        <Suspense fallback={<div className="landing-sections-fallback" aria-hidden="true" />}>
                            <SectionsComponent
                                locale={locale}
                                onSectionsMounted={flushPendingNavigation}
                            />
                        </Suspense>
                    </ChunkErrorBoundary>
                </div>
            </main>

            <div className="landing-bottom" inert={isIntroPlaying || undefined}>
                <ChunkErrorBoundary
                    onRetry={handleRetryFooterChunk}
                    fallback={(retry) => (
                        <ChunkLoadFallback
                            message={messages.recovery.footerMessage}
                            retryLabel={messages.recovery.retryLabel}
                            hotlineLabel={messages.recovery.hotlineLabel}
                            onRetry={retry}
                        />
                    )}
                >
                    <Suspense fallback={null}>
                        <FooterComponent
                            locale={locale}
                            onBackToTop={handleBackToTop}
                        />
                    </Suspense>
                </ChunkErrorBoundary>
            </div>
        </div>
    );
}

export default App;
