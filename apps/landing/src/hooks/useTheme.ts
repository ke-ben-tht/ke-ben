import { useCallback, useLayoutEffect, useState } from 'react';

const THEME_KEY = 'keben_web_theme';
const DARK_SCHEME = '(prefers-color-scheme: dark)';

type Theme = 'light' | 'dark';

const LIGHT_FAVICONS: Record<string, string> = {
    svg: '/favicon.svg',
    '96': '/favicon-96x96.png',
    '32': '/favicon-32x32.png',
    '16': '/favicon-16x16.png',
    ico: '/favicon.ico',
};

const TINTED_FAVICONS: Record<string, string> = {
    svg: '/favicon-tinted.svg',
    '96': '/favicon-tinted-96x96.png',
    '32': '/favicon-tinted-32x32.png',
    '16': '/favicon-tinted-16x16.png',
    ico: '/favicon-tinted.ico',
};

function syncThemeAssets(theme: Theme): void {
    if (document.documentElement.dataset.theme !== theme) {
        document.documentElement.dataset.theme = theme;
    }
    const favicons = theme === 'dark' ? TINTED_FAVICONS : LIGHT_FAVICONS;
    for (const link of document.querySelectorAll<HTMLLinkElement>('link[data-theme-favicon]')) {
        const key = link.dataset.themeFavicon;
        const nextHref = key ? favicons[key] : undefined;
        if (nextHref && link.getAttribute('href') !== nextHref) {
            link.setAttribute('href', nextHref);
        }
    }
    const themeMeta = document.querySelector<HTMLMetaElement>('meta[data-theme-color]');
    const nextColor = theme === 'dark' ? '#121318' : '#f9f7f5';
    if (themeMeta && themeMeta.getAttribute('content') !== nextColor) {
        themeMeta.setAttribute('content', nextColor);
    }
}

function readStoredTheme(): Theme | null {
    try {
        const saved = window.localStorage.getItem(THEME_KEY);
        if (saved === 'light' || saved === 'dark') {
            return saved;
        }
    } catch {
        return null;
    }
    return null;
}

function readSystemTheme(): Theme {
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        return window.matchMedia(DARK_SCHEME)?.matches ? 'dark' : 'light';
    }
    return 'light';
}

export function useTheme() {
    const [preference, setPreference] = useState<Theme | null>(readStoredTheme);
    const [systemTheme, setSystemTheme] = useState<Theme>(readSystemTheme);
    const theme = preference ?? systemTheme;

    useLayoutEffect(() => {
        if (preference || typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const media = window.matchMedia(DARK_SCHEME);
        if (!media) {
            return;
        }
        const onChange = () => {
            setSystemTheme(media.matches ? 'dark' : 'light');
        };
        media.addEventListener?.('change', onChange);
        onChange();
        return () => media.removeEventListener?.('change', onChange);
    }, [preference]);

    useLayoutEffect(() => {
        syncThemeAssets(theme);
    }, [theme]);

    const isDark = theme === 'dark';

    const toggleTheme = useCallback(() => {
        const next: Theme = isDark ? 'light' : 'dark';
        setPreference(next);
        try {
            window.localStorage.setItem(THEME_KEY, next);
        } catch {
            return;
        }
    }, [isDark]);

    return { isDark, toggleTheme };
}
