import { describe, expect, it, vi } from 'vitest';
import { ApiClient, ApiError, shapeCounselorCasePatch, type TokenStorage } from './client';
import { passkeyErrorMessage } from './passkeys';
import {
    areCaseDetailsEqual,
    areCaseListsEqual,
    formatShortDateVI,
    formatSLARemaining,
    formatSLARemainingFromMs,
    sortCasesByPriority,
    type CaseDetail,
    type CaseItem,
} from '../types/api';

class FakeStorage implements TokenStorage {
    private map = new Map<string, string>();
    getItem(key: string): string | null {
        return this.map.get(key) ?? null;
    }
    setItem(key: string, value: string): void {
        this.map.set(key, value);
    }
    removeItem(key: string): void {
        this.map.delete(key);
    }
}

function jsonResponse(payload: unknown, status = 200): Response {
    return new Response(JSON.stringify(payload), {
        status,
        headers: { 'Content-Type': 'application/json' },
    });
}

describe('ApiClient', () => {
    it('logs in, stores token in session storage, attaches Bearer auth, and logs out cleanly', async () => {
        const storage = new FakeStorage();
        const calls: Array<{ url: string; method: string; auth: string | null; body?: string }> = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const headers = new Headers(init?.headers);
            calls.push({
                url,
                method: init?.method ?? 'GET',
                auth: headers.get('Authorization'),
                body: typeof init?.body === 'string' ? init.body : undefined,
            });

            if (url === '/api/auth/login') {
                return jsonResponse({
                    user: {
                        id: 'usr_1',
                        username: 'tvv.linh',
                        name: 'Tư vấn viên Linh',
                        role: 'counselor',
                        prefs: {},
                        status: 'active',
                    },
                    token: 'tok_abc',
                });
            }
            if (url === '/api/me') {
                return jsonResponse({
                    id: 'usr_1',
                    username: 'tvv.linh',
                    role: 'counselor',
                    prefs: {},
                    status: 'active',
                });
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse([
                    {
                        id: 'sch_1',
                        name: 'THPT Nguyễn Du',
                        level: 'thpt',
                        sla_orange_mins: 240,
                        sla_yellow_mins: 1440,
                        created_at: '2026-12-01T00:00:00Z',
                    },
                ]);
            }
            if (url === '/api/auth/logout') {
                return jsonResponse({ status: 'logged_out' });
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        const auth = await client.login('tvv.linh', 'secret123');
        expect(auth.token).toBe('tok_abc');
        expect(client.getToken()).toBe('tok_abc');

        const me = await client.me();
        expect(me.id).toBe('usr_1');

        const schools = await client.listCounselorSchools();
        expect(schools).toHaveLength(1);
        expect(schools[0].name).toBe('THPT Nguyễn Du');

        await client.logout();
        expect(client.getToken()).toBeNull();

        expect(calls[0]).toMatchObject({ url: '/api/auth/login', method: 'POST', auth: null });
        expect(calls[1]).toMatchObject({ url: '/api/me', method: 'GET', auth: 'Bearer tok_abc' });
        expect(calls[2]).toMatchObject({
            url: '/api/counselor/schools',
            method: 'GET',
            auth: 'Bearer tok_abc',
        });
        expect(calls[3]).toMatchObject({
            url: '/api/auth/logout',
            method: 'POST',
            auth: 'Bearer tok_abc',
        });
    });

    it('clears local token on logout even if server fails', async () => {
        const storage = new FakeStorage();
        const fetchMock = vi.fn<typeof fetch>(async () => jsonResponse({ error: 'internal error' }, 500));

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stale_token');

        await client.logout();
        expect(client.getToken()).toBeNull();
        expect(fetchMock).toHaveBeenCalledTimes(1);
    });

    it('expireSession clears the token and notifies only while that token is still current', () => {
        const storage = new FakeStorage();
        const onUnauthorized = vi.fn();
        const fetchMock = vi.fn<typeof fetch>(async () => jsonResponse({}));
        const client = new ApiClient({ fetch: fetchMock, storage, onUnauthorized });

        client.setToken('new_tok');
        client.expireSession('old_tok');
        expect(client.getToken()).toBe('new_tok');
        expect(onUnauthorized).not.toHaveBeenCalled();

        client.expireSession('new_tok', 'Tài khoản đã bị khóa.');
        expect(client.getToken()).toBeNull();
        expect(onUnauthorized).toHaveBeenCalledTimes(1);
        expect(onUnauthorized).toHaveBeenLastCalledWith('Tài khoản đã bị khóa.');

        client.expireSession('new_tok');
        expect(onUnauthorized).toHaveBeenCalledTimes(1);
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('maps 401/403/429/400 errors and triggers onUnauthorized for expired authenticated calls', async () => {
        const storage = new FakeStorage();
        const onUnauthorized = vi.fn();

        let nextResponse: Response = jsonResponse({ error: 'invalid username or password' }, 401);
        const fetchMock = vi.fn<typeof fetch>(async () => nextResponse);

        const client = new ApiClient({ fetch: fetchMock, storage, onUnauthorized });

        await expect(client.login('wrong', 'bad')).rejects.toMatchObject({
            name: 'ApiError',
            status: 401,
            code: 'unauthorized',
            message: 'Sai tên đăng nhập hoặc mật khẩu.',
        });
        expect(onUnauthorized).not.toHaveBeenCalled();

        nextResponse = jsonResponse({ error: 'rate limit exceeded' }, 429);
        await expect(client.login('user', 'pass')).rejects.toMatchObject({
            status: 429,
            code: 'rate_limited',
        });

        client.setToken('valid_tok');
        nextResponse = jsonResponse({ error: 'account disabled' }, 403);
        await expect(client.me()).rejects.toMatchObject({
            status: 403,
            code: 'forbidden',
            message: 'Tài khoản đã bị khóa.',
        });
        expect(client.getToken()).toBeNull();
        expect(onUnauthorized).toHaveBeenCalledTimes(1);
        expect(onUnauthorized).toHaveBeenLastCalledWith('Tài khoản đã bị khóa.');

        client.setToken('valid_tok');
        nextResponse = jsonResponse({ error: 'resolution note is required to close a case' }, 400);
        await expect(
            client.patchCounselorCase('cas_1', { status: 'closed' }),
        ).rejects.toMatchObject({
            status: 400,
            code: 'validation',
            message: 'Nhập kết quả xử lý trước khi đóng vụ việc.',
        });

        nextResponse = jsonResponse({ error: 'unauthorized' }, 401);
        await expect(client.me()).rejects.toBeInstanceOf(ApiError);
        expect(client.getToken()).toBeNull();
        expect(onUnauthorized).toHaveBeenCalledTimes(2);
        expect(onUnauthorized).toHaveBeenLastCalledWith(undefined);
    });

    it('shapes CounselorCasePatch payloads and builds query params accurately', async () => {
        expect(
            shapeCounselorCasePatch({
                status: 'closed',
                lane: undefined,
                lane_reason: '   ',
                assigned_to: '  ',
                resolution_note: '  Đã hỗ trợ hòa giải xong  ',
                escalated_to_school: true,
                flagged_unreliable: false,
            }),
        ).toEqual({
            status: 'closed',
            assigned_to: '',
            resolution_note: 'Đã hỗ trợ hòa giải xong',
            escalated_to_school: true,
            flagged_unreliable: false,
        });

        const storage = new FakeStorage();
        const captured: Array<{ url: string; method: string; body?: unknown }> = [];
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            captured.push({
                url,
                method: init?.method ?? 'GET',
                body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
            });
            return jsonResponse({});
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('tok_123');

        await client.listCounselorCases({ school_id: 'sch_1', lane: 'red', status: 'new' });
        await client.listCounselorCases({
            school_id: 'sch_1',
            limit: 200,
            offset: 40,
            after_id: 'cas_9',
        });
        await client.getCounselorCase('cas_1');
        await client.patchCounselorCase('cas_1', {
            lane: 'orange',
            lane_reason: 'Xác minh không có nguy cơ tự hại tức thời',
        });
        await client.sendCounselorMessage('cas_1', 'Cô đang lắng nghe em đây.');
        await client.listSchoolCases();
        await client.getSchoolCase('cas_2');
        await client.sendSchoolMessage('cas_2', 'Nhà trường đã bố trí gặp trực tiếp.');
        await client.getSchoolHeatmap(14);
        await client.getSchoolMoodSummary({ school_id: 'sch_1', days: 30 });

        expect(captured.map((item) => `${item.method} ${item.url}`)).toEqual([
            'GET /api/counselor/cases?school_id=sch_1&lane=red&status=new',
            'GET /api/counselor/cases?school_id=sch_1&limit=200&offset=40&after_id=cas_9',
            'GET /api/counselor/cases/cas_1',
            'PATCH /api/counselor/cases/cas_1',
            'POST /api/counselor/cases/cas_1/messages',
            'GET /api/school/cases',
            'GET /api/school/cases/cas_2',
            'POST /api/school/cases/cas_2/messages',
            'GET /api/school/heatmap?days=14',
            'GET /api/school/mood-summary?school_id=sch_1&days=30',
        ]);

        expect(captured[3].body).toEqual({
            lane: 'orange',
            lane_reason: 'Xác minh không có nguy cơ tự hại tức thời',
        });
        expect(captured[4].body).toEqual({ body: 'Cô đang lắng nghe em đây.' });
        expect(captured[7].body).toEqual({ body: 'Nhà trường đã bố trí gặp trực tiếp.' });
    });

    it('forwards AbortSignal in getSchoolHeatmap and getSchoolMoodSummary and maps scoped/network errors', async () => {
        const storage = new FakeStorage();
        const seenSignals: Array<AbortSignal | undefined> = [];
        let mode: 'ok' | 'abort' | '403-scope' | '404-school' | '400-transition' | '400-name' | 'network' =
            'ok';

        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            seenSignals.push(init?.signal ?? undefined);
            if (mode === 'abort') {
                throw new DOMException('Aborted', 'AbortError');
            }
            if (mode === 'network') {
                throw new TypeError('Failed to fetch');
            }
            if (mode === '403-scope') {
                return jsonResponse({ error: 'forbidden: outside your school' }, 403);
            }
            if (mode === '404-school') {
                return jsonResponse({ error: 'school not found' }, 404);
            }
            if (mode === '400-transition') {
                return jsonResponse({ error: 'invalid status transition' }, 400);
            }
            if (mode === '400-name') {
                return jsonResponse({ error: 'name too long' }, 400);
            }
            return jsonResponse({});
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('tok_123');

        const controller = new AbortController();
        await client.getSchoolHeatmap(30, 'sch_1', controller.signal);
        await client.getSchoolMoodSummary({ school_id: 'sch_1', days: 30 }, controller.signal);
        expect(seenSignals).toHaveLength(2);
        expect(seenSignals[0]).toBeInstanceOf(AbortSignal);
        expect(seenSignals[1]).toBeInstanceOf(AbortSignal);
        expect(seenSignals[0]?.aborted).toBe(false);
        expect(seenSignals[1]?.aborted).toBe(false);

        mode = 'abort';
        controller.abort();
        expect(seenSignals[0]?.aborted).toBe(true);
        expect(seenSignals[1]?.aborted).toBe(true);
        await expect(client.getSchoolMoodSummary({ days: 7 }, controller.signal)).rejects.toMatchObject({
            name: 'AbortError',
        });

        mode = '403-scope';
        await expect(client.createAdminUser({ username: 'a', password: 'secret123', role: 'student', school_id: 'sch_2' })).rejects.toMatchObject({
            status: 403,
            code: 'forbidden',
            message: 'Chỉ thao tác được trong trường của bạn.',
        });

        mode = '404-school';
        await expect(client.getSchoolHeatmap(30, 'missing')).rejects.toMatchObject({
            status: 404,
            code: 'not_found',
            message: 'Không tìm thấy trường.',
        });

        mode = '400-transition';
        await expect(client.patchCounselorCase('cas_1', { status: 'closed' })).rejects.toMatchObject({
            status: 400,
            code: 'validation',
            message: 'Không chuyển được sang trạng thái này.',
        });

        mode = '400-name';
        await expect(
            client.createAdminUser({
                username: 'valid.user',
                name: 'x'.repeat(121),
                password: 'secret123',
                role: 'student',
                school_id: 'sch_1',
            }),
        ).rejects.toMatchObject({
            status: 400,
            code: 'validation',
            message: 'Họ tên tối đa 120 ký tự.',
        });

        mode = 'network';
        await expect(client.me()).rejects.toMatchObject({
            status: 0,
            code: 'network',
        });
    });

    it('calls admin user and school endpoints and maps provisioning errors', async () => {
        const storage = new FakeStorage();
        const captured: Array<{ url: string; method: string; body?: unknown }> = [];
        let failMode: 'none' | '403' | '409' = 'none';

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            captured.push({
                url,
                method: init?.method ?? 'GET',
                body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
            });
            if (failMode === '403') {
                return jsonResponse({ error: 'forbidden: cannot create admin accounts via web' }, 403);
            }
            if (failMode === '409') {
                return jsonResponse({ error: 'conflict: username already exists' }, 409);
            }
            return jsonResponse([]);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('admin_tok');

        await client.listAdminSchools();
        await client.createAdminSchool({ name: 'THPT Mới', level: 'thpt', sla_orange_mins: 180 });
        await client.updateAdminSchool('sch_1', { name: 'THPT Đổi Tên' });
        await client.listAdminInvites('sch_1');
        await client.createAdminSchoolInvite('sch_1', { code: 'INV01', max_uses: 25, expires_days: 30 });
        await client.listAdminUsers();
        await client.createAdminUser({
            username: 'staff.a',
            name: 'Thầy A',
            password: 'password123',
            role: 'school_staff',
            school_id: 'sch_1',
        });
        await client.updateAdminUserStatus('usr_1', 'disabled');
        await client.resetAdminUserPassword('usr_1', 'newpass123');
        await client.setAdminCounselorSchools('usr_coun', ['sch_1', 'sch_2']);
        await client.listSchoolCases(undefined, 'sch_1');
        await client.getSchoolHeatmap(30, 'sch_1');

        expect(captured.map((item) => `${item.method} ${item.url}`)).toEqual([
            'GET /api/admin/schools',
            'POST /api/admin/schools',
            'PATCH /api/admin/schools/sch_1',
            'GET /api/admin/invites?school_id=sch_1',
            'POST /api/admin/schools/sch_1/invites',
            'GET /api/admin/users',
            'POST /api/admin/users',
            'PATCH /api/admin/users/usr_1/status',
            'POST /api/admin/users/usr_1/reset-password',
            'PUT /api/admin/users/usr_coun/schools',
            'GET /api/school/cases?school_id=sch_1',
            'GET /api/school/heatmap?school_id=sch_1&days=30',
        ]);

        failMode = '403';
        await expect(
            client.createAdminUser({
                username: 'bad',
                password: 'password123',
                role: 'school_staff',
                school_id: 'sch_1',
            }),
        ).rejects.toMatchObject({
            status: 403,
            message: 'Không tạo được Quản trị viên trên web.',
        });

        failMode = '409';
        await expect(
            client.createAdminUser({
                username: 'dup',
                password: 'password123',
                role: 'school_staff',
                school_id: 'sch_1',
            }),
        ).rejects.toMatchObject({
            status: 409,
            message: 'Tên đăng nhập đã tồn tại. Chọn tên khác.',
        });
    });
});

describe('case priority & SLA helpers', () => {
    it('sorts cases by lane priority, earliest SLA due time, and creation time', () => {
        const base: Omit<CaseItem, 'id' | 'lane' | 'sla_due_at' | 'created_at'> = {
            case_code: 'KB-000001',
            school_id: 'sch_1',
            reporter_anon_code: 'KB-ANON1',
            is_witness: false,
            category: 'cyberbullying',
            imminent_danger: false,
            repeated: true,
            sleep_or_school_fear: false,
            status: 'new',
            escalated_to_school: false,
            flagged_unreliable: false,
            updated_at: '2026-12-03T08:00:00Z',
        };

        const items: CaseItem[] = [
            { ...base, id: 'green', lane: 'green', sla_due_at: '', created_at: '2026-12-03T07:00:00Z' },
            { ...base, id: 'orange-late', lane: 'orange', sla_due_at: '2026-12-03T12:00:00Z', created_at: '2026-12-03T07:00:00Z' },
            { ...base, id: 'red', lane: 'red', sla_due_at: '2026-12-03T09:15:00Z', created_at: '2026-12-03T09:00:00Z' },
            { ...base, id: 'orange-soon', lane: 'orange', sla_due_at: '2026-12-03T10:00:00Z', created_at: '2026-12-03T08:00:00Z' },
        ];

        const sortedIds = sortCasesByPriority(items).map((item) => item.id);
        expect(sortedIds).toEqual(['red', 'orange-soon', 'orange-late', 'green']);
    });

    it('sorts mixed fractional/timezone ISO timestamps numerically with NaN and id tie-breakers', () => {
        const base: Omit<CaseItem, 'id' | 'lane' | 'sla_due_at' | 'created_at'> = {
            case_code: 'KB-000001',
            school_id: 'sch_1',
            reporter_anon_code: 'KB-ANON1',
            is_witness: false,
            category: 'cyberbullying',
            imminent_danger: false,
            repeated: true,
            sleep_or_school_fear: false,
            status: 'new',
            escalated_to_school: false,
            flagged_unreliable: false,
            updated_at: '2026-12-03T08:00:00Z',
        };

        const items: CaseItem[] = [
            { ...base, id: 'cas_b', lane: 'orange', sla_due_at: '2026-12-03T17:00:00+07:00', created_at: '2026-12-03T08:00:00Z' },
            { ...base, id: 'cas_invalid', lane: 'orange', sla_due_at: 'not-a-date', created_at: '2026-12-03T07:00:00Z' },
            { ...base, id: 'cas_frac', lane: 'orange', sla_due_at: '2026-12-03T10:00:00.500Z', created_at: '2026-12-03T07:00:00Z' },
            { ...base, id: 'cas_a', lane: 'orange', sla_due_at: '2026-12-03T10:00:00Z', created_at: '2026-12-03T08:00:00Z' },
        ];

        const sortedIds = sortCasesByPriority(items).map((item) => item.id);
        expect(sortedIds).toEqual(['cas_a', 'cas_b', 'cas_frac', 'cas_invalid']);
    });

    it('formats SLA countdown states accurately', () => {
        const now = Date.parse('2026-12-03T10:00:00Z');
        expect(formatSLARemaining('2026-12-03T09:45:00Z', 'new', now)).toEqual({
            label: 'Quá hạn 15 phút',
            state: 'overdue',
        });
        expect(formatSLARemaining('2026-12-03T10:20:00Z', 'accepted', now)).toEqual({
            label: 'Còn 20 phút',
            state: 'warning',
        });
        expect(formatSLARemaining('2026-12-03T13:30:00Z', 'in_progress', now)).toEqual({
            label: 'Còn 3 giờ 30 phút',
            state: 'normal',
        });
        expect(formatSLARemaining('', 'new', now)).toEqual({
            label: 'Chỉ lưu',
            state: 'none',
        });
        expect(formatSLARemaining('2026-12-03T09:00:00Z', 'closed', now)).toEqual({
            label: 'Đã đóng',
            state: 'closed',
        });
    });

    it('formats YYYY-MM-DD calendar dates directly without negative-UTC day shift', async () => {
        expect(formatShortDateVI('2026-12-01')).toBe('01/12/2026');
        expect(formatShortDateVI(' 2026-01-05 ')).toBe('05/01/2026');

        const originalTZ = process.env.TZ;
        process.env.TZ = 'America/New_York';
        vi.resetModules();
        try {
            const reloaded = await import('../types/api');
            expect(reloaded.formatShortDateVI('2026-12-01')).toBe('01/12/2026');
        } finally {
            if (originalTZ === undefined) {
                delete process.env.TZ;
            } else {
                process.env.TZ = originalTZ;
            }
            vi.resetModules();
        }
    });

    it('compares case lists and details structurally and formats pre-parsed SLA timestamps identically', () => {
        const baseCase: CaseItem = {
            id: 'cas_1',
            case_code: 'KB-0001',
            school_id: 'sch_1',
            reporter_anon_code: 'HS-01',
            is_witness: false,
            category: 'cyberbullying',
            imminent_danger: false,
            repeated: false,
            sleep_or_school_fear: false,
            lane: 'orange',
            status: 'accepted',
            sla_due_at: '2026-12-03T10:20:00Z',
            escalated_to_school: false,
            flagged_unreliable: false,
            created_at: '2026-12-03T08:00:00Z',
            updated_at: '2026-12-03T08:05:00Z',
        };
        const clonedCase: CaseItem = { ...baseCase };
        expect(areCaseListsEqual([baseCase], [clonedCase])).toBe(true);
        expect(areCaseListsEqual([baseCase], [{ ...baseCase, status: 'in_progress' }])).toBe(false);

        const detailA: CaseDetail = {
            case: baseCase,
            messages: [
                {
                    id: 'msg_1',
                    case_id: 'cas_1',
                    sender_role: 'student',
                    body: 'Chào cô',
                    created_at: '2026-12-03T08:05:00Z',
                },
            ],
            attachments: [
                {
                    id: 'att_1',
                    case_id: 'cas_1',
                    mime_type: 'image/png',
                    sha256_hash: 'abc123',
                    sensitive_under_18: false,
                    created_at: '2026-12-03T08:06:00Z',
                },
            ],
        };
        const detailClone: CaseDetail = {
            case: { ...baseCase },
            messages: [{ ...detailA.messages[0] }],
            attachments: [{ ...detailA.attachments[0] }],
        };
        expect(areCaseDetailsEqual(detailA, detailClone)).toBe(true);
        expect(
            areCaseDetailsEqual(detailA, {
                ...detailClone,
                messages: [...detailClone.messages, { ...detailA.messages[0], id: 'msg_2' }],
            }),
        ).toBe(false);

        const now = Date.parse('2026-12-03T10:00:00Z');
        expect(
            formatSLARemainingFromMs(Date.parse(baseCase.sla_due_at!), baseCase.sla_due_at, 'accepted', now),
        ).toEqual(formatSLARemaining(baseCase.sla_due_at, 'accepted', now));
        expect(formatSLARemainingFromMs(Number.NaN, 'invalid-date', 'new', now)).toEqual({
            label: 'invalid-date',
            state: 'none',
        });
    });

    it('maps specific validation, conflict, and 429 retry-after errors accurately', async () => {
        const cases: Array<{
            status: number;
            error: string;
            retryAfter?: string;
            expectMessage: string;
            expectRetryAfter?: number;
        }> = [
            {
                status: 400,
                error: 'invalid or expired invite code',
                expectMessage: 'Mã mời không đúng hoặc đã hết hạn.',
            },
            {
                status: 400,
                error: 'ai_nickname is invalid',
                expectMessage: 'Tên gọi trợ lý AI không hợp lệ.',
            },
            {
                status: 400,
                error: 'maximum friendships limit reached',
                expectMessage: 'Đã đạt giới hạn số lượng bạn bè.',
            },
            {
                status: 409,
                error: 'friendship already accepted',
                expectMessage: 'Hai bạn đã là bạn bè.',
            },
            {
                status: 429,
                error: 'sending too fast',
                retryAfter: '6',
                expectMessage: 'Bạn đang gửi hơi nhanh. Chờ 6 giây rồi thử lại.',
                expectRetryAfter: 6,
            },
            {
                status: 429,
                error: 'duplicate message',
                retryAfter: '5',
                expectMessage: 'Bạn vừa gửi nội dung giống hệt. Chờ 5 giây rồi thử lại.',
                expectRetryAfter: 5,
            },
        ];

        for (const tc of cases) {
            const fetchMock = vi.fn<typeof fetch>(async () => {
                const headers: Record<string, string> = { 'Content-Type': 'application/json' };
                if (tc.retryAfter) {
                    headers['Retry-After'] = tc.retryAfter;
                }
                return new Response(JSON.stringify({ error: tc.error }), {
                    status: tc.status,
                    headers,
                });
            });
            const client = new ApiClient({ fetch: fetchMock, storage: new FakeStorage() });
            client.setToken('tok_test');
            let caught: unknown = null;
            try {
                await client.listFriends();
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(ApiError);
            const apiErr = caught as ApiError;
            expect(apiErr.message).toBe(tc.expectMessage);
            expect(apiErr.retryAfterSeconds).toBe(tc.expectRetryAfter);
        }
    });

    it('supports listAdminUsers filters, deleteStudentCase JSON body without query param, and maps non-JSON 200 to ApiError 502', async () => {
        const storage = new FakeStorage();
        const captured: Array<{ method: string; url: string; body?: unknown }> = [];
        let returnInvalidJSON = false;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            captured.push({
                method: init?.method ?? 'GET',
                url,
                body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
            });
            if (returnInvalidJSON) {
                return new Response('<html>bad gateway</html>', {
                    status: 200,
                    headers: { 'Content-Type': 'text/html' },
                });
            }
            return jsonResponse({ status: 'deleted', case_id: 'cas_1', case_code: 'KB-001' });
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('tok_test');

        const controller = new AbortController();
        await client.listAdminUsers(controller.signal);
        await client.listAdminUsers({ role: 'counselor', school_id: 'sch_1' }, controller.signal);
        await client.deleteStudentCase('cas_1', ' KB-001 ');

        expect(captured.map((item) => `${item.method} ${item.url}`)).toEqual([
            'GET /api/admin/users',
            'GET /api/admin/users?role=counselor&school_id=sch_1',
            'DELETE /api/cases/cas_1',
        ]);
        expect(captured[2].body).toEqual({ confirm_case_code: 'KB-001' });

        returnInvalidJSON = true;
        await expect(client.me()).rejects.toMatchObject({
            name: 'ApiError',
            status: 502,
            code: 'server',
            message: 'Phản hồi từ máy chủ không hợp lệ.',
            serverMessage: 'invalid json response',
        });
    });

    it('maps profanity_blocked responses, handles ETag 304 caching, and calls friend delta, reaction, and typing endpoints', async () => {
        const storage = new FakeStorage();
        const captured: Array<{
            method: string;
            url: string;
            ifNoneMatch: string | null;
            body?: unknown;
        }> = [];
        let friendsCallCount = 0;
        let messagesCallCount = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const headers = new Headers(init?.headers);
            captured.push({
                method: init?.method ?? 'GET',
                url,
                ifNoneMatch: headers.get('If-None-Match'),
                body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
            });

            if (url === '/api/friends') {
                friendsCallCount += 1;
                if (friendsCallCount === 2 && headers.get('If-None-Match') === '"fr-v1"') {
                    return new Response(null, { status: 304 });
                }
                return new Response(
                    JSON.stringify({
                        friends: [
                            {
                                friendship_id: 'fr_1',
                                friend_code: 'FR-LAN88',
                                display_name: 'Lan Chi',
                                status: 'accepted',
                                created_at: '2026-12-06T06:00:00Z',
                                updated_at: '2026-12-07T06:00:00Z',
                            },
                        ],
                    }),
                    {
                        status: 200,
                        headers: {
                            'Content-Type': 'application/json',
                            ETag: '"fr-v1"',
                        },
                    },
                );
            }
            if (url === '/api/friends/fr_1/messages?limit=100') {
                messagesCallCount += 1;
                if (messagesCallCount === 2 && headers.get('If-None-Match') === '"msg-v1"') {
                    return new Response(null, { status: 304 });
                }
                return new Response(
                    JSON.stringify({
                        friendship: {
                            friendship_id: 'fr_1',
                            friend_code: 'FR-LAN88',
                            display_name: 'Lan Chi',
                            status: 'accepted',
                            created_at: '2026-12-06T06:00:00Z',
                            updated_at: '2026-12-07T06:00:00Z',
                        },
                        messages: [
                            {
                                id: 'fmsg_1',
                                friendship_id: 'fr_1',
                                is_mine: false,
                                sender_name: 'Lan Chi',
                                body: 'Chào cậu',
                                created_at: '2026-12-07T06:00:00Z',
                            },
                        ],
                        has_more: false,
                    }),
                    {
                        status: 200,
                        headers: {
                            'Content-Type': 'application/json',
                            ETag: '"msg-v1"',
                        },
                    },
                );
            }
            if (url.startsWith('/api/friends/fr_1/messages?limit=50')) {
                return jsonResponse({
                    friendship: {
                        friendship_id: 'fr_1',
                        friend_code: 'FR-LAN88',
                        display_name: 'Lan Chi',
                        status: 'accepted',
                        created_at: '2026-12-06T06:00:00Z',
                        updated_at: '2026-12-07T06:01:00Z',
                    },
                    messages: [],
                    has_more: true,
                });
            }
            if (url === '/api/friends/fr_1/messages/fmsg_1/reaction') {
                return jsonResponse({
                    friendship_id: 'fr_1',
                    message_id: 'fmsg_1',
                    my_reaction: '❤️',
                    reactions: [{ emoji: '❤️', count: 1, reacted_by_me: true }],
                });
            }
            if (url === '/api/friends/fr_1/typing') {
                return new Response(null, { status: 204 });
            }
            if (url === '/api/friends/fr_1/messages' && init?.method === 'POST') {
                return jsonResponse(
                    {
                        error: 'message blocked due to profanity',
                        code: 'profanity_blocked',
                    },
                    422,
                );
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('tok_user_1');

        const friendsFirst = await client.listFriends();
        const friendsSecond = await client.listFriends();
        expect(friendsFirst).toHaveLength(1);
        expect(friendsSecond).toEqual(friendsFirst);
        expect(captured[0].ifNoneMatch).toBeNull();
        expect(captured[1].ifNoneMatch).toBe('"fr-v1"');

        client.clearToken();
        client.setToken('tok_user_2');
        await client.listFriends();
        expect(captured[2].ifNoneMatch).toBeNull();

        const messagesFirst = await client.listFriendMessages('fr_1', 100);
        const messagesSecond = await client.listFriendMessages('fr_1', 100);
        expect(messagesFirst.has_more).toBe(false);
        expect(messagesSecond.messages).toEqual(messagesFirst.messages);
        expect(captured[4].ifNoneMatch).toBe('"msg-v1"');

        const deltaRes = await client.listFriendMessages('fr_1', 50, undefined, {
            afterId: 'fmsg_1',
            beforeId: 'fmsg_9',
        });
        expect(deltaRes.has_more).toBe(true);
        expect(captured[5].url).toBe(
            '/api/friends/fr_1/messages?limit=50&after_id=fmsg_1&before_id=fmsg_9',
        );

        const reactionResult = await client.toggleFriendMessageReaction('fr_1', 'fmsg_1', '❤️');
        expect(reactionResult).toEqual({
            friendship_id: 'fr_1',
            message_id: 'fmsg_1',
            my_reaction: '❤️',
            reactions: [{ emoji: '❤️', count: 1, reacted_by_me: true }],
        });
        expect(captured[6]).toMatchObject({
            method: 'PUT',
            url: '/api/friends/fr_1/messages/fmsg_1/reaction',
            body: { emoji: '❤️' },
        });

        await expect(client.sendFriendTyping('fr_1', true)).resolves.toBeUndefined();
        expect(captured[7]).toMatchObject({
            method: 'POST',
            url: '/api/friends/fr_1/typing',
            body: { is_typing: true },
        });

        await expect(client.sendFriendMessage('fr_1', 'bad words')).rejects.toMatchObject({
            name: 'ApiError',
            status: 422,
            code: 'profanity_blocked',
            serverCode: 'profanity_blocked',
            message: 'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
        });
    });

    it('deduplicates concurrent identical GET requests and caches ETags on case and wellness endpoints', async () => {
        const storage = new FakeStorage();
        let resolveFirst!: (response: Response) => void;
        let caseListCalls = 0;
        const ifNoneMatchHeaders: Array<string | null> = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const headers = new Headers(init?.headers);
            ifNoneMatchHeaders.push(headers.get('If-None-Match'));
            if (url === '/api/cases') {
                caseListCalls += 1;
                if (caseListCalls === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveFirst = resolve;
                    });
                }
                if (headers.get('If-None-Match') === '"cases-v1"') {
                    return new Response(null, { status: 304, headers: { ETag: '"cases-v1"' } });
                }
                return new Response(JSON.stringify([{ id: 'cas_1', case_code: 'KB-1' }]), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json', ETag: '"cases-v1"' },
                });
            }
            return jsonResponse([]);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stu_tok');

        const ctrlA = new AbortController();
        const ctrlB = new AbortController();
        const reqA = client.listStudentCases(ctrlA.signal);
        const reqB = client.listStudentCases(ctrlB.signal);
        expect(caseListCalls).toBe(1);

        ctrlB.abort();
        await expect(reqB).rejects.toMatchObject({ name: 'AbortError' });

        resolveFirst(
            new Response(JSON.stringify([{ id: 'cas_1', case_code: 'KB-1' }]), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"cases-v1"' },
            }),
        );
        const firstResult = await reqA;
        expect(firstResult).toEqual([{ id: 'cas_1', case_code: 'KB-1' }]);

        const cachedResult = await client.listStudentCases();
        expect(cachedResult).toEqual(firstResult);
        expect(caseListCalls).toBe(2);
        expect(ifNoneMatchHeaders).toEqual([null, '"cases-v1"']);
    });

    it('guards stale 401/etag across user switches, clears in-flight GET dedup on mutation, handles storage errors, and maps new validation/lockout messages', async () => {
        const throwingStorage: TokenStorage = {
            getItem() {
                throw new DOMException('Denied', 'SecurityError');
            },
            setItem() {
                throw new DOMException('Quota exceeded', 'QuotaExceededError');
            },
            removeItem() {
                throw new DOMException('Denied', 'SecurityError');
            },
        };
        const fallbackClient = new ApiClient({
            fetch: vi.fn<typeof fetch>(async () => jsonResponse({})),
            storage: throwingStorage,
        });
        expect(fallbackClient.getToken()).toBeNull();
        fallbackClient.setToken('mem_tok');
        expect(fallbackClient.getToken()).toBe('mem_tok');
        fallbackClient.clearToken();
        expect(fallbackClient.getToken()).toBeNull();

        let resolveStaleGet!: (res: Response) => void;
        let resolveStale401!: (res: Response) => void;
        let resolvePreMutationGet!: (res: Response) => void;
        let caseGetCount = 0;
        const seenEtags: Array<string | null> = [];
        const onUnauthorized = vi.fn();

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const headers = new Headers(init?.headers);
            if (url === '/api/cases' && method === 'GET') {
                seenEtags.push(headers.get('If-None-Match'));
                caseGetCount += 1;
                if (caseGetCount === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveStaleGet = resolve;
                    });
                }
                if (caseGetCount === 2) {
                    return jsonResponse([{ id: 'user_b_case' }]);
                }
                if (caseGetCount === 3) {
                    return new Promise<Response>((resolve) => {
                        resolvePreMutationGet = resolve;
                    });
                }
                return jsonResponse([{ id: 'post_mutation_case' }]);
            }
            if (url === '/api/me' && method === 'GET') {
                return new Promise<Response>((resolve) => {
                    resolveStale401 = resolve;
                });
            }
            if (url === '/api/cases' && method === 'POST') {
                return jsonResponse({ id: 'created_case' }, 201);
            }
            return jsonResponse({});
        });

        const client = new ApiClient({
            fetch: fetchMock,
            storage: new FakeStorage(),
            onUnauthorized,
        });
        client.setToken('tok_user_a');
        const staleGetPromise = client.listStudentCases();
        const stale401Promise = client.me();

        client.setToken('tok_user_b');

        resolveStaleGet(
            new Response(JSON.stringify([{ id: 'user_a_case' }]), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"etag-user-a"' },
            }),
        );
        resolveStale401(jsonResponse({ error: 'unauthorized' }, 401));
        await staleGetPromise;
        await expect(stale401Promise).rejects.toBeInstanceOf(ApiError);

        expect(client.getToken()).toBe('tok_user_b');
        expect(onUnauthorized).not.toHaveBeenCalled();

        await client.listStudentCases();
        expect(seenEtags[1]).toBeNull();

        const preMutationGet = client.listStudentCases();
        await client.createStudentCase({
            category: 'other',
            imminent_danger: false,
            repeated: false,
            sleep_or_school_fear: false,
            save_only: false,
            is_witness: false,
            description: 'Mô tả',
        });
        const postMutationGet = client.listStudentCases();
        expect(await postMutationGet).toEqual([{ id: 'post_mutation_case' }]);
        resolvePreMutationGet(jsonResponse([{ id: 'stale_pre_mutation' }]));
        expect(await preMutationGet).toEqual([{ id: 'stale_pre_mutation' }]);

        const errorCases: Array<{
            status: number;
            error: string;
            retryAfter?: string;
            expected: string;
        }> = [
            {
                status: 400,
                error: 'school name contains invalid characters',
                expected: 'Tên trường chứa ký tự không hợp lệ.',
            },
            {
                status: 400,
                error: 'name contains invalid characters',
                expected: 'Họ tên chứa ký tự không hợp lệ.',
            },
            {
                status: 400,
                error: 'sla_orange_mins must be less than or equal to sla_yellow_mins',
                expected: 'Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.',
            },
            {
                status: 400,
                error: 'message must be at most 2000 characters',
                expected: 'Tin nhắn tối đa 2.000 ký tự.',
            },
            {
                status: 429,
                error: 'passcode temporarily locked',
                expected: 'Nhập sai mã khóa quá nhiều lần. Thử lại sau ít phút.',
            },
            {
                status: 429,
                error: 'passcode temporarily locked',
                retryAfter: '45',
                expected: 'Nhập sai mã khóa quá nhiều lần. Thử lại sau 45 giây.',
            },
            {
                status: 429,
                error: 'passcode temporarily locked',
                retryAfter: '60',
                expected: 'Nhập sai mã khóa quá nhiều lần. Thử lại sau 1 phút.',
            },
            {
                status: 429,
                error: 'passcode temporarily locked',
                retryAfter: '600',
                expected: 'Nhập sai mã khóa quá nhiều lần. Thử lại sau 10 phút.',
            },
            {
                status: 429,
                error: 'passcode temporarily locked',
                retryAfter: '3600',
                expected: 'Nhập sai mã khóa quá nhiều lần. Thử lại sau 1 giờ.',
            },
            {
                status: 400,
                error: 'password must be 6 to 72 bytes',
                expected: 'Mật khẩu từ 6 đến 72 byte (tối đa 72 byte UTF-8).',
            },
        ];

        for (const tc of errorCases) {
            const errClient = new ApiClient({
                fetch: vi.fn<typeof fetch>(async () =>
                    new Response(JSON.stringify({ error: tc.error }), {
                        status: tc.status,
                        headers: {
                            'Content-Type': 'application/json',
                            ...(tc.retryAfter ? { 'Retry-After': tc.retryAfter } : {}),
                        },
                    }),
                ),
                storage: new FakeStorage(),
            });
            errClient.setToken('tok');
            await expect(errClient.me()).rejects.toMatchObject({
                status: tc.status,
                message: tc.expected,
            });
        }
    });

    it('enforces default 20s and extended 60s request timeouts, scopes in-flight GET invalidation, and caches admin/counselor school ETags', async () => {
        vi.useFakeTimers();
        try {
            const hangingFetch = vi.fn<typeof fetch>(
                (_input, init) =>
                    new Promise<Response>((_resolve, reject) => {
                        init?.signal?.addEventListener(
                            'abort',
                            () => reject(new DOMException('Aborted', 'AbortError')),
                            { once: true },
                        );
                    }),
            );
            const timeoutClient = new ApiClient({
                fetch: hangingFetch,
                storage: new FakeStorage(),
            });
            timeoutClient.setToken('tok_timeout');

            const standardPromise = timeoutClient.me();
            const standardRejection = standardPromise.catch((error: unknown) => error);
            await vi.advanceTimersByTimeAsync(19_999);
            expect(hangingFetch).toHaveBeenCalledTimes(1);
            await vi.advanceTimersByTimeAsync(1);
            await expect(standardRejection).resolves.toMatchObject({
                name: 'ApiError',
                status: 0,
                code: 'network',
            });

            const aiPromise = timeoutClient.aiTurn({
                session_id: 'ses_1',
                turn_id: 'trn_1',
                message: 'Xin chào',
            });
            const aiRejection = aiPromise.catch((error: unknown) => error);
            await vi.advanceTimersByTimeAsync(59_999);
            let aiSettledEarly = false;
            void aiPromise.then(
                () => {
                    aiSettledEarly = true;
                },
                () => {
                    aiSettledEarly = true;
                },
            );
            await Promise.resolve();
            expect(aiSettledEarly).toBe(false);
            await vi.advanceTimersByTimeAsync(1);
            await expect(aiRejection).resolves.toMatchObject({
                name: 'ApiError',
                status: 0,
                code: 'network',
            });
        } finally {
            vi.useRealTimers();
        }

        let resolveCasesGet!: (res: Response) => void;
        let resolveFriendsGet!: (res: Response) => void;
        let casesGetCount = 0;
        let friendsGetCount = 0;
        const etagCounts: Record<string, number> = {};
        const seenIfNoneMatch: Record<string, Array<string | null>> = {};

        const scopedFetch = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const headers = new Headers(init?.headers);

            if (url === '/api/cases' && method === 'GET') {
                casesGetCount += 1;
                if (casesGetCount === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveCasesGet = resolve;
                    });
                }
                return jsonResponse([{ id: 'cas_2' }]);
            }
            if (url === '/api/friends' && method === 'GET') {
                friendsGetCount += 1;
                if (friendsGetCount === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveFriendsGet = resolve;
                    });
                }
                return jsonResponse({ friends: [{ friendship_id: 'fr_new' }] });
            }
            if (url === '/api/friends/fr_1/typing' && method === 'POST') {
                return new Response(null, { status: 204 });
            }
            if (url === '/api/friends/requests' && method === 'POST') {
                return jsonResponse({ friendship_id: 'fr_new', status: 'pending' }, 201);
            }
            if (
                method === 'GET' &&
                (url === '/api/me' ||
                    url === '/api/admin/schools' ||
                    url === '/api/admin/invites' ||
                    url === '/api/admin/users' ||
                    url === '/api/counselor/schools')
            ) {
                etagCounts[url] = (etagCounts[url] ?? 0) + 1;
                seenIfNoneMatch[url] = [...(seenIfNoneMatch[url] ?? []), headers.get('If-None-Match')];
                const tag = `"etag-${url}"`;
                if (headers.get('If-None-Match') === tag) {
                    return new Response(null, { status: 304, headers: { ETag: tag } });
                }
                return new Response(JSON.stringify([{ id: url }]), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json', ETag: tag },
                });
            }
            return jsonResponse({});
        });

        const client = new ApiClient({ fetch: scopedFetch, storage: new FakeStorage() });
        client.setToken('tok_scoped');

        const casesGetA = client.listStudentCases();
        const friendsGetA = client.listFriends();
        expect(casesGetCount).toBe(1);
        expect(friendsGetCount).toBe(1);

        await client.sendFriendTyping('fr_1', true);
        const casesGetDeduped = client.listStudentCases();
        const friendsGetDeduped = client.listFriends();
        expect(casesGetCount).toBe(1);
        expect(friendsGetCount).toBe(1);

        await client.sendFriendRequest('FR-NEW01');
        const casesStillDeduped = client.listStudentCases();
        const friendsFresh = client.listFriends();
        expect(casesGetCount).toBe(1);
        expect(friendsGetCount).toBe(2);

        resolveCasesGet(jsonResponse([{ id: 'cas_1' }]));
        resolveFriendsGet(jsonResponse({ friends: [{ friendship_id: 'fr_old' }] }));
        expect(await casesGetA).toEqual([{ id: 'cas_1' }]);
        expect(await casesGetDeduped).toEqual([{ id: 'cas_1' }]);
        expect(await casesStillDeduped).toEqual([{ id: 'cas_1' }]);
        expect(await friendsGetA).toEqual([{ friendship_id: 'fr_old' }]);
        expect(await friendsGetDeduped).toEqual([{ friendship_id: 'fr_old' }]);
        expect(await friendsFresh).toEqual([{ friendship_id: 'fr_new' }]);

        expect(await client.me()).toEqual([{ id: '/api/me' }]);
        expect(await client.me()).toEqual([{ id: '/api/me' }]);
        expect(await client.listAdminSchools()).toEqual([{ id: '/api/admin/schools' }]);
        expect(await client.listAdminSchools()).toEqual([{ id: '/api/admin/schools' }]);
        expect(await client.listAdminInvites()).toEqual([{ id: '/api/admin/invites' }]);
        expect(await client.listAdminInvites()).toEqual([{ id: '/api/admin/invites' }]);
        expect(await client.listAdminUsers()).toEqual([{ id: '/api/admin/users' }]);
        expect(await client.listAdminUsers()).toEqual([{ id: '/api/admin/users' }]);
        expect(await client.listCounselorSchools()).toEqual([{ id: '/api/counselor/schools' }]);
        expect(await client.listCounselorSchools()).toEqual([{ id: '/api/counselor/schools' }]);

        expect(seenIfNoneMatch['/api/me']).toEqual([null, '"etag-/api/me"']);
        expect(seenIfNoneMatch['/api/admin/schools']).toEqual([null, '"etag-/api/admin/schools"']);
        expect(seenIfNoneMatch['/api/admin/invites']).toEqual([null, '"etag-/api/admin/invites"']);
        expect(seenIfNoneMatch['/api/admin/users']).toEqual([null, '"etag-/api/admin/users"']);
        expect(seenIfNoneMatch['/api/counselor/schools']).toEqual([
            null,
            '"etag-/api/counselor/schools"',
        ]);
    });

    it('caches lookupFriend results for 2s with bounded size and invalidates on friend mutations or token changes', async () => {
        vi.useFakeTimers();
        try {
            let lookupCalls = 0;
            let relation: 'none' | 'outgoing_pending' = 'none';
            const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                const method = init?.method ?? 'GET';
                if (url.startsWith('/api/friends/lookup?code=') && method === 'GET') {
                    lookupCalls += 1;
                    const code = decodeURIComponent(url.split('code=')[1] ?? '');
                    return jsonResponse({
                        friend_code: code,
                        display_name: `Bạn ${code}`,
                        relation,
                    });
                }
                if (url === '/api/friends/requests' && method === 'POST') {
                    relation = 'outgoing_pending';
                    return jsonResponse(
                        {
                            friendship_id: 'fr_new',
                            friend_code: 'FR-QR01',
                            display_name: 'Bạn FR-QR01',
                            status: 'pending',
                            direction: 'outgoing',
                            created_at: '2026-12-09T07:00:00Z',
                            updated_at: '2026-12-09T07:00:00Z',
                        },
                        201,
                    );
                }
                return jsonResponse({}, 404);
            });

            const client = new ApiClient({ fetch: fetchMock, storage: new FakeStorage() });
            client.setToken('tok_stu_1');

            const first = await client.lookupFriend(' fr-qr01 ');
            const second = await client.lookupFriend('FR-QR01');
            expect(first).toEqual({
                friend_code: 'FR-QR01',
                display_name: 'Bạn FR-QR01',
                relation: 'none',
            });
            expect(second).toEqual(first);
            expect(lookupCalls).toBe(1);

            await vi.advanceTimersByTimeAsync(1999);
            await client.lookupFriend('FR-QR01');
            expect(lookupCalls).toBe(1);

            await vi.advanceTimersByTimeAsync(1);
            await client.lookupFriend('FR-QR01');
            expect(lookupCalls).toBe(2);

            await client.sendFriendRequest('FR-QR01');
            const afterMutation = await client.lookupFriend('FR-QR01');
            expect(afterMutation.relation).toBe('outgoing_pending');
            expect(lookupCalls).toBe(3);

            client.clearToken();
            client.setToken('tok_stu_2');
            await client.lookupFriend('FR-QR01');
            expect(lookupCalls).toBe(4);

            for (let index = 1; index <= 16; index += 1) {
                await client.lookupFriend(`FR-CAP${index}`);
            }
            const callsBeforeEvictedLookup = lookupCalls;
            await client.lookupFriend('FR-QR01');
            expect(lookupCalls).toBe(callsBeforeEvictedLookup + 1);
        } finally {
            vi.useRealTimers();
        }
    });

    it('calls DELETE recallFriendMessage and maps recall error responses', async () => {
        const storage = new FakeStorage();
        const captured: Array<{ method: string; url: string }> = [];
        let mode: 'ok' | 'expired' | 'forbidden' | 'react_recalled' = 'ok';

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            captured.push({ method: init?.method ?? 'GET', url });
            if (mode === 'expired') {
                return jsonResponse({ error: 'invalid input: recall window expired' }, 400);
            }
            if (mode === 'forbidden') {
                return jsonResponse({ error: "forbidden: cannot recall another user's message" }, 403);
            }
            if (mode === 'react_recalled') {
                return jsonResponse({ error: 'conflict: cannot react to recalled message' }, 409);
            }
            return jsonResponse({
                id: 'fmsg_1',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: '',
                created_at: '2026-12-10T03:00:00Z',
                recalled: true,
                recalled_at: '2026-12-10T03:02:00Z',
            });
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('tok_recall');

        const recalled = await client.recallFriendMessage('fr_1', 'fmsg_1');
        expect(recalled).toMatchObject({
            id: 'fmsg_1',
            body: '',
            recalled: true,
            recalled_at: '2026-12-10T03:02:00Z',
        });
        expect(captured[0]).toEqual({
            method: 'DELETE',
            url: '/api/friends/fr_1/messages/fmsg_1',
        });

        mode = 'expired';
        await expect(client.recallFriendMessage('fr_1', 'fmsg_1')).rejects.toMatchObject({
            status: 400,
            code: 'validation',
            message: 'Chỉ có thể thu hồi tin nhắn trong vòng 15 phút sau khi gửi.',
        });

        mode = 'forbidden';
        await expect(client.recallFriendMessage('fr_1', 'fmsg_1')).rejects.toMatchObject({
            status: 403,
            code: 'forbidden',
            message: 'Bạn chỉ có thể thu hồi tin nhắn do chính mình gửi.',
        });

        mode = 'react_recalled';
        await expect(client.toggleFriendMessageReaction('fr_1', 'fmsg_1', '👍')).rejects.toMatchObject({
            status: 409,
            code: 'conflict',
            message: 'Tin nhắn đã được thu hồi nên không thể thả biểu cảm.',
        });
    });

    it('sequences push unsubscribe before logout, suppresses 401 callback, and caps stalled logout at 3 seconds', async () => {
        const storage = new FakeStorage();
        const onUnauthorized = vi.fn();
        const unsubscribeMock = vi.fn().mockResolvedValue(true);
        const mockSub = {
            endpoint: 'https://push.example/sub/logout',
            unsubscribe: unsubscribeMock,
        };
        const originalSW = Object.getOwnPropertyDescriptor(navigator, 'serviceWorker');
        Object.defineProperty(navigator, 'serviceWorker', {
            configurable: true,
            value: {
                getRegistration: vi.fn().mockResolvedValue({
                    pushManager: {
                        getSubscription: vi.fn().mockResolvedValue(mockSub),
                    },
                }),
            },
        });

        try {
            const seenAuth: Array<{ url: string; method: string; auth: string | null }> = [];
            let resolveDeletePush!: (response: Response) => void;
            const fetch401Mock = vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                const headers = new Headers(init?.headers);
                seenAuth.push({
                    url,
                    method: init?.method ?? 'GET',
                    auth: headers.get('Authorization'),
                });
                if (url === '/api/push/subscriptions' && init?.method === 'DELETE') {
                    return new Promise<Response>((resolve) => {
                        resolveDeletePush = resolve;
                    });
                }
                return jsonResponse({ error: 'unauthorized' }, 401);
            });

            const client = new ApiClient({ fetch: fetch401Mock, storage, onUnauthorized });
            client.setToken('expired_tok');
            const logoutInFlight = client.logout();
            expect(client.getToken()).toBeNull();

            await vi.waitFor(() => {
                expect(seenAuth).toEqual([
                    { url: '/api/push/subscriptions', method: 'DELETE', auth: 'Bearer expired_tok' },
                ]);
            });

            resolveDeletePush(jsonResponse({ error: 'unauthorized' }, 401));
            await logoutInFlight;

            expect(client.getToken()).toBeNull();
            expect(onUnauthorized).not.toHaveBeenCalled();
            expect(unsubscribeMock).toHaveBeenCalledTimes(1);
            expect(seenAuth).toEqual([
                { url: '/api/push/subscriptions', method: 'DELETE', auth: 'Bearer expired_tok' },
                { url: '/api/auth/logout', method: 'POST', auth: 'Bearer expired_tok' },
            ]);

            vi.useFakeTimers();
            try {
                const hangingFetch = vi.fn<typeof fetch>(async (_input, init) => {
                    return new Promise<Response>((_resolve, reject) => {
                        init?.signal?.addEventListener(
                            'abort',
                            () => reject(new DOMException('Aborted', 'AbortError')),
                            { once: true },
                        );
                    });
                });
                const slowClient = new ApiClient({ fetch: hangingFetch, storage, onUnauthorized });
                slowClient.setToken('stalled_tok');

                let settled = false;
                const logoutPromise = slowClient.logout().then(() => {
                    settled = true;
                });
                expect(slowClient.getToken()).toBeNull();
                await vi.advanceTimersByTimeAsync(2900);
                expect(settled).toBe(false);
                await vi.advanceTimersByTimeAsync(200);
                await logoutPromise;
                expect(settled).toBe(true);
                expect(onUnauthorized).not.toHaveBeenCalled();

                Object.defineProperty(navigator, 'serviceWorker', {
                    configurable: true,
                    value: {
                        getRegistration: vi.fn(() => new Promise(() => {})),
                    },
                });
                const logoutCallsAfterStalledSW: string[] = [];
                const stalledSwFetch = vi.fn<typeof fetch>(async (input) => {
                    logoutCallsAfterStalledSW.push(typeof input === 'string' ? input : input.toString());
                    return jsonResponse({ status: 'logged_out' });
                });
                const stalledSwClient = new ApiClient({
                    fetch: stalledSwFetch,
                    storage,
                    onUnauthorized,
                });
                stalledSwClient.setToken('stalled_sw_tok');

                let stalledSwSettled = false;
                const stalledSwLogout = stalledSwClient.logout().then(() => {
                    stalledSwSettled = true;
                });
                await vi.advanceTimersByTimeAsync(1499);
                expect(logoutCallsAfterStalledSW).toEqual([]);
                await vi.advanceTimersByTimeAsync(1);
                await stalledSwLogout;
                expect(stalledSwSettled).toBe(true);
                expect(logoutCallsAfterStalledSW).toEqual(['/api/auth/logout']);
            } finally {
                vi.useRealTimers();
            }
        } finally {
            if (originalSW) {
                Object.defineProperty(navigator, 'serviceWorker', originalSW);
            } else {
                Reflect.deleteProperty(navigator, 'serviceWorker');
            }
        }
    });

    it('maps non-profanity 422 to validation and maps unsupported attachment mime_type errors cleanly', async () => {
        const storage = new FakeStorage();
        let nextStatus = 422;
        let nextBody: Record<string, unknown> = { error: 'invalid passcode' };
        const fetchMock = vi.fn<typeof fetch>(async () => jsonResponse(nextBody, nextStatus));
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('tok_err_map');

        await expect(client.sendFriendMessage('fr_1', 'hello')).rejects.toMatchObject({
            status: 422,
            code: 'validation',
            message: 'Dữ liệu không hợp lệ.',
        });

        nextBody = { error: 'message contains profanity' };
        await expect(client.sendFriendMessage('fr_1', 'hello')).rejects.toMatchObject({
            status: 422,
            code: 'profanity_blocked',
        });

        nextStatus = 400;
        nextBody = { error: 'validation error: unsupported mime_type' };
        await expect(
            client.addStudentAttachmentMetadata('cas_1', {
                mime_type: 'application/x-msdownload',
                metadata_note: 'test',
                sha256_hash: 'abc',
                sensitive_under_18: false,
            }),
        ).rejects.toMatchObject({
            status: 400,
            code: 'validation',
            message: 'Định dạng tệp không được hỗ trợ.',
        });

        nextBody = { error: 'validation error: unsupported attachment content type' };
        await expect(
            client.addStudentAttachmentMetadata('cas_1', {
                mime_type: 'application/octet-stream',
                metadata_note: 'test',
                sha256_hash: 'abc',
                sensitive_under_18: false,
            }),
        ).rejects.toMatchObject({
            status: 400,
            code: 'validation',
            message: 'Định dạng tệp không được hỗ trợ.',
        });
    });

    it('prevents a timed-out User A logout from deleting or unsubscribing User B PushSubscription', async () => {
        const storage = new FakeStorage();
        const unsubscribeUserB = vi.fn().mockResolvedValue(true);
        const userBSubscription = {
            endpoint: 'https://push.example/sub/shared-browser',
            unsubscribe: unsubscribeUserB,
        };
        let resolveStalledRegistration!: (registration: unknown) => void;
        const stalledRegistrationPromise = new Promise<unknown>((resolve) => {
            resolveStalledRegistration = resolve;
        });

        const originalSW = Object.getOwnPropertyDescriptor(navigator, 'serviceWorker');
        Object.defineProperty(navigator, 'serviceWorker', {
            configurable: true,
            value: {
                getRegistration: vi.fn(() => stalledRegistrationPromise),
            },
        });

        vi.useFakeTimers();
        try {
            const requests: Array<{ method: string; url: string; auth: string | null }> = [];
            const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                const headers = new Headers(init?.headers);
                requests.push({
                    method: init?.method ?? 'GET',
                    url,
                    auth: headers.get('Authorization'),
                });
                return jsonResponse({ status: 'ok' });
            });

            const client = new ApiClient({ fetch: fetchMock, storage });
            client.setToken('tok_user_a');

            const logoutPromise = client.logout();
            await vi.advanceTimersByTimeAsync(1500);
            await logoutPromise;

            client.setToken('tok_user_b');

            resolveStalledRegistration({
                pushManager: {
                    getSubscription: vi.fn().mockResolvedValue(userBSubscription),
                },
            });
            await Promise.resolve();
            await Promise.resolve();
            await Promise.resolve();

            expect(requests).toEqual([
                { method: 'POST', url: '/api/auth/logout', auth: 'Bearer tok_user_a' },
            ]);
            expect(unsubscribeUserB).not.toHaveBeenCalled();

            let resolveSlowDelete!: (response: Response) => void;
            const unsubscribeAfterSlowDelete = vi.fn().mockResolvedValue(true);
            Object.defineProperty(navigator, 'serviceWorker', {
                configurable: true,
                value: {
                    getRegistration: vi.fn().mockResolvedValue({
                        pushManager: {
                            getSubscription: vi.fn().mockResolvedValue({
                                endpoint: 'https://push.example/sub/shared-browser',
                                unsubscribe: unsubscribeAfterSlowDelete,
                            }),
                        },
                    }),
                },
            });
            const slowDeleteFetch = vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/push/subscriptions' && init?.method === 'DELETE') {
                    return new Promise<Response>((resolve) => {
                        resolveSlowDelete = resolve;
                    });
                }
                return jsonResponse({ status: 'ok' });
            });
            const secondClient = new ApiClient({ fetch: slowDeleteFetch, storage: new FakeStorage() });
            secondClient.setToken('tok_user_a2');

            const secondLogout = secondClient.logout();
            await vi.advanceTimersByTimeAsync(1500);
            await secondLogout;

            secondClient.setToken('tok_user_b2');
            resolveSlowDelete(jsonResponse({ status: 'deleted' }));
            await Promise.resolve();
            await Promise.resolve();
            await Promise.resolve();

            expect(unsubscribeAfterSlowDelete).not.toHaveBeenCalled();
        } finally {
            vi.useRealTimers();
            if (originalSW) {
                Object.defineProperty(navigator, 'serviceWorker', originalSW);
            } else {
                Reflect.deleteProperty(navigator, 'serviceWorker');
            }
        }
    });

    it('prevents in-flight 200 and 304 responses from resurrecting ETag cache entries after clearResponseCache', async () => {
        let resolveFirst200!: (response: Response) => void;
        let resolveInFlight304!: (response: Response) => void;
        const seenIfNoneMatch: Array<string | null> = [];
        let callIndex = 0;

        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            callIndex += 1;
            const headers = new Headers(init?.headers);
            seenIfNoneMatch.push(headers.get('If-None-Match'));
            if (callIndex === 1) {
                return new Promise<Response>((resolve) => {
                    resolveFirst200 = resolve;
                });
            }
            if (callIndex === 2) {
                return new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_fresh' }] }), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json', ETag: '"fr-fresh"' },
                });
            }
            if (callIndex === 3) {
                return new Promise<Response>((resolve) => {
                    resolveInFlight304 = resolve;
                });
            }
            return new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_after_304_clear' }] }), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"fr-after-304"' },
            });
        });

        const client = new ApiClient({ fetch: fetchMock, storage: new FakeStorage() });
        client.setToken('tok_passcode');

        const firstRequest = client.listFriends();
        client.clearResponseCache();
        resolveFirst200(
            new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_secret' }] }), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"fr-secret"' },
            }),
        );
        await firstRequest;

        const secondResult = await client.listFriends();
        expect(secondResult).toEqual([{ friendship_id: 'fr_fresh' }]);
        expect(seenIfNoneMatch).toEqual([null, null]);

        const thirdRequest = client.listFriends();
        expect(seenIfNoneMatch[2]).toBe('"fr-fresh"');
        client.clearResponseCache();
        resolveInFlight304(new Response(null, { status: 304, headers: { ETag: '"fr-fresh"' } }));
        await thirdRequest;

        const fourthResult = await client.listFriends();
        expect(fourthResult).toEqual([{ friendship_id: 'fr_after_304_clear' }]);
        expect(seenIfNoneMatch).toEqual([null, null, '"fr-fresh"', null]);
    });

    it('prevents a slow pre-mutation GET from overwriting or deleting a newer post-mutation ETag entry', async () => {
        let resolvePreMutationWithEtag!: (response: Response) => void;
        let resolvePreMutationWithoutEtag!: (response: Response) => void;
        const seenIfNoneMatch: Array<string | null> = [];
        let getCallIndex = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const headers = new Headers(init?.headers);
            if (url === '/api/friends/requests' && method === 'POST') {
                return jsonResponse({ friendship_id: 'fr_new', status: 'pending' }, 201);
            }
            if (url === '/api/friends' && method === 'GET') {
                getCallIndex += 1;
                seenIfNoneMatch.push(headers.get('If-None-Match'));
                if (getCallIndex === 1) {
                    return new Promise<Response>((resolve) => {
                        resolvePreMutationWithEtag = resolve;
                    });
                }
                if (getCallIndex === 2) {
                    return new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_v2' }] }), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json', ETag: '"v2"' },
                    });
                }
                if (getCallIndex === 3 && headers.get('If-None-Match') === '"v2"') {
                    return new Response(null, { status: 304, headers: { ETag: '"v2"' } });
                }
                if (getCallIndex === 4) {
                    return new Promise<Response>((resolve) => {
                        resolvePreMutationWithoutEtag = resolve;
                    });
                }
                if (getCallIndex === 5) {
                    return new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_v3' }] }), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json', ETag: '"v3"' },
                    });
                }
                if (getCallIndex === 6 && headers.get('If-None-Match') === '"v3"') {
                    return new Response(null, { status: 304, headers: { ETag: '"v3"' } });
                }
            }
            return jsonResponse({});
        });

        const client = new ApiClient({ fetch: fetchMock, storage: new FakeStorage() });
        client.setToken('tok_race');

        const preMutationGet = client.listFriends();
        await client.sendFriendRequest('FR-RACE1');
        const postMutationGet = await client.listFriends();
        expect(postMutationGet).toEqual([{ friendship_id: 'fr_v2' }]);

        resolvePreMutationWithEtag(
            new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_v1_stale' }] }), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"v1"' },
            }),
        );
        expect(await preMutationGet).toEqual([{ friendship_id: 'fr_v1_stale' }]);

        const afterStaleResolve = await client.listFriends();
        expect(afterStaleResolve).toEqual([{ friendship_id: 'fr_v2' }]);
        expect(seenIfNoneMatch.slice(0, 3)).toEqual([null, null, '"v2"']);

        const preMutationNoEtagGet = client.listFriends(undefined, { skipCache: true });
        await client.sendFriendRequest('FR-RACE2');
        expect(await client.listFriends()).toEqual([{ friendship_id: 'fr_v3' }]);

        resolvePreMutationWithoutEtag(
            new Response(JSON.stringify({ friends: [{ friendship_id: 'fr_old_no_etag' }] }), {
                status: 200,
                headers: { 'Content-Type': 'application/json' },
            }),
        );
        await preMutationNoEtagGet;

        expect(await client.listFriends()).toEqual([{ friendship_id: 'fr_v3' }]);
        expect(seenIfNoneMatch[5]).toBe('"v3"');
    });

    it('invalidates in-flight admin invites on school creation and counselor cases on admin user school update', async () => {
        let resolveStaleInvites!: (response: Response) => void;
        let resolveStaleCases!: (response: Response) => void;
        let inviteGetCount = 0;
        let caseGetCount = 0;
        const inviteIfNoneMatch: Array<string | null> = [];
        const caseIfNoneMatch: Array<string | null> = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = (init?.method ?? 'GET').toUpperCase();
            const headers = new Headers(init?.headers);

            if (url === '/api/admin/invites' && method === 'GET') {
                inviteGetCount += 1;
                inviteIfNoneMatch.push(headers.get('If-None-Match'));
                if (inviteGetCount === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveStaleInvites = resolve;
                    });
                }
                return new Response(JSON.stringify([{ code: 'NEW-INV' }]), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json', ETag: '"inv-v2"' },
                });
            }
            if (url === '/api/admin/schools' && method === 'POST') {
                return jsonResponse(
                    {
                        school: {
                            id: 'sch_new',
                            name: 'THPT Mới',
                            level: 'thpt',
                            sla_orange_mins: 240,
                            sla_yellow_mins: 1440,
                            created_at: '2026-12-04T00:00:00Z',
                        },
                        invite_code: {
                            code: 'NEW-INV',
                            school_id: 'sch_new',
                            max_uses: 100,
                            used_count: 0,
                            expires_at: '2027-01-01T00:00:00Z',
                            created_at: '2026-12-04T00:00:00Z',
                        },
                    },
                    201,
                );
            }
            if (url === '/api/counselor/cases' && method === 'GET') {
                caseGetCount += 1;
                caseIfNoneMatch.push(headers.get('If-None-Match'));
                if (caseGetCount === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveStaleCases = resolve;
                    });
                }
                return new Response(JSON.stringify([{ id: 'cas_v2' }]), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json', ETag: '"cas-v2"' },
                });
            }
            if (url === '/api/admin/users/usr_1/schools' && method === 'PUT') {
                return jsonResponse({ status: 'updated' });
            }
            return jsonResponse({});
        });

        const client = new ApiClient({ fetch: fetchMock, storage: new FakeStorage() });
        client.setToken('tok_admin');

        const staleInvitesPromise = client.listAdminInvites();
        await client.createAdminSchool({ name: 'THPT Mới', level: 'thpt' });
        const freshInvites = await client.listAdminInvites();
        expect(freshInvites).toEqual([{ code: 'NEW-INV' }]);

        resolveStaleInvites(
            new Response(JSON.stringify([{ code: 'STALE-INV' }]), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"inv-stale"' },
            }),
        );
        await staleInvitesPromise;
        await client.listAdminInvites();
        expect(inviteIfNoneMatch).toEqual([null, null, '"inv-v2"']);

        const staleCasesPromise = client.listCounselorCases();
        await client.setAdminCounselorSchools('usr_1', ['sch_new']);
        const freshCases = await client.listCounselorCases();
        expect(freshCases).toEqual([{ id: 'cas_v2' }]);

        resolveStaleCases(
            new Response(JSON.stringify([{ id: 'cas_stale' }]), {
                status: 200,
                headers: { 'Content-Type': 'application/json', ETag: '"cas-stale"' },
            }),
        );
        await staleCasesPromise;
        await client.listCounselorCases();
        expect(caseIfNoneMatch).toEqual([null, null, '"cas-v2"']);
    });

    it('deletes passkeys via DELETE /api/me/passkeys and maps 409 limit & 422 revocation errors', async () => {
        const requests: Array<{ url: string; method: string; body: string | null }> = [];
        let callIndex = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const body = typeof init?.body === 'string' ? init.body : null;
            requests.push({ url, method, body });
            callIndex += 1;

            if (url === '/api/me/passkeys' && method === 'DELETE') {
                if (callIndex === 1) {
                    return jsonResponse({ status: 'deleted' }, 200);
                }
                if (callIndex === 2) {
                    return jsonResponse({ error: 'invalid passcode for passkey revocation' }, 422);
                }
                return jsonResponse({ status: 'deleted' }, 200);
            }
            if (url === '/api/me/passkey/register/options' && method === 'POST') {
                return jsonResponse({ error: 'passkey limit reached' }, 409);
            }
            return jsonResponse({});
        });

        const client = new ApiClient({ fetch: fetchMock, storage: new FakeStorage() });
        client.setToken('stu_tok');

        await expect(client.deletePasskeys('1234')).resolves.toEqual({ status: 'deleted' });
        expect(requests[0]).toEqual({
            url: '/api/me/passkeys',
            method: 'DELETE',
            body: JSON.stringify({ passcode: '1234' }),
        });

        await expect(client.deletePasskeys('0000')).rejects.toMatchObject({
            name: 'ApiError',
            status: 422,
            code: 'validation',
            message: 'Mã khóa không đúng. Không thể xóa passkey.',
        });

        await expect(client.deletePasskeys()).resolves.toEqual({ status: 'deleted' });
        expect(requests[2]).toEqual({
            url: '/api/me/passkeys',
            method: 'DELETE',
            body: null,
        });

        let limitError: unknown;
        try {
            await client.beginPasskey('register', new AbortController().signal, '1234');
        } catch (error) {
            limitError = error;
        }
        expect(limitError).toMatchObject({
            name: 'ApiError',
            status: 409,
            code: 'conflict',
            message:
                'Bạn đã đạt giới hạn tối đa passkey. Hãy xóa các passkey cũ trong Cài đặt trước khi thêm mới.',
        });
        expect(passkeyErrorMessage(limitError)).toBe(
            'Bạn đã đạt giới hạn tối đa passkey. Hãy xóa các passkey cũ trong Cài đặt trước khi thêm mới.',
        );
        expect(
            passkeyErrorMessage(new ApiError(409, 'conflict', 'Dữ liệu vừa thay đổi.', 'passkey state changed')),
        ).toBe('Không hoàn tất được thao tác với passkey. Hãy thử lại.');
    });
});
