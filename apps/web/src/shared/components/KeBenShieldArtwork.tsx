import {
    useCallback,
    useEffect,
    useLayoutEffect,
    useRef,
    type RefObject,
} from 'react';
import { gsap } from 'gsap';
import { isMotionAllowed } from '../motion';
import {
    attachShieldBreatheObserver,
    baseMoodPose,
    moodPoseForLevel,
    readBaseMood,
    type ShieldReaction,
} from './useLightShieldReaction';
import {
    mouthPathForBaseMood,
    shieldMouthPath,
    type ShieldMood,
} from './KeBenShieldStatic';
export {
    KeBenShieldStatic as KeBenShieldArtwork,
    KeBenShieldStatic,
    type KeBenShieldArtworkProps,
    type ShieldMood,
} from './KeBenShieldStatic';

gsap.config({ autoSleep: 20 });
gsap.ticker.lagSmoothing(500, 33);

const MOTION_ALLOWED = '(prefers-reduced-motion: no-preference)';
const ZERO_ORIGIN = '0 0';

const MAX_TRACKED_CHARS = 22;
const STOP_TYPING_DELAY_MS = 520;
const FOCUS_IDLE_DELAY_MS = 850;
const WANDER_AWAY_DELAY_MS = 2800;
const MAX_AUTO_WANDER_STEPS = 2;
const HOVER_ENTER_PADDING = 36;
const HOVER_EXIT_PADDING = 58;
const HOVER_DODGE_COOLDOWN_MS = 420;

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

interface ShieldNodes {
    body: Element;
    eyesMove: Element;
    eyesBlink: Element;
    eyesClosed: Element;
    smileMove: Element;
    smileScale: Element;
    idle?: IdleLoopHandle;
    reacting?: boolean;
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

const shieldNodesCache = new WeakMap<HTMLElement, ShieldNodes>();

function queryShieldNodes(artwork: HTMLElement): ShieldNodes | null {
    const cached = shieldNodesCache.get(artwork);
    if (cached && (cached.body.isConnected || artwork.contains(cached.body))) {
        return cached;
    }
    const body = artwork.querySelector('[data-shield-body]');
    const eyesMove = artwork.querySelector('[data-shield-eyes-move]');
    const eyesBlink = artwork.querySelector('[data-shield-eyes-blink]');
    const eyesClosed = artwork.querySelector('[data-shield-eyes-closed]');
    const smileMove = artwork.querySelector('[data-shield-smile-move]');
    const smileScale = artwork.querySelector('[data-shield-smile-scale]');
    if (!body || !eyesMove || !eyesBlink || !eyesClosed || !smileMove || !smileScale) {
        return null;
    }
    const nodes: ShieldNodes = { body, eyesMove, eyesBlink, eyesClosed, smileMove, smileScale };
    shieldNodesCache.set(artwork, nodes);
    return nodes;
}

function killNodeTweens(nodes: ShieldNodes) {
    gsap.killTweensOf([
        nodes.body,
        nodes.eyesMove,
        nodes.eyesBlink,
        nodes.eyesClosed,
        nodes.smileMove,
        nodes.smileScale,
    ]);
}

function appendBlink(timeline: gsap.core.Timeline, nodes: ShieldNodes, position?: gsap.Position, hold = 0.085) {
    timeline
        .to(
            nodes.eyesBlink,
            {
                scaleY: 0.12,
                scaleX: 1.04,
                opacity: 0,
                duration: 0.08,
                ease: 'power2.in',
                svgOrigin: ZERO_ORIGIN,
            },
            position,
        )
        .to(
            nodes.eyesClosed,
            {
                opacity: 1,
                scaleX: 1,
                scaleY: 1,
                duration: 0.06,
                ease: 'power2.out',
                svgOrigin: ZERO_ORIGIN,
            },
            '<0.03',
        )
        .to(
            nodes.eyesClosed,
            {
                opacity: 0,
                scaleX: 0.94,
                scaleY: 0.5,
                duration: 0.07,
                ease: 'power2.in',
                svgOrigin: ZERO_ORIGIN,
            },
            `+=${hold}`,
        )
        .to(
            nodes.eyesBlink,
            {
                scaleY: 1,
                scaleX: 1,
                opacity: 1,
                duration: 0.11,
                ease: 'power2.out',
                svgOrigin: ZERO_ORIGIN,
            },
            '<0.02',
        );
}

function buildGlanceAndBlink(
    nodes: ShieldNodes,
    direction: 'left-first' | 'right-first' = 'left-first',
): gsap.core.Timeline {
    const timeline = gsap.timeline();
    const firstX = direction === 'left-first' ? -52 : 52;
    const secondX = direction === 'left-first' ? 54 : -48;
    const firstY = direction === 'left-first' ? -10 : 8;
    const secondY = direction === 'left-first' ? -10 : -16;
    const firstTilt = direction === 'left-first' ? -2 : 2;
    const secondTilt = direction === 'left-first' ? 2.2 : -1.8;

    timeline
        .to(nodes.eyesClosed, { opacity: 0, scaleX: 0.94, scaleY: 0.5, duration: 0.1, ease: 'power2.in', svgOrigin: ZERO_ORIGIN }, 0)
        .to(nodes.eyesBlink, { scaleX: 1, scaleY: 1, opacity: 1, duration: 0.16, ease: 'power2.out', svgOrigin: ZERO_ORIGIN }, 0)
        .to(nodes.eyesMove, { x: firstX, y: firstY, duration: 0.3, ease: 'back.out(1.2)' }, 0)
        .to(nodes.smileMove, { x: firstX * 0.34, y: firstY * 0.3, duration: 0.3, ease: 'power3.out' }, 0)
        .to(nodes.smileScale, { scaleX: 1, scaleY: 1, duration: 0.24, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, 0)
        .to(nodes.body, { rotation: firstTilt, x: 0, y: 0, duration: 0.34, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, 0)
        .to(nodes.eyesMove, { x: secondX, y: secondY, duration: 0.34, ease: 'back.out(1.2)' }, '+=0.34')
        .to(nodes.smileMove, { x: secondX * 0.34, y: secondY * 0.3, duration: 0.34, ease: 'power3.out' }, '<')
        .to(nodes.body, { rotation: secondTilt, duration: 0.36, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, '<')
        .to(nodes.eyesMove, { x: 0, y: 0, duration: 0.28, ease: 'power3.out' }, '+=0.36')
        .to(nodes.smileMove, { x: 0, y: 0, duration: 0.28, ease: 'power3.out' }, '<')
        .to(nodes.body, { rotation: 0, duration: 0.3, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, '<');

    appendBlink(timeline, nodes, '+=0.18');
    return timeline;
}

interface IdleLoopHandle {
    pause: () => void;
    resume: () => void;
    kill: () => void;
}

const IDLE_STEP_DELAYS_MS = [3800, 5200, 6000] as const;
const MAX_IDLE_CYCLES = 3;

function startIdleLoop(nodes: ShieldNodes): IdleLoopHandle {
    let timerId: number | null = null;
    let activeTimeline: gsap.core.Timeline | null = null;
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
        if (stopped || nodes.reacting || document.hidden || !windowFocused || stepIndex >= MAX_IDLE_CYCLES) {
            return;
        }
        clearTimer();
        const delayMs = IDLE_STEP_DELAYS_MS[stepIndex % IDLE_STEP_DELAYS_MS.length];
        timerId = window.setTimeout(() => {
            timerId = null;
            if (stopped || nodes.reacting || document.hidden || !windowFocused || stepIndex >= MAX_IDLE_CYCLES) {
                return;
            }
            const currentStep = stepIndex % 3;
            stepIndex += 1;
            let timeline: gsap.core.Timeline;
            if (currentStep === 0) {
                timeline = buildGlanceAndBlink(nodes, 'left-first');
            } else if (currentStep === 1) {
                timeline = buildGlanceAndBlink(nodes, 'right-first');
            } else {
                timeline = gsap.timeline();
                appendBlink(timeline, nodes, 0);
            }
            timeline.eventCallback('onComplete', () => {
                if (activeTimeline === timeline) {
                    activeTimeline = null;
                }
                scheduleStep();
            });
            activeTimeline = timeline;
        }, delayMs);
    };

    const pauseLoop = () => {
        clearTimer();
        activeTimeline?.kill();
        activeTimeline = null;
    };

    const handleVisibility = () => {
        if (document.hidden) {
            pauseLoop();
            return;
        }
        if (!activeTimeline && windowFocused) {
            scheduleStep();
        }
    };

    const handleBlur = () => {
        windowFocused = false;
        pauseLoop();
    };

    const handleFocus = () => {
        windowFocused = true;
        if (!activeTimeline && !document.hidden) {
            scheduleStep();
        }
    };

    document.addEventListener('visibilitychange', handleVisibility);
    window.addEventListener('blur', handleBlur);
    window.addEventListener('focus', handleFocus);
    scheduleStep();

    const handle = {
        pause: pauseLoop,
        resume: scheduleStep,
        kill: () => {
            if (nodes.idle === handle) nodes.idle = undefined;
            if (stopped) {
                return;
            }
            stopped = true;
            pauseLoop();
            document.removeEventListener('visibilitychange', handleVisibility);
            window.removeEventListener('blur', handleBlur);
            window.removeEventListener('focus', handleFocus);
        },
    };
    nodes.idle = handle;
    return handle;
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

function resetShieldToNeutral(nodes: ShieldNodes, duration = 0.32) {
    const move = duration === 0 ? gsap.set : gsap.to;
    move(nodes.eyesMove, {
        x: 0,
        y: 0,
        duration,
        ease: 'power3.out',
        overwrite: 'auto',
    });
    move(nodes.eyesClosed, {
        opacity: 0,
        scaleX: 0.94,
        scaleY: 0.5,
        duration: Math.min(0.12, duration),
        ease: 'power2.in',
        svgOrigin: ZERO_ORIGIN,
        overwrite: 'auto',
    });
    move(nodes.eyesBlink, {
        scaleX: 1,
        scaleY: 1,
        opacity: 1,
        duration: Math.min(0.24, duration),
        ease: 'power3.out',
        svgOrigin: ZERO_ORIGIN,
        overwrite: 'auto',
    });
    move(nodes.smileMove, {
        x: 0,
        y: 0,
        duration,
        ease: 'power3.out',
        overwrite: 'auto',
    });
    move(nodes.smileScale, {
        scaleX: 1,
        scaleY: 1,
        duration,
        ease: 'power3.out',
        svgOrigin: ZERO_ORIGIN,
        overwrite: 'auto',
    });
    move(nodes.body, {
        scale: 1,
        rotation: 0,
        x: 0,
        y: 0,
        duration,
        ease: 'power3.out',
        svgOrigin: ZERO_ORIGIN,
        overwrite: 'auto',
    });
}

export type { ShieldReaction };

interface MouthMorphState {
    curve: number;
    width: number;
}

interface ActiveReaction {
    artwork: HTMLDivElement;
    nodes: ShieldNodes;
    kind: ShieldReaction;
    timeline?: gsap.core.Timeline;
    mouth: SVGPathElement | null;
    mouthState: MouthMorphState;
    baseMood: ShieldMood;
    detachBreathe?: () => void;
}

function applyShieldExpression(active: ActiveReaction, level: number) {
    const { nodes, kind, timeline, mouth, mouthState, baseMood } = active;
    const basePose = baseMoodPose(baseMood);
    const targetPose = kind === 'mood' ? moodPoseForLevel(level) : basePose;
    const tilt = kind === 'comfort' ? -5 : targetPose.bodyTilt;
    const smile = kind === 'comfort' ? { scaleX: 0.76, scaleY: 0.8 } : { scaleX: 1, scaleY: 1 };

    const syncMouthPath = () => {
        if (mouth) {
            mouth.setAttribute('d', shieldMouthPath(mouthState.curve, mouthState.width));
        }
    };

    if (!timeline) {
        gsap.set(nodes.body, { rotation: tilt, svgOrigin: ZERO_ORIGIN });
        gsap.set(nodes.smileScale, { ...smile, svgOrigin: ZERO_ORIGIN });
        if (kind === 'mood') {
            mouthState.curve = targetPose.mouthCurve;
            mouthState.width = targetPose.mouthWidth;
            syncMouthPath();
        }
        return;
    }

    const duration = 0.36;
    const settleAt = duration + 0.8;
    timeline
        .to(nodes.smileScale, { ...smile, duration, svgOrigin: ZERO_ORIGIN }, 0)
        .to(
            nodes.body,
            { rotation: tilt, y: kind === 'mood' ? targetPose.bodyY : 0, duration, svgOrigin: ZERO_ORIGIN },
            0,
        );
    if (kind === 'mood') {
        timeline.to(
            mouthState,
            {
                curve: targetPose.mouthCurve,
                width: targetPose.mouthWidth,
                duration,
                onUpdate: syncMouthPath,
            },
            0,
        );
    }
    if (kind === 'mood' && level === 5) {
        timeline
            .to(nodes.body, { y: targetPose.bodyY - 22, duration: 0.22 }, duration)
            .to(nodes.body, { y: targetPose.bodyY, duration: 0.34, ease: 'back.out(1.4)' });
    }
    timeline
        .to(nodes.body, { rotation: 0, y: 0, duration }, settleAt)
        .to(nodes.smileScale, { scaleX: 1, scaleY: 1, duration }, settleAt);
    if (kind === 'mood') {
        timeline.to(
            mouthState,
            {
                curve: basePose.mouthCurve,
                width: basePose.mouthWidth,
                duration,
                onUpdate: syncMouthPath,
            },
            settleAt,
        );
    }
}

export function useShieldReaction(artworkRef: RefObject<HTMLDivElement | null>) {
    const activeRef = useRef<ActiveReaction | null>(null);

    const stop = useCallback(() => {
        const active = activeRef.current;
        if (!active) return;
        activeRef.current = null;
        const { artwork, nodes, mouth, mouthState, baseMood } = active;
        active.detachBreathe?.();
        active.timeline?.kill();
        killNodeTweens(nodes);
        gsap.killTweensOf(mouthState);
        resetShieldToNeutral(nodes, 0);
        if (mouth) {
            mouth.setAttribute('d', mouthPathForBaseMood(baseMood));
        }
        delete artwork.dataset.shieldReaction;
        delete artwork.dataset.shieldMoodLevel;
        nodes.reacting = false;
        nodes.idle?.resume();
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

    const play = useCallback((kind: ShieldReaction, opts?: { level?: number }) => {
        const artwork = artworkRef.current;
        const nodes = artwork && queryShieldNodes(artwork);
        if (!artwork || !nodes) return;
        const previous = activeRef.current;
        const retarget = kind === 'mood' && previous?.kind === 'mood' && previous.nodes === nodes;
        if (retarget) {
            previous.timeline?.kill();
            gsap.killTweensOf(previous.mouthState);
        } else {
            stop();
        }

        const motion = isMotionAllowed();
        if (!motion && kind === 'breathe') return;
        nodes.reacting = true;
        nodes.idle?.pause();
        killNodeTweens(nodes);
        if (!retarget) resetShieldToNeutral(nodes, 0);

        const baseMood = retarget ? previous.baseMood : readBaseMood(artwork);
        const initialPose = baseMoodPose(baseMood);
        const mouth = retarget
            ? previous.mouth
            : nodes.smileScale.querySelector<SVGPathElement>('[data-shield-mouth]');
        const mouthState = retarget
            ? previous.mouthState
            : { curve: initialPose.mouthCurve, width: initialPose.mouthWidth };

        if (kind === 'breathe') {
            artwork.dataset.shieldReaction = 'breathe';
            const detachBreathe = attachShieldBreatheObserver(artwork);
            activeRef.current = { artwork, nodes, kind, mouth, mouthState, baseMood, detachBreathe };
            return;
        }

        const timeline = motion ? gsap.timeline({ defaults: { ease: 'sine.inOut' }, onComplete: stop }) : undefined;
        activeRef.current = { artwork, nodes, kind, mouth, mouthState, baseMood, timeline };
        artwork.dataset.shieldReaction = kind;

        if (kind === 'comfort' || kind === 'mood') {
            const level = gsap.utils.clamp(1, 5, opts?.level ?? 3);
            if (kind === 'mood') {
                artwork.dataset.shieldMoodLevel = String(level);
            }
            applyShieldExpression(activeRef.current, level);
        } else if (!timeline) {
            stop();
        } else {
            appendBlink(timeline, nodes, 0, 0.77);
            timeline
                .to(nodes.body, { rotation: 3, y: 22, duration: 0.25, svgOrigin: ZERO_ORIGIN }, 0)
                .to(nodes.body, { rotation: 0, y: 0, duration: 0.26 }, '>')
                .to(nodes.body, { rotation: 2, y: 16, duration: 0.23 }, '>')
                .to(nodes.body, { rotation: 0, y: 0, duration: 0.32 }, '>');
        }
    }, [artworkRef, stop]);

    return { play, stop };
}

function applyDodgePose(timeline: gsap.core.Timeline, nodes: ShieldNodes, pose: DodgePose) {
    timeline
        .to(
            nodes.eyesClosed,
            {
                opacity: 0,
                scaleX: 0.94,
                scaleY: 0.5,
                duration: 0.08,
                ease: 'power2.in',
                svgOrigin: ZERO_ORIGIN,
            },
            0,
        )
        .to(
            nodes.eyesBlink,
            {
                scaleX: 1,
                scaleY: 1,
                opacity: 1,
                duration: 0.14,
                ease: 'power2.out',
                svgOrigin: ZERO_ORIGIN,
            },
            0,
        )
        .to(
            nodes.eyesMove,
            {
                x: pose.eyeX,
                y: pose.eyeY,
                duration: 0.2,
                ease: 'back.out(1.45)',
            },
            0,
        )
        .to(
            nodes.smileMove,
            {
                x: pose.eyeX * 0.26,
                y: pose.smileY,
                duration: 0.22,
                ease: 'power3.out',
            },
            0,
        )
        .to(
            nodes.smileScale,
            {
                scaleX: pose.smileScaleX,
                scaleY: pose.smileScaleY,
                duration: 0.22,
                ease: 'power3.out',
                svgOrigin: ZERO_ORIGIN,
            },
            0,
        )
        .to(
            nodes.body,
            {
                rotation: pose.tilt,
                x: pose.eyeX * 0.12,
                y: pose.liftY,
                duration: 0.24,
                ease: 'back.out(1.7)',
                svgOrigin: ZERO_ORIGIN,
            },
            0,
        );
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
    const hoverTimelineRef = useRef<gsap.core.Timeline | null>(null);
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
        hoverTimelineRef.current?.kill();
        hoverTimelineRef.current = null;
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

        const runHoverDodge = (nodes: ShieldNodes, awaySide: -1 | 1) => {
            const poses = awaySide < 0 ? LEFT_DODGE_POSES : RIGHT_DODGE_POSES;
            const pose = poses[dodgeCountRef.current % poses.length];
            dodgeCountRef.current += 1;
            hoverDirectionRef.current = awaySide;
            lastDodgeAtRef.current = performance.now();

            cancelHoverAnimation();
            killNodeTweens(nodes);

            const timeline = gsap.timeline({
                onComplete: () => {
                    hoverTimelineRef.current = null;
                },
            });
            applyDodgePose(timeline, nodes, pose);
            appendBlink(timeline, nodes, '+=0.12');
            hoverTimelineRef.current = timeline;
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
                if (!artwork) {
                    return;
                }
                const nodes = queryShieldNodes(artwork);
                if (!nodes || nodes.reacting) {
                    return;
                }
                hoverTimelineRef.current?.kill();
                hoverTimelineRef.current = null;
                resetShieldToNeutral(nodes, 0.34);
                const resumeTimeline = gsap.timeline({
                    delay: 0.24,
                    onComplete: () => {
                        hoverTimelineRef.current = null;
                        if (!hoverActiveRef.current && !optionsRef.current.isPasswordFocused) {
                            optionsRef.current.onResumeIdle();
                        }
                    },
                });
                appendBlink(resumeTimeline, nodes, 0);
                hoverTimelineRef.current = resumeTimeline;
            }, 220);
        };

        let cachedRect: { left: number; top: number; width: number; height: number } | null = null;
        let rectDirty = true;
        let cachedArtwork: HTMLElement | null = null;
        let cachedNodes: ShieldNodes | null = null;
        let pointerFrameId = 0;
        let queuedPointerX = 0;
        let queuedPointerY = 0;
        let hasQueuedPointer = false;

        const invalidateRect = () => {
            rectDirty = true;
        };

        const resolveNodes = (artwork: HTMLElement): ShieldNodes | null => {
            if (cachedArtwork === artwork && cachedNodes && cachedNodes.body.isConnected) {
                return cachedNodes;
            }
            cachedArtwork = artwork;
            cachedNodes = queryShieldNodes(artwork);
            return cachedNodes;
        };

        const readArtworkRect = (artwork: HTMLElement) => {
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
                const nodes = resolveNodes(artwork);
                if (!nodes || nodes.reacting) {
                    return;
                }
                const now = performance.now();
                if (!hoverActiveRef.current) {
                    hoverActiveRef.current = true;
                    optionsRef.current.onPauseIdle();
                    const awaySide: -1 | 1 = offsetX >= 0 ? -1 : 1;
                    runHoverDodge(nodes, awaySide);
                    return;
                }

                const chasingCurrentGaze = offsetX * hoverDirectionRef.current > 14;
                if (chasingCurrentGaze && now - lastDodgeAtRef.current >= HOVER_DODGE_COOLDOWN_MS) {
                    const flippedSide: -1 | 1 = hoverDirectionRef.current === 1 ? -1 : 1;
                    runHoverDodge(nodes, flippedSide);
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

        window.addEventListener('pointermove', handlePointerMove, { passive: true });
        window.addEventListener('resize', invalidateRect, { passive: true });
        window.addEventListener('scroll', invalidateRect, { passive: true, capture: true });
        document.addEventListener('mouseleave', releaseHover);
        window.addEventListener('blur', releaseHover);

        return () => {
            if (pointerFrameId !== 0) {
                window.cancelAnimationFrame(pointerFrameId);
                pointerFrameId = 0;
            }
            hasQueuedPointer = false;
            window.removeEventListener('pointermove', handlePointerMove);
            window.removeEventListener('resize', invalidateRect);
            window.removeEventListener('scroll', invalidateRect, { capture: true });
            document.removeEventListener('mouseleave', releaseHover);
            window.removeEventListener('blur', releaseHover);
            cancelHoverAnimation();
            const artwork = artworkRef.current ?? cachedArtwork;
            const nodes = cachedNodes ?? (artwork ? queryShieldNodes(artwork) : null);
            if (nodes) {
                killNodeTweens(nodes);
            }
        };
    }, [artworkRef, cancelHoverAnimation, clearSettleTimer]);

    return {
        isHoverActive: () => hoverActiveRef.current,
        cancelHoverAnimation,
    };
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
    const introRef = useRef<gsap.core.Timeline | null>(null);
    const idleRef = useRef<IdleLoopHandle | null>(null);
    const glanceTimelineRef = useRef<gsap.core.Timeline | null>(null);
    const skipOnMountRef = useRef(Boolean(options?.skipIntro));
    const watchPaused = Boolean(options?.watchPaused);
    const watchPausedRef = useRef(watchPaused);
    watchPausedRef.current = watchPaused;

    const killGlance = useCallback(() => {
        glanceTimelineRef.current?.kill();
        glanceTimelineRef.current = null;
    }, []);

    const pauseIdle = useCallback(() => {
        idleRef.current?.kill();
        idleRef.current = null;
    }, []);

    const resumeIdle = useCallback(() => {
        if (watchPausedRef.current || introRef.current || idleRef.current || !isMotionAllowed()) {
            return;
        }
        const artwork = artworkRef.current;
        if (!artwork) {
            return;
        }
        const nodes = queryShieldNodes(artwork);
        if (nodes) {
            idleRef.current = startIdleLoop(nodes);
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

        const media = gsap.matchMedia();
        media.add(MOTION_ALLOWED, () => {
            const nodes = queryShieldNodes(artwork);
            const revealItems = Array.from(container.querySelectorAll('[data-login-reveal]'));

            if (!nodes) {
                return undefined;
            }

            if (skipOnMountRef.current) {
                gsap.set(artwork, { scale: 1, y: 0, opacity: 1 });
                if (revealItems.length > 0) {
                    gsap.set(revealItems, { opacity: 1, y: 0 });
                }
                if (!watchPausedRef.current) {
                    idleRef.current = startIdleLoop(nodes);
                }
                return () => {
                    killGlance();
                    idleRef.current?.kill();
                    idleRef.current = null;
                };
            }

            const rect = artwork.getBoundingClientRect();
            const viewportHeight = window.innerHeight || 800;
            const rawCenterDelta = viewportHeight * 0.45 - (rect.top + rect.height / 2);
            const centerDeltaY = Math.max(44, Math.min(240, Math.round(rawCenterDelta)));
            const heroScale = window.innerWidth < 520 ? 1.8 : 2.1;

            gsap.set(artwork, {
                y: centerDeltaY,
                scale: heroScale * 0.88,
                opacity: 0,
                transformOrigin: '50% 50%',
            });
            if (revealItems.length > 0) {
                gsap.set(revealItems, { opacity: 0, y: 18 });
            }

            const intro = gsap.timeline({
                onComplete: () => {
                    introRef.current = null;
                    if (!watchPausedRef.current) {
                        idleRef.current = startIdleLoop(nodes);
                    }
                },
            });

            intro
                .to(artwork, { scale: heroScale, opacity: 1, duration: 0.34, ease: 'power3.out' }, 0)
                .add(buildGlanceAndBlink(nodes, 'left-first'), 0.32)
                .to(
                    artwork,
                    { scale: 1, y: 0, duration: 0.56, ease: 'expo.inOut', clearProps: 'transform' },
                    '+=0.04',
                )
                .to(
                    revealItems,
                    {
                        opacity: 1,
                        y: 0,
                        duration: 0.4,
                        stagger: 0.045,
                        ease: 'power3.out',
                        clearProps: 'opacity,transform',
                    },
                    '-=0.34',
                );

            introRef.current = intro;

            return () => {
                killGlance();
                intro.kill();
                introRef.current = null;
                idleRef.current?.kill();
                idleRef.current = null;
            };
        });

        return () => {
            killGlance();
            media.revert();
        };
    }, [containerRef, artworkRef, killGlance]);

    useEffect(() => {
        if (!isMotionAllowed()) {
            return;
        }
        if (watchPaused) {
            if (introRef.current && introRef.current.isActive()) {
                introRef.current.progress(1);
            }
            killGlance();
            pauseIdle();
            return;
        }
        resumeIdle();
    }, [killGlance, pauseIdle, resumeIdle, watchPaused]);

    const { isHoverActive, cancelHoverAnimation } = useShieldHoverAvoidance(artworkRef, {
        isPasswordFocused: watchPaused,
        isIntroRunning: () => Boolean(introRef.current && introRef.current.isActive()),
        isPeeking: options?.isPeeking,
        onPauseIdle: pauseIdle,
        onResumeIdle: resumeIdle,
        onCaughtPeeking: options?.onCaughtPeeking,
    });

    const skipIntro = useCallback(() => {
        if (introRef.current && introRef.current.isActive()) {
            introRef.current.progress(1);
        }
    }, []);

    const playGlance = useCallback(() => {
        if (introRef.current && introRef.current.isActive()) {
            introRef.current.progress(1);
            return;
        }
        if (watchPausedRef.current || !isMotionAllowed()) {
            return;
        }
        const artwork = artworkRef.current;
        if (!artwork) {
            return;
        }
        const nodes = queryShieldNodes(artwork);
        if (!nodes) {
            return;
        }
        pauseIdle();
        killGlance();
        cancelHoverAnimation();
        killNodeTweens(nodes);
        const glance = buildGlanceAndBlink(nodes, 'left-first');
        glanceTimelineRef.current = glance;
        glance.eventCallback('onComplete', () => {
            if (glanceTimelineRef.current === glance) {
                glanceTimelineRef.current = null;
            }
            if (!isHoverActive()) {
                resumeIdle();
            }
        });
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
        if (!artwork) {
            return;
        }
        const nodes = queryShieldNodes(artwork);
        if (nodes) {
            idleRef.current = startIdleLoop(nodes);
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

        const media = gsap.matchMedia();
        media.add(MOTION_ALLOWED, () => {
            const nodes = queryShieldNodes(artwork);
            if (!nodes) {
                return undefined;
            }
            idleRef.current = startIdleLoop(nodes);
            return () => {
                idleRef.current?.kill();
                idleRef.current = null;
            };
        });

        return () => media.revert();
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
    const dodgeTimelineRef = useRef<gsap.core.Timeline | null>(null);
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
        dodgeTimelineRef.current?.kill();
        dodgeTimelineRef.current = null;
        lookingAwayRef.current = false;
    }, [clearTimers]);

    const animateToPeek = useCallback(
        (nodes: ShieldNodes, caretIndex: number, options?: { bob?: boolean }) => {
            const { eyeX, eyeY, tilt, smileX } = computePeekPose(caretIndex);
            const duration = 0.2;
            const ease = 'power3.out';

            gsap.to(nodes.eyesClosed, {
                opacity: 0,
                scaleX: 0.94,
                scaleY: 0.5,
                duration: 0.09,
                ease: 'power2.in',
                svgOrigin: ZERO_ORIGIN,
                overwrite: 'auto',
            });
            gsap.to(nodes.eyesBlink, {
                scaleX: 1,
                scaleY: 1,
                opacity: 1,
                duration: 0.18,
                delay: 0.03,
                ease: 'power2.out',
                svgOrigin: ZERO_ORIGIN,
                overwrite: 'auto',
            });
            gsap.to(nodes.eyesMove, {
                x: eyeX,
                y: eyeY,
                duration,
                ease,
                overwrite: 'auto',
            });
            gsap.to(nodes.smileMove, {
                x: smileX,
                y: 14,
                duration,
                ease,
                overwrite: 'auto',
            });
            gsap.to(nodes.smileScale, {
                scaleX: 1,
                scaleY: 1,
                duration,
                ease,
                svgOrigin: ZERO_ORIGIN,
                overwrite: 'auto',
            });
            gsap.to(nodes.body, {
                rotation: tilt,
                x: eyeX * 0.1,
                y: options?.bob ? 8 : 0,
                duration: options?.bob ? 0.1 : duration,
                ease,
                svgOrigin: ZERO_ORIGIN,
                overwrite: 'auto',
            });
            if (options?.bob) {
                gsap.to(nodes.body, {
                    y: 0,
                    duration: 0.22,
                    delay: 0.09,
                    ease: 'back.out(2)',
                    svgOrigin: ZERO_ORIGIN,
                    overwrite: false,
                });
            }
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
            const nodes = queryShieldNodes(artwork);
            if (!nodes) {
                return;
            }

            clearTimers();
            dodgeTimelineRef.current?.kill();
            dodgeTimelineRef.current = null;
            killNodeTweens(nodes);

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

            const timeline = gsap.timeline({
                onComplete: () => {
                    dodgeTimelineRef.current = null;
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
                },
            });

            applyDodgePose(timeline, nodes, pose);
            appendBlink(timeline, nodes, '+=0.14');
            if (!wasAlreadyAway) {
                appendBlink(timeline, nodes, '+=0.085');
            }

            dodgeTimelineRef.current = timeline;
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
        document.addEventListener('visibilitychange', handleBackground);
        window.addEventListener('blur', clearTimers);
        return () => {
            document.removeEventListener('visibilitychange', handleBackground);
            window.removeEventListener('blur', clearTimers);
            clearAll();
            const artwork = artworkRef.current ?? mountedArtwork;
            if (artwork) {
                const nodes = queryShieldNodes(artwork);
                if (nodes) {
                    killNodeTweens(nodes);
                }
            }
        };
    }, [artworkRef, clearAll, clearTimers]);

    useEffect(() => {
        if (!isMotionAllowed()) {
            return;
        }
        const artwork = artworkRef.current;
        if (!artwork) {
            return;
        }
        const nodes = queryShieldNodes(artwork);
        if (!nodes) {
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
            killNodeTweens(nodes);
            const shySide: -1 | 1 = computePeekPose(currentCaret).eyeX >= 0 ? -1 : 1;
            gsap.to(nodes.eyesMove, {
                x: shySide * 50,
                y: -24,
                duration: 0.22,
                ease: 'power3.out',
            });
            gsap.to(nodes.eyesBlink, {
                scaleX: 1.04,
                scaleY: 0.12,
                opacity: 0,
                duration: 0.11,
                ease: 'power2.in',
                svgOrigin: ZERO_ORIGIN,
            });
            gsap.to(nodes.eyesClosed, {
                opacity: 1,
                scaleX: 1,
                scaleY: 1,
                duration: 0.16,
                delay: 0.04,
                ease: 'power2.out',
                svgOrigin: ZERO_ORIGIN,
            });
            gsap.to(nodes.smileMove, {
                x: shySide * 16,
                y: -8,
                duration: 0.22,
                ease: 'power3.out',
            });
            gsap.to(nodes.smileScale, {
                scaleX: 0.66,
                scaleY: 0.86,
                duration: 0.22,
                ease: 'power3.out',
                svgOrigin: ZERO_ORIGIN,
            });
            gsap.to(nodes.body, {
                rotation: shySide * 6,
                x: shySide * 8,
                y: -6,
                duration: 0.26,
                ease: 'back.out(1.6)',
                svgOrigin: ZERO_ORIGIN,
            });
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
                killNodeTweens(nodes);
                if (wasFocused && !wasLookingAway && hadTyped && !wasRevealed) {
                    dodgeCountRef.current += 1;
                    const awaySide: -1 | 1 = computePeekPose(lastCaret).eyeX >= 0 ? -1 : 1;
                    const poses = awaySide < 0 ? LEFT_DODGE_POSES : RIGHT_DODGE_POSES;
                    const pose = poses[dodgeCountRef.current % poses.length];
                    const blurTimeline = gsap.timeline({
                        onComplete: () => {
                            dodgeTimelineRef.current = null;
                        },
                    });
                    applyDodgePose(blurTimeline, nodes, pose);
                    appendBlink(blurTimeline, nodes, '+=0.1');
                    blurTimeline
                        .to(nodes.eyesMove, { x: 0, y: 0, duration: 0.3, ease: 'power3.out' }, '+=0.14')
                        .to(nodes.eyesClosed, { opacity: 0, scaleX: 0.94, scaleY: 0.5, duration: 0.1, ease: 'power2.in', svgOrigin: ZERO_ORIGIN }, '<')
                        .to(nodes.eyesBlink, { scaleX: 1, scaleY: 1, opacity: 1, duration: 0.24, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, '<')
                        .to(nodes.smileMove, { x: 0, y: 0, duration: 0.3, ease: 'power3.out' }, '<')
                        .to(nodes.smileScale, { scaleX: 1, scaleY: 1, duration: 0.3, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, '<')
                        .to(nodes.body, { rotation: 0, x: 0, y: 0, duration: 0.32, ease: 'power3.out', svgOrigin: ZERO_ORIGIN }, '<');
                    dodgeTimelineRef.current = blurTimeline;
                } else {
                    resetShieldToNeutral(nodes, 0.34);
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
        killNodeTweens(nodes);
        animateToPeek(nodes, currentCaret, { bob: lengthChanged && !justHidden });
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
            if (!artwork) {
                return;
            }
            const nodes = queryShieldNodes(artwork);
            if (!nodes) {
                return;
            }
            prevCaretRef.current = nextCaretIndex;
            clearAll();
            killNodeTweens(nodes);
            animateToPeek(nodes, nextCaretIndex, { bob: false });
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
