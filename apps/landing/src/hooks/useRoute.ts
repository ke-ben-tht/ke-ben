import { useCallback, useEffect, useState } from 'react';
import type { LandingRoute, Locale } from '../i18n/types';

export function resolveRouteFromPathname(pathname: string): LandingRoute {
    const normalized = pathname.replace(/\/+$/, '') || '/';
    return normalized === '/devlogs' ? 'devlogs' : 'home';
}

export function buildRouteHref(route: LandingRoute, locale: Locale, hash = ''): string {
    const basePath = route === 'devlogs' ? '/devlogs' : '/';
    const query = locale === 'en' ? '?lang=en' : '';
    const suffix = hash && hash.startsWith('#') ? hash : '';
    return `${basePath}${query}${suffix}`;
}

function readCurrentRoute(): LandingRoute {
    if (typeof window === 'undefined') {
        return 'home';
    }
    return resolveRouteFromPathname(window.location.pathname);
}

export function useRoute(): {
    route: LandingRoute;
    navigate: (nextRoute: LandingRoute, locale: Locale, hash?: string) => void;
} {
    const [route, setRoute] = useState<LandingRoute>(readCurrentRoute);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const handlePopState = () => {
            setRoute(readCurrentRoute());
        };
        window.addEventListener('popstate', handlePopState);
        return () => window.removeEventListener('popstate', handlePopState);
    }, []);

    const navigate = useCallback((nextRoute: LandingRoute, locale: Locale, hash = '') => {
        if (typeof window !== 'undefined' && typeof window.history?.pushState === 'function') {
            const targetHref = buildRouteHref(nextRoute, locale, hash);
            const currentHref = `${window.location.pathname}${window.location.search}${window.location.hash}`;
            if (currentHref !== targetHref) {
                window.history.pushState(null, '', targetHref);
            }
        }
        setRoute(nextRoute);
    }, []);

    return { route, navigate };
}
