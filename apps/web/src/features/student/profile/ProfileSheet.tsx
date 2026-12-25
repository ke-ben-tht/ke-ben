import { useEffect, useRef, useState } from 'react';
import {
    Building2,
    Check,
    ChevronDown,
    ChevronUp,
    Loader2,
    Monitor,
    QrCode,
    RefreshCw,
    ScanLine,
    TriangleAlert,
} from 'lucide-react';
import { CopyButton } from '../../../shared/components/ui/CopyButton';
import { Disclosure } from '../../../shared/components/ui/Disclosure';
import { detectDeviceCapabilities } from '../../../shared/device';
import { apiClient } from '../../../shared/api/client';
import type { UserProfile } from '../../../shared/types/api';
import type { QRCodeSvgData } from '../friends/qrUtils';
import { Sheet } from '../shared/ui';
import { useScreenWakeLock } from '../shared/useScreenWakeLock';
import { AVATAR_PRESETS, getAvatarPreset } from './avatarPresets';
import './ProfileSheet.css';

const QR_DARK_COLOR = '#111111';
const QR_LIGHT_COLOR = '#ffffff';

type QRUtilsModule = typeof import('../friends/qrUtils');

let cachedQRUtilsModule: QRUtilsModule | null = null;

interface ProfileSheetProps {
    user: UserProfile;
    initialShowQR?: boolean;
    canScanQR?: boolean;
    onClose: () => void;
    onOpenScanner?: () => void;
    onUserUpdated?: (user: UserProfile) => void;
}

export function ProfileSheet({
    user,
    initialShowQR = false,
    canScanQR = detectDeviceCapabilities().supportsQRScanning,
    onClose,
    onOpenScanner,
    onUserUpdated,
}: ProfileSheetProps) {
    const [copiedAnnouncement, setCopiedAnnouncement] = useState('');
    const [copyError, setCopyError] = useState<string | null>(null);
    const friendCode = user.friend_code?.trim().toUpperCase() || '';
    const [qrVisible, setQrVisible] = useState(() => Boolean(initialShowQR && friendCode));
    const [qrCodeData, setQrCodeData] = useState<QRCodeSvgData | null>(() => {
        if (!initialShowQR || !friendCode || !cachedQRUtilsModule) {
            return null;
        }
        return cachedQRUtilsModule.buildFriendQRSvgData(friendCode);
    });
    const [qrLoading, setQrLoading] = useState(
        () => Boolean(initialShowQR && friendCode && !cachedQRUtilsModule),
    );
    const [qrError, setQrError] = useState(false);
    const [qrRetryNonce, setQrRetryNonce] = useState(0);
    const copyTimerRef = useRef<number | null>(null);
    const avatarToggleRef = useRef<HTMLButtonElement>(null);
    const [avatarDraft, setAvatarDraft] = useState<string | null>(null);
    const [avatarSaving, setAvatarSaving] = useState(false);
    const [avatarError, setAvatarError] = useState(false);

    const displayName = user.name?.trim() || user.username || 'Bạn';
    const username = user.username?.trim() || '';
    const schoolName = user.school_name?.trim() || '';
    const avatarInitial = Array.from(displayName.trim())[0]?.toUpperCase() || '?';
    const savedAvatar = getAvatarPreset(user.prefs.avatar_id);
    const previewAvatar = getAvatarPreset(avatarDraft ?? savedAvatar.id);

    const saveAvatar = async () => {
        if (!onUserUpdated || avatarDraft === null || avatarSaving || avatarDraft === savedAvatar.id) return;
        const token = apiClient.getToken();
        setAvatarSaving(true);
        setAvatarError(false);
        try {
            const updated = await apiClient.updatePreferences({ avatar_id: avatarDraft });
            if (apiClient.getToken() !== token || updated.id !== user.id) return;
            if ((updated.prefs.avatar_id ?? '') !== avatarDraft) {
                setAvatarError(true);
                return;
            }
            onUserUpdated(updated);
            setAvatarDraft(null);
            window.requestAnimationFrame(() => avatarToggleRef.current?.focus());
        } catch {
            setAvatarError(true);
        } finally {
            setAvatarSaving(false);
        }
    };

    useEffect(() => {
        if (!friendCode || !qrVisible) {
            setQrCodeData(null);
            setQrLoading(false);
            setQrError(false);
            return;
        }
        if (cachedQRUtilsModule) {
            setQrCodeData(cachedQRUtilsModule.buildFriendQRSvgData(friendCode));
            setQrLoading(false);
            setQrError(false);
            return;
        }
        let cancelled = false;
        setQrLoading(true);
        setQrError(false);
        void import('../friends/qrUtils')
            .then((module) => {
                cachedQRUtilsModule = module;
                if (cancelled) {
                    return;
                }
                setQrCodeData(module.buildFriendQRSvgData(friendCode));
                setQrLoading(false);
            })
            .catch(() => {
                if (!cancelled) {
                    setQrLoading(false);
                    setQrError(true);
                }
            });
        return () => {
            cancelled = true;
        };
    }, [friendCode, qrVisible, qrRetryNonce]);

    useScreenWakeLock(Boolean(qrVisible && friendCode));

    useEffect(() => {
        return () => {
            if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
            }
        };
    }, []);

    const handleCopiedFriendCode = () => {
        setCopyError(null);
        setCopiedAnnouncement('Đã sao chép mã kết bạn');
        if (copyTimerRef.current !== null) {
            window.clearTimeout(copyTimerRef.current);
        }
        copyTimerRef.current = window.setTimeout(() => {
            copyTimerRef.current = null;
            setCopiedAnnouncement('');
        }, 2000);
    };

    const handleCopyFriendCodeError = () => {
        setCopyError('Không thể sao chép tự động. Hãy chọn và chép mã thủ công.');
    };

    return (
        <Sheet title="Hồ sơ của bạn" onClose={onClose} closeLabel="Đóng">
            <div className="st-profile">
                <section className="st-profile-identity" aria-label="Thông tin tài khoản">
                    <span className="st-profile-avatar" aria-hidden="true">
                        {previewAvatar.src ? (
                            <img src={previewAvatar.src} alt="" width={48} height={48} loading="lazy" decoding="async" />
                        ) : (
                            avatarInitial
                        )}
                    </span>
                    <div className="st-profile-meta">
                        <h3 className="st-profile-name">{displayName}</h3>
                        {username ? <p className="st-profile-handle">@{username}</p> : null}
                        {schoolName ? (
                            <p className="st-profile-school">
                                <Building2 size={14} aria-hidden="true" />
                                <span>{schoolName}</span>
                            </p>
                        ) : null}
                        {onUserUpdated ? (
                            <button
                                type="button"
                                ref={avatarToggleRef}
                                className="st-btn st-btn--ghost st-btn--sm st-profile-avatar-toggle"
                                aria-expanded={avatarDraft !== null}
                                aria-controls="st-profile-avatar-picker"
                                disabled={avatarSaving}
                                onClick={() => {
                                    setAvatarError(false);
                                    setAvatarDraft(avatarDraft === null ? savedAvatar.id : null);
                                }}
                            >
                                {avatarDraft === null ? 'Đổi ảnh đại diện' : 'Hủy đổi ảnh'}
                            </button>
                        ) : null}
                    </div>
                </section>

                <Disclosure open={avatarDraft !== null}>
                    <section id="st-profile-avatar-picker" className="st-profile-avatar-picker" aria-label="Chọn ảnh đại diện">
                        <div className="st-profile-avatar-grid">
                            {AVATAR_PRESETS.map((option) => (
                                <button
                                    key={option.id}
                                    type="button"
                                    className="st-profile-avatar-choice"
                                    aria-pressed={previewAvatar.id === option.id}
                                    disabled={avatarSaving}
                                    onClick={() => {
                                        setAvatarDraft(option.id);
                                        setAvatarError(false);
                                    }}
                                >
                                    <span className="st-profile-avatar st-profile-avatar--choice" aria-hidden="true">
                                        {option.src ? (
                                            <img src={option.src} alt="" width={48} height={48} loading="lazy" decoding="async" />
                                        ) : (
                                            avatarInitial
                                        )}
                                        {previewAvatar.id === option.id ? <Check size={14} className="st-profile-avatar-check" /> : null}
                                    </span>
                                    <span>{option.label}</span>
                                </button>
                            ))}
                        </div>
                        <button
                            type="button"
                            className="st-btn st-btn--primary st-btn--block"
                            disabled={avatarSaving || previewAvatar.id === savedAvatar.id}
                            onClick={() => void saveAvatar()}
                        >
                            {avatarSaving ? 'Đang lưu…' : 'Lưu ảnh đại diện'}
                        </button>
                        {avatarError ? <p className="st-hint st-hint--error" role="alert">Không lưu được ảnh đại diện. Thử lại nhé.</p> : null}
                    </section>
                </Disclosure>

                <section className="st-profile-card" aria-labelledby="st-profile-friend-code-heading">
                    <div className="st-profile-card-head">
                        <span className="st-profile-eyebrow" id="st-profile-friend-code-heading">
                            Mã kết bạn
                        </span>
                    </div>
                    <div className="st-profile-code-row">
                        <span className="st-profile-code st-mono" data-testid="profile-friend-code">
                            {friendCode || 'Chưa có mã kết bạn'}
                        </span>
                        <CopyButton
                            value={friendCode}
                            label="Sao chép"
                            copiedLabel="Đã sao chép"
                            size="md"
                            disabled={!friendCode}
                            onCopied={handleCopiedFriendCode}
                            onCopyError={handleCopyFriendCodeError}
                        />
                    </div>
                    <span className="sr-only" role="status" aria-live="polite">
                        {copiedAnnouncement}
                    </span>
                    {copyError ? (
                        <p className="st-hint st-hint--error" role="alert">
                            {copyError}
                        </p>
                    ) : null}
                </section>

                <section className="st-profile-qr-section" aria-label="Mã QR kết bạn">
                    <button
                        type="button"
                        className={`st-profile-qr-toggle${qrVisible ? ' is-open' : ''}`}
                        disabled={!friendCode}
                        aria-expanded={qrVisible}
                        aria-controls="st-profile-qr-panel"
                        onClick={() => setQrVisible((previous) => !previous)}
                    >
                        <span className="st-profile-qr-toggle-icon" aria-hidden="true">
                            <QrCode size={20} />
                        </span>
                        <span className="st-profile-qr-toggle-copy">
                            <span className="st-profile-qr-toggle-title">
                                {qrVisible ? 'Ẩn mã QR kết bạn' : 'Hiện mã QR kết bạn'}
                            </span>
                        </span>
                        {qrVisible ? (
                            <ChevronUp size={18} className="st-muted" aria-hidden="true" />
                        ) : (
                            <ChevronDown size={18} className="st-muted" aria-hidden="true" />
                        )}
                    </button>

                    <Disclosure open={qrVisible}>
                        <div className="st-profile-qr-panel" id="st-profile-qr-panel">
                            <div className="st-profile-qr-frame">
                                {qrCodeData ? (
                                    <svg
                                        className="st-profile-qr-svg"
                                        width={216}
                                        height={216}
                                        viewBox={`0 0 ${qrCodeData.viewBoxSize} ${qrCodeData.viewBoxSize}`}
                                        role="img"
                                        aria-label={`Mã QR kết bạn ${friendCode}`}
                                        shapeRendering="crispEdges"
                                    >
                                        <rect
                                            width={qrCodeData.viewBoxSize}
                                            height={qrCodeData.viewBoxSize}
                                            fill={QR_LIGHT_COLOR}
                                        />
                                        <path d={qrCodeData.pathData} fill={QR_DARK_COLOR} />
                                    </svg>
                                ) : qrLoading ? (
                                    <div className="st-profile-qr-loading" role="status">
                                        <Loader2 size={24} className="icon-spin" aria-hidden="true" />
                                        <span className="sr-only">Đang tạo mã QR…</span>
                                    </div>
                                ) : qrError ? (
                                    <div className="st-profile-qr-error" role="alert">
                                        <TriangleAlert size={22} aria-hidden="true" />
                                        <p>Không tạo được mã QR.</p>
                                        <button
                                            type="button"
                                            className="st-btn st-btn--sm"
                                            onClick={() => setQrRetryNonce((count) => count + 1)}
                                        >
                                            <RefreshCw size={14} aria-hidden="true" />
                                            Thử lại
                                        </button>
                                    </div>
                                ) : null}
                            </div>
                        </div>
                    </Disclosure>
                </section>

                {canScanQR && onOpenScanner ? (
                    <button
                        type="button"
                        className="st-btn st-btn--primary st-btn--block st-btn--lg"
                        onClick={onOpenScanner}
                    >
                        <ScanLine size={18} aria-hidden="true" />
                        Quét mã QR bạn bè
                    </button>
                ) : (
                    <div className="st-profile-device-note" role="note">
                        <span className="st-profile-device-note-icon" aria-hidden="true">
                            <Monitor size={17} />
                        </span>
                        <p>Máy tính chỉ hỗ trợ hiện mã QR.</p>
                    </div>
                )}
            </div>
        </Sheet>
    );
}
