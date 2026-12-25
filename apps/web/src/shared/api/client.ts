import type {
    AdminManagedUser,
    AITurnRequest,
    AITurnResponse,
    AttachmentMetadataRequest,
    AuthResponse,
    CaseAttachment,
    CaseDetail,
    CaseItem,
    CaseMessage,
    CounselorCaseFilter,
    CounselorCasePatch,
    CreateAdminUserRequest,
    CreateCaseRequest,
    CreateInviteCodeRequest,
    CreateSchoolRequest,
    CreateSchoolResponse,
    FriendEntry,
    FriendLookupResult,
    FriendMessage,
    FriendMessageReactionResult,
    FriendMessagesResponse,
    InviteCode,
    MoodCheckin,
    MoodCheckinRequest,
    MoodCheckinResult,
    PushSubscriptionInput,
    RegisterStudentRequest,
    ReopenCaseRequest,
    School,
    SchoolHeatmap,
    SchoolMoodSummary,
    SetPasscodeRequest,
    UpdateSchoolRequest,
    UserPreferences,
    UserProfile,
    UserStatus,
    VerifyPasscodeResponse,
    WHO5AnalysisResult,
    WHO5Assessment,
    WHO5Request,
    WHO5Result,
} from '../types/api';

const TOKEN_STORAGE_KEY = 'keben_web_session_token';
const STORAGE_PROBE_KEY = '__keben_storage_probe__';
const DEFAULT_REQUEST_TIMEOUT_MS = 20_000;
const EXTENDED_REQUEST_TIMEOUT_MS = 60_000;
const LOGOUT_STEP_TIMEOUT_MS = 1_500;

function getInvalidationPrefixesForMutation(path: string): readonly string[] {
    const pathname = path.split('?')[0];
    if (pathname.endsWith('/typing') || pathname.startsWith('/api/ai/')) {
        return [];
    }
    if (pathname.startsWith('/api/friends')) {
        return ['/api/friends'];
    }
    if (pathname.startsWith('/api/cases')) {
        return ['/api/cases'];
    }
    if (pathname.startsWith('/api/counselor/cases')) {
        return ['/api/counselor/cases', '/api/school/cases', '/api/school/heatmap'];
    }
    if (pathname.startsWith('/api/school/cases')) {
        return ['/api/school/cases', '/api/counselor/cases'];
    }
    if (pathname.startsWith('/api/checkins')) {
        return ['/api/checkins', '/api/school/mood-summary'];
    }
    if (pathname.startsWith('/api/assessments/who5')) {
        if (pathname.endsWith('/analyze')) {
            return [];
        }
        return ['/api/assessments/who5'];
    }
    if (pathname.startsWith('/api/admin/schools/') && pathname.endsWith('/invites')) {
        return ['/api/admin/invites'];
    }
    if (pathname.startsWith('/api/admin/schools')) {
        return ['/api/admin/schools', '/api/admin/invites', '/api/counselor/schools'];
    }
    if (pathname.startsWith('/api/admin/users')) {
        return ['/api/admin/users', '/api/counselor/schools', '/api/counselor/cases'];
    }
    if (pathname.startsWith('/api/me')) {
        return ['/api/me'];
    }
    const segments = pathname.split('/').filter(Boolean);
    if (segments.length >= 2) {
        return [`/${segments[0]}/${segments[1]}`];
    }
    return pathname ? [pathname] : [];
}

function createRequestAbortSignal(
    timeoutMs: number,
    callerSignal?: AbortSignal,
): {
    signal: AbortSignal;
    didTimeout: () => boolean;
    cleanup: () => void;
} {
    if (callerSignal?.aborted) {
        return {
            signal: callerSignal,
            didTimeout: () => false,
            cleanup: () => {},
        };
    }

    const timeoutController = new AbortController();
    let timedOut = false;
    let timer: ReturnType<typeof setTimeout> | null = null;

    if (timeoutMs > 0 && Number.isFinite(timeoutMs)) {
        timer = setTimeout(() => {
            timer = null;
            timedOut = true;
            timeoutController.abort();
        }, timeoutMs);
    }

    const clearTimer = () => {
        if (timer !== null) {
            clearTimeout(timer);
            timer = null;
        }
    };

    if (!callerSignal) {
        return {
            signal: timeoutController.signal,
            didTimeout: () => timedOut,
            cleanup: clearTimer,
        };
    }

    if (typeof AbortSignal !== 'undefined' && typeof AbortSignal.any === 'function') {
        return {
            signal: AbortSignal.any([callerSignal, timeoutController.signal]),
            didTimeout: () => timedOut,
            cleanup: clearTimer,
        };
    }

    const combinedController = new AbortController();
    const onCallerAbort = () => combinedController.abort(callerSignal.reason);
    const onTimeoutAbort = () => combinedController.abort(timeoutController.signal.reason);
    callerSignal.addEventListener('abort', onCallerAbort, { once: true });
    timeoutController.signal.addEventListener('abort', onTimeoutAbort, { once: true });

    return {
        signal: combinedController.signal,
        didTimeout: () => timedOut,
        cleanup: () => {
            clearTimer();
            callerSignal.removeEventListener('abort', onCallerAbort);
            timeoutController.signal.removeEventListener('abort', onTimeoutAbort);
        },
    };
}

export type ApiErrorCode =
    | 'unauthorized'
    | 'forbidden'
    | 'rate_limited'
    | 'profanity_blocked'
    | 'validation'
    | 'not_found'
    | 'conflict'
    | 'network'
    | 'server';

export class ApiError extends Error {
    readonly status: number;
    readonly code: ApiErrorCode;
    readonly serverMessage: string;
    readonly retryAfterSeconds?: number;
    readonly serverCode?: string;

    constructor(
        status: number,
        code: ApiErrorCode,
        message: string,
        serverMessage = '',
        retryAfterSeconds?: number,
        serverCode?: string,
    ) {
        super(message);
        this.name = 'ApiError';
        this.status = status;
        this.code = code;
        this.serverMessage = serverMessage;
        this.retryAfterSeconds = retryAfterSeconds;
        this.serverCode = serverCode;
    }
}

async function retryOnceWhenBusy<T>(send: () => Promise<T>): Promise<T> {
    try {
        return await send();
    } catch (error) {
        if (!(error instanceof ApiError) || error.status !== 503) {
            throw error;
        }
        await new Promise((resolve) => setTimeout(resolve, 1000 + Math.random() * 2000));
        return send();
    }
}

export interface TokenStorage {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
    removeItem(key: string): void;
}

class MemoryStorage implements TokenStorage {
    private readonly values = new Map<string, string>();

    getItem(key: string): string | null {
        return this.values.get(key) ?? null;
    }

    setItem(key: string, value: string): void {
        this.values.set(key, value);
    }

    removeItem(key: string): void {
        this.values.delete(key);
    }
}

function getDefaultStorage(): TokenStorage {
    try {
        if (typeof window !== 'undefined' && window.sessionStorage) {
            window.sessionStorage.setItem(STORAGE_PROBE_KEY, '1');
            window.sessionStorage.removeItem(STORAGE_PROBE_KEY);
            return window.sessionStorage;
        }
    } catch {
    }
    return new MemoryStorage();
}

function resolveDefaultFetch(): typeof fetch {
    return (input: RequestInfo | URL, init?: RequestInit) => globalThis.fetch(input, init);
}

function parseRetryAfterSeconds(headerValue: string | null): number | undefined {
    if (!headerValue) return undefined;
    const parsed = Number.parseInt(headerValue.trim(), 10);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

function formatPasscodeLockoutWait(retryAfterSeconds: number): string {
    if (retryAfterSeconds < 60) {
        return `${retryAfterSeconds} giây`;
    }
    if (retryAfterSeconds >= 3600 && retryAfterSeconds % 3600 === 0) {
        return `${retryAfterSeconds / 3600} giờ`;
    }
    return `${Math.ceil(retryAfterSeconds / 60)} phút`;
}

function mapServerError(
    status: number,
    rawMessage: string,
    retryAfterSeconds?: number,
    serverCode?: string,
): { code: ApiErrorCode; message: string } {
    const normalized = rawMessage.trim().toLowerCase();
    const normalizedCode = serverCode?.trim().toLowerCase() ?? '';

    if (
        normalizedCode === 'profanity_blocked' ||
        normalized.includes('profanity')
    ) {
        return {
            code: 'profanity_blocked',
            message: 'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
        };
    }

    switch (status) {
        case 401:
            if (normalized === 'invalid username or password') {
                return {
                    code: 'unauthorized',
                    message: 'Sai tên đăng nhập hoặc mật khẩu.',
                };
            }
            return {
                code: 'unauthorized',
                message: 'Phiên hết hạn. Đăng nhập lại.',
            };
        case 403:
            if (normalized === 'account disabled') {
                return {
                    code: 'forbidden',
                    message: 'Tài khoản đã bị khóa.',
                };
            }
            if (normalized.includes('cannot create admin')) {
                return {
                    code: 'forbidden',
                    message: 'Không tạo được Quản trị viên trên web.',
                };
            }
            if (normalized.includes('cannot modify admin')) {
                return {
                    code: 'forbidden',
                    message: 'Không sửa được Quản trị viên trên web.',
                };
            }
            if (normalized.includes('cannot create schools')) {
                return {
                    code: 'forbidden',
                    message: 'Không có quyền thêm trường.',
                };
            }
            if (normalized.includes('cannot update schools')) {
                return {
                    code: 'forbidden',
                    message: 'Không có quyền sửa trường.',
                };
            }
            if (normalized.includes('cannot reassign counselor')) {
                return {
                    code: 'forbidden',
                    message: 'Không có quyền đổi trường của Tư vấn viên.',
                };
            }
            if (normalized.includes('outside your school') || normalized.includes('another school')) {
                return {
                    code: 'forbidden',
                    message: 'Chỉ thao tác được trong trường của bạn.',
                };
            }
            if (normalized.includes('cannot accept own friend request')) {
                return {
                    code: 'forbidden',
                    message: 'Không thể tự chấp nhận lời mời của chính bạn.',
                };
            }
            if (normalized.includes('friendship is not accepted')) {
                return {
                    code: 'forbidden',
                    message: 'Hai bạn chưa phải bạn bè.',
                };
            }
            if (normalized.includes("cannot recall another user's message")) {
                return {
                    code: 'forbidden',
                    message: 'Bạn chỉ có thể thu hồi tin nhắn do chính mình gửi.',
                };
            }
            return {
                code: 'forbidden',
                message: 'Không có quyền thực hiện.',
            };
        case 404:
            if (normalized.includes('friend not found')) {
                return {
                    code: 'not_found',
                    message: 'Không tìm thấy người dùng với mã này.',
                };
            }
            if (normalized.includes('friendship not found')) {
                return {
                    code: 'not_found',
                    message: 'Không tìm thấy kết nối bạn bè này.',
                };
            }
            if (normalized.includes('school')) {
                return {
                    code: 'not_found',
                    message: 'Không tìm thấy trường.',
                };
            }
            return {
                code: 'not_found',
                message: 'Không tìm thấy dữ liệu.',
            };
        case 409:
            if (normalized.includes('already friends') || normalized.includes('friendship already accepted')) {
                return {
                    code: 'conflict',
                    message: 'Hai bạn đã là bạn bè.',
                };
            }
            if (normalized.includes('friend request already pending')) {
                return {
                    code: 'conflict',
                    message: 'Đã có lời mời kết bạn đang chờ.',
                };
            }
            if (normalized.includes('cannot add yourself')) {
                return {
                    code: 'conflict',
                    message: 'Đây là mã kết bạn của chính bạn.',
                };
            }
            if (normalized.includes('cannot react to recalled message')) {
                return {
                    code: 'conflict',
                    message: 'Tin nhắn đã được thu hồi nên không thể thả biểu cảm.',
                };
            }
            if (normalized === 'chat turn in progress') {
                return {
                    code: 'conflict',
                    message: 'Lượt trước đang xử lý. Thử lại sau vài giây.',
                };
            }
            if (normalized === 'chat turn id already used') {
                return {
                    code: 'conflict',
                    message: 'Tin nhắn đã gửi trước đó. Bấm Gửi lại.',
                };
            }
            if (normalized === 'chat session interrupted') {
                return {
                    code: 'conflict',
                    message: 'Phiên bị gián đoạn. Tạo phiên mới.',
                };
            }
            if (normalized.includes('username')) {
                return {
                    code: 'conflict',
                    message: 'Tên đăng nhập đã tồn tại. Chọn tên khác.',
                };
            }
            if (normalized.includes('passkey limit reached')) {
                return {
                    code: 'conflict',
                    message: 'Bạn đã đạt giới hạn tối đa passkey. Hãy xóa các passkey cũ trong Cài đặt trước khi thêm mới.',
                };
            }
            if (normalized.includes('invite code')) {
                return {
                    code: 'conflict',
                    message: 'Mã mời đã tồn tại. Nhập mã khác hoặc để trống.',
                };
            }
            return {
                code: 'conflict',
                message: 'Dữ liệu vừa thay đổi. Tải lại trang.',
            };
        case 429:
            if (normalized.includes('passcode temporarily locked')) {
                return {
                    code: 'rate_limited',
                    message: retryAfterSeconds
                        ? `Nhập sai mã khóa quá nhiều lần. Thử lại sau ${formatPasscodeLockoutWait(retryAfterSeconds)}.`
                        : 'Nhập sai mã khóa quá nhiều lần. Thử lại sau ít phút.',
                };
            }
            if (normalized.includes('duplicate message')) {
                return {
                    code: 'rate_limited',
                    message: retryAfterSeconds
                        ? `Bạn vừa gửi nội dung giống hệt. Chờ ${retryAfterSeconds} giây rồi thử lại.`
                        : 'Bạn vừa gửi nội dung giống hệt. Chờ vài giây rồi thử lại.',
                };
            }
            if (normalized.includes('who5 cooldown') || normalized.includes('who5 analyze cooldown')) {
                return {
                    code: 'rate_limited',
                    message: retryAfterSeconds
                        ? `Vui lòng chờ ${retryAfterSeconds} giây trước khi đánh giá lại.`
                        : 'Vui lòng chờ ít nhất 10 giây trước khi đánh giá lại.',
                };
            }
            if (normalized.includes('sending too fast')) {
                return {
                    code: 'rate_limited',
                    message: retryAfterSeconds
                        ? `Bạn đang gửi hơi nhanh. Chờ ${retryAfterSeconds} giây rồi thử lại.`
                        : 'Bạn đang gửi hơi nhanh. Chờ vài giây rồi thử lại.',
                };
            }
            return {
                code: 'rate_limited',
                message: retryAfterSeconds
                    ? `Thao tác quá nhanh. Chờ ${retryAfterSeconds} giây rồi thử lại.`
                    : 'Thao tác quá nhanh. Chờ một lát rồi thử lại.',
            };
        case 400:
            if (normalized.includes('reply target unavailable')) {
                return {
                    code: 'validation',
                    message: 'Tin nhắn gốc không còn để trả lời. Bạn có thể sửa và gửi lại.',
                };
            }
            if (normalized.includes('recall window expired')) {
                return {
                    code: 'validation',
                    message: 'Chỉ có thể thu hồi tin nhắn trong vòng 15 phút sau khi gửi.',
                };
            }
            if (normalized.includes('username')) {
                return {
                    code: 'validation',
                    message: 'Tên đăng nhập 3–32 ký tự (chữ thường, số, _, ., -).',
                };
            }
            if (normalized.includes('school name')) {
                if (normalized.includes('invalid characters')) {
                    return {
                        code: 'validation',
                        message: 'Tên trường chứa ký tự không hợp lệ.',
                    };
                }
                return {
                    code: 'validation',
                    message: 'Tên trường từ 1–120 ký tự.',
                };
            }
            if (normalized.includes('school level')) {
                return {
                    code: 'validation',
                    message: 'Chỉ hỗ trợ THCS hoặc THPT.',
                };
            }
            if (normalized.includes('invalid or expired invite code')) {
                return {
                    code: 'validation',
                    message: 'Mã mời không đúng hoặc đã hết hạn.',
                };
            }
            if (normalized.includes('passkey limit reached')) {
                return {
                    code: 'conflict',
                    message: 'Bạn đã đạt giới hạn tối đa passkey. Hãy xóa các passkey cũ trong Cài đặt trước khi thêm mới.',
                };
            }
            if (normalized.includes('invite code')) {
                return {
                    code: 'validation',
                    message: 'Mã mời tối đa 64 ký tự, không có khoảng trắng.',
                };
            }
            if (normalized.includes('expires_days')) {
                return {
                    code: 'validation',
                    message: 'Hạn dùng từ 1 đến 3.650 ngày.',
                };
            }
            if (normalized.includes('sla_orange_mins must be less than or equal')) {
                return {
                    code: 'validation',
                    message: 'Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.',
                };
            }
            if (normalized.includes('sla') || normalized.includes('max_uses') || normalized.includes('numeric limits')) {
                return {
                    code: 'validation',
                    message: 'Hạn phản hồi hoặc số lượt dùng không hợp lệ.',
                };
            }
            if (normalized.includes('role counselor')) {
                return {
                    code: 'validation',
                    message: 'Chỉ Tư vấn viên được gắn nhiều trường.',
                };
            }
            if (normalized.includes('ai_nickname')) {
                return {
                    code: 'validation',
                    message: 'Tên gọi trợ lý AI không hợp lệ.',
                };
            }
            if (normalized.includes('quick_report_label')) {
                return {
                    code: 'validation',
                    message: 'Nhãn nút báo cáo nhanh không hợp lệ.',
                };
            }
            if (normalized.includes('mime_type') || normalized.includes('attachment content type')) {
                return {
                    code: 'validation',
                    message: 'Định dạng tệp không được hỗ trợ.',
                };
            }
            if (normalized.includes('name')) {
                if (normalized.includes('invalid characters')) {
                    return {
                        code: 'validation',
                        message: 'Họ tên chứa ký tự không hợp lệ.',
                    };
                }
                return {
                    code: 'validation',
                    message: 'Họ tên tối đa 120 ký tự.',
                };
            }
            if (normalized.includes('invalid current passcode')) {
                return {
                    code: 'validation',
                    message: 'Mã khóa hiện tại không đúng.',
                };
            }
            if (normalized.includes('passcode')) {
                return {
                    code: 'validation',
                    message: 'Mã khóa cần đúng 4 chữ số.',
                };
            }
            if (normalized.includes('password')) {
                return {
                    code: 'validation',
                    message: 'Mật khẩu từ 6 đến 72 byte (tối đa 72 byte UTF-8).',
                };
            }
            if (normalized.includes('school_id')) {
                return {
                    code: 'validation',
                    message: 'Chọn trường.',
                };
            }
            if (normalized.includes('resolution note')) {
                return {
                    code: 'validation',
                    message: 'Nhập kết quả xử lý trước khi đóng vụ việc.',
                };
            }
            if (normalized.includes('only closed cases can be reopened')) {
                return {
                    code: 'validation',
                    message: 'Chỉ có thể mở lại hồ sơ đã đóng.',
                };
            }
            if (normalized.includes('only closed cases can be deleted')) {
                return {
                    code: 'validation',
                    message: 'Chỉ có thể xóa hồ sơ đã đóng.',
                };
            }
            if (normalized.includes('confirm_case_code')) {
                return {
                    code: 'validation',
                    message: 'Mã hồ sơ xác nhận không khớp.',
                };
            }
            if (normalized.includes('transition')) {
                return {
                    code: 'validation',
                    message: 'Không chuyển được sang trạng thái này.',
                };
            }
            if (normalized.includes('cannot add yourself')) {
                return {
                    code: 'validation',
                    message: 'Đây là mã kết bạn của chính bạn.',
                };
            }
            if (normalized.includes('already friends')) {
                return {
                    code: 'validation',
                    message: 'Hai bạn đã là bạn bè.',
                };
            }
            if (normalized.includes('friend request already pending')) {
                return {
                    code: 'validation',
                    message: 'Đã có lời mời kết bạn đang chờ.',
                };
            }
            if (normalized.includes('cannot accept own friend request')) {
                return {
                    code: 'validation',
                    message: 'Không thể tự chấp nhận lời mời của chính bạn.',
                };
            }
            if (normalized.includes('friend_code') || normalized.includes('friend code')) {
                return {
                    code: 'validation',
                    message: 'Mã kết bạn không hợp lệ.',
                };
            }
            if (normalized.includes('maximum friendships limit')) {
                return {
                    code: 'validation',
                    message: 'Đã đạt giới hạn số lượng bạn bè.',
                };
            }
            if (normalized.includes('message must be at most')) {
                const limitMatch = normalized.match(/message must be at most\s+(\d+)/);
                const limitValue = limitMatch ? Number.parseInt(limitMatch[1], 10) : 2000;
                const formattedLimit = Number.isFinite(limitValue)
                    ? limitValue.toLocaleString('vi-VN')
                    : '2.000';
                return {
                    code: 'validation',
                    message: `Tin nhắn tối đa ${formattedLimit} ký tự.`,
                };
            }
            if (normalized.includes('message body contains invalid characters')) {
                return {
                    code: 'validation',
                    message: 'Tin nhắn chứa ký tự không hợp lệ.',
                };
            }
            if (normalized.includes('maximum attachments per case')) {
                return {
                    code: 'validation',
                    message: 'Hồ sơ đã đạt số lượng tệp đính kèm tối đa.',
                };
            }
            return {
                code: 'validation',
                message: 'Dữ liệu không hợp lệ.',
            };
        case 413:
            return {
                code: 'validation',
                message: 'Tệp vượt quá 5 MB.',
            };
        case 422:
            if (normalized.includes('invalid passcode for passkey revocation')) {
                return {
                    code: 'validation',
                    message: 'Mã khóa không đúng. Không thể xóa passkey.',
                };
            }
            return {
                code: 'validation',
                message: 'Dữ liệu không hợp lệ.',
            };
        case 503:
            if (normalized.includes('ai companion')) {
                return {
                    code: 'server',
                    message: 'Trợ lý AI đang bận. Thử lại sau.',
                };
            }
            return {
                code: 'server',
                message: 'Lỗi máy chủ. Thử lại sau.',
            };
        default:
            if (status >= 500) {
                return {
                    code: 'server',
                    message: 'Lỗi máy chủ. Thử lại sau.',
                };
            }
            return {
                code: 'validation',
                message: rawMessage || 'Yêu cầu thất bại.',
            };
    }
}

export function shapeCounselorCasePatch(patch: CounselorCasePatch): CounselorCasePatch {
    const shaped: CounselorCasePatch = {};

    if (patch.status !== undefined) {
        shaped.status = patch.status;
    }
    if (patch.lane !== undefined) {
        shaped.lane = patch.lane;
    }
    if (patch.lane_reason !== undefined && patch.lane_reason.trim() !== '') {
        shaped.lane_reason = patch.lane_reason.trim();
    }
    if (patch.assigned_to !== undefined) {
        shaped.assigned_to = patch.assigned_to.trim();
    }
    if (patch.resolution_note !== undefined) {
        shaped.resolution_note = patch.resolution_note.trim();
    }
    if (patch.flagged_unreliable !== undefined) {
        shaped.flagged_unreliable = patch.flagged_unreliable;
    }
    if (patch.escalated_to_school !== undefined) {
        shaped.escalated_to_school = patch.escalated_to_school;
    }

    return shaped;
}

export interface ApiClientOptions {
    baseUrl?: string;
    fetch?: typeof fetch;
    storage?: TokenStorage;
    onUnauthorized?: (reason?: string) => void;
    requestTimeoutMs?: number;
    extendedRequestTimeoutMs?: number;
}

export class ApiClient {
    private static readonly ETAG_CACHE_LIMIT = 64;
    private static readonly FRIEND_LOOKUP_CACHE_TTL_MS = 2000;
    private static readonly FRIEND_LOOKUP_CACHE_LIMIT = 16;
    private readonly baseUrl: string;
    private readonly fetchClient: typeof fetch;
    private readonly storage: TokenStorage;
    private readonly requestTimeoutMs: number;
    private readonly extendedRequestTimeoutMs: number;
    private readonly fallbackStorage = new MemoryStorage();
    private readonly etagCache = new Map<string, { etag: string; data: unknown }>();
    private readonly friendLookupCache = new Map<
        string,
        { result: FriendLookupResult; expiresAt: number }
    >();
    private friendLookupEpoch = 0;
    private sessionEpoch = 0;
    private responseCacheEpoch = 0;
    private requestSequence = 0;
    private readonly mutationSequenceByPrefix = new Map<string, number>();
    private readonly inFlightGets = new Map<
        string,
        { path: string; promise: Promise<unknown>; signal?: AbortSignal }
    >();
    private onUnauthorized?: (reason?: string) => void;

    constructor(options: ApiClientOptions = {}) {
        this.baseUrl = (options.baseUrl ?? '').replace(/\/+$/, '');
        this.fetchClient = options.fetch ?? resolveDefaultFetch();
        this.storage = options.storage ?? getDefaultStorage();
        this.requestTimeoutMs = options.requestTimeoutMs ?? DEFAULT_REQUEST_TIMEOUT_MS;
        this.extendedRequestTimeoutMs =
            options.extendedRequestTimeoutMs ?? EXTENDED_REQUEST_TIMEOUT_MS;
        this.onUnauthorized = options.onUnauthorized;
    }

    setUnauthorizedHandler(handler?: (reason?: string) => void): void {
        this.onUnauthorized = handler;
    }

    expireSession(authToken: string, reason?: string): void {
        if (this.getToken() !== authToken) {
            return;
        }
        this.clearToken();
        this.onUnauthorized?.(reason);
    }

    getToken(): string | null {
        const fallbackToken = this.fallbackStorage.getItem(TOKEN_STORAGE_KEY);
        if (fallbackToken && fallbackToken.trim() !== '') {
            return fallbackToken;
        }
        try {
            const token = this.storage.getItem(TOKEN_STORAGE_KEY);
            return token && token.trim() !== '' ? token : null;
        } catch {
            return null;
        }
    }

    getSessionEpoch(): number {
        return this.sessionEpoch;
    }

    setToken(token: string): void {
        if (token.trim() === '') {
            this.clearToken();
            return;
        }
        if (this.getToken() !== token) {
            this.responseCacheEpoch += 1;
            this.mutationSequenceByPrefix.clear();
            this.etagCache.clear();
            this.inFlightGets.clear();
            this.clearFriendLookupCache();
        }
        this.sessionEpoch += 1;
        try {
            this.storage.setItem(TOKEN_STORAGE_KEY, token);
            this.fallbackStorage.removeItem(TOKEN_STORAGE_KEY);
        } catch {
            try {
                this.storage.removeItem(TOKEN_STORAGE_KEY);
            } catch {
            }
            this.fallbackStorage.setItem(TOKEN_STORAGE_KEY, token);
        }
    }

    clearToken(): void {
        this.sessionEpoch += 1;
        this.responseCacheEpoch += 1;
        this.mutationSequenceByPrefix.clear();
        this.etagCache.clear();
        this.inFlightGets.clear();
        this.clearFriendLookupCache();
        this.fallbackStorage.removeItem(TOKEN_STORAGE_KEY);
        try {
            this.storage.removeItem(TOKEN_STORAGE_KEY);
        } catch {
        }
    }

    clearResponseCache(): void {
        this.responseCacheEpoch += 1;
        this.etagCache.clear();
        this.inFlightGets.clear();
        this.clearFriendLookupCache();
    }

    private clearFriendLookupCache(): void {
        this.friendLookupEpoch += 1;
        this.friendLookupCache.clear();
    }

    private setFriendLookupCacheEntry(key: string, result: FriendLookupResult): void {
        const now = Date.now();
        if (this.friendLookupCache.has(key)) {
            this.friendLookupCache.delete(key);
        } else {
            for (const [entryKey, entry] of this.friendLookupCache) {
                if (entry.expiresAt <= now) {
                    this.friendLookupCache.delete(entryKey);
                }
            }
            while (this.friendLookupCache.size >= ApiClient.FRIEND_LOOKUP_CACHE_LIMIT) {
                const oldestKey = this.friendLookupCache.keys().next().value;
                if (oldestKey === undefined) {
                    break;
                }
                this.friendLookupCache.delete(oldestKey);
            }
        }
        this.friendLookupCache.set(key, {
            result,
            expiresAt: now + ApiClient.FRIEND_LOOKUP_CACHE_TTL_MS,
        });
    }

    private setEtagCacheEntry(key: string, etag: string, data: unknown): void {
        if (this.etagCache.has(key)) {
            this.etagCache.delete(key);
        } else if (this.etagCache.size >= ApiClient.ETAG_CACHE_LIMIT) {
            const oldestKey = this.etagCache.keys().next().value;
            if (oldestKey !== undefined) {
                this.etagCache.delete(oldestKey);
            }
        }
        this.etagCache.set(key, { etag, data });
    }

    async login(username: string, password: string): Promise<AuthResponse> {
        const auth = await retryOnceWhenBusy(() => this.request<AuthResponse>('/api/auth/login', {
            method: 'POST',
            body: { username, password },
            requiresAuth: false,
        }));
        this.setToken(auth.token);
        return auth;
    }

    async logout(): Promise<void> {
        const capturedToken = this.getToken();
        this.clearToken();
        const logoutEpoch = this.sessionEpoch;
        if (!capturedToken) {
            return;
        }
        let unsubscribeTimerId: ReturnType<typeof setTimeout> | null = null;
        try {
            const unsubscribePromise = import('../notifications/webPush')
                .then(({ unsubscribeWebPush }) =>
                    unsubscribeWebPush(this, {
                        suppressUnauthorizedCallback: true,
                        timeoutMs: LOGOUT_STEP_TIMEOUT_MS,
                        authToken: capturedToken,
                        shouldContinue: () => this.sessionEpoch === logoutEpoch,
                    }),
                )
                .catch(() => {});
            const unsubscribeTimeoutPromise = new Promise<void>((resolve) => {
                unsubscribeTimerId = setTimeout(resolve, LOGOUT_STEP_TIMEOUT_MS);
            });
            await Promise.race([unsubscribePromise, unsubscribeTimeoutPromise]);
        } finally {
            if (unsubscribeTimerId !== null) {
                clearTimeout(unsubscribeTimerId);
            }
        }
        try {
            await this.request<{ status: string }>('/api/auth/logout', {
                method: 'POST',
                requiresAuth: true,
                suppressUnauthorizedCallback: true,
                timeoutMs: LOGOUT_STEP_TIMEOUT_MS,
                authToken: capturedToken,
            });
        } catch {
        }
    }

    async me(signal?: AbortSignal): Promise<UserProfile> {
        return this.request<UserProfile>('/api/me', { signal, useEtagCache: true });
    }

    async setPasscode(payload: SetPasscodeRequest): Promise<UserProfile> {
        return this.request<UserProfile>('/api/me/passcode', {
            method: 'PUT',
            body: payload,
        });
    }

    async verifyPasscode(passcode: string): Promise<VerifyPasscodeResponse> {
        return this.request<VerifyPasscodeResponse>('/api/me/passcode/verify', {
            method: 'POST',
            body: { passcode },
        });
    }

    async beginPasskey<T>(action: 'register' | 'unlock', signal: AbortSignal, passcode?: string) {
        return this.request<{ id: string; options: { publicKey: T } }>(`/api/me/passkey/${action}/options`, {
            method: 'POST',
            body: { passcode },
            signal,
        });
    }

    async finishPasskey(action: 'register' | 'unlock', id: string, credential: object, signal: AbortSignal) {
        return this.request<VerifyPasscodeResponse>(`/api/me/passkey/${action}/verify`, {
            method: 'POST',
            body: { id, credential },
            signal,
        });
    }

    async deletePasskeys(passcode?: string, signal?: AbortSignal): Promise<{ status: string }> {
        return this.request<{ status: string }>('/api/me/passkeys', {
            method: 'DELETE',
            body: passcode !== undefined ? { passcode } : undefined,
            signal,
        });
    }

    async listAdminSchools(signal?: AbortSignal): Promise<School[]> {
        return this.request<School[]>('/api/admin/schools', { signal, useEtagCache: true });
    }

    async createAdminSchool(payload: CreateSchoolRequest): Promise<CreateSchoolResponse> {
        return this.request<CreateSchoolResponse>('/api/admin/schools', {
            method: 'POST',
            body: payload,
        });
    }

    async updateAdminSchool(schoolId: string, payload: UpdateSchoolRequest): Promise<School> {
        return this.request<School>(`/api/admin/schools/${encodeURIComponent(schoolId)}`, {
            method: 'PATCH',
            body: payload,
        });
    }

    async listAdminInvites(schoolId?: string, signal?: AbortSignal): Promise<InviteCode[]> {
        const trimmed = schoolId?.trim() ?? '';
        const path = trimmed
            ? `/api/admin/invites?school_id=${encodeURIComponent(trimmed)}`
            : '/api/admin/invites';
        return this.request<InviteCode[]>(path, { signal, useEtagCache: true });
    }

    async createAdminSchoolInvite(
        schoolId: string,
        payload: CreateInviteCodeRequest,
    ): Promise<InviteCode> {
        return this.request<InviteCode>(
            `/api/admin/schools/${encodeURIComponent(schoolId)}/invites`,
            {
                method: 'POST',
                body: payload,
            },
        );
    }

    async listAdminUsers(
        filtersOrSignal?: { role?: string; school_id?: string } | AbortSignal,
        signal?: AbortSignal,
    ): Promise<AdminManagedUser[]> {
        let filters: { role?: string; school_id?: string } | undefined;
        let effectiveSignal: AbortSignal | undefined = signal;
        if (filtersOrSignal instanceof AbortSignal) {
            effectiveSignal = filtersOrSignal;
        } else {
            filters = filtersOrSignal;
        }
        const params = new URLSearchParams();
        if (filters?.role && filters.role.trim() !== '') {
            params.set('role', filters.role.trim());
        }
        if (filters?.school_id && filters.school_id.trim() !== '') {
            params.set('school_id', filters.school_id.trim());
        }
        const query = params.toString();
        const path = query ? `/api/admin/users?${query}` : '/api/admin/users';
        return this.request<AdminManagedUser[]>(path, {
            signal: effectiveSignal,
            useEtagCache: true,
        });
    }

    async createAdminUser(payload: CreateAdminUserRequest): Promise<AdminManagedUser> {
        return this.request<AdminManagedUser>('/api/admin/users', {
            method: 'POST',
            body: payload,
        });
    }

    async updateAdminUserStatus(userId: string, status: UserStatus): Promise<AdminManagedUser> {
        return this.request<AdminManagedUser>(
            `/api/admin/users/${encodeURIComponent(userId)}/status`,
            {
                method: 'PATCH',
                body: { status },
            },
        );
    }

    async resetAdminUserPassword(userId: string, password: string): Promise<AdminManagedUser> {
        return this.request<AdminManagedUser>(
            `/api/admin/users/${encodeURIComponent(userId)}/reset-password`,
            {
                method: 'POST',
                body: { password },
            },
        );
    }

    async setAdminCounselorSchools(userId: string, schoolIds: string[]): Promise<AdminManagedUser> {
        return this.request<AdminManagedUser>(
            `/api/admin/users/${encodeURIComponent(userId)}/schools`,
            {
                method: 'PUT',
                body: { school_ids: schoolIds },
            },
        );
    }

    async listCounselorSchools(signal?: AbortSignal): Promise<School[]> {
        return this.request<School[]>('/api/counselor/schools', { signal, useEtagCache: true });
    }

    async listCounselorCases(
        filter: CounselorCaseFilter = {},
        signal?: AbortSignal,
    ): Promise<CaseItem[]> {
        const params = new URLSearchParams();
        if (filter.school_id && filter.school_id.trim() !== '') {
            params.set('school_id', filter.school_id.trim());
        }
        if (filter.lane) {
            params.set('lane', filter.lane);
        }
        if (filter.status) {
            params.set('status', filter.status);
        }
        if (typeof filter.limit === 'number' && Number.isFinite(filter.limit) && filter.limit > 0) {
            params.set('limit', String(Math.floor(filter.limit)));
        }
        if (typeof filter.offset === 'number' && Number.isFinite(filter.offset) && filter.offset > 0) {
            params.set('offset', String(Math.floor(filter.offset)));
        }
        const afterId = filter.after_id?.trim() ?? '';
        if (afterId) {
            params.set('after_id', afterId);
        }
        const query = params.toString();
        const path = query ? `/api/counselor/cases?${query}` : '/api/counselor/cases';
        return this.request<CaseItem[]>(path, { signal, useEtagCache: !afterId });
    }

    async getCounselorCase(
        caseId: string,
        signal?: AbortSignal,
        options?: { skipCache?: boolean },
    ): Promise<CaseDetail> {
        return this.request<CaseDetail>(`/api/counselor/cases/${encodeURIComponent(caseId)}`, {
            signal,
            useEtagCache: true,
            skipCache: options?.skipCache,
        });
    }

    async patchCounselorCase(caseId: string, patch: CounselorCasePatch): Promise<CaseItem> {
        return this.request<CaseItem>(`/api/counselor/cases/${encodeURIComponent(caseId)}`, {
            method: 'PATCH',
            body: shapeCounselorCasePatch(patch),
        });
    }

    async sendCounselorMessage(caseId: string, body: string): Promise<CaseMessage> {
        return this.request<CaseMessage>(
            `/api/counselor/cases/${encodeURIComponent(caseId)}/messages`,
            {
                method: 'POST',
                body: { body },
            },
        );
    }

    async listSchoolCases(signal?: AbortSignal, schoolId?: string): Promise<CaseItem[]> {
        const trimmedSchool = schoolId?.trim() ?? '';
        const path = trimmedSchool
            ? `/api/school/cases?school_id=${encodeURIComponent(trimmedSchool)}`
            : '/api/school/cases';
        return this.request<CaseItem[]>(path, { signal, useEtagCache: true });
    }

    async getSchoolCase(
        caseId: string,
        signal?: AbortSignal,
        options?: { skipCache?: boolean },
    ): Promise<CaseDetail> {
        return this.request<CaseDetail>(`/api/school/cases/${encodeURIComponent(caseId)}`, {
            signal,
            useEtagCache: true,
            skipCache: options?.skipCache,
        });
    }

    async sendSchoolMessage(caseId: string, body: string): Promise<CaseMessage> {
        return this.request<CaseMessage>(
            `/api/school/cases/${encodeURIComponent(caseId)}/messages`,
            {
                method: 'POST',
                body: { body },
            },
        );
    }

    async getSchoolHeatmap(
        days?: number,
        schoolId?: string,
        signal?: AbortSignal,
    ): Promise<SchoolHeatmap> {
        const params = new URLSearchParams();
        if (schoolId && schoolId.trim() !== '') {
            params.set('school_id', schoolId.trim());
        }
        if (days !== undefined && days > 0) {
            params.set('days', String(days));
        }
        const query = params.toString();
        const path = query ? `/api/school/heatmap?${query}` : '/api/school/heatmap';
        return this.request<SchoolHeatmap>(path, { signal, useEtagCache: true });
    }

    async getSchoolMoodSummary(
        params: { school_id?: string; days?: number } = {},
        signal?: AbortSignal,
    ): Promise<SchoolMoodSummary> {
        const search = new URLSearchParams();
        if (params.school_id && params.school_id.trim() !== '') {
            search.set('school_id', params.school_id.trim());
        }
        if (params.days !== undefined && params.days > 0) {
            search.set('days', String(params.days));
        }
        const query = search.toString();
        const path = query ? `/api/school/mood-summary?${query}` : '/api/school/mood-summary';
        return this.request<SchoolMoodSummary>(path, { signal, useEtagCache: true });
    }

    async registerStudent(payload: RegisterStudentRequest): Promise<AuthResponse> {
        const auth = await this.request<AuthResponse>('/api/auth/register-student', {
            method: 'POST',
            body: payload,
            requiresAuth: false,
        });
        this.setToken(auth.token);
        return auth;
    }

    async updatePreferences(preferences: UserPreferences): Promise<UserProfile> {
        return this.request<UserProfile>('/api/me/preferences', { method: 'PATCH', body: preferences });
    }

    async getVAPIDPublicKey(): Promise<string> {
        const res = await this.request<{ public_key?: string }>('/api/push/vapid-public-key');
        return typeof res.public_key === 'string' ? res.public_key : '';
    }

    async upsertPushSubscription(subscription: PushSubscriptionInput): Promise<void> {
        await this.request<{ status: string }>('/api/push/subscriptions', {
            method: 'POST',
            body: subscription,
        });
    }

    async deletePushSubscription(
        endpoint: string,
        options?: {
            suppressUnauthorizedCallback?: boolean;
            timeoutMs?: number;
            authToken?: string;
        },
    ): Promise<void> {
        await this.request<{ status: string }>('/api/push/subscriptions', {
            method: 'DELETE',
            body: { endpoint },
            suppressUnauthorizedCallback: options?.suppressUnauthorizedCallback,
            timeoutMs: options?.timeoutMs,
            authToken: options?.authToken,
        });
    }

    async listStudentCases(signal?: AbortSignal): Promise<CaseItem[]> {
        return this.request<CaseItem[]>('/api/cases', { signal, useEtagCache: true });
    }

    async createStudentCase(payload: CreateCaseRequest): Promise<CaseItem> {
        return this.request<CaseItem>('/api/cases', { method: 'POST', body: payload });
    }

    async getStudentCase(caseId: string, signal?: AbortSignal): Promise<CaseDetail> {
        return this.request<CaseDetail>(`/api/cases/${encodeURIComponent(caseId)}`, {
            signal,
            useEtagCache: true,
        });
    }

    async closeStudentCase(caseId: string, note = ''): Promise<CaseItem> {
        const trimmed = note.trim();
        return this.request<CaseItem>(`/api/cases/${encodeURIComponent(caseId)}/close`, {
            method: 'POST',
            body: trimmed ? { note: trimmed } : {},
        });
    }

    async reopenStudentCase(caseId: string, input: ReopenCaseRequest = {}): Promise<CaseDetail> {
        const trimmed = (input.note ?? '').trim();
        const body: ReopenCaseRequest = {};
        if (trimmed) {
            body.note = trimmed;
        }
        if (input.imminent_danger) {
            body.imminent_danger = true;
        }
        return this.request<CaseDetail>(`/api/cases/${encodeURIComponent(caseId)}/reopen`, {
            method: 'POST',
            body,
        });
    }

    async deleteStudentCase(
        caseId: string,
        confirmCaseCode: string,
    ): Promise<{ status: string; case_id: string; case_code: string }> {
        const trimmedCode = confirmCaseCode.trim();
        return this.request<{ status: string; case_id: string; case_code: string }>(
            `/api/cases/${encodeURIComponent(caseId)}`,
            {
                method: 'DELETE',
                body: { confirm_case_code: trimmedCode },
            },
        );
    }

    async sendStudentMessage(caseId: string, body: string): Promise<CaseMessage> {
        return this.request<CaseMessage>(`/api/cases/${encodeURIComponent(caseId)}/messages`, {
            method: 'POST',
            body: { body },
        });
    }

    async addStudentAttachmentMetadata(
        caseId: string,
        payload: AttachmentMetadataRequest,
    ): Promise<CaseAttachment> {
        return this.request<CaseAttachment>(`/api/cases/${encodeURIComponent(caseId)}/attachments`, {
            method: 'POST',
            body: payload,
        });
    }

    async uploadStudentAttachmentFile(
        caseId: string,
        file: Blob,
        filename: string,
        payload: AttachmentMetadataRequest,
    ): Promise<CaseAttachment> {
        const form = new FormData();
        if (payload.mime_type) form.append('mime_type', payload.mime_type);
        if (payload.metadata_note) form.append('metadata_note', payload.metadata_note);
        if (payload.sha256_hash) form.append('sha256_hash', payload.sha256_hash);
        form.append('sensitive_under_18', payload.sensitive_under_18 ? 'true' : 'false');
        form.append('file', file, filename || 'evidence');
        return this.request<CaseAttachment>(`/api/cases/${encodeURIComponent(caseId)}/attachments`, {
            method: 'POST',
            formData: form,
        });
    }

    async createMoodCheckin(payload: MoodCheckinRequest): Promise<MoodCheckinResult> {
        return this.request<MoodCheckinResult>('/api/checkins', { method: 'POST', body: payload });
    }

    async listMoodCheckins(signal?: AbortSignal): Promise<MoodCheckin[]> {
        const res = await this.request<{ checkins: MoodCheckin[] | null }>('/api/checkins', {
            signal,
            useEtagCache: true,
        });
        return res.checkins ?? [];
    }

    async createWHO5(payload: WHO5Request): Promise<WHO5Result> {
        return this.request<WHO5Result>('/api/assessments/who5', { method: 'POST', body: payload });
    }

    async listWHO5(signal?: AbortSignal): Promise<WHO5Assessment[]> {
        const res = await this.request<{ assessments: WHO5Assessment[] | null }>(
            '/api/assessments/who5',
            { signal, useEtagCache: true },
        );
        return res.assessments ?? [];
    }

    async analyzeWHO5(assessmentId: string, signal?: AbortSignal): Promise<WHO5AnalysisResult> {
        return this.request<WHO5AnalysisResult>(
            `/api/assessments/who5/${encodeURIComponent(assessmentId)}/analyze`,
            { method: 'POST', signal },
        );
    }

    async aiTurn(payload: AITurnRequest, signal?: AbortSignal): Promise<AITurnResponse> {
        return this.request<AITurnResponse>('/api/ai/turn', { method: 'POST', body: payload, signal });
    }

    async lookupFriend(code: string, signal?: AbortSignal): Promise<FriendLookupResult> {
        const normalized = code.trim().toUpperCase();
        const authToken = this.getToken();
        if (authToken) {
            if (signal?.aborted) {
                throw new DOMException('Aborted', 'AbortError');
            }
            const cacheKey = `${authToken}:${normalized}`;
            const cached = this.friendLookupCache.get(cacheKey);
            if (cached) {
                if (cached.expiresAt > Date.now()) {
                    return cached.result;
                }
                this.friendLookupCache.delete(cacheKey);
            }
        }
        const lookupEpoch = this.friendLookupEpoch;
        const result = await this.request<FriendLookupResult>(
            `/api/friends/lookup?code=${encodeURIComponent(normalized)}`,
            { signal },
        );
        if (
            authToken &&
            this.getToken() === authToken &&
            this.friendLookupEpoch === lookupEpoch
        ) {
            this.setFriendLookupCacheEntry(`${authToken}:${normalized}`, result);
        }
        return result;
    }

    async listFriends(
        signal?: AbortSignal,
        options?: { skipCache?: boolean },
    ): Promise<FriendEntry[]> {
        const res = await this.request<{ friends: FriendEntry[] | null }>('/api/friends', {
            signal,
            useEtagCache: true,
            skipCache: options?.skipCache,
        });
        return res.friends ?? [];
    }

    async sendFriendRequest(friendCode: string): Promise<FriendEntry> {
        return this.request<FriendEntry>('/api/friends/requests', {
            method: 'POST',
            body: { friend_code: friendCode.trim().toUpperCase() },
        });
    }

    async acceptFriendRequest(friendshipId: string): Promise<FriendEntry> {
        return this.request<FriendEntry>(`/api/friends/${encodeURIComponent(friendshipId)}/accept`, {
            method: 'POST',
        });
    }

    async deleteFriendship(friendshipId: string): Promise<{ status: string }> {
        return this.request<{ status: string }>(`/api/friends/${encodeURIComponent(friendshipId)}`, {
            method: 'DELETE',
        });
    }

    async listFriendMessages(
        friendshipId: string,
        limit = 100,
        signal?: AbortSignal,
        options?: { afterId?: string; beforeId?: string; skipCache?: boolean },
    ): Promise<FriendMessagesResponse> {
        const params = new URLSearchParams();
        params.set('limit', String(limit));
        const afterId = options?.afterId?.trim() ?? '';
        const beforeId = options?.beforeId?.trim() ?? '';
        if (afterId) {
            params.set('after_id', afterId);
        }
        if (beforeId) {
            params.set('before_id', beforeId);
        }
        const path = `/api/friends/${encodeURIComponent(friendshipId)}/messages?${params.toString()}`;
        const res = await this.request<{
            friendship: FriendEntry;
            messages: FriendMessage[] | null;
            has_more?: boolean;
        }>(path, {
            signal,
            useEtagCache: !afterId && !beforeId,
            skipCache: options?.skipCache,
        });
        return {
            friendship: res.friendship,
            messages: res.messages ?? [],
            ...(res.has_more !== undefined ? { has_more: res.has_more } : {}),
        };
    }

    async sendFriendMessage(friendshipId: string, body: string, replyToMessageId?: string): Promise<FriendMessage> {
        return this.request<FriendMessage>(
            `/api/friends/${encodeURIComponent(friendshipId)}/messages`,
            {
                method: 'POST',
                body: { body, ...(replyToMessageId ? { reply_to_message_id: replyToMessageId } : {}) },
            },
        );
    }

    async recallFriendMessage(friendshipId: string, messageId: string): Promise<FriendMessage> {
        return this.request<FriendMessage>(
            `/api/friends/${encodeURIComponent(friendshipId)}/messages/${encodeURIComponent(messageId)}`,
            {
                method: 'DELETE',
            },
        );
    }

    async toggleFriendMessageReaction(
        friendshipId: string,
        messageId: string,
        emoji: string,
    ): Promise<FriendMessageReactionResult> {
        return this.request<FriendMessageReactionResult>(
            `/api/friends/${encodeURIComponent(friendshipId)}/messages/${encodeURIComponent(messageId)}/reaction`,
            {
                method: 'PUT',
                body: { emoji },
            },
        );
    }

    async sendFriendTyping(friendshipId: string, isTyping: boolean): Promise<void> {
        await this.request<void>(
            `/api/friends/${encodeURIComponent(friendshipId)}/typing`,
            {
                method: 'POST',
                body: { is_typing: isTyping },
                suppressUnauthorizedCallback: true,
            },
        );
    }

    private awaitWithSignal<T>(promise: Promise<T>, signal?: AbortSignal): Promise<T> {
        if (!signal) {
            return promise;
        }
        if (signal.aborted) {
            return Promise.reject(new DOMException('Aborted', 'AbortError'));
        }
        return new Promise<T>((resolve, reject) => {
            const onAbort = () => {
                reject(new DOMException('Aborted', 'AbortError'));
            };
            signal.addEventListener('abort', onAbort, { once: true });
            promise.then(
                (value) => {
                    signal.removeEventListener('abort', onAbort);
                    resolve(value);
                },
                (error: unknown) => {
                    signal.removeEventListener('abort', onAbort);
                    reject(error);
                },
            );
        });
    }

    private clearInFlightGetsForMutation(mutationPath: string): void {
        const prefixes = getInvalidationPrefixesForMutation(mutationPath);
        if (prefixes.length === 0) {
            return;
        }
        const mutationSequence = ++this.requestSequence;
        for (const prefix of prefixes) {
            this.mutationSequenceByPrefix.set(prefix, mutationSequence);
        }
        if (prefixes.includes('/api/friends')) {
            this.clearFriendLookupCache();
        }
        if (this.inFlightGets.size === 0) {
            return;
        }
        for (const [key, entry] of this.inFlightGets) {
            const entryPath = entry.path.split('?')[0];
            if (
                prefixes.some(
                    (prefix) => entryPath === prefix || entryPath.startsWith(`${prefix}/`),
                )
            ) {
                this.inFlightGets.delete(key);
            }
        }
    }

    private canCommitEtagCache(
        requestPath: string,
        clearEpochAtStart: number,
        requestSequence: number,
        requiresAuth: boolean,
        authToken: string | null,
    ): boolean {
        if (this.responseCacheEpoch !== clearEpochAtStart) {
            return false;
        }
        if (requiresAuth && this.getToken() !== authToken) {
            return false;
        }
        if (this.mutationSequenceByPrefix.size === 0) {
            return true;
        }
        const pathname = requestPath.split('?')[0];
        for (const [prefix, mutationSequence] of this.mutationSequenceByPrefix) {
            if (
                mutationSequence > requestSequence &&
                (pathname === prefix || pathname.startsWith(`${prefix}/`))
            ) {
                return false;
            }
        }
        return true;
    }

    private resolveTimeoutMs(path: string, formData?: FormData, overrideMs?: number): number {
        if (overrideMs !== undefined) {
            return overrideMs;
        }
        const pathname = path.split('?')[0];
        if (
            formData ||
            pathname === '/api/ai/turn' ||
            (pathname.startsWith('/api/assessments/who5/') && pathname.endsWith('/analyze'))
        ) {
            return this.extendedRequestTimeoutMs;
        }
        return this.requestTimeoutMs;
    }

    private async request<T>(
        path: string,
        options: {
            method?: string;
            body?: unknown;
            formData?: FormData;
            requiresAuth?: boolean;
            suppressUnauthorizedCallback?: boolean;
            signal?: AbortSignal;
            useEtagCache?: boolean;
            skipCache?: boolean;
            timeoutMs?: number;
            authToken?: string;
        } = {},
    ): Promise<T> {
        const requiresAuth = options.requiresAuth ?? true;
        const method = options.method ?? 'GET';
        let authToken: string | null = null;

        if (requiresAuth) {
            authToken = options.authToken ?? this.getToken();
            if (!authToken) {
                throw new ApiError(401, 'unauthorized', 'Chưa đăng nhập.');
            }
        }

        const canDedup = method === 'GET' && !options.skipCache;
        const dedupKey = canDedup
            ? `${requiresAuth ? authToken ?? '' : 'anon'}:${path}`
            : null;

        if (dedupKey) {
            const existing = this.inFlightGets.get(dedupKey);
            if (existing && !existing.signal?.aborted) {
                if (options.signal?.aborted) {
                    throw new DOMException('Aborted', 'AbortError');
                }
                try {
                    const shared = await this.awaitWithSignal(existing.promise, options.signal);
                    return shared as T;
                } catch (error) {
                    const abortedByOtherCaller =
                        error instanceof Error &&
                        error.name === 'AbortError' &&
                        !options.signal?.aborted &&
                        Boolean(existing.signal?.aborted);
                    if (!abortedByOtherCaller) {
                        throw error;
                    }
                }
            }
        }

        const isMutation = method !== 'GET' && method !== 'HEAD';
        if (isMutation) {
            this.clearInFlightGetsForMutation(path);
        }

        const runPromise = this.executeRequest<T>(path, options, method, authToken);
        if (dedupKey) {
            const entry = { path, promise: runPromise, signal: options.signal };
            this.inFlightGets.set(dedupKey, entry);
            const clearEntry = () => {
                if (this.inFlightGets.get(dedupKey) === entry) {
                    this.inFlightGets.delete(dedupKey);
                }
            };
            runPromise.then(clearEntry, clearEntry);
        } else if (isMutation) {
            const clearScopedInFlightGets = () => {
                this.clearInFlightGetsForMutation(path);
            };
            runPromise.then(clearScopedInFlightGets, clearScopedInFlightGets);
        }
        return runPromise;
    }

    private async executeRequest<T>(
        path: string,
        options: {
            method?: string;
            body?: unknown;
            formData?: FormData;
            requiresAuth?: boolean;
            suppressUnauthorizedCallback?: boolean;
            signal?: AbortSignal;
            useEtagCache?: boolean;
            skipCache?: boolean;
            timeoutMs?: number;
            authToken?: string;
        },
        method: string,
        authToken: string | null,
    ): Promise<T> {
        const requiresAuth = options.requiresAuth ?? true;
        const canUseEtagCache = Boolean(options.useEtagCache && method === 'GET');
        const clearEpochAtStart = this.responseCacheEpoch;
        const requestSequence = ++this.requestSequence;
        const etagKey = canUseEtagCache
            ? `${requiresAuth ? authToken ?? '' : 'anon'}:${path}`
            : null;
        const cachedEntry =
            etagKey && !options.skipCache ? this.etagCache.get(etagKey) : undefined;
        const headers: Record<string, string> = {
            Accept: 'application/json',
        };

        if (options.body !== undefined) {
            headers['Content-Type'] = 'application/json';
        }

        if (cachedEntry) {
            headers['If-None-Match'] = cachedEntry.etag;
        }

        if (requiresAuth && authToken) {
            headers.Authorization = `Bearer ${authToken}`;
        }

        const timeoutMs = this.resolveTimeoutMs(path, options.formData, options.timeoutMs);
        const abortContext = createRequestAbortSignal(timeoutMs, options.signal);

        try {
            let response: Response;
            try {
                response = await this.fetchClient(`${this.baseUrl}${path}`, {
                    method,
                    headers,
                    body:
                        options.formData ??
                        (options.body !== undefined ? JSON.stringify(options.body) : undefined),
                    signal: abortContext.signal,
                });
            } catch (error) {
                if (abortContext.didTimeout() && !options.signal?.aborted) {
                    throw new ApiError(
                        0,
                        'network',
                        'Yêu cầu quá thời gian chờ. Kiểm tra lại mạng và thử lại.',
                    );
                }
                if (
                    options.signal?.aborted ||
                    (error instanceof Error && error.name === 'AbortError')
                ) {
                    throw error;
                }
                throw new ApiError(
                    0,
                    'network',
                    'Không kết nối được máy chủ. Kiểm tra lại mạng.',
                );
            }

            if (response.status === 304 && cachedEntry && etagKey) {
                if (
                    this.canCommitEtagCache(
                        path,
                        clearEpochAtStart,
                        requestSequence,
                        requiresAuth,
                        authToken,
                    )
                ) {
                    const refreshedEtag = response.headers.get('ETag')?.trim();
                    const activeEtag = refreshedEtag || cachedEntry.etag;
                    this.setEtagCacheEntry(etagKey, activeEtag, cachedEntry.data);
                }
                return cachedEntry.data as T;
            }

            if (!response.ok) {
                let serverMessage = '';
                let serverCode: string | undefined;
                try {
                    const errorBody = (await response.json()) as {
                        error?: unknown;
                        code?: unknown;
                    };
                    if (typeof errorBody?.error === 'string') {
                        serverMessage = errorBody.error;
                    }
                    if (typeof errorBody?.code === 'string' && errorBody.code.trim() !== '') {
                        serverCode = errorBody.code.trim();
                    }
                } catch {
                }

                const isAccountDisabled =
                    response.status === 403 &&
                    serverMessage.trim().toLowerCase() === 'account disabled';
                if (
                    (response.status === 401 || isAccountDisabled) &&
                    requiresAuth &&
                    !options.suppressUnauthorizedCallback &&
                    this.getToken() === authToken
                ) {
                    this.clearToken();
                    this.onUnauthorized?.(isAccountDisabled ? 'Tài khoản đã bị khóa.' : undefined);
                }

                const retryAfterSeconds =
                    response.status === 429
                        ? parseRetryAfterSeconds(response.headers.get('Retry-After'))
                        : undefined;
                const mapped = mapServerError(
                    response.status,
                    serverMessage,
                    retryAfterSeconds,
                    serverCode,
                );
                throw new ApiError(
                    response.status,
                    mapped.code,
                    mapped.message,
                    serverMessage,
                    retryAfterSeconds,
                    serverCode,
                );
            }

            if (response.status === 204 || response.headers.get('Content-Length') === '0') {
                return undefined as T;
            }

            try {
                const parsed = (await response.json()) as T;
                if (
                    etagKey &&
                    this.canCommitEtagCache(
                        path,
                        clearEpochAtStart,
                        requestSequence,
                        requiresAuth,
                        authToken,
                    )
                ) {
                    const responseEtag = response.headers.get('ETag')?.trim();
                    if (responseEtag) {
                        this.setEtagCacheEntry(etagKey, responseEtag, parsed);
                    } else {
                        this.etagCache.delete(etagKey);
                    }
                }
                return parsed;
            } catch (error) {
                if (abortContext.didTimeout() && !options.signal?.aborted) {
                    throw new ApiError(
                        0,
                        'network',
                        'Yêu cầu quá thời gian chờ. Kiểm tra lại mạng và thử lại.',
                    );
                }
                if (
                    options.signal?.aborted ||
                    (error instanceof Error && error.name === 'AbortError')
                ) {
                    throw error;
                }
                throw new ApiError(
                    502,
                    'server',
                    'Phản hồi từ máy chủ không hợp lệ.',
                    'invalid json response',
                );
            }
        } finally {
            abortContext.cleanup();
        }
    }
}

export const apiClient = new ApiClient();
