import { SHIELD_OUTLINE_PATH, SHIELD_RIGHT_EYE_PATH, SHIELD_SMILE_PATH } from './ShieldMascot';

interface RestingShieldIllustrationProps {
    size?: number;
    className?: string;
}

export function RestingShieldIllustration({ size = 80, className }: RestingShieldIllustrationProps) {
    return (
        <svg
            viewBox="0 0 120 120"
            width={size}
            height={size}
            fill="none"
            stroke="currentColor"
            strokeWidth="4.5"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
            focusable="false"
            className={className ? `resting-shield-svg ${className}` : 'resting-shield-svg'}
        >
            <g transform="translate(0 -7)">
                <g transform="translate(60 14) scale(.115) translate(-512 -188)" strokeWidth="39">
                    <path d={SHIELD_OUTLINE_PATH} />
                    <rect x="369" y="398" width="86" height="136" rx="43" />
                    <path d={SHIELD_RIGHT_EYE_PATH} />
                    <path d={SHIELD_SMILE_PATH} />
                </g>
            </g>
            <path d="M31 46 Q13 56 20 78 M89 46 Q107 56 100 78" />
            <circle cx="20" cy="78" r="3.6" fill="currentColor" stroke="none" />
            <circle cx="100" cy="78" r="3.6" fill="currentColor" stroke="none" />
            <path d="M9 82 H43 M77 82 H111" opacity=".38" />
            <path
                className="resting-shield-legs"
                d="M47 72 Q41 78 43 86 L47 103 L38 105 M73 72 Q79 78 77 86 L73 103 L82 105"
            />
        </svg>
    );
}
