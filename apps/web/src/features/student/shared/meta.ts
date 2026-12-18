import {
    BadgeCheck,
    CircleAlert,
    CircleCheck,
    Cloud,
    CloudLightning,
    CloudRain,
    CloudSun,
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
    Sun,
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

export const STATUS_META: Record<CaseStatus, VisualMeta & { step: number }> = {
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

export const MOOD_META: Record<number, VisualMeta> = {
    1: { label: 'Rất tệ', icon: CloudLightning, tone: 'red' },
    2: { label: 'Không vui', icon: CloudRain, tone: 'orange' },
    3: { label: 'Bình thường', icon: Cloud, tone: 'yellow' },
    4: { label: 'Khá ổn', icon: CloudSun, tone: 'blue' },
    5: { label: 'Vui vẻ', icon: Sun, tone: 'green' },
};

export const MOOD_LEVELS = [1, 2, 3, 4, 5] as const;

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

export interface TriageAnswers {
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

const shortDateTime = new Intl.DateTimeFormat('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
});

const timeOnly = new Intl.DateTimeFormat('vi-VN', { hour: '2-digit', minute: '2-digit' });

export function formatShortDateTime(iso?: string): string {
    if (!iso) return '';
    const cached = shortDateTimeCache.get(iso);
    if (cached !== undefined) return cached;
    const parsed = Date.parse(iso);
    return Number.isNaN(parsed)
        ? iso
        : cacheFormattedValue(shortDateTimeCache, iso, shortDateTime.format(parsed));
}

export function formatTime(iso?: string): string {
    if (!iso) return '';
    const cached = timeOnlyCache.get(iso);
    if (cached !== undefined) return cached;
    const parsed = Date.parse(iso);
    return Number.isNaN(parsed) ? '' : cacheFormattedValue(timeOnlyCache, iso, timeOnly.format(parsed));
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

async function readBlobBytes(blob: Blob): Promise<Uint8Array<ArrayBuffer>> {
    const buffer =
        typeof blob.arrayBuffer === 'function'
            ? await blob.arrayBuffer()
            : await new Promise<ArrayBuffer>((resolve, reject) => {
                  const reader = new FileReader();
                  reader.onload = () => resolve(reader.result as ArrayBuffer);
                  reader.onerror = () => reject(reader.error ?? new Error('Không đọc được tệp.'));
                  reader.readAsArrayBuffer(blob);
              });
    if (buffer instanceof ArrayBuffer) {
        return new Uint8Array(buffer);
    }
    const view = new Uint8Array(buffer);
    const copy = new Uint8Array(new ArrayBuffer(view.byteLength));
    copy.set(view);
    return copy;
}

export const SAFE_IMAGE_MIME_TYPES: ReadonlySet<string> = new Set([
    'image/jpeg',
    'image/png',
    'image/webp',
    'image/gif',
    'image/heic',
    'image/heif',
]);

export const SAFE_VIDEO_MIME_TYPES: ReadonlySet<string> = new Set([
    'video/mp4',
    'video/quicktime',
    'video/webm',
    'video/x-m4v',
]);

const EXTENSION_TO_SAFE_MIME: Readonly<Record<string, string>> = {
    '.jpg': 'image/jpeg',
    '.jpeg': 'image/jpeg',
    '.png': 'image/png',
    '.webp': 'image/webp',
    '.gif': 'image/gif',
    '.heic': 'image/heic',
    '.heif': 'image/heif',
    '.mp4': 'video/mp4',
    '.mov': 'video/quicktime',
    '.webm': 'video/webm',
    '.m4v': 'video/x-m4v',
};

const MIME_TYPE_ALIASES: Readonly<Record<string, string>> = {
    'image/jpg': 'image/jpeg',
    'image/apng': 'image/png',
    'image/heic-sequence': 'image/heic',
    'image/heif-sequence': 'image/heif',
};

export function resolveSafeMediaMimeType(file: Pick<File, 'type' | 'name'>): string {
    const rawType = file.type.split(';', 1)[0].trim().toLowerCase();
    if (rawType) {
        return MIME_TYPE_ALIASES[rawType] ?? rawType;
    }
    const lowerName = file.name.trim().toLowerCase();
    const dotIndex = lowerName.lastIndexOf('.');
    if (dotIndex === -1) {
        return '';
    }
    return EXTENSION_TO_SAFE_MIME[lowerName.slice(dotIndex)] ?? '';
}

export const SAFE_MEDIA_ACCEPT = [...SAFE_IMAGE_MIME_TYPES, ...SAFE_VIDEO_MIME_TYPES].join(',');

export const MAX_SENSITIVE_HASH_BYTES = 100 * 1024 * 1024;
export const SENSITIVE_FILE_TOO_LARGE_MESSAGE =
    'Tệp quá lớn để tạo mã SHA-256 trên trình duyệt (tối đa 100 MB).';

const SHA256_K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

const SHA256_CHUNK_BYTES = 2 * 1024 * 1024;

function rotateRight(value: number, bits: number): number {
    return (value >>> bits) | (value << (32 - bits));
}

class Sha256Hasher {
    private h0 = 0x6a09e667;
    private h1 = 0xbb67ae85;
    private h2 = 0x3c6ef372;
    private h3 = 0xa54ff53a;
    private h4 = 0x510e527f;
    private h5 = 0x9b05688c;
    private h6 = 0x1f83d9ab;
    private h7 = 0x5be0cd19;
    private readonly block = new Uint8Array(64);
    private readonly blockView = new DataView(this.block.buffer);
    private readonly schedule = new Uint32Array(64);
    private blockOffset = 0;
    private totalBytes = 0;

    private compress(data: Uint8Array, offset: number): void {
        const schedule = this.schedule;
        for (let index = 0; index < 16; index += 1) {
            const pos = offset + index * 4;
            schedule[index] =
                ((data[pos] << 24) |
                    (data[pos + 1] << 16) |
                    (data[pos + 2] << 8) |
                    data[pos + 3]) >>>
                0;
        }
        for (let index = 16; index < 64; index += 1) {
            const wordA = schedule[index - 15];
            const wordB = schedule[index - 2];
            const sigma0 = rotateRight(wordA, 7) ^ rotateRight(wordA, 18) ^ (wordA >>> 3);
            const sigma1 = rotateRight(wordB, 17) ^ rotateRight(wordB, 19) ^ (wordB >>> 10);
            schedule[index] = (schedule[index - 16] + sigma0 + schedule[index - 7] + sigma1) >>> 0;
        }

        let regA = this.h0;
        let regB = this.h1;
        let regC = this.h2;
        let regD = this.h3;
        let regE = this.h4;
        let regF = this.h5;
        let regG = this.h6;
        let regH = this.h7;

        for (let index = 0; index < 64; index += 1) {
            const sum1 = rotateRight(regE, 6) ^ rotateRight(regE, 11) ^ rotateRight(regE, 25);
            const choice = (regE & regF) ^ (~regE & regG);
            const temp1 = (regH + sum1 + choice + SHA256_K[index] + schedule[index]) >>> 0;
            const sum0 = rotateRight(regA, 2) ^ rotateRight(regA, 13) ^ rotateRight(regA, 22);
            const majority = (regA & regB) ^ (regA & regC) ^ (regB & regC);
            const temp2 = (sum0 + majority) >>> 0;

            regH = regG;
            regG = regF;
            regF = regE;
            regE = (regD + temp1) >>> 0;
            regD = regC;
            regC = regB;
            regB = regA;
            regA = (temp1 + temp2) >>> 0;
        }

        this.h0 = (this.h0 + regA) >>> 0;
        this.h1 = (this.h1 + regB) >>> 0;
        this.h2 = (this.h2 + regC) >>> 0;
        this.h3 = (this.h3 + regD) >>> 0;
        this.h4 = (this.h4 + regE) >>> 0;
        this.h5 = (this.h5 + regF) >>> 0;
        this.h6 = (this.h6 + regG) >>> 0;
        this.h7 = (this.h7 + regH) >>> 0;
    }

    update(chunk: Uint8Array): void {
        if (chunk.length === 0) {
            return;
        }
        this.totalBytes += chunk.length;
        let cursor = 0;

        if (this.blockOffset > 0) {
            const needed = 64 - this.blockOffset;
            if (chunk.length < needed) {
                this.block.set(chunk, this.blockOffset);
                this.blockOffset += chunk.length;
                return;
            }
            this.block.set(chunk.subarray(0, needed), this.blockOffset);
            this.compress(this.block, 0);
            this.blockOffset = 0;
            cursor = needed;
        }

        while (cursor + 64 <= chunk.length) {
            this.compress(chunk, cursor);
            cursor += 64;
        }

        if (cursor < chunk.length) {
            const remaining = chunk.subarray(cursor);
            this.block.set(remaining, 0);
            this.blockOffset = remaining.length;
        }
    }

    digest(): string {
        this.block[this.blockOffset] = 0x80;
        this.blockOffset += 1;

        if (this.blockOffset > 56) {
            this.block.fill(0, this.blockOffset, 64);
            this.compress(this.block, 0);
            this.blockOffset = 0;
        }

        this.block.fill(0, this.blockOffset, 56);
        const highBits = Math.floor(this.totalBytes / 0x20000000);
        const lowBits = (this.totalBytes << 3) >>> 0;
        this.blockView.setUint32(56, highBits, false);
        this.blockView.setUint32(60, lowBits, false);
        this.compress(this.block, 0);

        return [this.h0, this.h1, this.h2, this.h3, this.h4, this.h5, this.h6, this.h7]
            .map((word) => word.toString(16).padStart(8, '0'))
            .join('');
    }
}

function sha256BytesFallback(bytes: Uint8Array): string {
    const hasher = new Sha256Hasher();
    hasher.update(bytes);
    return hasher.digest();
}

async function sha256BlobFallback(blob: Blob): Promise<string> {
    if (typeof blob.slice !== 'function' || blob.size <= SHA256_CHUNK_BYTES) {
        return sha256BytesFallback(await readBlobBytes(blob));
    }
    const hasher = new Sha256Hasher();
    for (let offset = 0; offset < blob.size; offset += SHA256_CHUNK_BYTES) {
        const end = Math.min(offset + SHA256_CHUNK_BYTES, blob.size);
        const chunkBytes = await readBlobBytes(blob.slice(offset, end));
        hasher.update(chunkBytes);
    }
    return hasher.digest();
}

export async function sha256Hex(blob: Blob): Promise<string> {
    if (blob.size > MAX_SENSITIVE_HASH_BYTES) {
        throw new Error(SENSITIVE_FILE_TOO_LARGE_MESSAGE);
    }
    if (typeof crypto !== 'undefined' && crypto.subtle && typeof crypto.subtle.digest === 'function') {
        const bytes = await readBlobBytes(blob);
        try {
            const digest = await crypto.subtle.digest('SHA-256', bytes);
            return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
        } catch {
            return sha256BytesFallback(bytes);
        }
    }
    return sha256BlobFallback(blob);
}
