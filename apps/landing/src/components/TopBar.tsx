import { memo } from 'react';
import { MoonIcon, SunIcon } from './Icons';
import { KeBenBrandIcon } from './KeBenBrandIcon';
import type { LandingMessages, Locale } from '../i18n/messages';
import './TopBar.css';

interface TopBarProps {
    locale: Locale;
    messages: LandingMessages['nav'];
    isDark: boolean;
    scrolled: boolean;
    onLocaleChange: (next: Locale) => void;
    onToggleTheme: () => void;
    onBackToTop: () => void;
}

export const TopBar = memo(function TopBar({
    locale,
    messages,
    isDark,
    scrolled,
    onLocaleChange,
    onToggleTheme,
    onBackToTop,
}: TopBarProps) {
    const themeLabel = isDark ? messages.themeToLight : messages.themeToDark;

    return (
        <header className={scrolled ? 'topbar topbar--scrolled' : 'topbar'}>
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
