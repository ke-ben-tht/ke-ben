import { memo, useCallback, useEffect, useRef, useState, type PointerEvent } from 'react';
import { readPrefersReducedMotion, subscribeReducedMotion } from '../hooks/usePrefersReducedMotion';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import './FooterWordmark.css';

const GLYPHS = ['K', 'ề', ' ', 'B', 'ê', 'n'] as const;
const BINARY_DIGITS = ['0', '1'] as const;
const SPRING_STIFFNESS = 230;
const SPRING_DAMPING = 19;
const SPRING_DECAY_RATE = SPRING_DAMPING / 2;
const SPRING_DAMPED_FREQUENCY = Math.sqrt(SPRING_STIFFNESS - SPRING_DECAY_RATE * SPRING_DECAY_RATE);
const SPRING_INVERSE_FREQUENCY = 1 / SPRING_DAMPED_FREQUENCY;

interface GlyphSpring {
    offsetY: number;
    velocityY: number;
    targetY: number;
    rotationDeg: number;
    rotationVelocity: number;
    targetRotationDeg: number;
    scale: number;
    scaleVelocity: number;
    targetScale: number;
    lastTransform: string;
}

interface GlyphScrambleSlot {
    active: boolean;
    startMs: number;
    phase: 0 | 1 | 2;
    firstDigit: string;
    secondDigit: string;
}

interface FooterWordmarkProps {
    ariaLabel: string;
    binaryCaption: string;
}

function createSprings(): GlyphSpring[] {
    return GLYPHS.map(() => ({
        offsetY: 0,
        velocityY: 0,
        targetY: 0,
        rotationDeg: 0,
        rotationVelocity: 0,
        targetRotationDeg: 0,
        scale: 1,
        scaleVelocity: 0,
        targetScale: 1,
        lastTransform: '',
    }));
}

function createScrambleSlots(): GlyphScrambleSlot[] {
    return GLYPHS.map(() => ({
        active: false,
        startMs: 0,
        phase: 0,
        firstDigit: '0',
        secondDigit: '1',
    }));
}

function setGlyphText(node: HTMLSpanElement | null, text: string): void {
    if (!node) {
        return;
    }
    const textNode = node.firstChild;
    if (textNode && textNode.nodeType === 3) {
        if (textNode.nodeValue !== text) {
            textNode.nodeValue = text;
        }
        return;
    }
    if (node.textContent !== text) {
        node.textContent = text;
    }
}

function stepSpring(
    spring: GlyphSpring,
    decay: number,
    cosTerm: number,
    sinTerm: number,
): void {
    const displacementY = spring.offsetY - spring.targetY;
    const velocityCoefficientY = (spring.velocityY + SPRING_DECAY_RATE * displacementY) * SPRING_INVERSE_FREQUENCY;
    spring.offsetY = spring.targetY + decay * (displacementY * cosTerm + velocityCoefficientY * sinTerm);
    spring.velocityY =
        decay *
        ((velocityCoefficientY * SPRING_DAMPED_FREQUENCY - displacementY * SPRING_DECAY_RATE) * cosTerm -
            (displacementY * SPRING_DAMPED_FREQUENCY + velocityCoefficientY * SPRING_DECAY_RATE) * sinTerm);

    const displacementRotation = spring.rotationDeg - spring.targetRotationDeg;
    const velocityCoefficientRotation =
        (spring.rotationVelocity + SPRING_DECAY_RATE * displacementRotation) * SPRING_INVERSE_FREQUENCY;
    spring.rotationDeg =
        spring.targetRotationDeg + decay * (displacementRotation * cosTerm + velocityCoefficientRotation * sinTerm);
    spring.rotationVelocity =
        decay *
        ((velocityCoefficientRotation * SPRING_DAMPED_FREQUENCY - displacementRotation * SPRING_DECAY_RATE) * cosTerm -
            (displacementRotation * SPRING_DAMPED_FREQUENCY + velocityCoefficientRotation * SPRING_DECAY_RATE) * sinTerm);

    const displacementScale = spring.scale - spring.targetScale;
    const velocityCoefficientScale =
        (spring.scaleVelocity + SPRING_DECAY_RATE * displacementScale) * SPRING_INVERSE_FREQUENCY;
    spring.scale = spring.targetScale + decay * (displacementScale * cosTerm + velocityCoefficientScale * sinTerm);
    spring.scaleVelocity =
        decay *
        ((velocityCoefficientScale * SPRING_DAMPED_FREQUENCY - displacementScale * SPRING_DECAY_RATE) * cosTerm -
            (displacementScale * SPRING_DAMPED_FREQUENCY + velocityCoefficientScale * SPRING_DECAY_RATE) * sinTerm);
}

export const FooterWordmark = memo(function FooterWordmark({
    ariaLabel,
    binaryCaption,
}: FooterWordmarkProps) {
    const wordmarkWrapRef = useRef<HTMLDivElement | null>(null);
    const glyphRefs = useRef<(HTMLSpanElement | null)[]>([]);
    const glyphFillRefs = useRef<(HTMLSpanElement | null)[]>([]);
    const springsRef = useRef<GlyphSpring[]>(createSprings());
    const scrambleSlotsRef = useRef<GlyphScrambleSlot[]>(createScrambleSlots());
    const widthsLockedRef = useRef<boolean>(false);
    const rectRef = useRef<{ left: number; width: number } | null>(null);
    const animationFrameIdRef = useRef<number>(0);
    const lastTimeRef = useRef<number>(0);
    const clickCountRef = useRef<number>(0);

    const [binaryMode, setBinaryMode] = useState(false);

    const unlockGlyphWidths = useCallback(() => {
        if (!widthsLockedRef.current) {
            return;
        }
        widthsLockedRef.current = false;
        for (let index = 0; index < GLYPHS.length; index += 1) {
            if (GLYPHS[index] === ' ') {
                continue;
            }
            const node = glyphRefs.current[index];
            if (node) {
                node.style.width = '';
            }
        }
    }, []);

    const resetScrambleGlyphs = useCallback(() => {
        const slots = scrambleSlotsRef.current;
        for (let index = 0; index < GLYPHS.length; index += 1) {
            slots[index].active = false;
            slots[index].phase = 0;
            if (GLYPHS[index] === ' ') {
                continue;
            }
            const fillNode = glyphFillRefs.current[index];
            setGlyphText(fillNode, GLYPHS[index]);
        }
        unlockGlyphWidths();
    }, [unlockGlyphWidths]);

    const stopSpringLoop = useCallback(() => {
        if (animationFrameIdRef.current) {
            window.cancelAnimationFrame(animationFrameIdRef.current);
            animationFrameIdRef.current = 0;
        }
        lastTimeRef.current = 0;
    }, []);

    const resetGlyphSpringsToRest = useCallback(() => {
        const springs = springsRef.current;
        for (let index = 0; index < springs.length; index += 1) {
            const spring = springs[index];
            spring.offsetY = 0;
            spring.velocityY = 0;
            spring.targetY = 0;
            spring.rotationDeg = 0;
            spring.rotationVelocity = 0;
            spring.targetRotationDeg = 0;
            spring.scale = 1;
            spring.scaleVelocity = 0;
            spring.targetScale = 1;
            spring.lastTransform = '';
            const node = glyphRefs.current[index];
            if (node) {
                node.style.transform = '';
            }
        }
    }, []);

    const startSpringLoop = useCallback(() => {
        if (animationFrameIdRef.current || readPrefersReducedMotion() || document.hidden) {
            return;
        }

        const step = (now: number) => {
            if (document.hidden || readPrefersReducedMotion()) {
                animationFrameIdRef.current = 0;
                lastTimeRef.current = 0;
                return;
            }
            const deltaSeconds = lastTimeRef.current
                ? Math.min(0.05, Math.max(0.001, (now - lastTimeRef.current) / 1000))
                : 1 / 60;
            lastTimeRef.current = now;

            const decay = Math.exp(-SPRING_DECAY_RATE * deltaSeconds);
            const angle = SPRING_DAMPED_FREQUENCY * deltaSeconds;
            const cosTerm = Math.cos(angle);
            const sinTerm = Math.sin(angle);

            const springs = springsRef.current;
            const slots = scrambleSlotsRef.current;
            let moving = false;
            let anyScrambleActive = false;

            for (let index = 0; index < springs.length; index += 1) {
                if (GLYPHS[index] === ' ') {
                    continue;
                }
                const node = glyphRefs.current[index];
                const fillNode = glyphFillRefs.current[index];
                const slot = slots[index];
                if (slot.active) {
                    const elapsedMs = now - slot.startMs;
                    if (slot.phase === 0 && elapsedMs >= 0) {
                        springs[index].velocityY = -380;
                        springs[index].rotationVelocity = index % 2 === 0 ? -95 : 95;
                        setGlyphText(fillNode, slot.firstDigit);
                        slot.phase = 1;
                    }
                    if (slot.phase === 1 && elapsedMs >= 95) {
                        setGlyphText(fillNode, slot.secondDigit);
                        slot.phase = 2;
                    }
                    if (slot.phase === 2 && elapsedMs >= 200) {
                        setGlyphText(fillNode, GLYPHS[index]);
                        slot.active = false;
                        slot.phase = 0;
                    } else {
                        anyScrambleActive = true;
                        moving = true;
                    }
                }

                const spring = springs[index];
                stepSpring(spring, decay, cosTerm, sinTerm);

                const settled =
                    Math.abs(spring.targetY - spring.offsetY) < 0.06 &&
                    Math.abs(spring.velocityY) < 0.08 &&
                    Math.abs(spring.targetRotationDeg - spring.rotationDeg) < 0.03 &&
                    Math.abs(spring.rotationVelocity) < 0.05 &&
                    Math.abs(spring.targetScale - spring.scale) < 0.002 &&
                    Math.abs(spring.scaleVelocity) < 0.005;

                let nextTransform = '';
                if (settled) {
                    spring.offsetY = spring.targetY;
                    spring.velocityY = 0;
                    spring.rotationDeg = spring.targetRotationDeg;
                    spring.rotationVelocity = 0;
                    spring.scale = spring.targetScale;
                    spring.scaleVelocity = 0;
                    if (spring.offsetY !== 0 || spring.rotationDeg !== 0 || spring.scale !== 1) {
                        nextTransform = `translateY(${spring.offsetY.toFixed(2)}px) rotate(${spring.rotationDeg.toFixed(2)}deg) scale(${spring.scale.toFixed(3)})`;
                    }
                } else {
                    moving = true;
                    nextTransform = `translateY(${spring.offsetY.toFixed(2)}px) rotate(${spring.rotationDeg.toFixed(2)}deg) scale(${spring.scale.toFixed(3)})`;
                }

                if (node && nextTransform !== spring.lastTransform) {
                    node.style.transform = nextTransform;
                    spring.lastTransform = nextTransform;
                }
            }

            if (!anyScrambleActive && widthsLockedRef.current) {
                unlockGlyphWidths();
            }

            if (moving) {
                animationFrameIdRef.current = window.requestAnimationFrame(step);
            } else {
                animationFrameIdRef.current = 0;
                lastTimeRef.current = 0;
            }
        };

        animationFrameIdRef.current = window.requestAnimationFrame(step);
    }, [unlockGlyphWidths]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const wordmark = wordmarkWrapRef.current;
        let reducedMotion = readPrefersReducedMotion();

        let wordmarkVisible = false;
        let wordmarkBaseTop = 0;
        let wordmarkBaseHeight = 0;
        let wordmarkAppliedYPercent = 0;
        let wordmarkAppliedScale = 1;
        let wordmarkLastTransform = '';
        let wordmarkLastOpacity = '';
        let wordmarkHasRect = false;
        let viewportHeight = window.innerHeight || 1;
        let unsubscribeScroll: (() => void) | null = null;
        let wordmarkObserver: IntersectionObserver | null = null;

        const clearWordmarkStyle = () => {
            if (!wordmark) {
                return;
            }
            if (wordmarkLastTransform !== '') {
                wordmark.style.transform = '';
                wordmarkLastTransform = '';
            }
            if (wordmarkLastOpacity !== '') {
                wordmark.style.opacity = '';
                wordmarkLastOpacity = '';
            }
            wordmarkAppliedYPercent = 0;
            wordmarkAppliedScale = 1;
        };

        const readWordmarkReveal = () => {
            if (!wordmark || !wordmarkVisible) {
                return;
            }
            const rect = wordmark.getBoundingClientRect();
            const baseHeight = wordmarkAppliedScale > 0 ? rect.height / wordmarkAppliedScale : rect.height;
            const centerY = rect.top + rect.height * 0.5;
            const baseCenterY = centerY - (wordmarkAppliedYPercent / 100) * baseHeight;
            wordmarkBaseTop = baseCenterY - baseHeight * 0.5;
            wordmarkBaseHeight = baseHeight;
            wordmarkHasRect = true;
        };

        const writeWordmarkReveal = () => {
            if (!wordmark || !wordmarkVisible || !wordmarkHasRect) {
                return;
            }
            const revealDistance = Math.max(1, Math.min(wordmarkBaseHeight * 0.85, viewportHeight * 0.45));
            const progress = Math.min(1, Math.max(0, (viewportHeight - wordmarkBaseTop) / revealDistance));
            if (progress >= 0.995) {
                clearWordmarkStyle();
                return;
            }
            const easedProgress = 1 - (1 - progress) * (1 - progress);
            const translateYPercent = (1 - easedProgress) * 22;
            const scale = 0.96 + easedProgress * 0.04;
            const opacity = 0.22 + easedProgress * 0.78;
            const nextTransform = `translateY(${translateYPercent.toFixed(2)}%) scale(${scale.toFixed(4)})`;
            const nextOpacity = opacity.toFixed(3);
            if (nextTransform !== wordmarkLastTransform) {
                wordmark.style.transform = nextTransform;
                wordmarkLastTransform = nextTransform;
                wordmarkAppliedYPercent = translateYPercent;
                wordmarkAppliedScale = scale;
            }
            if (nextOpacity !== wordmarkLastOpacity) {
                wordmark.style.opacity = nextOpacity;
                wordmarkLastOpacity = nextOpacity;
            }
        };

        const scrollSubscriber = {
            read: readWordmarkReveal,
            write: writeWordmarkReveal,
        };

        const syncScrollSubscription = () => {
            if (wordmarkVisible && !unsubscribeScroll) {
                unsubscribeScroll = subscribeScroll(scrollSubscriber);
                readWordmarkReveal();
                writeWordmarkReveal();
            } else if (!wordmarkVisible && unsubscribeScroll) {
                unsubscribeScroll();
                unsubscribeScroll = null;
            }
        };

        const disableScrollReveal = () => {
            wordmarkObserver?.disconnect();
            wordmarkObserver = null;
            wordmarkVisible = false;
            wordmarkHasRect = false;
            if (unsubscribeScroll) {
                unsubscribeScroll();
                unsubscribeScroll = null;
            }
            clearWordmarkStyle();
        };

        const enableScrollReveal = () => {
            if (!wordmark || wordmarkObserver || reducedMotion || typeof IntersectionObserver === 'undefined') {
                return;
            }
            wordmarkObserver = new IntersectionObserver(
                (entries) => {
                    wordmarkVisible = entries.some((entry) => entry.isIntersecting);
                    if (!wordmarkVisible) {
                        clearWordmarkStyle();
                        wordmarkHasRect = false;
                    }
                    syncScrollSubscription();
                },
                { rootMargin: '80px 0px' },
            );
            wordmarkObserver.observe(wordmark);
        };

        const handleResize = () => {
            rectRef.current = null;
            viewportHeight = window.innerHeight || 1;
            resetScrambleGlyphs();
            if (wordmarkVisible) {
                readWordmarkReveal();
                writeWordmarkReveal();
            }
        };

        const handleVisibilityChange = () => {
            if (document.hidden) {
                stopSpringLoop();
                resetScrambleGlyphs();
                resetGlyphSpringsToRest();
            }
        };

        const handleMotionChange = (nextReduced: boolean) => {
            reducedMotion = nextReduced;
            if (reducedMotion) {
                stopSpringLoop();
                resetScrambleGlyphs();
                resetGlyphSpringsToRest();
                disableScrollReveal();
                return;
            }
            enableScrollReveal();
        };

        enableScrollReveal();
        window.addEventListener('resize', handleResize, { passive: true });
        document.addEventListener('visibilitychange', handleVisibilityChange);
        const unsubscribeReducedMotion = subscribeReducedMotion(handleMotionChange);

        return () => {
            window.removeEventListener('resize', handleResize);
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            unsubscribeReducedMotion();
            disableScrollReveal();
            stopSpringLoop();
            resetScrambleGlyphs();
            resetGlyphSpringsToRest();
        };
    }, [resetGlyphSpringsToRest, resetScrambleGlyphs, stopSpringLoop]);

    const applyWaveAt = useCallback(
        (normalizedX: number) => {
            const springs = springsRef.current;
            const lastIndex = GLYPHS.length - 1;
            for (let index = 0; index < springs.length; index += 1) {
                if (GLYPHS[index] === ' ') {
                    continue;
                }
                const center = index / lastIndex;
                const delta = center - normalizedX;
                const influence = Math.exp(-(delta * delta) / 0.09);
                springs[index].targetY = -20 * influence;
                springs[index].targetScale = 1 + 0.055 * influence;
                springs[index].targetRotationDeg = delta * 14 * influence;
            }
            startSpringLoop();
        },
        [startSpringLoop],
    );

    const handlePointerEnter = useCallback(
        (event: PointerEvent<HTMLButtonElement>) => {
            if (event.pointerType === 'touch' || readPrefersReducedMotion()) {
                return;
            }
            const rect = event.currentTarget.getBoundingClientRect();
            if (rect.width > 0) {
                rectRef.current = { left: rect.left, width: rect.width };
                const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width));
                applyWaveAt(ratio);
            }
        },
        [applyWaveAt],
    );

    const handlePointerMove = useCallback(
        (event: PointerEvent<HTMLButtonElement>) => {
            if (event.pointerType === 'touch' || readPrefersReducedMotion()) {
                return;
            }
            let cached = rectRef.current;
            if (!cached) {
                const rect = event.currentTarget.getBoundingClientRect();
                if (rect.width <= 0) {
                    return;
                }
                cached = { left: rect.left, width: rect.width };
                rectRef.current = cached;
            }
            const ratio = Math.min(1, Math.max(0, (event.clientX - cached.left) / cached.width));
            applyWaveAt(ratio);
        },
        [applyWaveAt],
    );

    const handlePointerLeave = useCallback(() => {
        rectRef.current = null;
        const springs = springsRef.current;
        for (let index = 0; index < springs.length; index += 1) {
            springs[index].targetY = 0;
            springs[index].targetRotationDeg = 0;
            springs[index].targetScale = 1;
        }
        startSpringLoop();
    }, [startSpringLoop]);

    const triggerBinaryScramble = useCallback(
        (originIndex: number) => {
            if (readPrefersReducedMotion()) {
                return;
            }
            if (!widthsLockedRef.current) {
                const measuredWidths: (number | null)[] = [];
                for (let index = 0; index < GLYPHS.length; index += 1) {
                    if (GLYPHS[index] === ' ') {
                        measuredWidths.push(null);
                        continue;
                    }
                    const node = glyphRefs.current[index];
                    const width = node ? node.offsetWidth : 0;
                    measuredWidths.push(width > 0 ? width : null);
                }
                for (let index = 0; index < GLYPHS.length; index += 1) {
                    const lockedWidth = measuredWidths[index];
                    const node = glyphRefs.current[index];
                    if (node && lockedWidth !== null) {
                        node.style.width = `${lockedWidth}px`;
                    }
                }
                widthsLockedRef.current = true;
            }
            const now = performance.now();
            const slots = scrambleSlotsRef.current;
            for (let index = 0; index < GLYPHS.length; index += 1) {
                if (GLYPHS[index] === ' ') {
                    continue;
                }
                const distance = Math.abs(index - originIndex);
                const slot = slots[index];
                slot.active = true;
                slot.startMs = now + distance * 42;
                slot.phase = 0;
                slot.firstDigit = BINARY_DIGITS[(index + clickCountRef.current) % 2];
                slot.secondDigit = BINARY_DIGITS[(index + clickCountRef.current + 1) % 2];
            }
            startSpringLoop();
        },
        [startSpringLoop],
    );

    const handleWordmarkClick = useCallback(
        (event: React.MouseEvent<HTMLButtonElement>) => {
            clickCountRef.current += 1;

            const rect = event.currentTarget.getBoundingClientRect();
            const ratio =
                rect.width > 0 && event.clientX > 0
                    ? Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
                    : 0.5;
            const originIndex = Math.round(ratio * (GLYPHS.length - 1));

            triggerBinaryScramble(originIndex);
            setBinaryMode((wasBinary) => !wasBinary);
        },
        [triggerBinaryScramble],
    );

    return (
        <div
            className={
                binaryMode
                    ? 'footer-wordmark-container footer-wordmark-container--binary'
                    : 'footer-wordmark-container'
            }
        >
            <div ref={wordmarkWrapRef} className="footer-wordmark-wrap" data-footer-wordmark>
                <button
                    type="button"
                    className="footer-wordmark-trigger"
                    aria-label={ariaLabel}
                    aria-pressed={binaryMode}
                    onPointerEnter={handlePointerEnter}
                    onPointerMove={handlePointerMove}
                    onPointerLeave={handlePointerLeave}
                    onClick={handleWordmarkClick}
                >
                    <span className="footer-wordmark" aria-hidden="true">
                        {GLYPHS.map((glyph, index) => (
                            <span
                                key={index}
                                ref={(node) => {
                                    glyphRefs.current[index] = node;
                                }}
                                className={
                                    glyph === ' '
                                        ? 'footer-glyph footer-glyph--space'
                                        : 'footer-glyph'
                                }
                            >
                                {glyph === ' ' ? (
                                    '\u00A0'
                                ) : (
                                    <span
                                        ref={(node) => {
                                            glyphFillRefs.current[index] = node;
                                        }}
                                        className="footer-glyph-fill"
                                    >
                                        {glyph}
                                    </span>
                                )}
                            </span>
                        ))}
                    </span>
                </button>
            </div>

            <p
                className={
                    binaryMode
                        ? 'footer-binary-caption footer-binary-caption--visible font-tabular'
                        : 'footer-binary-caption font-tabular'
                }
                aria-hidden={!binaryMode}
            >
                {binaryCaption}
            </p>
        </div>
    );
});
