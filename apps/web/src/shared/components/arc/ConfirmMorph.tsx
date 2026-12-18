import { useEffect, useRef, useState, type ReactNode } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import { Loader2 } from 'lucide-react';
import { motionTokens } from './motionTokens';
import './ConfirmMorph.css';

export interface ConfirmMorphProps {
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

export function ConfirmMorph({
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
}: ConfirmMorphProps) {
    const reduceMotion = Boolean(useReducedMotion());
    const [confirming, setConfirming] = useState(false);
    const [localPending, setLocalPending] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);
    const cancelBtnRef = useRef<HTMLButtonElement>(null);
    const triggerBtnRef = useRef<HTMLButtonElement>(null);
    const shouldRestoreFocusRef = useRef(false);
    const busy = pending || localPending;

    useEffect(() => {
        if (!confirming) {
            if (shouldRestoreFocusRef.current) {
                shouldRestoreFocusRef.current = false;
                triggerBtnRef.current?.focus();
            }
            return;
        }
        cancelBtnRef.current?.focus();
        const handlePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (target instanceof Node && !rootRef.current?.contains(target) && !busy) {
                setConfirming(false);
            }
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !busy) {
                event.preventDefault();
                event.stopPropagation();
                shouldRestoreFocusRef.current = true;
                setConfirming(false);
            }
        };
        document.addEventListener('pointerdown', handlePointerDown, true);
        window.addEventListener('keydown', handleKeyDown, true);
        return () => {
            document.removeEventListener('pointerdown', handlePointerDown, true);
            window.removeEventListener('keydown', handleKeyDown, true);
        };
    }, [busy, confirming]);

    const handleConfirmClick = async () => {
        if (busy || disabled) return;
        setLocalPending(true);
        try {
            await onConfirm();
        } finally {
            setLocalPending(false);
        }
    };

    const faceTransition = reduceMotion ? { duration: 0 } : motionTokens.spring.smooth;

    return (
        <div
            ref={rootRef}
            className={`arc-confirm-morph${fullWidth ? ' arc-confirm-morph--full' : ''}${confirming ? ' is-confirming' : ''}${className ? ` ${className}` : ''}`}
        >
            <motion.div
                layout={!reduceMotion}
                transition={faceTransition}
                className="arc-confirm-morph-surface"
            >
                {confirming ? (
                    <motion.div
                        key="confirming"
                        className="arc-confirm-morph-bar"
                        role="group"
                        aria-label={prompt}
                        initial={reduceMotion ? false : { opacity: 0, y: 2 }}
                        animate={{ opacity: 1, y: 0 }}
                        transition={faceTransition}
                    >
                        <span className="arc-confirm-morph-prompt">{prompt}</span>
                        <span className="arc-confirm-morph-actions">
                            <button
                                ref={cancelBtnRef}
                                type="button"
                                className="arc-confirm-morph-cancel"
                                disabled={busy}
                                onClick={() => {
                                    shouldRestoreFocusRef.current = true;
                                    setConfirming(false);
                                }}
                            >
                                {cancelLabel}
                            </button>
                            <button
                                type="button"
                                className="arc-confirm-morph-danger"
                                disabled={busy || disabled}
                                onClick={() => void handleConfirmClick()}
                            >
                                {busy ? <Loader2 size={14} className="st-spin" aria-hidden="true" /> : null}
                                <span>{busy ? pendingLabel : confirmLabel}</span>
                            </button>
                        </span>
                    </motion.div>
                ) : (
                    <motion.button
                        key="idle"
                        ref={triggerBtnRef}
                        type="button"
                        className="arc-confirm-morph-trigger"
                        disabled={busy || disabled}
                        onClick={() => setConfirming(true)}
                        initial={reduceMotion ? false : { opacity: 0 }}
                        animate={{ opacity: 1 }}
                        transition={faceTransition}
                    >
                        {icon}
                        <span>{label}</span>
                    </motion.button>
                )}
            </motion.div>
        </div>
    );
}
