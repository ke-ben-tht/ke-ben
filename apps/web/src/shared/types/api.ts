export type UserRole = 'student' | 'counselor' | 'school_staff' | 'admin';

export type AdminCreatableRole = 'school_staff' | 'counselor' | 'student';

export type UserStatus = 'active' | 'disabled';

export type SchoolLevel = 'thcs' | 'thpt';

export type CaseLane = 'red' | 'orange' | 'yellow' | 'green';

export type CaseStatus =
    | 'new'
    | 'accepted'
    | 'in_progress'
    | 'pending_verification'
    | 'closed';

export type CaseCategory =
    | 'physical_assault'
    | 'cyberbullying'
    | 'sensitive_media'
    | 'isolation'
    | 'witness'
    | 'self_harm'
    | 'other';

export interface UserPreferences {
    quick_report_label?: string;
    ai_nickname?: string;
    silent_vibrate?: boolean;
    notification_sound_off?: boolean;
    discreet_notifications?: boolean;
}

export interface PushSubscriptionInput {
    endpoint: string;
    keys: {
        p256dh: string;
        auth: string;
    };
}

export interface UserProfile {
    id: string;
    username?: string;
    name?: string;
    role: UserRole;
    school_id?: string;
    school_name?: string;
    anon_code?: string;
    friend_code?: string;
    prefs: UserPreferences;
    has_passcode?: boolean;
    status: UserStatus;
    created_at?: string;
}

export interface SetPasscodeRequest {
    current_passcode?: string;
    new_passcode: string;
}

export interface VerifyPasscodeResponse {
    valid: boolean;
}

export interface AdminManagedUser {
    id: string;
    username: string;
    name?: string;
    role: UserRole;
    school_id?: string;
    school_ids?: string[];
    status: UserStatus;
    created_at?: string;
}

export interface CreateAdminUserRequest {
    username: string;
    name?: string;
    password: string;
    role: AdminCreatableRole;
    school_id?: string;
    school_ids?: string[];
}

export interface AuthResponse {
    user: UserProfile;
    token: string;
}

export interface School {
    id: string;
    name: string;
    level: SchoolLevel | string;
    sla_orange_mins: number;
    sla_yellow_mins: number;
    created_at: string;
}

export interface InviteCode {
    code: string;
    school_id: string;
    max_uses: number;
    used_count: number;
    expires_at: string;
    created_at: string;
}

export interface CreateSchoolRequest {
    name: string;
    level: SchoolLevel;
    sla_orange_mins?: number;
    sla_yellow_mins?: number;
    invite_code?: string;
    max_uses?: number;
    expires_days?: number;
}

export interface CreateSchoolResponse {
    school: School;
    invite_code: InviteCode;
}

export interface UpdateSchoolRequest {
    name?: string;
    level?: SchoolLevel;
    sla_orange_mins?: number;
    sla_yellow_mins?: number;
}

export interface CreateInviteCodeRequest {
    code?: string;
    max_uses?: number;
    expires_days?: number;
}

export interface CaseItem {
    id: string;
    case_code: string;
    school_id: string;
    reporter_anon_code: string;
    is_witness: boolean;
    category: CaseCategory | string;
    imminent_danger: boolean;
    repeated: boolean;
    sleep_or_school_fear: boolean;
    lane: CaseLane;
    status: CaseStatus;
    assigned_to?: string;
    assigned_to_name?: string;
    escalated_to_school: boolean;
    description?: string;
    incident_location?: string;
    occurred_at?: string;
    sla_due_at?: string;
    resolution_note?: string;
    flagged_unreliable: boolean;
    created_at: string;
    updated_at: string;
    closed_at?: string;
}

export interface CaseMessage {
    id: string;
    case_id: string;
    sender_role: UserRole | string;
    body: string;
    created_at: string;
}

export interface CaseAttachment {
    id: string;
    case_id: string;
    sha256_hash: string;
    file_path?: string;
    mime_type?: string;
    metadata_note?: string;
    sensitive_under_18?: boolean;
    created_at: string;
}

export interface CaseDetail {
    case: CaseItem;
    messages: CaseMessage[];
    attachments: CaseAttachment[];
}

export interface ReopenCaseRequest {
    note?: string;
    imminent_danger?: boolean;
}

export interface CounselorCasePatch {
    status?: CaseStatus;
    lane?: CaseLane;
    lane_reason?: string;
    assigned_to?: string;
    resolution_note?: string;
    flagged_unreliable?: boolean;
    escalated_to_school?: boolean;
}

export type CaseSSEEventType =
    | 'red_case_created'
    | 'red_case_escalated'
    | 'case_message'
    | 'case_updated'
    | 'case_deleted'
    | 'resync';

export interface DeleteCaseResponse {
    status: string;
    case_id: string;
    case_code: string;
}

export interface CaseSSEEvent {
    type: CaseSSEEventType | string;
    case_id: string;
    case_code: string;
    school_id: string;
    lane: CaseLane;
    sender_role?: UserRole | string;
    created_at: string;
}

export interface HeatmapBucket {
    key: string;
    count: number;
}

export interface SchoolHeatmap {
    school_id: string;
    days: number;
    min_reporters: number;
    sufficient_sample: boolean;
    distinct_reporters: number;
    total_cases: number;
    by_location: HeatmapBucket[];
    by_time_bucket: HeatmapBucket[];
    by_category: HeatmapBucket[];
}

export interface DailyMoodStat {
    date: string;
    avg_mood: number;
    checkin_count: number;
}

export interface SchoolMoodSummary {
    school_id: string;
    days: number;
    min_students: number;
    sufficient_sample: boolean;
    unique_students?: number;
    daily: DailyMoodStat[];
}

export interface CounselorCaseFilter {
    school_id?: string;
    lane?: CaseLane | '';
    status?: CaseStatus | '';
    limit?: number;
    offset?: number;
    after_id?: string;
}

export const CASE_LANE_ORDER: readonly CaseLane[] = ['red', 'orange', 'yellow', 'green'];

const LANE_RANK: Record<CaseLane, number> = {
    red: 1,
    orange: 2,
    yellow: 3,
    green: 4,
};

export const CASE_LANE_LABELS: Record<CaseLane, string> = {
    red: 'Làn Đỏ',
    orange: 'Làn Cam',
    yellow: 'Làn Vàng',
    green: 'Làn Xanh',
};

export const CASE_LANE_SLA_HINTS: Record<CaseLane, string> = {
    red: 'Khẩn (15 phút)',
    orange: 'Trong ngày',
    yellow: 'Trong 24 giờ',
    green: 'Chỉ lưu',
};

export const CASE_STATUS_LABELS: Record<CaseStatus, string> = {
    new: 'Mới',
    accepted: 'Đã tiếp nhận',
    in_progress: 'Đang xử lý',
    pending_verification: 'Chờ xác minh',
    closed: 'Đã đóng',
};

export const CASE_CATEGORY_LABELS: Record<CaseCategory, string> = {
    physical_assault: 'Đe dọa / hành hung',
    cyberbullying: 'Bắt nạt trên mạng',
    sensitive_media: 'Ảnh / video nhạy cảm',
    isolation: 'Cô lập / tẩy chay',
    witness: 'Báo giúp bạn',
    self_harm: 'Nguy cơ tự hại',
    other: 'Sự việc khác',
};

export const USER_ROLE_LABELS: Record<UserRole, string> = {
    student: 'Học sinh',
    counselor: 'Tư vấn viên',
    school_staff: 'Nhà trường',
    admin: 'Quản trị viên',
};

export const SCHOOL_LEVEL_LABELS: Record<SchoolLevel, string> = {
    thcs: 'THCS',
    thpt: 'THPT',
};

export const HEATMAP_TIME_BUCKET_LABELS: Record<string, string> = {
    '06-12': 'Sáng (06:00–12:00)',
    '12-18': 'Chiều (12:00–18:00)',
    '18-22': 'Tối (18:00–22:00)',
    '22-06': 'Đêm (22:00–06:00)',
    unknown: 'Chưa rõ giờ',
};

export const ALLOWED_CASE_TRANSITIONS: Record<CaseStatus, readonly CaseStatus[]> = {
    new: ['accepted', 'in_progress', 'closed'],
    accepted: ['in_progress', 'pending_verification', 'closed'],
    in_progress: ['pending_verification', 'closed'],
    pending_verification: ['in_progress', 'closed'],
    closed: [],
};

export type SLAState = 'none' | 'normal' | 'warning' | 'overdue' | 'closed';

export interface SLARemainingInfo {
    label: string;
    state: SLAState;
}

export function formatSchoolLevel(level: string): string {
    if (level in SCHOOL_LEVEL_LABELS) {
        return SCHOOL_LEVEL_LABELS[level as SchoolLevel];
    }
    return level.toUpperCase();
}

export function formatSchoolDisplay(school: School): string {
    const levelLabel = formatSchoolLevel(school.level);
    return levelLabel ? `${school.name} (${levelLabel})` : school.name;
}

export function resolveSchoolName(
    schoolId: string | undefined,
    schools: readonly School[] | ReadonlyMap<string, School>,
    user?: UserProfile | null,
): string | undefined {
    if (!schoolId) {
        return undefined;
    }
    const found =
        schools instanceof Map
            ? schools.get(schoolId)
            : (schools as readonly School[]).find((item) => item.id === schoolId);
    if (found?.name) {
        return found.name;
    }
    if (user && schoolId === user.school_id) {
        const trimmedName = user.school_name?.trim();
        if (trimmedName) {
            return trimmedName;
        }
    }
    return undefined;
}

export function getCaseCategoryLabel(category: string): string {
    if (category in CASE_CATEGORY_LABELS) {
        return CASE_CATEGORY_LABELS[category as CaseCategory];
    }
    return category || 'Không xác định';
}

export function getUserRoleLabel(role: string): string {
    if (role in USER_ROLE_LABELS) {
        return USER_ROLE_LABELS[role as UserRole];
    }
    return role;
}

export function isWebResponderRole(role: UserRole): role is 'counselor' | 'school_staff' {
    return role === 'counselor' || role === 'school_staff';
}

export function isWebPortalRole(role: UserRole): role is 'counselor' | 'school_staff' | 'admin' {
    return role === 'counselor' || role === 'school_staff' || role === 'admin';
}

function compareTimestampsAsc(left?: string, right?: string): number {
    const leftTrimmed = left?.trim() ?? '';
    const rightTrimmed = right?.trim() ?? '';
    const leftMs = leftTrimmed ? Date.parse(leftTrimmed) : Number.NaN;
    const rightMs = rightTrimmed ? Date.parse(rightTrimmed) : Number.NaN;
    const leftValid = !Number.isNaN(leftMs);
    const rightValid = !Number.isNaN(rightMs);

    if (leftValid && rightValid) {
        return leftMs - rightMs;
    }
    if (leftValid !== rightValid) {
        return leftValid ? -1 : 1;
    }
    return leftTrimmed.localeCompare(rightTrimmed);
}

interface CaseSortKey {
    item: CaseItem;
    closedRank: number;
    laneRank: number;
    hasSLA: boolean;
    slaTrimmed: string;
    slaMs: number;
    createdTrimmed: string;
    createdMs: number;
}

function compareParsedTimestampsAsc(
    leftTrimmed: string,
    leftMs: number,
    rightTrimmed: string,
    rightMs: number,
): number {
    const leftValid = !Number.isNaN(leftMs);
    const rightValid = !Number.isNaN(rightMs);

    if (leftValid && rightValid) {
        return leftMs - rightMs;
    }
    if (leftValid !== rightValid) {
        return leftValid ? -1 : 1;
    }
    return leftTrimmed.localeCompare(rightTrimmed);
}

export function sortCasesByPriority(items: readonly CaseItem[]): CaseItem[] {
    if (items.length <= 1) {
        return items.slice();
    }

    const keyed: CaseSortKey[] = items.map((item) => {
        const slaTrimmed = item.sla_due_at?.trim() ?? '';
        const createdTrimmed = item.created_at?.trim() ?? '';
        return {
            item,
            closedRank: item.status === 'closed' ? 1 : 0,
            laneRank: LANE_RANK[item.lane] ?? 99,
            hasSLA: slaTrimmed !== '',
            slaTrimmed,
            slaMs: slaTrimmed ? Date.parse(slaTrimmed) : Number.NaN,
            createdTrimmed,
            createdMs: createdTrimmed ? Date.parse(createdTrimmed) : Number.NaN,
        };
    });

    keyed.sort((left, right) => {
        if (left.closedRank !== right.closedRank) {
            return left.closedRank - right.closedRank;
        }
        if (left.laneRank !== right.laneRank) {
            return left.laneRank - right.laneRank;
        }
        if (left.hasSLA !== right.hasSLA) {
            return left.hasSLA ? -1 : 1;
        }
        if (left.hasSLA && right.hasSLA) {
            const slaDiff = compareParsedTimestampsAsc(
                left.slaTrimmed,
                left.slaMs,
                right.slaTrimmed,
                right.slaMs,
            );
            if (slaDiff !== 0) {
                return slaDiff;
            }
        }
        const createdDiff = compareParsedTimestampsAsc(
            left.createdTrimmed,
            left.createdMs,
            right.createdTrimmed,
            right.createdMs,
        );
        if (createdDiff !== 0) {
            return createdDiff;
        }
        return left.item.id.localeCompare(right.item.id);
    });

    return keyed.map((entry) => entry.item);
}

export function compareCasesByPriority(left: CaseItem, right: CaseItem): number {
    const leftClosed = left.status === 'closed' ? 1 : 0;
    const rightClosed = right.status === 'closed' ? 1 : 0;
    if (leftClosed !== rightClosed) {
        return leftClosed - rightClosed;
    }

    const rankDiff = (LANE_RANK[left.lane] ?? 99) - (LANE_RANK[right.lane] ?? 99);
    if (rankDiff !== 0) {
        return rankDiff;
    }

    const leftHasSLA = Boolean(left.sla_due_at && left.sla_due_at.trim() !== '');
    const rightHasSLA = Boolean(right.sla_due_at && right.sla_due_at.trim() !== '');
    if (leftHasSLA !== rightHasSLA) {
        return leftHasSLA ? -1 : 1;
    }

    if (leftHasSLA && rightHasSLA) {
        const slaDiff = compareTimestampsAsc(left.sla_due_at, right.sla_due_at);
        if (slaDiff !== 0) {
            return slaDiff;
        }
    }

    const createdDiff = compareTimestampsAsc(left.created_at, right.created_at);
    if (createdDiff !== 0) {
        return createdDiff;
    }

    return left.id.localeCompare(right.id);
}

function formatDurationMinutesVI(totalMinutes: number): string {
    const absMins = Math.max(1, Math.round(Math.abs(totalMinutes)));
    if (absMins < 60) {
        return `${absMins} phút`;
    }
    const hours = Math.floor(absMins / 60);
    const mins = absMins % 60;
    if (hours >= 24) {
        const days = Math.floor(hours / 24);
        const remHours = hours % 24;
        return remHours > 0 ? `${days} ngày ${remHours} giờ` : `${days} ngày`;
    }
    return mins > 0 ? `${hours} giờ ${mins} phút` : `${hours} giờ`;
}

export function formatSLARemainingFromMs(
    dueMs: number,
    slaDueAt: string | undefined,
    status: CaseStatus,
    nowMs: number = Date.now(),
): SLARemainingInfo {
    if (status === 'closed') {
        return { label: 'Đã đóng', state: 'closed' };
    }
    if (!slaDueAt || slaDueAt.trim() === '') {
        return { label: 'Chỉ lưu', state: 'none' };
    }
    if (Number.isNaN(dueMs)) {
        return { label: slaDueAt, state: 'none' };
    }

    const diffMinutes = (dueMs - nowMs) / 60_000;
    if (diffMinutes < 0) {
        return {
            label: `Quá hạn ${formatDurationMinutesVI(diffMinutes)}`,
            state: 'overdue',
        };
    }
    if (diffMinutes <= 30) {
        return {
            label: `Còn ${formatDurationMinutesVI(diffMinutes)}`,
            state: 'warning',
        };
    }
    return {
        label: `Còn ${formatDurationMinutesVI(diffMinutes)}`,
        state: 'normal',
    };
}

export function formatSLARemaining(
    slaDueAt: string | undefined,
    status: CaseStatus,
    nowMs: number = Date.now(),
): SLARemainingInfo {
    if (status === 'closed') {
        return { label: 'Đã đóng', state: 'closed' };
    }
    if (!slaDueAt || slaDueAt.trim() === '') {
        return { label: 'Chỉ lưu', state: 'none' };
    }
    return formatSLARemainingFromMs(Date.parse(slaDueAt), slaDueAt, status, nowMs);
}

const FORMAT_CACHE_LIMIT = 512;
const dateTimeVICache = new Map<string, string>();
const shortDateVICache = new Map<string, string>();

function setBoundedCache(cache: Map<string, string>, key: string, value: string): string {
    if (cache.size >= FORMAT_CACHE_LIMIT) {
        const oldestKey = cache.keys().next().value;
        if (oldestKey !== undefined) {
            cache.delete(oldestKey);
        }
    }
    cache.set(key, value);
    return value;
}

const viDateTimeFormatter = new Intl.DateTimeFormat('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
});

const viShortDateFormatter = new Intl.DateTimeFormat('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
});

export function formatDateTimeVI(isoString: string | undefined): string {
    if (!isoString || isoString.trim() === '') {
        return '—';
    }
    const cached = dateTimeVICache.get(isoString);
    if (cached !== undefined) {
        return cached;
    }
    const parsed = Date.parse(isoString);
    if (Number.isNaN(parsed)) {
        return isoString;
    }
    return setBoundedCache(dateTimeVICache, isoString, viDateTimeFormatter.format(parsed));
}

const DATE_ONLY_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

export function formatShortDateVI(isoString: string | undefined): string {
    if (!isoString) {
        return '—';
    }
    const trimmed = isoString.trim();
    if (trimmed === '') {
        return '—';
    }
    const dateOnlyMatch = DATE_ONLY_PATTERN.exec(trimmed);
    if (dateOnlyMatch) {
        const [, year, month, day] = dateOnlyMatch;
        return `${day}/${month}/${year}`;
    }
    const cached = shortDateVICache.get(trimmed);
    if (cached !== undefined) {
        return cached;
    }
    const parsed = Date.parse(trimmed);
    if (Number.isNaN(parsed)) {
        return isoString;
    }
    return setBoundedCache(shortDateVICache, trimmed, viShortDateFormatter.format(parsed));
}

export function areCaseItemsEqual(left: CaseItem, right: CaseItem): boolean {
    if (left === right) {
        return true;
    }
    return (
        left.id === right.id &&
        left.case_code === right.case_code &&
        left.school_id === right.school_id &&
        left.reporter_anon_code === right.reporter_anon_code &&
        left.is_witness === right.is_witness &&
        left.category === right.category &&
        left.imminent_danger === right.imminent_danger &&
        left.repeated === right.repeated &&
        left.sleep_or_school_fear === right.sleep_or_school_fear &&
        left.lane === right.lane &&
        left.status === right.status &&
        left.assigned_to === right.assigned_to &&
        left.assigned_to_name === right.assigned_to_name &&
        left.escalated_to_school === right.escalated_to_school &&
        left.description === right.description &&
        left.incident_location === right.incident_location &&
        left.occurred_at === right.occurred_at &&
        left.sla_due_at === right.sla_due_at &&
        left.resolution_note === right.resolution_note &&
        left.flagged_unreliable === right.flagged_unreliable &&
        left.created_at === right.created_at &&
        left.updated_at === right.updated_at &&
        left.closed_at === right.closed_at
    );
}

export function areCaseListsEqual(left: readonly CaseItem[], right: readonly CaseItem[]): boolean {
    if (left === right) {
        return true;
    }
    if (left.length !== right.length) {
        return false;
    }
    for (let index = 0; index < left.length; index += 1) {
        if (!areCaseItemsEqual(left[index], right[index])) {
            return false;
        }
    }
    return true;
}

export function areCaseDetailsEqual(left: CaseDetail | null, right: CaseDetail): boolean {
    if (left === right) {
        return true;
    }
    if (!left || !areCaseItemsEqual(left.case, right.case)) {
        return false;
    }
    if (left.messages.length !== right.messages.length || left.attachments.length !== right.attachments.length) {
        return false;
    }
    for (let index = 0; index < left.messages.length; index += 1) {
        const leftMessage = left.messages[index];
        const rightMessage = right.messages[index];
        if (
            leftMessage.id !== rightMessage.id ||
            leftMessage.sender_role !== rightMessage.sender_role ||
            leftMessage.body !== rightMessage.body ||
            leftMessage.created_at !== rightMessage.created_at
        ) {
            return false;
        }
    }
    for (let index = 0; index < left.attachments.length; index += 1) {
        const leftAttachment = left.attachments[index];
        const rightAttachment = right.attachments[index];
        if (
            leftAttachment.id !== rightAttachment.id ||
            leftAttachment.sha256_hash !== rightAttachment.sha256_hash ||
            leftAttachment.file_path !== rightAttachment.file_path ||
            leftAttachment.mime_type !== rightAttachment.mime_type ||
            leftAttachment.metadata_note !== rightAttachment.metadata_note ||
            leftAttachment.sensitive_under_18 !== rightAttachment.sensitive_under_18 ||
            leftAttachment.created_at !== rightAttachment.created_at
        ) {
            return false;
        }
    }
    return true;
}

export interface RegisterStudentRequest {
    invite_code: string;
    username: string;
    password: string;
    name?: string;
}

export interface CreateCaseRequest {
    is_witness: boolean;
    category: CaseCategory;
    imminent_danger: boolean;
    repeated: boolean;
    sleep_or_school_fear: boolean;
    save_only: boolean;
    description?: string;
    incident_location?: string;
    occurred_at?: string;
}

export interface AttachmentMetadataRequest {
    mime_type: string;
    metadata_note: string;
    sha256_hash: string;
    sensitive_under_18: boolean;
}

export interface MoodCheckinRequest {
    mood_level: number;
    context_tag?: string;
    note?: string;
}

export interface MoodCheckin {
    id: string;
    user_id: string;
    school_id?: string;
    mood_level: number;
    context_tag?: string;
    note?: string;
    created_at: string;
}

export interface MoodCheckinResult {
    checkin: MoodCheckin;
    suggest_support: boolean;
}

export interface WHO5Request {
    q1: number;
    q2: number;
    q3: number;
    q4: number;
    q5: number;
}

export interface WHO5Assessment extends WHO5Request {
    id: string;
    user_id: string;
    total_score: number;
    created_at: string;
}

export interface WHO5Result {
    assessment: WHO5Assessment;
    suggest_counselor: boolean;
    guidance_note: string;
}

export interface AITurnRequest {
    session_id?: string;
    turn_id?: string;
    message: string;
    flow?: string;
    ai_nickname?: string;
}

export interface AITurnResponse {
    session_id: string;
    reply: string;
    level: string;
    flow: string;
    turn: number;
    max_turns: number;
    turn_limit_reached: boolean;
    suggest_counselor: boolean;
    create_red_case: boolean;
    hotline?: string;
    blocked_by?: string;
}

export type FriendRelation =
    | 'none'
    | 'self'
    | 'outgoing_pending'
    | 'incoming_pending'
    | 'friends';

export interface FriendLookupResult {
    friend_code: string;
    display_name: string;
    relation: FriendRelation;
    friendship_id?: string;
}

export type FriendStatus = 'pending' | 'accepted';

export type FriendDirection = 'incoming' | 'outgoing';

export interface FriendEntry {
    friendship_id: string;
    friend_code: string;
    display_name: string;
    status: FriendStatus;
    direction?: FriendDirection;
    last_message_body?: string;
    last_message_at?: string;
    last_message_recalled?: boolean;
    created_at: string;
    updated_at: string;
}

export const FRIEND_REACTION_EMOJIS = ['👍', '❤️', '😂', '😮', '😢', '🙏'] as const;

export interface FriendMessageReaction {
    emoji: string;
    count: number;
    reacted_by_me: boolean;
}

export interface FriendMessageReply {
    message_id: string;
    sender_name: string;
    body: string;
    recalled?: boolean;
}

export interface FriendMessage {
    id: string;
    friendship_id: string;
    is_mine: boolean;
    sender_name: string;
    body: string;
    created_at: string;
    recalled?: boolean;
    recalled_at?: string;
    reactions?: FriendMessageReaction[];
    reply_to?: FriendMessageReply;
}

export interface FriendMessageReactionResult {
    friendship_id: string;
    message_id: string;
    my_reaction?: string;
    reactions: FriendMessageReaction[];
}

export interface FriendMessagesResponse {
    friendship: FriendEntry;
    messages: FriendMessage[];
    has_more?: boolean;
}

export type FriendSSEEvent =
    | {
        type: 'friend_message';
        friendship_id: string;
        message: FriendMessage;
        created_at: string;
    }
    | {
        type: 'friend_reaction';
        friendship_id: string;
        message_id: string;
        reactions: FriendMessageReaction[];
        created_at: string;
    }
    | {
        type: 'friend_message_recalled';
        friendship_id: string;
        message_id: string;
        message?: FriendMessage;
        is_latest_message?: boolean;
        recalled_at?: string;
        created_at: string;
    }
    | {
        type: 'friend_typing';
        friendship_id: string;
        is_typing: boolean;
        expires_in_ms?: number;
        created_at: string;
    }
    | {
        type: 'friendship_updated';
        action: 'requested' | 'accepted' | 'removed';
        friendship_id: string;
        friendship?: FriendEntry;
        created_at: string;
    }
    | {
        type: 'resync';
        created_at: string;
    };
