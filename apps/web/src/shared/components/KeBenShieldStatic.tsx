import { forwardRef, memo, type MouseEventHandler } from 'react';

export const SHIELD_OUTLINE_PATH =
    'M512 188 Q581 293 650 286 Q730 293 799 234 C799 339 793 417 776 496 C742 653 615 771 512 850 C409 771 282 653 248 496 C231 417 225 339 225 234 Q294 293 374 286 Q443 293 512 188 Z';
export const SHIELD_ONE_EYE_PATH = 'M567 431 L608 398 L608 534';
export const SHIELD_CLOSED_EYES_PATH = 'M368 462 Q412 498 456 462 M568 462 Q612 498 656 462';
export const SHIELD_SMILE_PATH = 'M394 609 Q512 727 630 609';
export const SHIELD_CALM_PATH = 'M408 635 Q512 669 616 635';
export const SHIELD_SAD_PATH = 'M394 679 Q512 561 630 679';

const mouthPaths = {
    happy: SHIELD_SMILE_PATH,
    calm: SHIELD_CALM_PATH,
    sad: SHIELD_SAD_PATH,
};

export type ShieldMood = keyof typeof mouthPaths;

function formatMouthCoord(value: number): string {
    const rounded = Math.round(value * 10) / 10;
    return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
}

export function shieldMouthPath(curve: number, widthScale = 1): string {
    const halfWidth = 118 * widthScale;
    const leftX = 512 - halfWidth;
    const rightX = 512 + halfWidth;
    const edgeY = 644 - 35 * curve;
    const controlY = 644 + 83 * curve;
    return `M${formatMouthCoord(leftX)} ${formatMouthCoord(edgeY)} Q512 ${formatMouthCoord(controlY)} ${formatMouthCoord(rightX)} ${formatMouthCoord(edgeY)}`;
}

export function mouthPathForBaseMood(mood: ShieldMood): string {
    return mouthPaths[mood];
}

export interface KeBenShieldArtworkProps {
    size?: number;
    mood?: ShieldMood;
    className?: string;
    onClick?: () => void;
    onMouseDown?: MouseEventHandler<HTMLDivElement>;
}

export const KeBenShieldStatic = memo(
    forwardRef<HTMLDivElement, KeBenShieldArtworkProps>(
        function KeBenShieldStatic(
            { size = 116, mood = 'happy', className, onClick, onMouseDown },
            ref,
        ) {
            return (
                <div
                    ref={ref}
                    className={className ? `shield-artwork ${className}` : 'shield-artwork'}
                    data-shield-base-mood={mood}
                    style={{ width: size, height: size }}
                    onClick={onClick}
                    onMouseDown={onMouseDown}
                    aria-hidden="true"
                >
                    <svg
                        className="shield-artwork-svg"
                        viewBox="0 0 1024 1024"
                        width={size}
                        height={size}
                        fill="none"
                        xmlns="http://www.w3.org/2000/svg"
                        focusable="false"
                    >
                        <g transform="translate(512 520)">
                            <g data-shield-body>
                                <g transform="translate(-512 -520)">
                                    <path
                                        d={SHIELD_OUTLINE_PATH}
                                        stroke="currentColor"
                                        strokeWidth="40"
                                        strokeLinecap="round"
                                        strokeLinejoin="round"
                                    />
                                    <g data-shield-eyes-move>
                                        <g transform="translate(512 466)">
                                            <g data-shield-eyes-blink>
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
                                            <g data-shield-eyes-closed style={{ opacity: 0 }}>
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
                                    <g data-shield-smile-move>
                                        <g transform="translate(512 652)">
                                            <g data-shield-smile-scale>
                                                <g transform="translate(-512 -652)">
                                                    <path
                                                        data-shield-mouth
                                                        d={mouthPaths[mood]}
                                                        stroke="currentColor"
                                                        strokeWidth="38"
                                                        strokeLinecap="round"
                                                        strokeLinejoin="round"
                                                    />
                                                </g>
                                            </g>
                                        </g>
                                    </g>
                                </g>
                            </g>
                        </g>
                    </svg>
                </div>
            );
        },
    ),
);
