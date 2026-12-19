import { useEffect, useLayoutEffect, useRef, type KeyboardEvent, type ReactNode } from 'react';
import { usePrefersReducedMotion } from '../../motion';
import { useSlidingIndicator } from './useSlidingIndicator';
import './SegmentedControl.css';

export interface SegmentOption<T extends string = string> {
    value: T;
    label: string;
    accessory?: ReactNode;
    disabled?: boolean;
}

export interface SegmentedControlProps<T extends string = string> {
    options: ReadonlyArray<SegmentOption<T>>;
    value: T;
    onValueChange: (value: T) => void;
    label?: string;
    mode?: 'group' | 'tabs';
    fullWidth?: boolean;
    size?: 'sm' | 'md';
    className?: string;
}

export function SegmentedControl<T extends string = string>({
    options,
    value,
    onValueChange,
    label,
    mode = 'group',
    fullWidth = false,
    size = 'sm',
    className = '',
}: SegmentedControlProps<T>) {
    const reduceMotion = usePrefersReducedMotion();
    const trackRef = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    const buttonRefs = useRef<Array<HTMLButtonElement | null>>([]);
    const hasMountedRef = useRef(false);
    const optionsSignature = options
        .map((option) => {
            const accessoryKey =
                typeof option.accessory === 'string' || typeof option.accessory === 'number'
                    ? String(option.accessory)
                    : option.accessory
                      ? 'node'
                      : '';
            return `${option.value}\u0000${option.label}\u0000${option.disabled ? '1' : '0'}\u0000${accessoryKey}`;
        })
        .join('\u0001');
    const indicator = useSlidingIndicator(contentRef, value, optionsSignature);

    useLayoutEffect(() => {
        const trackNode = trackRef.current;
        const contentNode = contentRef.current;
        if (!trackNode) return;
        const updateEdgeFades = () => {
            const remaining = trackNode.scrollWidth - trackNode.clientWidth - trackNode.scrollLeft;
            trackNode.toggleAttribute('data-fade-start', trackNode.scrollLeft > 1);
            trackNode.toggleAttribute('data-fade-end', remaining > 1);
        };
        updateEdgeFades();
        trackNode.addEventListener('scroll', updateEdgeFades, { passive: true });
        const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(updateEdgeFades);
        observer?.observe(trackNode);
        if (contentNode) {
            observer?.observe(contentNode);
        }
        return () => {
            trackNode.removeEventListener('scroll', updateEdgeFades);
            observer?.disconnect();
        };
    }, [optionsSignature]);

    useEffect(() => {
        const trackNode = trackRef.current;
        if (!trackNode) return;
        const activeSelector = mode === 'tabs' ? '[aria-selected="true"]' : '[aria-pressed="true"]';
        const activeButton = trackNode.querySelector<HTMLElement>(activeSelector);
        if (!activeButton) return;
        if (!hasMountedRef.current) {
            hasMountedRef.current = true;
            return;
        }
        if (typeof activeButton.scrollIntoView === 'function') {
            activeButton.scrollIntoView({
                block: 'nearest',
                inline: 'nearest',
                behavior: reduceMotion ? 'auto' : 'smooth',
            });
        }
    }, [mode, reduceMotion, value]);

    const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>, currentIndex: number) => {
        const count = options.length;
        if (count === 0) return;
        let nextIndex = -1;
        let step = 0;
        if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
            nextIndex = (currentIndex + 1) % count;
            step = 1;
        } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
            nextIndex = (currentIndex - 1 + count) % count;
            step = -1;
        } else if (event.key === 'Home') {
            nextIndex = 0;
            step = 1;
        } else if (event.key === 'End') {
            nextIndex = count - 1;
            step = -1;
        }
        if (nextIndex === -1) return;
        event.preventDefault();
        let targetIndex = -1;
        for (let offset = 0; offset < count; offset += 1) {
            const candidateIndex = (nextIndex + offset * step + count) % count;
            const candidate = options[candidateIndex];
            if (candidate && !candidate.disabled) {
                targetIndex = candidateIndex;
                break;
            }
        }
        if (targetIndex === -1) return;
        onValueChange(options[targetIndex].value);
        buttonRefs.current[targetIndex]?.focus();
    };

    const isTabs = mode === 'tabs';

    return (
        <div
            className={`segmented-control segmented-control--${size}${fullWidth ? ' segmented-control--full' : ''}${className ? ` ${className}` : ''}`}
            role={isTabs ? 'tablist' : 'group'}
            aria-label={label}
        >
            <div ref={trackRef} className="segmented-control-track" role={isTabs ? 'presentation' : undefined}>
                <div ref={contentRef} className="segmented-control-content" role={isTabs ? 'presentation' : undefined}>
                    <span
                        className="sliding-indicator segmented-control-indicator"
                        style={indicator.style}
                        data-ready={indicator.ready ? 'true' : undefined}
                        data-animated={indicator.animated ? 'true' : undefined}
                        aria-hidden="true"
                    />
                    {options.map((option, index) => {
                        const isSelected = option.value === value;
                        return (
                            <button
                                key={option.value}
                                ref={(element) => {
                                    buttonRefs.current[index] = element;
                                }}
                                type="button"
                                role={isTabs ? 'tab' : undefined}
                                aria-selected={isTabs ? isSelected : undefined}
                                aria-pressed={isTabs ? undefined : isSelected}
                                tabIndex={isTabs ? (isSelected ? 0 : -1) : 0}
                                disabled={option.disabled}
                                data-indicator-key={option.value}
                                className={`segmented-control-btn${isSelected ? ' is-selected' : ''}`}
                                onClick={() => onValueChange(option.value)}
                                onKeyDown={(event) => handleKeyDown(event, index)}
                            >
                                <span className="segmented-control-label">
                                    <span>{option.label}</span>
                                    {option.accessory ? (
                                        <span className="segmented-control-accessory">{option.accessory}</span>
                                    ) : null}
                                </span>
                            </button>
                        );
                    })}
                </div>
            </div>
        </div>
    );
}
