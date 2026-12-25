import { useCallback, useEffect, useRef, type RefObject } from 'react';
import { readPrefersReducedMotion } from './usePrefersReducedMotion';
import type { LandingRoute } from '../i18n/types';

export const ROUTE_TRANSITION_CHARGE_MS = 2250;
export const ROUTE_TRANSITION_RELEASE_MS = 750;
export const ROUTE_TRANSITION_TOTAL_MS = ROUTE_TRANSITION_CHARGE_MS + ROUTE_TRANSITION_RELEASE_MS;

const FLASH_PEAK_OPACITY = 0.98;
const FLASH_RAMP_START_RATIO = 0.74;
const AFTERSHOCK_RATIO = 0.36;

const END_PHASE_X1 = ROUTE_TRANSITION_CHARGE_MS * 0.078;
const END_PHASE_X2 = ROUTE_TRANSITION_CHARGE_MS * 0.125;
const END_PHASE_Y1 = ROUTE_TRANSITION_CHARGE_MS * 0.09;
const END_PHASE_Y2 = ROUTE_TRANSITION_CHARGE_MS * 0.142;
const END_PHASE_ROT = ROUTE_TRANSITION_CHARGE_MS * 0.068;

export interface RouteTremorFrame {
    offsetX: number;
    offsetY: number;
    rotationDeg: number;
    stageScale: number;
    vignetteOpacity: number;
    vignetteScale: number;
    flashOpacity: number;
    shouldCommit: boolean;
}

export interface RouteTransitionOptions {
    currentRoute: LandingRoute;
    headerRef: RefObject<HTMLElement | null>;
    stageRef: RefObject<HTMLElement | null>;
    overlayRef: RefObject<HTMLDivElement | null>;
    vignetteRef: RefObject<HTMLDivElement | null>;
    flashRef: RefObject<HTMLDivElement | null>;
    onCommitRoute: (nextRoute: LandingRoute) => void;
}

export function computeRouteTremorFrame(elapsedMs: number, viewportWidth: number): RouteTremorFrame {
    const safeElapsed = Math.max(0, elapsedMs);
    const amplitudeScale = Math.min(1, Math.max(0.56, viewportWidth / 768));

    if (safeElapsed < ROUTE_TRANSITION_CHARGE_MS) {
        const progress = safeElapsed / ROUTE_TRANSITION_CHARGE_MS;
        const charge = Math.pow(progress, 2.2);
        const phaseX1 = safeElapsed * (0.042 + 0.036 * progress);
        const phaseX2 = safeElapsed * (0.071 + 0.054 * progress);
        const phaseY1 = safeElapsed * (0.049 + 0.041 * progress);
        const phaseY2 = safeElapsed * (0.083 + 0.059 * progress);
        const phaseRot = safeElapsed * (0.037 + 0.031 * progress);

        const offsetX = (Math.sin(phaseX1) * 16.5 + Math.cos(phaseX2) * 7.5) * charge * amplitudeScale;
        const offsetY = (Math.cos(phaseY1) * 13 + Math.sin(phaseY2) * 6) * charge * amplitudeScale;
        const rotationDeg = Math.sin(phaseRot) * 1.85 * charge * amplitudeScale;
        const stageScale = 1 + 0.052 * charge;

        const vignettePulse = 1 + 0.06 * Math.sin(safeElapsed * 0.016) * progress;
        const vignetteOpacity = Math.min(1, Math.pow(progress, 1.45) * 1.06 * vignettePulse);
        const vignetteScale = 1.08 - 0.08 * charge;

        const flashRatio =
            progress > FLASH_RAMP_START_RATIO
                ? (progress - FLASH_RAMP_START_RATIO) / (1 - FLASH_RAMP_START_RATIO)
                : 0;
        const flashSmooth = flashRatio * flashRatio * (3 - 2 * flashRatio);
        const flashOpacity = flashSmooth * FLASH_PEAK_OPACITY;

        return {
            offsetX,
            offsetY,
            rotationDeg,
            stageScale,
            vignetteOpacity,
            vignetteScale,
            flashOpacity,
            shouldCommit: false,
        };
    }

    const elapsedAfter = safeElapsed - ROUTE_TRANSITION_CHARGE_MS;
    const releaseProgress = Math.min(1, elapsedAfter / ROUTE_TRANSITION_RELEASE_MS);
    const inverseRelease = 1 - releaseProgress;
    const easeOut = Math.pow(inverseRelease, 3.2);
    const aftershockRatio =
        releaseProgress < AFTERSHOCK_RATIO ? 1 - releaseProgress / AFTERSHOCK_RATIO : 0;
    const aftershock = aftershockRatio * aftershockRatio * aftershockRatio;

    const offsetX =
        (Math.sin(END_PHASE_X1 + elapsedAfter * 0.088) * 9.5 +
            Math.cos(END_PHASE_X2 + elapsedAfter * 0.13) * 4.2) *
        aftershock *
        amplitudeScale;
    const offsetY =
        (Math.cos(END_PHASE_Y1 + elapsedAfter * 0.096) * 7.5 +
            Math.sin(END_PHASE_Y2 + elapsedAfter * 0.145) * 3.4) *
        aftershock *
        amplitudeScale;
    const rotationDeg =
        Math.sin(END_PHASE_ROT + elapsedAfter * 0.072) * 0.9 * aftershock * amplitudeScale;
    const stageScale = 1 + 0.038 * easeOut;

    const vignetteOpacity = 0.96 * Math.pow(inverseRelease, 2.2);
    const vignetteScale = 1 + 0.06 * releaseProgress;
    const flashSmoothOut = inverseRelease * inverseRelease * (3 - 2 * inverseRelease);
    const flashOpacity = FLASH_PEAK_OPACITY * Math.pow(flashSmoothOut, 1.35);

    return {
        offsetX,
        offsetY,
        rotationDeg,
        stageScale,
        vignetteOpacity,
        vignetteScale,
        flashOpacity,
        shouldCommit: true,
    };
}

export function useRouteTransition({
    currentRoute,
    headerRef,
    stageRef,
    overlayRef,
    vignetteRef,
    flashRef,
    onCommitRoute,
}: RouteTransitionOptions): {
    startRouteTransition: (nextRoute: LandingRoute) => void;
    cancelRouteTransition: () => void;
} {
    const onCommitRouteRef = useRef(onCommitRoute);
    onCommitRouteRef.current = onCommitRoute;

    const activeFrameIdRef = useRef<number | null>(null);
    const activeTargetRouteRef = useRef<LandingRoute | null>(null);
    const hasCommittedRef = useRef(false);
    const visibilityHandlerRef = useRef<(() => void) | null>(null);
    const previousRouteRef = useRef<LandingRoute>(currentRoute);

    const resetVisualState = useCallback(() => {
        const header = headerRef.current;
        if (header) {
            header.style.transform = '';
            header.style.willChange = '';
        }
        const stage = stageRef.current;
        if (stage) {
            stage.style.transform = '';
            stage.style.transformOrigin = '';
            stage.style.willChange = '';
        }
        const overlay = overlayRef.current;
        if (overlay) {
            overlay.classList.remove('route-switch-overlay--active');
        }
        const vignette = vignetteRef.current;
        if (vignette) {
            vignette.style.opacity = '';
            vignette.style.transform = '';
        }
        const flash = flashRef.current;
        if (flash) {
            flash.style.opacity = '';
        }
    }, [flashRef, headerRef, overlayRef, stageRef, vignetteRef]);

    const stopActiveAnimation = useCallback(() => {
        if (activeFrameIdRef.current !== null && typeof window !== 'undefined') {
            window.cancelAnimationFrame(activeFrameIdRef.current);
            activeFrameIdRef.current = null;
        }
        if (visibilityHandlerRef.current && typeof document !== 'undefined') {
            document.removeEventListener('visibilitychange', visibilityHandlerRef.current);
            visibilityHandlerRef.current = null;
        }
        activeTargetRouteRef.current = null;
        hasCommittedRef.current = false;
        resetVisualState();
    }, [resetVisualState]);

    useEffect(() => {
        if (previousRouteRef.current === currentRoute) {
            return;
        }
        previousRouteRef.current = currentRoute;
        if (activeTargetRouteRef.current !== null && currentRoute !== activeTargetRouteRef.current) {
            stopActiveAnimation();
        }
    }, [currentRoute, stopActiveAnimation]);

    useEffect(() => stopActiveAnimation, [stopActiveAnimation]);

    const startRouteTransition = useCallback(
        (nextRoute: LandingRoute) => {
            if (activeTargetRouteRef.current === nextRoute) {
                return;
            }
            if (
                typeof window === 'undefined' ||
                typeof window.requestAnimationFrame !== 'function' ||
                readPrefersReducedMotion() ||
                (typeof document !== 'undefined' && document.hidden)
            ) {
                stopActiveAnimation();
                onCommitRouteRef.current(nextRoute);
                return;
            }

            stopActiveAnimation();

            activeTargetRouteRef.current = nextRoute;
            hasCommittedRef.current = false;

            const header = headerRef.current;
            const stage = stageRef.current;
            const overlay = overlayRef.current;
            const viewportHeight = window.innerHeight || 800;

            if (header) {
                header.style.willChange = 'transform';
            }
            if (stage) {
                stage.style.willChange = 'transform';
                stage.style.transformOrigin = `50% ${Math.round(window.scrollY + viewportHeight * 0.5)}px`;
            }
            if (overlay) {
                overlay.classList.add('route-switch-overlay--active');
            }

            const handleVisibilityChange = () => {
                if (typeof document === 'undefined' || !document.hidden) {
                    return;
                }
                const pendingTarget = activeTargetRouteRef.current;
                const alreadyCommitted = hasCommittedRef.current;
                stopActiveAnimation();
                if (pendingTarget && !alreadyCommitted) {
                    onCommitRouteRef.current(pendingTarget);
                }
            };
            visibilityHandlerRef.current = handleVisibilityChange;
            if (typeof document !== 'undefined') {
                document.addEventListener('visibilitychange', handleVisibilityChange);
            }

            let startTimestamp = -1;

            const step = (timestamp: number) => {
                if (activeTargetRouteRef.current !== nextRoute) {
                    return;
                }
                if (startTimestamp < 0) {
                    startTimestamp = timestamp;
                }
                const elapsed = Math.max(0, timestamp - startTimestamp);
                const frame = computeRouteTremorFrame(elapsed, window.innerWidth || 1280);

                if (frame.shouldCommit && !hasCommittedRef.current) {
                    hasCommittedRef.current = true;
                    onCommitRouteRef.current(nextRoute);
                    const currentStage = stageRef.current;
                    if (currentStage) {
                        const freshHeight = window.innerHeight || 800;
                        currentStage.style.transformOrigin = `50% ${Math.round(freshHeight * 0.5)}px`;
                    }
                }

                const offsetX = frame.offsetX.toFixed(2);
                const offsetY = frame.offsetY.toFixed(2);
                const rotation = frame.rotationDeg.toFixed(3);
                const headerRotation = (frame.rotationDeg * 0.45).toFixed(3);
                const scale = frame.stageScale.toFixed(4);

                const currentStage = stageRef.current;
                if (currentStage) {
                    currentStage.style.transform = `translate3d(${offsetX}px, ${offsetY}px, 0) rotate(${rotation}deg) scale(${scale})`;
                }
                const currentHeader = headerRef.current;
                if (currentHeader) {
                    currentHeader.style.transform = `translate3d(${offsetX}px, ${offsetY}px, 0) rotate(${headerRotation}deg) scale(${scale})`;
                }
                const currentVignette = vignetteRef.current;
                if (currentVignette) {
                    currentVignette.style.opacity = frame.vignetteOpacity.toFixed(3);
                    currentVignette.style.transform = `scale(${frame.vignetteScale.toFixed(4)})`;
                }
                const currentFlash = flashRef.current;
                if (currentFlash) {
                    currentFlash.style.opacity = frame.flashOpacity.toFixed(3);
                }

                if (elapsed >= ROUTE_TRANSITION_TOTAL_MS) {
                    stopActiveAnimation();
                    return;
                }

                activeFrameIdRef.current = window.requestAnimationFrame(step);
            };

            activeFrameIdRef.current = window.requestAnimationFrame(step);
        },
        [flashRef, headerRef, overlayRef, stageRef, stopActiveAnimation, vignetteRef],
    );

    return {
        startRouteTransition,
        cancelRouteTransition: stopActiveAnimation,
    };
}
