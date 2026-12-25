import { memo, useEffect, useRef } from 'react';
import {
    SHIELD_CLOSED_EYES_PATH,
    SHIELD_ONE_EYE_PATH,
    SHIELD_OUTLINE_PATH,
    shieldMouthPath,
} from './KeBenShield';
import { isMotionAllowed, usePrefersReducedMotion } from '../motion';
import type { WHO5AnalysisTone } from '../types/api';
import './SpeakingShield.css';

interface ShieldTonePose {
    baseTilt: number;
    baseY: number;
    mouthCurve: number;
    mouthWidth: number;
    eyeX: number;
    eyeY: number;
}

const TONE_POSES: Record<WHO5AnalysisTone, ShieldTonePose> = {
    positive: {
        baseTilt: 3.4,
        baseY: -6,
        mouthCurve: 0.72,
        mouthWidth: 0.96,
        eyeX: 16,
        eyeY: -6,
    },
    balanced: {
        baseTilt: 1.4,
        baseY: -1,
        mouthCurve: 0.36,
        mouthWidth: 0.9,
        eyeX: 14,
        eyeY: 0,
    },
    supportive: {
        baseTilt: -2.4,
        baseY: 5,
        mouthCurve: 0.16,
        mouthWidth: 0.86,
        eyeX: 14,
        eyeY: 4,
    },
};

function formatCoord(value: number): string {
    return (Math.round(value * 10) / 10).toFixed(1);
}

function buildSpeakingMouthPath(aperture: number, curve: number, widthScale: number): string {
    if (aperture < 0.06) {
        return shieldMouthPath(curve, widthScale);
    }
    const halfWidth = 114 * widthScale * (0.86 + 0.14 * (1 - aperture * 0.45));
    const leftX = 512 - halfWidth;
    const rightX = 512 + halfWidth;
    const baseY = 640 - 16 * curve;
    const upperControlY = baseY - 12 * aperture - 14 * Math.max(0, curve);
    const lowerControlY = baseY + 62 * aperture + 36 * Math.max(0, curve);
    return (
        `M${formatCoord(leftX)} ${formatCoord(baseY)} ` +
        `Q512 ${formatCoord(upperControlY)} ${formatCoord(rightX)} ${formatCoord(baseY)} ` +
        `Q512 ${formatCoord(lowerControlY)} ${formatCoord(leftX)} ${formatCoord(baseY)} Z`
    );
}

export interface SpeakingShieldProps {
    tone: WHO5AnalysisTone;
    speaking: boolean;
    size?: number;
    className?: string;
}

export const SpeakingShield = memo(function SpeakingShield({
    tone,
    speaking,
    size = 90,
    className = '',
}: SpeakingShieldProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const bodyRef = useRef<SVGGElement>(null);
    const eyesMoveRef = useRef<SVGGElement>(null);
    const eyesOpenRef = useRef<SVGGElement>(null);
    const eyesClosedRef = useRef<SVGGElement>(null);
    const mouthRef = useRef<SVGPathElement>(null);

    const pose = TONE_POSES[tone] ?? TONE_POSES.balanced;
    const staticPose = usePrefersReducedMotion() || !isMotionAllowed() ? pose : null;
    const targetRef = useRef({ pose, speaking });
    targetRef.current = { pose, speaking };

    useEffect(() => {
        const initialPose = targetRef.current.pose;
        let lastMouthD = '';
        let lastMouthOpen: boolean | null = null;
        let lastBlink = -1;

        const applyFrame = (
            bodyY: number,
            bodyTilt: number,
            scaleX: number,
            scaleY: number,
            eyeX: number,
            eyeY: number,
            blink: number,
            mouthD: string,
            mouthOpen: boolean,
        ) => {
            if (bodyRef.current) {
                bodyRef.current.style.transform =
                    `translate3d(0, ${bodyY.toFixed(2)}px, 0) ` +
                    `rotate(${bodyTilt.toFixed(2)}deg) ` +
                    `scale(${scaleX.toFixed(4)}, ${scaleY.toFixed(4)})`;
            }
            if (eyesMoveRef.current) {
                eyesMoveRef.current.style.transform = `translate3d(${eyeX.toFixed(1)}px, ${eyeY.toFixed(1)}px, 0)`;
            }
            if (blink !== lastBlink) {
                lastBlink = blink;
                if (eyesOpenRef.current) {
                    eyesOpenRef.current.style.opacity = String(1 - blink);
                    eyesOpenRef.current.style.transform = `scaleY(${(1 - blink * 0.85).toFixed(3)})`;
                }
                if (eyesClosedRef.current) {
                    eyesClosedRef.current.style.opacity = String(blink);
                }
            }
            if (mouthRef.current) {
                if (mouthD !== lastMouthD) {
                    lastMouthD = mouthD;
                    mouthRef.current.setAttribute('d', mouthD);
                }
                if (mouthOpen !== lastMouthOpen) {
                    lastMouthOpen = mouthOpen;
                    mouthRef.current.setAttribute(
                        'fill',
                        mouthOpen ? 'color-mix(in srgb, currentColor 16%, transparent)' : 'none',
                    );
                }
            }
        };

        if (staticPose) {
            applyFrame(
                initialPose.baseY,
                initialPose.baseTilt,
                1,
                1,
                initialPose.eyeX,
                initialPose.eyeY,
                0,
                shieldMouthPath(initialPose.mouthCurve, initialPose.mouthWidth),
                false,
            );
            return;
        }

        let rafId = 0;
        let isVisible = true;
        let lastTime = 0;
        let elapsed = 0;
        let speakClock = 0;
        let aperture = 0;
        let currentTilt = initialPose.baseTilt;
        let currentY = initialPose.baseY;
        let currentCurve = initialPose.mouthCurve;
        let currentWidth = initialPose.mouthWidth;
        let currentEyeX = initialPose.eyeX;
        let currentEyeY = initialPose.eyeY;
        let nextBlinkAt = 2.4;
        let blinkElapsed = -1;

        const tick = (now: number) => {
            rafId = 0;
            if (document.hidden || !isVisible) {
                lastTime = 0;
                return;
            }
            const dt = lastTime ? Math.min(0.05, Math.max(0.001, (now - lastTime) / 1000)) : 0.016;
            lastTime = now;
            elapsed += dt;

            const pose = targetRef.current.pose;
            const isSpeaking = targetRef.current.speaking;
            const smooth = 1 - Math.exp(-dt / 0.24);

            currentTilt += (pose.baseTilt - currentTilt) * smooth;
            currentY += (pose.baseY - currentY) * smooth;
            currentCurve += (pose.mouthCurve - currentCurve) * smooth;
            currentWidth += (pose.mouthWidth - currentWidth) * smooth;
            currentEyeX += (pose.eyeX - currentEyeX) * smooth;
            currentEyeY += (pose.eyeY - currentEyeY) * smooth;

            if (isSpeaking) {
                speakClock += dt;
                const syllable =
                    0.5 +
                    0.5 *
                        Math.sin(
                            speakClock * 13.4 + 1.45 * Math.sin(speakClock * 4.7),
                        );
                const cadence = Math.max(
                    0.18,
                    0.62 + 0.38 * Math.sin(speakClock * 2.9 + 0.5),
                );
                const targetAperture = Math.min(1, syllable * cadence * 0.96);
                aperture += (targetAperture - aperture) * (1 - Math.exp(-dt / 0.055));
            } else {
                aperture += (0 - aperture) * (1 - Math.exp(-dt / 0.14));
            }

            if (blinkElapsed < 0 && elapsed >= nextBlinkAt) {
                blinkElapsed = 0;
                nextBlinkAt = elapsed + 3.2 + ((Math.sin(elapsed * 7.3) + 1) * 1.1);
            }
            let blinkAmount = 0;
            if (blinkElapsed >= 0) {
                blinkElapsed += dt;
                if (blinkElapsed < 0.07) {
                    blinkAmount = blinkElapsed / 0.07;
                } else if (blinkElapsed < 0.12) {
                    blinkAmount = 1;
                } else if (blinkElapsed < 0.2) {
                    blinkAmount = 1 - (blinkElapsed - 0.12) / 0.08;
                } else {
                    blinkElapsed = -1;
                    blinkAmount = 0;
                }
            }

            const breathWave = Math.sin(elapsed * 1.85);
            const speakNod = isSpeaking ? Math.sin(speakClock * 5.2) * 3.8 : 0;
            const speakTilt = isSpeaking ? Math.sin(speakClock * 3.1) * 1.6 : breathWave * 0.65;
            const bodyY = currentY + breathWave * 4.2 + speakNod;
            const bodyTilt = currentTilt + speakTilt;
            const scaleY = 1 + breathWave * 0.012 + (isSpeaking ? aperture * 0.016 : 0);
            const scaleX = 1 - breathWave * 0.006 - (isSpeaking ? aperture * 0.008 : 0);

            const mouthPath = buildSpeakingMouthPath(aperture, currentCurve, currentWidth);
            applyFrame(
                bodyY,
                bodyTilt,
                scaleX,
                scaleY,
                currentEyeX,
                currentEyeY + (isSpeaking ? -aperture * 4 : 0),
                blinkAmount,
                mouthPath,
                aperture >= 0.08,
            );

            if (!document.hidden && isVisible) {
                rafId = window.requestAnimationFrame(tick);
            }
        };

        const pause = () => {
            if (rafId) {
                window.cancelAnimationFrame(rafId);
                rafId = 0;
            }
            lastTime = 0;
        };

        const wake = () => {
            if (!rafId && !document.hidden && isVisible) {
                lastTime = 0;
                rafId = window.requestAnimationFrame(tick);
            }
        };

        const handleVisibilityChange = () => {
            if (document.hidden) {
                pause();
                return;
            }
            wake();
        };

        const container = containerRef.current;
        const intersectionObserver =
            container && typeof IntersectionObserver !== 'undefined'
                ? new IntersectionObserver((entries) => {
                      const nextVisible = entries.some((entry) => entry.isIntersecting);
                      if (nextVisible === isVisible) {
                          return;
                      }
                      isVisible = nextVisible;
                      if (!isVisible) {
                          pause();
                          return;
                      }
                      wake();
                  })
                : null;
        if (container) {
            intersectionObserver?.observe(container);
        }

        document.addEventListener('visibilitychange', handleVisibilityChange);
        wake();

        return () => {
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            intersectionObserver?.disconnect();
            pause();
        };
    }, [staticPose]);

    return (
        <div
            ref={containerRef}
            className={`speaking-shield speaking-shield--${tone}${speaking ? ' is-speaking' : ''} ${className}`.trim()}
            style={{ width: size, height: size }}
            aria-hidden="true"
        >
            <svg
                className="speaking-shield-svg"
                viewBox="0 0 1024 1024"
                width={size}
                height={size}
                fill="none"
                xmlns="http://www.w3.org/2000/svg"
                focusable="false"
            >
                <g transform="translate(512 520)">
                    <g ref={bodyRef}>
                        <g transform="translate(-512 -520)">
                            <path
                                d={SHIELD_OUTLINE_PATH}
                                stroke="currentColor"
                                strokeWidth="40"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                            />
                            <g ref={eyesMoveRef}>
                                <g transform="translate(512 466)">
                                    <g ref={eyesOpenRef}>
                                        <g transform="translate(-512 -466)">
                                            <rect
                                                x="369"
                                                y="398"
                                                width="86"
                                                height="136"
                                                rx="43"
                                                stroke="currentColor"
                                                strokeWidth="38"
                                                strokeLinecap="round"
                                                strokeLinejoin="round"
                                            />
                                            <path
                                                d={SHIELD_ONE_EYE_PATH}
                                                stroke="currentColor"
                                                strokeWidth="38"
                                                strokeLinecap="round"
                                                strokeLinejoin="round"
                                            />
                                        </g>
                                    </g>
                                    <g ref={eyesClosedRef} style={{ opacity: 0 }}>
                                        <g transform="translate(-512 -466)">
                                            <path
                                                d={SHIELD_CLOSED_EYES_PATH}
                                                stroke="currentColor"
                                                strokeWidth="38"
                                                strokeLinecap="round"
                                                strokeLinejoin="round"
                                            />
                                        </g>
                                    </g>
                                </g>
                            </g>
                            <path
                                ref={mouthRef}
                                d={shieldMouthPath(pose.mouthCurve, pose.mouthWidth)}
                                stroke="currentColor"
                                strokeWidth="38"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                            />
                        </g>
                    </g>
                </g>
            </svg>
        </div>
    );
});
