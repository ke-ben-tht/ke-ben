import { useEffect, useRef, useState } from 'react';
import { Check, Copy, Lock, RefreshCw, UserMinus } from 'lucide-react';
import { ApiError } from '../../../shared/api/client';
import type { FriendEntry } from '../../../shared/types/api';
import { Sheet } from '../shared/ui';

export interface FriendProfileSheetProps {
    friend: FriendEntry;
    isUnfriending: boolean;
    isUnavailable: boolean;
    onClose: () => void;
    onRefresh: () => void;
    onUnfriend: () => Promise<void>;
}

function profileAvatarInitial(name: string): string {
    return Array.from(name.trim())[0]?.toUpperCase() || '?';
}

export function FriendProfileSheet({
    friend,
    isUnfriending,
    isUnavailable,
    onClose,
    onRefresh,
    onUnfriend,
}: FriendProfileSheetProps) {
    const [copiedCode, setCopiedCode] = useState(false);
    const [copyError, setCopyError] = useState<string | null>(null);
    const [confirmingUnfriend, setConfirmingUnfriend] = useState(false);
    const [unfriendError, setUnfriendError] = useState<string | null>(null);
    const copyTimerRef = useRef<number | null>(null);

    useEffect(() => {
        return () => {
            if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
            }
        };
    }, []);

    const handleClose = () => {
        if (isUnfriending) {
            return;
        }
        onClose();
    };

    const handleCopyCode = async () => {
        if (!friend.friend_code) {
            return;
        }
        setCopyError(null);
        try {
            if (!navigator.clipboard?.writeText) {
                throw new Error('Clipboard unavailable');
            }
            await navigator.clipboard.writeText(friend.friend_code);
            setCopiedCode(true);
            if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
            }
            copyTimerRef.current = window.setTimeout(() => {
                copyTimerRef.current = null;
                setCopiedCode(false);
            }, 2000);
        } catch {
            setCopyError('Không thể sao chép tự động.');
        }
    };

    const handleConfirmUnfriend = async () => {
        setUnfriendError(null);
        try {
            await onUnfriend();
        } catch (error) {
            setUnfriendError(
                error instanceof ApiError ? error.message : 'Không thể hủy kết bạn lúc này.',
            );
        }
    };

    return (
        <Sheet
            title="Thông tin bạn bè"
            onClose={handleClose}
            closeLabel="Xong"
            preventClose={isUnfriending}
        >
            <div className="st-friends-profile">
                <div className="st-friends-profile-hero">
                    <span
                        className="st-friends-avatar"
                        style={{ width: 76, height: 76, fontSize: 31 }}
                        aria-hidden="true"
                    >
                        {profileAvatarInitial(friend.display_name)}
                    </span>
                    <h3 className="st-friends-profile-name">{friend.display_name}</h3>
                    <p className="st-friends-profile-status">
                        Bạn bè · Bảo vệ bằng mã khóa 4 chữ số
                    </p>
                </div>

                {friend.friend_code ? (
                    <section
                        className="st-friends-profile-group"
                        aria-labelledby="st-friends-profile-code-heading"
                    >
                        <h4
                            className="st-friends-profile-heading"
                            id="st-friends-profile-code-heading"
                        >
                            Mã kết bạn
                        </h4>
                        <button
                            type="button"
                            className="st-friends-profile-row"
                            onClick={() => void handleCopyCode()}
                        >
                            <span
                                className={`st-friends-profile-badge ${
                                    copiedCode ? 'st-tone-green' : 'st-tone-blue'
                                }`}
                                aria-hidden="true"
                            >
                                {copiedCode ? <Check size={17} /> : <Copy size={17} />}
                            </span>
                            <span className="st-friends-profile-row-copy">
                                <span className="st-friends-profile-row-title st-mono">
                                    {friend.friend_code}
                                </span>
                                <span className="st-friends-profile-row-sub">
                                    {copiedCode ? 'Đã sao chép mã kết bạn' : 'Nhấn để sao chép'}
                                </span>
                            </span>
                        </button>
                        {copyError ? (
                            <p className="st-hint st-hint--error" role="alert">
                                {copyError}
                            </p>
                        ) : null}
                    </section>
                ) : null}

                <section
                    className="st-friends-profile-group"
                    aria-labelledby="st-friends-profile-chat-heading"
                >
                    <h4
                        className="st-friends-profile-heading"
                        id="st-friends-profile-chat-heading"
                    >
                        Cuộc trò chuyện
                    </h4>
                    <button
                        type="button"
                        className="st-friends-profile-row"
                        disabled={isUnfriending || isUnavailable}
                        onClick={onRefresh}
                    >
                        <span className="st-friends-profile-badge st-tone-blue" aria-hidden="true">
                            <RefreshCw size={17} />
                        </span>
                        <span className="st-friends-profile-row-copy">
                            <span className="st-friends-profile-row-title">Làm mới tin nhắn</span>
                            <span className="st-friends-profile-row-sub">
                                Tải lại tin nhắn mới nhất
                            </span>
                        </span>
                    </button>

                    {confirmingUnfriend ? (
                        <div
                            className="st-friends-profile-confirm"
                            role="group"
                            aria-label="Xác nhận hủy kết bạn"
                        >
                            <p>
                                Hủy kết bạn với <strong>{friend.display_name}</strong>? Lịch sử trò
                                chuyện sẽ bị xóa và hai bạn sẽ không thể tiếp tục nhắn tin trừ khi
                                kết bạn lại.
                            </p>
                            {unfriendError ? (
                                <p className="st-hint st-hint--error" role="alert">
                                    {unfriendError}
                                </p>
                            ) : null}
                            <div className="st-friends-profile-confirm-actions">
                                <button
                                    type="button"
                                    className="st-btn"
                                    disabled={isUnfriending}
                                    onClick={() => {
                                        setConfirmingUnfriend(false);
                                        setUnfriendError(null);
                                    }}
                                >
                                    Hủy
                                </button>
                                <button
                                    type="button"
                                    className="st-btn st-btn--danger"
                                    disabled={isUnfriending || isUnavailable}
                                    onClick={() => void handleConfirmUnfriend()}
                                >
                                    {isUnfriending ? 'Đang hủy…' : 'Hủy kết bạn'}
                                </button>
                            </div>
                        </div>
                    ) : (
                        <button
                            type="button"
                            className={`st-friends-profile-row${!isUnavailable ? ' is-danger' : ''}`}
                            disabled={isUnfriending || isUnavailable}
                            onClick={() => setConfirmingUnfriend(true)}
                        >
                            <span
                                className={`st-friends-profile-badge ${
                                    !isUnavailable ? 'st-tone-red' : 'st-tone-neutral'
                                }`}
                                aria-hidden="true"
                            >
                                <UserMinus size={17} />
                            </span>
                            <span className="st-friends-profile-row-copy">
                                <span className="st-friends-profile-row-title">Hủy kết bạn</span>
                                <span className="st-friends-profile-row-sub">
                                    Xóa kết nối và lịch sử trò chuyện này
                                </span>
                            </span>
                        </button>
                    )}
                </section>

                <section
                    className="st-friends-profile-group"
                    aria-labelledby="st-friends-profile-privacy-heading"
                >
                    <h4
                        className="st-friends-profile-heading"
                        id="st-friends-profile-privacy-heading"
                    >
                        Quyền riêng tư
                    </h4>
                    <div className="st-friends-profile-about">
                        <span className="st-friends-profile-badge st-tone-blue" aria-hidden="true">
                            <Lock size={17} />
                        </span>
                        <p>
                            Cuộc trò chuyện riêng giữa hai bạn, được bảo vệ bằng mã khóa 4 chữ số
                            trong phiên đăng nhập hiện tại.
                        </p>
                    </div>
                </section>
            </div>
        </Sheet>
    );
}
