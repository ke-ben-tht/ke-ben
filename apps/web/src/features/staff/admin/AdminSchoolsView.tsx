import { memo, useCallback, useDeferredValue, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import {
    AlertCircle,
    Building2,
    CheckCircle2,
    KeyRound,
    Lock,
    Pencil,
    Plus,
    RefreshCw,
    Search,
    Ticket,
    X,
} from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../../shared/api/client';
import { CopyButton, type CopyErrorReason } from '../../../shared/components/arc/CopyButton';
import { Skeleton } from '../../../shared/components/arc/Skeleton';
import { normalizeSearchVI } from '../../../shared/ux';
import {
    SCHOOL_LEVEL_LABELS,
    formatSchoolLevel,
    formatShortDateVI,
    type InviteCode,
    type School,
    type SchoolLevel,
    type UserProfile,
} from '../../../shared/types/api';
import './admin.css';

interface AdminSchoolsViewProps {
    user: UserProfile;
    schools: School[];
    schoolsLoading?: boolean;
    schoolsError?: string | null;
    onSchoolCreated: (school: School) => void;
    onSchoolUpdated: (school: School) => void;
    onRefreshSchools?: () => void;
    refreshNonce?: number;
    client?: ApiClient;
}

const DEFAULT_SLA_ORANGE_MINS = 240;
const DEFAULT_SLA_YELLOW_MINS = 1440;
const DEFAULT_INVITE_MAX_USES = 100;
const DEFAULT_INVITE_EXPIRES_DAYS = 90;
const MAX_SLA_MINS = 43200;
const MAX_INVITE_USES = 100000;
const MAX_INVITE_EXPIRES_DAYS = 3650;
const INVITE_PREVIEW_LIMIT = 3;
const ORANGE_SLA_PRESETS = [
    { label: '2 giờ', mins: 120 },
    { label: '4 giờ', mins: 240 },
    { label: '8 giờ', mins: 480 },
] as const;
const YELLOW_SLA_PRESETS = [
    { label: '12 giờ', mins: 720 },
    { label: '24 giờ', mins: 1440 },
    { label: '48 giờ', mins: 2880 },
] as const;

type ActiveSchoolDrawer =
    | { schoolId: string; mode: 'invite' }
    | { schoolId: string; mode: 'edit' }
    | null;

interface CreatedBannerState {
    message: string;
    inviteCode?: string;
}

function formatDurationMinutesShort(minutes: number): string {
    if (minutes < 60) {
        return `${minutes} phút`;
    }
    const hours = Math.floor(minutes / 60);
    const rem = minutes % 60;
    return rem > 0 ? `${hours}g ${rem}p` : `${hours} giờ`;
}

function parsePositiveInt(raw: string): number | null {
    const trimmed = raw.trim();
    if (!/^\d+$/.test(trimmed)) {
        return null;
    }
    const parsed = Number.parseInt(trimmed, 10);
    return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : null;
}

function formatSlaPreview(raw: string): string | null {
    const parsed = parsePositiveInt(raw);
    if (!parsed || parsed > MAX_SLA_MINS) {
        return null;
    }
    if (parsed >= 1440 && parsed % 1440 === 0) {
        const days = parsed / 1440;
        return `= ${formatDurationMinutesShort(parsed)} (${days} ngày)`;
    }
    return `= ${formatDurationMinutesShort(parsed)}`;
}

function validateInviteInputs(
    rawCode: string,
    rawMaxUses: string,
    rawExpiresDays: string,
): { error: string } | { code: string; maxUses: number; expiresDays: number } {
    const code = rawCode.trim();
    if (code && /\s/.test(code)) {
        return { error: 'Mã mời không chứa khoảng trắng.' };
    }
    if ([...code].length > 64) {
        return { error: 'Mã mời tối đa 64 ký tự.' };
    }
    const maxUses = parsePositiveInt(rawMaxUses);
    if (!maxUses || maxUses > MAX_INVITE_USES) {
        return { error: 'Số lượt dùng từ 1 đến 100.000.' };
    }
    const expiresDays = parsePositiveInt(rawExpiresDays);
    if (!expiresDays || expiresDays > MAX_INVITE_EXPIRES_DAYS) {
        return { error: 'Hạn dùng từ 1 đến 3.650 ngày.' };
    }
    return { code, maxUses, expiresDays };
}

interface IndexedInvite {
    invite: InviteCode;
    normalizedCode: string;
    expiresMs: number;
    formattedExpires: string;
    usagePct: number;
}

const EMPTY_INDEXED_INVITES: IndexedInvite[] = [];

interface AdminSchoolCardProps {
    school: School;
    activeScopedInvites: IndexedInvite[];
    hasAnyInvites: boolean;
    schoolMatchesQuery: boolean;
    normalizedSearchQuery: string;
    hideInactiveInvites: boolean;
    loadingInvites: boolean;
    invitesEmpty: boolean;
    invitesError: string | null;
    isGlobalAdmin: boolean;
    drawerSubmitting: boolean;
    activeDrawerMode: 'edit' | 'invite' | null;
    drawerError: string | null;
    editName: string;
    editLevel: SchoolLevel;
    editOrangeInput: string;
    editYellowInput: string;
    inlineInviteCode: string;
    inlineMaxUsesInput: string;
    inlineExpiresDaysInput: string;
    nowMs: number;
    onOpenInviteDrawer: (schoolId: string, trigger: HTMLButtonElement | null) => void;
    onOpenEditDrawer: (school: School, trigger: HTMLButtonElement | null) => void;
    onRegisterDrawerNode: (drawerKey: string, element: HTMLFormElement | null) => void;
    onSaveSchoolEdit: (event: FormEvent<HTMLFormElement>, schoolId: string) => void;
    onEditNameChange: (value: string) => void;
    onEditLevelChange: (value: SchoolLevel) => void;
    onEditOrangeChange: (value: string) => void;
    onEditYellowChange: (value: string) => void;
    onCreateInlineInvite: (event: FormEvent<HTMLFormElement>, school: School) => void;
    onInlineInviteCodeChange: (value: string) => void;
    onInlineMaxUsesChange: (value: string) => void;
    onInlineExpiresDaysChange: (value: string) => void;
    onCloseDrawer: (restoreFocus: boolean) => void;
    onCopySuccess: (code: string) => void;
    onCopyError: (reason: CopyErrorReason) => void;
}

const AdminSchoolCard = memo(function AdminSchoolCard({
    school,
    activeScopedInvites,
    hasAnyInvites,
    schoolMatchesQuery,
    normalizedSearchQuery,
    hideInactiveInvites,
    loadingInvites,
    invitesEmpty,
    invitesError,
    isGlobalAdmin,
    drawerSubmitting,
    activeDrawerMode,
    drawerError,
    editName,
    editLevel,
    editOrangeInput,
    editYellowInput,
    inlineInviteCode,
    inlineMaxUsesInput,
    inlineExpiresDaysInput,
    nowMs,
    onOpenInviteDrawer,
    onOpenEditDrawer,
    onRegisterDrawerNode,
    onSaveSchoolEdit,
    onEditNameChange,
    onEditLevelChange,
    onEditOrangeChange,
    onEditYellowChange,
    onCreateInlineInvite,
    onInlineInviteCodeChange,
    onInlineMaxUsesChange,
    onInlineExpiresDaysChange,
    onCloseDrawer,
    onCopySuccess,
    onCopyError,
}: AdminSchoolCardProps) {
    const [invitesExpanded, setInvitesExpanded] = useState(false);
    const schoolInvites =
        normalizedSearchQuery && !schoolMatchesQuery
            ? activeScopedInvites.filter(({ normalizedCode }) =>
                  normalizedCode.includes(normalizedSearchQuery),
              )
            : activeScopedInvites;
    const canCollapseInvites = !normalizedSearchQuery && schoolInvites.length > INVITE_PREVIEW_LIMIT;
    const visibleInvites =
        canCollapseInvites && !invitesExpanded
            ? schoolInvites.slice(0, INVITE_PREVIEW_LIMIT)
            : schoolInvites;
    const hiddenInviteCount = schoolInvites.length - visibleInvites.length;
    const isEditing = activeDrawerMode === 'edit';
    const isIssuingInvite = activeDrawerMode === 'invite';

    return (
        <li className="admin-school-card">
            <div className="admin-school-card-top">
                <div className="admin-school-card-info">
                    <div className="admin-school-identity">
                        <span className="admin-school-name">{school.name}</span>
                        <span className="admin-level-badge">
                            {formatSchoolLevel(school.level)}
                        </span>
                    </div>
                    <div className="admin-school-meta">
                        <span className="font-tabular admin-school-id-chip">{school.id}</span>
                        <span
                            className="font-tabular admin-school-sla"
                            title="Hạn phản hồi mức Cam và Vàng"
                        >
                            Cam {formatDurationMinutesShort(school.sla_orange_mins)} · Vàng{' '}
                            {formatDurationMinutesShort(school.sla_yellow_mins)}
                        </span>
                    </div>
                </div>

                {isGlobalAdmin ? (
                    <div className="admin-row-actions">
                        <button
                            type="button"
                            className={`btn btn-ghost btn-sm${isIssuingInvite ? ' admin-action-active' : ''}`}
                            aria-expanded={isIssuingInvite}
                            aria-controls={`school-invite-drawer-${school.id}`}
                            disabled={drawerSubmitting}
                            onClick={(event) => onOpenInviteDrawer(school.id, event.currentTarget)}
                        >
                            <KeyRound size={13} aria-hidden="true" />
                            <span>Tạo mã mời</span>
                        </button>
                        <button
                            type="button"
                            className={`btn btn-ghost btn-sm${isEditing ? ' admin-action-active' : ''}`}
                            aria-expanded={isEditing}
                            aria-controls={`school-edit-drawer-${school.id}`}
                            disabled={drawerSubmitting}
                            onClick={(event) => onOpenEditDrawer(school, event.currentTarget)}
                        >
                            <Pencil size={13} aria-hidden="true" />
                            <span>Sửa</span>
                        </button>
                    </div>
                ) : null}
            </div>

            {isEditing ? (
                <form
                    id={`school-edit-drawer-${school.id}`}
                    ref={(element) => onRegisterDrawerNode(`edit:${school.id}`, element)}
                    className="admin-inline-drawer"
                    onSubmit={(event) => onSaveSchoolEdit(event, school.id)}
                    noValidate
                >
                    {drawerError ? (
                        <div className="alert alert-danger" role="alert">
                            <AlertCircle size={15} aria-hidden="true" />
                            <span>{drawerError}</span>
                        </div>
                    ) : null}

                    <div className="admin-form-grid-school">
                        <div className="field">
                            <label htmlFor={`edit-school-name-${school.id}`} className="field-label">
                                Tên trường
                            </label>
                            <input
                                id={`edit-school-name-${school.id}`}
                                type="text"
                                className="input"
                                maxLength={120}
                                value={editName}
                                disabled={drawerSubmitting}
                                onChange={(event) => onEditNameChange(event.target.value)}
                            />
                        </div>

                        <div className="field">
                            <label htmlFor={`edit-school-level-${school.id}`} className="field-label">
                                Cấp học
                            </label>
                            <select
                                id={`edit-school-level-${school.id}`}
                                className="select"
                                value={editLevel}
                                disabled={drawerSubmitting}
                                onChange={(event) => onEditLevelChange(event.target.value as SchoolLevel)}
                            >
                                <option value="thpt">THPT</option>
                                <option value="thcs">THCS</option>
                            </select>
                        </div>
                    </div>

                    <div className="admin-form-pair">
                        <div className="field">
                            <label htmlFor={`edit-school-orange-${school.id}`} className="field-label">
                                Hạn phản hồi Cam (phút)
                            </label>
                            <input
                                id={`edit-school-orange-${school.id}`}
                                type="number"
                                min={1}
                                max={MAX_SLA_MINS}
                                className="input font-tabular"
                                value={editOrangeInput}
                                disabled={drawerSubmitting}
                                onChange={(event) => onEditOrangeChange(event.target.value)}
                            />
                            {formatSlaPreview(editOrangeInput) ? (
                                <span className="detail-muted-copy font-tabular">
                                    {formatSlaPreview(editOrangeInput)}
                                </span>
                            ) : null}
                            <div className="admin-sla-presets" role="group" aria-label="Gợi ý hạn phản hồi Cam">
                                {ORANGE_SLA_PRESETS.map((preset) => (
                                    <button
                                        key={preset.mins}
                                        type="button"
                                        className={`btn btn-ghost btn-xs${editOrangeInput.trim() === String(preset.mins) ? ' admin-preset-active' : ''}`}
                                        disabled={drawerSubmitting}
                                        onClick={() => onEditOrangeChange(String(preset.mins))}
                                    >
                                        {preset.label}
                                    </button>
                                ))}
                            </div>
                        </div>

                        <div className="field">
                            <label htmlFor={`edit-school-yellow-${school.id}`} className="field-label">
                                Hạn phản hồi Vàng (phút)
                            </label>
                            <input
                                id={`edit-school-yellow-${school.id}`}
                                type="number"
                                min={1}
                                max={MAX_SLA_MINS}
                                className="input font-tabular"
                                value={editYellowInput}
                                disabled={drawerSubmitting}
                                onChange={(event) => onEditYellowChange(event.target.value)}
                            />
                            {formatSlaPreview(editYellowInput) ? (
                                <span className="detail-muted-copy font-tabular">
                                    {formatSlaPreview(editYellowInput)}
                                </span>
                            ) : null}
                            <div className="admin-sla-presets" role="group" aria-label="Gợi ý hạn phản hồi Vàng">
                                {YELLOW_SLA_PRESETS.map((preset) => (
                                    <button
                                        key={preset.mins}
                                        type="button"
                                        className={`btn btn-ghost btn-xs${editYellowInput.trim() === String(preset.mins) ? ' admin-preset-active' : ''}`}
                                        disabled={drawerSubmitting}
                                        onClick={() => onEditYellowChange(String(preset.mins))}
                                    >
                                        {preset.label}
                                    </button>
                                ))}
                            </div>
                        </div>
                    </div>

                    <div className="admin-inline-drawer-actions">
                        <button
                            type="button"
                            className="btn btn-sm"
                            disabled={drawerSubmitting}
                            onClick={() => onCloseDrawer(true)}
                        >
                            Hủy
                        </button>
                        <button type="submit" className="btn btn-primary btn-sm" disabled={drawerSubmitting}>
                            {drawerSubmitting ? 'Đang lưu…' : 'Lưu thay đổi'}
                        </button>
                    </div>
                </form>
            ) : null}

            {isIssuingInvite ? (
                <form
                    id={`school-invite-drawer-${school.id}`}
                    ref={(element) => onRegisterDrawerNode(`invite:${school.id}`, element)}
                    className="admin-inline-drawer"
                    onSubmit={(event) => onCreateInlineInvite(event, school)}
                    noValidate
                >
                    {drawerError ? (
                        <div className="alert alert-danger" role="alert">
                            <AlertCircle size={15} aria-hidden="true" />
                            <span>{drawerError}</span>
                        </div>
                    ) : null}

                    <div className="admin-form-grid-invite">
                        <div className="field">
                            <label htmlFor={`new-invite-code-${school.id}`} className="field-label">
                                Mã mời (tùy chọn)
                            </label>
                            <input
                                id={`new-invite-code-${school.id}`}
                                type="text"
                                className="input font-tabular"
                                maxLength={64}
                                placeholder="Để trống để tự tạo"
                                value={inlineInviteCode}
                                disabled={drawerSubmitting}
                                onChange={(event) => onInlineInviteCodeChange(event.target.value)}
                            />
                        </div>

                        <div className="field">
                            <label htmlFor={`new-invite-uses-${school.id}`} className="field-label">
                                Số lần dùng tối đa
                            </label>
                            <input
                                id={`new-invite-uses-${school.id}`}
                                type="number"
                                min={1}
                                max={MAX_INVITE_USES}
                                className="input font-tabular"
                                value={inlineMaxUsesInput}
                                disabled={drawerSubmitting}
                                onChange={(event) => onInlineMaxUsesChange(event.target.value)}
                            />
                        </div>

                        <div className="field">
                            <label htmlFor={`new-invite-days-${school.id}`} className="field-label">
                                Hạn dùng (ngày)
                            </label>
                            <input
                                id={`new-invite-days-${school.id}`}
                                type="number"
                                min={1}
                                max={MAX_INVITE_EXPIRES_DAYS}
                                className="input font-tabular"
                                value={inlineExpiresDaysInput}
                                disabled={drawerSubmitting}
                                onChange={(event) => onInlineExpiresDaysChange(event.target.value)}
                            />
                        </div>
                    </div>

                    <div className="admin-inline-drawer-actions">
                        <button
                            type="button"
                            className="btn btn-sm"
                            disabled={drawerSubmitting}
                            onClick={() => onCloseDrawer(true)}
                        >
                            Hủy
                        </button>
                        <button type="submit" className="btn btn-primary btn-sm" disabled={drawerSubmitting}>
                            {drawerSubmitting ? 'Đang tạo…' : 'Tạo mã'}
                        </button>
                    </div>
                </form>
            ) : null}

            <div className="admin-invite-block">
                <div className="admin-invite-block-head">
                    <span className="eyebrow">Mã mời học sinh</span>
                    <span className="font-tabular detail-muted-copy">
                        {loadingInvites && invitesEmpty
                            ? 'Đang tải…'
                            : `${schoolInvites.length} mã`}
                    </span>
                </div>

                {loadingInvites && invitesEmpty ? (
                    <p className="detail-muted-copy">Đang tải mã mời…</p>
                ) : invitesError && invitesEmpty ? (
                    <p className="detail-muted-copy">Không tải được danh sách mã mời.</p>
                ) : schoolInvites.length === 0 ? (
                    <p className="detail-muted-copy">
                        {normalizedSearchQuery && !schoolMatchesQuery
                            ? 'Không tìm thấy mã mời khớp từ khóa.'
                            : hideInactiveInvites && hasAnyInvites
                              ? 'Không có mã mời đang hoạt động.'
                              : 'Chưa có mã mời.'}
                    </p>
                ) : (
                    <>
                        <ul
                            className="admin-invite-list"
                            aria-label={`Mã mời của ${school.name}`}
                        >
                            {visibleInvites.map(({ invite, expiresMs, formattedExpires, usagePct }) => {
                                const state = getInviteStatus(invite, expiresMs, nowMs);
                                return (
                                    <li key={invite.code} className="admin-invite-row">
                                        <span className="font-tabular admin-invite-code">
                                            {invite.code}
                                        </span>
                                        <span
                                            className={`admin-status-badge${
                                                state.tone === 'expired'
                                                    ? ' admin-status-badge--disabled'
                                                    : state.tone === 'exhausted'
                                                        ? ' admin-status-badge--warn'
                                                        : ''
                                            }`}
                                        >
                                            {state.label}
                                        </span>
                                        <div className="admin-invite-usage">
                                            <span className="font-tabular admin-invite-usage-count">
                                                {invite.used_count}/{invite.max_uses} lượt
                                            </span>
                                            <span
                                                className="admin-invite-meter"
                                                aria-hidden="true"
                                            >
                                                <span
                                                    className={`admin-invite-meter-fill admin-invite-meter-fill--${state.tone}`}
                                                    style={{ width: `${usagePct}%` }}
                                                />
                                            </span>
                                        </div>
                                        <span className="font-tabular admin-invite-expiry">
                                            HSD {formattedExpires}
                                        </span>
                                        <CopyButton
                                            value={invite.code}
                                            label="Sao chép"
                                            copiedLabel="Đã chép"
                                            ariaLabel={`Sao chép mã mời ${invite.code}`}
                                            copiedAriaLabel={`Đã chép mã mời ${invite.code}`}
                                            variant="plain"
                                            size="sm"
                                            resetAfterMs={1800}
                                            onCopied={() => onCopySuccess(invite.code)}
                                            onCopyError={onCopyError}
                                        />
                                    </li>
                                );
                            })}
                        </ul>

                        {canCollapseInvites ? (
                            <div className="admin-invite-more">
                                <button
                                    type="button"
                                    className="btn btn-ghost btn-xs"
                                    aria-expanded={invitesExpanded}
                                    onClick={() => setInvitesExpanded((prev) => !prev)}
                                >
                                    {invitesExpanded ? 'Thu gọn' : `Xem thêm ${hiddenInviteCount} mã`}
                                </button>
                            </div>
                        ) : null}
                    </>
                )}
            </div>
        </li>
    );
});

function getInviteStatus(invite: InviteCode, expiresMs: number, nowMs: number): {
    label: string;
    tone: 'active' | 'exhausted' | 'expired';
} {
    if (!Number.isNaN(expiresMs) && expiresMs <= nowMs) {
        return { label: 'Đã hết hạn', tone: 'expired' };
    }
    if (invite.used_count >= invite.max_uses) {
        return { label: 'Đã hết lượt', tone: 'exhausted' };
    }
    return { label: 'Đang dùng', tone: 'active' };
}

function CreatedInviteBanner({
    banner,
    onCopySuccess,
    onCopyError,
    onDismiss,
    className = '',
}: {
    banner: CreatedBannerState;
    onCopySuccess: (code: string) => void;
    onCopyError: (reason: CopyErrorReason) => void;
    onDismiss?: () => void;
    className?: string;
}) {
    return (
        <div
            className={`alert alert-info admin-invite-notice${className ? ` ${className}` : ''}`}
            role="status"
            aria-live="polite"
        >
            <div className="admin-invite-notice-copy">
                <CheckCircle2 size={17} className="alert-icon" aria-hidden="true" />
                <div>
                    <div className="admin-invite-notice-row">
                        <span>{banner.message}</span>
                        {onDismiss ? (
                            <button
                                type="button"
                                className="btn btn-ghost btn-xs"
                                onClick={onDismiss}
                            >
                                Đóng
                            </button>
                        ) : null}
                    </div>
                    {banner.inviteCode ? (
                        <div className="admin-invite-notice-code">
                            <span className="font-tabular">{banner.inviteCode}</span>
                            <CopyButton
                                value={banner.inviteCode}
                                label="Sao chép mã"
                                copiedLabel="Đã sao chép"
                                variant="outline"
                                size="sm"
                                resetAfterMs={1800}
                                onCopied={() => onCopySuccess(banner.inviteCode!)}
                                onCopyError={onCopyError}
                            />
                        </div>
                    ) : null}
                </div>
            </div>
        </div>
    );
}

export function AdminSchoolsView({
    user,
    schools,
    schoolsLoading = false,
    schoolsError = null,
    onSchoolCreated,
    onSchoolUpdated,
    onRefreshSchools,
    refreshNonce = 0,
    client = apiClient,
}: AdminSchoolsViewProps) {
    const scopedSchoolId = user.school_id?.trim() || '';
    const isGlobalAdmin = !scopedSchoolId;

    const [createOpen, setCreateOpen] = useState(false);
    const [schoolName, setSchoolName] = useState('');
    const [schoolLevel, setSchoolLevel] = useState<SchoolLevel>('thpt');
    const [slaOrangeInput, setSlaOrangeInput] = useState(String(DEFAULT_SLA_ORANGE_MINS));
    const [slaYellowInput, setSlaYellowInput] = useState(String(DEFAULT_SLA_YELLOW_MINS));
    const [initialInviteCode, setInitialInviteCode] = useState('');
    const [initialMaxUsesInput, setInitialMaxUsesInput] = useState(String(DEFAULT_INVITE_MAX_USES));
    const [initialExpiresDaysInput, setInitialExpiresDaysInput] = useState(
        String(DEFAULT_INVITE_EXPIRES_DAYS),
    );
    const [creatingSchool, setCreatingSchool] = useState(false);
    const [createFormError, setCreateFormError] = useState<string | null>(null);
    const [createdBanner, setCreatedBanner] = useState<CreatedBannerState | null>(null);
    const [directoryBanner, setDirectoryBanner] = useState<CreatedBannerState | null>(null);

    const [scopedCode, setScopedCode] = useState('');
    const [scopedMaxUses, setScopedMaxUses] = useState(String(DEFAULT_INVITE_MAX_USES));
    const [scopedExpiresDays, setScopedExpiresDays] = useState(String(DEFAULT_INVITE_EXPIRES_DAYS));
    const [creatingScopedInvite, setCreatingScopedInvite] = useState(false);

    const [invites, setInvites] = useState<InviteCode[]>([]);
    const [loadingInvites, setLoadingInvites] = useState(true);
    const [invitesError, setInvitesError] = useState<string | null>(null);
    const [reloadNonce, setReloadNonce] = useState(0);

    const [levelFilter, setLevelFilter] = useState<SchoolLevel | ''>('');
    const [hideInactiveInvites, setHideInactiveInvites] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const deferredSearchQuery = useDeferredValue(searchQuery);

    const [activeDrawer, setActiveDrawer] = useState<ActiveSchoolDrawer>(null);
    const [drawerError, setDrawerError] = useState<string | null>(null);
    const [drawerSubmitting, setDrawerSubmitting] = useState(false);

    const [editName, setEditName] = useState('');
    const [editLevel, setEditLevel] = useState<SchoolLevel>('thpt');
    const [editOrangeInput, setEditOrangeInput] = useState(String(DEFAULT_SLA_ORANGE_MINS));
    const [editYellowInput, setEditYellowInput] = useState(String(DEFAULT_SLA_YELLOW_MINS));

    const [inlineInviteCode, setInlineInviteCode] = useState('');
    const [inlineMaxUsesInput, setInlineMaxUsesInput] = useState(String(DEFAULT_INVITE_MAX_USES));
    const [inlineExpiresDaysInput, setInlineExpiresDaysInput] = useState(
        String(DEFAULT_INVITE_EXPIRES_DAYS),
    );

    const [copiedCode, setCopiedCode] = useState<string | null>(null);
    const [copyError, setCopyError] = useState<string | null>(null);
    const isMountedRef = useRef(true);
    const creatingSchoolRef = useRef(false);
    const creatingScopedInviteRef = useRef(false);
    const drawerSubmittingRef = useRef(false);
    const copyTimerRef = useRef<number | null>(null);
    const activeDrawerRef = useRef<HTMLFormElement | null>(null);
    const activeDrawerKeyRef = useRef<string | null>(null);
    const drawerTriggerRef = useRef<HTMLButtonElement | null>(null);
    const createPanelRef = useRef<HTMLElement | null>(null);
    const createTriggerRef = useRef<HTMLButtonElement | null>(null);

    const isCreateBusy = creatingSchool || creatingScopedInvite;

    const closeCreatePanel = useCallback((restoreFocus = false) => {
        if (creatingSchoolRef.current || creatingScopedInviteRef.current) {
            return;
        }
        setCreateOpen(false);
        if (restoreFocus) {
            createTriggerRef.current?.focus();
        }
    }, []);

    const registerDrawerNode = useCallback((drawerKey: string, element: HTMLFormElement | null) => {
        if (element) {
            activeDrawerKeyRef.current = drawerKey;
            activeDrawerRef.current = element;
        } else if (activeDrawerKeyRef.current === drawerKey) {
            activeDrawerKeyRef.current = null;
            activeDrawerRef.current = null;
        }
    }, []);

    const closeDrawer = useCallback((restoreFocus = false) => {
        setActiveDrawer(null);
        setDrawerError(null);
        if (restoreFocus) {
            drawerTriggerRef.current?.focus();
        }
    }, []);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
                copyTimerRef.current = null;
            }
        };
    }, []);

    useEffect(() => {
        setCreateOpen(false);
        setCreatedBanner(null);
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
            if (event.key !== 'Escape' || isCreateBusy) {
                return;
            }
            const panelNode = createPanelRef.current;
            const activeElement = document.activeElement;
            if (activeDrawer) {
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
    }, [createOpen, isCreateBusy, activeDrawer, closeCreatePanel]);

    useEffect(() => {
        if (!activeDrawer) {
            return;
        }
        const firstFocusable = activeDrawerRef.current?.querySelector<HTMLElement>(
            'input:not(:disabled), select:not(:disabled), button:not(:disabled)',
        );
        firstFocusable?.focus();
    }, [activeDrawer]);

    useEffect(() => {
        if (!activeDrawer) {
            return;
        }
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || drawerSubmitting) {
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
            closeDrawer(true);
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [activeDrawer, drawerSubmitting, closeDrawer]);

    useEffect(() => {
        let cancelled = false;
        const controller = new AbortController();
        setLoadingInvites(true);
        setInvitesError(null);

        void client
            .listAdminInvites(undefined, controller.signal)
            .then((loaded) => {
                if (!cancelled && !controller.signal.aborted) {
                    setInvites(loaded);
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
                setInvitesError(
                    error instanceof ApiError
                        ? error.message
                        : 'Không tải được danh sách mã mời.',
                );
            })
            .finally(() => {
                if (!cancelled && !controller.signal.aborted) {
                    setLoadingInvites(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [client, reloadNonce, refreshNonce]);

    const invitesBySchool = useMemo(() => {
        const map = new Map<string, IndexedInvite[]>();
        for (const item of invites) {
            const indexed: IndexedInvite = {
                invite: item,
                normalizedCode: normalizeSearchVI(item.code),
                expiresMs: Date.parse(item.expires_at),
                formattedExpires: formatShortDateVI(item.expires_at),
                usagePct:
                    item.max_uses > 0
                        ? Math.min(100, Math.round((item.used_count / item.max_uses) * 100))
                        : 0,
            };
            const existing = map.get(item.school_id);
            if (existing) {
                existing.push(indexed);
            } else {
                map.set(item.school_id, [indexed]);
            }
        }
        return map;
    }, [invites]);

    const nowMs = useMemo(
        () => Date.now(),
        [invites, hideInactiveInvites, reloadNonce, refreshNonce],
    );

    const normalizedSearchQuery = useMemo(
        () => normalizeSearchVI(deferredSearchQuery.trim()),
        [deferredSearchQuery],
    );

    const indexedSchools = useMemo(
        () =>
            schools.map((school) => {
                const schoolInvites = invitesBySchool.get(school.id) ?? EMPTY_INDEXED_INVITES;
                const activeScopedInvites = hideInactiveInvites
                    ? schoolInvites.filter(
                          ({ invite, expiresMs }) =>
                              getInviteStatus(invite, expiresMs, nowMs).tone === 'active',
                      )
                    : schoolInvites;
                const normalizedSchoolText = isGlobalAdmin
                    ? normalizeSearchVI([school.name, school.id, school.level].join(' '))
                    : '';
                return {
                    school,
                    hasAnyInvites: schoolInvites.length > 0,
                    activeScopedInvites,
                    normalizedSchoolText,
                };
            }),
        [schools, invitesBySchool, hideInactiveInvites, nowMs, isGlobalAdmin],
    );

    const displayedSchools = useMemo(() => {
        const matched: Array<{
            school: School;
            hasAnyInvites: boolean;
            activeScopedInvites: IndexedInvite[];
            schoolMatchesQuery: boolean;
        }> = [];
        for (const entry of indexedSchools) {
            if (levelFilter && entry.school.level !== levelFilter) {
                continue;
            }
            const schoolMatchesQuery =
                !normalizedSearchQuery ||
                (isGlobalAdmin && entry.normalizedSchoolText.includes(normalizedSearchQuery));
            if (
                normalizedSearchQuery &&
                !schoolMatchesQuery &&
                !entry.activeScopedInvites.some((inviteEntry) =>
                    inviteEntry.normalizedCode.includes(normalizedSearchQuery),
                )
            ) {
                continue;
            }
            matched.push({
                school: entry.school,
                hasAnyInvites: entry.hasAnyInvites,
                activeScopedInvites: entry.activeScopedInvites,
                schoolMatchesQuery,
            });
        }
        return matched;
    }, [indexedSchools, levelFilter, normalizedSearchQuery, isGlobalAdmin]);

    useEffect(() => {
        if (
            activeDrawer &&
            !drawerSubmitting &&
            !displayedSchools.some(({ school }) => school.id === activeDrawer.schoolId)
        ) {
            closeDrawer(false);
        }
    }, [activeDrawer, displayedSchools, drawerSubmitting, closeDrawer]);

    const handleCopySuccess = useCallback((code: string) => {
        setCopyError(null);
        setCopiedCode(code);
        if (copyTimerRef.current !== null) {
            window.clearTimeout(copyTimerRef.current);
        }
        copyTimerRef.current = window.setTimeout(() => {
            copyTimerRef.current = null;
            if (isMountedRef.current) {
                setCopiedCode((current) => (current === code ? null : current));
            }
        }, 1800);
    }, []);

    const handleCopyError = useCallback((reason: CopyErrorReason) => {
        setCopiedCode(null);
        setCopyError(
            reason === 'unsupported'
                ? 'Trình duyệt không hỗ trợ sao chép tự động. Hãy bôi đen và sao chép mã.'
                : 'Không sao chép được mã mời. Hãy bôi đen và sao chép thủ công.',
        );
    }, []);

    const handleRefresh = () => {
        setReloadNonce((prev) => prev + 1);
        onRefreshSchools?.();
    };

    const activeDrawerRefValue = useRef(activeDrawer);
    activeDrawerRefValue.current = activeDrawer;
    const editDraftRef = useRef({
        name: editName,
        level: editLevel,
        orange: editOrangeInput,
        yellow: editYellowInput,
    });
    editDraftRef.current = {
        name: editName,
        level: editLevel,
        orange: editOrangeInput,
        yellow: editYellowInput,
    };
    const inlineInviteDraftRef = useRef({
        code: inlineInviteCode,
        maxUses: inlineMaxUsesInput,
        expiresDays: inlineExpiresDaysInput,
    });
    inlineInviteDraftRef.current = {
        code: inlineInviteCode,
        maxUses: inlineMaxUsesInput,
        expiresDays: inlineExpiresDaysInput,
    };

    const openEditDrawer = useCallback(
        (school: School, trigger: HTMLButtonElement | null) => {
            if (drawerSubmittingRef.current) {
                return;
            }
            const current = activeDrawerRefValue.current;
            if (current?.schoolId === school.id && current.mode === 'edit') {
                closeDrawer(false);
                return;
            }
            drawerTriggerRef.current = trigger;
            setEditName(school.name);
            setEditLevel(school.level === 'thcs' ? 'thcs' : 'thpt');
            setEditOrangeInput(String(school.sla_orange_mins));
            setEditYellowInput(String(school.sla_yellow_mins));
            setDrawerError(null);
            setActiveDrawer({ schoolId: school.id, mode: 'edit' });
        },
        [closeDrawer],
    );

    const openInviteDrawer = useCallback(
        (schoolId: string, trigger: HTMLButtonElement | null) => {
            if (drawerSubmittingRef.current) {
                return;
            }
            const current = activeDrawerRefValue.current;
            if (current?.schoolId === schoolId && current.mode === 'invite') {
                closeDrawer(false);
                return;
            }
            drawerTriggerRef.current = trigger;
            setInlineInviteCode('');
            setInlineMaxUsesInput(String(DEFAULT_INVITE_MAX_USES));
            setInlineExpiresDaysInput(String(DEFAULT_INVITE_EXPIRES_DAYS));
            setDrawerError(null);
            setActiveDrawer({ schoolId, mode: 'invite' });
        },
        [closeDrawer],
    );

    const handleCreateSchool = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (creatingSchoolRef.current || creatingSchool) {
            return;
        }

        const trimmedName = schoolName.trim();
        if (!trimmedName) {
            setCreateFormError('Nhập tên trường.');
            setCreatedBanner(null);
            return;
        }
        if ([...trimmedName].length > 120) {
            setCreateFormError('Tên trường tối đa 120 ký tự.');
            setCreatedBanner(null);
            return;
        }

        const slaOrange = parsePositiveInt(slaOrangeInput);
        const slaYellow = parsePositiveInt(slaYellowInput);
        if (!slaOrange || slaOrange > MAX_SLA_MINS || !slaYellow || slaYellow > MAX_SLA_MINS) {
            setCreateFormError('Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút.');
            setCreatedBanner(null);
            return;
        }
        if (slaOrange > slaYellow) {
            setCreateFormError('Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.');
            setCreatedBanner(null);
            return;
        }

        const inviteValidation = validateInviteInputs(
            initialInviteCode,
            initialMaxUsesInput,
            initialExpiresDaysInput,
        );
        if ('error' in inviteValidation) {
            setCreateFormError(inviteValidation.error);
            setCreatedBanner(null);
            return;
        }

        creatingSchoolRef.current = true;
        setCreatingSchool(true);
        setCreateFormError(null);
        setCreatedBanner(null);

        try {
            const result = await client.createAdminSchool({
                name: trimmedName,
                level: schoolLevel,
                sla_orange_mins: slaOrange,
                sla_yellow_mins: slaYellow,
                ...(inviteValidation.code ? { invite_code: inviteValidation.code } : {}),
                max_uses: inviteValidation.maxUses,
                expires_days: inviteValidation.expiresDays,
            });
            onSchoolCreated(result.school);
            if (!isMountedRef.current) {
                return;
            }
            setInvites((prev) => [
                result.invite_code,
                ...prev.filter((inv) => inv.code !== result.invite_code.code),
            ]);
            setSchoolName('');
            setInitialInviteCode('');
            setCreatedBanner({
                message: `Đã thêm ${result.school.name} (${formatSchoolLevel(result.school.level)}) và mã mời.`,
                inviteCode: result.invite_code.code,
            });
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            setCreateFormError(
                error instanceof ApiError ? error.message : 'Không tạo được trường.',
            );
        } finally {
            creatingSchoolRef.current = false;
            if (isMountedRef.current) {
                setCreatingSchool(false);
            }
        }
    };

    const handleCreateScopedInvite = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (creatingScopedInviteRef.current || creatingScopedInvite || !scopedSchoolId) {
            return;
        }

        const inviteValidation = validateInviteInputs(scopedCode, scopedMaxUses, scopedExpiresDays);
        if ('error' in inviteValidation) {
            setCreateFormError(inviteValidation.error);
            setCreatedBanner(null);
            return;
        }

        creatingScopedInviteRef.current = true;
        setCreatingScopedInvite(true);
        setCreateFormError(null);
        setCreatedBanner(null);

        try {
            const created = await client.createAdminSchoolInvite(scopedSchoolId, {
                ...(inviteValidation.code ? { code: inviteValidation.code } : {}),
                max_uses: inviteValidation.maxUses,
                expires_days: inviteValidation.expiresDays,
            });
            if (!isMountedRef.current) {
                return;
            }
            setInvites((prev) => [created, ...prev.filter((inv) => inv.code !== created.code)]);
            setScopedCode('');
            setCreatedBanner({
                message: 'Đã tạo mã mời.',
                inviteCode: created.code,
            });
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            setCreateFormError(
                error instanceof ApiError ? error.message : 'Không tạo được mã mời.',
            );
        } finally {
            creatingScopedInviteRef.current = false;
            if (isMountedRef.current) {
                setCreatingScopedInvite(false);
            }
        }
    };

    const handleSaveSchoolEdit = useCallback(
        async (event: FormEvent<HTMLFormElement>, schoolId: string) => {
            event.preventDefault();
            if (drawerSubmittingRef.current) {
                return;
            }

            const draft = editDraftRef.current;
            const trimmedName = draft.name.trim();
            if (!trimmedName || [...trimmedName].length > 120) {
                setDrawerError('Tên trường từ 1 đến 120 ký tự.');
                return;
            }
            const slaOrange = parsePositiveInt(draft.orange);
            const slaYellow = parsePositiveInt(draft.yellow);
            if (!slaOrange || slaOrange > MAX_SLA_MINS || !slaYellow || slaYellow > MAX_SLA_MINS) {
                setDrawerError('Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút.');
                return;
            }
            if (slaOrange > slaYellow) {
                setDrawerError('Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.');
                return;
            }

            drawerSubmittingRef.current = true;
            setDrawerSubmitting(true);
            setDrawerError(null);
            setDirectoryBanner(null);

            try {
                const updated = await client.updateAdminSchool(schoolId, {
                    name: trimmedName,
                    level: draft.level,
                    sla_orange_mins: slaOrange,
                    sla_yellow_mins: slaYellow,
                });
                onSchoolUpdated(updated);
                if (!isMountedRef.current) {
                    return;
                }
                closeDrawer(true);
                setDirectoryBanner({
                    message: `Đã lưu ${updated.name}.`,
                });
            } catch (error) {
                if (!isMountedRef.current) {
                    return;
                }
                setDrawerError(
                    error instanceof ApiError ? error.message : 'Không cập nhật được trường.',
                );
            } finally {
                drawerSubmittingRef.current = false;
                if (isMountedRef.current) {
                    setDrawerSubmitting(false);
                }
            }
        },
        [client, closeDrawer, onSchoolUpdated],
    );

    const handleCreateInlineInvite = useCallback(
        async (event: FormEvent<HTMLFormElement>, school: School) => {
            event.preventDefault();
            if (drawerSubmittingRef.current) {
                return;
            }

            const draft = inlineInviteDraftRef.current;
            const inviteValidation = validateInviteInputs(
                draft.code,
                draft.maxUses,
                draft.expiresDays,
            );
            if ('error' in inviteValidation) {
                setDrawerError(inviteValidation.error);
                return;
            }

            drawerSubmittingRef.current = true;
            setDrawerSubmitting(true);
            setDrawerError(null);
            setDirectoryBanner(null);

            try {
                const created = await client.createAdminSchoolInvite(school.id, {
                    ...(inviteValidation.code ? { code: inviteValidation.code } : {}),
                    max_uses: inviteValidation.maxUses,
                    expires_days: inviteValidation.expiresDays,
                });
                if (!isMountedRef.current) {
                    return;
                }
                setInvites((prev) => [created, ...prev.filter((inv) => inv.code !== created.code)]);
                closeDrawer(true);
                setDirectoryBanner({
                    message: `Đã tạo mã mời cho ${school.name}.`,
                    inviteCode: created.code,
                });
            } catch (error) {
                if (!isMountedRef.current) {
                    return;
                }
                setDrawerError(
                    error instanceof ApiError ? error.message : 'Không tạo được mã mời.',
                );
            } finally {
                drawerSubmittingRef.current = false;
                if (isMountedRef.current) {
                    setDrawerSubmitting(false);
                }
            }
        },
        [client, closeDrawer],
    );

    const handleSaveSchoolEditSubmit = useCallback(
        (event: FormEvent<HTMLFormElement>, schoolId: string) => {
            void handleSaveSchoolEdit(event, schoolId);
        },
        [handleSaveSchoolEdit],
    );

    const handleCreateInlineInviteSubmit = useCallback(
        (event: FormEvent<HTMLFormElement>, school: School) => {
            void handleCreateInlineInvite(event, school);
        },
        [handleCreateInlineInvite],
    );

    const handleEditNameChange = useCallback((value: string) => {
        setEditName(value);
        setDrawerError((prev) => (prev ? null : prev));
    }, []);

    const handleEditOrangeChange = useCallback((value: string) => {
        setEditOrangeInput(value);
        setDrawerError((prev) => (prev ? null : prev));
    }, []);

    const handleEditYellowChange = useCallback((value: string) => {
        setEditYellowInput(value);
        setDrawerError((prev) => (prev ? null : prev));
    }, []);

    const handleInlineInviteCodeChange = useCallback((value: string) => {
        setInlineInviteCode(value);
        setDrawerError((prev) => (prev ? null : prev));
    }, []);

    const handleInlineMaxUsesChange = useCallback((value: string) => {
        setInlineMaxUsesInput(value);
        setDrawerError((prev) => (prev ? null : prev));
    }, []);

    const handleInlineExpiresDaysChange = useCallback((value: string) => {
        setInlineExpiresDaysInput(value);
        setDrawerError((prev) => (prev ? null : prev));
    }, []);

    const isRefreshing = loadingInvites || schoolsLoading;

    return (
        <section className="admin-view-shell" aria-labelledby="admin-schools-heading">
            <div className="workspace-header" data-page-enter>
                <div>
                    <h1 id="admin-schools-heading" className="workspace-title">
                        Trường học
                    </h1>
                    <p className="workspace-subtitle">
                        {isGlobalAdmin
                            ? 'Thêm trường, đặt hạn phản hồi và tạo mã mời.'
                            : 'Xem thông tin trường và tạo mã mời học sinh.'}
                    </p>
                </div>

                <div className="admin-header-actions">
                    <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        onClick={handleRefresh}
                        disabled={isRefreshing}
                    >
                        <RefreshCw size={14} className={isRefreshing ? 'icon-spin' : undefined} aria-hidden="true" />
                        <span>{isRefreshing ? 'Đang tải…' : 'Làm mới'}</span>
                    </button>

                    <button
                        ref={createTriggerRef}
                        type="button"
                        className="btn btn-primary btn-sm"
                        aria-expanded={createOpen}
                        aria-controls="admin-create-school-panel"
                        disabled={createOpen && isCreateBusy}
                        onClick={() => {
                            if (createOpen) {
                                closeCreatePanel(false);
                            } else {
                                setCreateOpen(true);
                            }
                        }}
                    >
                        {isGlobalAdmin ? (
                            <>
                                <Plus size={15} aria-hidden="true" />
                                <span>Thêm trường mới</span>
                            </>
                        ) : (
                            <>
                                <Ticket size={15} aria-hidden="true" />
                                <span>Tạo mã mời học sinh</span>
                            </>
                        )}
                    </button>
                </div>
            </div>

            <div className="admin-page-stack" data-page-enter>
                {createOpen ? (
                    <section
                        id="admin-create-school-panel"
                        ref={createPanelRef}
                        className="admin-surface-card admin-create-card"
                        aria-labelledby="create-school-panel-heading"
                    >
                        <div className="admin-card-header">
                            <div className="heatmap-dimension-title">
                                {isGlobalAdmin ? (
                                    <Building2 size={18} className="icon-accent" aria-hidden="true" />
                                ) : (
                                    <Ticket size={18} className="icon-accent" aria-hidden="true" />
                                )}
                                <h2 id="create-school-panel-heading" className="analytics-section-title">
                                    {isGlobalAdmin ? 'Thêm trường mới' : 'Tạo mã mời học sinh'}
                                </h2>
                            </div>
                            <button
                                type="button"
                                className="btn btn-ghost btn-sm admin-card-close"
                                aria-label="Đóng biểu mẫu"
                                disabled={isCreateBusy}
                                onClick={() => closeCreatePanel(true)}
                            >
                                <X size={16} aria-hidden="true" />
                            </button>
                        </div>

                        <div className="admin-card-body">
                            {isGlobalAdmin ? (
                                <form className="admin-user-form" onSubmit={handleCreateSchool} noValidate>
                                    {createFormError ? (
                                        <div className="alert alert-danger" role="alert">
                                            <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                                            <span>{createFormError}</span>
                                        </div>
                                    ) : null}

                                    {createdBanner ? (
                                        <CreatedInviteBanner
                                            banner={createdBanner}
                                            onCopySuccess={handleCopySuccess}
                                            onCopyError={handleCopyError}
                                            onDismiss={() => setCreatedBanner(null)}
                                        />
                                    ) : null}

                                    <div className="admin-form-grid-school">
                                        <div className="field">
                                            <label htmlFor="admin-school-name" className="field-label">
                                                Tên trường học
                                            </label>
                                            <input
                                                id="admin-school-name"
                                                type="text"
                                                className="input"
                                                autoComplete="off"
                                                maxLength={120}
                                                placeholder="vd. THPT Chu Văn An"
                                                value={schoolName}
                                                disabled={creatingSchool}
                                                onChange={(event) => {
                                                    setSchoolName(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>

                                        <div className="field">
                                            <label htmlFor="admin-school-level" className="field-label">
                                                Cấp học
                                            </label>
                                            <select
                                                id="admin-school-level"
                                                className="select"
                                                value={schoolLevel}
                                                disabled={creatingSchool}
                                                onChange={(event) => setSchoolLevel(event.target.value as SchoolLevel)}
                                            >
                                                <option value="thpt">THPT</option>
                                                <option value="thcs">THCS</option>
                                            </select>
                                        </div>
                                    </div>

                                    <div className="admin-form-grid">
                                        <div className="field">
                                            <label htmlFor="admin-school-sla-orange" className="field-label">
                                                Hạn phản hồi Cam (phút)
                                            </label>
                                            <input
                                                id="admin-school-sla-orange"
                                                type="number"
                                                min={1}
                                                max={MAX_SLA_MINS}
                                                className="input font-tabular"
                                                value={slaOrangeInput}
                                                disabled={creatingSchool}
                                                onChange={(event) => {
                                                    setSlaOrangeInput(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                            {formatSlaPreview(slaOrangeInput) ? (
                                                <span className="detail-muted-copy font-tabular">
                                                    {formatSlaPreview(slaOrangeInput)}
                                                </span>
                                            ) : null}
                                            <div className="admin-sla-presets" role="group" aria-label="Gợi ý hạn phản hồi Cam">
                                                {ORANGE_SLA_PRESETS.map((preset) => (
                                                    <button
                                                        key={preset.mins}
                                                        type="button"
                                                        className={`btn btn-ghost btn-xs${slaOrangeInput.trim() === String(preset.mins) ? ' admin-preset-active' : ''}`}
                                                        disabled={creatingSchool}
                                                        onClick={() => {
                                                            setSlaOrangeInput(String(preset.mins));
                                                            if (createFormError) setCreateFormError(null);
                                                        }}
                                                    >
                                                        {preset.label}
                                                    </button>
                                                ))}
                                            </div>
                                        </div>

                                        <div className="field">
                                            <label htmlFor="admin-school-sla-yellow" className="field-label">
                                                Hạn phản hồi Vàng (phút)
                                            </label>
                                            <input
                                                id="admin-school-sla-yellow"
                                                type="number"
                                                min={1}
                                                max={MAX_SLA_MINS}
                                                className="input font-tabular"
                                                value={slaYellowInput}
                                                disabled={creatingSchool}
                                                onChange={(event) => {
                                                    setSlaYellowInput(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                            {formatSlaPreview(slaYellowInput) ? (
                                                <span className="detail-muted-copy font-tabular">
                                                    {formatSlaPreview(slaYellowInput)}
                                                </span>
                                            ) : null}
                                            <div className="admin-sla-presets" role="group" aria-label="Gợi ý hạn phản hồi Vàng">
                                                {YELLOW_SLA_PRESETS.map((preset) => (
                                                    <button
                                                        key={preset.mins}
                                                        type="button"
                                                        className={`btn btn-ghost btn-xs${slaYellowInput.trim() === String(preset.mins) ? ' admin-preset-active' : ''}`}
                                                        disabled={creatingSchool}
                                                        onClick={() => {
                                                            setSlaYellowInput(String(preset.mins));
                                                            if (createFormError) setCreateFormError(null);
                                                        }}
                                                    >
                                                        {preset.label}
                                                    </button>
                                                ))}
                                            </div>
                                        </div>
                                    </div>

                                    <div className="admin-form-section-divider">
                                        <span className="eyebrow">Mã mời ban đầu</span>
                                    </div>

                                    <div className="admin-form-grid-invite">
                                        <div className="field">
                                            <label htmlFor="admin-school-invite-code" className="field-label">
                                                Mã mời (tùy chọn)
                                            </label>
                                            <input
                                                id="admin-school-invite-code"
                                                type="text"
                                                className="input font-tabular"
                                                autoComplete="off"
                                                maxLength={64}
                                                placeholder="Để trống để tự tạo"
                                                value={initialInviteCode}
                                                disabled={creatingSchool}
                                                onChange={(event) => {
                                                    setInitialInviteCode(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>

                                        <div className="field">
                                            <label htmlFor="admin-school-max-uses" className="field-label">
                                                Số lần dùng tối đa
                                            </label>
                                            <input
                                                id="admin-school-max-uses"
                                                type="number"
                                                min={1}
                                                max={MAX_INVITE_USES}
                                                className="input font-tabular"
                                                value={initialMaxUsesInput}
                                                disabled={creatingSchool}
                                                onChange={(event) => {
                                                    setInitialMaxUsesInput(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>

                                        <div className="field">
                                            <label htmlFor="admin-school-expires-days" className="field-label">
                                                Hạn dùng (ngày)
                                            </label>
                                            <input
                                                id="admin-school-expires-days"
                                                type="number"
                                                min={1}
                                                max={MAX_INVITE_EXPIRES_DAYS}
                                                className="input font-tabular"
                                                value={initialExpiresDaysInput}
                                                disabled={creatingSchool}
                                                onChange={(event) => {
                                                    setInitialExpiresDaysInput(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>
                                    </div>

                                    <div className="admin-form-footer admin-form-footer--end">
                                        <button type="submit" className="btn btn-primary" disabled={creatingSchool}>
                                            <Plus size={16} aria-hidden="true" />
                                            <span>{creatingSchool ? 'Đang thêm…' : 'Thêm trường'}</span>
                                        </button>
                                    </div>
                                </form>
                            ) : (
                                <form className="admin-user-form" onSubmit={handleCreateScopedInvite} noValidate>
                                    {createFormError ? (
                                        <div className="alert alert-danger" role="alert">
                                            <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                                            <span>{createFormError}</span>
                                        </div>
                                    ) : null}

                                    {createdBanner ? (
                                        <CreatedInviteBanner
                                            banner={createdBanner}
                                            onCopySuccess={handleCopySuccess}
                                            onCopyError={handleCopyError}
                                            onDismiss={() => setCreatedBanner(null)}
                                        />
                                    ) : null}

                                    <div className="admin-form-grid-invite">
                                        <div className="field">
                                            <label htmlFor="scoped-invite-code" className="field-label">
                                                Mã mời (tùy chọn)
                                            </label>
                                            <input
                                                id="scoped-invite-code"
                                                type="text"
                                                className="input font-tabular"
                                                autoComplete="off"
                                                maxLength={64}
                                                placeholder="Để trống để tự tạo"
                                                value={scopedCode}
                                                disabled={creatingScopedInvite}
                                                onChange={(event) => {
                                                    setScopedCode(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>

                                        <div className="field">
                                            <label htmlFor="scoped-invite-max-uses" className="field-label">
                                                Số lần dùng tối đa
                                            </label>
                                            <input
                                                id="scoped-invite-max-uses"
                                                type="number"
                                                min={1}
                                                max={MAX_INVITE_USES}
                                                className="input font-tabular"
                                                value={scopedMaxUses}
                                                disabled={creatingScopedInvite}
                                                onChange={(event) => {
                                                    setScopedMaxUses(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>

                                        <div className="field">
                                            <label htmlFor="scoped-invite-expires-days" className="field-label">
                                                Hạn dùng (ngày)
                                            </label>
                                            <input
                                                id="scoped-invite-expires-days"
                                                type="number"
                                                min={1}
                                                max={MAX_INVITE_EXPIRES_DAYS}
                                                className="input font-tabular"
                                                value={scopedExpiresDays}
                                                disabled={creatingScopedInvite}
                                                onChange={(event) => {
                                                    setScopedExpiresDays(event.target.value);
                                                    if (createFormError) setCreateFormError(null);
                                                }}
                                            />
                                        </div>
                                    </div>

                                    <div className="admin-form-footer">
                                        <p className="policy-inline-note">
                                            <Lock size={14} aria-hidden="true" />
                                            <span>
                                                Chỉ tạo được mã mời cho trường bạn phụ trách.
                                            </span>
                                        </p>

                                        <button type="submit" className="btn btn-primary" disabled={creatingScopedInvite}>
                                            <Ticket size={16} aria-hidden="true" />
                                            <span>{creatingScopedInvite ? 'Đang tạo…' : 'Tạo mã mời'}</span>
                                        </button>
                                    </div>
                                </form>
                            )}
                        </div>
                    </section>
                ) : createdBanner ? (
                    <CreatedInviteBanner
                        banner={createdBanner}
                        onCopySuccess={handleCopySuccess}
                        onCopyError={handleCopyError}
                        onDismiss={() => setCreatedBanner(null)}
                    />
                ) : null}

                <section className="admin-surface-card" aria-labelledby="schools-directory-heading">
                    <div className="admin-card-header">
                        <div className="heatmap-dimension-title">
                            <Building2 size={18} className="icon-accent" aria-hidden="true" />
                            <h2 id="schools-directory-heading" className="analytics-section-title">
                                Danh sách trường học
                            </h2>
                        </div>
                        <span className="font-tabular panel-header-count">
                            {displayedSchools.length}/{schools.length} trường
                        </span>
                    </div>

                    <div className="admin-card-body">
                        {schools.length > 0 ? (
                            <div className="admin-directory-toolbar">
                                <div className="admin-toolbar-filters">
                                    {isGlobalAdmin ? (
                                        <div className="triage-filter-chips" role="group" aria-label="Lọc theo cấp học">
                                            <button
                                                type="button"
                                                className={`filter-chip${levelFilter === '' ? ' filter-chip--active' : ''}`}
                                                aria-pressed={levelFilter === ''}
                                                onClick={() => setLevelFilter('')}
                                            >
                                                Tất cả
                                            </button>
                                            {(['thpt', 'thcs'] as const).map((level) => (
                                                <button
                                                    key={level}
                                                    type="button"
                                                    className={`filter-chip${levelFilter === level ? ' filter-chip--active' : ''}`}
                                                    aria-pressed={levelFilter === level}
                                                    onClick={() => setLevelFilter((prev) => (prev === level ? '' : level))}
                                                >
                                                    {SCHOOL_LEVEL_LABELS[level]}
                                                </button>
                                            ))}
                                        </div>
                                    ) : null}

                                    <button
                                        type="button"
                                        className={`admin-toggle-pill${hideInactiveInvites ? ' admin-toggle-pill--active' : ''}`}
                                        aria-pressed={hideInactiveInvites}
                                        onClick={() => setHideInactiveInvites((prev) => !prev)}
                                    >
                                        <span className="admin-toggle-pill-dot" aria-hidden="true" />
                                        <span>Ẩn mã hết hạn / hết lượt</span>
                                    </button>
                                </div>

                                <div className="triage-search-wrap" role="search">
                                    <Search size={15} className="triage-search-icon" aria-hidden="true" />
                                    <input
                                        type="search"
                                        aria-label="Tìm kiếm trường học"
                                        className="input triage-search-input"
                                        placeholder={
                                            isGlobalAdmin
                                                ? 'Tìm tên trường, mã trường…'
                                                : 'Tìm mã mời…'
                                        }
                                        value={searchQuery}
                                        onChange={(event) => setSearchQuery(event.target.value)}
                                    />
                                    {searchQuery ? (
                                        <button
                                            type="button"
                                            className="triage-search-clear"
                                            aria-label="Xóa từ khóa tìm kiếm trường học"
                                            onClick={() => setSearchQuery('')}
                                        >
                                            <X size={14} aria-hidden="true" />
                                        </button>
                                    ) : null}
                                </div>
                            </div>
                        ) : null}

                        {schoolsError ? (
                            <div className="alert alert-danger alert-spacer" role="alert">
                                <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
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

                        {invitesError ? (
                            <div className="alert alert-danger alert-spacer" role="alert">
                                <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                <div className="alert-body">
                                    <div>{invitesError}</div>
                                    <button
                                        type="button"
                                        className="btn btn-sm alert-action-btn"
                                        disabled={loadingInvites}
                                        onClick={() => setReloadNonce((prev) => prev + 1)}
                                    >
                                        Thử lại
                                    </button>
                                </div>
                            </div>
                        ) : null}

                        {copyError ? (
                            <div className="alert alert-warn alert-spacer admin-dismissible-alert" role="status" aria-live="polite">
                                <div className="live-alert-copy">
                                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                    <span>{copyError}</span>
                                </div>
                                <button
                                    type="button"
                                    className="btn btn-ghost btn-xs"
                                    onClick={() => setCopyError(null)}
                                >
                                    Đóng
                                </button>
                            </div>
                        ) : null}

                        <span className="sr-only" aria-live="polite" aria-atomic="true">
                            {copiedCode ? `Đã sao chép mã mời ${copiedCode}` : ''}
                        </span>

                        {directoryBanner ? (
                            <CreatedInviteBanner
                                banner={directoryBanner}
                                onCopySuccess={handleCopySuccess}
                                onCopyError={handleCopyError}
                                onDismiss={() => setDirectoryBanner(null)}
                                className="alert-spacer"
                            />
                        ) : null}

                        {schoolsLoading && schools.length === 0 ? (
                            <Skeleton variant="list" rows={3} label="Đang tải danh sách trường…" />
                        ) : displayedSchools.length === 0 ? (
                            <div className="admin-empty-state">
                                <p className="detail-muted-copy">
                                    {schools.length === 0
                                        ? isGlobalAdmin
                                            ? 'Chưa có trường học nào.'
                                            : 'Chưa có thông tin trường phụ trách.'
                                        : isGlobalAdmin
                                          ? 'Không tìm thấy trường khớp bộ lọc.'
                                          : 'Không tìm thấy mã mời khớp bộ lọc.'}
                                </p>
                                {schools.length > 0 && (levelFilter || searchQuery.trim() !== '') ? (
                                    <button
                                        type="button"
                                        className="btn btn-sm"
                                        onClick={() => {
                                            setLevelFilter('');
                                            setSearchQuery('');
                                        }}
                                    >
                                        Xóa bộ lọc
                                    </button>
                                ) : null}
                            </div>
                        ) : (
                            <ul className="admin-school-list" aria-label="Danh sách trường học">
                                {displayedSchools.map(({ school, hasAnyInvites, activeScopedInvites, schoolMatchesQuery }) => {
                                    const cardDrawerMode =
                                        activeDrawer?.schoolId === school.id
                                            ? activeDrawer.mode
                                            : null;
                                    const isEditing = cardDrawerMode === 'edit';
                                    const isIssuingInvite = cardDrawerMode === 'invite';

                                    return (
                                        <AdminSchoolCard
                                            key={school.id}
                                            school={school}
                                            activeScopedInvites={activeScopedInvites}
                                            hasAnyInvites={hasAnyInvites}
                                            schoolMatchesQuery={schoolMatchesQuery}
                                            normalizedSearchQuery={normalizedSearchQuery}
                                            hideInactiveInvites={hideInactiveInvites}
                                            loadingInvites={loadingInvites}
                                            invitesEmpty={invites.length === 0}
                                            invitesError={invitesError}
                                            isGlobalAdmin={isGlobalAdmin}
                                            drawerSubmitting={drawerSubmitting}
                                            activeDrawerMode={cardDrawerMode}
                                            drawerError={cardDrawerMode ? drawerError : null}
                                            editName={isEditing ? editName : ''}
                                            editLevel={isEditing ? editLevel : 'thpt'}
                                            editOrangeInput={isEditing ? editOrangeInput : ''}
                                            editYellowInput={isEditing ? editYellowInput : ''}
                                            inlineInviteCode={
                                                isIssuingInvite ? inlineInviteCode : ''
                                            }
                                            inlineMaxUsesInput={
                                                isIssuingInvite ? inlineMaxUsesInput : ''
                                            }
                                            inlineExpiresDaysInput={
                                                isIssuingInvite ? inlineExpiresDaysInput : ''
                                            }
                                            nowMs={nowMs}
                                            onOpenInviteDrawer={openInviteDrawer}
                                            onOpenEditDrawer={openEditDrawer}
                                            onRegisterDrawerNode={registerDrawerNode}
                                            onSaveSchoolEdit={handleSaveSchoolEditSubmit}
                                            onEditNameChange={handleEditNameChange}
                                            onEditLevelChange={setEditLevel}
                                            onEditOrangeChange={handleEditOrangeChange}
                                            onEditYellowChange={handleEditYellowChange}
                                            onCreateInlineInvite={handleCreateInlineInviteSubmit}
                                            onInlineInviteCodeChange={handleInlineInviteCodeChange}
                                            onInlineMaxUsesChange={handleInlineMaxUsesChange}
                                            onInlineExpiresDaysChange={
                                                handleInlineExpiresDaysChange
                                            }
                                            onCloseDrawer={closeDrawer}
                                            onCopySuccess={handleCopySuccess}
                                            onCopyError={handleCopyError}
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
