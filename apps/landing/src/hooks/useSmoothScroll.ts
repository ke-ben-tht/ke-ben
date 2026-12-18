import { useCallback, useEffect, useRef } from 'react';
import Lenis from 'lenis';

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const SCROLL_IDLE_SLEEP_MS = 240;
const SCROLL_KEYS = new Set(['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' ']);

type ScrollListener = (scrollY: number) => void;

export interface ScrollSubscriber {
    read?: ScrollListener;
    write: ScrollListener;
}

const scrollSubscribers = new Set<ScrollSubscriber>();
let activeLenisInstance: Lenis | null = null;
let nativeScrollRafId = 0;
let lastEmittedScrollY: number | null = null;

function emitScroll(scrollY: number, force = false): void {
    if (!force && lastEmittedScrollY !== null && Math.abs(scrollY - lastEmittedScrollY) < 0.05) {
        return;
    }
    lastEmittedScrollY = scrollY;
    for (const subscriber of scrollSubscribers) {
        subscriber.read?.(scrollY);
    }
    for (const subscriber of scrollSubscribers) {
        subscriber.write(scrollY);
    }
}

function handleNativeScroll(): void {
    if (activeLenisInstance || nativeScrollRafId) {
        return;
    }
    nativeScrollRafId = window.requestAnimationFrame(() => {
        nativeScrollRafId = 0;
        emitScroll(window.scrollY);
    });
}

export function subscribeScroll(listener: ScrollListener | ScrollSubscriber): () => void {
    const subscriber: ScrollSubscriber = typeof listener === 'function' ? { write: listener } : listener;
    if (scrollSubscribers.size === 0 && typeof window !== 'undefined') {
        window.addEventListener('scroll', handleNativeScroll, { passive: true });
    }
    scrollSubscribers.add(subscriber);
    return () => {
        scrollSubscribers.delete(subscriber);
        if (scrollSubscribers.size === 0 && typeof window !== 'undefined') {
            window.removeEventListener('scroll', handleNativeScroll);
            if (nativeScrollRafId) {
                window.cancelAnimationFrame(nativeScrollRafId);
                nativeScrollRafId = 0;
            }
            lastEmittedScrollY = null;
        }
    };
}

export function useSmoothScroll() {
    const lenisRef = useRef<Lenis | null>(null);
    const wakeRafRef = useRef<(() => void) | null>(null);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const mediaQuery =
            typeof window.matchMedia === 'function' ? window.matchMedia(REDUCED_MOTION_QUERY) : null;

        let activeLenis: Lenis | null = null;
        let rafId = 0;
        let lastMotionAt = 0;

        const pauseRaf = () => {
            if (rafId) {
                window.cancelAnimationFrame(rafId);
                rafId = 0;
            }
        };

        const tick = (nowMs: number) => {
            rafId = 0;
            if (!activeLenis || document.hidden) {
                return;
            }
            activeLenis.raf(nowMs);
            if (activeLenis.isScrolling || Math.abs(activeLenis.velocity) > 0.01) {
                lastMotionAt = nowMs;
            }
            if (nowMs - lastMotionAt <= SCROLL_IDLE_SLEEP_MS) {
                rafId = window.requestAnimationFrame(tick);
            }
        };

        const wakeRaf = () => {
            if (!activeLenis || document.hidden) {
                return;
            }
            lastMotionAt = performance.now();
            if (!rafId) {
                rafId = window.requestAnimationFrame(tick);
            }
        };

        const handleKeyWake = (event: KeyboardEvent) => {
            if (SCROLL_KEYS.has(event.key)) {
                wakeRaf();
            }
        };

        const handleVisibility = () => {
            if (document.hidden) {
                pauseRaf();
            }
        };

        const detachWakeListeners = () => {
            window.removeEventListener('wheel', wakeRaf);
            window.removeEventListener('touchstart', wakeRaf);
            window.removeEventListener('touchmove', wakeRaf);
            window.removeEventListener('scroll', wakeRaf);
            window.removeEventListener('keydown', handleKeyWake);
            document.removeEventListener('visibilitychange', handleVisibility);
        };

        const attachWakeListeners = () => {
            window.addEventListener('wheel', wakeRaf, { passive: true });
            window.addEventListener('touchstart', wakeRaf, { passive: true });
            window.addEventListener('touchmove', wakeRaf, { passive: true });
            window.addEventListener('scroll', wakeRaf, { passive: true });
            window.addEventListener('keydown', handleKeyWake, { passive: true });
            document.addEventListener('visibilitychange', handleVisibility);
        };

        const destroyLenis = () => {
            pauseRaf();
            detachWakeListeners();
            if (activeLenis) {
                activeLenis.destroy();
                activeLenis = null;
            }
            activeLenisInstance = null;
            lenisRef.current = null;
            wakeRafRef.current = null;
        };

        const initLenis = () => {
            if (activeLenis || mediaQuery?.matches || typeof ResizeObserver === 'undefined') {
                return;
            }
            const lenis = new Lenis({
                lerp: 0.1,
                wheelMultiplier: 0.95,
                smoothWheel: true,
                syncTouch: false,
                autoRaf: false,
            });
            lenis.on('scroll', (instance: Lenis) => {
                emitScroll(instance.scroll);
            });
            activeLenis = lenis;
            activeLenisInstance = lenis;
            lenisRef.current = lenis;
            wakeRafRef.current = wakeRaf;
            attachWakeListeners();
        };

        initLenis();

        const handleMotionChange = () => {
            if (mediaQuery?.matches) {
                destroyLenis();
            } else {
                initLenis();
            }
            emitScroll(window.scrollY, true);
        };

        mediaQuery?.addEventListener?.('change', handleMotionChange);

        return () => {
            mediaQuery?.removeEventListener?.('change', handleMotionChange);
            destroyLenis();
        };
    }, []);

    const scrollToTarget = useCallback((target: string | number) => {
        const reduceMotion =
            typeof window !== 'undefined' &&
            typeof window.matchMedia === 'function' &&
            Boolean(window.matchMedia(REDUCED_MOTION_QUERY)?.matches);

        if (lenisRef.current && !reduceMotion) {
            wakeRafRef.current?.();
            lenisRef.current.scrollTo(target, {
                offset: typeof target === 'string' ? -72 : 0,
                duration: 0.95,
            });
            return;
        }

        if (typeof target === 'number') {
            window.scrollTo({ top: target, behavior: 'auto' });
            return;
        }

        const element = document.querySelector<HTMLElement>(target);
        if (element) {
            const top = Math.max(0, element.getBoundingClientRect().top + window.scrollY - 72);
            window.scrollTo({ top, behavior: 'auto' });
        }
    }, []);

    return { scrollToTarget };
}
