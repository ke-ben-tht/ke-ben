import { useCallback, useLayoutEffect, useRef, type RefObject } from 'react';
import { isMotionAllowed } from '../motion';
import {
    mouthPathForBaseMood,
    shieldMouthPath,
    type ShieldMood,
} from './KeBenShieldStatic';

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
const BLINK_CLOSE_SECONDS = 0.055;
const BLINK_HOLD_END_SECONDS = 0.095;
const BLINK_TOTAL_SECONDS = 0.165;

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

interface LightShieldElements {
    artwork: HTMLDivElement;
    body: SVGGElement;
    eyesMove: SVGGElement;
    eyesBlink: SVGGElement;
    eyesClosed: SVGGElement;
    smileMove: SVGGElement;
    smileScale: SVGGElement;
    mouth: SVGPathElement | null;
}

interface SpringChannel {
    value: number;
    velocity: number;
    target: number;
}

interface MoodSpringSession {
    elements: LightShieldElements;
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

interface ActiveLightReaction {
    kind: ShieldReaction;
    elements: LightShieldElements;
    animations: Animation[];
    timers: number[];
    detachBreathe?: () => void;
    moodSession?: MoodSpringSession;
}

function queryLightShieldElements(artwork: HTMLDivElement): LightShieldElements | null {
    const body = artwork.querySelector<SVGGElement>('[data-shield-body]');
    const eyesMove = artwork.querySelector<SVGGElement>('[data-shield-eyes-move]');
    const eyesBlink = artwork.querySelector<SVGGElement>('[data-shield-eyes-blink]');
    const eyesClosed = artwork.querySelector<SVGGElement>('[data-shield-eyes-closed]');
    const smileMove = artwork.querySelector<SVGGElement>('[data-shield-smile-move]');
    const smileScale = artwork.querySelector<SVGGElement>('[data-shield-smile-scale]');
    if (!body || !eyesMove || !eyesBlink || !eyesClosed || !smileMove || !smileScale) {
        return null;
    }
    return {
        artwork,
        body,
        eyesMove,
        eyesBlink,
        eyesClosed,
        smileMove,
        smileScale,
        mouth: smileScale.querySelector<SVGPathElement>('[data-shield-mouth]'),
    };
}

function createSpringChannel(initialValue: number): SpringChannel {
    return { value: initialValue, velocity: 0, target: initialValue };
}

function stepSpring(
    channel: SpringChannel,
    response: number,
    dampingRatio: number,
    dt: number,
    valueEpsilon: number,
    velocityEpsilon: number,
): boolean {
    const omega = (2 * Math.PI) / response;
    const displacement = channel.value - channel.target;
    const initialVelocity = channel.velocity;

    let nextValue: number;
    let nextVelocity: number;

    if (dampingRatio < 1) {
        const dampedOmega = omega * Math.sqrt(1 - dampingRatio * dampingRatio);
        const decay = Math.exp(-dampingRatio * omega * dt);
        const cosTerm = Math.cos(dampedOmega * dt);
        const sinTerm = Math.sin(dampedOmega * dt);
        const coeffA = displacement;
        const coeffB = (initialVelocity + dampingRatio * omega * displacement) / dampedOmega;
        nextValue = channel.target + decay * (coeffA * cosTerm + coeffB * sinTerm);
        nextVelocity =
            decay *
            ((coeffB * dampedOmega - coeffA * dampingRatio * omega) * cosTerm -
                (coeffA * dampedOmega + coeffB * dampingRatio * omega) * sinTerm);
    } else {
        const decay = Math.exp(-omega * dt);
        const coeff = (initialVelocity + omega * displacement) * dt;
        nextValue = channel.target + decay * (displacement + coeff);
        nextVelocity = decay * (initialVelocity - omega * coeff);
    }

    if (
        Math.abs(channel.target - nextValue) <= valueEpsilon &&
        Math.abs(nextVelocity) <= velocityEpsilon
    ) {
        channel.value = channel.target;
        channel.velocity = 0;
        return true;
    }

    channel.value = nextValue;
    channel.velocity = nextVelocity;
    return false;
}

function smoothstepUnit(value: number): number {
    const clamped = Math.max(0, Math.min(1, value));
    return clamped * clamped * (3 - 2 * clamped);
}

function evaluateBlinkClosure(elapsedSeconds: number): number {
    if (elapsedSeconds < BLINK_CLOSE_SECONDS) {
        return smoothstepUnit(elapsedSeconds / BLINK_CLOSE_SECONDS);
    }
    if (elapsedSeconds < BLINK_HOLD_END_SECONDS) {
        return 1;
    }
    const openDuration = BLINK_TOTAL_SECONDS - BLINK_HOLD_END_SECONDS;
    return 1 - smoothstepUnit((elapsedSeconds - BLINK_HOLD_END_SECONDS) / openDuration);
}

function applyBlinkStyles(elements: LightShieldElements, closedFactor: number) {
    if (closedFactor <= 0.001) {
        elements.eyesBlink.style.transform = '';
        elements.eyesBlink.style.opacity = '1';
        elements.eyesClosed.style.opacity = '0';
        return;
    }
    const eyeScaleX = 1 + 0.04 * closedFactor;
    const eyeScaleY = 1 - 0.86 * closedFactor;
    const openOpacity = Math.max(0, 1 - closedFactor * 1.45);
    const closedOpacity = Math.max(0, Math.min(1, (closedFactor - 0.25) / 0.6));
    elements.eyesBlink.style.transform = `scale(${eyeScaleX.toFixed(4)}, ${eyeScaleY.toFixed(4)})`;
    elements.eyesBlink.style.opacity = openOpacity.toFixed(3);
    elements.eyesClosed.style.opacity = closedOpacity.toFixed(3);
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

function resetLightElements(elements: LightShieldElements) {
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

function runElementAnimation(
    element: SVGElement | null,
    keyframes: Keyframe[],
    options: KeyframeAnimationOptions,
    bucket: Animation[],
) {
    if (!element || typeof element.animate !== 'function') {
        return;
    }
    bucket.push(element.animate(keyframes, options));
}

export function useLightShieldReaction(artworkRef: RefObject<HTMLDivElement | null>) {
    const activeRef = useRef<ActiveLightReaction | null>(null);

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
        resetLightElements(active.elements);
    }, []);

    useLayoutEffect(() => {
        const media = window.matchMedia?.(MOTION_ALLOWED);
        const handleChange = () => {
            if (!isMotionAllowed()) stop();
        };
        media?.addEventListener?.('change', handleChange);
        return () => {
            media?.removeEventListener?.('change', handleChange);
            stop();
        };
    }, [artworkRef, stop]);

    const play = useCallback(
        (kind: ShieldReaction, opts?: { level?: number | null }) => {
            const artwork = artworkRef.current;
            const elements = artwork ? queryLightShieldElements(artwork) : null;
            if (!elements) return;

            if (kind === 'mood') {
                const rawLevel = opts?.level;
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
                    const active: ActiveLightReaction = {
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
                let active: ActiveLightReaction;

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
                    const dt = Math.min(0.05, Math.max(0.001, (now - previousTime) / 1000));

                    const settledCurve = stepSpring(session.mouthCurve, 0.34, 0.8, dt, 0.002, 0.01);
                    const settledWidth = stepSpring(session.mouthWidth, 0.36, 0.82, dt, 0.001, 0.01);
                    const settledTilt = stepSpring(session.bodyTilt, 0.44, 0.76, dt, 0.02, 0.1);
                    const settledBodyY = stepSpring(session.bodyY, 0.38, 0.68, dt, 0.15, 1);
                    const settledEyeX = stepSpring(session.eyeX, 0.3, 0.88, dt, 0.15, 1);
                    const settledEyeY = stepSpring(session.eyeY, 0.3, 0.88, dt, 0.15, 1);

                    let blinkRunning = false;
                    if (session.blinkElapsed !== null) {
                        session.blinkElapsed += dt;
                        if (session.blinkElapsed >= BLINK_TOTAL_SECONDS) {
                            session.blinkElapsed = null;
                            applyBlinkStyles(session.elements, 0);
                        } else {
                            blinkRunning = true;
                            applyBlinkStyles(session.elements, evaluateBlinkClosure(session.blinkElapsed));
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
            const active: ActiveLightReaction = { kind, elements, animations, timers };
            activeRef.current = active;

            elements.artwork.dataset.shieldReaction = kind;

            if (kind === 'breathe') {
                active.detachBreathe = attachShieldBreatheObserver(elements.artwork);
                return;
            }

            if (kind === 'nod') {
                if (!motion) {
                    stop();
                    return;
                }
                elements.eyesClosed.style.opacity = '1';
                elements.eyesBlink.style.opacity = '0';
                runElementAnimation(
                    elements.eyesBlink,
                    [
                        { opacity: 1, transform: 'scaleY(1)', offset: 0 },
                        { opacity: 0, transform: 'scaleY(0.1)', offset: 0.08 },
                        { opacity: 0, transform: 'scaleY(0.1)', offset: 0.72 },
                        { opacity: 1, transform: 'scaleY(1)', offset: 0.85 },
                        { opacity: 1, transform: 'scaleY(1)', offset: 1 },
                    ],
                    { duration: 1060, easing: EASE_SINE_IN_OUT },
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
                    { duration: 1060, easing: EASE_SINE_IN_OUT },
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
                    { duration: 1060, easing: EASE_SINE_IN_OUT },
                    animations,
                );
                timers.push(
                    window.setTimeout(() => {
                        if (activeRef.current === active) {
                            stop();
                        }
                    }, 1080),
                );
                return;
            }

            elements.body.style.transform = 'rotate(-5deg)';
            elements.smileScale.style.transform = 'scale(0.76, 0.8)';

            if (!motion) {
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
            timers.push(
                window.setTimeout(() => {
                    if (activeRef.current === active) {
                        stop();
                    }
                }, totalMs),
            );
        },
        [artworkRef, stop],
    );

    return { play, stop };
}
