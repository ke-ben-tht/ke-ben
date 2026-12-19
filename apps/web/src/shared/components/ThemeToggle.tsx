import { useCallback, useEffect, useLayoutEffect, useState, type MouseEvent } from 'react';
import { prefersReducedMotion, runViewTransition } from '../motion';
import { isCoarsePointerDevice } from '../ux';

const THEME_KEY = 'keben_web_theme';
const DARK_SCHEME = '(prefers-color-scheme: dark)';
const LARGE_VIEWPORT_PIXEL_THRESHOLD = 1_500_000;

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

function syncThemeAssets(theme: Theme) {
    if (document.documentElement.dataset.theme !== theme) {
        document.documentElement.dataset.theme = theme;
    }
    const favicons = theme === 'dark' ? TINTED_FAVICONS : LIGHT_FAVICONS;
    for (const link of document.querySelectorAll<HTMLLinkElement>('link[data-theme-favicon]')) {
        const key = link.dataset.themeFavicon;
        if (key && favicons[key] && link.getAttribute('href') !== favicons[key]) {
            link.setAttribute('href', favicons[key]);
        }
    }
    const themeMeta = document.querySelector<HTMLMetaElement>('meta[data-theme-color]');
    const nextThemeColor = theme === 'dark' ? '#121318' : '#f9f7f5';
    if (themeMeta && themeMeta.getAttribute('content') !== nextThemeColor) {
        themeMeta.setAttribute('content', nextThemeColor);
    }
}

function readTheme(): Theme | null {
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

function resolveTransitionOrigin(event?: MouseEvent<HTMLButtonElement>) {
    if (event && event.detail > 0 && (event.clientX !== 0 || event.clientY !== 0)) {
        return { originX: event.clientX, originY: event.clientY };
    }
    const rect = event?.currentTarget?.getBoundingClientRect();
    if (rect && (rect.width > 0 || rect.height > 0)) {
        return { originX: rect.left + rect.width / 2, originY: rect.top + rect.height / 2 };
    }
    return { originX: Math.max(0, window.innerWidth - 80), originY: 30 };
}

export function useTheme() {
    const [preference, setPreference] = useState(readTheme);
    const [systemTheme, setSystemTheme] = useState<Theme>(() =>
        typeof window !== 'undefined' &&
        typeof window.matchMedia === 'function' &&
        window.matchMedia(DARK_SCHEME)?.matches
            ? 'dark'
            : 'light',
    );
    const theme = preference ?? systemTheme;

    useLayoutEffect(() => {
        if (preference || typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }

        const systemScheme = window.matchMedia(DARK_SCHEME);
        if (!systemScheme) {
            return;
        }
        const applySystemTheme = () => {
            setSystemTheme(systemScheme.matches ? 'dark' : 'light');
        };
        systemScheme.addEventListener?.('change', applySystemTheme);
        applySystemTheme();
        return () => systemScheme.removeEventListener?.('change', applySystemTheme);
    }, [preference]);

    useLayoutEffect(() => {
        syncThemeAssets(theme);
    }, [theme]);

    const isDark = theme === 'dark';

    const commitTheme = useCallback((next: Theme) => {
        setPreference(next);
        try {
            window.localStorage.setItem(THEME_KEY, next);
        } catch {
            return;
        }
    }, []);

    const toggleTheme = useCallback((event?: MouseEvent<HTMLButtonElement>) => {
        const next: Theme = isDark ? 'light' : 'dark';
        if (prefersReducedMotion()) {
            commitTheme(next);
            return;
        }

        if (typeof (document as Document & { startViewTransition?: unknown }).startViewTransition !== 'function') {
            commitTheme(next);
            return;
        }

        const effectiveDpr = Math.min(window.devicePixelRatio || 1, 2);
        const physicalViewportPixels =
            window.innerWidth * window.innerHeight * effectiveDpr * effectiveDpr;
        const useOpacityCrossfade =
            isCoarsePointerDevice() ||
            physicalViewportPixels > LARGE_VIEWPORT_PIXEL_THRESHOLD;

        if (useOpacityCrossfade) {
            runViewTransition(
                'theme',
                () => commitTheme(next),
                () => {
                    document.documentElement.animate?.(
                        { opacity: [0, 1] },
                        {
                            duration: 240,
                            easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                            pseudoElement: '::view-transition-new(root)',
                        },
                    );
                },
            );
            return;
        }

        const { originX, originY } = resolveTransitionOrigin(event);
        const endRadius = Math.hypot(
            Math.max(originX, window.innerWidth - originX),
            Math.max(originY, window.innerHeight - originY),
        );
        runViewTransition(
            'theme',
            () => commitTheme(next),
            () => {
                document.documentElement.animate?.(
                    {
                        clipPath: [
                            `circle(0px at ${originX}px ${originY}px)`,
                            `circle(${endRadius}px at ${originX}px ${originY}px)`,
                        ],
                    },
                    {
                        duration: 420,
                        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                        pseudoElement: '::view-transition-new(root)',
                    },
                );
            },
        );
    }, [commitTheme, isDark]);

    return { isDark, toggleTheme };
}

export function ThemeToggle({
    isDark,
    onToggle,
}: {
    isDark: boolean;
    onToggle: (event?: MouseEvent<HTMLButtonElement>) => void;
}) {
    const label = isDark ? 'Giao diện sáng' : 'Giao diện tối';
    const [initialIsDark] = useState(isDark);
    const [hasToggled, setHasToggled] = useState(false);
    const animateIcon = hasToggled || isDark !== initialIsDark;

    useEffect(() => {
        if (animateIcon && !hasToggled) {
            setHasToggled(true);
        }
    }, [animateIcon, hasToggled]);

    return (
        <button
            type="button"
            className="btn btn-ghost theme-toggle"
            aria-label={label}
            title={label}
            onClick={(event) => onToggle(event)}
        >
            <span
                key={isDark ? 'sun' : 'moon'}
                className={animateIcon ? 'theme-toggle-icon theme-toggle-icon--enter' : 'theme-toggle-icon'}
                aria-hidden="true"
            >
                {isDark ? (
                    <svg
                        xmlns="http://www.w3.org/2000/svg"
                        width={19}
                        height={19}
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth={2}
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        aria-hidden="true"
                    >
                        <circle cx="12" cy="12" r="4" />
                        <path d="M12 2v2" />
                        <path d="M12 20v2" />
                        <path d="m4.93 4.93 1.41 1.41" />
                        <path d="m17.66 17.66 1.41 1.41" />
                        <path d="M2 12h2" />
                        <path d="M20 12h2" />
                        <path d="m6.34 17.66-1.41 1.41" />
                        <path d="m19.07 4.93-1.41 1.41" />
                    </svg>
                ) : (
                    <svg
                        xmlns="http://www.w3.org/2000/svg"
                        width={19}
                        height={19}
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth={2}
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        aria-hidden="true"
                    >
                        <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
                    </svg>
                )}
            </span>
        </button>
    );
}
