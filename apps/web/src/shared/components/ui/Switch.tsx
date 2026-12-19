import { useState } from 'react';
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
            data-pressed={pressed ? 'true' : undefined}
            className={`toggle-switch toggle-switch--${tone}${checked ? ' is-checked' : ''}${className ? ` ${className}` : ''}`}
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
            <span className="toggle-switch-thumb" aria-hidden="true" />
        </button>
    );
}
