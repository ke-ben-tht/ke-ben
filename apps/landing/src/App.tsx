import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { ChunkErrorBoundary, ChunkLoadFallback } from './components/ChunkErrorBoundary';
import { HeroSection } from './components/HeroSection';
import { TopBar } from './components/TopBar';
import { readPrefersReducedMotion } from './hooks/usePrefersReducedMotion';
import { useRoute } from './hooks/useRoute';
import { useRouteTransition } from './hooks/useRouteTransition';
import { subscribeScroll, useSmoothScroll } from './hooks/useSmoothScroll';
import { useTheme } from './hooks/useTheme';
import {
    evictDevlogsCaches,
    evictLandingCaches,
    markPreloadErrorObserved,
    prefetchDevlogsCopy,
    prefetchFooterCopy,
    prefetchLocaleBundles,
    prefetchSectionMessages,
    tryReloadAfterPreloadError,
} from './i18n/loaders';
import type { LandingRoute } from './i18n/types';
import { useLocale } from './i18n/useLocale';
import './styles/routeTransition.css';

const INTRO_REVEAL_DURATION_MS = 600;

const loadLandingSections = () => import('./components/LandingSections');
const loadLandingFooter = () => import('./components/LandingFooter');
const loadDevlogsPage = () => import('./components/DevlogsPage');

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

function readInitialIntroPhase(initialRoute: LandingRoute): IntroPhase {
    if (initialRoute !== 'home') {
        return 'done';
    }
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
    const { route, navigate } = useRoute();
    const { locale, messages, setLocale } = useLocale(route);
    const { isDark, toggleTheme } = useTheme();
    const { scrollToTarget, resizeScroll } = useSmoothScroll();
    const [introPhase, setIntroPhase] = useState<IntroPhase>(() => readInitialIntroPhase(route));
    const [shouldMountFooter, setShouldMountFooter] = useState<boolean>(
        () => route === 'home' && (readInitialIntroPhase(route) === 'done' || hasDeepLinkHash()),
    );
    const [SectionsComponent, setSectionsComponent] = useState(() => {
        if (route === 'home') {
            prefetchSectionMessages(locale);
        }
        return lazy(loadLandingSections);
    });
    const [FooterComponent, setFooterComponent] = useState(() => {
        if (route === 'home' && (introPhase === 'done' || hasDeepLinkHash())) {
            prefetchFooterCopy(locale);
        }
        return lazy(loadLandingFooter);
    });
    const [DevlogsComponent, setDevlogsComponent] = useState(() => {
        if (route === 'devlogs') {
            prefetchDevlogsCopy(locale);
        }
        return lazy(loadDevlogsPage);
    });
    const previousRouteRef = useRef<LandingRoute>(route);
    const headerRef = useRef<HTMLElement | null>(null);
    const stageRef = useRef<HTMLDivElement | null>(null);
    const overlayRef = useRef<HTMLDivElement | null>(null);
    const vignetteRef = useRef<HTMLDivElement | null>(null);
    const flashRef = useRef<HTMLDivElement | null>(null);
    const pendingNavigationRef = useRef<PendingHashNavigation | null>(
        hasDeepLinkHash()
            ? { hash: window.location.hash, immediate: true, focusTarget: false }
            : null,
    );

    useEffect(() => {
        if (route === 'devlogs') {
            prefetchDevlogsCopy(locale);
            return;
        }
        if (shouldMountFooter) {
            prefetchLocaleBundles(locale);
            return;
        }
        prefetchSectionMessages(locale);
    }, [locale, route, shouldMountFooter]);

    useEffect(() => {
        if (route !== 'home') {
            return;
        }
        if (introPhase === 'done' || hasDeepLinkHash()) {
            setShouldMountFooter(true);
            return;
        }
        if (shouldMountFooter) {
            return;
        }
        let cancelled = false;
        const mountFooter = () => {
            if (!cancelled) {
                setShouldMountFooter(true);
            }
        };
        const idleWindow = window as Window & {
            requestIdleCallback?: (callback: () => void, options?: { timeout?: number }) => number;
            cancelIdleCallback?: (handle: number) => void;
        };
        if (typeof idleWindow.requestIdleCallback === 'function') {
            const handle = idleWindow.requestIdleCallback(mountFooter, { timeout: 2500 });
            return () => {
                cancelled = true;
                idleWindow.cancelIdleCallback?.(handle);
            };
        }
        const timerId = window.setTimeout(mountFooter, 1500);
        return () => {
            cancelled = true;
            window.clearTimeout(timerId);
        };
    }, [introPhase, route, shouldMountFooter]);

    useEffect(() => {
        if (previousRouteRef.current === route) {
            return;
        }
        previousRouteRef.current = route;
        if (route === 'devlogs') {
            setIntroPhase('done');
            evictLandingCaches();
        } else {
            setIntroPhase('done');
            evictDevlogsCaches();
        }
        if (!pendingNavigationRef.current) {
            scrollToTarget(0, { immediate: true });
        }
        resizeScroll();
    }, [resizeScroll, route, scrollToTarget]);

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

    const handleRetryDevlogsChunk = useCallback(() => {
        if (tryReloadAfterPreloadError()) {
            return;
        }
        prefetchDevlogsCopy(locale);
        setDevlogsComponent(() => lazy(loadDevlogsPage));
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

    const handleViewMounted = useCallback(() => {
        resizeScroll();
        flushPendingNavigation();
    }, [flushPendingNavigation, resizeScroll]);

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
        if (introPhase === 'done') {
            return;
        }
        const updateIntroOnScroll = (scrollY: number) => {
            if (scrollY > 1) {
                setIntroPhase('done');
            }
        };
        updateIntroOnScroll(window.scrollY);
        return subscribeScroll(updateIntroOnScroll);
    }, [introPhase]);

    const commitRouteNavigation = useCallback(
        (nextRoute: LandingRoute) => {
            pendingNavigationRef.current = null;
            navigate(nextRoute, locale);
        },
        [locale, navigate],
    );

    const { startRouteTransition } = useRouteTransition({
        currentRoute: route,
        headerRef,
        stageRef,
        overlayRef,
        vignetteRef,
        flashRef,
        onCommitRoute: commitRouteNavigation,
    });

    const handleNavigateRoute = useCallback(
        (nextRoute: LandingRoute) => {
            if (nextRoute === route) {
                return;
            }
            if (nextRoute === 'devlogs') {
                void loadDevlogsPage();
                prefetchDevlogsCopy(locale);
            } else {
                void loadLandingSections();
                void loadLandingFooter();
                prefetchLocaleBundles(locale);
            }
            startRouteTransition(nextRoute);
        },
        [locale, route, startRouteTransition],
    );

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

    const isDevlogsRoute = route === 'devlogs';
    const isIntroPlaying = !isDevlogsRoute && introPhase === 'playing';
    const skipTargetHash = isDevlogsRoute ? '#devlogs-main' : '#showcase';

    return (
        <div className="app-shell" data-intro-phase={isDevlogsRoute ? 'done' : introPhase}>
            <a
                href={skipTargetHash}
                className="skip-link"
                onClick={(event) => {
                    event.preventDefault();
                    if (introPhase !== 'done') {
                        handleIntroReveal(true);
                    }
                    const targetId = skipTargetHash.slice(1);
                    const target = document.getElementById(targetId);
                    if (target) {
                        scrollToTarget(skipTargetHash);
                        focusResolvedTarget(target);
                        return;
                    }
                    pendingNavigationRef.current = {
                        hash: skipTargetHash,
                        immediate: false,
                        focusTarget: true,
                    };
                }}
            >
                {messages.nav.skipToMain}
            </a>

            <TopBar
                route={route}
                locale={locale}
                messages={messages.nav}
                isDark={isDark}
                isIntroPlaying={isIntroPlaying}
                headerRef={headerRef}
                onLocaleChange={setLocale}
                onToggleTheme={toggleTheme}
                onNavigate={handleNavigateRoute}
                onBackToTop={handleBackToTop}
            />

            <div ref={stageRef} className="app-route-stage">
                {isDevlogsRoute ? (
                    <main>
                        <ChunkErrorBoundary
                            onRetry={handleRetryDevlogsChunk}
                            fallback={(retry) => (
                                <div className="devlogs-fallback-wrap">
                                    <ChunkLoadFallback
                                        message={messages.recovery.devlogsMessage}
                                        retryLabel={messages.recovery.retryLabel}
                                        hotlineLabel={messages.recovery.hotlineLabel}
                                        onRetry={retry}
                                    />
                                </div>
                            )}
                        >
                            <Suspense fallback={<div className="landing-sections-fallback" aria-hidden="true" />}>
                                <DevlogsComponent
                                    locale={locale}
                                    onNavigateHome={() => handleNavigateRoute('home')}
                                    onScrollToTarget={scrollToTarget}
                                    onPageMounted={handleViewMounted}
                                />
                            </Suspense>
                        </ChunkErrorBoundary>
                    </main>
                ) : (
                    <>
                        <main>
                            <HeroSection
                                messages={messages.hero}
                                isDark={isDark}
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
                                            onSectionsMounted={handleViewMounted}
                                        />
                                    </Suspense>
                                </ChunkErrorBoundary>
                            </div>
                        </main>

                        <div className="landing-bottom" inert={isIntroPlaying || undefined}>
                            {shouldMountFooter ? (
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
                            ) : null}
                        </div>
                    </>
                )}
            </div>

            <div ref={overlayRef} className="route-switch-overlay" aria-hidden="true">
                <div ref={vignetteRef} className="route-switch-vignette" />
                <div ref={flashRef} className="route-switch-flash" />
            </div>
        </div>
    );
}

export default App;
