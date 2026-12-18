import { memo, useCallback, useEffect, useRef, useState, type PointerEvent } from 'react';
import { KeBenShieldStatic } from './KeBenShieldStatic';
import './FooterWordmark.css';

const GLYPHS = ['K', 'ề', ' ', 'B', 'ê', 'n'] as const;
const BINARY_DIGITS = ['0', '1'] as const;
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const SPRING_STIFFNESS = 230;
const SPRING_DAMPING = 19;
const SPRING_GAMMA = SPRING_DAMPING / 2;
const SPRING_OMEGA_D = Math.sqrt(SPRING_STIFFNESS - SPRING_GAMMA * SPRING_GAMMA);
const SPRING_INV_OMEGA_D = 1 / SPRING_OMEGA_D;

interface GlyphSpring {
    y: number;
    vy: number;
    targetY: number;
    rot: number;
    vRot: number;
    targetRot: number;
    scale: number;
    vScale: number;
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
    peekMessage: string;
    binaryCaption: string;
}

function createSprings(): GlyphSpring[] {
    return GLYPHS.map(() => ({
        y: 0,
        vy: 0,
        targetY: 0,
        rot: 0,
        vRot: 0,
        targetRot: 0,
        scale: 1,
        vScale: 0,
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
    const dispY = spring.y - spring.targetY;
    const coeffBY = (spring.vy + SPRING_GAMMA * dispY) * SPRING_INV_OMEGA_D;
    spring.y = spring.targetY + decay * (dispY * cosTerm + coeffBY * sinTerm);
    spring.vy =
        decay *
        ((coeffBY * SPRING_OMEGA_D - dispY * SPRING_GAMMA) * cosTerm -
            (dispY * SPRING_OMEGA_D + coeffBY * SPRING_GAMMA) * sinTerm);

    const dispRot = spring.rot - spring.targetRot;
    const coeffBRot = (spring.vRot + SPRING_GAMMA * dispRot) * SPRING_INV_OMEGA_D;
    spring.rot = spring.targetRot + decay * (dispRot * cosTerm + coeffBRot * sinTerm);
    spring.vRot =
        decay *
        ((coeffBRot * SPRING_OMEGA_D - dispRot * SPRING_GAMMA) * cosTerm -
            (dispRot * SPRING_OMEGA_D + coeffBRot * SPRING_GAMMA) * sinTerm);

    const dispScale = spring.scale - spring.targetScale;
    const coeffBScale = (spring.vScale + SPRING_GAMMA * dispScale) * SPRING_INV_OMEGA_D;
    spring.scale = spring.targetScale + decay * (dispScale * cosTerm + coeffBScale * sinTerm);
    spring.vScale =
        decay *
        ((coeffBScale * SPRING_OMEGA_D - dispScale * SPRING_GAMMA) * cosTerm -
            (dispScale * SPRING_OMEGA_D + coeffBScale * SPRING_GAMMA) * sinTerm);
}

function isReducedMotion(): boolean {
    return (
        typeof window !== 'undefined' &&
        typeof window.matchMedia === 'function' &&
        Boolean(window.matchMedia(REDUCED_MOTION_QUERY)?.matches)
    );
}

function playShieldPeekBlink(artwork: HTMLDivElement | null) {
    if (!artwork || isReducedMotion()) {
        return;
    }
    const body = artwork.querySelector<SVGGElement>('[data-shield-body]');
    const eyesBlink = artwork.querySelector<SVGGElement>('[data-shield-eyes-blink]');
    const eyesClosed = artwork.querySelector<SVGGElement>('[data-shield-eyes-closed]');
    const eyesMove = artwork.querySelector<SVGGElement>('[data-shield-eyes-move]');
    if (!body || !eyesBlink || !eyesClosed || !eyesMove) {
        return;
    }
    for (const element of [body, eyesBlink, eyesClosed, eyesMove]) {
        if (typeof element.getAnimations === 'function') {
            for (const animation of element.getAnimations()) {
                animation.cancel();
            }
        }
    }

    body.animate?.(
        [
            { transform: 'rotate(0deg)', offset: 0 },
            { transform: 'rotate(-6deg)', offset: 0.2 },
            { transform: 'rotate(5deg)', offset: 0.66 },
            { transform: 'rotate(0deg)', offset: 1 },
        ],
        { duration: 1120, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
    );

    eyesMove.animate?.(
        [
            { transform: 'translate(0px, 0px)', offset: 0 },
            { transform: 'translate(-24px, -6px)', offset: 0.18 },
            { transform: 'translate(-24px, -6px)', offset: 0.45 },
            { transform: 'translate(24px, -4px)', offset: 0.66 },
            { transform: 'translate(0px, 0px)', offset: 1 },
        ],
        { duration: 1120, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
    );

    eyesBlink.animate?.(
        [
            { transform: 'scaleY(1)', opacity: 1, offset: 0 },
            { transform: 'scaleY(1)', opacity: 1, offset: 0.25 },
            { transform: 'scaleY(0.12)', opacity: 0, offset: 0.31 },
            { transform: 'scaleY(0.12)', opacity: 0, offset: 0.39 },
            { transform: 'scaleY(1)', opacity: 1, offset: 0.48 },
            { transform: 'scaleY(1)', opacity: 1, offset: 1 },
        ],
        { duration: 1120, easing: 'ease-in-out' },
    );

    eyesClosed.animate?.(
        [
            { opacity: 0, offset: 0 },
            { opacity: 0, offset: 0.27 },
            { opacity: 1, offset: 0.31 },
            { opacity: 1, offset: 0.38 },
            { opacity: 0, offset: 0.44 },
            { opacity: 0, offset: 1 },
        ],
        { duration: 1120, easing: 'ease-in-out' },
    );
}

export const FooterWordmark = memo(function FooterWordmark({
    ariaLabel,
    peekMessage,
    binaryCaption,
}: FooterWordmarkProps) {
    const triggerRef = useRef<HTMLButtonElement | null>(null);
    const glyphRefs = useRef<(HTMLSpanElement | null)[]>([]);
    const shieldRef = useRef<HTMLDivElement | null>(null);
    const springsRef = useRef<GlyphSpring[]>(createSprings());
    const scrambleSlotsRef = useRef<GlyphScrambleSlot[]>(createScrambleSlots());
    const widthsLockedRef = useRef<boolean>(false);
    const rectRef = useRef<{ left: number; width: number } | null>(null);
    const rafIdRef = useRef<number>(0);
    const lastTimeRef = useRef<number>(0);
    const clickCountRef = useRef<number>(0);
    const peekTimerRef = useRef<number | null>(null);

    const [peekVisible, setPeekVisible] = useState(false);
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
            const node = glyphRefs.current[index];
            setGlyphText(node, GLYPHS[index]);
        }
        unlockGlyphWidths();
    }, [unlockGlyphWidths]);

    const stopSpringLoop = useCallback(() => {
        if (rafIdRef.current) {
            window.cancelAnimationFrame(rafIdRef.current);
            rafIdRef.current = 0;
        }
        lastTimeRef.current = 0;
    }, []);

    const startSpringLoop = useCallback(() => {
        if (rafIdRef.current || isReducedMotion()) {
            return;
        }

        const step = (now: number) => {
            const dt = lastTimeRef.current
                ? Math.min(0.05, Math.max(0.001, (now - lastTimeRef.current) / 1000))
                : 1 / 60;
            lastTimeRef.current = now;

            const decay = Math.exp(-SPRING_GAMMA * dt);
            const angle = SPRING_OMEGA_D * dt;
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
                const slot = slots[index];
                if (slot.active) {
                    const elapsedMs = now - slot.startMs;
                    if (slot.phase === 0 && elapsedMs >= 0) {
                        springs[index].vy = -380;
                        springs[index].vRot = index % 2 === 0 ? -95 : 95;
                        setGlyphText(node, slot.firstDigit);
                        slot.phase = 1;
                    }
                    if (slot.phase === 1 && elapsedMs >= 95) {
                        setGlyphText(node, slot.secondDigit);
                        slot.phase = 2;
                    }
                    if (slot.phase === 2 && elapsedMs >= 200) {
                        setGlyphText(node, GLYPHS[index]);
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
                    Math.abs(spring.targetY - spring.y) < 0.06 &&
                    Math.abs(spring.vy) < 0.08 &&
                    Math.abs(spring.targetRot - spring.rot) < 0.03 &&
                    Math.abs(spring.vRot) < 0.05 &&
                    Math.abs(spring.targetScale - spring.scale) < 0.002 &&
                    Math.abs(spring.vScale) < 0.005;

                let nextTransform = '';
                if (settled) {
                    spring.y = spring.targetY;
                    spring.vy = 0;
                    spring.rot = spring.targetRot;
                    spring.vRot = 0;
                    spring.scale = spring.targetScale;
                    spring.vScale = 0;
                    if (spring.y !== 0 || spring.rot !== 0 || spring.scale !== 1) {
                        nextTransform = `translateY(${spring.y.toFixed(2)}px) rotate(${spring.rot.toFixed(2)}deg) scale(${spring.scale.toFixed(3)})`;
                    }
                } else {
                    moving = true;
                    nextTransform = `translateY(${spring.y.toFixed(2)}px) rotate(${spring.rot.toFixed(2)}deg) scale(${spring.scale.toFixed(3)})`;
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
                rafIdRef.current = window.requestAnimationFrame(step);
            } else {
                rafIdRef.current = 0;
                lastTimeRef.current = 0;
            }
        };

        rafIdRef.current = window.requestAnimationFrame(step);
    }, [unlockGlyphWidths]);

    useEffect(() => {
        const handleResize = () => {
            rectRef.current = null;
            resetScrambleGlyphs();
        };
        window.addEventListener('resize', handleResize, { passive: true });
        return () => {
            window.removeEventListener('resize', handleResize);
            stopSpringLoop();
            resetScrambleGlyphs();
            if (peekTimerRef.current !== null) {
                window.clearTimeout(peekTimerRef.current);
            }
        };
    }, [resetScrambleGlyphs, stopSpringLoop]);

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
                springs[index].targetRot = delta * 14 * influence;
            }
            startSpringLoop();
        },
        [startSpringLoop],
    );

    const handlePointerEnter = useCallback(
        (event: PointerEvent<HTMLButtonElement>) => {
            if (event.pointerType === 'touch' || isReducedMotion()) {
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
            if (event.pointerType === 'touch' || isReducedMotion()) {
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
            springs[index].targetRot = 0;
            springs[index].targetScale = 1;
        }
        startSpringLoop();
    }, [startSpringLoop]);

    const triggerBinaryRipple = useCallback(
        (originIndex: number) => {
            if (isReducedMotion()) {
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

    const showShieldPeek = useCallback(() => {
        setPeekVisible(true);
        window.requestAnimationFrame(() => {
            playShieldPeekBlink(shieldRef.current);
        });
        if (peekTimerRef.current !== null) {
            window.clearTimeout(peekTimerRef.current);
        }
        peekTimerRef.current = window.setTimeout(() => {
            peekTimerRef.current = null;
            setPeekVisible(false);
        }, 2800);
    }, []);

    const handleWordmarkClick = useCallback(
        (event: React.MouseEvent<HTMLButtonElement>) => {
            clickCountRef.current += 1;
            const count = clickCountRef.current;

            const rect = event.currentTarget.getBoundingClientRect();
            const ratio =
                rect.width > 0 && event.clientX > 0
                    ? Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
                    : 0.5;
            const originIndex = Math.round(ratio * (GLYPHS.length - 1));

            triggerBinaryRipple(originIndex);

            if (count === 3 || (count > 5 && count % 3 === 0)) {
                showShieldPeek();
            }
            if (count === 5 || (count > 5 && count % 5 === 0)) {
                setBinaryMode((prev) => !prev);
            }
        },
        [showShieldPeek, triggerBinaryRipple],
    );

    return (
        <div className={binaryMode ? 'footer-wordmark-stage footer-wordmark-stage--binary' : 'footer-wordmark-stage'}>
            <div
                className={peekVisible ? 'footer-peek footer-peek--visible' : 'footer-peek'}
                aria-live="polite"
            >
                {peekVisible ? (
                    <KeBenShieldStatic ref={shieldRef} size={52} mood="happy" className="footer-peek-shield" />
                ) : null}
                <span className="footer-peek-note font-tabular">{peekMessage}</span>
            </div>

            <div className="footer-wordmark-wrap" data-footer-wordmark>
                <button
                    ref={triggerRef}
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
                        {GLYPHS.map((char, index) => (
                            <span
                                key={index}
                                ref={(node) => {
                                    glyphRefs.current[index] = node;
                                }}
                                className={
                                    char === ' '
                                        ? 'footer-glyph footer-glyph--space'
                                        : 'footer-glyph'
                                }
                            >
                                {char === ' ' ? '\u00A0' : char}
                            </span>
                        ))}
                    </span>
                </button>
            </div>

            <p
                className={
                    binaryMode
                        ? 'footer-binary-echo footer-binary-echo--visible font-tabular'
                        : 'footer-binary-echo font-tabular'
                }
                aria-hidden={!binaryMode}
            >
                {binaryCaption}
            </p>
        </div>
    );
});
