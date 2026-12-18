import { memo, useCallback, useEffect, useLayoutEffect, useRef } from 'react';
import { ArrowDownIcon } from './Icons';
import { GradientASCII } from './GradientASCII';
import { KeBenShieldStatic } from './KeBenShieldStatic';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import type { LandingMessages } from '../i18n/messages';
import './BinaryHeroScene.css';

const LIGHT_HERO_COLORS = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'] as const;
const DARK_HERO_COLORS = ['#0b1b54', '#163aa8', '#1d5cd6', '#38bdf8'] as const;
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';

const INTRO_POP_DURATION_MS = 340;
const INTRO_GLANCE_DELAY_MS = 320;
const INTRO_GLANCE_DURATION_MS = 1860;
const INTRO_GLIDE_DELAY_MS = 2220;
const INTRO_GLIDE_DURATION_MS = 560;
const INTRO_REVEAL_AT_MS = 2460;

interface BinaryHeroSceneProps {
    messages: LandingMessages['hero'];
    isDark: boolean;
    scrolled: boolean;
    introPlaying: boolean;
    onIntroReveal: (immediate?: boolean) => void;
    onExplore: () => void;
}

interface ShieldParts {
    body: SVGGElement;
    eyesMove: SVGGElement;
    eyesBlink: SVGGElement;
    eyesClosed: SVGGElement;
    smileMove: SVGGElement;
    smileScale: SVGGElement;
}

function easeOutCubic(t: number): number {
    const inv = 1 - t;
    return 1 - inv * inv * inv;
}

function queryShieldParts(artwork: HTMLDivElement | null): ShieldParts | null {
    if (!artwork) {
        return null;
    }
    const body = artwork.querySelector<SVGGElement>('[data-shield-body]');
    const eyesMove = artwork.querySelector<SVGGElement>('[data-shield-eyes-move]');
    const eyesBlink = artwork.querySelector<SVGGElement>('[data-shield-eyes-blink]');
    const eyesClosed = artwork.querySelector<SVGGElement>('[data-shield-eyes-closed]');
    const smileMove = artwork.querySelector<SVGGElement>('[data-shield-smile-move]');
    const smileScale = artwork.querySelector<SVGGElement>('[data-shield-smile-scale]');
    if (!body || !eyesMove || !eyesBlink || !eyesClosed || !smileMove || !smileScale) {
        return null;
    }
    return { body, eyesMove, eyesBlink, eyesClosed, smileMove, smileScale };
}

function cancelAnimations(elements: Element[]) {
    for (const element of elements) {
        if (typeof element.getAnimations === 'function') {
            for (const animation of element.getAnimations()) {
                animation.cancel();
            }
        }
    }
}

function playShieldLookAndSmile(artwork: HTMLDivElement | null, delayMs = 0): Animation[] {
    if (!artwork) {
        return [];
    }
    if (typeof window.matchMedia === 'function' && window.matchMedia(REDUCED_MOTION_QUERY).matches) {
        return [];
    }
    const parts = queryShieldParts(artwork);
    if (!parts) {
        return [];
    }
    cancelAnimations([
        parts.body,
        parts.eyesMove,
        parts.eyesBlink,
        parts.eyesClosed,
        parts.smileMove,
        parts.smileScale,
    ]);

    const options: KeyframeAnimationOptions = {
        duration: INTRO_GLANCE_DURATION_MS,
        delay: delayMs,
        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
    };

    const animations: Animation[] = [];
    const push = (animation: Animation | undefined) => {
        if (animation) {
            animations.push(animation);
        }
    };

    push(
        parts.body.animate?.(
            [
                { transform: 'rotate(0deg) translateY(0px) scale(1)', offset: 0 },
                { transform: 'rotate(-2.2deg) translateY(0px) scale(1)', offset: 0.17 },
                { transform: 'rotate(-2.2deg) translateY(0px) scale(1)', offset: 0.34 },
                { transform: 'rotate(2.4deg) translateY(0px) scale(1)', offset: 0.52 },
                { transform: 'rotate(2.4deg) translateY(0px) scale(1)', offset: 0.7 },
                { transform: 'rotate(0deg) translateY(0px) scale(1)', offset: 0.83 },
                { transform: 'rotate(0deg) translateY(-14px) scale(1.03)', offset: 0.91 },
                { transform: 'rotate(0deg) translateY(0px) scale(1)', offset: 1 },
            ],
            options,
        ),
    );

    push(
        parts.eyesMove.animate?.(
            [
                { transform: 'translate(0px, 0px)', offset: 0 },
                { transform: 'translate(-52px, -10px)', offset: 0.16 },
                { transform: 'translate(-52px, -10px)', offset: 0.34 },
                { transform: 'translate(54px, -10px)', offset: 0.52 },
                { transform: 'translate(54px, -10px)', offset: 0.7 },
                { transform: 'translate(0px, 0px)', offset: 0.83 },
                { transform: 'translate(0px, -4px)', offset: 0.91 },
                { transform: 'translate(0px, 0px)', offset: 1 },
            ],
            options,
        ),
    );

    push(
        parts.smileMove.animate?.(
            [
                { transform: 'translate(0px, 0px)', offset: 0 },
                { transform: 'translate(-18px, -3px)', offset: 0.16 },
                { transform: 'translate(-18px, -3px)', offset: 0.34 },
                { transform: 'translate(18px, -3px)', offset: 0.52 },
                { transform: 'translate(18px, -3px)', offset: 0.7 },
                { transform: 'translate(0px, 0px)', offset: 0.83 },
                { transform: 'translate(0px, -6px)', offset: 0.91 },
                { transform: 'translate(0px, 0px)', offset: 1 },
            ],
            options,
        ),
    );

    push(
        parts.smileScale.animate?.(
            [
                { transform: 'scale(0.72, 0.52)', offset: 0 },
                { transform: 'scale(0.72, 0.52)', offset: 0.78 },
                { transform: 'scale(1.14, 1.2)', offset: 0.9 },
                { transform: 'scale(1, 1)', offset: 1 },
            ],
            { ...options, fill: delayMs > 0 ? 'backwards' : 'none' },
        ),
    );

    push(
        parts.eyesBlink.animate?.(
            [
                { transform: 'scaleY(1)', opacity: 1, offset: 0 },
                { transform: 'scaleY(1)', opacity: 1, offset: 0.85 },
                { transform: 'scaleY(0.12)', opacity: 0, offset: 0.885 },
                { transform: 'scaleY(0.12)', opacity: 0, offset: 0.935 },
                { transform: 'scaleY(1)', opacity: 1, offset: 0.99 },
                { transform: 'scaleY(1)', opacity: 1, offset: 1 },
            ],
            {
                duration: INTRO_GLANCE_DURATION_MS,
                delay: delayMs,
                easing: 'ease-in-out',
            },
        ),
    );

    push(
        parts.eyesClosed.animate?.(
            [
                { opacity: 0, offset: 0 },
                { opacity: 0, offset: 0.86 },
                { opacity: 1, offset: 0.885 },
                { opacity: 1, offset: 0.935 },
                { opacity: 0, offset: 0.975 },
                { opacity: 0, offset: 1 },
            ],
            {
                duration: INTRO_GLANCE_DURATION_MS,
                delay: delayMs,
                easing: 'ease-in-out',
            },
        ),
    );

    return animations;
}

export const BinaryHeroScene = memo(function BinaryHeroScene({
    messages,
    isDark,
    scrolled,
    introPlaying,
    onIntroReveal,
    onExplore,
}: BinaryHeroSceneProps) {
    const trackRef = useRef<HTMLElement | null>(null);
    const backdropRef = useRef<HTMLDivElement | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);
    const cueRef = useRef<HTMLButtonElement | null>(null);
    const shieldRef = useRef<HTMLDivElement | null>(null);
    const skipIntroRef = useRef<((immediate?: boolean) => void) | null>(null);
    const shouldRunIntroRef = useRef<boolean>(introPlaying);

    useLayoutEffect(() => {
        if (!shouldRunIntroRef.current) {
            return;
        }
        const artwork = shieldRef.current;
        if (
            !artwork ||
            typeof window === 'undefined' ||
            typeof artwork.animate !== 'function' ||
            window.scrollY > 12
        ) {
            shouldRunIntroRef.current = false;
            onIntroReveal(true);
            return;
        }
        if (typeof window.matchMedia === 'function' && window.matchMedia(REDUCED_MOTION_QUERY).matches) {
            shouldRunIntroRef.current = false;
            onIntroReveal(true);
            return;
        }

        const rect = artwork.getBoundingClientRect();
        const viewportHeight = window.innerHeight || 800;
        const rawCenterDelta = viewportHeight * 0.46 - (rect.top + rect.height * 0.5);
        const centerDeltaY = Math.max(24, Math.min(220, Math.round(rawCenterDelta)));
        const heroScale = window.innerWidth < 520 ? 1.75 : 2.05;

        artwork.style.transformOrigin = '50% 50%';
        artwork.style.transform = `translateY(${centerDeltaY}px) scale(${(heroScale * 0.88).toFixed(3)})`;
        artwork.style.opacity = '0';

        const activeAnimations: Animation[] = [];
        let finished = false;
        let revealTimerId: number | null = null;
        let settleTimerId: number | null = null;

        const clearTimers = () => {
            if (revealTimerId !== null) {
                window.clearTimeout(revealTimerId);
                revealTimerId = null;
            }
            if (settleTimerId !== null) {
                window.clearTimeout(settleTimerId);
                settleTimerId = null;
            }
        };

        const clearArtworkInline = () => {
            artwork.style.transform = '';
            artwork.style.opacity = '';
            artwork.style.transformOrigin = '';
        };

        const settleArtwork = () => {
            if (finished) {
                return;
            }
            finished = true;
            shouldRunIntroRef.current = false;
            clearTimers();
            detachSkipListeners();
            skipIntroRef.current = null;
            popAnim.cancel();
            glideAnim.cancel();
            clearArtworkInline();
        };

        const finishIntro = (immediate = false) => {
            if (finished) {
                return;
            }
            finished = true;
            shouldRunIntroRef.current = false;
            clearTimers();
            detachSkipListeners();
            skipIntroRef.current = null;
            for (const animation of activeAnimations) {
                animation.cancel();
            }
            activeAnimations.length = 0;
            clearArtworkInline();
            onIntroReveal(immediate);
        };

        const handleEarlyScroll = () => finishIntro(true);
        const handleEarlyKey = (event: KeyboardEvent) => {
            if (event.key === 'Escape' || event.key === ' ' || event.key === 'ArrowDown' || event.key === 'PageDown') {
                finishIntro(false);
            }
        };

        const detachSkipListeners = () => {
            window.removeEventListener('wheel', handleEarlyScroll);
            window.removeEventListener('touchstart', handleEarlyScroll);
            window.removeEventListener('keydown', handleEarlyKey);
        };

        window.addEventListener('wheel', handleEarlyScroll, { passive: true });
        window.addEventListener('touchstart', handleEarlyScroll, { passive: true });
        window.addEventListener('keydown', handleEarlyKey, { passive: true });
        skipIntroRef.current = finishIntro;

        const popAnim = artwork.animate(
            [
                {
                    transform: `translateY(${centerDeltaY}px) scale(${(heroScale * 0.88).toFixed(3)})`,
                    opacity: 0,
                },
                {
                    transform: `translateY(${centerDeltaY}px) scale(${heroScale})`,
                    opacity: 1,
                },
            ],
            {
                duration: INTRO_POP_DURATION_MS,
                easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                fill: 'forwards',
            },
        );
        activeAnimations.push(popAnim);

        const glanceAnims = playShieldLookAndSmile(artwork, INTRO_GLANCE_DELAY_MS);
        activeAnimations.push(...glanceAnims);

        const glideAnim = artwork.animate(
            [
                {
                    transform: `translateY(${centerDeltaY}px) scale(${heroScale})`,
                    opacity: 1,
                },
                {
                    transform: 'translateY(0px) scale(1)',
                    opacity: 1,
                },
            ],
            {
                duration: INTRO_GLIDE_DURATION_MS,
                delay: INTRO_GLIDE_DELAY_MS,
                easing: 'cubic-bezier(0.87, 0, 0.13, 1)',
                fill: 'forwards',
            },
        );
        activeAnimations.push(glideAnim);
        glideAnim.onfinish = settleArtwork;

        revealTimerId = window.setTimeout(() => {
            revealTimerId = null;
            if (!finished) {
                onIntroReveal(false);
            }
        }, INTRO_REVEAL_AT_MS);

        settleTimerId = window.setTimeout(settleArtwork, INTRO_GLIDE_DELAY_MS + INTRO_GLIDE_DURATION_MS + 120);

        return () => {
            clearTimers();
            detachSkipListeners();
            skipIntroRef.current = null;
            glideAnim.onfinish = null;
            for (const animation of activeAnimations) {
                animation.cancel();
            }
            clearArtworkInline();
        };
    }, [onIntroReveal]);

    const handleShieldClick = useCallback(() => {
        if (skipIntroRef.current) {
            skipIntroRef.current(false);
            return;
        }
        playShieldLookAndSmile(shieldRef.current);
    }, []);

    useEffect(() => {
        const track = trackRef.current;
        if (!track || typeof window === 'undefined') {
            return;
        }
        const mediaQuery =
            typeof window.matchMedia === 'function' ? window.matchMedia(REDUCED_MOTION_QUERY) : null;

        let activeScrub = false;
        let cachedTrackHeight = track.offsetHeight;
        let lastCueOpacity = '';
        let lastCueTransform = '';
        let lastContentOpacity = '';
        let lastContentTransform = '';
        let lastBackdropOpacity = '';
        let lastBackdropTransform = '';

        const syncTrackHeight = () => {
            cachedTrackHeight = track.offsetHeight;
        };

        const clearStyles = () => {
            if (cueRef.current) {
                if (lastCueOpacity !== '') {
                    cueRef.current.style.opacity = '';
                    lastCueOpacity = '';
                }
                if (lastCueTransform !== '') {
                    cueRef.current.style.transform = '';
                    lastCueTransform = '';
                }
            }
            if (contentRef.current) {
                if (lastContentOpacity !== '') {
                    contentRef.current.style.opacity = '';
                    lastContentOpacity = '';
                }
                if (lastContentTransform !== '') {
                    contentRef.current.style.transform = '';
                    lastContentTransform = '';
                }
            }
            if (backdropRef.current) {
                if (lastBackdropOpacity !== '') {
                    backdropRef.current.style.opacity = '';
                    lastBackdropOpacity = '';
                }
                if (lastBackdropTransform !== '') {
                    backdropRef.current.style.transform = '';
                    lastBackdropTransform = '';
                }
            }
            activeScrub = false;
        };

        const applyScroll = (scrollY: number) => {
            if (mediaQuery?.matches) {
                if (activeScrub) {
                    clearStyles();
                }
                return;
            }
            const trackHeight = cachedTrackHeight > 0 ? cachedTrackHeight : (cachedTrackHeight = track.offsetHeight);
            if (trackHeight <= 0) {
                return;
            }
            if (scrollY <= 1) {
                if (activeScrub) {
                    clearStyles();
                }
                return;
            }
            if (scrollY > trackHeight + 60 && !activeScrub) {
                return;
            }
            const progress = Math.min(1, Math.max(0, scrollY / trackHeight));
            activeScrub = progress < 1;

            if (cueRef.current) {
                const cueT = easeOutCubic(Math.min(1, progress / 0.16));
                const nextCueOpacity = String(+(1 - cueT).toFixed(3));
                const nextCueTransform = `translateX(-50%) translateY(${(-14 * cueT).toFixed(1)}px)`;
                if (nextCueOpacity !== lastCueOpacity) {
                    cueRef.current.style.opacity = nextCueOpacity;
                    lastCueOpacity = nextCueOpacity;
                }
                if (nextCueTransform !== lastCueTransform) {
                    cueRef.current.style.transform = nextCueTransform;
                    lastCueTransform = nextCueTransform;
                }
            }
            if (contentRef.current) {
                const rawContentT = Math.min(1, Math.max(0, (progress - 0.04) / 0.54));
                const contentT = easeOutCubic(rawContentT);
                const scale = 1 - 0.038 * contentT;
                const nextContentOpacity = String(+(1 - contentT).toFixed(3));
                const nextContentTransform = `translateY(${(-68 * contentT).toFixed(1)}px) scale(${scale.toFixed(4)})`;
                if (nextContentOpacity !== lastContentOpacity) {
                    contentRef.current.style.opacity = nextContentOpacity;
                    lastContentOpacity = nextContentOpacity;
                }
                if (nextContentTransform !== lastContentTransform) {
                    contentRef.current.style.transform = nextContentTransform;
                    lastContentTransform = nextContentTransform;
                }
            }
            if (backdropRef.current) {
                const bgT = Math.min(1, Math.max(0, (progress - 0.1) / 0.88));
                const bgScale = 1 + 0.035 * bgT;
                const nextBackdropOpacity = String(+(1 - bgT * 0.94).toFixed(3));
                const nextBackdropTransform = `scale(${bgScale.toFixed(4)})`;
                if (nextBackdropOpacity !== lastBackdropOpacity) {
                    backdropRef.current.style.opacity = nextBackdropOpacity;
                    lastBackdropOpacity = nextBackdropOpacity;
                }
                if (nextBackdropTransform !== lastBackdropTransform) {
                    backdropRef.current.style.transform = nextBackdropTransform;
                    lastBackdropTransform = nextBackdropTransform;
                }
            }
        };

        const resizeObserver =
            typeof ResizeObserver !== 'undefined'
                ? new ResizeObserver(() => {
                    syncTrackHeight();
                    applyScroll(window.scrollY);
                })
                : null;
        resizeObserver?.observe(track);

        const unsubscribe = subscribeScroll(applyScroll);
        applyScroll(window.scrollY);

        const handleMotionChange = () => {
            syncTrackHeight();
            applyScroll(window.scrollY);
        };

        mediaQuery?.addEventListener?.('change', handleMotionChange);

        return () => {
            resizeObserver?.disconnect();
            unsubscribe();
            mediaQuery?.removeEventListener?.('change', handleMotionChange);
            clearStyles();
        };
    }, []);

    return (
        <section id="top" ref={trackRef} className="hero-scene-track" aria-labelledby="hero-title">
            <div className="hero-scene-stage">
                <div ref={backdropRef} className="hero-binary-backdrop" aria-hidden="true">
                    <GradientASCII
                        colors={isDark ? DARK_HERO_COLORS : LIGHT_HERO_COLORS}
                        shape="horizon"
                        characters="01"
                        cellSize={19}
                        density={0.72}
                        gradientOpacity={isDark ? 0.82 : 0.4}
                        glyphOpacity={isDark ? 0.6 : 0.52}
                        depthOfField={0.5}
                        glow={0.38}
                        flicker={0}
                        speed={0.5}
                        grain={0}
                        intro={false}
                        mouseInteraction
                        scrambleRadius={0.14}
                        clickEffect="wave"
                        idleTimeoutMs={2600}
                        dpr={1}
                        maxFps={30}
                        lightMode={!isDark}
                    />
                    <div className="hero-backdrop-vignette" />
                </div>

                <div ref={contentRef} className="hero-content">
                    <button
                        type="button"
                        className="hero-shield-trigger"
                        aria-label={messages.shieldButtonAria}
                        title={messages.shieldHint}
                        onClick={handleShieldClick}
                    >
                        <KeBenShieldStatic ref={shieldRef} size={108} mood="happy" className="hero-shield-art" />
                    </button>

                    <h1 id="hero-title" className="hero-title" data-hero-reveal>
                        {messages.title}
                    </h1>

                    <p className="hero-subtitle" data-hero-reveal>
                        {messages.subtitle}
                    </p>
                </div>

                <button
                    ref={cueRef}
                    type="button"
                    className="hero-scroll-cue"
                    onClick={onExplore}
                >
                    <span>{messages.scrollPrompt}</span>
                    <span
                        className={scrolled ? 'hero-scroll-icon hero-scroll-icon--paused' : 'hero-scroll-icon'}
                        aria-hidden="true"
                    >
                        <ArrowDownIcon size={14} />
                    </span>
                </button>
            </div>
        </section>
    );
});
