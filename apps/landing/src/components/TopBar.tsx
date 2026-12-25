import { memo, useLayoutEffect, useRef, type MouseEvent, type RefObject } from 'react';
import { MoonIcon, SunIcon } from './Icons';
import { KeBenBrandIcon } from './KeBenBrandIcon';
import { buildRouteHref } from '../hooks/useRoute';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import type { HeroMessages, LandingRoute, Locale } from '../i18n/types';
import './TopBar.css';

const HOME_BACKDROP_START_PX = 56;
const HOME_BACKDROP_RANGE_PX = 200;
const DEVLOGS_BACKDROP_START_PX = 16;
const DEVLOGS_BACKDROP_RANGE_PX = 96;

interface TopBarProps {
    route: LandingRoute;
    locale: Locale;
    messages: HeroMessages['nav'];
    isDark: boolean;
    isIntroPlaying?: boolean;
    headerRef?: RefObject<HTMLElement | null>;
    onLocaleChange: (nextLocale: Locale) => void;
    onToggleTheme: () => void;
    onNavigate: (nextRoute: LandingRoute) => void;
    onBackToTop: () => void;
}

function isPlainLeftClick(event: MouseEvent<HTMLAnchorElement>): boolean {
    return (
        event.button === 0 &&
        !event.metaKey &&
        !event.ctrlKey &&
        !event.shiftKey &&
        !event.altKey
    );
}

export const TopBar = memo(function TopBar({
    route,
    locale,
    messages,
    isDark,
    isIntroPlaying = false,
    headerRef,
    onLocaleChange,
    onToggleTheme,
    onNavigate,
    onBackToTop,
}: TopBarProps) {
    const internalHeaderRef = useRef<HTMLElement | null>(null);
    const resolvedHeaderRef = headerRef ?? internalHeaderRef;
    const themeLabel = isDark ? messages.themeToLight : messages.themeToDark;

    useLayoutEffect(() => {
        const header = resolvedHeaderRef.current;
        if (!header || typeof window === 'undefined') {
            return;
        }
        const backdropStartPx = route === 'devlogs' ? DEVLOGS_BACKDROP_START_PX : HOME_BACKDROP_START_PX;
        const backdropRangePx = route === 'devlogs' ? DEVLOGS_BACKDROP_RANGE_PX : HOME_BACKDROP_RANGE_PX;

        let cachedMaxScrollable = Math.max(0, document.documentElement.scrollHeight - window.innerHeight);
        let lastBackdropProgress = '';
        let lastReadingProgress = '';
        let lastActive = false;

        const applyScroll = (scrollY: number) => {
            const scrollProgress = Math.min(
                1,
                Math.max(0, (scrollY - backdropStartPx) / backdropRangePx),
            );
            const easedProgress = scrollProgress * scrollProgress * (3 - 2 * scrollProgress);
            const active = easedProgress > 0.001;
            const nextBackdropProgress = active ? String(+easedProgress.toFixed(3)) : '0';
            if (nextBackdropProgress !== lastBackdropProgress) {
                header.style.setProperty('--topbar-backdrop-progress', nextBackdropProgress);
                lastBackdropProgress = nextBackdropProgress;
            }
            const readingRatio =
                cachedMaxScrollable > 0 ? Math.min(1, Math.max(0, scrollY / cachedMaxScrollable)) : 0;
            const nextReadingProgress = readingRatio > 0.001 ? String(+readingRatio.toFixed(4)) : '0';
            if (nextReadingProgress !== lastReadingProgress) {
                header.style.setProperty('--topbar-scroll-progress', nextReadingProgress);
                lastReadingProgress = nextReadingProgress;
            }
            if (active !== lastActive) {
                header.classList.toggle('topbar--scrolled', active);
                lastActive = active;
            }
        };

        const syncScrollableBounds = () => {
            cachedMaxScrollable = Math.max(0, document.documentElement.scrollHeight - window.innerHeight);
            applyScroll(window.scrollY);
        };

        const resizeObserver =
            typeof ResizeObserver !== 'undefined' ? new ResizeObserver(syncScrollableBounds) : null;
        resizeObserver?.observe(document.documentElement);
        window.addEventListener('resize', syncScrollableBounds, { passive: true });

        applyScroll(window.scrollY);
        const unsubscribeScroll = subscribeScroll(applyScroll);

        return () => {
            unsubscribeScroll();
            resizeObserver?.disconnect();
            window.removeEventListener('resize', syncScrollableBounds);
        };
    }, [resolvedHeaderRef, route]);

    const homeHref = buildRouteHref('home', locale);
    const devlogsHref = buildRouteHref('devlogs', locale);

    return (
        <header ref={resolvedHeaderRef} className="topbar" inert={isIntroPlaying || undefined}>
            <div className="topbar-inner">
                <a
                    href={route === 'home' ? '#top' : homeHref}
                    className="topbar-brand"
                    aria-label={messages.homeAriaLabel}
                    onClick={(event) => {
                        if (!isPlainLeftClick(event)) {
                            return;
                        }
                        event.preventDefault();
                        if (route === 'home') {
                            onBackToTop();
                            return;
                        }
                        onNavigate('home');
                    }}
                >
                    <KeBenBrandIcon size={22} className="topbar-brand-icon" />
                    <span className="topbar-brand-name">Kề Bên</span>
                </a>

                <div className="topbar-controls">
                    <a
                        href={devlogsHref}
                        className={
                            route === 'devlogs'
                                ? 'topbar-route-link topbar-route-link--active'
                                : 'topbar-route-link'
                        }
                        aria-current={route === 'devlogs' ? 'page' : undefined}
                        onClick={(event) => {
                            if (!isPlainLeftClick(event)) {
                                return;
                            }
                            event.preventDefault();
                            if (route === 'devlogs') {
                                onBackToTop();
                                return;
                            }
                            onNavigate('devlogs');
                        }}
                    >
                        {messages.devlogsLabel}
                    </a>

                    <div className="language-switch" role="group" aria-label={messages.languageLabel}>
                        <button
                            type="button"
                            className={locale === 'vi' ? 'language-button language-button--active' : 'language-button'}
                            aria-pressed={locale === 'vi'}
                            onClick={() => onLocaleChange('vi')}
                        >
                            VI
                        </button>
                        <span className="language-divider" aria-hidden="true">
                            |
                        </span>
                        <button
                            type="button"
                            className={locale === 'en' ? 'language-button language-button--active' : 'language-button'}
                            aria-pressed={locale === 'en'}
                            onClick={() => onLocaleChange('en')}
                        >
                            EN
                        </button>
                    </div>

                    <button
                        type="button"
                        className="theme-button"
                        aria-label={themeLabel}
                        onClick={onToggleTheme}
                    >
                        {isDark ? <SunIcon size={16} /> : <MoonIcon size={16} />}
                    </button>
                </div>
            </div>
            <span className="topbar-progress" aria-hidden="true" />
        </header>
    );
});
