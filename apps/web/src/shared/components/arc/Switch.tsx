import { useState } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import { motionTokens } from './motionTokens';
import './Switch.css';

export interface SwitchProps {
    checked: boolean;
    onCheckedChange: (checked: boolean) => void;
    disabled?: boolean;
    tone?: 'green' | 'accent' | 'red';
    id?: string;
    ariaLabel?: string;
    ariaLabelledBy?: string;
    ariaDescribedBy?: string;
    className?: string;
}

const THUMB_TRAVEL_PX = 20;

export function Switch({
    checked,
    onCheckedChange,
    disabled = false,
    tone = 'green',
    id,
    ariaLabel,
    ariaLabelledBy,
    ariaDescribedBy,
    className = '',
}: SwitchProps) {
    const reduceMotion = Boolean(useReducedMotion());
    const [pressed, setPressed] = useState(false);

    return (
        <button
            id={id}
            type="button"
            role="switch"
            aria-checked={checked}
            aria-label={ariaLabel}
            aria-labelledby={ariaLabelledBy}
            aria-describedby={ariaDescribedBy}
            disabled={disabled}
            className={`arc-switch arc-switch--${tone}${checked ? ' is-checked' : ''}${className ? ` ${className}` : ''}`}
            onPointerDown={() => {
                if (!disabled) setPressed(true);
            }}
            onPointerUp={() => setPressed(false)}
            onPointerLeave={() => setPressed(false)}
            onPointerCancel={() => setPressed(false)}
            onBlur={() => setPressed(false)}
            onClick={() => {
                if (!disabled) {
                    onCheckedChange(!checked);
                }
            }}
        >
            <motion.span
                className="arc-switch-thumb"
                aria-hidden="true"
                initial={false}
                animate={{
                    x: checked ? THUMB_TRAVEL_PX : 0,
                    scaleX: pressed && !reduceMotion ? 1.18 : 1,
                }}
                transition={reduceMotion ? { duration: 0 } : motionTokens.spring.smooth}
                style={{
                    transformOrigin: checked ? 'right center' : 'left center',
                }}
            />
        </button>
    );
}
