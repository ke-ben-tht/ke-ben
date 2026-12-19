import {
    memo,
    useCallback,
    useDeferredValue,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type FormEvent,
} from 'react';
import {
    AlertCircle,
    Ban,
    Building2,
    CheckCircle2,
    Dices,
    Eye,
    EyeOff,
    KeyRound,
    Lock,
    RefreshCw,
    Search,
    UserCheck,
    UserPlus,
    Users,
    X,
} from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../../shared/api/client';
import { CopyButton, type CopyErrorReason } from '../../../shared/components/ui/CopyButton';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
import { prefersReducedMotion } from '../../../shared/motion';
import { normalizeSearchVI } from '../../../shared/ux';
import {
    formatDateTimeVI,
    formatSchoolDisplay,
    formatShortDateVI,
    getUserRoleLabel,
    type AdminCreatableRole,
    type AdminManagedUser,
    type School,
    type UserProfile,
    type UserRole,
} from '../../../shared/types/api';
import { formatCooldownErrorMessage, useRetryCooldown } from '../useRetryCooldown';
import './admin.css';

interface AdminUsersViewProps {
    user: UserProfile;
    schools: School[];
    schoolsLoading?: boolean;
    schoolsError?: string | null;
    onRefreshSchools?: () => void;
    refreshNonce?: number;
    active?: boolean;
    client?: ApiClient;
}

const ADMIN_USERS_SERVER_LIMIT = 200;
const CREDENTIAL_BANNER_TTL_MS = 120_000;
const EMPTY_USER_LIST: AdminManagedUser[] = [];

function matchesAdminUserScope(
    item: AdminManagedUser,
    roleFilter: UserRole | '',
    schoolFilter: string,
): boolean {
    if (roleFilter && item.role !== roleFilter) {
        return false;
    }
    if (
        schoolFilter &&
        item.school_id !== schoolFilter &&
        !(item.school_ids ?? []).includes(schoolFilter)
    ) {
        return false;
    }
    return true;
}

type RowBusyAction = {
    userId: string;
    mode: 'status' | 'password' | 'schools';
} | null;

type ActiveRowAction =
    | { userId: string; mode: 'password' }
    | { userId: string; mode: 'schools' }
    | { userId: string; mode: 'confirm_disable' }
    | null;

const CREATABLE_ROLE_OPTIONS: ReadonlyArray<{
    value: AdminCreatableRole;
    label: string;
    hint: string;
}> = [
    {
        value: 'school_staff',
        label: 'Nhà trường',
        hint: 'Xem vụ việc chuyển về trường và thống kê trường.',
    },
    {
        value: 'counselor',
        label: 'Tư vấn viên',
        hint: 'Tiếp nhận, phân mức và nhắn tin ẩn danh với học sinh.',
    },
    {
        value: 'student',
        label: 'Học sinh',
        hint: 'Gửi báo cáo, ghi cảm xúc và dùng trợ lý AI.',
    },
];

function getUserAvatarInitial(item: AdminManagedUser): string {
    const source = item.name?.trim() || item.username.trim() || 'U';
    return ([...source][0] ?? 'U').toLocaleUpperCase('vi-VN');
}

const USERNAME_PATTERN = /^[a-z0-9_.-]{3,32}$/;
const PASSWORD_GEN_ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789';
const utf8Encoder = new TextEncoder();

function utf8ByteLength(value: string): number {
    return utf8Encoder.encode(value).length;
}

export function generateSecurePassword(length = 12): string {
    if (length <= 0) {
        return '';
    }
    const alphabetLength = PASSWORD_GEN_ALPHABET.length;
    const maxValid = 256 - (256 % alphabetLength);
    const hasCrypto =
        typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function';
    const chunkSize = Math.min(256, Math.max(16, length * 2));
    const bytes = new Uint8Array(chunkSize);
    let output = '';

    while (output.length < length) {
        if (hasCrypto) {
            crypto.getRandomValues(bytes);
        } else {
            for (let index = 0; index < bytes.length; index += 1) {
                bytes[index] = Math.floor(Math.random() * 256);
            }
        }
        for (let index = 0; index < bytes.length && output.length < length; index += 1) {
            const byte = bytes[index];
            if (byte >= maxValid) {
                continue;
            }
            output += PASSWORD_GEN_ALPHABET[byte % alphabetLength];
        }
    }
    return output;
}

interface OneTimeCredential {
    username: string;
    password: string;
    summary: string;
}

type CreateInvalidField = 'username' | 'password' | 'name' | 'school' | null;
type StatusFilter = '' | 'active' | 'disabled';

const EMPTY_STRING_LIST: string[] = [];
const EMPTY_STRING_SET: ReadonlySet<string> = new Set();
const EMPTY_SCHOOL_LIST: School[] = [];

interface AdminUserRowProps {
    item: AdminManagedUser;
    schoolsById: Map<string, School>;
    schools: School[];
    scopedSchoolId: string;
    anyBusy: boolean;
    busyMode: 'status' | 'password' | 'schools' | null;
    rowCooldownSeconds: number;
    activeDrawerMode: 'password' | 'schools' | 'confirm_disable' | null;
    rowDrawerError: string | null;
    resetPasswordDraft: string;
    showResetPassword: boolean;
    assignSchoolsDraft: string[];
    assignSchoolsDraftSet: ReadonlySet<string>;
    assignSchoolSearch: string;
    filteredAssignSchools: School[];
    onOpenSchoolsDrawer: (target: AdminManagedUser, trigger: HTMLButtonElement | null) => void;
    onOpenPasswordDrawer: (target: AdminManagedUser, trigger: HTMLButtonElement | null) => void;
    onOpenDisableConfirmDrawer: (target: AdminManagedUser, trigger: HTMLButtonElement | null) => void;
    onToggleUserStatus: (target: AdminManagedUser) => void;
    onCloseRowDrawer: (restoreFocus: boolean) => void;
    onRegisterDrawerNode: (drawerKey: string, element: HTMLElement | null) => void;
    onResetPasswordSubmit: (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => void;
    onGenerateResetPassword: () => void;
    onResetPasswordDraftChange: (value: string) => void;
    onToggleShowResetPassword: () => void;
    onSaveCounselorSchools: (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => void;
    onAssignSchoolSearchChange: (value: string) => void;
    onSelectAllAssignSchools: () => void;
    onClearAssignSchools: () => void;
    onToggleAssignSchool: (schoolId: string) => void;
}

const AdminUserRow = memo(function AdminUserRow({
    item,
    schoolsById,
    schools,
    scopedSchoolId,
    anyBusy,
    busyMode,
    rowCooldownSeconds,
    activeDrawerMode,
    rowDrawerError,
    resetPasswordDraft,
    showResetPassword,
    assignSchoolsDraft,
    assignSchoolsDraftSet,
    assignSchoolSearch,
    filteredAssignSchools,
    onOpenSchoolsDrawer,
    onOpenPasswordDrawer,
    onOpenDisableConfirmDrawer,
    onToggleUserStatus,
    onCloseRowDrawer,
    onRegisterDrawerNode,
    onResetPasswordSubmit,
    onGenerateResetPassword,
    onResetPasswordDraftChange,
    onToggleShowResetPassword,
    onSaveCounselorSchools,
    onAssignSchoolSearchChange,
    onSelectAllAssignSchools,
    onClearAssignSchools,
    onToggleAssignSchool,
}: AdminUserRowProps) {
    const assignedSchoolNames =
        item.role === 'counselor'
            ? (item.school_ids ?? []).map((id) => schoolsById.get(id)?.name ?? id)
            : item.school_id
                ? [schoolsById.get(item.school_id)?.name ?? item.school_id]
                : [];
    const canManageAccount = item.role !== 'admin';
    const canAssignSchools = item.role === 'counselor' && !scopedSchoolId;
    const isStatusBusy = busyMode === 'status';
    const isPasswordBusy = busyMode === 'password';
    const isSchoolsBusy = busyMode === 'schools';
    const isResettingPassword = activeDrawerMode === 'password';
    const isEditingSchools = activeDrawerMode === 'schools';
    const isConfirmingDisable = activeDrawerMode === 'confirm_disable';
    const isCoolingDown = rowCooldownSeconds > 0;
    const displayedRowError = rowDrawerError
        ? formatCooldownErrorMessage(rowDrawerError, rowCooldownSeconds)
        : null;
    const passwordErrorId = `user-password-error-${item.id}`;
    const isUnassignedCounselor = item.role === 'counselor' && assignedSchoolNames.length === 0;
    const isDisabled = item.status === 'disabled';
    const hasAssignSchoolSearch = assignSchoolSearch.trim() !== '';
    const hasSelectedVisibleAssignSchool = filteredAssignSchools.some((school) =>
        assignSchoolsDraftSet.has(school.id),
    );

    return (
        <tbody
            className={`admin-user-row-group${activeDrawerMode ? ' admin-user-row-group--expanded' : ''}${isDisabled ? ' admin-user-row-group--disabled' : ''}`}
        >
            <tr
                className={`admin-user-row${activeDrawerMode ? ' admin-user-row--expanded' : ''}${isDisabled ? ' admin-user-row--disabled' : ''}`}
            >
                <th scope="row" className="admin-user-cell admin-user-cell--identity">
                    <div className="admin-user-row-left">
                        <span
                            className={`admin-user-avatar${isDisabled ? ' admin-user-avatar--disabled' : ''}`}
                            aria-hidden="true"
                        >
                            {getUserAvatarInitial(item)}
                        </span>

                        <div className="admin-user-row-main">
                            <div className="admin-user-identity">
                                <span className="font-tabular admin-user-username">{item.username}</span>
                                {item.name ? (
                                    <span className="admin-user-name">{item.name}</span>
                                ) : null}
                            </div>
                        </div>
                    </div>
                </th>

                <td className="admin-user-cell admin-user-cell--role">
                    <div className="admin-user-meta">
                        <span className="admin-role-label">
                            {getUserRoleLabel(item.role)}
                        </span>
                        <span
                            className={`admin-user-school-wrap${isUnassignedCounselor ? ' admin-user-school-wrap--warn' : ''}`}
                        >
                            {isUnassignedCounselor ? (
                                <AlertCircle size={12} aria-hidden="true" />
                            ) : null}
                            <span className="admin-user-schools">
                                {assignedSchoolNames.length > 0
                                    ? assignedSchoolNames.join(', ')
                                    : item.role === 'admin'
                                        ? 'Toàn hệ thống'
                                        : 'Chưa gắn trường'}
                            </span>
                        </span>
                    </div>
                </td>

                <td className="admin-user-cell admin-user-cell--status">
                    <div className="admin-user-row-status">
                        <span
                            className={`admin-status-badge${isDisabled ? ' admin-status-badge--disabled admin-status-badge--disabled-pill' : ' admin-status-badge--quiet'}`}
                        >
                            {isDisabled ? 'Đã khóa' : 'Hoạt động'}
                        </span>
                        {item.created_at ? (
                            <span
                                className="font-tabular admin-user-created"
                                title={formatDateTimeVI(item.created_at)}
                            >
                                {formatShortDateVI(item.created_at)}
                            </span>
                        ) : null}
                    </div>
                </td>

                <td className="admin-user-cell admin-user-cell--actions">
                    {canManageAccount ? (
                        <div className="admin-row-actions admin-user-row-actions">
                            {canAssignSchools ? (
                                <button
                                    type="button"
                                    className={`btn btn-ghost btn-sm${isEditingSchools ? ' admin-action-active' : ''}`}
                                    aria-expanded={isEditingSchools}
                                    aria-controls={`user-schools-drawer-${item.id}`}
                                    disabled={anyBusy}
                                    onClick={(event) => onOpenSchoolsDrawer(item, event.currentTarget)}
                                >
                                    <Building2 size={13} aria-hidden="true" />
                                    <span>Chọn trường</span>
                                </button>
                            ) : null}

                            <button
                                type="button"
                                className={`btn btn-ghost btn-sm${isResettingPassword ? ' admin-action-active' : ''}`}
                                aria-expanded={isResettingPassword}
                                aria-controls={`user-password-drawer-${item.id}`}
                                disabled={anyBusy}
                                onClick={(event) => onOpenPasswordDrawer(item, event.currentTarget)}
                            >
                                <KeyRound size={13} aria-hidden="true" />
                                <span>Đổi mật khẩu</span>
                            </button>

                            <button
                                type="button"
                                className={`btn btn-ghost btn-sm${isDisabled ? ' admin-action-ok' : ' admin-action-danger'}${isConfirmingDisable ? ' admin-action-active' : ''}`}
                                aria-expanded={!isDisabled ? isConfirmingDisable : undefined}
                                aria-controls={
                                    !isDisabled
                                        ? `user-disable-drawer-${item.id}`
                                        : undefined
                                }
                                disabled={anyBusy || (isDisabled && isCoolingDown)}
                                onClick={(event) => {
                                    if (isDisabled) {
                                        onToggleUserStatus(item);
                                    } else {
                                        onOpenDisableConfirmDrawer(item, event.currentTarget);
                                    }
                                }}
                            >
                                {isDisabled ? (
                                    <>
                                        <UserCheck size={13} aria-hidden="true" />
                                        <span>
                                            {isStatusBusy
                                                ? 'Đang mở khóa…'
                                                : isCoolingDown
                                                    ? `Chờ ${rowCooldownSeconds}s`
                                                    : 'Mở khóa'}
                                        </span>
                                    </>
                                ) : (
                                    <>
                                        <Ban size={13} aria-hidden="true" />
                                        <span>{isStatusBusy ? 'Đang khóa…' : 'Khóa'}</span>
                                    </>
                                )}
                            </button>
                        </div>
                    ) : (
                        <div
                            className="admin-row-actions admin-user-row-actions admin-user-row-actions--empty"
                            aria-hidden="true"
                        />
                    )}
                </td>
            </tr>

            {isConfirmingDisable ? (
                <tr className="admin-user-drawer-row">
                    <td colSpan={4} className="admin-user-drawer-cell">
                        <div
                            id={`user-disable-drawer-${item.id}`}
                            ref={(element) => onRegisterDrawerNode(`disable:${item.id}`, element)}
                            className="admin-inline-drawer admin-inline-drawer--danger"
                            role="region"
                            aria-label={`Xác nhận khóa ${item.username}`}
                        >
                            <p className="admin-confirm-copy">
                                Khóa tài khoản <strong className="font-tabular">{item.username}</strong>? Người dùng sẽ bị đăng xuất ngay lập tức.
                            </p>
                            {displayedRowError ? (
                                <div className="alert alert-danger alert-spacer-sm" role="alert">
                                    <AlertCircle size={15} className="alert-icon" aria-hidden="true" />
                                    <span>{displayedRowError}</span>
                                </div>
                            ) : null}
                            <div className="admin-inline-drawer-actions">
                                <button
                                    type="button"
                                    className="btn btn-sm"
                                    disabled={isStatusBusy}
                                    onClick={() => onCloseRowDrawer(true)}
                                >
                                    Hủy
                                </button>
                                <button
                                    type="button"
                                    className="btn btn-sm admin-btn-danger"
                                    disabled={isStatusBusy || isCoolingDown}
                                    onClick={() => onToggleUserStatus(item)}
                                >
                                    {isStatusBusy
                                        ? 'Đang khóa…'
                                        : isCoolingDown
                                            ? `Chờ ${rowCooldownSeconds}s`
                                            : 'Xác nhận khóa'}
                                </button>
                            </div>
                        </div>
                    </td>
                </tr>
            ) : null}

            {isResettingPassword ? (
                <tr className="admin-user-drawer-row">
                    <td colSpan={4} className="admin-user-drawer-cell">
                        <form
                            id={`user-password-drawer-${item.id}`}
                            ref={(element) => onRegisterDrawerNode(`password:${item.id}`, element)}
                            className="admin-inline-drawer"
                            onSubmit={(event) => onResetPasswordSubmit(event, item)}
                            noValidate
                        >
                            {displayedRowError ? (
                                <div id={passwordErrorId} className="alert alert-danger" role="alert">
                                    <AlertCircle size={15} aria-hidden="true" />
                                    <span>{displayedRowError}</span>
                                </div>
                            ) : null}

                            <div className="field">
                                <div className="admin-field-label-row">
                                    <label htmlFor={`reset-pass-${item.id}`} className="field-label">
                                        Mật khẩu mới cho {item.username}
                                    </label>
                                    <button
                                        type="button"
                                        className="btn btn-ghost btn-xs"
                                        disabled={isPasswordBusy}
                                        onClick={onGenerateResetPassword}
                                    >
                                        <Dices size={13} aria-hidden="true" />
                                        <span>Tạo mật khẩu</span>
                                    </button>
                                </div>
                                <div className="input-password-wrap">
                                    <input
                                        id={`reset-pass-${item.id}`}
                                        type={showResetPassword ? 'text' : 'password'}
                                        className="input"
                                        autoComplete="new-password"
                                        placeholder="Tối thiểu 6 ký tự"
                                        value={resetPasswordDraft}
                                        disabled={isPasswordBusy}
                                        aria-invalid={Boolean(displayedRowError) || undefined}
                                        aria-describedby={displayedRowError ? passwordErrorId : undefined}
                                        onChange={(event) => onResetPasswordDraftChange(event.target.value)}
                                    />
                                    <button
                                        type="button"
                                        className="input-password-toggle"
                                        onClick={onToggleShowResetPassword}
                                        aria-label={showResetPassword ? 'Ẩn mật khẩu mới' : 'Hiện mật khẩu mới'}
                                        aria-pressed={showResetPassword}
                                        disabled={isPasswordBusy}
                                    >
                                        {showResetPassword ? (
                                            <EyeOff size={17} aria-hidden="true" />
                                        ) : (
                                            <Eye size={17} aria-hidden="true" />
                                        )}
                                    </button>
                                </div>
                                <span className="detail-muted-copy">
                                    Đổi mật khẩu sẽ đăng xuất người dùng khỏi tất cả phiên đang hoạt động.
                                </span>
                            </div>

                            <div className="admin-inline-drawer-actions">
                                <button
                                    type="button"
                                    className="btn btn-sm"
                                    disabled={isPasswordBusy}
                                    onClick={() => onCloseRowDrawer(true)}
                                >
                                    Hủy
                                </button>
                                <button
                                    type="submit"
                                    className="btn btn-primary btn-sm"
                                    disabled={isPasswordBusy || isCoolingDown}
                                >
                                    {isPasswordBusy
                                        ? 'Đang lưu…'
                                        : isCoolingDown
                                            ? `Chờ ${rowCooldownSeconds}s`
                                            : 'Lưu mật khẩu'}
                                </button>
                            </div>
                        </form>
                    </td>
                </tr>
            ) : null}

            {isEditingSchools ? (
                <tr className="admin-user-drawer-row">
                    <td colSpan={4} className="admin-user-drawer-cell">
                        <form
                            id={`user-schools-drawer-${item.id}`}
                            ref={(element) => onRegisterDrawerNode(`schools:${item.id}`, element)}
                            className="admin-inline-drawer"
                            onSubmit={(event) => onSaveCounselorSchools(event, item)}
                            noValidate
                        >
                            {displayedRowError ? (
                                <div className="alert alert-danger" role="alert">
                                    <AlertCircle size={15} aria-hidden="true" />
                                    <span>{displayedRowError}</span>
                                </div>
                            ) : null}

                            <div className="field">
                                <div className="admin-field-label-row">
                                    <span className="field-label">
                                        Trường phụ trách của {item.username}
                                    </span>
                                    {schools.length > 0 ? (
                                        <span
                                            className={`admin-picker-count${assignSchoolsDraft.length > 0 ? ' admin-picker-count--active' : ''}`}
                                        >
                                            {assignSchoolsDraft.length}/{schools.length} đã chọn
                                        </span>
                                    ) : null}
                                </div>
                                {schools.length === 0 ? (
                                    <span className="detail-muted-copy">Chưa có danh sách trường.</span>
                                ) : (
                                    <>
                                        {schools.length > 6 ? (
                                            <div className="admin-school-picker-tools">
                                                <input
                                                    type="search"
                                                    className="input"
                                                    aria-label={`Lọc trường cho ${item.username}`}
                                                    placeholder="Lọc tên trường…"
                                                    value={assignSchoolSearch}
                                                    disabled={isSchoolsBusy}
                                                    onChange={(event) =>
                                                        onAssignSchoolSearchChange(event.target.value)
                                                    }
                                                />
                                                <div className="admin-school-picker-btns">
                                                    <button
                                                        type="button"
                                                        className="btn btn-ghost btn-xs"
                                                        disabled={
                                                            isSchoolsBusy ||
                                                            filteredAssignSchools.length === 0
                                                        }
                                                        onClick={onSelectAllAssignSchools}
                                                    >
                                                        {hasAssignSchoolSearch
                                                            ? `Chọn ${filteredAssignSchools.length} trường đang hiện`
                                                            : 'Chọn tất cả'}
                                                    </button>
                                                    <button
                                                        type="button"
                                                        className="btn btn-ghost btn-xs"
                                                        disabled={
                                                            isSchoolsBusy ||
                                                            !hasSelectedVisibleAssignSchool
                                                        }
                                                        onClick={onClearAssignSchools}
                                                    >
                                                        {hasAssignSchoolSearch
                                                            ? 'Bỏ chọn đang hiện'
                                                            : 'Bỏ chọn'}
                                                    </button>
                                                </div>
                                            </div>
                                        ) : null}
                                        <div
                                            className="admin-school-checkboxes admin-school-checkboxes--grid"
                                            data-scroll-contain
                                            role="group"
                                            aria-label={`Phân công trường cho ${item.username}`}
                                        >
                                            {filteredAssignSchools.length === 0 ? (
                                                <p className="detail-muted-copy">Không tìm thấy trường phù hợp.</p>
                                            ) : (
                                                filteredAssignSchools.map((school) => {
                                                    const checked = assignSchoolsDraftSet.has(school.id);
                                                    return (
                                                        <label
                                                            key={school.id}
                                                            className={`triage-checkbox-row admin-school-checkbox-item${checked ? ' admin-school-checkbox-item--checked' : ''}`}
                                                        >
                                                            <input
                                                                type="checkbox"
                                                                checked={checked}
                                                                disabled={isSchoolsBusy}
                                                                onChange={() => onToggleAssignSchool(school.id)}
                                                            />
                                                            <span>{formatSchoolDisplay(school)}</span>
                                                        </label>
                                                    );
                                                })
                                            )}
                                        </div>
                                        {assignSchoolsDraft.length === 0 ? (
                                            <span className="admin-warn-inline">
                                                Tư vấn viên chưa gắn trường nào sẽ không thấy vụ việc.
                                            </span>
                                        ) : null}
                                    </>
                                )}
                            </div>

                            <div className="admin-inline-drawer-actions">
                                <button
                                    type="button"
                                    className="btn btn-sm"
                                    disabled={isSchoolsBusy}
                                    onClick={() => onCloseRowDrawer(true)}
                                >
                                    Hủy
                                </button>
                                <button
                                    type="submit"
                                    className="btn btn-primary btn-sm"
                                    disabled={isSchoolsBusy || isCoolingDown || schools.length === 0}
                                >
                                    {isSchoolsBusy
                                        ? 'Đang lưu…'
                                        : isCoolingDown
                                            ? `Chờ ${rowCooldownSeconds}s`
                                            : 'Lưu'}
                                </button>
                            </div>
                        </form>
                    </td>
                </tr>
            ) : null}
        </tbody>
    );
});

function CreatedCredentialNotice({
    credential,
    copyErrorMessage,
    onCopySuccess,
    onCopyError,
    onDismiss,
}: {
    credential: OneTimeCredential;
    copyErrorMessage: string | null;
    onCopySuccess: () => void;
    onCopyError: (reason: CopyErrorReason) => void;
    onDismiss: () => void;
}) {
    return (
        <div className="alert alert-info admin-invite-notice" role="status" aria-live="polite">
            <div className="admin-invite-notice-copy">
                <CheckCircle2 size={17} className="alert-icon" aria-hidden="true" />
                <div>
                    <span>{credential.summary}</span>
                    <div className="admin-invite-notice-code">
                        <span className="font-tabular">
                            {credential.username} / {credential.password}
                        </span>
                        <CopyButton
                            value={`Tên đăng nhập: ${credential.username}\nMật khẩu: ${credential.password}`}
                            label="Sao chép thông tin"
                            copiedLabel="Đã sao chép"
                            variant="outline"
                            size="sm"
                            onCopied={onCopySuccess}
                            onCopyError={onCopyError}
                        />
                        <button
                            type="button"
                            className="btn btn-ghost btn-sm"
                            onClick={onDismiss}
                        >
                            Đóng
                        </button>
                    </div>
                    {copyErrorMessage ? (
                        <p className="field-validation-error" role="status">
                            {copyErrorMessage}
                        </p>
                    ) : null}
                </div>
            </div>
        </div>
    );
}

interface CompleteUsersCache {
    userId: string;
    reloadNonce: number;
    refreshNonce: number;
    items: AdminManagedUser[];
}

interface ScopedUsersState {
    filterKey: string;
    items: AdminManagedUser[];
}

interface AdminCreateUserCardProps {
    user: UserProfile;
    scopedSchoolId: string;
    schools: School[];
    indexedSchools: ReadonlyArray<{ school: School; searchText: string }>;
    schoolsLoading: boolean;
    schoolsError: string | null;
    onRefreshSchools?: () => void;
    hasActiveRowAction: boolean;
    createdCredential: OneTimeCredential | null;
    copyCredentialErrorMessage: string | null;
    client: ApiClient;
    onMutationStart: () => void;
    onUserCreated: (created: AdminManagedUser, credential: OneTimeCredential) => void;
    onClearCreatedCredential: () => void;
    onCopySuccess: () => void;
    onCopyError: (reason: CopyErrorReason) => void;
    onSubmittingChange: (submitting: boolean) => void;
    onClose: (restoreFocus: boolean) => void;
}

const AdminCreateUserCard = memo(function AdminCreateUserCard({
    user,
    scopedSchoolId,
    schools,
    indexedSchools,
    schoolsLoading,
    schoolsError,
    onRefreshSchools,
    hasActiveRowAction,
    createdCredential,
    copyCredentialErrorMessage,
    client,
    onMutationStart,
    onUserCreated,
    onClearCreatedCredential,
    onCopySuccess,
    onCopyError,
    onSubmittingChange,
    onClose,
}: AdminCreateUserCardProps) {
    const [role, setRole] = useState<AdminCreatableRole>('school_staff');
    const [username, setUsername] = useState('');
    const [name, setName] = useState('');
    const [password, setPassword] = useState('');
    const [showPassword, setShowPassword] = useState(false);
    const [schoolId, setSchoolId] = useState(() => scopedSchoolId || schools[0]?.id || '');
    const [counselorSchoolIds, setCounselorSchoolIds] = useState<string[]>(() =>
        scopedSchoolId ? [scopedSchoolId] : [],
    );
    const [createSchoolSearch, setCreateSchoolSearch] = useState('');
    const deferredCreateSchoolSearch = useDeferredValue(createSchoolSearch);

    const [submitting, setSubmitting] = useState(false);
    const [formError, setFormError] = useState<string | null>(null);
    const [invalidField, setInvalidField] = useState<CreateInvalidField>(null);
    const cooldown = useRetryCooldown();

    const isMountedRef = useRef(true);
    const submittingRef = useRef(false);
    const hasActiveRowActionRef = useRef(hasActiveRowAction);
    hasActiveRowActionRef.current = hasActiveRowAction;
    const panelRef = useRef<HTMLElement | null>(null);
    const usernameInputRef = useRef<HTMLInputElement | null>(null);
    const nameInputRef = useRef<HTMLInputElement | null>(null);
    const passwordInputRef = useRef<HTMLInputElement | null>(null);
    const schoolSelectRef = useRef<HTMLSelectElement | null>(null);

    const errorAlertId = 'admin-create-user-error';
    const displayedFormError = formError
        ? formatCooldownErrorMessage(formError, cooldown.remainingSeconds)
        : null;

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            onSubmittingChange(false);
        };
    }, [onSubmittingChange]);

    useEffect(() => {
        const firstFocusable = panelRef.current?.querySelector<HTMLElement>(
            'input:not(:disabled), select:not(:disabled), textarea:not(:disabled)',
        );
        firstFocusable?.focus();
    }, []);

    useEffect(() => {
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || submittingRef.current) {
                return;
            }
            const panelNode = panelRef.current;
            if (panelNode?.closest('[hidden]')) {
                return;
            }
            const activeElement = document.activeElement;
            if (hasActiveRowActionRef.current) {
                if (!panelNode || !activeElement || !panelNode.contains(activeElement)) {
                    return;
                }
            } else if (
                panelNode &&
                activeElement &&
                activeElement !== document.body &&
                !panelNode.contains(activeElement)
            ) {
                return;
            }
            event.preventDefault();
            onClose(true);
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [onClose]);

    useEffect(() => {
        if (scopedSchoolId) {
            setSchoolId(scopedSchoolId);
            setCounselorSchoolIds([scopedSchoolId]);
            return;
        }
        const validIds = new Set(schools.map((item) => item.id));
        setSchoolId((current) => {
            if (current && validIds.has(current)) {
                return current;
            }
            return schools[0]?.id ?? '';
        });
        setCounselorSchoolIds((current) =>
            current.some((id) => !validIds.has(id))
                ? current.filter((id) => validIds.has(id))
                : current,
        );
    }, [scopedSchoolId, schools]);

    const counselorSchoolIdSet = useMemo(() => new Set(counselorSchoolIds), [counselorSchoolIds]);

    const filteredCreateSchools = useMemo(() => {
        const normalizedQuery = normalizeSearchVI(deferredCreateSchoolSearch.trim());
        if (!normalizedQuery) {
            return schools;
        }
        return indexedSchools
            .filter((entry) => entry.searchText.includes(normalizedQuery))
            .map((entry) => entry.school);
    }, [schools, indexedSchools, deferredCreateSchoolSearch]);

    const hasCreateSchoolSearch = createSchoolSearch.trim() !== '';
    const hasSelectedVisibleCreateSchool = filteredCreateSchools.some((item) =>
        counselorSchoolIdSet.has(item.id),
    );

    const toggleCounselorSchool = useCallback(
        (targetId: string) => {
            if (scopedSchoolId) {
                return;
            }
            setCounselorSchoolIds((prev) =>
                prev.includes(targetId)
                    ? prev.filter((id) => id !== targetId)
                    : [...prev, targetId],
            );
        },
        [scopedSchoolId],
    );

    const handleSelectVisibleCreateSchools = useCallback(() => {
        const visibleIds = filteredCreateSchools.map((item) => item.id);
        setCounselorSchoolIds((prev) => Array.from(new Set([...prev, ...visibleIds])));
    }, [filteredCreateSchools]);

    const handleClearVisibleCreateSchools = useCallback(() => {
        if (!hasCreateSchoolSearch) {
            setCounselorSchoolIds([]);
            return;
        }
        const visibleIds = new Set(filteredCreateSchools.map((item) => item.id));
        setCounselorSchoolIds((prev) => prev.filter((id) => !visibleIds.has(id)));
    }, [filteredCreateSchools, hasCreateSchoolSearch]);

    const selectedRoleOption =
        CREATABLE_ROLE_OPTIONS.find((item) => item.value === role) ?? CREATABLE_ROLE_OPTIONS[0];

    const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (submittingRef.current || submitting || cooldown.isCoolingDown) {
            return;
        }

        const normalizedUsername = username.trim().toLowerCase();
        if (!USERNAME_PATTERN.test(normalizedUsername)) {
            setInvalidField('username');
            setFormError('Tên đăng nhập 3–32 ký tự (chữ thường, số, _, ., -).');
            onClearCreatedCredential();
            usernameInputRef.current?.focus();
            return;
        }

        const passwordChars = Array.from(password).length;
        const passwordBytes = utf8ByteLength(password);
        if (passwordChars < 6 || passwordBytes > 72) {
            setInvalidField('password');
            setFormError('Mật khẩu từ 6 đến 72 ký tự (tối đa 72 byte UTF-8).');
            onClearCreatedCredential();
            passwordInputRef.current?.focus();
            return;
        }

        if ([...name.trim()].length > 120) {
            setInvalidField('name');
            setFormError('Họ tên tối đa 120 ký tự.');
            onClearCreatedCredential();
            nameInputRef.current?.focus();
            return;
        }

        const effectiveSchoolId = scopedSchoolId || schoolId.trim();
        if ((role === 'school_staff' || role === 'student') && !effectiveSchoolId) {
            setInvalidField('school');
            setFormError('Chọn trường cho tài khoản này.');
            onClearCreatedCredential();
            schoolSelectRef.current?.focus();
            return;
        }

        const submittedPassword = password;
        submittingRef.current = true;
        setSubmitting(true);
        onSubmittingChange(true);
        setInvalidField(null);
        setFormError(null);
        onClearCreatedCredential();
        onMutationStart();

        try {
            const payload =
                role === 'counselor'
                    ? {
                        username: normalizedUsername,
                        name: name.trim(),
                        password: submittedPassword,
                        role,
                        school_ids: scopedSchoolId ? [scopedSchoolId] : counselorSchoolIds,
                    }
                    : {
                        username: normalizedUsername,
                        name: name.trim(),
                        password: submittedPassword,
                        role,
                        school_id: effectiveSchoolId,
                    };

            const created = await client.createAdminUser(payload);
            onUserCreated(created, {
                username: created.username,
                password: submittedPassword,
                summary: `Đã tạo tài khoản ${created.username} (${getUserRoleLabel(created.role)}).`,
            });
            if (!isMountedRef.current) {
                return;
            }
            setUsername('');
            setName('');
            setPassword('');
            setShowPassword(false);
            setCounselorSchoolIds(scopedSchoolId ? [scopedSchoolId] : []);
            setCreateSchoolSearch('');
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            cooldown.startCooldownFromError(error);
            setFormError(
                error instanceof ApiError ? error.message : 'Không tạo được tài khoản.',
            );
        } finally {
            submittingRef.current = false;
            onSubmittingChange(false);
            if (isMountedRef.current) {
                setSubmitting(false);
            }
        }
    };

    return (
        <section
            id="admin-create-user-panel"
            ref={panelRef}
            className="admin-create-card"
            aria-labelledby="create-user-panel-heading"
        >
            <div className="admin-card-header">
                <div className="heatmap-dimension-title">
                    <UserPlus size={18} className="icon-accent" aria-hidden="true" />
                    <h2 id="create-user-panel-heading" className="analytics-section-title">
                        Tạo tài khoản mới
                    </h2>
                </div>
                <button
                    type="button"
                    className="btn btn-ghost btn-sm admin-card-close"
                    aria-label="Đóng biểu mẫu"
                    disabled={submitting}
                    onClick={() => onClose(true)}
                >
                    <X size={16} aria-hidden="true" />
                </button>
            </div>

            <div className="admin-card-body">
                <form className="admin-user-form" onSubmit={handleSubmit} noValidate>
                    {displayedFormError ? (
                        <div id={errorAlertId} className="alert alert-danger" role="alert">
                            <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                            <span>{displayedFormError}</span>
                        </div>
                    ) : null}

                    {createdCredential ? (
                        <CreatedCredentialNotice
                            credential={createdCredential}
                            copyErrorMessage={copyCredentialErrorMessage}
                            onCopySuccess={onCopySuccess}
                            onCopyError={onCopyError}
                            onDismiss={onClearCreatedCredential}
                        />
                    ) : null}

                    <div className="admin-form-grid">
                        <div className="field">
                            <label htmlFor="admin-create-role" className="field-label">
                                Loại tài khoản
                            </label>
                            <select
                                id="admin-create-role"
                                className="select"
                                value={role}
                                disabled={submitting}
                                onChange={(event) => {
                                    setRole(event.target.value as AdminCreatableRole);
                                    setFormError(null);
                                    setInvalidField(null);
                                }}
                            >
                                {CREATABLE_ROLE_OPTIONS.map((option) => (
                                    <option key={option.value} value={option.value}>
                                        {option.label}
                                    </option>
                                ))}
                            </select>
                            <div className={`admin-role-preview admin-role-preview--${role}`}>
                                {role === 'school_staff' ? (
                                    <Building2 size={14} aria-hidden="true" />
                                ) : role === 'counselor' ? (
                                    <UserCheck size={14} aria-hidden="true" />
                                ) : (
                                    <Users size={14} aria-hidden="true" />
                                )}
                                <span>{selectedRoleOption.hint}</span>
                            </div>
                        </div>

                        <div className="field">
                            <label htmlFor="admin-create-username" className="field-label">
                                Tên đăng nhập
                            </label>
                            <input
                                ref={usernameInputRef}
                                id="admin-create-username"
                                type="text"
                                className="input"
                                autoComplete="off"
                                spellCheck={false}
                                placeholder="vd. doan.nguyen_du hoặc hs.an"
                                value={username}
                                disabled={submitting}
                                aria-invalid={invalidField === 'username' || undefined}
                                aria-describedby={
                                    invalidField === 'username' && displayedFormError
                                        ? errorAlertId
                                        : undefined
                                }
                                onChange={(event) => {
                                    setUsername(event.target.value);
                                    if (formError) setFormError(null);
                                    if (invalidField === 'username') setInvalidField(null);
                                }}
                            />
                        </div>

                        <div className="field">
                            <label htmlFor="admin-create-name" className="field-label">
                                Họ và tên
                            </label>
                            <input
                                ref={nameInputRef}
                                id="admin-create-name"
                                type="text"
                                className="input"
                                autoComplete="off"
                                maxLength={120}
                                placeholder="vd. Thầy Nam"
                                value={name}
                                disabled={submitting}
                                aria-invalid={invalidField === 'name' || undefined}
                                aria-describedby={
                                    invalidField === 'name' && displayedFormError
                                        ? errorAlertId
                                        : undefined
                                }
                                onChange={(event) => {
                                    setName(event.target.value);
                                    if (formError) setFormError(null);
                                    if (invalidField === 'name') setInvalidField(null);
                                }}
                            />
                        </div>

                        <div className="field">
                            <div className="admin-field-label-row">
                                <label htmlFor="admin-create-password" className="field-label">
                                    Mật khẩu
                                </label>
                                <button
                                    type="button"
                                    className="btn btn-ghost btn-xs"
                                    disabled={submitting}
                                    onClick={() => {
                                        setPassword(generateSecurePassword());
                                        setShowPassword(true);
                                        if (formError) setFormError(null);
                                        if (invalidField === 'password') setInvalidField(null);
                                    }}
                                >
                                    <Dices size={13} aria-hidden="true" />
                                    <span>Tạo mật khẩu</span>
                                </button>
                            </div>
                            <div className="input-password-wrap">
                                <input
                                    ref={passwordInputRef}
                                    id="admin-create-password"
                                    type={showPassword ? 'text' : 'password'}
                                    className="input"
                                    autoComplete="new-password"
                                    placeholder="Tối thiểu 6 ký tự"
                                    value={password}
                                    disabled={submitting}
                                    aria-invalid={invalidField === 'password' || undefined}
                                    aria-describedby={
                                        invalidField === 'password' && displayedFormError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setPassword(event.target.value);
                                        if (formError) setFormError(null);
                                        if (invalidField === 'password') setInvalidField(null);
                                    }}
                                />
                                <button
                                    type="button"
                                    className="input-password-toggle"
                                    onClick={() => setShowPassword((prev) => !prev)}
                                    aria-label={showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'}
                                    aria-pressed={showPassword}
                                    disabled={submitting}
                                >
                                    {showPassword ? (
                                        <EyeOff size={17} aria-hidden="true" />
                                    ) : (
                                        <Eye size={17} aria-hidden="true" />
                                    )}
                                </button>
                            </div>
                        </div>
                    </div>

                    {schoolsError ? (
                        <div className="alert alert-danger" role="alert">
                            <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                            <div className="alert-body">
                                <div>{schoolsError}</div>
                                {onRefreshSchools ? (
                                    <button
                                        type="button"
                                        className="btn btn-sm alert-action-btn"
                                        onClick={onRefreshSchools}
                                        disabled={schoolsLoading}
                                    >
                                        Thử lại
                                    </button>
                                ) : null}
                            </div>
                        </div>
                    ) : null}

                    {role === 'counselor' ? (
                        <div className="field">
                            <div className="admin-field-label-row">
                                <span className="field-label">
                                    Trường phụ trách (tùy chọn)
                                </span>
                                {schools.length > 0 && !scopedSchoolId ? (
                                    <span
                                        className={`admin-picker-count${counselorSchoolIds.length > 0 ? ' admin-picker-count--active' : ''}`}
                                    >
                                        {counselorSchoolIds.length}/{schools.length} đã chọn
                                    </span>
                                ) : null}
                            </div>
                            {schools.length === 0 ? (
                                scopedSchoolId ? (
                                    <div
                                        className="admin-school-checkboxes admin-school-checkboxes--grid"
                                        data-scroll-contain
                                        role="group"
                                        aria-label="Chọn trường phân công"
                                    >
                                        <label className="triage-checkbox-row">
                                            <input type="checkbox" checked disabled />
                                            <span>{user.school_name?.trim() || scopedSchoolId}</span>
                                        </label>
                                    </div>
                                ) : (
                                    <span className="detail-muted-copy">Chưa có danh sách trường.</span>
                                )
                            ) : (
                                <>
                                    {!scopedSchoolId && schools.length > 6 ? (
                                        <div className="admin-school-picker-tools">
                                            <input
                                                type="search"
                                                className="input"
                                                aria-label="Lọc trường phân công"
                                                placeholder="Lọc tên trường…"
                                                value={createSchoolSearch}
                                                disabled={submitting}
                                                onChange={(event) =>
                                                    setCreateSchoolSearch(event.target.value)
                                                }
                                            />
                                            <div className="admin-school-picker-btns">
                                                <button
                                                    type="button"
                                                    className="btn btn-ghost btn-xs"
                                                    disabled={
                                                        submitting ||
                                                        filteredCreateSchools.length === 0
                                                    }
                                                    onClick={handleSelectVisibleCreateSchools}
                                                >
                                                    {hasCreateSchoolSearch
                                                        ? `Chọn ${filteredCreateSchools.length} trường đang hiện`
                                                        : 'Chọn tất cả'}
                                                </button>
                                                <button
                                                    type="button"
                                                    className="btn btn-ghost btn-xs"
                                                    disabled={
                                                        submitting ||
                                                        !hasSelectedVisibleCreateSchool
                                                    }
                                                    onClick={handleClearVisibleCreateSchools}
                                                >
                                                    {hasCreateSchoolSearch
                                                        ? 'Bỏ chọn đang hiện'
                                                        : 'Bỏ chọn'}
                                                </button>
                                            </div>
                                        </div>
                                    ) : null}
                                    <div
                                        className="admin-school-checkboxes admin-school-checkboxes--grid"
                                        data-scroll-contain
                                        role="group"
                                        aria-label="Chọn trường phân công"
                                    >
                                        {filteredCreateSchools.length === 0 ? (
                                            <p className="detail-muted-copy">Không tìm thấy trường phù hợp.</p>
                                        ) : (
                                            filteredCreateSchools.map((item) => {
                                                const checked = scopedSchoolId
                                                    ? item.id === scopedSchoolId
                                                    : counselorSchoolIdSet.has(item.id);
                                                return (
                                                    <label
                                                        key={item.id}
                                                        className={`triage-checkbox-row admin-school-checkbox-item${checked ? ' admin-school-checkbox-item--checked' : ''}`}
                                                    >
                                                        <input
                                                            type="checkbox"
                                                            checked={checked}
                                                            disabled={submitting || Boolean(scopedSchoolId)}
                                                            onChange={() => toggleCounselorSchool(item.id)}
                                                        />
                                                        <span>{formatSchoolDisplay(item)}</span>
                                                    </label>
                                                );
                                            })
                                        )}
                                    </div>
                                </>
                            )}
                        </div>
                    ) : (
                        <div className="admin-form-grid">
                            <div className="field">
                                <label htmlFor="admin-create-school" className="field-label">
                                    Trường học
                                </label>
                                <select
                                    ref={schoolSelectRef}
                                    id="admin-create-school"
                                    className="select"
                                    value={scopedSchoolId || schoolId}
                                    disabled={submitting || Boolean(scopedSchoolId) || schools.length === 0}
                                    aria-invalid={invalidField === 'school' || undefined}
                                    aria-describedby={
                                        invalidField === 'school' && displayedFormError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setSchoolId(event.target.value);
                                        if (formError) setFormError(null);
                                        if (invalidField === 'school') setInvalidField(null);
                                    }}
                                >
                                    {schools.length === 0 ? (
                                        scopedSchoolId ? (
                                            <option value={scopedSchoolId}>
                                                {user.school_name?.trim() || scopedSchoolId}
                                            </option>
                                        ) : (
                                            <option value="">Chưa có trường khả dụng</option>
                                        )
                                    ) : (
                                        schools.map((item) => (
                                            <option key={item.id} value={item.id}>
                                                {formatSchoolDisplay(item)}
                                            </option>
                                        ))
                                    )}
                                </select>
                            </div>
                        </div>
                    )}

                    <div className="admin-form-footer">
                        <p className="policy-inline-note">
                            <Lock size={14} aria-hidden="true" />
                            <span>
                                Chỉ tạo được Nhà trường, Tư vấn viên và Học sinh.
                            </span>
                        </p>

                        <button
                            type="submit"
                            className="btn btn-primary"
                            disabled={
                                submitting ||
                                cooldown.isCoolingDown ||
                                (role !== 'counselor' && !scopedSchoolId && schools.length === 0)
                            }
                        >
                            <UserPlus size={16} aria-hidden="true" />
                            <span>
                                {submitting
                                    ? 'Đang tạo tài khoản…'
                                    : cooldown.isCoolingDown
                                        ? `Chờ ${cooldown.remainingSeconds}s`
                                        : 'Tạo tài khoản'}
                            </span>
                        </button>
                    </div>
                </form>
            </div>
        </section>
    );
});

export function AdminUsersView({
    user,
    schools,
    schoolsLoading = false,
    schoolsError = null,
    onRefreshSchools,
    refreshNonce = 0,
    active = true,
    client = apiClient,
}: AdminUsersViewProps) {
    const scopedSchoolId = user.school_id?.trim() || '';

    const [createOpen, setCreateOpen] = useState(false);
    const [isCreateSubmitting, setIsCreateSubmitting] = useState(false);
    const [createdCredential, setCreatedCredential] = useState<OneTimeCredential | null>(null);
    const [copyCredentialError, setCopyCredentialError] = useState<{
        key: 'create' | 'reset';
        message: string;
    } | null>(null);

    const [usersState, setUsersState] = useState<ScopedUsersState | null>(null);
    const [completeCache, setCompleteCache] = useState<CompleteUsersCache | null>(null);
    const [loadingUsers, setLoadingUsers] = useState(true);
    const [usersError, setUsersError] = useState<string | null>(null);
    const [reloadNonce, setReloadNonce] = useState(0);
    const usersFetchCooldown = useRetryCooldown();

    const [roleFilter, setRoleFilter] = useState<UserRole | ''>('');
    const [schoolFilter, setSchoolFilter] = useState('');
    const [statusFilter, setStatusFilter] = useState<StatusFilter>('');
    const [onlyUnassignedCounselors, setOnlyUnassignedCounselors] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const deferredSearchQuery = useDeferredValue(searchQuery);

    const [directoryNotice, setDirectoryNotice] = useState<string | null>(null);
    const [resetCredential, setResetCredential] = useState<OneTimeCredential | null>(null);
    const [directoryActionError, setDirectoryActionError] = useState<string | null>(null);
    const [busyAction, setBusyAction] = useState<RowBusyAction>(null);
    const [activeRowAction, setActiveRowAction] = useState<ActiveRowAction>(null);
    const [resetPasswordDraft, setResetPasswordDraft] = useState('');
    const [showResetPassword, setShowResetPassword] = useState(false);
    const [assignSchoolsDraft, setAssignSchoolsDraft] = useState<string[]>([]);
    const [assignSchoolSearch, setAssignSchoolSearch] = useState('');
    const deferredAssignSchoolSearch = useDeferredValue(assignSchoolSearch);
    const [rowDrawerError, setRowDrawerError] = useState<string | null>(null);
    const rowActionCooldown = useRetryCooldown();

    const isMountedRef = useRef(true);
    const isCreateSubmittingRef = useRef(false);
    isCreateSubmittingRef.current = isCreateSubmitting;
    const busyActionRef = useRef(false);
    const completeCacheRef = useRef<CompleteUsersCache | null>(null);
    const usersFetchAbortRef = useRef<AbortController | null>(null);
    const usersMutationEpochRef = useRef(0);
    const lastUsersFetchKeyRef = useRef<string | null>(null);
    const roleFilterRef = useRef(roleFilter);
    roleFilterRef.current = roleFilter;
    const schoolFilterRef = useRef(schoolFilter);
    schoolFilterRef.current = schoolFilter;
    const currentFilterKey = `${user.id}:${roleFilter}:${schoolFilter}`;
    const currentFilterKeyRef = useRef(currentFilterKey);
    currentFilterKeyRef.current = currentFilterKey;
    const activeRowActionRef = useRef(activeRowAction);
    activeRowActionRef.current = activeRowAction;
    const activeDrawerRef = useRef<HTMLElement | null>(null);
    const activeDrawerKeyRef = useRef<string | null>(null);
    const drawerTriggerRef = useRef<HTMLButtonElement | null>(null);
    const pendingDrawerFocusRestoreRef = useRef(false);
    const createTriggerRef = useRef<HTMLButtonElement | null>(null);
    const searchInputRef = useRef<HTMLInputElement | null>(null);
    const directoryHeadingRef = useRef<HTMLHeadingElement | null>(null);
    const resetCredentialRef = useRef<HTMLDivElement | null>(null);

    const closeCreatePanel = useCallback((restoreFocus = false) => {
        if (isCreateSubmittingRef.current) {
            return;
        }
        setCreateOpen(false);
        if (restoreFocus) {
            createTriggerRef.current?.focus();
        }
    }, []);

    const registerDrawerNode = useCallback((drawerKey: string, element: HTMLElement | null) => {
        if (element) {
            activeDrawerKeyRef.current = drawerKey;
            activeDrawerRef.current = element;
        } else if (activeDrawerKeyRef.current === drawerKey) {
            activeDrawerKeyRef.current = null;
            activeDrawerRef.current = null;
        }
    }, []);

    const closeRowDrawer = useCallback((restoreFocus = false) => {
        pendingDrawerFocusRestoreRef.current = restoreFocus;
        setActiveRowAction(null);
        setRowDrawerError(null);
        setResetPasswordDraft('');
        setAssignSchoolSearch('');
    }, []);

    useLayoutEffect(() => {
        if (activeRowAction !== null || !pendingDrawerFocusRestoreRef.current) {
            return;
        }
        pendingDrawerFocusRestoreRef.current = false;
        const trigger = drawerTriggerRef.current;
        if (trigger && trigger.isConnected && !trigger.disabled) {
            trigger.focus();
        } else if (searchInputRef.current && searchInputRef.current.isConnected) {
            searchInputRef.current.focus();
        } else {
            directoryHeadingRef.current?.focus();
        }
    }, [activeRowAction]);

    useEffect(() => {
        if (!resetCredential) {
            return;
        }
        const node = resetCredentialRef.current;
        if (node) {
            node.scrollIntoView?.({
                block: 'nearest',
                behavior: prefersReducedMotion() ? 'auto' : 'smooth',
            });
            node.focus();
        }
        const timerId = window.setTimeout(() => {
            if (isMountedRef.current) {
                setResetCredential((current) => (current === resetCredential ? null : current));
            }
        }, CREDENTIAL_BANNER_TTL_MS);
        return () => window.clearTimeout(timerId);
    }, [resetCredential]);

    useEffect(() => {
        if (!createdCredential) {
            return;
        }
        const timerId = window.setTimeout(() => {
            if (isMountedRef.current) {
                setCreatedCredential((current) =>
                    current === createdCredential ? null : current,
                );
            }
        }, CREDENTIAL_BANNER_TTL_MS);
        return () => window.clearTimeout(timerId);
    }, [createdCredential]);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            usersFetchAbortRef.current?.abort();
            usersFetchAbortRef.current = null;
        };
    }, []);

    useEffect(() => {
        usersFetchAbortRef.current?.abort();
        usersFetchAbortRef.current = null;
        completeCacheRef.current = null;
        lastUsersFetchKeyRef.current = null;
        setCompleteCache(null);
        setCreateOpen(false);
        setIsCreateSubmitting(false);
        setCreatedCredential(null);
        setResetCredential(null);
        setCopyCredentialError(null);
        setActiveRowAction(null);
        setRowDrawerError(null);
        setResetPasswordDraft('');
        setAssignSchoolSearch('');
        setDirectoryNotice(null);
        setDirectoryActionError(null);
        setUsersState(null);
        setUsersError(null);
        setRoleFilter('');
        setSchoolFilter('');
        setStatusFilter('');
        setOnlyUnassignedCounselors(false);
        setSearchQuery('');
        usersFetchCooldown.clearCooldown();
        rowActionCooldown.clearCooldown();
    }, [user.id, usersFetchCooldown.clearCooldown, rowActionCooldown.clearCooldown]);

    const handleCredentialCopySuccess = useCallback((key: 'create' | 'reset') => {
        setCopyCredentialError((prev) => (prev?.key === key ? null : prev));
    }, []);

    const handleCredentialCopyError = useCallback(
        (key: 'create' | 'reset', reason: CopyErrorReason) => {
            setCopyCredentialError({
                key,
                message:
                    reason === 'unsupported'
                        ? 'Trình duyệt không hỗ trợ sao chép tự động. Hãy bôi đen và sao chép thủ công.'
                        : 'Không sao chép được thông tin. Hãy bôi đen và sao chép thủ công.',
            });
        },
        [],
    );

    useEffect(() => {
        if (!activeRowAction) {
            return;
        }
        const firstFocusable = activeDrawerRef.current?.querySelector<HTMLElement>(
            'input:not(:disabled), button:not(:disabled)',
        );
        firstFocusable?.focus();
    }, [activeRowAction]);

    useEffect(() => {
        if (!active || !activeRowAction) {
            return;
        }
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || busyAction) {
                return;
            }
            const drawerNode = activeDrawerRef.current;
            const activeElement = document.activeElement;
            if (
                drawerNode &&
                activeElement &&
                activeElement !== document.body &&
                !drawerNode.contains(activeElement)
            ) {
                return;
            }
            event.preventDefault();
            closeRowDrawer(true);
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [active, activeRowAction, busyAction, closeRowDrawer]);

    useEffect(() => {
        if (!active) {
            return;
        }
        const fetchKey = `${currentFilterKey}:${reloadNonce}:${refreshNonce}`;
        if (lastUsersFetchKeyRef.current === fetchKey) {
            return;
        }
        lastUsersFetchKeyRef.current = null;
        const cached = completeCacheRef.current;
        if (
            cached &&
            cached.userId === user.id &&
            cached.reloadNonce === reloadNonce &&
            cached.refreshNonce === refreshNonce &&
            cached.items.length < ADMIN_USERS_SERVER_LIMIT
        ) {
            usersFetchAbortRef.current?.abort();
            usersFetchAbortRef.current = null;
            lastUsersFetchKeyRef.current = fetchKey;
            const filteredItems =
                roleFilter || schoolFilter
                    ? cached.items.filter((item) =>
                        matchesAdminUserScope(item, roleFilter, schoolFilter),
                    )
                    : cached.items;
            setUsersState({ filterKey: currentFilterKey, items: filteredItems });
            setUsersError(null);
            setLoadingUsers(false);
            return;
        }

        let cancelled = false;
        usersFetchAbortRef.current?.abort();
        const controller = new AbortController();
        usersFetchAbortRef.current = controller;
        const startMutationEpoch = usersMutationEpochRef.current;
        const requestFilterKey = currentFilterKey;
        setLoadingUsers(true);
        setUsersError(null);

        const queryFilters =
            roleFilter || schoolFilter
                ? {
                    ...(roleFilter ? { role: roleFilter } : {}),
                    ...(schoolFilter ? { school_id: schoolFilter } : {}),
                }
                : undefined;

        void client
            .listAdminUsers(queryFilters, controller.signal)
            .then((loaded) => {
                if (cancelled || controller.signal.aborted) {
                    return;
                }
                if (usersMutationEpochRef.current !== startMutationEpoch) {
                    return;
                }
                if (!roleFilter && !schoolFilter) {
                    const nextCompleteCache =
                        loaded.length < ADMIN_USERS_SERVER_LIMIT
                            ? {
                                userId: user.id,
                                reloadNonce,
                                refreshNonce,
                                items: loaded,
                            }
                            : null;
                    completeCacheRef.current = nextCompleteCache;
                    setCompleteCache(nextCompleteCache);
                }
                setUsersState({ filterKey: requestFilterKey, items: loaded });
                lastUsersFetchKeyRef.current = fetchKey;
            })
            .catch((error) => {
                if (
                    cancelled ||
                    controller.signal.aborted ||
                    (error instanceof Error && error.name === 'AbortError')
                ) {
                    return;
                }
                usersFetchCooldown.startCooldownFromError(error);
                setUsersError(
                    error instanceof ApiError
                        ? error.message
                        : 'Không tải được danh sách tài khoản.',
                );
            })
            .finally(() => {
                if (usersFetchAbortRef.current === controller) {
                    usersFetchAbortRef.current = null;
                }
                if (!cancelled && !controller.signal.aborted) {
                    setLoadingUsers(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [
        active,
        client,
        user.id,
        reloadNonce,
        refreshNonce,
        roleFilter,
        schoolFilter,
        currentFilterKey,
        usersFetchCooldown.startCooldownFromError,
    ]);

    const hasValidCompleteCache = Boolean(
        completeCache &&
            completeCache.userId === user.id &&
            completeCache.reloadNonce === reloadNonce &&
            completeCache.refreshNonce === refreshNonce &&
            completeCache.items.length < ADMIN_USERS_SERVER_LIMIT,
    );
    const hasCurrentFilterData =
        hasValidCompleteCache || (usersState !== null && usersState.filterKey === currentFilterKey);
    const users = useMemo(() => {
        if (hasValidCompleteCache && completeCache) {
            return roleFilter || schoolFilter
                ? completeCache.items.filter((item) =>
                    matchesAdminUserScope(item, roleFilter, schoolFilter),
                )
                : completeCache.items;
        }
        return usersState !== null && usersState.filterKey === currentFilterKey
            ? usersState.items
            : EMPTY_USER_LIST;
    }, [hasValidCompleteCache, completeCache, roleFilter, schoolFilter, usersState, currentFilterKey]);
    const isUsersLoadingView =
        !hasValidCompleteCache && (loadingUsers || (!hasCurrentFilterData && !usersError));

    const schoolsById = useMemo(() => {
        const map = new Map<string, School>();
        for (const item of schools) {
            map.set(item.id, item);
        }
        return map;
    }, [schools]);

    const indexedUsers = useMemo(
        () =>
            users.map((item) => {
                const schoolNames = [
                    ...(item.school_id ? [schoolsById.get(item.school_id)?.name ?? ''] : []),
                    ...(item.school_ids ?? []).map((id) => schoolsById.get(id)?.name ?? ''),
                ];
                const searchText = normalizeSearchVI(
                    [
                        item.username,
                        item.name ?? '',
                        item.school_id ?? '',
                        ...(item.school_ids ?? []),
                        ...schoolNames,
                    ].join(' '),
                );
                return { item, searchText };
            }),
        [users, schoolsById],
    );

    const userOverview = useMemo(() => {
        let activeCount = 0;
        let disabledCount = 0;
        let unassignedCounselorCount = 0;
        const roleCounts: Record<UserRole, number> = {
            school_staff: 0,
            counselor: 0,
            student: 0,
            admin: 0,
        };
        for (const item of users) {
            if (item.status === 'disabled') {
                disabledCount += 1;
            } else {
                activeCount += 1;
            }
            if (item.role in roleCounts) {
                roleCounts[item.role] += 1;
            }
            if (item.role === 'counselor' && (item.school_ids ?? []).length === 0) {
                unassignedCounselorCount += 1;
            }
        }
        return {
            activeCount,
            disabledCount,
            unassignedCounselorCount,
            roleCounts,
        };
    }, [users]);

    const handleSelectRoleFilter = useCallback((nextRole: UserRole | '') => {
        setRoleFilter(nextRole);
        if (nextRole !== '' && nextRole !== 'counselor') {
            setOnlyUnassignedCounselors(false);
        }
    }, []);

    const handleSelectSchoolFilter = useCallback((nextSchoolId: string) => {
        setSchoolFilter(nextSchoolId);
        if (nextSchoolId) {
            setOnlyUnassignedCounselors(false);
        }
    }, []);

    const filteredUsers = useMemo(() => {
        const query = normalizeSearchVI(deferredSearchQuery.trim());
        if (!roleFilter && !schoolFilter && !statusFilter && !onlyUnassignedCounselors && !query) {
            return users;
        }
        const matched: AdminManagedUser[] = [];
        for (const entry of indexedUsers) {
            if (roleFilter && entry.item.role !== roleFilter) {
                continue;
            }
            if (statusFilter && entry.item.status !== statusFilter) {
                continue;
            }
            if (
                onlyUnassignedCounselors &&
                (entry.item.role !== 'counselor' || (entry.item.school_ids ?? []).length > 0)
            ) {
                continue;
            }
            if (
                schoolFilter &&
                entry.item.school_id !== schoolFilter &&
                !(entry.item.school_ids ?? []).includes(schoolFilter)
            ) {
                continue;
            }
            if (query && !entry.searchText.includes(query)) {
                continue;
            }
            matched.push(entry.item);
        }
        return matched;
    }, [
        users,
        indexedUsers,
        roleFilter,
        schoolFilter,
        statusFilter,
        onlyUnassignedCounselors,
        deferredSearchQuery,
    ]);

    useLayoutEffect(() => {
        if (
            activeRowAction &&
            !busyAction &&
            !filteredUsers.some((item) => item.id === activeRowAction.userId)
        ) {
            const activeElement = document.activeElement;
            const focusWasLostOrInsideDrawer = Boolean(
                !activeElement ||
                    activeElement === document.body ||
                    activeDrawerRef.current?.contains(activeElement),
            );
            closeRowDrawer(focusWasLostOrInsideDrawer);
        }
    }, [activeRowAction, filteredUsers, busyAction, closeRowDrawer]);

    const assignSchoolsDraftSet = useMemo(() => new Set(assignSchoolsDraft), [assignSchoolsDraft]);
    const hasCurrentFilterDataRef = useRef(hasCurrentFilterData);
    hasCurrentFilterDataRef.current = hasCurrentFilterData;

    const handleRowMutationStart = useCallback(() => {
        usersMutationEpochRef.current += 1;
        if (usersFetchAbortRef.current && hasCurrentFilterDataRef.current) {
            usersFetchAbortRef.current.abort();
            usersFetchAbortRef.current = null;
            setLoadingUsers(false);
        }
    }, []);

    const handleCreateMutationStart = useCallback(() => {
        if (hasCurrentFilterDataRef.current) {
            usersMutationEpochRef.current += 1;
            if (usersFetchAbortRef.current) {
                usersFetchAbortRef.current.abort();
                usersFetchAbortRef.current = null;
                setLoadingUsers(false);
            }
        }
    }, []);

    const handleUserCreated = useCallback(
        (created: AdminManagedUser, credential: OneTimeCredential) => {
            if (!isMountedRef.current) {
                return;
            }
            const cached = completeCacheRef.current;
            if (cached) {
                const nextCached = [
                    created,
                    ...cached.items.filter((item) => item.id !== created.id),
                ];
                const nextCompleteCache =
                    nextCached.length < ADMIN_USERS_SERVER_LIMIT
                        ? { ...cached, items: nextCached }
                        : null;
                completeCacheRef.current = nextCompleteCache;
                setCompleteCache(nextCompleteCache);
            }
            if (hasCurrentFilterDataRef.current) {
                usersMutationEpochRef.current += 1;
                if (
                    matchesAdminUserScope(created, roleFilterRef.current, schoolFilterRef.current)
                ) {
                    const activeKey = currentFilterKeyRef.current;
                    setUsersState((prev) =>
                        prev && prev.filterKey === activeKey
                            ? {
                                filterKey: activeKey,
                                items: [
                                    created,
                                    ...prev.items.filter((item) => item.id !== created.id),
                                ],
                            }
                            : prev,
                    );
                }
            } else {
                setReloadNonce((prev) => prev + 1);
            }
            setCopyCredentialError((prev) => (prev?.key === 'create' ? null : prev));
            setCreatedCredential(credential);
        },
        [],
    );

    const replaceUserRow = useCallback((updated: AdminManagedUser) => {
        usersMutationEpochRef.current += 1;
        const cached = completeCacheRef.current;
        if (cached) {
            const nextCompleteCache = {
                ...cached,
                items: cached.items.map((item) => (item.id === updated.id ? updated : item)),
            };
            completeCacheRef.current = nextCompleteCache;
            setCompleteCache(nextCompleteCache);
        }
        const activeKey = currentFilterKeyRef.current;
        const stillMatchesScope = matchesAdminUserScope(
            updated,
            roleFilterRef.current,
            schoolFilterRef.current,
        );
        setUsersState((prev) => {
            if (!prev || prev.filterKey !== activeKey) {
                return prev;
            }
            return {
                filterKey: activeKey,
                items: stillMatchesScope
                    ? prev.items.map((item) => (item.id === updated.id ? updated : item))
                    : prev.items.filter((item) => item.id !== updated.id),
            };
        });
    }, []);

    const handleToggleUserStatus = useCallback(
        async (target: AdminManagedUser) => {
            if (busyActionRef.current || rowActionCooldown.isCoolingDown) {
                return;
            }
            const nextStatus = target.status === 'disabled' ? 'active' : 'disabled';
            busyActionRef.current = true;
            setBusyAction({ userId: target.id, mode: 'status' });
            setDirectoryActionError(null);
            setDirectoryNotice(null);
            setResetCredential(null);
            handleRowMutationStart();

            try {
                const updated = await client.updateAdminUserStatus(target.id, nextStatus);
                if (!isMountedRef.current) {
                    return;
                }
                replaceUserRow(updated);
                if (activeRowActionRef.current?.userId === target.id) {
                    closeRowDrawer(true);
                }
                setDirectoryNotice(
                    nextStatus === 'disabled'
                        ? `Đã khóa ${updated.username} và đăng xuất phiên hiện tại.`
                        : `Đã mở khóa ${updated.username}.`,
                );
            } catch (error) {
                if (!isMountedRef.current) {
                    return;
                }
                rowActionCooldown.startCooldownFromError(error);
                const message =
                    error instanceof ApiError
                        ? error.message
                        : 'Không cập nhật được trạng thái.';
                if (
                    activeRowActionRef.current?.userId === target.id &&
                    activeRowActionRef.current.mode === 'confirm_disable'
                ) {
                    setRowDrawerError(message);
                } else {
                    setDirectoryActionError(message);
                }
            } finally {
                busyActionRef.current = false;
                if (isMountedRef.current) {
                    setBusyAction(null);
                }
            }
        },
        [
            client,
            closeRowDrawer,
            handleRowMutationStart,
            replaceUserRow,
            rowActionCooldown.isCoolingDown,
            rowActionCooldown.startCooldownFromError,
        ],
    );

    const openDisableConfirmDrawer = useCallback(
        (target: AdminManagedUser, trigger: HTMLButtonElement | null) => {
            if (busyActionRef.current) {
                return;
            }
            const current = activeRowActionRef.current;
            if (current?.userId === target.id && current.mode === 'confirm_disable') {
                closeRowDrawer(false);
                return;
            }
            drawerTriggerRef.current = trigger;
            setRowDrawerError(null);
            setDirectoryActionError(null);
            setActiveRowAction({ userId: target.id, mode: 'confirm_disable' });
        },
        [closeRowDrawer],
    );

    const openPasswordDrawer = useCallback(
        (target: AdminManagedUser, trigger: HTMLButtonElement | null) => {
            if (busyActionRef.current) {
                return;
            }
            const current = activeRowActionRef.current;
            if (current?.userId === target.id && current.mode === 'password') {
                closeRowDrawer(false);
                return;
            }
            drawerTriggerRef.current = trigger;
            setResetPasswordDraft('');
            setShowResetPassword(false);
            setRowDrawerError(null);
            setDirectoryActionError(null);
            setActiveRowAction({ userId: target.id, mode: 'password' });
        },
        [closeRowDrawer],
    );

    const openSchoolsDrawer = useCallback(
        (target: AdminManagedUser, trigger: HTMLButtonElement | null) => {
            if (busyActionRef.current) {
                return;
            }
            const current = activeRowActionRef.current;
            if (current?.userId === target.id && current.mode === 'schools') {
                closeRowDrawer(false);
                return;
            }
            drawerTriggerRef.current = trigger;
            setAssignSchoolsDraft(target.school_ids ?? []);
            setAssignSchoolSearch('');
            setRowDrawerError(null);
            setDirectoryActionError(null);
            setActiveRowAction({ userId: target.id, mode: 'schools' });
        },
        [closeRowDrawer],
    );

    const resetPasswordDraftRef = useRef(resetPasswordDraft);
    resetPasswordDraftRef.current = resetPasswordDraft;
    const assignSchoolsDraftRef = useRef(assignSchoolsDraft);
    assignSchoolsDraftRef.current = assignSchoolsDraft;

    const handleResetPasswordSubmit = useCallback(
        async (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => {
            event.preventDefault();
            if (busyActionRef.current || rowActionCooldown.isCoolingDown) {
                return;
            }

            const submittedPassword = resetPasswordDraftRef.current;
            const passwordChars = Array.from(submittedPassword).length;
            const passwordBytes = utf8ByteLength(submittedPassword);
            if (passwordChars < 6 || passwordBytes > 72) {
                setRowDrawerError('Mật khẩu mới từ 6 đến 72 ký tự (tối đa 72 byte UTF-8).');
                activeDrawerRef.current
                    ?.querySelector<HTMLElement>(`#reset-pass-${target.id}`)
                    ?.focus();
                return;
            }

            busyActionRef.current = true;
            setBusyAction({ userId: target.id, mode: 'password' });
            setRowDrawerError(null);
            setDirectoryNotice(null);
            setResetCredential(null);
            handleRowMutationStart();

            try {
                const updated = await client.resetAdminUserPassword(target.id, submittedPassword);
                if (!isMountedRef.current) {
                    return;
                }
                replaceUserRow(updated);
                closeRowDrawer(false);
                setCopyCredentialError((prev) => (prev?.key === 'reset' ? null : prev));
                setResetCredential({
                    username: updated.username,
                    password: submittedPassword,
                    summary: `Đã đổi mật khẩu ${updated.username} và đăng xuất phiên cũ.`,
                });
            } catch (error) {
                if (!isMountedRef.current) {
                    return;
                }
                rowActionCooldown.startCooldownFromError(error);
                setRowDrawerError(
                    error instanceof ApiError ? error.message : 'Không đặt lại được mật khẩu.',
                );
            } finally {
                busyActionRef.current = false;
                if (isMountedRef.current) {
                    setBusyAction(null);
                }
            }
        },
        [
            client,
            closeRowDrawer,
            handleRowMutationStart,
            replaceUserRow,
            rowActionCooldown.isCoolingDown,
            rowActionCooldown.startCooldownFromError,
        ],
    );

    const handleSaveCounselorSchools = useCallback(
        async (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => {
            event.preventDefault();
            if (busyActionRef.current || rowActionCooldown.isCoolingDown || schools.length === 0) {
                return;
            }

            busyActionRef.current = true;
            setBusyAction({ userId: target.id, mode: 'schools' });
            setRowDrawerError(null);
            setDirectoryNotice(null);
            setResetCredential(null);
            handleRowMutationStart();

            try {
                const updated = await client.setAdminCounselorSchools(
                    target.id,
                    assignSchoolsDraftRef.current,
                );
                if (!isMountedRef.current) {
                    return;
                }
                replaceUserRow(updated);
                closeRowDrawer(true);
                setDirectoryNotice(`Đã cập nhật trường cho ${updated.username}.`);
            } catch (error) {
                if (!isMountedRef.current) {
                    return;
                }
                rowActionCooldown.startCooldownFromError(error);
                setRowDrawerError(
                    error instanceof ApiError
                        ? error.message
                        : 'Không cập nhật được trường phụ trách.',
                );
            } finally {
                busyActionRef.current = false;
                if (isMountedRef.current) {
                    setBusyAction(null);
                }
            }
        },
        [
            client,
            closeRowDrawer,
            handleRowMutationStart,
            replaceUserRow,
            rowActionCooldown.isCoolingDown,
            rowActionCooldown.startCooldownFromError,
            schools.length,
        ],
    );

    const handleToggleUserStatusClick = useCallback(
        (target: AdminManagedUser) => {
            void handleToggleUserStatus(target);
        },
        [handleToggleUserStatus],
    );

    const handleResetPasswordFormSubmit = useCallback(
        (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => {
            void handleResetPasswordSubmit(event, target);
        },
        [handleResetPasswordSubmit],
    );

    const handleSaveCounselorSchoolsFormSubmit = useCallback(
        (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => {
            void handleSaveCounselorSchools(event, target);
        },
        [handleSaveCounselorSchools],
    );

    const handleGenerateResetPassword = useCallback(() => {
        setResetPasswordDraft(generateSecurePassword());
        setShowResetPassword(true);
        setRowDrawerError(null);
    }, []);

    const handleResetPasswordDraftChange = useCallback((value: string) => {
        setResetPasswordDraft(value);
        setRowDrawerError((prev) => (prev ? null : prev));
    }, []);

    const handleToggleShowResetPassword = useCallback(() => {
        setShowResetPassword((prev) => !prev);
    }, []);

    const indexedSchools = useMemo(
        () =>
            schools.map((item) => ({
                school: item,
                searchText: normalizeSearchVI(`${item.name} ${item.id} ${item.level}`),
            })),
        [schools],
    );

    const filteredAssignSchools = useMemo(() => {
        const normalizedQuery = normalizeSearchVI(deferredAssignSchoolSearch.trim());
        if (!normalizedQuery) {
            return schools;
        }
        return indexedSchools
            .filter((entry) => entry.searchText.includes(normalizedQuery))
            .map((entry) => entry.school);
    }, [schools, indexedSchools, deferredAssignSchoolSearch]);

    const filteredAssignSchoolsRef = useRef(filteredAssignSchools);
    filteredAssignSchoolsRef.current = filteredAssignSchools;
    const assignSchoolSearchRef = useRef(assignSchoolSearch);
    assignSchoolSearchRef.current = assignSchoolSearch;

    const handleSelectAllAssignSchools = useCallback(() => {
        const visibleIds = filteredAssignSchoolsRef.current.map((school) => school.id);
        setAssignSchoolsDraft((prev) => Array.from(new Set([...prev, ...visibleIds])));
    }, []);

    const handleClearAssignSchools = useCallback(() => {
        if (assignSchoolSearchRef.current.trim() === '') {
            setAssignSchoolsDraft([]);
            return;
        }
        const visibleIds = new Set(filteredAssignSchoolsRef.current.map((school) => school.id));
        setAssignSchoolsDraft((prev) => prev.filter((id) => !visibleIds.has(id)));
    }, []);

    const handleToggleAssignSchool = useCallback((targetSchoolId: string) => {
        setAssignSchoolsDraft((prev) =>
            prev.includes(targetSchoolId)
                ? prev.filter((id) => id !== targetSchoolId)
                : [...prev, targetSchoolId],
        );
    }, []);

    const hasActiveFilters = Boolean(
        roleFilter ||
            schoolFilter ||
            statusFilter ||
            onlyUnassignedCounselors ||
            searchQuery.trim() !== '',
    );

    const clearFilters = () => {
        setRoleFilter('');
        setSchoolFilter('');
        setStatusFilter('');
        setOnlyUnassignedCounselors(false);
        setSearchQuery('');
        searchInputRef.current?.focus();
    };

    const handleDismissCreatedCredential = useCallback(() => {
        setCreatedCredential(null);
        setCopyCredentialError((prev) => (prev?.key === 'create' ? null : prev));
    }, []);

    const handleCreateCopySuccess = useCallback(() => {
        handleCredentialCopySuccess('create');
    }, [handleCredentialCopySuccess]);

    const handleCreateCopyError = useCallback(
        (reason: CopyErrorReason) => {
            handleCredentialCopyError('create', reason);
        },
        [handleCredentialCopyError],
    );

    const showUnassignedCell =
        !scopedSchoolId &&
        !schoolFilter &&
        ((!roleFilter || roleFilter === 'counselor') || userOverview.unassignedCounselorCount > 0);

    return (
        <section className="admin-view-shell" aria-labelledby="admin-users-heading">
            <div className="workspace-header" data-page-enter>
                <div>
                    <h1 id="admin-users-heading" className="workspace-title">
                        Tài khoản
                    </h1>
                    <p className="workspace-subtitle">
                        Tạo tài khoản, gắn trường, đổi mật khẩu hoặc khóa.
                    </p>
                </div>

                <div className="admin-header-actions">
                    <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        onClick={() => {
                            setReloadNonce((prev) => prev + 1);
                            onRefreshSchools?.();
                        }}
                        disabled={isUsersLoadingView || usersFetchCooldown.isCoolingDown}
                    >
                        <RefreshCw
                            size={14}
                            className={isUsersLoadingView ? 'icon-spin' : undefined}
                            aria-hidden="true"
                        />
                        <span>
                            {isUsersLoadingView
                                ? 'Đang tải…'
                                : usersFetchCooldown.isCoolingDown
                                    ? `Chờ ${usersFetchCooldown.remainingSeconds}s`
                                    : 'Làm mới'}
                        </span>
                    </button>

                    <button
                        ref={createTriggerRef}
                        type="button"
                        className="btn btn-primary btn-sm"
                        aria-expanded={createOpen}
                        aria-controls="admin-create-user-panel"
                        disabled={createOpen && isCreateSubmitting}
                        onClick={() => {
                            if (createOpen) {
                                closeCreatePanel(false);
                            } else {
                                setCreateOpen(true);
                            }
                        }}
                    >
                        <UserPlus size={15} aria-hidden="true" />
                        <span>Tạo tài khoản mới</span>
                    </button>
                </div>
            </div>

            <div className="admin-page-stack" data-page-enter>
                {users.length > 0 ? (
                    <section
                        className="admin-overview-band"
                        aria-label="Tổng quan tài khoản"
                    >
                        <div className="admin-summary-row">
                            <button
                                type="button"
                                className={`admin-summary-item${statusFilter === '' && !onlyUnassignedCounselors ? ' admin-summary-item--active' : ''}`}
                                aria-pressed={statusFilter === '' && !onlyUnassignedCounselors}
                                onClick={() => {
                                    setStatusFilter('');
                                    setOnlyUnassignedCounselors(false);
                                }}
                            >
                                <span className="admin-summary-label">
                                    {roleFilter || schoolFilter
                                        ? 'Trong phạm vi lọc'
                                        : 'Tổng tài khoản'}
                                </span>
                                <strong className="admin-summary-value">{users.length}</strong>
                            </button>

                            <span className="admin-summary-sep" aria-hidden="true" />

                            <button
                                type="button"
                                className={`admin-summary-item${statusFilter === 'active' ? ' admin-summary-item--active' : ''}`}
                                aria-pressed={statusFilter === 'active'}
                                onClick={() => {
                                    setOnlyUnassignedCounselors(false);
                                    setStatusFilter((prev) => (prev === 'active' ? '' : 'active'));
                                }}
                            >
                                <span className="admin-summary-label">Đang hoạt động</span>
                                <strong className="admin-summary-value">
                                    {userOverview.activeCount}
                                </strong>
                            </button>

                            <span className="admin-summary-sep" aria-hidden="true" />

                            <button
                                type="button"
                                className={`admin-summary-item${statusFilter === 'disabled' ? ' admin-summary-item--active' : ''}${userOverview.disabledCount > 0 ? ' admin-summary-item--danger' : ''}`}
                                aria-pressed={statusFilter === 'disabled'}
                                onClick={() => {
                                    setOnlyUnassignedCounselors(false);
                                    setStatusFilter((prev) =>
                                        prev === 'disabled' ? '' : 'disabled',
                                    );
                                }}
                            >
                                {userOverview.disabledCount > 0 ? (
                                    <span className="admin-ledger-dot admin-ledger-dot--danger" aria-hidden="true" />
                                ) : null}
                                <span className="admin-summary-label">Đã khóa</span>
                                <strong className="admin-summary-value">
                                    {userOverview.disabledCount}
                                </strong>
                            </button>

                            {showUnassignedCell ? (
                                <>
                                    <span className="admin-summary-sep" aria-hidden="true" />
                                    <button
                                        type="button"
                                        className={`admin-summary-item${onlyUnassignedCounselors ? ' admin-summary-item--active' : ''}${userOverview.unassignedCounselorCount > 0 ? ' admin-summary-item--warn' : ''}`}
                                        aria-pressed={onlyUnassignedCounselors}
                                        onClick={() => {
                                            setOnlyUnassignedCounselors((prev) => {
                                                const next = !prev;
                                                if (next) {
                                                    setStatusFilter('');
                                                }
                                                return next;
                                            });
                                        }}
                                    >
                                        {userOverview.unassignedCounselorCount > 0 ? (
                                            <span className="admin-ledger-dot admin-ledger-dot--warn" aria-hidden="true" />
                                        ) : null}
                                        <span className="admin-summary-label">TVV chưa gắn trường</span>
                                        <strong className="admin-summary-value">
                                            {userOverview.unassignedCounselorCount}
                                        </strong>
                                    </button>
                                </>
                            ) : null}
                        </div>
                    </section>
                ) : null}

                {createOpen ? (
                    <AdminCreateUserCard
                        key={user.id}
                        user={user}
                        scopedSchoolId={scopedSchoolId}
                        schools={schools}
                        indexedSchools={indexedSchools}
                        schoolsLoading={schoolsLoading}
                        schoolsError={schoolsError}
                        onRefreshSchools={onRefreshSchools}
                        hasActiveRowAction={activeRowAction !== null}
                        createdCredential={createdCredential}
                        copyCredentialErrorMessage={
                            copyCredentialError?.key === 'create'
                                ? copyCredentialError.message
                                : null
                        }
                        client={client}
                        onMutationStart={handleCreateMutationStart}
                        onUserCreated={handleUserCreated}
                        onClearCreatedCredential={handleDismissCreatedCredential}
                        onCopySuccess={handleCreateCopySuccess}
                        onCopyError={handleCreateCopyError}
                        onSubmittingChange={setIsCreateSubmitting}
                        onClose={closeCreatePanel}
                    />
                ) : createdCredential ? (
                    <CreatedCredentialNotice
                        credential={createdCredential}
                        copyErrorMessage={
                            copyCredentialError?.key === 'create'
                                ? copyCredentialError.message
                                : null
                        }
                        onCopySuccess={handleCreateCopySuccess}
                        onCopyError={handleCreateCopyError}
                        onDismiss={handleDismissCreatedCredential}
                    />
                ) : null}

                <section className="admin-directory-section" aria-labelledby="users-directory-heading">
                    <h2
                        id="users-directory-heading"
                        ref={directoryHeadingRef}
                        tabIndex={-1}
                        className="sr-only admin-directory-heading"
                    >
                        Danh sách tài khoản
                    </h2>

                    <div className="admin-card-body">
                        <div className="admin-directory-toolbar">
                            <div className="triage-filter-chips admin-filter-chips--scroll" role="group" aria-label="Lọc theo vai trò">
                                <button
                                    type="button"
                                    className={`filter-chip${roleFilter === '' ? ' filter-chip--active' : ''}`}
                                    aria-pressed={roleFilter === ''}
                                    onClick={() => handleSelectRoleFilter('')}
                                >
                                    <span>Tất cả</span>
                                    {!roleFilter && users.length > 0 ? (
                                        <span className="admin-chip-count" aria-hidden="true">
                                            {users.length}
                                        </span>
                                    ) : null}
                                </button>
                                {(['school_staff', 'counselor', 'student', 'admin'] as const).map((itemRole) => (
                                    <button
                                        key={itemRole}
                                        type="button"
                                        className={`filter-chip${roleFilter === itemRole ? ' filter-chip--active' : ''}`}
                                        aria-pressed={roleFilter === itemRole}
                                        onClick={() =>
                                            handleSelectRoleFilter(
                                                roleFilter === itemRole ? '' : itemRole,
                                            )
                                        }
                                    >
                                        <span>{getUserRoleLabel(itemRole)}</span>
                                        {!roleFilter && userOverview.roleCounts[itemRole] > 0 ? (
                                            <span className="admin-chip-count" aria-hidden="true">
                                                {userOverview.roleCounts[itemRole]}
                                            </span>
                                        ) : null}
                                    </button>
                                ))}
                            </div>

                            <div className="admin-directory-filters">
                                <div className="triage-search-wrap" role="search">
                                    <Search size={15} className="triage-search-icon" aria-hidden="true" />
                                    <input
                                        ref={searchInputRef}
                                        type="search"
                                        aria-label="Tìm kiếm tài khoản"
                                        className="input triage-search-input"
                                        placeholder="Tìm tên đăng nhập, họ tên…"
                                        value={searchQuery}
                                        onChange={(event) => setSearchQuery(event.target.value)}
                                    />
                                    {searchQuery ? (
                                        <button
                                            type="button"
                                            className="triage-search-clear"
                                            aria-label="Xóa từ khóa tìm kiếm tài khoản"
                                            onClick={() => {
                                                setSearchQuery('');
                                                searchInputRef.current?.focus();
                                            }}
                                        >
                                            <X size={14} aria-hidden="true" />
                                        </button>
                                    ) : null}
                                </div>

                                {!scopedSchoolId && schools.length > 0 ? (
                                    <select
                                        aria-label="Lọc theo trường"
                                        className="select triage-status-select"
                                        value={schoolFilter}
                                        onChange={(event) =>
                                            handleSelectSchoolFilter(event.target.value)
                                        }
                                    >
                                        <option value="">Tất cả trường</option>
                                        {schools.map((school) => (
                                            <option key={school.id} value={school.id}>
                                                {formatSchoolDisplay(school)}
                                            </option>
                                        ))}
                                    </select>
                                ) : null}

                                <select
                                    aria-label="Lọc theo trạng thái tài khoản"
                                    className="select triage-status-select"
                                    value={statusFilter}
                                    onChange={(event) =>
                                        setStatusFilter(event.target.value as StatusFilter)
                                    }
                                >
                                    <option value="">Tất cả trạng thái</option>
                                    <option value="active">Hoạt động</option>
                                    <option value="disabled">Đã khóa</option>
                                </select>
                            </div>
                        </div>

                        <span
                            className={`font-tabular admin-result-count${
                                filteredUsers.length === users.length && users.length > 0
                                    ? ' sr-only'
                                    : ''
                            }`}
                        >
                            {filteredUsers.length}/{users.length} tài khoản
                        </span>

                        {users.length >= ADMIN_USERS_SERVER_LIMIT ? (
                            <div className="alert alert-warn alert-spacer" role="status">
                                <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                <span>
                                    Đang hiển thị tối đa {ADMIN_USERS_SERVER_LIMIT} tài khoản gần nhất. Chọn bộ lọc vai trò hoặc trường để thu hẹp danh sách.
                                </span>
                            </div>
                        ) : null}

                        {directoryActionError ? (
                            <div className="alert alert-danger alert-spacer" role="alert">
                                <AlertCircle size={16} aria-hidden="true" />
                                <span>
                                    {formatCooldownErrorMessage(
                                        directoryActionError,
                                        rowActionCooldown.remainingSeconds,
                                    )}
                                </span>
                            </div>
                        ) : null}

                        {resetCredential ? (
                            <div
                                ref={resetCredentialRef}
                                tabIndex={-1}
                                className="alert alert-info admin-invite-notice alert-spacer"
                                role="status"
                                aria-live="polite"
                            >
                                <div className="admin-invite-notice-copy">
                                    <CheckCircle2 size={16} className="alert-icon" aria-hidden="true" />
                                    <div>
                                        <span>{resetCredential.summary}</span>
                                        <div className="admin-invite-notice-code">
                                            <span className="font-tabular">
                                                {resetCredential.username} / {resetCredential.password}
                                            </span>
                                            <CopyButton
                                                value={`Tên đăng nhập: ${resetCredential.username}\nMật khẩu: ${resetCredential.password}`}
                                                label="Sao chép thông tin"
                                                copiedLabel="Đã sao chép"
                                                variant="outline"
                                                size="sm"
                                                onCopied={() => handleCredentialCopySuccess('reset')}
                                                onCopyError={(reason) =>
                                                    handleCredentialCopyError('reset', reason)
                                                }
                                            />
                                            <button
                                                type="button"
                                                className="btn btn-ghost btn-sm"
                                                onClick={() => {
                                                    setResetCredential(null);
                                                    setCopyCredentialError((prev) =>
                                                        prev?.key === 'reset' ? null : prev,
                                                    );
                                                }}
                                            >
                                                Đóng
                                            </button>
                                        </div>
                                        {copyCredentialError?.key === 'reset' ? (
                                            <p className="field-validation-error" role="status">
                                                {copyCredentialError.message}
                                            </p>
                                        ) : null}
                                    </div>
                                </div>
                            </div>
                        ) : null}

                        {directoryNotice ? (
                            <div className="alert alert-info alert-spacer" role="status" aria-live="polite">
                                <CheckCircle2 size={16} aria-hidden="true" />
                                <span>{directoryNotice}</span>
                            </div>
                        ) : null}

                        {isUsersLoadingView && filteredUsers.length === 0 ? (
                            <Skeleton variant="list" rows={4} label="Đang tải danh sách tài khoản…" />
                        ) : usersError ? (
                            <div className="alert alert-danger" role="alert">
                                <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                <div className="alert-body">
                                    <div>
                                        {formatCooldownErrorMessage(
                                            usersError,
                                            usersFetchCooldown.remainingSeconds,
                                        )}
                                    </div>
                                    <button
                                        type="button"
                                        className="btn btn-sm alert-action-btn"
                                        disabled={loadingUsers || usersFetchCooldown.isCoolingDown}
                                        onClick={() => setReloadNonce((prev) => prev + 1)}
                                    >
                                        {usersFetchCooldown.isCoolingDown
                                            ? `Chờ ${usersFetchCooldown.remainingSeconds}s`
                                            : 'Thử lại'}
                                    </button>
                                </div>
                            </div>
                        ) : filteredUsers.length === 0 ? (
                            <div className="admin-empty-state">
                                <p className="detail-muted-copy">
                                    {hasActiveFilters
                                        ? 'Không có tài khoản khớp bộ lọc.'
                                        : 'Chưa có tài khoản nào.'}
                                </p>
                                {hasActiveFilters ? (
                                    <button
                                        type="button"
                                        className="btn btn-sm"
                                        onClick={clearFilters}
                                    >
                                        Xóa bộ lọc
                                    </button>
                                ) : null}
                            </div>
                        ) : (
                            <div className="admin-table-scroll">
                                <table className="admin-user-table" aria-label="Danh sách tài khoản">
                                    <colgroup>
                                        <col className="admin-user-col-identity" />
                                        <col className="admin-user-col-role" />
                                        <col className="admin-user-col-status" />
                                        <col className="admin-user-col-actions" />
                                    </colgroup>
                                    <thead>
                                        <tr>
                                            <th scope="col">Tài khoản</th>
                                            <th scope="col">Vai trò &amp; Trường</th>
                                            <th scope="col">Trạng thái</th>
                                            <th scope="col" className="admin-table-col-actions">
                                                <span className="sr-only">Thao tác</span>
                                            </th>
                                        </tr>
                                    </thead>
                                    {filteredUsers.map((item) => {
                                        const rowBusyMode =
                                            busyAction?.userId === item.id ? busyAction.mode : null;
                                        const rowDrawerMode =
                                            activeRowAction?.userId === item.id
                                                ? activeRowAction.mode
                                                : null;
                                        const isResettingPassword = rowDrawerMode === 'password';
                                        const isEditingSchools = rowDrawerMode === 'schools';

                                        return (
                                            <AdminUserRow
                                                key={item.id}
                                                item={item}
                                                schoolsById={schoolsById}
                                                schools={schools}
                                                scopedSchoolId={scopedSchoolId}
                                                anyBusy={Boolean(busyAction)}
                                                busyMode={rowBusyMode}
                                                rowCooldownSeconds={rowActionCooldown.remainingSeconds}
                                                activeDrawerMode={rowDrawerMode}
                                                rowDrawerError={rowDrawerMode ? rowDrawerError : null}
                                                resetPasswordDraft={
                                                    isResettingPassword ? resetPasswordDraft : ''
                                                }
                                                showResetPassword={
                                                    isResettingPassword ? showResetPassword : false
                                                }
                                                assignSchoolsDraft={
                                                    isEditingSchools
                                                        ? assignSchoolsDraft
                                                        : EMPTY_STRING_LIST
                                                }
                                                assignSchoolsDraftSet={
                                                    isEditingSchools
                                                        ? assignSchoolsDraftSet
                                                        : EMPTY_STRING_SET
                                                }
                                                assignSchoolSearch={
                                                    isEditingSchools ? assignSchoolSearch : ''
                                                }
                                                filteredAssignSchools={
                                                    isEditingSchools
                                                        ? filteredAssignSchools
                                                        : EMPTY_SCHOOL_LIST
                                                }
                                                onOpenSchoolsDrawer={openSchoolsDrawer}
                                                onOpenPasswordDrawer={openPasswordDrawer}
                                                onOpenDisableConfirmDrawer={openDisableConfirmDrawer}
                                                onToggleUserStatus={handleToggleUserStatusClick}
                                                onCloseRowDrawer={closeRowDrawer}
                                                onRegisterDrawerNode={registerDrawerNode}
                                                onResetPasswordSubmit={handleResetPasswordFormSubmit}
                                                onGenerateResetPassword={handleGenerateResetPassword}
                                                onResetPasswordDraftChange={
                                                    handleResetPasswordDraftChange
                                                }
                                                onToggleShowResetPassword={
                                                    handleToggleShowResetPassword
                                                }
                                                onSaveCounselorSchools={
                                                    handleSaveCounselorSchoolsFormSubmit
                                                }
                                                onAssignSchoolSearchChange={setAssignSchoolSearch}
                                                onSelectAllAssignSchools={
                                                    handleSelectAllAssignSchools
                                                }
                                                onClearAssignSchools={handleClearAssignSchools}
                                                onToggleAssignSchool={handleToggleAssignSchool}
                                            />
                                        );
                                    })}
                                </table>
                            </div>
                        )}
                    </div>
                </section>
            </div>
        </section>
    );
}
