import type {
    CaseLane,
    CaseSSEEvent,
    CaseSSEEventType,
    FriendDirection,
    FriendEntry,
    FriendMessage,
    FriendMessageReaction,
    FriendSSEEvent,
    FriendStatus,
} from '../types/api';

export type SSEConnectionStatus =
    | 'connecting'
    | 'connected'
    | 'reconnecting'
    | 'disconnected'
    | 'unauthorized'
    | 'forbidden';

export interface ParsedSSEFrame {
    event: string;
    data: string;
    id?: string;
}

export interface ConnectSSEOptions {
    baseUrl?: string;
    fetchFn?: typeof fetch;
    baseDelayMs?: number;
    maxDelayMs?: number;
    jitterRatio?: number;
    offlineAfterAttempts?: number;
    onlineJitterMinMs?: number;
    onlineJitterMaxMs?: number;
    visibilityJitterMinMs?: number;
    visibilityJitterMaxMs?: number;
    hiddenSuspendDelayMs?: number;
    connectTimeoutMs?: number;
    inactivityTimeoutMs?: number;
    maxFrameBufferLength?: number;
    healthyConnectionMs?: number;
}

const DEFAULT_SSE_MAX_BUFFER_LENGTH = 512 * 1024;
const DEFAULT_SSE_CONNECT_TIMEOUT_MS = 20_000;
const DEFAULT_SSE_HEALTHY_CONNECTION_MS = 5_000;

export class SSEFrameParser {
    private readonly maxBufferLength: number;
    private lineBuffer = '';
    private eventType = 'message';
    private dataLines: string[] = [];
    private dataLength = 0;
    private eventId: string | undefined;

    constructor(maxBufferLength = DEFAULT_SSE_MAX_BUFFER_LENGTH) {
        this.maxBufferLength = Math.max(1, maxBufferLength);
    }

    reset(): void {
        this.lineBuffer = '';
        this.eventType = 'message';
        this.dataLines = [];
        this.dataLength = 0;
        this.eventId = undefined;
    }

    push(chunk: string): ParsedSSEFrame[] {
        if (chunk === '') {
            return [];
        }

        if (
            this.lineBuffer.length + chunk.length > this.maxBufferLength &&
            !chunk.includes('\n')
        ) {
            this.reset();
            throw new Error('SSE frame buffer exceeded maximum size');
        }

        this.lineBuffer += chunk;
        const frames: ParsedSSEFrame[] = [];

        let startIndex = 0;
        let newlineIndex = this.lineBuffer.indexOf('\n', startIndex);
        while (newlineIndex !== -1) {
            let lineEnd = newlineIndex;
            if (lineEnd > startIndex && this.lineBuffer.charCodeAt(lineEnd - 1) === 13) {
                lineEnd -= 1;
            }
            if (lineEnd - startIndex > this.maxBufferLength) {
                this.reset();
                throw new Error('SSE frame buffer exceeded maximum size');
            }
            const line = this.lineBuffer.slice(startIndex, lineEnd);
            startIndex = newlineIndex + 1;

            const frame = this.processLine(line);
            if (frame) {
                frames.push(frame);
            }

            newlineIndex = this.lineBuffer.indexOf('\n', startIndex);
        }
        if (startIndex > 0) {
            this.lineBuffer = this.lineBuffer.slice(startIndex);
        }
        if (this.lineBuffer.length > this.maxBufferLength) {
            this.reset();
            throw new Error('SSE frame buffer exceeded maximum size');
        }

        return frames;
    }

    finish(): ParsedSSEFrame[] {
        const frames: ParsedSSEFrame[] = [];
        if (this.lineBuffer !== '') {
            let line = this.lineBuffer;
            if (line.endsWith('\r')) {
                line = line.slice(0, -1);
            }
            if (line.length > this.maxBufferLength) {
                this.reset();
                throw new Error('SSE frame buffer exceeded maximum size');
            }
            this.lineBuffer = '';
            const frame = this.processLine(line);
            if (frame) {
                frames.push(frame);
            }
        }
        const trailing = this.flushEvent();
        if (trailing) {
            frames.push(trailing);
        }
        return frames;
    }

    private processLine(line: string): ParsedSSEFrame | null {
        if (line === '') {
            return this.flushEvent();
        }
        if (line.startsWith(':')) {
            return null;
        }

        const colonIndex = line.indexOf(':');
        const field = colonIndex === -1 ? line : line.slice(0, colonIndex);
        let value = colonIndex === -1 ? '' : line.slice(colonIndex + 1);
        if (value.startsWith(' ')) {
            value = value.slice(1);
        }

        switch (field) {
            case 'event':
                this.eventType = value || 'message';
                break;
            case 'data': {
                const nextLength = this.dataLength + value.length + (this.dataLines.length > 0 ? 1 : 0);
                if (nextLength > this.maxBufferLength) {
                    this.reset();
                    throw new Error('SSE frame buffer exceeded maximum size');
                }
                this.dataLength = nextLength;
                this.dataLines.push(value);
                break;
            }
            case 'id':
                this.eventId = value;
                break;
            default:
                break;
        }

        return null;
    }

    private flushEvent(): ParsedSSEFrame | null {
        if (this.dataLines.length === 0) {
            this.eventType = 'message';
            this.dataLength = 0;
            this.eventId = undefined;
            return null;
        }

        const frame: ParsedSSEFrame = {
            event: this.eventType || 'message',
            data: this.dataLines.join('\n'),
            ...(this.eventId !== undefined ? { id: this.eventId } : {}),
        };

        this.eventType = 'message';
        this.dataLines = [];
        this.dataLength = 0;
        this.eventId = undefined;
        return frame;
    }
}

export function computeReconnectDelayMs(
    attempt: number,
    baseDelayMs: number,
    maxDelayMs: number,
    jitterRatio: number,
): number {
    const exponential = Math.min(maxDelayMs, baseDelayMs * 2 ** Math.min(Math.max(0, attempt), 30));
    if (jitterRatio <= 0) {
        return exponential;
    }
    const jitterSpan = exponential * jitterRatio;
    const offset = (Math.random() * 2 - 1) * jitterSpan;
    return Math.max(100, Math.round(exponential + offset));
}

function sleepAbortable(ms: number, ...signals: AbortSignal[]): Promise<void> {
    if (signals.some((signal) => signal.aborted)) {
        return Promise.resolve();
    }
    return new Promise((resolve) => {
        const cleanup = () => {
            clearTimeout(timer);
            for (const signal of signals) {
                signal.removeEventListener('abort', onAbort);
            }
        };

        const onAbort = () => {
            cleanup();
            resolve();
        };

        const timer = setTimeout(() => {
            cleanup();
            resolve();
        }, ms);

        for (const signal of signals) {
            signal.addEventListener('abort', onAbort, { once: true });
        }
    });
}

const VALID_SSE_EVENT_TYPES: ReadonlySet<CaseSSEEventType> = new Set([
    'red_case_created',
    'red_case_escalated',
    'case_message',
    'case_updated',
    'case_deleted',
    'resync',
]);

const VALID_CASE_LANES: ReadonlySet<CaseLane> = new Set(['red', 'orange', 'yellow', 'green']);

export function parseCaseEvent(frame: ParsedSSEFrame): CaseSSEEvent | null {
    if (!frame.data) {
        return null;
    }
    try {
        const parsed = JSON.parse(frame.data) as unknown;
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            return null;
        }

        const record = parsed as Record<string, unknown>;
        if (record.type !== undefined && typeof record.type !== 'string') {
            return null;
        }
        const eventType =
            typeof record.type === 'string' && record.type.trim() !== ''
                ? record.type.trim()
                : frame.event;
        if (!VALID_SSE_EVENT_TYPES.has(eventType as CaseSSEEventType)) {
            return null;
        }

        if (record.created_at !== undefined && typeof record.created_at !== 'string') {
            return null;
        }
        if (eventType === 'resync') {
            return {
                type: 'resync',
                case_id: '',
                case_code: '',
                school_id: '',
                lane: 'green',
                created_at: typeof record.created_at === 'string' ? record.created_at : '',
            };
        }

        if (typeof record.case_id !== 'string' || record.case_id.trim() === '') {
            return null;
        }
        if (record.case_code !== undefined && typeof record.case_code !== 'string') {
            return null;
        }
        if (record.school_id !== undefined && typeof record.school_id !== 'string') {
            return null;
        }
        if (record.sender_role !== undefined && typeof record.sender_role !== 'string') {
            return null;
        }
        if (
            record.lane !== undefined &&
            (typeof record.lane !== 'string' || !VALID_CASE_LANES.has(record.lane as CaseLane))
        ) {
            return null;
        }

        return {
            type: eventType as CaseSSEEventType,
            case_id: record.case_id.trim(),
            case_code: typeof record.case_code === 'string' ? record.case_code : '',
            school_id: typeof record.school_id === 'string' ? record.school_id : '',
            lane: (record.lane as CaseLane | undefined) ?? 'green',
            sender_role: typeof record.sender_role === 'string' ? record.sender_role : undefined,
            created_at: typeof record.created_at === 'string' ? record.created_at : '',
        };
    } catch {
        return null;
    }
}

const VALID_FRIENDSHIP_ACTIONS: ReadonlySet<'requested' | 'accepted' | 'removed'> = new Set([
    'requested',
    'accepted',
    'removed',
]);

const VALID_FRIEND_STATUSES: ReadonlySet<FriendStatus> = new Set(['pending', 'accepted']);

const VALID_FRIEND_DIRECTIONS: ReadonlySet<FriendDirection> = new Set(['incoming', 'outgoing']);

function isPlainRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value && typeof value === 'object' && !Array.isArray(value));
}

function parseFriendReactionsPayload(value: unknown): FriendMessageReaction[] | null {
    if (value === undefined || value === null) {
        return [];
    }
    if (!Array.isArray(value)) {
        return null;
    }
    const reactions: FriendMessageReaction[] = [];
    for (const item of value) {
        if (!isPlainRecord(item)) {
            return null;
        }
        if (typeof item.emoji !== 'string' || item.emoji.trim() === '') {
            return null;
        }
        if (typeof item.count !== 'number' || !Number.isFinite(item.count) || item.count < 0) {
            return null;
        }
        if (typeof item.reacted_by_me !== 'boolean') {
            return null;
        }
        reactions.push({
            emoji: item.emoji,
            count: item.count,
            reacted_by_me: item.reacted_by_me,
        });
    }
    return reactions;
}

function parseFriendMessagePayload(
    value: unknown,
    fallbackFriendshipId: string,
): FriendMessage | null {
    if (!isPlainRecord(value)) {
        return null;
    }
    if (typeof value.id !== 'string' || value.id.trim() === '') {
        return null;
    }
    const friendshipId =
        typeof value.friendship_id === 'string' && value.friendship_id.trim() !== ''
            ? value.friendship_id.trim()
            : fallbackFriendshipId;
    if (!friendshipId) {
        return null;
    }
    if (typeof value.is_mine !== 'boolean') {
        return null;
    }
    if (typeof value.body !== 'string') {
        return null;
    }
    if (value.sender_name !== undefined && typeof value.sender_name !== 'string') {
        return null;
    }
    if (value.created_at !== undefined && typeof value.created_at !== 'string') {
        return null;
    }
    if (value.recalled !== undefined && typeof value.recalled !== 'boolean') {
        return null;
    }
    if (value.recalled_at !== undefined && typeof value.recalled_at !== 'string') {
        return null;
    }
    let reactions: FriendMessageReaction[] | undefined;
    if (value.reactions !== undefined && value.reactions !== null) {
        const parsedReactions = parseFriendReactionsPayload(value.reactions);
        if (parsedReactions === null) {
            return null;
        }
        reactions = parsedReactions;
    }
    const recalled = Boolean(value.recalled || (typeof value.recalled_at === 'string' && value.recalled_at !== ''));
    const reply = value.reply_to;
    const replyTo = !recalled && isPlainRecord(reply) &&
        typeof reply.message_id === 'string' && reply.message_id.trim() !== '' &&
        typeof reply.sender_name === 'string' && typeof reply.body === 'string'
        ? {
              message_id: reply.message_id.trim(),
              sender_name: reply.sender_name,
              body: reply.recalled === true ? '' : reply.body,
              ...(reply.recalled === true ? { recalled: true } : {}),
          }
        : undefined;
    return {
        id: value.id.trim(),
        friendship_id: friendshipId,
        is_mine: value.is_mine,
        sender_name: typeof value.sender_name === 'string' ? value.sender_name : '',
        body: recalled ? '' : value.body,
        created_at: typeof value.created_at === 'string' ? value.created_at : '',
        ...(recalled ? { recalled: true } : {}),
        ...(typeof value.recalled_at === 'string' && value.recalled_at !== ''
            ? { recalled_at: value.recalled_at }
            : {}),
        ...(!recalled && reactions !== undefined ? { reactions } : {}),
        ...(replyTo ? { reply_to: replyTo } : {}),
    };
}

function parseFriendEntryPayload(value: unknown): FriendEntry | null {
    if (!isPlainRecord(value)) {
        return null;
    }
    if (typeof value.friendship_id !== 'string' || value.friendship_id.trim() === '') {
        return null;
    }
    if (typeof value.status !== 'string' || !VALID_FRIEND_STATUSES.has(value.status as FriendStatus)) {
        return null;
    }
    if (value.friend_code !== undefined && typeof value.friend_code !== 'string') {
        return null;
    }
    if (value.display_name !== undefined && typeof value.display_name !== 'string') {
        return null;
    }
    if (
        value.direction !== undefined &&
        (typeof value.direction !== 'string' ||
            !VALID_FRIEND_DIRECTIONS.has(value.direction as FriendDirection))
    ) {
        return null;
    }
    if (value.last_message_body !== undefined && typeof value.last_message_body !== 'string') {
        return null;
    }
    if (value.last_message_at !== undefined && typeof value.last_message_at !== 'string') {
        return null;
    }
    if (
        value.last_message_recalled !== undefined &&
        typeof value.last_message_recalled !== 'boolean'
    ) {
        return null;
    }
    if (value.created_at !== undefined && typeof value.created_at !== 'string') {
        return null;
    }
    if (value.updated_at !== undefined && typeof value.updated_at !== 'string') {
        return null;
    }
    return {
        friendship_id: value.friendship_id.trim(),
        friend_code: typeof value.friend_code === 'string' ? value.friend_code : '',
        display_name: typeof value.display_name === 'string' ? value.display_name : '',
        status: value.status as FriendStatus,
        ...(typeof value.direction === 'string'
            ? { direction: value.direction as FriendDirection }
            : {}),
        ...(typeof value.last_message_body === 'string'
            ? { last_message_body: value.last_message_body }
            : {}),
        ...(typeof value.last_message_at === 'string'
            ? { last_message_at: value.last_message_at }
            : {}),
        ...(value.last_message_recalled === true ? { last_message_recalled: true } : {}),
        created_at: typeof value.created_at === 'string' ? value.created_at : '',
        updated_at: typeof value.updated_at === 'string' ? value.updated_at : '',
    };
}

export function parseFriendEvent(frame: ParsedSSEFrame): FriendSSEEvent | null {
    if (!frame.data) {
        return null;
    }
    try {
        const parsed = JSON.parse(frame.data) as unknown;
        if (!isPlainRecord(parsed)) {
            return null;
        }
        if (parsed.type !== undefined && typeof parsed.type !== 'string') {
            return null;
        }
        if (parsed.created_at !== undefined && typeof parsed.created_at !== 'string') {
            return null;
        }
        const eventType =
            typeof parsed.type === 'string' && parsed.type.trim() !== ''
                ? parsed.type.trim()
                : frame.event;
        const createdAt = typeof parsed.created_at === 'string' ? parsed.created_at : '';

        switch (eventType) {
            case 'friend_message': {
                const topFriendshipId =
                    typeof parsed.friendship_id === 'string' ? parsed.friendship_id.trim() : '';
                const message = parseFriendMessagePayload(parsed.message, topFriendshipId);
                if (!message) {
                    return null;
                }
                const friendshipId = topFriendshipId || message.friendship_id;
                if (!friendshipId) {
                    return null;
                }
                return {
                    type: 'friend_message',
                    friendship_id: friendshipId,
                    message,
                    created_at: createdAt,
                };
            }
            case 'friend_reaction': {
                if (typeof parsed.friendship_id !== 'string' || parsed.friendship_id.trim() === '') {
                    return null;
                }
                if (typeof parsed.message_id !== 'string' || parsed.message_id.trim() === '') {
                    return null;
                }
                const reactions = parseFriendReactionsPayload(parsed.reactions);
                if (reactions === null) {
                    return null;
                }
                return {
                    type: 'friend_reaction',
                    friendship_id: parsed.friendship_id.trim(),
                    message_id: parsed.message_id.trim(),
                    reactions,
                    created_at: createdAt,
                };
            }
            case 'friend_message_recalled': {
                const topFriendshipId =
                    typeof parsed.friendship_id === 'string' ? parsed.friendship_id.trim() : '';
                let message: FriendMessage | undefined;
                if (parsed.message !== undefined && parsed.message !== null) {
                    const parsedMessage = parseFriendMessagePayload(parsed.message, topFriendshipId);
                    if (!parsedMessage) {
                        return null;
                    }
                    message = parsedMessage;
                }
                const friendshipId = topFriendshipId || message?.friendship_id || '';
                const messageId =
                    typeof parsed.message_id === 'string' && parsed.message_id.trim() !== ''
                        ? parsed.message_id.trim()
                        : (message?.id ?? '');
                if (!friendshipId || !messageId) {
                    return null;
                }
                if (
                    parsed.is_latest_message !== undefined &&
                    typeof parsed.is_latest_message !== 'boolean'
                ) {
                    return null;
                }
                if (parsed.recalled_at !== undefined && typeof parsed.recalled_at !== 'string') {
                    return null;
                }
                const recalledAt =
                    typeof parsed.recalled_at === 'string' && parsed.recalled_at !== ''
                        ? parsed.recalled_at
                        : (message?.recalled_at ?? (createdAt || undefined));
                return {
                    type: 'friend_message_recalled',
                    friendship_id: friendshipId,
                    message_id: messageId,
                    ...(message ? { message } : {}),
                    ...(parsed.is_latest_message === true ? { is_latest_message: true } : {}),
                    ...(recalledAt ? { recalled_at: recalledAt } : {}),
                    created_at: createdAt,
                };
            }
            case 'friend_typing': {
                if (typeof parsed.friendship_id !== 'string' || parsed.friendship_id.trim() === '') {
                    return null;
                }
                if (typeof parsed.is_typing !== 'boolean') {
                    return null;
                }
                if (
                    parsed.expires_in_ms !== undefined &&
                    (typeof parsed.expires_in_ms !== 'number' || !Number.isFinite(parsed.expires_in_ms))
                ) {
                    return null;
                }
                return {
                    type: 'friend_typing',
                    friendship_id: parsed.friendship_id.trim(),
                    is_typing: parsed.is_typing,
                    ...(typeof parsed.expires_in_ms === 'number'
                        ? { expires_in_ms: parsed.expires_in_ms }
                        : {}),
                    created_at: createdAt,
                };
            }
            case 'friendship_updated': {
                if (
                    typeof parsed.action !== 'string' ||
                    !VALID_FRIENDSHIP_ACTIONS.has(
                        parsed.action as 'requested' | 'accepted' | 'removed',
                    )
                ) {
                    return null;
                }
                if (typeof parsed.friendship_id !== 'string' || parsed.friendship_id.trim() === '') {
                    return null;
                }
                let friendship: FriendEntry | undefined;
                if (parsed.friendship !== undefined && parsed.friendship !== null) {
                    const parsedEntry = parseFriendEntryPayload(parsed.friendship);
                    if (!parsedEntry) {
                        return null;
                    }
                    friendship = parsedEntry;
                }
                return {
                    type: 'friendship_updated',
                    action: parsed.action as 'requested' | 'accepted' | 'removed',
                    friendship_id: parsed.friendship_id.trim(),
                    ...(friendship ? { friendship } : {}),
                    created_at: createdAt,
                };
            }
            case 'resync': {
                return {
                    type: 'resync',
                    created_at: createdAt,
                };
            }
            default:
                return null;
        }
    } catch {
        return null;
    }
}

function connectAuthenticatedEventStream<TEvent>(
    endpointPath: string,
    token: string,
    parseFrame: (frame: ParsedSSEFrame) => TEvent | null,
    onEvent: (event: TEvent) => void,
    onStatus: (status: SSEConnectionStatus, reason?: string) => void,
    options: ConnectSSEOptions = {},
): () => void {
    const trimmedToken = token.trim();
    if (!trimmedToken) {
        onStatus('unauthorized');
        return () => {};
    }

    const baseUrl = (options.baseUrl ?? '').replace(/\/+$/, '');
    const fetchFn =
        options.fetchFn ??
        ((input: RequestInfo | URL, init?: RequestInit) => globalThis.fetch(input, init));
    const baseDelayMs = options.baseDelayMs ?? 1000;
    const maxDelayMs = options.maxDelayMs ?? 30000;
    const jitterRatio = options.jitterRatio ?? 0.2;
    const offlineAfterAttempts = Math.max(1, options.offlineAfterAttempts ?? 3);
    const isTestEnv = import.meta.env.MODE === 'test';
    const onlineJitterMinMs = options.onlineJitterMinMs ?? (isTestEnv ? 0 : 200);
    const onlineJitterMaxMs = options.onlineJitterMaxMs ?? (isTestEnv ? 0 : 1200);
    const visibilityJitterMinMs = options.visibilityJitterMinMs ?? (isTestEnv ? 0 : 200);
    const visibilityJitterMaxMs = options.visibilityJitterMaxMs ?? (isTestEnv ? 0 : 2500);
    const hiddenSuspendDelayMs = options.hiddenSuspendDelayMs ?? 60_000;
    const connectTimeoutMs = options.connectTimeoutMs ?? DEFAULT_SSE_CONNECT_TIMEOUT_MS;
    const inactivityTimeoutMs = options.inactivityTimeoutMs ?? 75_000;
    const maxFrameBufferLength = options.maxFrameBufferLength ?? DEFAULT_SSE_MAX_BUFFER_LENGTH;
    const healthyConnectionMs = Math.max(
        0,
        options.healthyConnectionMs ?? DEFAULT_SSE_HEALTHY_CONNECTION_MS,
    );

    const lifecycleController = new AbortController();
    const offlineAbortedControllers = new WeakSet<AbortController>();
    const hiddenAbortedControllers = new WeakSet<AbortController>();
    let activeRequestController: AbortController | null = null;
    let sleepController: AbortController | null = null;
    let onlineWaitResolve: (() => void) | null = null;
    let resumeWaitResolve: (() => void) | null = null;
    let onlineReconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let visibilityResumeTimer: ReturnType<typeof setTimeout> | null = null;
    let hiddenSuspendTimer: ReturnType<typeof setTimeout> | null = null;
    let suspendedWhileHidden = false;
    let stopped = false;
    let terminatedByAuth = false;
    let lastStatus: SSEConnectionStatus | null = null;
    let attempt = 0;
    let hasAttempted = false;
    let hasConnectedOnce = false;
    let lastEventId = '';
    let isBrowserOnline = typeof navigator === 'undefined' ? true : navigator.onLine !== false;

    const emitStatus = (next: SSEConnectionStatus, reason?: string) => {
        if (lastStatus === next) {
            return;
        }
        lastStatus = next;
        onStatus(next, reason);
    };

    const wakeSleep = () => {
        sleepController?.abort();
        sleepController = null;
    };

    const clearOnlineReconnectTimer = () => {
        if (onlineReconnectTimer !== null) {
            clearTimeout(onlineReconnectTimer);
            onlineReconnectTimer = null;
        }
    };

    const clearVisibilityResumeTimer = () => {
        if (visibilityResumeTimer !== null) {
            clearTimeout(visibilityResumeTimer);
            visibilityResumeTimer = null;
        }
    };

    const clearHiddenSuspendTimer = () => {
        if (hiddenSuspendTimer !== null) {
            clearTimeout(hiddenSuspendTimer);
            hiddenSuspendTimer = null;
        }
    };

    const computeOnlineReconnectJitterMs = (): number => {
        if (jitterRatio <= 0 || onlineJitterMaxMs <= 0) {
            return 0;
        }
        const minMs = Math.max(0, Math.min(onlineJitterMinMs, onlineJitterMaxMs));
        const maxMs = Math.max(minMs, onlineJitterMaxMs);
        return minMs + Math.round(Math.random() * (maxMs - minMs));
    };

    const computeVisibilityResumeJitterMs = (): number => {
        if (jitterRatio <= 0 || visibilityJitterMaxMs <= 0) {
            return 0;
        }
        const minMs = Math.max(0, Math.min(visibilityJitterMinMs, visibilityJitterMaxMs));
        const maxMs = Math.max(minMs, visibilityJitterMaxMs);
        return minMs + Math.round(Math.random() * (maxMs - minMs));
    };

    const waitUntilOnline = (): Promise<void> => {
        if (isBrowserOnline || stopped || lifecycleController.signal.aborted) {
            return Promise.resolve();
        }
        return new Promise((resolve) => {
            const finish = () => {
                if (onlineWaitResolve === finish) {
                    onlineWaitResolve = null;
                }
                lifecycleController.signal.removeEventListener('abort', finish);
                resolve();
            };
            onlineWaitResolve = finish;
            lifecycleController.signal.addEventListener('abort', finish, { once: true });
        });
    };

    const waitUntilResumed = (): Promise<void> => {
        if (!suspendedWhileHidden || stopped || lifecycleController.signal.aborted) {
            return Promise.resolve();
        }
        return new Promise((resolve) => {
            const finish = () => {
                if (resumeWaitResolve === finish) {
                    resumeWaitResolve = null;
                }
                lifecycleController.signal.removeEventListener('abort', finish);
                resolve();
            };
            resumeWaitResolve = finish;
            lifecycleController.signal.addEventListener('abort', finish, { once: true });
        });
    };

    const sleepWithBackoff = async (attemptIndex: number, minDelayMs = 0) => {
        const computedDelayMs = computeReconnectDelayMs(attemptIndex, baseDelayMs, maxDelayMs, jitterRatio);
        const delayMs = Math.max(computedDelayMs, minDelayMs);
        sleepController = new AbortController();
        try {
            await sleepAbortable(delayMs, lifecycleController.signal, sleepController.signal);
        } finally {
            sleepController = null;
        }
    };

    const scheduleHiddenSuspend = () => {
        if (
            hiddenSuspendDelayMs <= 0 ||
            stopped ||
            lifecycleController.signal.aborted ||
            suspendedWhileHidden ||
            hiddenSuspendTimer !== null
        ) {
            return;
        }
        hiddenSuspendTimer = setTimeout(() => {
            hiddenSuspendTimer = null;
            if (
                stopped ||
                lifecycleController.signal.aborted ||
                typeof document === 'undefined' ||
                !document.hidden
            ) {
                return;
            }
            suspendedWhileHidden = true;
            clearOnlineReconnectTimer();
            if (activeRequestController) {
                hiddenAbortedControllers.add(activeRequestController);
                activeRequestController.abort();
            }
            wakeSleep();
            onlineWaitResolve?.();
        }, hiddenSuspendDelayMs);
    };

    const handleVisibilityChange = () => {
        if (stopped || lifecycleController.signal.aborted) {
            return;
        }
        if (typeof document !== 'undefined' && document.hidden) {
            clearVisibilityResumeTimer();
            scheduleHiddenSuspend();
            return;
        }
        clearHiddenSuspendTimer();
        clearVisibilityResumeTimer();
        if (!suspendedWhileHidden) {
            return;
        }
        if (!isBrowserOnline) {
            suspendedWhileHidden = false;
            attempt = 0;
            resumeWaitResolve?.();
            return;
        }
        if (hasAttempted) {
            emitStatus(hasConnectedOnce ? 'reconnecting' : 'connecting');
        }
        const triggerResume = () => {
            visibilityResumeTimer = null;
            if (
                stopped ||
                lifecycleController.signal.aborted ||
                (typeof document !== 'undefined' && document.hidden)
            ) {
                return;
            }
            suspendedWhileHidden = false;
            attempt = 0;
            resumeWaitResolve?.();
            if (isBrowserOnline) {
                onlineWaitResolve?.();
            }
        };
        const jitterMs = computeVisibilityResumeJitterMs();
        if (jitterMs > 0) {
            visibilityResumeTimer = setTimeout(triggerResume, jitterMs);
        } else {
            triggerResume();
        }
    };

    const handleOnline = () => {
        const wasOffline = !isBrowserOnline;
        isBrowserOnline = true;
        if (wasOffline) {
            attempt = 0;
        }
        clearOnlineReconnectTimer();
        if (stopped || lifecycleController.signal.aborted || suspendedWhileHidden) {
            return;
        }
        if (!wasOffline && lastStatus === 'connected' && activeRequestController !== null) {
            return;
        }
        if (hasAttempted) {
            emitStatus(hasConnectedOnce ? 'reconnecting' : 'connecting');
        }
        const triggerWake = () => {
            onlineReconnectTimer = null;
            if (
                stopped ||
                lifecycleController.signal.aborted ||
                !isBrowserOnline ||
                suspendedWhileHidden
            ) {
                return;
            }
            wakeSleep();
            onlineWaitResolve?.();
        };
        const jitterMs = computeOnlineReconnectJitterMs();
        if (jitterMs > 0) {
            onlineReconnectTimer = setTimeout(triggerWake, jitterMs);
        } else {
            triggerWake();
        }
    };

    const handleOffline = () => {
        isBrowserOnline = false;
        clearOnlineReconnectTimer();
        if (visibilityResumeTimer !== null) {
            clearVisibilityResumeTimer();
            suspendedWhileHidden = false;
            resumeWaitResolve?.();
        }
        if (activeRequestController) {
            offlineAbortedControllers.add(activeRequestController);
            activeRequestController.abort();
        }
        wakeSleep();
        if (!stopped && !lifecycleController.signal.aborted) {
            emitStatus('disconnected');
        }
    };

    const hasWindowListeners =
        typeof window !== 'undefined' &&
        typeof window.addEventListener === 'function' &&
        typeof window.removeEventListener === 'function';
    const hasDocumentListeners =
        typeof document !== 'undefined' &&
        typeof document.addEventListener === 'function' &&
        typeof document.removeEventListener === 'function';

    if (hasWindowListeners) {
        window.addEventListener('online', handleOnline);
        window.addEventListener('offline', handleOffline);
    }
    if (hasDocumentListeners) {
        document.addEventListener('visibilitychange', handleVisibilityChange);
        if (document.hidden) {
            scheduleHiddenSuspend();
        }
    }

    const cleanupListeners = () => {
        clearOnlineReconnectTimer();
        clearVisibilityResumeTimer();
        clearHiddenSuspendTimer();
        if (hasWindowListeners) {
            window.removeEventListener('online', handleOnline);
            window.removeEventListener('offline', handleOffline);
        }
        if (hasDocumentListeners) {
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        }
    };

    const runLoop = async () => {
        while (!stopped && !lifecycleController.signal.aborted) {
            hasAttempted = true;
            if (suspendedWhileHidden) {
                await waitUntilResumed();
                if (stopped || lifecycleController.signal.aborted) {
                    return;
                }
            }
            if (!isBrowserOnline) {
                emitStatus('disconnected');
                await waitUntilOnline();
                if (stopped || lifecycleController.signal.aborted) {
                    return;
                }
                if (suspendedWhileHidden || !isBrowserOnline) {
                    continue;
                }
            }

            if (lastStatus === null) {
                emitStatus('connecting');
            }

            const requestController = new AbortController();
            activeRequestController = requestController;
            const abortCurrent = () => requestController.abort();
            lifecycleController.signal.addEventListener('abort', abortCurrent, { once: true });
            let connectTimer: ReturnType<typeof setTimeout> | null = null;
            const clearConnectTimer = () => {
                if (connectTimer !== null) {
                    clearTimeout(connectTimer);
                    connectTimer = null;
                }
            };
            let connectedAt = 0;
            let receivedValidEvent = false;
            let lastChunkAt = 0;
            const isHealthyConnection = () =>
                receivedValidEvent ||
                (lastChunkAt > 0 && lastChunkAt - connectedAt >= healthyConnectionMs);

            try {
                const headers: Record<string, string> = {
                    Authorization: `Bearer ${trimmedToken}`,
                    Accept: 'text/event-stream',
                    'Cache-Control': 'no-cache',
                };
                if (lastEventId !== '') {
                    headers['Last-Event-ID'] = lastEventId;
                }
                if (connectTimeoutMs > 0) {
                    connectTimer = setTimeout(() => {
                        connectTimer = null;
                        requestController.abort();
                    }, connectTimeoutMs);
                }
                const response = await fetchFn(`${baseUrl}${endpointPath}`, {
                    method: 'GET',
                    headers,
                    signal: requestController.signal,
                });

                if (stopped || lifecycleController.signal.aborted) {
                    clearConnectTimer();
                    void response.body?.cancel().catch(() => {});
                    return;
                }
                if (
                    offlineAbortedControllers.has(requestController) ||
                    hiddenAbortedControllers.has(requestController) ||
                    suspendedWhileHidden
                ) {
                    clearConnectTimer();
                    void response.body?.cancel().catch(() => {});
                    attempt = 0;
                    continue;
                }

                if (response.status === 401) {
                    clearConnectTimer();
                    void response.body?.cancel().catch(() => {});
                    stopped = true;
                    terminatedByAuth = true;
                    cleanupListeners();
                    emitStatus('unauthorized');
                    return;
                }

                if (response.status === 403) {
                    let errorMessage = '';
                    try {
                        const payload = (await response.json()) as { error?: unknown };
                        if (typeof payload?.error === 'string') {
                            errorMessage = payload.error.trim().toLowerCase();
                        }
                    } catch {
                        void response.body?.cancel().catch(() => {});
                    }
                    clearConnectTimer();
                    if (stopped || lifecycleController.signal.aborted) {
                        return;
                    }
                    if (
                        !isBrowserOnline ||
                        offlineAbortedControllers.has(requestController) ||
                        suspendedWhileHidden ||
                        hiddenAbortedControllers.has(requestController)
                    ) {
                        attempt = 0;
                        continue;
                    }
                    if (errorMessage === 'counselor school assignments changed') {
                        attempt += 1;
                        emitStatus(attempt >= offlineAfterAttempts ? 'disconnected' : 'reconnecting');
                        await sleepWithBackoff(attempt - 1);
                        continue;
                    }
                    const isAccountDisabled = errorMessage === 'account disabled';
                    stopped = true;
                    terminatedByAuth = true;
                    cleanupListeners();
                    emitStatus(
                        isAccountDisabled ? 'unauthorized' : 'forbidden',
                        isAccountDisabled ? 'account_disabled' : undefined,
                    );
                    return;
                }

                clearConnectTimer();

                if (response.status === 429 || response.status === 503) {
                    void response.body?.cancel().catch(() => {});
                    const retryHeader = response.headers.get('Retry-After');
                    const parsedSeconds = retryHeader ? Number.parseInt(retryHeader.trim(), 10) : Number.NaN;
                    const retryAfterMs =
                        Number.isFinite(parsedSeconds) && parsedSeconds > 0
                            ? Math.min(parsedSeconds * 1000, 120_000)
                            : 0;
                    attempt += 1;
                    emitStatus(attempt >= offlineAfterAttempts ? 'disconnected' : 'reconnecting');
                    await sleepWithBackoff(attempt - 1, retryAfterMs);
                    continue;
                }

                const contentType = (response.headers.get('Content-Type') ?? '').toLowerCase();
                if (!response.ok || !response.body || !contentType.includes('text/event-stream')) {
                    void response.body?.cancel().catch(() => {});
                    throw new Error(`SSE stream failed with HTTP ${response.status}`);
                }

                connectedAt = Date.now();
                hasConnectedOnce = true;
                emitStatus('connected');

                const reader = response.body.getReader();
                const decoder = new TextDecoder('utf-8');
                const parser = new SSEFrameParser(maxFrameBufferLength);
                let inactivityTimer: ReturnType<typeof setTimeout> | null = null;
                let timedOutByInactivity = false;

                const clearInactivityTimer = () => {
                    if (inactivityTimer !== null) {
                        clearTimeout(inactivityTimer);
                        inactivityTimer = null;
                    }
                };

                const armInactivityTimer = () => {
                    clearInactivityTimer();
                    if (inactivityTimeoutMs > 0 && !stopped && !lifecycleController.signal.aborted) {
                        inactivityTimer = setTimeout(() => {
                            inactivityTimer = null;
                            timedOutByInactivity = true;
                            requestController.abort();
                            void reader.cancel().catch(() => {});
                        }, inactivityTimeoutMs);
                    }
                };

                try {
                    while (!stopped && !lifecycleController.signal.aborted) {
                        armInactivityTimer();
                        const { done, value } = await reader.read();
                        clearInactivityTimer();
                        if (done || stopped || lifecycleController.signal.aborted) {
                            break;
                        }
                        if (value && value.byteLength > 0) {
                            lastChunkAt = Date.now();
                        }
                        const decoded = decoder.decode(value, { stream: true });
                        for (const frame of parser.push(decoded)) {
                            if (stopped || lifecycleController.signal.aborted) {
                                break;
                            }
                            if (frame.id && frame.id.trim() !== '') {
                                lastEventId = frame.id.trim();
                            }
                            const event = parseFrame(frame);
                            if (event) {
                                receivedValidEvent = true;
                                onEvent(event);
                                if (stopped || lifecycleController.signal.aborted) {
                                    break;
                                }
                            }
                        }
                    }

                    if (!timedOutByInactivity && !stopped && !lifecycleController.signal.aborted) {
                        const remaining = decoder.decode();
                        for (const frame of parser.push(remaining)) {
                            if (stopped || lifecycleController.signal.aborted) {
                                break;
                            }
                            if (frame.id && frame.id.trim() !== '') {
                                lastEventId = frame.id.trim();
                            }
                            const event = parseFrame(frame);
                            if (event) {
                                receivedValidEvent = true;
                                onEvent(event);
                                if (stopped || lifecycleController.signal.aborted) {
                                    break;
                                }
                            }
                        }
                    }
                } finally {
                    parser.reset();
                    clearInactivityTimer();
                    await reader.cancel().catch(() => {});
                }

                if (stopped || lifecycleController.signal.aborted) {
                    return;
                }

                if (
                    !isBrowserOnline ||
                    offlineAbortedControllers.has(requestController) ||
                    suspendedWhileHidden ||
                    hiddenAbortedControllers.has(requestController)
                ) {
                    attempt = 0;
                    continue;
                }

                if (isHealthyConnection()) {
                    attempt = 0;
                }
                attempt += 1;
                emitStatus(attempt >= offlineAfterAttempts ? 'disconnected' : 'reconnecting');
                await sleepWithBackoff(attempt - 1);
            } catch {
                clearConnectTimer();
                if (stopped || lifecycleController.signal.aborted) {
                    return;
                }
                if (
                    !isBrowserOnline ||
                    offlineAbortedControllers.has(requestController) ||
                    suspendedWhileHidden ||
                    hiddenAbortedControllers.has(requestController)
                ) {
                    attempt = 0;
                    continue;
                }
                if (isHealthyConnection()) {
                    attempt = 0;
                }
                attempt += 1;
                emitStatus(attempt >= offlineAfterAttempts ? 'disconnected' : 'reconnecting');
                await sleepWithBackoff(attempt - 1);
            } finally {
                clearConnectTimer();
                lifecycleController.signal.removeEventListener('abort', abortCurrent);
                if (activeRequestController === requestController) {
                    activeRequestController = null;
                }
            }
        }
    };

    void runLoop();

    return () => {
        cleanupListeners();
        if (stopped && terminatedByAuth) {
            return;
        }
        stopped = true;
        suspendedWhileHidden = false;
        lifecycleController.abort();
        activeRequestController?.abort();
        wakeSleep();
        onlineWaitResolve?.();
        resumeWaitResolve?.();
        emitStatus('disconnected');
    };
}

export function connectCounselorEvents(
    token: string,
    onEvent: (event: CaseSSEEvent) => void,
    onStatus: (status: SSEConnectionStatus, reason?: string) => void,
    options: ConnectSSEOptions = {},
): () => void {
    return connectAuthenticatedEventStream(
        '/api/counselor/events',
        token,
        parseCaseEvent,
        onEvent,
        onStatus,
        options,
    );
}

export function connectSchoolCaseEvents(
    token: string,
    onEvent: (event: CaseSSEEvent) => void,
    onStatus: (status: SSEConnectionStatus, reason?: string) => void,
    options: ConnectSSEOptions = {},
): () => void {
    return connectAuthenticatedEventStream(
        '/api/school/events',
        token,
        parseCaseEvent,
        onEvent,
        onStatus,
        options,
    );
}

export function connectStudentCaseEvents(
    token: string,
    onEvent: (event: CaseSSEEvent) => void,
    onStatus: (status: SSEConnectionStatus, reason?: string) => void,
    options: ConnectSSEOptions = {},
): () => void {
    return connectAuthenticatedEventStream(
        '/api/cases/events',
        token,
        parseCaseEvent,
        onEvent,
        onStatus,
        options,
    );
}

export function connectFriendEvents(
    token: string,
    onEvent: (event: FriendSSEEvent) => void,
    onStatus: (status: SSEConnectionStatus, reason?: string) => void,
    options: ConnectSSEOptions = {},
): () => void {
    return connectAuthenticatedEventStream(
        '/api/friends/events',
        token,
        parseFriendEvent,
        onEvent,
        onStatus,
        options,
    );
}
