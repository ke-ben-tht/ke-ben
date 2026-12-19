import { useCallback, useEffect, useRef, useState } from 'react';
import './CopyButton.css';

export type CopyFeedbackState = 'idle' | 'copied' | 'error';
export type CopyErrorReason = 'unsupported' | 'failed';

class ClipboardCopyError extends Error {
    readonly reason: CopyErrorReason;

    constructor(reason: CopyErrorReason) {
        super(reason);
        this.reason = reason;
    }
}

export async function writeToClipboard(text: string): Promise<void> {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        try {
            await navigator.clipboard.writeText(text);
            return;
        } catch {
            if (typeof document === 'undefined' || typeof document.execCommand !== 'function') {
                throw new ClipboardCopyError('failed');
            }
        }
    }
    if (typeof document === 'undefined' || typeof document.execCommand !== 'function') {
        throw new ClipboardCopyError('unsupported');
    }
    const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const selection = document.getSelection();
    const ranges = selection
        ? Array.from({ length: selection.rangeCount }, (_, index) => selection.getRangeAt(index))
        : [];
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.style.cssText = `position:absolute;left:-9999px;top:${window.scrollY || document.documentElement.scrollTop}px;width:1px;height:1px;font-size:16px;border:0;padding:0;margin:0;`;
    document.body.appendChild(textarea);
    textarea.contentEditable = 'true';
    textarea.readOnly = false;
    const range = document.createRange();
    range.selectNodeContents(textarea);
    selection?.removeAllRanges();
    selection?.addRange(range);
    textarea.select();
    textarea.setSelectionRange(0, text.length);
    textarea.contentEditable = 'false';
    textarea.readOnly = true;
    let copied = false;
    try {
        copied = document.execCommand('copy');
    } catch {
        copied = false;
    }
    textarea.remove();
    if (selection) {
        selection.removeAllRanges();
        for (const savedRange of ranges) {
            selection.addRange(savedRange);
        }
    }
    active?.focus?.({ preventScroll: true });
    if (!copied) {
        throw new ClipboardCopyError('failed');
    }
}

export interface CopyButtonProps {
    value: string;
    label?: string;
    copiedLabel?: string;
    errorLabel?: string;
    ariaLabel?: string;
    copiedAriaLabel?: string;
    ariaDescribedBy?: string;
    variant?: 'outline' | 'plain' | 'tinted';
    size?: 'xs' | 'sm' | 'md';
    block?: boolean;
    disabled?: boolean;
    resetAfterMs?: number;
    className?: string;
    onCopied?: () => void;
    onCopyError?: (reason: CopyErrorReason) => void;
}

function CopyIcon({ state, size }: { state: CopyFeedbackState; size: number }) {
    return (
        <span className="copy-icon" data-state={state} aria-hidden="true">
            {state === 'copied' ? (
                <span key="copied" className="copy-icon-layer copy-icon-layer--enter">
                    <svg
                        width={size}
                        height={size}
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth={2}
                        strokeLinecap="round"
                        strokeLinejoin="round"
                    >
                        <path className="copy-check-path" d="M5 12.5 9.5 17 19 7.5" />
                    </svg>
                </span>
            ) : state === 'error' ? (
                <span key="error" className="copy-icon-layer copy-icon-layer--enter">
                    <svg
                        width={size}
                        height={size}
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth={2}
                        strokeLinecap="round"
                        strokeLinejoin="round"
                    >
                        <circle cx="12" cy="12" r="9" />
                        <path d="M12 8v5" />
                        <path d="M12 16.5h.01" />
                    </svg>
                </span>
            ) : (
                <span key="idle" className="copy-icon-layer">
                    <svg
                        width={size}
                        height={size}
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth={1.75}
                        strokeLinecap="round"
                        strokeLinejoin="round"
                    >
                        <rect x="9" y="9" width="12" height="12" rx="2.5" />
                        <path d="M5 15c-1.1 0-2-.9-2-2V5c0-1.1.9-2 2-2h8c1.1 0 2 .9 2 2" />
                    </svg>
                </span>
            )}
        </span>
    );
}

export function CopyButton({
    value,
    label = 'Sao chép',
    copiedLabel = 'Đã sao chép',
    errorLabel,
    ariaLabel,
    copiedAriaLabel,
    ariaDescribedBy,
    variant = 'outline',
    size = 'sm',
    block = false,
    disabled = false,
    resetAfterMs = 2000,
    className = '',
    onCopied,
    onCopyError,
}: CopyButtonProps) {
    const [state, setState] = useState<CopyFeedbackState>('idle');
    const timerRef = useRef<number | null>(null);
    const mountedRef = useRef(true);

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
            if (timerRef.current !== null) {
                window.clearTimeout(timerRef.current);
                timerRef.current = null;
            }
        };
    }, []);

    const scheduleReset = useCallback(() => {
        if (timerRef.current !== null) {
            window.clearTimeout(timerRef.current);
        }
        timerRef.current = window.setTimeout(() => {
            timerRef.current = null;
            if (mountedRef.current) {
                setState('idle');
            }
        }, resetAfterMs);
    }, [resetAfterMs]);

    const handleClick = async () => {
        if (disabled || !value) return;
        try {
            await writeToClipboard(value);
            if (!mountedRef.current) return;
            setState('copied');
            onCopied?.();
            scheduleReset();
        } catch (error) {
            if (!mountedRef.current) return;
            const reason: CopyErrorReason =
                error instanceof ClipboardCopyError ? error.reason : 'failed';
            setState('error');
            onCopyError?.(reason);
            scheduleReset();
        }
    };

    const currentLabel =
        state === 'copied'
            ? copiedLabel
            : state === 'error'
                ? (errorLabel ?? label)
                : label;
    const resolvedAriaLabel = state === 'copied' ? (copiedAriaLabel ?? ariaLabel) : ariaLabel;
    const iconSize = size === 'xs' ? 13 : size === 'sm' ? 15 : 16;
    const liveMessage =
        state === 'copied'
            ? copiedAriaLabel && copiedAriaLabel !== currentLabel
                ? copiedAriaLabel
                : `${copiedLabel} vào bộ nhớ tạm`
            : state === 'error'
                ? errorLabel && errorLabel !== currentLabel
                    ? errorLabel
                    : 'Không sao chép được'
                : '';

    return (
        <>
            <button
                type="button"
                className={`copy-btn copy-btn--${variant} copy-btn--${size}${block ? ' copy-btn--block' : ''}${state === 'copied' ? ' is-copied' : ''}${state === 'error' ? ' is-error' : ''}${className ? ` ${className}` : ''}`}
                disabled={disabled || !value}
                aria-label={resolvedAriaLabel}
                aria-describedby={ariaDescribedBy}
                onClick={() => void handleClick()}
            >
                <CopyIcon state={state} size={iconSize} />
                <span
                    className="copy-label"
                    data-label-idle={label}
                    data-label-copied={copiedLabel}
                >
                    <span className="copy-word">{currentLabel}</span>
                </span>
            </button>
            <span className="sr-only" aria-live="polite" aria-atomic="true">
                {liveMessage}
            </span>
        </>
    );
}
