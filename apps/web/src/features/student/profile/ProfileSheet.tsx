import { useEffect, useRef, useState } from 'react';
import {
    Building2,
    ChevronDown,
    ChevronUp,
    Loader2,
    Monitor,
    QrCode,
    RefreshCw,
    ScanLine,
    TriangleAlert,
} from 'lucide-react';
import { CopyButton } from '../../../shared/components/arc/CopyButton';
import { Disclosure } from '../../../shared/components/arc/Disclosure';
import { detectDeviceCapabilities } from '../../../shared/device';
import type { UserProfile } from '../../../shared/types/api';
import type { QRCodeSvgData } from '../friends/qrUtils';
import { Sheet } from '../shared/ui';
import './ProfileSheet.css';

const QR_DARK_COLOR = '#111111';
const QR_LIGHT_COLOR = '#ffffff';

type QRUtilsModule = typeof import('../friends/qrUtils');

let cachedQRUtilsModule: QRUtilsModule | null = null;

interface ScreenWakeLockSentinelLike {
    released?: boolean;
    release(): Promise<void>;
    addEventListener?: (type: 'release', listener: () => void) => void;
    removeEventListener?: (type: 'release', listener: () => void) => void;
}

interface WakeLockNavigatorLike {
    wakeLock?: {
        request(type: 'screen'): Promise<ScreenWakeLockSentinelLike>;
    };
}

interface ProfileSheetProps {
    user: UserProfile;
    initialShowQR?: boolean;
    canScanQR?: boolean;
    onClose: () => void;
    onOpenScanner?: () => void;
}

export function ProfileSheet({
    user,
    initialShowQR = false,
    canScanQR = detectDeviceCapabilities().supportsQRScanning,
    onClose,
    onOpenScanner,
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

    const displayName = user.name?.trim() || user.username || 'Bạn';
    const username = user.username?.trim() || '';
    const schoolName = user.school_name?.trim() || '';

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

    useEffect(() => {
        if (!qrVisible || !friendCode) {
            return;
        }
        const wakeLockApi = (navigator as unknown as WakeLockNavigatorLike).wakeLock;
        if (!wakeLockApi || typeof wakeLockApi.request !== 'function') {
            return;
        }
        let disposed = false;
        let requestSeq = 0;
        let activeSentinel: ScreenWakeLockSentinelLike | null = null;
        let activeReleaseCleanup: (() => void) | null = null;

        const detachActiveSentinel = () => {
            activeReleaseCleanup?.();
            activeReleaseCleanup = null;
            const sentinel = activeSentinel;
            activeSentinel = null;
            return sentinel;
        };

        const releaseLock = () => {
            requestSeq += 1;
            const sentinel = detachActiveSentinel();
            if (sentinel && !sentinel.released) {
                void sentinel.release().catch(() => {});
            }
        };

        const acquireLock = () => {
            if (disposed || document.hidden || (activeSentinel && !activeSentinel.released)) {
                return;
            }
            requestSeq += 1;
            const currentRequestSeq = requestSeq;
            void wakeLockApi
                .request('screen')
                .then((sentinel) => {
                    if (disposed || document.hidden || currentRequestSeq !== requestSeq) {
                        if (!sentinel.released) {
                            void sentinel.release().catch(() => {});
                        }
                        return;
                    }
                    if (sentinel.released) {
                        return;
                    }
                    const previousSentinel = detachActiveSentinel();
                    if (
                        previousSentinel &&
                        previousSentinel !== sentinel &&
                        !previousSentinel.released
                    ) {
                        void previousSentinel.release().catch(() => {});
                    }
                    activeSentinel = sentinel;
                    if (typeof sentinel.addEventListener === 'function') {
                        const handleSentinelRelease = () => {
                            if (activeSentinel === sentinel) {
                                activeSentinel = null;
                                activeReleaseCleanup = null;
                            }
                        };
                        sentinel.addEventListener('release', handleSentinelRelease);
                        activeReleaseCleanup = () => {
                            sentinel.removeEventListener?.('release', handleSentinelRelease);
                        };
                    }
                })
                .catch(() => {});
        };

        const handleVisibilityChange = () => {
            if (document.hidden) {
                releaseLock();
            } else {
                acquireLock();
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);
        acquireLock();

        return () => {
            disposed = true;
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            releaseLock();
        };
    }, [friendCode, qrVisible]);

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
                        {Array.from(displayName.trim())[0]?.toUpperCase() || '?'}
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
                    </div>
                </section>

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
                                        <Loader2 size={24} className="st-spin" aria-hidden="true" />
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
