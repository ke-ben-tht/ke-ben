import { lazy, Suspense, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { Bell, BellOff, CheckCircle2, KeyRound, Lock, LogOut, Trash2, TriangleAlert, Volume2 } from 'lucide-react';
import { ApiError, apiClient } from '../../../shared/api/client';
import { registerPasskey, revokePasskeys, supportsPasskeys } from '../../../shared/api/passkeys';
import { InlineConfirmButton } from '../../../shared/components/ui/InlineConfirmButton';
import { Switch } from '../../../shared/components/ui/Switch';
import {
    playNotificationSound,
    syncActiveSoundPreferences,
} from '../../../shared/notifications/sound';
import {
    ensureWebPushSubscribed,
    getWebNotificationPermission,
    isDesktopNotificationSupported,
    type WebPushPermissionState,
} from '../../../shared/notifications/webPush';
import type { UserProfile } from '../../../shared/types/api';
import { SectionErrorBoundary } from '../../errors/AppErrorBoundary';
import { DEFAULT_QUICK_REPORT_LABEL } from '../shared/meta';
import { Notice, Sheet } from '../shared/ui';
import './SettingsSheet.css';

const PasscodeSheet = lazy(() =>
    import('../shared/PasscodeSheet').then((module) => ({ default: module.PasscodeSheet })),
);

const CUSTOM_LABEL_MAX = 40;

interface SettingsSheetProps {
    user: UserProfile;
    passcodeLocked?: boolean;
    onPasscodeUnlocked?: () => void;
    onClose: () => void;
    onUserUpdated: (user: UserProfile) => void;
    onLogout: () => void;
    loggingOut: boolean;
}

export function SettingsSheet({
    user,
    passcodeLocked = false,
    onPasscodeUnlocked,
    onClose,
    onUserUpdated,
    onLogout,
    loggingOut,
}: SettingsSheetProps) {
    const [quickReportLabel, setQuickReportLabel] = useState(user.prefs?.quick_report_label ?? '');
    const [silentVibrate, setSilentVibrate] = useState(user.prefs?.silent_vibrate === true);
    const [notificationSoundEnabled, setNotificationSoundEnabled] = useState(
        !(user.prefs?.notification_sound_off === true),
    );
    const [discreetNotifications, setDiscreetNotifications] = useState(
        user.prefs?.discreet_notifications === true,
    );
    const [pushPermission, setPushPermission] = useState<WebPushPermissionState>(() =>
        getWebNotificationPermission(),
    );
    const [pushSyncState, setPushSyncState] = useState<'unknown' | 'active' | 'desktop_only' | 'failed'>('unknown');
    const [pushBusy, setPushBusy] = useState(false);
    const [pushFeedback, setPushFeedback] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);
    const [savedMessage, setSavedMessage] = useState<string | null>(null);
    const [errorMessage, setErrorMessage] = useState<string | null>(null);
    const [securityAction, setSecurityAction] = useState<'unlock' | 'passcode' | 'passkey' | 'revoke-passkeys' | null>(null);
    const [securityMessage, setSecurityMessage] = useState<string | null>(null);
    const [securityError, setSecurityError] = useState<string | null>(null);
    const [revokingPasskeys, setRevokingPasskeys] = useState(false);
    const [savingNotificationPreferences, setSavingNotificationPreferences] = useState(false);
    const [notifyError, setNotifyError] = useState<string | null>(null);
    const notifyHeadingId = useId();
    const securityHeadingId = useId();
    const passkeyHintId = useId();
    const silentLabelId = useId();
    const soundLabelId = useId();
    const soundHintId = useId();
    const discreetLabelId = useId();
    const discreetHintId = useId();
    const savingRef = useRef(false);
    const savingNotificationPreferencesRef = useRef(false);
    const revokingPasskeysRef = useRef(false);
    const notificationPreferencesSequenceRef = useRef(0);
    const isMountedRef = useRef(true);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            notificationPreferencesSequenceRef.current += 1;
        };
    }, []);

    const quickTooLong = Array.from(quickReportLabel.trim()).length > CUSTOM_LABEL_MAX;
    const savedQuickLabel = (user.prefs?.quick_report_label ?? '').trim();
    const savedSilentVibrate = user.prefs?.silent_vibrate === true;
    const hasUnsavedPreferences =
        !passcodeLocked &&
        (quickReportLabel.trim() !== savedQuickLabel || silentVibrate !== savedSilentVibrate);
    const isBusy = saving || loggingOut || savingNotificationPreferences || pushBusy || revokingPasskeys;
    const displayName = user.name?.trim() || user.username || '';
    const passkeyHint = !supportsPasskeys()
        ? 'Passkey không khả dụng trên trang này.'
        : user.has_passcode ? null : 'Tạo mã khóa 4 chữ số trước khi thiết lập passkey.';

    const handleSave = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (passcodeLocked || savingRef.current || saving || quickTooLong) return;
        savingRef.current = true;
        setSaving(true);
        setSavedMessage(null);
        setErrorMessage(null);
        try {
            const updated = await apiClient.updatePreferences({
                quick_report_label: quickReportLabel.trim(),
                silent_vibrate: silentVibrate,
            });
            if (!isMountedRef.current) return;
            onUserUpdated(updated);
            setSavedMessage('Đã lưu.');
        } catch (error) {
            if (!isMountedRef.current) return;
            setErrorMessage(error instanceof ApiError ? error.message : 'Không lưu được tùy chọn.');
        } finally {
            savingRef.current = false;
            if (isMountedRef.current) {
                setSaving(false);
            }
        }
    };

    const handleEnableWebPush = async () => {
        if (passcodeLocked || pushBusy) return;
        setPushBusy(true);
        setPushFeedback(null);
        try {
            const res = await ensureWebPushSubscribed(apiClient);
            if (!isMountedRef.current) return;
            setPushPermission(res.permission);
            if (res.ok) {
                setPushSyncState(res.reason === 'desktop_only' ? 'desktop_only' : 'active');
                setPushFeedback(
                    res.reason === 'desktop_only'
                        ? 'Đã bật thông báo trình duyệt cho thiết bị này.'
                        : 'Đã bật thông báo đẩy cho thiết bị này.',
                );
            } else if (res.permission === 'denied') {
                setPushSyncState('failed');
                setPushFeedback('Trình duyệt đang chặn thông báo. Hãy mở Cài đặt trang web để cấp quyền.');
            } else if (res.permission === 'granted') {
                setPushSyncState('failed');
                if (res.reason === 'vapid_unconfigured') {
                    setPushFeedback('Đã cấp quyền thông báo trình duyệt, nhưng máy chủ chưa cấu hình thông báo nền.');
                } else if (res.reason === 'session_changed') {
                    setPushFeedback('Phiên đăng nhập vừa thay đổi. Hãy thử bật lại thông báo.');
                } else {
                    setPushFeedback('Đã cấp quyền thông báo trình duyệt, nhưng chưa đăng ký được thông báo nền trên máy chủ. Thử lại sau.');
                }
            } else {
                setPushSyncState('unknown');
                setPushFeedback('Chưa cấp quyền thông báo.');
            }
        } finally {
            if (isMountedRef.current) {
                setPushBusy(false);
            }
        }
    };

    const handleToggleNotificationSound = async (enabled: boolean) => {
        if (passcodeLocked || savingNotificationPreferencesRef.current) return;
        const requestSequence = notificationPreferencesSequenceRef.current + 1;
        notificationPreferencesSequenceRef.current = requestSequence;
        savingNotificationPreferencesRef.current = true;
        const previous = notificationSoundEnabled;
        setNotificationSoundEnabled(enabled);
        setNotifyError(null);
        setSavingNotificationPreferences(true);
        syncActiveSoundPreferences(user.id, !enabled);
        if (enabled) {
            playNotificationSound('pop', { force: true });
        }
        try {
            const updated = await apiClient.updatePreferences({ notification_sound_off: !enabled });
            if (!isMountedRef.current || notificationPreferencesSequenceRef.current !== requestSequence) return;
            onUserUpdated(updated);
        } catch (error) {
            if (!isMountedRef.current || notificationPreferencesSequenceRef.current !== requestSequence) return;
            setNotificationSoundEnabled(previous);
            syncActiveSoundPreferences(user.id, !previous);
            setNotifyError(error instanceof ApiError ? error.message : 'Không cập nhật được âm thanh.');
        } finally {
            if (notificationPreferencesSequenceRef.current === requestSequence) {
                savingNotificationPreferencesRef.current = false;
                if (isMountedRef.current) {
                    setSavingNotificationPreferences(false);
                }
            }
        }
    };

    const formatRevokePasskeysError = (error: unknown): string => {
        if (error instanceof ApiError && error.message) {
            return error.message;
        }
        return 'Không xóa được passkey. Hãy kiểm tra kết nối và thử lại.';
    };

    const handleRevokePasskeysConfirm = async () => {
        if (revokingPasskeysRef.current) return;
        setSecurityMessage(null);
        setSecurityError(null);
        if (user.has_passcode) {
            setSecurityAction('revoke-passkeys');
            return;
        }
        revokingPasskeysRef.current = true;
        setRevokingPasskeys(true);
        try {
            await apiClient.deletePasskeys();
            if (!isMountedRef.current) return;
            setSecurityMessage('Đã xóa tất cả passkey đã lưu.');
        } catch (error) {
            if (!isMountedRef.current) return;
            if (error instanceof ApiError && error.status === 422) {
                setSecurityAction('revoke-passkeys');
                return;
            }
            setSecurityError(formatRevokePasskeysError(error));
        } finally {
            revokingPasskeysRef.current = false;
            if (isMountedRef.current) {
                setRevokingPasskeys(false);
            }
        }
    };

    const handleToggleDiscreetNotifications = async (discreet: boolean) => {
        if (passcodeLocked || savingNotificationPreferencesRef.current) return;
        const requestSequence = notificationPreferencesSequenceRef.current + 1;
        notificationPreferencesSequenceRef.current = requestSequence;
        savingNotificationPreferencesRef.current = true;
        const previous = discreetNotifications;
        setDiscreetNotifications(discreet);
        setNotifyError(null);
        setSavingNotificationPreferences(true);
        try {
            const updated = await apiClient.updatePreferences({ discreet_notifications: discreet });
            if (!isMountedRef.current || notificationPreferencesSequenceRef.current !== requestSequence) return;
            onUserUpdated(updated);
        } catch (error) {
            if (!isMountedRef.current || notificationPreferencesSequenceRef.current !== requestSequence) return;
            setDiscreetNotifications(previous);
            setNotifyError(error instanceof ApiError ? error.message : 'Không cập nhật được tùy chọn kín đáo.');
        } finally {
            if (notificationPreferencesSequenceRef.current === requestSequence) {
                savingNotificationPreferencesRef.current = false;
                if (isMountedRef.current) {
                    setSavingNotificationPreferences(false);
                }
            }
        }
    };

    return (
        <Sheet
            title="Cài đặt"
            onClose={onClose}
            closeLabel="Xong"
            preventClose={isBusy}
            confirmBeforeClose={hasUnsavedPreferences}
            confirmDiscardText="Bạn có thay đổi tùy chỉnh chưa lưu. Bỏ thay đổi và đóng?"
        >
            <div className="st-settings">
                {passcodeLocked ? (
                    <Notice tone="neutral" icon={Lock} role="status">
                        <p>Mở khóa bằng mã 4 chữ số để thay đổi tùy chỉnh và thông báo.</p>
                        {onPasscodeUnlocked ? (
                            <button
                                type="button"
                                className="st-btn st-btn--primary"
                                onClick={() => setSecurityAction('unlock')}
                            >
                                Mở khóa cài đặt
                            </button>
                        ) : null}
                    </Notice>
                ) : null}

                <form className="st-settings-group" onSubmit={handleSave} noValidate>
                    <h3 className="st-settings-heading">Tùy chỉnh</h3>

                    <div className="st-field">
                        <label className="st-label" htmlFor="st-quick-label">
                            Tên nút báo nhanh
                        </label>
                        <input
                            id="st-quick-label"
                            className="st-input"
                            placeholder={DEFAULT_QUICK_REPORT_LABEL}
                            value={quickReportLabel}
                            disabled={passcodeLocked || saving}
                            onChange={(event) => {
                                setQuickReportLabel(event.target.value);
                                setSavedMessage(null);
                                setErrorMessage(null);
                            }}
                            aria-invalid={quickTooLong}
                            aria-describedby={quickTooLong ? 'st-quick-label-hint' : undefined}
                        />
                        {quickTooLong ? (
                            <p className="st-hint st-hint--error" id="st-quick-label-hint">
                                Tối đa {CUSTOM_LABEL_MAX} ký tự.
                            </p>
                        ) : null}
                    </div>

                    <div className="st-switch-row">
                        <span className="st-switch-title" id={silentLabelId}>
                            Tắt rung khi báo khẩn
                        </span>
                        <Switch
                            checked={silentVibrate}
                            disabled={passcodeLocked || saving}
                            ariaLabelledBy={silentLabelId}
                            onCheckedChange={(checked) => {
                                setSilentVibrate(checked);
                                setSavedMessage(null);
                                setErrorMessage(null);
                            }}
                        />
                    </div>

                    {savedMessage ? (
                        <Notice tone="green" icon={CheckCircle2} role="status">
                            <p>{savedMessage}</p>
                        </Notice>
                    ) : null}
                    {errorMessage ? (
                        <Notice tone="red" icon={TriangleAlert} role="alert">
                            <p>{errorMessage}</p>
                        </Notice>
                    ) : null}

                    <button
                        type="submit"
                        className="st-btn st-btn--primary st-btn--block"
                        disabled={passcodeLocked || saving || quickTooLong}
                    >
                        {saving ? 'Đang lưu…' : 'Lưu'}
                    </button>
                </form>

                <section className="st-settings-group" aria-labelledby={notifyHeadingId}>
                    <h3 id={notifyHeadingId} className="st-settings-heading">Thông báo</h3>

                    <div className="st-settings-rows">
                        <div className="st-switch-row st-settings-row">
                            <span className="st-check-copy">
                                <span className="st-switch-title" id={soundLabelId}>
                                    Âm thanh tin nhắn
                                </span>
                                <span className="st-hint" id={soundHintId}>
                                    Phát tiếng chuông nhẹ khi có tin nhắn mới
                                </span>
                            </span>
                            <Switch
                                checked={notificationSoundEnabled}
                                disabled={passcodeLocked || savingNotificationPreferences}
                                ariaLabelledBy={soundLabelId}
                                ariaDescribedBy={soundHintId}
                                onCheckedChange={(checked) => void handleToggleNotificationSound(checked)}
                            />
                        </div>

                        <div className="st-switch-row st-settings-row">
                            <span className="st-check-copy">
                                <span className="st-switch-title" id={discreetLabelId}>
                                    Thông báo kín đáo
                                </span>
                                <span className="st-hint" id={discreetHintId}>
                                    Ẩn tên và nội dung tin nhắn bạn bè; phản hồi hỗ trợ luôn được giữ kín
                                </span>
                            </span>
                            <Switch
                                checked={discreetNotifications}
                                disabled={passcodeLocked || savingNotificationPreferences}
                                ariaLabelledBy={discreetLabelId}
                                ariaDescribedBy={discreetHintId}
                                onCheckedChange={(checked) => void handleToggleDiscreetNotifications(checked)}
                            />
                        </div>
                    </div>

                    <div className="st-settings-inline-actions">
                        <button
                            type="button"
                            className="st-btn"
                            onClick={() => playNotificationSound('notify', { force: true })}
                        >
                            <Volume2 size={15} aria-hidden="true" />
                            Nghe thử âm thông báo
                        </button>
                        {isDesktopNotificationSupported() ? (
                            <button
                                type="button"
                                className="st-btn"
                                disabled={passcodeLocked || pushBusy || pushPermission === 'denied'}
                                onClick={() => void handleEnableWebPush()}
                            >
                                {pushPermission === 'denied' ? (
                                    <BellOff size={15} aria-hidden="true" />
                                ) : (
                                    <Bell size={15} aria-hidden="true" />
                                )}
                                {pushBusy
                                    ? 'Đang bật…'
                                    : pushPermission === 'denied'
                                      ? 'Đã chặn thông báo'
                                      : pushPermission === 'granted'
                                        ? pushSyncState === 'failed'
                                            ? 'Thử đăng ký lại thông báo nền'
                                            : pushSyncState === 'desktop_only'
                                              ? 'Thông báo trình duyệt: Đã bật'
                                              : 'Thông báo đẩy: Đã bật'
                                        : 'Bật thông báo đẩy'}
                            </button>
                        ) : null}
                    </div>
                    {notifyError ? (
                        <Notice tone="red" icon={TriangleAlert} role="alert">
                            <p>{notifyError}</p>
                        </Notice>
                    ) : null}
                    {pushFeedback ? (
                        <p className="st-hint" role="status">{pushFeedback}</p>
                    ) : null}
                </section>

                <section className="st-settings-group" aria-labelledby={securityHeadingId}>
                    <h3 id={securityHeadingId} className="st-settings-heading">Bảo mật</h3>
                    <dl className="st-settings-facts">
                        <div>
                            <dt>Mã khóa 4 chữ số</dt>
                            <dd>{user.has_passcode ? 'Đã bật' : 'Chưa đặt'}</dd>
                        </div>
                    </dl>
                    {securityMessage ? (
                        <Notice tone="green" icon={CheckCircle2} role="status">
                            <p>{securityMessage}</p>
                        </Notice>
                    ) : null}
                    {securityError ? (
                        <Notice tone="red" icon={TriangleAlert} role="alert">
                            <p>{securityError}</p>
                        </Notice>
                    ) : null}
                    <button
                        type="button"
                        className="st-btn st-btn--block"
                        onClick={() => {
                            setSecurityMessage(null);
                            setSecurityError(null);
                            setSecurityAction('passcode');
                        }}
                    >
                        <Lock size={16} aria-hidden="true" />
                        {user.has_passcode ? 'Đổi mã khóa' : 'Tạo mã khóa'}
                    </button>
                    <div className="st-field">
                        <button
                            type="button"
                            className="st-btn st-btn--block"
                            disabled={passkeyHint !== null}
                            aria-describedby={passkeyHint ? passkeyHintId : undefined}
                            onClick={() => {
                                setSecurityMessage(null);
                                setSecurityError(null);
                                setSecurityAction('passkey');
                            }}
                        >
                            <KeyRound size={16} aria-hidden="true" />
                            Thiết lập passkey
                        </button>
                        {passkeyHint ? <p id={passkeyHintId} className="st-hint">{passkeyHint}</p> : null}
                    </div>
                    {user.has_passcode ? (
                        <InlineConfirmButton
                            fullWidth
                            label="Xóa tất cả passkey đã lưu"
                            icon={<Trash2 size={16} aria-hidden="true" />}
                            prompt="Xóa tất cả passkey đã lưu trên tài khoản này?"
                            confirmLabel="Xóa passkey"
                            cancelLabel="Hủy"
                            pendingLabel="Đang xóa passkey…"
                            pending={revokingPasskeys}
                            onConfirm={handleRevokePasskeysConfirm}
                        />
                    ) : null}
                </section>

                <div className="st-settings-group">
                    <h3 className="st-settings-heading">Tài khoản</h3>
                    <dl className="st-settings-facts">
                        <div>
                            <dt>Tên</dt>
                            <dd>{displayName}</dd>
                        </div>
                    </dl>

                    <InlineConfirmButton
                        fullWidth
                        label="Đăng xuất"
                        icon={<LogOut size={16} aria-hidden="true" />}
                        prompt="Đăng xuất khỏi thiết bị này?"
                        confirmLabel="Đăng xuất"
                        cancelLabel="Hủy"
                        pendingLabel="Đang đăng xuất…"
                        pending={loggingOut}
                        onConfirm={onLogout}
                    />
                </div>
            </div>
            {securityAction === 'unlock' ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="settings-passcode-unlock"
                    label="mã khóa"
                    onDismiss={() => setSecurityAction(null)}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang tải mã khóa…</div>}>
                        <PasscodeSheet
                            mode="unlock"
                            reason="Nhập mã 4 số để thay đổi cài đặt."
                            onClose={() => setSecurityAction(null)}
                            onUnlocked={() => {
                                onPasscodeUnlocked?.();
                            }}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : securityAction === 'passcode' ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="settings-passcode-manage"
                    label="mã khóa"
                    onDismiss={() => setSecurityAction(null)}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang tải mã khóa…</div>}>
                        <PasscodeSheet
                            mode={user.has_passcode ? 'change' : 'setup'}
                            onClose={() => setSecurityAction(null)}
                            onUnlocked={onPasscodeUnlocked}
                            onUserUpdated={(updated) => {
                                onUserUpdated(updated);
                                setSecurityMessage(
                                    user.has_passcode ? 'Đã cập nhật mã khóa 4 chữ số.' : 'Đã tạo mã khóa 4 chữ số.',
                                );
                            }}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : securityAction === 'passkey' ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="settings-passcode-passkey"
                    label="mã khóa"
                    onDismiss={() => setSecurityAction(null)}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang tải mã khóa…</div>}>
                        <PasscodeSheet
                            mode="unlock"
                            reason="Nhập mã 4 số để thiết lập passkey."
                            verifyCode={registerPasskey}
                            onClose={() => setSecurityAction(null)}
                            onUnlocked={() => setSecurityMessage('Đã thiết lập passkey.')}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : securityAction === 'revoke-passkeys' ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="settings-passcode-revoke-passkeys"
                    label="mã khóa"
                    onDismiss={() => setSecurityAction(null)}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang tải mã khóa…</div>}>
                        <PasscodeSheet
                            mode="unlock"
                            reason="Nhập mã 4 số để xóa tất cả passkey đã lưu."
                            verifyCode={revokePasskeys}
                            formatVerifyError={formatRevokePasskeysError}
                            onClose={() => setSecurityAction(null)}
                            onUnlocked={() => setSecurityMessage('Đã xóa tất cả passkey đã lưu.')}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}
        </Sheet>
    );
}
