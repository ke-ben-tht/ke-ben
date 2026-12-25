import {
    useCallback,
    useEffect,
    useLayoutEffect,
    useRef,
    type RefObject,
} from 'react';
import { isMotionAllowed } from '../motion';
import { isCoarsePointerDevice } from '../ux';
import {
    blinkTotalSeconds,
    getOrCreateShieldSpringRig,
    NEUTRAL_SHIELD_POSE,
    runElementAnimation,
    type ShieldSpringRig,
} from './shieldSpringEngine';

const MOTION_ALLOWED = '(prefers-reduced-motion: no-preference)';
const COARSE_POINTER = '(pointer: coarse)';

const MAX_TRACKED_CHARS = 22;
const STOP_TYPING_DELAY_MS = 520;
const FOCUS_IDLE_DELAY_MS = 850;
const WANDER_AWAY_DELAY_MS = 2800;
const MAX_AUTO_WANDER_STEPS = 2;
const HOVER_ENTER_PADDING = 36;
const HOVER_EXIT_PADDING = 58;
const HOVER_DODGE_COOLDOWN_MS = 420;
const BLINK_HOLD_SECONDS = 0.085;
const BLINK_DURATION_MS = Math.ceil(blinkTotalSeconds(BLINK_HOLD_SECONDS) * 1000) + 40;
const IDLE_STEP_DELAYS_MS = [3800, 5200, 6000] as const;
const MAX_IDLE_CYCLES = 3;

export interface ShieldIntroControls {
    skipIntro: () => void;
    playGlance: () => void;
}

export interface ShieldPasswordWatchState {
    isFocused: boolean;
    caretIndex?: number;
    length: number;
    revealed: boolean;
}

interface DodgePose {
    eyeX: number;
    eyeY: number;
    tilt: number;
    liftY: number;
    smileScaleX: number;
    smileScaleY: number;
    smileY: number;
}

interface SequenceHandle {
    isActive: () => boolean;
    cancel: () => void;
    finish: () => void;
}

interface IdleLoopHandle {
    pause: () => void;
    resume: () => void;
    kill: () => void;
}

const LEFT_DODGE_POSES: readonly DodgePose[] = [
    { eyeX: -54, eyeY: -42, tilt: -5.4, liftY: -10, smileScaleX: 0.44, smileScaleY: 0.72, smileY: -14 },
    { eyeX: -56, eyeY: -14, tilt: -4.2, liftY: -6, smileScaleX: 0.62, smileScaleY: 0.84, smileY: -6 },
    { eyeX: -48, eyeY: -46, tilt: -6, liftY: -12, smileScaleX: 0.4, smileScaleY: 0.7, smileY: -16 },
];

const RIGHT_DODGE_POSES: readonly DodgePose[] = [
    { eyeX: 56, eyeY: -42, tilt: 5.4, liftY: -10, smileScaleX: 0.44, smileScaleY: 0.72, smileY: -14 },
    { eyeX: 58, eyeY: -14, tilt: 4.2, liftY: -6, smileScaleX: 0.62, smileScaleY: 0.84, smileY: -6 },
    { eyeX: 50, eyeY: -46, tilt: 6, liftY: -12, smileScaleX: 0.4, smileScaleY: 0.7, smileY: -16 },
];

function createSequenceRunner(
    onCancel?: () => void,
    onFinish?: () => void,
): {
    schedule: (delayMs: number, action: () => void) => void;
    markDone: () => void;
    handle: SequenceHandle;
} {
    let active = true;
    const timers: number[] = [];

    const clearTimers = () => {
        for (const timer of timers) {
            window.clearTimeout(timer);
        }
        timers.length = 0;
    };

    const schedule = (delayMs: number, action: () => void) => {
        if (!active) {
            return;
        }
        if (delayMs <= 0) {
            action();
            return;
        }
        const timerId = window.setTimeout(() => {
            if (!active) {
                return;
            }
            action();
        }, delayMs);
        timers.push(timerId);
    };

    const markDone = () => {
        active = false;
        clearTimers();
    };

    const handle: SequenceHandle = {
        isActive: () => active,
        cancel: () => {
            if (!active) {
                return;
            }
            active = false;
            clearTimers();
            onCancel?.();
        },
        finish: () => {
            if (!active) {
                return;
            }
            active = false;
            clearTimers();
            onFinish?.();
        },
    };

    return { schedule, markDone, handle };
}

function applyDodgePoseToRig(rig: ShieldSpringRig, pose: DodgePose): void {
    rig.setTarget(
        {
            eyesClosedAmount: 0,
            eyeX: pose.eyeX,
            eyeY: pose.eyeY,
            smileX: pose.eyeX * 0.26,
            smileY: pose.smileY,
            smileScaleX: pose.smileScaleX,
            smileScaleY: pose.smileScaleY,
            bodyRotation: pose.tilt,
            bodyX: pose.eyeX * 0.12,
            bodyY: pose.liftY,
            bodyScale: 1,
        },
        {
            eyeResponse: 0.22,
            eyeDamping: 0.72,
            smileResponse: 0.22,
            smileDamping: 0.86,
            bodyResponse: 0.26,
            bodyDamping: 0.68,
        },
    );
}

function resetRigToNeutral(rig: ShieldSpringRig, immediate = false): void {
    if (immediate) {
        rig.snap(NEUTRAL_SHIELD_POSE);
        return;
    }
    rig.setTarget(NEUTRAL_SHIELD_POSE, {
        bodyResponse: 0.32,
        bodyDamping: 0.9,
        eyeResponse: 0.28,
        eyeDamping: 0.9,
        smileResponse: 0.3,
        smileDamping: 0.9,
        eyesClosedResponse: 0.14,
    });
}

function runGlanceAndBlink(
    rig: ShieldSpringRig,
    direction: 'left-first' | 'right-first' = 'left-first',
    onComplete?: () => void,
): SequenceHandle {
    const firstX = direction === 'left-first' ? -52 : 52;
    const secondX = direction === 'left-first' ? 54 : -48;
    const firstY = direction === 'left-first' ? -10 : 8;
    const secondY = direction === 'left-first' ? -10 : -16;
    const firstTilt = direction === 'left-first' ? -2 : 2;
    const secondTilt = direction === 'left-first' ? 2.2 : -1.8;

    const runner = createSequenceRunner(undefined, () => {
        rig.snap(NEUTRAL_SHIELD_POSE);
        onComplete?.();
    });

    rig.setTarget(
        {
            eyesClosedAmount: 0,
            eyeX: firstX,
            eyeY: firstY,
            smileX: firstX * 0.34,
            smileY: firstY * 0.3,
            smileScaleX: 1,
            smileScaleY: 1,
            bodyX: 0,
            bodyY: 0,
            bodyRotation: firstTilt,
            bodyScale: 1,
        },
        {
            eyeResponse: 0.28,
            eyeDamping: 0.76,
            smileResponse: 0.28,
            bodyResponse: 0.32,
        },
    );

    runner.schedule(640, () => {
        rig.setTarget(
            {
                eyeX: secondX,
                eyeY: secondY,
                smileX: secondX * 0.34,
                smileY: secondY * 0.3,
                bodyRotation: secondTilt,
            },
            {
                eyeResponse: 0.3,
                eyeDamping: 0.76,
                smileResponse: 0.3,
                bodyResponse: 0.34,
            },
        );
    });

    runner.schedule(1340, () => {
        resetRigToNeutral(rig, false);
    });

    runner.schedule(1800, () => {
        rig.triggerBlink(BLINK_HOLD_SECONDS);
    });

    runner.schedule(1800 + BLINK_DURATION_MS, () => {
        runner.markDone();
        onComplete?.();
    });

    return runner.handle;
}

function runSingleBlink(
    rig: ShieldSpringRig,
    onComplete?: () => void,
): SequenceHandle {
    const runner = createSequenceRunner(undefined, () => {
        rig.snap(NEUTRAL_SHIELD_POSE);
        onComplete?.();
    });

    rig.triggerBlink(BLINK_HOLD_SECONDS);
    runner.schedule(BLINK_DURATION_MS, () => {
        runner.markDone();
        onComplete?.();
    });

    return runner.handle;
}

function startIdleLoop(rig: ShieldSpringRig): IdleLoopHandle {
    let timerId: number | null = null;
    let activeSequence: SequenceHandle | null = null;
    let stepIndex = 0;
    let stopped = false;
    let windowFocused = typeof document.hasFocus === 'function' ? document.hasFocus() : true;

    const clearTimer = () => {
        if (timerId !== null) {
            window.clearTimeout(timerId);
            timerId = null;
        }
    };

    const scheduleStep = () => {
        if (stopped || document.hidden || !windowFocused || stepIndex >= MAX_IDLE_CYCLES) {
            return;
        }
        clearTimer();
        const delayMs = IDLE_STEP_DELAYS_MS[stepIndex % IDLE_STEP_DELAYS_MS.length];
        timerId = window.setTimeout(() => {
            timerId = null;
            if (stopped || document.hidden || !windowFocused || stepIndex >= MAX_IDLE_CYCLES) {
                return;
            }
            const currentStep = stepIndex % 3;
            const handleComplete = () => {
                activeSequence = null;
                stepIndex += 1;
                scheduleStep();
            };
            if (currentStep === 0) {
                activeSequence = runGlanceAndBlink(rig, 'left-first', handleComplete);
            } else if (currentStep === 1) {
                activeSequence = runGlanceAndBlink(rig, 'right-first', handleComplete);
            } else {
                activeSequence = runSingleBlink(rig, handleComplete);
            }
        }, delayMs);
    };

    const pauseLoop = (snapToNeutral: boolean) => {
        clearTimer();
        if (activeSequence) {
            activeSequence.cancel();
            activeSequence = null;
            if (snapToNeutral) {
                resetRigToNeutral(rig, true);
            }
        }
    };

    const handleVisibility = () => {
        if (document.hidden) {
            pauseLoop(true);
            return;
        }
        if (!activeSequence && windowFocused) {
            scheduleStep();
        }
    };

    const handleBlur = () => {
        windowFocused = false;
        pauseLoop(true);
    };

    const handleFocus = () => {
        windowFocused = true;
        if (!activeSequence && !document.hidden) {
            scheduleStep();
        }
    };

    document.addEventListener('visibilitychange', handleVisibility);
    window.addEventListener('blur', handleBlur);
    window.addEventListener('focus', handleFocus);
    scheduleStep();

    return {
        pause: () => pauseLoop(false),
        resume: scheduleStep,
        kill: () => {
            if (stopped) {
                return;
            }
            stopped = true;
            pauseLoop(false);
            document.removeEventListener('visibilitychange', handleVisibility);
            window.removeEventListener('blur', handleBlur);
            window.removeEventListener('focus', handleFocus);
        },
    };
}

function computePeekPose(caretIndex: number) {
    const clamped = Math.max(0, Math.min(caretIndex, MAX_TRACKED_CHARS));
    const ratio = clamped / MAX_TRACKED_CHARS;
    const eyeX = -54 + ratio * 112;
    const eyeY = 36;
    const tilt = (ratio - 0.5) * 6;
    const smileX = eyeX * 0.34;
    return { eyeX, eyeY, tilt, smileX };
}

function useShieldHoverAvoidance(
    artworkRef: RefObject<HTMLDivElement | null>,
    options: {
        isPasswordFocused: boolean;
        isIntroRunning: () => boolean;
        isPeeking?: () => boolean;
        onPauseIdle: () => void;
        onResumeIdle: () => void;
        onCaughtPeeking?: (awaySide: -1 | 1) => void;
    },
) {
    const hoverActiveRef = useRef(false);
    const hoverDirectionRef = useRef<-1 | 1>(1);
    const dodgeCountRef = useRef(0);
    const lastDodgeAtRef = useRef(0);
    const hoverSequenceRef = useRef<SequenceHandle | null>(null);
    const settleTimerRef = useRef<number | null>(null);
    const optionsRef = useRef(options);
    optionsRef.current = options;

    const clearSettleTimer = useCallback(() => {
        if (settleTimerRef.current !== null) {
            window.clearTimeout(settleTimerRef.current);
            settleTimerRef.current = null;
        }
    }, []);

    const cancelHoverAnimation = useCallback(() => {
        clearSettleTimer();
        hoverSequenceRef.current?.cancel();
        hoverSequenceRef.current = null;
    }, [clearSettleTimer]);

    useEffect(() => {
        if (options.isPasswordFocused) {
            hoverActiveRef.current = false;
            cancelHoverAnimation();
        }
    }, [cancelHoverAnimation, options.isPasswordFocused]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }

        const runHoverDodge = (rig: ShieldSpringRig, awaySide: -1 | 1) => {
            const poses = awaySide < 0 ? LEFT_DODGE_POSES : RIGHT_DODGE_POSES;
            const pose = poses[dodgeCountRef.current % poses.length];
            dodgeCountRef.current += 1;
            hoverDirectionRef.current = awaySide;
            lastDodgeAtRef.current = performance.now();

            cancelHoverAnimation();
            applyDodgePoseToRig(rig, pose);

            const runner = createSequenceRunner();
            runner.schedule(320, () => {
                rig.triggerBlink(BLINK_HOLD_SECONDS);
            });
            runner.schedule(320 + BLINK_DURATION_MS, () => {
                runner.markDone();
                if (hoverSequenceRef.current === runner.handle) {
                    hoverSequenceRef.current = null;
                }
            });
            hoverSequenceRef.current = runner.handle;
        };

        const releaseHover = () => {
            if (!hoverActiveRef.current) {
                return;
            }
            hoverActiveRef.current = false;
            clearSettleTimer();

            if (optionsRef.current.isPasswordFocused || !isMotionAllowed()) {
                cancelHoverAnimation();
                return;
            }

            settleTimerRef.current = window.setTimeout(() => {
                settleTimerRef.current = null;
                if (hoverActiveRef.current || optionsRef.current.isPasswordFocused) {
                    return;
                }
                const artwork = artworkRef.current;
                const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
                if (!rig) {
                    return;
                }
                hoverSequenceRef.current?.cancel();
                hoverSequenceRef.current = null;
                resetRigToNeutral(rig, false);

                const runner = createSequenceRunner();
                runner.schedule(240, () => {
                    rig.triggerBlink(BLINK_HOLD_SECONDS);
                });
                runner.schedule(240 + BLINK_DURATION_MS, () => {
                    runner.markDone();
                    if (hoverSequenceRef.current === runner.handle) {
                        hoverSequenceRef.current = null;
                    }
                    if (!hoverActiveRef.current && !optionsRef.current.isPasswordFocused) {
                        optionsRef.current.onResumeIdle();
                    }
                });
                hoverSequenceRef.current = runner.handle;
            }, 220);
        };

        let cachedRect: { left: number; top: number; width: number; height: number } | null = null;
        let rectDirty = true;
        let cachedArtwork: HTMLDivElement | null = null;
        let cachedRig: ShieldSpringRig | null = null;
        let pointerFrameId = 0;
        let queuedPointerX = 0;
        let queuedPointerY = 0;
        let hasQueuedPointer = false;

        const invalidateRect = () => {
            rectDirty = true;
        };

        const resolveRig = (artwork: HTMLDivElement): ShieldSpringRig | null => {
            if (cachedArtwork === artwork && cachedRig && cachedRig.isConnected()) {
                return cachedRig;
            }
            cachedArtwork = artwork;
            cachedRig = getOrCreateShieldSpringRig(artwork);
            return cachedRig;
        };

        const readArtworkRect = (artwork: HTMLDivElement) => {
            if (rectDirty || !cachedRect) {
                const measured = artwork.getBoundingClientRect();
                cachedRect = {
                    left: measured.left,
                    top: measured.top,
                    width: measured.width,
                    height: measured.height,
                };
                rectDirty = false;
            }
            return cachedRect;
        };

        const processPointerMove = (clientX: number, clientY: number) => {
            if (document.hidden || !isMotionAllowed()) {
                return;
            }
            if (optionsRef.current.isIntroRunning()) {
                rectDirty = true;
                return;
            }
            const artwork = artworkRef.current;
            if (!artwork) {
                return;
            }
            const rect = readArtworkRect(artwork);
            if (rect.width <= 0 || rect.height <= 0) {
                rectDirty = true;
                return;
            }

            const centerX = rect.left + rect.width * 0.5;
            const centerY = rect.top + rect.height * 0.5;
            const offsetX = clientX - centerX;
            const offsetY = clientY - centerY;
            const halfWidth = rect.width * 0.5;
            const halfHeight = rect.height * 0.5;

            const insideEnterZone =
                Math.abs(offsetX) <= halfWidth + HOVER_ENTER_PADDING &&
                Math.abs(offsetY) <= halfHeight + HOVER_ENTER_PADDING;
            const outsideExitZone =
                Math.abs(offsetX) > halfWidth + HOVER_EXIT_PADDING ||
                Math.abs(offsetY) > halfHeight + HOVER_EXIT_PADDING;

            if (optionsRef.current.isPasswordFocused) {
                const now = performance.now();
                if (insideEnterZone) {
                    const peekingNow = Boolean(optionsRef.current.isPeeking?.());
                    if (!hoverActiveRef.current) {
                        hoverActiveRef.current = true;
                        const awaySide: -1 | 1 = offsetX >= 0 ? -1 : 1;
                        hoverDirectionRef.current = awaySide;
                        lastDodgeAtRef.current = now;
                        optionsRef.current.onCaughtPeeking?.(awaySide);
                        return;
                    }
                    if (peekingNow && now - lastDodgeAtRef.current >= HOVER_DODGE_COOLDOWN_MS) {
                        const awaySide: -1 | 1 = offsetX >= 0 ? -1 : 1;
                        hoverDirectionRef.current = awaySide;
                        lastDodgeAtRef.current = now;
                        optionsRef.current.onCaughtPeeking?.(awaySide);
                        return;
                    }
                    const chasingCurrentGaze = offsetX * hoverDirectionRef.current > 14;
                    if (chasingCurrentGaze && now - lastDodgeAtRef.current >= HOVER_DODGE_COOLDOWN_MS) {
                        const flippedSide: -1 | 1 = hoverDirectionRef.current === 1 ? -1 : 1;
                        hoverDirectionRef.current = flippedSide;
                        lastDodgeAtRef.current = now;
                        optionsRef.current.onCaughtPeeking?.(flippedSide);
                    }
                } else if (outsideExitZone && hoverActiveRef.current) {
                    hoverActiveRef.current = false;
                }
                return;
            }

            if (insideEnterZone) {
                const rig = resolveRig(artwork);
                if (!rig) {
                    return;
                }
                const now = performance.now();
                if (!hoverActiveRef.current) {
                    hoverActiveRef.current = true;
                    optionsRef.current.onPauseIdle();
                    const awaySide: -1 | 1 = offsetX >= 0 ? -1 : 1;
                    runHoverDodge(rig, awaySide);
                    return;
                }

                const chasingCurrentGaze = offsetX * hoverDirectionRef.current > 14;
                if (chasingCurrentGaze && now - lastDodgeAtRef.current >= HOVER_DODGE_COOLDOWN_MS) {
                    const flippedSide: -1 | 1 = hoverDirectionRef.current === 1 ? -1 : 1;
                    runHoverDodge(rig, flippedSide);
                }
            } else if (outsideExitZone) {
                releaseHover();
            }
        };

        const flushQueuedPointer = () => {
            pointerFrameId = 0;
            if (!hasQueuedPointer) {
                return;
            }
            hasQueuedPointer = false;
            processPointerMove(queuedPointerX, queuedPointerY);
            if (hasQueuedPointer) {
                pointerFrameId = window.requestAnimationFrame(flushQueuedPointer);
            }
        };

        const handlePointerMove = (event: PointerEvent) => {
            if (event.pointerType === 'touch' || document.hidden || !isMotionAllowed()) {
                return;
            }
            queuedPointerX = event.clientX;
            queuedPointerY = event.clientY;
            hasQueuedPointer = true;
            if (pointerFrameId === 0) {
                pointerFrameId = window.requestAnimationFrame(flushQueuedPointer);
            }
        };

        let listenersAttached = false;
        const attachGlobalListeners = () => {
            if (listenersAttached) {
                return;
            }
            listenersAttached = true;
            window.addEventListener('pointermove', handlePointerMove, { passive: true });
            window.addEventListener('resize', invalidateRect, { passive: true });
            window.addEventListener('scroll', invalidateRect, { passive: true, capture: true });
            document.addEventListener('mouseleave', releaseHover);
            window.addEventListener('blur', releaseHover);
        };

        const detachGlobalListeners = () => {
            if (pointerFrameId !== 0) {
                window.cancelAnimationFrame(pointerFrameId);
                pointerFrameId = 0;
            }
            hasQueuedPointer = false;
            if (!listenersAttached) {
                return;
            }
            listenersAttached = false;
            window.removeEventListener('pointermove', handlePointerMove);
            window.removeEventListener('resize', invalidateRect);
            window.removeEventListener('scroll', invalidateRect, { capture: true });
            document.removeEventListener('mouseleave', releaseHover);
            window.removeEventListener('blur', releaseHover);
        };

        const syncGlobalListeners = () => {
            if (isMotionAllowed() && !isCoarsePointerDevice()) {
                attachGlobalListeners();
                return;
            }
            detachGlobalListeners();
            if (hoverActiveRef.current) {
                hoverActiveRef.current = false;
                cancelHoverAnimation();
                const artwork = artworkRef.current ?? cachedArtwork;
                const rig = cachedRig ?? (artwork ? getOrCreateShieldSpringRig(artwork) : null);
                if (rig) {
                    resetRigToNeutral(rig, true);
                }
            }
        };

        const motionMedia = typeof window.matchMedia === 'function' ? window.matchMedia(MOTION_ALLOWED) : null;
        const coarseMedia = typeof window.matchMedia === 'function' ? window.matchMedia(COARSE_POINTER) : null;
        motionMedia?.addEventListener?.('change', syncGlobalListeners);
        coarseMedia?.addEventListener?.('change', syncGlobalListeners);
        syncGlobalListeners();

        return () => {
            motionMedia?.removeEventListener?.('change', syncGlobalListeners);
            coarseMedia?.removeEventListener?.('change', syncGlobalListeners);
            detachGlobalListeners();
            cancelHoverAnimation();
            const artwork = artworkRef.current ?? cachedArtwork;
            const rig = cachedRig ?? (artwork ? getOrCreateShieldSpringRig(artwork) : null);
            rig?.stopLoop();
        };
    }, [artworkRef, cancelHoverAnimation, clearSettleTimer]);

    return {
        isHoverActive: () => hoverActiveRef.current,
        cancelHoverAnimation,
    };
}

function clearIntroInlineStyles(artwork: HTMLDivElement, revealItems: HTMLElement[]): void {
    artwork.style.transform = '';
    artwork.style.opacity = '';
    artwork.style.transformOrigin = '';
    for (const item of revealItems) {
        item.style.opacity = '';
        item.style.transform = '';
    }
}

export function useShieldLoginIntro(
    containerRef: RefObject<HTMLElement | null>,
    artworkRef: RefObject<HTMLDivElement | null>,
    options?: {
        skipIntro?: boolean;
        watchPaused?: boolean;
        isPeeking?: () => boolean;
        onCaughtPeeking?: (awaySide: -1 | 1) => void;
    },
): ShieldIntroControls {
    const introRef = useRef<SequenceHandle | null>(null);
    const isHandingOffRef = useRef(false);
    const idleRef = useRef<IdleLoopHandle | null>(null);
    const glanceSequenceRef = useRef<SequenceHandle | null>(null);
    const skipOnMountRef = useRef(Boolean(options?.skipIntro));
    const watchPaused = Boolean(options?.watchPaused);
    const watchPausedRef = useRef(watchPaused);
    watchPausedRef.current = watchPaused;

    const killGlance = useCallback(() => {
        glanceSequenceRef.current?.cancel();
        glanceSequenceRef.current = null;
    }, []);

    const pauseIdle = useCallback(() => {
        idleRef.current?.kill();
        idleRef.current = null;
    }, []);

    const resumeIdle = useCallback(() => {
        if (
            watchPausedRef.current ||
            introRef.current ||
            isHandingOffRef.current ||
            idleRef.current ||
            !isMotionAllowed()
        ) {
            return;
        }
        const artwork = artworkRef.current;
        const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
        if (rig) {
            idleRef.current = startIdleLoop(rig);
        }
    }, [artworkRef]);

    useLayoutEffect(() => {
        if (typeof window === 'undefined' || !window.matchMedia) {
            return;
        }
        const container = containerRef.current;
        const artwork = artworkRef.current;
        if (!container || !artwork) {
            return;
        }

        let activeCleanup: (() => void) | null = null;

        const startAllowedBehavior = () => {
            activeCleanup?.();
            activeCleanup = null;

            const rig = getOrCreateShieldSpringRig(artwork);
            const revealItems = Array.from(container.querySelectorAll<HTMLElement>('[data-login-reveal]'));
            if (!rig) {
                return;
            }

            if (skipOnMountRef.current) {
                clearIntroInlineStyles(artwork, revealItems);
                if (!watchPausedRef.current) {
                    idleRef.current = startIdleLoop(rig);
                }
                activeCleanup = () => {
                    killGlance();
                    idleRef.current?.kill();
                    idleRef.current = null;
                };
                return;
            }

            const rect = artwork.getBoundingClientRect();
            const viewportHeight = window.innerHeight || 800;
            const rawCenterDelta = viewportHeight * 0.45 - (rect.top + rect.height / 2);
            const centerDeltaY = Math.max(44, Math.min(240, Math.round(rawCenterDelta)));
            const heroScale = window.innerWidth < 520 ? 1.8 : 2.1;
            const introAnimations: Animation[] = [];
            const handoffAnimations: Animation[] = [];
            let nestedGlance: SequenceHandle | null = null;
            let handoffTimerId: number | null = null;
            let isHandingOff = false;

            const cancelIntroVisuals = () => {
                if (handoffTimerId !== null) {
                    window.clearTimeout(handoffTimerId);
                    handoffTimerId = null;
                }
                isHandingOff = false;
                isHandingOffRef.current = false;
                nestedGlance?.cancel();
                nestedGlance = null;
                for (const animation of introAnimations) {
                    animation.cancel();
                }
                introAnimations.length = 0;
                for (const animation of handoffAnimations) {
                    animation.cancel();
                }
                handoffAnimations.length = 0;
                clearIntroInlineStyles(artwork, revealItems);
            };

            const finalizeIntro = () => {
                cancelIntroVisuals();
                introRef.current = null;
                if (!watchPausedRef.current) {
                    idleRef.current = startIdleLoop(rig);
                }
            };

            const finishIntro = () => {
                if (isHandingOff) {
                    return;
                }
                if (typeof artwork.animate !== 'function') {
                    finalizeIntro();
                    return;
                }

                const artworkComputed = window.getComputedStyle(artwork);
                const startArtworkTransform =
                    artworkComputed.transform && artworkComputed.transform !== 'none'
                        ? artworkComputed.transform
                        : 'translate3d(0, 0, 0) scale(1)';
                const startArtworkOpacity = artworkComputed.opacity || '1';
                const revealSnapshots = revealItems.map((item) => {
                    const computed = window.getComputedStyle(item);
                    return {
                        item,
                        transform:
                            computed.transform && computed.transform !== 'none'
                                ? computed.transform
                                : 'translate3d(0, 18px, 0)',
                        opacity: computed.opacity || '0',
                    };
                });

                nestedGlance?.cancel();
                nestedGlance = null;
                for (const animation of introAnimations) {
                    animation.cancel();
                }
                introAnimations.length = 0;
                resetRigToNeutral(rig, false);

                isHandingOff = true;
                isHandingOffRef.current = true;
                introRef.current = null;

                runElementAnimation(
                    artwork,
                    [
                        {
                            opacity: startArtworkOpacity,
                            transform: startArtworkTransform,
                        },
                        {
                            opacity: '1',
                            transform: 'translate3d(0, 0, 0) scale(1)',
                        },
                    ],
                    {
                        duration: 480,
                        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                        fill: 'forwards',
                    },
                    handoffAnimations,
                );

                revealSnapshots.forEach(({ item, transform, opacity }, index) => {
                    runElementAnimation(
                        item,
                        [
                            { opacity, transform },
                            { opacity: '1', transform: 'translate3d(0, 0, 0)' },
                        ],
                        {
                            duration: 400,
                            delay: index * 30,
                            easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                            fill: 'forwards',
                        },
                        handoffAnimations,
                    );
                });

                const settleDelayMs =
                    Math.max(480, 400 + Math.max(0, revealSnapshots.length - 1) * 30) + 40;
                handoffTimerId = window.setTimeout(() => {
                    handoffTimerId = null;
                    finalizeIntro();
                }, settleDelayMs);
            };

            const runner = createSequenceRunner(undefined, finishIntro);

            if (typeof artwork.animate === 'function') {
                artwork.style.transformOrigin = '50% 50%';
                artwork.style.opacity = '0';
                artwork.style.transform = `translate3d(0, ${centerDeltaY}px, 0) scale(${(heroScale * 0.88).toFixed(3)})`;
                for (const item of revealItems) {
                    item.style.opacity = '0';
                    item.style.transform = 'translate3d(0, 18px, 0)';
                }

                runElementAnimation(
                    artwork,
                    [
                        {
                            opacity: 0,
                            transform: `translate3d(0, ${centerDeltaY}px, 0) scale(${(heroScale * 0.88).toFixed(3)})`,
                        },
                        {
                            opacity: 1,
                            transform: `translate3d(0, ${centerDeltaY}px, 0) scale(${heroScale})`,
                        },
                    ],
                    {
                        duration: 340,
                        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                        fill: 'forwards',
                    },
                    introAnimations,
                );
            }

            runner.schedule(320, () => {
                nestedGlance = runGlanceAndBlink(rig, 'left-first');
            });

            const settleAtMs = 320 + 1800 + BLINK_DURATION_MS + 40;
            runner.schedule(settleAtMs, () => {
                runElementAnimation(
                    artwork,
                    [
                        {
                            opacity: 1,
                            transform: `translate3d(0, ${centerDeltaY}px, 0) scale(${heroScale})`,
                        },
                        {
                            opacity: 1,
                            transform: 'translate3d(0, 0, 0) scale(1)',
                        },
                    ],
                    {
                        duration: 560,
                        easing: 'cubic-bezier(0.87, 0, 0.13, 1)',
                        fill: 'forwards',
                    },
                    introAnimations,
                );
            });

            const revealAtMs = settleAtMs + 220;
            runner.schedule(revealAtMs, () => {
                revealItems.forEach((item, index) => {
                    runElementAnimation(
                        item,
                        [
                            { opacity: 0, transform: 'translate3d(0, 18px, 0)' },
                            { opacity: 1, transform: 'translate3d(0, 0, 0)' },
                        ],
                        {
                            duration: 400,
                            delay: index * 45,
                            easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                            fill: 'forwards',
                        },
                        introAnimations,
                    );
                });
            });

            const totalRevealDurationMs =
                revealItems.length > 0 ? 400 + (revealItems.length - 1) * 45 : 340;
            runner.schedule(Math.max(settleAtMs + 560, revealAtMs + totalRevealDurationMs), () => {
                runner.markDone();
                finalizeIntro();
            });

            introRef.current = runner.handle;

            activeCleanup = () => {
                killGlance();
                runner.handle.cancel();
                cancelIntroVisuals();
                introRef.current = null;
                idleRef.current?.kill();
                idleRef.current = null;
                rig.snap(NEUTRAL_SHIELD_POSE);
            };
        };

        const syncMotionState = () => {
            if (isMotionAllowed()) {
                startAllowedBehavior();
                return;
            }
            skipOnMountRef.current = true;
            activeCleanup?.();
            activeCleanup = null;
            const revealItems = Array.from(container.querySelectorAll<HTMLElement>('[data-login-reveal]'));
            clearIntroInlineStyles(artwork, revealItems);
            getOrCreateShieldSpringRig(artwork)?.snap(NEUTRAL_SHIELD_POSE);
        };

        const motionMedia = window.matchMedia(MOTION_ALLOWED);
        motionMedia?.addEventListener?.('change', syncMotionState);
        syncMotionState();

        return () => {
            motionMedia?.removeEventListener?.('change', syncMotionState);
            killGlance();
            activeCleanup?.();
            activeCleanup = null;
        };
    }, [containerRef, artworkRef, killGlance]);

    useEffect(() => {
        if (!isMotionAllowed()) {
            return;
        }
        if (watchPaused) {
            if (introRef.current?.isActive()) {
                introRef.current.finish();
            }
            killGlance();
            pauseIdle();
            return;
        }
        resumeIdle();
    }, [killGlance, pauseIdle, resumeIdle, watchPaused]);

    const { isHoverActive, cancelHoverAnimation } = useShieldHoverAvoidance(artworkRef, {
        isPasswordFocused: watchPaused,
        isIntroRunning: () => Boolean(introRef.current?.isActive() || isHandingOffRef.current),
        isPeeking: options?.isPeeking,
        onPauseIdle: pauseIdle,
        onResumeIdle: resumeIdle,
        onCaughtPeeking: options?.onCaughtPeeking,
    });

    const skipIntro = useCallback(() => {
        if (introRef.current?.isActive()) {
            introRef.current.finish();
        }
    }, []);

    const playGlance = useCallback(() => {
        if (introRef.current?.isActive()) {
            introRef.current.finish();
            return;
        }
        if (isHandingOffRef.current || watchPausedRef.current || !isMotionAllowed()) {
            return;
        }
        const artwork = artworkRef.current;
        const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
        if (!rig) {
            return;
        }
        pauseIdle();
        killGlance();
        cancelHoverAnimation();
        const glance = runGlanceAndBlink(rig, 'left-first', () => {
            if (glanceSequenceRef.current === glance) {
                glanceSequenceRef.current = null;
            }
            if (!isHoverActive()) {
                resumeIdle();
            }
        });
        glanceSequenceRef.current = glance;
    }, [artworkRef, cancelHoverAnimation, isHoverActive, killGlance, pauseIdle, resumeIdle]);

    return { skipIntro, playGlance };
}

export function useShieldIdle(
    artworkRef: RefObject<HTMLDivElement | null>,
    paused = false,
    onCaughtPeeking?: (awaySide: -1 | 1) => void,
    isPeeking?: () => boolean,
) {
    const idleRef = useRef<IdleLoopHandle | null>(null);
    const pausedRef = useRef(paused);
    pausedRef.current = paused;

    const pauseIdle = useCallback(() => {
        idleRef.current?.kill();
        idleRef.current = null;
    }, []);

    const resumeIdle = useCallback(() => {
        if (pausedRef.current || idleRef.current || !isMotionAllowed()) {
            return;
        }
        const artwork = artworkRef.current;
        const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
        if (rig) {
            idleRef.current = startIdleLoop(rig);
        }
    }, [artworkRef]);

    useEffect(() => {
        if (typeof window === 'undefined' || !window.matchMedia || paused) {
            pauseIdle();
            return;
        }
        const artwork = artworkRef.current;
        if (!artwork) {
            return;
        }

        const syncIdleState = () => {
            idleRef.current?.kill();
            idleRef.current = null;
            if (!isMotionAllowed()) {
                return;
            }
            const rig = getOrCreateShieldSpringRig(artwork);
            if (rig) {
                idleRef.current = startIdleLoop(rig);
            }
        };

        const motionMedia = window.matchMedia(MOTION_ALLOWED);
        motionMedia?.addEventListener?.('change', syncIdleState);
        syncIdleState();

        return () => {
            motionMedia?.removeEventListener?.('change', syncIdleState);
            idleRef.current?.kill();
            idleRef.current = null;
        };
    }, [artworkRef, pauseIdle, paused]);

    useShieldHoverAvoidance(artworkRef, {
        isPasswordFocused: paused,
        isIntroRunning: () => false,
        isPeeking,
        onPauseIdle: pauseIdle,
        onResumeIdle: resumeIdle,
        onCaughtPeeking,
    });
}

export interface ShieldPasswordWatchControls {
    triggerLookAway: (forcedAwaySide?: -1 | 1) => void;
    isPeeking: () => boolean;
    syncCaret: (caretIndex: number, inputLength?: number) => void;
}

export function useShieldPasswordWatch(
    artworkRef: RefObject<HTMLDivElement | null>,
    state: ShieldPasswordWatchState,
): ShieldPasswordWatchControls {
    const dodgeSequenceRef = useRef<SequenceHandle | null>(null);
    const pauseTimerRef = useRef<number | null>(null);
    const wanderTimerRef = useRef<number | null>(null);
    const lookingAwayRef = useRef(false);
    const awaySideRef = useRef<-1 | 1>(1);
    const dodgeCountRef = useRef(0);
    const autoWanderCountRef = useRef(0);
    const prevLengthRef = useRef(state.length);
    const caretIndexRef = useRef(state.caretIndex ?? 0);
    if (state.caretIndex !== undefined) {
        caretIndexRef.current = state.caretIndex;
    }
    const prevCaretRef = useRef(caretIndexRef.current);
    const prevRevealedRef = useRef(state.revealed);
    const wasFocusedRef = useRef(false);
    const latestStateRef = useRef(state);
    latestStateRef.current = state;

    const clearTimers = useCallback(() => {
        if (pauseTimerRef.current !== null) {
            window.clearTimeout(pauseTimerRef.current);
            pauseTimerRef.current = null;
        }
        if (wanderTimerRef.current !== null) {
            window.clearTimeout(wanderTimerRef.current);
            wanderTimerRef.current = null;
        }
    }, []);

    const clearAll = useCallback(() => {
        clearTimers();
        dodgeSequenceRef.current?.cancel();
        dodgeSequenceRef.current = null;
        lookingAwayRef.current = false;
    }, [clearTimers]);

    const animateToPeek = useCallback(
        (rig: ShieldSpringRig, caretIndex: number, options?: { bob?: boolean }) => {
            const { eyeX, eyeY, tilt, smileX } = computePeekPose(caretIndex);
            rig.setTarget(
                {
                    eyesClosedAmount: 0,
                    eyeX,
                    eyeY,
                    smileX,
                    smileY: 14,
                    smileScaleX: 1,
                    smileScaleY: 1,
                    bodyRotation: tilt,
                    bodyX: eyeX * 0.1,
                    bodyY: 0,
                    bodyScale: 1,
                },
                {
                    eyeResponse: 0.2,
                    eyeDamping: 0.86,
                    smileResponse: 0.2,
                    smileDamping: 0.88,
                    bodyResponse: 0.24,
                    bodyDamping: 0.78,
                    eyesClosedResponse: 0.12,
                    bodyYVelocityImpulse: options?.bob ? 160 : 0,
                },
            );
        },
        [],
    );

    const playLookAway = useCallback(
        (forcedAwaySide?: -1 | 1, isAutoWander = false) => {
            const artwork = artworkRef.current;
            if (!artwork || !isMotionAllowed()) {
                return;
            }
            const current = latestStateRef.current;
            if (!current.isFocused || current.revealed) {
                return;
            }
            const rig = getOrCreateShieldSpringRig(artwork);
            if (!rig) {
                return;
            }

            clearTimers();
            dodgeSequenceRef.current?.cancel();
            dodgeSequenceRef.current = null;

            const wasAlreadyAway = lookingAwayRef.current;
            lookingAwayRef.current = true;
            dodgeCountRef.current += 1;
            if (isAutoWander) {
                autoWanderCountRef.current += 1;
            } else {
                autoWanderCountRef.current = 0;
            }

            let nextSide: -1 | 1;
            if (forcedAwaySide) {
                nextSide = forcedAwaySide;
            } else if (wasAlreadyAway) {
                nextSide = awaySideRef.current === 1 ? -1 : 1;
            } else {
                const { eyeX } = computePeekPose(caretIndexRef.current);
                nextSide = eyeX >= 0 ? -1 : 1;
            }
            awaySideRef.current = nextSide;

            const poses = nextSide < 0 ? LEFT_DODGE_POSES : RIGHT_DODGE_POSES;
            const pose = poses[dodgeCountRef.current % poses.length];

            applyDodgePoseToRig(rig, pose);

            const runner = createSequenceRunner();
            const firstBlinkAtMs = 340;
            runner.schedule(firstBlinkAtMs, () => {
                rig.triggerBlink(BLINK_HOLD_SECONDS);
            });
            let doneAtMs = firstBlinkAtMs + BLINK_DURATION_MS;
            if (!wasAlreadyAway) {
                const secondBlinkAtMs = doneAtMs + 85;
                runner.schedule(secondBlinkAtMs, () => {
                    rig.triggerBlink(BLINK_HOLD_SECONDS);
                });
                doneAtMs = secondBlinkAtMs + BLINK_DURATION_MS;
            }
            runner.schedule(doneAtMs, () => {
                runner.markDone();
                if (dodgeSequenceRef.current === runner.handle) {
                    dodgeSequenceRef.current = null;
                }
                const latest = latestStateRef.current;
                if (
                    document.hidden ||
                    !latest.isFocused ||
                    latest.revealed ||
                    !lookingAwayRef.current ||
                    autoWanderCountRef.current >= MAX_AUTO_WANDER_STEPS
                ) {
                    return;
                }
                wanderTimerRef.current = window.setTimeout(() => {
                    wanderTimerRef.current = null;
                    const active = latestStateRef.current;
                    if (!document.hidden && active.isFocused && !active.revealed && lookingAwayRef.current) {
                        playLookAway(undefined, true);
                    }
                }, WANDER_AWAY_DELAY_MS);
            });

            dodgeSequenceRef.current = runner.handle;
        },
        [artworkRef, clearTimers],
    );

    const scheduleLookAwayOnPause = useCallback(
        (delayMs: number) => {
            clearTimers();
            pauseTimerRef.current = window.setTimeout(() => {
                pauseTimerRef.current = null;
                const current = latestStateRef.current;
                if (current.isFocused && !current.revealed) {
                    playLookAway();
                }
            }, delayMs);
        },
        [clearTimers, playLookAway],
    );

    useEffect(() => {
        const mountedArtwork = artworkRef.current;
        const handleBackground = () => {
            if (document.hidden) {
                clearTimers();
            }
        };
        const resetForReducedMotion = () => {
            if (isMotionAllowed()) {
                return;
            }
            clearAll();
            wasFocusedRef.current = false;
            prevRevealedRef.current = false;
            const artwork = artworkRef.current ?? mountedArtwork;
            if (artwork) {
                const rig = getOrCreateShieldSpringRig(artwork);
                if (rig) {
                    resetRigToNeutral(rig, true);
                }
            }
        };
        const motionMedia = typeof window.matchMedia === 'function' ? window.matchMedia(MOTION_ALLOWED) : null;
        motionMedia?.addEventListener?.('change', resetForReducedMotion);
        document.addEventListener('visibilitychange', handleBackground);
        window.addEventListener('blur', clearTimers);
        return () => {
            motionMedia?.removeEventListener?.('change', resetForReducedMotion);
            document.removeEventListener('visibilitychange', handleBackground);
            window.removeEventListener('blur', clearTimers);
            clearAll();
            const artwork = artworkRef.current ?? mountedArtwork;
            if (artwork) {
                getOrCreateShieldSpringRig(artwork)?.stopLoop();
            }
        };
    }, [artworkRef, clearAll, clearTimers]);

    useEffect(() => {
        if (!isMotionAllowed()) {
            clearAll();
            if (wasFocusedRef.current || prevRevealedRef.current) {
                wasFocusedRef.current = false;
                prevRevealedRef.current = false;
                const artwork = artworkRef.current;
                const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
                if (rig) {
                    resetRigToNeutral(rig, true);
                }
            }
            return;
        }
        const artwork = artworkRef.current;
        const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
        if (!rig) {
            return;
        }

        const currentCaret = state.caretIndex ?? caretIndexRef.current;

        if (state.revealed) {
            const wasRevealed = prevRevealedRef.current;
            wasFocusedRef.current = state.isFocused;
            prevLengthRef.current = state.length;
            prevCaretRef.current = currentCaret;
            prevRevealedRef.current = true;
            if (wasRevealed) {
                return;
            }
            clearAll();
            const shySide: -1 | 1 = computePeekPose(currentCaret).eyeX >= 0 ? -1 : 1;
            rig.setTarget(
                {
                    eyeX: shySide * 50,
                    eyeY: -24,
                    eyesClosedAmount: 1,
                    smileX: shySide * 16,
                    smileY: -8,
                    smileScaleX: 0.66,
                    smileScaleY: 0.86,
                    bodyRotation: shySide * 6,
                    bodyX: shySide * 8,
                    bodyY: -6,
                    bodyScale: 1,
                },
                {
                    eyeResponse: 0.22,
                    eyeDamping: 0.84,
                    smileResponse: 0.22,
                    bodyResponse: 0.26,
                    bodyDamping: 0.72,
                    eyesClosedResponse: 0.14,
                },
            );
            return;
        }

        if (!state.isFocused) {
            const wasFocused = wasFocusedRef.current;
            const wasLookingAway = lookingAwayRef.current;
            const hadTyped = prevLengthRef.current > 0;
            const lastCaret = prevCaretRef.current;
            const wasRevealed = prevRevealedRef.current;
            wasFocusedRef.current = false;
            prevLengthRef.current = state.length;
            prevCaretRef.current = currentCaret;
            prevRevealedRef.current = false;
            clearAll();
            if (wasFocused || wasRevealed) {
                if (wasFocused && !wasLookingAway && hadTyped && !wasRevealed) {
                    dodgeCountRef.current += 1;
                    const awaySide: -1 | 1 = computePeekPose(lastCaret).eyeX >= 0 ? -1 : 1;
                    const poses = awaySide < 0 ? LEFT_DODGE_POSES : RIGHT_DODGE_POSES;
                    const pose = poses[dodgeCountRef.current % poses.length];
                    applyDodgePoseToRig(rig, pose);

                    const runner = createSequenceRunner();
                    runner.schedule(300, () => {
                        rig.triggerBlink(BLINK_HOLD_SECONDS);
                    });
                    runner.schedule(300 + BLINK_DURATION_MS + 140, () => {
                        resetRigToNeutral(rig, false);
                        runner.markDone();
                        if (dodgeSequenceRef.current === runner.handle) {
                            dodgeSequenceRef.current = null;
                        }
                    });
                    dodgeSequenceRef.current = runner.handle;
                } else {
                    resetRigToNeutral(rig, false);
                }
            }
            return;
        }

        const justFocused = !wasFocusedRef.current;
        const justHidden = prevRevealedRef.current;
        wasFocusedRef.current = true;

        const lengthChanged = state.length !== prevLengthRef.current;
        const caretChanged = currentCaret !== prevCaretRef.current;
        prevLengthRef.current = state.length;
        prevCaretRef.current = currentCaret;
        prevRevealedRef.current = false;

        if (lookingAwayRef.current && !lengthChanged && !caretChanged && !justFocused && !justHidden) {
            return;
        }

        clearAll();
        animateToPeek(rig, currentCaret, { bob: lengthChanged && !justHidden });
        scheduleLookAwayOnPause(lengthChanged ? STOP_TYPING_DELAY_MS : FOCUS_IDLE_DELAY_MS);
    }, [
        artworkRef,
        state.isFocused,
        state.caretIndex,
        state.length,
        state.revealed,
        animateToPeek,
        clearAll,
        scheduleLookAwayOnPause,
    ]);

    const syncCaret = useCallback(
        (nextCaretIndex: number, inputLength?: number) => {
            caretIndexRef.current = nextCaretIndex;
            const current = latestStateRef.current;
            if (inputLength !== undefined && inputLength !== current.length) {
                return;
            }
            if (!isMotionAllowed() || !current.isFocused || current.revealed) {
                return;
            }
            if (nextCaretIndex === prevCaretRef.current) {
                return;
            }
            const artwork = artworkRef.current;
            const rig = artwork ? getOrCreateShieldSpringRig(artwork) : null;
            if (!rig) {
                return;
            }
            prevCaretRef.current = nextCaretIndex;
            clearAll();
            animateToPeek(rig, nextCaretIndex, { bob: false });
            scheduleLookAwayOnPause(FOCUS_IDLE_DELAY_MS);
        },
        [animateToPeek, artworkRef, clearAll, scheduleLookAwayOnPause],
    );

    const isPeeking = useCallback(() => {
        const current = latestStateRef.current;
        return current.isFocused && !current.revealed && !lookingAwayRef.current;
    }, []);

    const triggerLookAway = useCallback(
        (forcedAwaySide?: -1 | 1) => {
            playLookAway(forcedAwaySide, false);
        },
        [playLookAway],
    );

    return {
        triggerLookAway,
        isPeeking,
        syncCaret,
    };
}
