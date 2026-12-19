import { useCallback, useEffect, useRef, useState } from 'react';
import {
    CheckCircle2,
    Loader2,
    MessagesSquare,
    QrCode,
    RefreshCw,
    ScanLine,
    TriangleAlert,
    UserCheck,
    UserPlus,
    UserX,
} from 'lucide-react';
import { ApiError, apiClient } from '../../../shared/api/client';
import { ShieldHighFive } from '../../../shared/components/ShieldHighFive';
import { detectDeviceCapabilities } from '../../../shared/device';
import type { FriendLookupResult } from '../../../shared/types/api';
import { Notice, Pill, Sheet, Spinner } from '../shared/ui';
import { parseFriendCodeInput } from '../shared/friendCode';
import './FriendLookupSheet.css';

interface FriendLookupSheetProps {
    code: string;
    canScanQR?: boolean;
    onClose: () => void;
    onOpenScanner?: () => void;
    onScanQR?: () => void;
    onShowMyQR?: () => void;
    onOpenFriendChat: (friendshipId: string) => void;
    onFriendshipChanged?: () => void;
}

function errorMessageOf(error: unknown, fallback: string): string {
    return error instanceof ApiError ? error.message : fallback;
}

function conflictStatusMessage(relation: FriendLookupResult['relation']): string {
    switch (relation) {
        case 'friends':
            return 'Hai bạn đã là bạn bè.';
        case 'outgoing_pending':
            return 'Đã gửi lời mời kết bạn.';
        case 'incoming_pending':
            return 'Bạn ấy đã gửi lời mời kết bạn cho bạn.';
        case 'self':
            return 'Đây là mã kết bạn của bạn.';
        default:
            return 'Trạng thái lời mời vừa được cập nhật.';
    }
}

export function FriendLookupSheet({
    code,
    canScanQR,
    onClose,
    onOpenScanner,
    onScanQR,
    onShowMyQR,
    onOpenFriendChat,
    onFriendshipChanged,
}: FriendLookupSheetProps) {
    const resolvedCanScanQR = canScanQR ?? detectDeviceCapabilities().supportsQRScanning;
    const scanNextHandler = onScanQR ?? onOpenScanner;
    const showScanNext = Boolean(
        scanNextHandler &&
            (canScanQR !== undefined ? canScanQR : Boolean(onScanQR) || resolvedCanScanQR),
    );
    const normalizedCode = parseFriendCodeInput(code) ?? code.trim().toUpperCase();
    const [loading, setLoading] = useState(true);
    const [lookupError, setLookupError] = useState<string | null>(null);
    const [notFound, setNotFound] = useState(false);
    const [result, setResult] = useState<FriendLookupResult | null>(null);
    const [submittingAction, setSubmittingAction] = useState<'send' | 'accept' | 'delete' | null>(null);
    const submitting = submittingAction !== null;
    const [actionError, setActionError] = useState<string | null>(null);
    const [actionSuccess, setActionSuccess] = useState<string | null>(null);
    const [retryNonce, setRetryNonce] = useState(0);
    const submittingRef = useRef(false);
    const isMountedRef = useRef(true);
    const actionAbortRef = useRef<AbortController | null>(null);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            actionAbortRef.current?.abort();
            actionAbortRef.current = null;
        };
    }, []);

    const runLookup = useCallback(
        async (signal?: AbortSignal) => {
            setLoading(true);
            setLookupError(null);
            setNotFound(false);
            setActionError(null);
            setActionSuccess(null);
            try {
                const found = await apiClient.lookupFriend(normalizedCode, signal);
                if (signal?.aborted || !isMountedRef.current) {
                    return;
                }
                setResult(found);
            } catch (error) {
                if (signal?.aborted || !isMountedRef.current) {
                    return;
                }
                setResult(null);
                if (error instanceof ApiError && error.status === 404) {
                    setNotFound(true);
                    setLookupError('Không tìm thấy người dùng với mã này.');
                } else {
                    setLookupError(errorMessageOf(error, 'Không tìm được người dùng này.'));
                }
            } finally {
                if (!signal?.aborted && isMountedRef.current) {
                    setLoading(false);
                }
            }
        },
        [normalizedCode],
    );

    useEffect(() => {
        const controller = new AbortController();
        void runLookup(controller.signal);
        return () => controller.abort();
    }, [runLookup, retryNonce]);

    const reconcileConflict = async (originalError: unknown, fallbackMessage: string) => {
        actionAbortRef.current?.abort();
        const controller = new AbortController();
        actionAbortRef.current = controller;
        try {
            const refreshed = await apiClient.lookupFriend(normalizedCode, controller.signal);
            if (!isMountedRef.current || controller.signal.aborted) {
                return;
            }
            setResult(refreshed);
            setActionError(null);
            setActionSuccess(conflictStatusMessage(refreshed.relation));
            onFriendshipChanged?.();
        } catch {
            if (!isMountedRef.current || controller.signal.aborted) {
                return;
            }
            setActionError(errorMessageOf(originalError, fallbackMessage));
        } finally {
            if (actionAbortRef.current === controller) {
                actionAbortRef.current = null;
            }
        }
    };

    const handleSendRequest = async () => {
        if (!result || submittingRef.current || submitting) {
            return;
        }
        const targetFriendCode = result.friend_code;
        submittingRef.current = true;
        setSubmittingAction('send');
        setActionError(null);
        setActionSuccess(null);
        try {
            const entry = await apiClient.sendFriendRequest(targetFriendCode);
            if (!isMountedRef.current) {
                return;
            }
            if (entry.status === 'accepted') {
                setResult((prev) =>
                    prev
                        ? {
                              ...prev,
                              relation: 'friends',
                              friendship_id: entry.friendship_id,
                          }
                        : prev,
                );
                setActionSuccess('Hai bạn đã trở thành bạn bè.');
            } else {
                setResult((prev) =>
                    prev
                        ? {
                              ...prev,
                              relation: 'outgoing_pending',
                              friendship_id: entry.friendship_id,
                          }
                        : prev,
                );
                setActionSuccess('Đã gửi lời mời kết bạn.');
            }
            onFriendshipChanged?.();
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            if (error instanceof ApiError && error.status === 409) {
                await reconcileConflict(error, 'Không gửi được lời mời kết bạn.');
            } else {
                setActionError(errorMessageOf(error, 'Không gửi được lời mời kết bạn.'));
            }
        } finally {
            submittingRef.current = false;
            if (isMountedRef.current) {
                setSubmittingAction(null);
            }
        }
    };

    const handleAcceptRequest = async () => {
        if (!result?.friendship_id || submittingRef.current || submitting) {
            return;
        }
        const targetFriendshipId = result.friendship_id;
        submittingRef.current = true;
        setSubmittingAction('accept');
        setActionError(null);
        setActionSuccess(null);
        try {
            const entry = await apiClient.acceptFriendRequest(targetFriendshipId);
            if (!isMountedRef.current) {
                return;
            }
            setResult((prev) =>
                prev
                    ? {
                          ...prev,
                          relation: 'friends',
                          friendship_id: entry.friendship_id,
                      }
                    : prev,
            );
            setActionSuccess('Đã chấp nhận lời mời kết bạn.');
            onFriendshipChanged?.();
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            if (error instanceof ApiError && error.status === 409) {
                await reconcileConflict(error, 'Không chấp nhận được lời mời.');
            } else {
                setActionError(errorMessageOf(error, 'Không chấp nhận được lời mời.'));
            }
        } finally {
            submittingRef.current = false;
            if (isMountedRef.current) {
                setSubmittingAction(null);
            }
        }
    };

    const handleDeleteRequest = async () => {
        if (!result?.friendship_id || submittingRef.current || submitting) {
            return;
        }
        const targetFriendshipId = result.friendship_id;
        submittingRef.current = true;
        setSubmittingAction('delete');
        setActionError(null);
        setActionSuccess(null);
        try {
            await apiClient.deleteFriendship(targetFriendshipId);
            if (!isMountedRef.current) {
                return;
            }
            setResult((prev) =>
                prev
                    ? {
                          ...prev,
                          relation: 'none',
                          friendship_id: undefined,
                      }
                    : prev,
            );
            setActionSuccess('Đã cập nhật trạng thái lời mời.');
            onFriendshipChanged?.();
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            if (error instanceof ApiError && error.status === 409) {
                await reconcileConflict(error, 'Không thể hủy lời mời.');
            } else {
                setActionError(errorMessageOf(error, 'Không thể hủy lời mời.'));
            }
        } finally {
            submittingRef.current = false;
            if (isMountedRef.current) {
                setSubmittingAction(null);
            }
        }
    };

    const renderScanNextButton = (variant: 'primary' | 'secondary') => {
        if (!showScanNext || !scanNextHandler) {
            return null;
        }
        return (
            <button
                type="button"
                className={
                    variant === 'primary'
                        ? 'st-btn st-btn--primary st-btn--block'
                        : 'st-btn st-btn--block'
                }
                disabled={submitting}
                onClick={scanNextHandler}
            >
                <ScanLine size={17} aria-hidden="true" />
                Quét mã QR tiếp
            </button>
        );
    };

    return (
        <Sheet title="Tìm bạn bè" onClose={onClose} closeLabel="Đóng" preventClose={submitting}>
            <div className="st-lookup">
                {loading ? <Spinner label="Đang tìm người dùng…" /> : null}

                {!loading && lookupError ? (
                    <div className="st-lookup-error">
                        <Notice tone={notFound ? 'neutral' : 'yellow'} icon={TriangleAlert} role="alert">
                            <p>{lookupError}</p>
                        </Notice>
                        <p className="st-lookup-code-hint st-mono">Mã đã tìm: {normalizedCode}</p>
                        <div className="st-lookup-actions">
                            {!notFound ? (
                                <button
                                    type="button"
                                    className="st-btn st-btn--primary"
                                    onClick={() => setRetryNonce((count) => count + 1)}
                                >
                                    <RefreshCw size={16} aria-hidden="true" />
                                    Thử lại
                                </button>
                            ) : null}
                            {resolvedCanScanQR && scanNextHandler ? (
                                <button type="button" className="st-btn" onClick={scanNextHandler}>
                                    <ScanLine size={16} aria-hidden="true" />
                                    Quét mã QR khác
                                </button>
                            ) : onShowMyQR ? (
                                <button type="button" className="st-btn" onClick={onShowMyQR}>
                                    <QrCode size={16} aria-hidden="true" />
                                    Hiện mã QR của tôi
                                </button>
                            ) : null}
                        </div>
                    </div>
                ) : null}

                {!loading && result ? (
                    <div className="st-lookup-card">
                        <div className="st-lookup-user">
                            <span className="st-lookup-avatar" aria-hidden="true">
                                {Array.from(result.display_name.trim())[0]?.toUpperCase() || '?'}
                            </span>
                            <div className="st-lookup-meta">
                                <h3 className="st-lookup-name">{result.display_name}</h3>
                                <p className="st-lookup-code st-mono">{result.friend_code}</p>
                            </div>
                            {result.relation === 'friends' ? (
                                <Pill icon={UserCheck} label="Đã kết bạn" tone="green" />
                            ) : result.relation === 'outgoing_pending' ? (
                                <Pill label="Đã gửi lời mời" tone="blue" />
                            ) : result.relation === 'incoming_pending' ? (
                                <Pill label="Muốn kết bạn" tone="orange" />
                            ) : null}
                        </div>

                        {actionSuccess && result.relation === 'friends' ? <ShieldHighFive /> : null}

                        {actionSuccess ? (
                            <Notice tone="green" icon={CheckCircle2} role="status">
                                <p>{actionSuccess}</p>
                            </Notice>
                        ) : null}

                        {actionError ? (
                            <Notice tone="red" icon={TriangleAlert} role="alert">
                                <p>{actionError}</p>
                            </Notice>
                        ) : null}

                        {result.relation === 'self' ? (
                            <div className="st-lookup-stack">
                                <p className="st-lookup-self-note" role="status">
                                    Đây là mã kết bạn của bạn.
                                </p>
                                {renderScanNextButton('primary')}
                            </div>
                        ) : null}

                        {result.relation === 'none' ? (
                            <button
                                type="button"
                                className="st-btn st-btn--primary st-btn--block st-btn--lg"
                                disabled={submitting}
                                onClick={() => void handleSendRequest()}
                            >
                                {submittingAction === 'send' ? (
                                    <Loader2 size={18} className="icon-spin" aria-hidden="true" />
                                ) : (
                                    <UserPlus size={18} aria-hidden="true" />
                                )}
                                {submittingAction === 'send' ? 'Đang gửi…' : 'Kết bạn'}
                            </button>
                        ) : null}

                        {result.relation === 'incoming_pending' ? (
                            <div className="st-lookup-stack">
                                <div className="st-lookup-actions">
                                    <button
                                        type="button"
                                        className="st-btn st-btn--primary st-btn--block"
                                        disabled={submitting}
                                        onClick={() => void handleAcceptRequest()}
                                    >
                                        {submittingAction === 'accept' ? (
                                            <Loader2 size={17} className="icon-spin" aria-hidden="true" />
                                        ) : (
                                            <UserCheck size={17} aria-hidden="true" />
                                        )}
                                        {submittingAction === 'accept'
                                            ? 'Đang chấp nhận…'
                                            : 'Chấp nhận kết bạn'}
                                    </button>
                                    <button
                                        type="button"
                                        className="st-btn st-btn--block"
                                        disabled={submitting}
                                        onClick={() => void handleDeleteRequest()}
                                    >
                                        {submittingAction === 'delete' ? (
                                            <Loader2 size={17} className="icon-spin" aria-hidden="true" />
                                        ) : (
                                            <UserX size={17} aria-hidden="true" />
                                        )}
                                        {submittingAction === 'delete' ? 'Đang từ chối…' : 'Từ chối'}
                                    </button>
                                </div>
                                {renderScanNextButton('secondary')}
                            </div>
                        ) : null}

                        {result.relation === 'outgoing_pending' ? (
                            <div className="st-lookup-pending">
                                <p className="st-muted st-small">
                                    Đã gửi lời mời kết bạn. Chờ bạn ấy xác nhận để bắt đầu trò chuyện.
                                </p>
                                {renderScanNextButton('primary')}
                                <button
                                    type="button"
                                    className="st-btn st-btn--block"
                                    disabled={submitting}
                                    onClick={() => void handleDeleteRequest()}
                                >
                                    {submittingAction === 'delete' ? (
                                        <Loader2 size={17} className="icon-spin" aria-hidden="true" />
                                    ) : (
                                        <UserX size={17} aria-hidden="true" />
                                    )}
                                    {submittingAction === 'delete' ? 'Đang hủy…' : 'Hủy lời mời'}
                                </button>
                            </div>
                        ) : null}

                        {result.relation === 'friends' && result.friendship_id ? (
                            <div className="st-lookup-stack">
                                <button
                                    type="button"
                                    className="st-btn st-btn--primary st-btn--block st-btn--lg"
                                    onClick={() => onOpenFriendChat(result.friendship_id!)}
                                >
                                    <MessagesSquare size={18} aria-hidden="true" />
                                    Mở khung chat
                                </button>
                                {renderScanNextButton('secondary')}
                            </div>
                        ) : null}
                    </div>
                ) : null}
            </div>
        </Sheet>
    );
}
