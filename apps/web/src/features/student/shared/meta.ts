import {
    BadgeCheck,
    CircleAlert,
    CircleCheck,
    Ellipsis,
    Eye,
    EyeOff,
    Hand,
    HeartCrack,
    Hourglass,
    Inbox,
    MessageSquareWarning,
    OctagonAlert,
    ShieldCheck,
    TriangleAlert,
    UserCheck,
    UserX,
    type LucideIcon,
} from 'lucide-react';
import type {
    AITurnResponse,
    CaseCategory,
    CaseItem,
    CaseLane,
    CaseStatus,
    UserPreferences,
} from '../../../shared/types/api';

export type Tone = 'red' | 'orange' | 'yellow' | 'green' | 'blue' | 'neutral';

export interface VisualMeta {
    label: string;
    icon: LucideIcon;
    tone: Tone;
}

export const LANE_META: Record<CaseLane, VisualMeta & { sla: string }> = {
    red: { label: 'Khẩn cấp', icon: OctagonAlert, tone: 'red', sla: 'Xử lý ngay · Gọi 111' },
    orange: { label: 'Ưu tiên cao', icon: TriangleAlert, tone: 'orange', sla: 'Trong 2–4 giờ' },
    yellow: { label: 'Theo dõi', icon: CircleAlert, tone: 'yellow', sla: 'Trong 24 giờ' },
    green: { label: 'Đã lưu', icon: ShieldCheck, tone: 'green', sla: 'Chỉ lưu hồ sơ' },
};

const STATUS_META: Record<CaseStatus, VisualMeta & { step: number }> = {
    new: { label: 'Mới gửi', icon: Inbox, tone: 'blue', step: 1 },
    accepted: { label: 'Đã tiếp nhận', icon: UserCheck, tone: 'blue', step: 2 },
    in_progress: { label: 'Đang xử lý', icon: Hourglass, tone: 'orange', step: 3 },
    pending_verification: { label: 'Chờ xác minh', icon: CircleAlert, tone: 'yellow', step: 3 },
    closed: { label: 'Đã đóng', icon: BadgeCheck, tone: 'green', step: 4 },
};

export const CASE_PROGRESS_STEPS = ['Đã gửi', 'Tiếp nhận', 'Xử lý', 'Hoàn tất'] as const;

export const CATEGORY_META: Record<CaseCategory, VisualMeta & { hint: string }> = {
    physical_assault: {
        label: 'Bạo lực thể chất',
        hint: 'Bị đánh, đe dọa, hẹn đánh',
        icon: Hand,
        tone: 'orange',
    },
    cyberbullying: {
        label: 'Bắt nạt trên mạng',
        hint: 'Nói xấu, bêu xấu trong nhóm chat',
        icon: MessageSquareWarning,
        tone: 'yellow',
    },
    sensitive_media: {
        label: 'Ảnh, clip nhạy cảm',
        hint: 'Phát tán hoặc dọa phát tán ảnh, clip',
        icon: EyeOff,
        tone: 'red',
    },
    isolation: {
        label: 'Cô lập, tẩy chay',
        hint: 'Bị bỏ rơi, không ai chơi cùng',
        icon: UserX,
        tone: 'yellow',
    },
    witness: {
        label: 'Chứng kiến',
        hint: 'Thấy bạn bị bắt nạt',
        icon: Eye,
        tone: 'blue',
    },
    self_harm: {
        label: 'Tự làm hại',
        hint: 'Có ý nghĩ tự làm đau',
        icon: HeartCrack,
        tone: 'red',
    },
    other: { label: 'Khác', hint: 'Sự việc khác', icon: Ellipsis, tone: 'neutral' },
};

export const CATEGORY_ORDER: readonly CaseCategory[] = [
    'physical_assault',
    'cyberbullying',
    'sensitive_media',
    'isolation',
    'witness',
    'self_harm',
    'other',
];

export function laneMeta(lane: string) {
    return (
        LANE_META[lane as CaseLane] ?? {
            label: 'Chưa phân loại',
            icon: CircleCheck,
            tone: 'neutral' as Tone,
            sla: '',
        }
    );
}

export function statusMeta(status: string) {
    return (
        STATUS_META[status as CaseStatus] ?? {
            label: status,
            icon: CircleCheck,
            tone: 'neutral' as Tone,
            step: 1,
        }
    );
}

export function categoryMeta(category: string) {
    return CATEGORY_META[category as CaseCategory] ?? CATEGORY_META.other;
}

interface TriageAnswers {
    category: CaseCategory;
    isWitness: boolean;
    imminentDanger: boolean;
    repeated: boolean;
    sleepOrSchoolFear: boolean;
    saveOnly: boolean;
    hasSensitiveUnder18Attachment?: boolean;
}

export function predictLane(answers: TriageAnswers): CaseLane {
    const { category } = answers;
    if (
        answers.imminentDanger ||
        category === 'self_harm' ||
        category === 'sensitive_media' ||
        answers.hasSensitiveUnder18Attachment
    ) {
        return 'red';
    }
    if (category === 'physical_assault' || (answers.repeated && answers.sleepOrSchoolFear)) {
        return 'orange';
    }
    if (answers.saveOnly) {
        return 'green';
    }
    if (
        answers.repeated ||
        answers.sleepOrSchoolFear ||
        answers.isWitness ||
        category === 'cyberbullying' ||
        category === 'isolation' ||
        category === 'witness'
    ) {
        return 'yellow';
    }
    return 'green';
}

export interface ReportLaunch {
    initialCategory?: CaseCategory;
    isWitness: boolean;
    imminentDanger: boolean;
    description: string;
}

export const DEFAULT_QUICK_REPORT_LABEL = 'Nói ra ngay';

export function quickReportLabel(prefs?: UserPreferences): string {
    return prefs?.quick_report_label?.trim() || DEFAULT_QUICK_REPORT_LABEL;
}

export const AI_COMPANION_THREAD_ID = '__ai_companion__';

export interface WHO5ChatHandoff {
    assessmentId: string;
    openerMessage: string;
}

export type CompanionRetryAction = 'same_turn' | 'fresh_turn_id' | 'new_session_and_turn_id';

export interface CompanionMessage {
    id: string;
    role: 'user' | 'assistant';
    text: string;
    createdAt: string;
}

export interface CompanionFailedSendAttempt {
    message: CompanionMessage;
    flow: string;
    turnId: string;
    who5AssessmentId?: string;
    retryAction: CompanionRetryAction;
    error: string;
}

export interface CompanionSessionSnapshot {
    sessionId: string | null;
    messages: CompanionMessage[];
    latestResponse: AITurnResponse | null;
    failedSendAttempt: CompanionFailedSendAttempt | null;
    draft: string;
    draftFlowId: string | null;
}

export const EMPTY_COMPANION_SESSION: CompanionSessionSnapshot = {
    sessionId: null,
    messages: [],
    latestResponse: null,
    failedSendAttempt: null,
    draft: '',
    draftFlowId: null,
};

export function aiNickname(prefs?: UserPreferences): string {
    return prefs?.ai_nickname?.trim() || 'Bạn đồng hành';
}

export function isCaseOpen(item: CaseItem): boolean {
    return item.status !== 'closed';
}

const FORMAT_CACHE_LIMIT = 512;
const shortDateTimeCache = new Map<string, string>();
const timeOnlyCache = new Map<string, string>();
const parsedEpochCache = new Map<string, number>();

function cacheFormattedValue<Value>(cache: Map<string, Value>, key: string, value: Value): Value {
    if (cache.size >= FORMAT_CACHE_LIMIT) {
        const oldestKey = cache.keys().next().value;
        if (oldestKey !== undefined) cache.delete(oldestKey);
    }
    cache.set(key, value);
    return value;
}

function parseIsoEpochCached(iso: string): number {
    const cached = parsedEpochCache.get(iso);
    if (cached !== undefined) return cached;
    return cacheFormattedValue(parsedEpochCache, iso, Date.parse(iso));
}

const shortDateTimeFormatter = new Intl.DateTimeFormat('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
});

const timeOnlyFormatter = new Intl.DateTimeFormat('vi-VN', { hour: '2-digit', minute: '2-digit' });

export function formatShortDateTime(iso?: string): string {
    if (!iso) return '';
    const cached = shortDateTimeCache.get(iso);
    if (cached !== undefined) return cached;
    const parsed = Date.parse(iso);
    return Number.isNaN(parsed)
        ? iso
        : cacheFormattedValue(shortDateTimeCache, iso, shortDateTimeFormatter.format(parsed));
}

export function formatTime(iso?: string): string {
    if (!iso) return '';
    const cached = timeOnlyCache.get(iso);
    if (cached !== undefined) return cached;
    const parsed = Date.parse(iso);
    return Number.isNaN(parsed) ? '' : cacheFormattedValue(timeOnlyCache, iso, timeOnlyFormatter.format(parsed));
}

export function formatRelative(iso: string | undefined, now: number = Date.now()): string {
    if (!iso) return '';
    const parsed = parseIsoEpochCached(iso);
    if (Number.isNaN(parsed)) return iso;
    const minutes = Math.round((now - parsed) / 60000);
    if (minutes < 1) return 'vừa xong';
    if (minutes < 60) return `${minutes} phút trước`;
    const hours = Math.round(minutes / 60);
    if (hours < 24) return `${hours} giờ trước`;
    const days = Math.round(hours / 24);
    if (days < 7) return `${days} ngày trước`;
    return formatShortDateTime(iso);
}

export function toVietnamRFC3339(date: Date): string {
    const shifted = new Date(date.getTime() + 7 * 60 * 60 * 1000);
    return `${shifted.toISOString().slice(0, 19)}+07:00`;
}

export function capUnicodeScalars(text: string, maxCount: number): string {
    if (text.length <= maxCount) return text;
    const scalars = Array.from(text);
    return scalars.length > maxCount ? scalars.slice(0, maxCount).join('') : text;
}
