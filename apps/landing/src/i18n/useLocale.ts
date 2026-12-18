import { useCallback, useEffect, useState } from 'react';
import { MESSAGES, type LandingMessages, type Locale } from './messages';

const LOCALE_KEY = 'keben_landing_locale';

function readInitialLocale(): Locale {
    if (typeof window !== 'undefined') {
        const param = new URLSearchParams(window.location.search).get('lang');
        if (param === 'vi' || param === 'en') {
            return param;
        }
    }
    try {
        const saved = window.localStorage.getItem(LOCALE_KEY);
        if (saved === 'vi' || saved === 'en') {
            return saved;
        }
    } catch {
        return 'vi';
    }
    return 'vi';
}

export function useLocale(): {
    locale: Locale;
    messages: LandingMessages;
    setLocale: (next: Locale) => void;
} {
    const [locale, setLocaleState] = useState<Locale>(readInitialLocale);

    const setLocale = useCallback((next: Locale) => {
        setLocaleState(next);
        try {
            window.localStorage.setItem(LOCALE_KEY, next);
        } catch {
            return;
        }
    }, []);

    const messages = MESSAGES[locale];

    useEffect(() => {
        document.documentElement.lang = locale;
        document.title = messages.meta.title;
        const descriptionTag = document.querySelector<HTMLMetaElement>('meta[name="description"]');
        if (descriptionTag) {
            descriptionTag.setAttribute('content', messages.meta.description);
        }
    }, [locale, messages.meta.description, messages.meta.title]);

    return { locale, messages, setLocale };
}
