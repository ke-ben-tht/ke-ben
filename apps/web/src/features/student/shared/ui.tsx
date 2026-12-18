import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { Loader2, X, type LucideIcon } from 'lucide-react';
import { CASE_PROGRESS_STEPS, statusMeta, type Tone } from './meta';

export function Pill({
    icon: Icon,
    label,
    tone,
    className = '',
}: {
    icon?: LucideIcon;
    label: string;
    tone: Tone;
    className?: string;
}) {
    return (
        <span className={`st-pill st-tone-${tone} ${className}`.trim()}>
            {Icon ? <Icon size={13} strokeWidth={2.4} aria-hidden="true" /> : null}
            {label}
        </span>
    );
}

export function CaseProgressStrip({ status, showLabels = false }: { status: string; showLabels?: boolean }) {
    const meta = statusMeta(status);
    return (
        <div
            className={`st-progress st-tone-${meta.tone}`}
            role="img"
            aria-label={`Tiến độ xử lý: bước ${meta.step} trên 4, ${meta.label}`}
        >
            <div className="st-progress-track">
                {CASE_PROGRESS_STEPS.map((stepLabel, index) => (
                    <span
                        key={stepLabel}
                        className={`st-progress-seg${index < meta.step ? ' st-progress-seg--done' : ''}`}
                    />
                ))}
            </div>
            {showLabels ? (
                <ol className="st-progress-labels" aria-hidden="true">
                    {CASE_PROGRESS_STEPS.map((stepLabel, index) => (
                        <li
                            key={stepLabel}
                            className={index < meta.step ? 'is-done' : index === meta.step ? 'is-next' : ''}
                        >
                            {stepLabel}
                        </li>
                    ))}
                </ol>
            ) : null}
        </div>
    );
}

export function Notice({
    tone,
    icon: Icon,
    children,
    role,
}: {
    tone: Tone;
    icon: LucideIcon;
    children: ReactNode;
    role?: 'alert' | 'status';
}) {
    return (
        <div className={`st-notice st-tone-${tone}`} role={role}>
            <Icon size={18} aria-hidden="true" className="st-notice-icon" />
            <div className="st-notice-body">{children}</div>
        </div>
    );
}

export function Spinner({ label }: { label: string }) {
    return (
        <div className="st-spinner" role="status" aria-live="polite">
            <Loader2 size={18} className="st-spin" aria-hidden="true" />
            <span>{label}</span>
        </div>
    );
}

interface SheetProps {
    title: string;
    onClose: () => void;
    children: ReactNode;
    footer?: ReactNode;
    size?: 'default' | 'wide';
    headerAside?: ReactNode;
    closeLabel?: string;
    confirmBeforeClose?: boolean;
    confirmDiscardText?: string;
    preventClose?: boolean;
}

let activeSheetLockCount = 0;
let savedBodyOverflow = '';
let savedBodyPaddingRight = '';

function lockSheetBodyScroll(): void {
    if (activeSheetLockCount === 0) {
        savedBodyOverflow = document.body.style.overflow;
        savedBodyPaddingRight = document.body.style.paddingRight;
        const scrollbarWidth = Math.max(0, window.innerWidth - document.documentElement.clientWidth);
        if (scrollbarWidth > 0) {
            const currentPaddingRight = Number.parseFloat(window.getComputedStyle(document.body).paddingRight) || 0;
            document.body.style.paddingRight = `${currentPaddingRight + scrollbarWidth}px`;
        }
        document.body.style.overflow = 'hidden';
    }
    activeSheetLockCount += 1;
}

function unlockSheetBodyScroll(): void {
    if (activeSheetLockCount <= 0) return;
    activeSheetLockCount -= 1;
    if (activeSheetLockCount === 0) {
        document.body.style.overflow = savedBodyOverflow;
        document.body.style.paddingRight = savedBodyPaddingRight;
    }
}

export function Sheet({
    title,
    onClose,
    children,
    footer,
    size = 'default',
    headerAside,
    closeLabel = 'Đóng',
    confirmBeforeClose = false,
    confirmDiscardText = 'Bạn có nội dung chưa lưu. Bỏ thay đổi và đóng?',
    preventClose = false,
}: SheetProps) {
    const titleId = useId();
    const dialogRef = useRef<HTMLDialogElement>(null);
    const titleRef = useRef<HTMLHeadingElement>(null);
    const keepEditingBtnRef = useRef<HTMLButtonElement>(null);
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;
    const confirmBeforeCloseRef = useRef(confirmBeforeClose);
    confirmBeforeCloseRef.current = confirmBeforeClose;
    const preventCloseRef = useRef(preventClose);
    preventCloseRef.current = preventClose;
    const backdropPointerDownRef = useRef(false);
    const discardTriggerFocusRef = useRef<HTMLElement | null>(null);
    const [showingDiscardConfirm, setShowingDiscardConfirm] = useState(false);
    const showingDiscardConfirmRef = useRef(false);
    showingDiscardConfirmRef.current = showingDiscardConfirm;

    useEffect(() => {
        if (!confirmBeforeClose && showingDiscardConfirm) {
            setShowingDiscardConfirm(false);
        }
    }, [confirmBeforeClose, showingDiscardConfirm]);

    useEffect(() => {
        if (showingDiscardConfirm) {
            keepEditingBtnRef.current?.focus();
        }
    }, [showingDiscardConfirm]);

    const dismissDiscardConfirm = () => {
        setShowingDiscardConfirm(false);
        const restoreTarget = discardTriggerFocusRef.current;
        discardTriggerFocusRef.current = null;
        if (restoreTarget && restoreTarget.isConnected && dialogRef.current?.contains(restoreTarget)) {
            restoreTarget.focus();
            return;
        }
        titleRef.current?.focus();
    };

    const requestClose = () => {
        if (preventCloseRef.current) return;
        if (showingDiscardConfirmRef.current) {
            dismissDiscardConfirm();
            return;
        }
        if (confirmBeforeCloseRef.current) {
            discardTriggerFocusRef.current =
                document.activeElement instanceof HTMLElement ? document.activeElement : null;
            setShowingDiscardConfirm(true);
            return;
        }
        onCloseRef.current();
    };

    useEffect(() => {
        const dialog = dialogRef.current;
        if (!dialog) return;
        const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        lockSheetBodyScroll();
        if (typeof dialog.showModal === 'function') {
            if (!dialog.open) dialog.showModal();
        } else {
            dialog.setAttribute('open', '');
        }
        const activeInsideBody =
            document.activeElement instanceof HTMLElement &&
            dialog.contains(document.activeElement) &&
            document.activeElement.closest('.st-sheet-body') !== null;
        if (!activeInsideBody) {
            titleRef.current?.focus();
        }
        return () => {
            unlockSheetBodyScroll();
            if (typeof dialog.close === 'function' && dialog.open) {
                dialog.close();
            } else {
                dialog.removeAttribute('open');
            }
            const remainingOpenSheets = Array.from(
                document.querySelectorAll<HTMLDialogElement>('dialog.st-sheet[open]'),
            ).filter((openSheet) => openSheet !== dialog);
            const topmostSheet = remainingOpenSheets[remainingOpenSheets.length - 1];
            if (topmostSheet) {
                if (previousFocus && previousFocus.isConnected && topmostSheet.contains(previousFocus)) {
                    previousFocus.focus();
                    return;
                }
                const topmostTitle = topmostSheet.querySelector<HTMLElement>('.st-sheet-title');
                (topmostTitle ?? topmostSheet).focus();
                return;
            }
            if (previousFocus && previousFocus.isConnected) {
                previousFocus.focus();
            }
        };
    }, []);

    return (
        <dialog
            ref={dialogRef}
            className={`st-sheet st-sheet--${size}`}
            aria-labelledby={titleId}
            onCancel={(event) => {
                if (event.target !== event.currentTarget) return;
                event.preventDefault();
                event.stopPropagation();
                requestClose();
            }}
            onPointerDown={(event) => {
                backdropPointerDownRef.current = event.target === event.currentTarget;
            }}
            onClick={(event) => {
                const startedOnBackdrop = backdropPointerDownRef.current;
                backdropPointerDownRef.current = false;
                if (startedOnBackdrop && event.target === event.currentTarget) {
                    requestClose();
                }
            }}
        >
            <div className="st-sheet-panel">
                <header className="st-sheet-header">
                    <h2 id={titleId} ref={titleRef} tabIndex={-1} className="st-sheet-title">
                        {title}
                    </h2>
                    {headerAside}
                    <button
                        type="button"
                        className="st-icon-btn"
                        onClick={requestClose}
                        aria-label={closeLabel}
                        disabled={preventClose}
                    >
                        <X size={18} aria-hidden="true" />
                    </button>
                </header>
                {showingDiscardConfirm ? (
                    <div className="st-sheet-discard-bar" role="alertdialog" aria-label="Xác nhận bỏ bản nháp">
                        <p className="st-sheet-discard-text">{confirmDiscardText}</p>
                        <div className="st-sheet-discard-actions">
                            <button
                                ref={keepEditingBtnRef}
                                type="button"
                                className="st-btn st-btn--sm"
                                onClick={dismissDiscardConfirm}
                            >
                                Tiếp tục
                            </button>
                            <button
                                type="button"
                                className="st-btn st-btn--danger st-btn--sm"
                                onClick={() => {
                                    setShowingDiscardConfirm(false);
                                    onCloseRef.current();
                                }}
                            >
                                Bỏ và đóng
                            </button>
                        </div>
                    </div>
                ) : null}
                <div className="st-sheet-body" data-lenis-prevent>
                    {children}
                </div>
                {footer ? <footer className="st-sheet-footer">{footer}</footer> : null}
            </div>
        </dialog>
    );
}
