import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Loader2 } from 'lucide-react';
import { usePrefersReducedMotion } from '../../motion';
import './InlineConfirmButton.css';

export interface InlineConfirmButtonProps {
    label: string;
    icon?: ReactNode;
    prompt: string;
    confirmLabel: string;
    cancelLabel?: string;
    pendingLabel?: string;
    pending?: boolean;
    disabled?: boolean;
    fullWidth?: boolean;
    onConfirm: () => void | Promise<void>;
    className?: string;
}

export function InlineConfirmButton({
    label,
    icon,
    prompt,
    confirmLabel,
    cancelLabel = 'Hủy',
    pendingLabel = 'Đang xử lý…',
    pending = false,
    disabled = false,
    fullWidth = false,
    onConfirm,
    className = '',
}: InlineConfirmButtonProps) {
    const reduceMotion = usePrefersReducedMotion();
    const [confirming, setConfirming] = useState(false);
    const [localPending, setLocalPending] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);
    const surfaceRef = useRef<HTMLDivElement>(null);
    const pendingStartSizeRef = useRef<{ width: number; height: number } | null>(null);
    const cancelButtonRef = useRef<HTMLButtonElement>(null);
    const triggerButtonRef = useRef<HTMLButtonElement>(null);
    const shouldRestoreFocusRef = useRef(false);
    const mountedRef = useRef(true);
    const busy = pending || localPending;
    const busyRef = useRef(busy);
    busyRef.current = busy;

    const transitionConfirming = (nextConfirming: boolean) => {
        const surface = surfaceRef.current;
        if (surface) {
            const rect = surface.getBoundingClientRect();
            pendingStartSizeRef.current =
                rect.width > 0 && rect.height > 0
                    ? { width: rect.width, height: rect.height }
                    : null;
        }
        setConfirming(nextConfirming);
    };

    useLayoutEffect(() => {
        const surface = surfaceRef.current;
        const prev = pendingStartSizeRef.current;
        pendingStartSizeRef.current = null;
        if (!surface || !prev) {
            return;
        }
        const rect = surface.getBoundingClientRect();
        if (
            reduceMotion ||
            typeof surface.animate !== 'function' ||
            (Math.abs(prev.width - rect.width) < 1 && Math.abs(prev.height - rect.height) < 1) ||
            rect.width === 0 ||
            rect.height === 0
        ) {
            return;
        }
        const animation = surface.animate(
            [
                { width: `${prev.width}px`, height: `${prev.height}px` },
                { width: `${rect.width}px`, height: `${rect.height}px` },
            ],
            {
                duration: 260,
                easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
            },
        );
        return () => animation.cancel();
    }, [confirming, reduceMotion]);

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
        };
    }, []);

    useEffect(() => {
        if (!confirming) {
            if (shouldRestoreFocusRef.current) {
                shouldRestoreFocusRef.current = false;
                triggerButtonRef.current?.focus();
            }
            return;
        }
        cancelButtonRef.current?.focus();
        const handlePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (target instanceof Node && !rootRef.current?.contains(target) && !busyRef.current) {
                transitionConfirming(false);
            }
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !busyRef.current) {
                event.preventDefault();
                event.stopPropagation();
                shouldRestoreFocusRef.current = true;
                transitionConfirming(false);
            }
        };
        document.addEventListener('pointerdown', handlePointerDown, true);
        window.addEventListener('keydown', handleKeyDown, true);
        return () => {
            document.removeEventListener('pointerdown', handlePointerDown, true);
            window.removeEventListener('keydown', handleKeyDown, true);
        };
    }, [confirming]);

    const handleConfirmClick = async () => {
        if (busyRef.current || disabled) return;
        setLocalPending(true);
        let succeeded = false;
        try {
            await onConfirm();
            succeeded = true;
        } catch {
            succeeded = false;
        } finally {
            if (mountedRef.current) {
                setLocalPending(false);
                if (succeeded) {
                    shouldRestoreFocusRef.current = true;
                    transitionConfirming(false);
                }
            }
        }
    };

    return (
        <div
            ref={rootRef}
            className={`inline-confirm${fullWidth ? ' inline-confirm--full' : ''}${confirming ? ' is-confirming' : ''}${className ? ` ${className}` : ''}`}
        >
            <div ref={surfaceRef} className="inline-confirm-surface">
                {confirming ? (
                    <div
                        key="confirming"
                        className="inline-confirm-bar"
                        role="group"
                        aria-label={prompt}
                    >
                        <span className="inline-confirm-prompt">{prompt}</span>
                        <span className="inline-confirm-actions">
                            <button
                                ref={cancelButtonRef}
                                type="button"
                                className="inline-confirm-cancel"
                                disabled={busy}
                                onClick={() => {
                                    shouldRestoreFocusRef.current = true;
                                    transitionConfirming(false);
                                }}
                            >
                                {cancelLabel}
                            </button>
                            <button
                                type="button"
                                className="inline-confirm-danger"
                                disabled={busy || disabled}
                                onClick={() => void handleConfirmClick()}
                            >
                                {busy ? <Loader2 size={14} className="icon-spin" aria-hidden="true" /> : null}
                                <span>{busy ? pendingLabel : confirmLabel}</span>
                            </button>
                        </span>
                    </div>
                ) : (
                    <button
                        key="idle"
                        ref={triggerButtonRef}
                        type="button"
                        className="inline-confirm-trigger"
                        disabled={busy || disabled}
                        onClick={() => transitionConfirming(true)}
                    >
                        {icon}
                        <span>{label}</span>
                    </button>
                )}
            </div>
        </div>
    );
}
