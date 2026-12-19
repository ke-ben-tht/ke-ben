import { useCallback, useEffect, useRef, useState } from 'react';
import { SHIELD_OUTLINE_PATH, SHIELD_SMILE_PATH } from './KeBenShield';
import './ShieldHighFive.css';

const PAPER_COLORS = ['#238bff', '#ff454e', '#9658ff', '#ffbd0b'];
const PAPER_COUNT_DESKTOP = 72;
const PAPER_COUNT_MOBILE = 48;
const FLIGHT_DURATION_MS = 1900;
const PARTICLE_STRIDE = 8;
const MAX_CONFETTI_CANVAS_PIXELS = 1_500_000;
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';

interface BurstOrigin {
    x: number;
    y: number;
}

function ConfettiCanvas({ origin, onDone }: { origin: BurstOrigin; onDone: () => void }) {
    const canvasRef = useRef<HTMLCanvasElement | null>(null);
    const onDoneRef = useRef(onDone);
    onDoneRef.current = onDone;

    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        const context = canvas.getContext('2d');
        if (!context) {
            const fallbackTimer = window.setTimeout(() => onDoneRef.current(), FLIGHT_DURATION_MS);
            return () => window.clearTimeout(fallbackTimer);
        }

        const reducedMotionQuery =
            typeof window.matchMedia === 'function' ? window.matchMedia(REDUCED_MOTION_QUERY) : null;
        if (document.hidden || reducedMotionQuery?.matches) {
            onDoneRef.current();
            return;
        }

        const viewportWidth = Math.max(1, window.innerWidth || 1);
        const viewportHeight = Math.max(1, window.innerHeight || 1);
        const baseDpr = Math.min(window.devicePixelRatio || 1, 2);
        const budgetDpr = Math.sqrt(MAX_CONFETTI_CANVAS_PIXELS / Math.max(1, viewportWidth * viewportHeight));
        const dpr = Math.max(0.75, Math.min(baseDpr, budgetDpr));
        canvas.width = Math.max(1, Math.round(viewportWidth * dpr));
        canvas.height = Math.max(1, Math.round(viewportHeight * dpr));

        const count = viewportWidth <= 520 ? PAPER_COUNT_MOBILE : PAPER_COUNT_DESKTOP;
        const particles = new Float32Array(count * PARTICLE_STRIDE);

        for (let index = 0; index < count; index += 1) {
            const offset = index * PARTICLE_STRIDE;
            const targetX = (((index + Math.random()) / count) * 1.08 - 0.04) * viewportWidth;
            const lift = Math.random() * 1.12 - 0.1;
            const drop = (0.32 + Math.random() * 0.7) * viewportHeight;
            const spinRad = ((index % 2 ? -1 : 1) * (270 + Math.random() * 540) * Math.PI) / 180;
            const phaseRad = Math.random() * Math.PI * 2;
            const dragPower = 2.1 + (0.16 + Math.random() * 0.44) * 2.2;
            const height = index % 3 === 2 ? 8 : 13;

            particles[offset] = targetX - origin.x;
            particles[offset + 1] = origin.y * lift;
            particles[offset + 2] = drop;
            particles[offset + 3] = dragPower;
            particles[offset + 4] = spinRad;
            particles[offset + 5] = phaseRad;
            particles[offset + 6] = index % PAPER_COLORS.length;
            particles[offset + 7] = height;
        }

        let frameId = 0;
        let startTime = 0;
        let stopped = false;

        const finishEarly = () => {
            if (stopped) {
                return;
            }
            stopped = true;
            if (frameId !== 0) {
                window.cancelAnimationFrame(frameId);
                frameId = 0;
            }
            context.setTransform(1, 0, 0, 1, 0, 0);
            context.clearRect(0, 0, canvas.width, canvas.height);
            onDoneRef.current();
        };

        const handleVisibilityOrMotion = () => {
            if (document.hidden || reducedMotionQuery?.matches) {
                finishEarly();
            }
        };

        const renderFrame = (timestamp: number) => {
            frameId = 0;
            if (stopped || document.hidden || reducedMotionQuery?.matches) {
                finishEarly();
                return;
            }
            if (startTime === 0) startTime = timestamp;
            const elapsed = timestamp - startTime;
            const progress = Math.min(1, elapsed / FLIGHT_DURATION_MS);

            context.setTransform(dpr, 0, 0, dpr, 0, 0);
            context.clearRect(0, 0, viewportWidth, viewportHeight);

            const globalAlpha =
                progress < 0.04
                    ? progress / 0.04
                    : progress <= 0.25
                      ? 1
                      : Math.max(0, 1 - (progress - 0.25) / 0.75);
            context.globalAlpha = globalAlpha;

            for (let index = 0; index < count; index += 1) {
                const offset = index * PARTICLE_STRIDE;
                const deltaX = particles[offset];
                const peakLift = particles[offset + 1];
                const dropY = particles[offset + 2];
                const dragPower = particles[offset + 3];
                const spinRad = particles[offset + 4];
                const phaseRad = particles[offset + 5];
                const colorIndex = particles[offset + 6];
                const paperHeight = particles[offset + 7];

                const spreadEase = 1 - Math.pow(1 - progress, dragPower);
                const posX = origin.x + deltaX * spreadEase;

                let posY: number;
                if (progress < 0.21) {
                    const riseProgress = progress / 0.21;
                    const upEase = 1 - (1 - riseProgress) * (1 - riseProgress);
                    posY = origin.y - peakLift * upEase;
                } else {
                    const fallProgress = (progress - 0.21) / 0.79;
                    const downEase = fallProgress * fallProgress;
                    posY = origin.y - peakLift + (peakLift + dropY) * downEase;
                }

                const angle = spinRad * progress;
                const flutter = Math.cos(phaseRad + progress * Math.PI * 4);
                const scaleX = flutter >= 0 ? Math.max(0.18, flutter) : Math.min(-0.18, flutter);
                const cosAngle = Math.cos(angle);
                const sinAngle = Math.sin(angle);

                context.setTransform(
                    dpr * cosAngle * scaleX,
                    dpr * sinAngle * scaleX,
                    -dpr * sinAngle,
                    dpr * cosAngle,
                    dpr * posX,
                    dpr * posY,
                );
                context.fillStyle = PAPER_COLORS[colorIndex];
                context.fillRect(-3.5, -paperHeight * 0.5, 7, paperHeight);
            }

            if (progress < 1) {
                frameId = window.requestAnimationFrame(renderFrame);
            } else {
                stopped = true;
                onDoneRef.current();
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityOrMotion);
        reducedMotionQuery?.addEventListener?.('change', handleVisibilityOrMotion);
        frameId = window.requestAnimationFrame(renderFrame);
        return () => {
            stopped = true;
            if (frameId !== 0) window.cancelAnimationFrame(frameId);
            document.removeEventListener('visibilitychange', handleVisibilityOrMotion);
            reducedMotionQuery?.removeEventListener?.('change', handleVisibilityOrMotion);
            canvas.width = 0;
            canvas.height = 0;
        };
    }, [origin.x, origin.y]);

    return <canvas ref={canvasRef} className="shield-high-five-confetti" aria-hidden="true" />;
}

function ShieldCharacter({ right = false }: { right?: boolean }) {
    return (
        <g transform={right ? 'translate(480 281) scale(-1 1)' : 'translate(160 281)'}>
            <ellipse className="shield-high-five-shadow" cy="120" rx="72" ry="10" fill="currentColor" stroke="none" />
            <g className="shield-high-five-hop">
                <g transform="translate(-20 60)">
                    <path className="shield-high-five-kick" d="M0 0 Q-5 23 -6 53 Q-14 52 -24 54" />
                </g>
                <g transform="translate(20 60)">
                    <path className="shield-high-five-step" d="M0 0 Q5 23 6 53 Q14 52 24 54" />
                </g>
                <g transform="translate(-64 -9)">
                    <path className="shield-high-five-swing" d="M0 0 C-34 7 -47 30 -40 62" />
                </g>
                <g transform="translate(64 -9)">
                    <path className="shield-high-five-arm" d="M0 0 C48 -6 76 -40 76 -91" />
                </g>
                <g className="shield-high-five-lean">
                    <g transform="scale(.28) translate(-512 -520)" strokeWidth="40">
                        <path d={SHIELD_OUTLINE_PATH} fill="var(--bg-surface)" />
                        <g transform="translate(15 0)">
                            <g className="shield-high-five-ready" stroke="none" fill="currentColor">
                                <rect x="380" y="402" width="72" height="114" rx="36" />
                                <rect x="572" y="402" width="72" height="114" rx="36" />
                            </g>
                            <g className="shield-high-five-joy">
                                <path d="M367 478 Q416 402 465 478" />
                                <path d="M559 478 Q608 402 657 478" />
                            </g>
                            <path d={SHIELD_SMILE_PATH} transform="translate(51 36) scale(.9)" />
                        </g>
                    </g>
                </g>
            </g>
        </g>
    );
}

export function ShieldHighFive({ size = 200 }: { size?: number }) {
    const [burst, setBurst] = useState<BurstOrigin | null>(null);
    const clearBurst = useCallback(() => setBurst(null), []);

    return (
        <>
            <svg
                aria-hidden="true"
                focusable="false"
                className="shield-high-five"
                viewBox="0 0 640 440"
                width={size}
                height={(size * 440) / 640}
                fill="none"
                stroke="currentColor"
                strokeWidth="12"
                strokeLinecap="round"
                strokeLinejoin="round"
            >
                <ShieldCharacter />
                <ShieldCharacter right />
                <g transform="translate(320 125)">
                    <path
                        className="shield-high-five-rays"
                        d="M0 -40 V-71 M-27 -32 L-46 -54 M27 -32 L46 -54"
                        strokeWidth="10"
                        onAnimationStart={(event) => {
                            if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return;
                            const rect = event.currentTarget.getBoundingClientRect();
                            if (rect.width === 0 && rect.height === 0) return;
                            setBurst({
                                x: rect.left + rect.width * 0.5,
                                y: rect.bottom,
                            });
                        }}
                    />
                </g>
            </svg>
            {burst ? <ConfettiCanvas origin={burst} onDone={clearBurst} /> : null}
        </>
    );
}
