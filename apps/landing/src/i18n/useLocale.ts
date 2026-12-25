import { useCallback, useEffect, useState } from 'react';
import { HERO_MESSAGES } from './hero';
import type { HeroMessages, LandingRoute, Locale } from './types';

const LOCALE_KEY = 'keben_landing_locale';

export function readInitialLocale(): Locale {
    if (typeof window !== 'undefined') {
        const queryLocale = new URLSearchParams(window.location.search).get('lang');
        if (queryLocale === 'vi' || queryLocale === 'en') {
            return queryLocale;
        }
    }
    try {
        const storedLocale = window.localStorage.getItem(LOCALE_KEY);
        if (storedLocale === 'vi' || storedLocale === 'en') {
            return storedLocale;
        }
    } catch {
        return 'vi';
    }
    return 'vi';
}

function syncMetaTag(selector: string, content: string): void {
    const tag = document.querySelector<HTMLMetaElement>(selector);
    if (tag && tag.getAttribute('content') !== content) {
        tag.setAttribute('content', content);
    }
}

function syncLinkTag(selector: string, href: string): void {
    const tag = document.querySelector<HTMLLinkElement>(selector);
    if (tag && tag.getAttribute('href') !== href) {
        tag.setAttribute('href', href);
    }
}

const DEVLOGS_META: Record<Locale, { title: string; description: string }> = {
    vi: {
        title: 'Devlogs · Kề Bên',
        description: 'Ghi chép quá trình làm ứng dụng Kề Bên và cách thiết kế biểu tượng chiếc khiên 01.',
    },
    en: {
        title: 'Devlogs · Kề Bên',
        description: 'Build notes on why we created Kề Bên and how we constructed the 01 shield app icon.',
    },
};

function resolveCanonicalUrl(locale: Locale, route: LandingRoute): string {
    if (route === 'home') {
        const alternateLink = document.querySelector<HTMLLinkElement>(
            `link[rel="alternate"][hreflang="${locale}"]`,
        );
        const alternateHref = alternateLink?.getAttribute('href');
        if (alternateHref) {
            return alternateHref;
        }
    }
    const alternateBase = document
        .querySelector<HTMLLinkElement>('link[rel="alternate"][hreflang="vi"]')
        ?.getAttribute('href');
    let origin =
        typeof window !== 'undefined' && window.location.origin && window.location.origin !== 'null'
            ? window.location.origin
            : '';
    if (alternateBase) {
        try {
            origin = new URL(alternateBase).origin;
        } catch {}
    }
    const basePath = route === 'devlogs' ? '/devlogs' : '/';
    return locale === 'en' ? `${origin}${basePath}?lang=en` : `${origin}${basePath}`;
}

function syncLocaleQueryParam(nextLocale: Locale): void {
    if (typeof window === 'undefined' || typeof window.history?.replaceState !== 'function') {
        return;
    }
    try {
        const currentUrl = new URL(window.location.href);
        if (!currentUrl.searchParams.has('lang')) {
            return;
        }
        if (nextLocale === 'vi') {
            currentUrl.searchParams.delete('lang');
        } else {
            currentUrl.searchParams.set('lang', nextLocale);
        }
        window.history.replaceState(
            window.history.state,
            '',
            `${currentUrl.pathname}${currentUrl.search}${currentUrl.hash}`,
        );
    } catch {
        return;
    }
}

export function useLocale(route: LandingRoute = 'home'): {
    locale: Locale;
    messages: HeroMessages;
    setLocale: (nextLocale: Locale) => void;
} {
    const [locale, setLocaleState] = useState<Locale>(readInitialLocale);

    const setLocale = useCallback((nextLocale: Locale) => {
        setLocaleState(nextLocale);
        syncLocaleQueryParam(nextLocale);
        try {
            window.localStorage.setItem(LOCALE_KEY, nextLocale);
        } catch {
            return;
        }
    }, []);

    const messages = HERO_MESSAGES[locale];
    const activeMeta = route === 'devlogs' ? DEVLOGS_META[locale] : messages.meta;

    useEffect(() => {
        const canonicalUrl = resolveCanonicalUrl(locale, route);
        document.documentElement.lang = locale;
        document.title = activeMeta.title;
        syncLinkTag('link[rel="canonical"]', canonicalUrl);
        syncMetaTag('meta[name="description"]', activeMeta.description);
        syncMetaTag('meta[property="og:title"]', activeMeta.title);
        syncMetaTag('meta[property="og:description"]', activeMeta.description);
        syncMetaTag('meta[property="og:url"]', canonicalUrl);
        syncMetaTag('meta[property="og:image:alt"]', activeMeta.title);
        syncMetaTag('meta[property="og:locale"]', locale === 'en' ? 'en_US' : 'vi_VN');
        syncMetaTag('meta[property="og:locale:alternate"]', locale === 'en' ? 'vi_VN' : 'en_US');
        syncMetaTag('meta[name="twitter:title"]', activeMeta.title);
        syncMetaTag('meta[name="twitter:description"]', activeMeta.description);
    }, [activeMeta.description, activeMeta.title, locale, route]);

    return { locale, messages, setLocale };
}
