import { useCallback, useEffect, useLayoutEffect, useState } from 'react';

const THEME_KEY = 'keben_web_theme';
const DARK_COLOR_SCHEME_QUERY = '(prefers-color-scheme: dark)';
const THEME_TRANSITION_CLASS = 'theme-transition-ready';

type Theme = 'light' | 'dark';

const LIGHT_FAVICONS: Record<string, string> = {
    svg: '/favicon.svg',
    '96': '/favicon-96x96.png',
    '32': '/favicon-32x32.png',
    '16': '/favicon-16x16.png',
    ico: '/favicon.ico',
};

const DARK_FAVICONS: Record<string, string> = {
    svg: '/favicon-tinted.svg',
    '96': '/favicon-tinted-96x96.png',
    '32': '/favicon-tinted-32x32.png',
    '16': '/favicon-tinted-16x16.png',
    ico: '/favicon-tinted.ico',
};

function syncThemeAssets(theme: Theme): void {
    const root = document.documentElement;
    if (root.dataset.theme !== theme) {
        root.dataset.theme = theme;
    }
    if (root.style.colorScheme !== theme) {
        root.style.colorScheme = theme;
    }
    if (root.style.backgroundColor !== '') {
        root.style.backgroundColor = '';
    }
    const favicons = theme === 'dark' ? DARK_FAVICONS : LIGHT_FAVICONS;
    for (const link of document.querySelectorAll<HTMLLinkElement>('link[data-theme-favicon]')) {
        const key = link.dataset.themeFavicon;
        const faviconHref = key ? favicons[key] : undefined;
        if (faviconHref && link.getAttribute('href') !== faviconHref) {
            link.setAttribute('href', faviconHref);
        }
    }
    const themeColorMeta = document.querySelector<HTMLMetaElement>('meta[data-theme-color]');
    const nextColor = theme === 'dark' ? '#121318' : '#f9f7f5';
    if (themeColorMeta && themeColorMeta.getAttribute('content') !== nextColor) {
        themeColorMeta.setAttribute('content', nextColor);
    }
}

function readStoredTheme(): Theme | null {
    try {
        const storedTheme = window.localStorage.getItem(THEME_KEY);
        if (storedTheme === 'light' || storedTheme === 'dark') {
            return storedTheme;
        }
    } catch {
        return null;
    }
    return null;
}

function readSystemTheme(): Theme {
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        return window.matchMedia(DARK_COLOR_SCHEME_QUERY)?.matches ? 'dark' : 'light';
    }
    return 'light';
}

export function useTheme() {
    const [preference, setPreference] = useState<Theme | null>(readStoredTheme);
    const [systemTheme, setSystemTheme] = useState<Theme>(readSystemTheme);
    const theme = preference ?? systemTheme;

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        let innerFrameId = 0;
        const outerFrameId = window.requestAnimationFrame(() => {
            innerFrameId = window.requestAnimationFrame(() => {
                document.documentElement.classList.add(THEME_TRANSITION_CLASS);
            });
        });
        return () => {
            window.cancelAnimationFrame(outerFrameId);
            if (innerFrameId) {
                window.cancelAnimationFrame(innerFrameId);
            }
        };
    }, []);

    useLayoutEffect(() => {
        if (preference || typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const media = window.matchMedia(DARK_COLOR_SCHEME_QUERY);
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
        document.documentElement.classList.add(THEME_TRANSITION_CLASS);
        const nextTheme: Theme = isDark ? 'light' : 'dark';
        setPreference(nextTheme);
        try {
            window.localStorage.setItem(THEME_KEY, nextTheme);
        } catch {
            return;
        }
    }, [isDark]);

    return { isDark, toggleTheme };
}
