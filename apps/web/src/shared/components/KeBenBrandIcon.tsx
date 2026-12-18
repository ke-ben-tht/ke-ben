import type { SVGProps } from 'react';
import { SHIELD_ONE_EYE_PATH, SHIELD_OUTLINE_PATH, SHIELD_SMILE_PATH } from './KeBenShieldStatic';

interface KeBenBrandIconProps extends SVGProps<SVGSVGElement> {
    size?: number;
}

export function KeBenBrandIcon({ size = 24, strokeWidth, ...props }: KeBenBrandIconProps) {
    return (
        <svg
            xmlns="http://www.w3.org/2000/svg"
            viewBox="170 150 684 736"
            width={size}
            height={size}
            fill="none"
            stroke="currentColor"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
            focusable="false"
            {...props}
        >
            <path d={SHIELD_OUTLINE_PATH} strokeWidth={strokeWidth ?? 44} />
            <g strokeWidth={strokeWidth ?? 42}>
                <rect x="369" y="398" width="86" height="136" rx="43" />
                <path d={SHIELD_ONE_EYE_PATH} />
                <path d={SHIELD_SMILE_PATH} />
            </g>
        </svg>
    );
}

interface KeBenBrandMarkProps {
    size?: number;
    className?: string;
}

export function KeBenBrandMark({ size = 32, className }: KeBenBrandMarkProps) {
    return (
        <span
            className={className ? `brand-seal ${className}` : 'brand-seal'}
            aria-hidden="true"
            style={{ width: size, height: size }}
        >
            <img
                src="/brand-light.png"
                alt=""
                width={size}
                height={size}
                decoding="async"
                className="brand-seal-img brand-seal-img--light"
            />
            <img
                src="/brand-tinted.png"
                alt=""
                width={size}
                height={size}
                decoding="async"
                className="brand-seal-img brand-seal-img--tinted"
            />
        </span>
    );
}
