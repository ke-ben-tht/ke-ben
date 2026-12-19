import {
    useEffect,
    useId,
    useRef,
    useState,
    type CSSProperties,
    type KeyboardEvent as ReactKeyboardEvent,
    type PointerEvent as ReactPointerEvent,
    type ReactNode,
} from 'react';
import { prefersReducedMotion } from '../motion';
import './HoldButton.css';

export type HoldButtonSize = 'sm' | 'md' | 'lg';
export type HoldButtonDirection = 'right' | 'up';

export interface HoldButtonProps {
    children?: ReactNode;
    doneLabel?: ReactNode;
    icon?: ReactNode;
    doneIcon?: ReactNode;
    backgroundColor?: string;
    fillColor?: string;
    textColor?: string;
    fillTextColor?: string;
    size?: HoldButtonSize;
    radius?: number;
    fillDirection?: HoldButtonDirection;
    holdTime?: number;
    releaseTime?: number;
    pressScale?: number;
    wave?: boolean;
    waveAmplitude?: number;
    glow?: boolean;
    resetAfter?: number;
    disabled?: boolean;
    hint?: string;
    onHold?: () => void;
    onTap?: () => void;
    onHoldStart?: () => void;
    onEarlyRelease?: () => void;
    className?: string;
}

type HoldPhase = 'idle' | 'holding' | 'done';
type HoldInputKind = 'pointer' | 'key' | null;
type HoldEasingKind = 'linear' | 'ease-out';

interface HoldMotionState {
    progress: number;
    fromProgress: number;
    toProgress: number;
    startTime: number;
    durationMs: number;
    easingKind: HoldEasingKind;
    isAnimating: boolean;
    fillAnimation: Animation | null;
    labelAnimation: Animation | null;
    lastProgressText: string;
}

interface HoldGestureState {
    pointerId: number | null;
    pointerType: string;
    startTime: number;
    requiredHoldMs: number;
    buttonRect: DOMRect | null;
}

interface HoldReleaseOptions {
    drifted?: boolean;
    pointerEnded?: boolean;
}

const TAP_THRESHOLD_MS = 250;
const TOUCH_SUPPRESS_CLICK_MS = 400;
const POINTER_HIT_PADDING_PX = 10;
const REDUCED_MOTION_STEP_MS = 250;
const EASE_OUT_CUBIC_CSS = 'cubic-bezier(0.22, 1, 0.36, 1)';

function evaluateHoldEasing(kind: HoldEasingKind, fraction: number): number {
    if (kind === 'linear') {
        return fraction;
    }
    return 1 - Math.pow(1 - fraction, 3);
}

function formatFillTransforms(progress: number, direction: HoldButtonDirection): {
    fill: string;
    label: string;
} {
    const clamped = Math.max(0, Math.min(1, progress));
    if (direction === 'up') {
        const fillOffset = (1 - clamped) * 100;
        const labelOffset = (clamped - 1) * 100;
        return {
            fill: `translate3d(0, ${fillOffset}%, 0)`,
            label: `translate3d(0, ${labelOffset}%, 0)`,
        };
    }
    const fillOffset = (clamped - 1) * 100;
    const labelOffset = (1 - clamped) * 100;
    return {
        fill: `translate3d(${fillOffset}%, 0, 0)`,
        label: `translate3d(${labelOffset}%, 0, 0)`,
    };
}

function computeLiveProgress(motionState: HoldMotionState): number {
    if (!motionState.isAnimating) {
        return motionState.progress;
    }
    if (motionState.durationMs <= 0) {
        return motionState.toProgress;
    }
    const rawFraction = Math.max(
        0,
        Math.min(1, (performance.now() - motionState.startTime) / motionState.durationMs),
    );
    const eased = evaluateHoldEasing(motionState.easingKind, rawFraction);
    return motionState.fromProgress + (motionState.toProgress - motionState.fromProgress) * eased;
}

function formatReducedCountdown(remainingMs: number): string {
    const halfSeconds = Math.max(0, Math.ceil(remainingMs / 500));
    if (halfSeconds % 2 === 0) {
        return `${halfSeconds / 2}s`;
    }
    return `${Math.floor(halfSeconds / 2)},5s`;
}

export function HoldButton({
    children = 'Giữ để xác nhận',
    doneLabel = 'Đã xác nhận',
    icon = null,
    doneIcon = null,
    backgroundColor = '#27272a',
    fillColor = '#5227FF',
    textColor = '#f5f5f5',
    fillTextColor = '#ffffff',
    size = 'md',
    radius = 14,
    fillDirection = 'right',
    holdTime = 2000,
    releaseTime = 200,
    pressScale = 0.97,
    wave = true,
    waveAmplitude = 6,
    glow = true,
    resetAfter = 1200,
    disabled = false,
    hint,
    onHold,
    onTap,
    onHoldStart,
    onEarlyRelease,
    className = '',
}: HoldButtonProps) {
    const [phase, setPhase] = useState<HoldPhase>('idle');
    const [inputKind, setInputKind] = useState<HoldInputKind>(null);
    const [reducedMotionRemainingMs, setReducedMotionRemainingMs] = useState<number | null>(null);
    const phaseRef = useRef<HoldPhase>('idle');
    const inputKindRef = useRef<HoldInputKind>(null);
    const buttonRef = useRef<HTMLButtonElement>(null);
    const clipRef = useRef<HTMLSpanElement>(null);
    const fillRef = useRef<HTMLSpanElement>(null);
    const labelFillRef = useRef<HTMLSpanElement>(null);
    const gestureRef = useRef<HoldGestureState>({
        pointerId: null,
        pointerType: '',
        startTime: 0,
        requiredHoldMs: holdTime,
        buttonRect: null,
    });
    const activeKeyRef = useRef<string | null>(null);
    const suppressNextClickRef = useRef(false);
    const resettingFromDoneRef = useRef(false);
    const detachWindowPointerReleaseRef = useRef<(() => void) | null>(null);
    const timersRef = useRef({ complete: 0, reset: 0, release: 0, suppressClick: 0, step: 0 });
    const motionRef = useRef<HoldMotionState>({
        progress: 0,
        fromProgress: 0,
        toProgress: 0,
        startTime: 0,
        durationMs: 0,
        easingKind: 'linear',
        isAnimating: false,
        fillAnimation: null,
        labelAnimation: null,
        lastProgressText: '0',
    });
    const onHoldRef = useRef(onHold);
    const onTapRef = useRef(onTap);
    const onHoldStartRef = useRef(onHoldStart);
    const onEarlyReleaseRef = useRef(onEarlyRelease);
    const hintId = useId();
    const direction: HoldButtonDirection = fillDirection === 'up' ? 'up' : 'right';

    onHoldRef.current = onHold;
    onTapRef.current = onTap;
    onHoldStartRef.current = onHoldStart;
    onEarlyReleaseRef.current = onEarlyRelease;

    const cancelFillAnimations = () => {
        const motionState = motionRef.current;
        if (motionState.fillAnimation) {
            motionState.fillAnimation.onfinish = null;
            motionState.fillAnimation.cancel();
            motionState.fillAnimation = null;
        }
        if (motionState.labelAnimation) {
            motionState.labelAnimation.cancel();
            motionState.labelAnimation = null;
        }
        motionState.isAnimating = false;
    };

    const clearStaticFillTransforms = () => {
        fillRef.current?.style.removeProperty('transform');
        labelFillRef.current?.style.removeProperty('transform');
    };

    const setStaticFillProgress = (progress: number) => {
        const fillElement = fillRef.current;
        const labelElement = labelFillRef.current;
        if (!fillElement || !labelElement) {
            return;
        }
        if (prefersReducedMotion()) {
            fillElement.style.removeProperty('transform');
            labelElement.style.removeProperty('transform');
            return;
        }
        const transforms = formatFillTransforms(progress, direction);
        fillElement.style.transform = transforms.fill;
        labelElement.style.transform = transforms.label;
    };

    const transitionPhase = (nextPhase: HoldPhase, nextInput: HoldInputKind = null) => {
        if (nextInput !== 'key') {
            activeKeyRef.current = null;
        }
        phaseRef.current = nextPhase;
        inputKindRef.current = nextInput;
        setPhase(nextPhase);
        setInputKind(nextInput);
    };

    const clearActiveTimers = () => {
        window.clearTimeout(timersRef.current.complete);
        window.clearTimeout(timersRef.current.reset);
        window.clearTimeout(timersRef.current.release);
        window.clearInterval(timersRef.current.step);
        timersRef.current.complete = 0;
        timersRef.current.reset = 0;
        timersRef.current.release = 0;
        timersRef.current.step = 0;
    };

    const detachWindowPointerRelease = () => {
        detachWindowPointerReleaseRef.current?.();
        detachWindowPointerReleaseRef.current = null;
    };

    const scheduleClearSuppressClick = () => {
        if (!suppressNextClickRef.current) {
            return;
        }
        window.clearTimeout(timersRef.current.suppressClick);
        const clearDelayMs =
            gestureRef.current.pointerType === 'touch' ? TOUCH_SUPPRESS_CLICK_MS : 0;
        timersRef.current.suppressClick = window.setTimeout(() => {
            timersRef.current.suppressClick = 0;
            suppressNextClickRef.current = false;
        }, clearDelayMs);
    };

    const deferSuppressClickUntilWindowPointerEnd = () => {
        detachWindowPointerRelease();
        const handleWindowPointerEnd = () => {
            detachWindowPointerRelease();
            scheduleClearSuppressClick();
        };
        window.addEventListener('pointerup', handleWindowPointerEnd, { once: true });
        window.addEventListener('pointercancel', handleWindowPointerEnd, { once: true });
        detachWindowPointerReleaseRef.current = () => {
            window.removeEventListener('pointerup', handleWindowPointerEnd);
            window.removeEventListener('pointercancel', handleWindowPointerEnd);
        };
    };

    const releasePointerCaptureIfHeld = () => {
        const activePointerId = gestureRef.current.pointerId;
        if (activePointerId === null) return;
        gestureRef.current.pointerId = null;
        const button = buttonRef.current;
        if (!button) return;
        try {
            if (button.hasPointerCapture(activePointerId)) {
                button.releasePointerCapture(activePointerId);
            }
        } catch {
            return;
        }
    };

    const driveProgress = (targetProgress: number, durationMs: number, easingKind: HoldEasingKind) => {
        const motionState = motionRef.current;
        const liveProgress = computeLiveProgress(motionState);
        cancelFillAnimations();
        window.clearTimeout(timersRef.current.release);
        timersRef.current.release = 0;

        if (prefersReducedMotion()) {
            clearStaticFillTransforms();
            window.clearInterval(timersRef.current.step);
            timersRef.current.step = 0;
            if (targetProgress === 0) {
                motionState.progress = 0;
                resettingFromDoneRef.current = false;
                setReducedMotionRemainingMs(null);
                if (motionState.lastProgressText !== '0') {
                    motionState.lastProgressText = '0';
                    clipRef.current?.style.setProperty('--hold-progress', '0');
                }
                return;
            }
            if (durationMs <= 0) {
                motionState.progress = targetProgress;
                setReducedMotionRemainingMs(0);
                const nextProgressText = String(targetProgress);
                if (nextProgressText !== motionState.lastProgressText) {
                    motionState.lastProgressText = nextProgressText;
                    clipRef.current?.style.setProperty('--hold-progress', nextProgressText);
                }
                return;
            }
            motionState.progress = 0;
            motionState.startTime = performance.now();
            if (motionState.lastProgressText !== '0') {
                motionState.lastProgressText = '0';
                clipRef.current?.style.setProperty('--hold-progress', '0');
            }
            setReducedMotionRemainingMs(durationMs);
            const stepIntervalMs = Math.min(REDUCED_MOTION_STEP_MS, Math.max(50, Math.floor(durationMs / 4)));
            const stepCount = Math.max(2, Math.round(durationMs / stepIntervalMs));
            timersRef.current.step = window.setInterval(() => {
                if (phaseRef.current !== 'holding') {
                    window.clearInterval(timersRef.current.step);
                    timersRef.current.step = 0;
                    return;
                }
                const elapsedMs = performance.now() - motionState.startTime;
                const remainingMs = Math.max(0, Math.ceil(durationMs - elapsedMs));
                const rawFraction = Math.max(0, Math.min(1, elapsedMs / durationMs));
                const steppedProgress = Math.min(1, Math.floor(rawFraction * stepCount) / stepCount);
                motionState.progress = steppedProgress;
                const nextProgressText = String(Number(steppedProgress.toFixed(3)));
                if (nextProgressText !== motionState.lastProgressText) {
                    motionState.lastProgressText = nextProgressText;
                    clipRef.current?.style.setProperty('--hold-progress', nextProgressText);
                }
                setReducedMotionRemainingMs(remainingMs);
                if (remainingMs <= 0) {
                    window.clearInterval(timersRef.current.step);
                    timersRef.current.step = 0;
                }
            }, stepIntervalMs);
            return;
        }

        motionState.fromProgress = liveProgress;
        motionState.toProgress = targetProgress;
        motionState.progress = liveProgress;
        motionState.startTime = performance.now();
        motionState.durationMs = durationMs;
        motionState.easingKind = easingKind;

        const fillElement = fillRef.current;
        const labelElement = labelFillRef.current;
        const fromTransforms = formatFillTransforms(liveProgress, direction);
        const toTransforms = formatFillTransforms(targetProgress, direction);

        if (durationMs <= 0) {
            motionState.progress = targetProgress;
            motionState.isAnimating = false;
            setStaticFillProgress(targetProgress);
            if (targetProgress === 0) {
                resettingFromDoneRef.current = false;
            } else if (targetProgress === 1) {
                completeHold();
            }
            return;
        }

        motionState.isAnimating = true;
        if (fillElement && labelElement && typeof fillElement.animate === 'function' && typeof labelElement.animate === 'function') {
            const animationOptions: KeyframeAnimationOptions = {
                duration: durationMs,
                easing: easingKind === 'linear' ? 'linear' : EASE_OUT_CUBIC_CSS,
                fill: 'forwards',
            };
            const fillAnimation = fillElement.animate(
                [{ transform: fromTransforms.fill }, { transform: toTransforms.fill }],
                animationOptions,
            );
            const labelAnimation = labelElement.animate(
                [{ transform: fromTransforms.label }, { transform: toTransforms.label }],
                animationOptions,
            );
            motionState.fillAnimation = fillAnimation;
            motionState.labelAnimation = labelAnimation;
            fillAnimation.onfinish = () => {
                if (motionState.fillAnimation !== fillAnimation) {
                    return;
                }
                motionState.isAnimating = false;
                motionState.progress = targetProgress;
                setStaticFillProgress(targetProgress);
                fillAnimation.onfinish = null;
                fillAnimation.cancel();
                motionState.labelAnimation?.cancel();
                motionState.fillAnimation = null;
                motionState.labelAnimation = null;
                if (targetProgress === 0) {
                    resettingFromDoneRef.current = false;
                } else if (targetProgress === 1) {
                    completeHold();
                }
            };
            return;
        }

        setStaticFillProgress(targetProgress);
        if (targetProgress === 0) {
            timersRef.current.release = window.setTimeout(() => {
                timersRef.current.release = 0;
                motionState.isAnimating = false;
                motionState.progress = 0;
                resettingFromDoneRef.current = false;
            }, durationMs);
        }
    };

    const completeHold = () => {
        if (phaseRef.current !== 'holding') return;
        if (performance.now() - gestureRef.current.startTime < gestureRef.current.requiredHoldMs - 50) return;
        const wasPointerHold = inputKindRef.current === 'pointer';
        clearActiveTimers();
        cancelFillAnimations();
        motionRef.current.progress = 1;
        setStaticFillProgress(1);
        if (prefersReducedMotion()) {
            motionRef.current.lastProgressText = '1';
            clipRef.current?.style.setProperty('--hold-progress', '1');
        }
        releasePointerCaptureIfHeld();
        setReducedMotionRemainingMs(null);
        transitionPhase('done', inputKindRef.current);
        if (wasPointerHold) {
            deferSuppressClickUntilWindowPointerEnd();
        }
        onHoldRef.current?.();
        if (resetAfter > 0) {
            timersRef.current.reset = window.setTimeout(() => {
                resettingFromDoneRef.current = true;
                transitionPhase('idle');
                driveProgress(0, releaseTime, 'ease-out');
            }, resetAfter);
        } else {
            resettingFromDoneRef.current = true;
            transitionPhase('idle');
            driveProgress(0, releaseTime, 'ease-out');
        }
    };

    const startHold = (kind: HoldInputKind) => {
        if (disabled || phaseRef.current !== 'idle') return false;
        const button = buttonRef.current;
        if (!button) return false;
        if (resettingFromDoneRef.current) {
            resettingFromDoneRef.current = false;
            cancelFillAnimations();
            window.clearTimeout(timersRef.current.release);
            timersRef.current.release = 0;
            motionRef.current.progress = 0;
            setStaticFillProgress(0);
            if (prefersReducedMotion()) {
                motionRef.current.lastProgressText = '0';
                clipRef.current?.style.setProperty('--hold-progress', '0');
            }
        }
        const liveProgress = computeLiveProgress(motionRef.current);
        const fromProgress = prefersReducedMotion()
            ? 0
            : Math.max(0, Math.min(0.95, liveProgress));
        motionRef.current.progress = fromProgress;
        const remainingHoldMs = Math.max(0, Math.round(holdTime * (1 - fromProgress)));
        gestureRef.current.startTime = performance.now();
        gestureRef.current.requiredHoldMs = remainingHoldMs;
        gestureRef.current.buttonRect = button.getBoundingClientRect();
        transitionPhase('holding', kind);
        onHoldStartRef.current?.();
        driveProgress(1, remainingHoldMs, 'linear');
        timersRef.current.complete = window.setTimeout(
            completeHold,
            prefersReducedMotion() ? remainingHoldMs : remainingHoldMs + 100,
        );
        return true;
    };

    const releaseHold = ({ drifted = false, pointerEnded = false }: HoldReleaseOptions = {}) => {
        if (phaseRef.current !== 'holding') return;
        const wasPointerHold = inputKindRef.current === 'pointer';
        clearActiveTimers();
        const heldDurationMs = performance.now() - gestureRef.current.startTime;
        setReducedMotionRemainingMs(null);
        transitionPhase('idle');
        driveProgress(0, releaseTime, 'ease-out');
        if (wasPointerHold) {
            if (drifted && !pointerEnded) {
                deferSuppressClickUntilWindowPointerEnd();
            } else {
                scheduleClearSuppressClick();
            }
        }
        if (drifted) return;
        if (heldDurationMs < TAP_THRESHOLD_MS) {
            onTapRef.current?.();
        } else {
            onEarlyReleaseRef.current?.();
        }
    };

    const releaseHoldRef = useRef(releaseHold);
    releaseHoldRef.current = releaseHold;

    const handlePointerDown = (event: ReactPointerEvent<HTMLButtonElement>) => {
        if (event.button !== 0 || !event.isPrimary || gestureRef.current.pointerId !== null) return;
        if (!startHold('pointer')) return;
        detachWindowPointerRelease();
        window.clearTimeout(timersRef.current.suppressClick);
        timersRef.current.suppressClick = 0;
        suppressNextClickRef.current = true;
        const pointerId = event.pointerId;
        gestureRef.current.pointerId = pointerId;
        gestureRef.current.pointerType = event.pointerType;
        try {
            event.currentTarget.setPointerCapture?.(pointerId);
        } catch {
            return;
        }
    };

    const endPointer = (event: ReactPointerEvent<HTMLButtonElement>, options?: HoldReleaseOptions) => {
        const pointerId = event.pointerId;
        if (pointerId !== gestureRef.current.pointerId) {
            if (gestureRef.current.pointerId === null && suppressNextClickRef.current) {
                detachWindowPointerRelease();
                scheduleClearSuppressClick();
            }
            return;
        }
        gestureRef.current.pointerId = null;
        try {
            if (event.currentTarget.hasPointerCapture?.(pointerId)) {
                event.currentTarget.releasePointerCapture(pointerId);
            }
        } catch {
            releaseHold(options);
            return;
        }
        releaseHold(options);
    };

    const handleClick = () => {
        if (suppressNextClickRef.current) {
            suppressNextClickRef.current = false;
            window.clearTimeout(timersRef.current.suppressClick);
            timersRef.current.suppressClick = 0;
            detachWindowPointerRelease();
            return;
        }
        if (disabled || phaseRef.current !== 'idle') {
            return;
        }
        onTapRef.current?.();
    };

    const handlePointerMove = (event: ReactPointerEvent<HTMLButtonElement>) => {
        if (event.pointerId !== gestureRef.current.pointerId) return;
        const buttonRect = gestureRef.current.buttonRect;
        if (!buttonRect) return;
        const outsideHitArea =
            event.clientX < buttonRect.left - POINTER_HIT_PADDING_PX ||
            event.clientX > buttonRect.right + POINTER_HIT_PADDING_PX ||
            event.clientY < buttonRect.top - POINTER_HIT_PADDING_PX ||
            event.clientY > buttonRect.bottom + POINTER_HIT_PADDING_PX;
        if (outsideHitArea) {
            endPointer(event, { drifted: true });
        }
    };

    const handlePointerLeave = (event: ReactPointerEvent<HTMLButtonElement>) => {
        if (event.pointerId !== gestureRef.current.pointerId) return;
        if (event.pointerType !== 'touch') {
            endPointer(event, { drifted: true });
        }
    };

    const handleLostPointerCapture = (event: ReactPointerEvent<HTMLButtonElement>) => {
        if (event.pointerId !== gestureRef.current.pointerId) return;
        endPointer(event, { drifted: true });
    };

    const handleKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>) => {
        if (event.key === 'Escape') {
            if (inputKindRef.current === 'key') {
                releaseHold({ drifted: true });
            }
            return;
        }
        if (event.key === ' ' || event.key === 'Enter') {
            event.preventDefault();
            if (!event.repeat && startHold('key')) {
                activeKeyRef.current = event.key;
            }
        }
    };

    const handleKeyUp = (event: ReactKeyboardEvent<HTMLButtonElement>) => {
        if (event.key === ' ' || event.key === 'Enter') {
            event.preventDefault();
            if (inputKindRef.current === 'key' && activeKeyRef.current === event.key) {
                activeKeyRef.current = null;
                releaseHold();
            }
        }
    };

    useEffect(() => {
        if (phase !== 'holding') return undefined;
        const cancelActiveHold = () => {
            releasePointerCaptureIfHeld();
            releaseHoldRef.current({ drifted: true, pointerEnded: true });
        };
        const handleVisibilityChange = () => {
            if (document.hidden) cancelActiveHold();
        };
        window.addEventListener('blur', cancelActiveHold);
        document.addEventListener('visibilitychange', handleVisibilityChange);
        return () => {
            window.removeEventListener('blur', cancelActiveHold);
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, [phase]);

    useEffect(() => {
        if (disabled && phaseRef.current === 'holding') {
            releasePointerCaptureIfHeld();
            releaseHoldRef.current({ drifted: true });
        }
    }, [disabled]);

    useEffect(() => {
        const activeTimers = timersRef.current;
        const motionState = motionRef.current;
        return () => {
            window.clearTimeout(activeTimers.complete);
            window.clearTimeout(activeTimers.reset);
            window.clearTimeout(activeTimers.release);
            window.clearTimeout(activeTimers.suppressClick);
            window.clearInterval(activeTimers.step);
            if (motionState.fillAnimation) {
                motionState.fillAnimation.onfinish = null;
                motionState.fillAnimation.cancel();
                motionState.fillAnimation = null;
            }
            if (motionState.labelAnimation) {
                motionState.labelAnimation.cancel();
                motionState.labelAnimation = null;
            }
            detachWindowPointerReleaseRef.current?.();
            detachWindowPointerReleaseRef.current = null;
        };
    }, []);

    const isReducedHolding = phase === 'holding' && reducedMotionRemainingMs !== null;
    const screenReaderHint = hint ?? `Giữ ${Math.round(holdTime / 100) / 10} giây để xác nhận`;
    const reducedAnnouncementSeconds = isReducedHolding
        ? Math.max(1, Math.ceil(reducedMotionRemainingMs / 1000))
        : null;
    const liveStatusText =
        phase === 'holding'
            ? reducedAnnouncementSeconds !== null
                ? `Đang giữ xác nhận, còn ${reducedAnnouncementSeconds} giây…`
                : 'Đang giữ xác nhận…'
            : phase === 'done'
                ? typeof doneLabel === 'string'
                    ? doneLabel
                    : 'Đã xác nhận'
                : '';
    const labels = (
        <>
            <span className="hold-button__idle" aria-hidden={phase === 'done'}>
                {icon ? <span className="hold-button__icon">{icon}</span> : null}
                {children}
            </span>
            <span className="hold-button__done" aria-hidden={phase !== 'done'}>
                {doneIcon ? <span className="hold-button__icon">{doneIcon}</span> : null}
                {doneLabel}
            </span>
        </>
    );

    const customStyles = {
        '--hold-btn-radius': `${radius}px`,
        '--hold-btn-bg': backgroundColor,
        '--hold-btn-fill': fillColor,
        '--hold-btn-text': textColor,
        '--hold-btn-fill-text': fillTextColor,
        '--hold-btn-hold': `${holdTime}ms`,
        '--hold-btn-release': `${releaseTime}ms`,
        '--hold-btn-press': pressScale,
        '--hold-btn-wave': `${wave ? waveAmplitude : 0}px`,
    } as CSSProperties;

    return (
        <button
            ref={buttonRef}
            type="button"
            disabled={disabled}
            className={`hold-button hold-button--${size}${className ? ` ${className}` : ''}`}
            data-phase={phase}
            data-input={inputKind ?? undefined}
            data-direction={direction}
            data-glow={glow ? 'true' : undefined}
            data-wave={wave && waveAmplitude > 0 ? 'true' : undefined}
            data-reduced-holding={isReducedHolding ? 'true' : undefined}
            aria-describedby={hintId}
            style={customStyles}
            onPointerDown={handlePointerDown}
            onPointerMove={handlePointerMove}
            onPointerUp={(event) => endPointer(event)}
            onPointerCancel={(event) => endPointer(event, { drifted: true, pointerEnded: true })}
            onLostPointerCapture={handleLostPointerCapture}
            onPointerLeave={handlePointerLeave}
            onClick={handleClick}
            onKeyDown={handleKeyDown}
            onKeyUp={handleKeyUp}
            onBlur={() => {
                if (inputKindRef.current === 'key') {
                    releaseHold({ drifted: true });
                }
            }}
            onContextMenu={(event) => event.preventDefault()}
        >
            {glow ? <span className="hold-button__glow" aria-hidden="true" /> : null}
            <span className="hold-button__pulse" aria-hidden="true" />
            <span className="hold-button__label">
                {labels}
                {isReducedHolding ? (
                    <span className="hold-button__countdown" aria-hidden="true">
                        {`Đang giữ · ${formatReducedCountdown(reducedMotionRemainingMs)}`}
                    </span>
                ) : null}
            </span>
            <span ref={clipRef} className="hold-button__clip" aria-hidden="true">
                <span ref={fillRef} className="hold-button__fill">
                    <span ref={labelFillRef} className="hold-button__label hold-button__label--fill">
                        {labels}
                    </span>
                    {wave && waveAmplitude > 0 ? (
                        <span className="hold-button__highlight" aria-hidden="true" />
                    ) : null}
                </span>
            </span>
            <span id={hintId} className="hold-button__sr">
                {screenReaderHint}
            </span>
            <span className="hold-button__sr" aria-live="polite" aria-atomic="true">
                {liveStatusText}
            </span>
        </button>
    );
}

export default HoldButton;
