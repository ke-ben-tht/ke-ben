import {
    memo,
    useCallback,
    useDeferredValue,
    useEffect,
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
import { CopyButton, type CopyErrorReason } from '../../../shared/components/arc/CopyButton';
import { Skeleton } from '../../../shared/components/arc/Skeleton';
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
import './admin.css';

interface AdminUsersViewProps {
    user: UserProfile;
    schools: School[];
    schoolsLoading?: boolean;
    schoolsError?: string | null;
    onRefreshSchools?: () => void;
    refreshNonce?: number;
    client?: ApiClient;
}

const ADMIN_USERS_SERVER_LIMIT = 200;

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

    return (
        <li className={`admin-user-row${activeDrawerMode ? ' admin-user-row--expanded' : ''}`}>
            <div className="admin-user-row-bar">
                <div className="admin-user-row-main">
                    <div className="admin-user-identity">
                        <span className="font-tabular admin-user-username">{item.username}</span>
                        {item.name ? (
                            <span className="admin-user-name">{item.name}</span>
                        ) : null}
                    </div>
                    <div className="admin-user-meta">
                        <span className={`role-pill role-pill--${item.role}`}>
                            {getUserRoleLabel(item.role)}
                        </span>
                        <span className="admin-user-schools">
                            {assignedSchoolNames.length > 0
                                ? assignedSchoolNames.join(', ')
                                : 'Chưa gắn trường'}
                        </span>
                    </div>
                </div>

                <div className="admin-user-row-right">
                    <div className="admin-user-row-status">
                        <span
                            className={`admin-status-badge${item.status === 'disabled' ? ' admin-status-badge--disabled' : ''}`}
                        >
                            {item.status === 'disabled' ? 'Đã khóa' : 'Hoạt động'}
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
                                className={`btn btn-ghost btn-sm${item.status === 'active' ? ' admin-action-danger' : ''}${isConfirmingDisable ? ' admin-action-active' : ''}`}
                                aria-expanded={item.status === 'active' ? isConfirmingDisable : undefined}
                                aria-controls={
                                    item.status === 'active'
                                        ? `user-disable-drawer-${item.id}`
                                        : undefined
                                }
                                disabled={anyBusy}
                                onClick={(event) => {
                                    if (item.status === 'disabled') {
                                        onToggleUserStatus(item);
                                    } else {
                                        onOpenDisableConfirmDrawer(item, event.currentTarget);
                                    }
                                }}
                            >
                                {item.status === 'disabled' ? (
                                    <>
                                        <UserCheck size={13} aria-hidden="true" />
                                        <span>{isStatusBusy ? 'Đang mở khóa…' : 'Mở khóa'}</span>
                                    </>
                                ) : (
                                    <>
                                        <Ban size={13} aria-hidden="true" />
                                        <span>{isStatusBusy ? 'Đang khóa…' : 'Khóa'}</span>
                                    </>
                                )}
                            </button>
                        </div>
                    ) : null}
                </div>
            </div>

            {isConfirmingDisable ? (
                <div
                    id={`user-disable-drawer-${item.id}`}
                    ref={(element) => onRegisterDrawerNode(`disable:${item.id}`, element)}
                    className="admin-inline-drawer"
                    role="region"
                    aria-label={`Xác nhận khóa ${item.username}`}
                >
                    <p className="admin-confirm-copy">
                        Khóa tài khoản <strong className="font-tabular">{item.username}</strong>? Người dùng sẽ bị đăng xuất ngay lập tức.
                    </p>
                    {rowDrawerError ? (
                        <div className="alert alert-danger alert-spacer-sm" role="alert">
                            <AlertCircle size={15} className="alert-icon" aria-hidden="true" />
                            <span>{rowDrawerError}</span>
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
                            disabled={isStatusBusy}
                            onClick={() => onToggleUserStatus(item)}
                        >
                            {isStatusBusy ? 'Đang khóa…' : 'Xác nhận khóa'}
                        </button>
                    </div>
                </div>
            ) : null}

            {isResettingPassword ? (
                <form
                    id={`user-password-drawer-${item.id}`}
                    ref={(element) => onRegisterDrawerNode(`password:${item.id}`, element)}
                    className="admin-inline-drawer"
                    onSubmit={(event) => onResetPasswordSubmit(event, item)}
                    noValidate
                >
                    {rowDrawerError ? (
                        <div className="alert alert-danger" role="alert">
                            <AlertCircle size={15} aria-hidden="true" />
                            <span>{rowDrawerError}</span>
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
                                aria-invalid={Boolean(rowDrawerError) || undefined}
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
                        <button type="submit" className="btn btn-primary btn-sm" disabled={isPasswordBusy}>
                            {isPasswordBusy ? 'Đang lưu…' : 'Lưu mật khẩu'}
                        </button>
                    </div>
                </form>
            ) : null}

            {isEditingSchools ? (
                <form
                    id={`user-schools-drawer-${item.id}`}
                    ref={(element) => onRegisterDrawerNode(`schools:${item.id}`, element)}
                    className="admin-inline-drawer"
                    onSubmit={(event) => onSaveCounselorSchools(event, item)}
                    noValidate
                >
                    {rowDrawerError ? (
                        <div className="alert alert-danger" role="alert">
                            <AlertCircle size={15} aria-hidden="true" />
                            <span>{rowDrawerError}</span>
                        </div>
                    ) : null}

                    <div className="field">
                        <span className="field-label">
                            Trường phụ trách của {item.username}
                        </span>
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
                                                disabled={isSchoolsBusy}
                                                onClick={onSelectAllAssignSchools}
                                            >
                                                Chọn tất cả
                                            </button>
                                            <button
                                                type="button"
                                                className="btn btn-ghost btn-xs"
                                                disabled={
                                                    isSchoolsBusy ||
                                                    assignSchoolsDraft.length === 0
                                                }
                                                onClick={onClearAssignSchools}
                                            >
                                                Bỏ chọn
                                            </button>
                                        </div>
                                    </div>
                                ) : null}
                                <div
                                    className="admin-school-checkboxes admin-school-checkboxes--grid"
                                    data-lenis-prevent
                                    role="group"
                                    aria-label={`Phân công trường cho ${item.username}`}
                                >
                                    {filteredAssignSchools.length === 0 ? (
                                        <p className="detail-muted-copy">Không tìm thấy trường phù hợp.</p>
                                    ) : (
                                        filteredAssignSchools.map((school) => {
                                            const checked = assignSchoolsDraftSet.has(school.id);
                                            return (
                                                <label key={school.id} className="triage-checkbox-row">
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
                            disabled={isSchoolsBusy || schools.length === 0}
                        >
                            {isSchoolsBusy ? 'Đang lưu…' : 'Lưu'}
                        </button>
                    </div>
                </form>
            ) : null}
        </li>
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

export function AdminUsersView({
    user,
    schools,
    schoolsLoading = false,
    schoolsError = null,
    onRefreshSchools,
    refreshNonce = 0,
    client = apiClient,
}: AdminUsersViewProps) {
    const scopedSchoolId = user.school_id?.trim() || '';

    const [createOpen, setCreateOpen] = useState(false);
    const [role, setRole] = useState<AdminCreatableRole>('school_staff');
    const [username, setUsername] = useState('');
    const [name, setName] = useState('');
    const [password, setPassword] = useState('');
    const [showPassword, setShowPassword] = useState(false);
    const [schoolId, setSchoolId] = useState(() => scopedSchoolId || schools[0]?.id || '');
    const [counselorSchoolIds, setCounselorSchoolIds] = useState<string[]>(() =>
        scopedSchoolId ? [scopedSchoolId] : [],
    );

    const [submitting, setSubmitting] = useState(false);
    const [formError, setFormError] = useState<string | null>(null);
    const [invalidField, setInvalidField] = useState<CreateInvalidField>(null);
    const [createdCredential, setCreatedCredential] = useState<OneTimeCredential | null>(null);
    const [copyCredentialError, setCopyCredentialError] = useState<{
        key: 'create' | 'reset';
        message: string;
    } | null>(null);
    const [createSchoolSearch, setCreateSchoolSearch] = useState('');

    const [users, setUsers] = useState<AdminManagedUser[]>([]);
    const [loadingUsers, setLoadingUsers] = useState(true);
    const [usersError, setUsersError] = useState<string | null>(null);
    const [reloadNonce, setReloadNonce] = useState(0);

    const [roleFilter, setRoleFilter] = useState<UserRole | ''>('');
    const [schoolFilter, setSchoolFilter] = useState('');
    const [statusFilter, setStatusFilter] = useState<StatusFilter>('');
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
    const [rowDrawerError, setRowDrawerError] = useState<string | null>(null);
    const isMountedRef = useRef(true);
    const submittingRef = useRef(false);
    const busyActionRef = useRef(false);
    const roleFilterRef = useRef(roleFilter);
    roleFilterRef.current = roleFilter;
    const schoolFilterRef = useRef(schoolFilter);
    schoolFilterRef.current = schoolFilter;
    const activeRowActionRef = useRef(activeRowAction);
    activeRowActionRef.current = activeRowAction;
    const activeDrawerRef = useRef<HTMLElement | null>(null);
    const activeDrawerKeyRef = useRef<string | null>(null);
    const drawerTriggerRef = useRef<HTMLButtonElement | null>(null);
    const createPanelRef = useRef<HTMLElement | null>(null);
    const createTriggerRef = useRef<HTMLButtonElement | null>(null);
    const usernameInputRef = useRef<HTMLInputElement | null>(null);
    const nameInputRef = useRef<HTMLInputElement | null>(null);
    const passwordInputRef = useRef<HTMLInputElement | null>(null);
    const schoolSelectRef = useRef<HTMLSelectElement | null>(null);

    const closeCreatePanel = useCallback((restoreFocus = false) => {
        if (submittingRef.current) {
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
        setActiveRowAction(null);
        setRowDrawerError(null);
        setResetPasswordDraft('');
        setAssignSchoolSearch('');
        if (restoreFocus) {
            drawerTriggerRef.current?.focus();
        }
    }, []);

    const resetCredentialRef = useRef<HTMLDivElement | null>(null);

    useEffect(() => {
        if (!resetCredential) {
            return;
        }
        const node = resetCredentialRef.current;
        if (!node) {
            return;
        }
        node.scrollIntoView?.({
            block: 'nearest',
            behavior: prefersReducedMotion() ? 'auto' : 'smooth',
        });
        node.focus();
    }, [resetCredential]);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
        };
    }, []);

    useEffect(() => {
        setCreateOpen(false);
        setCreatedCredential(null);
        setResetCredential(null);
        setCopyCredentialError(null);
    }, [user.id]);

    useEffect(() => {
        if (!createOpen) {
            return;
        }
        const firstFocusable = createPanelRef.current?.querySelector<HTMLElement>(
            'input:not(:disabled), select:not(:disabled), textarea:not(:disabled)',
        );
        firstFocusable?.focus();
    }, [createOpen]);

    useEffect(() => {
        if (!createOpen) {
            return;
        }
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || submitting) {
                return;
            }
            const panelNode = createPanelRef.current;
            const activeElement = document.activeElement;
            if (activeRowAction) {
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
            closeCreatePanel(true);
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [createOpen, submitting, activeRowAction, closeCreatePanel]);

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
        if (!activeRowAction) {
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
    }, [activeRowAction, busyAction, closeRowDrawer]);

    useEffect(() => {
        if (scopedSchoolId) {
            setSchoolId(scopedSchoolId);
            setCounselorSchoolIds([scopedSchoolId]);
            return;
        }
        if (!schoolId && schools.length > 0) {
            setSchoolId(schools[0].id);
        }
    }, [scopedSchoolId, schools, schoolId]);

    useEffect(() => {
        let cancelled = false;
        const controller = new AbortController();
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
                if (!cancelled && !controller.signal.aborted) {
                    setUsers(loaded);
                }
            })
            .catch((error) => {
                if (
                    cancelled ||
                    controller.signal.aborted ||
                    (error instanceof Error && error.name === 'AbortError')
                ) {
                    return;
                }
                setUsersError(
                    error instanceof ApiError
                        ? error.message
                        : 'Không tải được danh sách tài khoản.',
                );
            })
            .finally(() => {
                if (!cancelled && !controller.signal.aborted) {
                    setLoadingUsers(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [client, reloadNonce, refreshNonce, roleFilter, schoolFilter]);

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

    const filteredUsers = useMemo(() => {
        const query = normalizeSearchVI(deferredSearchQuery.trim());
        if (!roleFilter && !schoolFilter && !statusFilter && !query) {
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
    }, [users, indexedUsers, roleFilter, schoolFilter, statusFilter, deferredSearchQuery]);

    useEffect(() => {
        if (
            activeRowAction &&
            !busyAction &&
            !filteredUsers.some((item) => item.id === activeRowAction.userId)
        ) {
            closeRowDrawer(false);
        }
    }, [activeRowAction, filteredUsers, busyAction, closeRowDrawer]);

    const counselorSchoolIdSet = useMemo(() => new Set(counselorSchoolIds), [counselorSchoolIds]);
    const assignSchoolsDraftSet = useMemo(() => new Set(assignSchoolsDraft), [assignSchoolsDraft]);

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

    const selectedRoleOption =
        CREATABLE_ROLE_OPTIONS.find((item) => item.value === role) ?? CREATABLE_ROLE_OPTIONS[0];

    const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (submittingRef.current || submitting) {
            return;
        }

        const normalizedUsername = username.trim().toLowerCase();
        if (!USERNAME_PATTERN.test(normalizedUsername)) {
            setInvalidField('username');
            setFormError(
                'Tên đăng nhập 3–32 ký tự (chữ thường, số, _, ., -).',
            );
            setCreatedCredential(null);
            usernameInputRef.current?.focus();
            return;
        }

        const passwordChars = Array.from(password).length;
        const passwordBytes = utf8ByteLength(password);
        if (passwordChars < 6 || passwordBytes > 72) {
            setInvalidField('password');
            setFormError('Mật khẩu từ 6 đến 72 ký tự (tối đa 72 byte UTF-8).');
            setCreatedCredential(null);
            passwordInputRef.current?.focus();
            return;
        }

        if ([...name.trim()].length > 120) {
            setInvalidField('name');
            setFormError('Họ tên tối đa 120 ký tự.');
            setCreatedCredential(null);
            nameInputRef.current?.focus();
            return;
        }

        const effectiveSchoolId = scopedSchoolId || schoolId.trim();
        if ((role === 'school_staff' || role === 'student') && !effectiveSchoolId) {
            setInvalidField('school');
            setFormError('Chọn trường cho tài khoản này.');
            setCreatedCredential(null);
            schoolSelectRef.current?.focus();
            return;
        }

        const submittedPassword = password;
        submittingRef.current = true;
        setSubmitting(true);
        setInvalidField(null);
        setFormError(null);
        setCreatedCredential(null);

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
            if (!isMountedRef.current) {
                return;
            }
            const matchesRole = !roleFilterRef.current || created.role === roleFilterRef.current;
            const matchesSchool =
                !schoolFilterRef.current ||
                created.school_id === schoolFilterRef.current ||
                (created.school_ids ?? []).includes(schoolFilterRef.current);
            if (matchesRole && matchesSchool) {
                setUsers((prev) => [created, ...prev.filter((item) => item.id !== created.id)]);
            }
            setUsername('');
            setName('');
            setPassword('');
            setShowPassword(false);
            setCounselorSchoolIds(scopedSchoolId ? [scopedSchoolId] : []);
            setCreateSchoolSearch('');
            setCopyCredentialError((prev) => (prev?.key === 'create' ? null : prev));
            setCreatedCredential({
                username: created.username,
                password: submittedPassword,
                summary: `Đã tạo tài khoản ${created.username} (${getUserRoleLabel(created.role)}).`,
            });
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            setFormError(
                error instanceof ApiError ? error.message : 'Không tạo được tài khoản.',
            );
        } finally {
            submittingRef.current = false;
            if (isMountedRef.current) {
                setSubmitting(false);
            }
        }
    };

    const replaceUserRow = useCallback((updated: AdminManagedUser) => {
        setUsers((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
    }, []);

    const handleToggleUserStatus = useCallback(
        async (target: AdminManagedUser) => {
            if (busyActionRef.current) {
                return;
            }
            const nextStatus = target.status === 'disabled' ? 'active' : 'disabled';
            busyActionRef.current = true;
            setBusyAction({ userId: target.id, mode: 'status' });
            setDirectoryActionError(null);
            setDirectoryNotice(null);
            setResetCredential(null);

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
        [client, closeRowDrawer, replaceUserRow],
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
            if (busyActionRef.current) {
                return;
            }

            const submittedPassword = resetPasswordDraftRef.current;
            const passwordChars = Array.from(submittedPassword).length;
            const passwordBytes = utf8ByteLength(submittedPassword);
            if (passwordChars < 6 || passwordBytes > 72) {
                setRowDrawerError('Mật khẩu mới từ 6 đến 72 ký tự (tối đa 72 byte UTF-8).');
                return;
            }

            busyActionRef.current = true;
            setBusyAction({ userId: target.id, mode: 'password' });
            setRowDrawerError(null);
            setDirectoryNotice(null);
            setResetCredential(null);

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
        [client, closeRowDrawer, replaceUserRow],
    );

    const handleSaveCounselorSchools = useCallback(
        async (event: FormEvent<HTMLFormElement>, target: AdminManagedUser) => {
            event.preventDefault();
            if (busyActionRef.current || schools.length === 0) {
                return;
            }

            busyActionRef.current = true;
            setBusyAction({ userId: target.id, mode: 'schools' });
            setRowDrawerError(null);
            setDirectoryNotice(null);
            setResetCredential(null);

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
        [client, closeRowDrawer, replaceUserRow, schools.length],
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

    const handleSelectAllAssignSchools = useCallback(() => {
        setAssignSchoolsDraft(schools.map((school) => school.id));
    }, [schools]);

    const handleClearAssignSchools = useCallback(() => {
        setAssignSchoolsDraft([]);
    }, []);

    const handleToggleAssignSchool = useCallback((targetSchoolId: string) => {
        setAssignSchoolsDraft((prev) =>
            prev.includes(targetSchoolId)
                ? prev.filter((id) => id !== targetSchoolId)
                : [...prev, targetSchoolId],
        );
    }, []);

    const hasActiveFilters = Boolean(
        roleFilter || schoolFilter || statusFilter || searchQuery.trim() !== '',
    );

    const clearFilters = () => {
        setRoleFilter('');
        setSchoolFilter('');
        setStatusFilter('');
        setSearchQuery('');
    };

    const indexedSchools = useMemo(
        () =>
            schools.map((item) => ({
                school: item,
                searchText: normalizeSearchVI(`${item.name} ${item.id} ${item.level}`),
            })),
        [schools],
    );

    const filteredCreateSchools = useMemo(() => {
        const q = normalizeSearchVI(createSchoolSearch.trim());
        if (!q) {
            return schools;
        }
        return indexedSchools
            .filter((entry) => entry.searchText.includes(q))
            .map((entry) => entry.school);
    }, [schools, indexedSchools, createSchoolSearch]);

    const filteredAssignSchools = useMemo(() => {
        const q = normalizeSearchVI(assignSchoolSearch.trim());
        if (!q) {
            return schools;
        }
        return indexedSchools
            .filter((entry) => entry.searchText.includes(q))
            .map((entry) => entry.school);
    }, [schools, indexedSchools, assignSchoolSearch]);

    const handleDismissCreatedCredential = useCallback(() => {
        setCreatedCredential(null);
        setCopyCredentialError((prev) => (prev?.key === 'create' ? null : prev));
    }, []);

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
                        disabled={loadingUsers}
                    >
                        <RefreshCw size={14} className={loadingUsers ? 'icon-spin' : undefined} aria-hidden="true" />
                        <span>{loadingUsers ? 'Đang tải…' : 'Làm mới'}</span>
                    </button>

                    <button
                        ref={createTriggerRef}
                        type="button"
                        className="btn btn-primary btn-sm"
                        aria-expanded={createOpen}
                        aria-controls="admin-create-user-panel"
                        disabled={createOpen && submitting}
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
                {createOpen ? (
                    <section
                        id="admin-create-user-panel"
                        ref={createPanelRef}
                        className="admin-surface-card admin-create-card"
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
                                onClick={() => closeCreatePanel(true)}
                            >
                                <X size={16} aria-hidden="true" />
                            </button>
                        </div>

                        <div className="admin-card-body">
                            <form className="admin-user-form" onSubmit={handleSubmit} noValidate>
                                {formError ? (
                                    <div className="alert alert-danger" role="alert">
                                        <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                                        <span>{formError}</span>
                                    </div>
                                ) : null}

                                {createdCredential ? (
                                    <CreatedCredentialNotice
                                        credential={createdCredential}
                                        copyErrorMessage={
                                            copyCredentialError?.key === 'create'
                                                ? copyCredentialError.message
                                                : null
                                        }
                                        onCopySuccess={() => handleCredentialCopySuccess('create')}
                                        onCopyError={(reason) =>
                                            handleCredentialCopyError('create', reason)
                                        }
                                        onDismiss={handleDismissCreatedCredential}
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
                                            }}
                                        >
                                            {CREATABLE_ROLE_OPTIONS.map((option) => (
                                                <option key={option.value} value={option.value}>
                                                    {option.label}
                                                </option>
                                            ))}
                                        </select>
                                        <span className="detail-muted-copy">{selectedRoleOption.hint}</span>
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
                                                {showPassword ? <EyeOff size={17} aria-hidden="true" /> : <Eye size={17} aria-hidden="true" />}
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
                                        <span className="field-label">Trường phụ trách (tùy chọn)</span>
                                        {schools.length === 0 ? (
                                            scopedSchoolId ? (
                                                <div
                                                    className="admin-school-checkboxes admin-school-checkboxes--grid"
                                                    data-lenis-prevent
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
                                                                disabled={submitting}
                                                                onClick={() =>
                                                                    setCounselorSchoolIds(
                                                                        schools.map((item) => item.id),
                                                                    )
                                                                }
                                                            >
                                                                Chọn tất cả
                                                            </button>
                                                            <button
                                                                type="button"
                                                                className="btn btn-ghost btn-xs"
                                                                disabled={submitting || counselorSchoolIds.length === 0}
                                                                onClick={() => setCounselorSchoolIds([])}
                                                            >
                                                                Bỏ chọn
                                                            </button>
                                                        </div>
                                                    </div>
                                                ) : null}
                                                <div
                                                    className="admin-school-checkboxes admin-school-checkboxes--grid"
                                                    data-lenis-prevent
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
                                                                <label key={item.id} className="triage-checkbox-row">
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
                                        disabled={submitting || (role !== 'counselor' && !scopedSchoolId && schools.length === 0)}
                                    >
                                        <UserPlus size={16} aria-hidden="true" />
                                        <span>{submitting ? 'Đang tạo tài khoản…' : 'Tạo tài khoản'}</span>
                                    </button>
                                </div>
                            </form>
                        </div>
                    </section>
                ) : createdCredential ? (
                    <CreatedCredentialNotice
                        credential={createdCredential}
                        copyErrorMessage={
                            copyCredentialError?.key === 'create'
                                ? copyCredentialError.message
                                : null
                        }
                        onCopySuccess={() => handleCredentialCopySuccess('create')}
                        onCopyError={(reason) => handleCredentialCopyError('create', reason)}
                        onDismiss={handleDismissCreatedCredential}
                    />
                ) : null}

                <section className="admin-surface-card" aria-labelledby="users-directory-heading">
                    <div className="admin-card-header">
                        <div className="heatmap-dimension-title">
                            <Users size={18} className="icon-accent" aria-hidden="true" />
                            <h2 id="users-directory-heading" className="analytics-section-title">
                                Danh sách tài khoản
                            </h2>
                        </div>
                        <span className="font-tabular panel-header-count">
                            {filteredUsers.length}/{users.length} tài khoản
                        </span>
                    </div>

                    <div className="admin-card-body">
                        <div className="admin-directory-toolbar">
                            <div className="triage-filter-chips" role="group" aria-label="Lọc theo vai trò">
                                <button
                                    type="button"
                                    className={`filter-chip${roleFilter === '' ? ' filter-chip--active' : ''}`}
                                    aria-pressed={roleFilter === ''}
                                    onClick={() => setRoleFilter('')}
                                >
                                    Tất cả
                                </button>
                                {(['school_staff', 'counselor', 'student', 'admin'] as const).map((itemRole) => (
                                    <button
                                        key={itemRole}
                                        type="button"
                                        className={`filter-chip${roleFilter === itemRole ? ' filter-chip--active' : ''}`}
                                        aria-pressed={roleFilter === itemRole}
                                        onClick={() => setRoleFilter((prev) => (prev === itemRole ? '' : itemRole))}
                                    >
                                        {getUserRoleLabel(itemRole)}
                                    </button>
                                ))}
                            </div>

                            <div className="admin-directory-filters">
                                <div className="triage-search-wrap" role="search">
                                    <Search size={15} className="triage-search-icon" aria-hidden="true" />
                                    <input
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
                                            onClick={() => setSearchQuery('')}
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
                                        onChange={(event) => setSchoolFilter(event.target.value)}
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
                                <span>{directoryActionError}</span>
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

                        {loadingUsers && filteredUsers.length === 0 ? (
                            <Skeleton variant="list" rows={4} label="Đang tải danh sách tài khoản…" />
                        ) : usersError ? (
                            <div className="alert alert-danger" role="alert">
                                <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                <div className="alert-body">
                                    <div>{usersError}</div>
                                    <button
                                        type="button"
                                        className="btn btn-sm alert-action-btn"
                                        disabled={loadingUsers}
                                        onClick={() => setReloadNonce((prev) => prev + 1)}
                                    >
                                        Thử lại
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
                            <ul className="admin-user-list" aria-label="Danh sách tài khoản">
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
                                            onSelectAllAssignSchools={handleSelectAllAssignSchools}
                                            onClearAssignSchools={handleClearAssignSchools}
                                            onToggleAssignSchool={handleToggleAssignSchool}
                                        />
                                    );
                                })}
                            </ul>
                        )}
                    </div>
                </section>
            </div>
        </section>
    );
}
