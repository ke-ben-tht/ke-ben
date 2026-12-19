import { useEffect, useRef } from 'react';
import {
    SHIELD_CLOSED_EYES_PATH,
    SHIELD_ONE_EYE_PATH,
    SHIELD_OUTLINE_PATH,
    SHIELD_SMILE_PATH,
} from './KeBenShield';
import './KeBenShieldRunning.css';

export interface KeBenShieldRunningProps {
    size?: number;
    className?: string;
}

function RunningLeg({ far = false }: { far?: boolean }) {
    return (
        <g
            className={far ? 'shield-runner-far' : undefined}
            transform={far ? 'translate(534 575)' : 'translate(481 575)'}
        >
            <g className="shield-runner-hip">
                <path d="M0 0 V168" />
                <g transform="translate(0 168)">
                    <g className="shield-runner-knee">
                        <path d="M0 0 V168" />
                        <g transform="translate(0 168)">
                            <g className="shield-runner-foot">
                                <path d="M0 0 Q22 -4 58 4" strokeWidth="50" />
                            </g>
                        </g>
                    </g>
                </g>
            </g>
        </g>
    );
}

export function KeBenShieldRunning({ size = 120, className }: KeBenShieldRunningProps) {
    const runnerRef = useRef<HTMLDivElement | null>(null);

    useEffect(() => {
        const runner = runnerRef.current;
        if (!runner) {
            return;
        }
        let isIntersecting = true;
        const syncPaused = () => {
            runner.classList.toggle('shield-runner--paused', document.hidden || !isIntersecting);
        };
        const observer =
            typeof IntersectionObserver !== 'undefined'
                ? new IntersectionObserver((entries) => {
                    isIntersecting = entries.some((entry) => entry.isIntersecting);
                    syncPaused();
                })
                : null;
        observer?.observe(runner);
        document.addEventListener('visibilitychange', syncPaused);
        syncPaused();
        return () => {
            observer?.disconnect();
            document.removeEventListener('visibilitychange', syncPaused);
            runner.classList.remove('shield-runner--paused');
        };
    }, []);

    return (
        <div
            ref={runnerRef}
            className={className ? `shield-runner ${className}` : 'shield-runner'}
            style={{ width: size, height: size }}
            aria-hidden="true"
        >
            <svg
                viewBox="0 0 1024 1024"
                width={size}
                height={size}
                fill="none"
                stroke="currentColor"
                strokeWidth="36"
                strokeLinecap="round"
                strokeLinejoin="round"
                focusable="false"
            >
                <ellipse
                    className="shield-runner-shadow"
                    cx="512"
                    cy="925"
                    rx="200"
                    ry="24"
                    stroke="none"
                    fill="currentColor"
                />
                <path className="shield-runner-wind" d="M145 224 H234 M80 286 H193" strokeWidth="24" />
                <g className="shield-runner-body">
                    <RunningLeg far />
                    <RunningLeg />
                    <g transform="translate(724 410)" className="shield-runner-far">
                        <g className="shield-runner-arm-right">
                            <path d="M0 0 Q42 86 98 103 Q156 70 166 -11" />
                            <circle cx="166" cy="-11" r="10" fill="currentColor" />
                        </g>
                    </g>
                    <g transform="translate(301 393)">
                        <g className="shield-runner-arm-left">
                            <path d="M68 0 Q-84 32 -115 103 Q-94 155 -18 169" />
                            <circle cx="-18" cy="169" r="10" fill="currentColor" />
                        </g>
                    </g>
                    <g className="shield-runner-shell">
                        <g transform="translate(540 386) scale(0.78) translate(-512 -520)">
                            <path d={SHIELD_OUTLINE_PATH} style={{ fill: 'var(--bg-canvas)' }} strokeWidth="44" />
                            <g transform="translate(38 -12)" strokeWidth="42">
                                <g className="shield-runner-eyes-open">
                                    <rect x="369" y="398" width="86" height="136" rx="43" />
                                    <path d={SHIELD_ONE_EYE_PATH} />
                                </g>
                                <path className="shield-runner-eyes-closed" d={SHIELD_CLOSED_EYES_PATH} />
                                <path d={SHIELD_SMILE_PATH} transform="translate(-14 0)" />
                            </g>
                        </g>
                    </g>
                </g>
            </svg>
        </div>
    );
}
