import { useEffect, useState } from 'react';

export const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';

type ReducedMotionListener = (prefersReducedMotion: boolean) => void;

const reducedMotionListeners = new Set<ReducedMotionListener>();
let activeMediaQuery: MediaQueryList | null = null;
let activeChangeHandler: ((event?: MediaQueryListEvent) => void) | null = null;

export function readPrefersReducedMotion(): boolean {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return false;
    }
    return Boolean(window.matchMedia(REDUCED_MOTION_QUERY)?.matches);
}

export function subscribeReducedMotion(listener: ReducedMotionListener): () => void {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return () => {};
    }
    if (reducedMotionListeners.size === 0) {
        const mediaQuery = window.matchMedia(REDUCED_MOTION_QUERY);
        if (mediaQuery && typeof mediaQuery.addEventListener === 'function') {
            const handleChange = (event?: MediaQueryListEvent) => {
                const nextMatches = event?.matches ?? Boolean(mediaQuery.matches);
                for (const subscriber of reducedMotionListeners) {
                    subscriber(nextMatches);
                }
            };
            mediaQuery.addEventListener('change', handleChange);
            activeMediaQuery = mediaQuery;
            activeChangeHandler = handleChange;
        }
    }
    reducedMotionListeners.add(listener);
    return () => {
        reducedMotionListeners.delete(listener);
        if (reducedMotionListeners.size === 0 && activeMediaQuery && activeChangeHandler) {
            activeMediaQuery.removeEventListener('change', activeChangeHandler);
            activeMediaQuery = null;
            activeChangeHandler = null;
        }
    };
}

export function usePrefersReducedMotion(): boolean {
    const [prefersReducedMotion, setPrefersReducedMotion] = useState<boolean>(readPrefersReducedMotion);

    useEffect(() => {
        setPrefersReducedMotion(readPrefersReducedMotion());
        return subscribeReducedMotion(setPrefersReducedMotion);
    }, []);

    return prefersReducedMotion;
}
