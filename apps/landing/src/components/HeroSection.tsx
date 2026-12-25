import { lazy, memo, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { IntroPhase } from '../App';
import { ChunkErrorBoundary } from './ChunkErrorBoundary';
import { ArrowDownIcon } from './Icons';
import { ShieldMascot } from './ShieldMascot';
import {
    readPrefersReducedMotion,
    subscribeReducedMotion,
    usePrefersReducedMotion,
} from '../hooks/usePrefersReducedMotion';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import type { HeroMessages } from '../i18n/types';
import './HeroSection.css';

const loadAsciiBackdrop = () =>
    import('./AsciiBackdrop').then((module) => ({ default: module.AsciiBackdrop }));

const LIGHT_HERO_COLORS = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'] as const;
const DARK_HERO_COLORS = ['#0b1b54', '#163aa8', '#1d5cd6', '#38bdf8'] as const;

const INTRO_POP_DURATION_MS = 340;
const INTRO_GLANCE_DELAY_MS = 320;
const INTRO_GLANCE_DURATION_MS = 2120;
const INTRO_CLICK_GLANCE_DURATION_MS = 1480;
const INTRO_SETTLE_AT_MS = 2460;
const INTRO_GLIDE_DURATION_MS = 560;
const INTRO_REVEAL_AT_MS = INTRO_SETTLE_AT_MS + 220;
const SKIP_INTRO_KEYS = new Set(['Escape', ' ', 'Enter', 'Tab', 'ArrowDown', 'PageDown']);

interface HeroSectionProps {
    messages: HeroMessages['hero'];
    isDark: boolean;
    introPhase: IntroPhase;
    onIntroReveal: (immediate?: boolean) => void;
    onExplore: () => void;
}

interface ShieldAnimationNodes {
    body: SVGGElement;
    eyesMove: SVGGElement;
    eyesBlink: SVGGElement;
    eyesClosed: SVGGElement;
    smileMove: SVGGElement;
    smileScale: SVGGElement;
}

function easeOutCubic(progress: number): number {
    const remaining = 1 - progress;
    return 1 - remaining * remaining * remaining;
}

function getShieldAnimationNodes(shieldElement: HTMLDivElement | null): ShieldAnimationNodes | null {
    if (!shieldElement) {
        return null;
    }
    const body = shieldElement.querySelector<SVGGElement>('[data-shield-body]');
    const eyesMove = shieldElement.querySelector<SVGGElement>('[data-shield-eyes-move]');
    const eyesBlink = shieldElement.querySelector<SVGGElement>('[data-shield-eyes-blink]');
    const eyesClosed = shieldElement.querySelector<SVGGElement>('[data-shield-eyes-closed]');
    const smileMove = shieldElement.querySelector<SVGGElement>('[data-shield-smile-move]');
    const smileScale = shieldElement.querySelector<SVGGElement>('[data-shield-smile-scale]');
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

function animateShieldGreeting(
    shieldElement: HTMLDivElement | null,
    delayMs = 0,
    durationMs = INTRO_CLICK_GLANCE_DURATION_MS,
): Animation[] {
    if (!shieldElement || readPrefersReducedMotion()) {
        return [];
    }
    const nodes = getShieldAnimationNodes(shieldElement);
    if (!nodes) {
        return [];
    }
    cancelAnimations([
        nodes.body,
        nodes.eyesMove,
        nodes.eyesBlink,
        nodes.eyesClosed,
        nodes.smileMove,
        nodes.smileScale,
    ]);

    const options: KeyframeAnimationOptions = {
        duration: durationMs,
        delay: delayMs,
        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
    };

    const animations: Animation[] = [];
    const addAnimation = (animation: Animation | undefined) => {
        if (animation) {
            animations.push(animation);
        }
    };

    addAnimation(
        nodes.body.animate?.(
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

    addAnimation(
        nodes.eyesMove.animate?.(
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

    addAnimation(
        nodes.smileMove.animate?.(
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

    addAnimation(
        nodes.smileScale.animate?.(
            [
                { transform: 'scale(0.72, 0.52)', offset: 0 },
                { transform: 'scale(0.72, 0.52)', offset: 0.78 },
                { transform: 'scale(1.14, 1.2)', offset: 0.9 },
                { transform: 'scale(1, 1)', offset: 1 },
            ],
            { ...options, fill: delayMs > 0 ? 'backwards' : 'none' },
        ),
    );

    addAnimation(
        nodes.eyesBlink.animate?.(
            [
                { transform: 'scaleY(1)', opacity: 1, offset: 0 },
                { transform: 'scaleY(1)', opacity: 1, offset: 0.85 },
                { transform: 'scaleY(0.12)', opacity: 0, offset: 0.885 },
                { transform: 'scaleY(0.12)', opacity: 0, offset: 0.935 },
                { transform: 'scaleY(1)', opacity: 1, offset: 0.99 },
                { transform: 'scaleY(1)', opacity: 1, offset: 1 },
            ],
            {
                duration: durationMs,
                delay: delayMs,
                easing: 'ease-in-out',
            },
        ),
    );

    addAnimation(
        nodes.eyesClosed.animate?.(
            [
                { opacity: 0, offset: 0 },
                { opacity: 0, offset: 0.86 },
                { opacity: 1, offset: 0.885 },
                { opacity: 1, offset: 0.935 },
                { opacity: 0, offset: 0.975 },
                { opacity: 0, offset: 1 },
            ],
            {
                duration: durationMs,
                delay: delayMs,
                easing: 'ease-in-out',
            },
        ),
    );

    return animations;
}

export const HeroSection = memo(function HeroSection({
    messages,
    isDark,
    introPhase,
    onIntroReveal,
    onExplore,
}: HeroSectionProps) {
    const isIntroPlaying = introPhase === 'playing';
    const sectionRef = useRef<HTMLElement | null>(null);
    const backdropRef = useRef<HTMLDivElement | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);
    const scrollButtonRef = useRef<HTMLButtonElement | null>(null);
    const scrollIconRef = useRef<HTMLSpanElement | null>(null);
    const shieldRef = useRef<HTMLDivElement | null>(null);
    const skipIntroRef = useRef<((immediate?: boolean) => void) | null>(null);
    const shouldRunIntroRef = useRef<boolean>(isIntroPlaying);
    const isIntroActiveRef = useRef<boolean>(introPhase !== 'done');
    isIntroActiveRef.current = introPhase !== 'done';

    const prefersReducedMotion = usePrefersReducedMotion();
    const [AsciiBackdropComponent] = useState(() => lazy(loadAsciiBackdrop));

    useEffect(() => {
        if (introPhase !== 'revealing' || typeof window === 'undefined') {
            return;
        }
        const escalateReveal = () => {
            onIntroReveal(true);
        };
        const handleRevealingKeyDown = (event: KeyboardEvent) => {
            if (SKIP_INTRO_KEYS.has(event.key)) {
                onIntroReveal(true);
            }
        };
        window.addEventListener('wheel', escalateReveal, { passive: true });
        window.addEventListener('touchstart', escalateReveal, { passive: true });
        window.addEventListener('keydown', handleRevealingKeyDown, { passive: true });
        return () => {
            window.removeEventListener('wheel', escalateReveal);
            window.removeEventListener('touchstart', escalateReveal);
            window.removeEventListener('keydown', handleRevealingKeyDown);
        };
    }, [introPhase, onIntroReveal]);

    useLayoutEffect(() => {
        if (!shouldRunIntroRef.current) {
            return;
        }
        const shieldElement = shieldRef.current;
        if (
            !shieldElement ||
            typeof window === 'undefined' ||
            typeof shieldElement.animate !== 'function' ||
            document.hidden ||
            window.scrollY > 12
        ) {
            shouldRunIntroRef.current = false;
            onIntroReveal(true);
            return;
        }
        if (readPrefersReducedMotion()) {
            shouldRunIntroRef.current = false;
            onIntroReveal(true);
            return;
        }

        const rect = shieldElement.getBoundingClientRect();
        const viewportHeight = window.innerHeight || 800;
        const rawCenterDelta = viewportHeight * 0.45 - (rect.top + rect.height / 2);
        const centerDeltaY = Math.max(44, Math.min(240, Math.round(rawCenterDelta)));
        const heroScale = window.innerWidth < 520 ? 1.8 : 2.1;
        const popStartScale = Number((heroScale * 0.88).toFixed(3));

        shieldElement.style.transformOrigin = '50% 50%';
        shieldElement.style.transform = `translate3d(0, ${centerDeltaY}px, 0) scale(${popStartScale})`;
        shieldElement.style.opacity = '0';

        const activeAnimations: Animation[] = [];
        let skipAnimation: Animation | null = null;
        let finished = false;
        let smoothingSkip = false;
        let revealed = false;
        let revealedImmediate = false;
        let revealTimerId: number | null = null;
        let settleTimerId: number | null = null;
        let skipTimerId: number | null = null;

        const revealIntro = (immediate = false) => {
            if (immediate) {
                if (revealedImmediate) {
                    return;
                }
                revealed = true;
                revealedImmediate = true;
                onIntroReveal(true);
                return;
            }
            if (revealed) {
                return;
            }
            revealed = true;
            onIntroReveal(false);
        };

        const clearTimers = () => {
            if (revealTimerId !== null) {
                window.clearTimeout(revealTimerId);
                revealTimerId = null;
            }
            if (settleTimerId !== null) {
                window.clearTimeout(settleTimerId);
                settleTimerId = null;
            }
            if (skipTimerId !== null) {
                window.clearTimeout(skipTimerId);
                skipTimerId = null;
            }
        };

        const resetShieldInlineStyles = () => {
            shieldElement.style.transform = '';
            shieldElement.style.opacity = '';
            shieldElement.style.transformOrigin = '';
        };

        const settleShieldIntro = () => {
            if (finished) {
                return;
            }
            finished = true;
            shouldRunIntroRef.current = false;
            clearTimers();
            detachSkipListeners();
            skipIntroRef.current = null;
            introPopAnimation.cancel();
            introGlideAnimation.cancel();
            resetShieldInlineStyles();
            revealIntro(false);
        };

        const completeSmoothSkip = () => {
            if (!smoothingSkip) {
                return;
            }
            smoothingSkip = false;
            clearTimers();
            detachSkipListeners();
            skipIntroRef.current = null;
            if (skipAnimation) {
                skipAnimation.onfinish = null;
                skipAnimation.cancel();
                skipAnimation = null;
            }
            for (const animation of activeAnimations) {
                animation.cancel();
            }
            activeAnimations.length = 0;
            resetShieldInlineStyles();
        };

        const finishIntro = (immediate = false) => {
            if (immediate) {
                finished = true;
                smoothingSkip = false;
                shouldRunIntroRef.current = false;
                clearTimers();
                detachSkipListeners();
                skipIntroRef.current = null;
                if (skipAnimation) {
                    skipAnimation.onfinish = null;
                    skipAnimation.cancel();
                    skipAnimation = null;
                }
                for (const animation of activeAnimations) {
                    animation.cancel();
                }
                activeAnimations.length = 0;
                resetShieldInlineStyles();
                revealIntro(true);
                return;
            }

            if (smoothingSkip) {
                return;
            }
            if (finished) {
                revealIntro(false);
                return;
            }

            const computedShield = window.getComputedStyle(shieldElement);
            const currentTransform =
                computedShield.transform && computedShield.transform !== 'none'
                    ? computedShield.transform
                    : `translate3d(0, ${centerDeltaY}px, 0) scale(${heroScale})`;
            const currentOpacity = computedShield.opacity || '1';

            finished = true;
            smoothingSkip = true;
            shouldRunIntroRef.current = false;
            clearTimers();

            introPopAnimation.cancel();
            introGlideAnimation.onfinish = null;
            introGlideAnimation.cancel();

            for (const animation of greetingAnimations) {
                if ('playbackRate' in animation) {
                    try {
                        animation.playbackRate = 2.4;
                    } catch {
                        animation.cancel();
                    }
                }
            }

            skipAnimation = shieldElement.animate(
                [
                    {
                        transform: currentTransform,
                        opacity: currentOpacity,
                    },
                    {
                        transform: 'translate3d(0, 0, 0) scale(1)',
                        opacity: 1,
                    },
                ],
                {
                    duration: 520,
                    easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                    fill: 'forwards',
                },
            );
            skipAnimation.onfinish = completeSmoothSkip;
            skipTimerId = window.setTimeout(completeSmoothSkip, 640);
            revealIntro(false);
        };

        const handleSkipIntroOnScroll = () => finishIntro(true);
        const handleSkipIntroOnKeyDown = (event: KeyboardEvent) => {
            if (SKIP_INTRO_KEYS.has(event.key)) {
                finishIntro(event.key === 'Tab' || revealed);
            }
        };
        const handleSkipIntroOnFocusIn = (event: FocusEvent) => {
            const target = event.target as Node | null;
            if (target && shieldElement.parentElement?.contains(target)) {
                return;
            }
            finishIntro(true);
        };
        const handleVisibilityChange = () => {
            if (document.hidden) {
                finishIntro(true);
            }
        };

        const detachSkipListeners = () => {
            window.removeEventListener('wheel', handleSkipIntroOnScroll);
            window.removeEventListener('touchstart', handleSkipIntroOnScroll);
            window.removeEventListener('keydown', handleSkipIntroOnKeyDown);
            window.removeEventListener('focusin', handleSkipIntroOnFocusIn);
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };

        window.addEventListener('wheel', handleSkipIntroOnScroll, { passive: true });
        window.addEventListener('touchstart', handleSkipIntroOnScroll, { passive: true });
        window.addEventListener('keydown', handleSkipIntroOnKeyDown, { passive: true });
        window.addEventListener('focusin', handleSkipIntroOnFocusIn);
        document.addEventListener('visibilitychange', handleVisibilityChange);
        skipIntroRef.current = finishIntro;

        const introPopAnimation = shieldElement.animate(
            [
                {
                    transform: `translate3d(0, ${centerDeltaY}px, 0) scale(${popStartScale})`,
                    opacity: 0,
                },
                {
                    transform: `translate3d(0, ${centerDeltaY}px, 0) scale(${heroScale})`,
                    opacity: 1,
                },
            ],
            {
                duration: INTRO_POP_DURATION_MS,
                easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
                fill: 'forwards',
            },
        );
        activeAnimations.push(introPopAnimation);

        const greetingAnimations = animateShieldGreeting(
            shieldElement,
            INTRO_GLANCE_DELAY_MS,
            INTRO_GLANCE_DURATION_MS,
        );
        activeAnimations.push(...greetingAnimations);

        const introGlideAnimation = shieldElement.animate(
            [
                {
                    transform: `translate3d(0, ${centerDeltaY}px, 0) scale(${heroScale})`,
                    opacity: 1,
                },
                {
                    transform: 'translate3d(0, 0, 0) scale(1)',
                    opacity: 1,
                },
            ],
            {
                duration: INTRO_GLIDE_DURATION_MS,
                delay: INTRO_SETTLE_AT_MS,
                easing: 'cubic-bezier(0.87, 0, 0.13, 1)',
                fill: 'forwards',
            },
        );
        activeAnimations.push(introGlideAnimation);
        introGlideAnimation.onfinish = settleShieldIntro;

        revealTimerId = window.setTimeout(() => {
            revealTimerId = null;
            if (!finished) {
                revealIntro(false);
            }
        }, INTRO_REVEAL_AT_MS);

        settleTimerId = window.setTimeout(
            settleShieldIntro,
            INTRO_SETTLE_AT_MS + INTRO_GLIDE_DURATION_MS + 120,
        );

        return () => {
            clearTimers();
            detachSkipListeners();
            skipIntroRef.current = null;
            introGlideAnimation.onfinish = null;
            if (skipAnimation) {
                skipAnimation.onfinish = null;
                skipAnimation.cancel();
                skipAnimation = null;
            }
            for (const animation of activeAnimations) {
                animation.cancel();
            }
            resetShieldInlineStyles();
        };
    }, [onIntroReveal]);

    const handleShieldClick = useCallback(() => {
        if (skipIntroRef.current) {
            skipIntroRef.current(false);
            return;
        }
        animateShieldGreeting(shieldRef.current);
    }, []);

    useEffect(() => {
        const section = sectionRef.current;
        if (!section || typeof window === 'undefined') {
            return;
        }
        let reducedMotion = readPrefersReducedMotion();

        let hasAppliedScrollStyles = false;
        let settledPastHero = false;
        let lastScrollIconPaused = false;
        let cachedSectionHeight = section.offsetHeight;
        let lastScrollButtonOpacity = '';
        let lastScrollButtonTransform = '';
        let lastContentOpacity = '';
        let lastContentTransform = '';
        let lastBackdropOpacity = '';
        let lastBackdropTransform = '';

        const syncSectionHeight = () => {
            cachedSectionHeight = section.offsetHeight;
        };

        const clearStyles = () => {
            if (scrollButtonRef.current) {
                if (lastScrollButtonOpacity !== '') {
                    scrollButtonRef.current.style.opacity = '';
                    lastScrollButtonOpacity = '';
                }
                if (lastScrollButtonTransform !== '') {
                    scrollButtonRef.current.style.transform = '';
                    lastScrollButtonTransform = '';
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
            hasAppliedScrollStyles = false;
            settledPastHero = false;
        };

        const applyScroll = (scrollY: number) => {
            const shouldPauseScrollIcon = scrollY > 48;
            if (shouldPauseScrollIcon !== lastScrollIconPaused) {
                lastScrollIconPaused = shouldPauseScrollIcon;
                scrollIconRef.current?.classList.toggle('hero-scroll-icon--paused', shouldPauseScrollIcon);
            }
            if (scrollY > 1 && isIntroActiveRef.current) {
                if (skipIntroRef.current) {
                    skipIntroRef.current(true);
                } else {
                    onIntroReveal(true);
                }
            }
            if (reducedMotion) {
                if (hasAppliedScrollStyles) {
                    clearStyles();
                }
                return;
            }
            const sectionHeight =
                cachedSectionHeight > 0 ? cachedSectionHeight : (cachedSectionHeight = section.offsetHeight);
            if (sectionHeight <= 0) {
                return;
            }
            if (scrollY <= 1) {
                if (hasAppliedScrollStyles) {
                    clearStyles();
                }
                return;
            }
            if (scrollY > sectionHeight + 60 && settledPastHero) {
                return;
            }
            const progress = Math.min(1, Math.max(0, scrollY / sectionHeight));
            hasAppliedScrollStyles = true;
            settledPastHero = progress >= 1;

            if (scrollButtonRef.current) {
                const scrollButtonProgress = easeOutCubic(Math.min(1, progress / 0.16));
                const nextScrollButtonOpacity = String(+(1 - scrollButtonProgress).toFixed(3));
                const nextScrollButtonTransform = `translateX(-50%) translateY(${(-14 * scrollButtonProgress).toFixed(1)}px)`;
                if (nextScrollButtonOpacity !== lastScrollButtonOpacity) {
                    scrollButtonRef.current.style.opacity = nextScrollButtonOpacity;
                    lastScrollButtonOpacity = nextScrollButtonOpacity;
                }
                if (nextScrollButtonTransform !== lastScrollButtonTransform) {
                    scrollButtonRef.current.style.transform = nextScrollButtonTransform;
                    lastScrollButtonTransform = nextScrollButtonTransform;
                }
            }
            if (contentRef.current) {
                const rawContentProgress = Math.min(1, Math.max(0, (progress - 0.04) / 0.54));
                const contentProgress = easeOutCubic(rawContentProgress);
                const scale = 1 - 0.038 * contentProgress;
                const nextContentOpacity = String(+(1 - contentProgress).toFixed(3));
                const nextContentTransform = `translateY(${(-68 * contentProgress).toFixed(1)}px) scale(${scale.toFixed(4)})`;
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
                const backdropProgress = Math.min(1, Math.max(0, (progress - 0.1) / 0.88));
                const backdropScale = 1 + 0.035 * backdropProgress;
                const nextBackdropOpacity = String(+(1 - backdropProgress * 0.94).toFixed(3));
                const nextBackdropTransform = `scale(${backdropScale.toFixed(4)})`;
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
                    syncSectionHeight();
                    applyScroll(window.scrollY);
                })
                : null;
        resizeObserver?.observe(section);

        const unsubscribe = subscribeScroll(applyScroll);
        applyScroll(window.scrollY);

        const unsubscribeReducedMotion = subscribeReducedMotion((nextReduced) => {
            reducedMotion = nextReduced;
            syncSectionHeight();
            applyScroll(window.scrollY);
        });

        return () => {
            resizeObserver?.disconnect();
            unsubscribe();
            unsubscribeReducedMotion();
            scrollIconRef.current?.classList.remove('hero-scroll-icon--paused');
            clearStyles();
        };
    }, [onIntroReveal]);

    const shouldMountWebGLBackdrop = !prefersReducedMotion;
    const backdropFallback = <div className="ascii-backdrop-container" data-fallback="true" />;

    return (
        <section id="top" ref={sectionRef} className="hero-section" aria-labelledby="hero-title">
            <div className="hero-sticky">
                <div ref={backdropRef} className="hero-backdrop" aria-hidden="true">
                    {shouldMountWebGLBackdrop ? (
                        <ChunkErrorBoundary fallback={backdropFallback}>
                            <Suspense fallback={backdropFallback}>
                                <AsciiBackdropComponent
                                    colors={isDark ? DARK_HERO_COLORS : LIGHT_HERO_COLORS}
                                    characters="01"
                                    cellSize={19}
                                    density={0.72}
                                    gradientOpacity={isDark ? 0.82 : 0.4}
                                    glyphOpacity={isDark ? 0.6 : 0.52}
                                    glyphBlur={0.5}
                                    glow={0.38}
                                    speed={0.5}
                                    mouseInteraction
                                    scrambleRadius={0.14}
                                    clickWave
                                    idleTimeoutMs={2600}
                                    lightMode={!isDark}
                                    paused={false}
                                />
                            </Suspense>
                        </ChunkErrorBoundary>
                    ) : (
                        backdropFallback
                    )}
                    <div className="hero-backdrop-scrim" />
                </div>

                <div ref={contentRef} className="hero-content">
                    <button
                        type="button"
                        className="hero-shield-trigger"
                        aria-label={messages.shieldButtonAriaLabel}
                        onClick={handleShieldClick}
                    >
                        <ShieldMascot ref={shieldRef} size={108} className="hero-shield-mascot" />
                    </button>

                    <h1 id="hero-title" className="hero-title">
                        {messages.title}
                    </h1>

                    <p className="hero-subtitle">
                        {messages.subtitle}
                    </p>
                </div>

                <button
                    ref={scrollButtonRef}
                    type="button"
                    className="hero-scroll-button"
                    inert={isIntroPlaying || undefined}
                    tabIndex={isIntroPlaying ? -1 : undefined}
                    onClick={onExplore}
                >
                    <span>{messages.scrollPrompt}</span>
                    <span
                        ref={scrollIconRef}
                        className="hero-scroll-icon"
                        aria-hidden="true"
                    >
                        <ArrowDownIcon size={14} />
                    </span>
                </button>
            </div>
        </section>
    );
});
