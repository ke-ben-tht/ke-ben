import { useEffect, useLayoutEffect, useState, type RefObject } from 'react';
import { flushSync } from 'react-dom';

const MOTION_ALLOWED = '(prefers-reduced-motion: no-preference)';
const REDUCED_MOTION = '(prefers-reduced-motion: reduce)';

let cachedMatchMedia: typeof window.matchMedia | undefined;
let cachedReducedMotionQuery: MediaQueryList | null = null;
let cachedMotionAllowedQuery: MediaQueryList | null = null;
let activeTransitionId = 0;
let activeTransition: ViewTransitionLike | null = null;
let detachTransitionInterrupt: (() => void) | null = null;

function clearTransitionInterrupt(): void {
    if (detachTransitionInterrupt) {
        detachTransitionInterrupt();
        detachTransitionInterrupt = null;
    }
}

function syncMediaQueryCache(): void {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        cachedMatchMedia = undefined;
        cachedReducedMotionQuery = null;
        cachedMotionAllowedQuery = null;
        return;
    }
    if (cachedMatchMedia !== window.matchMedia) {
        cachedMatchMedia = window.matchMedia;
        cachedReducedMotionQuery = window.matchMedia(REDUCED_MOTION);
        cachedMotionAllowedQuery = window.matchMedia(MOTION_ALLOWED);
    }
}

export interface ViewTransitionLike {
    ready?: Promise<void>;
    finished?: Promise<void>;
    skipTransition?: () => void;
}

type ViewTransitionDocument = Document & {
    startViewTransition?: (callback: () => void) => ViewTransitionLike;
};

export function prefersReducedMotion(): boolean {
    syncMediaQueryCache();
    return Boolean(cachedReducedMotionQuery?.matches);
}

export function isMotionAllowed(): boolean {
    syncMediaQueryCache();
    return Boolean(cachedMotionAllowedQuery?.matches);
}

export function usePrefersReducedMotion(): boolean {
    const [reduced, setReduced] = useState<boolean>(() => prefersReducedMotion());

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const media = window.matchMedia(REDUCED_MOTION);
        if (!media) {
            return;
        }
        setReduced(media.matches);
        const handleChange = (event: MediaQueryListEvent) => {
            setReduced(event.matches);
        };
        media.addEventListener?.('change', handleChange);
        return () => media.removeEventListener?.('change', handleChange);
    }, []);

    return reduced;
}

export function runViewTransition(
    kind: 'theme' | 'route',
    update: () => void,
    onReady?: () => void,
): boolean {
    if (prefersReducedMotion()) {
        update();
        return false;
    }

    const viewTransitionDocument = document as ViewTransitionDocument;
    if (typeof viewTransitionDocument.startViewTransition !== 'function') {
        update();
        return false;
    }

    clearTransitionInterrupt();
    activeTransition?.skipTransition?.();
    activeTransition = null;

    const transitionId = ++activeTransitionId;
    document.documentElement.dataset.transition = kind;
    let transition: ViewTransitionLike | undefined;
    try {
        transition = viewTransitionDocument.startViewTransition(() => {
            flushSync(update);
        });
    } catch {
        if (activeTransitionId === transitionId) {
            delete document.documentElement.dataset.transition;
        }
        update();
        return false;
    }

    activeTransition = transition ?? null;
    if (typeof window !== 'undefined' && typeof transition?.skipTransition === 'function') {
        const skipActive = () => {
            if (activeTransitionId === transitionId) {
                transition?.skipTransition?.();
            }
        };
        window.addEventListener('pointerdown', skipActive, { capture: true, once: true });
        window.addEventListener('keydown', skipActive, { capture: true, once: true });
        detachTransitionInterrupt = () => {
            window.removeEventListener('pointerdown', skipActive, { capture: true });
            window.removeEventListener('keydown', skipActive, { capture: true });
        };
    }

    if (onReady) {
        transition?.ready?.then(onReady).catch(() => {});
    } else {
        transition?.ready?.catch(() => {});
    }

    const cleanupTransition = () => {
        if (activeTransitionId === transitionId) {
            clearTransitionInterrupt();
            activeTransition = null;
            if (document.documentElement.dataset.transition === kind) {
                delete document.documentElement.dataset.transition;
            }
        }
    };

    if (transition?.finished && typeof transition.finished.finally === 'function') {
        transition.finished.finally(cleanupTransition).catch(() => {});
    } else {
        cleanupTransition();
    }

    return true;
}

export function usePageEntrance(
    view: string,
    containerRef?: RefObject<ParentNode | null>,
) {
    useLayoutEffect(() => {
        if (
            typeof window === 'undefined' ||
            view === 'restoring' ||
            document.documentElement.dataset.transition === 'route' ||
            !isMotionAllowed()
        ) {
            return;
        }
        const root: ParentNode | null = containerRef ? containerRef.current : document;
        if (!root) {
            return;
        }
        const elements = root.querySelectorAll<HTMLElement>('[data-page-enter]');
        if (!elements.length) {
            return;
        }
        const animations: Animation[] = [];
        elements.forEach((element, index) => {
            if (typeof element.animate !== 'function') {
                return;
            }
            const animation = element.animate(
                [
                    { opacity: 0.4, transform: 'translate3d(0, 10px, 0)' },
                    { opacity: 1, transform: 'translate3d(0, 0, 0)' },
                ],
                {
                    duration: 240,
                    delay: Math.min(index, 6) * 35,
                    easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                    fill: 'backwards',
                },
            );
            animations.push(animation);
        });
        return () => {
            for (const animation of animations) {
                animation.cancel();
            }
        };
    }, [containerRef, view]);
}

export function scrollWorkspaceToTop() {
    if (typeof window !== 'undefined' && typeof window.scrollTo === 'function') {
        window.scrollTo({ top: 0 });
    }
}
