import type { FooterBundleCopy, Locale, SectionMessages } from './types';

const RELOAD_GUARD_KEY = 'keben_landing_preload_reload_at';
const RELOAD_COOLDOWN_MS = 15_000;

const sectionMessagesCache: Partial<Record<Locale, SectionMessages>> = {};
const footerCopyCache: Partial<Record<Locale, FooterBundleCopy>> = {};
const sectionMessagesInFlight: Partial<Record<Locale, Promise<SectionMessages>>> = {};
const footerCopyInFlight: Partial<Record<Locale, Promise<FooterBundleCopy>>> = {};
let preloadErrorObserved = false;

export function markPreloadErrorObserved(): void {
    preloadErrorObserved = true;
}

export function tryReloadAfterPreloadError(): boolean {
    if (!preloadErrorObserved || typeof window === 'undefined') {
        return false;
    }
    try {
        const now = Date.now();
        const previousRaw = window.sessionStorage.getItem(RELOAD_GUARD_KEY);
        const previousAt = previousRaw ? Number(previousRaw) : 0;
        if (Number.isFinite(previousAt) && now - previousAt < RELOAD_COOLDOWN_MS) {
            return false;
        }
        window.sessionStorage.setItem(RELOAD_GUARD_KEY, String(now));
    } catch {
        return false;
    }
    window.location.reload();
    return true;
}

export function getCachedSectionMessages(locale: Locale): SectionMessages | null {
    return sectionMessagesCache[locale] ?? null;
}

export function getCachedFooterCopy(locale: Locale): FooterBundleCopy | null {
    return footerCopyCache[locale] ?? null;
}

export function loadSectionMessages(locale: Locale): Promise<SectionMessages> {
    const cached = sectionMessagesCache[locale];
    if (cached) {
        return Promise.resolve(cached);
    }
    const inFlight = sectionMessagesInFlight[locale];
    if (inFlight) {
        return inFlight;
    }
    const request = (
        locale === 'en'
            ? import('./sections.en').then((module) => module.default)
            : import('./sections.vi').then((module) => module.default)
    ).then(
        (loaded) => {
            sectionMessagesCache[locale] = loaded;
            delete sectionMessagesInFlight[locale];
            return loaded;
        },
        (error) => {
            delete sectionMessagesInFlight[locale];
            throw error;
        },
    );
    sectionMessagesInFlight[locale] = request;
    return request;
}

export function loadFooterCopy(locale: Locale): Promise<FooterBundleCopy> {
    const cached = footerCopyCache[locale];
    if (cached) {
        return Promise.resolve(cached);
    }
    const inFlight = footerCopyInFlight[locale];
    if (inFlight) {
        return inFlight;
    }
    const request = (
        locale === 'en'
            ? import('./footnotes.en').then((module) => module.default)
            : import('./footnotes.vi').then((module) => module.default)
    ).then(
        (loaded) => {
            footerCopyCache[locale] = loaded;
            delete footerCopyInFlight[locale];
            return loaded;
        },
        (error) => {
            delete footerCopyInFlight[locale];
            throw error;
        },
    );
    footerCopyInFlight[locale] = request;
    return request;
}

export function prefetchSectionMessages(locale: Locale): void {
    if (sectionMessagesCache[locale] || sectionMessagesInFlight[locale]) {
        return;
    }
    void loadSectionMessages(locale).catch(() => {});
}

export function prefetchFooterCopy(locale: Locale): void {
    if (footerCopyCache[locale] || footerCopyInFlight[locale]) {
        return;
    }
    void loadFooterCopy(locale).catch(() => {});
}

export function prefetchLocaleBundles(locale: Locale): void {
    prefetchSectionMessages(locale);
    prefetchFooterCopy(locale);
}

export function resetLocaleLoaderCaches(): void {
    delete sectionMessagesCache.vi;
    delete sectionMessagesCache.en;
    delete footerCopyCache.vi;
    delete footerCopyCache.en;
    delete sectionMessagesInFlight.vi;
    delete sectionMessagesInFlight.en;
    delete footerCopyInFlight.vi;
    delete footerCopyInFlight.en;
    preloadErrorObserved = false;
}
