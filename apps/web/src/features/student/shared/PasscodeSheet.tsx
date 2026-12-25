import { ShieldPose } from '../../../shared/components/ShieldPose';
import { useCallback, useEffect, useRef, useState } from 'react';
import { Delete, KeyRound } from 'lucide-react';
import { ApiError, apiClient } from '../../../shared/api/client';
import { passkeyErrorMessage, supportsPasskeys, unlockWithPasskey } from '../../../shared/api/passkeys';
import { Disclosure } from '../../../shared/components/ui/Disclosure';
import type { UserProfile } from '../../../shared/types/api';
import { Sheet } from './ui';
import './PasscodeSheet.css';

export type PasscodeSheetMode = 'unlock' | 'setup' | 'change';

interface PasscodeSheetProps {
    mode: PasscodeSheetMode;
    reason?: string;
    onClose: () => void;
    onUnlocked?: () => void;
    onUserUpdated?: (user: UserProfile) => void;
    verifyCode?: (code: string, signal: AbortSignal) => Promise<boolean>;
    formatVerifyError?: (error: unknown) => string;
    onUsePasskey?: ((signal: AbortSignal) => Promise<boolean>) | null;
}

type PasscodeStep = 'unlock' | 'current' | 'create' | 'confirm';

const PASSCODE_LENGTH = 4;
const KEYPAD_ROWS: ReadonlyArray<ReadonlyArray<string>> = [
    ['1', '2', '3'],
    ['4', '5', '6'],
    ['7', '8', '9'],
];

function initialStep(mode: PasscodeSheetMode): PasscodeStep {
    if (mode === 'change') return 'current';
    if (mode === 'setup') return 'create';
    return 'unlock';
}

function stepCopy(step: PasscodeStep, reason?: string): { title: string; subtitle: string } {
    switch (step) {
        case 'unlock':
            return {
                title: 'Nhập mã khóa',
                subtitle: reason ?? 'Nhập mã 4 chữ số để xem thông tin riêng tư.',
            };
        case 'current':
            return {
                title: 'Mã khóa hiện tại',
                subtitle: 'Nhập mã 4 chữ số đang dùng trước khi đổi.',
            };
        case 'create':
            return {
                title: 'Tạo mã khóa 4 chữ số',
                subtitle: 'Mã khóa dùng chung để bảo vệ lịch sử và thông tin riêng tư.',
            };
        case 'confirm':
            return {
                title: 'Nhập lại mã khóa',
                subtitle: 'Xác nhận lại 4 chữ số vừa nhập.',
            };
    }
}

export function PasscodeSheet({
    mode,
    reason,
    onClose,
    onUnlocked,
    onUserUpdated,
    verifyCode,
    formatVerifyError,
    onUsePasskey,
}: PasscodeSheetProps) {
    const [step, setStep] = useState<PasscodeStep>(() => initialStep(mode));
    const [digits, setDigits] = useState('');
    const [currentPasscode, setCurrentPasscode] = useState('');
    const [fellBackToSetup, setFellBackToSetup] = useState(false);
    const [draftPasscode, setDraftPasscode] = useState('');
    const [isSubmitting, setIsSubmitting] = useState(false);
    const [errorMessage, setErrorMessage] = useState<string | null>(null);
    const [shakeNonce, setShakeNonce] = useState(0);
    const [showForgotHint, setShowForgotHint] = useState(false);

    const containerRef = useRef<HTMLDivElement>(null);
    const digitsRef = useRef('');
    const submittingRef = useRef(false);
    const mountedRef = useRef(true);
    const closedRef = useRef(false);
    const passkeyAbortRef = useRef<AbortController | null>(null);
    const passkeyUnlock =
        onUsePasskey === null
            ? undefined
            : (onUsePasskey ?? (!verifyCode && supportsPasskeys() ? unlockWithPasskey : undefined));

    useEffect(() => {
        mountedRef.current = true;
        closedRef.current = false;
        return () => {
            mountedRef.current = false;
            closedRef.current = true;
            passkeyAbortRef.current?.abort();
        };
    }, []);

    const handleClose = useCallback(() => {
        if (closedRef.current) return;
        closedRef.current = true;
        passkeyAbortRef.current?.abort();
        onClose();
    }, [onClose]);

    const triggerError = useCallback((message: string) => {
        digitsRef.current = '';
        setErrorMessage(message);
        setDigits('');
        setShakeNonce((count) => count + 1);
    }, []);

    const submitCompleteCode = useCallback(
        async (code: string) => {
            if (submittingRef.current || closedRef.current) return;

            if (step === 'current') {
                submittingRef.current = true;
                setIsSubmitting(true);
                setErrorMessage(null);
                try {
                    const result = await apiClient.verifyPasscode(code);
                    if (!mountedRef.current || closedRef.current) return;
                    if (!result.valid) {
                        triggerError('Mã khóa hiện tại không đúng.');
                        return;
                    }
                    setCurrentPasscode(code);
                    digitsRef.current = '';
                    setDigits('');
                    setStep('create');
                } catch (error) {
                    if (!mountedRef.current || closedRef.current) return;
                    if (error instanceof ApiError && error.status === 404) {
                        setCurrentPasscode('');
                        setFellBackToSetup(true);
                        setStep('create');
                        triggerError('Chưa có mã khóa. Hãy tạo mã 4 chữ số.');
                        return;
                    }
                    triggerError(error instanceof ApiError ? error.message : 'Không kiểm tra được mã khóa.');
                } finally {
                    submittingRef.current = false;
                    if (mountedRef.current) {
                        setIsSubmitting(false);
                    }
                }
                return;
            }

            if (step === 'create') {
                setDraftPasscode(code);
                digitsRef.current = '';
                setDigits('');
                setErrorMessage(null);
                setStep('confirm');
                return;
            }

            if (step === 'confirm') {
                if (code !== draftPasscode) {
                    setDraftPasscode('');
                    setStep('create');
                    triggerError('Hai lần nhập không khớp. Tạo lại mã 4 chữ số.');
                    return;
                }
                submittingRef.current = true;
                setIsSubmitting(true);
                setErrorMessage(null);
                try {
                    const updated = await apiClient.setPasscode({
                        ...(currentPasscode ? { current_passcode: currentPasscode } : {}),
                        new_passcode: code,
                    });
                    if (!mountedRef.current || closedRef.current) return;
                    onUserUpdated?.(updated);
                    onUnlocked?.();
                    handleClose();
                } catch (error) {
                    if (!mountedRef.current || closedRef.current) return;
                    if (currentPasscode && error instanceof ApiError && error.code === 'validation') {
                        setCurrentPasscode('');
                        setDraftPasscode('');
                        setStep('current');
                    }
                    triggerError(error instanceof ApiError ? error.message : 'Không lưu được mã khóa.');
                } finally {
                    submittingRef.current = false;
                    if (mountedRef.current) {
                        setIsSubmitting(false);
                    }
                }
                return;
            }

            submittingRef.current = true;
            setIsSubmitting(true);
            setErrorMessage(null);
            const controller = verifyCode ? new AbortController() : null;
            passkeyAbortRef.current = controller;
            try {
                const valid = verifyCode && controller
                    ? await verifyCode(code, controller.signal)
                    : (await apiClient.verifyPasscode(code)).valid;
                if (!mountedRef.current || closedRef.current) return;
                if (!valid) {
                    triggerError('Mã khóa không đúng. Thử lại.');
                    return;
                }
                onUnlocked?.();
                handleClose();
            } catch (error) {
                if (!mountedRef.current || closedRef.current) return;
                if (verifyCode) {
                    triggerError(
                        formatVerifyError ? formatVerifyError(error) : passkeyErrorMessage(error),
                    );
                    return;
                }
                if (error instanceof ApiError && error.status === 404) {
                    setCurrentPasscode('');
                    setStep('create');
                    triggerError('Chưa có mã khóa. Hãy tạo mã 4 chữ số.');
                    return;
                }
                triggerError(error instanceof ApiError ? error.message : 'Không xác thực được mã khóa.');
            } finally {
                passkeyAbortRef.current = null;
                submittingRef.current = false;
                if (mountedRef.current) {
                    setIsSubmitting(false);
                }
            }
        },
        [
            currentPasscode,
            draftPasscode,
            formatVerifyError,
            handleClose,
            onUnlocked,
            onUserUpdated,
            step,
            triggerError,
            verifyCode,
        ],
    );

    async function handleUnlockWithPasskey() {
        if (!passkeyUnlock || submittingRef.current || closedRef.current) return;
        const controller = new AbortController();
        passkeyAbortRef.current = controller;
        submittingRef.current = true;
        setIsSubmitting(true);
        setErrorMessage(null);
        try {
            const valid = await passkeyUnlock(controller.signal);
            if (!mountedRef.current || closedRef.current) return;
            if (!valid) {
                triggerError('Không xác thực được bằng passkey.');
                return;
            }
            onUnlocked?.();
            handleClose();
        } catch (error) {
            if (mountedRef.current && !closedRef.current) triggerError(passkeyErrorMessage(error));
        } finally {
            passkeyAbortRef.current = null;
            submittingRef.current = false;
            if (mountedRef.current) setIsSubmitting(false);
        }
    }

    const appendDigit = useCallback(
        (digit: string) => {
            if (submittingRef.current || closedRef.current) return;
            const current = digitsRef.current;
            if (current.length >= PASSCODE_LENGTH) return;
            const next = current + digit;
            digitsRef.current = next;
            setErrorMessage(null);
            setDigits(next);
            if (next.length === PASSCODE_LENGTH) {
                void submitCompleteCode(next);
            }
        },
        [submitCompleteCode],
    );

    const deleteDigit = useCallback(() => {
        if (submittingRef.current || closedRef.current) return;
        const next = digitsRef.current.slice(0, -1);
        digitsRef.current = next;
        setErrorMessage(null);
        setDigits(next);
    }, []);

    useEffect(() => {
        function isEditableTarget(target: EventTarget | null): boolean {
            if (!(target instanceof HTMLElement)) return false;
            return (
                target instanceof HTMLInputElement ||
                target instanceof HTMLTextAreaElement ||
                target instanceof HTMLSelectElement ||
                target.isContentEditable
            );
        }

        function handleKeyDown(event: KeyboardEvent) {
            if (event.metaKey || event.ctrlKey || event.altKey) return;
            const dialog = containerRef.current?.closest('dialog');
            if (!dialog || !dialog.open) return;
            const openSheets = document.querySelectorAll('dialog.st-sheet[open]');
            if (openSheets.length > 0 && openSheets[openSheets.length - 1] !== dialog) {
                return;
            }
            const target = event.target;
            if (
                target instanceof Node &&
                target !== document.body &&
                target !== document.documentElement &&
                !dialog.contains(target)
            ) {
                return;
            }
            if (isEditableTarget(target) || isEditableTarget(document.activeElement)) {
                return;
            }
            if (event.key >= '0' && event.key <= '9') {
                event.preventDefault();
                if (!event.repeat) {
                    appendDigit(event.key);
                }
            } else if (event.key === 'Backspace') {
                event.preventDefault();
                deleteDigit();
            }
        }
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [appendDigit, deleteDigit]);

    const copy = stepCopy(step, reason);
    const effectiveMode = mode === 'change' && fellBackToSetup ? 'setup' : mode;
    const stepIndicator =
        effectiveMode === 'setup'
            ? step === 'create'
                ? 'Bước 1 / 2'
                : 'Bước 2 / 2'
            : effectiveMode === 'change'
                ? step === 'current'
                    ? 'Bước 1 / 3'
                    : step === 'create'
                        ? 'Bước 2 / 3'
                        : 'Bước 3 / 3'
                : null;
    const canGoBackToCreate = step === 'confirm' && !isSubmitting;
    const canShowForgotHelp = step === 'unlock' || step === 'current';

    return (
        <Sheet
            title="Mã khóa riêng tư"
            onClose={handleClose}
            closeLabel="Hủy"
            preventClose={isSubmitting && step === 'confirm'}
        >
            <div ref={containerRef} className="st-passcode">
                <div className="st-passcode-head">
                    <ShieldPose pose="privacy" size={64} />
                    {stepIndicator ? <span className="st-passcode-step">{stepIndicator}</span> : null}
                    <h3 className="st-passcode-title">{copy.title}</h3>
                    <p className="st-passcode-sub">{copy.subtitle}</p>
                </div>

                <span className="sr-only" aria-live="polite" aria-atomic="true">
                    {`Đã nhập ${digits.length} trên ${PASSCODE_LENGTH} chữ số`}
                </span>

                <div
                    key={shakeNonce}
                    className={`st-passcode-dots${shakeNonce > 0 && errorMessage ? ' is-shaking' : ''}`}
                    role="img"
                    aria-label={`Đã nhập ${digits.length} trên ${PASSCODE_LENGTH} chữ số`}
                >
                    {Array.from({ length: PASSCODE_LENGTH }, (_, index) => (
                        <span
                            key={index}
                            className={`st-passcode-dot${index < digits.length ? ' is-filled' : ''}`}
                        />
                    ))}
                </div>

                <div className={`st-passcode-feedback${isSubmitting ? ' st-passcode-feedback--pending' : ''}`}>
                    <span role="status" aria-live="polite" aria-atomic="true">
                        {isSubmitting ? (step === 'confirm' ? 'Đang lưu…' : 'Đang kiểm tra…') : ''}
                    </span>
                    <span role="alert" aria-live="assertive" aria-atomic="true">
                        {!isSubmitting && errorMessage ? errorMessage : ''}
                    </span>
                </div>

                <div className="st-passcode-pad" role="group" aria-label="Bàn phím số">
                    {KEYPAD_ROWS.map((row) =>
                        row.map((digit) => (
                            <button
                                key={digit}
                                type="button"
                                className="st-passcode-key"
                                disabled={isSubmitting}
                                onClick={() => appendDigit(digit)}
                            >
                                {digit}
                            </button>
                        )),
                    )}
                    {step === 'unlock' && passkeyUnlock ? (
                        <button
                            type="button"
                            className="st-passcode-key st-passcode-key--action st-passcode-key--passkey"
                            disabled={isSubmitting}
                            aria-label="Dùng passkey"
                            title="Dùng passkey"
                            onClick={() => void handleUnlockWithPasskey()}
                        >
                            <KeyRound size={24} aria-hidden="true" />
                        </button>
                    ) : (
                        <span className="st-passcode-spacer" aria-hidden="true" />
                    )}
                    <button
                        type="button"
                        className="st-passcode-key"
                        disabled={isSubmitting}
                        onClick={() => appendDigit('0')}
                    >
                        0
                    </button>
                    <button
                        type="button"
                        className="st-passcode-key st-passcode-key--action"
                        disabled={isSubmitting || digits.length === 0}
                        aria-label="Xóa chữ số vừa nhập"
                        onClick={deleteDigit}
                    >
                        <Delete size={20} aria-hidden="true" />
                    </button>
                </div>

                {canGoBackToCreate ? (
                    <button
                        type="button"
                        className="st-passcode-secondary"
                        onClick={() => {
                            digitsRef.current = '';
                            setDigits('');
                            setDraftPasscode('');
                            setErrorMessage(null);
                            setStep('create');
                        }}
                    >
                        Nhập lại mã mới
                    </button>
                ) : null}

                {canShowForgotHelp ? (
                    <div className="st-passcode-help">
                        <button
                            type="button"
                            className="st-passcode-secondary"
                            aria-expanded={showForgotHint}
                            onClick={() => setShowForgotHint((prev) => !prev)}
                        >
                            Quên mã khóa?
                        </button>
                        <Disclosure open={showForgotHint}>
                            <p className="st-passcode-help-note" role="status">
                                Nếu quên mã 4 chữ số, liên hệ tư vấn viên hoặc quản trị nhà trường để được hỗ trợ đặt lại.
                            </p>
                        </Disclosure>
                    </div>
                ) : null}
            </div>
        </Sheet>
    );
}
