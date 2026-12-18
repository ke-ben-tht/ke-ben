import { useCallback, useEffect, useRef, useState } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import { motionTokens } from './motionTokens';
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
    const area = document.createElement('textarea');
    area.value = text;
    area.style.cssText = `position:absolute;left:-9999px;top:${window.scrollY || document.documentElement.scrollTop}px;width:1px;height:1px;font-size:16px;border:0;padding:0;margin:0;`;
    document.body.appendChild(area);
    area.contentEditable = 'true';
    area.readOnly = false;
    const range = document.createRange();
    range.selectNodeContents(area);
    selection?.removeAllRanges();
    selection?.addRange(range);
    area.select();
    area.setSelectionRange(0, text.length);
    area.contentEditable = 'false';
    area.readOnly = true;
    let ok = false;
    try {
        ok = document.execCommand('copy');
    } catch {
        ok = false;
    }
    area.remove();
    if (selection) {
        selection.removeAllRanges();
        for (const savedRange of ranges) {
            selection.addRange(savedRange);
        }
    }
    active?.focus?.({ preventScroll: true });
    if (!ok) {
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

function CopyGlyph({ state, size, reduceMotion }: { state: CopyFeedbackState; size: number; reduceMotion: boolean }) {
    const transition = reduceMotion ? { duration: 0 } : motionTokens.spring.snappy;

    return (
        <span className="arc-copy-glyph" data-state={state} aria-hidden="true">
            <AnimatePresence mode="wait" initial={false}>
                {state === 'copied' ? (
                    <motion.span
                        key="copied"
                        className="arc-copy-glyph-layer"
                        initial={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
                        animate={{ opacity: 1, scale: 1 }}
                        exit={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
                        transition={transition}
                    >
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
                            <motion.path
                                d="M5 12.5 9.5 17 19 7.5"
                                initial={reduceMotion ? false : { pathLength: 0 }}
                                animate={{ pathLength: 1 }}
                                transition={reduceMotion ? { duration: 0 } : { duration: 0.22, ease: [0.22, 1, 0.36, 1] }}
                            />
                        </svg>
                    </motion.span>
                ) : state === 'error' ? (
                    <motion.span
                        key="error"
                        className="arc-copy-glyph-layer"
                        initial={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
                        animate={{ opacity: 1, scale: 1 }}
                        exit={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
                        transition={transition}
                    >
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
                    </motion.span>
                ) : (
                    <motion.span
                        key="idle"
                        className="arc-copy-glyph-layer"
                        initial={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
                        animate={{ opacity: 1, scale: 1 }}
                        exit={reduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
                        transition={transition}
                    >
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
                    </motion.span>
                )}
            </AnimatePresence>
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
    const reduceMotion = Boolean(useReducedMotion());
    const [state, setState] = useState<CopyFeedbackState>('idle');
    const timerRef = useRef<number | null>(null);

    useEffect(() => {
        return () => {
            if (timerRef.current !== null) {
                window.clearTimeout(timerRef.current);
            }
        };
    }, []);

    const scheduleReset = useCallback(() => {
        if (timerRef.current !== null) {
            window.clearTimeout(timerRef.current);
        }
        timerRef.current = window.setTimeout(() => {
            timerRef.current = null;
            setState('idle');
        }, resetAfterMs);
    }, [resetAfterMs]);

    const handleClick = async () => {
        if (disabled || !value) return;
        try {
            await writeToClipboard(value);
            setState('copied');
            onCopied?.();
            scheduleReset();
        } catch (err) {
            const reason: CopyErrorReason =
                err instanceof ClipboardCopyError ? err.reason : 'failed';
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

    return (
        <button
            type="button"
            className={`arc-copy-btn arc-copy-btn--${variant} arc-copy-btn--${size}${block ? ' arc-copy-btn--block' : ''}${state === 'copied' ? ' is-copied' : ''}${state === 'error' ? ' is-error' : ''}${className ? ` ${className}` : ''}`}
            disabled={disabled || !value}
            aria-label={resolvedAriaLabel}
            aria-describedby={ariaDescribedBy}
            onClick={() => void handleClick()}
        >
            <CopyGlyph state={state} size={iconSize} reduceMotion={reduceMotion} />
            <span
                className="arc-copy-label"
                data-label-idle={label}
                data-label-copied={copiedLabel}
            >
                <span className="arc-copy-word">{currentLabel}</span>
            </span>
        </button>
    );
}
