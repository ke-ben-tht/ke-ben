import { useCallback, useLayoutEffect, useRef, type RefObject } from 'react';
import { isMotionAllowed } from '../motion';
import {
    mouthPathForBaseMood,
    shieldMouthPath,
    type ShieldMood,
} from './KeBenShield';
import {
    applyShieldBlinkStyles,
    blinkTotalSeconds,
    createSpringChannel,
    evaluateBlinkClosure,
    queryShieldSvgElements,
    runElementAnimation,
    stepSpring,
    type ShieldSvgElements,
    type SpringChannel,
} from './shieldSpringEngine';

export type ShieldReaction = 'nod' | 'comfort' | 'breathe' | 'mood';

export interface ShieldMoodPose {
    mouthCurve: number;
    mouthWidth: number;
    bodyTilt: number;
    bodyY: number;
    eyeX: number;
    eyeY: number;
}

const MOTION_ALLOWED = '(prefers-reduced-motion: no-preference)';
const EASE_SINE_IN_OUT = 'cubic-bezier(0.37, 0, 0.63, 1)';
const MOOD_BLINK_HOLD_SECONDS = 0.04;
const MOOD_BLINK_TOTAL_SECONDS = blinkTotalSeconds(MOOD_BLINK_HOLD_SECONDS);

export function baseMoodPose(mood: ShieldMood): ShieldMoodPose {
    if (mood === 'sad') {
        return { mouthCurve: -1, mouthWidth: 1, bodyTilt: 0, bodyY: 0, eyeX: 0, eyeY: 0 };
    }
    if (mood === 'calm') {
        return { mouthCurve: 0.289, mouthWidth: 0.8814, bodyTilt: 0, bodyY: 0, eyeX: 0, eyeY: 0 };
    }
    return { mouthCurve: 1, mouthWidth: 1, bodyTilt: 0, bodyY: 0, eyeX: 0, eyeY: 0 };
}

export function moodPoseForLevel(level: number): ShieldMoodPose {
    if (level <= 1) {
        return { mouthCurve: -0.95, mouthWidth: 0.84, bodyTilt: -6.5, bodyY: 22, eyeX: -16, eyeY: 24 };
    }
    if (level === 2) {
        return { mouthCurve: -0.42, mouthWidth: 0.86, bodyTilt: -3.8, bodyY: 10, eyeX: -9, eyeY: 12 };
    }
    if (level === 3) {
        return { mouthCurve: 0.06, mouthWidth: 0.84, bodyTilt: 0, bodyY: 0, eyeX: 0, eyeY: 0 };
    }
    if (level === 4) {
        return { mouthCurve: 0.58, mouthWidth: 0.94, bodyTilt: 2.5, bodyY: -10, eyeX: 9, eyeY: -10 };
    }
    return { mouthCurve: 1, mouthWidth: 1.05, bodyTilt: 4, bodyY: -18, eyeX: 14, eyeY: -20 };
}

export function readBaseMood(artwork: HTMLDivElement): ShieldMood {
    const raw = artwork.dataset.shieldBaseMood;
    if (raw === 'sad' || raw === 'calm' || raw === 'happy') {
        return raw;
    }
    return 'happy';
}

export function attachShieldBreatheObserver(artwork: HTMLDivElement): () => void {
    artwork.classList.add('shield-artwork--breathing');
    let isIntersecting = true;

    const syncPaused = () => {
        artwork.classList.toggle(
            'shield-artwork--breathing-paused',
            document.hidden || !isIntersecting,
        );
    };

    const observer =
        typeof IntersectionObserver !== 'undefined'
            ? new IntersectionObserver((entries) => {
                isIntersecting = entries.some((entry) => entry.isIntersecting);
                syncPaused();
            })
            : null;
    observer?.observe(artwork);
    document.addEventListener('visibilitychange', syncPaused);
    syncPaused();

    return () => {
        observer?.disconnect();
        document.removeEventListener('visibilitychange', syncPaused);
        artwork.classList.remove('shield-artwork--breathing', 'shield-artwork--breathing-paused');
    };
}

interface MoodSpringSession {
    elements: ShieldSvgElements;
    baseMood: ShieldMood;
    activeLevel: number | null;
    returningToBase: boolean;
    rafId: number;
    lastTimestamp: number;
    blinkElapsed: number | null;
    mouthCurve: SpringChannel;
    mouthWidth: SpringChannel;
    bodyTilt: SpringChannel;
    bodyY: SpringChannel;
    eyeX: SpringChannel;
    eyeY: SpringChannel;
}

interface ActiveShieldReaction {
    kind: ShieldReaction;
    elements: ShieldSvgElements;
    animations: Animation[];
    timers: number[];
    detachBreathe?: () => void;
    moodSession?: MoodSpringSession;
}

function renderMoodSpringFrame(session: MoodSpringSession) {
    const { elements, mouthCurve, mouthWidth, bodyTilt, bodyY, eyeX, eyeY } = session;
    if (elements.mouth) {
        elements.mouth.setAttribute('d', shieldMouthPath(mouthCurve.value, mouthWidth.value));
    }

    const stretch = Math.max(-0.055, Math.min(0.055, -bodyY.velocity * 0.00013));
    const scaleY = 1 + stretch;
    const scaleX = 1 - stretch * 0.55;
    elements.body.style.transform =
        `translate3d(0, ${bodyY.value.toFixed(2)}px, 0) ` +
        `rotate(${bodyTilt.value.toFixed(2)}deg) ` +
        `scale(${scaleX.toFixed(4)}, ${scaleY.toFixed(4)})`;

    elements.eyesMove.style.transform = `translate3d(${eyeX.value.toFixed(2)}px, ${eyeY.value.toFixed(2)}px, 0)`;
    elements.smileMove.style.transform =
        `translate3d(${(eyeX.value * 0.32).toFixed(2)}px, ${(eyeY.value * 0.38).toFixed(2)}px, 0)`;
    elements.smileScale.style.transform = '';
}

function resetShieldReactionElements(elements: ShieldSvgElements) {
    elements.body.style.transform = '';
    elements.eyesMove.style.transform = '';
    elements.eyesBlink.style.transform = '';
    elements.eyesBlink.style.opacity = '1';
    elements.eyesClosed.style.transform = '';
    elements.eyesClosed.style.opacity = '0';
    elements.smileMove.style.transform = '';
    elements.smileScale.style.transform = '';
    if (elements.mouth) {
        elements.mouth.setAttribute('d', mouthPathForBaseMood(readBaseMood(elements.artwork)));
    }
    delete elements.artwork.dataset.shieldReaction;
    delete elements.artwork.dataset.shieldMoodLevel;
}

export function useNativeShieldReaction(artworkRef: RefObject<HTMLDivElement | null>) {
    const activeRef = useRef<ActiveShieldReaction | null>(null);

    const stop = useCallback(() => {
        const active = activeRef.current;
        if (!active) return;
        activeRef.current = null;
        if (active.moodSession && active.moodSession.rafId !== 0) {
            window.cancelAnimationFrame(active.moodSession.rafId);
            active.moodSession.rafId = 0;
        }
        for (const timer of active.timers) {
            window.clearTimeout(timer);
        }
        for (const animation of active.animations) {
            animation.cancel();
        }
        active.detachBreathe?.();
        resetShieldReactionElements(active.elements);
    }, []);

    const play = useCallback(
        (kind: ShieldReaction, options?: { level?: number | null }) => {
            const artwork = artworkRef.current;
            const elements = artwork ? queryShieldSvgElements(artwork) : null;
            if (!elements) return;

            if (kind === 'mood') {
                const rawLevel = options?.level;
                const normalizedLevel =
                    rawLevel === null || rawLevel === undefined
                        ? null
                        : Math.max(1, Math.min(5, Math.round(rawLevel)));
                const existing = activeRef.current;
                const reusableSession =
                    existing?.kind === 'mood' && existing.elements.artwork === elements.artwork
                        ? existing.moodSession
                        : undefined;

                if (normalizedLevel === null && !reusableSession) {
                    if (existing?.kind === 'mood') stop();
                    return;
                }

                const motion = isMotionAllowed();
                const baseMood = reusableSession?.baseMood ?? readBaseMood(elements.artwork);

                if (!motion) {
                    if (normalizedLevel === null) {
                        stop();
                        return;
                    }
                    stop();
                    const staticPose = moodPoseForLevel(normalizedLevel);
                    const active: ActiveShieldReaction = {
                        kind: 'mood',
                        elements,
                        animations: [],
                        timers: [],
                    };
                    activeRef.current = active;
                    elements.artwork.dataset.shieldReaction = 'mood';
                    elements.artwork.dataset.shieldMoodLevel = String(normalizedLevel);
                    if (elements.mouth) {
                        elements.mouth.setAttribute(
                            'd',
                            shieldMouthPath(staticPose.mouthCurve, staticPose.mouthWidth),
                        );
                    }
                    return;
                }

                let session: MoodSpringSession;
                let active: ActiveShieldReaction;

                if (reusableSession && existing) {
                    session = reusableSession;
                    active = existing;
                } else {
                    stop();
                    const initialPose = baseMoodPose(baseMood);
                    session = {
                        elements,
                        baseMood,
                        activeLevel: null,
                        returningToBase: false,
                        rafId: 0,
                        lastTimestamp: 0,
                        blinkElapsed: null,
                        mouthCurve: createSpringChannel(initialPose.mouthCurve),
                        mouthWidth: createSpringChannel(initialPose.mouthWidth),
                        bodyTilt: createSpringChannel(initialPose.bodyTilt),
                        bodyY: createSpringChannel(initialPose.bodyY),
                        eyeX: createSpringChannel(initialPose.eyeX),
                        eyeY: createSpringChannel(initialPose.eyeY),
                    };
                    active = {
                        kind: 'mood',
                        elements,
                        animations: [],
                        timers: [],
                        moodSession: session,
                    };
                    activeRef.current = active;
                }

                const previousLevel = session.activeLevel;
                session.activeLevel = normalizedLevel;
                session.returningToBase = normalizedLevel === null;
                elements.artwork.dataset.shieldReaction = 'mood';

                const targetPose =
                    normalizedLevel === null
                        ? baseMoodPose(baseMood)
                        : moodPoseForLevel(normalizedLevel);

                if (normalizedLevel === null) {
                    delete elements.artwork.dataset.shieldMoodLevel;
                } else {
                    elements.artwork.dataset.shieldMoodLevel = String(normalizedLevel);
                }

                session.mouthCurve.target = targetPose.mouthCurve;
                session.mouthWidth.target = targetPose.mouthWidth;
                session.bodyTilt.target = targetPose.bodyTilt;
                session.bodyY.target = targetPose.bodyY;
                session.eyeX.target = targetPose.eyeX;
                session.eyeY.target = targetPose.eyeY;

                if (normalizedLevel !== null && normalizedLevel !== previousLevel) {
                    if (normalizedLevel === 5) {
                        session.bodyY.velocity -= 460;
                        session.mouthCurve.velocity += 2.2;
                    } else if (normalizedLevel === 4) {
                        session.bodyY.velocity -= 180;
                    } else if (normalizedLevel === 1) {
                        session.bodyY.velocity += 130;
                    } else if (normalizedLevel === 2) {
                        session.bodyY.velocity += 60;
                    }
                    if (session.blinkElapsed === null) {
                        session.blinkElapsed = 0;
                    }
                }

                const tick = (now: number) => {
                    session.rafId = 0;
                    if (activeRef.current !== active) {
                        return;
                    }
                    const previousTime = session.lastTimestamp || now;
                    session.lastTimestamp = now;
                    const deltaSeconds = Math.min(0.05, Math.max(0.001, (now - previousTime) / 1000));

                    const settledCurve = stepSpring(session.mouthCurve, 0.34, 0.8, deltaSeconds, 0.002, 0.01);
                    const settledWidth = stepSpring(session.mouthWidth, 0.36, 0.82, deltaSeconds, 0.001, 0.01);
                    const settledTilt = stepSpring(session.bodyTilt, 0.44, 0.76, deltaSeconds, 0.02, 0.1);
                    const settledBodyY = stepSpring(session.bodyY, 0.38, 0.68, deltaSeconds, 0.15, 1);
                    const settledEyeX = stepSpring(session.eyeX, 0.3, 0.88, deltaSeconds, 0.15, 1);
                    const settledEyeY = stepSpring(session.eyeY, 0.3, 0.88, deltaSeconds, 0.15, 1);

                    let blinkRunning = false;
                    if (session.blinkElapsed !== null) {
                        session.blinkElapsed += deltaSeconds;
                        if (session.blinkElapsed >= MOOD_BLINK_TOTAL_SECONDS) {
                            session.blinkElapsed = null;
                            applyShieldBlinkStyles(session.elements.eyesBlink, session.elements.eyesClosed, 0);
                        } else {
                            blinkRunning = true;
                            applyShieldBlinkStyles(
                                session.elements.eyesBlink,
                                session.elements.eyesClosed,
                                evaluateBlinkClosure(session.blinkElapsed, MOOD_BLINK_HOLD_SECONDS),
                            );
                        }
                    }

                    renderMoodSpringFrame(session);

                    const allSettled =
                        settledCurve &&
                        settledWidth &&
                        settledTilt &&
                        settledBodyY &&
                        settledEyeX &&
                        settledEyeY &&
                        !blinkRunning;

                    if (!allSettled) {
                        session.rafId = window.requestAnimationFrame(tick);
                        return;
                    }

                    if (session.returningToBase) {
                        stop();
                    }
                };

                if (session.rafId === 0) {
                    session.lastTimestamp = performance.now();
                    session.rafId = window.requestAnimationFrame(tick);
                }
                return;
            }

            stop();

            const motion = isMotionAllowed();
            if (!motion && kind === 'breathe') {
                return;
            }

            const animations: Animation[] = [];
            const timers: number[] = [];
            const active: ActiveShieldReaction = { kind, elements, animations, timers };
            activeRef.current = active;

            elements.artwork.dataset.shieldReaction = kind;

            if (kind === 'breathe') {
                active.detachBreathe = attachShieldBreatheObserver(elements.artwork);
                return;
            }

            const scheduleStopAfterAnimations = (fallbackMs: number) => {
                const finishIfActive = () => {
                    if (activeRef.current === active) {
                        stop();
                    }
                };
                const finishedPromises = animations
                    .map((animation) => animation.finished)
                    .filter((promise): promise is Promise<Animation> => Boolean(promise && typeof promise.then === 'function'));
                if (finishedPromises.length > 0) {
                    void Promise.all(finishedPromises).then(finishIfActive, () => {});
                    timers.push(window.setTimeout(finishIfActive, fallbackMs + 120));
                    return;
                }
                timers.push(window.setTimeout(finishIfActive, fallbackMs));
            };

            if (kind === 'nod') {
                if (!motion) {
                    stop();
                    return;
                }
                const nodDurationMs = 1060;
                runElementAnimation(
                    elements.eyesBlink,
                    [
                        { opacity: 1, transform: 'scaleY(1)', offset: 0 },
                        { opacity: 0, transform: 'scaleY(0.1)', offset: 0.08 },
                        { opacity: 0, transform: 'scaleY(0.1)', offset: 0.72 },
                        { opacity: 1, transform: 'scaleY(1)', offset: 0.85 },
                        { opacity: 1, transform: 'scaleY(1)', offset: 1 },
                    ],
                    { duration: nodDurationMs, easing: EASE_SINE_IN_OUT },
                    animations,
                );
                runElementAnimation(
                    elements.eyesClosed,
                    [
                        { opacity: 0, offset: 0 },
                        { opacity: 1, offset: 0.08 },
                        { opacity: 1, offset: 0.72 },
                        { opacity: 0, offset: 0.85 },
                        { opacity: 0, offset: 1 },
                    ],
                    { duration: nodDurationMs, easing: EASE_SINE_IN_OUT },
                    animations,
                );
                runElementAnimation(
                    elements.body,
                    [
                        { transform: 'translate3d(0, 0, 0) rotate(0deg)', offset: 0 },
                        { transform: 'translate3d(0, 22px, 0) rotate(3deg)', offset: 0.24 },
                        { transform: 'translate3d(0, 0, 0) rotate(0deg)', offset: 0.48 },
                        { transform: 'translate3d(0, 16px, 0) rotate(2deg)', offset: 0.7 },
                        { transform: 'translate3d(0, 0, 0) rotate(0deg)', offset: 1 },
                    ],
                    { duration: nodDurationMs, easing: EASE_SINE_IN_OUT },
                    animations,
                );
                scheduleStopAfterAnimations(nodDurationMs);
                return;
            }

            if (!motion) {
                elements.body.style.transform = 'rotate(-5deg)';
                elements.smileScale.style.transform = 'scale(0.76, 0.8)';
                return;
            }

            const totalMs = 1520;
            runElementAnimation(
                elements.smileScale,
                [
                    { transform: 'scale(1, 1)', offset: 0 },
                    { transform: 'scale(0.76, 0.8)', offset: 0.24 },
                    { transform: 'scale(0.76, 0.8)', offset: 0.76 },
                    { transform: 'scale(1, 1)', offset: 1 },
                ],
                { duration: totalMs, easing: EASE_SINE_IN_OUT },
                animations,
            );
            runElementAnimation(
                elements.body,
                [
                    { transform: 'rotate(0deg)', offset: 0 },
                    { transform: 'rotate(-5deg)', offset: 0.24 },
                    { transform: 'rotate(-5deg)', offset: 0.76 },
                    { transform: 'rotate(0deg)', offset: 1 },
                ],
                { duration: totalMs, easing: EASE_SINE_IN_OUT },
                animations,
            );
            scheduleStopAfterAnimations(totalMs);
        },
        [artworkRef, stop],
    );

    useLayoutEffect(() => {
        const media = window.matchMedia?.(MOTION_ALLOWED);
        const handleChange = () => {
            if (isMotionAllowed()) return;
            const level = activeRef.current?.moodSession?.activeLevel;
            if (level != null) {
                play('mood', { level });
            } else {
                stop();
            }
        };
        media?.addEventListener?.('change', handleChange);
        return () => {
            media?.removeEventListener?.('change', handleChange);
            stop();
        };
    }, [play, stop]);

    return { play, stop };
}
