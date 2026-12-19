import { useCallback, useEffect, useState } from 'react';
import { HERO_MESSAGES } from './hero';
import type { HeroMessages, Locale } from './types';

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

function resolveCanonicalUrl(locale: Locale): string {
    const alternateLink = document.querySelector<HTMLLinkElement>(
        `link[rel="alternate"][hreflang="${locale}"]`,
    );
    const alternateHref = alternateLink?.getAttribute('href');
    if (alternateHref) {
        return alternateHref;
    }
    const origin =
        typeof window !== 'undefined' && window.location.origin && window.location.origin !== 'null'
            ? window.location.origin
            : '';
    return locale === 'en' ? `${origin}/?lang=en` : `${origin}/`;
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

export function useLocale(): {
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

    useEffect(() => {
        const canonicalUrl = resolveCanonicalUrl(locale);
        document.documentElement.lang = locale;
        document.title = messages.meta.title;
        syncLinkTag('link[rel="canonical"]', canonicalUrl);
        syncMetaTag('meta[name="description"]', messages.meta.description);
        syncMetaTag('meta[property="og:title"]', messages.meta.title);
        syncMetaTag('meta[property="og:description"]', messages.meta.description);
        syncMetaTag('meta[property="og:url"]', canonicalUrl);
        syncMetaTag('meta[property="og:image:alt"]', messages.meta.title);
        syncMetaTag('meta[property="og:locale"]', locale === 'en' ? 'en_US' : 'vi_VN');
        syncMetaTag('meta[property="og:locale:alternate"]', locale === 'en' ? 'vi_VN' : 'en_US');
        syncMetaTag('meta[name="twitter:title"]', messages.meta.title);
        syncMetaTag('meta[name="twitter:description"]', messages.meta.description);
    }, [locale, messages.meta.description, messages.meta.title]);

    return { locale, messages, setLocale };
}
