import { memo, useLayoutEffect, useRef } from 'react';
import { MoonIcon, SunIcon } from './Icons';
import { KeBenBrandIcon } from './KeBenBrandIcon';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import type { HeroMessages, Locale } from '../i18n/types';
import './TopBar.css';

const BACKDROP_START_SCROLL_PX = 56;
const BACKDROP_RANGE_SCROLL_PX = 200;

interface TopBarProps {
    locale: Locale;
    messages: HeroMessages['nav'];
    isDark: boolean;
    isIntroPlaying?: boolean;
    onLocaleChange: (nextLocale: Locale) => void;
    onToggleTheme: () => void;
    onBackToTop: () => void;
}

export const TopBar = memo(function TopBar({
    locale,
    messages,
    isDark,
    isIntroPlaying = false,
    onLocaleChange,
    onToggleTheme,
    onBackToTop,
}: TopBarProps) {
    const headerRef = useRef<HTMLElement | null>(null);
    const themeLabel = isDark ? messages.themeToLight : messages.themeToDark;

    useLayoutEffect(() => {
        const header = headerRef.current;
        if (!header || typeof window === 'undefined') {
            return;
        }
        let lastBackdropProgress = '';
        let lastActive = false;

        const applyScroll = (scrollY: number) => {
            const scrollProgress = Math.min(
                1,
                Math.max(0, (scrollY - BACKDROP_START_SCROLL_PX) / BACKDROP_RANGE_SCROLL_PX),
            );
            const easedProgress = scrollProgress * scrollProgress * (3 - 2 * scrollProgress);
            const active = easedProgress > 0.001;
            const nextBackdropProgress = active ? String(+easedProgress.toFixed(3)) : '0';
            if (nextBackdropProgress !== lastBackdropProgress) {
                header.style.setProperty('--topbar-backdrop-progress', nextBackdropProgress);
                lastBackdropProgress = nextBackdropProgress;
            }
            if (active !== lastActive) {
                header.classList.toggle('topbar--scrolled', active);
                lastActive = active;
            }
        };

        applyScroll(window.scrollY);
        return subscribeScroll(applyScroll);
    }, []);

    return (
        <header ref={headerRef} className="topbar" inert={isIntroPlaying || undefined}>
            <div className="topbar-inner">
                <a
                    href="#top"
                    className="topbar-brand"
                    aria-label={messages.homeAriaLabel}
                    onClick={(event) => {
                        event.preventDefault();
                        onBackToTop();
                    }}
                >
                    <KeBenBrandIcon size={22} className="topbar-brand-icon" />
                    <span className="topbar-brand-name">Kề Bên</span>
                </a>

                <div className="topbar-controls">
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
        </header>
    );
});
