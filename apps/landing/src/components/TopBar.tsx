import { memo, useLayoutEffect, useRef } from 'react';
import { MoonIcon, SunIcon } from './Icons';
import { KeBenBrandIcon } from './KeBenBrandIcon';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import type { LandingMessages, Locale } from '../i18n/messages';
import './TopBar.css';

const FROST_START_PX = 56;
const FROST_RANGE_PX = 200;

interface TopBarProps {
    locale: Locale;
    messages: LandingMessages['nav'];
    isDark: boolean;
    onLocaleChange: (next: Locale) => void;
    onToggleTheme: () => void;
    onBackToTop: () => void;
}

export const TopBar = memo(function TopBar({
    locale,
    messages,
    isDark,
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
        let lastFrost = '';
        let lastActive = false;

        const applyScroll = (scrollY: number) => {
            const linear = Math.min(1, Math.max(0, (scrollY - FROST_START_PX) / FROST_RANGE_PX));
            const smooth = linear * linear * (3 - 2 * linear);
            const active = smooth > 0.001;
            const nextFrost = active ? String(+smooth.toFixed(3)) : '0';
            if (nextFrost !== lastFrost) {
                header.style.setProperty('--topbar-frost', nextFrost);
                lastFrost = nextFrost;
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
        <header ref={headerRef} className="topbar">
            <div className="topbar-inner">
                <a
                    href="#top"
                    className="topbar-brand"
                    aria-label={messages.homeAria}
                    onClick={(event) => {
                        event.preventDefault();
                        onBackToTop();
                    }}
                >
                    <KeBenBrandIcon size={22} className="topbar-brand-icon" />
                    <span className="topbar-brand-name">Kề Bên</span>
                </a>

                <div className="topbar-controls">
                    <div className="lang-switch" role="group" aria-label={messages.languageLabel}>
                        <button
                            type="button"
                            className={locale === 'vi' ? 'lang-btn lang-btn--active' : 'lang-btn'}
                            aria-pressed={locale === 'vi'}
                            onClick={() => onLocaleChange('vi')}
                        >
                            VI
                        </button>
                        <span className="lang-divider" aria-hidden="true">
                            |
                        </span>
                        <button
                            type="button"
                            className={locale === 'en' ? 'lang-btn lang-btn--active' : 'lang-btn'}
                            aria-pressed={locale === 'en'}
                            onClick={() => onLocaleChange('en')}
                        >
                            EN
                        </button>
                    </div>

                    <button
                        type="button"
                        className="theme-btn"
                        aria-label={themeLabel}
                        title={themeLabel}
                        onClick={onToggleTheme}
                    >
                        {isDark ? <SunIcon size={16} /> : <MoonIcon size={16} />}
                    </button>
                </div>
            </div>
        </header>
    );
});
