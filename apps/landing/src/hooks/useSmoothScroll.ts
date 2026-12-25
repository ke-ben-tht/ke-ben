import { useCallback, useEffect, useRef } from 'react';
import type Lenis from 'lenis';
import { readPrefersReducedMotion, subscribeReducedMotion } from './usePrefersReducedMotion';

const FINE_POINTER_QUERY = '(pointer: fine) and (hover: hover)';
const FALLBACK_SCROLL_OFFSET_PX = 76;
const LENIS_IDLE_PRELOAD_DELAY_MS = 1200;
const NATIVE_SCROLL_SETTLE_MS = 160;
const MAX_LENIS_INIT_RETRIES = 2;

type ScrollListener = (scrollY: number) => void;
type LenisConstructorType = typeof Lenis;
export type LenisModuleLoader = () => Promise<{ default: LenisConstructorType }>;

export interface ScrollSubscriber {
    read?: ScrollListener;
    write: ScrollListener;
}

export interface ScrollTargetOptions {
    immediate?: boolean;
}

const defaultLoadLenis: LenisModuleLoader = () => import('lenis');
const scrollSubscribers = new Set<ScrollSubscriber>();
let activeLenisInstance: Lenis | null = null;
let nativeScrollFrameId = 0;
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
    if (activeLenisInstance || nativeScrollFrameId) {
        return;
    }
    nativeScrollFrameId = window.requestAnimationFrame(() => {
        nativeScrollFrameId = 0;
        emitScroll(window.scrollY);
    });
}

function readScrollPaddingTop(): number {
    if (typeof window === 'undefined' || typeof window.getComputedStyle !== 'function') {
        return 0;
    }
    const parsed = Number.parseFloat(window.getComputedStyle(document.documentElement).scrollPaddingTop);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
}

function resolveTargetElement(target: string): HTMLElement | null {
    if (typeof document === 'undefined' || !target) {
        return null;
    }
    if (target.startsWith('#')) {
        const elementId = target.slice(1);
        if (elementId) {
            const byId = document.getElementById(elementId);
            if (byId) {
                return byId;
            }
        }
    }
    try {
        return document.querySelector<HTMLElement>(target);
    } catch {
        return null;
    }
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
            if (nativeScrollFrameId) {
                window.cancelAnimationFrame(nativeScrollFrameId);
                nativeScrollFrameId = 0;
            }
            lastEmittedScrollY = null;
        }
    };
}

export function useSmoothScroll(loadLenis: LenisModuleLoader = defaultLoadLenis) {
    const lenisRef = useRef<Lenis | null>(null);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const finePointerQuery =
            typeof window.matchMedia === 'function' ? window.matchMedia(FINE_POINTER_QUERY) : null;

        let reducedMotionActive = readPrefersReducedMotion();
        let activeLenis: Lenis | null = null;
        let cachedConstructor: LenisConstructorType | null = null;
        let lifecycleGeneration = 0;
        let visibilityBound = false;
        let wheelListenerBound = false;
        let pointerPrefetchBound = false;
        let nativeScrollTrackingBound = false;
        let nativeScrollActive = false;
        let pendingInstantiation = false;
        let importInFlight = false;
        let hasWheelInteracted = false;
        let initFailureCount = 0;
        let idlePreloadTimerId: number | null = null;
        let idleCallbackId: number | null = null;
        let scrollSettleTimerId: number | null = null;

        const isEligibleForLenis = () =>
            !reducedMotionActive &&
            Boolean(finePointerQuery?.matches) &&
            typeof ResizeObserver !== 'undefined';

        const clearIdlePreload = () => {
            if (idlePreloadTimerId !== null) {
                window.clearTimeout(idlePreloadTimerId);
                idlePreloadTimerId = null;
            }
            if (idleCallbackId !== null && typeof window.cancelIdleCallback === 'function') {
                window.cancelIdleCallback(idleCallbackId);
                idleCallbackId = null;
            }
        };

        const clearScrollSettleTimer = () => {
            if (scrollSettleTimerId !== null) {
                window.clearTimeout(scrollSettleTimerId);
                scrollSettleTimerId = null;
            }
        };

        const handleVisibility = () => {
            if (!activeLenis) {
                return;
            }
            if (document.hidden) {
                activeLenis.reset();
                return;
            }
            emitScroll(window.scrollY, true);
        };

        const unbindFirstWheel = () => {
            if (wheelListenerBound) {
                window.removeEventListener('wheel', handleFirstWheel);
                wheelListenerBound = false;
            }
        };

        const unbindPointerPrefetch = () => {
            if (pointerPrefetchBound) {
                window.removeEventListener('pointermove', handleFirstPointerMove);
                pointerPrefetchBound = false;
            }
        };

        const unbindNativeScrollTracking = () => {
            clearScrollSettleTimer();
            nativeScrollActive = false;
            if (nativeScrollTrackingBound) {
                window.removeEventListener('scroll', handleNativeScrollMotion);
                window.removeEventListener('scrollend', handleNativeScrollSettled);
                nativeScrollTrackingBound = false;
            }
        };

        const mountLenisInstance = (LenisConstructor: LenisConstructorType) => {
            if (activeLenis || !isEligibleForLenis()) {
                return;
            }
            pendingInstantiation = false;
            clearIdlePreload();
            unbindFirstWheel();
            unbindPointerPrefetch();
            unbindNativeScrollTracking();
            const lenis = new LenisConstructor({
                lerp: 0.1,
                wheelMultiplier: 0.95,
                smoothWheel: true,
                syncTouch: false,
                autoRaf: true,
            });
            lenis.on('scroll', (instance: Lenis) => {
                emitScroll(instance.scroll);
            });
            activeLenis = lenis;
            activeLenisInstance = lenis;
            lenisRef.current = lenis;
            if (!visibilityBound) {
                document.addEventListener('visibilitychange', handleVisibility);
                visibilityBound = true;
            }
        };

        function handleNativeScrollSettled() {
            clearScrollSettleTimer();
            nativeScrollActive = false;
            if (pendingInstantiation && cachedConstructor && !activeLenis && isEligibleForLenis()) {
                mountLenisInstance(cachedConstructor);
            }
        }

        function handleNativeScrollMotion() {
            if (activeLenis) {
                return;
            }
            nativeScrollActive = true;
            clearScrollSettleTimer();
            scrollSettleTimerId = window.setTimeout(handleNativeScrollSettled, NATIVE_SCROLL_SETTLE_MS);
        }

        const bindNativeScrollTracking = () => {
            if (nativeScrollTrackingBound || activeLenis || !isEligibleForLenis()) {
                return;
            }
            window.addEventListener('scroll', handleNativeScrollMotion, { passive: true });
            window.addEventListener('scrollend', handleNativeScrollSettled, { passive: true });
            nativeScrollTrackingBound = true;
        };

        const destroyLenis = () => {
            lifecycleGeneration += 1;
            clearIdlePreload();
            pendingInstantiation = false;
            importInFlight = false;
            unbindNativeScrollTracking();
            if (visibilityBound) {
                document.removeEventListener('visibilitychange', handleVisibility);
                visibilityBound = false;
            }
            if (activeLenis) {
                activeLenis.destroy();
                activeLenis = null;
            }
            activeLenisInstance = null;
            lenisRef.current = null;
        };

        const initLenis = (instantiateImmediatelyIfIdle: boolean) => {
            if (activeLenis || !isEligibleForLenis()) {
                return;
            }
            if (cachedConstructor) {
                if (!instantiateImmediatelyIfIdle) {
                    return;
                }
                if (nativeScrollActive) {
                    pendingInstantiation = true;
                    return;
                }
                mountLenisInstance(cachedConstructor);
                return;
            }
            if (instantiateImmediatelyIfIdle) {
                pendingInstantiation = true;
            }
            if (importInFlight) {
                return;
            }
            importInFlight = true;
            const currentGeneration = ++lifecycleGeneration;
            loadLenis().then(
                ({ default: LenisConstructor }) => {
                    importInFlight = false;
                    if (currentGeneration !== lifecycleGeneration || activeLenis || !isEligibleForLenis()) {
                        return;
                    }
                    cachedConstructor = LenisConstructor;
                    initFailureCount = 0;
                    if (!pendingInstantiation && !instantiateImmediatelyIfIdle) {
                        return;
                    }
                    if (nativeScrollActive) {
                        pendingInstantiation = true;
                        return;
                    }
                    mountLenisInstance(LenisConstructor);
                },
                () => {
                    importInFlight = false;
                    pendingInstantiation = false;
                    if (currentGeneration !== lifecycleGeneration) {
                        return;
                    }
                    initFailureCount += 1;
                    hasWheelInteracted = false;
                    if (initFailureCount <= MAX_LENIS_INIT_RETRIES) {
                        bindFirstWheel();
                    }
                },
            );
        };

        function handleFirstWheel() {
            wheelListenerBound = false;
            hasWheelInteracted = true;
            initLenis(true);
        }

        function handleFirstPointerMove() {
            pointerPrefetchBound = false;
            initLenis(false);
        }

        const bindFirstWheel = () => {
            if (wheelListenerBound || activeLenis || !isEligibleForLenis()) {
                return;
            }
            window.addEventListener('wheel', handleFirstWheel, { passive: true, once: true });
            wheelListenerBound = true;
        };

        const bindPointerPrefetch = () => {
            if (pointerPrefetchBound || activeLenis || cachedConstructor || !isEligibleForLenis()) {
                return;
            }
            window.addEventListener('pointermove', handleFirstPointerMove, { passive: true, once: true });
            pointerPrefetchBound = true;
        };

        const scheduleIdlePreload = () => {
            clearIdlePreload();
            if (activeLenis || !isEligibleForLenis()) {
                return;
            }
            idlePreloadTimerId = window.setTimeout(() => {
                idlePreloadTimerId = null;
                if (activeLenis || !isEligibleForLenis()) {
                    return;
                }
                if (typeof window.requestIdleCallback === 'function') {
                    idleCallbackId = window.requestIdleCallback(
                        () => {
                            idleCallbackId = null;
                            initLenis(true);
                        },
                        { timeout: 1000 },
                    );
                    return;
                }
                initLenis(true);
            }, LENIS_IDLE_PRELOAD_DELAY_MS);
        };

        bindNativeScrollTracking();
        bindFirstWheel();
        bindPointerPrefetch();
        scheduleIdlePreload();

        const handleEnvironmentChange = () => {
            if (!isEligibleForLenis()) {
                unbindFirstWheel();
                unbindPointerPrefetch();
                destroyLenis();
            } else {
                bindNativeScrollTracking();
                if (hasWheelInteracted) {
                    initLenis(true);
                } else {
                    bindFirstWheel();
                    bindPointerPrefetch();
                    scheduleIdlePreload();
                }
            }
            emitScroll(window.scrollY, true);
        };

        const unsubscribeReducedMotion = subscribeReducedMotion((nextReduced) => {
            reducedMotionActive = nextReduced;
            handleEnvironmentChange();
        });
        finePointerQuery?.addEventListener?.('change', handleEnvironmentChange);

        return () => {
            unsubscribeReducedMotion();
            finePointerQuery?.removeEventListener?.('change', handleEnvironmentChange);
            unbindFirstWheel();
            unbindPointerPrefetch();
            destroyLenis();
        };
    }, [loadLenis]);

    const scrollToTarget = useCallback((target: string | number, options?: ScrollTargetOptions) => {
        const prefersReducedMotion = readPrefersReducedMotion();
        const immediate = Boolean(options?.immediate) || prefersReducedMotion;
        const scrollPaddingTop = readScrollPaddingTop();

        if (typeof target === 'number') {
            if (lenisRef.current) {
                lenisRef.current.scrollTo(target, immediate ? { immediate: true } : { duration: 0.95 });
                return;
            }
            window.scrollTo({ top: target, behavior: immediate ? 'auto' : 'smooth' });
            return;
        }

        const element = resolveTargetElement(target);
        if (!element) {
            return;
        }

        if (lenisRef.current) {
            const offset = scrollPaddingTop === 0 ? -FALLBACK_SCROLL_OFFSET_PX : 0;
            lenisRef.current.scrollTo(
                element,
                immediate ? { offset, immediate: true } : { offset, duration: 0.95 },
            );
            return;
        }

        const offset = scrollPaddingTop > 0 ? scrollPaddingTop : FALLBACK_SCROLL_OFFSET_PX;
        const top = Math.max(0, element.getBoundingClientRect().top + window.scrollY - offset);
        window.scrollTo({ top, behavior: immediate ? 'auto' : 'smooth' });
    }, []);

    const resizeScroll = useCallback(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const lenis = lenisRef.current as (Lenis & { resize?: () => void }) | null;
        lenis?.resize?.();
        emitScroll(window.scrollY, true);
    }, []);

    return { scrollToTarget, resizeScroll };
}
