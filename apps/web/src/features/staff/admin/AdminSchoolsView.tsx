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
import { CopyButton, type CopyErrorReason } from '../../../shared/components/ui/CopyButton';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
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
import { formatCooldownErrorMessage, useRetryCooldown } from '../useRetryCooldown';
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
    active?: boolean;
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
const ONE_DAY_MS = 86_400_000;
const INVITE_EXPIRING_SOON_MS = 7 * ONE_DAY_MS;
const INVITE_NEAR_FULL_PCT = 85;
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
    const remainingMinutes = minutes % 60;
    return remainingMinutes > 0 ? `${hours}g ${remainingMinutes}p` : `${hours} giờ`;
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

type CreateSchoolInvalidField =
    | 'name'
    | 'orange'
    | 'yellow'
    | 'code'
    | 'maxUses'
    | 'expiresDays'
    | null;

type DrawerInvalidField =
    | 'name'
    | 'orange'
    | 'yellow'
    | 'code'
    | 'maxUses'
    | 'expiresDays'
    | null;

function validateInviteInputs(
    rawCode: string,
    rawMaxUses: string,
    rawExpiresDays: string,
):
    | { error: string; field: 'code' | 'maxUses' | 'expiresDays' }
    | { code: string; maxUses: number; expiresDays: number } {
    const code = rawCode.trim();
    if (code && /\s/.test(code)) {
        return { error: 'Mã mời không chứa khoảng trắng.', field: 'code' };
    }
    if ([...code].length > 64) {
        return { error: 'Mã mời tối đa 64 ký tự.', field: 'code' };
    }
    const maxUses = parsePositiveInt(rawMaxUses);
    if (!maxUses || maxUses > MAX_INVITE_USES) {
        return { error: 'Số lượt dùng từ 1 đến 100.000.', field: 'maxUses' };
    }
    const expiresDays = parsePositiveInt(rawExpiresDays);
    if (!expiresDays || expiresDays > MAX_INVITE_EXPIRES_DAYS) {
        return { error: 'Hạn dùng từ 1 đến 3.650 ngày.', field: 'expiresDays' };
    }
    return { code, maxUses, expiresDays };
}

interface IndexedInvite {
    invite: InviteCode;
    normalizedCode: string;
    expiresMs: number;
    formattedExpires: string;
    usagePercent: number;
}

const EMPTY_INDEXED_INVITES: IndexedInvite[] = [];

interface AdminSchoolCardProps {
    school: School;
    schoolInvites: IndexedInvite[];
    activeInviteCount: number;
    displayedCapacityUsed: number;
    displayedCapacityMax: number;
    hasAnyInvites: boolean;
    schoolMatchesQuery: boolean;
    hasSearchQuery: boolean;
    hideInactiveInvites: boolean;
    loadingInvites: boolean;
    invitesEmpty: boolean;
    invitesError: string | null;
    isGlobalAdmin: boolean;
    drawerSubmitting: boolean;
    drawerCooldownSeconds: number;
    activeDrawerMode: 'edit' | 'invite' | null;
    drawerError: string | null;
    drawerInvalidField: DrawerInvalidField;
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
    schoolInvites,
    activeInviteCount,
    displayedCapacityUsed,
    displayedCapacityMax,
    hasAnyInvites,
    schoolMatchesQuery,
    hasSearchQuery,
    hideInactiveInvites,
    loadingInvites,
    invitesEmpty,
    invitesError,
    isGlobalAdmin,
    drawerSubmitting,
    drawerCooldownSeconds,
    activeDrawerMode,
    drawerError,
    drawerInvalidField,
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
    const canCollapseInvites = !hasSearchQuery && schoolInvites.length > INVITE_PREVIEW_LIMIT;
    const visibleInvites =
        canCollapseInvites && !invitesExpanded
            ? schoolInvites.slice(0, INVITE_PREVIEW_LIMIT)
            : schoolInvites;
    const hiddenInviteCount = schoolInvites.length - visibleInvites.length;
    const isEditing = activeDrawerMode === 'edit';
    const isIssuingInvite = activeDrawerMode === 'invite';
    const isExpanded = isEditing || isIssuingInvite || invitesExpanded;
    const isDrawerCoolingDown = drawerCooldownSeconds > 0;
    const displayedDrawerError = drawerError
        ? formatCooldownErrorMessage(drawerError, drawerCooldownSeconds)
        : null;
    const editErrorId = `school-edit-error-${school.id}`;
    const inviteErrorId = `school-invite-error-${school.id}`;
    const showMissingInviteAlert = !loadingInvites && !invitesError && activeInviteCount === 0;
    const inviteSummaryText =
        loadingInvites && invitesEmpty
            ? 'Đang tải mã mời…'
            : invitesError && invitesEmpty
                ? 'Không tải được mã mời'
                : displayedCapacityMax > 0
                    ? `${schoolInvites.length} mã · ${displayedCapacityUsed}/${displayedCapacityMax} lượt`
                    : `${schoolInvites.length} mã`;

    return (
        <li
            className={`admin-school-card${isExpanded ? ' admin-school-card--expanded' : ''}`}
        >
            <div className="admin-school-card-top">
                <div className="admin-school-leading">
                    <div className="admin-school-card-info">
                        <div className="admin-school-identity">
                            <span className="admin-school-name">{school.name}</span>
                            <span className="admin-level-text">
                                {formatSchoolLevel(school.level)}
                            </span>
                            <span className="font-tabular admin-school-id-text">{school.id}</span>
                        </div>
                        <div className="admin-school-meta">
                            <span
                                className="admin-sla-inline"
                                title="Hạn phản hồi mức Cam và Vàng"
                            >
                                <span className="admin-sla-item admin-sla-item--orange">
                                    <span className="admin-sla-dot" aria-hidden="true" />
                                    <span>Cam {formatDurationMinutesShort(school.sla_orange_mins)}</span>
                                </span>
                                <span className="admin-meta-sep" aria-hidden="true">·</span>
                                <span className="admin-sla-item admin-sla-item--yellow">
                                    <span className="admin-sla-dot" aria-hidden="true" />
                                    <span>Vàng {formatDurationMinutesShort(school.sla_yellow_mins)}</span>
                                </span>
                            </span>
                            <span className="admin-meta-sep" aria-hidden="true">·</span>
                            <span className="font-tabular admin-school-invite-summary">
                                {inviteSummaryText}
                            </span>
                            {showMissingInviteAlert ? (
                                <>
                                    <span className="admin-meta-sep" aria-hidden="true">·</span>
                                    <span className="admin-inline-alert-tag">
                                        <AlertCircle size={12} aria-hidden="true" />
                                        <span>Chưa có mã hoạt động</span>
                                    </span>
                                </>
                            ) : null}
                        </div>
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
                    {displayedDrawerError ? (
                        <div id={editErrorId} className="alert alert-danger" role="alert">
                            <AlertCircle size={15} aria-hidden="true" />
                            <span>{displayedDrawerError}</span>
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
                                aria-invalid={drawerInvalidField === 'name' ? true : undefined}
                                aria-describedby={
                                    drawerInvalidField === 'name' && displayedDrawerError
                                        ? editErrorId
                                        : undefined
                                }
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
                            <label htmlFor={`edit-school-orange-${school.id}`} className="field-label admin-label-with-dot">
                                <span className="admin-ledger-dot admin-ledger-dot--warn" aria-hidden="true" />
                                <span>Hạn phản hồi Cam (phút)</span>
                            </label>
                            <input
                                id={`edit-school-orange-${school.id}`}
                                type="number"
                                min={1}
                                max={MAX_SLA_MINS}
                                className="input font-tabular"
                                value={editOrangeInput}
                                disabled={drawerSubmitting}
                                aria-invalid={drawerInvalidField === 'orange' ? true : undefined}
                                aria-describedby={
                                    drawerInvalidField === 'orange' && displayedDrawerError
                                        ? editErrorId
                                        : undefined
                                }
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
                            <label htmlFor={`edit-school-yellow-${school.id}`} className="field-label admin-label-with-dot">
                                <span className="admin-ledger-dot admin-ledger-dot--yellow" aria-hidden="true" />
                                <span>Hạn phản hồi Vàng (phút)</span>
                            </label>
                            <input
                                id={`edit-school-yellow-${school.id}`}
                                type="number"
                                min={1}
                                max={MAX_SLA_MINS}
                                className="input font-tabular"
                                value={editYellowInput}
                                disabled={drawerSubmitting}
                                aria-invalid={drawerInvalidField === 'yellow' ? true : undefined}
                                aria-describedby={
                                    drawerInvalidField === 'yellow' && displayedDrawerError
                                        ? editErrorId
                                        : undefined
                                }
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
                        <button
                            type="submit"
                            className="btn btn-primary btn-sm"
                            disabled={drawerSubmitting || isDrawerCoolingDown}
                        >
                            {drawerSubmitting
                                ? 'Đang lưu…'
                                : isDrawerCoolingDown
                                    ? `Chờ ${drawerCooldownSeconds}s`
                                    : 'Lưu thay đổi'}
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
                    {displayedDrawerError ? (
                        <div id={inviteErrorId} className="alert alert-danger" role="alert">
                            <AlertCircle size={15} aria-hidden="true" />
                            <span>{displayedDrawerError}</span>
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
                                aria-invalid={drawerInvalidField === 'code' ? true : undefined}
                                aria-describedby={
                                    drawerInvalidField === 'code' && displayedDrawerError
                                        ? inviteErrorId
                                        : undefined
                                }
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
                                aria-invalid={drawerInvalidField === 'maxUses' ? true : undefined}
                                aria-describedby={
                                    drawerInvalidField === 'maxUses' && displayedDrawerError
                                        ? inviteErrorId
                                        : undefined
                                }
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
                                aria-invalid={drawerInvalidField === 'expiresDays' ? true : undefined}
                                aria-describedby={
                                    drawerInvalidField === 'expiresDays' && displayedDrawerError
                                        ? inviteErrorId
                                        : undefined
                                }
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
                        <button
                            type="submit"
                            className="btn btn-primary btn-sm"
                            disabled={drawerSubmitting || isDrawerCoolingDown}
                        >
                            {drawerSubmitting
                                ? 'Đang tạo…'
                                : isDrawerCoolingDown
                                    ? `Chờ ${drawerCooldownSeconds}s`
                                    : 'Tạo mã'}
                        </button>
                    </div>
                </form>
            ) : null}

            <div className="admin-invite-block">
                {loadingInvites && invitesEmpty ? (
                    <p className="detail-muted-copy">Đang tải mã mời…</p>
                ) : invitesError && invitesEmpty ? (
                    <p className="detail-muted-copy">Không tải được danh sách mã mời.</p>
                ) : schoolInvites.length === 0 ? (
                    <p className="detail-muted-copy">
                        {hasSearchQuery && !schoolMatchesQuery
                            ? 'Không tìm thấy mã mời khớp từ khóa.'
                            : hideInactiveInvites && hasAnyInvites
                                ? 'Không có mã mời đang hoạt động.'
                                : 'Chưa có mã mời.'}
                    </p>
                ) : (
                    <>
                        <div className="admin-table-scroll">
                            <table
                                className="admin-invite-table"
                                aria-label={`Mã mời của ${school.name}`}
                            >
                                <colgroup>
                                    <col className="admin-invite-col-code" />
                                    <col className="admin-invite-col-status" />
                                    <col className="admin-invite-col-usage" />
                                    <col className="admin-invite-col-expiry" />
                                    <col className="admin-invite-col-action" />
                                </colgroup>
                                <thead>
                                    <tr>
                                        <th scope="col">Mã mời</th>
                                        <th scope="col">Trạng thái</th>
                                        <th scope="col">Lượt dùng</th>
                                        <th scope="col">Hạn dùng</th>
                                        <th scope="col" className="admin-table-col-actions">
                                            <span className="sr-only">Thao tác</span>
                                        </th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {visibleInvites.map(({ invite, expiresMs, formattedExpires, usagePercent }) => {
                                        const state = getInviteStatus(invite, expiresMs, nowMs);
                                        const soonDays =
                                            state.tone === 'active'
                                                ? getInviteExpiryWarningDays(expiresMs, nowMs)
                                                : null;
                                        const isNearFull =
                                            state.tone === 'active' && usagePercent >= INVITE_NEAR_FULL_PCT;
                                        const meterClass =
                                            state.tone === 'expired'
                                                ? 'admin-invite-meter-fill--expired'
                                                : state.tone === 'exhausted'
                                                    ? 'admin-invite-meter-fill--exhausted'
                                                    : isNearFull
                                                        ? 'admin-invite-meter-fill--near-full'
                                                        : '';
                                        return (
                                            <tr
                                                key={invite.code}
                                                className={`admin-invite-row${state.tone !== 'active' ? ' admin-invite-row--inactive' : ''}`}
                                            >
                                                <th scope="row" className="admin-invite-cell admin-invite-cell--code">
                                                    <span className="font-tabular admin-invite-code">
                                                        {invite.code}
                                                    </span>
                                                </th>
                                                <td className="admin-invite-cell">
                                                    <span
                                                        className={`admin-status-badge${
                                                            state.tone === 'expired'
                                                                ? ' admin-status-badge--disabled'
                                                                : state.tone === 'exhausted'
                                                                    ? ' admin-status-badge--warn'
                                                                    : ' admin-status-badge--quiet'
                                                        }`}
                                                    >
                                                        {state.label}
                                                    </span>
                                                </td>
                                                <td className="admin-invite-cell">
                                                    <div className="admin-invite-usage">
                                                        <span className="font-tabular admin-invite-usage-count">
                                                            {invite.used_count}/{invite.max_uses} lượt
                                                        </span>
                                                        <span
                                                            className="admin-invite-meter"
                                                            aria-hidden="true"
                                                        >
                                                            <span
                                                                className={`admin-invite-meter-fill${meterClass ? ` ${meterClass}` : ''}`}
                                                                style={{ width: `${usagePercent}%` }}
                                                            />
                                                        </span>
                                                    </div>
                                                </td>
                                                <td className="admin-invite-cell">
                                                    <span
                                                        className={`font-tabular admin-invite-expiry${soonDays !== null ? ' admin-invite-expiry--soon' : ''}`}
                                                    >
                                                        {soonDays !== null
                                                            ? `Còn ${soonDays} ngày · ${formattedExpires}`
                                                            : `HSD ${formattedExpires}`}
                                                    </span>
                                                </td>
                                                <td className="admin-invite-cell admin-invite-cell--action">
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
                                                </td>
                                            </tr>
                                        );
                                    })}
                                </tbody>
                            </table>
                        </div>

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

function getInviteExpiryWarningDays(expiresMs: number, nowMs: number): number | null {
    if (Number.isNaN(expiresMs)) {
        return null;
    }
    const remainingMs = expiresMs - nowMs;
    if (remainingMs <= 0 || remainingMs > INVITE_EXPIRING_SOON_MS) {
        return null;
    }
    return Math.max(1, Math.ceil(remainingMs / ONE_DAY_MS));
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

interface AdminCreateSchoolCardProps {
    isGlobalAdmin: boolean;
    scopedSchoolId: string;
    hasActiveDrawer: boolean;
    createdBanner: CreatedBannerState | null;
    client: ApiClient;
    onSchoolCreated: (school: School) => void;
    onInviteCreated: (invite: InviteCode) => void;
    onBannerChange: (banner: CreatedBannerState | null) => void;
    onBusyChange: (busy: boolean) => void;
    onClose: (restoreFocus: boolean) => void;
    onCopySuccess: (code: string) => void;
    onCopyError: (reason: CopyErrorReason) => void;
}

const AdminCreateSchoolCard = memo(function AdminCreateSchoolCard({
    isGlobalAdmin,
    scopedSchoolId,
    hasActiveDrawer,
    createdBanner,
    client,
    onSchoolCreated,
    onInviteCreated,
    onBannerChange,
    onBusyChange,
    onClose,
    onCopySuccess,
    onCopyError,
}: AdminCreateSchoolCardProps) {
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

    const [scopedCode, setScopedCode] = useState('');
    const [scopedMaxUses, setScopedMaxUses] = useState(String(DEFAULT_INVITE_MAX_USES));
    const [scopedExpiresDays, setScopedExpiresDays] = useState(String(DEFAULT_INVITE_EXPIRES_DAYS));
    const [creatingScopedInvite, setCreatingScopedInvite] = useState(false);

    const [createFormError, setCreateFormError] = useState<string | null>(null);
    const [invalidField, setInvalidField] = useState<CreateSchoolInvalidField>(null);
    const cooldown = useRetryCooldown();

    const isMountedRef = useRef(true);
    const busyRef = useRef(false);
    const hasActiveDrawerRef = useRef(hasActiveDrawer);
    hasActiveDrawerRef.current = hasActiveDrawer;
    const panelRef = useRef<HTMLElement | null>(null);

    const isBusy = creatingSchool || creatingScopedInvite;
    const errorAlertId = isGlobalAdmin ? 'create-school-form-error' : 'scoped-invite-form-error';
    const displayedError = createFormError
        ? formatCooldownErrorMessage(createFormError, cooldown.remainingSeconds)
        : null;

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            onBusyChange(false);
        };
    }, [onBusyChange]);

    useEffect(() => {
        const firstFocusable = panelRef.current?.querySelector<HTMLElement>(
            'input:not(:disabled), select:not(:disabled), textarea:not(:disabled)',
        );
        firstFocusable?.focus();
    }, []);

    useEffect(() => {
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || busyRef.current) {
                return;
            }
            const panelNode = panelRef.current;
            if (panelNode?.closest('[hidden]')) {
                return;
            }
            const activeElement = document.activeElement;
            if (hasActiveDrawerRef.current) {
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

    const focusPanelField = (fieldId: string) => {
        panelRef.current?.querySelector<HTMLElement>(`#${fieldId}`)?.focus();
    };

    const clearFormError = () => {
        if (createFormError) {
            setCreateFormError(null);
        }
        if (invalidField) {
            setInvalidField(null);
        }
    };

    const handleCreateSchool = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (busyRef.current || creatingSchool || cooldown.isCoolingDown) {
            return;
        }

        const trimmedName = schoolName.trim();
        if (!trimmedName) {
            setCreateFormError('Nhập tên trường.');
            setInvalidField('name');
            onBannerChange(null);
            focusPanelField('admin-school-name');
            return;
        }
        if ([...trimmedName].length > 120) {
            setCreateFormError('Tên trường tối đa 120 ký tự.');
            setInvalidField('name');
            onBannerChange(null);
            focusPanelField('admin-school-name');
            return;
        }

        const slaOrange = parsePositiveInt(slaOrangeInput);
        const slaYellow = parsePositiveInt(slaYellowInput);
        if (!slaOrange || slaOrange > MAX_SLA_MINS) {
            setCreateFormError('Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút.');
            setInvalidField('orange');
            onBannerChange(null);
            focusPanelField('admin-school-sla-orange');
            return;
        }
        if (!slaYellow || slaYellow > MAX_SLA_MINS) {
            setCreateFormError('Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút.');
            setInvalidField('yellow');
            onBannerChange(null);
            focusPanelField('admin-school-sla-yellow');
            return;
        }
        if (slaOrange > slaYellow) {
            setCreateFormError('Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.');
            setInvalidField('orange');
            onBannerChange(null);
            focusPanelField('admin-school-sla-orange');
            return;
        }

        const inviteValidation = validateInviteInputs(
            initialInviteCode,
            initialMaxUsesInput,
            initialExpiresDaysInput,
        );
        if ('error' in inviteValidation) {
            setCreateFormError(inviteValidation.error);
            setInvalidField(inviteValidation.field);
            onBannerChange(null);
            const targetId =
                inviteValidation.field === 'code'
                    ? 'admin-school-invite-code'
                    : inviteValidation.field === 'maxUses'
                        ? 'admin-school-max-uses'
                        : 'admin-school-expires-days';
            focusPanelField(targetId);
            return;
        }

        busyRef.current = true;
        setCreatingSchool(true);
        onBusyChange(true);
        setCreateFormError(null);
        setInvalidField(null);
        onBannerChange(null);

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
            onInviteCreated(result.invite_code);
            if (!isMountedRef.current) {
                return;
            }
            setSchoolName('');
            setInitialInviteCode('');
            onBannerChange({
                message: `Đã thêm ${result.school.name} (${formatSchoolLevel(result.school.level)}) và mã mời.`,
                inviteCode: result.invite_code.code,
            });
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            cooldown.startCooldownFromError(error);
            setCreateFormError(
                error instanceof ApiError ? error.message : 'Không tạo được trường.',
            );
        } finally {
            busyRef.current = false;
            onBusyChange(false);
            if (isMountedRef.current) {
                setCreatingSchool(false);
            }
        }
    };

    const handleCreateScopedInvite = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (busyRef.current || creatingScopedInvite || !scopedSchoolId || cooldown.isCoolingDown) {
            return;
        }

        const inviteValidation = validateInviteInputs(scopedCode, scopedMaxUses, scopedExpiresDays);
        if ('error' in inviteValidation) {
            setCreateFormError(inviteValidation.error);
            setInvalidField(inviteValidation.field);
            onBannerChange(null);
            const targetId =
                inviteValidation.field === 'code'
                    ? 'scoped-invite-code'
                    : inviteValidation.field === 'maxUses'
                        ? 'scoped-invite-max-uses'
                        : 'scoped-invite-expires-days';
            focusPanelField(targetId);
            return;
        }

        busyRef.current = true;
        setCreatingScopedInvite(true);
        onBusyChange(true);
        setCreateFormError(null);
        setInvalidField(null);
        onBannerChange(null);

        try {
            const created = await client.createAdminSchoolInvite(scopedSchoolId, {
                ...(inviteValidation.code ? { code: inviteValidation.code } : {}),
                max_uses: inviteValidation.maxUses,
                expires_days: inviteValidation.expiresDays,
            });
            onInviteCreated(created);
            if (!isMountedRef.current) {
                return;
            }
            setScopedCode('');
            onBannerChange({
                message: 'Đã tạo mã mời.',
                inviteCode: created.code,
            });
        } catch (error) {
            if (!isMountedRef.current) {
                return;
            }
            cooldown.startCooldownFromError(error);
            setCreateFormError(
                error instanceof ApiError ? error.message : 'Không tạo được mã mời.',
            );
        } finally {
            busyRef.current = false;
            onBusyChange(false);
            if (isMountedRef.current) {
                setCreatingScopedInvite(false);
            }
        }
    };

    return (
        <section
            id="admin-create-school-panel"
            ref={panelRef}
            className="admin-create-card"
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
                    disabled={isBusy}
                    onClick={() => onClose(true)}
                >
                    <X size={16} aria-hidden="true" />
                </button>
            </div>

            <div className="admin-card-body">
                {isGlobalAdmin ? (
                    <form className="admin-user-form" onSubmit={handleCreateSchool} noValidate>
                        {displayedError ? (
                            <div id={errorAlertId} className="alert alert-danger" role="alert">
                                <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                                <span>{displayedError}</span>
                            </div>
                        ) : null}

                        {createdBanner ? (
                            <CreatedInviteBanner
                                banner={createdBanner}
                                onCopySuccess={onCopySuccess}
                                onCopyError={onCopyError}
                                onDismiss={() => onBannerChange(null)}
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
                                    aria-invalid={invalidField === 'name' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'name' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setSchoolName(event.target.value);
                                        clearFormError();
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
                                <label htmlFor="admin-school-sla-orange" className="field-label admin-label-with-dot">
                                    <span className="admin-ledger-dot admin-ledger-dot--warn" aria-hidden="true" />
                                    <span>Hạn phản hồi Cam (phút)</span>
                                </label>
                                <input
                                    id="admin-school-sla-orange"
                                    type="number"
                                    min={1}
                                    max={MAX_SLA_MINS}
                                    className="input font-tabular"
                                    value={slaOrangeInput}
                                    disabled={creatingSchool}
                                    aria-invalid={invalidField === 'orange' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'orange' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setSlaOrangeInput(event.target.value);
                                        clearFormError();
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
                                                clearFormError();
                                            }}
                                        >
                                            {preset.label}
                                        </button>
                                    ))}
                                </div>
                            </div>

                            <div className="field">
                                <label htmlFor="admin-school-sla-yellow" className="field-label admin-label-with-dot">
                                    <span className="admin-ledger-dot admin-ledger-dot--yellow" aria-hidden="true" />
                                    <span>Hạn phản hồi Vàng (phút)</span>
                                </label>
                                <input
                                    id="admin-school-sla-yellow"
                                    type="number"
                                    min={1}
                                    max={MAX_SLA_MINS}
                                    className="input font-tabular"
                                    value={slaYellowInput}
                                    disabled={creatingSchool}
                                    aria-invalid={invalidField === 'yellow' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'yellow' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setSlaYellowInput(event.target.value);
                                        clearFormError();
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
                                                clearFormError();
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
                                    aria-invalid={invalidField === 'code' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'code' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setInitialInviteCode(event.target.value);
                                        clearFormError();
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
                                    aria-invalid={invalidField === 'maxUses' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'maxUses' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setInitialMaxUsesInput(event.target.value);
                                        clearFormError();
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
                                    aria-invalid={invalidField === 'expiresDays' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'expiresDays' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setInitialExpiresDaysInput(event.target.value);
                                        clearFormError();
                                    }}
                                />
                            </div>
                        </div>

                        <div className="admin-form-footer admin-form-footer--end">
                            <button
                                type="submit"
                                className="btn btn-primary"
                                disabled={creatingSchool || cooldown.isCoolingDown}
                            >
                                <Plus size={16} aria-hidden="true" />
                                <span>
                                    {creatingSchool
                                        ? 'Đang thêm…'
                                        : cooldown.isCoolingDown
                                            ? `Chờ ${cooldown.remainingSeconds}s`
                                            : 'Thêm trường'}
                                </span>
                            </button>
                        </div>
                    </form>
                ) : (
                    <form className="admin-user-form" onSubmit={handleCreateScopedInvite} noValidate>
                        {displayedError ? (
                            <div id={errorAlertId} className="alert alert-danger" role="alert">
                                <AlertCircle size={17} className="alert-icon" aria-hidden="true" />
                                <span>{displayedError}</span>
                            </div>
                        ) : null}

                        {createdBanner ? (
                            <CreatedInviteBanner
                                banner={createdBanner}
                                onCopySuccess={onCopySuccess}
                                onCopyError={onCopyError}
                                onDismiss={() => onBannerChange(null)}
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
                                    aria-invalid={invalidField === 'code' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'code' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setScopedCode(event.target.value);
                                        clearFormError();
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
                                    aria-invalid={invalidField === 'maxUses' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'maxUses' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setScopedMaxUses(event.target.value);
                                        clearFormError();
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
                                    aria-invalid={invalidField === 'expiresDays' ? true : undefined}
                                    aria-describedby={
                                        invalidField === 'expiresDays' && displayedError
                                            ? errorAlertId
                                            : undefined
                                    }
                                    onChange={(event) => {
                                        setScopedExpiresDays(event.target.value);
                                        clearFormError();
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

                            <button
                                type="submit"
                                className="btn btn-primary"
                                disabled={creatingScopedInvite || cooldown.isCoolingDown}
                            >
                                <Ticket size={16} aria-hidden="true" />
                                <span>
                                    {creatingScopedInvite
                                        ? 'Đang tạo…'
                                        : cooldown.isCoolingDown
                                            ? `Chờ ${cooldown.remainingSeconds}s`
                                            : 'Tạo mã mời'}
                                </span>
                            </button>
                        </div>
                    </form>
                )}
            </div>
        </section>
    );
});

export function AdminSchoolsView({
    user,
    schools,
    schoolsLoading = false,
    schoolsError = null,
    onSchoolCreated,
    onSchoolUpdated,
    onRefreshSchools,
    refreshNonce = 0,
    active = true,
    client = apiClient,
}: AdminSchoolsViewProps) {
    const scopedSchoolId = user.school_id?.trim() || '';
    const isGlobalAdmin = !scopedSchoolId;

    const [createOpen, setCreateOpen] = useState(false);
    const [isCreateBusy, setIsCreateBusy] = useState(false);
    const [createdBanner, setCreatedBanner] = useState<CreatedBannerState | null>(null);
    const [directoryBanner, setDirectoryBanner] = useState<CreatedBannerState | null>(null);

    const [invites, setInvites] = useState<InviteCode[]>([]);
    const [loadingInvites, setLoadingInvites] = useState(true);
    const [invitesError, setInvitesError] = useState<string | null>(null);
    const [reloadNonce, setReloadNonce] = useState(0);
    const invitesCooldown = useRetryCooldown();
    const invitesFetchAbortRef = useRef<AbortController | null>(null);
    const invitesMutationEpochRef = useRef(0);
    const invitesLoadedOnceRef = useRef(false);
    const lastInvitesFetchKeyRef = useRef<string | null>(null);
    const locallyCreatedInvitesRef = useRef<Map<string, InviteCode>>(new Map());

    const [levelFilter, setLevelFilter] = useState<SchoolLevel | ''>('');
    const [hideInactiveInvites, setHideInactiveInvites] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const deferredSearchQuery = useDeferredValue(searchQuery);

    const [activeDrawer, setActiveDrawer] = useState<ActiveSchoolDrawer>(null);
    const [drawerError, setDrawerError] = useState<string | null>(null);
    const [drawerInvalidField, setDrawerInvalidField] = useState<DrawerInvalidField>(null);
    const [drawerSubmitting, setDrawerSubmitting] = useState(false);
    const drawerCooldown = useRetryCooldown();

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
    const isCreateBusyRef = useRef(false);
    isCreateBusyRef.current = isCreateBusy;
    const drawerSubmittingRef = useRef(false);
    const copyTimerRef = useRef<number | null>(null);
    const activeDrawerRef = useRef<HTMLFormElement | null>(null);
    const activeDrawerKeyRef = useRef<string | null>(null);
    const drawerTriggerRef = useRef<HTMLButtonElement | null>(null);
    const pendingDrawerFocusRestoreRef = useRef(false);
    const createTriggerRef = useRef<HTMLButtonElement | null>(null);
    const searchInputRef = useRef<HTMLInputElement | null>(null);
    const directoryHeadingRef = useRef<HTMLHeadingElement | null>(null);

    const closeCreatePanel = useCallback((restoreFocus = false) => {
        if (isCreateBusyRef.current) {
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
        pendingDrawerFocusRestoreRef.current = restoreFocus;
        setActiveDrawer(null);
        setDrawerError(null);
        setDrawerInvalidField(null);
    }, []);

    useLayoutEffect(() => {
        if (activeDrawer !== null || !pendingDrawerFocusRestoreRef.current) {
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
    }, [activeDrawer]);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            invitesFetchAbortRef.current?.abort();
            invitesFetchAbortRef.current = null;
            if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
                copyTimerRef.current = null;
            }
        };
    }, []);

    useEffect(() => {
        invitesFetchAbortRef.current?.abort();
        invitesFetchAbortRef.current = null;
        invitesLoadedOnceRef.current = false;
        lastInvitesFetchKeyRef.current = null;
        locallyCreatedInvitesRef.current.clear();
        setCreateOpen(false);
        setIsCreateBusy(false);
        setCreatedBanner(null);
        setDirectoryBanner(null);
        setActiveDrawer(null);
        setDrawerError(null);
        setDrawerInvalidField(null);
        setInvites([]);
        setInvitesError(null);
        setCopyError(null);
        setCopiedCode(null);
        setLevelFilter('');
        setHideInactiveInvites(false);
        setSearchQuery('');
        drawerCooldown.clearCooldown();
        invitesCooldown.clearCooldown();
    }, [user.id, drawerCooldown.clearCooldown, invitesCooldown.clearCooldown]);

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
        if (!active || !activeDrawer) {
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
    }, [active, activeDrawer, drawerSubmitting, closeDrawer]);

    useEffect(() => {
        if (!active) {
            return;
        }
        const fetchKey = `${user.id}:${scopedSchoolId}:${reloadNonce}:${refreshNonce}`;
        if (lastInvitesFetchKeyRef.current === fetchKey) {
            return;
        }
        lastInvitesFetchKeyRef.current = null;
        let cancelled = false;
        invitesFetchAbortRef.current?.abort();
        const controller = new AbortController();
        invitesFetchAbortRef.current = controller;
        const startMutationEpoch = invitesMutationEpochRef.current;
        setLoadingInvites(true);
        setInvitesError(null);

        void client
            .listAdminInvites(undefined, controller.signal)
            .then((loaded) => {
                if (cancelled || controller.signal.aborted) {
                    return;
                }
                lastInvitesFetchKeyRef.current = fetchKey;
                invitesLoadedOnceRef.current = true;
                if (invitesMutationEpochRef.current !== startMutationEpoch) {
                    const loadedCodes = new Set(loaded.map((item) => item.code));
                    const localFresh: InviteCode[] = [];
                    for (const [code, invite] of locallyCreatedInvitesRef.current.entries()) {
                        if (loadedCodes.has(code)) {
                            locallyCreatedInvitesRef.current.delete(code);
                        } else {
                            localFresh.push(invite);
                        }
                    }
                    setInvites(localFresh.length > 0 ? [...localFresh, ...loaded] : loaded);
                    return;
                }
                locallyCreatedInvitesRef.current.clear();
                setInvites(loaded);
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
                invitesCooldown.startCooldownFromError(error);
            })
            .finally(() => {
                if (invitesFetchAbortRef.current === controller) {
                    invitesFetchAbortRef.current = null;
                }
                if (!cancelled && !controller.signal.aborted) {
                    setLoadingInvites(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
            if (invitesFetchAbortRef.current === controller) {
                invitesFetchAbortRef.current = null;
            }
        };
    }, [active, client, user.id, scopedSchoolId, reloadNonce, refreshNonce, invitesCooldown.startCooldownFromError]);

    const invitesBySchool = useMemo(() => {
        const map = new Map<string, IndexedInvite[]>();
        for (const item of invites) {
            const indexed: IndexedInvite = {
                invite: item,
                normalizedCode: normalizeSearchVI(item.code),
                expiresMs: Date.parse(item.expires_at),
                formattedExpires: formatShortDateVI(item.expires_at),
                usagePercent:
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
        [invites, reloadNonce, refreshNonce],
    );

    const normalizedSearchQuery = useMemo(
        () => normalizeSearchVI(deferredSearchQuery.trim()),
        [deferredSearchQuery],
    );

    const indexedSchools = useMemo(
        () =>
            schools.map((school) => {
                const schoolInvites = invitesBySchool.get(school.id) ?? EMPTY_INDEXED_INVITES;
                let activeInviteCount = 0;
                let activeCapacityUsed = 0;
                let activeCapacityMax = 0;
                const activeScopedInvites: IndexedInvite[] = [];
                for (const entry of schoolInvites) {
                    const isActive =
                        getInviteStatus(entry.invite, entry.expiresMs, nowMs).tone === 'active';
                    if (isActive) {
                        activeInviteCount += 1;
                        activeCapacityUsed += entry.invite.used_count;
                        activeCapacityMax += entry.invite.max_uses;
                    }
                    if (!hideInactiveInvites || isActive) {
                        activeScopedInvites.push(entry);
                    }
                }
                const normalizedSchoolText = isGlobalAdmin
                    ? normalizeSearchVI([school.name, school.id, school.level].join(' '))
                    : '';
                return {
                    school,
                    hasAnyInvites: schoolInvites.length > 0,
                    activeInviteCount,
                    activeCapacityUsed,
                    activeCapacityMax,
                    activeScopedInvites,
                    normalizedSchoolText,
                };
            }),
        [schools, invitesBySchool, hideInactiveInvites, nowMs, isGlobalAdmin],
    );

    const overviewStats = useMemo(() => {
        let thptCount = 0;
        let thcsCount = 0;
        let schoolsWithoutActiveInvite = 0;
        let activeInvites = 0;
        let exhaustedInvites = 0;
        let expiredInvites = 0;
        let expiringSoonInvites = 0;
        let activeCapacityUsed = 0;
        let activeCapacityMax = 0;

        for (const entry of indexedSchools) {
            if (entry.school.level === 'thpt') {
                thptCount += 1;
            } else if (entry.school.level === 'thcs') {
                thcsCount += 1;
            }
            if (entry.activeInviteCount === 0) {
                schoolsWithoutActiveInvite += 1;
            }
            const schoolInvites = invitesBySchool.get(entry.school.id) ?? EMPTY_INDEXED_INVITES;
            for (const inviteEntry of schoolInvites) {
                const status = getInviteStatus(inviteEntry.invite, inviteEntry.expiresMs, nowMs);
                if (status.tone === 'active') {
                    activeInvites += 1;
                    activeCapacityUsed += inviteEntry.invite.used_count;
                    activeCapacityMax += inviteEntry.invite.max_uses;
                    if (getInviteExpiryWarningDays(inviteEntry.expiresMs, nowMs) !== null) {
                        expiringSoonInvites += 1;
                    }
                } else if (status.tone === 'exhausted') {
                    exhaustedInvites += 1;
                } else {
                    expiredInvites += 1;
                }
            }
        }

        return {
            thptCount,
            thcsCount,
            schoolsWithoutActiveInvite,
            activeInvites,
            exhaustedInvites,
            expiredInvites,
            expiringSoonInvites,
            totalInvites: activeInvites + exhaustedInvites + expiredInvites,
            activeCapacityUsed,
            activeCapacityMax,
        };
    }, [indexedSchools, invitesBySchool, nowMs]);

    const displayedSchools = useMemo(() => {
        const matched: Array<{
            school: School;
            hasAnyInvites: boolean;
            activeInviteCount: number;
            displayedCapacityUsed: number;
            displayedCapacityMax: number;
            schoolInvites: IndexedInvite[];
            schoolMatchesQuery: boolean;
        }> = [];
        for (const entry of indexedSchools) {
            if (levelFilter && entry.school.level !== levelFilter) {
                continue;
            }
            const schoolMatchesQuery =
                !normalizedSearchQuery ||
                (isGlobalAdmin && entry.normalizedSchoolText.includes(normalizedSearchQuery));
            const matchingInvites =
                normalizedSearchQuery && !schoolMatchesQuery
                    ? entry.activeScopedInvites.filter((inviteEntry) =>
                        inviteEntry.normalizedCode.includes(normalizedSearchQuery),
                    )
                    : entry.activeScopedInvites;
            if (normalizedSearchQuery && !schoolMatchesQuery && matchingInvites.length === 0) {
                continue;
            }
            let displayedCapacityUsed = entry.activeCapacityUsed;
            let displayedCapacityMax = entry.activeCapacityMax;
            if (matchingInvites !== entry.activeScopedInvites) {
                displayedCapacityUsed = 0;
                displayedCapacityMax = 0;
                for (const inviteEntry of matchingInvites) {
                    if (
                        getInviteStatus(inviteEntry.invite, inviteEntry.expiresMs, nowMs).tone ===
                        'active'
                    ) {
                        displayedCapacityUsed += inviteEntry.invite.used_count;
                        displayedCapacityMax += inviteEntry.invite.max_uses;
                    }
                }
            }
            matched.push({
                school: entry.school,
                hasAnyInvites: entry.hasAnyInvites,
                activeInviteCount: entry.activeInviteCount,
                displayedCapacityUsed,
                displayedCapacityMax,
                schoolInvites: matchingInvites,
                schoolMatchesQuery,
            });
        }
        return matched;
    }, [indexedSchools, levelFilter, normalizedSearchQuery, isGlobalAdmin, nowMs]);

    useLayoutEffect(() => {
        if (
            activeDrawer &&
            !drawerSubmitting &&
            !displayedSchools.some(({ school }) => school.id === activeDrawer.schoolId)
        ) {
            const activeElement = document.activeElement;
            const focusWasLostOrInsideDrawer = Boolean(
                !activeElement ||
                    activeElement === document.body ||
                    activeDrawerRef.current?.contains(activeElement),
            );
            closeDrawer(focusWasLostOrInsideDrawer);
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
        if (loadingInvites || schoolsLoading || invitesCooldown.isCoolingDown) {
            return;
        }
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

    const recordLocalInviteCreated = useCallback((invite: InviteCode) => {
        invitesMutationEpochRef.current += 1;
        locallyCreatedInvitesRef.current.set(invite.code, invite);
        if (invitesLoadedOnceRef.current) {
            invitesFetchAbortRef.current?.abort();
            invitesFetchAbortRef.current = null;
            setLoadingInvites(false);
        }
        setInvites((prev) => [invite, ...prev.filter((item) => item.code !== invite.code)]);
    }, []);

    const handleInviteCreated = useCallback(
        (invite: InviteCode) => {
            recordLocalInviteCreated(invite);
        },
        [recordLocalInviteCreated],
    );

    const focusDrawerField = useCallback((fieldId: string) => {
        activeDrawerRef.current?.querySelector<HTMLElement>(`#${fieldId}`)?.focus();
    }, []);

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
            setDrawerInvalidField(null);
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
            setDrawerInvalidField(null);
            setActiveDrawer({ schoolId, mode: 'invite' });
        },
        [closeDrawer],
    );

    const handleSaveSchoolEdit = useCallback(
        async (event: FormEvent<HTMLFormElement>, schoolId: string) => {
            event.preventDefault();
            if (drawerSubmittingRef.current || drawerCooldown.isCoolingDown) {
                return;
            }

            const draft = editDraftRef.current;
            const trimmedName = draft.name.trim();
            if (!trimmedName || [...trimmedName].length > 120) {
                setDrawerError('Tên trường từ 1 đến 120 ký tự.');
                setDrawerInvalidField('name');
                focusDrawerField(`edit-school-name-${schoolId}`);
                return;
            }
            const slaOrange = parsePositiveInt(draft.orange);
            const slaYellow = parsePositiveInt(draft.yellow);
            if (!slaOrange || slaOrange > MAX_SLA_MINS) {
                setDrawerError('Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút.');
                setDrawerInvalidField('orange');
                focusDrawerField(`edit-school-orange-${schoolId}`);
                return;
            }
            if (!slaYellow || slaYellow > MAX_SLA_MINS) {
                setDrawerError('Hạn phản hồi Cam và Vàng từ 1 đến 43.200 phút.');
                setDrawerInvalidField('yellow');
                focusDrawerField(`edit-school-yellow-${schoolId}`);
                return;
            }
            if (slaOrange > slaYellow) {
                setDrawerError('Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.');
                setDrawerInvalidField('orange');
                focusDrawerField(`edit-school-orange-${schoolId}`);
                return;
            }

            drawerSubmittingRef.current = true;
            setDrawerSubmitting(true);
            setDrawerError(null);
            setDrawerInvalidField(null);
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
                drawerCooldown.startCooldownFromError(error);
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
        [
            client,
            closeDrawer,
            drawerCooldown.isCoolingDown,
            drawerCooldown.startCooldownFromError,
            focusDrawerField,
            onSchoolUpdated,
        ],
    );

    const handleCreateInlineInvite = useCallback(
        async (event: FormEvent<HTMLFormElement>, school: School) => {
            event.preventDefault();
            if (drawerSubmittingRef.current || drawerCooldown.isCoolingDown) {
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
                setDrawerInvalidField(inviteValidation.field);
                const fieldId =
                    inviteValidation.field === 'code'
                        ? `new-invite-code-${school.id}`
                        : inviteValidation.field === 'maxUses'
                            ? `new-invite-uses-${school.id}`
                            : `new-invite-days-${school.id}`;
                focusDrawerField(fieldId);
                return;
            }

            drawerSubmittingRef.current = true;
            setDrawerSubmitting(true);
            setDrawerError(null);
            setDrawerInvalidField(null);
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
                recordLocalInviteCreated(created);
                closeDrawer(true);
                setDirectoryBanner({
                    message: `Đã tạo mã mời cho ${school.name}.`,
                    inviteCode: created.code,
                });
            } catch (error) {
                if (!isMountedRef.current) {
                    return;
                }
                drawerCooldown.startCooldownFromError(error);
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
        [
            client,
            closeDrawer,
            drawerCooldown.isCoolingDown,
            drawerCooldown.startCooldownFromError,
            focusDrawerField,
            recordLocalInviteCreated,
        ],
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
        setDrawerInvalidField((prev) => (prev ? null : prev));
    }, []);

    const handleEditOrangeChange = useCallback((value: string) => {
        setEditOrangeInput(value);
        setDrawerError((prev) => (prev ? null : prev));
        setDrawerInvalidField((prev) => (prev ? null : prev));
    }, []);

    const handleEditYellowChange = useCallback((value: string) => {
        setEditYellowInput(value);
        setDrawerError((prev) => (prev ? null : prev));
        setDrawerInvalidField((prev) => (prev ? null : prev));
    }, []);

    const handleInlineInviteCodeChange = useCallback((value: string) => {
        setInlineInviteCode(value);
        setDrawerError((prev) => (prev ? null : prev));
        setDrawerInvalidField((prev) => (prev ? null : prev));
    }, []);

    const handleInlineMaxUsesChange = useCallback((value: string) => {
        setInlineMaxUsesInput(value);
        setDrawerError((prev) => (prev ? null : prev));
        setDrawerInvalidField((prev) => (prev ? null : prev));
    }, []);

    const handleInlineExpiresDaysChange = useCallback((value: string) => {
        setInlineExpiresDaysInput(value);
        setDrawerError((prev) => (prev ? null : prev));
        setDrawerInvalidField((prev) => (prev ? null : prev));
    }, []);

    const isRefreshing = loadingInvites || schoolsLoading;
    const invitesUnavailable = Boolean(invitesError && invites.length === 0);
    const invitesLoadingInitial = loadingInvites && invites.length === 0;
    const hasSearchQuery = Boolean(normalizedSearchQuery);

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
                        disabled={isRefreshing || invitesCooldown.isCoolingDown}
                    >
                        <RefreshCw size={14} className={isRefreshing ? 'icon-spin' : undefined} aria-hidden="true" />
                        <span>
                            {isRefreshing
                                ? 'Đang tải…'
                                : invitesCooldown.isCoolingDown
                                    ? `Chờ ${invitesCooldown.remainingSeconds}s`
                                    : 'Làm mới'}
                        </span>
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
                {schools.length > 0 ? (
                    <section
                        className="admin-overview-band"
                        aria-label="Tổng quan trường học và mã mời"
                    >
                        {isGlobalAdmin ? (
                            <div className="admin-summary-row">
                                <button
                                    type="button"
                                    className={`admin-summary-item${levelFilter === '' ? ' admin-summary-item--active' : ''}`}
                                    aria-pressed={levelFilter === ''}
                                    onClick={() => setLevelFilter('')}
                                >
                                    <span className="admin-summary-label">Tổng trường</span>
                                    <strong className="admin-summary-value">{schools.length}</strong>
                                </button>

                                <span className="admin-summary-sep" aria-hidden="true" />

                                <button
                                    type="button"
                                    className={`admin-summary-item${levelFilter === 'thpt' ? ' admin-summary-item--active' : ''}`}
                                    aria-pressed={levelFilter === 'thpt'}
                                    onClick={() =>
                                        setLevelFilter((prev) => (prev === 'thpt' ? '' : 'thpt'))
                                    }
                                >
                                    <span className="admin-summary-label">Trường THPT</span>
                                    <strong className="admin-summary-value">
                                        {overviewStats.thptCount}
                                    </strong>
                                </button>

                                <span className="admin-summary-sep" aria-hidden="true" />

                                <button
                                    type="button"
                                    className={`admin-summary-item${levelFilter === 'thcs' ? ' admin-summary-item--active' : ''}`}
                                    aria-pressed={levelFilter === 'thcs'}
                                    onClick={() =>
                                        setLevelFilter((prev) => (prev === 'thcs' ? '' : 'thcs'))
                                    }
                                >
                                    <span className="admin-summary-label">Trường THCS</span>
                                    <strong className="admin-summary-value">
                                        {overviewStats.thcsCount}
                                    </strong>
                                </button>

                                <span className="admin-summary-sep" aria-hidden="true" />

                                <button
                                    type="button"
                                    className={`admin-summary-item${hideInactiveInvites ? ' admin-summary-item--active' : ''}`}
                                    aria-pressed={hideInactiveInvites}
                                    onClick={() => setHideInactiveInvites((prev) => !prev)}
                                >
                                    <span className="admin-summary-label">Mã đang dùng</span>
                                    <strong className="admin-summary-value">
                                        {invitesLoadingInitial || invitesUnavailable ? (
                                            '—'
                                        ) : (
                                            <>
                                                {overviewStats.activeInvites}
                                                <span className="admin-summary-total">
                                                    /{overviewStats.totalInvites}
                                                </span>
                                            </>
                                        )}
                                    </strong>
                                </button>

                                <div className="admin-summary-notes">
                                    <span
                                        className={`admin-summary-note${
                                            invitesUnavailable ||
                                            (!loadingInvites &&
                                                !invitesError &&
                                                overviewStats.schoolsWithoutActiveInvite > 0)
                                                ? ' admin-summary-note--warn'
                                                : ''
                                        }`}
                                    >
                                        {invitesLoadingInitial
                                            ? 'Đang kiểm tra mã mời…'
                                            : invitesUnavailable
                                                ? 'Không tải được mã mời'
                                                : overviewStats.schoolsWithoutActiveInvite > 0
                                                    ? `${overviewStats.schoolsWithoutActiveInvite} trường chưa có mã`
                                                    : 'Đủ mã mời hoạt động'}
                                    </span>
                                    {!loadingInvites &&
                                    !invitesUnavailable &&
                                    overviewStats.expiringSoonInvites > 0 ? (
                                        <span className="admin-summary-note admin-summary-note--warn">
                                            <AlertCircle size={12} aria-hidden="true" />
                                            <span>
                                                {overviewStats.expiringSoonInvites} mã sắp hết hạn
                                                (≤ 7 ngày)
                                            </span>
                                        </span>
                                    ) : null}
                                </div>
                            </div>
                        ) : (
                            <div className="admin-summary-row">
                                <button
                                    type="button"
                                    className={`admin-summary-item${hideInactiveInvites ? ' admin-summary-item--active' : ''}`}
                                    aria-pressed={hideInactiveInvites}
                                    onClick={() => setHideInactiveInvites((prev) => !prev)}
                                >
                                    <span className="admin-summary-label">Mã đang dùng</span>
                                    <strong className="admin-summary-value">
                                        {invitesLoadingInitial || invitesUnavailable
                                            ? '—'
                                            : `${overviewStats.activeInvites}/${overviewStats.totalInvites}`}
                                    </strong>
                                </button>

                                <span className="admin-summary-sep" aria-hidden="true" />

                                <div className="admin-summary-item admin-summary-item--static">
                                    <span className="admin-summary-label">Lượt đã dùng</span>
                                    <strong className="admin-summary-value">
                                        {invitesLoadingInitial || invitesUnavailable
                                            ? '—'
                                            : `${overviewStats.activeCapacityUsed}/${overviewStats.activeCapacityMax}`}
                                    </strong>
                                </div>

                                {!loadingInvites &&
                                !invitesUnavailable &&
                                overviewStats.expiringSoonInvites > 0 ? (
                                    <div className="admin-summary-notes">
                                        <span className="admin-summary-note admin-summary-note--warn">
                                            <AlertCircle size={12} aria-hidden="true" />
                                            <span>
                                                {overviewStats.expiringSoonInvites} mã sắp hết hạn
                                            </span>
                                        </span>
                                    </div>
                                ) : invitesUnavailable ? (
                                    <div className="admin-summary-notes">
                                        <span className="admin-summary-note admin-summary-note--warn">
                                            Không tải được mã mời
                                        </span>
                                    </div>
                                ) : null}
                            </div>
                        )}
                    </section>
                ) : null}

                {createOpen ? (
                    <AdminCreateSchoolCard
                        key={user.id}
                        isGlobalAdmin={isGlobalAdmin}
                        scopedSchoolId={scopedSchoolId}
                        hasActiveDrawer={activeDrawer !== null}
                        createdBanner={createdBanner}
                        client={client}
                        onSchoolCreated={onSchoolCreated}
                        onInviteCreated={handleInviteCreated}
                        onBannerChange={setCreatedBanner}
                        onBusyChange={setIsCreateBusy}
                        onClose={closeCreatePanel}
                        onCopySuccess={handleCopySuccess}
                        onCopyError={handleCopyError}
                    />
                ) : createdBanner ? (
                    <CreatedInviteBanner
                        banner={createdBanner}
                        onCopySuccess={handleCopySuccess}
                        onCopyError={handleCopyError}
                        onDismiss={() => setCreatedBanner(null)}
                    />
                ) : null}

                <section className="admin-directory-section" aria-labelledby="schools-directory-heading">
                    <h2
                        id="schools-directory-heading"
                        ref={directoryHeadingRef}
                        tabIndex={-1}
                        className="sr-only admin-directory-heading"
                    >
                        Danh sách trường học
                    </h2>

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
                                                <span>Tất cả</span>
                                                <span className="admin-chip-count" aria-hidden="true">
                                                    {schools.length}
                                                </span>
                                            </button>
                                            {(['thpt', 'thcs'] as const).map((level) => (
                                                <button
                                                    key={level}
                                                    type="button"
                                                    className={`filter-chip${levelFilter === level ? ' filter-chip--active' : ''}`}
                                                    aria-pressed={levelFilter === level}
                                                    onClick={() => setLevelFilter((prev) => (prev === level ? '' : level))}
                                                >
                                                    <span>{SCHOOL_LEVEL_LABELS[level]}</span>
                                                    <span className="admin-chip-count" aria-hidden="true">
                                                        {level === 'thpt'
                                                            ? overviewStats.thptCount
                                                            : overviewStats.thcsCount}
                                                    </span>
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
                                        ref={searchInputRef}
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
                                            onClick={() => {
                                                setSearchQuery('');
                                                searchInputRef.current?.focus();
                                            }}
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
                                    <div>
                                        {formatCooldownErrorMessage(
                                            invitesError,
                                            invitesCooldown.remainingSeconds,
                                        )}
                                    </div>
                                    <button
                                        type="button"
                                        className="btn btn-sm alert-action-btn"
                                        disabled={loadingInvites || invitesCooldown.isCoolingDown}
                                        onClick={() => setReloadNonce((prev) => prev + 1)}
                                    >
                                        {invitesCooldown.isCoolingDown
                                            ? `Chờ ${invitesCooldown.remainingSeconds}s`
                                            : 'Thử lại'}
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
                                            searchInputRef.current?.focus();
                                        }}
                                    >
                                        Xóa bộ lọc
                                    </button>
                                ) : null}
                            </div>
                        ) : (
                            <ul className="admin-school-list" aria-label="Danh sách trường học">
                                {displayedSchools.map(
                                    ({
                                        school,
                                        hasAnyInvites,
                                        activeInviteCount,
                                        displayedCapacityUsed,
                                        displayedCapacityMax,
                                        schoolInvites,
                                        schoolMatchesQuery,
                                    }) => {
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
                                                schoolInvites={schoolInvites}
                                                activeInviteCount={activeInviteCount}
                                                displayedCapacityUsed={displayedCapacityUsed}
                                                displayedCapacityMax={displayedCapacityMax}
                                                hasAnyInvites={hasAnyInvites}
                                                schoolMatchesQuery={schoolMatchesQuery}
                                                hasSearchQuery={hasSearchQuery}
                                                hideInactiveInvites={hideInactiveInvites}
                                                loadingInvites={loadingInvites}
                                                invitesEmpty={invites.length === 0}
                                                invitesError={invitesError}
                                                isGlobalAdmin={isGlobalAdmin}
                                                drawerSubmitting={drawerSubmitting}
                                                drawerCooldownSeconds={
                                                    cardDrawerMode
                                                        ? drawerCooldown.remainingSeconds
                                                        : 0
                                                }
                                                activeDrawerMode={cardDrawerMode}
                                                drawerError={cardDrawerMode ? drawerError : null}
                                                drawerInvalidField={
                                                    cardDrawerMode ? drawerInvalidField : null
                                                }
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
                                    },
                                )}
                            </ul>
                        )}
                    </div>
                </section>
            </div>
        </section>
    );
}
